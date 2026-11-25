package api

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	gulv2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
	"github.com/rootkernel/gul/api/generated/go/gul/v2/gulv2connect"
	publicv2 "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"github.com/rootkernel/gul/internal/app"
	bindingmodel "github.com/rootkernel/gul/internal/controller/model"
	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/provider"
	"github.com/rootkernel/gul/internal/storage"
	"github.com/rootkernel/gul/internal/workspace"
	"google.golang.org/protobuf/proto"
)

func readFixture(t *testing.T) (*authFixture, *engine.Engine) {
	t.Helper()
	f := newAuthFixture(t, true)
	e := engine.New(f.store.Engine(), nil, nil, nil)
	if err := f.store.Presentation().CreateAttachment(t.Context(), workspace.Attachment{SubjectID: "owner", ID: "v2-workspace", DisplayName: "Fixture", CanonicalRoot: f.fileRoot, ProviderID: "v2-provider", FileDevice: "1", FileInode: "2"}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.Presentation().InsertBinding(t.Context(), bindingmodel.Binding{SubjectID: "owner", ID: "v2-session", WorkspaceID: "v2-workspace", RunID: "v2-run", ControllerBindingID: "v2-binding", ProviderSessionID: "v2-aggregate"}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if err := f.store.Engine().Commit(t.Context(), "owner", "v2-session", engine.Batch{Snapshot: provider.Snapshot{Lifecycle: "RUN_LIFECYCLE_IDLE", Mode: "read_only", Revision: 2, At: now}, Health: "READY", TimelineCursor: "2", EventCursor: "2", Items: []provider.Item{{Cursor: "1", Kind: "user", Text: "PROMPT-CANARY", At: now}, {Cursor: "2", Kind: "assistant", Text: "답변", At: now}}}); err != nil {
		t.Fatal(err)
	}
	routes, err := NewAuthenticatedRoutes(f.boundary, FeatureHandlers{Reads: &ReadHandler{Core: f.core, Engine: e, Principal: func(context.Context) (app.Principal, error) { return app.Principal{Subject: "foreign"}, nil }}})
	if err != nil {
		t.Fatal(err)
	}
	f.server.Config.Handler = routes
	return f, e
}
func TestV2ReadsUseAuthenticatedSubjectAndCSRFAndBoundedPages(t *testing.T) {
	f, _ := readFixture(t)
	token, csrf := loginFixture(t, f, "")
	client := gulv2connect.NewSessionServiceClient(f.server.Client(), f.server.URL)
	listed, err := client.ListSessions(t.Context(), authHeaders(f, &gulv2.ListSessionsRequest{}, token, csrf))
	if err != nil || len(listed.Msg.Sessions) != 1 || listed.Msg.Sessions[0].SessionId != "v2-session" || !listed.Msg.Sessions[0].Unread {
		t.Fatal(listed, err)
	}
	for _, credentials := range [][2]string{{"", csrf}, {token, ""}} {
		if _, err = client.ListSessions(t.Context(), authHeaders(f, &gulv2.ListSessionsRequest{}, credentials[0], credentials[1])); err == nil {
			t.Fatal("v2 auth/CSRF bypass")
		}
		if _, err = client.GetDraft(t.Context(), authHeaders(f, &gulv2.GetDraftRequest{SessionId: "v2-session"}, credentials[0], credentials[1])); err == nil {
			t.Fatal("v2 GetDraft auth/CSRF bypass")
		}
		if _, err = client.SaveDraft(t.Context(), authHeaders(f, &gulv2.SaveDraftRequest{SessionId: "v2-session", Content: "x"}, credentials[0], credentials[1])); err == nil {
			t.Fatal("v2 SaveDraft auth/CSRF bypass")
		}
		fav := true
		if _, err = client.UpdateSession(t.Context(), authHeaders(f, &gulv2.UpdateSessionRequest{SessionId: "v2-session", Favorite: &fav}, credentials[0], credentials[1])); err == nil {
			t.Fatal("v2 UpdateSession auth/CSRF bypass")
		}
	}
	if _, err = client.GetSession(t.Context(), authHeaders(f, &gulv2.GetSessionRequest{SessionId: "foreign"}, token, csrf)); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatal("foreign session", err)
	}
	if _, err = client.ListSessions(t.Context(), authHeaders(f, &gulv2.ListSessionsRequest{Limit: 101}, token, csrf)); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatal("page bound", err)
	}
	opened, err := client.GetSession(t.Context(), authHeaders(f, &gulv2.GetSessionRequest{SessionId: "v2-session"}, token, csrf))
	if err != nil || opened.Msg.Session.Unread || opened.Msg.SendEligible {
		t.Fatal("read view permissions/mark", opened, err)
	}
	conversation := gulv2connect.NewConversationServiceClient(f.server.Client(), f.server.URL)
	page, err := conversation.ListConversation(t.Context(), authHeaders(f, &gulv2.ListConversationRequest{SessionId: "v2-session", Limit: 1}, token, csrf))
	if err != nil || len(page.Msg.Items) != 1 || page.Msg.Items[0].Cursor != "2" || page.Msg.Before != "2" {
		t.Fatal(page, err)
	}
	older, err := conversation.ListConversation(t.Context(), authHeaders(f, &gulv2.ListConversationRequest{SessionId: "v2-session", Before: page.Msg.Before}, token, csrf))
	if err != nil || len(older.Msg.Items) != 1 || older.Msg.Items[0].Text != "PROMPT-CANARY" {
		t.Fatal(older, err)
	}
	if _, err = conversation.ListConversation(t.Context(), authHeaders(f, &gulv2.ListConversationRequest{SessionId: "v2-session", Before: "2", After: "1"}, token, csrf)); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatal("ambiguous paging", err)
	}
	if _, err = conversation.ListConversation(t.Context(), authHeaders(f, &gulv2.ListConversationRequest{SessionId: "v2-session", Before: "2", Around: "1"}, token, csrf)); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatal("ambiguous around paging", err)
	}
	userOnly, err := conversation.ListConversation(t.Context(), authHeaders(f, &gulv2.ListConversationRequest{SessionId: "v2-session", FilterKind: gulv2.ConversationKind_CONVERSATION_KIND_USER}, token, csrf))
	if err != nil || len(userOnly.Msg.Items) != 1 || userOnly.Msg.Items[0].Cursor != "1" || userOnly.Msg.Items[0].Text != "PROMPT-CANARY" {
		t.Fatal("filter_kind user mismatch", userOnly, err)
	}
	around, err := conversation.ListConversation(t.Context(), authHeaders(f, &gulv2.ListConversationRequest{SessionId: "v2-session", Around: "1", Limit: 2}, token, csrf))
	if err != nil || len(around.Msg.Items) != 2 || around.Msg.Items[0].Cursor != "2" || around.Msg.Items[1].Cursor != "1" {
		t.Fatal("around paging mismatch", around, err)
	}
	original, err := conversation.ReadOriginal(t.Context(), authHeaders(f, &gulv2.ReadOriginalRequest{SessionId: "v2-session", Cursor: "1"}, token, csrf))
	if err != nil || original.Msg.ByteLength != uint64(len("PROMPT-CANARY")) || original.Msg.Sha256 != fmt.Sprintf("%x", sha256.Sum256([]byte("PROMPT-CANARY"))) {
		t.Fatal(original, err)
	}
}

