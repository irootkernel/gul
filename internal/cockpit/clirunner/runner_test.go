//go:build unix

package clirunner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/domain"
)

func TestGaoriWatchReadRequiresAuthorizedDemand(t *testing.T) {
	f := newFixture(t, domain.ToolGaori, fixtureSpec{Handshake: published(domain.ToolGaori, listReads, "[]"), Body: aquariumSuccess(gaoriListSchema)})
	tool := registerFixture(t, testRunner(), f)
	req := userRead("runs list", newGitTarget(t))
	req.Purpose = PurposePoll
	if _, err := tool.Read(t.Context(), req, Snapshot{}); !errors.Is(err, ErrDemand) {
		t.Fatalf("poll without authorized demand: %v", err)
	}
	req.Authorize = func(context.Context) bool { return true }
	if _, err := tool.Read(t.Context(), req, Snapshot{}); err != nil {
		t.Fatal(err)
	}
	if events := f.events(t, "read"); len(events) != 1 {
		t.Fatalf("poll argv: %+v", events)
	}
}

func waitForWaiters(t *testing.T, r *Runner, want int) {
	t.Helper()
	eventually(t, func() bool {
		r.mu.Lock()
		defer r.mu.Unlock()
		for _, f := range r.flights {
			if f.waiters == want {
				return true
			}
		}
		return false
	}, fmt.Sprintf("%d flight waiters", want))
}

func TestSharedEffectReadSurvivesOneWaiterAndRejectsBackgroundJoin(t *testing.T) {
	r := testRunner()
	f := newFixture(t, domain.ToolGaebokchi, fixtureSpec{
		Handshake: published(domain.ToolGaebokchi, usageReads, usageErrors), Mode: "gate", Body: usageBody,
	})
	tool := registerFixture(t, r, f)
	req := userRead("", Target{})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	one := asyncRead(t, ctx, tool, req, priorSnapshot)
	f.waitEvents(t, "read", 1)
	two := asyncRead(t, t.Context(), tool, req, Snapshot{})
	three := asyncRead(t, t.Context(), tool, req, Snapshot{})
	waitForWaiters(t, r, 3)
	for _, purpose := range []Purpose{PurposePoll, PurposePrefetch} {
		req.Purpose = purpose
		if _, err := tool.Read(t.Context(), req, Snapshot{}); !errors.Is(err, ErrPurpose) {
			t.Fatalf("background joined effect flight: %v", err)
		}
	}
	cancel()
	got := awaitRead(t, one)
	if !errors.Is(got.err, ErrCancelled) {
		t.Fatal(got.err)
	}
	assertPrior(t, got.result)
	waitForWaiters(t, r, 2)
	writeTestFile(t, filepath.Join(f.dir, "release"), nil)
	b, c := awaitRead(t, two), awaitRead(t, three)
	if b.err != nil || c.err != nil || len(f.events(t, "read")) != 1 ||
		string(b.result.Snapshot.Data) != string(c.result.Snapshot.Data) ||
		!b.result.Snapshot.FetchedAt.Equal(c.result.Snapshot.FetchedAt) || b.result.Snapshot.FetchedAt.IsZero() {
		t.Fatalf("shared result b=%+v, c=%+v", b, c)
	}
	b.result.Snapshot.Data[0] = 'X'
	if c.result.Snapshot.Data[0] != '{' {
		t.Fatal("waiters share mutable snapshot bytes")
	}
}

func TestLastWaiterCancelsAndFlightRemainsDuringCleanup(t *testing.T) {
	r := testRunner()
	r.grace = 100 * time.Millisecond
	f := newFixture(t, domain.ToolGaebokchi, fixtureSpec{Mode: "ignore", Stderr: "last waiter TERM"})
	tool := registerFixture(t, r, f)
	req := userRead("", Target{})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	first := asyncRead(t, ctx, tool, req, priorSnapshot)
	f.waitEvents(t, "read", 1)
	cancel()
	f.waitEvents(t, "term", 1)
	waitForWaiters(t, r, 0)

	nextCtx, cancelNext := context.WithCancel(t.Context())
	defer cancelNext()
	second := asyncRead(t, nextCtx, tool, req, Snapshot{})
	firstResult := awaitRead(t, first)
	if !errors.Is(firstResult.err, ErrCancelled) {
		t.Fatal(firstResult.err)
	}
	assertPrior(t, firstResult.result)
	f.waitEvents(t, "read", 2)
	cancelNext()
	secondResult := awaitRead(t, second)
	if !errors.Is(secondResult.err, ErrCancelled) || len(f.events(t, "term")) != 2 {
		t.Fatalf("second execution did not cancel: %v", secondResult.err)
	}
}

