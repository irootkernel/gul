package api

import (
	"context"
	"errors"
	"strings"

	"connectrpc.com/connect"
	v2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
	"github.com/rootkernel/gul/contract/port"
	"github.com/rootkernel/gul/internal/domain"
	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/provider"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func localOperatorRef(subject, session, kind, id string) string {
	return engine.OperatorReference(subject, session, kind, id)
}
func cleanOperatorMessage(m proto.Message) bool {
	if m == nil {
		return false
	}
	var known func(protoreflect.Message) bool
	known = func(m protoreflect.Message) bool {
		if len(m.GetUnknown()) != 0 {
			return false
		}
		valid := true
		m.Range(func(f protoreflect.FieldDescriptor, v protoreflect.Value) bool {
			if f.IsList() && f.Message() != nil {
				for i := 0; i < v.List().Len(); i++ {
					valid = valid && known(v.List().Get(i).Message())
				}
			} else if f.Message() != nil && !f.IsMap() {
				valid = known(v.Message())
			}
			return valid
		})
		return valid
	}
	return known(m.ProtoReflect())
}
func interactionKind(kind string) v2.InteractionKind {
	switch kind {
	case "command", "INTERACTION_KIND_COMMAND_EXECUTION_APPROVAL":
		return v2.InteractionKind_INTERACTION_KIND_COMMAND
	case "file", "INTERACTION_KIND_FILE_CHANGE_APPROVAL":
		return v2.InteractionKind_INTERACTION_KIND_FILE
	case "input", "INTERACTION_KIND_USER_INPUT":
		return v2.InteractionKind_INTERACTION_KIND_INPUT
	case "permission", "INTERACTION_KIND_PERMISSION_REQUEST":
		return v2.InteractionKind_INTERACTION_KIND_PERMISSION
	case "mcp", "INTERACTION_KIND_MCP_ELICITATION":
		return v2.InteractionKind_INTERACTION_KIND_MCP
	}
	return v2.InteractionKind_INTERACTION_KIND_UNSUPPORTED
}
func interactionState(state string) v2.InteractionState {
	switch state {
	case "", "unknown":
		return v2.InteractionState_INTERACTION_STATE_UNSPECIFIED
	case "pending":
		return v2.InteractionState_INTERACTION_STATE_PENDING
	case "approved":
		return v2.InteractionState_INTERACTION_STATE_APPROVED
	case "denied":
		return v2.InteractionState_INTERACTION_STATE_DENIED
	case "answered":
		return v2.InteractionState_INTERACTION_STATE_ANSWERED
	case "expired":
		return v2.InteractionState_INTERACTION_STATE_EXPIRED
	case "cancelled":
		return v2.InteractionState_INTERACTION_STATE_CANCELLED
	case "provider_failed":
		return v2.InteractionState_INTERACTION_STATE_PROVIDER_FAILED
	case "accepted":
		return v2.InteractionState_INTERACTION_STATE_ACKNOWLEDGED
	case "resolved_elsewhere":
		return v2.InteractionState_INTERACTION_STATE_RESOLVED_ELSEWHERE
	case "stale":
		return v2.InteractionState_INTERACTION_STATE_STALE
	}
	return v2.InteractionState_INTERACTION_STATE_UNSUPPORTED
}
func operatorAction(action string) v2.OperatorAction {
	switch action {
	case "NONE", "ABORT", "":
		return v2.OperatorAction_OPERATOR_ACTION_NONE
	case "WAIT":
		return v2.OperatorAction_OPERATOR_ACTION_WAIT
	case "RECOVER_RUN", "REQUIRED_CLIENT_ACTION_RECOVER_RUN":
		return v2.OperatorAction_OPERATOR_ACTION_RECOVER
	case "RECONCILE_RUN", "REQUIRED_CLIENT_ACTION_RECONCILE_RUN":
		return v2.OperatorAction_OPERATOR_ACTION_RECONCILE
	case "UNSUPPORTED_CONTINUATION":
		return v2.OperatorAction_OPERATOR_ACTION_UNSUPPORTED_CONTINUATION
	case "FIX_REQUEST", "OPERATOR_REPAIR", "REQUIRED_CLIENT_ACTION_OPERATOR_REPAIR", "REQUIRED_CLIENT_ACTION_VERIFY_CONTROLLER", "REQUIRED_CLIENT_ACTION_USE_NEW_SAME_PRINCIPAL_CONTROLLER", "REQUIRED_CLIENT_ACTION_USE_COMPATIBLE_CONTROLLER", "REQUIRED_CLIENT_ACTION_RESTART_GATEWAY":
		return v2.OperatorAction_OPERATOR_ACTION_EXTERNAL_REPAIR
	}
	return v2.OperatorAction_OPERATOR_ACTION_REFRESH
}
func questionCards(qs []provider.InteractionQuestionCard) []*v2.InteractionQuestionCard {
	out := make([]*v2.InteractionQuestionCard, 0, len(qs))
	for _, q := range qs {
		v := &v2.InteractionQuestionCard{QuestionId: q.ID, Header: q.Header, Question: q.Question, AllowsOther: q.AllowsOther, IsSecret: q.IsSecret}
		for _, o := range q.Options {
			v.Choices = append(v.Choices, &v2.InteractionChoice{Label: o.Label, Description: o.Description})
		}
		out = append(out, v)
	}
	return out
}
func operatorCard(subject, session string, c provider.CardDetail) *v2.OperatorCard {
	if c.InteractionID == "" {
		return nil
	}
	state := c.Status
	if c.ResolutionState != "" {
		state = c.ResolutionState
	}
	if !c.Supported && c.Status == "pending" && c.Unsupported != nil {
		state = "unsupported"
	}
	out := &v2.OperatorCard{InteractionId: localOperatorRef(subject, session, "interaction", c.InteractionID), Kind: interactionKind(c.Kind), State: interactionState(state), Title: c.Title, ContainsProtectedInput: c.ContainsProtectedInput, Supported: c.Supported, InteractionRevision: c.InteractionRevision, RunRevision: c.RunRevision, ThreadGeneration: c.ThreadGeneration, TurnRef: localOperatorRef(subject, session, "turn", c.TurnID), MaximumResponseBytes: uint32(c.MaximumResponseBytes)}
	if c.ExpiresAt != nil {
		out.ExpiresAt = timestamppb.New(*c.ExpiresAt)
	}
	for _, d := range c.Decisions {
		switch d {
		case "accept_once":
			out.Decisions = append(out.Decisions, v2.InteractionDecision_INTERACTION_DECISION_ACCEPT_ONCE)
		case "decline":
			out.Decisions = append(out.Decisions, v2.InteractionDecision_INTERACTION_DECISION_DECLINE)
		case "cancel":
			out.Decisions = append(out.Decisions, v2.InteractionDecision_INTERACTION_DECISION_CANCEL)
		}
	}
	if c.UserInput != nil {
		out.Detail = &v2.OperatorCard_Input{Input: &v2.UserInputCard{IsBlocking: c.UserInput.IsBlocking, Questions: questionCards(c.UserInput.Questions)}}
		if c.Supported {
			out.Decisions = []v2.InteractionDecision{v2.InteractionDecision_INTERACTION_DECISION_ANSWER}
		}
	}
	if c.CommandApproval != nil {
		p := c.CommandApproval
		out.Detail = &v2.OperatorCard_Command{Command: &v2.CommandApprovalCard{Title: p.Title, Message: p.Message, Reason: p.Reason, RelativeWorkingDirectory: p.WorkingDirectory, Command: p.Command}}
	}
	if c.FileChangeApproval != nil {
		p := c.FileChangeApproval
		f := &v2.FileApprovalCard{Title: p.Title, Message: p.Message, Reason: p.Reason, VerifiedDiff: p.VerifiedDiff}
		for _, c := range p.InlineChanges {
			f.Changes = append(f.Changes, &v2.FileChangeCard{RelativePath: c.Path, RelativeMovePath: c.MovePath, Kind: c.Kind, UnifiedDiff: c.UnifiedDiff})
		}
		out.Detail = &v2.OperatorCard_File{File: f}
	}
	if c.Permission != nil {
		p := c.Permission
		out.Detail = &v2.OperatorCard_Permission{Permission: &v2.PermissionCard{Title: p.Title, Reason: p.Reason, RequestedPermissions: p.RequestedPermissions}}
	}
	if c.McpElicitation != nil {
		p := c.McpElicitation
		out.Detail = &v2.OperatorCard_Mcp{Mcp: &v2.McpCard{Title: p.Title, ServerName: p.ServerName, PolicyOnly: p.PolicyOnly, Questions: questionCards(p.Questions)}}
	}
	return out
}
func operatorCardWithAttempts(subject, session string, card provider.CardDetail, attempts []engine.InteractionAttempt) *v2.OperatorCard {
	for _, a := range attempts {
		if a.InteractionID == card.InteractionID && a.State == "accepted" && a.ResolutionReason != "" {
			card.ResolutionState = a.ResolutionReason
			card.Supported = false
			card.Decisions = nil
			break
		}
	}
	return operatorCard(subject, session, card)
}

