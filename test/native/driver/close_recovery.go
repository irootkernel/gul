package main

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"connectrpc.com/connect"
	v2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
)

func closeReadCanObserve(err error) bool {
	switch connect.CodeOf(err) {
	case connect.CodeUnavailable, connect.CodeDeadlineExceeded, connect.CodeFailedPrecondition, connect.CodeResourceExhausted:
		return true
	default:
		return false
	}
}

func closeRecoveryCanObserve(err error) (v2.ErrorCode, bool) {
	var failure *connect.Error
	if !errors.As(err, &failure) {
		return v2.ErrorCode_ERROR_CODE_UNSPECIFIED, false
	}
	code := failure.Code()
	if code != connect.CodeUnavailable && code != connect.CodeDeadlineExceeded && code != connect.CodeResourceExhausted && code != connect.CodeFailedPrecondition {
		return v2.ErrorCode_ERROR_CODE_UNSPECIFIED, false
	}
	var domain *v2.DomainError
	for _, detail := range failure.Details() {
		value, err := detail.Value()
		if err != nil || domain != nil {
			return v2.ErrorCode_ERROR_CODE_UNSPECIFIED, false
		}
		var ok bool
		domain, ok = value.(*v2.DomainError)
		if !ok {
			return v2.ErrorCode_ERROR_CODE_UNSPECIFIED, false
		}
	}
	if code == connect.CodeFailedPrecondition {
		if domain == nil {
			return v2.ErrorCode_ERROR_CODE_UNSPECIFIED, false
		}
		allowed := domain.Code == v2.ErrorCode_ERROR_CODE_PROVIDER_BLOCKED && domain.Action == v2.ActionClass_ACTION_CLASS_OPERATOR_REPAIR ||
			domain.Code == v2.ErrorCode_ERROR_CODE_RUN_STATE_CONFLICT && domain.Action == v2.ActionClass_ACTION_CLASS_REFRESH_SNAPSHOT
		return domain.Code, allowed
	}
	if domain != nil {
		return domain.Code, (domain.Code == v2.ErrorCode_ERROR_CODE_SOURCE_UNAVAILABLE || domain.Code == v2.ErrorCode_ERROR_CODE_TRANSPORT_UNAVAILABLE) && domain.Action == v2.ActionClass_ACTION_CLASS_REFRESH_SNAPSHOT
	}
	return v2.ErrorCode_ERROR_CODE_UNSPECIFIED, true
}

