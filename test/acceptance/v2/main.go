// Isolated Dolgorae v2 mock UDS + real Gul HTTPS host harness for local browser E2E campaigns.
// Never linked into the production binary; requires explicit GUL_RUN_V2_ACCEPTANCE=1 opt-in.
package main

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect"
	gulv2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
	gulv2connect "github.com/rootkernel/gul/api/generated/go/gul/v2/gulv2connect"
	settingsconfig "github.com/rootkernel/gul/internal/config"
	"github.com/rootkernel/gul/internal/delivery/api"
	"github.com/rootkernel/gul/internal/dolgoraev2"
	"github.com/rootkernel/gul/internal/host"
)

type command struct {
	Action     string
	Run        string
	Kind       string
	Text       string
	Secret     bool
	PrivateKey []byte
	Auth       []byte
	PushStatus int
}

type mockSession struct {
	snap         dolgoraev2.SessionSnapshot
	timeline     []dolgoraev2.TimelineItem
	interactions []dolgoraev2.InteractionRecord
	mailbox      []dolgoraev2.MailboxMessage
	sseClients   map[chan dolgoraev2.SSEEvent]struct{}
}

type mockDolgorae struct {
	mu       sync.Mutex
	wsRoot   string
	seq      uint64
	sessSeq  int
	intrSeq  int
	sessions map[string]*mockSession
	order    []string
	starts   int
	submits  int
	resolves int
	closes   int
}

func newMockDolgorae(wsRoot string) *mockDolgorae {
	return &mockDolgorae{
		wsRoot:   wsRoot,
		sessions: map[string]*mockSession{},
	}
}

func (m *mockDolgorae) nextCursorLocked() string {
	m.seq++
	return strconv.FormatUint(m.seq, 10)
}

func (ms *mockSession) broadcastLocked(ev dolgoraev2.SSEEvent) {
	for ch := range ms.sseClients {
		select {
		case ch <- ev:
		default:
		}
	}
}

func strPtr(s string) *string {
	if s == "" {
		return nil
	}
	v := s
	return &v
}

