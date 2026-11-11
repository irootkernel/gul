package host

import (
	"context"
	"errors"
	"testing"
	"time"
)

type observedStopLifecycle struct{ stops int }

func (*observedStopLifecycle) Start(context.Context) error  { return nil }
func (l *observedStopLifecycle) Stop(context.Context) error { l.stops++; return nil }

func TestSlowInspectionDoesNotPreventCoreStopOrReleaseUncertainOwner(t *testing.T) {
	c := config(t)
	c.TailnetHost = "gul.tail123.ts.net:443"
	c.ServeInspector = &fixtureServe{status: serveSnapshot(c.Port, false), source: true}
	lifecycle := &observedStopLifecycle{}
	c.Lifecycle = lifecycle
	h := started(t, c)
	// Settle the normal timer worker, then place a real pending inspection at
	// the join boundary without waiting thirty wall-clock seconds. Cadence and
	// normal cancellation are covered by the separate remoteGate tests.
	h.cancel()
	<-h.remoteDone
	release := make(chan struct{})
	t.Cleanup(func() {
		select {
		case <-release:
		default:
			close(release)
		}
	})
	entered := make(chan struct{})
	probe := testRemoteGate(inspectorFunc(func(context.Context) ([]byte, bool, error) {
		close(entered)
		<-release // Simulate an inspector that is late to honour cancellation.
		return nil, false, context.Canceled
	}))
	probeCtx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan struct{})
	go func() { defer close(done); _ = probe.verify(probeCtx) }()
	<-entered
	h.remoteDone = done
	serverCancel := h.cancel
	h.cancel = func() { serverCancel(); cancel() }

	stop, stopCancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer stopCancel()
	if err := h.Stop(stop); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("pending inspection stop: %v", err)
	}
	if lifecycle.stops != 1 || h.Core.Running() {
		t.Fatalf("inspection prevented core stop: calls=%d running=%v", lifecycle.stops, h.Core.Running())
	}
	if err := New(c).Start(t.Context()); !errors.Is(err, ErrAlreadyRunning) {
		t.Fatalf("uncertain owner released: %v", err)
	}
	if _, err := h.Boundary.Accounts.AccountConfigured(t.Context()); err != nil {
		t.Fatalf("pending join closed persistence: %v", err)
	}
	if h.remoteDone != done {
		t.Fatal("pending inspection identity discarded")
	}
	close(release)
	<-done
	if err := h.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	if lifecycle.stops != 1 {
		t.Fatalf("settled core stopped again: %d", lifecycle.stops)
	}
	_ = started(t, c)
}
