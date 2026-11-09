package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"connectrpc.com/connect"
	v2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
	"github.com/rootkernel/gul/api/generated/go/gul/v2/gulv2connect"
)

func TestCloseNamedRecoveryUsesOnlyAllowedStableIdentity(t *testing.T) {
	for _, mode := range []string{"recover", "reconcile", "recover-unknown", "pending-recover", "read-unavailable", "read-denied", "closed-between-reads", "repair-settling", "repair-timeout", "external", "no-action"} {
		t.Run(mode, func(t *testing.T) {
			closed := false
			closeIDs := []string{}
			recoveryIDs := []string{}
			action := v2.OperatorAction_OPERATOR_ACTION_RECOVER
			if mode == "reconcile" {
				action = v2.OperatorAction_OPERATOR_ACTION_RECONCILE
			}
			if mode == "external" || mode == "repair-settling" || mode == "repair-timeout" {
				action = v2.OperatorAction_OPERATOR_ACTION_EXTERNAL_REPAIR
			}
			if mode == "no-action" || mode == "closed-between-reads" {
				action = v2.OperatorAction_OPERATOR_ACTION_NONE
			}
			operatorReads := 0
			mux := http.NewServeMux()
			mux.Handle(gulv2connect.OperatorServiceGetOperatorStateProcedure, connect.NewUnaryHandler(gulv2connect.OperatorServiceGetOperatorStateProcedure, func(context.Context, *connect.Request[v2.GetOperatorStateRequest]) (*connect.Response[v2.GetOperatorStateResponse], error) {
				operatorReads++
				if len(closeIDs) > 0 && operatorReads == 2 {
					if mode == "read-unavailable" {
						return nil, connect.NewError(connect.CodeUnavailable, nil)
					}
					if mode == "read-denied" {
						return nil, connect.NewError(connect.CodePermissionDenied, nil)
					}
				}
				return connect.NewResponse(&v2.GetOperatorStateResponse{CanClose: len(closeIDs) == 0, Closing: len(closeIDs) > 0 && (mode == "repair-settling" || mode == "repair-timeout"), Action: action, CanRecover: action == v2.OperatorAction_OPERATOR_ACTION_RECOVER, CanReconcile: action == v2.OperatorAction_OPERATOR_ACTION_RECONCILE}), nil
			}))
			mux.Handle(gulv2connect.OperatorServiceCloseProcedure, connect.NewUnaryHandler(gulv2connect.OperatorServiceCloseProcedure, func(_ context.Context, q *connect.Request[v2.CloseRequest]) (*connect.Response[v2.RunActionResponse], error) {
				closeIDs = append(closeIDs, q.Msg.ClientRequestId)
				status := v2.RunActionStatus_RUN_ACTION_STATUS_UNKNOWN
				if mode == "pending-recover" {
					status = v2.RunActionStatus_RUN_ACTION_STATUS_REQUESTED
				}
				return connect.NewResponse(&v2.RunActionResponse{Status: status, Action: v2.OperatorAction_OPERATOR_ACTION_REFRESH}), nil
			}))
			result := func(key string, confirmed, consent bool) *connect.Response[v2.RunActionResponse] {
				if !confirmed || !consent {
					t.Error("recovery lost original consent")
				}
				recoveryIDs = append(recoveryIDs, key)
				status := v2.RunActionStatus_RUN_ACTION_STATUS_CONFIRMED
				if mode == "recover-unknown" && len(recoveryIDs) == 1 {
					status = v2.RunActionStatus_RUN_ACTION_STATUS_UNKNOWN
				} else {
					closed = true
				}
				return connect.NewResponse(&v2.RunActionResponse{Status: status})
			}
			mux.Handle(gulv2connect.OperatorServiceRecoverRunProcedure, connect.NewUnaryHandler(gulv2connect.OperatorServiceRecoverRunProcedure, func(_ context.Context, q *connect.Request[v2.RecoverRunRequest]) (*connect.Response[v2.RunActionResponse], error) {
				return result(q.Msg.ClientRequestId, q.Msg.Confirmed, q.Msg.InterruptConsent), nil
			}))
			mux.Handle(gulv2connect.OperatorServiceReconcileRunProcedure, connect.NewUnaryHandler(gulv2connect.OperatorServiceReconcileRunProcedure, func(_ context.Context, q *connect.Request[v2.ReconcileRunRequest]) (*connect.Response[v2.RunActionResponse], error) {
				return result(q.Msg.ClientRequestId, q.Msg.Confirmed, q.Msg.InterruptConsent), nil
			}))
			sessionReads := 0
			mux.Handle(gulv2connect.SessionServiceGetSessionProcedure, connect.NewUnaryHandler(gulv2connect.SessionServiceGetSessionProcedure, func(context.Context, *connect.Request[v2.GetSessionRequest]) (*connect.Response[v2.GetSessionResponse], error) {
				sessionReads++
				state := v2.SessionState_SESSION_STATE_IDLE
				if closed || (mode == "closed-between-reads" || mode == "repair-settling") && sessionReads >= 2 {
					state = v2.SessionState_SESSION_STATE_CLOSED
				}
				return connect.NewResponse(&v2.GetSessionResponse{Session: &v2.SessionSummary{SessionId: "session", State: state}}), nil
			}))
			server := httptest.NewServer(mux)
			defer server.Close()
			evidence, err := os.CreateTemp(t.TempDir(), "named-close")
			if err != nil {
				t.Fatal(err)
			}
			defer evidence.Close()
			r := &runner{http: server.Client(), origin: server.URL, evidence: evidence}
			if mode == "repair-timeout" {
				r.closes = map[string]*closeProgress{"session": {Key: "original-close", BaseKey: "original-close", ObservationDeadline: time.Now().Add(20 * time.Millisecond)}}
			}
			err = r.close("session", "original-close")
			refusal := mode == "external" || mode == "no-action" || mode == "read-denied" || mode == "repair-timeout"
			if (err != nil) != refusal {
				t.Fatalf("error=%v refusal=%v", err, refusal)
			}
			if len(closeIDs) != 1 || closeIDs[0] != "original-close" {
				t.Fatal("Close identity repeated or changed", closeIDs)
			}
			want := 1
			if mode == "recover-unknown" {
				want = 2
			}
			if refusal || mode == "closed-between-reads" || mode == "repair-settling" {
				want = 0
			}
			if len(recoveryIDs) != want {
				t.Fatal("recovery count", recoveryIDs)
			}
			for _, key := range recoveryIDs {
				if key != "original-close-"+action.String() {
					t.Fatal("named recovery changed identity", recoveryIDs)
				}
			}
			if mode == "read-unavailable" && operatorReads != 3 || mode == "read-denied" && operatorReads != 2 {
				t.Fatal("unexpected failed-state read replay", operatorReads)
			}
			if !refusal && !r.closes["session"].ObservedClosed {
				t.Fatal("recovery confirmation replaced local Closed")
			}
		})
	}
}
