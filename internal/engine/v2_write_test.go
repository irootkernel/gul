package engine_test

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	publicv2 "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	appconfig "github.com/rootkernel/gul/internal/config"
	session "github.com/rootkernel/gul/internal/controller/model"
	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/provider"
	"github.com/rootkernel/gul/internal/storage"
	"github.com/rootkernel/gul/internal/workspace"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

type fakeRevalidator struct {
	mu          sync.Mutex
	attachments map[string]workspace.Attachment
}

func (r *fakeRevalidator) Revalidate(_ context.Context, subjectID, workspaceID string) (workspace.Attachment, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	w, ok := r.attachments[subjectID+"\x00"+workspaceID]
	if !ok {
		return workspace.Attachment{}, engine.ErrNotFound
	}
	return w, nil
}

type fakeControllerStore struct {
	mu       sync.Mutex
	seq      int
	store    *storage.Store
	bindings map[string]engine.AllocatedCredential
}

func (c *fakeControllerStore) Allocate(ctx context.Context, subject string) (engine.AllocatedCredential, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.bindings == nil {
		c.bindings = make(map[string]engine.AllocatedCredential)
	}
	c.seq++
	id := "cred-" + string(rune('a'+c.seq-1))
	if c.store != nil {
		if err := c.store.Presentation().RegisterCredential(ctx, storage.ControllerCredential{
			BindingReference: storage.BindingReference{
				BindingID:            id,
				SubjectID:            subject,
				CredentialKey:        "controllers/" + id,
				ExpectedControllerID: "ctrl-" + id,
				Health:               "healthy",
			},
			Generation:   1,
			InstanceID:   "inst-1",
			FileIdentity: storage.FileIdentity{Device: 1, Inode: uint64(c.seq), Size: 64, Modified: 1},
		}); err != nil {
			return engine.AllocatedCredential{}, err
		}
	}
	cred := engine.AllocatedCredential{
		BindingID:    id,
		ControllerID: "ctrl-" + id,
		Generation:   1,
		InstanceID:   "inst-1",
		Carrier: session.Carrier{
			AbsolutePath: "/private/carrier/path/CANARY-CARRIER-PATH-" + id + ".json",
			ControllerID: "ctrl-" + id,
			Generation:   1,
		},
	}
	c.bindings[subject+"\x00"+id] = cred
	return cred, nil
}

func (c *fakeControllerStore) Resolve(_ context.Context, subject, bindingID string) (session.Carrier, string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	cred, ok := c.bindings[subject+"\x00"+bindingID]
	if !ok {
		return session.Carrier{}, "", errors.New("carrier not found")
	}
	return cred.Carrier, cred.InstanceID, nil
}

type stubV2Port struct {
	mu             sync.Mutex
	getProfileFn   func(context.Context, *publicv2.GetProfileRequest) (*publicv2.GetProfileResponse, error)
	validateProvFn func(context.Context, *publicv2.ValidateProvisioningRequest) (*publicv2.ValidateProvisioningResponse, error)
	startRunFn     func(context.Context, *publicv2.StartRunRequest) (*publicv2.StartRunResponse, error)
	getRunFn       func(context.Context, *publicv2.GetRunRequest) (*publicv2.GetRunResponse, error)
	submitTurnFn   func(context.Context, *publicv2.SubmitTurnRequest) (*publicv2.SubmitTurnAccepted, error)
	lookupOpFn     func(context.Context, *publicv2.LookupOperationRequest) (*publicv2.LookupOperationResponse, error)
	startRequests  []*publicv2.StartRunRequest
	submitRequests []*publicv2.SubmitTurnRequest
	lookupRequests []*publicv2.LookupOperationRequest
}

func (s *stubV2Port) GetCapabilities(context.Context, *publicv2.GetCapabilitiesRequest) (*publicv2.GetCapabilitiesResponse, error) {
	return &publicv2.GetCapabilitiesResponse{}, nil
}
func (s *stubV2Port) InspectWorkspace(context.Context, *publicv2.InspectWorkspaceRequest) (*publicv2.InspectWorkspaceResponse, error) {
	return nil, errors.New("unimplemented")
}
func (s *stubV2Port) ListProfiles(context.Context, *publicv2.ListProfilesRequest) (*publicv2.ListProfilesResponse, error) {
	return nil, errors.New("unimplemented")
}
func (s *stubV2Port) GetProfile(ctx context.Context, req *publicv2.GetProfileRequest) (*publicv2.GetProfileResponse, error) {
	s.mu.Lock()
	fn := s.getProfileFn
	s.mu.Unlock()
	if fn != nil {
		return fn(ctx, req)
	}
	return &publicv2.GetProfileResponse{Context: &publicv2.ResponseContext{ServerInstanceId: "inst-1"},
		Profile: &publicv2.ProfileProjection{Name: "default", RuntimeVersion: proto.String("0.172.0"),
			Compatibility:           publicv2.ProfileCompatibility_PROFILE_COMPATIBILITY_COMPATIBLE,
			SupportedExecutionLanes: []publicv2.ExecutionLane{publicv2.ExecutionLane_EXECUTION_LANE_DEDICATED},
			Models:                  []*publicv2.ModelCapability{{ModelId: "gpt-5", SupportedEfforts: []string{"low", "medium", "high"}}}}}, nil
}
func (s *stubV2Port) ValidateProvisioning(ctx context.Context, req *publicv2.ValidateProvisioningRequest) (*publicv2.ValidateProvisioningResponse, error) {
	s.mu.Lock()
	fn := s.validateProvFn
	s.mu.Unlock()
	if fn != nil {
		return fn(ctx, req)
	}
	return &publicv2.ValidateProvisioningResponse{Context: &publicv2.ResponseContext{ServerInstanceId: "inst-1"}, Captured: req.GetInput()}, nil
}
func (s *stubV2Port) StartRun(ctx context.Context, req *publicv2.StartRunRequest) (*publicv2.StartRunResponse, error) {
	s.mu.Lock()
	s.startRequests = append(s.startRequests, req)
	fn := s.startRunFn
	s.mu.Unlock()
	if fn != nil {
		return fn(ctx, req)
	}
	return nil, errors.New("unimplemented")
}
func (s *stubV2Port) ListRuns(context.Context, *publicv2.ListRunsRequest) (*publicv2.ListRunsResponse, error) {
	return nil, errors.New("unimplemented")
}
func (s *stubV2Port) GetRun(ctx context.Context, req *publicv2.GetRunRequest) (*publicv2.GetRunResponse, error) {
	s.mu.Lock()
	fn := s.getRunFn
	s.mu.Unlock()
	if fn != nil {
		return fn(ctx, req)
	}
	return nil, errors.New("unimplemented")
}
func (s *stubV2Port) SubmitTurn(ctx context.Context, req *publicv2.SubmitTurnRequest) (*publicv2.SubmitTurnAccepted, error) {
	s.mu.Lock()
	s.submitRequests = append(s.submitRequests, req)
	fn := s.submitTurnFn
	s.mu.Unlock()
	if fn != nil {
		return fn(ctx, req)
	}
	return nil, errors.New("unimplemented")
}
func (s *stubV2Port) LookupOperation(ctx context.Context, req *publicv2.LookupOperationRequest) (*publicv2.LookupOperationResponse, error) {
	s.mu.Lock()
	s.lookupRequests = append(s.lookupRequests, req)
	fn := s.lookupOpFn
	s.mu.Unlock()
	if fn != nil {
		return fn(ctx, req)
	}
	return nil, errors.New("unimplemented")
}
func (s *stubV2Port) WatchRunEvents(context.Context, *publicv2.WatchRunEventsRequest) (provider.EventStreamV2, error) {
	return nil, errors.New("unimplemented")
}
func (s *stubV2Port) ListRunTimelineItems(context.Context, *publicv2.ListRunTimelineItemsRequest) (*publicv2.ListRunTimelineItemsResponse, error) {
	return nil, errors.New("unimplemented")
}
func (s *stubV2Port) ListPendingInteractions(context.Context, *publicv2.ListPendingInteractionsRequest) (*publicv2.ListPendingInteractionsResponse, error) {
	return nil, errors.New("unimplemented")
}
func (s *stubV2Port) GetControllerInteraction(context.Context, *publicv2.GetControllerInteractionRequest) (*publicv2.GetControllerInteractionResponse, error) {
	return nil, errors.New("unimplemented")
}
func (s *stubV2Port) ResolveInteraction(context.Context, *publicv2.ResolveInteractionRequest) (*publicv2.ResolveInteractionResponse, error) {
	return nil, errors.New("unimplemented")
}
func (s *stubV2Port) InterruptTurn(context.Context, *publicv2.InterruptTurnRequest) (*publicv2.RunMutationResponse, error) {
	return nil, errors.New("unimplemented")
}
func (s *stubV2Port) CloseRun(context.Context, *publicv2.CloseRunRequest) (*publicv2.RunMutationResponse, error) {
	return nil, errors.New("unimplemented")
}
func (s *stubV2Port) RecoverRun(context.Context, *publicv2.RecoverRunRequest) (*publicv2.RunMutationResponse, error) {
	return nil, errors.New("unimplemented")
}
func (s *stubV2Port) ReconcileRun(context.Context, *publicv2.ReconcileRunRequest) (*publicv2.RunMutationResponse, error) {
	return nil, errors.New("unimplemented")
}
func (s *stubV2Port) GetWorkspaceWriterStatus(context.Context, *publicv2.GetWorkspaceWriterStatusRequest) (*publicv2.GetWorkspaceWriterStatusResponse, error) {
	return nil, errors.New("unimplemented")
}
func (s *stubV2Port) GetOrchestratedSession(context.Context, *publicv2.GetOrchestratedSessionRequest) (*publicv2.GetOrchestratedSessionResponse, error) {
	return nil, errors.New("unimplemented")
}
func (s *stubV2Port) GetArtifact(context.Context, *publicv2.GetArtifactRequest) (*publicv2.GetArtifactResponse, error) {
	return nil, errors.New("unimplemented")
}
func (s *stubV2Port) ReadArtifactChunk(context.Context, *publicv2.ReadArtifactChunkRequest) (*publicv2.ReadArtifactChunkResponse, error) {
	return nil, errors.New("unimplemented")
}
func (s *stubV2Port) VerifyController(context.Context, *publicv2.VerifyControllerRequest) (*publicv2.VerifyControllerResponse, error) {
	return nil, errors.New("unimplemented")
}

