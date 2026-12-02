package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/dolgoraev2"
	"github.com/rootkernel/gul/internal/workspace"
)

type memMetaStore struct {
	ws     map[string]workspace.Attachment
	metas  map[string]DirectSessionMetadata
	drafts map[string]Draft
}

func newMemMetaStore(wsPath string) *memMetaStore {
	return &memMetaStore{
		ws: map[string]workspace.Attachment{
			"ws-1": {ID: "ws-1", CanonicalRoot: wsPath, DisplayName: "Demo"},
		},
		metas:  map[string]DirectSessionMetadata{},
		drafts: map[string]Draft{},
	}
}

func (m *memMetaStore) ListSessionMeta(context.Context, string) ([]DirectSessionMetadata, error) {
	var out []DirectSessionMetadata
	for _, v := range m.metas {
		out = append(out, v)
	}
	return out, nil
}
func (m *memMetaStore) GetSessionMeta(_ context.Context, _, sid string) (DirectSessionMetadata, error) {
	v, ok := m.metas[sid]
	if !ok {
		return v, ErrNotFound
	}
	return v, nil
}
func (m *memMetaStore) UpsertSessionMeta(_ context.Context, meta DirectSessionMetadata) error {
	m.metas[meta.SessionID] = meta
	return nil
}
func (m *memMetaStore) UpdateSessionFlags(_ context.Context, _, sid string, name *string, fav, arch *bool) (DirectSessionMetadata, error) {
	v := m.metas[sid]
	if name != nil {
		v.DisplayName = *name
	}
	if fav != nil {
		v.Favorite = *fav
	}
	if arch != nil {
		v.Archived = *arch
	}
	m.metas[sid] = v
	return v, nil
}
func (m *memMetaStore) GetDraft(_ context.Context, _, sid string) (Draft, error) {
	return m.drafts[sid], nil
}
func (m *memMetaStore) SaveDraft(_ context.Context, _, sid string, expectedRev uint64, content string, _ []string, _ bool) (Draft, bool, []string, error) {
	cur := m.drafts[sid]
	if cur.Revision != expectedRev {
		return cur, true, nil, nil
	}
	cur.Content = content
	cur.Revision++
	m.drafts[sid] = cur
	return cur, false, nil, nil
}
func (m *memMetaStore) ConsumeDraft(_ context.Context, _, sid string, expectedRev uint64) (Draft, []string, error) {
	cur := m.drafts[sid]
	if cur.Revision != expectedRev {
		return cur, nil, ErrConflict
	}
	var removed []string
	for _, a := range cur.Attachments {
		if a.LocalPath != "" {
			removed = append(removed, a.LocalPath)
		}
	}
	cur.Content = ""
	cur.Attachments = nil
	cur.Revision++
	m.drafts[sid] = cur
	return cur, removed, nil
}
func (m *memMetaStore) StageAttachment(_ context.Context, _, sid string, expectedRev uint64, att Attachment) (Draft, error) {
	cur := m.drafts[sid]
	if cur.Revision != expectedRev {
		return cur, ErrConflict
	}
	cur.Attachments = append(cur.Attachments, att)
	cur.Revision++
	m.drafts[sid] = cur
	return cur, nil
}
func (m *memMetaStore) DiscardAttachment(_ context.Context, _, sid string, expectedRev uint64, attID string) (Draft, []string, error) {
	cur := m.drafts[sid]
	if cur.Revision != expectedRev {
		return cur, nil, ErrConflict
	}
	var kept []Attachment
	var removed []string
	for _, a := range cur.Attachments {
		if a.ID == attID {
			if a.LocalPath != "" {
				removed = append(removed, a.LocalPath)
			}
			continue
		}
		kept = append(kept, a)
	}
	cur.Attachments = kept
	cur.Revision++
	m.drafts[sid] = cur
	return cur, removed, nil
}
func (m *memMetaStore) ListWorkspaces(context.Context, string) ([]workspace.Attachment, error) {
	var out []workspace.Attachment
	for _, w := range m.ws {
		out = append(out, w)
	}
	return out, nil
}
func (m *memMetaStore) WorkspaceByID(_ context.Context, _, id string) (workspace.Attachment, error) {
	w, ok := m.ws[id]
	if !ok {
		return w, ErrNotFound
	}
	return w, nil
}
func (m *memMetaStore) WorkspaceByPath(_ context.Context, _, p string) (workspace.Attachment, error) {
	for _, w := range m.ws {
		if w.CanonicalRoot == p {
			return w, nil
		}
	}
	return workspace.Attachment{}, ErrNotFound
}
func (m *memMetaStore) TouchWorkspaceUsage(context.Context, string, string) error { return nil }
func (m *memMetaStore) LastUsedWorkspace(context.Context, string) (string, error) {
	return "ws-1", nil
}

