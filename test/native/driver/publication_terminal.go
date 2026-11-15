package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	rpc "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2/dolgoraev2connect"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

type publicationOracle struct {
	http       *http.Client
	root       *pb.RunRef
	controller *pb.ControllerCarrierRef
}

// The aggregate owns legacy member retirement. A caller-safe child row does
// not expose its lifecycle, Profile or server key.
func publicationTerminal(root *pb.RunRef, a *pb.OrchestratedSessionProjection, run *pb.RunProjection, writer *pb.WriterState) error {
	if root == nil || root.GetRunId() == "" || a == nil || run == nil || writer == nil ||
		a.SessionId == "" || !proto.Equal(a.PrimaryRun, root) ||
		a.AggregateRevision == 0 || a.SourceRevision != a.AggregateRevision ||
		a.CapturedAt == nil || a.CapturedAt.CheckValid() != nil ||
		a.Availability != pb.OrchestratedSessionAvailability_ORCHESTRATED_SESSION_AVAILABILITY_AVAILABLE ||
		a.Composition != pb.OrchestratedSessionComposition_ORCHESTRATED_SESSION_COMPOSITION_STANDALONE_PRIMARY ||
		a.NonretiredMemberCount != 1 || a.NonterminalSpawnCount != 0 || a.PendingApprovalCount != 0 ||
		a.AcceptedUnfinishedTaskCount != 0 || a.UnknownOutcomeTaskCount != 0 ||
		a.RecoveryClassification != pb.RecoveryClassification_RECOVERY_CLASSIFICATION_NONE ||
		a.RequiredAction != pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_NONE || a.GetCloseOperationId() == "" ||
		run.RunId != root.RunId || run.WorkspaceId != root.GetWorkspace().GetExpectedWorkspaceId() ||
		run.Lifecycle != pb.RunLifecycle_RUN_LIFECYCLE_CLOSED || run.ActiveTurn != nil || run.PendingInteractionCount != 0 ||
		run.GetWriterAuthority().GetState() != pb.WriterAuthorityState_WRITER_AUTHORITY_STATE_NONE ||
		run.GetRecovery().GetState() != pb.RecoveryState_RECOVERY_STATE_NOT_REQUIRED ||
		writer.WorkspaceId != run.WorkspaceId || writer.AuthorityState != pb.WriterAuthorityState_WRITER_AUTHORITY_STATE_NONE ||
		writer.GetOwnerRunId() != "" {
		return errors.New("publication terminal Root/aggregate/Writer identity or settlement differs")
	}
	complete := a.Lifecycle == pb.OrchestratedSessionLifecycle_ORCHESTRATED_SESSION_LIFECYCLE_COMPLETED &&
		a.CloseIntent == pb.SessionCloseIntent_SESSION_CLOSE_INTENT_COMPLETE &&
		a.CloseProgress == pb.SessionCloseProgress_SESSION_CLOSE_PROGRESS_COMPLETED
	abort := a.Lifecycle == pb.OrchestratedSessionLifecycle_ORCHESTRATED_SESSION_LIFECYCLE_ABORTED &&
		a.CloseIntent == pb.SessionCloseIntent_SESSION_CLOSE_INTENT_ABORT &&
		a.CloseProgress == pb.SessionCloseProgress_SESSION_CLOSE_PROGRESS_ABORTED
	if !complete && !abort {
		return errors.New("publication terminal close tuple differs")
	}
	return nil
}

func (r *runner) nativeTerminalProof(root string) (*pb.OrchestratedSessionProjection, *pb.RunProjection, *pb.WriterState) {
	oracle := r.nativePolicyOracle(root)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	options := []connect.ClientOption{connect.WithGRPC(), connect.WithReadMaxBytes(8 << 20), connect.WithSendMaxBytes(8 << 20)}
	context := &pb.RequestContext{ProtocolVersion: 2, ClientRequestId: uuid.NewString(), ClientInstanceId: uuid.NewString()}
	aggregate, err := rpc.NewOrchestrationServiceClient(oracle.http, "http://localhost", options...).GetOrchestratedSession(ctx, connect.NewRequest(&pb.GetOrchestratedSessionRequest{Context: context, RootRun: oracle.root, Controller: oracle.controller}))
	must(err)
	run, err := rpc.NewRunServiceClient(oracle.http, "http://localhost", options...).GetRun(ctx, connect.NewRequest(&pb.GetRunRequest{Context: context, Run: oracle.root}))
	must(err)
	writer, err := rpc.NewWriterServiceClient(oracle.http, "http://localhost", options...).GetWorkspaceWriterStatus(ctx, connect.NewRequest(&pb.GetWorkspaceWriterStatusRequest{Context: context, Workspace: oracle.root.Workspace}))
	must(err)
	must(publicationTerminal(oracle.root, aggregate.Msg.Session, run.Msg.Run, writer.Msg.Writer))
	return aggregate.Msg.Session, run.Msg.Run, writer.Msg.Writer
}

func (r *runner) publicationTerminalReceipt(proof *publicationReceipt, approval, session string) {
	aggregate, run, writer := r.nativeTerminalProof(proof.Root)
	encoding := protojson.MarshalOptions{UseProtoNames: true, EmitUnpopulated: true}
	a, err := encoding.Marshal(aggregate)
	must(err)
	b, err := encoding.Marshal(run)
	must(err)
	c, err := encoding.Marshal(writer)
	must(err)
	must(writeM2PrivateReceiptAtomic(filepath.Join(r.input.Home, "publication-terminal.json"), map[string]any{
		"schema": "gul.native-publication-terminal/v1", "request_sha256": proof.Request, "approval_sha256": approval,
		"gul_session_id": session, "root_run_id": proof.Root, "member_run_id": proof.Member, "task_id": proof.Task,
		"aggregate": json.RawMessage(a), "Root": json.RawMessage(b), "workspace_writer": json.RawMessage(c),
		"child_lifecycle_observed": false, "retirement_authority": "terminal aggregate",
	}))
}
