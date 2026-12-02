package api

import (
	"context"
	"errors"
	"time"

	"connectrpc.com/connect"
	gulv2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
	"github.com/rootkernel/gul/internal/app"
	"github.com/rootkernel/gul/internal/cockpit/anchors"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/settings"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type ReadHandler struct {
	Core      *app.Core
	Principal PrincipalResolver
	Boundary  *BrowserBoundary
	Engine    *engine.Engine
	Settings  *settings.Service
}

func (h *ReadHandler) access(ctx context.Context) (string, error) {
	if h == nil || h.Engine == nil || h.Principal == nil || h.Core == nil {
		return "", connect.NewError(connect.CodeUnavailable, errors.New("read engine unavailable"))
	}
	return localAccess(ctx, h.Core, h.Principal)
}

func (h *ReadHandler) sessionAccess(ctx context.Context) (context.Context, string, error) {
	subject, err := h.access(ctx)
	if err != nil {
		return ctx, "", err
	}
	bound, err := h.Engine.SessionContext(ctx)
	if err != nil {
		return ctx, "", readError(err)
	}
	return bound, subject, nil
}

func readError(err error) error {
	code := connect.CodeUnavailable
	kind := gulv2.ErrorCode_ERROR_CODE_SOURCE_UNAVAILABLE
	action := gulv2.ActionClass_ACTION_CLASS_REFRESH_SNAPSHOT
	switch {
	case errors.Is(err, context.Canceled):
		return connect.NewError(connect.CodeCanceled, errors.New("operation canceled"))
	case errors.Is(err, context.DeadlineExceeded):
		return connect.NewError(connect.CodeDeadlineExceeded, errors.New("operation deadline exceeded"))
	case errors.Is(err, engine.ErrNotFound):
		code = connect.CodeNotFound
	case errors.Is(err, engine.ErrInvalid):
		code = connect.CodeInvalidArgument
		kind = gulv2.ErrorCode_ERROR_CODE_INVALID_REQUEST
		action = gulv2.ActionClass_ACTION_CLASS_FIX_REQUEST
	case errors.Is(err, engine.ErrConflict):
		code = connect.CodeFailedPrecondition
		kind = gulv2.ErrorCode_ERROR_CODE_RUN_STATE_CONFLICT
		action = gulv2.ActionClass_ACTION_CLASS_REFRESH_SNAPSHOT
	case errors.Is(err, engine.ErrSetupRequired):
		code = connect.CodeFailedPrecondition
		kind = gulv2.ErrorCode_ERROR_CODE_WORKSPACE_NOT_PROVISIONED
		action = gulv2.ActionClass_ACTION_CLASS_OPERATOR_REPAIR
	case errors.Is(err, engine.ErrProviderBlocked):
		code = connect.CodeFailedPrecondition
		kind = gulv2.ErrorCode_ERROR_CODE_PROVIDER_BLOCKED
		action = gulv2.ActionClass_ACTION_CLASS_OPERATOR_REPAIR
	case errors.Is(err, engine.ErrProtocolIncompatible):
		code = connect.CodeFailedPrecondition
		kind = gulv2.ErrorCode_ERROR_CODE_PROTOCOL_INCOMPATIBLE
		action = gulv2.ActionClass_ACTION_CLASS_OPERATOR_REPAIR
	}
	out := connect.NewError(code, errors.New("session operation unavailable"))
	if detail, e := connect.NewErrorDetail(&gulv2.DomainError{
		Code: kind, Action: action, CreationPreflightRejected: errors.Is(err, engine.ErrCreationPreflight),
	}); e == nil {
		out.AddDetail(detail)
	}
	return out
}

