package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	v2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
	rpc "github.com/rootkernel/gul/api/generated/go/gul/v2/gulv2connect"
)

func recoveryDomainError(code connect.Code, domain v2.ErrorCode, action v2.ActionClass) error {
	err := connect.NewError(code, errors.New("fixture recovery failure"))
	detail, e := connect.NewErrorDetail(&v2.DomainError{Code: domain, Action: action})
	if e != nil {
		panic(e)
	}
	err.AddDetail(detail)
	return err
}

func TestCloseRecoveryObservationRequiresTypedPermittedFailure(t *testing.T) {
	blocked := recoveryDomainError(connect.CodeFailedPrecondition, v2.ErrorCode_ERROR_CODE_PROVIDER_BLOCKED, v2.ActionClass_ACTION_CLASS_OPERATOR_REPAIR)
	duplicate := recoveryDomainError(connect.CodeFailedPrecondition, v2.ErrorCode_ERROR_CODE_PROVIDER_BLOCKED, v2.ActionClass_ACTION_CLASS_OPERATOR_REPAIR)
	detail, _ := connect.NewErrorDetail(&v2.DomainError{Code: v2.ErrorCode_ERROR_CODE_PROVIDER_BLOCKED, Action: v2.ActionClass_ACTION_CLASS_OPERATOR_REPAIR})
	duplicate.(*connect.Error).AddDetail(detail)
	for _, test := range []struct {
		err     error
		observe bool
	}{
		{connect.NewError(connect.CodeUnavailable, nil), true},
		{blocked, true},
		{recoveryDomainError(connect.CodeFailedPrecondition, v2.ErrorCode_ERROR_CODE_RUN_STATE_CONFLICT, v2.ActionClass_ACTION_CLASS_REFRESH_SNAPSHOT), true},
		{connect.NewError(connect.CodeFailedPrecondition, nil), false},
		{recoveryDomainError(connect.CodeFailedPrecondition, v2.ErrorCode_ERROR_CODE_PROVIDER_BLOCKED, v2.ActionClass_ACTION_CLASS_FIX_REQUEST), false},
		{duplicate, false},
		{connect.NewError(connect.CodePermissionDenied, nil), false},
		{connect.NewError(connect.CodeInvalidArgument, nil), false},
	} {
		if _, observe := closeRecoveryCanObserve(test.err); observe != test.observe {
			t.Fatal(test.err, observe)
		}
	}
}

