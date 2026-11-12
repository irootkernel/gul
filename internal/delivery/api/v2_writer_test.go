package api

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	v2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
	rpc "github.com/rootkernel/gul/api/generated/go/gul/v2/gulv2connect"
	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	bindingmodel "github.com/rootkernel/gul/internal/controller/model"
	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/provider"
	"github.com/rootkernel/gul/internal/storage"
	"github.com/rootkernel/gul/internal/workspace"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type apiReleasePort struct {
	provider.PublicV2Port
	run   *pb.RunProjection
	calls int
}

func (p *apiReleasePort) GetCapabilities(context.Context, *pb.GetCapabilitiesRequest) (*pb.GetCapabilitiesResponse, error) {
	return &pb.GetCapabilitiesResponse{Context: &pb.ResponseContext{ProtocolVersion: 2, ServerInstanceId: "api-writer"}, DolgoraeVersion: "0.1.4", DescriptorSha256: provider.H1Descriptor, SupportedMethods: append(provider.RequiredT2MethodsV2(), "WriterService.ReleaseWriter"), Features: &pb.RuntimeFeatureCapabilities{DurableWriterAuthority: true}, Lanes: &pb.LaneCapabilities{Items: []*pb.LaneCapability{{Lane: pb.ExecutionLane_EXECUTION_LANE_DEDICATED, WriterSupport: true}}}}, nil
}
func (p *apiReleasePort) GetRun(context.Context, *pb.GetRunRequest) (*pb.GetRunResponse, error) {
	return &pb.GetRunResponse{Run: proto.Clone(p.run).(*pb.RunProjection)}, nil
}
func (p *apiReleasePort) VerifyController(context.Context, *pb.VerifyControllerRequest) (*pb.VerifyControllerResponse, error) {
	return &pb.VerifyControllerResponse{RunId: p.run.RunId, Controller: proto.Clone(p.run.Controller).(*pb.ControllerProjection), VerifiedAt: timestamppb.Now()}, nil
}
func (p *apiReleasePort) GetWorkspaceWriterStatus(context.Context, *pb.GetWorkspaceWriterStatusRequest) (*pb.GetWorkspaceWriterStatusResponse, error) {
	return &pb.GetWorkspaceWriterStatusResponse{Writer: &pb.WriterState{WorkspaceId: "v2-provider", OwnerRunId: proto.String(p.run.RunId), AuthorityState: pb.WriterAuthorityState_WRITER_AUTHORITY_STATE_ACTIVE, WriterGeneration: 3, StateRevision: 5, Stamp: proto.Clone(p.run.Stamp).(*pb.ProjectionStamp), ExecutionLane: pb.ExecutionLane_EXECUTION_LANE_DEDICATED, ReconciliationAction: pb.ReconciliationAction_RECONCILIATION_ACTION_NONE}}, nil
}
func (p *apiReleasePort) GetOrchestratedSession(context.Context, *pb.GetOrchestratedSessionRequest) (*pb.GetOrchestratedSessionResponse, error) {
	return &pb.GetOrchestratedSessionResponse{Session: &pb.OrchestratedSessionProjection{SessionId: "v2-aggregate", PrimaryRun: &pb.RunRef{RunId: p.run.RunId, Workspace: &pb.WorkspaceRef{ExpectedWorkspaceId: "v2-provider"}}, AggregateRevision: 1, SourceRevision: 1, CapturedAt: timestamppb.Now(), Lifecycle: pb.OrchestratedSessionLifecycle_ORCHESTRATED_SESSION_LIFECYCLE_ACTIVE, CloseIntent: pb.SessionCloseIntent_SESSION_CLOSE_INTENT_NONE, CloseProgress: pb.SessionCloseProgress_SESSION_CLOSE_PROGRESS_NONE, RequiredAction: pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_NONE, RecoveryClassification: pb.RecoveryClassification_RECOVERY_CLASSIFICATION_NONE, Availability: pb.OrchestratedSessionAvailability_ORCHESTRATED_SESSION_AVAILABILITY_AVAILABLE}}, nil
}
func (p *apiReleasePort) ListPendingInteractions(context.Context, *pb.ListPendingInteractionsRequest) (*pb.ListPendingInteractionsResponse, error) {
	return &pb.ListPendingInteractionsResponse{Stamp: proto.Clone(p.run.Stamp).(*pb.ProjectionStamp)}, nil
}
func (p *apiReleasePort) ReleaseWriter(_ context.Context, q *pb.ReleaseWriterRequest) (*pb.WriterState, error) {
	p.calls++
	if q.ExpectedStateRevision != 7 || q.GetController().GetExpectedControllerId() != "api-controller" {
		return nil, errors.New("wrong request binding")
	}
	return nil, errors.New("fixture response lost")
}
func TestV2WriterAuthenticatedReleaseAndSafeCurrentHolder(t *testing.T) {
	f, e := readFixture(t)
	credential := storage.ControllerCredential{BindingReference: storage.BindingReference{BindingID: "v2-binding", SubjectID: "owner", CredentialKey: "api-controller.json", ExpectedControllerID: "api-controller", Health: "healthy"}, Generation: 1, InstanceID: "inst-1", FileIdentity: storage.FileIdentity{Device: 1, Inode: 1, Size: 64, Modified: 1}}
	if err := f.store.Presentation().RegisterCredential(t.Context(), credential); err != nil {
		t.Fatal(err)
	}
	controllers := &apiV2ControllerStore{store: f.store, bindings: map[string]engine.AllocatedCredential{"owner\x00v2-binding": {BindingID: "v2-binding", ControllerID: "api-controller", Generation: 1, InstanceID: "inst-1", Carrier: bindingmodel.Carrier{AbsolutePath: "/private/fixture/api-controller.json", ControllerID: "api-controller", Generation: 1}}}}
	revalidator := apiV2Revalidator{entry: workspace.Attachment{SubjectID: "owner", ID: "v2-workspace", CanonicalRoot: f.fileRoot, ProviderID: "v2-provider"}}
	run := apiV2RunProjection("v2-run", "api-controller", 7)
	run.Controller.InstanceId = "inst-1"
	run.Controller.SubjectId = proto.String("owner")
	run.RecordCompatibility = pb.RecordCompatibility_RECORD_COMPATIBILITY_MODERN
	run.ExecutionLane = pb.ExecutionLane_EXECUTION_LANE_DEDICATED
	run.WriterAuthority.WriterGeneration = 3
	run.WriterAuthority.ReconciliationAction = pb.ReconciliationAction_RECONCILIATION_ACTION_NONE
	run.Stamp.WriterStateRevision = 5
	run.BackgroundExecution = &pb.BackgroundExecutionProjection{State: pb.BackgroundExecutionState_BACKGROUND_EXECUTION_STATE_VERIFIED_ABSENT}
	run.Recovery = &pb.RecoveryProjection{State: pb.RecoveryState_RECOVERY_STATE_NOT_REQUIRED, RequiredAction: pb.RecoveryAction_RECOVERY_ACTION_NONE}
	port := &apiReleasePort{run: run}
	e.AttachV2(port, engine.V2WriteStore{}, revalidator, controllers, nil, "")
	token, csrf := loginFixture(t, f, "")
	tick := time.Now()
	f.boundary.now = func() time.Time { tick = tick.Add(2 * time.Second); return tick }
	client := rpc.NewOperatorServiceClient(f.server.Client(), f.server.URL)
	state, err := client.GetOperatorState(t.Context(), authHeaders(f, &v2.GetOperatorStateRequest{SessionId: "v2-session"}, token, csrf))
	if err != nil || !state.Msg.CanReleaseWriter || !state.Msg.WriterOwned || len(state.Msg.WriterOwnerRef) != 64 || strings.Contains(state.Msg.String(), "v2-run") {
		t.Fatal("unsafe or missing current holder", state, err)
	}
	for range 2 {
		out, err := client.ReleaseWriter(t.Context(), authHeaders(f, &v2.ReleaseWriterRequest{SessionId: "v2-session", ClientRequestId: "release-once", Confirmed: true}, token, csrf))
		if err != nil || out.Msg.Status != v2.RunActionStatus_RUN_ACTION_STATUS_UNKNOWN {
			t.Fatal("typed release lost uncertainty", out, err)
		}
	}
	after, err := client.GetOperatorState(t.Context(), authHeaders(f, &v2.GetOperatorStateRequest{SessionId: "v2-session"}, token, csrf))
	if err != nil || !after.Msg.ReleaseOutcomeUnknown || after.Msg.OutcomeUnknown || after.Msg.CanReleaseWriter || !after.Msg.CanClose || port.calls != 1 {
		t.Fatal("unknown release blocked independent action or replayed", after, err, port.calls)
	}
}
