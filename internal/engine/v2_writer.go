package engine

import (
	"context"
	"strconv"
	"time"

	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"github.com/rootkernel/gul/internal/operation"
	"github.com/rootkernel/gul/internal/provider"
)

type writerRepositoryV2 interface {
	FindV2Release(context.Context, string, string, string) (operation.MutationAttempt, bool, error)
	BeginV2Release(context.Context, provider.Bound, string, uint64, provider.WriterStatusV2) (operation.MutationAttempt, bool, error)
	PendingV2Releases(context.Context, string, string) ([]operation.MutationAttempt, error)
	FinishV2Release(context.Context, string, string) error
}

func releaseResult(a operation.MutationAttempt) RunActionResult {
	status := "unknown"
	if a.State == "resolved" {
		status = "state_observed"
	}
	return RunActionResult{AttemptID: a.OperationID, Status: status, Action: "REFRESH_SNAPSHOT"}
}

func (e *Engine) observeReleases(ctx context.Context, b provider.Bound, v provider.OperatorView) (bool, bool, error) {
	repo, ok := e.Repo.(writerRepositoryV2)
	if !ok {
		return false, false, nil
	}
	attempts, err := repo.PendingV2Releases(ctx, b.Binding.SubjectID, b.Binding.ID)
	if err != nil {
		return true, false, err
	}
	blocked, unavailable := false, false
	for _, a := range attempts {
		exact := a.TargetRef == b.Binding.RunID && len(a.ControllerReferences) == 1 && a.ControllerReferences[0].BindingID == b.Binding.ControllerBindingID && a.ControllerReferences[0].ExpectedControllerID == b.Carrier.ControllerID
		if !exact || !a.WriterDispatchFinished || !v.ReleaseObserved(a.TargetRef, a.WriterRunRevisionBefore, a.WriterRevisionBefore) {
			blocked = true
			unavailable = unavailable || !exact
			continue
		}
		if err := repo.FinishV2Release(ctx, a.OperationID, "writer_state:"+strconv.FormatUint(v.Writer.StateRevision, 10)); err != nil {
			return true, unavailable, err
		}
	}
	return blocked, unavailable, nil
}

func (e *Engine) HasUnresolvedRelease(ctx context.Context, subject, id string) (bool, error) {
	if r, ok := e.Repo.(writerRepositoryV2); ok {
		a, err := r.PendingV2Releases(ctx, subject, id)
		return len(a) != 0, err
	}
	return false, nil
}

func (e *Engine) ReleaseWriter(ctx context.Context, subject, id, request string, confirmed bool) (RunActionResult, error) {
	if !safeFileKey.MatchString(request) || !confirmed {
		return RunActionResult{}, ErrInvalid
	}
	unlock := e.lockAttempt("session-submit\x00" + subject + "\x00" + id)
	defer unlock()
	unlockOperator := e.lockAttempt("operator\x00" + subject + "\x00" + id)
	defer unlockOperator()
	unlockInteraction := e.lockAttempt("interaction\x00" + subject + "\x00" + id)
	defer unlockInteraction()
	repo, ok := e.Repo.(writerRepositoryV2)
	if !ok {
		return RunActionResult{}, errNotReady
	}
	// Original local identity is read before current eligibility. A duplicate
	// request can observe but can never dispatch another tokenless RPC.
	old, found, err := repo.FindV2Release(ctx, subject, id, request)
	if err != nil {
		return RunActionResult{}, err
	}
	if found {
		return releaseResult(old), nil
	}
	b, p, _, err := e.operatorBound(ctx, subject, id, false)
	if err != nil {
		return RunActionResult{}, err
	}
	writer, ok := p.(provider.WriterPortV2)
	if !ok {
		return RunActionResult{}, ErrProviderBlocked
	}
	adapter, _ := provider.NewV2(p, nil)
	read, cancel := context.WithTimeout(ctx, 5*time.Second)
	v, err := adapter.OperatorView(read, b)
	cancel()
	if err != nil {
		return RunActionResult{}, ErrProviderBlocked
	}
	blocked, _, err := e.observeReleases(ctx, b, v)
	if err != nil {
		return RunActionResult{}, err
	}
	if blocked || !v.ReleaseAllowed() {
		return RunActionResult{}, ErrConflict
	}
	// Existing operator guards and storage's atomic overlap check retain all
	// unresolved Submit/Interaction/lifecycle effects.
	if state, err := e.OperatorState(ctx, subject, id); err != nil || state.OutcomeUnknown || !state.CanReleaseWriter {
		return RunActionResult{}, ErrConflict
	}
	a, dispatch, err := repo.BeginV2Release(ctx, b, request, v.Run.StateRevision, v.Writer)
	if err != nil {
		return RunActionResult{}, ErrAttemptLocked
	}
	if !dispatch {
		return releaseResult(a), nil
	}
	run, carrier := operatorRefs(b)
	call, cancel := context.WithTimeout(ctx, 15*time.Second)
	_, _ = writer.ReleaseWriter(call, &pb.ReleaseWriterRequest{Run: run, Controller: carrier, ExpectedStateRevision: v.Run.StateRevision})
	cancel()
	// All post-send errors/refusals/acknowledgements await current-state proof.
	// No error text or fabricated operation identity can retire uncertainty.
	save, finish := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer finish()
	if err := repo.FinishV2Release(save, a.OperationID, ""); err != nil {
		return releaseResult(a), err
	}
	fresh, err := adapter.OperatorView(save, b)
	if err == nil {
		_, _, _ = e.observeReleases(save, b, fresh)
	}
	current, _, err := repo.FindV2Release(save, subject, id, request)
	if err != nil {
		return releaseResult(a), err
	}
	e.Wake(subject, id)
	e.Hub.Publish(subject, id, "action")
	return releaseResult(current), nil
}
