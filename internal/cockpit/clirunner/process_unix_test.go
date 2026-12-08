//go:build unix

package clirunner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/domain"
)

var priorSnapshot = Snapshot{Data: json.RawMessage(`{"results":[{"old":true}]}`), FetchedAt: time.Unix(123, 0)}

const usageBody = `{"results":[{"target_id":"acct","provider":"codex","status":"ok","used_percent":1}]}`

func assertPrior(t *testing.T, result Result) {
	t.Helper()
	if string(result.Snapshot.Data) != string(priorSnapshot.Data) || !result.Snapshot.FetchedAt.Equal(priorSnapshot.FetchedAt) {
		t.Fatalf("previous snapshot changed: %+v", result.Snapshot)
	}
}

func TestR526OutputLimitAndGaebokchiExitCodes(t *testing.T) {
	for _, tc := range []struct {
		name, body     string
		exit, cap      int
		overflow, kept bool
	}{
		{"exact cap", usageBody, 0, len(usageBody), false, false},
		{"complete over cap", usageBody, 0, len(usageBody) - 1, true, true},
		{"valid prefix over cap", usageBody + " ", 0, len(usageBody), true, true},
		{"full exit 1", usageBody, 1, len(usageBody), false, false},
		{"full 130", usageBody, 130, len(usageBody), false, false},
		{"full 143", usageBody, 143, len(usageBody), false, false},
		{"overflow 130", usageBody + " ", 130, len(usageBody), true, true},
		{"overflow 143", usageBody, 143, len(usageBody) - 1, true, true},
		{"empty 130", "", 130, len(usageBody), false, true},
		{"partial 143", usageBody[:len(usageBody)-1], 143, len(usageBody), false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := testRunner()
			f := newFixture(t, domain.ToolGaebokchi, fixtureSpec{Body: tc.body, Exit: tc.exit, Stderr: strings.Repeat("x", 100_000)})
			tool := registerFixture(t, r, f)
			r.stdoutLimit, r.stderrLimit = tc.cap, 16
			result, err := tool.Read(t.Context(), userRead("", Target{}), priorSnapshot)
			var overflow *OutputOverflow
			if tc.overflow {
				if !errors.Is(err, ErrOutputOverflow) || !errors.As(err, &overflow) || overflow.Limit != tc.cap ||
					result.Read.KeepSnapshot() || result.Read.LocalData() != nil {
					t.Fatalf("expected unparsed overflow, got %+v %v", result, err)
				}
			} else if err != nil || result.Read.KeepSnapshot() != tc.kept {
				t.Fatalf("native result %+v %v", result, err)
			}
			if tc.kept {
				assertPrior(t, result)
			} else if !strings.Contains(string(result.Snapshot.Data), `"target_id":"acct"`) ||
				!result.Snapshot.FetchedAt.After(priorSnapshot.FetchedAt) {
				t.Fatalf("complete snapshot did not replace old one: %+v", result.Snapshot)
			}
			_, stderr := result.LocalDiagnostics()
			if string(stderr) != strings.Repeat("x", 16) || len(f.events(t, "read")) != 1 {
				t.Fatalf("stderr length=%d read count=%d", len(stderr), len(f.events(t, "read")))
			}
		})
	}
}

