package engine_test

import (
	"context"
	"errors"
	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"github.com/rootkernel/gul/internal/engine"
	"google.golang.org/protobuf/proto"
	"testing"
)

func TestV2H3AcceptedResolutionAllowsNextInteractionBeforeTurnEnds(t *testing.T) {
	_, e, p, id, _, in := interactionFixture(t, false)
	p.resolve = func(q *pb.ResolveInteractionRequest) (*pb.ResolveInteractionResponse, error) {
		if q.InteractionId == "input-1" {
			p.card.Summary.Status = pb.InteractionStatus_INTERACTION_STATUS_RESOLVED
			p.run.PendingInteractionCount = 0
			return nil, errors.New("lost response")
		}
		return &pb.ResolveInteractionResponse{InteractionId: q.InteractionId, Status: pb.InteractionStatus_INTERACTION_STATUS_RESOLVED, ResolutionReceipt: "next-receipt"}, nil
	}
	p.lookupOpFn = func(_ context.Context, q *pb.LookupOperationRequest) (*pb.LookupOperationResponse, error) {
		r := acceptedLookup(q.Operation, "edge-run", "turn-active")
		r.GetAccepted().Receipt.Subjects.InteractionId = proto.String("input-1")
		// Fixed H3 public_resolution::lookup: accepted response, Turn not terminal.
		r.GetAccepted().CurrentOutcome = pb.OperationOutcome_OPERATION_OUTCOME_UNKNOWN
		return r, nil
	}
	first, err := e.ResolveInteraction(t.Context(), "sub-1", id, in)
	if err != nil || first.Attempt.ReceiptID == "" {
		t.Fatal("fixture did not establish original acceptance", first.Attempt, err)
	}
	p.card.Summary.InteractionId = "input-2"
	p.card.Summary.Status = pb.InteractionStatus_INTERACTION_STATUS_PENDING
	p.run.PendingInteractionCount = 1
	p.run.Stamp.InteractionStateRevision++
	p.card.Stamp = proto.Clone(p.run.Stamp).(*pb.ProjectionStamp)
	state, err := e.OperatorState(t.Context(), "sub-1", id)
	if err != nil || !state.CanResolve {
		t.Fatalf("accepted H3 response locks next interaction in same nonterminal Turn: state=%+v first=%s/%s err=%v", state, first.Attempt.State, first.Attempt.Substate, err)
	}
	next := engine.ResolveInteractionInput{ClientAttemptID: "next-answer", InteractionID: "input-2", ExpectedInteractionRevision: 5, ExpectedRunRevision: 7, ExpectedTurnID: "turn-active", ExpectedThreadGeneration: 2, Decision: "answer", Answers: []engine.QuestionAnswerInput{{QuestionID: "q", Answers: []string{"next-safe"}}}}
	got, err := e.ResolveInteraction(t.Context(), "sub-1", id, next)
	if err != nil || got.Attempt.State != "accepted" || len(p.requests) != 2 || p.run.GetActiveTurn().GetTurnId() != "turn-active" {
		t.Fatal("next request could not progress before Turn terminal", got.Attempt, err, len(p.requests))
	}
}