func TestDifferentEffectArgumentsSerializePerTool(t *testing.T) {
	r := testRunner()
	f := newFixture(t, domain.ToolSanho, fixtureSpec{Mode: "gate", Body: `{"canonical":{}}`})
	tool := registerFixture(t, r, f)
	status := tool.reads["status"]
	status.entry.Class = "read_with_effect"
	tool.reads["status"] = status
	first, second := newGitTarget(t), newGitTarget(t)
	a := asyncRead(t, t.Context(), tool, userRead("status", first), Snapshot{})
	f.waitEvents(t, "read", 1)
	b := asyncRead(t, t.Context(), tool, userRead("status", second), Snapshot{})
	eventually(t, func() bool {
		r.mu.Lock()
		defer r.mu.Unlock()
		return len(r.flights) == 2 && r.active[domain.ToolSanho] == 1
	}, "separate effect flights")
	if len(f.events(t, "read")) != 1 {
		t.Fatal("concurrent effect reads ran for one tool")
	}
	writeTestFile(t, filepath.Join(f.dir, "release"), nil)
	if a, b := awaitRead(t, a), awaitRead(t, b); a.err != nil || b.err != nil || len(f.events(t, "read")) != 2 {
		t.Fatalf("independent flights a=%v b=%v", a.err, b.err)
	}
}

func TestToolConcurrencyCaps(t *testing.T) {
	const podwaySuccess = `{"schema":"podway.output/v4","workspace":{"uuid":"u","latest_workspace_sequence":1},"generated_at":"now","result":{"schema":"podway.scoped-compact-status-result/v1"}}`
	for _, tc := range []struct {
		id                    domain.ToolID
		cap                   int
		read, handshake, body string
		params                ReadParams
	}{
		{domain.ToolPodway, 4, "status --compact", "", podwaySuccess, ReadParams{}},
		{domain.ToolSanho, 2, "status", "", `{"canonical":{}}`, ReadParams{}},
		{domain.ToolGaori, 1, "runs list", published(domain.ToolGaori, listReads, "[]"), aquariumSuccess(gaoriListSchema), ReadParams{}},
		{domain.ToolMulgae, 1, "status", mulgaeHandshake(mulgaeStatus), aquariumSuccess("mulgae.run-status/v1"), ReadParams{RunID: fixtureMulgaeRun}},
		{domain.ToolGaebokchi, 1, "", "", usageBody, ReadParams{}},
	} {
		t.Run(string(tc.id), func(t *testing.T) {
			r := testRunner()
			f := newFixture(t, tc.id, fixtureSpec{Handshake: tc.handshake, Mode: "gate", Body: tc.body})
			tool := registerFixture(t, r, f)
			req := func() Request {
				var target Target
				switch tc.id {
				case domain.ToolPodway, domain.ToolGaori, domain.ToolSanho:
					target = newGitTarget(t)
				case domain.ToolGaebokchi:
				default:
					target = newTarget(t)
				}
				request := userRead(tc.read, target)
				request.Params = tc.params
				if tc.id == domain.ToolPodway {
					request.Purpose = PurposePoll
					request.Authorize = func(context.Context) bool { return true }
				}
				return request
			}
			runs := make([]<-chan readResponse, 0, tc.cap)
			first := req()
			runs = append(runs, asyncRead(t, t.Context(), tool, first, Snapshot{}))
			if tc.id == domain.ToolSanho {
				f.waitEvents(t, "read", 1)
				ctx, cancel := context.WithTimeout(t.Context(), 60*time.Millisecond)
				otherAttachment := first
				otherAttachment.Target.WorkspaceID = "same-checkout"
				got := awaitRead(t, asyncRead(t, ctx, tool, otherAttachment, Snapshot{}))
				cancel()
				if !errors.Is(got.err, ErrTimeout) || len(f.events(t, "read")) != 1 {
					t.Fatalf("physical worktree allowed a second Sanho process: %v", got.err)
				}
			}
			for i := 1; i < tc.cap; i++ {
				runs = append(runs, asyncRead(t, t.Context(), tool, req(), Snapshot{}))
			}
			f.waitEvents(t, "read", tc.cap)
			ctx, cancel := context.WithTimeout(t.Context(), 60*time.Millisecond)
			defer cancel()
			queued := req()
			if tc.id == domain.ToolPodway {
				queued.ReadID, queued.Purpose = contracts.PodwayObserveID, PurposeMarker
			}
			extra := awaitRead(t, asyncRead(t, ctx, tool, queued, Snapshot{}))
			if !errors.Is(extra.err, ErrTimeout) || len(f.events(t, "read")) != tc.cap {
				t.Fatalf("cap exceeded or queue timeout lost: reads=%d err=%v", len(f.events(t, "read")), extra.err)
			}
			writeTestFile(t, filepath.Join(f.dir, "release"), nil)
			for _, run := range runs {
				if got := awaitRead(t, run); got.err != nil {
					t.Fatal(got.err)
				}
			}
		})
	}
}

