package provider

import (
	"context"
	"encoding/json"

	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
)

// OperatorView contains separate checked observations. A mutation response is
// never substituted for one of these reads. History runs on its own worker and
// budget; ordinary controls never fetch history or original artifacts.
type OperatorView struct {
	Capabilities *pb.GetCapabilitiesResponse
	Run          *pb.RunProjection
	Aggregate    *pb.OrchestratedSessionProjection
	Snapshot     Snapshot
	Writer       WriterStatusV2
	Cards        []Card
	PendingStamp *pb.ProjectionStamp
}

func (p *V2Adapter) OperatorView(ctx context.Context, b Bound) (OperatorView, error) {
	var out OperatorView
	fail := func(stage ReadStage, cause error) (OperatorView, error) {
		return out, ReadFailed(stage, b.Binding.RunID, cause)
	}
	caps, err := p.Port.GetCapabilities(ctx, &pb.GetCapabilitiesRequest{MinimumProtocolVersion: 2, MaximumProtocolVersion: 2})
	if err != nil {
		return fail(ReadCapabilities, err)
	}
	if err = ValidateCapabilitiesV2(caps, RequiredT2MethodsV2()...); err != nil {
		return fail(ReadCapabilities, err)
	}
	out.Capabilities = caps
	run, err := p.Port.GetRun(ctx, &pb.GetRunRequest{Run: refV2(b)})
	if err != nil {
		return fail(ReadRun, err)
	}
	if run == nil || !known(run.ProtoReflect()) {
		return fail(ReadRun, ErrInvalid)
	}
	out.Run = run.Run
	out.Snapshot, err = ProjectionFromRunV2(out.Run, b)
	if err != nil {
		return fail(ReadRun, err)
	}
	verify, err := p.Port.VerifyController(ctx, &pb.VerifyControllerRequest{Run: refV2(b), Controller: carrierV2(b)})
	if err != nil {
		return fail(ReadVerifyController, err)
	}
	if verify == nil || !known(verify.ProtoReflect()) || verify.RunId != b.Binding.RunID || verify.Controller == nil ||
		verify.Controller.ControllerId != b.Carrier.ControllerID || verify.Controller.Generation != b.Carrier.Generation ||
		verify.Controller.InstanceId == "" || verify.Controller.InstanceId != out.Run.GetController().GetInstanceId() || verify.Controller.Kind != pb.ControllerKind_CONTROLLER_KIND_INTERACTIVE_CLIENT || verify.Controller.GetSubjectId() != b.Binding.SubjectID ||
		verify.VerifiedAt == nil || verify.VerifiedAt.CheckValid() != nil {
		return fail(ReadVerifyController, ErrInvalid)
	}
	principal, err := PrincipalRef(verify.Controller.ControllerId, verify.Controller.InstanceId, "interactive_client", b.Binding.SubjectID)
	if err != nil || b.PrincipalRef != "" && principal != b.PrincipalRef {
		return fail(ReadVerifyController, ErrInvalid)
	}
	agg, err := p.Port.GetOrchestratedSession(ctx, &pb.GetOrchestratedSessionRequest{RootRun: refV2(b), Controller: carrierV2(b)})
	if err != nil {
		return fail(ReadAggregate, err)
	}
	if agg == nil || !known(agg.ProtoReflect()) || agg.Session == nil {
		return fail(ReadAggregate, ErrInvalid)
	}
	s := agg.Session
	if s.SessionId == "" || (b.Binding.ProviderSessionID != "" && s.SessionId != b.Binding.ProviderSessionID) || s.GetPrimaryRun().GetRunId() != b.Binding.RunID ||
		s.GetPrimaryRun().GetWorkspace().GetExpectedWorkspaceId() != b.Workspace.ProviderID ||
		s.AggregateRevision == 0 || s.SourceRevision != s.AggregateRevision || s.Lifecycle == 0 || s.CloseProgress == 0 || s.CloseIntent == 0 ||
		s.RecoveryClassification == 0 || s.RequiredAction == 0 || s.Availability != pb.OrchestratedSessionAvailability_ORCHESTRATED_SESSION_AVAILABILITY_AVAILABLE ||
		s.CapturedAt == nil || s.CapturedAt.CheckValid() != nil || s.PendingApprovalCount > 256 {
		return fail(ReadAggregate, ErrInvalid)
	}
	out.Aggregate = s
	out.Writer, err = p.WriterStatus(ctx, b)
	if err != nil {
		return fail(ReadWriter, err)
	}
	out.Cards, out.PendingStamp, err = p.pendingCards(ctx, b)
	if err != nil {
		return fail(ReadInteractions, err)
	}
	// Root runtime Interactions and pending brokered spawn approvals are separate scopes.
	if uint64(len(out.Cards)) != uint64(out.Run.PendingInteractionCount) {
		return fail(ReadInteractions, ErrSnapshotRace)
	}
	return out, nil
}

