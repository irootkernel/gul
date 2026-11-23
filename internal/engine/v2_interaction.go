package engine

import (
	"context"
	"errors"
	"fmt"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	clientv2 "github.com/rootkernel/gul/contract/generated/go/clientv2"
	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"github.com/rootkernel/gul/internal/provider"
	"google.golang.org/protobuf/proto"
)

// ErrInteractionInputRejected identifies validation that cannot have dispatched an answer.
// Repository and provider errors must never acquire this classification.
var ErrInteractionInputRejected = fmt.Errorf("interaction input rejected: %w", ErrInvalid)

func interactionInputError(err error) error {
	if errors.Is(err, ErrInvalid) {
		return ErrInteractionInputRejected
	}
	return err
}

type interactionRepository interface {
	BeginInteractionAttempt(context.Context, InteractionAttempt) (InteractionAttempt, bool, error)
	GetInteractionAttempt(context.Context, string, string, string) (InteractionAttempt, error)
	GetInteractionAttemptByClientID(context.Context, string, string, string) (InteractionAttempt, error)
	ListSessionInteractionAttempts(context.Context, string, string) ([]InteractionAttempt, error)
	UpdateInteractionAttemptOutcome(context.Context, InteractionAttempt) (InteractionAttempt, error)
	ClaimInteractionRetry(context.Context, string, string, string, bool) (InteractionAttempt, error)
}
type retainedInteractionAnswer struct {
	answer  *pb.InteractionAnswer
	expires time.Time
}

func (e *Engine) now() time.Time {
	if e.Now != nil {
		return e.Now()
	}
	return time.Now()
}
func clearInteractionAnswer(a *pb.InteractionAnswer) {
	if a == nil {
		return
	}
	for _, q := range a.Answers {
		if q != nil {
			clear(q.SelectedLabels)
			q.Text = nil
		}
	}
	a.Answers = nil
	clear(a.GrantedPermissions)
	a.GrantedPermissions = nil
}
func (e *Engine) interactionMemory(subject, id, attempt string, a *pb.InteractionAnswer) *pb.InteractionAnswer {
	e.interactionMu.Lock()
	defer e.interactionMu.Unlock()
	if e.interactionAnswers == nil {
		e.interactionAnswers = map[string]retainedInteractionAnswer{}
	}
	now := e.now()
	key := subject + "\x00" + id + "\x00" + attempt
	for k, v := range e.interactionAnswers {
		if !v.expires.After(now) {
			clearInteractionAnswer(v.answer)
			delete(e.interactionAnswers, k)
		}
	}
	if a != nil {
		if len(e.interactionAnswers) >= 64 {
			oldest := ""
			var at time.Time
			for k, v := range e.interactionAnswers {
				if oldest == "" || v.expires.Before(at) {
					oldest = k
					at = v.expires
				}
			}
			clearInteractionAnswer(e.interactionAnswers[oldest].answer)
			delete(e.interactionAnswers, oldest)
		}
		e.interactionAnswers[key] = retainedInteractionAnswer{answer: proto.Clone(a).(*pb.InteractionAnswer), expires: now.Add(5 * time.Minute)}
	}
	v, ok := e.interactionAnswers[key]
	if !ok {
		return nil
	}
	return proto.Clone(v.answer).(*pb.InteractionAnswer)
}
func (e *Engine) forgetInteraction(subject, id, attempt string) {
	e.interactionMu.Lock()
	defer e.interactionMu.Unlock()
	key := subject + "\x00" + id + "\x00" + attempt
	v := e.interactionAnswers[key]
	clearInteractionAnswer(v.answer)
	delete(e.interactionAnswers, key)
}
func (e *Engine) interactionFlags(a *InteractionAttempt) {
	a.MemoryAnswerAvailable = false
	if !a.ContainsProtectedInput {
		answer := e.interactionMemory(a.SubjectID, a.SessionID, a.AttemptID, nil)
		a.MemoryAnswerAvailable = answer != nil
		clearInteractionAnswer(answer)
	}
	a.RetryAllowed = a.State == "unknown" && !a.ContainsProtectedInput && a.MemoryAnswerAvailable && !a.RetryUsed && a.Substate == "retry_same_key"
	a.ReentryRequired = a.State == "unknown" && a.ContainsProtectedInput && a.Substate == "reentry_required"
	// An unresolved modern identity is never dismissed by annotation.
	a.DismissAllowed = a.State == "refused" || a.State == "resolved_elsewhere" || a.State == "accepted"
	if a.OriginalScopeUnavailable {
		a.RetryAllowed = false
		a.ReentryRequired = false
		a.DismissAllowed = false
		a.RefusalAction = "OPERATOR_REPAIR"
	}
}