func makeRunProjection(runID, wsID, ctrlID string, gen uint64, mode publicv2.CreationMode, rev uint64, cursor string, lifecycle publicv2.RunLifecycle, active bool) *publicv2.RunProjection {
	eff := publicv2.EffectiveAccess_EFFECTIVE_ACCESS_WRITE
	writerState := publicv2.WriterAuthorityState_WRITER_AUTHORITY_STATE_ACTIVE
	if mode == publicv2.CreationMode_CREATION_MODE_READ_ONLY {
		eff = publicv2.EffectiveAccess_EFFECTIVE_ACCESS_READ
		writerState = publicv2.WriterAuthorityState_WRITER_AUTHORITY_STATE_NONE
	}
	out := &publicv2.RunProjection{
		RunId:         runID,
		WorkspaceId:   wsID,
		Lifecycle:     lifecycle,
		StateRevision: rev,
		EventCursor:   cursor,
		Stamp: &publicv2.ProjectionStamp{
			CapturedHeadCursor:       cursor,
			RunStateRevision:         rev,
			WriterStateRevision:      1,
			InteractionStateRevision: 1,
		},
		ControlMode:         publicv2.ControlMode_CONTROL_MODE_DIRECT_INTERACTIVE,
		RequestedMode:       mode,
		RecordCompatibility: publicv2.RecordCompatibility_RECORD_COMPATIBILITY_MODERN,
		Controller: &publicv2.ControllerProjection{
			ControllerId: ctrlID,
			Kind:         publicv2.ControllerKind_CONTROLLER_KIND_INTERACTIVE_CLIENT,
			Generation:   gen,
		},
		WriterAuthority: &publicv2.WriterAuthorityProjection{
			State: writerState,
		},
		EffectivePolicy: &publicv2.EffectivePolicyProjection{
			Access: eff,
		},
		Configuration: &publicv2.RunConfigurationProjection{
			ProfileName: "default",
		},
	}
	if active {
		out.ActiveTurn = &publicv2.TurnProjection{TurnId: "turn-active"}
	}
	return out
}

func makeProvisioningSnapshot(wsID, root string, mode publicv2.CreationMode, model, effort string) *publicv2.ProvisioningInput {
	return &publicv2.ProvisioningInput{
		Workspace: &publicv2.WorkspaceRef{
			AbsolutePath:        root,
			ExpectedWorkspaceId: wsID,
		},
		Selection: &publicv2.ProvisioningSelection{
			ProfileName:          "default",
			RoleName:             "general",
			PolicyName:           "default",
			PolicySnapshotDigest: "sha256:3333333333333333333333333333333333333333333333333333333333333333",
			Configuration: &publicv2.AdmittedConfiguration{
				ExecutionLane:             publicv2.ExecutionLane_EXECUTION_LANE_DEDICATED,
				PurposeKind:               publicv2.PurposeKind_PURPOSE_KIND_INTERACTIVE,
				RequestedAccess:           mode,
				Model:                     model,
				Effort:                    effort,
				InstructionIdentityDigest: "sha256:2222222222222222222222222222222222222222222222222222222222222222",
			},
			AgentConfigurationDigest: "sha256:1111111111111111111111111111111111111111111111111111111111111111",
		},
		Instructions: &publicv2.CapturedInstructions{
			RoleName:                  "general",
			RoleSnapshotDigest:        "sha256:4444444444444444444444444444444444444444444444444444444444444444",
			InstructionIdentityDigest: "sha256:2222222222222222222222222222222222222222222222222222222222222222",
		},
	}
}

func writeProvisioningFile(t *testing.T, dir string, inputs ...*publicv2.ProvisioningInput) string {
	t.Helper()
	rawInputs := make([]json.RawMessage, len(inputs))
	for i, in := range inputs {
		b, err := protojson.Marshal(in)
		if err != nil {
			t.Fatal(err)
		}
		rawInputs[i] = b
	}
	container, err := json.Marshal(struct {
		Schema string            `json:"schema"`
		Inputs []json.RawMessage `json:"inputs"`
	}{
		Schema: "gul.v2.provisioning-inputs/v1",
		Inputs: rawInputs,
	})
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "provisioning-input.json")
	if err := os.WriteFile(file, container, 0600); err != nil {
		t.Fatal(err)
	}
	return file
}

