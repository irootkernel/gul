package engine_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect"
	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/provider"
	"github.com/rootkernel/gul/internal/storage"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func assertEngineDeadline(t *testing.T, ctx context.Context, want time.Duration) {
	t.Helper()
	deadline, ok := ctx.Deadline()
	remaining := time.Until(deadline)
	if !ok || remaining < want-2*time.Second || remaining > want {
		t.Errorf("engine RPC deadline=%v, present=%v, want=%v", remaining, ok, want)
	}
}

type lifecyclePort struct {
	t *testing.T
	*interactionPort
	aggregate                                                *pb.OrchestratedSessionProjection
	interruptCalls, closeCalls, recoverCalls, reconcileCalls int
	lose                                                     bool
	busy                                                     bool
	badCaps                                                  bool
	writerOwner                                              string
	pending                                                  bool
	terminalTurn                                             string
}

func (p *lifecyclePort) GetCapabilities(context.Context, *pb.GetCapabilitiesRequest) (*pb.GetCapabilitiesResponse, error) {
	descriptor := provider.H1Descriptor
	if p.badCaps {
		descriptor = "wrong-build"
	}
	caps, err := p.interactionPort.GetCapabilities(context.Background(), nil)
	caps.DescriptorSha256 = descriptor
	return caps, err
}
func (p *lifecyclePort) GetOrchestratedSession(context.Context, *pb.GetOrchestratedSessionRequest) (*pb.GetOrchestratedSessionResponse, error) {
	p.guard.Lock()
	defer p.guard.Unlock()
	return &pb.GetOrchestratedSessionResponse{Session: proto.Clone(p.aggregate).(*pb.OrchestratedSessionProjection)}, nil
}
func (p *lifecyclePort) GetWorkspaceWriterStatus(context.Context, *pb.GetWorkspaceWriterStatusRequest) (*pb.GetWorkspaceWriterStatusResponse, error) {
	writer := &pb.WriterState{WorkspaceId: "ws-prov-1", AuthorityState: pb.WriterAuthorityState_WRITER_AUTHORITY_STATE_NONE, Stamp: &pb.ProjectionStamp{}}
	if p.writerOwner != "" {
		writer.OwnerRunId = proto.String(p.writerOwner)
		writer.AuthorityState = pb.WriterAuthorityState_WRITER_AUTHORITY_STATE_ACTIVE
		writer.WriterGeneration = 1
		writer.StateRevision = 1
		writer.Stamp = &pb.ProjectionStamp{CapturedHeadCursor: "7", RunStateRevision: 7, WriterStateRevision: 1}
	}
	return &pb.GetWorkspaceWriterStatusResponse{Writer: writer}, nil
}
func (p *lifecyclePort) ListPendingInteractions(context.Context, *pb.ListPendingInteractionsRequest) (*pb.ListPendingInteractionsResponse, error) {
	p.guard.Lock()
	defer p.guard.Unlock()
	out := &pb.ListPendingInteractionsResponse{Stamp: proto.Clone(p.run.Stamp).(*pb.ProjectionStamp)}
	if p.pending {
		out.Items = []*pb.InteractionSummary{proto.Clone(p.card.Summary).(*pb.InteractionSummary)}
	}
	return out, nil
}
func (p *lifecyclePort) ListRunTimelineItems(context.Context, *pb.ListRunTimelineItemsRequest) (*pb.ListRunTimelineItemsResponse, error) {
	page := &pb.ListRunTimelineItemsResponse{CapturedHeadCursor: p.run.EventCursor, CompletePage: true}
	if p.terminalTurn != "" {
		page.Items = []*pb.TimelineItem{{Type: pb.TimelineItemType_TIMELINE_ITEM_TYPE_TURN_TERMINAL, RunId: "edge-run", TurnId: p.terminalTurn, Cursor: "8", OccurredAt: timestamppb.Now(), Status: pb.TimelineItemStatus_TIMELINE_ITEM_STATUS_INTERRUPTED.Enum()}}
	}
	for range 4 {
		page.EncodedByteLength = uint32(proto.Size(page))
	}
	return page, nil
}
func (p *lifecyclePort) InterruptTurn(ctx context.Context, _ *pb.InterruptTurnRequest) (*pb.RunMutationResponse, error) {
	assertEngineDeadline(p.t, ctx, 10*time.Second)
	p.interruptCalls++
	if p.lose {
		return nil, errors.New("lost tokenless response")
	}
	return &pb.RunMutationResponse{Run: proto.Clone(p.run).(*pb.RunProjection)}, nil
}
func (p *lifecyclePort) CloseRun(ctx context.Context, _ *pb.CloseRunRequest) (*pb.RunMutationResponse, error) {
	assertEngineDeadline(p.t, ctx, 10*time.Second)
	p.closeCalls++
	p.aggregate.CloseOperationId = proto.String("close-operation-1")
	p.aggregate.CloseProgress = pb.SessionCloseProgress_SESSION_CLOSE_PROGRESS_SETTLING
	p.aggregate.CloseIntent = pb.SessionCloseIntent_SESSION_CLOSE_INTENT_COMPLETE
	p.aggregate.Lifecycle = pb.OrchestratedSessionLifecycle_ORCHESTRATED_SESSION_LIFECYCLE_COMPLETING
	if p.busy {
		e := connect.NewError(connect.CodeFailedPrecondition, errors.New("private close detail"))
		d, _ := connect.NewErrorDetail(&pb.DolgoraeErrorDetail{DetailVersion: 2, DolgoraeErrorCode: "SESSION_CLOSE_IN_PROGRESS", OperationKind: pb.OperationKind_OPERATION_KIND_CLOSE_RUN, Classification: pb.FailureClassification_FAILURE_CLASSIFICATION_RECOVERY_NEEDED, Effect: pb.EffectState_EFFECT_STATE_UNRESOLVED, Action: pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_REFRESH_SNAPSHOT})
		e.AddDetail(d)
		return nil, e
	}
	if p.lose {
		return nil, errors.New("lost close response")
	}
	return &pb.RunMutationResponse{Run: proto.Clone(p.run).(*pb.RunProjection)}, nil
}
func (p *lifecyclePort) RecoverRun(ctx context.Context, _ *pb.RecoverRunRequest) (*pb.RunMutationResponse, error) {
	assertEngineDeadline(p.t, ctx, 60*time.Second)
	p.recoverCalls++
	return nil, errors.New("lost recovery")
}
func (p *lifecyclePort) ReconcileRun(ctx context.Context, _ *pb.ReconcileRunRequest) (*pb.RunMutationResponse, error) {
	assertEngineDeadline(p.t, ctx, 60*time.Second)
	p.reconcileCalls++
	return nil, errors.New("lost reconciliation")
}
func lifecycleFixture(t *testing.T) (*storage.Store, *engine.Engine, *lifecyclePort, string, string) {
	store, e, input, id, root, _ := interactionFixture(t, false)
	input.run.ActiveTurn = nil
	input.run.PendingInteractionCount = 0
	input.run.BackgroundExecution = &pb.BackgroundExecutionProjection{State: pb.BackgroundExecutionState_BACKGROUND_EXECUTION_STATE_VERIFIED_ABSENT}
	input.run.Recovery = &pb.RecoveryProjection{State: pb.RecoveryState_RECOVERY_STATE_NOT_REQUIRED, RequiredAction: pb.RecoveryAction_RECOVERY_ACTION_NONE}
	p := &lifecyclePort{t: t, interactionPort: input, aggregate: &pb.OrchestratedSessionProjection{SessionId: "edge-run", PrimaryRun: &pb.RunRef{RunId: "edge-run", Workspace: &pb.WorkspaceRef{ExpectedWorkspaceId: "ws-prov-1"}}, AggregateRevision: 1, SourceRevision: 1, CapturedAt: timestamppb.Now(), Lifecycle: pb.OrchestratedSessionLifecycle_ORCHESTRATED_SESSION_LIFECYCLE_ACTIVE, CloseIntent: pb.SessionCloseIntent_SESSION_CLOSE_INTENT_NONE, CloseProgress: pb.SessionCloseProgress_SESSION_CLOSE_PROGRESS_NONE, RequiredAction: pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_NONE, RecoveryClassification: pb.RecoveryClassification_RECOVERY_CLASSIFICATION_NONE, Availability: pb.OrchestratedSessionAvailability_ORCHESTRATED_SESSION_AVAILABILITY_AVAILABLE}}
	e.AttachV2(p, e.V2Store, e.Workspaces, e.Controllers, nil, e.ProvisioningFile)
	return store, e, p, id, root
}
func TestV2TokenlessInterruptDuplicateAndTerminalObservation(t *testing.T) {
	_, e, p, id, _ := lifecycleFixture(t)
	p.run.ActiveTurn = &pb.TurnProjection{TurnId: "captured-turn"}
	p.lose = true
	first, err := e.Interrupt(t.Context(), "sub-1", id, "interrupt-client", true)
	if err != nil || first.Status != "unknown" || p.interruptCalls != 1 {
		t.Fatalf("interrupt %+v %v", first, err)
	}
	duplicate, err := e.Interrupt(t.Context(), "sub-1", id, "interrupt-client", true)
	if err != nil || duplicate.AttemptID != first.AttemptID || p.interruptCalls != 1 {
		t.Fatal("duplicate interrupt resent", err)
	}
	p.run.ActiveTurn = nil
	p.run.StateRevision = 8
	p.run.EventCursor = "8"
	p.run.Stamp.RunStateRevision = 8
	p.run.Stamp.CapturedHeadCursor = "8"
	p.terminalTurn = "captured-turn"
	if err = e.ObserveSessionActions(t.Context(), "sub-1", id); err != nil {
		t.Fatal(err)
	}
	observed, err := e.Interrupt(t.Context(), "sub-1", id, "interrupt-client", true)
	if err != nil || observed.Status != "state_observed" || p.interruptCalls != 1 {
		t.Fatal("terminal observation invented acknowledgement or resent", observed, err)
	}
}
func TestV2TokenlessCloseObservationRestartAndCorrelation(t *testing.T) {
	for _, mode := range []string{"ack", "lost", "pending"} {
		t.Run(mode, func(t *testing.T) {
			store, e, p, id, root := lifecycleFixture(t)
			p.lose = mode == "lost"
			p.busy = mode == "pending"
			draft, err := e.SaveDraft(t.Context(), "sub-1", id, 0, "keep current draft")
			if err != nil {
				t.Fatal(err)
			}
			out, err := e.Close(t.Context(), "sub-1", id, "close-client", true, false)
			if err != nil || out.Status != "in_progress" || out.OperationRef == "" || p.closeCalls != 1 {
				t.Fatal("close did not retain pending identity", out, err)
			}
			if _, err = e.Close(t.Context(), "sub-1", id, "different-client", true, false); err == nil || p.closeCalls != 1 {
				t.Fatal("second close drove settlement")
			}
			reopened, err := storage.Open(t.Context(), filepath.Join(root, "gul.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer reopened.Close()
			other := engine.New(reopened.Engine(), nil, nil, nil)
			other.AttachV2(p, e.V2Store, e.Workspaces, e.Controllers, nil, e.ProvisioningFile)
			// An immediate closed Run does not prove aggregate completion.
			p.run.Lifecycle = pb.RunLifecycle_RUN_LIFECYCLE_CLOSED
			p.run.WriterAuthority.State = pb.WriterAuthorityState_WRITER_AUTHORITY_STATE_NONE
			partial, err := other.Close(t.Context(), "sub-1", id, "close-client", true, false)
			local, _ := store.Engine().Get(t.Context(), "sub-1", id)
			if err != nil || partial.Status == "confirmed" || local.Snapshot.Closed || p.closeCalls != 1 {
				t.Fatal("Run receipt fabricated closure", err)
			}
			p.aggregate.Lifecycle = pb.OrchestratedSessionLifecycle_ORCHESTRATED_SESSION_LIFECYCLE_COMPLETED
			p.aggregate.CloseProgress = pb.SessionCloseProgress_SESSION_CLOSE_PROGRESS_COMPLETED
			p.aggregate.CloseOperationId = proto.String("unrelated-close-operation")
			mismatch, err := other.Close(t.Context(), "sub-1", id, "close-client", true, false)
			if err != nil || mismatch.Status == "confirmed" {
				t.Fatal("unrelated operation confirmed original")
			}
			p.aggregate.CloseOperationId = proto.String("close-operation-1")
			done, err := other.Close(t.Context(), "sub-1", id, "close-client", true, false)
			local, _ = store.Engine().Get(t.Context(), "sub-1", id)
			if err != nil || done.Status != "confirmed" || !local.Snapshot.Closed || p.closeCalls != 1 {
				t.Fatal("whole-aggregate terminal observation did not confirm", done, err)
			}
			retained, err := other.GetDraft(t.Context(), "sub-1", id)
			if err != nil || retained.Content != draft.Content || retained.Revision != draft.Revision {
				t.Fatal("close consumed current draft")
			}
			calls := p.reads
			if _, err = other.OperatorState(t.Context(), "sub-1", id); err != nil {
				t.Fatal(err)
			}
			if _, err = other.PendingInteractions(t.Context(), "sub-1", id); err != nil {
				t.Fatal(err)
			}
			if err = other.ObserveSessionActions(t.Context(), "sub-1", id); err != nil {
				t.Fatal(err)
			}
			if p.reads != calls {
				t.Fatal("confirmed closed session performed background/action reads")
			}
		})
	}
}
func TestV2TokenlessConsentCapabilityAndNamedRecovery(t *testing.T) {
	for _, mode := range []string{"confirmation", "active", "unverified", "build", "unknown-task", "recover", "reconcile"} {
		t.Run(mode, func(t *testing.T) {
			_, e, p, id, _ := lifecycleFixture(t)
			switch mode {
			case "confirmation":
				if _, err := e.Close(t.Context(), "sub-1", id, "request", false, false); err == nil {
					t.Fatal("unconfirmed close admitted")
				}
			case "active":
				p.run.ActiveTurn = &pb.TurnProjection{TurnId: "active"}
			case "unverified":
				p.run.BackgroundExecution.State = pb.BackgroundExecutionState_BACKGROUND_EXECUTION_STATE_UNVERIFIED
			case "build":
				p.badCaps = true
			case "unknown-task":
				p.aggregate.UnknownOutcomeTaskCount = 1
			case "recover":
				p.run.Recovery.State = pb.RecoveryState_RECOVERY_STATE_REQUIRED
				p.run.Recovery.RequiredAction = pb.RecoveryAction_RECOVERY_ACTION_RECOVER_RUN
			case "reconcile":
				p.aggregate.RequiredAction = pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_RECONCILE_RUN
				p.aggregate.RecoveryClassification = pb.RecoveryClassification_RECOVERY_CLASSIFICATION_RECONCILE_REQUIRED
			}
			if mode != "confirmation" {
				if _, err := e.Close(t.Context(), "sub-1", id, "close", true, false); err == nil {
					t.Fatal("unsafe close admitted")
				}
			}
			if p.closeCalls != 0 {
				t.Fatal("refused close dispatched")
			}
			if mode == "active" || mode == "unverified" {
				if _, err := e.Close(t.Context(), "sub-1", id, "consented", true, true); err != nil || p.closeCalls != 1 {
					t.Fatal("explicit consent refused", err)
				}
			}
			if mode == "recover" || mode == "reconcile" {
				var first, duplicate engine.RunActionResult
				var err error
				if mode == "recover" {
					first, err = e.RecoverRun(t.Context(), "sub-1", id, "named")
					if err == nil {
						duplicate, err = e.RecoverRun(t.Context(), "sub-1", id, "named")
					}
				} else {
					first, err = e.ReconcileRun(t.Context(), "sub-1", id, "named")
					if err == nil {
						duplicate, err = e.ReconcileRun(t.Context(), "sub-1", id, "named")
					}
				}
				if err != nil || first.AttemptID != duplicate.AttemptID || p.recoverCalls+p.reconcileCalls != 1 {
					t.Fatal("named recovery replayed", err)
				}
			}
		})
	}
}