type workspaceRecencyFixture struct {
	storage.EngineRepository
	err       error
	listError error
}

func (r workspaceRecencyFixture) LastUsedWorkspace(context.Context, string) (string, error) {
	return "", r.err
}

func (r workspaceRecencyFixture) ListWorkspaces(ctx context.Context, subject string) ([]workspace.Attachment, error) {
	if r.listError != nil {
		return nil, r.listError
	}
	return r.EngineRepository.ListWorkspaces(ctx, subject)
}

func TestV2ListSessionsDistinguishesUnavailableWorkspaceRecency(t *testing.T) {
	cases := []struct {
		name      string
		err       error
		listError error
	}{
		{name: "empty history"},
		{name: "read failed", err: errors.New("synthetic recency read failure")},
		{name: "inventory failed", listError: errors.New("synthetic Workspace inventory failure")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f, e := readFixture(t)
			e.Repo = workspaceRecencyFixture{EngineRepository: f.store.Engine(), err: tc.err, listError: tc.listError}
			token, csrf := loginFixture(t, f, "")
			client := gulv2connect.NewSessionServiceClient(f.server.Client(), f.server.URL)
			listed, err := client.ListSessions(t.Context(), authHeaders(f, &gulv2.ListSessionsRequest{Limit: 1}, token, csrf))
			if err != nil {
				t.Fatal(err)
			}
			wantWorkspaces := 1
			if tc.listError != nil {
				wantWorkspaces = 0
			}
			if len(listed.Msg.Sessions) != 1 || len(listed.Msg.Workspaces) != wantWorkspaces ||
				listed.Msg.LastUsedWorkspaceId != "" || listed.Msg.LastUsedWorkspaceUnavailable != (tc.err != nil || tc.listError != nil) {
				t.Fatalf("unexpected first-page response: %v", listed.Msg)
			}
		})
	}
}

