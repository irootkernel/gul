package engine_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"connectrpc.com/connect"
	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/storage"
)

type failedAttemptLookup struct {
	storage.EngineRepository
	failure error
}

func (r failedAttemptLookup) GetCreationAttempt(context.Context, string, string) (engine.CreationAttempt, error) {
	return engine.CreationAttempt{}, r.failure
}
func (r failedAttemptLookup) GetSubmitAttemptByClientID(context.Context, string, string, string) (engine.SubmitAttempt, error) {
	return engine.SubmitAttempt{}, r.failure
}

func TestAttemptLookupFailureCannotBecomeNewWork(t *testing.T) {
	for _, failure := range []error{errors.New("private persistence failure"), context.Canceled} {
		t.Run(failure.Error(), func(t *testing.T) {
			t.Run("create", func(t *testing.T) {
				store, e, p, _, controllers, _, _ := newV2EngineHarness(t)
				e.Repo = failedAttemptLookup{store.Engine(), failure}
				p.startRunFn = func(context.Context, *pb.StartRunRequest) (*pb.StartRunResponse, error) {
					return nil, errors.New("must not dispatch")
				}
				_, err := e.CreateSession(t.Context(), "sub-1", engine.CreateSessionInput{WorkspaceID: "ws-local-1", Mode: "can_edit", ClientAttemptID: "lookup-failure", InitialPrompt: "retained initial draft"})
				if !errors.Is(err, failure) || len(p.startRequests) != 0 || controllers.seq != 0 {
					t.Fatal("lookup error became absent creation", err, len(p.startRequests), controllers.seq)
				}
				attempts, err := store.Engine().ListOpenCreations(t.Context(), "sub-1")
				if err != nil || len(attempts) != 0 {
					t.Fatal("failed read created attempt", attempts, err)
				}
			})
			t.Run("submit", func(t *testing.T) {
				store, e, p, _, _, _, _ := newV2EngineHarness(t)
				created := bindEdgeSession(t, e, p)
				id := created.Session.ID
				draft, err := e.SaveDraft(t.Context(), "sub-1", id, 0, "keep newer draft")
				if err != nil {
					t.Fatal(err)
				}
				e.Repo = failedAttemptLookup{store.Engine(), failure}
				before := len(p.submitRequests)
				_, err = e.Submit(t.Context(), "sub-1", id, draft.Revision, "lookup-failure", "")
				if !errors.Is(err, failure) || len(p.submitRequests) != before {
					t.Fatal("lookup error became absent Submit", err, len(p.submitRequests))
				}
				got, err := e.GetDraft(t.Context(), "sub-1", id)
				if err != nil || got.Content != draft.Content || got.Revision != draft.Revision {
					t.Fatal("failed read changed draft", got, err)
				}
			})
		})
	}
}

func TestSubmitTurnPostAcceptanceLookupRetriesTransientErrors(t *testing.T) {
	t.Run("recovers on third attempt", func(t *testing.T) {
		_, e, p, _, _, _, _ := newV2EngineHarness(t)
		created := bindEdgeSession(t, e, p)
		id := created.Session.ID
		draft, err := e.SaveDraft(t.Context(), "sub-1", id, 0, "retry lookup message")
		if err != nil {
			t.Fatal(err)
		}
		p.submitTurnFn = func(_ context.Context, req *pb.SubmitTurnRequest) (*pb.SubmitTurnAccepted, error) {
			return &pb.SubmitTurnAccepted{
				AcceptedTurn: &pb.TurnProjection{
					TurnId: "turn-retry-ok",
					RunId:  req.GetRun().GetRunId(),
				},
			}, nil
		}
		calls := 0
		p.lookupOpFn = func(_ context.Context, req *pb.LookupOperationRequest) (*pb.LookupOperationResponse, error) {
			calls++
			if calls < 3 {
				return nil, connect.NewError(connect.CodeUnavailable, errors.New("transient lookup blip"))
			}
			runID := req.GetOperation().GetCallerScope().GetRunId()
			turnID := "turn-retry-ok"
			return &pb.LookupOperationResponse{
				Result: &pb.LookupOperationResponse_Accepted{
					Accepted: &pb.AcceptedOperation{
						CurrentOutcome: pb.OperationOutcome_OPERATION_OUTCOME_RUNNING,
						Receipt: &pb.OperationReceipt{
							Operation:           req.GetOperation(),
							ReceiptId:           "receipt-retry-ok",
							AcceptedInputDigest: "sha256:" + strings.Repeat("b", 64),
							Effect:              pb.EffectState_EFFECT_STATE_ACCEPTED,
							Subjects:            &pb.SubjectIdentities{RunId: &runID, TurnId: &turnID},
						},
					},
				},
			}, nil
		}
		res, err := e.Submit(t.Context(), "sub-1", id, draft.Revision, "retry-ok", "")
		if err != nil || res.Attempt.State != "accepted" || res.Attempt.AcceptedTurnID != "turn-retry-ok" || calls != 3 {
			t.Fatalf("transient post-submit lookup did not recover: %+v calls=%d err=%v", res.Attempt, calls, err)
		}
	})

	t.Run("records unknown after exhausting retries", func(t *testing.T) {
		_, e, p, _, _, _, _ := newV2EngineHarness(t)
		created := bindEdgeSession(t, e, p)
		id := created.Session.ID
		draft, err := e.SaveDraft(t.Context(), "sub-1", id, 0, "exhaust lookup message")
		if err != nil {
			t.Fatal(err)
		}
		p.submitTurnFn = func(_ context.Context, req *pb.SubmitTurnRequest) (*pb.SubmitTurnAccepted, error) {
			return &pb.SubmitTurnAccepted{
				AcceptedTurn: &pb.TurnProjection{
					TurnId: "turn-retry-exhaust",
					RunId:  req.GetRun().GetRunId(),
				},
			}, nil
		}
		calls := 0
		p.lookupOpFn = func(_ context.Context, _ *pb.LookupOperationRequest) (*pb.LookupOperationResponse, error) {
			calls++
			return nil, connect.NewError(connect.CodeUnavailable, errors.New("persistent outage"))
		}
		res, err := e.Submit(t.Context(), "sub-1", id, draft.Revision, "retry-exhaust", "")
		if err != nil || res.Attempt.State != "unknown" || calls != 3 {
			t.Fatalf("expected 3 attempts and unknown state: %+v calls=%d err=%v", res.Attempt, calls, err)
		}
	})
}