func TestTerminationGraceAndSignalClassification(t *testing.T) {
	if grace := New().grace; grace < 3*time.Second {
		t.Fatalf("production termination grace = %s", grace)
	}
	for _, tc := range []struct {
		name, mode string
		cancel     bool
		want       error
	}{
		{"handles TERM", "term", false, ErrTimeout},
		{"ignores TERM", "ignore", true, ErrCancelled},
		{"signal exit without context cancellation", "signal", false, ErrCancelled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := testRunner()
			f := newFixture(t, domain.ToolGaori, fixtureSpec{
				Handshake: published(domain.ToolGaori, listReads, "[]"), Mode: tc.mode,
				Body: aquariumSuccess(gaoriListSchema), Stderr: "termination detail",
			})
			tool := registerFixture(t, r, f)
			ctx := t.Context()
			var cancel context.CancelFunc
			if tc.cancel {
				ctx, cancel = context.WithCancel(ctx)
				defer cancel()
			} else if tc.mode == "term" {
				ctx, cancel = context.WithTimeout(ctx, 300*time.Millisecond)
				defer cancel()
			}
			done := asyncRead(t, ctx, tool, userRead("runs list", newGitTarget(t)), priorSnapshot)
			f.waitEvents(t, "read", 1)
			start := time.Now()
			if tc.cancel {
				cancel()
			}
			response := awaitRead(t, done)
			var timeout *Timeout
			var cancelled *Cancelled
			if !errors.Is(response.err, tc.want) || tc.want == ErrTimeout && !errors.As(response.err, &timeout) ||
				tc.want == ErrCancelled && !errors.As(response.err, &cancelled) || response.result.Read.LocalData() != nil {
				t.Fatalf("termination result: %+v", response)
			}
			assertPrior(t, response.result)
			if tc.mode != "signal" {
				_, stderr := response.result.LocalDiagnostics()
				if string(stderr) != "termination detail" || len(f.events(t, "term")) != 1 {
					t.Fatalf("did not observe TERM and drain diagnostics: %q", stderr)
				}
			}
			if tc.mode == "ignore" && time.Since(start) < r.grace {
				t.Fatal("SIGKILL did not wait for grace")
			}
			if len(f.events(t, "read")) != 1 {
				t.Fatal("termination triggered retry")
			}
		})
	}
}

func TestGaebokchiTerminationDrainsNativeExitAndPrioritizesOverflow(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		exit       int
		deadline   bool
		overflow   bool
	}{
		{"complete on caller cancellation", usageBody, 143, false, false},
		{"partial on caller cancellation", usageBody[:12], 130, false, false},
		{"empty on registered deadline", "", 143, true, false},
		{"complete on registered deadline", usageBody, 1, true, false},
		{"overflow on caller cancellation", usageBody + strings.Repeat(" ", 100_000), 143, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := testRunner()
			f := newFixture(t, domain.ToolGaebokchi, fixtureSpec{Mode: "term", Body: tc.body, Exit: tc.exit})
			if tc.deadline {
				f.reg.CLI.DeadlineMillis = 400
			}
			tool := registerFixture(t, r, f)
			r.stdoutLimit = len(usageBody)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			done := asyncRead(t, ctx, tool, userRead("", Target{}), priorSnapshot)
			f.waitEvents(t, "read", 1)
			if !tc.deadline {
				cancel()
			}
			response := awaitRead(t, done)
			if len(f.events(t, "term")) != 1 {
				t.Fatal("Gaebokchi did not receive TERM")
			}
			switch {
			case tc.overflow:
				if !errors.Is(response.err, ErrOutputOverflow) {
					t.Fatalf("overflow lost to cancellation: %v", response.err)
				}
				assertPrior(t, response.result)
			case tc.body != usageBody:
				want := ErrCancelled
				if tc.deadline {
					want = ErrTimeout
				}
				if !errors.Is(response.err, want) {
					t.Fatalf("incomplete native result: %+v, want %v", response, want)
				}
				assertPrior(t, response.result)
			default:
				if response.err != nil || response.result.Read.KeepSnapshot() || !response.result.Snapshot.FetchedAt.After(priorSnapshot.FetchedAt) {
					t.Fatalf("complete native result: %+v", response)
				}
			}
		})
	}
}