func (m *mockDolgorae) readRoles(wsPath string) []dolgoraev2.RoleDetail {
	dir := filepath.Join(wsPath, ".dolgorae", "roles")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []dolgoraev2.RoleDetail
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		name := strings.TrimSuffix(e.Name(), ".md")
		out = append(out, parseSimpleRole(name, string(raw)))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func parseSimpleRole(fallbackName, raw string) dolgoraev2.RoleDetail {
	d := dolgoraev2.RoleDetail{
		RoleSummary: dolgoraev2.RoleSummary{
			Name:           fallbackName,
			Source:         "workspace",
			Access:         "read_only",
			ApprovalPolicy: "interactive",
		},
		Instructions: strings.TrimSpace(raw),
	}
	if !strings.HasPrefix(raw, "---\n") {
		return d
	}
	rest := raw[4:]
	end := strings.Index(rest, "\n---")
	if end < 0 {
		return d
	}
	fm := rest[:end]
	d.Instructions = strings.TrimSpace(rest[end+4:])
	for _, line := range strings.Split(fm, "\n") {
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.Trim(strings.TrimSpace(v), `"'`)
		switch k {
		case "name":
			if v != "" {
				d.Name = v
			}
		case "driver":
			d.Driver = strPtr(v)
		case "model":
			d.Model = strPtr(v)
		case "effort":
			d.Effort = strPtr(v)
		case "access":
			if v != "" {
				d.Access = v
			}
		case "approval_policy":
			if v != "" {
				d.ApprovalPolicy = v
			}
		}
	}
	return d
}

func (m *mockDolgorae) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v2/health", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(dolgoraev2.Health{Status: "ok", Version: "0.2.0", APIVersion: "v2", PID: os.Getpid()})
	})
	mux.HandleFunc("GET /v2/capabilities", func(w http.ResponseWriter, r *http.Request) {
		vCodex := "0.172.0"
		vClaude := "2.1.332"
		vAgy := "1.5.18"
		_ = json.NewEncoder(w).Encode(dolgoraev2.Capabilities{
			APIVersion: "v2",
			Bounds: dolgoraev2.SizeBounds{
				MaxInlineBytes:   dolgoraev2.MaxInlineBytes,
				MaxArtifactBytes: dolgoraev2.MaxArtifactBytes,
				MaxPageBytes:     dolgoraev2.MaxPageBytes,
				MaxReceiveBytes:  dolgoraev2.MaxReceiveBytes,
			},
			Drivers: []dolgoraev2.DriverCapabilities{
				{
					DriverID: "codex-app", CLIVersion: &vCodex, Available: true, SupportsEffort: true, SupportsInteractiveApproval: true, SupportsResume: true,
					Models: []dolgoraev2.DriverModel{{ID: "gpt-5.4", DisplayName: "GPT-5.4", Efforts: []string{"low", "medium", "high"}}},
				},
				{
					DriverID: "claude-wire", CLIVersion: &vClaude, Available: true, SupportsEffort: true, SupportsInteractiveApproval: true, SupportsResume: true,
					Models: []dolgoraev2.DriverModel{{ID: "claude-sonnet-4-6", DisplayName: "Claude Sonnet 4.6", Efforts: []string{"low", "medium", "high"}}},
				},
				{
					DriverID: "agy-acp", CLIVersion: &vAgy, Available: true, SupportsEffort: false, SupportsInteractiveApproval: true, SupportsResume: true,
					Models: []dolgoraev2.DriverModel{{ID: "gemini-2.5-pro", DisplayName: "Gemini 2.5 Pro"}},
				},
			},
		})
	})
	mux.HandleFunc("GET /v2/roles", func(w http.ResponseWriter, r *http.Request) {
		ws := r.URL.Query().Get("workspace")
		if ws == "" {
			ws = m.wsRoot
		}
		details := m.readRoles(ws)
		summaries := make([]dolgoraev2.RoleSummary, 0, len(details))
		for _, d := range details {
			summaries = append(summaries, d.RoleSummary)
		}
		_ = json.NewEncoder(w).Encode(dolgoraev2.ListRolesResponse{Roles: summaries})
	})
	mux.HandleFunc("GET /v2/roles/{name}", func(w http.ResponseWriter, r *http.Request) {
		ws := r.URL.Query().Get("workspace")
		if ws == "" {
			ws = m.wsRoot
		}
		name := r.PathValue("name")
		for _, d := range m.readRoles(ws) {
			if d.Name == name {
				_ = json.NewEncoder(w).Encode(d)
				return
			}
		}
		http.Error(w, `{"error":{"code":"NOT_FOUND","message":"role not found"}}`, http.StatusNotFound)
	})
	mux.HandleFunc("POST /v2/sessions", func(w http.ResponseWriter, r *http.Request) {
		var req dolgoraev2.CreateSessionRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "bad json", http.StatusBadRequest)
			return
		}
		m.mu.Lock()
		defer m.mu.Unlock()
		m.sessSeq++
		m.starts++
		sid := fmt.Sprintf("sess-v2-%d", m.sessSeq)
		cur := m.nextCursorLocked()
		driver := req.Driver
		if driver == "" {
			driver = "codex-app"
		}
		access := req.Access
		if access == "" {
			access = "workspace_write"
		}
		policy := req.ApprovalPolicy
		if policy == "" {
			policy = "interactive"
		}
		snap := dolgoraev2.SessionSnapshot{
			SessionID:           sid,
			RootSessionID:       sid,
			Driver:              driver,
			Role:                strPtr(req.Role),
			Workspace:           req.Workspace,
			Status:              "active",
			Access:              access,
			ApprovalPolicy:      policy,
			Model:               strPtr(req.Model),
			Effort:              strPtr(req.Effort),
			SessionGeneration:   1,
			Revision:            1,
			HeadCursor:          cur,
			InteractionRevision: 1,
		}
		ms := &mockSession{
			snap:       snap,
			sseClients: map[chan dolgoraev2.SSEEvent]struct{}{},
		}
		m.sessions[sid] = ms
		m.order = append(m.order, sid)
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(ms.snap)
	})
	mux.HandleFunc("GET /v2/sessions", func(w http.ResponseWriter, r *http.Request) {
		m.mu.Lock()
		defer m.mu.Unlock()
		out := make([]dolgoraev2.SessionSnapshot, 0, len(m.order))
		for _, id := range m.order {
			if ms, ok := m.sessions[id]; ok {
				out = append(out, ms.snap)
			}
		}
		_ = json.NewEncoder(w).Encode(dolgoraev2.ListSessionsResponse{Sessions: out})
	})
	mux.HandleFunc("GET /v2/sessions/{id}", func(w http.ResponseWriter, r *http.Request) {
		m.mu.Lock()
		defer m.mu.Unlock()
		ms, ok := m.sessions[r.PathValue("id")]
		if !ok {
			http.Error(w, `{"error":{"code":"NOT_FOUND","message":"session not found"}}`, http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(ms.snap)
	})
	mux.HandleFunc("POST /v2/sessions/{id}/turns", func(w http.ResponseWriter, r *http.Request) {
		var req dolgoraev2.SubmitTurnRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "bad json", http.StatusBadRequest)
			return
		}
		m.mu.Lock()
		defer m.mu.Unlock()
		ms, ok := m.sessions[r.PathValue("id")]
		if !ok {
			http.Error(w, `{"error":{"code":"NOT_FOUND","message":"session not found"}}`, http.StatusNotFound)
			return
		}
		m.submits++
		cur := m.nextCursorLocked()
		turnID := "turn-" + cur
		now := time.Now().UTC()
		ms.snap.Status = "active"
		ms.snap.ActiveTurnID = &turnID
		ms.snap.Revision++
		ms.snap.HeadCursor = cur
		text := req.Text
		ms.timeline = append(ms.timeline, dolgoraev2.TimelineItem{
			Cursor: cur, TurnID: &turnID, Kind: "user_message", CreatedAt: now, InlineText: &text,
		})
		ms.broadcastLocked(dolgoraev2.SSEEvent{
			ID: cur, Event: "turn_started", Data: json.RawMessage(fmt.Sprintf(`{"turn_id":%q}`, turnID)),
		})
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(dolgoraev2.TurnAccepted{
			SessionID: ms.snap.SessionID, TurnID: turnID, Revision: ms.snap.Revision, HeadCursor: cur,
		})
	})
	mux.HandleFunc("GET /v2/sessions/{id}/timeline", func(w http.ResponseWriter, r *http.Request) {
		m.mu.Lock()
		defer m.mu.Unlock()
		ms, ok := m.sessions[r.PathValue("id")]
		if !ok {
			http.Error(w, `{"error":{"code":"NOT_FOUND","message":"session not found"}}`, http.StatusNotFound)
			return
		}
		items := append([]dolgoraev2.TimelineItem(nil), ms.timeline...)
		_ = json.NewEncoder(w).Encode(dolgoraev2.TimelinePage{
			SessionID: ms.snap.SessionID, Revision: ms.snap.Revision, HeadCursor: ms.snap.HeadCursor, HighestCursor: ms.snap.HeadCursor, Items: items,
		})
	})
	mux.HandleFunc("GET /v2/sessions/{id}/interactions", func(w http.ResponseWriter, r *http.Request) {
		m.mu.Lock()
		defer m.mu.Unlock()
		ms, ok := m.sessions[r.PathValue("id")]
		if !ok {
			http.Error(w, `{"error":{"code":"NOT_FOUND","message":"session not found"}}`, http.StatusNotFound)
			return
		}
		list := append([]dolgoraev2.InteractionRecord(nil), ms.interactions...)
		_ = json.NewEncoder(w).Encode(dolgoraev2.InteractionList{
			SessionRevision: ms.snap.Revision, InteractionRevision: ms.snap.InteractionRevision, HeadCursor: ms.snap.HeadCursor, Interactions: list,
		})
	})
	mux.HandleFunc("POST /v2/sessions/{id}/interactions/{iid}/answer", func(w http.ResponseWriter, r *http.Request) {
		var req dolgoraev2.AnswerInteractionRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "bad json", http.StatusBadRequest)
			return
		}
		m.mu.Lock()
		defer m.mu.Unlock()
		ms, ok := m.sessions[r.PathValue("id")]
		if !ok {
			http.Error(w, `{"error":{"code":"NOT_FOUND","message":"session not found"}}`, http.StatusNotFound)
			return
		}
		iid := r.PathValue("iid")
		for i := range ms.interactions {
			if ms.interactions[i].InteractionID == iid {
				ms.interactions[i].Status = "approved"
				if req.DecisionID == "d-decline" {
					ms.interactions[i].Status = "denied"
				}
				ms.snap.InteractionRevision++
				ms.interactions[i].InteractionRevision = ms.snap.InteractionRevision
				m.resolves++
				ms.snap.PendingInteractionCount = 0
				for _, it := range ms.interactions {
					if it.Status == "pending" {
						ms.snap.PendingInteractionCount++
					}
				}
				if ms.snap.PendingInteractionCount == 0 && ms.snap.Status == "waiting_interaction" {
					ms.snap.Status = "active"
				}
				cur := m.nextCursorLocked()
				ms.snap.HeadCursor = cur
				ms.snap.Revision++
				ms.interactions[i].SessionRevision = ms.snap.Revision
				ms.broadcastLocked(dolgoraev2.SSEEvent{
					ID: cur, Event: "interaction_resolved", Data: json.RawMessage(fmt.Sprintf(`{"interaction_id":%q}`, iid)),
				})
				_ = json.NewEncoder(w).Encode(dolgoraev2.AnswerInteractionResponse{
					InteractionID: iid, Status: ms.interactions[i].Status, SessionRevision: ms.snap.Revision, InteractionRevision: ms.snap.InteractionRevision, HeadCursor: cur,
				})
				return
			}
		}
		http.Error(w, `{"error":{"code":"NOT_FOUND","message":"interaction not found"}}`, http.StatusNotFound)
	})
	mux.HandleFunc("GET /v2/sessions/{id}/mailbox", func(w http.ResponseWriter, r *http.Request) {
		m.mu.Lock()
		defer m.mu.Unlock()
		ms, ok := m.sessions[r.PathValue("id")]
		if !ok {
			http.Error(w, `{"error":{"code":"NOT_FOUND","message":"session not found"}}`, http.StatusNotFound)
			return
		}
		msgs := append([]dolgoraev2.MailboxMessage(nil), ms.mailbox...)
		_ = json.NewEncoder(w).Encode(dolgoraev2.MailboxPage{HighestCursor: ms.snap.HeadCursor, Messages: msgs})
	})
	mux.HandleFunc("POST /v2/sessions/{id}/close", func(w http.ResponseWriter, r *http.Request) {
		m.mu.Lock()
		defer m.mu.Unlock()
		ms, ok := m.sessions[r.PathValue("id")]
		if !ok {
			http.Error(w, `{"error":{"code":"NOT_FOUND","message":"session not found"}}`, http.StatusNotFound)
			return
		}
		m.closes++
		cur := m.nextCursorLocked()
		ms.snap.Status = "closed"
		ms.snap.ActiveTurnID = nil
		ms.snap.PendingInteractionCount = 0
		ms.snap.Revision++
		ms.snap.HeadCursor = cur
		ms.broadcastLocked(dolgoraev2.SSEEvent{
			ID: cur, Event: "session_closed", Data: json.RawMessage(`{}`),
		})
		_ = json.NewEncoder(w).Encode(ms.snap)
	})
	mux.HandleFunc("POST /v2/sessions/{id}/interrupt", func(w http.ResponseWriter, r *http.Request) {
		m.mu.Lock()
		defer m.mu.Unlock()
		ms, ok := m.sessions[r.PathValue("id")]
		if !ok {
			http.Error(w, `{"error":{"code":"NOT_FOUND","message":"session not found"}}`, http.StatusNotFound)
			return
		}
		turnID := ""
		if ms.snap.ActiveTurnID != nil {
			turnID = *ms.snap.ActiveTurnID
		}
		ms.snap.Status = "idle"
		ms.snap.ActiveTurnID = nil
		ms.snap.Revision++
		cur := m.nextCursorLocked()
		ms.snap.HeadCursor = cur
		ms.broadcastLocked(dolgoraev2.SSEEvent{ID: cur, Event: "turn_cancelled", Data: json.RawMessage(`{}`)})
		_ = json.NewEncoder(w).Encode(dolgoraev2.InterruptResponse{SessionID: ms.snap.SessionID, TurnID: turnID, Status: "interrupted"})
	})
	mux.HandleFunc("POST /v2/sessions/{id}/resume", func(w http.ResponseWriter, r *http.Request) {
		m.mu.Lock()
		defer m.mu.Unlock()
		ms, ok := m.sessions[r.PathValue("id")]
		if !ok {
			http.Error(w, `{"error":{"code":"NOT_FOUND","message":"session not found"}}`, http.StatusNotFound)
			return
		}
		ms.snap.Status = "active"
		ms.snap.SessionGeneration++
		ms.snap.Revision++
		cur := m.nextCursorLocked()
		ms.snap.HeadCursor = cur
		ms.broadcastLocked(dolgoraev2.SSEEvent{ID: cur, Event: "session_resumed", Data: json.RawMessage(`{}`)})
		_ = json.NewEncoder(w).Encode(ms.snap)
	})
	mux.HandleFunc("GET /v2/sessions/{id}/events", func(w http.ResponseWriter, r *http.Request) {
		flusher, ok := w.(http.Flusher)
		if !ok {
			http.Error(w, "streaming unsupported", http.StatusInternalServerError)
			return
		}
		m.mu.Lock()
		ms, exists := m.sessions[r.PathValue("id")]
		if !exists {
			m.mu.Unlock()
			http.Error(w, `{"error":{"code":"NOT_FOUND","message":"session not found"}}`, http.StatusNotFound)
			return
		}
		ch := make(chan dolgoraev2.SSEEvent, 64)
		ms.sseClients[ch] = struct{}{}
		m.mu.Unlock()
		defer func() {
			m.mu.Lock()
			delete(ms.sseClients, ch)
			m.mu.Unlock()
		}()
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.WriteHeader(http.StatusOK)
		_, _ = fmt.Fprintf(w, "event: heartbeat\ndata: {}\n\n")
		flusher.Flush()
		for {
			select {
			case <-r.Context().Done():
				return
			case ev := <-ch:
				_, _ = fmt.Fprintf(w, "id: %s\nevent: %s\ndata: %s\n\n", ev.ID, ev.Event, ev.Data)
				flusher.Flush()
			}
		}
	})
	return mux
}