func (v OperatorView) Closing() bool {
	s := v.Aggregate
	return s != nil && (s.CloseProgress != pb.SessionCloseProgress_SESSION_CLOSE_PROGRESS_NONE ||
		s.Lifecycle == pb.OrchestratedSessionLifecycle_ORCHESTRATED_SESSION_LIFECYCLE_COMPLETING ||
		s.Lifecycle == pb.OrchestratedSessionLifecycle_ORCHESTRATED_SESSION_LIFECYCLE_ABORTING)
}
func (v OperatorView) Action() string {
	if v.Aggregate == nil || v.Run == nil {
		return "REFRESH_SNAPSHOT"
	}
	switch v.Aggregate.RequiredAction {
	case pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_OPERATOR_REPAIR,
		pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_VERIFY_CONTROLLER,
		pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_USE_COMPATIBLE_CONTROLLER,
		pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_USE_NEW_SAME_PRINCIPAL_CONTROLLER,
		pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_RESTART_GATEWAY,
		pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_FIX_SOCKET_PATH:
		return "OPERATOR_REPAIR"
	case pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_CREATE_WRITE_CONTINUATION:
		return "UNSUPPORTED_CONTINUATION"
	case pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_RECOVER_RUN:
		return "RECOVER_RUN"
	case pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_RECONCILE_RUN:
		return "RECONCILE_RUN"
	}
	switch v.Run.GetRecovery().GetRequiredAction() {
	case pb.RecoveryAction_RECOVERY_ACTION_OPERATOR_REPAIR:
		return "OPERATOR_REPAIR"
	case pb.RecoveryAction_RECOVERY_ACTION_RECOVER_RUN:
		return "RECOVER_RUN"
	case pb.RecoveryAction_RECOVERY_ACTION_RECONCILE_RUN:
		return "RECONCILE_RUN"
	}
	if v.Aggregate.RecoveryClassification == pb.RecoveryClassification_RECOVERY_CLASSIFICATION_RECONCILE_REQUIRED {
		return "RECONCILE_RUN"
	}
	if v.Aggregate.RequiredAction == pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_WAIT {
		return "WAIT"
	}
	if v.Aggregate.RequiredAction != pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_NONE {
		return "OPERATOR_REPAIR"
	}
	if v.Aggregate.RecoveryClassification != pb.RecoveryClassification_RECOVERY_CLASSIFICATION_NONE || v.Run.GetRecovery().GetState() != pb.RecoveryState_RECOVERY_STATE_NOT_REQUIRED {
		return "REFRESH_SNAPSHOT"
	}
	return "NONE"
}
func (v OperatorView) CloseAllowed(consent bool) bool {
	if v.Run == nil || v.Aggregate == nil || v.Snapshot.Closed || v.Closing() || v.Action() != "NONE" ||
		v.Aggregate.UnknownOutcomeTaskCount != 0 || v.Aggregate.RecoveryClassification != pb.RecoveryClassification_RECOVERY_CLASSIFICATION_NONE || v.Run.GetRecovery().GetState() != pb.RecoveryState_RECOVERY_STATE_NOT_REQUIRED ||
		(v.Run.RecordCompatibility != pb.RecordCompatibility_RECORD_COMPATIBILITY_MODERN && v.Run.RecordCompatibility != pb.RecordCompatibility_RECORD_COMPATIBILITY_ACCEPTED_LEGACY_READ_RECOVER_CLOSE) {
		return false
	}
	background := v.Run.GetBackgroundExecution().GetState()
	switch background {
	case pb.BackgroundExecutionState_BACKGROUND_EXECUTION_STATE_VERIFIED_ABSENT, pb.BackgroundExecutionState_BACKGROUND_EXECUTION_STATE_NOT_APPLICABLE:
	case pb.BackgroundExecutionState_BACKGROUND_EXECUTION_STATE_ACTIVE, pb.BackgroundExecutionState_BACKGROUND_EXECUTION_STATE_UNVERIFIED:
		if !consent {
			return false
		}
	default:
		return false
	}
	active := v.Run.ActiveTurn != nil || v.Run.PendingInteractionCount != 0 || v.Aggregate.NonterminalSpawnCount != 0 || v.Aggregate.PendingApprovalCount != 0 || v.Aggregate.AcceptedUnfinishedTaskCount != 0
	return !active || consent
}
func (v OperatorView) Terminal(interrupt bool) bool {
	if v.Run == nil || v.Aggregate == nil || v.Aggregate.GetCloseOperationId() == "" || !v.Snapshot.Closed || v.Run.ActiveTurn != nil || len(v.Cards) != 0 || v.Run.PendingInteractionCount != 0 ||
		v.Aggregate.NonterminalSpawnCount != 0 || v.Aggregate.PendingApprovalCount != 0 || v.Aggregate.AcceptedUnfinishedTaskCount != 0 || v.Aggregate.UnknownOutcomeTaskCount != 0 ||
		v.Action() != "NONE" || v.Aggregate.RecoveryClassification != pb.RecoveryClassification_RECOVERY_CLASSIFICATION_NONE || v.Run.GetRecovery().GetState() != pb.RecoveryState_RECOVERY_STATE_NOT_REQUIRED ||
		v.Run.GetWriterAuthority().GetState() != pb.WriterAuthorityState_WRITER_AUTHORITY_STATE_NONE || v.Writer.OwnerRunID == v.Run.RunId {
		return false
	}
	bg := v.Run.GetBackgroundExecution().GetState()
	// A terminal owned aggregate proves settled generation cleanup. Its live
	// census may be unavailable after teardown; never relabel that as absence.
	switch bg {
	case pb.BackgroundExecutionState_BACKGROUND_EXECUTION_STATE_VERIFIED_ABSENT,
		pb.BackgroundExecutionState_BACKGROUND_EXECUTION_STATE_NOT_APPLICABLE:
	case pb.BackgroundExecutionState_BACKGROUND_EXECUTION_STATE_UNVERIFIED:
		// Gul's modern caller-workspace roots use the adopted generation 3/4
		// cleanup contract; legacy records cannot supply this terminal proof.
		if v.Run.RecordCompatibility != pb.RecordCompatibility_RECORD_COMPATIBILITY_MODERN {
			return false
		}
	default:
		return false
	}
	if interrupt {
		return v.Aggregate.Lifecycle == pb.OrchestratedSessionLifecycle_ORCHESTRATED_SESSION_LIFECYCLE_ABORTED && v.Aggregate.CloseIntent == pb.SessionCloseIntent_SESSION_CLOSE_INTENT_ABORT && v.Aggregate.CloseProgress == pb.SessionCloseProgress_SESSION_CLOSE_PROGRESS_ABORTED
	}
	return v.Aggregate.Lifecycle == pb.OrchestratedSessionLifecycle_ORCHESTRATED_SESSION_LIFECYCLE_COMPLETED && v.Aggregate.CloseIntent == pb.SessionCloseIntent_SESSION_CLOSE_INTENT_COMPLETE && v.Aggregate.CloseProgress == pb.SessionCloseProgress_SESSION_CLOSE_PROGRESS_COMPLETED
}
func closeProgressSignature(s *pb.OrchestratedSessionProjection) string {
	if s == nil {
		return ""
	}
	// Observation revisions, capture time and heartbeats are not progress.
	raw, _ := json.Marshal([]any{s.Lifecycle, s.CloseProgress, s.GetCloseOperationId(), s.NonterminalSpawnCount, s.PendingApprovalCount, s.AcceptedUnfinishedTaskCount, s.UnknownOutcomeTaskCount, s.RecoveryClassification, s.RequiredAction})
	return string(raw)
}
func (v OperatorView) ProgressSignature() string {
	s := v.Aggregate
	if s == nil {
		return ""
	}
	return closeProgressSignature(s)
}
