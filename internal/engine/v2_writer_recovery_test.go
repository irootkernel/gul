package engine_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"

	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"github.com/rootkernel/gul/internal/engine"
	"google.golang.org/protobuf/proto"
)

func TestV2WriterReleaseDifferentRequestKeysStillDispatchOnce(t *testing.T) {
	_, e, p, id, _ := releaseFixture(t)
	var wg sync.WaitGroup
	for n := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = e.ReleaseWriter(t.Context(), "sub-1", id, fmt.Sprintf("release-%d", n), true)
		}()
	}
	wg.Wait()
	if p.releases.Load() != 1 {
		t.Fatal("different client keys replayed tokenless release", p.releases.Load())
	}
}
func TestV2WriterReleaseUnknownPreservesFreshGuardedActions(t *testing.T) {
	for _, action := range []string{"close", "submit", "interaction"} {
		t.Run(action, func(t *testing.T) {
			store, e, p, id, _ := releaseFixture(t)
			released, err := e.ReleaseWriter(t.Context(), "sub-1", id, "release", true)
			if err != nil || released.Status != "unknown" {
				t.Fatal(released, err)
			}
			state, err := e.OperatorState(t.Context(), "sub-1", id)
			if err != nil || !state.ReleaseOutcomeUnknown || state.OutcomeUnknown || !state.CanClose || !state.CanResolve || state.CanReleaseWriter {
				t.Fatal("release uncertainty blocked independent actions", state, err)
			}
			switch action {
			case "close":
				out, err := e.Close(t.Context(), "sub-1", id, "fresh-close", true, false)
				if err != nil || p.closeCalls != 1 || out.Status != "in_progress" {
					t.Fatal("fresh guarded Close blocked", out, err)
				}
			case "submit":
				draft, err := e.SaveDraft(t.Context(), "sub-1", id, 0, "independent next prompt")
				if err != nil {
					t.Fatal(err)
				}
				p.submitTurnFn = func(context.Context, *pb.SubmitTurnRequest) (*pb.SubmitTurnAccepted, error) {
					return nil, errors.New("fixture lost Submit response")
				}
				out, err := e.Submit(t.Context(), "sub-1", id, draft.Revision, "fresh-submit", "")
				if err != nil || len(p.submitRequests) != 1 || out.Attempt.State != "unknown" {
					t.Fatal("fresh guarded Submit blocked", out, err)
				}
			case "interaction":
				p.run.ActiveTurn = &pb.TurnProjection{TurnId: "turn-active"}
				p.run.Lifecycle = pb.RunLifecycle_RUN_LIFECYCLE_RUNNING
				p.run.PendingInteractionCount = 1
				p.card.Stamp = proto.Clone(p.run.Stamp).(*pb.ProjectionStamp)
				p.pending = true
				p.resolve = func(*pb.ResolveInteractionRequest) (*pb.ResolveInteractionResponse, error) {
					return nil, errors.New("fixture lost answer response")
				}
				if _, err := e.InteractionCard(t.Context(), "sub-1", id, "input-1"); err != nil {
					t.Fatal("fresh answer card", err)
				}
				out, err := e.ResolveInteraction(t.Context(), "sub-1", id, interactionInput())
				if err != nil || len(p.requests) != 1 || out.Attempt.State != "unknown" {
					t.Fatal("fresh guarded answer blocked", out, err)
				}
			}
			old, err := store.Attempts().Mutation(t.Context(), released.AttemptID)
			if err != nil || old.State != "outcome_unknown" || p.releases.Load() != 1 {
				t.Fatal("independent action retired or replayed release", old, err)
			}
		})
	}
}
func interactionInput() engine.ResolveInteractionInput {
	return engine.ResolveInteractionInput{ClientAttemptID: "fresh-answer", InteractionID: "input-1", ExpectedInteractionRevision: 4, ExpectedRunRevision: 7, ExpectedTurnID: "turn-active", ExpectedThreadGeneration: 2, Decision: "answer", Answers: []engine.QuestionAnswerInput{{QuestionID: "q", Answers: []string{"answer"}}}}
}
func TestV2WriterReleaseOldRevisionsCannotSettleAndConcurrentSettlementIsIdempotent(t *testing.T) {
	store, e, p, id, _ := releaseFixture(t)
	first, err := e.ReleaseWriter(t.Context(), "sub-1", id, "release", true)
	if err != nil {
		t.Fatal(err)
	}
	p.run.WriterAuthority.State = pb.WriterAuthorityState_WRITER_AUTHORITY_STATE_NONE
	p.writer.AuthorityState = pb.WriterAuthorityState_WRITER_AUTHORITY_STATE_NONE
	p.writer.OwnerRunId = nil
	// A fresh NONE projection with no newer Writer revision cannot retire the original.
	p.writer.Stamp = &pb.ProjectionStamp{WriterStateRevision: 5}
	if _, err = e.OperatorState(t.Context(), "sub-1", id); err != nil {
		t.Fatal(err)
	}
	old, err := store.Attempts().Mutation(t.Context(), first.AttemptID)
	if err != nil || old.State != "outcome_unknown" {
		t.Fatal("non-newer revision settled uncertainty", old, err)
	}
	// Concurrent current observations may legitimately carry different newer revisions.
	p.writer.StateRevision = 6
	p.writer.Stamp.WriterStateRevision = 6
	p.run.Stamp.WriterStateRevision = 6
	var wg sync.WaitGroup
	for _, revision := range []string{"writer_state:6", "writer_state:7"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := store.Engine().FinishV2Release(t.Context(), first.AttemptID, revision); err != nil {
				t.Error("concurrent settlement produced read conflict", err)
			}
		}()
	}
	wg.Wait()
	settled, err := store.Attempts().Mutation(t.Context(), first.AttemptID)
	if err != nil || settled.State != "resolved" || settled.OutcomeRef == "" {
		t.Fatal(settled, err)
	}
	if err = store.Engine().FinishV2Release(t.Context(), first.AttemptID, "writer_state:8"); err != nil {
		t.Fatal(err)
	}
	again, err := store.Attempts().Mutation(t.Context(), first.AttemptID)
	if err != nil || again.OutcomeRef != settled.OutcomeRef {
		t.Fatal("idempotent completion rewrote original observation", again, err)
	}
}
