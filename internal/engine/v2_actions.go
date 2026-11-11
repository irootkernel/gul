package engine

import (
	"context"
	"time"

	clientv2 "github.com/rootkernel/gul/contract/generated/go/clientv2"
	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"github.com/rootkernel/gul/internal/interrupt"
	"github.com/rootkernel/gul/internal/observation"
	"github.com/rootkernel/gul/internal/provider"
	"github.com/rootkernel/gul/internal/session"
	"github.com/rootkernel/gul/internal/sessionclose"
)

type operatorRepository interface {
	FindInterrupt(context.Context, provider.Bound, string) (interrupt.Attempt, bool, error)
	BeginInterrupt(context.Context, provider.Bound, string, string, observation.Stamp) (interrupt.Attempt, bool, error)
	FinishInterrupt(context.Context, string, string) error
	PendingInterrupts(context.Context, provider.Bound) ([]interrupt.Attempt, error)
	FindClose(context.Context, string, string, string) (sessionclose.Attempt, bool, error)
	LatestClose(context.Context, string, string) (sessionclose.Attempt, bool, error)
	BeginClose(context.Context, provider.Bound, sessionclose.Attempt) (sessionclose.Attempt, bool, error)
	SaveClose(context.Context, sessionclose.Attempt) error
	PendingCloses(context.Context, string, string) ([]sessionclose.Attempt, error)
	CloseReference(context.Context, session.Binding, string) (string, error)
}
type RunActionResult struct {
	AttemptID    string
	Status       string
	Action       string
	Code         string
	OperationRef string
}
type OperatorState struct {
	CanResolve, OutcomeUnknown                                                bool
	CanInterrupt, CanClose, RequiresInterruptConsent                          bool
	CanRecover, CanReconcile, Closing, Attention                              bool
	Action, TurnID                                                            string
	CanReleaseWriter                                                          bool
	WriterState, WriterOwnerRef                                               string
	WriterOwned                                                               bool
	ReleaseOutcomeUnknown, OriginalScopeUnavailable, ControllerRefreshPending bool
}

