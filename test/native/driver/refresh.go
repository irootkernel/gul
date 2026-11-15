package main

import (
	"context"
	"errors"
	"time"

	"connectrpc.com/connect"
	v2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
)

type closeProgress struct {
	Key, BaseKey            string
	Status                  v2.RunActionStatus
	Refreshes               int
	ObservedClosed          bool
	Dispatched              bool
	RecoveryCalls           map[v2.OperatorAction]int
	RecoveryObservationOnly bool
	ObservationDeadline     time.Time
}

func refreshConflict(err error) bool {
	var failure *connect.Error
	if !errors.As(err, &failure) || failure.Code() != connect.CodeFailedPrecondition {
		return false
	}
	for _, detail := range failure.Details() {
		value, decodeErr := detail.Value()
		domain, ok := value.(*v2.DomainError)
		if decodeErr == nil && ok && domain.Code == v2.ErrorCode_ERROR_CODE_RUN_STATE_CONFLICT &&
			domain.Action == v2.ActionClass_ACTION_CLASS_REFRESH_SNAPSHOT {
			return true
		}
	}
	return false
}

func (r *runner) waitSendEligible(id string) {
	deadline := time.Now().Add(5 * time.Second)
	for {
		state, err := r.sessionClient().GetSession(context.Background(), auth(r, &v2.GetSessionRequest{SessionId: id}, false))
		if err == nil && state.Msg.SendEligible {
			return
		}
		if time.Now().After(deadline) {
			panic("fresh public Send eligibility did not converge within 5s")
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func (r *runner) waitCloseEligible(id string) error {
	deadline := time.Now().Add(5 * time.Second)
	for {
		state, err := r.operatorClient().GetOperatorState(context.Background(), auth(r, &v2.GetOperatorStateRequest{SessionId: id}, false))
		if err == nil && state.Msg.CanClose {
			r.record("fresh-close-consent-context", state.Msg)
			return nil
		}
		if err != nil {
			return err
		}
		if time.Now().After(deadline) {
			return errors.New("fresh public Close eligibility did not converge within 5s")
		}
		time.Sleep(100 * time.Millisecond)
	}
}
