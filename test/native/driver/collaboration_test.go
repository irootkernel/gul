package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"connectrpc.com/connect"
	v2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
	"github.com/rootkernel/gul/api/generated/go/gul/v2/gulv2connect"
)

func TestCollaborationFailureSettlementNeverUsesGenericMutationBeforeDispatch(t *testing.T) {
	for _, hasAttempt := range []bool{false, true} {
		t.Run(map[bool]string{false: "protocol-failure", true: "ineligible"}[hasAttempt], func(t *testing.T) {
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
				calls++
				http.Error(w, "unexpected fallback effect", 500)
			}))
			defer server.Close()
			r := &runner{http: server.Client(), origin: server.URL}
			if hasAttempt {
				r.closes = map[string]*closeProgress{"session": {Key: "original", Dispatched: false}}
			}
			if err := r.settleFunctionalSession(collaborationCase, "session"); err == nil || calls != 0 {
				t.Fatal("C1 failed custody dispatched Close/Recover/observation", err, calls)
			}
		})
	}
}

func TestCollaborationCloseKeepsRequiredConsentAndNeverResendsAfterLoss(t *testing.T) {
	for _, mode := range []string{"confirmed", "lost", "consent-required", "ineligible"} {
		t.Run(mode, func(t *testing.T) {
			calls := []string{}
			closed := false
			mux := http.NewServeMux()
			mux.Handle(gulv2connect.OperatorServiceGetOperatorStateProcedure, connect.NewUnaryHandler(gulv2connect.OperatorServiceGetOperatorStateProcedure, func(context.Context, *connect.Request[v2.GetOperatorStateRequest]) (*connect.Response[v2.GetOperatorStateResponse], error) {
				return connect.NewResponse(&v2.GetOperatorStateResponse{CanClose: mode != "ineligible", RequiresInterruptConsent: mode == "consent-required"}), nil
			}))
			mux.Handle(gulv2connect.OperatorServiceCloseProcedure, connect.NewUnaryHandler(gulv2connect.OperatorServiceCloseProcedure, func(_ context.Context, q *connect.Request[v2.CloseRequest]) (*connect.Response[v2.RunActionResponse], error) {
				if q.Msg.InterruptConsent != (mode == "consent-required") || !q.Msg.Confirmed {
					t.Error("C1 Close changed its required consent or lost confirmation")
				}
				calls = append(calls, q.Msg.ClientRequestId)
				closed = true
				if mode == "lost" {
					return nil, connect.NewError(connect.CodeUnavailable, nil)
				}
				return connect.NewResponse(&v2.RunActionResponse{Status: v2.RunActionStatus_RUN_ACTION_STATUS_CONFIRMED}), nil
			}))
			mux.Handle(gulv2connect.SessionServiceGetSessionProcedure, connect.NewUnaryHandler(gulv2connect.SessionServiceGetSessionProcedure, func(context.Context, *connect.Request[v2.GetSessionRequest]) (*connect.Response[v2.GetSessionResponse], error) {
				state := v2.SessionState_SESSION_STATE_IDLE
				if closed {
					state = v2.SessionState_SESSION_STATE_CLOSED
				}
				return connect.NewResponse(&v2.GetSessionResponse{Session: &v2.SessionSummary{SessionId: "session", State: state}, SendEligible: !closed}), nil
			}))
			server := httptest.NewServer(mux)
			defer server.Close()
			evidence, err := os.CreateTemp(t.TempDir(), "collaboration-close")
			if err != nil {
				t.Fatal(err)
			}
			defer evidence.Close()
			r := &runner{http: server.Client(), origin: server.URL, evidence: evidence}
			err = r.collaborationClose("session", "original")
			if mode == "ineligible" {
				if err == nil || len(calls) != 0 {
					t.Fatal("non-idle state dispatched normal Close", err, calls)
				}
				return
			}
			if (err != nil) != (mode == "lost") {
				t.Fatal("unexpected original Close outcome", err)
			}
			if err = r.settleFunctionalSession(collaborationCase, "session"); err != nil {
				t.Fatal(err)
			}
			if len(calls) != 1 || calls[0] != "original" || !r.closes["session"].ObservedClosed {
				t.Fatal("original Close was replaced or not observed", calls)
			}
		})
	}
}