func newV2EngineHarness(t *testing.T) (*storage.Store, *engine.Engine, *stubV2Port, *fakeRevalidator, *fakeControllerStore, engine.V2WriteStore, string) {
	t.Helper()
	base, err := os.MkdirTemp("/tmp", "gul-e16-t1-eng-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(base) })
	resolvedBase, err := filepath.EvalSymlinks(base)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(resolvedBase, 0700); err != nil {
		t.Fatal(err)
	}
	store, err := storage.Open(context.Background(), filepath.Join(resolvedBase, "gul.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if err := store.Auth().CreateAccount(context.Background(), "sub-1", time.Now().UTC()); err != nil {
		t.Fatal(err)
	}

	wsRoot := filepath.Join(resolvedBase, "ws")
	if err := os.MkdirAll(wsRoot, 0700); err != nil {
		t.Fatal(err)
	}
	att := workspace.Attachment{
		SubjectID:     "sub-1",
		ID:            "ws-local-1",
		DisplayName:   "Project One",
		CanonicalRoot: wsRoot,
		ProviderID:    "ws-prov-1",
		FileDevice:    "1",
		FileInode:     "1",
	}
	if err := store.Presentation().CreateAttachment(context.Background(), att); err != nil {
		t.Fatal(err)
	}
	reval := &fakeRevalidator{
		attachments: map[string]workspace.Attachment{
			"sub-1\x00ws-local-1": att,
		},
	}
	ctrl := &fakeControllerStore{store: store}
	port := &stubV2Port{}
	writeStore := engine.V2WriteStore{Root: filepath.Join(resolvedBase, "v2-writes")}
	provFile := writeProvisioningFile(t, resolvedBase,
		makeProvisioningSnapshot("ws-prov-1", wsRoot, publicv2.CreationMode_CREATION_MODE_WRITABLE, "gpt-5", "medium"),
		makeProvisioningSnapshot("ws-prov-1", wsRoot, publicv2.CreationMode_CREATION_MODE_READ_ONLY, "gpt-5", "low"),
	)
	eng := engine.New(store.Engine(), nil, nil, nil)
	eng.AttachV2(port, writeStore, reval, ctrl, nil, provFile)
	return store, eng, port, reval, ctrl, writeStore, resolvedBase
}

func makeDolgoraeConnectError(code connect.Code, op *publicv2.OperationRef, kind publicv2.OperationKind, cls publicv2.FailureClassification, effect publicv2.EffectState, action publicv2.RequiredClientAction, errCode string) error {
	cErr := connect.NewError(code, errors.New("dolgorae rpc failed"))
	idem := op.GetIdempotencyKey()
	detail := &publicv2.DolgoraeErrorDetail{
		DetailVersion:     2,
		DolgoraeErrorCode: errCode,
		Classification:    cls,
		Effect:            effect,
		Action:            action,
		OperationKind:     kind,
		IdempotencyKey:    &idem,
		Operation:         op,
	}
	if d, err := connect.NewErrorDetail(detail); err == nil {
		cErr.AddDetail(d)
	}
	return cErr
}

func TestEngineCreateSessionModesProvisioningRefusalAndRecovery(t *testing.T) {
	ctx := context.Background()
	store, eng, port, _, _, writeStore, base := newV2EngineHarness(t)

	// 1. Missing/mismatched provisioning -> ErrSetupRequired with zero provider StartRun calls.
	_, err := eng.CreateSession(ctx, "sub-1", engine.CreateSessionInput{
		WorkspaceID:     "ws-local-1",
		Name:            "Unmatched Model",
		Mode:            "can_edit",
		Model:           "nonexistent-model",
		ClientAttemptID: "create-unmatched",
	})
	if !errors.Is(err, engine.ErrSetupRequired) {
		t.Fatalf("expected ErrSetupRequired for unmatched model, got %v", err)
	}
	if len(port.startRequests) != 0 {
		t.Fatalf("expected 0 StartRun calls on provisioning mismatch, got %d", len(port.startRequests))
	}

	// 2. Refused creation preserves initial prompt until explicit DISCARD_REFUSED.
	port.startRunFn = func(_ context.Context, req *publicv2.StartRunRequest) (*publicv2.StartRunResponse, error) {
		principal, _ := provider.PrincipalRef(req.GetController().GetExpectedControllerId(), "inst-1", "interactive_client", "sub-1")
		op := provider.StartRunOperationRef(principal, req.GetWorkspace().GetExpectedWorkspaceId(), req.GetIdempotencyKey(), req.GetController().GetExpectedControllerGeneration())
		return nil, makeDolgoraeConnectError(
			connect.CodeFailedPrecondition,
			op,
			publicv2.OperationKind_OPERATION_KIND_START_RUN,
			publicv2.FailureClassification_FAILURE_CLASSIFICATION_REJECTED,
			publicv2.EffectState_EFFECT_STATE_NONE,
			publicv2.RequiredClientAction_REQUIRED_CLIENT_ACTION_FIX_REQUEST,
			"INVALID_ARGUMENT",
		)
	}
	refusedRes, err := eng.CreateSession(ctx, "sub-1", engine.CreateSessionInput{
		WorkspaceID:     "ws-local-1",
		Name:            "Refused Session",
		Mode:            "can_edit",
		InitialPrompt:   "CANARY-REFUSED-INITIAL-PROMPT",
		ClientAttemptID: "create-refused-1",
	})
	if err != nil {
		t.Fatalf("CreateSession refused: %v", err)
	}
	if refusedRes.Creation.State != "rejected" || !refusedRes.Creation.DiscardAllowed || refusedRes.Creation.InitialPrompt != "CANARY-REFUSED-INITIAL-PROMPT" {
		t.Fatalf("unexpected refused creation summary: %+v", refusedRes.Creation)
	}
	if _, err := os.Stat(filepath.Join(writeStore.Root, refusedRes.Creation.ReplayRelpath)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected terminal refused creation replay file removed, got err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(writeStore.Root, refusedRes.Creation.InitialDraftRelpath)); err != nil {
		t.Fatalf("expected refused creation initial draft file retained before discard: %v", err)
	}
	openCreations, err := eng.ListOpenCreations(ctx, "sub-1")
	if err != nil || len(openCreations) != 1 || openCreations[0].InitialPrompt != "CANARY-REFUSED-INITIAL-PROMPT" {
		t.Fatalf("expected ListOpenCreations to preserve initial prompt across reload: %+v, err=%v", openCreations, err)
	}
	discarded, err := eng.RecoverCreation(ctx, "sub-1", "create-refused-1", "DISCARD_REFUSED")
	if err != nil || discarded.Creation.State != "retired" {
		t.Fatalf("DiscardRefusedCreation failed: %+v, err=%v", discarded, err)
	}
	if _, err := os.Stat(filepath.Join(writeStore.Root, refusedRes.Creation.InitialDraftRelpath)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected initial draft file removed after DISCARD_REFUSED, got err=%v", err)
	}

	// 3. Lost create response -> unknown -> RecoverCreation(CHECK_STATUS) discovers accepted run, binds session and saves initial draft at rev 1 WITHOUT auto-submitting.
	port.startRunFn = func(_ context.Context, _ *publicv2.StartRunRequest) (*publicv2.StartRunResponse, error) {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("transport lost"))
	}
	hostSettings, defaultErr := appconfig.Open(base, appconfig.Record{Schema: appconfig.Schema, Revision: 1, Port: 17423, Defaults: appconfig.Defaults{Model: "gpt-5", Effort: "low"}})
	if defaultErr != nil {
		t.Fatal(defaultErr)
	}
	savedDefaults, defaultErr := hostSettings.Get()
	if defaultErr != nil {
		t.Fatal(defaultErr)
	}
	defaultedIntent := engine.CreateSessionInput{
		WorkspaceID:     "ws-local-1",
		Name:            "Lost Create",
		Mode:            "read_only",
		InitialPrompt:   "Recovered initial draft do not auto-send",
		ClientAttemptID: "create-lost-1",
		Model:           savedDefaults.Defaults.Model,
		Effort:          savedDefaults.Defaults.Effort,
	}
	lostRes, err := eng.CreateSession(ctx, "sub-1", defaultedIntent)
	if err != nil || lostRes.Creation.State != "unknown" {
		t.Fatalf("expected unknown creation on transport loss: %+v, err=%v", lostRes, err)
	}
	replayBytes, err := os.ReadFile(filepath.Join(writeStore.Root, lostRes.Creation.ReplayRelpath))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(replayBytes), "CANARY-CARRIER-PATH") || strings.Contains(string(replayBytes), base) {
		t.Fatalf("replay file leaked carrier or workspace path")
	}

	// A settings edit while the default-filled request is unknown must not
	// rewrite the original attempt, reselect provisioning or create a second Run.
	if _, err := hostSettings.Update(savedDefaults.Revision, func(r *appconfig.Record) error {
		r.Defaults.Model = "other-model"
		r.Defaults.Effort = "high"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	originalFile := eng.ProvisioningFile
	selectorCalls := 0
	eng.AttachV2(port, writeStore, eng.Workspaces, eng.Controllers, func(context.Context, string, string, string, string, string) (*publicv2.ProvisioningInput, error) {
		selectorCalls++
		return nil, engine.ErrSetupRequired
	}, originalFile)
	startCountBeforeRecovery := len(port.startRequests)
	again, err := eng.CreateSession(ctx, "sub-1", defaultedIntent)
	if err != nil || again.Creation.IdempotencyKey != lostRes.Creation.IdempotencyKey || again.Creation.ModelID != "gpt-5" || again.Creation.Effort != "low" || selectorCalls != 0 || len(port.startRequests) != startCountBeforeRecovery {
		t.Fatalf("defaults changed captured creation: %+v %v", again, err)
	}
	port.lookupOpFn = func(_ context.Context, req *publicv2.LookupOperationRequest) (*publicv2.LookupOperationResponse, error) {
		runID := "run-recovered-1"
		return &publicv2.LookupOperationResponse{
			Result: &publicv2.LookupOperationResponse_Accepted{
				Accepted: &publicv2.AcceptedOperation{
					CurrentOutcome: publicv2.OperationOutcome_OPERATION_OUTCOME_COMPLETED,
					Receipt: &publicv2.OperationReceipt{
						ReceiptId:           "rcpt-create-lost-1",
						Operation:           req.GetOperation(),
						Effect:              publicv2.EffectState_EFFECT_STATE_ACCEPTED,
						AcceptedInputDigest: "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
						Subjects: &publicv2.SubjectIdentities{
							RunId: &runID,
						},
					},
				},
			},
		}, nil
	}
	port.getRunFn = func(_ context.Context, _ *publicv2.GetRunRequest) (*publicv2.GetRunResponse, error) {
		return &publicv2.GetRunResponse{
			Run: makeRunProjection("run-recovered-1", "ws-prov-1", "ctrl-cred-b", 1, publicv2.CreationMode_CREATION_MODE_READ_ONLY, 1, "1", publicv2.RunLifecycle_RUN_LIFECYCLE_IDLE, false),
		}, nil
	}
	submitCountBefore := len(port.submitRequests)
	recovered, err := eng.RecoverCreation(ctx, "sub-1", "create-lost-1", "CHECK_STATUS")
	if err != nil {
		t.Fatalf("RecoverCreation(CHECK_STATUS): %v", err)
	}
	if recovered.Creation.State != "accepted" || recovered.Session == nil || recovered.Draft == nil {
		t.Fatalf("expected accepted recovered creation with session and draft: %+v", recovered)
	}
	if recovered.Draft.Revision != 1 || recovered.Draft.Content != "Recovered initial draft do not auto-send" {
		t.Fatalf("expected recovered initial draft at rev 1, got %+v", recovered.Draft)
	}
	if len(port.submitRequests) != submitCountBefore {
		t.Fatalf("RecoverCreation must NOT auto-submit initial draft; submit calls=%d", len(port.submitRequests)-submitCountBefore)
	}

	if selectorCalls != 0 || len(port.startRequests) != startCountBeforeRecovery {
		t.Fatal("recovery reselected defaults or dispatched another creation")
	}
	eng.AttachV2(port, writeStore, eng.Workspaces, eng.Controllers, func(_ context.Context, workspace, root, mode, model, effort string) (*publicv2.ProvisioningInput, error) {
		return engine.LoadProvisioningFromFile(originalFile, workspace, root, mode, model, effort)
	}, originalFile)

	// 4. Ordinary successful creation in can_edit mode with initial prompt binds session, saves draft rev 1, and auto-submits once via SubmitTurn.
	var lastCtrlID string
	port.startRunFn = func(_ context.Context, req *publicv2.StartRunRequest) (*publicv2.StartRunResponse, error) {
		lastCtrlID = req.GetController().GetExpectedControllerId()
		return &publicv2.StartRunResponse{
			Run: makeRunProjection("run-direct-1", "ws-prov-1", lastCtrlID, 1, publicv2.CreationMode_CREATION_MODE_WRITABLE, 1, "1", publicv2.RunLifecycle_RUN_LIFECYCLE_IDLE, false),
		}, nil
	}
	port.getRunFn = func(_ context.Context, req *publicv2.GetRunRequest) (*publicv2.GetRunResponse, error) {
		return &publicv2.GetRunResponse{
			Run: makeRunProjection(req.GetRun().GetRunId(), "ws-prov-1", lastCtrlID, 1, publicv2.CreationMode_CREATION_MODE_WRITABLE, 1, "1", publicv2.RunLifecycle_RUN_LIFECYCLE_IDLE, false),
		}, nil
	}
	port.submitTurnFn = func(_ context.Context, req *publicv2.SubmitTurnRequest) (*publicv2.SubmitTurnAccepted, error) {
		if req.GetWriteIntent() != publicv2.WriteIntent_WRITE_INTENT_WRITE {
			t.Fatalf("expected WRITE_INTENT_WRITE for can_edit session, got %v", req.GetWriteIntent())
		}
		return &publicv2.SubmitTurnAccepted{
			AcceptedTurn: &publicv2.TurnProjection{
				TurnId: "turn-direct-1",
				RunId:  req.GetRun().GetRunId(),
			},
		}, nil
	}
	port.lookupOpFn = func(_ context.Context, req *publicv2.LookupOperationRequest) (*publicv2.LookupOperationResponse, error) {
		runID := "run-direct-1"
		turnID := "turn-direct-1"
		subj := &publicv2.SubjectIdentities{
			RunId: &runID,
		}
		if req.GetOperation().GetOperationKind() == publicv2.OperationKind_OPERATION_KIND_SUBMIT_TURN {
			subj.TurnId = &turnID
		}
		return &publicv2.LookupOperationResponse{
			Result: &publicv2.LookupOperationResponse_Accepted{
				Accepted: &publicv2.AcceptedOperation{
					CurrentOutcome: publicv2.OperationOutcome_OPERATION_OUTCOME_COMPLETED,
					Receipt: &publicv2.OperationReceipt{
						ReceiptId:           "rcpt-" + req.GetOperation().GetIdempotencyKey(),
						Operation:           req.GetOperation(),
						Effect:              publicv2.EffectState_EFFECT_STATE_ACCEPTED,
						AcceptedInputDigest: "sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
						Subjects:            subj,
					},
				},
			},
		}, nil
	}
	directRes, err := eng.CreateSession(ctx, "sub-1", engine.CreateSessionInput{
		WorkspaceID:     "ws-local-1",
		Name:            "Direct Session",
		Mode:            "can_edit",
		InitialPrompt:   "Run initial task",
		ClientAttemptID: "create-direct-1",
	})
	if err != nil {
		t.Fatalf("CreateSession direct: %v", err)
	}
	if directRes.Creation.State != "accepted" || directRes.InitialSubmit == nil || directRes.InitialSubmit.State != "accepted" {
		t.Fatalf("expected accepted creation and initial submit: %+v", directRes)
	}
	if directRes.Draft == nil || directRes.Draft.Content != "" || directRes.Draft.Revision != 2 {
		t.Fatalf("expected initial draft cleared to rev 2 after auto-submit acceptance, got %+v", directRes.Draft)
	}
	binding, err := store.Engine().Binding(ctx, "sub-1", directRes.Creation.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	accepted := makeRunProjection("run-direct-1", "ws-prov-1", lastCtrlID, 1, publicv2.CreationMode_CREATION_MODE_WRITABLE, 1, "1", publicv2.RunLifecycle_RUN_LIFECYCLE_IDLE, false).GetConfiguration()
	if binding.Configuration.Purpose != accepted.GetPurpose().String() || binding.Configuration.PurposeLabel != accepted.GetPurposeLabel() || binding.Configuration.ModelID != accepted.GetModelId() || binding.Configuration.DefaultEffort != accepted.GetDefaultEffort() || directRes.Creation.SessionName != "Direct Session" {
		t.Fatal("accepted configuration replaced by local creation values", binding.Configuration)
	}
}

func TestEngineSubmitAndReplayN8AndRegressions(t *testing.T) {
	ctx := context.Background()
	store, eng, port, _, _, writeStore, _ := newV2EngineHarness(t)

	port.startRunFn = func(_ context.Context, req *publicv2.StartRunRequest) (*publicv2.StartRunResponse, error) {
		return &publicv2.StartRunResponse{
			Run: makeRunProjection("run-s1", "ws-prov-1", req.GetController().GetExpectedControllerId(), 1, publicv2.CreationMode_CREATION_MODE_READ_ONLY, 3, "3", publicv2.RunLifecycle_RUN_LIFECYCLE_IDLE, false),
		}, nil
	}
	port.lookupOpFn = func(_ context.Context, req *publicv2.LookupOperationRequest) (*publicv2.LookupOperationResponse, error) {
		runID := "run-s1"
		return &publicv2.LookupOperationResponse{
			Result: &publicv2.LookupOperationResponse_Accepted{
				Accepted: &publicv2.AcceptedOperation{
					CurrentOutcome: publicv2.OperationOutcome_OPERATION_OUTCOME_COMPLETED,
					Receipt: &publicv2.OperationReceipt{
						ReceiptId:           "rcpt-s1",
						Operation:           req.GetOperation(),
						Effect:              publicv2.EffectState_EFFECT_STATE_ACCEPTED,
						AcceptedInputDigest: "sha256:cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc",
						Subjects:            &publicv2.SubjectIdentities{RunId: &runID},
					},
				},
			},
		}, nil
	}
	created, err := eng.CreateSession(ctx, "sub-1", engine.CreateSessionInput{
		WorkspaceID:     "ws-local-1",
		Name:            "Session S1",
		Mode:            "read_only",
		ClientAttemptID: "create-s1",
	})
	if err != nil || created.Session == nil {
		t.Fatalf("CreateSession S1: %+v, err=%v", created, err)
	}
	sessID := created.Session.ID

	att1SHA, err := writeStore.WriteAttachment("att-1.png", []byte("PNG-BYTES-1"))
	if err != nil {
		t.Fatal(err)
	}
	att2SHA, err := writeStore.WriteAttachment("att-2.png", []byte("PNG-BYTES-2"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Engine().StageAttachment(ctx, "sub-1", sessID, engine.Attachment{
		ID: "att-1", MediaType: "image/png", ByteLength: 11, SHA256: att1SHA, Detail: "auto", RelativeName: "att-1.png",
	}); err != nil {
		t.Fatal(err)
	}

	// Reject whitespace-only / attachment-only submit.
	dEmpty, err := eng.SaveDraftWithAttachments(ctx, "sub-1", sessID, 0, "   ", []string{"att-1"}, true)
	if err != nil || dEmpty.Revision != 1 {
		t.Fatalf("save whitespace draft: %+v, err=%v", dEmpty, err)
	}
	port.getRunFn = func(_ context.Context, _ *publicv2.GetRunRequest) (*publicv2.GetRunResponse, error) {
		return &publicv2.GetRunResponse{
			Run: makeRunProjection("run-s1", "ws-prov-1", "ctrl-cred-a", 1, publicv2.CreationMode_CREATION_MODE_READ_ONLY, 3, "3", publicv2.RunLifecycle_RUN_LIFECYCLE_IDLE, false),
		}, nil
	}
	if _, err := eng.Submit(ctx, "sub-1", sessID, 1, "sub-empty", ""); !errors.Is(err, engine.ErrInvalid) {
		t.Fatalf("expected ErrInvalid on whitespace-only submit, got %v", err)
	}

	// R1 + R2 + R5 + TE-N8:
	if err := store.Engine().StageAttachment(ctx, "sub-1", sessID, engine.Attachment{
		ID: "att-2", MediaType: "image/png", ByteLength: 11, SHA256: att2SHA, Detail: "high", RelativeName: "att-2.png",
	}); err != nil {
		t.Fatal(err)
	}
	dA, err := eng.SaveDraftWithAttachments(ctx, "sub-1", sessID, 1, "Prompt A", []string{"att-1", "att-2"}, true)
	if err != nil || dA.Revision != 2 {
		t.Fatalf("save draft A: %+v, err=%v", dA, err)
	}
	port.submitTurnFn = func(_ context.Context, req *publicv2.SubmitTurnRequest) (*publicv2.SubmitTurnAccepted, error) {
		if req.GetWriteIntent() != publicv2.WriteIntent_WRITE_INTENT_READ {
			t.Fatalf("expected WRITE_INTENT_READ for read_only session, got %v", req.GetWriteIntent())
		}
		if req.GetExpectedStateRevision() != 3 {
			t.Fatalf("expected initial ExpectedStateRevision=3, got %d", req.GetExpectedStateRevision())
		}
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("lost submit response"))
	}
	subA, err := eng.Submit(ctx, "sub-1", sessID, 2, "client-sub-a", "")
	if err != nil || subA.Attempt.State != "unknown" || !subA.Attempt.Locked {
		t.Fatalf("expected unknown locked submit A: %+v, err=%v", subA, err)
	}
	attemptAID := subA.Attempt.AttemptID
	origReplayDigest := subA.Attempt.ReplaySHA256

	dB, err := eng.SaveDraftWithAttachments(ctx, "sub-1", sessID, 2, "Prompt B edited while A unknown", []string{"att-1"}, true)
	if err != nil || dB.Revision != 3 {
		t.Fatalf("save draft B while A unknown: %+v, err=%v", dB, err)
	}
	if _, err := os.Stat(filepath.Join(writeStore.Root, "attachments", "att-2.png")); err != nil {
		t.Fatalf("R5 violated: att-2 removed while unresolved attempt A still holds it: %v", err)
	}

	if _, err := eng.ResolveUnknownSubmit(ctx, "sub-1", sessID, attemptAID, "DISMISS_REFUSED"); !errors.Is(err, engine.ErrConflict) {
		t.Fatalf("expected ErrConflict dismissing unknown attempt, got %v", err)
	}

	// TE-N8: Original LookupOperation proves Absent (with fence), and Run is currently RUNNING at rev 7.
	port.lookupOpFn = func(_ context.Context, req *publicv2.LookupOperationRequest) (*publicv2.LookupOperationResponse, error) {
		return &publicv2.LookupOperationResponse{
			Result: &publicv2.LookupOperationResponse_Absent{
				Absent: &publicv2.AbsentOperation{
					Operation:                   req.GetOperation(),
					RetainedNamespaceFence:      "fence-100",
					CompleteAuthoritativeLookup: true,
				},
			},
		}, nil
	}
	port.getRunFn = func(_ context.Context, _ *publicv2.GetRunRequest) (*publicv2.GetRunResponse, error) {
		return &publicv2.GetRunResponse{
			Run: makeRunProjection("run-s1", "ws-prov-1", "ctrl-cred-a", 1, publicv2.CreationMode_CREATION_MODE_READ_ONLY, 7, "7", publicv2.RunLifecycle_RUN_LIFECYCLE_RUNNING, true),
		}, nil
	}
	submitCallsBeforeActive := len(port.submitRequests)
	activeReplayRes, err := eng.ResolveUnknownSubmit(ctx, "sub-1", sessID, attemptAID, "REPLAY_EXACT")
	if err != nil {
		t.Fatalf("ResolveUnknownSubmit while Run active: %v", err)
	}
	if len(port.submitRequests) != submitCallsBeforeActive || activeReplayRes.Attempt.RetryUsed || !activeReplayRes.Attempt.ReplayAllowed {
		t.Fatalf("TE-N8 violated: active Run must not dispatch or consume retry budget: %+v", activeReplayRes.Attempt)
	}

	// Now Run becomes IDLE at revision 7. User triggers REPLAY_EXACT.
	port.getRunFn = func(_ context.Context, _ *publicv2.GetRunRequest) (*publicv2.GetRunResponse, error) {
		return &publicv2.GetRunResponse{
			Run: makeRunProjection("run-s1", "ws-prov-1", "ctrl-cred-a", 1, publicv2.CreationMode_CREATION_MODE_READ_ONLY, 7, "7", publicv2.RunLifecycle_RUN_LIFECYCLE_IDLE, false),
		}, nil
	}
	var replayedReq *publicv2.SubmitTurnRequest
	port.submitTurnFn = func(_ context.Context, req *publicv2.SubmitTurnRequest) (*publicv2.SubmitTurnAccepted, error) {
		replayedReq = req
		return &publicv2.SubmitTurnAccepted{
			AcceptedTurn: &publicv2.TurnProjection{
				TurnId: "turn-a-accepted",
				RunId:  "run-s1",
			},
		}, nil
	}
	lookupStep := 0
	port.lookupOpFn = func(_ context.Context, req *publicv2.LookupOperationRequest) (*publicv2.LookupOperationResponse, error) {
		lookupStep++
		if lookupStep == 1 {
			return &publicv2.LookupOperationResponse{
				Result: &publicv2.LookupOperationResponse_Absent{
					Absent: &publicv2.AbsentOperation{
						Operation:                   req.GetOperation(),
						RetainedNamespaceFence:      "fence-100",
						CompleteAuthoritativeLookup: true,
					},
				},
			}, nil
		}
		runID := "run-s1"
		turnID := "turn-a-accepted"
		return &publicv2.LookupOperationResponse{
			Result: &publicv2.LookupOperationResponse_Accepted{
				Accepted: &publicv2.AcceptedOperation{
					CurrentOutcome: publicv2.OperationOutcome_OPERATION_OUTCOME_COMPLETED,
					Receipt: &publicv2.OperationReceipt{
						ReceiptId:           "rcpt-sub-a",
						Operation:           req.GetOperation(),
						Effect:              publicv2.EffectState_EFFECT_STATE_ACCEPTED,
						AcceptedInputDigest: "sha256:dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd",
						Subjects:            &publicv2.SubjectIdentities{RunId: &runID, TurnId: &turnID},
					},
				},
			},
		}, nil
	}
	replayedRes, err := eng.ResolveUnknownSubmit(ctx, "sub-1", sessID, attemptAID, "REPLAY_EXACT")
	if err != nil {
		t.Fatalf("ResolveUnknownSubmit(REPLAY_EXACT) at rev 7: %v", err)
	}
	if replayedReq == nil || replayedReq.GetExpectedStateRevision() != 7 || replayedReq.GetMessage() != "Prompt A" || len(replayedReq.GetImages()) != 2 {
		t.Fatalf("TE-N8 outbound request mismatch: %+v", replayedReq)
	}
	if replayedRes.Attempt.State != "accepted" || replayedRes.Attempt.Locked || replayedRes.Attempt.ReplaySHA256 != origReplayDigest {
		t.Fatalf("expected accepted unlocked attempt A with unchanged replay digest: %+v", replayedRes.Attempt)
	}
	if replayedRes.Attempt.ExpectedStateRevision != subA.Attempt.ExpectedStateRevision || replayedRes.Attempt.HeadBefore != subA.Attempt.HeadBefore {
		t.Fatalf("replay overwrote the original admission metadata: before=%+v after=%+v", subA.Attempt, replayedRes.Attempt)
	}
	if replayedRes.Draft.Revision != 3 || replayedRes.Draft.Content != "Prompt B edited while A unknown" || len(replayedRes.Draft.Attachments) != 1 || replayedRes.Draft.Attachments[0].ID != "att-1" {
		t.Fatalf("R1/R2 violated: Draft B was not preserved on late acceptance of A: %+v", replayedRes.Draft)
	}
	if _, err := os.Stat(filepath.Join(writeStore.Root, "attachments", "att-2.png")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("R5 violated: att-2 should be removed after A settled and B dropped it, got err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(writeStore.Root, "attachments", "att-1.png")); err != nil {
		t.Fatalf("R5 violated: att-1 held by Draft B must remain on disk: %v", err)
	}

	// R4: Lost response on Submit B (rev 3), no newer edits -> CHECK_STATUS discovers Accepted -> clears draft to empty at rev 4!
	port.submitTurnFn = func(_ context.Context, _ *publicv2.SubmitTurnRequest) (*publicv2.SubmitTurnAccepted, error) {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("lost submit B"))
	}
	subB, err := eng.Submit(ctx, "sub-1", sessID, 3, "client-sub-b", "")
	if err != nil || subB.Attempt.State != "unknown" {
		t.Fatalf("Submit B lost: %+v, err=%v", subB, err)
	}
	writeStore.RemoveRelpath(subB.Attempt.ReplayRelpath)
	port.lookupOpFn = func(_ context.Context, req *publicv2.LookupOperationRequest) (*publicv2.LookupOperationResponse, error) {
		runID := "run-s1"
		turnID := "turn-b-accepted"
		return &publicv2.LookupOperationResponse{
			Result: &publicv2.LookupOperationResponse_Accepted{
				Accepted: &publicv2.AcceptedOperation{
					CurrentOutcome: publicv2.OperationOutcome_OPERATION_OUTCOME_COMPLETED,
					Receipt: &publicv2.OperationReceipt{
						ReceiptId:           "rcpt-sub-b",
						Operation:           req.GetOperation(),
						Effect:              publicv2.EffectState_EFFECT_STATE_ACCEPTED,
						AcceptedInputDigest: "sha256:eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee",
						Subjects:            &publicv2.SubjectIdentities{RunId: &runID, TurnId: &turnID},
					},
				},
			},
		}, nil
	}
	resolvedB, err := eng.ResolveUnknownSubmit(ctx, "sub-1", sessID, subB.Attempt.AttemptID, "CHECK_STATUS")
	if err != nil {
		t.Fatalf("ResolveUnknownSubmit B CHECK_STATUS: %v", err)
	}
	if resolvedB.Attempt.State != "accepted" || resolvedB.Draft.Content != "" || resolvedB.Draft.Revision != 4 || len(resolvedB.Draft.Attachments) != 0 {
		t.Fatalf("R4 violated: expected draft cleared to rev 4 with 0 attachments, got %+v", resolvedB.Draft)
	}
	if _, err := os.Stat(filepath.Join(writeStore.Root, "attachments", "att-1.png")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("R5 violated: att-1 should be removed after Draft B consumed and cleared, got err=%v", err)
	}
}

func TestEnginePostAbsenceRefusalAndClosedRunRetirement(t *testing.T) {
	ctx := context.Background()
	_, eng, port, _, _, _, _ := newV2EngineHarness(t)

	port.startRunFn = func(_ context.Context, req *publicv2.StartRunRequest) (*publicv2.StartRunResponse, error) {
		return &publicv2.StartRunResponse{
			Run: makeRunProjection("run-s2", "ws-prov-1", req.GetController().GetExpectedControllerId(), 1, publicv2.CreationMode_CREATION_MODE_WRITABLE, 1, "1", publicv2.RunLifecycle_RUN_LIFECYCLE_IDLE, false),
		}, nil
	}
	port.lookupOpFn = func(_ context.Context, req *publicv2.LookupOperationRequest) (*publicv2.LookupOperationResponse, error) {
		runID := "run-s2"
		return &publicv2.LookupOperationResponse{
			Result: &publicv2.LookupOperationResponse_Accepted{
				Accepted: &publicv2.AcceptedOperation{
					CurrentOutcome: publicv2.OperationOutcome_OPERATION_OUTCOME_COMPLETED,
					Receipt: &publicv2.OperationReceipt{
						ReceiptId:           "rcpt-s2",
						Operation:           req.GetOperation(),
						Effect:              publicv2.EffectState_EFFECT_STATE_ACCEPTED,
						AcceptedInputDigest: "sha256:ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff",
						Subjects:            &publicv2.SubjectIdentities{RunId: &runID},
					},
				},
			},
		}, nil
	}
	created, err := eng.CreateSession(ctx, "sub-1", engine.CreateSessionInput{
		WorkspaceID:     "ws-local-1",
		Name:            "Session S2",
		Mode:            "can_edit",
		ClientAttemptID: "create-s2",
	})
	if err != nil {
		t.Fatal(err)
	}
	sessID := created.Session.ID

	if _, err := eng.SaveDraftWithAttachments(ctx, "sub-1", sessID, 0, "Attempt 1", nil, true); err != nil {
		t.Fatal(err)
	}
	port.getRunFn = func(_ context.Context, _ *publicv2.GetRunRequest) (*publicv2.GetRunResponse, error) {
		return &publicv2.GetRunResponse{
			Run: makeRunProjection("run-s2", "ws-prov-1", "ctrl-cred-a", 1, publicv2.CreationMode_CREATION_MODE_WRITABLE, 1, "1", publicv2.RunLifecycle_RUN_LIFECYCLE_IDLE, false),
		}, nil
	}
	port.submitTurnFn = func(_ context.Context, _ *publicv2.SubmitTurnRequest) (*publicv2.SubmitTurnAccepted, error) {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("transport lost"))
	}
	sub1, err := eng.Submit(ctx, "sub-1", sessID, 1, "sub-1-lost", "")
	if err != nil || sub1.Attempt.State != "unknown" {
		t.Fatalf("expected unknown submit: %+v, err=%v", sub1, err)
	}

	port.lookupOpFn = func(_ context.Context, req *publicv2.LookupOperationRequest) (*publicv2.LookupOperationResponse, error) {
		return &publicv2.LookupOperationResponse{
			Result: &publicv2.LookupOperationResponse_Absent{
				Absent: &publicv2.AbsentOperation{
					Operation:                   req.GetOperation(),
					RetainedNamespaceFence:      "fence-200",
					CompleteAuthoritativeLookup: true,
				},
			},
		}, nil
	}
	port.submitTurnFn = func(_ context.Context, req *publicv2.SubmitTurnRequest) (*publicv2.SubmitTurnAccepted, error) {
		principal, _ := provider.PrincipalRef(req.GetController().GetExpectedControllerId(), "inst-1", "interactive_client", "sub-1")
		op := provider.SubmitTurnOperationRef(principal, "ws-prov-1", "run-s2", req.GetIdempotencyKey(), 1)
		return nil, makeDolgoraeConnectError(
			connect.CodeFailedPrecondition,
			op,
			publicv2.OperationKind_OPERATION_KIND_SUBMIT_TURN,
			publicv2.FailureClassification_FAILURE_CLASSIFICATION_REJECTED,
			publicv2.EffectState_EFFECT_STATE_NONE,
			publicv2.RequiredClientAction_REQUIRED_CLIENT_ACTION_FIX_REQUEST,
			"INVALID_ARGUMENT",
		)
	}
	rejRes, err := eng.ResolveUnknownSubmit(ctx, "sub-1", sessID, sub1.Attempt.AttemptID, "REPLAY_EXACT")
	if err != nil {
		t.Fatalf("ResolveUnknownSubmit post-absence rejection: %v", err)
	}
	if rejRes.Attempt.State != "rejected" || rejRes.Attempt.Locked || !rejRes.Attempt.DismissAllowed {
		t.Fatalf("TE-N8 violated: expected post-absence EFFECT_NONE rejection to release lock and allow dismiss: %+v", rejRes.Attempt)
	}
	if rejRes.Draft.Revision != 1 || rejRes.Draft.Content != "Attempt 1" {
		t.Fatalf("expected draft preserved after rejection: %+v", rejRes.Draft)
	}
	dismissed, err := eng.ResolveUnknownSubmit(ctx, "sub-1", sessID, sub1.Attempt.AttemptID, "DISMISS_REFUSED")
	if err != nil || dismissed.Attempt.State != "retired" {
		t.Fatalf("expected retired on DISMISS_REFUSED: %+v, err=%v", dismissed, err)
	}

	port.submitTurnFn = func(_ context.Context, _ *publicv2.SubmitTurnRequest) (*publicv2.SubmitTurnAccepted, error) {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("transport lost 2"))
	}
	sub2, err := eng.Submit(ctx, "sub-1", sessID, 1, "sub-2-lost", "")
	if err != nil || sub2.Attempt.State != "unknown" {
		t.Fatalf("expected unknown submit 2: %+v, err=%v", sub2, err)
	}
	port.getRunFn = func(_ context.Context, _ *publicv2.GetRunRequest) (*publicv2.GetRunResponse, error) {
		return &publicv2.GetRunResponse{
			Run: makeRunProjection("run-s2", "ws-prov-1", "ctrl-cred-a", 1, publicv2.CreationMode_CREATION_MODE_WRITABLE, 5, "5", publicv2.RunLifecycle_RUN_LIFECYCLE_CLOSED, false),
		}, nil
	}
	callsBeforeClosed := len(port.submitRequests)
	closedRes, err := eng.ResolveUnknownSubmit(ctx, "sub-1", sessID, sub2.Attempt.AttemptID, "REPLAY_EXACT")
	if err != nil {
		t.Fatalf("ResolveUnknownSubmit on closed Run after Absent: %v", err)
	}
	if len(port.submitRequests) != callsBeforeClosed || closedRes.Attempt.State != "retired" || closedRes.Attempt.Locked {
		t.Fatalf("TE-N8 violated: closed Run after complete Absent must retire locally and release lock without dispatch: %+v", closedRes.Attempt)
	}
}

func TestEngineRegressionsR2RestartR3CASR5AttachmentsAndExhaustion(t *testing.T) {
	ctx := context.Background()
	store, eng, port, reval, ctrl, writeStore, resolvedBase := newV2EngineHarness(t)
	provFile := filepath.Join(resolvedBase, "provisioning-input.json")

	var ctrlID string
	port.startRunFn = func(_ context.Context, req *publicv2.StartRunRequest) (*publicv2.StartRunResponse, error) {
		ctrlID = req.GetController().GetExpectedControllerId()
		return &publicv2.StartRunResponse{
			Run: makeRunProjection("run-r2", "ws-prov-1", ctrlID, 1, publicv2.CreationMode_CREATION_MODE_WRITABLE, 1, "1", publicv2.RunLifecycle_RUN_LIFECYCLE_IDLE, false),
		}, nil
	}
	port.lookupOpFn = func(_ context.Context, req *publicv2.LookupOperationRequest) (*publicv2.LookupOperationResponse, error) {
		runID := "run-r2"
		return &publicv2.LookupOperationResponse{
			Result: &publicv2.LookupOperationResponse_Accepted{
				Accepted: &publicv2.AcceptedOperation{
					CurrentOutcome: publicv2.OperationOutcome_OPERATION_OUTCOME_COMPLETED,
					Receipt: &publicv2.OperationReceipt{
						ReceiptId:           "rcpt-r2-start",
						Operation:           req.GetOperation(),
						Effect:              publicv2.EffectState_EFFECT_STATE_ACCEPTED,
						AcceptedInputDigest: "sha256:" + strings.Repeat("a", 64),
						Subjects:            &publicv2.SubjectIdentities{RunId: &runID},
					},
				},
			},
		}, nil
	}
	created, err := eng.CreateSession(ctx, "sub-1", engine.CreateSessionInput{
		WorkspaceID:     "ws-local-1",
		Name:            "Session R2",
		Mode:            "can_edit",
		ClientAttemptID: "create-r2",
	})
	if err != nil {
		t.Fatal(err)
	}
	sessID := created.Session.ID

	// Stage two real attachments on disk (att-shared and att-only-a).
	sharedBytes := []byte("PNG-SHARED-BYTES")
	onlyABytes := []byte("PNG-ONLY-A-BYTES")
	sharedSHA, err := writeStore.WriteAttachment("att-shared.png", sharedBytes)
	if err != nil {
		t.Fatal(err)
	}
	onlyASHA, err := writeStore.WriteAttachment("att-only-a.png", onlyABytes)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Engine().StageAttachment(ctx, "sub-1", sessID, engine.Attachment{
		ID: "att-shared", MediaType: "image/png", ByteLength: uint64(len(sharedBytes)), SHA256: sharedSHA, Detail: "auto", RelativeName: "att-shared.png",
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.Engine().StageAttachment(ctx, "sub-1", sessID, engine.Attachment{
		ID: "att-only-a", MediaType: "image/png", ByteLength: uint64(len(onlyABytes)), SHA256: onlyASHA, Detail: "high", RelativeName: "att-only-a.png",
	}); err != nil {
		t.Fatal(err)
	}

	// Save Draft A (rev 1) with both attachments.
	dA, err := eng.SaveDraftWithAttachments(ctx, "sub-1", sessID, 0, "Prompt A before restart", []string{"att-shared", "att-only-a"}, true)
	if err != nil || dA.Revision != 1 || dA.Conflict {
		t.Fatalf("save Draft A: %+v err=%v", dA, err)
	}

	// Submit Draft A -> transport loss -> unknown Attempt A.
	port.getRunFn = func(_ context.Context, _ *publicv2.GetRunRequest) (*publicv2.GetRunResponse, error) {
		return &publicv2.GetRunResponse{
			Run: makeRunProjection("run-r2", "ws-prov-1", ctrlID, 1, publicv2.CreationMode_CREATION_MODE_WRITABLE, 1, "1", publicv2.RunLifecycle_RUN_LIFECYCLE_IDLE, false),
		}, nil
	}
	port.submitTurnFn = func(_ context.Context, _ *publicv2.SubmitTurnRequest) (*publicv2.SubmitTurnAccepted, error) {
		return nil, connect.NewError(connect.CodeDeadlineExceeded, errors.New("lost before restart"))
	}
	subA, err := eng.Submit(ctx, "sub-1", sessID, 1, "sub-a-r2", "")
	if err != nil || subA.Attempt.State != "unknown" {
		t.Fatalf("expected unknown Submit A: %+v err=%v", subA, err)
	}

	// Save Draft B (rev 2) while A is unknown, keeping only att-shared.
	dB, err := eng.SaveDraftWithAttachments(ctx, "sub-1", sessID, 1, "Prompt B saved before restart", []string{"att-shared"}, true)
	if err != nil || dB.Revision != 2 || dB.Conflict {
		t.Fatalf("save Draft B: %+v err=%v", dB, err)
	}

	// R3: Two clients save from the same base revision (1 vs 2); second gets explicit conflict with zero writes.
	dConflict, err := eng.SaveDraftWithAttachments(ctx, "sub-1", sessID, 1, "Stale client edit", []string{"att-shared"}, true)
	if err != nil || !dConflict.Conflict || dConflict.Revision != 2 || dConflict.Content != "Prompt B saved before restart" {
		t.Fatalf("R3 violated: expected explicit conflict returning rev 2 and Draft B content, got %+v err=%v", dConflict, err)
	}

	// Simulate Gul restart: close store, reopen store, run startup SweepOrphans, construct new Engine.
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store2, err := storage.Open(ctx, filepath.Join(resolvedBase, "gul.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store2.Close()
	ctrl.store = store2
	retained, err := store2.Engine().ListRetainedV2WriteRelpaths(ctx)
	if err != nil {
		t.Fatal(err)
	}
	writeStore.SweepOrphans(retained)

	// R5 across restart: both att-shared (held by B and A) and att-only-a (held by unresolved A) must remain intact on disk!
	if got, err := os.ReadFile(filepath.Join(writeStore.Root, "attachments", "att-shared.png")); err != nil || string(got) != string(sharedBytes) {
		t.Fatalf("R5 violated across restart: att-shared lost or corrupted: %v", err)
	}
	if got, err := os.ReadFile(filepath.Join(writeStore.Root, "attachments", "att-only-a.png")); err != nil || string(got) != string(onlyABytes) {
		t.Fatalf("R5 violated across restart: att-only-a held by unresolved A lost: %v", err)
	}

	eng2 := engine.New(store2.Engine(), nil, nil, nil)
	eng2.AttachV2(port, writeStore, reval, ctrl, nil, provFile)

	// R2: Original-key lookup after restart discovers Attempt A was accepted -> preserves Draft B (rev 2)!
	port.lookupOpFn = func(_ context.Context, req *publicv2.LookupOperationRequest) (*publicv2.LookupOperationResponse, error) {
		runID := "run-r2"
		turnID := "turn-r2-a"
		return &publicv2.LookupOperationResponse{
			Result: &publicv2.LookupOperationResponse_Accepted{
				Accepted: &publicv2.AcceptedOperation{
					CurrentOutcome: publicv2.OperationOutcome_OPERATION_OUTCOME_COMPLETED,
					Receipt: &publicv2.OperationReceipt{
						ReceiptId:           "rcpt-r2-sub-a",
						Operation:           req.GetOperation(),
						Effect:              publicv2.EffectState_EFFECT_STATE_ACCEPTED,
						AcceptedInputDigest: "sha256:" + strings.Repeat("b", 64),
						Subjects:            &publicv2.SubjectIdentities{RunId: &runID, TurnId: &turnID},
					},
				},
			},
		}, nil
	}
	resR2, err := eng2.ResolveUnknownSubmit(ctx, "sub-1", sessID, subA.Attempt.AttemptID, "CHECK_STATUS")
	if err != nil {
		t.Fatalf("R2 ResolveUnknownSubmit after restart failed: %v", err)
	}
	if resR2.Attempt.State != "accepted" || resR2.Attempt.Locked {
		t.Fatalf("R2 expected accepted unlocked Attempt A, got %+v", resR2.Attempt)
	}
	if resR2.Draft.Revision != 2 || resR2.Draft.Content != "Prompt B saved before restart" || len(resR2.Draft.Attachments) != 1 || resR2.Draft.Attachments[0].ID != "att-shared" {
		t.Fatalf("R2 violated: Draft B not preserved after restart lookup acceptance: %+v", resR2.Draft)
	}
	// R5: att-only-a was released by both B and A, so its file must be unlinked; att-shared is still held by B!
	if _, err := os.Stat(filepath.Join(writeStore.Root, "attachments", "att-only-a.png")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("R5 violated: att-only-a should be unlinked after both owners released, got err=%v", err)
	}
	if got, err := os.ReadFile(filepath.Join(writeStore.Root, "attachments", "att-shared.png")); err != nil || string(got) != string(sharedBytes) {
		t.Fatalf("R5 violated: att-shared held by Draft B must remain intact: %v", err)
	}

	// R5 concurrency: concurrent SaveDraftWithAttachments (keeping att-shared) vs ResolveUnknownSubmit cleanup.
	concDropBytes := []byte("DROP-ME")
	concDropSHA, err := writeStore.WriteAttachment("att-conc-drop.png", concDropBytes)
	if err != nil {
		t.Fatal(err)
	}
	if err := store2.Engine().StageAttachment(ctx, "sub-1", sessID, engine.Attachment{
		ID: "att-conc-drop", MediaType: "image/png", ByteLength: uint64(len(concDropBytes)), SHA256: concDropSHA, Detail: "auto", RelativeName: "att-conc-drop.png",
	}); err != nil {
		t.Fatal(err)
	}
	dC, err := eng2.SaveDraftWithAttachments(ctx, "sub-1", sessID, 2, "Prompt C with two attachments", []string{"att-shared", "att-conc-drop"}, true)
	if err != nil || dC.Revision != 3 {
		t.Fatalf("save Draft C: %+v err=%v", dC, err)
	}
	subC, err := eng2.Submit(ctx, "sub-1", sessID, 3, "sub-c-conc", "")
	if err != nil || subC.Attempt.State != "unknown" {
		t.Fatalf("submit C: %+v err=%v", subC, err)
	}
	var wg sync.WaitGroup
	wg.Add(2)
	var saveErr, resolveErr error
	go func() {
		defer wg.Done()
		_, saveErr = eng2.SaveDraftWithAttachments(ctx, "sub-1", sessID, 3, "Prompt D concurrent keep shared", []string{"att-shared"}, true)
	}()
	go func() {
		defer wg.Done()
		_, resolveErr = eng2.ResolveUnknownSubmit(ctx, "sub-1", sessID, subC.Attempt.AttemptID, "CHECK_STATUS")
	}()
	wg.Wait()
	if saveErr != nil || resolveErr != nil {
		t.Fatalf("concurrent save/resolve failed: saveErr=%v resolveErr=%v", saveErr, resolveErr)
	}
	if got, err := os.ReadFile(filepath.Join(writeStore.Root, "attachments", "att-shared.png")); err != nil || string(got) != string(sharedBytes) {
		t.Fatalf("R5 concurrency violated: att-shared must remain intact: %v", err)
	}

	// Revision exhaustion rejected before any RPC.
	getRunCalls := 0
	port.getRunFn = func(_ context.Context, _ *publicv2.GetRunRequest) (*publicv2.GetRunResponse, error) {
		getRunCalls++
		return nil, errors.New("unexpected GetRun RPC")
	}
	if _, err := eng2.Submit(ctx, "sub-1", sessID, uint64(math.MaxInt64), "exhausted-rev", ""); !errors.Is(err, engine.ErrInvalid) {
		t.Fatalf("expected ErrInvalid on MaxInt64 consumed revision, got %v", err)
	}
	if getRunCalls != 0 {
		t.Fatalf("expected 0 GetRun calls on exhausted revision, got %d", getRunCalls)
	}

	// Missing initial draft file on accepted creation recovery must not silently lose prompt.
	port.startRunFn = func(_ context.Context, _ *publicv2.StartRunRequest) (*publicv2.StartRunResponse, error) {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("lost create"))
	}
	lostCreate, err := eng2.CreateSession(ctx, "sub-1", engine.CreateSessionInput{
		WorkspaceID:     "ws-local-1",
		Name:            "Session Missing Draft",
		Mode:            "can_edit",
		InitialPrompt:   "Critical initial prompt",
		ClientAttemptID: "create-missing-draft",
	})
	if err != nil || lostCreate.Creation.State != "unknown" {
		t.Fatalf("expected unknown creation: %+v err=%v", lostCreate, err)
	}
	writeStore.RemoveRelpath(lostCreate.Creation.InitialDraftRelpath)
	port.getRunFn = func(_ context.Context, _ *publicv2.GetRunRequest) (*publicv2.GetRunResponse, error) {
		return &publicv2.GetRunResponse{
			Run: makeRunProjection("run-missing-draft", "ws-prov-1", lostCreate.Creation.ControllerID, lostCreate.Creation.ControllerGen, publicv2.CreationMode_CREATION_MODE_WRITABLE, 1, "1", publicv2.RunLifecycle_RUN_LIFECYCLE_IDLE, false),
		}, nil
	}
	port.lookupOpFn = func(_ context.Context, req *publicv2.LookupOperationRequest) (*publicv2.LookupOperationResponse, error) {
		runID := "run-missing-draft"
		return &publicv2.LookupOperationResponse{
			Result: &publicv2.LookupOperationResponse_Accepted{
				Accepted: &publicv2.AcceptedOperation{
					CurrentOutcome: publicv2.OperationOutcome_OPERATION_OUTCOME_COMPLETED,
					Receipt: &publicv2.OperationReceipt{
						ReceiptId:           "rcpt-missing-draft",
						Operation:           req.GetOperation(),
						Effect:              publicv2.EffectState_EFFECT_STATE_ACCEPTED,
						AcceptedInputDigest: "sha256:" + strings.Repeat("c", 64),
						Subjects:            &publicv2.SubjectIdentities{RunId: &runID},
					},
				},
			},
		}, nil
	}
	recovered, err := eng2.RecoverCreation(ctx, "sub-1", "create-missing-draft", "CHECK_STATUS")
	if err != nil || recovered.Creation.State != "accepted" || !recovered.Creation.InitialInputUnavailable || recovered.Session == nil || !recovered.Session.InitialInputUnavailable {
		t.Fatalf("accepted identity must bind with explicit missing input, got %+v: %v", recovered, err)
	}
	if recovered.InitialSubmit != nil || recovered.Draft == nil || recovered.Draft.Content != "" {
		t.Fatalf("missing input must not be fabricated or automatically sent: %+v", recovered)
	}
}
