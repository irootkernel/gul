package main

import (
	"testing"

	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestPublicationTerminalUsesAggregateRetirementAndRejectsUnsettledWork(t *testing.T) {
	for _, change := range []string{"completed", "aborted", "wrong-root", "wrong-workspace", "mixed-close", "member-remains", "unfinished", "unknown", "pending", "writer", "recovery", "missing-revision"} {
		t.Run(change, func(t *testing.T) {
			root := &pb.RunRef{RunId: "root", Workspace: &pb.WorkspaceRef{AbsolutePath: "/work", ExpectedWorkspaceId: "workspace"}}
			a := &pb.OrchestratedSessionProjection{SessionId: "root", PrimaryRun: root, AggregateRevision: 2, SourceRevision: 2, CapturedAt: timestamppb.Now(),
				Availability: pb.OrchestratedSessionAvailability_ORCHESTRATED_SESSION_AVAILABILITY_AVAILABLE,
				Composition:  pb.OrchestratedSessionComposition_ORCHESTRATED_SESSION_COMPOSITION_STANDALONE_PRIMARY, NonretiredMemberCount: 1,
				Lifecycle:   pb.OrchestratedSessionLifecycle_ORCHESTRATED_SESSION_LIFECYCLE_COMPLETED,
				CloseIntent: pb.SessionCloseIntent_SESSION_CLOSE_INTENT_COMPLETE, CloseProgress: pb.SessionCloseProgress_SESSION_CLOSE_PROGRESS_COMPLETED, CloseOperationId: proto.String("original"),
				RecoveryClassification: pb.RecoveryClassification_RECOVERY_CLASSIFICATION_NONE, RequiredAction: pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_NONE}
			run := &pb.RunProjection{RunId: "root", WorkspaceId: "workspace", Lifecycle: pb.RunLifecycle_RUN_LIFECYCLE_CLOSED,
				WriterAuthority: &pb.WriterAuthorityProjection{State: pb.WriterAuthorityState_WRITER_AUTHORITY_STATE_NONE},
				Recovery:        &pb.RecoveryProjection{State: pb.RecoveryState_RECOVERY_STATE_NOT_REQUIRED}}
			writer := &pb.WriterState{WorkspaceId: "workspace", AuthorityState: pb.WriterAuthorityState_WRITER_AUTHORITY_STATE_NONE}
			switch change {
			case "aborted":
				a.Lifecycle = pb.OrchestratedSessionLifecycle_ORCHESTRATED_SESSION_LIFECYCLE_ABORTED
				a.CloseIntent = pb.SessionCloseIntent_SESSION_CLOSE_INTENT_ABORT
				a.CloseProgress = pb.SessionCloseProgress_SESSION_CLOSE_PROGRESS_ABORTED
			case "wrong-root":
				run.RunId = "other"
			case "wrong-workspace":
				writer.WorkspaceId = "other"
			case "mixed-close":
				a.CloseIntent = pb.SessionCloseIntent_SESSION_CLOSE_INTENT_ABORT
			case "member-remains":
				a.NonretiredMemberCount = 2
			case "unfinished":
				a.AcceptedUnfinishedTaskCount = 1
			case "unknown":
				a.UnknownOutcomeTaskCount = 1
			case "pending":
				run.PendingInteractionCount = 1
			case "writer":
				owner := "other"
				writer.OwnerRunId = &owner
			case "recovery":
				run.Recovery = nil
			case "missing-revision":
				a.SourceRevision = 0
			}
			err := publicationTerminal(root, a, run, writer)
			if (err == nil) != (change == "completed" || change == "aborted") {
				t.Fatal("terminal authority admission differs", change, err)
			}
		})
	}
}