func (r *runner) settleClose(id string, progress *closeProgress) error {
	if progress.ObservationDeadline.IsZero() {
		progress.ObservationDeadline = time.Now().Add(120 * time.Second)
	}
	ctx, cancel := context.WithDeadline(context.Background(), progress.ObservationDeadline)
	defer cancel()
	if progress.RecoveryCalls == nil {
		progress.RecoveryCalls = map[v2.OperatorAction]int{}
	}
	noActionRounds := 0
	for {
		state, err := r.sessionClient().GetSession(ctx, auth(r, &v2.GetSessionRequest{SessionId: id}, false))
		if err == nil && state.Msg.GetSession().GetState() == v2.SessionState_SESSION_STATE_CLOSED {
			r.record("authoritative-closed", state.Msg)
			progress.ObservedClosed = true
			return nil
		}
		if err != nil && !closeReadCanObserve(err) {
			return err
		}

		observed, err := r.operatorClient().GetOperatorState(ctx, auth(r, &v2.GetOperatorStateRequest{SessionId: id}, false))
		if err != nil {
			code := connect.CodeOf(err)
			must(json.NewEncoder(r.evidence).Encode(map[string]any{"kind": "close-operator-state-failure", "session_id": id, "transport_code": code.String()}))
			switch code {
			case connect.CodeUnavailable, connect.CodeDeadlineExceeded, connect.CodeFailedPrecondition, connect.CodeResourceExhausted:
				// Re-observe within the original Close bound. A failed read never
				// supplies permission to dispatch recovery or a replacement Close.
				select {
				case <-ctx.Done():
					return errors.New("authoritative whole-session close remained unreadable within 120s operation bound")
				case <-time.After(time.Second):
					continue
				}
			default:
				return err
			}
		}
		view := observed.Msg
		pollDelay := 100 * time.Millisecond
		r.record("retained-close-recovery-context", view)
		action := view.Action
		permitted := action == v2.OperatorAction_OPERATOR_ACTION_RECOVER && view.CanRecover || action == v2.OperatorAction_OPERATOR_ACTION_RECONCILE && view.CanReconcile
		if permitted && progress.RecoveryObservationOnly {
			noActionRounds = 0
			pollDelay = time.Second
		} else if permitted {
			noActionRounds = 0
			if progress.RecoveryCalls[action] >= 2 {
				return errors.New("named Close recovery remains unknown; no new attempt")
			}
			progress.RecoveryCalls[action]++
			key := progress.Key + "-" + action.String()
			var response *connect.Response[v2.RunActionResponse]
			if action == v2.OperatorAction_OPERATOR_ACTION_RECOVER {
				response, err = r.operatorClient().RecoverRun(ctx, auth(r, &v2.RecoverRunRequest{SessionId: id, ClientRequestId: key, Confirmed: true, InterruptConsent: true}, true))
			} else {
				response, err = r.operatorClient().ReconcileRun(ctx, auth(r, &v2.ReconcileRunRequest{SessionId: id, ClientRequestId: key, Confirmed: true, InterruptConsent: true}, true))
			}
			if err != nil {
				domain, observe := closeRecoveryCanObserve(err)
				if !observe {
					return err
				}
				progress.RecoveryObservationOnly = true
				must(json.NewEncoder(r.evidence).Encode(map[string]any{
					"kind": "close-named-recovery-failure", "session_id": id,
					"close_key": progress.Key, "recovery_key": key, "action": action.String(),
					"transport_code": connect.CodeOf(err).String(), "domain_code": domain.String(),
					"observation_only": true,
				}))
				select {
				case <-ctx.Done():
					return errors.New("original Close remained unsettled after named recovery failure")
				case <-time.After(time.Second):
					continue
				}
			}
			r.record("retained-close-"+action.String(), response.Msg)
			progress.Status = response.Msg.Status
			if progress.Status == v2.RunActionStatus_RUN_ACTION_STATUS_REJECTED {
				return errors.New("named Close recovery rejected")
			}
		} else if action == v2.OperatorAction_OPERATOR_ACTION_EXTERNAL_REPAIR && view.Closing {
			// The retained close may still be completing membership cleanup.
			// Observe only: repair never grants another mutation or a new bound.
			noActionRounds = 0
			pollDelay = time.Second
		} else if action != v2.OperatorAction_OPERATOR_ACTION_WAIT && action != v2.OperatorAction_OPERATOR_ACTION_REFRESH && action != v2.OperatorAction_OPERATOR_ACTION_NONE {
			return errors.New("retained Close requires external repair")
		} else if !view.Closing {
			// The actor may commit Closed between the two public reads.
			// Re-observe without dispatching; persistent no-action still fails.
			latest, readErr := r.sessionClient().GetSession(ctx, auth(r, &v2.GetSessionRequest{SessionId: id}, false))
			if readErr == nil && latest.Msg.GetSession().GetState() == v2.SessionState_SESSION_STATE_CLOSED {
				r.record("authoritative-closed", latest.Msg)
				progress.ObservedClosed = true
				return nil
			}
			noActionRounds++
			if noActionRounds >= 2 {
				return errors.New("retained Close has no permitted recovery action")
			}
		} else {
			noActionRounds = 0
		}
		select {
		case <-ctx.Done():
			return errors.New("authoritative whole-session close exceeded 120s operation bound")
		case <-time.After(pollDelay):
		}
	}
}
