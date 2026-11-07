package engine_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/provider"
	"google.golang.org/protobuf/proto"
)

type deadlineHistoryPort struct {
	*lifecyclePort
	historyCalls int
}

func (p *deadlineHistoryPort) ListRunTimelineItems(ctx context.Context, _ *pb.ListRunTimelineItemsRequest) (*pb.ListRunTimelineItemsResponse, error) {
	p.historyCalls++
	<-ctx.Done()
	return nil, ctx.Err()
}
func (p *deadlineHistoryPort) GetArtifact(ctx context.Context, _ *pb.GetArtifactRequest) (*pb.GetArtifactResponse, error) {
	p.historyCalls++
	<-ctx.Done()
	return nil, ctx.Err()
}
func TestV2OperatorAndCloseIgnoreDeadlineExhaustingHistory(t *testing.T) {
	store, e, base, id, _ := lifecycleFixture(t)
	p := &deadlineHistoryPort{lifecyclePort: base}
	e.AttachV2(p, e.V2Store, e.Workspaces, e.Controllers, nil, e.ProvisioningFile)
	state, err := e.OperatorState(t.Context(), "sub-1", id)
	if err != nil || !state.CanClose || !state.CanResolve || p.historyCalls != 0 {
		t.Fatal("history withheld fresh controls", state, err, p.historyCalls)
	}
	out, err := e.Close(t.Context(), "sub-1", id, "history-close", true, false)
	if err != nil || out.Status != "in_progress" || p.historyCalls != 0 {
		t.Fatal("history withheld retained close", out, err, p.historyCalls)
	}
	p.run.Lifecycle = pb.RunLifecycle_RUN_LIFECYCLE_CLOSED
	p.run.WriterAuthority.State = pb.WriterAuthorityState_WRITER_AUTHORITY_STATE_NONE
	p.aggregate.Lifecycle = pb.OrchestratedSessionLifecycle_ORCHESTRATED_SESSION_LIFECYCLE_COMPLETED
	p.aggregate.CloseProgress = pb.SessionCloseProgress_SESSION_CLOSE_PROGRESS_COMPLETED
	if err = e.ObserveSessionActions(t.Context(), "sub-1", id); err != nil {
		t.Fatal(err)
	}
	local, err := store.Engine().Get(t.Context(), "sub-1", id)
	if err != nil || !local.Snapshot.Closed || p.historyCalls != 0 {
		t.Fatal("history prevented terminal commit", local.Snapshot, err, p.historyCalls)
	}
	// The poison is real: an explicitly requested history page exhausts its own budget.
	binding, _ := store.Engine().Binding(t.Context(), "sub-1", id)
	workspace, _ := e.Workspaces.Revalidate(t.Context(), "sub-1", binding.WorkspaceID)
	carrier, _, _ := e.Controllers.Resolve(t.Context(), "sub-1", binding.ControllerBindingID)
	adapter, _ := provider.NewV2(p, nil)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
	defer cancel()
	if _, err = adapter.LatestTimeline(ctx, provider.Bound{Binding: binding, Workspace: workspace, Carrier: carrier}); !errors.Is(err, context.DeadlineExceeded) || p.historyCalls != 1 {
		t.Fatal("history poison not exercised independently", err, p.historyCalls)
	}
}
func TestV2InteractionEndpointMatchesClosingAndRecoveryGuard(t *testing.T) {
	for _, mode := range []string{"closing", "repair", "recover", "reconcile"} {
		t.Run(mode, func(t *testing.T) {
			_, e, p, id, _ := lifecycleFixture(t)
			p.pending = true
			p.run.PendingInteractionCount = 1
			p.run.ActiveTurn = &pb.TurnProjection{TurnId: "turn-active"}
			switch mode {
			case "closing":
				p.aggregate.CloseProgress = pb.SessionCloseProgress_SESSION_CLOSE_PROGRESS_SETTLING
			case "repair":
				p.aggregate.RequiredAction = pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_OPERATOR_REPAIR
			case "recover":
				p.run.Recovery.State = pb.RecoveryState_RECOVERY_STATE_REQUIRED
				p.run.Recovery.RequiredAction = pb.RecoveryAction_RECOVERY_ACTION_RECOVER_RUN
			case "reconcile":
				p.aggregate.RequiredAction = pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_RECONCILE_RUN
			}
			p.aggregate.PendingApprovalCount = 1
			state, err := e.OperatorState(t.Context(), "sub-1", id)
			if err != nil || state.CanResolve {
				t.Fatal("button guard", state, err)
			}
			in := engine.ResolveInteractionInput{ClientAttemptID: "guard", InteractionID: "input-1", ExpectedInteractionRevision: 4, ExpectedRunRevision: 7, ExpectedTurnID: "turn-active", ExpectedThreadGeneration: 2, Decision: "answer", Answers: []engine.QuestionAnswerInput{{QuestionID: "q", Answers: []string{"value"}}}}
			if _, err = e.ResolveInteraction(t.Context(), "sub-1", id, in); !errors.Is(err, engine.ErrConflict) || len(p.requests) != 0 {
				t.Fatal("endpoint diverged from button", err, len(p.requests))
			}
		})
	}
}
func TestV2InteractionLookupPreservesDistinctTerminalOutcomes(t *testing.T) {
	cases := map[pb.OperationOutcome]string{pb.OperationOutcome_OPERATION_OUTCOME_COMPLETED: "accepted", pb.OperationOutcome_OPERATION_OUTCOME_FAILED: "provider_failed", pb.OperationOutcome_OPERATION_OUTCOME_EXPIRED: "expired", pb.OperationOutcome_OPERATION_OUTCOME_CANCELLED: "cancelled"}
	for outcome, want := range cases {
		t.Run(want, func(t *testing.T) {
			_, e, p, id, _, in := interactionFixture(t, false)
			p.resolve = func(*pb.ResolveInteractionRequest) (*pb.ResolveInteractionResponse, error) {
				return nil, errors.New("lost")
			}
			p.lookupOpFn = func(_ context.Context, q *pb.LookupOperationRequest) (*pb.LookupOperationResponse, error) {
				result := acceptedLookup(q.Operation, "edge-run", "turn-active")
				accepted := result.GetAccepted()
				accepted.CurrentOutcome = outcome
				accepted.Receipt.Subjects.InteractionId = proto.String("input-1")
				return result, nil
			}
			out, err := e.ResolveInteraction(t.Context(), "sub-1", id, in)
			if err != nil || out.Attempt.State != "accepted" || out.Attempt.ResolutionReason != want || out.Attempt.ReceiptID == "" || len(p.requests) != 1 {
				t.Fatal("terminal outcome collapsed", out.Attempt, err)
			}
		})
	}
}