// Only an explicitly identified pre-dispatch input rejection is safe to correct
// and submit again. A repository ErrInvalid may describe an already sent attempt.
func operatorWriteError(err error) error {
	var failure *provider.ReadFailure
	if errors.As(err, &failure) {
		return readError(err)
	}
	if errors.Is(err, engine.ErrInvalid) && !errors.Is(err, engine.ErrInteractionInputRejected) {
		return readError(errors.New("interaction outcome unavailable"))
	}
	return readError(err)
}

func operatorAttempt(subject, session string, a engine.InteractionAttempt) *v2.InteractionAttempt {
	status := attemptStatusProto(a.State)
	if a.State == "refused" {
		status = v2.AttemptStatus_ATTEMPT_STATUS_REJECTED
	}
	if a.State == "resolved_elsewhere" {
		status = v2.AttemptStatus_ATTEMPT_STATUS_ACCEPTED
	}
	return &v2.InteractionAttempt{AttemptId: a.AttemptID, InteractionId: localOperatorRef(subject, session, "interaction", a.InteractionID), Status: status, Resolution: interactionState(a.ResolutionReason), RetryAllowed: a.RetryAllowed, ReentryRequired: a.ReentryRequired, OriginalScopeUnavailable: a.OriginalScopeUnavailable, Action: operatorAction(a.RefusalAction)}
}
func (h *ReadHandler) findInteraction(ctx context.Context, subject, session, ref string) (string, error) {
	if len(ref) != 64 {
		return "", engine.ErrInvalid
	}
	if id, err := h.Engine.InteractionReference(ctx, subject, session, ref); err == nil {
		return id, nil
	} else if !errors.Is(err, engine.ErrNotFound) {
		return "", err
	}
	attempts, err := h.Engine.InteractionAttempts(ctx, subject, session)
	if err != nil {
		return "", err
	}
	for _, a := range attempts {
		if localOperatorRef(subject, session, "interaction", a.InteractionID) == ref {
			return a.InteractionID, nil
		}
	}
	cards, err := h.Engine.PendingInteractions(ctx, subject, session)
	if err != nil {
		return "", err
	}
	for _, c := range cards {
		if localOperatorRef(subject, session, "interaction", c.ID) == ref {
			return c.ID, nil
		}
	}
	return "", engine.ErrNotFound
}
func (h *ReadHandler) ListInteractions(ctx context.Context, q *connect.Request[v2.ListInteractionsRequest]) (*connect.Response[v2.ListInteractionsResponse], error) {
	subject, err := h.access(ctx)
	if err != nil {
		return nil, err
	}
	if !cleanOperatorMessage(q.Msg) {
		return nil, readError(engine.ErrInvalid)
	}
	cards, err := h.Engine.PendingInteractions(ctx, subject, q.Msg.SessionId)
	if err != nil {
		return nil, readError(err)
	}
	attempts, err := h.Engine.InteractionAttempts(ctx, subject, q.Msg.SessionId)
	if err != nil {
		return nil, readError(err)
	}
	out := &v2.ListInteractionsResponse{}
	for _, c := range cards {
		out.Cards = append(out.Cards, &v2.OperatorCard{InteractionId: localOperatorRef(subject, q.Msg.SessionId, "interaction", c.ID), Kind: interactionKind(c.Kind), State: v2.InteractionState_INTERACTION_STATE_PENDING, ContainsProtectedInput: c.Protected})
	}
	for _, a := range attempts {
		out.Attempts = append(out.Attempts, operatorAttempt(subject, q.Msg.SessionId, a))
	}
	return connect.NewResponse(out), nil
}
func (h *ReadHandler) GetInteraction(ctx context.Context, q *connect.Request[v2.GetInteractionRequest]) (*connect.Response[v2.GetInteractionResponse], error) {
	subject, err := h.access(ctx)
	if err != nil {
		return nil, err
	}
	if !cleanOperatorMessage(q.Msg) {
		return nil, readError(engine.ErrInvalid)
	}
	id, err := h.findInteraction(ctx, subject, q.Msg.SessionId, q.Msg.InteractionId)
	if err != nil {
		return nil, readError(err)
	}
	card, err := h.Engine.InteractionCard(ctx, subject, q.Msg.SessionId, id)
	if err != nil {
		return nil, readError(err)
	}
	attempts, err := h.Engine.InteractionAttempts(ctx, subject, q.Msg.SessionId)
	if err != nil {
		return nil, readError(err)
	}
	return connect.NewResponse(&v2.GetInteractionResponse{Card: operatorCardWithAttempts(subject, q.Msg.SessionId, card, attempts)}), nil
}
func answerInput(decision v2.InteractionDecision, answers []*v2.InteractionAnswer, permissions []string) engine.ResolveInteractionInput {
	out := engine.ResolveInteractionInput{GrantedPermissions: append([]string(nil), permissions...)}
	switch decision {
	case v2.InteractionDecision_INTERACTION_DECISION_ACCEPT_ONCE:
		out.Decision = "accept_once"
	case v2.InteractionDecision_INTERACTION_DECISION_DECLINE:
		out.Decision = "decline"
	case v2.InteractionDecision_INTERACTION_DECISION_CANCEL:
		out.Decision = "cancel"
	case v2.InteractionDecision_INTERACTION_DECISION_ANSWER:
		out.Decision = "answer"
	}
	for _, a := range answers {
		out.Answers = append(out.Answers, engine.QuestionAnswerInput{QuestionID: a.QuestionId, Answers: append([]string(nil), a.Values...)})
	}
	return out
}
func clearAnswers(answers []*v2.InteractionAnswer) {
	for _, a := range answers {
		if a != nil {
			clear(a.Values)
			a.Values = nil
		}
	}
}
func (h *ReadHandler) ResolveInteraction(ctx context.Context, q *connect.Request[v2.ResolveInteractionRequest]) (*connect.Response[v2.ResolveInteractionResponse], error) {
	defer clearAnswers(q.Msg.Answers)
	subject, err := h.access(ctx)
	if err != nil {
		return nil, err
	}
	if !cleanOperatorMessage(q.Msg) || proto.Size(q.Msg) > provider.MaximumInteractionResponse+4096 {
		return nil, readError(engine.ErrInvalid)
	}
	attempts, err := h.Engine.InteractionAttempts(ctx, subject, q.Msg.SessionId)
	if err != nil {
		return nil, operatorWriteError(err)
	}
	for _, a := range attempts {
		if a.ClientAttemptID == q.Msg.ClientAttemptId {
			if localOperatorRef(subject, q.Msg.SessionId, "interaction", a.InteractionID) != q.Msg.InteractionId {
				return nil, readError(engine.ErrConflict)
			}
			out, err := h.Engine.ResolveInteraction(ctx, subject, q.Msg.SessionId, engine.ResolveInteractionInput{ClientAttemptID: q.Msg.ClientAttemptId, InteractionID: a.InteractionID})
			if err != nil {
				return nil, operatorWriteError(err)
			}
			return connect.NewResponse(&v2.ResolveInteractionResponse{Attempt: operatorAttempt(subject, q.Msg.SessionId, out.Attempt)}), nil
		}
	}
	id, err := h.findInteraction(ctx, subject, q.Msg.SessionId, q.Msg.InteractionId)
	if err != nil {
		return nil, operatorWriteError(err)
	}
	card, err := h.Engine.InteractionCard(ctx, subject, q.Msg.SessionId, id)
	if err != nil {
		return nil, operatorWriteError(err)
	}
	if q.Msg.TurnRef != localOperatorRef(subject, q.Msg.SessionId, "turn", card.TurnID) {
		return nil, readError(engine.ErrConflict)
	}
	in := answerInput(q.Msg.Decision, q.Msg.Answers, q.Msg.GrantedPermissions)
	in.ClientAttemptID = q.Msg.ClientAttemptId
	in.InteractionID = id
	in.ExpectedInteractionRevision = q.Msg.InteractionRevision
	in.ExpectedRunRevision = q.Msg.RunRevision
	in.ExpectedThreadGeneration = q.Msg.ThreadGeneration
	in.ExpectedTurnID = card.TurnID
	out, err := h.Engine.ResolveInteraction(ctx, subject, q.Msg.SessionId, in)
	if err != nil {
		return nil, operatorWriteError(err)
	}
	return connect.NewResponse(&v2.ResolveInteractionResponse{Attempt: operatorAttempt(subject, q.Msg.SessionId, out.Attempt), Card: operatorCard(subject, q.Msg.SessionId, out.Card)}), nil
}
func (h *ReadHandler) RecoverInteraction(ctx context.Context, q *connect.Request[v2.RecoverInteractionRequest]) (*connect.Response[v2.ResolveInteractionResponse], error) {
	defer clearAnswers(q.Msg.Answers)
	subject, err := h.access(ctx)
	if err != nil {
		return nil, err
	}
	if !cleanOperatorMessage(q.Msg) || proto.Size(q.Msg) > provider.MaximumInteractionResponse+4096 {
		return nil, readError(engine.ErrInvalid)
	}
	action := ""
	switch q.Msg.Action {
	case v2.InteractionRecoveryAction_INTERACTION_RECOVERY_ACTION_CHECK_STATUS:
		action = "CHECK_STATUS"
	case v2.InteractionRecoveryAction_INTERACTION_RECOVERY_ACTION_RETRY_SAME_KEY:
		action = "RETRY_SAME_KEY"
	case v2.InteractionRecoveryAction_INTERACTION_RECOVERY_ACTION_REENTER:
		action = "REENTER"
	}
	in := answerInput(q.Msg.Decision, q.Msg.Answers, q.Msg.GrantedPermissions)
	if action != "REENTER" && (len(in.Answers) != 0 || len(in.GrantedPermissions) != 0 || q.Msg.Decision != 0) {
		return nil, readError(engine.ErrInvalid)
	}
	out, err := h.Engine.RecoverInteraction(ctx, subject, q.Msg.SessionId, q.Msg.AttemptId, action, in)
	if err != nil {
		return nil, operatorWriteError(err)
	}
	return connect.NewResponse(&v2.ResolveInteractionResponse{Attempt: operatorAttempt(subject, q.Msg.SessionId, out.Attempt), Card: operatorCard(subject, q.Msg.SessionId, out.Card)}), nil
}
func (h *ReadHandler) GetOperatorState(ctx context.Context, q *connect.Request[v2.GetOperatorStateRequest]) (*connect.Response[v2.GetOperatorStateResponse], error) {
	subject, err := h.access(ctx)
	if err != nil {
		return nil, err
	}
	if !cleanOperatorMessage(q.Msg) {
		return nil, readError(engine.ErrInvalid)
	}
	if err := h.Engine.ObserveSessionActions(ctx, subject, q.Msg.SessionId); err != nil {
		return nil, readError(err)
	}
	state, err := h.Engine.OperatorState(ctx, subject, q.Msg.SessionId)
	if err != nil {
		return nil, readError(err)
	}
	return connect.NewResponse(&v2.GetOperatorStateResponse{CanReleaseWriter: state.CanReleaseWriter, ReleaseOutcomeUnknown: state.ReleaseOutcomeUnknown, OriginalScopeUnavailable: state.OriginalScopeUnavailable, ControllerRefreshPending: state.ControllerRefreshPending, WriterState: state.WriterState, WriterOwnerRef: state.WriterOwnerRef, WriterOwned: state.WriterOwned, TurnRef: localOperatorRef(subject, q.Msg.SessionId, "turn", state.TurnID), CanResolve: state.CanResolve, OutcomeUnknown: state.OutcomeUnknown, CanInterrupt: state.CanInterrupt, CanClose: state.CanClose, RequiresInterruptConsent: state.RequiresInterruptConsent, CanRecover: state.CanRecover, CanReconcile: state.CanReconcile, Closing: state.Closing, Attention: state.Attention, Action: operatorAction(state.Action)}), nil
}