func TestSanhoRetriesRegistryLockTimeoutOnce(t *testing.T) {
	const locked = `{"error":{"code":"registry_lock_timeout","message":"native detail"}}`
	f := newFixture(t, domain.ToolSanho, fixtureSpec{Body: locked, Exit: 1})
	tool := registerFixture(t, testRunner(), f)
	result, err := tool.Read(t.Context(), userRead("state --all", Target{}), Snapshot{})
	failure, failed := result.Read.Failure()
	if err != nil || !failed || failure.Code != "registry_lock_timeout" ||
		failure.Class != contracts.ActionRetry || !failure.Retryable || len(f.events(t, "read")) != 2 {
		t.Fatalf("expected two attempts with the Sanho retry classification: %+v, %v", failure, err)
	}
}

const retryTable = `[{"code":"publish_in_progress","exit_code":4,"action_class":"retry","retryable":true}]`
const retryBody = `{"schema":"gaori.error/v1","tool_version":"v0.2.10","error":{"code":"publish_in_progress","retryable":true,"message":"private-error-text"}}`

func TestRetryUsesOnlyTypedRetryableReadResult(t *testing.T) {
	for _, tc := range []struct {
		name, body, table string
		wantCount         int
	}{
		{"retry", retryBody, retryTable, 2},
		{"retryable mismatch", strings.ReplaceAll(retryBody, "true", "false"), retryTable, 1},
		{"non-retry action", retryBody, strings.Replace(retryTable, `"retry"`, `"refresh"`, 1), 1},
		{"unpublished error", retryBody, "[]", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := testRunner()
			f := newFixture(t, domain.ToolGaori, fixtureSpec{Handshake: published(domain.ToolGaori, listReads, tc.table),
				Body: tc.body, Exit: 4, NextBody: aquariumSuccess(gaoriListSchema), Stderr: "private-stderr"})
			tool := registerFixture(t, r, f)
			req := userRead("runs list", newGitTarget(t))
			got, err := tool.Read(t.Context(), req, priorSnapshot)
			events := f.events(t, "read")
			if err != nil || len(events) != tc.wantCount {
				t.Fatalf("runs=%d err=%v", len(events), err)
			}
			failure, failed := got.Read.Failure()
			native, stderr := got.LocalDiagnostics()
			if tc.wantCount == 2 {
				if failed || !slices.Equal(events[0].Argv, events[1].Argv) || !got.Snapshot.FetchedAt.After(priorSnapshot.FetchedAt) {
					t.Fatalf("retry result failed: %+v", got)
				}
			} else {
				assertPrior(t, got)
				if !failed || failure.Retryable || !strings.Contains(string(native), "private-error-text") ||
					string(stderr) != "private-stderr" {
					t.Fatalf("native or typed failure mismatch: %+v %s %s", failure, native, stderr)
				}
				remote, err := json.Marshal(failure)
				if err != nil || strings.Contains(string(remote), "private") {
					t.Fatalf("diagnostics leaked to RemoteError: %s %v", remote, err)
				}
			}
		})
	}

	r := testRunner()
	f := newFixture(t, domain.ToolGaebokchi, fixtureSpec{
		Handshake: published(domain.ToolGaebokchi, usageReads, `[{"exit_code":1,"action_class":"retry","retryable":true},{"exit_code":2,"action_class":"operator_repair","retryable":false},{"exit_code":130,"action_class":"empty","retryable":false},{"exit_code":143,"action_class":"empty","retryable":false}]`), Exit: 1,
	})
	tool := registerFixture(t, r, f)
	got, err := tool.Read(t.Context(), userRead("", Target{}), priorSnapshot)
	failure, failed := got.Read.Failure()
	if err != nil || !failed || failure.Class != contracts.ActionRetry || !failure.Retryable || len(f.events(t, "read")) != 1 {
		t.Fatalf("usage retry or error policy mismatch: %+v %v", failure, err)
	}
}