func startMockDolgorae(t *testing.T, handler http.Handler) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "engsock")
	if err != nil {
		t.Fatal(err)
	}
	sock := filepath.Join(dir, "dolgorae.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: handler}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
		_ = ln.Close()
		_ = os.RemoveAll(dir)
	})
	return sock
}

func TestEngineLifecycleSpecialistTreeAndConflictRetry(t *testing.T) {
	wsDir := t.TempDir()
	var sessionRev atomic.Uint64
	sessionRev.Store(2)
	var answerCalls atomic.Int32
	var interactionStatus atomic.Value
	interactionStatus.Store("pending")

	mux := http.NewServeMux()
	mux.HandleFunc("GET /v2/capabilities", func(w http.ResponseWriter, r *http.Request) {
		ver := "2.1.332"
		_ = json.NewEncoder(w).Encode(dolgoraev2.Capabilities{
			APIVersion: "v2",
			Drivers:    []dolgoraev2.DriverCapabilities{{DriverID: "claude-wire", CLIVersion: &ver, Available: true}},
		})
	})
	mux.HandleFunc("GET /v2/roles", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(dolgoraev2.ListRolesResponse{
			Roles: []dolgoraev2.RoleSummary{{Name: "reviewer", Source: "workspace", Access: "read_only", ApprovalPolicy: "auto_deny"}},
		})
	})
	mux.HandleFunc("POST /v2/sessions", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(dolgoraev2.SessionSnapshot{
			SessionID: "sess-root", RootSessionID: "sess-root", Driver: "claude-wire", Workspace: wsDir,
			Status: "active", Access: "workspace_write", ApprovalPolicy: "interactive",
			SessionGeneration: 1, Revision: 2, HeadCursor: "2", InteractionRevision: 1,
		})
	})
	mux.HandleFunc("GET /v2/sessions/sess-root", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(dolgoraev2.SessionSnapshot{
			SessionID: "sess-root", RootSessionID: "sess-root", Driver: "claude-wire", Workspace: wsDir,
			Status: "active", Access: "workspace_write", ApprovalPolicy: "interactive",
			SessionGeneration: 1, Revision: sessionRev.Load(), HeadCursor: "3", InteractionRevision: 1, PendingInteractionCount: 1,
		})
	})
	mux.HandleFunc("GET /v2/sessions/sess-foreign", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(dolgoraev2.SessionSnapshot{
			SessionID: "sess-foreign", RootSessionID: "sess-foreign", Driver: "claude-wire", Workspace: "/unattached/foreign/workspace",
			Status: "active", Access: "workspace_write", ApprovalPolicy: "interactive",
			SessionGeneration: 1, Revision: 1, HeadCursor: "1",
		})
	})
	mux.HandleFunc("GET /v2/sessions", func(w http.ResponseWriter, r *http.Request) {
		parent := "sess-root"
		role := "reviewer"
		_ = json.NewEncoder(w).Encode(dolgoraev2.ListSessionsResponse{
			Sessions: []dolgoraev2.SessionSnapshot{
				{SessionID: "sess-root", RootSessionID: "sess-root", Driver: "claude-wire", Workspace: wsDir, Status: "active", Access: "workspace_write"},
				{SessionID: "sess-child", RootSessionID: "sess-root", ParentSessionID: &parent, Depth: 1, Role: &role, Driver: "codex-app", Workspace: wsDir, Status: "active", Access: "read_only"},
				{SessionID: "sess-foreign", RootSessionID: "sess-foreign", Driver: "claude-wire", Workspace: "/unattached/foreign/workspace", Status: "active", Access: "workspace_write"},
			},
		})
	})
	mux.HandleFunc("GET /v2/sessions/sess-root/timeline", func(w http.ResponseWriter, r *http.Request) {
		u, a := "hello", "world"
		_ = json.NewEncoder(w).Encode(dolgoraev2.TimelinePage{
			SessionID: "sess-root",
			Items: []dolgoraev2.TimelineItem{
				{Cursor: "1", Kind: "user_message", InlineText: &u, CreatedAt: time.Now().UTC()},
				{Cursor: "2", Kind: "assistant_message", InlineText: &a, CreatedAt: time.Now().UTC()},
			},
		})
	})
	mux.HandleFunc("GET /v2/sessions/sess-root/mailbox", func(w http.ResponseWriter, r *http.Request) {
		from, body := "sess-child", "CHILD_DONE"
		_ = json.NewEncoder(w).Encode(dolgoraev2.MailboxPage{
			Messages: []dolgoraev2.MailboxMessage{{MessageID: "m1", Cursor: "1", FromSessionID: &from, InlineBody: &body, CreatedAt: time.Now().UTC()}},
		})
	})
	mux.HandleFunc("GET /v2/sessions/sess-root/interactions", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(dolgoraev2.InteractionList{
			SessionRevision: sessionRev.Load(), InteractionRevision: 1,
			Interactions: []dolgoraev2.InteractionRecord{{
				InteractionID: "int-1", TurnID: "t1", SessionGeneration: 1, InteractionRevision: 1, SessionRevision: sessionRev.Load(),
				Kind: dolgoraev2.InteractionKind{Kind: "command_approval", Command: []string{"echo", "ok"}}, Title: "Run echo",
				Decisions: []dolgoraev2.DecisionOption{{DecisionID: "allow_once", Label: "Allow", Kind: "allow_once"}},
				Status:    interactionStatus.Load().(string),
			}},
		})
	})
	mux.HandleFunc("POST /v2/sessions/sess-root/interactions/int-1/answer", func(w http.ResponseWriter, r *http.Request) {
		n := answerCalls.Add(1)
		if n == 1 {
			// Simulate benign streaming session_revision bump while interaction_revision stayed 1 (DF-V2-006).
			sessionRev.Store(3)
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(`{"error":{"code":"SNAPSHOT_CONFLICT","message":"session revision moved"}}`))
			return
		}
		interactionStatus.Store("resolved")
		_ = json.NewEncoder(w).Encode(dolgoraev2.AnswerInteractionResponse{
			InteractionID: "int-1", Status: "resolved", SessionRevision: 4, InteractionRevision: 2, HeadCursor: "4",
		})
	})
	mux.HandleFunc("GET /v2/sessions/sess-root/events", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "id: 3\nevent: interaction_requested\ndata: {}\n\n")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	})

	sock := startMockDolgorae(t, mux)
	client := dolgoraev2.NewClient(sock)
	defer client.CloseIdleConnections()
	eng := New(newMemMetaStore(wsDir), client, nil, t.TempDir())
	ctx := context.Background()
	if err := eng.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer eng.Stop(ctx)

	opts, err := eng.GetCreationOptions(ctx, "subj-1", "ws-1")
	if err != nil || len(opts.Drivers) != 1 || len(opts.Roles) != 1 {
		t.Fatalf("GetCreationOptions failed: %+v err=%v", opts, err)
	}

	created, err := eng.CreateSession(ctx, "subj-1", CreateParams{
		WorkspaceID: "ws-1", Name: "Root", Driver: "claude-wire", Access: "workspace_write", ApprovalPolicy: "interactive", AllowDelegation: true,
	})
	if err != nil || created.Summary.ID != "sess-root" {
		t.Fatalf("CreateSession failed: %+v err=%v", created, err)
	}

	detail, err := eng.Get(ctx, "subj-1", "sess-root")
	if err != nil || len(detail.Children) != 1 || detail.Children[0].ID != "sess-child" || len(detail.Mailbox) != 1 || detail.Mailbox[0].Body != "CHILD_DONE" {
		t.Fatalf("Get specialist tree/mailbox failed: %+v err=%v", detail, err)
	}

	// H2: unattached workspace sessions are filtered from List and rejected by Get
	listed, err := eng.List(ctx, "subj-1", ListParams{})
	if err != nil || len(listed) != 2 {
		t.Fatalf("expected 2 attached sessions (foreign excluded), got %d err=%v", len(listed), err)
	}
	if _, err := eng.Get(ctx, "subj-1", "sess-foreign"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for unattached foreign workspace session, got %v", err)
	}

	items, _, _, err := eng.ListConversation(ctx, "subj-1", "sess-root", "", "", 50, "")
	if err != nil || len(items) != 2 || items[0].Cursor != "2" || items[1].PromptOrdinal != 1 {
		t.Fatalf("ListConversation failed: %+v err=%v", items, err)
	}

	// M1: zero revision / generation must be rejected fail-closed with ErrInvalid
	if _, err := eng.ResolveInteraction(ctx, ResolveParams{SubjectID: "subj-1", SessionID: "sess-root", InteractionID: "int-1", DecisionID: "allow_once"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("expected ErrInvalid on zero interaction_revision/session_generation, got %v", err)
	}

	// Verify automatic single retry on benign session_revision 409 conflict
	res, err := eng.ResolveInteraction(ctx, ResolveParams{
		SubjectID: "subj-1", SessionID: "sess-root", InteractionID: "int-1", TurnID: "t1", SessionGeneration: 1,
		ExpectedInteractionRevision: 1, ExpectedSessionRevision: 2, DecisionID: "allow_once",
	})
	if err != nil || res.Status != "resolved" || answerCalls.Load() != 2 {
		t.Fatalf("expected 409 retry to succeed cleanly, got res=%+v calls=%d err=%v", res, answerCalls.Load(), err)
	}

	// Second resolve on already-resolved interaction MUST fail with ErrConflict
	if _, err := eng.ResolveInteraction(ctx, ResolveParams{
		SubjectID: "subj-1", SessionID: "sess-root", InteractionID: "int-1",
		SessionGeneration: 1, ExpectedInteractionRevision: 1, DecisionID: "allow_once",
	}); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict on already resolved interaction, got %v", err)
	}

	// M9: staged JPEG attachment is written and deleted from disk on DiscardAttachment
	jpegBytes := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10}
	if _, err := eng.StageAttachment(ctx, "subj-1", "sess-root", 0, []byte("not-jpeg"), "auto"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("expected ErrInvalid for non-JPEG payload, got %v", err)
	}
	dStaged, err := eng.StageAttachment(ctx, "subj-1", "sess-root", 0, jpegBytes, "auto")
	if err != nil || len(dStaged.Attachments) != 1 {
		t.Fatalf("StageAttachment failed: %+v err=%v", dStaged, err)
	}
	attPath := dStaged.Attachments[0].LocalPath
	if _, err := os.Stat(attPath); err != nil {
		t.Fatalf("expected staged attachment file on disk: %v", err)
	}
	if _, err := eng.DiscardAttachment(ctx, "subj-1", "sess-root", dStaged.Revision, dStaged.Attachments[0].ID); err != nil {
		t.Fatalf("DiscardAttachment failed: %v", err)
	}
	if _, err := os.Stat(attPath); !os.IsNotExist(err) {
		t.Fatalf("expected staged attachment file removed from disk, stat err=%v", err)
	}
}

