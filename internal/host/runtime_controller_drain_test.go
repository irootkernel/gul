package host

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/provider"
)

type adoptionDrainPort struct {
	*adoptionV2Port
	historyStarted, historyCancelled, historyRelease chan struct{}
	watchStarted, watchCancelled, watchRelease       chan struct{}
	histories, watches                               atomic.Int32
}

func (p *adoptionDrainPort) ListRunTimelineItems(ctx context.Context, q *pb.ListRunTimelineItemsRequest) (*pb.ListRunTimelineItemsResponse, error) {
	if p.histories.Add(1) == 1 {
		close(p.historyStarted)
		<-ctx.Done()
		close(p.historyCancelled)
		<-p.historyRelease
		return nil, ctx.Err()
	}
	return p.adoptionV2Port.ListRunTimelineItems(ctx, q)
}
func (p *adoptionDrainPort) WatchRunEvents(ctx context.Context, _ *pb.WatchRunEventsRequest) (provider.EventStreamV2, error) {
	if p.watches.Add(1) == 1 {
		close(p.watchStarted)
		return &adoptionDrainStream{ctx: ctx, cancelled: p.watchCancelled, release: p.watchRelease}, nil
	}
	return nil, errors.New("fixture stream disconnected")
}

type adoptionDrainStream struct {
	ctx                context.Context
	cancelled, release chan struct{}
}

func (s *adoptionDrainStream) Receive() (*pb.RunEventEnvelope, error) {
	<-s.ctx.Done()
	close(s.cancelled)
	<-s.release
	return nil, s.ctx.Err()
}
func (s *adoptionDrainStream) Close() error { return nil }
func awaitAdoptionSignal(t *testing.T, ch <-chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(8 * time.Second):
		t.Fatal("worker transition did not complete")
	}
}
func TestV2AdoptionStartedEngineDrainsBothWorkersAndResumesPreCASRefusal(t *testing.T) {
	r, db, base, b, selected, _ := adoptionV2Fixture(t)
	verificationRefusal := errors.New("injected verification refusal")
	base.verifyHook = func() error { return verificationRefusal }
	p := &adoptionDrainPort{adoptionV2Port: base, historyStarted: make(chan struct{}), historyCancelled: make(chan struct{}), historyRelease: make(chan struct{}), watchStarted: make(chan struct{}), watchCancelled: make(chan struct{}), watchRelease: make(chan struct{})}
	r.config.V2Port = p
	r.Reads.Provider, _ = provider.NewV2(p, nil)
	r.Reads.AttachV2(p, r.Reads.V2Store, r.Reads.Workspaces, r.Reads.Controllers, nil, r.Reads.ProvisioningFile)
	if _, err := r.Reads.SaveDraft(t.Context(), "owner", b.ID, 0, "competing draft"); err != nil {
		t.Fatal(err)
	}
	if err := r.Reads.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for _, ch := range []chan struct{}{p.historyRelease, p.watchRelease} {
			select {
			case <-ch:
			default:
				close(ch)
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := r.Reads.Stop(ctx); err != nil {
			t.Error(err)
		}
	})
	// Both workers are actually inside provider calls before replacement begins.
	awaitAdoptionSignal(t, p.historyStarted)
	awaitAdoptionSignal(t, p.watchStarted)
	done := make(chan error, 1)
	go func() { done <- r.AdoptControllerFromPicker(t.Context(), "owner", b.ID, selectedController(selected)) }()
	awaitAdoptionSignal(t, p.historyCancelled)
	awaitAdoptionSignal(t, p.watchCancelled)
	checkOld := func() {
		current, err := db.Presentation().Binding(t.Context(), "owner", b.ID)
		if err != nil || current.ControllerBindingID != b.ControllerBindingID {
			t.Fatal("binding changed before drain", current, err)
		}
		select {
		case err := <-done:
			t.Fatal("replacement returned before both workers stopped", err)
		default:
		}
	}
	checkOld()
	// A competing Submit must wait for the same adoption boundary. Its valid
	// local draft is later rejected by the fresh pending-Interaction guard.
	mutationStarted := make(chan struct{})
	mutationDone := make(chan error, 1)
	go func() {
		close(mutationStarted)
		_, err := r.Reads.Submit(t.Context(), "owner", b.ID, 1, "during-adoption", "")
		mutationDone <- err
	}()
	<-mutationStarted
	select {
	case err := <-mutationDone:
		t.Fatal("mutation escaped drain boundary", err)
	default:
	}
	close(p.watchRelease)
	checkOld() // History still holds its old binding.
	close(p.historyRelease)
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("verification refusal was accepted")
		}
	case <-time.After(8 * time.Second):
		t.Fatal("replacement failed to drain")
	}
	state, err := r.Reads.OperatorState(t.Context(), "owner", b.ID)
	var failure *provider.ReadFailure
	if !errors.As(err, &failure) || failure.Stage != provider.ReadVerifyController ||
		!errors.Is(err, verificationRefusal) || state.ControllerRefreshPending {
		t.Fatal("pre-CAS refusal stranded session or lost verification cause", state, err)
	}
	select {
	case err := <-mutationDone:
		if !errors.Is(err, engine.ErrConflict) {
			t.Fatal("competing mutation did not use resumed fresh guards", err)
		}
	case <-time.After(8 * time.Second):
		t.Fatal("competing mutation remained blocked")
	}
	// A fresh actor resumes observation on the unchanged binding.
	deadline := time.After(8 * time.Second)
	for p.watches.Load() < 2 {
		select {
		case <-deadline:
			t.Fatal("old binding observation did not resume")
		case <-time.After(10 * time.Millisecond):
		}
	}
}