func TestV2ReadsKeepCreationChoiceIndependentOfObservedAccess(t *testing.T) {
	for _, creation := range []struct {
		mode string
		want gulv2.SessionMode
	}{{"unknown", gulv2.SessionMode_SESSION_MODE_UNKNOWN}, {"read_only", gulv2.SessionMode_SESSION_MODE_READ_ONLY}, {"can_edit", gulv2.SessionMode_SESSION_MODE_CAN_EDIT}} {
		t.Run(creation.mode, func(t *testing.T) {
			f, _ := readFixture(t)
			if creation.mode != "unknown" {
				if err := f.store.Engine().RecordCreationMode(t.Context(), "owner", "v2-session", creation.mode); err != nil {
					t.Fatal(err)
				}
			}
			token, csrf := loginFixture(t, f, "")
			client := gulv2connect.NewSessionServiceClient(f.server.Client(), f.server.URL)
			for _, observed := range []string{"can_edit", "read_only", "unknown"} {
				if err := f.store.Engine().Commit(t.Context(), "owner", "v2-session", engine.Batch{Snapshot: provider.Snapshot{Mode: observed, EffectiveAccess: observed, At: time.Now().UTC()}, Health: "READY", TimelineCursor: "2", EventCursor: "2"}); err != nil {
					t.Fatal(err)
				}
				listed, err := client.ListSessions(t.Context(), authHeaders(f, &gulv2.ListSessionsRequest{}, token, csrf))
				if err != nil || len(listed.Msg.Sessions) != 1 || listed.Msg.Sessions[0].Mode != creation.want || listed.Msg.Sessions[0].EffectiveAccess != observed {
					t.Fatal("list changed immutable creation choice", listed, err)
				}
				opened, err := client.GetSession(t.Context(), authHeaders(f, &gulv2.GetSessionRequest{SessionId: "v2-session"}, token, csrf))
				if err != nil || opened.Msg.Session.Mode != creation.want || opened.Msg.Session.EffectiveAccess != observed {
					t.Fatal("get changed immutable creation choice", opened, err)
				}
			}
		})
	}
}
func TestV2ActionChangesRemainObservable(t *testing.T) {
	f, e := readFixture(t)
	token, csrf := loginFixture(t, f, "")
	events := gulv2connect.NewEventsServiceClient(f.server.Client(), f.server.URL)
	e.Hub.Publish("owner", "v2-session", "action")
	e.Hub.Publish("owner", "v2-session", "state")
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	stream, err := events.Watch(ctx, authHeaders(f, &gulv2.WatchRequest{StreamId: "tab"}, token, csrf))
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	for sequence := uint64(1); sequence <= 2; sequence++ {
		if !stream.Receive() {
			t.Fatal("missing state change", stream.Err())
		}
		delta := stream.Msg()
		if delta.Sequence != sequence || delta.SessionId != "v2-session" || delta.Kind != gulv2.DeltaKind_DELTA_KIND_STATE {
			t.Fatalf("state change became invisible: %v", delta)
		}
	}
}

func TestV2AuthAliasAndRevocationCancelIdleWatch(t *testing.T) {
	f, e := readFixture(t)
	authClient := gulv2connect.NewAuthServiceClient(f.server.Client(), f.server.URL)
	login, err := authClient.Login(t.Context(), authHeaders(f, &gulv2.LoginRequest{Password: []byte("browser password 한글 😀")}, "", ""))
	if err != nil || !login.Msg.Session.Authenticated {
		t.Fatal("v2 auth boundary", login, err)
	}
	token, csrf := loginFixture(t, f, "")
	events := gulv2connect.NewEventsServiceClient(f.server.Client(), f.server.URL)
	if _, err = events.Focus(t.Context(), authHeaders(f, &gulv2.FocusRequest{StreamId: "tab", SessionIds: []string{"foreign"}, Visible: true}, token, csrf)); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatal("foreign focus", err)
	}
	e.Hub.Publish("owner", "v2-session", "state")
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	stream, err := events.Watch(ctx, authHeaders(f, &gulv2.WatchRequest{StreamId: "tab"}, token, csrf))
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	if !stream.Receive() || stream.Msg().Sequence != 1 || stream.Msg().SessionId != "v2-session" {
		t.Fatal("watch delivery", stream.Err())
	}
	if _, err = f.client.Logout(t.Context(), authHeaders(f, &gulv2.LogoutRequest{}, token, csrf)); err != nil {
		t.Fatal(err)
	}
	if stream.Receive() {
		t.Fatal("revoked idle stream continued")
	}
	if stream.Err() == nil {
		t.Fatal("revocation was not observed")
	}
}