func (e *Engine) operatorBound(ctx context.Context, subject, id string, allowClosed bool) (provider.Bound, provider.PublicV2Port, string, error) {
	if e.controllerPaused(subject, id) {
		return provider.Bound{}, nil, "", provider.ReadFailed(provider.ReadController, "", ErrProviderBlocked)
	}
	if subject == "" || id == "" || len(id) > 256 {
		return provider.Bound{}, nil, "", ErrInvalid
	}
	summary, err := e.Repo.Get(ctx, subject, id)
	if err != nil {
		return provider.Bound{}, nil, "", provider.ReadFailed(provider.ReadSession, "", err)
	}
	if summary.Snapshot.Closed && !allowClosed {
		return provider.Bound{}, nil, "", ErrConflict
	}
	e.portsMu.RLock()
	port, ws, controllers := e.V2Port, e.Workspaces, e.Controllers
	e.portsMu.RUnlock()
	if port == nil || ws == nil || controllers == nil {
		return provider.Bound{}, nil, "", provider.ReadFailed(provider.ReadReadiness, "", errNotReady)
	}
	if e.Ready != nil {
		if err := e.Ready(ctx); err != nil {
			return provider.Bound{}, nil, "", provider.ReadFailed(provider.ReadReadiness, "", err)
		}
	}
	binding, err := e.Repo.Binding(ctx, subject, id)
	if err != nil {
		return provider.Bound{}, nil, "", provider.ReadFailed(provider.ReadBinding, "", err)
	}
	workspace, err := ws.Revalidate(ctx, subject, binding.WorkspaceID)
	if err != nil {
		return provider.Bound{}, nil, "", provider.ReadFailed(provider.ReadWorkspace, binding.RunID, err)
	}
	carrier, instance, err := controllers.Resolve(ctx, subject, binding.ControllerBindingID)
	if err != nil {
		return provider.Bound{}, nil, "", provider.ReadFailed(provider.ReadController, binding.RunID, errors.Join(ErrProviderBlocked, err))
	}
	principal, err := provider.PrincipalRef(carrier.ControllerID, instance, "interactive_client", subject)
	if err != nil {
		return provider.Bound{}, nil, "", provider.ReadFailed(provider.ReadPrincipal, binding.RunID, errors.Join(ErrProviderBlocked, err))
	}
	return provider.Bound{Binding: binding, Workspace: workspace, Carrier: carrier, PrincipalRef: principal}, port, principal, nil
}
func operatorRefs(b provider.Bound) (*pb.RunRef, *pb.ControllerCarrierRef) {
	return &pb.RunRef{Workspace: &pb.WorkspaceRef{AbsolutePath: b.Workspace.CanonicalRoot, ExpectedWorkspaceId: b.Workspace.ProviderID}, RunId: b.Binding.RunID},
		&pb.ControllerCarrierRef{AbsoluteFilePath: b.Carrier.AbsolutePath, ExpectedControllerId: b.Carrier.ControllerID, ExpectedControllerGeneration: b.Carrier.Generation}
}
func verifyOperator(ctx context.Context, p provider.PublicV2Port, b provider.Bound) error {
	run, carrier := operatorRefs(b)
	response, err := p.VerifyController(ctx, &pb.VerifyControllerRequest{Run: run, Controller: carrier})
	if errors.Is(err, provider.ErrResultReadReplaced) {
		return err
	}
	if err != nil || response == nil || response.RunId != b.Binding.RunID || response.GetController().GetControllerId() != b.Carrier.ControllerID ||
		response.GetController().GetGeneration() != b.Carrier.Generation || response.GetController().GetKind() != pb.ControllerKind_CONTROLLER_KIND_INTERACTIVE_CLIENT ||
		response.GetController().GetSubjectId() != b.Binding.SubjectID {
		return ErrProviderBlocked
	}
	principal, err := provider.PrincipalRef(response.Controller.ControllerId, response.Controller.InstanceId, "interactive_client", b.Binding.SubjectID)
	if err != nil || b.PrincipalRef == "" || principal != b.PrincipalRef {
		return ErrProviderBlocked
	}
	return nil
}

