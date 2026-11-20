package host

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	v1 "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v1"
	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"github.com/rootkernel/gul/contract/scenario"
	"github.com/rootkernel/gul/internal/controller"
	session "github.com/rootkernel/gul/internal/controller/model"
	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/provider"
	"github.com/rootkernel/gul/internal/storage"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type adoptionV2Port struct {
	provider.PublicV2Port
	run                                    *pb.RunProjection
	card                                   *pb.ControllerInteraction
	profile                                *pb.ProfileProjection
	fail                                   string
	verifyHook                             func() error
	verifies, profiles, details, timelines int
}

func (p *adoptionV2Port) context() *pb.ResponseContext {
	return &pb.ResponseContext{ProtocolVersion: 2, ServerInstanceId: "adoption-server"}
}
func (p *adoptionV2Port) GetCapabilities(context.Context, *pb.GetCapabilitiesRequest) (*pb.GetCapabilitiesResponse, error) {
	return &pb.GetCapabilitiesResponse{Context: p.context(), DescriptorSha256: provider.H1Descriptor, SupportedMethods: provider.RequiredT2MethodsV2(), Interactions: &pb.InteractionCapabilities{MaximumResponseBytes: 65536, MaximumSafePayloadBytes: 65536, Items: []*pb.InteractionCapability{{Kind: pb.InteractionKind_INTERACTION_KIND_USER_INPUT, Support: pb.InteractionSupport_INTERACTION_SUPPORT_SUPPORTED}}}}, nil
}
func (p *adoptionV2Port) InspectWorkspace(_ context.Context, q *pb.InspectWorkspaceRequest) (*pb.InspectWorkspaceResponse, error) {
	return &pb.InspectWorkspaceResponse{Context: p.context(), WorkspaceId: "workspace", CanonicalPath: &pb.PathProjection{Value: &pb.PathProjection_Utf8Path{Utf8Path: q.AbsolutePath}}, Status: pb.WorkspaceInspectionStatus_WORKSPACE_INSPECTION_STATUS_COMPATIBLE}, nil
}
func (p *adoptionV2Port) GetRun(context.Context, *pb.GetRunRequest) (*pb.GetRunResponse, error) {
	return &pb.GetRunResponse{Context: p.context(), Run: proto.Clone(p.run).(*pb.RunProjection)}, nil
}
func (p *adoptionV2Port) VerifyController(_ context.Context, q *pb.VerifyControllerRequest) (*pb.VerifyControllerResponse, error) {
	p.verifies++
	if p.verifyHook != nil {
		if err := p.verifyHook(); err != nil {
			return nil, err
		}
	}
	if p.fail == "verify" {
		return nil, errors.New("injected verification refusal")
	}
	if q.GetController().GetExpectedControllerId() != p.run.GetController().GetControllerId() {
		return nil, errors.New("wrong Controller")
	}
	return &pb.VerifyControllerResponse{Context: p.context(), RunId: p.run.RunId, Controller: proto.Clone(p.run.Controller).(*pb.ControllerProjection), VerifiedAt: timestamppb.Now()}, nil
}
func (p *adoptionV2Port) GetOrchestratedSession(context.Context, *pb.GetOrchestratedSessionRequest) (*pb.GetOrchestratedSessionResponse, error) {
	return &pb.GetOrchestratedSessionResponse{Context: p.context(), Session: &pb.OrchestratedSessionProjection{SessionId: "provider-session", PrimaryRun: &pb.RunRef{RunId: "run", Workspace: &pb.WorkspaceRef{ExpectedWorkspaceId: "workspace"}}, AggregateRevision: 1, SourceRevision: 1, CapturedAt: timestamppb.Now(), Lifecycle: pb.OrchestratedSessionLifecycle_ORCHESTRATED_SESSION_LIFECYCLE_ACTIVE, CloseIntent: pb.SessionCloseIntent_SESSION_CLOSE_INTENT_NONE, CloseProgress: pb.SessionCloseProgress_SESSION_CLOSE_PROGRESS_NONE, RequiredAction: pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_NONE, RecoveryClassification: pb.RecoveryClassification_RECOVERY_CLASSIFICATION_NONE, Availability: pb.OrchestratedSessionAvailability_ORCHESTRATED_SESSION_AVAILABILITY_AVAILABLE}}, nil
}
func (p *adoptionV2Port) GetWorkspaceWriterStatus(context.Context, *pb.GetWorkspaceWriterStatusRequest) (*pb.GetWorkspaceWriterStatusResponse, error) {
	if p.fail == "writer" {
		return nil, errors.New("injected Writer read failure")
	}
	return &pb.GetWorkspaceWriterStatusResponse{Writer: &pb.WriterState{WorkspaceId: "workspace", AuthorityState: pb.WriterAuthorityState_WRITER_AUTHORITY_STATE_NONE, Stamp: &pb.ProjectionStamp{}}}, nil
}
func (p *adoptionV2Port) ListPendingInteractions(context.Context, *pb.ListPendingInteractionsRequest) (*pb.ListPendingInteractionsResponse, error) {
	return &pb.ListPendingInteractionsResponse{Context: p.context(), Stamp: proto.Clone(p.run.Stamp).(*pb.ProjectionStamp), Items: []*pb.InteractionSummary{proto.Clone(p.card.Summary).(*pb.InteractionSummary)}}, nil
}
func (p *adoptionV2Port) GetControllerInteraction(context.Context, *pb.GetControllerInteractionRequest) (*pb.GetControllerInteractionResponse, error) {
	p.details++
	if p.fail == "card" {
		return nil, errors.New("injected card failure")
	}
	return &pb.GetControllerInteractionResponse{Context: p.context(), Interaction: proto.Clone(p.card).(*pb.ControllerInteraction)}, nil
}
func (p *adoptionV2Port) GetProfile(_ context.Context, q *pb.GetProfileRequest) (*pb.GetProfileResponse, error) {
	p.profiles++
	if p.fail == "profile" {
		return nil, errors.New("injected profile failure")
	}
	if p.profile != nil {
		return &pb.GetProfileResponse{Context: p.context(), Profile: proto.Clone(p.profile).(*pb.ProfileProjection)}, nil
	}
	return &pb.GetProfileResponse{Context: p.context(), Profile: &pb.ProfileProjection{Name: q.ProfileName, Compatibility: pb.ProfileCompatibility_PROFILE_COMPATIBILITY_COMPATIBLE}}, nil
}
func (p *adoptionV2Port) ListRunTimelineItems(context.Context, *pb.ListRunTimelineItemsRequest) (*pb.ListRunTimelineItemsResponse, error) {
	p.timelines++
	if p.fail == "timeline" {
		return nil, errors.New("injected timeline failure")
	}
	page := &pb.ListRunTimelineItemsResponse{Context: p.context(), CapturedHeadCursor: "7", CompletePage: true}
	for range 4 {
		page.EncodedByteLength = uint32(proto.Size(page))
	}
	return page, nil
}