func (m *mockDolgorae) injectCard(sessionID, kind string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	ms, ok := m.sessions[sessionID]
	if !ok {
		return fmt.Errorf("unknown session %s", sessionID)
	}
	m.intrSeq++
	iid := fmt.Sprintf("intr-v2-%d", m.intrSeq)
	cur := m.nextCursorLocked()
	turnID := "turn-1"
	if ms.snap.ActiveTurnID != nil {
		turnID = *ms.snap.ActiveTurnID
	}
	ms.snap.InteractionRevision++
	ms.snap.Revision++
	ms.snap.PendingInteractionCount++
	ms.snap.Status = "waiting_interaction"
	ms.snap.HeadCursor = cur
	cwd := "."
	reason := "Gul v2 Cockpit 승인 확인"
	maxBytes := uint64(65536)
	rec := dolgoraev2.InteractionRecord{
		InteractionID:       iid,
		TurnID:              turnID,
		SessionGeneration:   ms.snap.SessionGeneration,
		InteractionRevision: ms.snap.InteractionRevision,
		SessionRevision:     ms.snap.Revision,
		Kind: dolgoraev2.InteractionKind{
			Kind:    "command_approval",
			Command: []string{"echo", "v2-cockpit-ok"},
			Cwd:     &cwd,
			Reason:  &reason,
		},
		OriginalKind: "command_approval",
		Title:        "명령 실행 확인",
		Decisions: []dolgoraev2.DecisionOption{
			{DecisionID: "d-allow", Kind: "allow_once", Label: "Allow once"},
			{DecisionID: "d-decline", Kind: "deny", Label: "Decline"},
		},
		MaxResponseBytes: &maxBytes,
		Status:           "pending",
	}
	ms.interactions = append(ms.interactions, rec)
	evData, _ := json.Marshal(map[string]string{"interaction_id": iid})
	ms.broadcastLocked(dolgoraev2.SSEEvent{ID: cur, Event: "interaction_requested", Data: evData})
	return nil
}

