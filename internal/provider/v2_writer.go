package provider

import (
	"context"

	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"google.golang.org/protobuf/proto"
)

// WriterPortV2 is optional: descriptor existence alone never enables the action.
type WriterPortV2 interface {
	PublicV2Port
	ReleaseWriter(context.Context, *pb.ReleaseWriterRequest) (*pb.WriterState, error)
}

func (v OperatorView) ReleaseAllowed() bool {
	if v.Run == nil || v.Aggregate == nil || v.Action() != "NONE" || v.Closing() ||
		!proto.Equal(v.PendingStamp, v.Run.GetStamp()) ||
		ValidateCapabilitiesV2(v.Capabilities, "WriterService.ReleaseWriter") != nil ||
		!v.Capabilities.GetFeatures().GetDurableWriterAuthority() ||
		v.Run.RecordCompatibility != pb.RecordCompatibility_RECORD_COMPATIBILITY_MODERN ||
		(v.Run.Lifecycle != pb.RunLifecycle_RUN_LIFECYCLE_IDLE && v.Run.Lifecycle != pb.RunLifecycle_RUN_LIFECYCLE_PAUSED) ||
		v.Run.GetExecutionLane() != pb.ExecutionLane_EXECUTION_LANE_DEDICATED ||
		v.Run.GetWriterAuthority().GetState() != pb.WriterAuthorityState_WRITER_AUTHORITY_STATE_ACTIVE ||
		v.Run.GetWriterAuthority().GetReconciliationAction() != pb.ReconciliationAction_RECONCILIATION_ACTION_NONE ||
		v.Run.ActiveTurn != nil || v.Run.PendingInteractionCount != 0 || len(v.Cards) != 0 ||
		v.Aggregate.NonterminalSpawnCount != 0 || v.Aggregate.PendingApprovalCount != 0 ||
		v.Aggregate.AcceptedUnfinishedTaskCount != 0 || v.Aggregate.UnknownOutcomeTaskCount != 0 ||
		v.Writer.AuthorityState != pb.WriterAuthorityState_WRITER_AUTHORITY_STATE_ACTIVE.String() ||
		v.Writer.OwnerRunID != v.Run.RunId || v.Writer.WriterGeneration != v.Run.GetWriterAuthority().GetWriterGeneration() ||
		v.Writer.StateRevision != v.Run.GetStamp().GetWriterStateRevision() || v.Writer.Stamp.Run != v.Run.StateRevision ||
		v.Writer.Stamp.Interaction != v.Run.GetStamp().GetInteractionStateRevision() ||
		v.Writer.ExecutionLane != pb.ExecutionLane_EXECUTION_LANE_DEDICATED.String() ||
		v.Writer.Reconciliation != pb.ReconciliationAction_RECONCILIATION_ACTION_NONE.String() || v.Writer.BackgroundBlocked || v.Writer.RecoveryBlocked {
		return false
	}
	switch v.Run.GetBackgroundExecution().GetState() {
	case pb.BackgroundExecutionState_BACKGROUND_EXECUTION_STATE_VERIFIED_ABSENT, pb.BackgroundExecutionState_BACKGROUND_EXECUTION_STATE_NOT_APPLICABLE:
	default:
		return false
	}
	for _, lane := range v.Capabilities.GetLanes().GetItems() {
		if lane.GetLane() == pb.ExecutionLane_EXECUTION_LANE_DEDICATED && lane.GetWriterSupport() {
			return true
		}
	}
	return false
}

// ReleaseObserved proves only current state for the original Run. Writer NONE
// deliberately has no Run stamp; no generation increase is assumed.
func (v OperatorView) ReleaseObserved(runID string, runRevision, writerRevision uint64) bool {
	if v.Run == nil || v.Run.RunId != runID || v.Run.StateRevision < runRevision ||
		v.Run.GetWriterAuthority().GetState() != pb.WriterAuthorityState_WRITER_AUTHORITY_STATE_NONE ||
		v.Writer.StateRevision <= writerRevision || v.Writer.BackgroundBlocked || v.Writer.RecoveryBlocked ||
		v.Writer.Reconciliation != pb.ReconciliationAction_RECONCILIATION_ACTION_NONE.String() {
		return false
	}
	return v.Writer.AuthorityState == pb.WriterAuthorityState_WRITER_AUTHORITY_STATE_NONE.String() && v.Writer.OwnerRunID == "" ||
		v.Writer.AuthorityState == pb.WriterAuthorityState_WRITER_AUTHORITY_STATE_ACTIVE.String() && v.Writer.OwnerRunID != "" && v.Writer.OwnerRunID != runID
}