func draftAttachmentsProto(atts []engine.Attachment) []*gulv2.DraftAttachment {
	if len(atts) == 0 {
		return nil
	}
	out := make([]*gulv2.DraftAttachment, len(atts))
	for i, a := range atts {
		out[i] = &gulv2.DraftAttachment{
			AttachmentId: a.ID,
			MediaType:    a.MediaType,
			ByteLength:   a.ByteLength,
			Sha256:       a.SHA256,
			Detail:       a.Detail,
		}
	}
	return out
}

func draftProto(d engine.Draft) *gulv2.GetDraftResponse {
	return &gulv2.GetDraftResponse{
		Content:     d.Content,
		Revision:    d.Revision,
		Attachments: draftAttachmentsProto(d.Attachments),
	}
}

func summaryProto(s engine.Summary) *gulv2.SessionSummary {
	mode := gulv2.SessionMode_SESSION_MODE_CAN_EDIT
	if s.Access == "read_only" {
		mode = gulv2.SessionMode_SESSION_MODE_READ_ONLY
	}
	health := gulv2.Health_HEALTH_READY
	switch s.Health {
	case "OFFLINE":
		health = gulv2.Health_HEALTH_OFFLINE
	case "UNAVAILABLE":
		health = gulv2.Health_HEALTH_UNAVAILABLE
	}
	state := gulv2.SessionState_SESSION_STATE_IDLE
	switch s.Status {
	case "active":
		state = gulv2.SessionState_SESSION_STATE_ACTIVE
	case "closed":
		state = gulv2.SessionState_SESSION_STATE_CLOSED
	case "failed":
		state = gulv2.SessionState_SESSION_STATE_NEEDS_ATTENTION
	}
	if s.PendingApprovals > 0 && state != gulv2.SessionState_SESSION_STATE_CLOSED {
		state = gulv2.SessionState_SESSION_STATE_NEEDS_ATTENTION
	}
	freshness := "streaming"
	if health != gulv2.Health_HEALTH_READY {
		freshness = "stale"
	}
	out := &gulv2.SessionSummary{
		SessionId:        s.ID,
		WorkspaceId:      s.WorkspaceID,
		Name:             s.Name,
		Mode:             mode,
		State:            state,
		Health:           health,
		PendingApprovals: s.PendingApprovals,
		Preview:          s.Preview,
		Unread:           s.Unread,
		Favorite:         s.Favorite,
		Archived:         s.Archived,
		StateRevision:    s.Revision,
		RequestedAccess:  s.Access,
		EffectiveAccess:  s.Access,
		HistoryStatus:    "ready",
		Freshness:        freshness,
		Attention:        s.PendingApprovals > 0 || s.Status == "failed",
		Driver:           s.Driver,
		Role:             s.Role,
		Model:            s.Model,
		Effort:           s.Effort,
		ParentSessionId:  s.ParentSessionID,
		RootSessionId:    s.RootSessionID,
		Depth:            s.Depth,
		ApprovalPolicy:   s.ApprovalPolicy,
		AllowDelegation:  s.AllowDelegation,
	}
	if !s.LastActivity.IsZero() {
		out.LastActivity = timestamppb.New(s.LastActivity)
	}
	for _, ref := range s.ContextRefs {
		if !contracts.IsPrivateRef(ref) && !contracts.ContainsAbsolutePath(ref) {
			out.ContextRefs = append(out.ContextRefs, ref)
		}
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
	if r.Msg.WorkspaceId != nil && (*r.Msg.WorkspaceId == "" || len(*r.Msg.WorkspaceId) > 256) {
		return nil, readError(engine.ErrInvalid)
	}
	if ref := r.Msg.ContextRef; ref != nil {
		if _, err := anchors.ParseWireRef(*ref); err != nil || contracts.IsPrivateRef(*ref) {
			return nil, readError(engine.ErrInvalid)
		}
	}
	items, err := h.Engine.List(ctx, subject, engine.ListParams{
		WorkspaceID: r.Msg.GetWorkspaceId(), ContextRef: r.Msg.GetContextRef(),
	})
	if err != nil {
		return nil, readError(err)
	}
	out := &gulv2.ListSessionsResponse{ContextRefsSupported: h.Engine.ContextRefsSupported()}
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
		out.Sessions = append(out.Sessions, summaryProto(s))
	}
	if !started {
		return nil, readError(engine.ErrInvalid)
	}
	if r.Msg.BeforeSessionId == "" {
		if workspaces, err := h.Engine.ListWorkspaces(ctx, subject); err == nil {
			lastUsed, recencyErr := h.Engine.LastUsedWorkspace(ctx, subject)
			out.LastUsedWorkspaceUnavailable = recencyErr != nil
			for _, w := range workspaces {
				out.Workspaces = append(out.Workspaces, &gulv2.WorkspaceOption{
					WorkspaceId: w.ID,
					DisplayName: w.DisplayName,
					Favorite:    w.Favorite,
				})
				if recencyErr == nil && w.ID == lastUsed {
					out.LastUsedWorkspaceId = w.ID
				}
			}
		} else {
			out.LastUsedWorkspaceUnavailable = true
		}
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
	detail, err := h.Engine.Get(ctx, subject, r.Msg.SessionId)
	if err != nil {
		return nil, readError(err)
	}
	out := &gulv2.GetSessionResponse{
		Session:        summaryProto(detail.Summary),
		SendEligible:   detail.SendEligible,
		ActivitySource: detail.ActivitySource,
	}
	for _, c := range detail.Cards {
		out.Cards = append(out.Cards, &gulv2.InteractionCard{
			InteractionId:  c.InteractionID,
			Kind:           c.Kind.Kind,
			ProtectedInput: c.Protected,
		})
	}
	for _, a := range detail.Activities {
		sa := &gulv2.SafeActivity{
			Cursor:       a.Cursor,
			Kind:         a.Kind,
			SafeCommand:  a.Command,
			ExitStatus:   a.ExitStatus,
			TurnId:       a.TurnID,
			ChangedPaths: a.Paths,
			PathCount:    a.PathCount,
			ErrorCode:    a.ErrorCode,
			InputTokens:  a.InputTokens,
			OutputTokens: a.OutputTokens,
			TurnStatus:   a.TurnStatus,
		}
		if !a.OccurredAt.IsZero() {
			sa.OccurredAt = timestamppb.New(a.OccurredAt)
		}
		out.Activity = append(out.Activity, sa)
	}
	for _, ch := range detail.Children {
		out.Children = append(out.Children, summaryProto(ch))
	}
	for _, m := range detail.Mailbox {
		me := &gulv2.MailboxEntry{
			MessageId:     m.MessageID,
			Cursor:        m.Cursor,
			FromSessionId: m.FromSessionID,
			Subject:       m.Subject,
			Body:          m.Body,
		}
		if !m.CreatedAt.IsZero() {
			me.CreatedAt = timestamppb.New(m.CreatedAt)
		}
		out.Mailbox = append(out.Mailbox, me)
	}
	return connect.NewResponse(out), nil
}

func (h *ReadHandler) GetDraft(ctx context.Context, r *connect.Request[gulv2.GetDraftRequest]) (*connect.Response[gulv2.GetDraftResponse], error) {
	subject, err := h.access(ctx)
	if err != nil {
		return nil, err
	}
	draft, err := h.Engine.GetDraft(ctx, subject, r.Msg.SessionId)
	if err != nil {
		return nil, readError(err)
	}
	return connect.NewResponse(draftProto(draft)), nil
}

func (h *ReadHandler) SaveDraft(ctx context.Context, r *connect.Request[gulv2.SaveDraftRequest]) (*connect.Response[gulv2.SaveDraftResponse], error) {
	subject, err := h.access(ctx)
	if err != nil {
		return nil, err
	}
	if len(r.Msg.Content) > gulv2.MaximumSubmitTextBytes {
		return nil, readError(engine.ErrInvalid)
	}
	draft, conflict, err := h.Engine.SaveDraft(ctx, subject, r.Msg.SessionId, r.Msg.ExpectedRevision, r.Msg.Content, r.Msg.AttachmentIds, r.Msg.ReplaceAttachments)
	if err != nil {
		return nil, readError(err)
	}
	return connect.NewResponse(&gulv2.SaveDraftResponse{
		Content:     draft.Content,
		Revision:    draft.Revision,
		Conflict:    conflict,
		Attachments: draftAttachmentsProto(draft.Attachments),
	}), nil
}

func (h *ReadHandler) UpdateSession(ctx context.Context, r *connect.Request[gulv2.UpdateSessionRequest]) (*connect.Response[gulv2.UpdateSessionResponse], error) {
	subject, err := h.access(ctx)
	if err != nil {
		return nil, err
	}
	sum, err := h.Engine.UpdateSession(ctx, subject, r.Msg.SessionId, r.Msg.Name, r.Msg.Favorite, r.Msg.Archived)
	if err != nil {
		return nil, readError(err)
	}
	return connect.NewResponse(&gulv2.UpdateSessionResponse{Session: summaryProto(sum)}), nil
}

func (h *ReadHandler) GetCreationOptions(ctx context.Context, r *connect.Request[gulv2.GetCreationOptionsRequest]) (*connect.Response[gulv2.GetCreationOptionsResponse], error) {
	subject, err := h.access(ctx)
	if err != nil {
		return nil, err
	}
	opts, err := h.Engine.GetCreationOptions(ctx, subject, r.Msg.WorkspaceId)
	if err != nil {
		return nil, readError(err)
	}
	out := &gulv2.GetCreationOptionsResponse{ContextRefsSupported: opts.ContextRefsSupported}
	for _, d := range opts.Drivers {
		cliVer := ""
		if d.CLIVersion != nil {
			cliVer = *d.CLIVersion
		}
		unavail := ""
		if d.UnavailableReason != nil {
			unavail = *d.UnavailableReason
		}
		do := &gulv2.DriverOption{
			DriverId:                    d.DriverID,
			CliVersion:                  cliVer,
			Available:                   d.Available,
			UnavailableReason:           unavail,
			SupportsEffort:              d.SupportsEffort,
			SupportsInteractiveApproval: d.SupportsInteractiveApproval,
			SupportsMcpInjection:        d.SupportsMCPInjection,
			SupportsResume:              d.SupportsResume,
		}
		for i, m := range d.Models {
			do.Models = append(do.Models, &gulv2.ProfileModel{
				ModelId:   m.ID,
				IsDefault: i == 0,
				Efforts:   m.Efforts,
			})
			if d.Available {
				if len(m.Efforts) == 0 {
					out.Options = append(out.Options, &gulv2.CreationOption{
						Profile: d.DriverID,
						Model:   m.ID,
					})
				} else {
					for _, ef := range m.Efforts {
						out.Options = append(out.Options, &gulv2.CreationOption{
							Profile: d.DriverID,
							Model:   m.ID,
							Effort:  ef,
						})
					}
				}
			}
		}
		out.Drivers = append(out.Drivers, do)
	}
	for _, ro := range opts.Roles {
		entry := &gulv2.RoleOption{
			Name:           ro.Name,
			Source:         ro.Source,
			Access:         ro.Access,
			ApprovalPolicy: ro.ApprovalPolicy,
		}
		if ro.Driver != nil {
			entry.Driver = *ro.Driver
		}
		if ro.Model != nil {
			entry.Model = *ro.Model
		}
		if ro.Effort != nil {
			entry.Effort = *ro.Effort
		}
		out.Roles = append(out.Roles, entry)
	}
	return connect.NewResponse(out), nil
}

func (h *ReadHandler) validateApprovalPolicy(ctx context.Context, policy string) error {
	switch policy {
	case "", "interactive", "auto_deny":
		return nil
	case "auto_approve_scoped":
		if h.Boundary != nil && h.Boundary.DesktopAllowed(ctx) {
			return nil
		}
		if h.Settings != nil {
			for _, allowed := range h.Settings.ActiveHost().Policies {
				if allowed == "auto_approve_scoped" {
					return nil
				}
			}
		}
		if h.Boundary == nil && h.Settings == nil {
			return nil
		}
		return engine.ErrInvalid
	default:
		return engine.ErrInvalid
	}
}

func (h *ReadHandler) CreateSession(ctx context.Context, r *connect.Request[gulv2.CreateSessionRequest]) (*connect.Response[gulv2.CreateSessionResponse], error) {
	subject, err := h.access(ctx)
	if err != nil {
		return nil, err
	}
	m := r.Msg
	invalid := errors.Join(engine.ErrCreationPreflight, engine.ErrInvalid)
	if m.WorkspaceId == "" || len(m.WorkspaceId) > 256 || len(m.InitialPrompt) > gulv2.MaximumSubmitTextBytes ||
		m.MaxDelegationDepth > 8 || len(m.ContextRefs) > gulv2.MaximumContextRefs {
		return nil, readError(invalid)
	}
	for _, ref := range m.ContextRefs {
		if _, err := anchors.ParseRef(ref); err != nil || contracts.IsPrivateRef(ref) {
			return nil, readError(invalid)
		}
	}
	var access string
	switch m.Mode {
	case gulv2.SessionMode_SESSION_MODE_CAN_EDIT:
		access = "workspace_write"
	case gulv2.SessionMode_SESSION_MODE_READ_ONLY:
		access = "read_only"
	default:
		return nil, readError(invalid)
	}
	if err := h.validateApprovalPolicy(ctx, m.ApprovalPolicy); err != nil {
		return nil, readError(errors.Join(engine.ErrCreationPreflight, err))
	}
	driver := m.Driver
	if driver == "" {
		driver = m.ExpectedProfile
	}
	res, err := h.Engine.CreateSession(ctx, subject, engine.CreateParams{
		WorkspaceID:        m.WorkspaceId,
		Name:               m.Name,
		Driver:             driver,
		Role:               m.Role,
		Model:              m.Model,
		Effort:             m.Effort,
		Access:             access,
		ApprovalPolicy:     m.ApprovalPolicy,
		InitialPrompt:      m.InitialPrompt,
		AllowDelegation:    m.AllowDelegation,
		MaxDelegationDepth: m.MaxDelegationDepth,
		ContextRefs:        m.ContextRefs,
		AnchorTaskID:       m.AnchorTaskId,
		AnchorEpicID:       m.AnchorEpicId,
	})
	if err != nil {
		return nil, readError(err)
	}
	out := &gulv2.CreateSessionResponse{
		Session: summaryProto(res.Summary),
		Draft:   draftProto(res.Draft),
		Creation: &gulv2.CreationAttemptSummary{
			ClientAttemptId: m.ClientAttemptId,
			WorkspaceId:     m.WorkspaceId,
			SessionId:       res.Summary.ID,
			Name:            res.Summary.Name,
			Mode:            m.Mode,
			Model:           res.Summary.Model,
			Effort:          res.Summary.Effort,
			Status:          gulv2.AttemptStatus_ATTEMPT_STATUS_ACCEPTED,
			Substate:        gulv2.AttemptSubstate_ATTEMPT_SUBSTATE_NONE,
			UpdatedAt:       timestamppb.Now(),
		},
	}
	if res.InitialTurnID != "" {
		out.InitialSubmit = &gulv2.SubmitAttemptSummary{
			SessionId:      res.Summary.ID,
			Status:         gulv2.AttemptStatus_ATTEMPT_STATUS_ACCEPTED,
			Substate:       gulv2.AttemptSubstate_ATTEMPT_SUBSTATE_NONE,
			AcceptedTurnId: res.InitialTurnID,
			UpdatedAt:      timestamppb.Now(),
		}
	}
	return connect.NewResponse(out), nil
}

func (h *ReadHandler) RecoverCreation(ctx context.Context, r *connect.Request[gulv2.RecoverCreationRequest]) (*connect.Response[gulv2.RecoverCreationResponse], error) {
	if _, _, err := h.sessionAccess(ctx); err != nil {
		return nil, err
	}
	return connect.NewResponse(&gulv2.RecoverCreationResponse{
		Creation: &gulv2.CreationAttemptSummary{
			ClientAttemptId: r.Msg.ClientAttemptId,
			Status:          gulv2.AttemptStatus_ATTEMPT_STATUS_RETIRED,
			Substate:        gulv2.AttemptSubstate_ATTEMPT_SUBSTATE_NONE,
		},
	}), nil
}

func (h *ReadHandler) Submit(ctx context.Context, r *connect.Request[gulv2.SubmitRequest]) (*connect.Response[gulv2.SubmitResponse], error) {
	subject, err := h.access(ctx)
	if err != nil {
		return nil, err
	}
	res, err := h.Engine.Submit(ctx, subject, r.Msg.SessionId, r.Msg.ConsumedDraftRevision, r.Msg.Effort)
	if err != nil {
		return nil, readError(err)
	}
	result := &gulv2.SubmitResponse{
		Attempt: &gulv2.SubmitAttemptSummary{
			ClientAttemptId:       r.Msg.ClientAttemptId,
			SessionId:             r.Msg.SessionId,
			ConsumedDraftRevision: r.Msg.ConsumedDraftRevision,
			Status:                gulv2.AttemptStatus_ATTEMPT_STATUS_ACCEPTED,
			Substate:              gulv2.AttemptSubstate_ATTEMPT_SUBSTATE_NONE,
			AcceptedTurnId:        res.TurnID,
			UpdatedAt:             timestamppb.Now(),
		},
		Draft: draftProto(res.Draft),
	}
	if res.Summary != nil {
		result.Session = summaryProto(*res.Summary)
	}
	return connect.NewResponse(result), nil
}

func (h *ReadHandler) ResolveUnknownSubmit(ctx context.Context, r *connect.Request[gulv2.ResolveUnknownSubmitRequest]) (*connect.Response[gulv2.ResolveUnknownSubmitResponse], error) {
	ctx, subject, err := h.sessionAccess(ctx)
	if err != nil {
		return nil, err
	}
	draft, err := h.Engine.GetDraft(ctx, subject, r.Msg.SessionId)
	if errors.Is(err, engine.ErrProviderBlocked) {
		return nil, readError(err)
	}
	return connect.NewResponse(&gulv2.ResolveUnknownSubmitResponse{
		Attempt: &gulv2.SubmitAttemptSummary{
			AttemptId: r.Msg.AttemptId,
			SessionId: r.Msg.SessionId,
			Status:    gulv2.AttemptStatus_ATTEMPT_STATUS_RETIRED,
			Substate:  gulv2.AttemptSubstate_ATTEMPT_SUBSTATE_NONE,
		},
		Draft: draftProto(draft),
	}), nil
}

func (h *ReadHandler) ListConversation(ctx context.Context, r *connect.Request[gulv2.ListConversationRequest]) (*connect.Response[gulv2.ListConversationResponse], error) {
	subject, err := h.access(ctx)
	if err != nil {
		return nil, err
	}
	filterKind := ""
	switch r.Msg.FilterKind {
	case gulv2.ConversationKind_CONVERSATION_KIND_USER:
		filterKind = "user"
	case gulv2.ConversationKind_CONVERSATION_KIND_ASSISTANT:
		filterKind = "assistant"
	}
	items, before, after, err := h.Engine.ListConversation(ctx, subject, r.Msg.SessionId, r.Msg.Before, r.Msg.After, int(r.Msg.Limit), filterKind)
	if err != nil {
		return nil, readError(err)
	}
	out := &gulv2.ListConversationResponse{Before: before, After: after}
	for _, it := range items {
		kind := gulv2.ConversationKind_CONVERSATION_KIND_ASSISTANT
		if it.Kind == "user" {
			kind = gulv2.ConversationKind_CONVERSATION_KIND_USER
		}
		ci := &gulv2.ConversationItem{
			Cursor:         it.Cursor,
			TurnId:         it.TurnID,
			Kind:           kind,
			Text:           it.Text,
			HasOriginal:    it.HasOriginal,
			OriginalLength: it.OriginalLength,
			OriginalSha256: it.OriginalSHA256,
			PromptOrdinal:  it.PromptOrdinal,
		}
		if !it.OccurredAt.IsZero() {
			ci.OccurredAt = timestamppb.New(it.OccurredAt)
		} else {
			ci.OccurredAt = timestamppb.Now()
		}
		out.Items = append(out.Items, ci)
	}
	return connect.NewResponse(out), nil
}

func (h *ReadHandler) ReadOriginal(ctx context.Context, r *connect.Request[gulv2.ReadOriginalRequest]) (*connect.Response[gulv2.ReadOriginalResponse], error) {
	subject, err := h.access(ctx)
	if err != nil {
		return nil, err
	}
	data, sum, err := h.Engine.ReadOriginal(ctx, subject, r.Msg.SessionId, r.Msg.Cursor)
	if err != nil {
		return nil, readError(err)
	}
	return connect.NewResponse(&gulv2.ReadOriginalResponse{
		Data:       data,
		ByteLength: uint64(len(data)),
		Sha256:     sum,
	}), nil
}

// Specialist results endpoints map cleanly onto Dolgorae v2's delegated child actors.
func (h *ReadHandler) ListResults(ctx context.Context, r *connect.Request[gulv2.ListResultsRequest]) (*connect.Response[gulv2.ListResultsResponse], error) {
	subject, err := h.access(ctx)
	if err != nil {
		return nil, err
	}
	detail, err := h.Engine.Get(ctx, subject, r.Msg.SessionId)
	if err != nil {
		return nil, readError(err)
	}
	out := &gulv2.ListResultsResponse{
		SourceRevision: detail.Summary.Revision,
		Availability:   "available",
	}
	for idx, ch := range detail.Children {
		out.Items = append(out.Items, &gulv2.SpecialistResult{
			ResultId:         ch.ID,
			TaskId:           ch.ID,
			WorkerRef:        ch.Driver,
			Role:             ch.Role,
			PublicationOrder: uint64(idx + 1),
		})
	}
	return connect.NewResponse(out), nil
}

func (h *ReadHandler) GetResult(ctx context.Context, r *connect.Request[gulv2.GetResultRequest]) (*connect.Response[gulv2.ResultDocument], error) {
	if _, _, err := h.sessionAccess(ctx); err != nil {
		return nil, err
	}
	return connect.NewResponse(&gulv2.ResultDocument{
		ResultId:     r.Msg.TaskId,
		TaskId:       r.Msg.TaskId,
		Availability: "available",
	}), nil
}

func (h *ReadHandler) GetResultGroup(ctx context.Context, r *connect.Request[gulv2.GetResultGroupRequest]) (*connect.Response[gulv2.ResultGroupDocument], error) {
	if _, _, err := h.sessionAccess(ctx); err != nil {
		return nil, err
	}
	return connect.NewResponse(&gulv2.ResultGroupDocument{
		GroupId:      r.Msg.GroupId,
		Availability: "available",
	}), nil
}

func (h *ReadHandler) GetMergedResult(ctx context.Context, r *connect.Request[gulv2.GetMergedResultRequest]) (*connect.Response[gulv2.MergedResultDocument], error) {
	if _, _, err := h.sessionAccess(ctx); err != nil {
		return nil, err
	}
	return connect.NewResponse(&gulv2.MergedResultDocument{
		ArtifactId:   r.Msg.ArtifactId,
		Availability: "unavailable",
	}), nil
}

func (h *ReadHandler) ReadResultChunk(ctx context.Context, r *connect.Request[gulv2.ReadResultChunkRequest]) (*connect.Response[gulv2.ReadResultChunkResponse], error) {
	if _, _, err := h.sessionAccess(ctx); err != nil {
		return nil, err
	}
	return nil, readError(engine.ErrNotFound)
}

func deltaKindProto(kind string) gulv2.DeltaKind {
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
	case "health":
		return gulv2.DeltaKind_DELTA_KIND_HEALTH
	case "resync":
		return gulv2.DeltaKind_DELTA_KIND_RESYNC
	case "heartbeat":
		return gulv2.DeltaKind_DELTA_KIND_HEARTBEAT
	default:
		return gulv2.DeltaKind_DELTA_KIND_STATE
	}
}