func (m *mockDolgorae) completeTurn(sessionID, text string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	ms, ok := m.sessions[sessionID]
	if !ok {
		return fmt.Errorf("unknown session %s", sessionID)
	}
	cur := m.nextCursorLocked()
	now := time.Now().UTC()
	turnID := ms.snap.ActiveTurnID
	reply := text
	ms.timeline = append(ms.timeline, dolgoraev2.TimelineItem{
		Cursor: cur, TurnID: turnID, Kind: "assistant_message", CreatedAt: now, InlineText: &reply,
	})
	ms.snap.Status = "active"
	ms.snap.ActiveTurnID = nil
	ms.snap.Revision++
	ms.snap.HeadCursor = cur
	ms.broadcastLocked(dolgoraev2.SSEEvent{ID: cur, Event: "turn_completed", Data: json.RawMessage(fmt.Sprintf(`{"cursor":%q}`, cur))})
	return nil
}

func (m *mockDolgorae) spawnChild(parentID string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	parent, ok := m.sessions[parentID]
	if !ok {
		return "", fmt.Errorf("unknown parent %s", parentID)
	}
	m.sessSeq++
	childID := fmt.Sprintf("sess-v2-child-%d", m.sessSeq)
	cur := m.nextCursorLocked()
	now := time.Now().UTC()
	role := "live-reviewer"
	pCopy := parentID
	child := &mockSession{
		snap: dolgoraev2.SessionSnapshot{
			SessionID:           childID,
			RootSessionID:       parent.snap.RootSessionID,
			ParentSessionID:     &pCopy,
			Depth:               parent.snap.Depth + 1,
			Driver:              "claude-wire",
			Role:                &role,
			Workspace:           parent.snap.Workspace,
			Status:              "active",
			Access:              "read_only",
			ApprovalPolicy:      "interactive",
			SessionGeneration:   1,
			Revision:            1,
			HeadCursor:          cur,
			InteractionRevision: 1,
		},
		sseClients: map[chan dolgoraev2.SSEEvent]struct{}{},
	}
	m.sessions[childID] = child
	m.order = append(m.order, childID)
	msgBody := "Specialist review completed cleanly."
	parent.mailbox = append(parent.mailbox, dolgoraev2.MailboxMessage{
		MessageID: "msg-1", Cursor: cur, SessionID: parentID, FromSessionID: &childID, InlineBody: &msgBody, CreatedAt: now,
	})
	parent.snap.Revision++
	parent.snap.HeadCursor = cur
	parent.broadcastLocked(dolgoraev2.SSEEvent{ID: cur, Event: "timeline_item", Data: json.RawMessage(`{}`)})
	return childID, nil
}