type corruptOriginalSource struct {
	provider.Reader
	data []byte
	err  error
}

func (p corruptOriginalSource) ReadOriginal(context.Context, provider.Bound, provider.Artifact) ([]byte, error) {
	return append([]byte(nil), p.data...), p.err
}

type originalAuthority struct{}

func (originalAuthority) Resolve(_ context.Context, b bindingmodel.Binding) (provider.Bound, error) {
	return provider.Bound{Binding: b}, nil
}
func TestV2OriginalSourceFailuresAreNotInvalidRequests(t *testing.T) {
	f, e := readFixture(t)
	token, csrf := loginFixture(t, f, "")
	data := []byte("expected source")
	sum := sha256.Sum256(data)
	now := time.Now().UTC()
	if err := f.store.Engine().Commit(t.Context(), "owner", "v2-session", engine.Batch{Snapshot: provider.Snapshot{Mode: "read_only", At: now}, Health: "READY", TimelineCursor: "3", EventCursor: "3", Items: []provider.Item{{Cursor: "3", Kind: "assistant", Artifact: &provider.Artifact{ID: "source", Length: uint64(len(data)), SHA256: fmt.Sprintf("%x", sum)}, At: now}}}); err != nil {
		t.Fatal(err)
	}
	c := gulv2connect.NewConversationServiceClient(f.server.Client(), f.server.URL)
	for _, source := range []corruptOriginalSource{{data: []byte("corrupt source")}, {err: provider.ErrInvalid}} {
		e.Attach(source, originalAuthority{})
		_, err := c.ReadOriginal(t.Context(), authHeaders(f, &gulv2.ReadOriginalRequest{SessionId: "v2-session", Cursor: "3"}, token, csrf))
		if connect.CodeOf(err) != connect.CodeUnavailable {
			t.Fatal("valid original request blamed on caller", err)
		}
		ce, ok := err.(*connect.Error)
		if !ok {
			t.Fatal(err)
		}
		found := false
		for _, detail := range ce.Details() {
			v, de := detail.Value()
			if de != nil {
				t.Fatal(de)
			}
			if d, ok := v.(*gulv2.DomainError); ok {
				found = true
				if d.Code != gulv2.ErrorCode_ERROR_CODE_SOURCE_UNAVAILABLE {
					t.Fatal("source domain", d)
				}
			}
		}
		if !found {
			t.Fatal("missing source domain detail")
		}
	}
	if _, err := c.ListConversation(t.Context(), authHeaders(f, &gulv2.ListConversationRequest{SessionId: "v2-session", Limit: 101}, token, csrf)); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatal("actual caller bound", err)
	}
}

