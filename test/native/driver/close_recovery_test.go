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

func closeTestRunner(t *testing.T, responses []v2.RunActionStatus) (*runner, *[]string, *int) {
	t.Helper()
	requests := []string{}
	views := 0
	mux := http.NewServeMux()
	mux.Handle(gulv2connect.OperatorServiceGetOperatorStateProcedure, connect.NewUnaryHandler(
		gulv2connect.OperatorServiceGetOperatorStateProcedure,
		func(context.Context, *connect.Request[v2.GetOperatorStateRequest]) (*connect.Response[v2.GetOperatorStateResponse], error) {
			views++
			return connect.NewResponse(&v2.GetOperatorStateResponse{CanClose: true}), nil
		}))
	mux.Handle(gulv2connect.OperatorServiceCloseProcedure, connect.NewUnaryHandler(
		gulv2connect.OperatorServiceCloseProcedure,
		func(_ context.Context, q *connect.Request[v2.CloseRequest]) (*connect.Response[v2.RunActionResponse], error) {
			requests = append(requests, q.Msg.ClientRequestId)
			index := len(requests) - 1
			if index >= len(responses) {
				index = len(responses) - 1
			}
			return connect.NewResponse(&v2.RunActionResponse{Status: responses[index], Action: v2.OperatorAction_OPERATOR_ACTION_REFRESH}), nil
		}))
	mux.Handle(gulv2connect.SessionServiceGetSessionProcedure, connect.NewUnaryHandler(
		gulv2connect.SessionServiceGetSessionProcedure,
		func(context.Context, *connect.Request[v2.GetSessionRequest]) (*connect.Response[v2.GetSessionResponse], error) {
			state := v2.SessionState_SESSION_STATE_CLOSED
			if len(requests) == 1 && responses[0] == v2.RunActionStatus_RUN_ACTION_STATUS_UNKNOWN {
				state = v2.SessionState_SESSION_STATE_IDLE
			}
			return connect.NewResponse(&v2.GetSessionResponse{Session: &v2.SessionSummary{SessionId: "session", State: state}}), nil
		}))
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	evidence, err := os.CreateTemp(t.TempDir(), "close-evidence")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { evidence.Close() })
	return &runner{http: server.Client(), origin: server.URL, evidence: evidence}, &requests, &views
}

func TestUnknownCloseKeepsIdentityAcrossFailureCleanup(t *testing.T) {
	r, requests, views := closeTestRunner(t, []v2.RunActionStatus{v2.RunActionStatus_RUN_ACTION_STATUS_UNKNOWN, v2.RunActionStatus_RUN_ACTION_STATUS_REQUESTED})
	if err := r.close("session", "normal-close"); err == nil {
		t.Fatal("unknown close reported successful")
	}
	if err := r.close("session", "failure-cleanup-new-key"); err != nil {
		t.Fatal(err)
	}
	if len(*requests) != 2 || (*requests)[0] != "normal-close" || (*requests)[1] != "normal-close" {
		t.Fatalf("unknown close changed identity: %v", *requests)
	}
	if *views != 2 {
		t.Fatalf("unexpected consent/recovery observation count: %d", *views)
	}
	if err := r.close("session", "another-cleanup"); err != nil {
		t.Fatal(err)
	}
	if len(*requests) != 2 {
		t.Fatal("observed closed operation dispatched again")
	}
}

func TestDefinitiveCloseRefreshRequiresFreshConsentAndStaysBounded(t *testing.T) {
	r, requests, views := closeTestRunner(t, []v2.RunActionStatus{v2.RunActionStatus_RUN_ACTION_STATUS_REJECTED})
	if err := r.close("session", "normal-close"); err == nil {
		t.Fatal("rejected close succeeded")
	}
	if err := r.close("session", "failure-cleanup-new-key"); err == nil {
		t.Fatal("cached rejection succeeded")
	}
	want := []string{"normal-close", "normal-close-refresh-1", "normal-close-refresh-2", "normal-close-refresh-2"}
	if len(*requests) != len(want) {
		t.Fatalf("requests %v", *requests)
	}
	for index, key := range want {
		if (*requests)[index] != key {
			t.Fatalf("request %d=%q want %q", index, (*requests)[index], key)
		}
	}
	if *views != 3 {
		t.Fatalf("fresh consent contexts=%d want 3", *views)
	}
}
