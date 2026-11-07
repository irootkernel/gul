package engine_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/provider"
	"github.com/rootkernel/gul/internal/session"
	"google.golang.org/protobuf/proto"
)

type fixtureOperatorAuthority struct{ e *engine.Engine }

func (a fixtureOperatorAuthority) Resolve(ctx context.Context, b session.Binding) (provider.Bound, error) {
	ws, err := a.e.Workspaces.Revalidate(ctx, b.SubjectID, b.WorkspaceID)
	if err != nil {
		return provider.Bound{}, err
	}
	carrier, _, err := a.e.Controllers.Resolve(ctx, b.SubjectID, b.ControllerBindingID)
	return provider.Bound{Binding: b, Workspace: ws, Carrier: carrier}, err
}

type progressReader struct {
	*provider.V2Adapter
	live atomic.Int32
}
type progressStream struct {
	ctx   context.Context
	done  chan struct{}
	once  sync.Once
	owner *progressReader
}

func (s *progressStream) Receive() (provider.Event, error) {
	select {
	case <-s.ctx.Done():
		return provider.Event{}, s.ctx.Err()
	case <-s.done:
		return provider.Event{}, errors.New("closed")
	}
}
func (s *progressStream) Close() error {
	s.once.Do(func() { close(s.done); s.owner.live.Add(-1) })
	return nil
}
func (p *progressReader) Watch(ctx context.Context, _ provider.Bound, _ string) (provider.Stream, error) {
	p.live.Add(1)
	return &progressStream{ctx: ctx, done: make(chan struct{}), owner: p}, nil
}
func TestV2StalledCloseReleasesStreamAndDiscoversNewInteraction(t *testing.T) {
	store, e, p, id, _ := lifecycleFixture(t)
	p.aggregate.CloseProgress = pb.SessionCloseProgress_SESSION_CLOSE_PROGRESS_SETTLING
	p.aggregate.CloseOperationId = proto.String("retained-close-operation")
	p.aggregate.CloseIntent = pb.SessionCloseIntent_SESSION_CLOSE_INTENT_COMPLETE
	p.aggregate.Lifecycle = pb.OrchestratedSessionLifecycle_ORCHESTRATED_SESSION_LIFECYCLE_COMPLETING
	p.aggregate.NonterminalSpawnCount = 1
	adapter, _ := provider.NewV2(p, nil)
	reader := &progressReader{V2Adapter: adapter}
	var clock atomic.Int64
	now := time.Now().UTC()
	clock.Store(now.UnixNano())
	e.Now = func() time.Time { return time.Unix(0, clock.Load()).UTC() }
	e.Attach(reader, fixtureOperatorAuthority{e})
	if err := e.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if err := e.Stop(ctx); err != nil {
			t.Error(err)
		}
	}()
	wait := func(budget time.Duration, condition func() bool) {
		t.Helper()
		until := time.Now().Add(budget)
		for time.Now().Before(until) {
			if condition() {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("condition did not converge within bound")
	}
	wait(time.Second, func() bool { return reader.live.Load() == 1 })
	initial, err := store.Engine().Get(t.Context(), "sub-1", id)
	if err != nil || initial.Snapshot.Attention || !initial.Snapshot.Closing {
		t.Fatal("premature settling attention", err)
	}
	// A later observation revision with the same phase/counters is not progress.
	p.guard.Lock()
	p.aggregate.AggregateRevision++
	p.aggregate.SourceRevision = p.aggregate.AggregateRevision
	p.guard.Unlock()
	clock.Store(now.Add(11 * time.Minute).UnixNano())
	e.Wake("sub-1", id)
	wait(2*time.Second, func() bool {
		s, err := store.Engine().Get(t.Context(), "sub-1", id)
		return err == nil && s.Snapshot.Attention && s.Snapshot.Closing && reader.live.Load() == 0
	})
	// No wake or live stream delivers this interaction. Bounded unary discovery
	// must observe it without waiting the former ten-minute idle interval.
	p.guard.Lock()
	p.pending = true
	p.run.PendingInteractionCount = 1
	p.aggregate.PendingApprovalCount = 1
	p.guard.Unlock()
	start := time.Now()
	wait(10*time.Second, func() bool {
		s, err := e.Get(t.Context(), "sub-1", id)
		return err == nil && s.Snapshot.Pending == 1 && len(s.Snapshot.Cards) == 1
	})
	if time.Since(start) > 10*time.Second {
		t.Fatal("stalled session hid a new interaction")
	}
	current, err := store.Engine().Get(t.Context(), "sub-1", id)
	if err != nil || current.Snapshot.Attention || !current.Snapshot.Closing {
		t.Fatal("meaningful progress failed to reset attention", err)
	}
}
