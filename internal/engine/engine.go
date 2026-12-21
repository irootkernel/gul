package engine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/rootkernel/gul/internal/dolgoraev2"
	"github.com/rootkernel/gul/internal/workspace"
)

type watcherEntry struct {
	cancel context.CancelFunc
	ctx    context.Context
}

// Engine is Gul's thin Dolgorae v2 session orchestrator and live SSE bridge.
type Engine struct {
	Client             *dolgoraev2.Client
	Meta               MetaStore
	Ready              func(context.Context) error
	CachedCapabilities func() *dolgoraev2.Capabilities
	AttachmentDir      string
	Hub                *Hub

	mu                 sync.Mutex
	ctx                context.Context
	cancel             context.CancelFunc
	wg                 sync.WaitGroup
	watchers           map[string]watcherEntry
	stopping           chan struct{}
	submitting         map[string]bool
	onPushSignal       func()
	pushRecorder       func(ctx context.Context, sessionID, eventID, kind string) error
	beginSessionRead   func(workspaceID string) [2]uint64
	onSessionsObserved func(fence [2]uint64, workspaceID string, summaries []Summary)
}

func New(meta MetaStore, client *dolgoraev2.Client, ready func(context.Context) error, attachmentDir string) *Engine {
	return &Engine{
		Client:        client,
		Meta:          meta,
		Ready:         ready,
		AttachmentDir: attachmentDir,
		Hub:           NewHub(),
		watchers:      make(map[string]watcherEntry),
		submitting:    make(map[string]bool),
	}
}

func (e *Engine) SetOnPushSignal(fn func()) {
	e.mu.Lock()
	e.onPushSignal = fn
	e.mu.Unlock()
}

func (e *Engine) SetPushRecorder(fn func(ctx context.Context, sessionID, eventID, kind string) error) {
	e.mu.Lock()
	e.pushRecorder = fn
	e.mu.Unlock()
}

// SetSessionObserver installs pre-read fence capture and post-read passive
// observation callbacks for Dolgorae sessions without importing correlation.
func (e *Engine) SetSessionObserver(begin func(workspaceID string) [2]uint64, observe func(fence [2]uint64, workspaceID string, summaries []Summary)) {
	e.mu.Lock()
	e.beginSessionRead = begin
	e.onSessionsObserved = observe
	e.mu.Unlock()
}

func (e *Engine) startSessionFence(workspaceID string) [2]uint64 {
	e.mu.Lock()
	fn := e.beginSessionRead
	e.mu.Unlock()
	if fn == nil {
		return [2]uint64{}
	}
	return fn(workspaceID)
}

func (e *Engine) emitSessionsObserved(fence [2]uint64, workspaceID string, summaries []Summary) {
	if workspaceID == "" || len(summaries) == 0 {
		return
	}
	e.mu.Lock()
	fn := e.onSessionsObserved
	e.mu.Unlock()
	if fn != nil {
		fn(fence, workspaceID, summaries)
	}
}

func (e *Engine) recordAndNotifyPush(ctx context.Context, sessionID, eventID, kind string) {
	if ctx.Err() != nil || e.providerClosed(ctx) {
		return
	}
	e.mu.Lock()
	rec := e.pushRecorder
	fn := e.onPushSignal
	e.mu.Unlock()
	if rec != nil {
		_ = rec(ctx, sessionID, eventID, kind)
	}
	if fn != nil {
		fn()
	}
}

func (e *Engine) Start(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	e.mu.Lock()
	if e.cancel != nil || e.stopping != nil {
		e.mu.Unlock()
		return nil
	}
	e.ctx, e.cancel = context.WithCancel(context.Background())
	e.mu.Unlock()
	return nil
}