func (e *Engine) PendingInteractions(ctx context.Context, subject, id string) ([]provider.Card, error) {
	summary, err := e.Repo.Get(ctx, subject, id)
	if err != nil {
		return nil, ErrNotFound
	}
	if summary.Snapshot.Closed {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	b, p, _, err := e.operatorBound(ctx, subject, id, false)
	if err != nil {
		return nil, err
	}
	adapter, err := provider.NewV2(p, nil)
	if err != nil {
		return nil, err
	}
	cards, err := adapter.Cards(ctx, b)
	if err != nil {
		return nil, err
	}
	repo, ok := e.Repo.(interactionReferenceRepository)
	if !ok {
		return nil, errNotReady
	}
	if err = repo.RegisterInteractionReferences(ctx, subject, id, cards); err != nil {
		return nil, err
	}
	return cards, nil
}
func (e *Engine) InteractionCard(ctx context.Context, subject, id, interactionID string) (provider.CardDetail, error) {
	if interactionID == "" || len(interactionID) > 256 {
		return provider.CardDetail{}, ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	b, p, _, err := e.operatorBound(ctx, subject, id, false)
	if err != nil {
		return provider.CardDetail{}, err
	}
	adapter, err := provider.NewV2(p, nil)
	if err != nil {
		return provider.CardDetail{}, err
	}
	card, err := adapter.CardDetail(ctx, b, interactionID)
	if err == nil && card.ExpiresAt != nil && !card.ExpiresAt.After(e.now()) && card.Status == "pending" {
		card.Status = "expired"
		card.Supported = false
		card.Decisions = nil
	}
	if card.Permission != nil {
		card.Permission.ClearNativeGrants()
	}
	return card, err
}
func (e *Engine) InteractionAttempts(ctx context.Context, subject, id string) ([]InteractionAttempt, error) {
	if _, err := e.Repo.Get(ctx, subject, id); err != nil {
		return nil, ErrNotFound
	}
	repo, ok := e.Repo.(interactionRepository)
	if !ok {
		return nil, errNotReady
	}
	items, err := repo.ListSessionInteractionAttempts(ctx, subject, id)
	if err != nil {
		return nil, err
	}
	binding, err := e.Repo.Binding(ctx, subject, id)
	if err != nil {
		return nil, err
	}
	for i := range items {
		items[i].OriginalScopeUnavailable = items[i].CredentialID != "" && items[i].CredentialID != binding.ControllerBindingID && (items[i].State == "unknown" || items[i].State == "pending")
		e.interactionFlags(&items[i])
	}
	return items, err
}

func answerForCard(card provider.CardDetail, in ResolveInteractionInput) (_ *pb.InteractionAnswer, err error) {
	if card.Permission != nil {
		defer card.Permission.ClearNativeGrants()
	}
	if !card.Supported || card.Status != "pending" || card.MaximumResponseBytes <= 0 {
		return nil, ErrConflict
	}
	a := &pb.InteractionAnswer{}
	defer func() {
		if err != nil {
			clearInteractionAnswer(a)
		}
	}()
	total := 0
	for _, q := range in.Answers {
		for _, v := range q.Answers {
			total += len(v)
			if total > card.MaximumResponseBytes {
				return nil, ErrInvalid
			}
		}
	}
	for _, v := range in.GrantedPermissions {
		total += len(v)
		if total > card.MaximumResponseBytes {
			return nil, ErrInvalid
		}
	}
	switch in.Decision {
	case "accept_once", "answer":
		a.Decision = pb.InteractionDecision_INTERACTION_DECISION_ACCEPT_ONCE
	case "decline":
		a.Decision = pb.InteractionDecision_INTERACTION_DECISION_DECLINE
	case "cancel":
		a.Decision = pb.InteractionDecision_INTERACTION_DECISION_CANCEL
	default:
		return nil, ErrInvalid
	}
	if card.Kind == "input" {
		if in.Decision != "answer" && in.Decision != "accept_once" {
			return nil, ErrInvalid
		}
	} else {
		allowed := false
		for _, d := range card.Decisions {
			allowed = allowed || d == in.Decision
		}
		if !allowed {
			return nil, ErrInvalid
		}
	}
	var questions []provider.InteractionQuestionCard
	if card.UserInput != nil {
		questions = card.UserInput.Questions
	}
	if card.McpElicitation != nil {
		questions = card.McpElicitation.Questions
	}
	if a.Decision == pb.InteractionDecision_INTERACTION_DECISION_ACCEPT_ONCE && len(questions) > 0 {
		if len(in.Answers) != len(questions) {
			return nil, ErrInvalid
		}
		supplied := map[string][]string{}
		for _, q := range in.Answers {
			if q.QuestionID == "" {
				return nil, ErrInvalid
			}
			if _, ok := supplied[q.QuestionID]; ok {
				return nil, ErrInvalid
			}
			supplied[q.QuestionID] = q.Answers
		}
		for _, q := range questions {
			values, ok := supplied[q.ID]
			if !ok || len(values) == 0 || len(values) > 256 || (card.Kind == "mcp" && len(values) != 1) {
				return nil, ErrInvalid
			}
			item := &pb.QuestionAnswer{QuestionId: q.ID}
			seen := map[string]bool{}
			for _, value := range values {
				if value == "" || !utf8.ValidString(value) || seen[value] {
					return nil, ErrInvalid
				}
				seen[value] = true
				offered := false
				for _, option := range q.Options {
					offered = offered || option.Label == value
				}
				if offered {
					item.SelectedLabels = append(item.SelectedLabels, value)
				} else {
					if (len(q.Options) > 0 && !q.AllowsOther) || item.Text != nil {
						return nil, ErrInvalid
					}
					v := value
					item.Text = &v
				}
			}
			a.Answers = append(a.Answers, item)
		}
	} else if len(in.Answers) != 0 {
		return nil, ErrInvalid
	}
	if card.Permission != nil && a.Decision == pb.InteractionDecision_INTERACTION_DECISION_ACCEPT_ONCE {
		grants, ok := card.Permission.ResolveGrants(in.GrantedPermissions)
		if !ok {
			return nil, ErrInvalid
		}
		a.GrantedPermissions = grants
	} else if len(in.GrantedPermissions) != 0 {
		return nil, ErrInvalid
	}
	size, err := provider.InteractionAnswerSize(card.Kind, a)
	if err != nil || size > card.MaximumResponseBytes || proto.Size(a) > card.MaximumResponseBytes {
		clearInteractionAnswer(a)
		return nil, ErrInvalid
	}
	return a, nil
}

func (e *Engine) ResolveInteraction(ctx context.Context, subject, id string, in ResolveInteractionInput) (out ResolveInteractionResult, resultErr error) {
	defer func() {
		if out.Card.Permission != nil {
			out.Card.Permission.ClearNativeGrants()
		}
	}()
	defer func() {
		for i := range in.Answers {
			clear(in.Answers[i].Answers)
		}
	}()
	if in.ClientAttemptID == "" || !safeFileKey.MatchString(in.ClientAttemptID) || in.InteractionID == "" {
		return ResolveInteractionResult{}, ErrInteractionInputRejected
	}
	repo, ok := e.Repo.(interactionRepository)
	if !ok {
		return ResolveInteractionResult{}, errNotReady
	}
	unlock := e.lockAttempt("interaction\x00" + subject + "\x00" + id)
	defer unlock()
	if existing, err := repo.GetInteractionAttemptByClientID(ctx, subject, id, in.ClientAttemptID); err == nil {
		if existing.InteractionID != in.InteractionID {
			return ResolveInteractionResult{}, ErrConflict
		}
		binding, err := e.Repo.Binding(ctx, subject, id)
		if err != nil {
			return ResolveInteractionResult{}, err
		}
		existing.OriginalScopeUnavailable = existing.CredentialID != "" && existing.CredentialID != binding.ControllerBindingID && (existing.State == "unknown" || existing.State == "pending")
		e.interactionFlags(&existing)
		return ResolveInteractionResult{Attempt: existing}, nil
	} else if !errors.Is(err, ErrNotFound) {
		return ResolveInteractionResult{}, err
	}
	b, p, principal, err := e.operatorBound(ctx, subject, id, false)
	if err != nil {
		return ResolveInteractionResult{}, err
	}
	readCtx, readCancel := context.WithTimeout(ctx, 5*time.Second)
	defer readCancel()
	if err := verifyOperator(readCtx, p, b); err != nil {
		return ResolveInteractionResult{}, err
	}
	adapter, _ := provider.NewV2(p, nil)
	view, err := adapter.OperatorView(readCtx, b)
	if err != nil {
		return ResolveInteractionResult{}, err
	}
	if !stateFromOperator(view).CanResolve {
		return ResolveInteractionResult{}, ErrConflict
	}
	card, err := adapter.CardDetail(readCtx, b, in.InteractionID)
	readCancel()
	if err != nil {
		if errors.Is(err, provider.ErrSnapshotRace) {
			return ResolveInteractionResult{}, ErrConflict
		}
		return ResolveInteractionResult{}, ErrProviderBlocked
	}
	if (card.ExpiresAt != nil && !card.ExpiresAt.After(e.now())) || card.RunRevision != in.ExpectedRunRevision || card.InteractionRevision != in.ExpectedInteractionRevision ||
		card.TurnID != in.ExpectedTurnID || card.ThreadGeneration != in.ExpectedThreadGeneration || card.TurnID == "" || card.ThreadGeneration == 0 {
		return ResolveInteractionResult{}, ErrConflict
	}
	answer, err := answerForCard(card, in)
	if err != nil {
		return ResolveInteractionResult{}, interactionInputError(err)
	}
	defer clearInteractionAnswer(answer)
	attemptID := uuid.NewString()
	a := InteractionAttempt{SubjectID: subject, SessionID: id, AttemptID: attemptID, ClientAttemptID: in.ClientAttemptID, WorkspaceID: b.Binding.WorkspaceID, ProviderWorkspaceID: b.Workspace.ProviderID,
		RunID: b.Binding.RunID, InteractionID: card.InteractionID, InteractionKind: card.Kind, IdempotencyKey: "interaction-" + attemptID, CredentialID: b.Binding.ControllerBindingID,
		ControllerID: b.Carrier.ControllerID, ControllerGen: b.Carrier.Generation, PrincipalRef: principal, ExpectedInteractionRev: card.InteractionRevision, ExpectedRunRev: card.RunRevision,
		ExpectedTurnID: card.TurnID, ExpectedThreadGen: card.ThreadGeneration, ContainsProtectedInput: card.ContainsProtectedInput}
	a, dispatch, err := repo.BeginInteractionAttempt(ctx, a)
	if err != nil {
		return ResolveInteractionResult{}, err
	}
	if !dispatch {
		e.interactionFlags(&a)
		return ResolveInteractionResult{Attempt: a}, nil
	}
	if !a.ContainsProtectedInput {
		owned := e.interactionMemory(subject, id, a.AttemptID, answer)
		clearInteractionAnswer(owned)
	}
	return e.dispatchInteraction(ctx, repo, p, b, a, card, answer)
}

func (e *Engine) dispatchInteraction(ctx context.Context, repo interactionRepository, p provider.PublicV2Port, b provider.Bound, a InteractionAttempt, card provider.CardDetail, answer *pb.InteractionAnswer) (ResolveInteractionResult, error) {
	run, carrier := operatorRefs(b)
	original := provider.ResolveInteractionOperationRef(a.PrincipalRef, a.ProviderWorkspaceID, a.RunID, a.IdempotencyKey, a.ControllerGen)
	request := &pb.ResolveInteractionRequest{Run: run, Controller: carrier, InteractionId: a.InteractionID, IdempotencyKey: a.IdempotencyKey, Answer: answer,
		ExpectedInteractionRevision: card.InteractionRevision, ExpectedRunRevision: card.RunRevision, ExpectedTurnId: a.ExpectedTurnID, ExpectedThreadGeneration: a.ExpectedThreadGen}
	rpcCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	response, rpcErr := p.ResolveInteraction(rpcCtx, request)
	cancel()
	persistence, finish := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer finish()
	if rpcErr == nil && response != nil && len(response.ProtoReflect().GetUnknown()) == 0 && response.InteractionId == a.InteractionID &&
		response.Status == pb.InteractionStatus_INTERACTION_STATUS_RESOLVED && response.ResolutionReceipt != "" && len(response.ResolutionReceipt) <= 256 {
		a.State = "accepted"
		a.Substate = "none"
		a.ReceiptID = response.ResolutionReceipt
		a.ResolutionReason = "approved"
		if len(answer.Answers) > 0 {
			a.ResolutionReason = "answered"
		}
		if answer.Decision == pb.InteractionDecision_INTERACTION_DECISION_DECLINE {
			a.ResolutionReason = "denied"
		}
		if answer.Decision == pb.InteractionDecision_INTERACTION_DECISION_CANCEL {
			a.ResolutionReason = "cancelled"
		}
		a, err := repo.UpdateInteractionAttemptOutcome(persistence, a)
		if err != nil {
			return ResolveInteractionResult{}, err
		}
		e.forgetInteraction(a.SubjectID, a.SessionID, a.AttemptID)
		e.Wake(a.SubjectID, a.SessionID)
		e.Hub.Publish(a.SubjectID, a.SessionID, "interaction")
		card.Status = "resolved"
		card.ResolutionState = a.ResolutionReason
		card.Supported = false
		card.Decisions = nil
		return ResolveInteractionResult{Attempt: a, Card: card}, nil
	}
	classification, detail := classifyMutationError(rpcErr, pb.OperationKind_OPERATION_KIND_RESOLVE_INTERACTION, original)
	a.State = "unknown"
	a.Substate = "none"
	a.HadUnknown = true
	a.LookupProof = ""
	if detail != nil && detail.Operation != nil && classification == pb.FailureClassification_FAILURE_CLASSIFICATION_REJECTED && detail.Effect == pb.EffectState_EFFECT_STATE_NONE {
		a.State = "refused"
		a.HadUnknown = false
		a.RefusalCode = detail.GetDolgoraeErrorCode()
		a.RefusalAction = detail.Action.String()
	}
	a, err := repo.UpdateInteractionAttemptOutcome(persistence, a)
	if err != nil {
		return ResolveInteractionResult{}, err
	}
	if a.State == "refused" {
		e.forgetInteraction(a.SubjectID, a.SessionID, a.AttemptID)
		return ResolveInteractionResult{Attempt: a}, nil
	}
	// Refresh only. In particular, a lost protected answer is never resent.
	clearInteractionAnswer(answer)
	return e.reconcileInteraction(persistence, repo, p, b, a)
}

func (e *Engine) reconcileInteraction(ctx context.Context, repo interactionRepository, p provider.PublicV2Port, b provider.Bound, a InteractionAttempt) (ResolveInteractionResult, error) {
	_, carrier := operatorRefs(b)
	original := provider.ResolveInteractionOperationRef(a.PrincipalRef, a.ProviderWorkspaceID, a.RunID, a.IdempotencyKey, a.ControllerGen)
	acceptedReceipt := a.ReceiptID != ""
	lookup, err := p.LookupOperation(ctx, &pb.LookupOperationRequest{Controller: carrier, Operation: original})
	a.State = "unknown"
	a.Substate = "recovery_needed"
	a.HadUnknown = true
	a.LookupProof = ""
	if err == nil && clientv2.ValidateLookup(lookup, original) == nil {
		switch value := lookup.GetResult().(type) {
		case *pb.LookupOperationResponse_Accepted:
			receipt := value.Accepted.GetReceipt()
			if receipt.GetSubjects().GetRunId() == a.RunID && receipt.GetSubjects().GetTurnId() == a.ExpectedTurnID && receipt.GetSubjects().GetInteractionId() == a.InteractionID &&
				(a.ReceiptID == "" || a.ReceiptID == receipt.GetReceiptId()) {
				a.ReceiptID = receipt.GetReceiptId()
				acceptedReceipt = true
				// H3 reports UNKNOWN here until the enclosing Turn terminates.
				// The matching receipt already settles this answer's acceptance.
				a.State = "accepted"
				a.Substate = "none"
				a.ResolutionReason = "accepted"
				switch value.Accepted.GetCurrentOutcome() {
				case pb.OperationOutcome_OPERATION_OUTCOME_FAILED:
					a.ResolutionReason = "provider_failed"
				case pb.OperationOutcome_OPERATION_OUTCOME_EXPIRED:
					a.ResolutionReason = "expired"
				case pb.OperationOutcome_OPERATION_OUTCOME_CANCELLED:
					a.ResolutionReason = "cancelled"
				}
			}
		case *pb.LookupOperationResponse_Absent:
			if !acceptedReceipt {
				a.LookupProof = "absent"
				a.Substate = "none"
			}
		case *pb.LookupOperationResponse_NotAccepted:
			if acceptedReceipt {
				break
			}
			if value.NotAccepted.GetOriginalKeyRetryPermitted() {
				a.LookupProof = "not_accepted_retryable"
				a.Substate = "none"
			} else {
				a.State = "refused"
				a.Substate = "none"
				a.RefusalCode = "NOT_ACCEPTED"
			}
		case *pb.LookupOperationResponse_Unresolved:
			a.RefusalAction = value.Unresolved.GetRequiredAction().String()
		}
	}
	var card provider.CardDetail
	summary, readErr := e.Repo.Get(ctx, a.SubjectID, a.SessionID)
	if a.State == "unknown" && !acceptedReceipt && readErr == nil && !summary.Snapshot.Closed {
		adapter, _ := provider.NewV2(p, nil)
		fresh, cardErr := adapter.CardDetail(ctx, b, a.InteractionID)
		if cardErr == nil {
			card = fresh
			if card.Status == "resolved" {
				a.State = "resolved_elsewhere"
				a.Substate = "none"
				a.ResolutionReason = "resolved_elsewhere"
			} else if card.Status == "pending" &&
				card.TurnID == a.ExpectedTurnID && card.ThreadGeneration == a.ExpectedThreadGen && card.ControllerGeneration == a.ControllerGen &&
				(card.ExpiresAt == nil || card.ExpiresAt.After(e.now())) && a.LookupProof != "" {
				if a.ContainsProtectedInput {
					a.Substate = "reentry_required"
				} else {
					cached := e.interactionMemory(a.SubjectID, a.SessionID, a.AttemptID, nil)
					if cached != nil && !a.RetryUsed {
						a.Substate = "retry_same_key"
					}
					clearInteractionAnswer(cached)
				}
			}
		}
	}
	a, err = repo.UpdateInteractionAttemptOutcome(ctx, a)
	if err != nil {
		return ResolveInteractionResult{}, err
	}
	if a.State != "unknown" || acceptedReceipt {
		e.forgetInteraction(a.SubjectID, a.SessionID, a.AttemptID)
	}
	e.interactionFlags(&a)
	e.Wake(a.SubjectID, a.SessionID)
	e.Hub.Publish(a.SubjectID, a.SessionID, "interaction")
	return ResolveInteractionResult{Attempt: a, Card: card}, nil
}

func (e *Engine) RecoverInteraction(ctx context.Context, subject, id, attemptID, action string, in ResolveInteractionInput) (out ResolveInteractionResult, resultErr error) {
	defer func() {
		if out.Card.Permission != nil {
			out.Card.Permission.ClearNativeGrants()
		}
	}()
	dispatchCtx := ctx
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	defer func() {
		for i := range in.Answers {
			clear(in.Answers[i].Answers)
		}
	}()
	if action != "CHECK_STATUS" && action != "RETRY_SAME_KEY" && action != "REENTER" {
		return ResolveInteractionResult{}, ErrInvalid
	}
	repo, ok := e.Repo.(interactionRepository)
	if !ok {
		return ResolveInteractionResult{}, errNotReady
	}
	unlock := e.lockAttempt("interaction\x00" + subject + "\x00" + id)
	defer unlock()
	a, err := repo.GetInteractionAttempt(ctx, subject, id, attemptID)
	if err != nil {
		return ResolveInteractionResult{}, err
	}
	if a.State != "unknown" && a.State != "pending" {
		e.interactionFlags(&a)
		return ResolveInteractionResult{Attempt: a}, nil
	}
	b, p, principal, err := e.operatorBound(ctx, subject, id, true)
	if err != nil {
		return ResolveInteractionResult{}, err
	}
	if a.CredentialID != b.Binding.ControllerBindingID {
		a.OriginalScopeUnavailable = true
		e.interactionFlags(&a)
		return ResolveInteractionResult{Attempt: a}, nil
	}
	if a.RunID != b.Binding.RunID || a.ControllerID != b.Carrier.ControllerID || a.ControllerGen != b.Carrier.Generation || a.PrincipalRef != principal {
		return ResolveInteractionResult{}, ErrConflict
	}
	result, err := e.reconcileInteraction(ctx, repo, p, b, a)
	if err != nil || action == "CHECK_STATUS" || result.Attempt.State != "unknown" {
		return result, err
	}
	a = result.Attempt
	card := result.Card
	if !card.Supported || card.Status != "pending" || card.TurnID != a.ExpectedTurnID || card.ThreadGeneration != a.ExpectedThreadGen || card.InteractionID != a.InteractionID {
		return result, ErrConflict
	}
	if err := verifyOperator(ctx, p, b); err != nil {
		return result, err
	}
	adapter, _ := provider.NewV2(p, nil)
	view, err := adapter.OperatorView(ctx, b)
	if err != nil {
		return result, err
	}
	if !stateFromOperator(view).CanResolve {
		return result, ErrConflict
	}
	var answer *pb.InteractionAnswer
	if action == "REENTER" {
		if !a.ContainsProtectedInput || !a.ReentryRequired {
			return result, ErrConflict
		}
		answer, err = answerForCard(card, in)
	} else {
		if a.ContainsProtectedInput || !a.RetryAllowed {
			return result, ErrConflict
		}
		answer = e.interactionMemory(subject, id, attemptID, nil)
		if answer == nil {
			return result, ErrConflict
		}
		size, e2 := provider.InteractionAnswerSize(a.InteractionKind, answer)
		if e2 != nil || size > card.MaximumResponseBytes {
			clearInteractionAnswer(answer)
			return result, ErrConflict
		}
	}
	if err != nil {
		return result, interactionInputError(err)
	}
	defer clearInteractionAnswer(answer)
	a, err = repo.ClaimInteractionRetry(ctx, subject, id, attemptID, action == "REENTER")
	if err != nil {
		return result, err
	}
	return e.dispatchInteraction(dispatchCtx, repo, p, b, a, card, answer)
}

func (e *Engine) ClearInteractionMemory() {
	e.interactionMu.Lock()
	defer e.interactionMu.Unlock()
	for k, v := range e.interactionAnswers {
		clearInteractionAnswer(v.answer)
		delete(e.interactionAnswers, k)
	}
}