func TestV2InteractionProviderCannotRaiseLocalResponseCap(t *testing.T) {
	overhead := len(`{"answers":{"q":{"answers":[""]}}}`)
	for _, delta := range []int{-1, 0, 1} {
		t.Run(fmt.Sprint(delta), func(t *testing.T) {
			_, e, p, id, _, in := interactionFixture(t, false)
			p.responseLimit = 128 << 10
			in.Answers[0].Answers = []string{strings.Repeat("x", 65536-overhead+delta)}
			out, err := e.ResolveInteraction(t.Context(), "sub-1", id, in)
			if delta > 0 {
				if !errors.Is(err, engine.ErrInvalid) || len(p.requests) != 0 {
					t.Fatal("provider raised local response cap", err, len(p.requests))
				}
			} else if err != nil || out.Attempt.State != "accepted" || len(p.requests) != 1 {
				t.Fatal("local boundary refused", delta, err)
			}
		})
	}
}
func TestV2InteractionAcceptedReceiptWrongTurnRemainsUnknown(t *testing.T) {
	_, e, p, id, _, in := interactionFixture(t, false)
	p.resolve = func(*pb.ResolveInteractionRequest) (*pb.ResolveInteractionResponse, error) {
		return nil, errors.New("lost")
	}
	p.lookupOpFn = func(_ context.Context, q *pb.LookupOperationRequest) (*pb.LookupOperationResponse, error) {
		result := acceptedLookup(q.Operation, "edge-run", "different-turn")
		result.GetAccepted().Receipt.Subjects.InteractionId = proto.String("input-1")
		return result, nil
	}
	out, err := e.ResolveInteraction(t.Context(), "sub-1", id, in)
	if err != nil || out.Attempt.State != "unknown" || out.Attempt.ReceiptID != "" || len(p.requests) != 1 {
		t.Fatal("wrong Turn acceptance promoted", out.Attempt, err)
	}
}