func TestV2DraftCASUpdateSessionAndChronologicalActivity(t *testing.T) {
	f, _ := readFixture(t)
	token, csrf := loginFixture(t, f, "")
	now := time.Now().UTC()
	status := int32(0)
	if err := f.store.Engine().Commit(t.Context(), "owner", "v2-session", engine.Batch{
		Snapshot:    provider.Snapshot{Lifecycle: "RUN_LIFECYCLE_IDLE", Mode: "can_edit", EffectiveAccess: "writer_verified", Revision: 3, At: now},
		Health:      "READY",
		EventCursor: "10",
		Activities: []provider.Activity{
			{Cursor: "8", TurnID: "turn-1", Kind: "CommandCompleted", Command: []string{"go", "test", "./..."}, ExitStatus: &status, At: now},
			{Cursor: "9", TurnID: "turn-1", Kind: "WorkspaceChanges", Paths: []string{"internal/engine/engine.go"}, PathCount: 1, At: now},
		},
	}); err != nil {
		t.Fatal(err)
	}
	client := gulv2connect.NewSessionServiceClient(f.server.Client(), f.server.URL)
	got, err := client.GetSession(t.Context(), authHeaders(f, &gulv2.GetSessionRequest{SessionId: "v2-session"}, token, csrf))
	if err != nil || len(got.Msg.Activity) != 2 || got.Msg.Activity[0].Kind != "CommandCompleted" || got.Msg.Activity[1].Kind != "WorkspaceChanges" || len(got.Msg.Activity[1].ChangedPaths) != 1 {
		t.Fatal("chronological activity projection", got, err)
	}
	draft0, err := client.GetDraft(t.Context(), authHeaders(f, &gulv2.GetDraftRequest{SessionId: "v2-session"}, token, csrf))
	if err != nil || draft0.Msg.Revision != 0 || draft0.Msg.Content != "" {
		t.Fatal("initial draft", draft0, err)
	}
	saved, err := client.SaveDraft(t.Context(), authHeaders(f, &gulv2.SaveDraftRequest{SessionId: "v2-session", ExpectedRevision: 0, Content: "새 지시 초안"}, token, csrf))
	if err != nil || saved.Msg.Conflict || saved.Msg.Revision != 1 || saved.Msg.Content != "새 지시 초안" {
		t.Fatal("save draft", saved, err)
	}
	conflict, err := client.SaveDraft(t.Context(), authHeaders(f, &gulv2.SaveDraftRequest{SessionId: "v2-session", ExpectedRevision: 0, Content: "충돌 초안"}, token, csrf))
	if err != nil || !conflict.Msg.Conflict || conflict.Msg.Revision != 1 || conflict.Msg.Content != "새 지시 초안" {
		t.Fatal("draft conflict", conflict, err)
	}
	fav := true
	name := "자율 실행 세션"
	if _, err = client.UpdateSession(t.Context(), authHeaders(f, &gulv2.UpdateSessionRequest{SessionId: "v2-session", Name: &name, Favorite: &fav}, token, csrf)); connect.CodeOf(err) != connect.CodeResourceExhausted {
		t.Fatal("expected mutation rate limit on 3rd burst mutation", err)
	}
	f.boundary.mu.Lock()
	f.boundary.now = func() time.Time { return now.Add(2 * time.Second) }
	f.boundary.mu.Unlock()
	updated, err := client.UpdateSession(t.Context(), authHeaders(f, &gulv2.UpdateSessionRequest{SessionId: "v2-session", Name: &name, Favorite: &fav}, token, csrf))
	if err != nil || updated.Msg.Session.Name != name || !updated.Msg.Session.Favorite {
		t.Fatal("update session", updated, err)
	}
}

type apiV2Revalidator struct {
	entry workspace.Attachment
}

func (r apiV2Revalidator) Revalidate(_ context.Context, subjectID, workspaceID string) (workspace.Attachment, error) {
	if subjectID != r.entry.SubjectID || workspaceID != r.entry.ID {
		return workspace.Attachment{}, engine.ErrNotFound
	}
	return r.entry, nil
}

type apiV2ControllerStore struct {
	mu       sync.Mutex
	seq      int
	store    *storage.Store
	bindings map[string]engine.AllocatedCredential
}

func (c *apiV2ControllerStore) Allocate(ctx context.Context, subject string) (engine.AllocatedCredential, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.bindings == nil {
		c.bindings = make(map[string]engine.AllocatedCredential)
	}
	c.seq++
	id := fmt.Sprintf("api-cred-%d", c.seq)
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
		FileIdentity: storage.FileIdentity{Device: 1, Inode: uint64(100 + c.seq), Size: 64, Modified: 1},
	}); err != nil {
		return engine.AllocatedCredential{}, err
	}
	cred := engine.AllocatedCredential{
		BindingID:    id,
		ControllerID: "ctrl-" + id,
		Generation:   1,
		InstanceID:   "inst-1",
		Carrier: bindingmodel.Carrier{
			AbsolutePath: "/private/carrier/" + id + ".json",
			ControllerID: "ctrl-" + id,
			Generation:   1,
		},
	}
	c.bindings[subject+"\x00"+id] = cred
	return cred, nil
}

func (c *apiV2ControllerStore) Resolve(_ context.Context, subject, bindingID string) (bindingmodel.Carrier, string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	cred, ok := c.bindings[subject+"\x00"+bindingID]
	if !ok {
		return bindingmodel.Carrier{}, "", errors.New("carrier not found")
	}
	return cred.Carrier, cred.InstanceID, nil
}