func TestOrphanGroupCleanupHoldsPhysicalRootUntilDrain(t *testing.T) {
	r := testRunner()
	r.grace = 100 * time.Millisecond
	f := newFixture(t, domain.ToolGaori, fixtureSpec{Handshake: published(domain.ToolGaori, listReads, "[]"),
		Mode: "orphan", Body: aquariumSuccess(gaoriListSchema)})
	g := newFixture(t, domain.ToolMulgae, fixtureSpec{Handshake: published(domain.ToolMulgae, mulgaeStatus, "[]"),
		Body: aquariumSuccess("mulgae.run-status/v1")})
	first, second := registerFixture(t, r, f), registerFixture(t, r, g)
	target := newGitTarget(t)
	start := time.Now()
	initial := asyncRead(t, t.Context(), first, userRead("runs list", target), Snapshot{})
	f.waitEvents(t, "read", 1)
	sameRoot := target
	sameRoot.WorkspaceID = "other-workspace"
	req := userRead("status", sameRoot)
	req.Params.RunID = "run-1"
	next := asyncRead(t, t.Context(), second, req, Snapshot{})
	f.waitEvents(t, "child-term", 1)
	if len(g.events(t, "read")) != 0 {
		t.Fatal("same root was released while orphan still held its pipe")
	}
	got := awaitRead(t, initial)
	_, stderr := got.result.LocalDiagnostics()
	if got.err != nil || !strings.Contains(string(stderr), "child drained on TERM") || time.Since(start) < r.grace ||
		len(f.events(t, "child")) != 1 {
		t.Fatalf("orphan cleanup result %v, stderr %q", got.err, stderr)
	}
	if got := awaitRead(t, next); got.err != nil {
		t.Fatal(got.err)
	}
}

func TestClosedPipesDoNotReleaseSlotBeforeProcessGroupExits(t *testing.T) {
	r := testRunner()
	issued := make(chan int, 1)
	// Hold signal delivery so the test can observe the interval between a
	// successful kill request and the child leaving the process group.
	r.killGroup = func(pgid int) error {
		issued <- pgid
		return nil
	}
	f := newFixture(t, domain.ToolGaori, fixtureSpec{
		Handshake: published(domain.ToolGaori, listReads, "[]"),
		Mode:      "orphan-closed-pipes",
		Body:      aquariumSuccess(gaoriListSchema),
	})
	g := newFixture(t, domain.ToolMulgae, fixtureSpec{
		Handshake: published(domain.ToolMulgae, mulgaeStatus, "[]"),
		Body:      aquariumSuccess("mulgae.run-status/v1"),
	})
	first, second := registerFixture(t, r, f), registerFixture(t, r, g)
	target := newGitTarget(t)
	initial := asyncRead(t, t.Context(), first, userRead("runs list", target), Snapshot{})
	child := f.waitEvents(t, "child", 1)[0]
	delivered := false
	defer func() {
		if !delivered {
			_ = syscall.Kill(child.PID, syscall.SIGKILL)
		}
	}()

	var pgid int
	select {
	case pgid = <-issued:
	case <-time.After(3 * time.Second):
		t.Fatal("runner did not send SIGKILL after the leader exited")
	}
	if err := syscall.Kill(pgid, 0); !errors.Is(err, syscall.ESRCH) {
		t.Fatalf("leader is still present: %v", err)
	}
	if err := syscall.Kill(child.PID, 0); err != nil {
		t.Fatalf("orphan is missing before SIGKILL delivery: %v", err)
	}

	req := userRead("status", target)
	req.Params.RunID = "run-1"
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if _, err := second.Read(ctx, req, Snapshot{}); !errors.Is(err, ErrTimeout) || len(g.events(t, "read")) != 0 {
		t.Fatalf("another tool acquired the root while the group was still present: %v", err)
	}
	if err := killProcessGroup(pgid); err != nil {
		t.Fatal(err)
	}
	delivered = true
	if result := awaitRead(t, initial); result.err != nil {
		t.Fatal(result.err)
	}
	if err := syscall.Kill(-pgid, 0); !errors.Is(err, syscall.ESRCH) {
		t.Fatalf("read returned before the process group exited: %v", err)
	}
	if _, err := second.Read(t.Context(), req, Snapshot{}); err != nil {
		t.Fatalf("root slot not released after group exit: %v", err)
	}
}