func main() {
	if os.Getenv("GUL_RUN_V2_ACCEPTANCE") != "1" {
		panic("v2 acceptance requires explicit GUL_RUN_V2_ACCEPTANCE=1 opt-in")
	}
	if len(os.Args) != 5 && len(os.Args) != 6 {
		panic("usage: v2-acceptance DATA WORKSPACE PROVIDER_HOME PORT [TAILNET_HOST]")
	}
	dataDir, wsDir, providerHome := os.Args[1], os.Args[2], os.Args[3]
	port, err := strconv.Atoi(os.Args[4])
	if err != nil {
		panic(err)
	}
	for _, d := range []string{dataDir, wsDir, providerHome} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			panic(err)
		}
	}
	rolesDir := filepath.Join(wsDir, ".dolgorae", "roles")
	if err := os.MkdirAll(rolesDir, 0o700); err != nil {
		panic(err)
	}
	roleFile := filepath.Join(rolesDir, "live-reviewer.md")
	if _, err := os.Stat(roleFile); os.IsNotExist(err) {
		_ = os.WriteFile(roleFile, []byte("---\nname: \"live-reviewer\"\ndriver: \"codex-app\"\naccess: \"read_only\"\napproval_policy: \"interactive\"\n---\n\n# Live Reviewer\nInspect changes carefully.\n"), 0o600)
	}

	sockDir, err := os.MkdirTemp("/tmp", "gulacc-")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(sockDir)
	sockPath := filepath.Join(sockDir, "dolgorae.sock")
	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		panic(err)
	}
	mock := newMockDolgorae(wsDir)
	udsSrv := &http.Server{Handler: mock.handler()}
	go func() { _ = udsSrv.Serve(ln) }()
	defer func() { _ = udsSrv.Close(); _ = ln.Close() }()

	pushCapture := NewPushCapture()
	savedCfg := settingsconfig.Record{
		Schema:         settingsconfig.Schema,
		Revision:       1,
		Port:           port,
		DolgoraeSocket: sockPath,
		WorkspaceRoots: []string{wsDir},
		SetupComplete:  true,
	}
	gulHost := host.New(host.Config{
		SettingsInitial:   &savedCfg,
		SettingsEffective: savedCfg,
		DataDirectory:     dataDir,
		Port:              port,
		DolgoraeSocket:    sockPath,
		ProviderHome:      providerHome,
		WorkspaceRoots:    []string{wsDir},
		PushTransport:     pushCapture,
	})
	ctx := context.Background()
	if err := gulHost.Start(ctx); err != nil {
		panic(err)
	}
	defer func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = gulHost.Stop(stopCtx)
	}()

	out := json.NewEncoder(os.Stdout)
	_ = out.Encode(map[string]any{"ok": true, "origin": gulHost.Origin()})

	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		var cmd command
		if err := json.Unmarshal(scanner.Bytes(), &cmd); err != nil {
			_ = out.Encode(map[string]any{"ok": false, "error": err.Error()})
			continue
		}
		switch cmd.Action {
		case "stop":
			_ = out.Encode(map[string]any{"ok": true})
			return
		case "initialize":
			if err := initializeHost(ctx, gulHost, dataDir); err != nil {
				_ = out.Encode(map[string]any{"ok": false, "error": err.Error()})
			} else {
				_ = out.Encode(map[string]any{"ok": true})
			}
		case "push-receiver":
			if err := pushCapture.Receiver(cmd.PrivateKey, cmd.Auth); err != nil {
				_ = out.Encode(map[string]any{"ok": false, "error": err.Error()})
			} else {
				_ = out.Encode(map[string]any{"ok": true})
			}
		case "push-status":
			if err := pushCapture.SetStatus(cmd.PushStatus); err != nil {
				_ = out.Encode(map[string]any{"ok": false, "error": err.Error()})
			} else {
				_ = out.Encode(map[string]any{"ok": true})
			}
		case "push-outcomes":
			outcomes, err := readPushOutcomes(ctx, dataDir)
			if err != nil {
				_ = out.Encode(map[string]any{"ok": false, "error": err.Error()})
			} else {
				_ = out.Encode(map[string]any{"ok": true, "outcomes": outcomes})
			}
		case "card":
			if err := mock.injectCard(cmd.Run, cmd.Kind); err != nil {
				_ = out.Encode(map[string]any{"ok": false, "error": err.Error()})
			} else {
				_ = out.Encode(map[string]any{"ok": true})
			}
		case "complete":
			if err := mock.completeTurn(cmd.Run, cmd.Text); err != nil {
				_ = out.Encode(map[string]any{"ok": false, "error": err.Error()})
			} else {
				_ = out.Encode(map[string]any{"ok": true})
			}
		case "spawn-child":
			cid, err := mock.spawnChild(cmd.Run)
			if err != nil {
				_ = out.Encode(map[string]any{"ok": false, "error": err.Error()})
			} else {
				_ = out.Encode(map[string]any{"ok": true, "child_id": cid})
			}
		case "stats":
			mock.mu.Lock()
			runs := append([]string(nil), mock.order...)
			stats := map[string]any{
				"starts":   mock.starts,
				"submits":  mock.submits,
				"resolves": mock.resolves,
				"closes":   mock.closes,
			}
			mock.mu.Unlock()
			_ = out.Encode(map[string]any{"ok": true, "runs": runs, "stats": stats, "push": pushCapture.State()})
		default:
			_ = out.Encode(map[string]any{"ok": false, "error": "unknown action: " + cmd.Action})
		}
	}
}