type apiV2StubPort struct {
	provider.PublicV2Port
	mu           sync.Mutex
	startRunFn   func(context.Context, *publicv2.StartRunRequest) (*publicv2.StartRunResponse, error)
	getRunFn     func(context.Context, *publicv2.GetRunRequest) (*publicv2.GetRunResponse, error)
	submitTurnFn func(context.Context, *publicv2.SubmitTurnRequest) (*publicv2.SubmitTurnAccepted, error)
	lookupOpFn   func(context.Context, *publicv2.LookupOperationRequest) (*publicv2.LookupOperationResponse, error)
}

func (s *apiV2StubPort) GetProfile(context.Context, *publicv2.GetProfileRequest) (*publicv2.GetProfileResponse, error) {
	return &publicv2.GetProfileResponse{Context: &publicv2.ResponseContext{ServerInstanceId: "api-fixture"},
		Profile: &publicv2.ProfileProjection{Name: "default", RuntimeVersion: proto.String("0.172.0"),
			Compatibility:           publicv2.ProfileCompatibility_PROFILE_COMPATIBILITY_COMPATIBLE,
			SupportedExecutionLanes: []publicv2.ExecutionLane{publicv2.ExecutionLane_EXECUTION_LANE_DEDICATED},
			Models:                  []*publicv2.ModelCapability{{ModelId: "gpt-5", SupportedEfforts: []string{"low", "medium", "high"}}}}}, nil
}

func (s *apiV2StubPort) ValidateProvisioning(_ context.Context, req *publicv2.ValidateProvisioningRequest) (*publicv2.ValidateProvisioningResponse, error) {
	return &publicv2.ValidateProvisioningResponse{Context: &publicv2.ResponseContext{ServerInstanceId: "api-fixture"}, Captured: req.GetInput()}, nil
}
func (s *apiV2StubPort) StartRun(ctx context.Context, req *publicv2.StartRunRequest) (*publicv2.StartRunResponse, error) {
	s.mu.Lock()
	fn := s.startRunFn
	s.mu.Unlock()
	return fn(ctx, req)
}
func (s *apiV2StubPort) GetRun(ctx context.Context, req *publicv2.GetRunRequest) (*publicv2.GetRunResponse, error) {
	s.mu.Lock()
	fn := s.getRunFn
	s.mu.Unlock()
	return fn(ctx, req)
}
func (s *apiV2StubPort) SubmitTurn(ctx context.Context, req *publicv2.SubmitTurnRequest) (*publicv2.SubmitTurnAccepted, error) {
	s.mu.Lock()
	fn := s.submitTurnFn
	s.mu.Unlock()
	return fn(ctx, req)
}
func (s *apiV2StubPort) LookupOperation(ctx context.Context, req *publicv2.LookupOperationRequest) (*publicv2.LookupOperationResponse, error) {
	s.mu.Lock()
	fn := s.lookupOpFn
	s.mu.Unlock()
	return fn(ctx, req)
}

func apiV2RunProjection(runID, controllerID string, rev uint64) *publicv2.RunProjection {
	cursor := fmt.Sprint(rev)
	return &publicv2.RunProjection{
		RecordCompatibility: publicv2.RecordCompatibility_RECORD_COMPATIBILITY_MODERN,
		RunId:               runID,
		WorkspaceId:         "v2-provider",
		Lifecycle:           publicv2.RunLifecycle_RUN_LIFECYCLE_IDLE,
		StateRevision:       rev,
		EventCursor:         cursor,
		Stamp: &publicv2.ProjectionStamp{
			CapturedHeadCursor:       cursor,
			RunStateRevision:         rev,
			WriterStateRevision:      1,
			InteractionStateRevision: 1,
		},
		ControlMode:   publicv2.ControlMode_CONTROL_MODE_DIRECT_INTERACTIVE,
		RequestedMode: publicv2.CreationMode_CREATION_MODE_WRITABLE,
		Controller: &publicv2.ControllerProjection{
			ControllerId: controllerID,
			Kind:         publicv2.ControllerKind_CONTROLLER_KIND_INTERACTIVE_CLIENT,
			Generation:   1,
		},
		WriterAuthority: &publicv2.WriterAuthorityProjection{
			State: publicv2.WriterAuthorityState_WRITER_AUTHORITY_STATE_ACTIVE,
		},
		EffectivePolicy: &publicv2.EffectivePolicyProjection{
			Access: publicv2.EffectiveAccess_EFFECTIVE_ACCESS_WRITE,
		},
		Configuration: &publicv2.RunConfigurationProjection{
			ProfileName: "default",
		},
	}
}

