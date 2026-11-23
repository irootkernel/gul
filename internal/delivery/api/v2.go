package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"

	"connectrpc.com/connect"
	gulv2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
	"github.com/rootkernel/gul/internal/app"
	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/provider"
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
func readError(err error) error {
	var staged *provider.ReadFailure
	if errors.As(err, &staged) {
		return stagedReadError(staged)
	}
	code := connect.CodeUnavailable
	kind := gulv2.ErrorCode_ERROR_CODE_SOURCE_UNAVAILABLE
	action := gulv2.ActionClass_ACTION_CLASS_REFRESH_SNAPSHOT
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
		kind = gulv2.ErrorCode_ERROR_CODE_INVALID_REQUEST
		action = gulv2.ActionClass_ACTION_CLASS_FIX_REQUEST
	}
	if errors.Is(err, engine.ErrConflict) || errors.Is(err, engine.ErrAttemptLocked) || errors.Is(err, provider.ErrResultReadReplaced) || errors.Is(err, provider.ErrSnapshotRace) {
		code = connect.CodeFailedPrecondition
		kind = gulv2.ErrorCode_ERROR_CODE_RUN_STATE_CONFLICT
		action = gulv2.ActionClass_ACTION_CLASS_REFRESH_SNAPSHOT
	}
	if errors.Is(err, engine.ErrResultUnavailable) {
		code = connect.CodeFailedPrecondition
		action = gulv2.ActionClass_ACTION_CLASS_OPERATOR_REPAIR
	}
	if errors.Is(err, engine.ErrSetupRequired) {
		code = connect.CodeFailedPrecondition
		kind = gulv2.ErrorCode_ERROR_CODE_WORKSPACE_NOT_PROVISIONED
		action = gulv2.ActionClass_ACTION_CLASS_OPERATOR_REPAIR
	}
	if errors.Is(err, engine.ErrProviderBlocked) {
		code = connect.CodeFailedPrecondition
		kind = gulv2.ErrorCode_ERROR_CODE_PROVIDER_BLOCKED
		action = gulv2.ActionClass_ACTION_CLASS_OPERATOR_REPAIR
	}
	out := connect.NewError(code, errors.New("session operation unavailable"))
	if detail, e := connect.NewErrorDetail(&gulv2.DomainError{Code: kind, Action: action, CreationPreflightRejected: errors.Is(err, engine.ErrCreationPreflight)}); e == nil {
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

func attemptStatusProto(state string) gulv2.AttemptStatus {
	switch state {
	case "pending":
		return gulv2.AttemptStatus_ATTEMPT_STATUS_PENDING
	case "unknown":
		return gulv2.AttemptStatus_ATTEMPT_STATUS_UNKNOWN
	case "accepted":
		return gulv2.AttemptStatus_ATTEMPT_STATUS_ACCEPTED
	case "rejected":
		return gulv2.AttemptStatus_ATTEMPT_STATUS_REJECTED
	case "retired":
		return gulv2.AttemptStatus_ATTEMPT_STATUS_RETIRED
	case "manual":
		return gulv2.AttemptStatus_ATTEMPT_STATUS_MANUAL
	default:
		return gulv2.AttemptStatus_ATTEMPT_STATUS_UNSPECIFIED
	}
}

func attemptSubstateProto(sub string) gulv2.AttemptSubstate {
	switch sub {
	case "none", "":
		return gulv2.AttemptSubstate_ATTEMPT_SUBSTATE_NONE
	case "retry_same_key":
		return gulv2.AttemptSubstate_ATTEMPT_SUBSTATE_RETRY_SAME_KEY
	case "recovery_needed":
		return gulv2.AttemptSubstate_ATTEMPT_SUBSTATE_RECOVERY_NEEDED
	case "not_accepted_retryable":
		return gulv2.AttemptSubstate_ATTEMPT_SUBSTATE_NOT_ACCEPTED_RETRYABLE
	default:
		return gulv2.AttemptSubstate_ATTEMPT_SUBSTATE_UNSPECIFIED
	}
}

func creationSummaryProto(c engine.CreationAttempt) *gulv2.CreationAttemptSummary {
	mode := gulv2.SessionMode_SESSION_MODE_UNKNOWN
	switch c.RequestedMode {
	case "read_only":
		mode = gulv2.SessionMode_SESSION_MODE_READ_ONLY
	case "can_edit":
		mode = gulv2.SessionMode_SESSION_MODE_CAN_EDIT
	}
	out := &gulv2.CreationAttemptSummary{
		ClientAttemptId:         c.ClientAttemptID,
		AttemptId:               c.AttemptID,
		WorkspaceId:             c.WorkspaceID,
		SessionId:               c.SessionID,
		Name:                    c.SessionName,
		Mode:                    mode,
		Model:                   c.ModelID,
		Effort:                  c.Effort,
		Status:                  attemptStatusProto(c.State),
		Substate:                attemptSubstateProto(c.Substate),
		RetryAllowed:            c.RetryAllowed,
		ReconcileAllowed:        c.ReconcileAllowed,
		ClosedWithoutAcceptance: c.ClosedWithoutAcceptance(),
		DiscardAllowed:          c.DiscardAllowed,
		RefusalCode:             c.RefusalCode,
		RefusalAction:           c.RefusalAction,
		InitialPrompt:           c.InitialPrompt,
		InitialInputUnavailable: c.InitialInputUnavailable,
		HolderRunId:             c.HolderRunID,
		HolderProfile:           c.HolderProfile,
	}
	if !c.UpdatedAt.IsZero() {
		out.UpdatedAt = timestamppb.New(c.UpdatedAt)
	}
	return out
}

func submitSummaryProto(s engine.SubmitAttempt) *gulv2.SubmitAttemptSummary {
	out := &gulv2.SubmitAttemptSummary{
		AttemptId:                s.AttemptID,
		ClientAttemptId:          s.ClientAttemptID,
		SessionId:                s.SessionID,
		ConsumedDraftRevision:    s.ConsumedDraftRevision,
		Status:                   attemptStatusProto(s.State),
		Substate:                 attemptSubstateProto(s.Substate),
		Locked:                   s.Locked,
		ReplayAllowed:            s.ReplayAllowed,
		OriginalScopeUnavailable: s.OriginalScopeUnavailable,
		DismissAllowed:           s.DismissAllowed,
		RefusalCode:              s.RefusalCode,
		RefusalAction:            s.RefusalAction,
		AcceptedTurnId:           s.AcceptedTurnID,
		HolderRunId:              s.HolderRunID,
		HolderProfile:            s.HolderProfile,
		Attachments:              draftAttachmentsProto(s.Attachments),
	}
	if !s.UpdatedAt.IsZero() {
		out.UpdatedAt = timestamppb.New(s.UpdatedAt)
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
	out.Closing = s.Snapshot.Closing
	out.InitialInputUnavailable = s.InitialInputUnavailable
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
		if creations, err := h.Engine.ListOpenCreations(ctx, subject); err == nil {
			for _, c := range creations {
				out.OpenCreations = append(out.OpenCreations, creationSummaryProto(c))
			}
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
	s, err := h.Engine.Get(ctx, subject, r.Msg.SessionId)
	if err != nil {
		return nil, readError(err)
	}
	attempts, openSubmit, err := h.Engine.ListSessionSubmitAttempts(ctx, subject, r.Msg.SessionId)
	if err != nil {
		return nil, readError(err)
	}
	out := &gulv2.GetSessionResponse{
		Session:        summary(s),
		SendEligible:   h.Engine.SendEligible(s, openSubmit),
		ActivitySource: h.Engine.ActivitySource(subject, r.Msg.SessionId),
	}
	if openSubmit != nil {
		out.OpenSubmit = submitSummaryProto(*openSubmit)
	}
	for _, a := range attempts {
		out.SubmitAttempts = append(out.SubmitAttempts, submitSummaryProto(a))
	}
	activities, err := h.Engine.Activity(ctx, subject, r.Msg.SessionId)
	if err != nil {
		return nil, readError(err)
	}
	for i := len(activities) - 1; i >= 0; i-- {
		a := activities[i]
		switch a.Kind {
		case "CommandStarted", "CommandCompleted", "WorkspaceChanges", "RuntimeErrorOccurred", "UsageReported", "TurnStateChanged":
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
				InputTokens:  a.InputTokens,
				OutputTokens: a.OutputTokens,
				TurnStatus:   a.TurnStatus,
			})
		}
	}

	for _, c := range s.Snapshot.Cards {
		out.Cards = append(out.Cards, &gulv2.InteractionCard{InteractionId: localOperatorRef(subject, r.Msg.SessionId, "interaction", c.ID), Kind: c.Kind, ProtectedInput: c.Protected})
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
	return connect.NewResponse(&gulv2.GetDraftResponse{
		Content:     d.Content,
		Revision:    d.Revision,
		Attachments: draftAttachmentsProto(d.Attachments),
	}), nil
}
func (h *ReadHandler) SaveDraft(ctx context.Context, r *connect.Request[gulv2.SaveDraftRequest]) (*connect.Response[gulv2.SaveDraftResponse], error) {
	subject, err := h.access(ctx)
	if err != nil {
		return nil, err
	}
	if r.Msg.SessionId == "" || len(r.Msg.SessionId) > 256 || len(r.Msg.Content) > gulv2.MaximumSubmitTextBytes || len(r.Msg.AttachmentIds) > 8 {
		return nil, readError(engine.ErrInvalid)
	}
	replaceAtts := r.Msg.ReplaceAttachments
	d, err := h.Engine.SaveDraftWithAttachments(ctx, subject, r.Msg.SessionId, r.Msg.ExpectedRevision, r.Msg.Content, r.Msg.AttachmentIds, replaceAtts)
	if err != nil {
		return nil, readError(err)
	}
	return connect.NewResponse(&gulv2.SaveDraftResponse{
		Content:     d.Content,
		Revision:    d.Revision,
		Conflict:    d.Conflict,
		Attachments: draftAttachmentsProto(d.Attachments),
	}), nil
}

func sessionCreationMode(mode gulv2.SessionMode) string {
	switch mode {
	case gulv2.SessionMode_SESSION_MODE_CAN_EDIT:
		return "can_edit"
	case gulv2.SessionMode_SESSION_MODE_READ_ONLY:
		return "read_only"
	default:
		return ""
	}
}

func (h *ReadHandler) GetCreationOptions(ctx context.Context, r *connect.Request[gulv2.GetCreationOptionsRequest]) (*connect.Response[gulv2.GetCreationOptionsResponse], error) {
	subject, err := h.access(ctx)
	if err != nil {
		return nil, err
	}
	mode := sessionCreationMode(r.Msg.Mode)
	if mode == "" || r.Msg.WorkspaceId == "" || len(r.Msg.WorkspaceId) > 256 {
		return nil, readError(engine.ErrInvalid)
	}
	if h.Settings == nil {
		return nil, readError(engine.ErrSetupRequired)
	}
	workspaces, err := h.Engine.ListWorkspaces(ctx, subject)
	if err != nil {
		return nil, readError(err)
	}
	for _, workspace := range workspaces {
		if workspace.ID != r.Msg.WorkspaceId {
			continue
		}
		options, err := h.Settings.CreationOptions(ctx, workspace.ProviderID, workspace.CanonicalRoot, mode)
		if err != nil {
			return nil, readError(engine.ErrSetupRequired)
		}
		out := &gulv2.GetCreationOptionsResponse{}
		for _, option := range options {
			out.Options = append(out.Options, &gulv2.CreationOption{Profile: option.Profile, Model: option.Model, Effort: option.Effort})
		}
		return connect.NewResponse(out), nil
	}
	return nil, readError(engine.ErrNotFound)
}

func (h *ReadHandler) CreateSession(ctx context.Context, r *connect.Request[gulv2.CreateSessionRequest]) (*connect.Response[gulv2.CreateSessionResponse], error) {
	subject, err := h.access(ctx)
	if err != nil {
		return nil, err
	}
	mode := sessionCreationMode(r.Msg.Mode)
	if mode == "" {
		return nil, readError(engine.ErrInvalid)
	}
	res, err := h.Engine.CreateSession(ctx, subject, engine.CreateSessionInput{
		WorkspaceID:     r.Msg.WorkspaceId,
		Name:            r.Msg.Name,
		Mode:            mode,
		Model:           r.Msg.Model,
		Effort:          r.Msg.Effort,
		ExpectedProfile: r.Msg.ExpectedProfile,
		InitialPrompt:   r.Msg.InitialPrompt,
		ClientAttemptID: r.Msg.ClientAttemptId,
	})
	if err != nil {
		return nil, readError(err)
	}
	out := &gulv2.CreateSessionResponse{
		Creation: creationSummaryProto(res.Creation),
	}
	if res.Session != nil {
		out.Session = summary(*res.Session)
	}
	if res.Draft != nil {
		out.Draft = &gulv2.GetDraftResponse{
			Content:     res.Draft.Content,
			Revision:    res.Draft.Revision,
			Attachments: draftAttachmentsProto(res.Draft.Attachments),
		}
	}
	if res.InitialSubmit != nil {
		out.InitialSubmit = submitSummaryProto(*res.InitialSubmit)
	}
	return connect.NewResponse(out), nil
}

func (h *ReadHandler) RecoverCreation(ctx context.Context, r *connect.Request[gulv2.RecoverCreationRequest]) (*connect.Response[gulv2.RecoverCreationResponse], error) {
	subject, err := h.access(ctx)
	if err != nil {
		return nil, err
	}
	var action string
	switch r.Msg.Action {
	case gulv2.CreationRecoveryAction_CREATION_RECOVERY_ACTION_CHECK_STATUS:
		action = "CHECK_STATUS"
	case gulv2.CreationRecoveryAction_CREATION_RECOVERY_ACTION_RETRY_SAME_KEY:
		action = "RETRY_SAME_KEY"
	case gulv2.CreationRecoveryAction_CREATION_RECOVERY_ACTION_DISCARD_REFUSED:
		action = "DISCARD_REFUSED"
	case gulv2.CreationRecoveryAction_CREATION_RECOVERY_ACTION_RECONCILE_START:
		action = "RECONCILE_START"
	default:
		return nil, readError(engine.ErrInvalid)
	}
	res, err := h.Engine.RecoverCreation(ctx, subject, r.Msg.ClientAttemptId, action)
	if err != nil {
		return nil, readError(err)
	}
	out := &gulv2.RecoverCreationResponse{
		Creation: creationSummaryProto(res.Creation),
	}
	if res.Session != nil {
		out.Session = summary(*res.Session)
	}
	if res.Draft != nil {
		out.Draft = &gulv2.GetDraftResponse{
			Content:     res.Draft.Content,
			Revision:    res.Draft.Revision,
			Attachments: draftAttachmentsProto(res.Draft.Attachments),
		}
	}
	return connect.NewResponse(out), nil
}

func (h *ReadHandler) Submit(ctx context.Context, r *connect.Request[gulv2.SubmitRequest]) (*connect.Response[gulv2.SubmitResponse], error) {
	subject, err := h.access(ctx)
	if err != nil {
		return nil, err
	}
	res, err := h.Engine.Submit(ctx, subject, r.Msg.SessionId, r.Msg.ConsumedDraftRevision, r.Msg.ClientAttemptId, r.Msg.Effort)
	if err != nil {
		return nil, readError(err)
	}
	return connect.NewResponse(&gulv2.SubmitResponse{
		Attempt: submitSummaryProto(res.Attempt),
		Draft: &gulv2.GetDraftResponse{
			Content:     res.Draft.Content,
			Revision:    res.Draft.Revision,
			Attachments: draftAttachmentsProto(res.Draft.Attachments),
		},
		Session: summary(res.Session),
	}), nil
}

func (h *ReadHandler) ResolveUnknownSubmit(ctx context.Context, r *connect.Request[gulv2.ResolveUnknownSubmitRequest]) (*connect.Response[gulv2.ResolveUnknownSubmitResponse], error) {
	subject, err := h.access(ctx)
	if err != nil {
		return nil, err
	}
	var action string
	switch r.Msg.Action {
	case gulv2.SubmitRecoveryAction_SUBMIT_RECOVERY_ACTION_CHECK_STATUS:
		action = "CHECK_STATUS"
	case gulv2.SubmitRecoveryAction_SUBMIT_RECOVERY_ACTION_REPLAY_EXACT:
		action = "REPLAY_EXACT"
	case gulv2.SubmitRecoveryAction_SUBMIT_RECOVERY_ACTION_DISMISS_REFUSED:
		action = "DISMISS_REFUSED"
	default:
		return nil, readError(engine.ErrInvalid)
	}
	res, err := h.Engine.ResolveUnknownSubmit(ctx, subject, r.Msg.SessionId, r.Msg.AttemptId, action)
	if err != nil {
		return nil, readError(err)
	}
	return connect.NewResponse(&gulv2.ResolveUnknownSubmitResponse{
		Attempt: submitSummaryProto(res.Attempt),
		Draft: &gulv2.GetDraftResponse{
			Content:     res.Draft.Content,
			Revision:    res.Draft.Revision,
			Attachments: draftAttachmentsProto(res.Draft.Attachments),
		},
		Session: summary(res.Session),
	}), nil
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
	if len(r.Msg.SessionId) > 256 || len(r.Msg.Before) > 20 || len(r.Msg.After) > 20 || len(r.Msg.Around) > 20 || limit > 100 {
		return nil, readError(engine.ErrInvalid)
	}
	filterKind := ""
	switch r.Msg.FilterKind {
	case gulv2.ConversationKind_CONVERSATION_KIND_UNSPECIFIED:
	case gulv2.ConversationKind_CONVERSATION_KIND_USER:
		filterKind = "user"
	case gulv2.ConversationKind_CONVERSATION_KIND_ASSISTANT:
		filterKind = "assistant"
	default:
		return nil, readError(engine.ErrInvalid)
	}
	page, err := h.Engine.ConversationQuery(ctx, subject, r.Msg.SessionId, engine.ConversationQuery{
		Before: r.Msg.Before,
		After:  r.Msg.After,
		Around: r.Msg.Around,
		Kind:   filterKind,
		Limit:  int(limit),
	})
	if err != nil {
		return nil, readError(err)
	}
	out := &gulv2.ListConversationResponse{Before: page.Before, After: page.After, RetainedWhileUnavailable: page.RetainedWhileUnavailable}
	for _, i := range page.Items {
		kind := gulv2.ConversationKind_CONVERSATION_KIND_USER
		if i.Kind == "assistant" {
			kind = gulv2.ConversationKind_CONVERSATION_KIND_ASSISTANT
		}
		v := &gulv2.ConversationItem{Cursor: i.Cursor, TurnId: i.TurnID, Kind: kind, Text: i.Text, OccurredAt: timestamppb.New(i.At), PromptOrdinal: i.PromptOrdinal}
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
	case "state", "action":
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