func (e *Engine) Stop(ctx context.Context) error {
	e.mu.Lock()
	if e.stopping == nil && e.cancel != nil {
		e.cancel()
		e.cancel, e.ctx = nil, nil
		for sid, wc := range e.watchers {
			wc.cancel()
			delete(e.watchers, sid)
		}
		done := make(chan struct{})
		e.stopping = done
		go func() {
			e.wg.Wait()
			e.mu.Lock()
			close(done)
			e.stopping = nil
			e.mu.Unlock()
		}()
	}
	done := e.stopping
	e.mu.Unlock()
	if done == nil {
		return nil
	}
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// SessionContext admits a session operation and pins its downstream requests.
func (e *Engine) SessionContext(ctx context.Context) (context.Context, error) {
	bound, err := e.Client.Bind(ctx)
	return bound, mapAPIError(err)
}

func (e *Engine) providerClosed(ctx context.Context) bool {
	_, err := e.Client.Bind(ctx)
	return errors.Is(err, dolgoraev2.ErrDisabled)
}

func (e *Engine) publish(ctx context.Context, sessionID, kind string, revision uint64) {
	e.Client.WhileEnabled(ctx, func() {
		e.Hub.Publish(sessionID, kind, revision)
	})
}

func (e *Engine) Viewed(subject, sessionID string) bool {
	return e != nil && e.Hub != nil && e.Hub.Viewed(subject, sessionID)
}

func (e *Engine) Focus(ctx context.Context, subject, streamID string, sessionIDs []string, visible bool) {
	if e == nil || e.Hub == nil {
		return
	}
	ctx, err := e.SessionContext(ctx)
	if err != nil {
		e.Hub.Focus(subject, streamID, nil, false)
		return
	}
	var allowed []string
	if visible && len(sessionIDs) > 0 {
		capLen := len(sessionIDs)
		if capLen > 64 {
			capLen = 64
		}
		for _, sid := range sessionIDs[:capLen] {
			if sid == "" || len(sid) > 256 {
				continue
			}
			if e.Client != nil && e.Meta != nil {
				if _, _, err := e.authorizeSession(ctx, subject, sid); err != nil {
					continue
				}
			}
			allowed = append(allowed, sid)
		}
	}
	e.Client.WhileEnabled(ctx, func() { e.Hub.Focus(subject, streamID, allowed, visible && len(allowed) > 0) })
	for _, sid := range allowed {
		e.ensureWatcher(ctx, sid)
	}
}

func (e *Engine) ensureWatcher(ctx context.Context, sessionID string) {
	if e == nil || e.Client == nil || sessionID == "" || len(sessionID) > 256 {
		return
	}
	e.Client.WhileEnabled(ctx, func() {
		e.mu.Lock()
		defer e.mu.Unlock()
		if e.ctx == nil {
			return
		}
		if entry, exists := e.watchers[sessionID]; exists && entry.ctx.Err() == nil && dolgoraev2.SameGeneration(ctx, entry.ctx) {
			return
		}
		// A watcher survives its initiating RPC, but not the Engine or provider generation.
		watch, cancel := context.WithCancel(e.ctx)
		wctx, cancelRead := e.Client.ReadContext(watch, ctx)
		wcancel := func() { cancel(); cancelRead() }
		e.watchers[sessionID] = watcherEntry{cancel: wcancel, ctx: wctx}
		e.wg.Add(1)
		go func() {
			defer e.wg.Done()
			defer wcancel()
			defer func() {
				e.mu.Lock()
				if cur, ok := e.watchers[sessionID]; ok && cur.ctx == wctx {
					delete(e.watchers, sessionID)
				}
				e.mu.Unlock()
			}()
			e.watchSessionLoop(wctx, sessionID)
		}()
	})
}

func (e *Engine) watchSessionLoop(ctx context.Context, sessionID string) {
	afterCursor := ""
	backoff := 250 * time.Millisecond
	for {
		if ctx.Err() != nil {
			return
		}
		stream, err := e.Client.StreamEvents(ctx, sessionID, afterCursor)
		if err != nil {
			var apiErr *dolgoraev2.APIError
			if errors.As(err, &apiErr) {
				if apiErr.IsNotFound() || apiErr.IsUnauthorized() || apiErr.IsForbidden() {
					return
				}
				if apiErr.StatusCode == 410 {
					afterCursor = ""
					e.publish(ctx, sessionID, "resync", 0)
				}
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(backoff):
				if backoff < 3*time.Second {
					backoff *= 2
				}
				continue
			}
		}
		backoff = 250 * time.Millisecond
		for {
			ev, err := stream.Next()
			if err != nil {
				_ = stream.Close()
				if ctx.Err() != nil || errors.Is(err, io.EOF) {
					if snap, serr := e.Client.GetSession(ctx, sessionID); serr == nil && snap.Status == "closed" {
						e.publish(ctx, sessionID, "state", snap.Revision)
						return
					}
				}
				break
			}
			if ctx.Err() != nil {
				_ = stream.Close()
				return
			}
			if ev.IsHeartbeat() {
				e.publish(ctx, sessionID, "heartbeat", 0)
				continue
			}
			if ev.IsRefreshRequired() {
				var p struct {
					HeadCursor string `json:"head_cursor"`
				}
				if len(ev.Data) > 0 && json.Unmarshal(ev.Data, &p) == nil && p.HeadCursor != "" {
					afterCursor = p.HeadCursor
				} else {
					afterCursor = ""
				}
				e.publish(ctx, sessionID, "resync", 0)
				continue
			}
			if ev.ID != "" {
				afterCursor = ev.ID
			}
			switch ev.Event {
			case "interaction_requested", "interaction_resolved":
				e.publish(ctx, sessionID, "interaction", 0)
				e.publish(ctx, sessionID, "state", 0)
				if ev.Event == "interaction_requested" {
					pushID := ev.ID
					var p struct {
						InteractionID string `json:"interaction_id"`
					}
					if len(ev.Data) > 0 && json.Unmarshal(ev.Data, &p) == nil && p.InteractionID != "" {
						pushID = p.InteractionID
					}
					e.recordAndNotifyPush(ctx, sessionID, pushID, "interaction_requested")
				}
			case "assistant_message", "user_message", "timeline_item":
				e.publish(ctx, sessionID, "conversation", 0)
				e.publish(ctx, sessionID, "summary", 0)
			case "turn_started", "turn_completed", "turn_cancelled", "session_closed", "session_resumed":
				e.publish(ctx, sessionID, "state", 0)
				e.publish(ctx, sessionID, "conversation", 0)
				e.publish(ctx, sessionID, "summary", 0)
				if ev.Event == "turn_completed" {
					e.recordAndNotifyPush(ctx, sessionID, ev.ID, "turn_completed")
				}
				if ev.Event == "session_closed" {
					_ = stream.Close()
					return
				}
			default:
				e.publish(ctx, sessionID, "activity", 0)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
	}
}

func mapAPIError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	if errors.Is(err, dolgoraev2.ErrDisabled) {
		return ErrProviderBlocked
	}
	if errors.Is(err, dolgoraev2.ErrUnavailable) {
		return ErrUnavailable
	}
	var apiErr *dolgoraev2.APIError
	if errors.As(err, &apiErr) {
		switch {
		case apiErr.IsNotFound():
			return ErrNotFound
		case apiErr.IsConflict():
			return ErrConflict
		case apiErr.IsDriverMissing():
			return ErrProviderBlocked
		case apiErr.StatusCode == 400 || apiErr.Code == "BAD_REQUEST":
			return ErrInvalid
		case apiErr.IsUnauthorized() || apiErr.IsForbidden():
			return ErrProviderBlocked
		}
	}
	return ErrUnavailable
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func (e *Engine) authorizeSession(ctx context.Context, subject, sessionID string) (dolgoraev2.SessionSnapshot, workspace.Attachment, error) {
	if e.Client == nil || e.Meta == nil {
		return dolgoraev2.SessionSnapshot{}, workspace.Attachment{}, ErrUnavailable
	}
	if sessionID == "" || len(sessionID) > 256 {
		return dolgoraev2.SessionSnapshot{}, workspace.Attachment{}, ErrInvalid
	}
	snap, err := e.Client.GetSession(ctx, sessionID)
	if err != nil {
		return dolgoraev2.SessionSnapshot{}, workspace.Attachment{}, mapAPIError(err)
	}
	ws, err := e.Meta.WorkspaceByPath(ctx, subject, snap.Workspace)
	if err != nil {
		return dolgoraev2.SessionSnapshot{}, workspace.Attachment{}, ErrNotFound
	}
	return snap, ws, nil
}

func (e *Engine) fetchAllTimeline(ctx context.Context, sessionID string, maxPages int) ([]dolgoraev2.TimelineItem, error) {
	if maxPages <= 0 {
		maxPages = 20
	}
	var all []dolgoraev2.TimelineItem
	pageToken := ""
	for pageNum := 0; pageNum < maxPages; pageNum++ {
		page, err := e.Client.GetTimeline(ctx, sessionID, pageToken, 200)
		if err != nil {
			return nil, mapAPIError(err)
		}
		all = append(all, page.Items...)
		if page.NextPageToken == nil || *page.NextPageToken == "" || len(page.Items) == 0 {
			break
		}
		pageToken = *page.NextPageToken
	}
	return all, nil
}

func (e *Engine) removeAttachmentFiles(paths []string) {
	if e.AttachmentDir == "" || len(paths) == 0 {
		return
	}
	base := filepath.Clean(e.AttachmentDir)
	for _, p := range paths {
		if p == "" {
			continue
		}
		clean := filepath.Clean(p)
		rel, err := filepath.Rel(base, clean)
		if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
			continue
		}
		_ = os.Remove(clean)
	}
}

func (e *Engine) buildSummary(snap dolgoraev2.SessionSnapshot, wsByPath map[string]workspace.Attachment, meta *DirectSessionMetadata) (Summary, bool) {
	ws, ok := wsByPath[snap.Workspace]
	if !ok {
		return Summary{}, false
	}
	wsID := ws.ID

	name := snap.Driver
	if r := deref(snap.Role); r != "" {
		name = r + " (" + snap.Driver + ")"
	}
	if meta != nil && meta.DisplayName != "" {
		name = meta.DisplayName
	}

	health := "READY"
	if snap.Status == "failed" {
		health = "OFFLINE"
	}

	out := Summary{
		ID:               snap.SessionID,
		WorkspaceID:      wsID,
		Name:             name,
		Driver:           snap.Driver,
		Role:             deref(snap.Role),
		Model:            deref(snap.Model),
		Effort:           deref(snap.Effort),
		ParentSessionID:  deref(snap.ParentSessionID),
		RootSessionID:    snap.RootSessionID,
		Depth:            snap.Depth,
		Access:           snap.Access,
		ApprovalPolicy:   snap.ApprovalPolicy,
		AllowDelegation:  snap.Policy.MaxDelegationDepth > 0 && snap.Depth == 0,
		Status:           snap.Status,
		Health:           health,
		Revision:         snap.Revision,
		SessionGen:       snap.SessionGeneration,
		HeadCursor:       snap.HeadCursor,
		ActiveTurnID:     deref(snap.ActiveTurnID),
		PendingApprovals: snap.PendingInteractionCount,
		ContextRefs:      snap.ContextRefs,
	}
	if meta != nil {
		out.Favorite = meta.Favorite
		out.Archived = meta.Archived
		out.Unread = meta.Unread
		out.LastActivity = meta.UpdatedAt
	}
	if out.LastActivity.IsZero() {
		out.LastActivity = time.Now().UTC()
	}
	return out, true
}

func (e *Engine) workspaceMap(ctx context.Context, subject string) (map[string]workspace.Attachment, []workspace.Attachment) {
	if e.Meta == nil {
		return map[string]workspace.Attachment{}, nil
	}
	list, err := e.Meta.ListWorkspaces(ctx, subject)
	if err != nil {
		return map[string]workspace.Attachment{}, nil
	}
	byPath := make(map[string]workspace.Attachment, len(list))
	for _, ws := range list {
		byPath[ws.CanonicalRoot] = ws
	}
	return byPath, list
}

func (e *Engine) List(ctx context.Context, subject string, params ListParams) ([]Summary, error) {
	ctx, err := e.SessionContext(ctx)
	if err != nil {
		return nil, err
	}
	if e.Client == nil {
		return nil, ErrUnavailable
	}
	filter, err := e.sessionFilter(ctx, subject, params)
	if err != nil {
		return nil, err
	}
	wsByPath, ownedWorkspaces := e.workspaceMap(ctx, subject)
	wsFences := make(map[string][2]uint64, len(ownedWorkspaces)+1)
	if params.WorkspaceID != "" {
		wsFences[params.WorkspaceID] = e.startSessionFence(params.WorkspaceID)
	} else {
		for _, ws := range ownedWorkspaces {
			if ws.ID != "" {
				wsFences[ws.ID] = e.startSessionFence(ws.ID)
			}
		}
	}
	sessions, err := e.Client.ListSessions(ctx, filter)
	if err != nil {
		return nil, mapAPIError(err)
	}
	metaMap := map[string]DirectSessionMetadata{}
	if e.Meta != nil {
		if metas, err := e.Meta.ListSessionMeta(ctx, subject); err == nil {
			for _, m := range metas {
				metaMap[m.SessionID] = m
			}
		}
	}
	out := make([]Summary, 0, len(sessions))
	observedByWS := make(map[string][]Summary)
	for _, snap := range sessions {
		if (filter.Workspace != "" && snap.Workspace != filter.Workspace) ||
			(filter.ContextRef != "" && !slices.Contains(snap.ContextRefs, filter.ContextRef)) {
			continue
		}
		var mp *DirectSessionMetadata
		if m, ok := metaMap[snap.SessionID]; ok {
			cp := m
			mp = &cp
		}
		sum, ok := e.buildSummary(snap, wsByPath, mp)
		if !ok {
			continue
		}
		out = append(out, sum)
		if sum.WorkspaceID != "" {
			observedByWS[sum.WorkspaceID] = append(observedByWS[sum.WorkspaceID], sum)
		}
		if snap.Status == "active" {
			e.ensureWatcher(ctx, snap.SessionID)
		}
	}
	for wsID, group := range observedByWS {
		if fence, ok := wsFences[wsID]; ok {
			e.emitSessionsObserved(fence, wsID, group)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Favorite != out[j].Favorite {
			return out[i].Favorite
		}
		if !out[i].LastActivity.Equal(out[j].LastActivity) {
			return out[i].LastActivity.After(out[j].LastActivity)
		}
		return out[i].ID > out[j].ID
	})
	return out, nil
}

func (e *Engine) ListWorkspaces(ctx context.Context, subject string) ([]workspace.Attachment, error) {
	if e.Meta == nil {
		return nil, nil
	}
	return e.Meta.ListWorkspaces(ctx, subject)
}

func (e *Engine) LastUsedWorkspace(ctx context.Context, subject string) (string, error) {
	if e.Meta == nil {
		return "", nil
	}
	return e.Meta.LastUsedWorkspace(ctx, subject)
}

func (e *Engine) GetCreationOptions(ctx context.Context, subject, workspaceID string) (CreationOptions, error) {
	ctx, err := e.SessionContext(ctx)
	if err != nil {
		return CreationOptions{}, err
	}
	if e.Client == nil {
		return CreationOptions{}, ErrUnavailable
	}
	caps, err := e.Client.Capabilities(ctx)
	if err != nil {
		return CreationOptions{}, mapAPIError(err)
	}
	wsPath := ""
	if workspaceID != "" && e.Meta != nil {
		if ws, err := e.Meta.WorkspaceByID(ctx, subject, workspaceID); err == nil {
			wsPath = ws.CanonicalRoot
		}
	}
	roles, err := e.Client.ListRoles(ctx, wsPath)
	if errors.Is(err, dolgoraev2.ErrDisabled) {
		return CreationOptions{}, ErrProviderBlocked
	}
	if err != nil {
		// Non-fatal: still return drivers if workspace roles fail.
		roles = nil
	}
	return CreationOptions{Drivers: caps.Drivers, Roles: roles, ContextRefsSupported: e.ContextRefsSupported()}, nil
}

func (e *Engine) CreateSession(ctx context.Context, subject string, params CreateParams) (CreateResult, error) {
	ctx, err := e.SessionContext(ctx)
	if err != nil {
		return CreateResult{}, err
	}
	if e.Client == nil || e.Meta == nil {
		return CreateResult{}, ErrUnavailable
	}
	ws, err := e.Meta.WorkspaceByID(ctx, subject, params.WorkspaceID)
	if err != nil {
		return CreateResult{}, ErrNotFound
	}
	access := params.Access
	if access != "workspace_write" && access != "read_only" {
		return CreateResult{}, errors.Join(ErrCreationPreflight, ErrInvalid)
	}
	approvalPolicy := params.ApprovalPolicy
	if approvalPolicy == "" {
		approvalPolicy = "interactive"
	}
	if approvalPolicy != "interactive" && approvalPolicy != "auto_deny" && approvalPolicy != "auto_approve_scoped" {
		return CreateResult{}, errors.Join(ErrCreationPreflight, ErrInvalid)
	}
	if params.MaxDelegationDepth > 8 {
		return CreateResult{}, errors.Join(ErrCreationPreflight, ErrInvalid)
	}
	refs, err := e.creationContextRefs(ctx, ws, params)
	if err != nil {
		return CreateResult{}, err
	}
	req := dolgoraev2.CreateSessionRequest{
		Workspace:       ws.CanonicalRoot,
		Driver:          params.Driver,
		Role:            params.Role,
		Model:           params.Model,
		Effort:          params.Effort,
		Access:          access,
		ApprovalPolicy:  approvalPolicy,
		AllowDelegation: params.AllowDelegation,
		ContextRefs:     refs,
	}
	if params.AllowDelegation {
		depth := params.MaxDelegationDepth
		if depth == 0 {
			depth = 3
		}
		req.Policy = &dolgoraev2.SessionPolicy{
			MaxDelegationDepth:      depth,
			AllowActorCollaboration: true,
		}
	}
	fence := e.startSessionFence(ws.ID)
	snap, err := e.Client.CreateSession(ctx, req)
	if err != nil {
		return CreateResult{}, mapAPIError(err)
	}
	if !slices.Equal(snap.ContextRefs, req.ContextRefs) {
		slog.Warn("Dolgorae stored different session context refs")
	}
	storedRefs := snap.ContextRefs
	displayName := strings.TrimSpace(params.Name)
	if displayName == "" {
		displayName = snap.Driver
		if r := deref(snap.Role); r != "" {
			displayName = r + " (" + snap.Driver + ")"
		}
	}
	meta := DirectSessionMetadata{
		SubjectID:   subject,
		SessionID:   snap.SessionID,
		WorkspaceID: ws.ID,
		DisplayName: displayName,
		UpdatedAt:   time.Now().UTC(),
	}
	_ = e.Meta.UpsertSessionMeta(ctx, meta)
	_ = e.Meta.TouchWorkspaceUsage(ctx, subject, ws.ID)

	initialTurnID := ""
	if prompt := strings.TrimSpace(params.InitialPrompt); prompt != "" {
		accepted, err := e.Client.SubmitTurn(ctx, snap.SessionID, dolgoraev2.SubmitTurnRequest{
			Text:   prompt,
			Effort: params.Effort,
		})
		if err == nil {
			initialTurnID = accepted.TurnID
			if fresh, ferr := e.Client.GetSession(ctx, snap.SessionID); ferr == nil {
				snap = fresh
				snap.ContextRefs = storedRefs
			}
		}
	}

	e.ensureWatcher(ctx, snap.SessionID)
	e.publish(ctx, snap.SessionID, "summary", snap.Revision)
	e.publish(ctx, snap.SessionID, "state", snap.Revision)

	wsByPath := map[string]workspace.Attachment{ws.CanonicalRoot: ws}
	draft, _ := e.Meta.GetDraft(ctx, subject, snap.SessionID)
	sum, ok := e.buildSummary(snap, wsByPath, &meta)
	if ok && sum.WorkspaceID != "" {
		e.emitSessionsObserved(fence, sum.WorkspaceID, []Summary{sum})
	}
	return CreateResult{
		Summary:       sum,
		Draft:         draft,
		InitialTurnID: initialTurnID,
	}, nil
}

func (e *Engine) Get(ctx context.Context, subject, sessionID string) (SessionDetail, error) {
	ctx, err := e.SessionContext(ctx)
	if err != nil {
		return SessionDetail{}, err
	}
	_, ownedWorkspaces := e.workspaceMap(ctx, subject)
	wsFences := make(map[string][2]uint64, len(ownedWorkspaces))
	for _, owned := range ownedWorkspaces {
		if owned.ID != "" {
			wsFences[owned.ID] = e.startSessionFence(owned.ID)
		}
	}
	snap, ws, err := e.authorizeSession(ctx, subject, sessionID)
	if err != nil {
		return SessionDetail{}, err
	}
	if snap.Status == "active" {
		e.ensureWatcher(ctx, sessionID)
	}
	wsByPath, _ := e.workspaceMap(ctx, subject)
	wsByPath[ws.CanonicalRoot] = ws
	var metaPtr *DirectSessionMetadata
	if e.Meta != nil {
		if m, merr := e.Meta.GetSessionMeta(ctx, subject, sessionID); merr == nil {
			metaPtr = &m
		}
	}
	sum, ok := e.buildSummary(snap, wsByPath, metaPtr)
	if ok && sum.WorkspaceID != "" {
		if fence, hasFence := wsFences[ws.ID]; hasFence {
			e.emitSessionsObserved(fence, ws.ID, []Summary{sum})
		}
	}

	interactions, intErr := e.Client.ListInteractions(ctx, sessionID, true)
	tlItems, _ := e.fetchAllTimeline(ctx, sessionID, 10)
	activities := extractActivities(tlItems)

	// Specialist tree: direct children of this session inside attached workspaces.
	var children []Summary
	if tree, terr := e.Client.ListSessions(ctx, dolgoraev2.ListSessionsFilter{ParentSessionID: snap.SessionID}); terr == nil {
		for _, node := range tree {
			if node.SessionID == snap.SessionID {
				continue
			}
			if deref(node.ParentSessionID) != snap.SessionID {
				continue
			}
			if chSum, ok := e.buildSummary(node, wsByPath, nil); ok {
				children = append(children, chSum)
			}
		}
	}

	var mailbox []MailboxEntry
	if mbox, merr := e.Client.ListMailbox(ctx, sessionID, "", 50); merr == nil {
		for _, msg := range mbox.Messages {
			mailbox = append(mailbox, MailboxEntry{
				MessageID:     msg.MessageID,
				Cursor:        msg.Cursor,
				FromSessionID: deref(msg.FromSessionID),
				Subject:       deref(msg.Subject),
				Body:          deref(msg.InlineBody),
				CreatedAt:     msg.CreatedAt,
			})
		}
	}

	sendEligible := intErr == nil && snap.Status == "active" && deref(snap.ActiveTurnID) == "" && len(interactions.Interactions) == 0
	return SessionDetail{
		Summary:        sum,
		SendEligible:   sendEligible,
		Cards:          interactions.Interactions,
		Activities:     activities,
		Children:       children,
		Mailbox:        mailbox,
		ActivitySource: "operational",
	}, nil
}

func (e *Engine) UpdateSession(ctx context.Context, subject, sessionID string, name *string, favorite, archived *bool) (Summary, error) {
	ctx, err := e.SessionContext(ctx)
	if err != nil {
		return Summary{}, err
	}
	snap, ws, err := e.authorizeSession(ctx, subject, sessionID)
	if err != nil {
		return Summary{}, err
	}
	wsByPath := map[string]workspace.Attachment{ws.CanonicalRoot: ws}
	if _, err := e.Meta.GetSessionMeta(ctx, subject, sessionID); err != nil {
		_ = e.Meta.UpsertSessionMeta(ctx, DirectSessionMetadata{
			SubjectID:   subject,
			SessionID:   sessionID,
			WorkspaceID: ws.ID,
			DisplayName: snap.Driver,
			UpdatedAt:   time.Now().UTC(),
		})
	}
	meta, err := e.Meta.UpdateSessionFlags(ctx, subject, sessionID, name, favorite, archived)
	if err != nil {
		return Summary{}, err
	}
	e.publish(ctx, sessionID, "summary", snap.Revision)
	sum, _ := e.buildSummary(snap, wsByPath, &meta)
	return sum, nil
}

func (e *Engine) GetDraft(ctx context.Context, subject, sessionID string) (Draft, error) {
	ctx, err := e.SessionContext(ctx)
	if err != nil {
		return Draft{}, err
	}
	if e.Meta == nil {
		return Draft{}, ErrUnavailable
	}
	if e.Client != nil {
		if _, _, err := e.authorizeSession(ctx, subject, sessionID); err != nil {
			return Draft{}, err
		}
	}
	return e.Meta.GetDraft(ctx, subject, sessionID)
}

func (e *Engine) SaveDraft(ctx context.Context, subject, sessionID string, expectedRev uint64, content string, attachmentIDs []string, replaceAttachments bool) (Draft, bool, error) {
	ctx, err := e.SessionContext(ctx)
	if err != nil {
		return Draft{}, false, err
	}
	if e.Meta == nil {
		return Draft{}, false, ErrUnavailable
	}
	if e.Client != nil {
		if _, _, err := e.authorizeSession(ctx, subject, sessionID); err != nil {
			return Draft{}, false, err
		}
	}
	draft, conflict, removed, err := e.Meta.SaveDraft(ctx, subject, sessionID, expectedRev, content, attachmentIDs, replaceAttachments)
	if err == nil && !conflict {
		e.removeAttachmentFiles(removed)
	}
	return draft, conflict, err
}

func (e *Engine) StageAttachment(ctx context.Context, subject, sessionID string, expectedRev uint64, jpeg []byte, detail string) (Draft, error) {
	ctx, err := e.SessionContext(ctx)
	if err != nil {
		return Draft{}, err
	}
	if e.Meta == nil {
		return Draft{}, ErrUnavailable
	}
	if e.Client != nil {
		if _, _, err := e.authorizeSession(ctx, subject, sessionID); err != nil {
			return Draft{}, err
		}
	}
	if len(jpeg) < 3 || len(jpeg) > 5<<20 || jpeg[0] != 0xFF || jpeg[1] != 0xD8 || jpeg[2] != 0xFF || len(detail) > 64 {
		return Draft{}, ErrInvalid
	}
	sum := sha256.Sum256(jpeg)
	digest := hex.EncodeToString(sum[:])
	attID := uuid.NewString()
	localPath := ""
	if e.AttachmentDir != "" {
		if err := os.MkdirAll(e.AttachmentDir, 0700); err != nil {
			return Draft{}, err
		}
		localPath = filepath.Join(e.AttachmentDir, attID+".jpg")
		if err := os.WriteFile(localPath, jpeg, 0600); err != nil {
			return Draft{}, err
		}
	}
	draft, err := e.Meta.StageAttachment(ctx, subject, sessionID, expectedRev, Attachment{
		ID:         attID,
		MediaType:  "image/jpeg",
		ByteLength: uint64(len(jpeg)),
		SHA256:     digest,
		Detail:     detail,
		LocalPath:  localPath,
	})
	if err != nil {
		if localPath != "" {
			e.removeAttachmentFiles([]string{localPath})
		}
		return Draft{}, err
	}
	return draft, nil
}

func (e *Engine) DiscardAttachment(ctx context.Context, subject, sessionID string, expectedRev uint64, attachmentID string) (Draft, error) {
	ctx, err := e.SessionContext(ctx)
	if err != nil {
		return Draft{}, err
	}
	if e.Meta == nil {
		return Draft{}, ErrUnavailable
	}
	if e.Client != nil {
		if _, _, err := e.authorizeSession(ctx, subject, sessionID); err != nil {
			return Draft{}, err
		}
	}
	draft, removed, err := e.Meta.DiscardAttachment(ctx, subject, sessionID, expectedRev, attachmentID)
	if err == nil {
		e.removeAttachmentFiles(removed)
	}
	return draft, err
}

func (e *Engine) Submit(ctx context.Context, subject, sessionID string, consumedDraftRev uint64, effort string) (SubmitResult, error) {
	ctx, err := e.SessionContext(ctx)
	if err != nil {
		return SubmitResult{}, err
	}
	_, ws, err := e.authorizeSession(ctx, subject, sessionID)
	if err != nil {
		return SubmitResult{}, err
	}
	lockKey := subject + "\x00" + sessionID
	e.mu.Lock()
	if e.submitting[lockKey] {
		e.mu.Unlock()
		return SubmitResult{}, ErrConflict
	}
	e.submitting[lockKey] = true
	e.mu.Unlock()
	defer func() {
		e.mu.Lock()
		delete(e.submitting, lockKey)
		e.mu.Unlock()
	}()

	draft, err := e.Meta.GetDraft(ctx, subject, sessionID)
	if err != nil {
		return SubmitResult{}, err
	}
	if draft.Revision != consumedDraftRev {
		return SubmitResult{}, ErrConflict
	}
	text := strings.TrimSpace(draft.Content)
	if text == "" && len(draft.Attachments) == 0 {
		return SubmitResult{}, ErrInvalid
	}
	atts := make([]dolgoraev2.AttachmentRef, 0, len(draft.Attachments))
	for _, a := range draft.Attachments {
		if a.LocalPath != "" {
			atts = append(atts, dolgoraev2.AttachmentRef{Path: a.LocalPath, MediaType: a.MediaType})
		}
	}
	accepted, err := e.Client.SubmitTurn(ctx, sessionID, dolgoraev2.SubmitTurnRequest{
		Text:        text,
		Effort:      effort,
		Attachments: atts,
	})
	if err != nil {
		return SubmitResult{}, mapAPIError(err)
	}
	nextDraft, removedPaths, err := e.Meta.ConsumeDraft(ctx, subject, sessionID, consumedDraftRev)
	if err != nil {
		return SubmitResult{}, err
	}
	// Remove staged attachment files once Dolgorae has accepted the turn.
	e.removeAttachmentFiles(removedPaths)
	snap, err := e.Client.GetSession(ctx, sessionID)
	if err != nil && e.providerClosed(ctx) {
		return SubmitResult{TurnID: accepted.TurnID, Draft: nextDraft}, nil
	}
	if err != nil {
		return SubmitResult{}, mapAPIError(err)
	}
	e.ensureWatcher(ctx, sessionID)
	e.publish(ctx, sessionID, "conversation", snap.Revision)
	e.publish(ctx, sessionID, "state", snap.Revision)
	wsByPath := map[string]workspace.Attachment{ws.CanonicalRoot: ws}
	var metaPtr *DirectSessionMetadata
	if m, merr := e.Meta.GetSessionMeta(ctx, subject, sessionID); merr == nil {
		m.UpdatedAt = time.Now().UTC()
		_ = e.Meta.UpsertSessionMeta(ctx, m)
		metaPtr = &m
	}
	sum, _ := e.buildSummary(snap, wsByPath, metaPtr)
	return SubmitResult{
		TurnID:  accepted.TurnID,
		Draft:   nextDraft,
		Summary: &sum,
	}, nil
}

func (e *Engine) ListConversation(ctx context.Context, subject, sessionID, beforeCursor, afterCursor string, limit int, filterKind string) ([]ConversationItem, string, string, error) {
	ctx, err := e.SessionContext(ctx)
	if err != nil {
		return nil, "", "", err
	}
	if _, _, err := e.authorizeSession(ctx, subject, sessionID); err != nil {
		return nil, "", "", err
	}
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	items, err := e.fetchAllTimeline(ctx, sessionID, 20)
	if err != nil {
		return nil, "", "", err
	}
	var all []ConversationItem
	var promptOrdinal uint64
	for _, it := range items {
		var kind string
		switch it.Kind {
		case "user_message":
			kind = "user"
			promptOrdinal++
		case "assistant_message":
			kind = "assistant"
		default:
			continue
		}
		if filterKind != "" && filterKind != kind {
			continue
		}
		ci := ConversationItem{
			Cursor:     it.Cursor,
			TurnID:     deref(it.TurnID),
			Kind:       kind,
			Text:       deref(it.InlineText),
			OccurredAt: it.CreatedAt,
		}
		if kind == "user" {
			ci.PromptOrdinal = promptOrdinal
		}
		if it.Artifact != nil {
			ci.HasOriginal = true
			ci.OriginalLength = it.Artifact.ByteLen
			ci.OriginalSHA256 = it.Artifact.SHA256
			ci.ArtifactID = it.Artifact.ArtifactID
		}
		all = append(all, ci)
	}
	// Gul frontend expects descending cursor order (newest first).
	sort.SliceStable(all, func(i, j int) bool {
		return compareDecimal(all[i].Cursor, all[j].Cursor) > 0
	})

	filtered := make([]ConversationItem, 0, len(all))
	for _, it := range all {
		if beforeCursor != "" && compareDecimal(it.Cursor, beforeCursor) >= 0 {
			continue
		}
		if afterCursor != "" && compareDecimal(it.Cursor, afterCursor) <= 0 {
			continue
		}
		filtered = append(filtered, it)
	}
	var nextBefore string
	if len(filtered) > limit {
		filtered = filtered[:limit]
		nextBefore = filtered[len(filtered)-1].Cursor
	}
	nextAfter := ""
	if len(filtered) > 0 {
		nextAfter = filtered[0].Cursor
	}
	return filtered, nextBefore, nextAfter, nil
}

func (e *Engine) ReadOriginal(ctx context.Context, subject, sessionID, cursor string) ([]byte, string, error) {
	ctx, err := e.SessionContext(ctx)
	if err != nil {
		return nil, "", err
	}
	if _, _, err := e.authorizeSession(ctx, subject, sessionID); err != nil {
		return nil, "", err
	}
	pageToken := ""
	for pageNum := 0; pageNum < 20; pageNum++ {
		page, err := e.Client.GetTimeline(ctx, sessionID, pageToken, 200)
		if err != nil {
			return nil, "", mapAPIError(err)
		}
		for _, it := range page.Items {
			if it.Cursor != cursor {
				continue
			}
			if it.Artifact != nil {
				raw, err := e.Client.ReadArtifactAll(ctx, it.Artifact.ArtifactID, it.Artifact.ByteLen)
				if err != nil {
					return nil, "", mapAPIError(err)
				}
				sum := sha256.Sum256(raw)
				hexSum := hex.EncodeToString(sum[:])
				if it.Artifact.SHA256 != "" && hexSum != it.Artifact.SHA256 {
					return nil, "", ErrConflict
				}
				return raw, hexSum, nil
			}
			raw := []byte(deref(it.InlineText))
			sum := sha256.Sum256(raw)
			return raw, hex.EncodeToString(sum[:]), nil
		}
		if page.NextPageToken == nil || *page.NextPageToken == "" || len(page.Items) == 0 {
			break
		}
		pageToken = *page.NextPageToken
	}
	return nil, "", ErrNotFound
}

func (e *Engine) ListInteractions(ctx context.Context, subject, sessionID string) ([]dolgoraev2.InteractionRecord, error) {
	ctx, err := e.SessionContext(ctx)
	if err != nil {
		return nil, err
	}
	if _, _, err := e.authorizeSession(ctx, subject, sessionID); err != nil {
		return nil, err
	}
	list, err := e.Client.ListInteractions(ctx, sessionID, false)
	if err != nil {
		return nil, mapAPIError(err)
	}
	return list.Interactions, nil
}

func (e *Engine) GetInteraction(ctx context.Context, subject, sessionID, interactionID string) (dolgoraev2.InteractionRecord, error) {
	ctx, err := e.SessionContext(ctx)
	if err != nil {
		return dolgoraev2.InteractionRecord{}, err
	}
	list, err := e.ListInteractions(ctx, subject, sessionID)
	if err != nil {
		return dolgoraev2.InteractionRecord{}, err
	}
	for _, rec := range list {
		if rec.InteractionID == interactionID {
			return rec, nil
		}
	}
	return dolgoraev2.InteractionRecord{}, ErrNotFound
}

// ResolveInteraction answers a pending Dolgorae v2 interaction.
// Requires non-zero ExpectedInteractionRevision and SessionGeneration for strict OCC.
// If Dolgorae returns 409 SNAPSHOT_CONFLICT solely because streaming advanced
// session_revision while the target interaction stayed pending at the same
// interaction_revision (DF-V2-006), it retries once with the refreshed session_revision.
func (e *Engine) ResolveInteraction(ctx context.Context, params ResolveParams) (dolgoraev2.InteractionRecord, error) {
	ctx, err := e.SessionContext(ctx)
	if err != nil {
		return dolgoraev2.InteractionRecord{}, err
	}
	if params.ExpectedInteractionRevision == 0 || params.SessionGeneration == 0 {
		return dolgoraev2.InteractionRecord{}, ErrInvalid
	}
	snap, _, err := e.authorizeSession(ctx, params.SubjectID, params.SessionID)
	if err != nil {
		return dolgoraev2.InteractionRecord{}, err
	}
	rec, err := e.GetInteraction(ctx, params.SubjectID, params.SessionID, params.InteractionID)
	if err != nil {
		return dolgoraev2.InteractionRecord{}, err
	}
	if rec.Status != "pending" {
		return rec, ErrConflict
	}
	if params.ExpectedInteractionRevision != rec.InteractionRevision || params.SessionGeneration != snap.SessionGeneration {
		return rec, ErrConflict
	}

	turnID := params.TurnID
	if turnID == "" {
		turnID = rec.TurnID
	}
	req := dolgoraev2.AnswerInteractionRequest{
		TurnID:                      turnID,
		SessionGeneration:           params.SessionGeneration,
		ExpectedInteractionRevision: params.ExpectedInteractionRevision,
		ExpectedSessionRevision:     snap.Revision,
		DecisionID:                  params.DecisionID,
		Answers:                     params.Answers,
		Payload:                     json.RawMessage(params.Payload),
	}
	if params.BeforeAnswer != nil {
		if err := params.BeforeAnswer(ctx, rec); err != nil {
			return rec, err
		}
	}
	_, err = e.Client.AnswerInteraction(ctx, params.SessionID, params.InteractionID, req)
	var apiErr *dolgoraev2.APIError
	if errors.As(err, &apiErr) && apiErr.IsConflict() && !e.providerClosed(ctx) {
		// Re-fetch both session snapshot and interaction record; retry once iff
		// interaction_revision is unchanged and interaction is still pending.
		snap2, sErr := e.Client.GetSession(ctx, params.SessionID)
		rec2, rErr := e.GetInteraction(ctx, params.SubjectID, params.SessionID, params.InteractionID)
		if sErr == nil && rErr == nil &&
			snap2.SessionGeneration == params.SessionGeneration &&
			rec2.Status == "pending" &&
			rec2.InteractionRevision == params.ExpectedInteractionRevision {
			if params.BeforeAnswer != nil {
				if err := params.BeforeAnswer(ctx, rec2); err != nil {
					return rec2, err
				}
			}
			req.ExpectedSessionRevision = snap2.Revision
			_, err = e.Client.AnswerInteraction(ctx, params.SessionID, params.InteractionID, req)
		}
	}
	if err != nil {
		return rec, mapAPIError(err)
	}
	e.publish(ctx, params.SessionID, "interaction", snap.Revision+1)
	e.publish(ctx, params.SessionID, "state", snap.Revision+1)
	updated, uErr := e.GetInteraction(ctx, params.SubjectID, params.SessionID, params.InteractionID)
	if uErr != nil {
		rec.Status = "resolved"
		return rec, nil
	}
	return updated, nil
}

func (e *Engine) GetOperatorState(ctx context.Context, subject, sessionID string) (OperatorState, error) {
	snap, _, err := e.authorizeSession(ctx, subject, sessionID)
	if err != nil {
		return OperatorState{}, err
	}
	activeTurn := deref(snap.ActiveTurnID)
	return OperatorState{
		CanInterrupt:     snap.Status == "active" && activeTurn != "",
		CanClose:         snap.Status != "closed",
		CanResume:        snap.Status == "idle",
		CanResolve:       snap.PendingInteractionCount > 0,
		Attention:        snap.PendingInteractionCount > 0 || snap.Status == "failed",
		ActiveTurnID:     activeTurn,
		WriterState:      writerStateString(snap),
		WriterOwned:      snap.Access == "workspace_write" && snap.Status == "active",
		CanReleaseWriter: snap.Access == "workspace_write" && snap.Status == "active",
	}, nil
}

func writerStateString(snap dolgoraev2.SessionSnapshot) string {
	if snap.Access == "workspace_write" && snap.Status == "active" {
		return "WRITER_AUTHORITY_STATE_ACTIVE"
	}
	return "WRITER_AUTHORITY_STATE_NONE"
}

func (e *Engine) Interrupt(ctx context.Context, subject, sessionID string) error {
	ctx, err := e.SessionContext(ctx)
	if err != nil {
		return err
	}
	snap, _, err := e.authorizeSession(ctx, subject, sessionID)
	if err != nil {
		return err
	}
	turnID := deref(snap.ActiveTurnID)
	if turnID == "" {
		return nil
	}
	if _, err := e.Client.InterruptTurn(ctx, sessionID, turnID); err != nil {
		return mapAPIError(err)
	}
	e.publish(ctx, sessionID, "state", snap.Revision)
	return nil
}

func (e *Engine) Close(ctx context.Context, subject, sessionID string) error {
	ctx, err := e.SessionContext(ctx)
	if err != nil {
		return err
	}
	if _, _, err := e.authorizeSession(ctx, subject, sessionID); err != nil {
		return err
	}
	snap, err := e.Client.CloseSession(ctx, sessionID)
	if err != nil {
		return mapAPIError(err)
	}
	e.publish(ctx, sessionID, "state", snap.Revision)
	e.publish(ctx, sessionID, "summary", snap.Revision)
	return nil
}

func (e *Engine) Resume(ctx context.Context, subject, sessionID, model, effort, approvalPolicy string) (Summary, error) {
	ctx, err := e.SessionContext(ctx)
	if err != nil {
		return Summary{}, err
	}
	_, ws, err := e.authorizeSession(ctx, subject, sessionID)
	if err != nil {
		return Summary{}, err
	}
	if approvalPolicy != "" && approvalPolicy != "interactive" && approvalPolicy != "auto_deny" && approvalPolicy != "auto_approve_scoped" {
		return Summary{}, ErrInvalid
	}
	snap, err := e.Client.ResumeSession(ctx, sessionID, dolgoraev2.ResumeSessionRequest{
		Model:          model,
		Effort:         effort,
		ApprovalPolicy: approvalPolicy,
	})
	if err != nil {
		return Summary{}, mapAPIError(err)
	}
	e.ensureWatcher(ctx, sessionID)
	e.publish(ctx, sessionID, "state", snap.Revision)
	e.publish(ctx, sessionID, "summary", snap.Revision)
	wsByPath := map[string]workspace.Attachment{ws.CanonicalRoot: ws}
	var metaPtr *DirectSessionMetadata
	if e.Meta != nil {
		if m, merr := e.Meta.GetSessionMeta(ctx, subject, sessionID); merr == nil {
			metaPtr = &m
		}
	}
	sum, _ := e.buildSummary(snap, wsByPath, metaPtr)
	return sum, nil
}

func (e *Engine) ReleaseWriter(ctx context.Context, subject, sessionID string) error {
	ctx, err := e.SessionContext(ctx)
	if err != nil {
		return err
	}
	snap, _, err := e.authorizeSession(ctx, subject, sessionID)
	if err != nil {
		return err
	}
	if _, err := e.Client.ReleaseWriterLease(ctx, snap.Workspace, sessionID); err != nil {
		return mapAPIError(err)
	}
	e.publish(ctx, sessionID, "state", snap.Revision)
	return nil
}

func extractActivities(items []dolgoraev2.TimelineItem) []Activity {
	out := make([]Activity, 0, len(items))
	for _, it := range items {
		switch it.Kind {
		case "tool_activity", "usage", "turn_started", "turn_completed", "turn_cancelled", "error":
			act := Activity{
				Cursor:     it.Cursor,
				TurnID:     deref(it.TurnID),
				Kind:       it.Kind,
				OccurredAt: it.CreatedAt,
			}
			if len(it.Payload) > 0 {
				var p struct {
					Command      []string `json:"command"`
					ExitStatus   *int32   `json:"exit_status"`
					Paths        []string `json:"paths"`
					InputTokens  uint64   `json:"input_tokens"`
					OutputTokens uint64   `json:"output_tokens"`
					Code         string   `json:"code"`
					Status       string   `json:"status"`
				}
				if json.Unmarshal(it.Payload, &p) == nil {
					act.Command = p.Command
					act.ExitStatus = p.ExitStatus
					act.Paths = p.Paths
					act.PathCount = uint64(len(p.Paths))
					act.InputTokens = p.InputTokens
					act.OutputTokens = p.OutputTokens
					act.ErrorCode = p.Code
					act.TurnStatus = p.Status
				}
			}
			out = append(out, act)
		}
	}
	return out
}

func compareDecimal(a, b string) int {
	au, aErr := strconv.ParseUint(a, 10, 64)
	bu, bErr := strconv.ParseUint(b, 10, 64)
	if aErr == nil && bErr == nil {
		switch {
		case au < bu:
			return -1
		case au > bu:
			return 1
		default:
			return 0
		}
	}
	return strings.Compare(a, b)
}