type runActionRequest interface {
	proto.Message
	GetSessionId() string
	GetClientRequestId() string
	GetConfirmed() bool
	GetInterruptConsent() bool
}

func (h *ReadHandler) runAction(ctx context.Context, q runActionRequest, kind string) (*connect.Response[v2.RunActionResponse], error) {
	subject, err := h.access(ctx)
	if err != nil {
		return nil, err
	}
	if !cleanOperatorMessage(q) || !q.GetConfirmed() {
		return nil, readError(engine.ErrInvalid)
	}
	var out engine.RunActionResult
	switch kind {
	case "interrupt":
		out, err = h.Engine.Interrupt(ctx, subject, q.GetSessionId(), q.GetClientRequestId(), q.GetConfirmed())
	case "close":
		out, err = h.Engine.Close(ctx, subject, q.GetSessionId(), q.GetClientRequestId(), q.GetConfirmed(), q.GetInterruptConsent())
	case "recover":
		out, err = h.Engine.RecoverRun(ctx, subject, q.GetSessionId(), q.GetClientRequestId())
	case "reconcile":
		out, err = h.Engine.ReconcileRun(ctx, subject, q.GetSessionId(), q.GetClientRequestId())
	}
	if err != nil {
		return nil, readError(err)
	}
	return connect.NewResponse(operatorRunActionResponse(out)), nil
}
func operatorRunActionResponse(out engine.RunActionResult) *v2.RunActionResponse {
	status := v2.RunActionStatus_RUN_ACTION_STATUS_UNKNOWN
	switch out.Status {
	case "in_progress":
		status = v2.RunActionStatus_RUN_ACTION_STATUS_PENDING
	case "requested":
		status = v2.RunActionStatus_RUN_ACTION_STATUS_REQUESTED
	case "state_observed":
		status = v2.RunActionStatus_RUN_ACTION_STATUS_STATE_OBSERVED
	case "confirmed":
		status = v2.RunActionStatus_RUN_ACTION_STATUS_CONFIRMED
	case "rejected":
		status = v2.RunActionStatus_RUN_ACTION_STATUS_REJECTED
	case "recovery_required":
		status = v2.RunActionStatus_RUN_ACTION_STATUS_RECOVERY_REQUIRED
	}
	response := &v2.RunActionResponse{AttemptId: out.AttemptID, Status: status, Action: operatorAction(out.Action), OperationRef: out.OperationRef}
	if status == v2.RunActionStatus_RUN_ACTION_STATUS_REJECTED {
		response.Rejection = domain.BrowserDomainError(port.ProviderError{Code: out.Code, Action: out.Action})
		response.Action = operatorAction(strings.TrimPrefix(response.Rejection.Action.String(), "ACTION_CLASS_"))
	}
	return response
}
func (h *ReadHandler) Interrupt(ctx context.Context, q *connect.Request[v2.InterruptRequest]) (*connect.Response[v2.RunActionResponse], error) {
	return h.runAction(ctx, q.Msg, "interrupt")
}
func (h *ReadHandler) Close(ctx context.Context, q *connect.Request[v2.CloseRequest]) (*connect.Response[v2.RunActionResponse], error) {
	return h.runAction(ctx, q.Msg, "close")
}
func (h *ReadHandler) RecoverRun(ctx context.Context, q *connect.Request[v2.RecoverRunRequest]) (*connect.Response[v2.RunActionResponse], error) {
	return h.runAction(ctx, q.Msg, "recover")
}
func (h *ReadHandler) ReconcileRun(ctx context.Context, q *connect.Request[v2.ReconcileRunRequest]) (*connect.Response[v2.RunActionResponse], error) {
	return h.runAction(ctx, q.Msg, "reconcile")
}