func stateFromOperator(v provider.OperatorView) OperatorState {
	out := OperatorState{TurnID: v.Snapshot.TurnID, Closing: v.Closing(), Action: v.Action(), CanResolve: !v.Closing() && !v.Snapshot.Closed && v.Action() == "NONE"}
	if v.Run == nil || v.Aggregate == nil {
		return out
	}
	out.CanInterrupt = v.Run.RecordCompatibility == pb.RecordCompatibility_RECORD_COMPATIBILITY_MODERN && v.Run.ActiveTurn != nil && !v.Snapshot.Closed && !v.Closing() && v.Action() == "NONE"
	out.CanClose = v.CloseAllowed(true)
	out.RequiresInterruptConsent = out.CanClose && !v.CloseAllowed(false)
	out.CanRecover = v.Action() == "RECOVER_RUN"
	out.CanReconcile = v.Action() == "RECONCILE_RUN"
	out.Attention = out.CanRecover || out.CanReconcile || out.Action == "OPERATOR_REPAIR" || out.Action == "UNSUPPORTED_CONTINUATION"
	return out
}
func (e *Engine) OperatorState(ctx context.Context, subject, id string) (OperatorState, error) {
	if pending, err := e.controllerRefreshPending(ctx, subject, id); err != nil {
		return OperatorState{}, err
	} else if pending {
		return OperatorState{Action: "OPERATOR_REPAIR", Attention: true, ControllerRefreshPending: true}, nil
	}
	local, err := e.Repo.Get(ctx, subject, id)
	if err != nil {
		return OperatorState{}, ErrNotFound
	}
	if local.Snapshot.Closed {
		return OperatorState{Action: "NONE"}, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	b, p, _, err := e.operatorBound(ctx, subject, id, false)
	if err != nil {
		return OperatorState{}, err
	}
	adapter, _ := provider.NewV2(p, nil)
	v, err := adapter.OperatorView(ctx, b)
	if err != nil {
		return OperatorState{}, ErrProviderBlocked
	}
	out := stateFromOperator(v)
	out.CanReleaseWriter = v.ReleaseAllowed()
	out.WriterState = v.Writer.AuthorityState
	out.WriterOwnerRef = OperatorReference(subject, id, "writer-holder", v.Writer.OwnerRunID)
	out.WriterOwned = v.Writer.OwnerRunID != "" && v.Writer.OwnerRunID == b.Binding.RunID
	blockedRelease, originalScopeUnavailable, releaseErr := e.observeReleases(ctx, b, v)
	if releaseErr != nil {
		return OperatorState{}, releaseErr
	}
	out.ReleaseOutcomeUnknown = blockedRelease
	out.OriginalScopeUnavailable = originalScopeUnavailable
	if blockedRelease {
		out.CanReleaseWriter = false
	}
	if repo, ok := e.Repo.(operatorRepository); ok {
		blocked, err := retainedLifecycleRepair(ctx, repo, subject, id, v)
		if err != nil {
			return OperatorState{}, err
		}
		if blocked {
			out.CanClose, out.CanInterrupt, out.CanRecover, out.CanReconcile = false, false, false, false
			out.Action, out.Attention = "OPERATOR_REPAIR", true
		}
	}
	out.Attention = out.Attention || local.Snapshot.Closing && local.Snapshot.Attention
	// Durable uncertainty blocks ordinary actions; named recovery keeps its own
	// authority guard and never releases another operation's original identity.
	if repo, ok := e.Repo.(v2Repository); ok {
		attempts, readErr := repo.ListSessionSubmitAttempts(ctx, subject, id)
		if readErr != nil {
			return OperatorState{}, readErr
		}
		for _, a := range attempts {
			if a.Locked || a.State == "pending" || a.State == "unknown" || a.State == "manual" {
				out.CanInterrupt = false
				out.CanClose = false
				out.CanResolve = false
			}
		}
	}
	if repo, ok := e.Repo.(interactionRepository); ok {
		attempts, readErr := repo.ListSessionInteractionAttempts(ctx, subject, id)
		if readErr != nil {
			return OperatorState{}, readErr
		}
		for _, a := range attempts {
			if a.State == "pending" || a.State == "unknown" {
				out.CanInterrupt = false
				out.CanClose = false
				out.CanResolve = false
			}
		}
	}
	if repo, ok := e.Repo.(operatorRepository); ok {
		closes, err := repo.PendingCloses(ctx, subject, id)
		if err != nil {
			return OperatorState{}, err
		}
		interrupts, err := repo.PendingInterrupts(ctx, b)
		if err != nil {
			return OperatorState{}, err
		}
		if len(closes) > 0 || len(interrupts) > 0 {
			out.CanClose = false
			out.CanInterrupt = false
			out.CanResolve = false
			out.OutcomeUnknown = len(interrupts) > 0 || !v.Closing()
		}
	}
	if !out.CanResolve || out.OutcomeUnknown || out.Action != "NONE" {
		out.CanReleaseWriter = false
	}
	return out, nil
}
func interruptResult(a interrupt.Attempt) RunActionResult {
	status := "unknown"
	if a.State == "resolved" {
		switch a.Outcome {
		case "accepted":
			status = "requested"
		case "rejected":
			status = "rejected"
		case "state_observed":
			status = "state_observed"
		}
	}
	code := ""
	if status == "rejected" {
		code = "PROVIDER_BLOCKED"
	}
	return RunActionResult{AttemptID: a.ID, Status: status, Code: code, Action: "REFRESH_SNAPSHOT"}
}
func (e *Engine) Interrupt(ctx context.Context, subject, id, request string, confirmed bool) (RunActionResult, error) {
	if !safeFileKey.MatchString(request) || !confirmed {
		return RunActionResult{}, ErrInvalid
	}
	repo, ok := e.Repo.(operatorRepository)
	if !ok {
		return RunActionResult{}, errNotReady
	}
	unlock := e.lockAttempt("operator\x00" + subject + "\x00" + id)
	defer unlock()
	b, p, _, err := e.operatorBound(ctx, subject, id, true)
	if err != nil {
		return RunActionResult{}, err
	}
	old, found, err := repo.FindInterrupt(ctx, b, request)
	if err != nil {
		return RunActionResult{}, err
	}
	if found {
		return interruptResult(old), nil
	}
	local, err := e.Repo.Get(ctx, subject, id)
	if err != nil || local.Snapshot.Closed {
		return RunActionResult{}, ErrConflict
	}
	adapter, _ := provider.NewV2(p, nil)
	readCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	v, err := adapter.OperatorView(readCtx, b)
	cancel()
	if err != nil {
		return RunActionResult{}, ErrProviderBlocked
	}
	blocked, err := retainedLifecycleRepair(ctx, repo, subject, id, v)
	if err != nil {
		return RunActionResult{}, err
	}
	if blocked {
		return lifecycleRepairRejection(), nil
	}
	if !stateFromOperator(v).CanInterrupt {
		return RunActionResult{}, ErrConflict
	}
	a, dispatch, err := repo.BeginInterrupt(ctx, b, request, v.Snapshot.TurnID, observation.Stamp{Head: observation.Cursor(v.Snapshot.Head), Run: v.Snapshot.Revision, Writer: v.Run.GetStamp().GetWriterStateRevision(), Interaction: v.Run.GetStamp().GetInteractionStateRevision()})
	if err != nil {
		return RunActionResult{}, ErrAttemptLocked
	}
	if !dispatch {
		return interruptResult(a), nil
	}
	run, carrier := operatorRefs(b)
	call, cancel := context.WithTimeout(ctx, 10*time.Second)
	response, rpcErr := p.InterruptTurn(call, &pb.InterruptTurnRequest{Run: run, Controller: carrier, ExpectedStateRevision: a.Revision})
	cancel()
	outcome := ""
	if rpcErr == nil && response != nil {
		if _, valid := provider.ProjectionFromRunV2(response.Run, b); valid == nil {
			outcome = "accepted"
		}
	} else if d := extractDolgoraeErrorDetail(rpcErr); d != nil && d.OperationKind == pb.OperationKind_OPERATION_KIND_INTERRUPT_TURN && d.Operation == nil && d.Effect == pb.EffectState_EFFECT_STATE_NONE {
		if cls := clientv2.MutationClassification(d); cls == pb.FailureClassification_FAILURE_CLASSIFICATION_REJECTED {
			outcome = "rejected"
		}
	}
	save, finish := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer finish()
	if err = repo.FinishInterrupt(save, a.ID, outcome); err != nil {
		return RunActionResult{AttemptID: a.ID, Status: "unknown", Action: "REFRESH_SNAPSHOT"}, err
	}
	a.DispatchFinished = true
	a.Outcome = outcome
	a.State = "outcome_unknown"
	if outcome != "" {
		a.State = "resolved"
	}
	// The acknowledgement is only "requested". Terminal state is observed later.
	e.Wake(subject, id)
	e.Hub.Publish(subject, id, "action")
	if outcome == "" {
		_ = e.observeInterrupt(save, repo, adapter, b, a)
	}
	return interruptResult(a), nil
}
func (e *Engine) observeInterrupt(ctx context.Context, repo operatorRepository, adapter *provider.V2Adapter, b provider.Bound, a interrupt.Attempt) error {
	if !a.DispatchFinished || a.State != "outcome_unknown" {
		return nil
	}
	v, err := adapter.OperatorView(ctx, b)
	if err != nil {
		return err
	}
	if v.Snapshot.Revision <= a.Revision || v.Snapshot.TurnID == a.TurnID {
		return nil
	}
	after := a.Head
	for page := 0; page < 64; page++ {
		timeline, err := adapter.Timeline(ctx, b, after)
		if err != nil {
			return err
		}
		for _, event := range timeline.Terminals {
			if event.TurnID == a.TurnID && (event.Status == "completed" || event.Status == "failed" || event.Status == "interrupted") {
				return repo.FinishInterrupt(ctx, a.ID, "state_observed")
			}
		}
		if timeline.Next == "" || timeline.Next == after {
			return nil
		}
		after = timeline.Next
	}
	return nil
}

// ObserveSessionActions performs bounded authoritative reads only. It never
// drives settlement with another mutation and cannot replay a tokenless call.
func (e *Engine) ObserveSessionActions(ctx context.Context, subject, id string) error {
	local, err := e.Repo.Get(ctx, subject, id)
	if err != nil {
		return err
	}
	if local.Snapshot.Closed {
		return nil
	}
	repo, ok := e.Repo.(operatorRepository)
	if !ok {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	b, p, _, err := e.operatorBound(ctx, subject, id, false)
	if err != nil {
		return err
	}
	adapter, _ := provider.NewV2(p, nil)
	closes, err := repo.PendingCloses(ctx, subject, id)
	if err != nil {
		return err
	}
	for _, a := range closes {
		if _, err = e.observeClose(ctx, repo, adapter, b, a); err != nil {
			return err
		}
	}
	interrupts, err := repo.PendingInterrupts(ctx, b)
	if err != nil {
		return err
	}
	for _, a := range interrupts {
		if err = e.observeInterrupt(ctx, repo, adapter, b, a); err != nil {
			return err
		}
	}
	return ctx.Err()
}
