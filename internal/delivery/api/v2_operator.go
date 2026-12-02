package api

import (
	"context"
	"encoding/json"
	"errors"

	"connectrpc.com/connect"
	v2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
	"github.com/rootkernel/gul/internal/dolgoraev2"
	"github.com/rootkernel/gul/internal/engine"
)

func exactPermissionSetMatch(requested, granted []string) bool {
	if len(requested) == 0 || len(granted) == 0 {
		return false
	}
	reqSet := make(map[string]bool, len(requested))
	for _, p := range requested {
		reqSet[p] = true
	}
	grantSet := make(map[string]bool, len(granted))
	for _, p := range granted {
		if !reqSet[p] {
			return false
		}
		grantSet[p] = true
	}
	return len(grantSet) == len(reqSet)
}

func derefStr(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func mapInteractionKind(kind string) v2.InteractionKind {
	switch kind {
	case "command_approval":
		return v2.InteractionKind_INTERACTION_KIND_COMMAND
	case "file_change_approval":
		return v2.InteractionKind_INTERACTION_KIND_FILE
	case "user_question":
		return v2.InteractionKind_INTERACTION_KIND_INPUT
	case "permission_request":
		return v2.InteractionKind_INTERACTION_KIND_PERMISSION
	case "mcp_elicitation":
		return v2.InteractionKind_INTERACTION_KIND_MCP
	default:
		return v2.InteractionKind_INTERACTION_KIND_UNSUPPORTED
	}
}

func mapInteractionState(status string) v2.InteractionState {
	switch status {
	case "pending":
		return v2.InteractionState_INTERACTION_STATE_PENDING
	case "resolved":
		return v2.InteractionState_INTERACTION_STATE_ACKNOWLEDGED
	case "expired":
		return v2.InteractionState_INTERACTION_STATE_EXPIRED
	default:
		return v2.InteractionState_INTERACTION_STATE_UNSPECIFIED
	}
}

func mapDecisionOptions(opts []dolgoraev2.DecisionOption) []v2.InteractionDecision {
	var out []v2.InteractionDecision
	seen := map[v2.InteractionDecision]bool{}
	add := func(d v2.InteractionDecision) {
		if !seen[d] {
			seen[d] = true
			out = append(out, d)
		}
	}
	for _, o := range opts {
		switch o.Kind {
		case "allow_once":
			add(v2.InteractionDecision_INTERACTION_DECISION_ACCEPT_ONCE)
		case "deny_once":
			add(v2.InteractionDecision_INTERACTION_DECISION_DECLINE)
		case "cancel":
			add(v2.InteractionDecision_INTERACTION_DECISION_CANCEL)
		case "submit":
			add(v2.InteractionDecision_INTERACTION_DECISION_ANSWER)
		}
	}
	return out
}

// pickNativeDecisionID maps a Gul decision strictly onto the exact matching
// Dolgorae v2 DecisionOption without fallback or scope widening (fail-closed).
func pickNativeDecisionID(rec dolgoraev2.InteractionRecord, dec v2.InteractionDecision) (string, string, error) {
	var wantKind string
	switch dec {
	case v2.InteractionDecision_INTERACTION_DECISION_ACCEPT_ONCE:
		wantKind = "allow_once"
	case v2.InteractionDecision_INTERACTION_DECISION_DECLINE:
		wantKind = "deny_once"
	case v2.InteractionDecision_INTERACTION_DECISION_CANCEL:
		wantKind = "cancel"
	case v2.InteractionDecision_INTERACTION_DECISION_ANSWER:
		wantKind = "submit"
	default:
		return "", "", engine.ErrInvalid
	}
	for _, opt := range rec.Decisions {
		if opt.Kind == wantKind && opt.DecisionID != "" {
			return opt.DecisionID, opt.Kind, nil
		}
	}
	return "", "", engine.ErrInvalid
}

func operatorCardFromV2(rec dolgoraev2.InteractionRecord) *v2.OperatorCard {
	supported := rec.Kind.Kind != "unsupported"
	maxBytes := uint32(dolgoraev2.MaxInlineBytes)
	if rec.MaxResponseBytes != nil && *rec.MaxResponseBytes > 0 {
		if *rec.MaxResponseBytes <= uint64(dolgoraev2.MaxInlineBytes) {
			maxBytes = uint32(*rec.MaxResponseBytes)
		}
	}
	out := &v2.OperatorCard{
		InteractionId:          rec.InteractionID,
		Kind:                   mapInteractionKind(rec.Kind.Kind),
		State:                  mapInteractionState(rec.Status),
		Title:                  rec.Title,
		ContainsProtectedInput: rec.Protected,
		Supported:              supported,
		InteractionRevision:    rec.InteractionRevision,
		RunRevision:            rec.SessionRevision,
		ThreadGeneration:       rec.SessionGeneration,
		TurnRef:                rec.TurnID,
		Decisions:              mapDecisionOptions(rec.Decisions),
		MaximumResponseBytes:   maxBytes,
	}
	switch rec.Kind.Kind {
	case "command_approval":
		out.Detail = &v2.OperatorCard_Command{Command: &v2.CommandApprovalCard{
			Title:                    rec.Title,
			Reason:                   derefStr(rec.Kind.Reason),
			Command:                  rec.Kind.Command,
			RelativeWorkingDirectory: derefStr(rec.Kind.Cwd),
		}}
	case "file_change_approval":
		fc := &v2.FileApprovalCard{
			Title:  rec.Title,
			Reason: derefStr(rec.Kind.Reason),
		}
		for _, ch := range rec.Kind.Changes {
			fc.Changes = append(fc.Changes, &v2.FileChangeCard{
				RelativePath:     ch.Path,
				RelativeMovePath: derefStr(ch.MovePath),
				Kind:             ch.Kind,
				UnifiedDiff:      derefStr(ch.UnifiedDiff),
			})
		}
		out.Detail = &v2.OperatorCard_File{File: fc}
	case "permission_request":
		out.Detail = &v2.OperatorCard_Permission{Permission: &v2.PermissionCard{
			Title:                rec.Title,
			Reason:               derefStr(rec.Kind.Reason),
			RequestedPermissions: rec.Kind.Permissions,
		}}
	case "user_question":
		ui := &v2.UserInputCard{IsBlocking: true}
		for _, q := range rec.Kind.Questions {
			qc := &v2.InteractionQuestionCard{
				QuestionId:  q.ID,
				Header:      derefStr(q.Header),
				Question:    q.Question,
				AllowsOther: q.AllowsOther,
				IsSecret:    q.IsSecret,
			}
			for _, o := range q.Options {
				qc.Choices = append(qc.Choices, &v2.InteractionChoice{
					Label:       o.Label,
					Description: derefStr(o.Description),
				})
			}
			ui.Questions = append(ui.Questions, qc)
		}
		out.Detail = &v2.OperatorCard_Input{Input: ui}
	case "mcp_elicitation":
		out.Detail = &v2.OperatorCard_Mcp{Mcp: &v2.McpCard{
			Title:      rec.Title,
			ServerName: rec.Kind.ServerName,
			PolicyOnly: len(rec.Kind.RequestedSchema) == 0,
		}}
	}
	return out
}

func (h *ReadHandler) ListInteractions(ctx context.Context, r *connect.Request[v2.ListInteractionsRequest]) (*connect.Response[v2.ListInteractionsResponse], error) {
	subject, err := h.access(ctx)
	if err != nil {
		return nil, err
	}
	recs, err := h.Engine.ListInteractions(ctx, subject, r.Msg.SessionId)
	if err != nil {
		return nil, readError(err)
	}
	out := &v2.ListInteractionsResponse{}
	for _, rec := range recs {
		out.Cards = append(out.Cards, operatorCardFromV2(rec))
	}
	return connect.NewResponse(out), nil
}

func (h *ReadHandler) GetInteraction(ctx context.Context, r *connect.Request[v2.GetInteractionRequest]) (*connect.Response[v2.GetInteractionResponse], error) {
	subject, err := h.access(ctx)
	if err != nil {
		return nil, err
	}
	rec, err := h.Engine.GetInteraction(ctx, subject, r.Msg.SessionId, r.Msg.InteractionId)
	if err != nil {
		return nil, readError(err)
	}
	return connect.NewResponse(&v2.GetInteractionResponse{Card: operatorCardFromV2(rec)}), nil
}

func (h *ReadHandler) ResolveInteraction(ctx context.Context, r *connect.Request[v2.ResolveInteractionRequest]) (*connect.Response[v2.ResolveInteractionResponse], error) {
	ctx, subject, err := h.sessionAccess(ctx)
	if err != nil {
		return nil, err
	}
	m := r.Msg
	rec, err := h.Engine.GetInteraction(ctx, subject, m.SessionId, m.InteractionId)
	if err != nil {
		return nil, readError(err)
	}
	decisionID, decisionKind, err := pickNativeDecisionID(rec, m.Decision)
	if err != nil {
		return nil, readError(err)
	}
	var payload []byte
	if rec.Kind.Kind == "permission_request" && decisionKind == "allow_once" && len(rec.Kind.Permissions) > 0 {
		// Fail-closed: Dolgorae v2 permission approval grants the requested scope as a unit,
		// so require granted_permissions to match the requested set exactly (no wider grant).
		if !exactPermissionSetMatch(rec.Kind.Permissions, m.GrantedPermissions) {
			return nil, readError(engine.ErrInvalid)
		}
		payload, _ = json.Marshal(map[string]any{"granted_permissions": m.GrantedPermissions})
	}
	answers := map[string][]string{}
	for _, a := range m.Answers {
		answers[a.QuestionId] = append([]string(nil), a.Values...)
	}
	var beforeAnswer func(context.Context, dolgoraev2.InteractionRecord) error
	if h.Boundary != nil && !h.Boundary.localRequest(ctx) {
		beforeAnswer = func(ctx context.Context, latest dolgoraev2.InteractionRecord) error {
			if !latest.Protected {
				return nil
			}
			if h.Boundary.Sessions != nil {
				session, err := h.Boundary.Sessions.Current(ctx)
				if err == nil && session.StepUpValid {
					return nil
				}
			}
			return accessError(connect.CodePermissionDenied, "protected interaction requires step-up")
		}
	}
	updated, err := h.Engine.ResolveInteraction(ctx, engine.ResolveParams{
		SubjectID:                   subject,
		SessionID:                   m.SessionId,
		InteractionID:               m.InteractionId,
		TurnID:                      m.TurnRef,
		SessionGeneration:           m.ThreadGeneration,
		ExpectedInteractionRevision: m.InteractionRevision,
		ExpectedSessionRevision:     m.RunRevision,
		DecisionID:                  decisionID,
		Answers:                     answers,
		Payload:                     payload,
		BeforeAnswer:                beforeAnswer,
	})
	if err != nil {
		var permission *connect.Error
		if errors.As(err, &permission) && permission.Code() == connect.CodePermissionDenied {
			return nil, permission
		}
		return nil, readError(err)
	}
	resState := v2.InteractionState_INTERACTION_STATE_ACKNOWLEDGED
	switch decisionKind {
	case "allow_once":
		resState = v2.InteractionState_INTERACTION_STATE_APPROVED
	case "deny_once":
		resState = v2.InteractionState_INTERACTION_STATE_DENIED
	case "cancel":
		resState = v2.InteractionState_INTERACTION_STATE_CANCELLED
	case "submit":
		resState = v2.InteractionState_INTERACTION_STATE_ANSWERED
	}
	return connect.NewResponse(&v2.ResolveInteractionResponse{
		Attempt: &v2.InteractionAttempt{
			AttemptId:     m.ClientAttemptId,
			InteractionId: m.InteractionId,
			Status:        v2.AttemptStatus_ATTEMPT_STATUS_ACCEPTED,
			Resolution:    resState,
			Action:        v2.OperatorAction_OPERATOR_ACTION_NONE,
		},
		Card: operatorCardFromV2(updated),
	}), nil
}

func (h *ReadHandler) RecoverInteraction(ctx context.Context, r *connect.Request[v2.RecoverInteractionRequest]) (*connect.Response[v2.ResolveInteractionResponse], error) {
	if _, _, err := h.sessionAccess(ctx); err != nil {
		return nil, err
	}
	return connect.NewResponse(&v2.ResolveInteractionResponse{
		Attempt: &v2.InteractionAttempt{
			AttemptId: r.Msg.AttemptId,
			Status:    v2.AttemptStatus_ATTEMPT_STATUS_RETIRED,
			Action:    v2.OperatorAction_OPERATOR_ACTION_REFRESH,
		},
	}), nil
}

func (h *ReadHandler) GetOperatorState(ctx context.Context, r *connect.Request[v2.GetOperatorStateRequest]) (*connect.Response[v2.GetOperatorStateResponse], error) {
	subject, err := h.access(ctx)
	if err != nil {
		return nil, err
	}
	st, err := h.Engine.GetOperatorState(ctx, subject, r.Msg.SessionId)
	if err != nil {
		return nil, readError(err)
	}
	action := v2.OperatorAction_OPERATOR_ACTION_NONE
	if st.CanResume {
		action = v2.OperatorAction_OPERATOR_ACTION_RECOVER
	}
	return connect.NewResponse(&v2.GetOperatorStateResponse{
		CanInterrupt:     st.CanInterrupt,
		CanClose:         st.CanClose,
		CanRecover:       st.CanResume,
		Attention:        st.Attention,
		Action:           action,
		CanResolve:       st.CanResolve,
		TurnRef:          st.ActiveTurnID,
		CanReleaseWriter: st.CanReleaseWriter,
		WriterState:      st.WriterState,
		WriterOwned:      st.WriterOwned,
	}), nil
}

func (h *ReadHandler) Interrupt(ctx context.Context, r *connect.Request[v2.InterruptRequest]) (*connect.Response[v2.RunActionResponse], error) {
	subject, err := h.access(ctx)
	if err != nil {
		return nil, err
	}
	if !r.Msg.Confirmed {
		return nil, readError(engine.ErrInvalid)
	}
	if err := h.Engine.Interrupt(ctx, subject, r.Msg.SessionId); err != nil {
		return nil, readError(err)
	}
	return connect.NewResponse(&v2.RunActionResponse{
		AttemptId: r.Msg.ClientRequestId,
		Status:    v2.RunActionStatus_RUN_ACTION_STATUS_CONFIRMED,
		Action:    v2.OperatorAction_OPERATOR_ACTION_NONE,
	}), nil
}

func (h *ReadHandler) Close(ctx context.Context, r *connect.Request[v2.CloseRequest]) (*connect.Response[v2.RunActionResponse], error) {
	subject, err := h.access(ctx)
	if err != nil {
		return nil, err
	}
	if !r.Msg.Confirmed {
		return nil, readError(engine.ErrInvalid)
	}
	if err := h.Engine.Close(ctx, subject, r.Msg.SessionId); err != nil {
		return nil, readError(err)
	}
	return connect.NewResponse(&v2.RunActionResponse{
		AttemptId: r.Msg.ClientRequestId,
		Status:    v2.RunActionStatus_RUN_ACTION_STATUS_CONFIRMED,
		Action:    v2.OperatorAction_OPERATOR_ACTION_NONE,
	}), nil
}

func (h *ReadHandler) RecoverRun(ctx context.Context, r *connect.Request[v2.RecoverRunRequest]) (*connect.Response[v2.RunActionResponse], error) {
	subject, err := h.access(ctx)
	if err != nil {
		return nil, err
	}
	if !r.Msg.Confirmed {
		return nil, readError(engine.ErrInvalid)
	}
	if _, err := h.Engine.Resume(ctx, subject, r.Msg.SessionId, "", "", ""); err != nil {
		return nil, readError(err)
	}
	return connect.NewResponse(&v2.RunActionResponse{
		AttemptId: r.Msg.ClientRequestId,
		Status:    v2.RunActionStatus_RUN_ACTION_STATUS_CONFIRMED,
		Action:    v2.OperatorAction_OPERATOR_ACTION_NONE,
	}), nil
}

func (h *ReadHandler) ReconcileRun(ctx context.Context, r *connect.Request[v2.ReconcileRunRequest]) (*connect.Response[v2.RunActionResponse], error) {
	if _, _, err := h.sessionAccess(ctx); err != nil {
		return nil, err
	}
	return connect.NewResponse(&v2.RunActionResponse{
		AttemptId: r.Msg.ClientRequestId,
		Status:    v2.RunActionStatus_RUN_ACTION_STATUS_STATE_OBSERVED,
		Action:    v2.OperatorAction_OPERATOR_ACTION_REFRESH,
	}), nil
}

func (h *ReadHandler) ReleaseWriter(ctx context.Context, r *connect.Request[v2.ReleaseWriterRequest]) (*connect.Response[v2.RunActionResponse], error) {
	subject, err := h.access(ctx)
	if err != nil {
		return nil, err
	}
	if !r.Msg.Confirmed {
		return nil, readError(engine.ErrInvalid)
	}
	if err := h.Engine.ReleaseWriter(ctx, subject, r.Msg.SessionId); err != nil {
		return nil, readError(err)
	}
	return connect.NewResponse(&v2.RunActionResponse{
		AttemptId: r.Msg.ClientRequestId,
		Status:    v2.RunActionStatus_RUN_ACTION_STATUS_CONFIRMED,
		Action:    v2.OperatorAction_OPERATOR_ACTION_NONE,
	}), nil
}

func (h *ReadHandler) ResumeSession(ctx context.Context, r *connect.Request[v2.ResumeSessionRequest]) (*connect.Response[v2.SessionSummary], error) {
	subject, err := h.access(ctx)
	if err != nil {
		return nil, err
	}
	if r.Msg.ApprovalPolicy != "" {
		if err := h.validateApprovalPolicy(ctx, r.Msg.ApprovalPolicy); err != nil {
			return nil, readError(err)
		}
	}
	sum, err := h.Engine.Resume(ctx, subject, r.Msg.SessionId, r.Msg.Model, r.Msg.Effort, r.Msg.ApprovalPolicy)
	if err != nil {
		return nil, readError(err)
	}
	return connect.NewResponse(summaryProto(sum)), nil
}
