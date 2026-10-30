package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"

	"connectrpc.com/connect"
	gulv1 "github.com/rootkernel/gul/api/generated/go/gul/v1"
	gulv2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
	"github.com/rootkernel/gul/internal/app"
	"github.com/rootkernel/gul/internal/engine"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type ReadHandler struct {
	Core      *app.Core
	Principal PrincipalResolver
	Boundary  *BrowserBoundary
	Engine    *engine.Engine
}

func (h *ReadHandler) access(ctx context.Context) (string, error) {
	if h == nil || h.Engine == nil || h.Principal == nil || h.Core == nil {
		return "", connect.NewError(connect.CodeUnavailable, errors.New("read engine unavailable"))
	}
	return localAccess(ctx, h.Core, h.Principal)
}
func readError(err error) error {
	code := connect.CodeUnavailable
	kind := gulv1.ErrorCode_ERROR_CODE_SOURCE_UNAVAILABLE
	if errors.Is(err, context.Canceled) {
		return connect.NewError(connect.CodeCanceled, errors.New("session read canceled"))
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return connect.NewError(connect.CodeDeadlineExceeded, errors.New("session read deadline exceeded"))
	}
	if errors.Is(err, engine.ErrNotFound) {
		code = connect.CodeNotFound
	}
	if errors.Is(err, engine.ErrInvalid) {
		code = connect.CodeInvalidArgument
		kind = gulv1.ErrorCode_ERROR_CODE_INVALID_REQUEST
	}
	out := connect.NewError(code, errors.New("session read unavailable"))
	if detail, e := connect.NewErrorDetail(&gulv1.DomainError{Code: kind, Action: gulv1.ActionClass_ACTION_CLASS_REFRESH_SNAPSHOT}); e == nil {
		out.AddDetail(detail)
	}
	return out
}
func summary(s engine.Summary) *gulv2.SessionSummary {
	mode := gulv2.SessionMode_SESSION_MODE_UNKNOWN
	switch s.Mode {
	case "read_only":
		mode = gulv2.SessionMode_SESSION_MODE_READ_ONLY
	case "can_edit":
		mode = gulv2.SessionMode_SESSION_MODE_CAN_EDIT
	}
	health := gulv2.Health_HEALTH_UNAVAILABLE
	switch s.Health {
	case "READY":
		health = gulv2.Health_HEALTH_READY
	case "OFFLINE":
		health = gulv2.Health_HEALTH_OFFLINE
	}
	state := gulv2.SessionState_SESSION_STATE_IDLE
	if s.Snapshot.Active {
		state = gulv2.SessionState_SESSION_STATE_ACTIVE
	}
	if s.Snapshot.Pending > 0 || s.ManualResolution || s.Snapshot.Attention || s.Health != "READY" {
		state = gulv2.SessionState_SESSION_STATE_NEEDS_ATTENTION
	}
	switch s.Snapshot.Lifecycle {
	case "RUN_LIFECYCLE_RECONCILIATION_REQUIRED", "RUN_LIFECYCLE_START_FAILED", "RUN_LIFECYCLE_OUTCOME_UNKNOWN":
		state = gulv2.SessionState_SESSION_STATE_NEEDS_ATTENTION
	}
	if s.Snapshot.Closed {
		state = gulv2.SessionState_SESSION_STATE_CLOSED
	}
	out := &gulv2.SessionSummary{SessionId: s.ID, WorkspaceId: s.WorkspaceID, Name: s.Name, Mode: mode, State: state, Health: health, PendingApprovals: s.Snapshot.Pending, Preview: s.Preview, Unread: s.Unread, Favorite: s.Favorite, Archived: s.Archived, ManualResolution: s.ManualResolution, StateRevision: s.Snapshot.Revision}
	out.RequestedAccess = s.Snapshot.RequestedAccess
	out.EffectiveAccess = s.Snapshot.EffectiveAccess
	out.HistoryStatus = s.HistoryStatus
	out.Freshness = s.Freshness
	out.Attention = s.Snapshot.Attention
	if !s.LastActivity.IsZero() {
		out.LastActivity = timestamppb.New(s.LastActivity)
	}
	return out
}
func (h *ReadHandler) ListSessions(ctx context.Context, r *connect.Request[gulv2.ListSessionsRequest]) (*connect.Response[gulv2.ListSessionsResponse], error) {
	subject, err := h.access(ctx)
	if err != nil {
		return nil, err
	}
	limit := r.Msg.Limit
	if limit == 0 {
		limit = 100
	}
	if limit > 100 || len(r.Msg.BeforeSessionId) > 256 {
		return nil, readError(engine.ErrInvalid)
	}
	items, err := h.Engine.List(ctx, subject)
	if err != nil {
		return nil, readError(err)
	}
	out := &gulv2.ListSessionsResponse{}
	started := r.Msg.BeforeSessionId == ""
	for _, s := range items {
		if !started {
			if s.ID == r.Msg.BeforeSessionId {
				started = true
			}
			continue
		}
		if len(out.Sessions) == int(limit) {
			out.NextBeforeSessionId = out.Sessions[len(out.Sessions)-1].SessionId
			break
		}
		out.Sessions = append(out.Sessions, summary(s))
	}
	if !started {
		return nil, readError(engine.ErrInvalid)
	}
	return connect.NewResponse(out), nil
}
func (h *ReadHandler) GetSession(ctx context.Context, r *connect.Request[gulv2.GetSessionRequest]) (*connect.Response[gulv2.GetSessionResponse], error) {
	subject, err := h.access(ctx)
	if err != nil {
		return nil, err
	}
	if r.Msg.SessionId == "" || len(r.Msg.SessionId) > 256 {
		return nil, readError(engine.ErrInvalid)
	}
	s, err := h.Engine.Get(ctx, subject, r.Msg.SessionId)
	if err != nil {
		return nil, readError(err)
	}
	out := &gulv2.GetSessionResponse{Session: summary(s)}
	activities, err := h.Engine.Activity(ctx, subject, r.Msg.SessionId)
	if err != nil {
		return nil, readError(err)
	}
	for i := len(activities) - 1; i >= 0; i-- {
		a := activities[i]
		switch a.Kind {
		case "CommandStarted", "CommandCompleted", "WorkspaceChanges", "RuntimeErrorOccurred":
			out.Activity = append(out.Activity, &gulv2.SafeActivity{
				Cursor:       a.Cursor,
				Kind:         a.Kind,
				SafeCommand:  a.Command,
				ExitStatus:   a.ExitStatus,
				OccurredAt:   timestamppb.New(a.At),
				TurnId:       a.TurnID,
				ChangedPaths: a.Paths,
				PathCount:    a.PathCount,
				ErrorCode:    a.Code,
			})
		}
	}

	for _, c := range s.Snapshot.Cards {
		out.Cards = append(out.Cards, &gulv2.InteractionCard{InteractionId: c.ID, Kind: c.Kind, ProtectedInput: c.Protected})
	}
	return connect.NewResponse(out), nil
}
func (h *ReadHandler) GetDraft(ctx context.Context, r *connect.Request[gulv2.GetDraftRequest]) (*connect.Response[gulv2.GetDraftResponse], error) {
	subject, err := h.access(ctx)
	if err != nil {
		return nil, err
	}
	if r.Msg.SessionId == "" || len(r.Msg.SessionId) > 256 {
		return nil, readError(engine.ErrInvalid)
	}
	d, err := h.Engine.GetDraft(ctx, subject, r.Msg.SessionId)
	if err != nil {
		return nil, readError(err)
	}
	return connect.NewResponse(&gulv2.GetDraftResponse{Content: d.Content, Revision: d.Revision}), nil
}
func (h *ReadHandler) SaveDraft(ctx context.Context, r *connect.Request[gulv2.SaveDraftRequest]) (*connect.Response[gulv2.SaveDraftResponse], error) {
	subject, err := h.access(ctx)
	if err != nil {
		return nil, err
	}
	if r.Msg.SessionId == "" || len(r.Msg.SessionId) > 256 || len(r.Msg.Content) > gulv1.MaximumSubmitTextBytes {
		return nil, readError(engine.ErrInvalid)
	}
	d, err := h.Engine.SaveDraft(ctx, subject, r.Msg.SessionId, r.Msg.ExpectedRevision, r.Msg.Content)
	if err != nil {
		return nil, readError(err)
	}
	return connect.NewResponse(&gulv2.SaveDraftResponse{Content: d.Content, Revision: d.Revision, Conflict: d.Conflict}), nil
}
func (h *ReadHandler) UpdateSession(ctx context.Context, r *connect.Request[gulv2.UpdateSessionRequest]) (*connect.Response[gulv2.UpdateSessionResponse], error) {
	subject, err := h.access(ctx)
	if err != nil {
		return nil, err
	}
	if r.Msg.SessionId == "" || len(r.Msg.SessionId) > 256 || (r.Msg.Name == nil && r.Msg.Favorite == nil && r.Msg.Archived == nil) {
		return nil, readError(engine.ErrInvalid)
	}
	s, err := h.Engine.UpdateSession(ctx, subject, r.Msg.SessionId, engine.SessionPatch{
		Name:     r.Msg.Name,
		Favorite: r.Msg.Favorite,
		Archived: r.Msg.Archived,
	})
	if err != nil {
		return nil, readError(err)
	}
	return connect.NewResponse(&gulv2.UpdateSessionResponse{Session: summary(s)}), nil
}
func (h *ReadHandler) ListConversation(ctx context.Context, r *connect.Request[gulv2.ListConversationRequest]) (*connect.Response[gulv2.ListConversationResponse], error) {
	subject, err := h.access(ctx)
	if err != nil {
		return nil, err
	}
	limit := r.Msg.Limit
	if limit == 0 {
		limit = 50
	}
	if len(r.Msg.SessionId) > 256 || len(r.Msg.Before) > 20 || len(r.Msg.After) > 20 || limit > 100 {
		return nil, readError(engine.ErrInvalid)
	}
	page, err := h.Engine.Conversation(ctx, subject, r.Msg.SessionId, r.Msg.Before, r.Msg.After, int(limit))
	if err != nil {
		return nil, readError(err)
	}
	out := &gulv2.ListConversationResponse{Before: page.Before, After: page.After}
	for _, i := range page.Items {
		kind := gulv2.ConversationKind_CONVERSATION_KIND_USER
		if i.Kind == "assistant" {
			kind = gulv2.ConversationKind_CONVERSATION_KIND_ASSISTANT
		}
		v := &gulv2.ConversationItem{Cursor: i.Cursor, TurnId: i.TurnID, Kind: kind, Text: i.Text, OccurredAt: timestamppb.New(i.At)}
		if i.Artifact != nil {
			v.HasOriginal = true
			v.OriginalLength = i.Artifact.Length
			v.OriginalSha256 = i.Artifact.SHA256
		}
		out.Items = append(out.Items, v)
	}
	return connect.NewResponse(out), nil
}
func (h *ReadHandler) ReadOriginal(ctx context.Context, r *connect.Request[gulv2.ReadOriginalRequest]) (*connect.Response[gulv2.ReadOriginalResponse], error) {
	subject, err := h.access(ctx)
	if err != nil {
		return nil, err
	}
	if len(r.Msg.SessionId) > 256 || len(r.Msg.Cursor) > 20 {
		return nil, readError(engine.ErrInvalid)
	}
	data, err := h.Engine.Original(ctx, subject, r.Msg.SessionId, r.Msg.Cursor)
	if err != nil {
		return nil, readError(err)
	}
	sum := sha256.Sum256(data)
	return connect.NewResponse(&gulv2.ReadOriginalResponse{Data: data, ByteLength: uint64(len(data)), Sha256: hex.EncodeToString(sum[:])}), nil
}
func (h *ReadHandler) streamOwner(ctx context.Context, id string) (string, error) {
	if id == "" || len(id) > 128 || h.Boundary == nil {
		return "", readError(engine.ErrInvalid)
	}
	k, err := h.Boundary.productKey(ctx)
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(k[:]) + ":" + id, nil
}
func (h *ReadHandler) Focus(ctx context.Context, r *connect.Request[gulv2.FocusRequest]) (*connect.Response[gulv2.FocusResponse], error) {
	subject, err := h.access(ctx)
	if err != nil {
		return nil, err
	}
	owner, err := h.streamOwner(ctx, r.Msg.StreamId)
	if err != nil {
		return nil, err
	}
	if err = h.Engine.Focus(ctx, subject, owner, r.Msg.SessionIds, r.Msg.Visible); err != nil {
		return nil, readError(err)
	}
	return connect.NewResponse(&gulv2.FocusResponse{}), nil
}
func deltaKind(kind string) gulv2.DeltaKind {
	switch kind {
	case "summary":
		return gulv2.DeltaKind_DELTA_KIND_SUMMARY
	case "state":
		return gulv2.DeltaKind_DELTA_KIND_STATE
	case "conversation":
		return gulv2.DeltaKind_DELTA_KIND_CONVERSATION
	case "activity":
		return gulv2.DeltaKind_DELTA_KIND_ACTIVITY
	case "interaction":
		return gulv2.DeltaKind_DELTA_KIND_INTERACTION
	case "attempt":
		return gulv2.DeltaKind_DELTA_KIND_ATTEMPT
	case "health":
		return gulv2.DeltaKind_DELTA_KIND_HEALTH
	case "resync":
		return gulv2.DeltaKind_DELTA_KIND_RESYNC
	default:
		return gulv2.DeltaKind_DELTA_KIND_HEARTBEAT
	}
}
func (h *ReadHandler) Watch(ctx context.Context, r *connect.Request[gulv2.WatchRequest], stream *connect.ServerStream[gulv2.WatchResponse]) error {
	subject, err := h.access(ctx)
	if err != nil {
		return err
	}
	if _, err = h.streamOwner(ctx, r.Msg.StreamId); err != nil {
		return err
	}
	after := r.Msg.AfterSeq
	for {
		batch, err := h.Engine.Hub.Read(ctx, subject, after)
		if err != nil {
			return err
		}
		current, err := h.access(ctx)
		if err != nil {
			return err
		}
		if current != subject {
			return connect.NewError(connect.CodePermissionDenied, errors.New("event principal changed"))
		}
		for _, d := range batch {
			if err = stream.Send(&gulv2.WatchResponse{Sequence: d.Sequence, EntityVersion: d.Version, SessionId: d.SessionID, Kind: deltaKind(d.Kind), EmittedAt: timestamppb.New(d.At)}); err != nil {
				return err
			}
			after = d.Sequence
		}
	}
}