func TestV2CreateSessionSubmitAndRecoveryRPCs(t *testing.T) {
	f, e := readFixture(t)
	if err := os.Chmod(f.fileRoot, 0700); err != nil {
		t.Fatal(err)
	}
	port := &apiV2StubPort{}
	ctrlStore := &apiV2ControllerStore{store: f.store}
	writeStore := engine.V2WriteStore{Root: filepath.Join(f.fileRoot, "v2-replay")}
	revalidator := apiV2Revalidator{entry: workspace.Attachment{
		SubjectID:     "owner",
		ID:            "v2-workspace",
		DisplayName:   "Fixture",
		CanonicalRoot: f.fileRoot,
		ProviderID:    "v2-provider",
		FileDevice:    "1",
		FileInode:     "2",
	}}
	prov := func(_ context.Context, wsID, root, mode, model, effort string) (*publicv2.ProvisioningInput, error) {
		cm := publicv2.CreationMode_CREATION_MODE_WRITABLE
		if mode == "read_only" {
			cm = publicv2.CreationMode_CREATION_MODE_READ_ONLY
		}
		if model == "" {
			model = "gpt-5"
		}
		if effort == "" {
			effort = "medium"
		}
		return &publicv2.ProvisioningInput{
			Workspace: &publicv2.WorkspaceRef{
				AbsolutePath:        root,
				ExpectedWorkspaceId: wsID,
			},
			Selection: &publicv2.ProvisioningSelection{
				ProfileName:          "default",
				RoleName:             "general",
				PolicyName:           "default",
				PolicySnapshotDigest: "sha256:" + strings.Repeat("3", 64),
				Configuration: &publicv2.AdmittedConfiguration{
					ExecutionLane:             publicv2.ExecutionLane_EXECUTION_LANE_DEDICATED,
					PurposeKind:               publicv2.PurposeKind_PURPOSE_KIND_INTERACTIVE,
					RequestedAccess:           cm,
					Model:                     model,
					Effort:                    effort,
					InstructionIdentityDigest: "sha256:" + strings.Repeat("2", 64),
				},
				AgentConfigurationDigest: "sha256:" + strings.Repeat("1", 64),
			},
			Instructions: &publicv2.CapturedInstructions{
				RoleName:                  "general",
				RoleSnapshotDigest:        "sha256:" + strings.Repeat("4", 64),
				InstructionIdentityDigest: "sha256:" + strings.Repeat("2", 64),
			},
		}, nil
	}
	e.AttachV2(port, writeStore, revalidator, ctrlStore, prov, "")

	token, csrf := loginFixture(t, f, "")
	client := gulv2connect.NewSessionServiceClient(f.server.Client(), f.server.URL)

	advanceClock := func(sec int) {
		f.boundary.mu.Lock()
		base := f.boundary.now()
		f.boundary.now = func() time.Time { return base.Add(time.Duration(sec) * time.Second) }
		f.boundary.mu.Unlock()
	}

	listed, err := client.ListSessions(t.Context(), authHeaders(f, &gulv2.ListSessionsRequest{}, token, csrf))
	if err != nil || len(listed.Msg.Workspaces) != 1 || listed.Msg.Workspaces[0].WorkspaceId != "v2-workspace" {
		t.Fatalf("expected workspaces in ListSessions, got %+v err=%v", listed, err)
	}

	// Reject invalid mode (SESSION_MODE_UNKNOWN).
	if _, err := client.CreateSession(t.Context(), authHeaders(f, &gulv2.CreateSessionRequest{
		WorkspaceId:     "v2-workspace",
		Mode:            gulv2.SessionMode_SESSION_MODE_UNKNOWN,
		ClientAttemptId: "bad-mode-1",
	}, token, csrf)); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("expected InvalidArgument on unknown mode, got %v", err)
	}

	advanceClock(2)
	var activeCtrlID string
	port.startRunFn = func(_ context.Context, req *publicv2.StartRunRequest) (*publicv2.StartRunResponse, error) {
		activeCtrlID = req.GetController().GetExpectedControllerId()
		return &publicv2.StartRunResponse{
			Run:            apiV2RunProjection("run-api-1", activeCtrlID, 1),
			IdempotencyKey: req.GetIdempotencyKey(),
		}, nil
	}
	port.getRunFn = func(_ context.Context, _ *publicv2.GetRunRequest) (*publicv2.GetRunResponse, error) {
		return &publicv2.GetRunResponse{
			Run: apiV2RunProjection("run-api-1", activeCtrlID, 1),
		}, nil
	}
	// Make auto-submit of initialPrompt return DeadlineExceeded so we observe both accepted session creation and an unknown initial submit!
	port.submitTurnFn = func(_ context.Context, _ *publicv2.SubmitTurnRequest) (*publicv2.SubmitTurnAccepted, error) {
		return nil, connect.NewError(connect.CodeDeadlineExceeded, errors.New("timeout"))
	}
	port.lookupOpFn = func(_ context.Context, req *publicv2.LookupOperationRequest) (*publicv2.LookupOperationResponse, error) {
		runID := "run-api-1"
		subj := &publicv2.SubjectIdentities{RunId: &runID}
		if req.GetOperation().GetOperationKind() == publicv2.OperationKind_OPERATION_KIND_SUBMIT_TURN {
			turnID := "turn-api-1"
			subj.TurnId = &turnID
		}
		return &publicv2.LookupOperationResponse{
			Result: &publicv2.LookupOperationResponse_Accepted{
				Accepted: &publicv2.AcceptedOperation{
					Receipt: &publicv2.OperationReceipt{
						Operation:           req.GetOperation(),
						AcceptedInputDigest: "sha256:" + strings.Repeat("a", 64),
						ReceiptId:           "rcpt-api-1",
						Subjects:            subj,
						Effect:              publicv2.EffectState_EFFECT_STATE_ACCEPTED,
					},
					CurrentOutcome: publicv2.OperationOutcome_OPERATION_OUTCOME_COMPLETED,
				},
			},
		}, nil
	}

	created, err := client.CreateSession(t.Context(), authHeaders(f, &gulv2.CreateSessionRequest{
		WorkspaceId:     "v2-workspace",
		Name:            "새 세션",
		Mode:            gulv2.SessionMode_SESSION_MODE_CAN_EDIT,
		InitialPrompt:   "초기 프롬프트",
		ClientAttemptId: "ca-create-1",
	}, token, csrf))
	if err != nil {
		t.Fatalf("CreateSession failed: %v", err)
	}
	if created.Msg.Creation.GetStatus() != gulv2.AttemptStatus_ATTEMPT_STATUS_ACCEPTED || created.Msg.Session == nil || created.Msg.Draft.GetRevision() != 1 {
		t.Fatalf("unexpected CreateSession response: %+v", created.Msg)
	}
	if created.Msg.InitialSubmit == nil || created.Msg.InitialSubmit.GetStatus() != gulv2.AttemptStatus_ATTEMPT_STATUS_UNKNOWN {
		t.Fatalf("expected InitialSubmit unknown, got %+v", created.Msg.InitialSubmit)
	}
	sessionID := created.Msg.Session.SessionId

	gotSess, err := client.GetSession(t.Context(), authHeaders(f, &gulv2.GetSessionRequest{SessionId: sessionID}, token, csrf))
	if err != nil || gotSess.Msg.SendEligible || gotSess.Msg.OpenSubmit == nil {
		t.Fatalf("expected SendEligible=false and OpenSubmit present, got %+v err=%v", gotSess, err)
	}

	advanceClock(2)
	resolved, err := client.ResolveUnknownSubmit(t.Context(), authHeaders(f, &gulv2.ResolveUnknownSubmitRequest{
		SessionId: sessionID,
		AttemptId: created.Msg.InitialSubmit.GetAttemptId(),
		Action:    gulv2.SubmitRecoveryAction_SUBMIT_RECOVERY_ACTION_CHECK_STATUS,
	}, token, csrf))
	if err != nil {
		t.Fatalf("ResolveUnknownSubmit failed: %v", err)
	}
	if resolved.Msg.Attempt.GetStatus() != gulv2.AttemptStatus_ATTEMPT_STATUS_ACCEPTED || resolved.Msg.Draft.GetContent() != "" || resolved.Msg.Draft.GetRevision() != 2 {
		t.Fatalf("unexpected ResolveUnknownSubmit response: %+v", resolved.Msg)
	}
}
