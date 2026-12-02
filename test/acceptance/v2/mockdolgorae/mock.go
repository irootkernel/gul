// Package mockdolgorae implements the isolated Dolgorae v2 acceptance fixture.
package mockdolgorae

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/anchors"
	"github.com/rootkernel/gul/internal/dolgoraev2"
)

type mockSession struct {
	snap         dolgoraev2.SessionSnapshot
	timeline     []dolgoraev2.TimelineItem
	interactions []dolgoraev2.InteractionRecord
	mailbox      []dolgoraev2.MailboxMessage
	sseClients   map[chan dolgoraev2.SSEEvent]struct{}
}

type Mock struct {
	mu       sync.Mutex
	wsRoot   string
	k1       bool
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

func New(wsRoot string) *Mock {
	return &Mock{
		wsRoot:   wsRoot,
		sessions: map[string]*mockSession{},
	}
}

func NewK1(wsRoot string) *Mock {
	m := New(wsRoot)
	m.k1 = true
	return m
}

func (m *Mock) snapshot(s dolgoraev2.SessionSnapshot) any {
	if !m.k1 {
		return s
	}
	return struct {
		dolgoraev2.SessionSnapshot
		ContextRefs []string `json:"context_refs"`
	}{s, append([]string{}, s.ContextRefs...)}
}

func (m *Mock) nextCursorLocked() string {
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

func (m *Mock) readRoles(wsPath string) []dolgoraev2.RoleDetail {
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

func (m *Mock) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v2/health", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(dolgoraev2.Health{Status: "ok", Version: "0.2.0", APIVersion: "v2", PID: os.Getpid()})
	})
	mux.HandleFunc("GET /v2/capabilities", func(w http.ResponseWriter, r *http.Request) {
		vCodex := "0.172.0"
		vClaude := "2.1.332"
		vAgy := "1.5.18"
		caps := dolgoraev2.Capabilities{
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
		}
		if m.k1 {
			caps.ContextRefs = &dolgoraev2.ContextRefsCapabilities{
				Supported: true, MaxRefs: 16, MaxRefBytes: 256, MaxEnvBytes: 4096,
				MaxExportedExternalRefs: 14, EnvVar: "AQUARIUM_CONTEXT", Header: "Aquarium-Context",
			}
		}
		_ = json.NewEncoder(w).Encode(caps)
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
		var refs []string
		if m.k1 {
			if len(r.Header.Values("Aquarium-Context")) != 0 {
				http.Error(w, "fixture expects only the JSON context carrier", http.StatusBadRequest)
				return
			}
			parsed, err := anchors.ParseExplicit(req.ContextRefs)
			if err != nil {
				http.Error(w, "invalid context refs", http.StatusBadRequest)
				return
			}
			refs, _ = anchors.EncodeExplicit(parsed)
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
			ContextRefs:         refs,
		}
		if m.k1 && req.ParentSessionID != "" {
			parent, ok := m.sessions[req.ParentSessionID]
			if !ok {
				http.Error(w, "unknown parent", http.StatusNotFound)
				return
			}
			snap.ParentSessionID = &req.ParentSessionID
			snap.RootSessionID = parent.snap.RootSessionID
			snap.Depth = parent.snap.Depth + 1
			for _, ref := range parent.snap.ContextRefs {
				if len(snap.ContextRefs) == anchors.MaxRefs {
					break
				}
				if !strings.HasPrefix(ref, "aq:dolgorae:") && !slices.Contains(snap.ContextRefs, ref) {
					snap.ContextRefs = append(snap.ContextRefs, ref)
				}
			}
		}
		ms := &mockSession{
			snap:       snap,
			sseClients: map[chan dolgoraev2.SSEEvent]struct{}{},
		}
		m.sessions[sid] = ms
		m.order = append(m.order, sid)
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(m.snapshot(ms.snap))
	})
	mux.HandleFunc("GET /v2/sessions", func(w http.ResponseWriter, r *http.Request) {
		m.mu.Lock()
		defer m.mu.Unlock()
		q := r.URL.Query()
		workspace, ref := q.Get("workspace"), q.Get("context_ref")
		if m.k1 && (q.Has("workspace") && workspace == "" || q.Has("context_ref") && ref == "") {
			http.Error(w, "empty filter", http.StatusBadRequest)
			return
		}
		if m.k1 && ref != "" {
			if _, err := anchors.ParseRef(ref); err != nil {
				http.Error(w, "invalid context ref", http.StatusBadRequest)
				return
			}
		}
		out := make([]any, 0, len(m.order))
		for _, id := range m.order {
			if ms, ok := m.sessions[id]; ok {
				s := ms.snap
				if m.k1 && (workspace != "" && s.Workspace != workspace || ref != "" && !slices.Contains(s.ContextRefs, ref) ||
					q.Get("root_session_id") != "" && s.RootSessionID != q.Get("root_session_id") ||
					q.Get("parent_session_id") != "" && (s.ParentSessionID == nil || *s.ParentSessionID != q.Get("parent_session_id")) ||
					q.Get("status") != "" && s.Status != q.Get("status")) {
					continue
				}
				out = append(out, m.snapshot(s))
			}
		}
		_ = json.NewEncoder(w).Encode(struct {
			Sessions []any `json:"sessions"`
		}{out})
	})
	mux.HandleFunc("GET /v2/sessions/{id}", func(w http.ResponseWriter, r *http.Request) {
		m.mu.Lock()
		defer m.mu.Unlock()
		ms, ok := m.sessions[r.PathValue("id")]
		if !ok {
			http.Error(w, `{"error":{"code":"NOT_FOUND","message":"session not found"}}`, http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(m.snapshot(ms.snap))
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
	mux.HandleFunc("DELETE /v2/sessions/{id}", func(w http.ResponseWriter, r *http.Request) {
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
		_ = json.NewEncoder(w).Encode(m.snapshot(ms.snap))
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
		_ = json.NewEncoder(w).Encode(m.snapshot(ms.snap))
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

func (m *Mock) InjectCard(sessionID, kind string) error {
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
		Protected:        kind == "protected",
	}
	ms.interactions = append(ms.interactions, rec)
	evData, _ := json.Marshal(map[string]string{"interaction_id": iid})
	ms.broadcastLocked(dolgoraev2.SSEEvent{ID: cur, Event: "interaction_requested", Data: evData})
	return nil
}

func (m *Mock) CompleteTurn(sessionID, text string) error {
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

func (m *Mock) SpawnChild(parentID string) (string, error) {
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

// Stats reports actual requests received by the native fixture.
func (m *Mock) Stats() ([]string, map[string]int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.order...), map[string]int{
		"starts": m.starts, "submits": m.submits, "resolves": m.resolves, "closes": m.closes,
	}
}