type selectedController string

func (p selectedController) PickFile(context.Context, string) (string, error) { return string(p), nil }

func adoptionV2Fixture(t *testing.T) (*Runtime, *storage.Store, *adoptionV2Port, session.Binding, string, string) {
	t.Helper()
	root, err := os.MkdirTemp("/private/tmp", "gul-adoption-v2-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(root) })
	home, work := filepath.Join(root, "home"), filepath.Join(root, "work")
	for _, dir := range []string{home, work} {
		if err = os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	db, err := storage.Open(t.Context(), filepath.Join(root, "gul.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err = db.Auth().CreateAccount(t.Context(), "owner", time.Now()); err != nil {
		t.Fatal(err)
	}
	legacyCaps, err := scenario.NewRealtime().GetCapabilities(t.Context(), &v1.GetCapabilitiesRequest{MinimumProtocolVersion: 1, MaximumProtocolVersion: 1})
	if err != nil {
		t.Fatal(err)
	}
	carriers, err := controller.New(t.Context(), db, home, []string{work}, legacyCaps)
	if err != nil {
		t.Fatal(err)
	}
	meta, err := carriers.Create(t.Context(), "owner", "preprovisioned")
	if err != nil {
		t.Fatal(err)
	}
	carrier, err := carriers.Resolve(t.Context(), "owner", meta.BindingID)
	if err != nil {
		t.Fatal(err)
	}
	stamp := &pb.ProjectionStamp{CapturedHeadCursor: "7", RunStateRevision: 7, InteractionStateRevision: 2}
	p := &adoptionV2Port{run: &pb.RunProjection{RecordCompatibility: pb.RecordCompatibility_RECORD_COMPATIBILITY_MODERN, RunId: "run", WorkspaceId: "workspace", Controller: &pb.ControllerProjection{ControllerId: carrier.ControllerID, Generation: carrier.Generation, InstanceId: meta.InstanceID, Kind: pb.ControllerKind_CONTROLLER_KIND_INTERACTIVE_CLIENT, SubjectId: proto.String("owner")}, ControlMode: pb.ControlMode_CONTROL_MODE_DIRECT_INTERACTIVE, RequestedMode: pb.CreationMode_CREATION_MODE_WRITABLE, Lifecycle: pb.RunLifecycle_RUN_LIFECYCLE_IDLE, StateRevision: 7, EventCursor: "7", Stamp: stamp, Configuration: &pb.RunConfigurationProjection{ProfileName: "profile"}, PendingInteractionCount: 1}}
	p.card = &pb.ControllerInteraction{Summary: &pb.InteractionSummary{InteractionId: "question", RunId: "run", Kind: pb.InteractionKind_INTERACTION_KIND_USER_INPUT, Status: pb.InteractionStatus_INTERACTION_STATUS_PENDING, ControllerKind: pb.ControllerKind_CONTROLLER_KIND_INTERACTIVE_CLIENT, StateRevision: 2, CreatedAt: timestamppb.Now(), SafeTitle: "Question"}, Stamp: proto.Clone(stamp).(*pb.ProjectionStamp), ResponseSchemaId: "dolgorae.interaction.user-input/v1", Payload: &pb.ControllerInteraction_UserInput{UserInput: &pb.UserInputInteraction{IsBlocking: true, Questions: []*pb.InteractionQuestion{{Id: "q", Question: "Continue?"}}}}}
	caps, _ := p.GetCapabilities(t.Context(), nil)
	r, err := NewRuntimeV2(db, RuntimeConfig{V2Port: p, Carriers: carriers, Roots: []string{work}, V2WriteRoot: filepath.Join(root, "v2-writes")}, caps)
	if err != nil {
		t.Fatal(err)
	}
	w, err := r.Workspaces.RegisterFromAllowlistPath(t.Context(), "owner", "root-1", ".")
	if err != nil {
		t.Fatal(err)
	}
	b, err := db.Presentation().InsertBinding(t.Context(), session.Binding{SubjectID: "owner", ID: "local-session", WorkspaceID: w.ID, RunID: "run", ControllerBindingID: meta.BindingID, ProviderSessionID: "provider-session"})
	if err != nil {
		t.Fatal(err)
	}
	// A fixture provisions a second file beforehand; the product picker never copies it.
	body, err := os.ReadFile(carrier.AbsolutePath)
	if err != nil {
		t.Fatal(err)
	}
	selected := filepath.Join(filepath.Dir(carrier.AbsolutePath), "adopted.json")
	if err = os.WriteFile(selected, body, 0600); err != nil {
		t.Fatal(err)
	}
	clear(body)
	return r, db, p, b, selected, root
}

func TestV2AdoptionRetainsUnverifiedAcceptedBindingBelowCreationFloor(t *testing.T) {
	r, db, p, old, selected, _ := adoptionV2Fixture(t)
	p.profile = &pb.ProfileProjection{Name: "profile", RuntimeVersion: proto.String("0.164.0"),
		Compatibility: pb.ProfileCompatibility_PROFILE_COMPATIBILITY_UNVERIFIED}
	if err := r.AdoptControllerFromPicker(t.Context(), "owner", old.ID, selectedController(selected)); err != nil {
		t.Fatal("new-creation floor blocked existing binding", err)
	}
	current, err := db.Presentation().Binding(t.Context(), "owner", old.ID)
	if err != nil || current.RunID != old.RunID || current.ProviderSessionID != old.ProviderSessionID {
		t.Fatal("adoption changed original runtime identity", current, err)
	}
	if pending, err := db.Presentation().ControllerRefreshPending(t.Context(), current.ControllerBindingID); err != nil || pending {
		t.Fatal("complete authorized refresh remained pending", pending, err)
	}
}

func TestV2AdoptionRefreshFailureSurvivesRestartAndNeverAuthorizesWrites(t *testing.T) {
	for _, failure := range []string{"profile", "card", "timeline", "writer"} {
		t.Run(failure, func(t *testing.T) {
			r, db, p, old, selected, root := adoptionV2Fixture(t)
			p.fail = failure
			if err := r.AdoptControllerFromPicker(t.Context(), "owner", old.ID, selectedController(selected)); err == nil {
				t.Fatal("failed dependent read reported success")
			}
			current, err := db.Presentation().Binding(t.Context(), "owner", old.ID)
			if err != nil || current.ControllerBindingID == old.ControllerBindingID {
				t.Fatal("failure did not follow binding CAS", err)
			}
			if _, err = db.Presentation().ControllerCredential(t.Context(), "owner", old.ControllerBindingID); err != nil {
				t.Fatal("lost original reference", err)
			}
			if pending, err := db.Presentation().ControllerRefreshPending(t.Context(), current.ControllerBindingID); err != nil || !pending {
				t.Fatal("lost durable refresh obligation", pending, err)
			}
			if _, _, err = r.Reads.Controllers.Resolve(t.Context(), "owner", current.ControllerBindingID); err == nil {
				t.Fatal("pending refresh allowed a write carrier")
			}
			if err = db.Close(); err != nil {
				t.Fatal(err)
			}
			reopened, err := storage.Open(t.Context(), filepath.Join(root, "gul.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer reopened.Close()
			carriers, err := controller.New(t.Context(), reopened, filepath.Join(root, "home"), []string{filepath.Join(root, "work")}, func() *v1.GetCapabilitiesResponse {
				c, _ := scenario.NewRealtime().GetCapabilities(t.Context(), &v1.GetCapabilitiesRequest{MinimumProtocolVersion: 1, MaximumProtocolVersion: 1})
				return c
			}())
			if err != nil {
				t.Fatal(err)
			}
			caps, _ := p.GetCapabilities(t.Context(), nil)
			restarted, err := NewRuntimeV2(reopened, RuntimeConfig{V2Port: p, Carriers: carriers, Roots: []string{filepath.Join(root, "work")}}, caps)
			if err != nil {
				t.Fatal(err)
			}
			if _, _, err = restarted.Reads.Controllers.Resolve(t.Context(), "owner", current.ControllerBindingID); err == nil {
				t.Fatal("restart bypassed refresh fence")
			}
			if _, err = (readAuthority{restarted}).Resolve(t.Context(), current); err == nil {
				t.Fatal("restart ignored failed dependent read")
			}
			p.fail = ""
			if _, err = (readAuthority{restarted}).Resolve(t.Context(), current); err != nil {
				t.Fatal("fresh complete reads did not restore observation", err, p.profiles, p.details, p.timelines)
			}
			if _, _, err = restarted.Reads.Controllers.Resolve(t.Context(), "owner", current.ControllerBindingID); err != nil {
				t.Fatal("completed refresh did not reopen current carrier", err)
			}
			if pending, _ := reopened.Presentation().ControllerRefreshPending(t.Context(), current.ControllerBindingID); pending {
				t.Fatal("completed refresh stayed pending")
			}
		})
	}
}

func TestV2AdoptionRetainsOriginalReleaseAndFencesOldReadCommit(t *testing.T) {
	r, db, _, old, selected, _ := adoptionV2Fixture(t)
	bound, err := (readAuthority{r}).Resolve(t.Context(), old)
	if err != nil {
		t.Fatal(err)
	}
	attempt, dispatch, err := db.Engine().BeginV2Release(t.Context(), bound, "old-release", 7, provider.WriterStatusV2{StateRevision: 3, WriterGeneration: 1})
	if err != nil || !dispatch {
		t.Fatal("reserve original release", err)
	}
	if err = db.Engine().FinishV2Release(t.Context(), attempt.OperationID, ""); err != nil {
		t.Fatal(err)
	}
	if err = r.AdoptControllerFromPicker(t.Context(), "owner", old.ID, selectedController(selected)); err != nil {
		t.Fatal(err)
	}
	current, err := db.Presentation().Binding(t.Context(), "owner", old.ID)
	if err != nil || current.ControllerBindingID == old.ControllerBindingID {
		t.Fatal("no replacement", err)
	}
	retained, err := db.Attempts().Mutation(t.Context(), attempt.OperationID)
	if err != nil || retained.State != "outcome_unknown" || len(retained.ControllerReferences) != 1 || retained.ControllerReferences[0].BindingID != old.ControllerBindingID {
		t.Fatal("adoption retargeted uncertainty", err, retained)
	}
	state, err := r.Reads.OperatorState(t.Context(), "owner", old.ID)
	if err != nil || !state.ReleaseOutcomeUnknown || !state.OriginalScopeUnavailable || state.CanReleaseWriter {
		t.Fatal("old writer uncertainty lost typed original scope", state, err)
	}
	if err = db.Engine().FinishV2Release(t.Context(), attempt.OperationID, "writer_state:4"); err == nil {
		t.Fatal("new binding settled old release")
	}
	if pending, err := r.Reads.HasUnresolvedRelease(t.Context(), "owner", old.ID); err != nil || !pending {
		t.Fatal("replacement hid retained uncertainty", err)
	}
	if err = db.Engine().Commit(t.Context(), "owner", old.ID, engine.Batch{BindingID: old.ControllerBindingID, HistoryOnly: true, HistoryStatus: "ready"}); !errors.Is(err, engine.ErrConflict) {
		t.Fatal("old actor committed after replacement", err)
	}
	if err = db.Engine().Commit(t.Context(), "owner", old.ID, engine.Batch{BindingID: current.ControllerBindingID, HistoryOnly: true, HistoryStatus: "ready"}); err != nil {
		t.Fatal("current actor commit rejected", err)
	}
}

func TestV2AdoptionRefusesExternalSelectionAndVerificationBeforeCAS(t *testing.T) {
	r, db, p, b, selected, root := adoptionV2Fixture(t)
	for _, path := range []string{filepath.Join(root, "outside.json"), filepath.Dir(selected) + "/../adopted.json", "adopted.json"} {
		if err := r.AdoptControllerFromPicker(t.Context(), "owner", b.ID, selectedController(path)); err == nil {
			t.Fatal("accepted external selection")
		}
	}
	if p.verifies != 0 {
		t.Fatal("external selection reached provider")
	}
	p.fail = "verify"
	if err := r.AdoptControllerFromPicker(t.Context(), "owner", b.ID, selectedController(selected)); err == nil {
		t.Fatal("verification refusal accepted")
	}
	current, err := db.Presentation().Binding(t.Context(), "owner", b.ID)
	if err != nil || current.ControllerBindingID != b.ControllerBindingID {
		t.Fatal("failed verification changed binding", err)
	}
	if p.profiles != 0 || p.details != 0 || p.timelines != 0 {
		t.Fatal("verification refusal passed CAS")
	}
}