func TestGroupExitWaitCapRetainsSlotsUntilReaped(t *testing.T) {
	r := testRunner()
	r.groupExitWait = 5 * time.Millisecond
	r.killGroup = func(int) error { return nil } // Delay actual delivery until after the read returns.
	f := newFixture(t, domain.ToolGaori, fixtureSpec{
		Handshake: published(domain.ToolGaori, listReads, "[]"),
		Mode:      "orphan-closed-pipes",
		Body:      aquariumSuccess(gaoriListSchema),
	})
	tool := registerFixture(t, r, f)
	target := newGitTarget(t)
	root, err := validateTarget(tool.reg, target, false)
	if err != nil {
		t.Fatal(err)
	}
	done := asyncRead(t, t.Context(), tool, userRead("runs list", target), Snapshot{})
	pgid := f.waitEvents(t, "read", 1)[0].PID
	delivered := false
	defer func() {
		if !delivered {
			_ = killProcessGroup(pgid)
		}
	}()
	if got := awaitRead(t, done); !errors.Is(got.err, errGroupExitWait) {
		t.Fatalf("expected cleanup error while group remains live, got %v", got.err)
	}
	if err := syscall.Kill(-pgid, 0); err != nil {
		t.Fatalf("expected a live group: %v", err)
	}
	slots := func() (int, bool) {
		r.mu.Lock()
		defer r.mu.Unlock()
		return r.active[domain.ToolGaori], r.roots[root]
	}
	if active, rootHeld := slots(); active != 1 || !rootHeld {
		t.Fatalf("cleanup error released tool or root slot: active=%d root held=%t", active, rootHeld)
	}
	if err := killProcessGroup(pgid); err != nil {
		t.Fatal(err)
	}
	delivered = true
	eventually(t, func() bool {
		active, rootHeld := slots()
		return active == 0 && !rootHeld
	}, "tool and root slot release")
	if err := syscall.Kill(-pgid, 0); !errors.Is(err, syscall.ESRCH) {
		t.Fatalf("slots released before ESRCH: %v", err)
	}
}

func TestConfiguredGaebokchiDeadline(t *testing.T) {
	r := testRunner()
	f := newFixture(t, domain.ToolGaebokchi, fixtureSpec{Mode: "ignore", Stderr: "deadline"})
	f.reg.CLI.DeadlineMillis = 300
	tool := registerFixture(t, r, f)
	if tool.deadline != 300*time.Millisecond {
		t.Fatalf("invalid registration deadline %v", tool.deadline)
	}
	done := asyncRead(t, t.Context(), tool, userRead("", Target{}), priorSnapshot)
	f.waitEvents(t, "read", 1)
	response := awaitRead(t, done)
	if !errors.Is(response.err, ErrTimeout) || len(f.events(t, "term")) != 1 {
		t.Fatalf("shared execution ignored deadline: %v", response.err)
	}
	assertPrior(t, response.result)
}

func TestOverflowPrecedesSignalKill(t *testing.T) {
	r := testRunner()
	f := newFixture(t, domain.ToolGaori, fixtureSpec{Handshake: published(domain.ToolGaori, listReads, "[]"), Mode: "signal",
		Body: fmt.Sprintf("%s%s", aquariumSuccess(gaoriListSchema), strings.Repeat(" ", 8192))})
	tool := registerFixture(t, r, f)
	r.stdoutLimit = 1024
	got, err := tool.Read(t.Context(), userRead("runs list", newGitTarget(t)), priorSnapshot)
	if !errors.Is(err, ErrOutputOverflow) || len(f.events(t, "read")) != 1 {
		t.Fatalf("overflow after signal kill: %v", err)
	}
	assertPrior(t, got)
}
