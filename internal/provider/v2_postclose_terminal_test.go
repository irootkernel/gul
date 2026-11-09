package provider

import (
	"testing"

	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"google.golang.org/protobuf/proto"
)

func TestPostCloseUnavailableCensusRequiresIndependentTerminalSettlement(t *testing.T) {
	for _, mode := range []string{"terminal", "completed", "intent-mismatch", "settling", "active-background", "missing-background", "recovery", "retained-writer", "pending-root", "pending-aggregate", "missing-close-id", "open-root", "legacy-unverified"} {
		t.Run(mode, func(t *testing.T) {
			v := OperatorView{
				Run:       &pb.RunProjection{RunId: "root", Lifecycle: pb.RunLifecycle_RUN_LIFECYCLE_CLOSED, RecordCompatibility: pb.RecordCompatibility_RECORD_COMPATIBILITY_MODERN, Recovery: &pb.RecoveryProjection{State: pb.RecoveryState_RECOVERY_STATE_NOT_REQUIRED, RequiredAction: pb.RecoveryAction_RECOVERY_ACTION_NONE}, WriterAuthority: &pb.WriterAuthorityProjection{State: pb.WriterAuthorityState_WRITER_AUTHORITY_STATE_NONE}, BackgroundExecution: &pb.BackgroundExecutionProjection{State: pb.BackgroundExecutionState_BACKGROUND_EXECUTION_STATE_UNVERIFIED}},
				Snapshot:  Snapshot{Closed: true},
				Aggregate: &pb.OrchestratedSessionProjection{CloseOperationId: proto.String("original-close"), Lifecycle: pb.OrchestratedSessionLifecycle_ORCHESTRATED_SESSION_LIFECYCLE_ABORTED, CloseIntent: pb.SessionCloseIntent_SESSION_CLOSE_INTENT_ABORT, CloseProgress: pb.SessionCloseProgress_SESSION_CLOSE_PROGRESS_ABORTED, RecoveryClassification: pb.RecoveryClassification_RECOVERY_CLASSIFICATION_NONE, RequiredAction: pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_NONE},
			}
			switch mode {
			case "completed":
				v.Aggregate.Lifecycle = pb.OrchestratedSessionLifecycle_ORCHESTRATED_SESSION_LIFECYCLE_COMPLETED
				v.Aggregate.CloseIntent = pb.SessionCloseIntent_SESSION_CLOSE_INTENT_COMPLETE
				v.Aggregate.CloseProgress = pb.SessionCloseProgress_SESSION_CLOSE_PROGRESS_COMPLETED
			case "intent-mismatch":
				v.Aggregate.CloseIntent = pb.SessionCloseIntent_SESSION_CLOSE_INTENT_COMPLETE
			case "settling":
				v.Aggregate.CloseProgress = pb.SessionCloseProgress_SESSION_CLOSE_PROGRESS_SETTLING
			case "active-background":
				v.Run.BackgroundExecution.State = pb.BackgroundExecutionState_BACKGROUND_EXECUTION_STATE_ACTIVE
			case "missing-background":
				v.Run.BackgroundExecution = nil
			case "recovery":
				v.Run.Recovery.State = pb.RecoveryState_RECOVERY_STATE_REQUIRED
			case "retained-writer":
				v.Run.WriterAuthority.State = pb.WriterAuthorityState_WRITER_AUTHORITY_STATE_RELEASING
			case "pending-root":
				v.Run.PendingInteractionCount = 1
			case "pending-aggregate":
				v.Aggregate.UnknownOutcomeTaskCount = 1
			case "missing-close-id":
				v.Aggregate.CloseOperationId = nil
			case "legacy-unverified":
				v.Run.RecordCompatibility = pb.RecordCompatibility_RECORD_COMPATIBILITY_ACCEPTED_LEGACY_READ_RECOVER_CLOSE
			case "open-root":
				v.Snapshot.Closed = false
			}
			if terminal := v.Terminal(mode != "completed"); terminal != (mode == "terminal" || mode == "completed") {
				t.Fatal("wrong terminal authority", mode, terminal)
			}
			if (mode == "terminal" || mode == "completed") && v.Run.GetBackgroundExecution().GetState() != pb.BackgroundExecutionState_BACKGROUND_EXECUTION_STATE_UNVERIFIED {
				t.Fatal("census was relabeled")
			}
		})
	}
}