func TestDolgoraeTogglePreservesAcceptedOperationsAndFencesFollowups(t *testing.T) {
	wsDir := t.TempDir()
	snapshot := dolgoraev2.SessionSnapshot{
		SessionID: "session", RootSessionID: "session", Driver: "codex-app", Workspace: wsDir,
		Status: "active", Access: "workspace_write", SessionGeneration: 1, Revision: 1,
	}
	var manager *dolgoraev2.Manager
	var submits, reads atomic.Int32
	toggle := func() {
		manager.SetMode(false, false)
		manager.SetMode(true, false)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v2/sessions", func(w http.ResponseWriter, r *http.Request) {
		toggle()
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(snapshot)
	})
	mux.HandleFunc("POST /v2/sessions/session/turns", func(w http.ResponseWriter, r *http.Request) {
		submits.Add(1)
		toggle()
		_ = json.NewEncoder(w).Encode(dolgoraev2.TurnAccepted{TurnID: "accepted-turn"})
	})
	mux.HandleFunc("GET /v2/sessions/session", func(w http.ResponseWriter, r *http.Request) {
		reads.Add(1)
		_ = json.NewEncoder(w).Encode(snapshot)
	})
	manager = dolgoraev2.NewManager(dolgoraev2.ManagerConfig{SocketPath: startMockDolgorae(t, mux)})
	defer manager.Stop(context.Background())
	meta := newMemMetaStore(wsDir)
	e := New(meta, manager.Client(), nil, "")
	if err := e.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer e.Stop(context.Background())
	ctx, err := e.SessionContext(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	created, err := e.CreateSession(ctx, "owner", CreateParams{
		WorkspaceID: "ws-1", Driver: "codex-app", Access: "workspace_write", InitialPrompt: "first turn",
	})
	if err != nil || created.Summary.ID != "session" || created.InitialTurnID != "" || submits.Load() != 0 {
		t.Fatalf("accepted creation = %+v, %v, turn submissions = %d", created, err, submits.Load())
	}
	e.mu.Lock()
	watchers := len(e.watchers)
	e.mu.Unlock()
	if e.Hub.CurrentSeq() != 0 || watchers != 0 {
		t.Fatal("closed generation registered a watcher or published an event")
	}
	if _, err := e.GetDraft(ctx, "owner", "session"); !errors.Is(err, ErrProviderBlocked) {
		t.Fatalf("old generation had access to a local draft: %v", err)
	}
	meta.drafts["session"] = Draft{Revision: 4, Content: "later turn"}
	submitted, err := e.Submit(t.Context(), "owner", "session", 4, "")
	if err != nil || submitted.TurnID != "accepted-turn" || submitted.Draft.Revision != 5 || submitted.Draft.Content != "" || submitted.Summary != nil {
		t.Fatalf("accepted submit after toggle = %+v, %v", submitted, err)
	}
	if reads.Load() != 1 || submits.Load() != 1 || e.Hub.CurrentSeq() != 0 {
		t.Fatalf("stale follow-up: reads=%d submits=%d events=%d", reads.Load(), submits.Load(), e.Hub.CurrentSeq())
	}
}