func initializeHost(ctx context.Context, h *host.Host, dataDir string) error {
	att, err := host.Attach(ctx, dataDir)
	if err != nil {
		return err
	}
	leaf, err := x509.ParseCertificate(h.CertificateDER())
	if err != nil {
		return err
	}
	roots := x509.NewCertPool()
	roots.AddCert(leaf)
	jar, _ := cookiejar.New(nil)
	tr := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}}
	defer tr.CloseIdleConnections()
	hc := &http.Client{Transport: tr, Jar: jar, Timeout: 15 * time.Second}
	setHdr := func(hdr http.Header, csrf string) {
		hdr.Set("Origin", h.Origin())
		hdr.Set(api.BrowserHeader, "1")
		hdr.Set(api.DesktopHeader, att.DesktopCredential)
		if csrf != "" {
			hdr.Set(api.CSRFHeader, csrf)
		}
	}
	password := []byte("isolated v2 acceptance password 2026")
	authRPC := gulv2connect.NewAuthServiceClient(hc, h.Origin())
	setupReq := connect.NewRequest(&gulv2.FirstRunSetupRequest{Password: password})
	setHdr(setupReq.Header(), "")
	setupReq.Header().Set(api.SetupHeader, att.SetupCredential)
	if _, err := authRPC.FirstRunSetup(ctx, setupReq); err != nil {
		return err
	}
	loginReq := connect.NewRequest(&gulv2.LoginRequest{Password: password})
	setHdr(loginReq.Header(), "")
	loginResp, err := authRPC.Login(ctx, loginReq)
	if err != nil {
		return err
	}
	csrf := loginResp.Msg.Session.CsrfToken
	wsRPC := gulv2connect.NewWorkspaceServiceClient(hc, h.Origin())
	rootsReq := connect.NewRequest(&gulv2.WorkspaceServiceListRootsRequest{})
	setHdr(rootsReq.Header(), csrf)
	rootsResp, err := wsRPC.ListRoots(ctx, rootsReq)
	if err != nil || len(rootsResp.Msg.Roots) == 0 {
		return fmt.Errorf("list roots: %v", err)
	}
	regReq := connect.NewRequest(&gulv2.WorkspaceServiceRegisterRequest{
		RootId:       rootsResp.Msg.Roots[0].RootId,
		RelativePath: ".",
	})
	setHdr(regReq.Header(), csrf)
	if _, err := wsRPC.Register(ctx, regReq); err != nil {
		return err
	}
	return nil
}