func TestCloseRecoveryFailureObservesOriginalIntentWithoutMoreMutations(t *testing.T) {
	for _, mode := range []string{"eventual", "cleanup", "timeout", "recovery-denied", "session-denied", "operator-invalid"} {
		t.Run(mode, func(t *testing.T) {
			var guard sync.Mutex
			var closes, recoveries []string
			afterFailureReads, operatorReads := 0, 0
			restoreClosed := false
			mux := http.NewServeMux()
			mux.Handle(rpc.OperatorServiceGetOperatorStateProcedure, connect.NewUnaryHandler(rpc.OperatorServiceGetOperatorStateProcedure, func(context.Context, *connect.Request[v2.GetOperatorStateRequest]) (*connect.Response[v2.GetOperatorStateResponse], error) {
				guard.Lock()
				defer guard.Unlock()
				if len(closes) > 0 && mode == "operator-invalid" {
					return nil, connect.NewError(connect.CodeInvalidArgument, nil)
				}
				operatorReads++
				action := v2.OperatorAction_OPERATOR_ACTION_RECOVER
				if len(recoveries) > 0 && operatorReads%2 == 0 {
					action = v2.OperatorAction_OPERATOR_ACTION_RECONCILE
				}
				return connect.NewResponse(&v2.GetOperatorStateResponse{CanClose: len(closes) == 0, Closing: len(closes) > 0, Action: action, CanRecover: action == v2.OperatorAction_OPERATOR_ACTION_RECOVER, CanReconcile: action == v2.OperatorAction_OPERATOR_ACTION_RECONCILE}), nil
			}))
			mux.Handle(rpc.OperatorServiceCloseProcedure, connect.NewUnaryHandler(rpc.OperatorServiceCloseProcedure, func(_ context.Context, q *connect.Request[v2.CloseRequest]) (*connect.Response[v2.RunActionResponse], error) {
				guard.Lock()
				defer guard.Unlock()
				closes = append(closes, q.Msg.ClientRequestId)
				return connect.NewResponse(&v2.RunActionResponse{Status: v2.RunActionStatus_RUN_ACTION_STATUS_UNKNOWN}), nil
			}))
			recoverFailure := func(key string) (*connect.Response[v2.RunActionResponse], error) {
				guard.Lock()
				defer guard.Unlock()
				recoveries = append(recoveries, key)
				if mode == "recovery-denied" {
					return nil, connect.NewError(connect.CodePermissionDenied, nil)
				}
				return nil, recoveryDomainError(connect.CodeFailedPrecondition, v2.ErrorCode_ERROR_CODE_PROVIDER_BLOCKED, v2.ActionClass_ACTION_CLASS_OPERATOR_REPAIR)
			}
			mux.Handle(rpc.OperatorServiceRecoverRunProcedure, connect.NewUnaryHandler(rpc.OperatorServiceRecoverRunProcedure, func(_ context.Context, q *connect.Request[v2.RecoverRunRequest]) (*connect.Response[v2.RunActionResponse], error) {
				return recoverFailure(q.Msg.ClientRequestId)
			}))
			mux.Handle(rpc.OperatorServiceReconcileRunProcedure, connect.NewUnaryHandler(rpc.OperatorServiceReconcileRunProcedure, func(_ context.Context, q *connect.Request[v2.ReconcileRunRequest]) (*connect.Response[v2.RunActionResponse], error) {
				return recoverFailure(q.Msg.ClientRequestId)
			}))
			mux.Handle(rpc.SessionServiceGetSessionProcedure, connect.NewUnaryHandler(rpc.SessionServiceGetSessionProcedure, func(context.Context, *connect.Request[v2.GetSessionRequest]) (*connect.Response[v2.GetSessionResponse], error) {
				guard.Lock()
				defer guard.Unlock()
				if mode == "session-denied" {
					return nil, connect.NewError(connect.CodePermissionDenied, nil)
				}
				state := v2.SessionState_SESSION_STATE_IDLE
				if len(recoveries) > 0 {
					afterFailureReads++
					if mode == "cleanup" && !restoreClosed {
						return nil, connect.NewError(connect.CodePermissionDenied, nil)
					}
					if restoreClosed || mode == "eventual" && afterFailureReads >= 3 {
						state = v2.SessionState_SESSION_STATE_CLOSED
					}
				}
				return connect.NewResponse(&v2.GetSessionResponse{Session: &v2.SessionSummary{SessionId: "session", State: state}}), nil
			}))
			server := httptest.NewServer(mux)
			defer server.Close()
			evidence, err := os.CreateTemp(t.TempDir(), "close-observation")
			if err != nil {
				t.Fatal(err)
			}
			defer evidence.Close()
			r := &runner{http: server.Client(), origin: server.URL, evidence: evidence}
			var deadline time.Time
			if mode == "timeout" {
				deadline = time.Now().Add(2 * time.Second)
				r.closes = map[string]*closeProgress{"session": {Key: "original-close", BaseKey: "original-close", ObservationDeadline: deadline}}
			}
			err = r.close("session", "original-close")
			if (err == nil) != (mode == "eventual") {
				t.Fatal(mode, err)
			}
			progress := r.closes["session"]
			if mode == "cleanup" {
				if !progress.RecoveryObservationOnly {
					t.Fatal("observation latch missing")
				}
				deadline = progress.ObservationDeadline
				guard.Lock()
				restoreClosed = true
				guard.Unlock()
				if err := r.close("session", "replacement-cleanup-key"); err != nil {
					t.Fatal(err)
				}
				if progress.ObservationDeadline != deadline {
					t.Fatal("cleanup extended original bound")
				}
			}
			if mode == "timeout" && progress.ObservationDeadline != deadline {
				t.Fatal("failure extended original bound")
			}
			guard.Lock()
			defer guard.Unlock()
			if len(closes) != 1 || closes[0] != "original-close" {
				t.Fatal("original Close repeated or replaced", closes)
			}
			want := 1
			if mode == "session-denied" || mode == "operator-invalid" {
				want = 0
			}
			if len(recoveries) != want {
				t.Fatal("recovery mutated after failure", recoveries)
			}
			if want == 1 && recoveries[0] != "original-close-"+v2.OperatorAction_OPERATOR_ACTION_RECOVER.String() {
				t.Fatal(recoveries)
			}
			if mode == "eventual" || mode == "cleanup" {
				if !progress.ObservedClosed {
					t.Fatal("success without authoritative Closed")
				}
			}
		})
	}
}
