package v2fixture

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"connectrpc.com/connect"
	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"github.com/rootkernel/gul/internal/provider"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func (p *Provider) StartRun(ctx context.Context, q *pb.StartRunRequest) (*pb.StartRunResponse, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.count("StartRun")
	c, err := p.carrier(q.Controller)
	if err != nil {
		return nil, err
	}
	workspaceID := p.workspaceID(q.GetWorkspace().GetAbsolutePath())
	if workspaceID == "" || workspaceID != q.GetWorkspace().GetExpectedWorkspaceId() || q.IdempotencyKey == "" {
		return nil, invalid()
	}
	principal, _ := provider.PrincipalRef(c.ControllerId, c.InstanceId, "interactive_client", c.GetSubjectId())
	op := provider.StartRunOperationRef(principal, workspaceID, q.IdempotencyKey, c.Generation)
	key := opKey(op)
	if old := p.starts[key]; old != nil {
		if p.inputs[key] != inputHash(q) {
			return nil, invalid()
		}
		out := clone(old)
		out.ExactReplay = true
		return out, ctx.Err()
	}
	id := fmt.Sprintf("fixture-run-%d", len(p.runs)+1)
	access := pb.EffectiveAccess_EFFECTIVE_ACCESS_READ
	r := &runState{run: &pb.RunProjection{
		RunId: id, WorkspaceId: workspaceID, Lifecycle: pb.RunLifecycle_RUN_LIFECYCLE_IDLE,
		StateRevision: 1, EventCursor: "1", Stamp: &pb.ProjectionStamp{CapturedHeadCursor: "1", RunStateRevision: 1, WriterStateRevision: 1, InteractionStateRevision: 1},
		ControlMode: pb.ControlMode_CONTROL_MODE_DIRECT_INTERACTIVE, RequestedMode: q.RequestedMode, Controller: c,
		WriterAuthority:     &pb.WriterAuthorityProjection{State: pb.WriterAuthorityState_WRITER_AUTHORITY_STATE_NONE},
		EffectivePolicy:     &pb.EffectivePolicyProjection{Access: access, Verification: pb.PolicyVerification_POLICY_VERIFICATION_VERIFIED},
		Configuration:       &pb.RunConfigurationProjection{ProfileName: "fixture"},
		Thread:              &pb.ThreadProjection{ThreadId: "thread-" + id, ThreadGeneration: 1},
		RecordCompatibility: pb.RecordCompatibility_RECORD_COMPATIBILITY_MODERN,
		Recovery:            &pb.RecoveryProjection{State: pb.RecoveryState_RECOVERY_STATE_NOT_REQUIRED, RequiredAction: pb.RecoveryAction_RECOVERY_ACTION_NONE},
		BackgroundExecution: &pb.BackgroundExecutionProjection{State: pb.BackgroundExecutionState_BACKGROUND_EXECUTION_STATE_VERIFIED_ABSENT},
	}, cards: map[string]*pb.ControllerInteraction{}, artifacts: map[string]timelineArtifact{}, changed: make(chan struct{}), sequence: 1}
	r.aggregate = &pb.OrchestratedSessionProjection{SessionId: id, PrimaryRun: &pb.RunRef{RunId: id, Workspace: clone(q.Workspace)}, AggregateRevision: 1, SourceRevision: 1, CapturedAt: timestamppb.Now(),
		Lifecycle:   pb.OrchestratedSessionLifecycle_ORCHESTRATED_SESSION_LIFECYCLE_ACTIVE,
		CloseIntent: pb.SessionCloseIntent_SESSION_CLOSE_INTENT_NONE, CloseProgress: pb.SessionCloseProgress_SESSION_CLOSE_PROGRESS_NONE,
		RequiredAction: pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_NONE, RecoveryClassification: pb.RecoveryClassification_RECOVERY_CLASSIFICATION_NONE,
		Availability: pb.OrchestratedSessionAvailability_ORCHESTRATED_SESSION_AVAILABILITY_AVAILABLE}
	p.runs[id] = r
	p.stats.Starts++
	p.stats.StartModel = q.GetModel()
	p.stats.StartEffort = q.GetEffort()
	out := &pb.StartRunResponse{Run: clone(r.run), IdempotencyKey: q.IdempotencyKey}
	p.starts[key] = clone(out)
	p.inputs[key] = inputHash(q)
	p.receipt(op, q, id, "", "")
	if p.lose("StartRun") {
		return nil, unavailable()
	}
	return out, ctx.Err()
}

