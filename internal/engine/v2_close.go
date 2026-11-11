package engine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	clientv2 "github.com/rootkernel/gul/contract/generated/go/clientv2"
	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"github.com/rootkernel/gul/contract/port"
	"github.com/rootkernel/gul/internal/provider"
	"github.com/rootkernel/gul/internal/sessionclose"
)

func closeResult(a sessionclose.Attempt) RunActionResult {
	return RunActionResult{AttemptID: a.ID, Status: string(a.Outcome.Status), Action: a.Outcome.NextAction, Code: a.Outcome.Code, OperationRef: a.Outcome.OperationRef}
}
func (e *Engine) Close(ctx context.Context, subject, id, request string, confirmed, interrupt bool) (RunActionResult, error) {
	return e.runLifecycleAction(ctx, subject, id, request, sessionclose.Close, confirmed, interrupt)
}
func (e *Engine) RecoverRun(ctx context.Context, subject, id, request string) (RunActionResult, error) {
	return e.runLifecycleAction(ctx, subject, id, request, sessionclose.Recover, true, false)
}
func (e *Engine) ReconcileRun(ctx context.Context, subject, id, request string) (RunActionResult, error) {
	return e.runLifecycleAction(ctx, subject, id, request, sessionclose.Reconcile, true, false)
}
func (e *Engine) runLifecycleAction(ctx context.Context, subject, id, request string, kind sessionclose.Kind, confirmed, interrupt bool) (RunActionResult, error) {
	if !safeFileKey.MatchString(request) || !confirmed {
		return RunActionResult{}, ErrInvalid
	}
	repo, ok := e.Repo.(operatorRepository)
	if !ok {
		return RunActionResult{}, errNotReady
	}
	unlock := e.lockAttempt("operator\x00" + subject + "\x00" + id)
	defer unlock()
	sum := sha256.Sum256([]byte(string(kind) + "\x00" + id + "\x00" + map[bool]string{false: "complete", true: "abort"}[interrupt]))
	digest := hex.EncodeToString(sum[:])
	// Duplicate handling precedes runtime readiness and all provider reads.
	if old, found, err := repo.FindClose(ctx, subject, id, request); err != nil {
		return RunActionResult{}, err
	} else if found {
		if old.RequestSHA256 != digest || old.Kind != kind || old.Interrupt != interrupt {
			return RunActionResult{}, ErrConflict
		}
		if !old.DispatchFinished || old.Outcome.Status == sessionclose.Confirmed || old.Outcome.Status == sessionclose.Rejected {
			return closeResult(old), nil
		}
		b, p, _, err := e.operatorBound(ctx, subject, id, true)
		if err != nil {
			return closeResult(old), err
		}
		adapter, _ := provider.NewV2(p, nil)
		read, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		return e.observeClose(read, repo, adapter, b, old)
	}
	b, p, _, err := e.operatorBound(ctx, subject, id, false)
	if err != nil {
		return RunActionResult{}, err
	}
	adapter, _ := provider.NewV2(p, nil)
	read, cancel := context.WithTimeout(ctx, 5*time.Second)
	v, err := adapter.OperatorView(read, b)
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
	switch kind {
	case sessionclose.Close:
		if !v.CloseAllowed(interrupt) {
			return RunActionResult{}, ErrConflict
		}
	case sessionclose.Recover:
		if v.Action() != "RECOVER_RUN" {
			return RunActionResult{}, ErrConflict
		}
	case sessionclose.Reconcile:
		if v.Action() != "RECONCILE_RUN" {
			return RunActionResult{}, ErrConflict
		}
	default:
		return RunActionResult{}, ErrInvalid
	}
	a := sessionclose.Attempt{ID: uuid.NewString(), SubjectID: subject, SessionID: id, RequestID: request, RequestSHA256: digest, Kind: kind, Interrupt: interrupt, CreatedAt: e.now().UTC(), AuthoritySHA256: lifecycleAuthoritySHA256(v)}
	a, dispatch, err := repo.BeginClose(ctx, b, a)
	if errors.Is(err, sessionclose.ErrRepairRequired) {
		return lifecycleRepairRejection(), nil
	}
	if err != nil {
		return RunActionResult{}, ErrAttemptLocked
	}
	if !dispatch {
		return closeResult(a), nil
	}
	run, carrier := operatorRefs(b)
	budget := 60 * time.Second
	if kind == sessionclose.Close {
		budget = 10 * time.Second
	}
	call, cancel := context.WithTimeout(ctx, budget)
	var response *pb.RunMutationResponse
	switch kind {
	case sessionclose.Close:
		response, err = p.CloseRun(call, &pb.CloseRunRequest{Run: run, Controller: carrier, Interrupt: interrupt, ExpectedStateRevision: v.Snapshot.Revision})
	case sessionclose.Recover:
		response, err = p.RecoverRun(call, &pb.RecoverRunRequest{Run: run, Controller: carrier, ExpectedStateRevision: v.Snapshot.Revision})
	case sessionclose.Reconcile:
		response, err = p.ReconcileRun(call, &pb.ReconcileRunRequest{Run: run, Controller: carrier, ExpectedStateRevision: v.Snapshot.Revision})
	}
	cancel()
	a.DispatchFinished = true
	a.Outcome = sessionclose.Outcome{AttemptID: a.ID, Status: sessionclose.OutcomeUnknown, Code: "OUTCOME_UNKNOWN", NextAction: "REFRESH_SNAPSHOT"}
	if err == nil && response != nil {
		if _, valid := provider.ProjectionFromRunV2(response.Run, b); valid == nil {
			a.Outcome.Status = sessionclose.InProgress
			a.Outcome.Code = ""
			a.Outcome.NextAction = "WAIT"
		}
	} else if d := extractDolgoraeErrorDetail(err); d != nil && d.Operation == nil && d.OperationKind == lifecycleOperationKind(kind) {
		if d.GetDolgoraeErrorCode() == "SESSION_CLOSE_IN_PROGRESS" {
			a.Outcome.Status = sessionclose.InProgress
			a.Outcome.Code = ""
			a.Outcome.NextAction = "WAIT"
		} else if clientv2.MutationClassification(d) == pb.FailureClassification_FAILURE_CLASSIFICATION_REJECTED && d.Effect == pb.EffectState_EFFECT_STATE_NONE {
			a.Outcome.Status = sessionclose.Rejected
			a.Outcome.Code = port.MapErrorCode(d.GetDolgoraeErrorCode())
			a.Outcome.NextAction = lifecycleRejectionAction(d.GetAction())
		}
	}
	save, finish := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer finish()
	if err = repo.SaveClose(save, a); err != nil {
		return closeResult(a), err
	}
	e.Wake(subject, id)
	e.Hub.Publish(subject, id, "action")
	if a.Outcome.Status == sessionclose.Rejected {
		return closeResult(a), nil
	}
	return e.observeClose(save, repo, adapter, b, a)
}

