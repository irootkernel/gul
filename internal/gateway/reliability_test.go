package gateway

import (
	"context"
	"errors"
	"testing"
	"time"

	publicv1 "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v1"
)

func TestInitialTransientFailureIsSupervised(t *testing.T) {
	g := New(Config{})
	recovered := make(chan struct{})
	calls := 0
	g.waitRetry = func(ctx context.Context, delay time.Duration) error {
		if delay < 800*time.Millisecond || delay > 1200*time.Millisecond {
			t.Error("initial retry delay", delay)
		}
		return ctx.Err()
	}
	g.launch = func(context.Context) error {
		calls++
		if calls == 1 {
			return ErrUnavailable
		}
		close(recovered)
		return nil
	}
	if err := g.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	select {
	case <-recovered:
	case <-time.After(time.Second):
		t.Fatal("first failure stranded gateway")
	}
	if err := g.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatal("retry count", calls)
	}
}

func TestTerminalInitialFailuresDoNotRetry(t *testing.T) {
	for _, failure := range []error{ErrIdentity, ErrSocket, ErrAlreadyRunning} {
		t.Run(failure.Error(), func(t *testing.T) {
			g := New(Config{})
			calls := 0
			g.launch = func(context.Context) error { calls++; return failure }
			g.waitRetry = func(context.Context, time.Duration) error {
				t.Error("terminal failure retried")
				return context.Canceled
			}
			if err := g.Start(t.Context()); err != nil {
				t.Fatal(err)
			}
			select {
			case <-g.done:
			case <-time.After(time.Second):
				t.Fatal("terminal monitor remains active")
			}
			if err := g.Stop(t.Context()); err != nil {
				t.Fatal(err)
			}
			if calls != 1 || g.Status().RestartsRemaining != 0 {
				t.Fatal(calls, g.Status())
			}
		})
	}
}

func TestReadyUsesAcceptedHealthWithoutRequestProbe(t *testing.T) {
	g, r, _ := transportFixture(t)
	if g.Ready(t.Context()) == nil {
		t.Fatal("unprobed fixture admitted")
	}
	if _, err := g.GetCapabilities(t.Context(), &publicv1.GetCapabilitiesRequest{MinimumProtocolVersion: 1, MaximumProtocolVersion: 1}); err != nil {
		t.Fatal(err)
	}
	<-r.requests
	for i := 0; i < 100; i++ {
		if err := g.Ready(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	select {
	case <-r.requests:
		t.Fatal("product readiness triggered RPC")
	default:
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if !errors.Is(g.Ready(ctx), context.Canceled) {
		t.Fatal("canceled request admitted")
	}
}

func TestCanceledCapabilityReadPreservesAcceptedHealth(t *testing.T) {
	for _, deadline := range []bool{false, true} {
		t.Run(map[bool]string{false: "canceled", true: "deadline"}[deadline], func(t *testing.T) {
			g, runtime, _ := transportFixture(t)
			request := &publicv1.GetCapabilitiesRequest{MinimumProtocolVersion: 1, MaximumProtocolVersion: 1}
			if _, err := g.GetCapabilities(t.Context(), request); err != nil {
				t.Fatal(err)
			}
			<-runtime.requests
			var ctx context.Context
			var cancel context.CancelFunc
			if deadline {
				ctx, cancel = context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
			} else {
				ctx, cancel = context.WithCancel(t.Context())
				cancel()
			}
			defer cancel()
			if _, err := g.GetCapabilities(ctx, request); err == nil {
				t.Fatal("canceled read succeeded")
			}
			select {
			case <-runtime.requests:
				t.Fatal("canceled request reached provider")
			default:
			}
			if err := g.Ready(t.Context()); err != nil {
				t.Fatalf("caller cancellation invalidated accepted health: %v", err)
			}
			if err := g.probeHealth(ctx, false); err == nil || g.Ready(t.Context()) == nil {
				t.Fatal("supervisor deadline did not invalidate health")
			}
			if _, err := g.GetCapabilities(t.Context(), request); err != nil || g.Ready(t.Context()) != nil {
				t.Fatal("fresh capability observation did not restore readiness", err)
			}
		})
	}
}

func TestReadConcurrencyLimitsAndNoSequentialFloor(t *testing.T) {
	g, r, _ := transportFixture(t)
	if cap(g.channel.reads) != 8 || cap(g.channel.mutations) != 4 || cap(g.channel.streams) != 6 {
		t.Fatal("provider concurrency limits", cap(g.channel.reads), cap(g.channel.mutations), cap(g.channel.streams))
	}
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	for i := 0; i < 20; i++ {
		if _, err := g.GetCapabilities(ctx, &publicv1.GetCapabilitiesRequest{MinimumProtocolVersion: 1, MaximumProtocolVersion: 1}); err != nil {
			t.Fatal("per-key or global read delay retained", i, err)
		}
		<-r.requests
	}
}

func TestMissingExecutableUsesMinuteRetry(t *testing.T) {
	g := New(Config{})
	g.setFailure(errExecutableMissing)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	g.waitRetry = func(ctx context.Context, delay time.Duration) error {
		if delay != time.Minute {
			t.Fatal("missing executable retry delay", delay)
		}
		cancel()
		return ctx.Err()
	}
	if err := g.restart(ctx, func(context.Context) error { t.Fatal("canceled retry launched"); return nil }); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