func TestRetryBackoffObeysContext(t *testing.T) {
	r := testRunner()
	r.retryDelay = 2 * time.Second
	f := newFixture(t, domain.ToolGaori, fixtureSpec{Handshake: published(domain.ToolGaori, listReads, retryTable), Body: retryBody, Exit: 4})
	tool := registerFixture(t, r, f)
	target := newGitTarget(t)
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	got, err := tool.Read(ctx, userRead("runs list", target), priorSnapshot)
	if !errors.Is(err, ErrTimeout) || len(f.events(t, "read")) != 1 {
		t.Fatalf("backoff did not stop: %v", err)
	}
	assertPrior(t, got)
}

func TestSpawnObserverRecordsStartedIntervalsOutsideLock(t *testing.T) {
	r := testRunner()
	var mu sync.Mutex
	var observed []SpawnEvent
	r.SetSpawnObserver(func(ev SpawnEvent) {
		// Re-acquiring SetSpawnObserver inside the callback proves invocation
		// happens outside r.mu without deadlocking.
		if len(ev.Argv) > 0 {
			ev.Argv[0] = "mutated-by-observer"
		}
		mu.Lock()
		observed = append(observed, ev)
		mu.Unlock()
	})
	f := newFixture(t, domain.ToolGaori, fixtureSpec{
		Handshake: published(domain.ToolGaori, listReads, "[]"),
		Body:      aquariumSuccess(gaoriListSchema),
	})
	tool := registerFixture(t, r, f)
	target := newGitTarget(t)

	// Denied before start (ErrDemand) must NOT emit a SpawnEvent.
	denied := userRead("runs list", target)
	denied.Authorize = func(context.Context) bool { return false }
	if _, err := tool.Read(t.Context(), denied, Snapshot{}); !errors.Is(err, ErrDemand) {
		t.Fatalf("expected ErrDemand, got %v", err)
	}

	// Normal read emits a non-targetless event with valid [Start, End] interval.
	if _, err := tool.Read(t.Context(), userRead("runs list", target), Snapshot{}); err != nil {
		t.Fatalf("expected read success, got %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(observed) != 2 {
		t.Fatalf("expected 2 SpawnEvents (1 handshake + 1 domain read, 0 denied), got %d: %+v", len(observed), observed)
	}
	if !observed[0].Targetless || observed[0].Tool != domain.ToolGaori || observed[0].Start.IsZero() || observed[0].End.Before(observed[0].Start) {
		t.Fatalf("unexpected handshake SpawnEvent: %+v", observed[0])
	}
	if observed[1].Targetless || observed[1].ReadID != "runs list" || observed[1].WorktreeDir != target.Root || observed[1].Start.IsZero() || observed[1].End.Before(observed[1].Start) {
		t.Fatalf("unexpected domain read SpawnEvent: %+v", observed[1])
	}
}
