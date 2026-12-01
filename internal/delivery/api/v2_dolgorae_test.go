package api

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect"
	gulv2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
	"github.com/rootkernel/gul/internal/app"
	"github.com/rootkernel/gul/internal/dolgoraev2"
	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/storage"
	"github.com/rootkernel/gul/internal/workspace"
)

func TestDolgoraeV2ConnectRPCHandlers(t *testing.T) {
	wsDir := t.TempDir()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v2/health", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(dolgoraev2.Health{Status: "ok", Version: "2.0.0-alpha.1", APIVersion: "v2", PID: 1})
	})
	mux.HandleFunc("GET /v2/capabilities", func(w http.ResponseWriter, r *http.Request) {
		ver := "0.172.0"
		_ = json.NewEncoder(w).Encode(dolgoraev2.Capabilities{
			APIVersion: "v2",
			Drivers: []dolgoraev2.DriverCapabilities{{
				DriverID: "codex-app", CLIVersion: &ver, Available: true, SupportsEffort: true, SupportsInteractiveApproval: true,
				Models: []dolgoraev2.DriverModel{{ID: "gpt-5.4", DisplayName: "GPT-5.4", Efforts: []string{"low", "high"}}},
			}},
		})
	})
	mux.HandleFunc("GET /v2/roles", func(w http.ResponseWriter, r *http.Request) {
		drv := "codex-app"
		_ = json.NewEncoder(w).Encode(dolgoraev2.ListRolesResponse{
			Roles: []dolgoraev2.RoleSummary{{Name: "reviewer", Source: "workspace", Driver: &drv, Access: "read_only", ApprovalPolicy: "auto_deny"}},
		})
	})
	mux.HandleFunc("GET /v2/roles/{name}", func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("name")
		drv := "codex-app"
		_ = json.NewEncoder(w).Encode(dolgoraev2.RoleDetail{
			RoleSummary:  dolgoraev2.RoleSummary{Name: name, Source: "workspace", Driver: &drv, Access: "read_only", ApprovalPolicy: "interactive"},
			Instructions: "# Role " + name + "\nCheck everything.",
		})
	})
	mux.HandleFunc("POST /v2/sessions", func(w http.ResponseWriter, r *http.Request) {
		var req dolgoraev2.CreateSessionRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(dolgoraev2.SessionSnapshot{
			SessionID: "sess-1", RootSessionID: "sess-1", Driver: req.Driver, Workspace: req.Workspace,
			Status: "active", Access: req.Access, ApprovalPolicy: req.ApprovalPolicy,
			SessionGeneration: 1, Revision: 1, HeadCursor: "1",
		})
	})
	mux.HandleFunc("GET /v2/sessions/sess-1", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(dolgoraev2.SessionSnapshot{
			SessionID: "sess-1", RootSessionID: "sess-1", Driver: "codex-app", Workspace: wsDir,
			Status: "idle", Access: "workspace_write", ApprovalPolicy: "interactive",
			SessionGeneration: 1, Revision: 2, HeadCursor: "2",
		})
	})
	mux.HandleFunc("POST /v2/sessions/sess-1/resume", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(dolgoraev2.SessionSnapshot{
			SessionID: "sess-1", RootSessionID: "sess-1", Driver: "codex-app", Workspace: wsDir,
			Status: "active", Access: "workspace_write", ApprovalPolicy: "interactive",
			SessionGeneration: 2, Revision: 3, HeadCursor: "3",
		})
	})
	mux.HandleFunc("GET /v2/sessions", func(w http.ResponseWriter, r *http.Request) {
		parent := "sess-1"
		_ = json.NewEncoder(w).Encode(dolgoraev2.ListSessionsResponse{
			Sessions: []dolgoraev2.SessionSnapshot{
				{SessionID: "sess-1", RootSessionID: "sess-1", Driver: "codex-app", Workspace: wsDir, Status: "active"},
				{SessionID: "sess-child", RootSessionID: "sess-1", ParentSessionID: &parent, Depth: 1, Driver: "claude-wire", Workspace: wsDir, Status: "active"},
			},
		})
	})
	mux.HandleFunc("GET /v2/sessions/sess-1/interactions", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(dolgoraev2.InteractionList{})
	})
	mux.HandleFunc("GET /v2/sessions/sess-1/timeline", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(dolgoraev2.TimelinePage{SessionID: "sess-1"})
	})
	mux.HandleFunc("GET /v2/sessions/sess-1/mailbox", func(w http.ResponseWriter, r *http.Request) {
		from, body := "sess-child", "DONE"
		_ = json.NewEncoder(w).Encode(dolgoraev2.MailboxPage{
			Messages: []dolgoraev2.MailboxMessage{{MessageID: "m1", Cursor: "1", FromSessionID: &from, InlineBody: &body, CreatedAt: time.Now().UTC()}},
		})
	})

	sockDir, err := os.MkdirTemp("", "apisock")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(sockDir)
	sock := filepath.Join(sockDir, "dolgorae.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: mux}
	go func() { _ = srv.Serve(ln) }()
	defer func() { _ = srv.Close(); _ = ln.Close() }()

	stateDir := filepath.Join(t.TempDir(), "state")
	if err := os.MkdirAll(stateDir, 0700); err != nil {
		t.Fatal(err)
	}
	store, err := storage.Open(context.Background(), filepath.Join(stateDir, "gul.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.Auth().CreateAccount(context.Background(), "owner", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := store.Presentation().CreateAttachment(context.Background(), workspace.Attachment{
		SubjectID: "owner", ID: "ws-1", CanonicalRoot: wsDir, ProviderID: "p1", FileDevice: "1", FileInode: "1", DisplayName: "Demo",
	}); err != nil {
		t.Fatal(err)
	}

	mgr := dolgoraev2.NewManager(dolgoraev2.ManagerConfig{SocketPath: sock})
	if err := mgr.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer mgr.Stop(context.Background())

	core := app.NewCore(app.Dependencies{
		Authorization: allowOwner{},
		Persistence:   store,
		Provider:      mgr,
		Lifecycle:     mgr,
	})
	if err := core.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer core.Stop(context.Background())
	eng := engine.New(store.V2Meta(), mgr.Client(), mgr.Ready, t.TempDir())
	h := &ReadHandler{
		Core:      core,
		Principal: func(context.Context) (app.Principal, error) { return app.Principal{Subject: "owner"}, nil },
		Engine:    eng,
	}

	optsResp, err := h.GetCreationOptions(context.Background(), connect.NewRequest(&gulv2.GetCreationOptionsRequest{WorkspaceId: "ws-1"}))
	if err != nil || len(optsResp.Msg.Drivers) != 1 || len(optsResp.Msg.Roles) != 1 {
		t.Fatalf("GetCreationOptions failed: %+v err=%v", optsResp, err)
	}

	created, err := h.CreateSession(context.Background(), connect.NewRequest(&gulv2.CreateSessionRequest{
		WorkspaceId: "ws-1", Name: "Codex Test", Driver: "codex-app", Mode: gulv2.SessionMode_SESSION_MODE_CAN_EDIT, ApprovalPolicy: "interactive", AllowDelegation: true,
	}))
	if err != nil || created.Msg.Session.Driver != "codex-app" {
		t.Fatalf("CreateSession failed: %+v err=%v", created, err)
	}

	detail, err := h.GetSession(context.Background(), connect.NewRequest(&gulv2.GetSessionRequest{SessionId: "sess-1"}))
	if err != nil || len(detail.Msg.Children) != 1 || detail.Msg.Children[0].Driver != "claude-wire" || len(detail.Msg.Mailbox) != 1 {
		t.Fatalf("GetSession tree/mailbox failed: %+v err=%v", detail, err)
	}

	resumed, err := h.ResumeSession(context.Background(), connect.NewRequest(&gulv2.ResumeSessionRequest{SessionId: "sess-1"}))
	if err != nil || resumed.Msg.State != gulv2.SessionState_SESSION_STATE_ACTIVE {
		t.Fatalf("ResumeSession failed: %+v err=%v", resumed, err)
	}

	// M7: SESSION_MODE_UNSPECIFIED and invalid approval_policy must be rejected
	if _, err := h.CreateSession(context.Background(), connect.NewRequest(&gulv2.CreateSessionRequest{
		WorkspaceId: "ws-1", Driver: "codex-app", Mode: gulv2.SessionMode_SESSION_MODE_UNSPECIFIED,
	})); err == nil {
		t.Fatalf("expected error on SESSION_MODE_UNSPECIFIED")
	}
	if _, err := h.CreateSession(context.Background(), connect.NewRequest(&gulv2.CreateSessionRequest{
		WorkspaceId: "ws-1", Driver: "codex-app", Mode: gulv2.SessionMode_SESSION_MODE_CAN_EDIT, ApprovalPolicy: "always_allow_root",
	})); err == nil {
		t.Fatalf("expected error on invalid approval_policy")
	}

	// H1: pickNativeDecisionID must fail closed without fallback or scope widening
	onlyAllow := dolgoraev2.InteractionRecord{
		Decisions: []dolgoraev2.DecisionOption{{DecisionID: "d-allow", Kind: "allow_once"}},
	}
	if _, _, err := pickNativeDecisionID(onlyAllow, gulv2.InteractionDecision_INTERACTION_DECISION_DECLINE); err == nil {
		t.Fatalf("DECLINE must not fall back to allow_once")
	}
	if _, _, err := pickNativeDecisionID(onlyAllow, gulv2.InteractionDecision_INTERACTION_DECISION_UNSPECIFIED); err == nil {
		t.Fatalf("UNSPECIFIED decision must fail closed")
	}
	onlySession := dolgoraev2.InteractionRecord{
		Decisions: []dolgoraev2.DecisionOption{{DecisionID: "d-sess", Kind: "allow_session"}},
	}
	if _, _, err := pickNativeDecisionID(onlySession, gulv2.InteractionDecision_INTERACTION_DECISION_ACCEPT_ONCE); err == nil {
		t.Fatalf("ACCEPT_ONCE must not widen to allow_session")
	}

	// B1: permission_request approval must require exact match on requested permissions (fail-closed)
	if exactPermissionSetMatch([]string{"fs.read", "fs.write"}, []string{"fs.read"}) {
		t.Fatalf("partial permission subset must be rejected fail-closed")
	}
	if exactPermissionSetMatch([]string{"fs.read"}, nil) {
		t.Fatalf("empty granted permissions must be rejected fail-closed")
	}
	if !exactPermissionSetMatch([]string{"fs.read", "fs.write"}, []string{"fs.write", "fs.read"}) {
		t.Fatalf("exact permission set match should succeed")
	}

	// Stage 2B: ListRoles, GetRole, SaveWorkspaceRole + remote auto_approve_scoped denial
	roleList, err := h.ListRoles(context.Background(), connect.NewRequest(&gulv2.ListRolesRequest{WorkspaceId: "ws-1"}))
	if err != nil || len(roleList.Msg.Roles) != 1 || roleList.Msg.Roles[0].Name != "reviewer" {
		t.Fatalf("ListRoles failed: %+v err=%v", roleList, err)
	}
	roleDetail, err := h.GetRole(context.Background(), connect.NewRequest(&gulv2.GetRoleRequest{WorkspaceId: "ws-1", Name: "reviewer"}))
	if err != nil || roleDetail.Msg.Meta.Name != "reviewer" || roleDetail.Msg.Instructions == "" {
		t.Fatalf("GetRole failed: %+v err=%v", roleDetail, err)
	}
	saved, err := h.SaveWorkspaceRole(context.Background(), connect.NewRequest(&gulv2.SaveWorkspaceRoleRequest{
		WorkspaceId:    "ws-1",
		Name:           "auditor",
		Driver:         "codex-app",
		Access:         "read_only",
		ApprovalPolicy: "interactive",
		Instructions:   "# Auditor\nAudit carefully.",
	}))
	if err != nil || saved.Msg.Meta.Name != "auditor" {
		t.Fatalf("SaveWorkspaceRole failed: %+v err=%v", saved, err)
	}
	// Remote browser (non-desktop) must NOT author auto_approve_scoped roles
	b := &BrowserBoundary{}
	h.Boundary = b
	remoteCtx := context.WithValue(context.Background(), authRequestKey{}, &authRequest{owner: b, ingress: remoteIngress})
	if _, err := h.SaveWorkspaceRole(remoteCtx, connect.NewRequest(&gulv2.SaveWorkspaceRoleRequest{
		WorkspaceId:    "ws-1",
		Name:           "auto-role",
		Driver:         "codex-app",
		Access:         "workspace_write",
		ApprovalPolicy: "auto_approve_scoped",
		Instructions:   "# Auto\nRun.",
	})); err == nil {
		t.Fatalf("expected remote SaveWorkspaceRole with auto_approve_scoped to fail")
	}
	// Desktop host IS allowed to author auto_approve_scoped roles
	desktopCtx := context.WithValue(context.Background(), authRequestKey{}, &authRequest{owner: b, ingress: desktopIngress})
	if _, err := h.SaveWorkspaceRole(desktopCtx, connect.NewRequest(&gulv2.SaveWorkspaceRoleRequest{
		WorkspaceId:    "ws-1",
		Name:           "auto-role",
		Driver:         "codex-app",
		Access:         "workspace_write",
		ApprovalPolicy: "auto_approve_scoped",
		Instructions:   "# Auto\nRun.",
	})); err != nil {
		t.Fatalf("expected desktop SaveWorkspaceRole with auto_approve_scoped to succeed: %v", err)
	}
}

type allowOwner struct{}

func (allowOwner) Authorize(context.Context, app.Principal) error { return nil }
