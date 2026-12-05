//go:build unix

package clirunner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/domain"
)

func TestReadPurposeWithLocalEffectsAndNetworkFlags(t *testing.T) {
	r := testRunner()
	f := newFixture(t, domain.ToolGaori, fixtureSpec{Handshake: published(domain.ToolGaori, listReads, "[]"), Body: aquariumSuccess("gaori.runs-list/v1")})
	tool := registerFixture(t, r, f)
	req := userRead("runs list", newTarget(t))
	for _, purpose := range []Purpose{PurposePoll, PurposePrefetch} {
		req.Purpose, req.Params.Refresh = purpose, false
		if _, err := tool.Read(t.Context(), req, Snapshot{}); err != nil {
			t.Fatalf("local effects %d: %v", purpose, err)
		}
		req.Params.Refresh = true
		if _, err := tool.Read(t.Context(), req, Snapshot{}); !errors.Is(err, ErrPurpose) {
			t.Fatalf("network flag %d: %v", purpose, err)
		}
	}
	req.Purpose = PurposeUserRequest
	if _, err := tool.Read(t.Context(), req, Snapshot{}); err != nil {
		t.Fatal(err)
	}
	events := f.events(t, "read")
	if len(events) != 3 || !slices.Contains(events[2].Argv, "--refresh") {
		t.Fatalf("effect argv: %+v", events)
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
		Handshake: published(domain.ToolGaebokchi, usageReads, "[]"), Mode: "gate", Body: usageBody,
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
	var reads []contracts.CLIRead
	for _, id := range requiredReads[domain.ToolSanho] {
		read := contracts.CLIRead{Command: id, Schema: nativeReadSchemas[domain.ToolSanho][id], Class: "read", Remote: new(true)}
		if id == "status" {
			read.Class, read.Effects = "read_with_effect", []string{"network"}
		}
		reads = append(reads, read)
	}
	f := newFixture(t, domain.ToolSanho, fixtureSpec{
		Handshake: published(domain.ToolSanho, string(jsonValue(t, reads)), "[]"), Mode: "gate",
		Body: `{"project":"gul"}`,
	})
	tool := registerFixture(t, r, f)
	first, second := newTarget(t), newTarget(t)
	for _, target := range []Target{first, second} {
		if err := os.Mkdir(filepath.Join(target.Root, ".git"), 0700); err != nil {
			t.Fatal(err)
		}
	}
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
		{domain.ToolSanho, 2, "status", "", `{"project":"gul"}`, ReadParams{}},
		{domain.ToolGaori, 1, "runs list", published(domain.ToolGaori, listReads, "[]"), aquariumSuccess("gaori.runs-list/v1"), ReadParams{}},
		{domain.ToolMulgae, 1, "status", published(domain.ToolMulgae, mulgaeStatus, "[]"), aquariumSuccess("mulgae.run-status/v1"), ReadParams{RunID: "run"}},
		{domain.ToolGaebokchi, 1, "", "", usageBody, ReadParams{}},
	} {
		t.Run(string(tc.id), func(t *testing.T) {
			r := testRunner()
			f := newFixture(t, tc.id, fixtureSpec{Handshake: tc.handshake, Mode: "gate", Body: tc.body})
			tool := registerFixture(t, r, f)
			req := func() Request {
				var target Target
				switch tc.id {
				case domain.ToolPodway:
					target = newPodwayTarget(t)
				case domain.ToolGaebokchi:
				default:
					target = newTarget(t)
				}
				if tc.id == domain.ToolSanho {
					if err := os.Mkdir(filepath.Join(target.Root, ".git"), 0700); err != nil {
						t.Fatal(err)
					}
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
			for range tc.cap {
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

const retryTable = `[{"code":"BUSY","exit_code":4,"action_class":"retry","retryable":true}]`
const retryBody = `{"schema":"gaori.error/v1","tool_version":"v0.2.10","error":{"code":"BUSY","retryable":true,"message":"private-error-text"}}`

func TestRetryUsesOnlyTypedRetryableReadResult(t *testing.T) {
	for _, tc := range []struct {
		name, body, table string
		refresh           bool
		wantCount         int
	}{
		{"retry", retryBody, retryTable, false, 2},
		{"retryable mismatch", strings.ReplaceAll(retryBody, "true", "false"), retryTable, false, 1},
		{"non-retry action", retryBody, strings.Replace(retryTable, `"retry"`, `"refresh"`, 1), false, 1},
		{"unpublished error", retryBody, "[]", false, 1},
		{"network flag effect", retryBody, retryTable, true, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := testRunner()
			f := newFixture(t, domain.ToolGaori, fixtureSpec{Handshake: published(domain.ToolGaori, listReads, tc.table),
				Body: tc.body, Exit: 4, NextBody: aquariumSuccess("gaori.runs-list/v1"), Stderr: "private-stderr"})
			tool := registerFixture(t, r, f)
			req := userRead("runs list", newTarget(t))
			req.Params.Refresh = tc.refresh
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
				if !failed || failure.Retryable != tc.refresh || !strings.Contains(string(native), "private-error-text") ||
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
		Handshake: published(domain.ToolGaebokchi, usageReads, `[{"exit_code":1,"action_class":"retry","retryable":true}]`), Exit: 1,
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
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	got, err := tool.Read(ctx, userRead("runs list", newTarget(t)), priorSnapshot)
	if !errors.Is(err, ErrTimeout) || len(f.events(t, "read")) != 1 {
		t.Fatalf("backoff did not stop: %v", err)
	}
	assertPrior(t, got)
}