func TestV2InteractionAcceptedReceiptSettlesAnswerWithoutCompletingTurnOrReplaying(t *testing.T) {
	for _, outcome := range []pb.OperationOutcome{pb.OperationOutcome_OPERATION_OUTCOME_PENDING, pb.OperationOutcome_OPERATION_OUTCOME_RUNNING, pb.OperationOutcome_OPERATION_OUTCOME_UNKNOWN} {
		for _, secret := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/%t", outcome, secret), func(t *testing.T) {
				store, e, p, id, _, in := interactionFixture(t, secret)
				p.resolve = func(*pb.ResolveInteractionRequest) (*pb.ResolveInteractionResponse, error) {
					p.card.Summary.Status = pb.InteractionStatus_INTERACTION_STATUS_RESOLVED
					p.run.PendingInteractionCount = 0
					return nil, errors.New("lost")
				}
				accepted := func(_ context.Context, q *pb.LookupOperationRequest) (*pb.LookupOperationResponse, error) {
					result := acceptedLookup(q.Operation, "edge-run", "turn-active")
					result.GetAccepted().Receipt.Subjects.InteractionId = proto.String("input-1")
					result.GetAccepted().CurrentOutcome = outcome
					return result, nil
				}
				p.lookupOpFn = accepted
				out, err := e.ResolveInteraction(t.Context(), "sub-1", id, in)
				check := func(out engine.ResolveInteractionResult, err error) {
					t.Helper()
					if err != nil || out.Attempt.State != "accepted" || out.Attempt.ReceiptID == "" || out.Attempt.ResolutionReason != "accepted" || out.Attempt.LookupProof != "" || out.Attempt.RetryAllowed || out.Attempt.ReentryRequired || out.Attempt.MemoryAnswerAvailable || len(p.requests) != 1 {
						t.Fatal("accepted receipt lost its acceptance or became replayable", out.Attempt, err, len(p.requests))
					}
				}
				check(out, err)
				saved, err := store.Engine().GetInteractionAttempt(t.Context(), "sub-1", id, out.Attempt.AttemptID)
				if err != nil || saved.State != "accepted" || saved.ReceiptID != out.Attempt.ReceiptID {
					t.Fatal("accepted receipt not durable", saved, err)
				}
				for _, later := range []string{"absent", "lookup-error", "changed-receipt", "retry-permitted"} {
					p.lookupOpFn = func(ctx context.Context, q *pb.LookupOperationRequest) (*pb.LookupOperationResponse, error) {
						switch later {
						case "absent":
							return &pb.LookupOperationResponse{Result: &pb.LookupOperationResponse_Absent{Absent: &pb.AbsentOperation{Operation: q.Operation, RetainedNamespaceFence: "fence", CompleteAuthoritativeLookup: true}}}, nil
						case "lookup-error":
							return nil, errors.New("unavailable")
						case "retry-permitted":
							return &pb.LookupOperationResponse{Result: &pb.LookupOperationResponse_NotAccepted{NotAccepted: &pb.NotAcceptedOperation{Operation: q.Operation, InputDigest: "sha256:" + strings.Repeat("a", 64), DefinitiveRefusalCode: "RUN_STATE_CONFLICT", OriginalKeyRetryPermitted: true}}}, nil
						default:
							r, err := accepted(ctx, q)
							r.GetAccepted().Receipt.ReceiptId = "different-receipt"
							return r, err
						}
					}
					recovered, err := e.RecoverInteraction(t.Context(), "sub-1", id, out.Attempt.AttemptID, "CHECK_STATUS", engine.ResolveInteractionInput{})
					check(recovered, err)
					retried, err := e.RecoverInteraction(t.Context(), "sub-1", id, out.Attempt.AttemptID, "RETRY_SAME_KEY", engine.ResolveInteractionInput{})
					check(retried, err)
				}
				p.lookupOpFn = func(ctx context.Context, q *pb.LookupOperationRequest) (*pb.LookupOperationResponse, error) {
					r, err := accepted(ctx, q)
					r.GetAccepted().CurrentOutcome = pb.OperationOutcome_OPERATION_OUTCOME_COMPLETED
					return r, err
				}
				done, err := e.RecoverInteraction(t.Context(), "sub-1", id, out.Attempt.AttemptID, "CHECK_STATUS", engine.ResolveInteractionInput{})
				if err != nil || done.Attempt.State != "accepted" || done.Attempt.ResolutionReason != "accepted" || done.Attempt.ReceiptID != out.Attempt.ReceiptID || len(p.requests) != 1 {
					t.Fatal("own completion lost its identity", done.Attempt, err)
				}
			})
		}
	}
}

func TestV2TokenlessFreshTurnUsesDistinctRequestAfterAcknowledgement(t *testing.T) {
	_, e, p, id, _ := lifecycleFixture(t)
	p.run.ActiveTurn = &pb.TurnProjection{TurnId: "turn-A"}
	first, err := e.Interrupt(t.Context(), "sub-1", id, "intent-A", true)
	if err != nil || first.Status != "requested" {
		t.Fatal(first, err)
	}
	p.run.ActiveTurn = &pb.TurnProjection{TurnId: "turn-B"}
	p.run.StateRevision++
	p.run.Stamp.RunStateRevision = p.run.StateRevision
	p.run.EventCursor = "8"
	p.run.Stamp.CapturedHeadCursor = "8"
	state, err := e.OperatorState(t.Context(), "sub-1", id)
	if err != nil || state.TurnID != "turn-B" || !state.CanInterrupt {
		t.Fatal("new turn unavailable", state, err)
	}
	second, err := e.Interrupt(t.Context(), "sub-1", id, "intent-B", true)
	if err != nil || second.Status != "requested" || second.AttemptID == first.AttemptID || p.interruptCalls != 2 {
		t.Fatal("fresh intent suppressed", first, second, err, p.interruptCalls)
	}
	duplicate, err := e.Interrupt(t.Context(), "sub-1", id, "intent-A", true)
	if err != nil || duplicate.AttemptID != first.AttemptID || p.interruptCalls != 2 {
		t.Fatal("old intent replayed", duplicate, err)
	}
}