func (p *Provider) SubmitTurn(ctx context.Context, q *pb.SubmitTurnRequest) (*pb.SubmitTurnAccepted, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.count("SubmitTurn")
	r, err := p.run(q.GetRun().GetRunId())
	if err != nil {
		return nil, err
	}
	c, err := p.carrier(q.Controller)
	if err != nil {
		return nil, err
	}
	if c.ControllerId != r.run.Controller.ControllerId {
		return nil, invalid()
	}
	principal, _ := provider.PrincipalRef(c.ControllerId, c.InstanceId, "interactive_client", c.GetSubjectId())
	op := provider.SubmitTurnOperationRef(principal, r.run.WorkspaceId, r.run.RunId, q.IdempotencyKey, c.Generation)
	key := opKey(op)
	if old := p.submits[key]; old != nil {
		if p.inputs[key] != inputHash(q) {
			return nil, invalid()
		}
		return clone(old), ctx.Err()
	}
	if q.ExpectedStateRevision != r.run.StateRevision || r.run.ActiveTurn != nil || r.run.Lifecycle == pb.RunLifecycle_RUN_LIFECYCLE_CLOSED {
		return nil, refusal(op, "RUN_STATE_CONFLICT")
	}
	if q.WriteIntent == pb.WriteIntent_WRITE_INTENT_WRITE && r.run.RequestedMode != pb.CreationMode_CREATION_MODE_WRITABLE {
		return nil, refusal(op, "WRITE_NOT_ALLOWED")
	}
	if q.WriteIntent == pb.WriteIntent_WRITE_INTENT_WRITE {
		for _, other := range p.runs {
			if other != r && other.run.WorkspaceId == r.run.WorkspaceId && other.run.GetWriterAuthority().GetState() == pb.WriterAuthorityState_WRITER_AUTHORITY_STATE_ACTIVE {
				return nil, refusal(op, "WRITER_BUSY")
			}
		}
		r.run.WriterAuthority.State = pb.WriterAuthorityState_WRITER_AUTHORITY_STATE_ACTIVE
		r.run.EffectivePolicy.Access = pb.EffectiveAccess_EFFECTIVE_ACCESS_WRITE
		r.run.Stamp.WriterStateRevision++
	}
	turn := fmt.Sprintf("turn-%s-%d", r.run.RunId, p.stats.Submits+1)
	r.run.ActiveTurn = &pb.TurnProjection{TurnId: turn, RunId: r.run.RunId, Status: pb.TurnStatus_TURN_STATUS_RUNNING}
	r.run.Lifecycle = pb.RunLifecycle_RUN_LIFECYCLE_RUNNING
	r.run.StateRevision++
	r.run.Stamp.RunStateRevision = r.run.StateRevision
	p.addText(r, turn, q.Message, pb.TimelineItemType_TIMELINE_ITEM_TYPE_USER_INPUT_ACCEPTED)
	out := &pb.SubmitTurnAccepted{Run: clone(r.run), AcceptedTurn: clone(r.run.ActiveTurn), IdempotencyKey: q.IdempotencyKey}
	p.submits[key] = clone(out)
	p.inputs[key] = inputHash(q)
	p.receipt(op, q, r.run.RunId, turn, "")
	p.stats.Submits++
	if q.WriteIntent == pb.WriteIntent_WRITE_INTENT_WRITE {
		p.stats.WriteSubmits++
	}
	if p.lose("SubmitTurn") {
		return nil, unavailable()
	}
	return out, ctx.Err()
}
func refusal(op *pb.OperationRef, code string) error {
	err := connect.NewError(connect.CodeFailedPrecondition, errors.New("fixture definitive refusal"))
	detail, _ := connect.NewErrorDetail(&pb.DolgoraeErrorDetail{DetailVersion: 2, DolgoraeErrorCode: code, Operation: clone(op), OperationKind: op.OperationKind, IdempotencyKey: proto.String(op.IdempotencyKey), Classification: pb.FailureClassification_FAILURE_CLASSIFICATION_REJECTED, Effect: pb.EffectState_EFFECT_STATE_NONE, Action: pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_FIX_REQUEST})
	err.AddDetail(detail)
	return err
}
func (p *Provider) ListPendingInteractions(ctx context.Context, q *pb.ListPendingInteractionsRequest) (*pb.ListPendingInteractionsResponse, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.count("ListPendingInteractions")
	r, err := p.run(q.GetRun().GetRunId())
	if err != nil {
		return nil, err
	}
	out := &pb.ListPendingInteractionsResponse{Stamp: clone(r.run.Stamp)}
	for _, card := range r.cards {
		if card.Summary.Status == pb.InteractionStatus_INTERACTION_STATUS_PENDING {
			out.Items = append(out.Items, clone(card.Summary))
		}
	}
	return out, ctx.Err()
}
func (p *Provider) GetControllerInteraction(ctx context.Context, q *pb.GetControllerInteractionRequest) (*pb.GetControllerInteractionResponse, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.count("GetControllerInteraction")
	r, err := p.run(q.GetRun().GetRunId())
	if err != nil {
		return nil, err
	}
	card := r.cards[q.InteractionId]
	if card == nil {
		return nil, missing()
	}
	out := clone(card)
	out.Stamp = clone(r.run.Stamp)
	return &pb.GetControllerInteractionResponse{Interaction: out}, ctx.Err()
}
func (p *Provider) ResolveInteraction(ctx context.Context, q *pb.ResolveInteractionRequest) (*pb.ResolveInteractionResponse, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.count("ResolveInteraction")
	r, err := p.run(q.GetRun().GetRunId())
	if err != nil {
		return nil, err
	}
	c, err := p.carrier(q.Controller)
	if err != nil {
		return nil, err
	}
	principal, _ := provider.PrincipalRef(c.ControllerId, c.InstanceId, "interactive_client", c.GetSubjectId())
	op := provider.ResolveInteractionOperationRef(principal, r.run.WorkspaceId, r.run.RunId, q.IdempotencyKey, c.Generation)
	key := opKey(op)
	if previous := p.operations[key]; previous != nil {
		if p.inputs[key] != inputHash(q) {
			return nil, invalid()
		}
		return &pb.ResolveInteractionResponse{InteractionId: q.InteractionId, Status: pb.InteractionStatus_INTERACTION_STATUS_RESOLVED, ResolutionReceipt: previous.Receipt.ReceiptId}, ctx.Err()
	}
	card := r.cards[q.InteractionId]
	if card == nil {
		return nil, missing()
	}
	if card.Summary.Status != pb.InteractionStatus_INTERACTION_STATUS_PENDING || q.ExpectedInteractionRevision != r.run.Stamp.InteractionStateRevision || q.ExpectedRunRevision != r.run.StateRevision || q.ExpectedTurnId != r.run.GetActiveTurn().GetTurnId() || q.ExpectedThreadGeneration != r.run.Thread.ThreadGeneration || q.Answer == nil {
		return nil, refusal(op, "RUN_STATE_CONFLICT")
	}
	card.Summary.Status = pb.InteractionStatus_INTERACTION_STATUS_RESOLVED
	r.run.PendingInteractionCount--
	r.run.Stamp.InteractionStateRevision++
	r.run.StateRevision++
	r.run.Stamp.RunStateRevision = r.run.StateRevision
	p.emit(r, q.ExpectedTurnId, func(e *pb.DurableRunEvent) {
		e.Event = &pb.DurableRunEvent_InteractionResolved{InteractionResolved: &pb.InteractionResolvedEvent{InteractionId: q.InteractionId, Outcome: answerOutcome(card.Summary.Kind, q.Answer.Decision)}}
	})
	p.addInteractionTimeline(r, card, false)
	p.receipt(op, q, r.run.RunId, q.ExpectedTurnId, q.InteractionId)
	p.inputs[key] = inputHash(q)
	p.stats.Resolves++
	if p.lose("ResolveInteraction") {
		return nil, unavailable()
	}
	return &pb.ResolveInteractionResponse{InteractionId: q.InteractionId, Status: pb.InteractionStatus_INTERACTION_STATUS_RESOLVED, ResolutionReceipt: p.operations[key].Receipt.ReceiptId}, ctx.Err()
}
func (p *Provider) InterruptTurn(ctx context.Context, q *pb.InterruptTurnRequest) (*pb.RunMutationResponse, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.count("InterruptTurn")
	r, err := p.run(q.GetRun().GetRunId())
	if err != nil {
		return nil, err
	}
	if _, err = p.carrier(q.Controller); err != nil {
		return nil, err
	}
	if q.ExpectedStateRevision != r.run.StateRevision {
		return nil, invalid()
	}
	p.complete(r, "작업을 중단했습니다", pb.TimelineItemStatus_TIMELINE_ITEM_STATUS_INTERRUPTED)
	return &pb.RunMutationResponse{Run: clone(r.run)}, ctx.Err()
}
func (p *Provider) CloseRun(ctx context.Context, q *pb.CloseRunRequest) (*pb.RunMutationResponse, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.count("CloseRun")
	r, err := p.run(q.GetRun().GetRunId())
	if err != nil {
		return nil, err
	}
	if _, err = p.carrier(q.Controller); err != nil {
		return nil, err
	}
	if r.run.Lifecycle == pb.RunLifecycle_RUN_LIFECYCLE_CLOSED {
		return &pb.RunMutationResponse{Run: clone(r.run)}, ctx.Err()
	}
	if q.ExpectedStateRevision != r.run.StateRevision {
		return nil, invalid()
	}
	if r.closeRejected {
		rpc := connect.NewError(connect.CodeFailedPrecondition, errors.New("fixture lifecycle refusal"))
		detail, _ := connect.NewErrorDetail(&pb.DolgoraeErrorDetail{DetailVersion: 2, DolgoraeErrorCode: "CAPABILITY_UNSUPPORTED", OperationKind: pb.OperationKind_OPERATION_KIND_CLOSE_RUN, Classification: pb.FailureClassification_FAILURE_CLASSIFICATION_REJECTED, Effect: pb.EffectState_EFFECT_STATE_NONE, RetryClassification: pb.RetryClassification_RETRY_CLASSIFICATION_FORBIDDEN, Action: pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_FIX_REQUEST})
		rpc.AddDetail(detail)
		return nil, rpc
	}
	if r.run.ActiveTurn != nil && !q.Interrupt {
		return nil, invalid()
	}
	if r.run.ActiveTurn != nil {
		p.complete(r, "작업을 중단했습니다", pb.TimelineItemStatus_TIMELINE_ITEM_STATUS_INTERRUPTED)
	}
	for _, card := range r.cards {
		if card.Summary.Status == pb.InteractionStatus_INTERACTION_STATUS_PENDING {
			card.Summary.Status = pb.InteractionStatus_INTERACTION_STATUS_STALE
			r.run.Stamp.InteractionStateRevision++
		}
	}
	r.run.PendingInteractionCount = 0
	r.run.Lifecycle = pb.RunLifecycle_RUN_LIFECYCLE_CLOSED
	r.run.WriterAuthority.State = pb.WriterAuthorityState_WRITER_AUTHORITY_STATE_NONE
	r.run.StateRevision++
	r.run.Stamp.RunStateRevision = r.run.StateRevision
	r.aggregate.Lifecycle = pb.OrchestratedSessionLifecycle_ORCHESTRATED_SESSION_LIFECYCLE_COMPLETED
	r.aggregate.CloseIntent = pb.SessionCloseIntent_SESSION_CLOSE_INTENT_COMPLETE
	r.aggregate.CloseProgress = pb.SessionCloseProgress_SESSION_CLOSE_PROGRESS_COMPLETED
	r.aggregate.CloseOperationId = proto.String("fixture-close-" + r.run.RunId)
	if q.Interrupt {
		r.aggregate.Lifecycle = pb.OrchestratedSessionLifecycle_ORCHESTRATED_SESSION_LIFECYCLE_ABORTED
		r.aggregate.CloseIntent = pb.SessionCloseIntent_SESSION_CLOSE_INTENT_ABORT
		r.aggregate.CloseProgress = pb.SessionCloseProgress_SESSION_CLOSE_PROGRESS_ABORTED
	}
	p.emit(r, "", func(e *pb.DurableRunEvent) {
		e.Event = &pb.DurableRunEvent_RunStateChanged{RunStateChanged: &pb.RunStateChanged{Current: r.run.Lifecycle}}
	})
	p.stats.Closes++
	if p.lose("CloseRun") {
		return nil, unavailable()
	}
	return &pb.RunMutationResponse{Run: clone(r.run)}, ctx.Err()
}
func (p *Provider) RecoverRun(ctx context.Context, q *pb.RecoverRunRequest) (*pb.RunMutationResponse, error) {
	return p.recover(ctx, q.GetRun().GetRunId(), q.Controller)
}
func (p *Provider) ReconcileRun(ctx context.Context, q *pb.ReconcileRunRequest) (*pb.RunMutationResponse, error) {
	return p.recover(ctx, q.GetRun().GetRunId(), q.Controller)
}
func (p *Provider) recover(ctx context.Context, id string, c *pb.ControllerCarrierRef) (*pb.RunMutationResponse, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.count("RecoverRun")
	r, err := p.run(id)
	if err != nil {
		return nil, err
	}
	if _, err = p.carrier(c); err != nil {
		return nil, err
	}
	r.aggregate.RequiredAction = pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_NONE
	r.aggregate.RecoveryClassification = pb.RecoveryClassification_RECOVERY_CLASSIFICATION_NONE
	r.run.Recovery = &pb.RecoveryProjection{State: pb.RecoveryState_RECOVERY_STATE_NOT_REQUIRED, RequiredAction: pb.RecoveryAction_RECOVERY_ACTION_NONE}
	r.run.StateRevision++
	r.run.Stamp.RunStateRevision = r.run.StateRevision
	p.emit(r, "", func(e *pb.DurableRunEvent) {
		e.Event = &pb.DurableRunEvent_RunStateChanged{RunStateChanged: &pb.RunStateChanged{Current: r.run.Lifecycle}}
	})
	return &pb.RunMutationResponse{Run: clone(r.run)}, ctx.Err()
}
func (p *Provider) complete(r *runState, text string, status pb.TimelineItemStatus) {
	turn := r.run.GetActiveTurn().GetTurnId()
	if turn == "" {
		return
	}
	if status == pb.TimelineItemStatus_TIMELINE_ITEM_STATUS_INTERRUPTED {
		for _, card := range r.cards {
			if card.Summary.Status == pb.InteractionStatus_INTERACTION_STATUS_PENDING {
				card.Summary.Status = pb.InteractionStatus_INTERACTION_STATUS_STALE
				r.run.Stamp.InteractionStateRevision++
			}
		}
		r.run.PendingInteractionCount = 0
	}
	r.run.StateRevision++
	r.run.Stamp.RunStateRevision = r.run.StateRevision
	r.run.ActiveTurn = nil
	r.run.Lifecycle = pb.RunLifecycle_RUN_LIFECYCLE_IDLE
	p.addText(r, turn, text, pb.TimelineItemType_TIMELINE_ITEM_TYPE_ASSISTANT_RESPONSE_FINAL)
	p.emit(r, turn, func(e *pb.DurableRunEvent) {
		e.Event = &pb.DurableRunEvent_TurnStateChanged{TurnStateChanged: &pb.TurnStateChanged{Current: terminalStatus(status)}}
	})
	r.items = append(r.items, &pb.TimelineItem{Type: pb.TimelineItemType_TIMELINE_ITEM_TYPE_TURN_TERMINAL, Cursor: strconv.FormatUint(r.sequence, 10), RunId: r.run.RunId, TurnId: turn, OccurredAt: timestamppb.Now(), Status: &status})
	for _, operation := range p.operations {
		if operation.Receipt.Subjects.GetRunId() == r.run.RunId && operation.Receipt.Subjects.GetTurnId() == turn {
			operation.CurrentOutcome = pb.OperationOutcome_OPERATION_OUTCOME_COMPLETED
		}
	}
}

// Complete is a private driver control, not a product route.
func (p *Provider) Complete(id, text string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	r, err := p.run(id)
	if err != nil {
		return err
	}
	if r.run.ActiveTurn == nil || r.run.PendingInteractionCount != 0 {
		return invalid()
	}
	p.complete(r, text, pb.TimelineItemStatus_TIMELINE_ITEM_STATUS_COMPLETED)
	return nil
}