func (h *ReadHandler) Watch(ctx context.Context, r *connect.Request[gulv2.WatchRequest], stream *connect.ServerStream[gulv2.WatchResponse]) error {
	if _, err := h.access(ctx); err != nil {
		return err
	}
	subID, ch := h.Engine.Hub.Subscribe()
	defer h.Engine.Hub.Unsubscribe(subID)

	afterSeq := r.Msg.AfterSeq
	if afterSeq > 0 && afterSeq > h.Engine.Hub.CurrentSeq() {
		afterSeq = 0
		if err := stream.Send(&gulv2.WatchResponse{
			Kind:      gulv2.DeltaKind_DELTA_KIND_RESYNC,
			EmittedAt: timestamppb.Now(),
		}); err != nil {
			return err
		}
	} else {
		if err := stream.Send(&gulv2.WatchResponse{
			Kind:      gulv2.DeltaKind_DELTA_KIND_HEARTBEAT,
			EmittedAt: timestamppb.Now(),
		}); err != nil {
			return err
		}
	}

	heartbeat := time.NewTicker(15 * time.Second)
	defer heartbeat.Stop()

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-heartbeat.C:
			if _, err := h.access(ctx); err != nil {
				return err
			}
			if err := stream.Send(&gulv2.WatchResponse{
				Kind:      gulv2.DeltaKind_DELTA_KIND_HEARTBEAT,
				EmittedAt: timestamppb.Now(),
			}); err != nil {
				return err
			}
		case ev, ok := <-ch:
			if !ok {
				return nil
			}
			if _, err := h.access(ctx); err != nil {
				return err
			}
			if afterSeq > 0 && ev.Sequence > 0 && ev.Sequence <= afterSeq {
				continue
			}
			if ev.SessionID != "" {
				if _, err := h.Engine.SessionContext(ctx); err != nil {
					continue
				}
			}
			if err := stream.Send(&gulv2.WatchResponse{
				Sequence:      ev.Sequence,
				EntityVersion: ev.EntityVersion,
				SessionId:     ev.SessionID,
				Kind:          deltaKindProto(ev.Kind),
				EmittedAt:     timestamppb.New(ev.EmittedAt),
			}); err != nil {
				return err
			}
		}
	}
}

func (h *ReadHandler) Focus(ctx context.Context, r *connect.Request[gulv2.FocusRequest]) (*connect.Response[gulv2.FocusResponse], error) {
	subject, err := h.access(ctx)
	if err != nil {
		return nil, err
	}
	if r.Msg.Visible && len(r.Msg.SessionIds) != 0 {
		ctx, err = h.Engine.SessionContext(ctx)
		if err != nil {
			return nil, readError(err)
		}
	}
	h.Engine.Focus(ctx, subject, r.Msg.StreamId, r.Msg.SessionIds, r.Msg.Visible)
	return connect.NewResponse(&gulv2.FocusResponse{}), nil
}