// Bind rejection eligibility to stable checked authority, excluding capture
// timestamps, heartbeats and consumed event cursors. A genuine authority change
// permits re-evaluation; reloading a client alone cannot create that change.
func lifecycleAuthoritySHA256(v provider.OperatorView) string {
	raw, _ := json.Marshal([]any{v.Snapshot.Revision, v.Snapshot.TurnID, v.Run.GetStamp().GetWriterStateRevision(), v.Run.GetStamp().GetInteractionStateRevision(), v.Run.GetController().GetControllerId(), v.Run.GetController().GetGeneration(), v.Run.GetRecordCompatibility(), v.Run.GetBackgroundExecution().GetState(), v.ProgressSignature()})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func retainedLifecycleRepair(ctx context.Context, repo operatorRepository, subject, id string, v provider.OperatorView) (bool, error) {
	a, found, err := repo.LatestClose(ctx, subject, id)
	if err != nil {
		return false, err
	}
	return found && a.DispatchFinished && a.Outcome.Status == sessionclose.Rejected && a.Outcome.NextAction == "OPERATOR_REPAIR" && a.AuthoritySHA256 != "" && a.AuthoritySHA256 == lifecycleAuthoritySHA256(v), nil
}

// A retained no-effect rejection denies admission without creating an attempt.
func lifecycleRepairRejection() RunActionResult {
	return RunActionResult{Status: string(sessionclose.Rejected), Code: "PROVIDER_BLOCKED", Action: "OPERATOR_REPAIR"}
}

func lifecycleRejectionAction(action pb.RequiredClientAction) string {
	switch action {
	case pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_REFRESH_SNAPSHOT:
		return "REFRESH_SNAPSHOT"
	case pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_WAIT:
		return "WAIT"
	case pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_RECOVER_RUN:
		return "RECOVER_RUN"
	case pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_RECONCILE_RUN:
		return "RECONCILE_RUN"
	default:
		return "OPERATOR_REPAIR"
	}
}
func lifecycleOperationKind(kind sessionclose.Kind) pb.OperationKind {
	switch kind {
	case sessionclose.Close:
		return pb.OperationKind_OPERATION_KIND_CLOSE_RUN
	case sessionclose.Recover:
		return pb.OperationKind_OPERATION_KIND_RECOVER_RUN
	case sessionclose.Reconcile:
		return pb.OperationKind_OPERATION_KIND_RECONCILE_RUN
	}
	return 0
}
func (e *Engine) observeClose(ctx context.Context, repo operatorRepository, adapter *provider.V2Adapter, b provider.Bound, a sessionclose.Attempt) (RunActionResult, error) {
	v, err := adapter.OperatorView(ctx, b)
	if err != nil {
		return closeResult(a), nil
	}
	// Preserve the first observed upstream close identity across gateway changes.
	if operation := v.Aggregate.GetCloseOperationId(); operation != "" {
		ref, err := repo.CloseReference(ctx, b.Binding, operation)
		if err != nil {
			return closeResult(a), err
		}
		if a.Outcome.OperationRef != "" && a.Outcome.OperationRef != ref {
			return closeResult(a), nil
		}
		a.Outcome.OperationRef = ref
	}
	action := v.Action()
	a.Outcome.Code = ""
	switch {
	case action == "OPERATOR_REPAIR" || action == "UNSUPPORTED_CONTINUATION":
		a.Outcome.Status = sessionclose.RecoveryRequired
		a.Outcome.Code = "OPERATOR_ACTION_REQUIRED"
		a.Outcome.NextAction = "OPERATOR_REPAIR"
	case action == "RECOVER_RUN" || action == "RECONCILE_RUN":
		a.Outcome.Status = sessionclose.RecoveryRequired
		a.Outcome.NextAction = action
	case a.Kind == sessionclose.Close && a.Outcome.OperationRef != "" && v.Terminal(a.Interrupt):
		a.Outcome.Status = sessionclose.Confirmed
		a.Outcome.NextAction = "ABORT"
	case a.Kind != sessionclose.Close && (v.Terminal(false) || v.Terminal(true)):
		a.Outcome.Status = sessionclose.Confirmed
		a.Outcome.NextAction = "ABORT"
	case a.Kind != sessionclose.Close && !v.Closing() && action == "NONE" && !v.Snapshot.Closed &&
		(v.Run.Lifecycle == pb.RunLifecycle_RUN_LIFECYCLE_IDLE || v.Run.Lifecycle == pb.RunLifecycle_RUN_LIFECYCLE_PAUSED) &&
		v.Run.GetRecovery().GetState() == pb.RecoveryState_RECOVERY_STATE_NOT_REQUIRED && v.Aggregate.UnknownOutcomeTaskCount == 0:
		a.Outcome.Status = sessionclose.Confirmed
		a.Outcome.NextAction = "ABORT"
	case v.Aggregate.CloseProgress == pb.SessionCloseProgress_SESSION_CLOSE_PROGRESS_SETTLING:
		a.Outcome.Status = sessionclose.InProgress
		a.Outcome.NextAction = "WAIT"
	default:
		a.Outcome.Status = sessionclose.OutcomeUnknown
		a.Outcome.NextAction = "REFRESH_SNAPSHOT"
	}
	// Keep terminal proof pending until its local snapshot is durable. A newer
	// actor revision may invalidate this observation before the writer commits.
	pending := a
	if a.Outcome.Status == sessionclose.Confirmed {
		pending.Outcome.Status = sessionclose.InProgress
		pending.Outcome.NextAction = "REFRESH_SNAPSHOT"
	}
	if err = repo.SaveClose(ctx, pending); err != nil {
		return closeResult(pending), err
	}
	// Final local closure comes only from all independent terminal projections.
	// This never resolves Submit/Interaction attempts or removes their material.
	snapshot := v.Snapshot
	snapshot.Closed = a.Kind == sessionclose.Close && a.Outcome.Status == sessionclose.Confirmed
	snapshot.Closing = v.Closing() && !snapshot.Closed
	snapshot.CloseProgressSignature = v.ProgressSignature()
	snapshot.At = e.now().UTC()
	snapshot.Attention = action != "NONE"
	batch := Batch{BindingID: b.Binding.ControllerBindingID, Snapshot: snapshot, Health: "READY", PreserveEventCursor: true}
	// Authority commits retain the independently ingested history state. Neither
	// history paging nor original downloads share this observation deadline.
	if err = e.Repo.Commit(ctx, b.Binding.SubjectID, b.Binding.ID, batch); err != nil {
		if errors.Is(err, ErrClosedSnapshot) && a.Kind != sessionclose.Close && a.Outcome.Status == sessionclose.Confirmed {
			// Another terminal observation already committed local Closed.
			// Confirm this observed recovery without replacing that snapshot.
			if err = repo.SaveClose(ctx, a); err != nil {
				return closeResult(pending), err
			}
			e.Hub.Publish(b.Binding.SubjectID, b.Binding.ID, "action")
			return closeResult(a), nil
		}
		if errors.Is(err, ErrConflict) {
			// The original key remains pending for a fresh read, never a new RPC.
			return closeResult(pending), nil
		}
		return closeResult(pending), err
	}
	if a.Outcome.Status == sessionclose.Confirmed {
		if err = repo.SaveClose(ctx, a); err != nil {
			return closeResult(pending), err
		}
	}
	e.Hub.Publish(b.Binding.SubjectID, b.Binding.ID, "action")
	e.mu.Lock()
	actor := e.actors[key(b.Binding.SubjectID, b.Binding.ID)]
	e.mu.Unlock()
	if actor != nil {
		e.observeCandidate(actor, Summary{SubjectID: b.Binding.SubjectID, ID: b.Binding.ID, Snapshot: snapshot})
		if snapshot.Closed {
			actor.mu.Lock()
			actor.cards = nil
			actor.mu.Unlock()
			e.scheduleHistory(actor, b)
		}
	}
	return closeResult(a), nil
}
