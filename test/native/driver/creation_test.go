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

func TestFunctionalCreationModeReachesAuthenticatedRequest(t *testing.T) {
	for _, mode := range []v2.SessionMode{v2.SessionMode_SESSION_MODE_READ_ONLY, v2.SessionMode_SESSION_MODE_CAN_EDIT} {
		mux := http.NewServeMux()
		calls := 0
		mux.Handle(gulv2connect.SessionServiceCreateSessionProcedure, connect.NewUnaryHandler(gulv2connect.SessionServiceCreateSessionProcedure, func(_ context.Context, q *connect.Request[v2.CreateSessionRequest]) (*connect.Response[v2.CreateSessionResponse], error) {
			calls++
			if q.Msg.Mode != mode || q.Msg.WorkspaceId != "workspace" || q.Msg.InitialPrompt != "prompt" || q.Msg.ClientAttemptId != "native-create-mode" {
				t.Error("creation request changed", q.Msg)
			}
			return connect.NewResponse(&v2.CreateSessionResponse{Session: &v2.SessionSummary{SessionId: "session"},
				Creation: &v2.CreationAttemptSummary{Status: v2.AttemptStatus_ATTEMPT_STATUS_ACCEPTED}}), nil
		}))
		server := httptest.NewServer(mux)
		evidence, err := os.CreateTemp(t.TempDir(), "evidence")
		if err != nil {
			t.Fatal(err)
		}
		r := &runner{http: server.Client(), origin: server.URL, evidence: evidence}
		if mode == v2.SessionMode_SESSION_MODE_CAN_EDIT {
			r.create("workspace", "mode", "prompt")
		} else {
			r.createMode("workspace", "mode", "prompt", mode)
		}
		server.Close()
		evidence.Close()
		if calls != 1 || len(r.sessions) != 1 || r.sessions[0] != "session" {
			t.Fatal("creation identity or call count changed")
		}
	}
}

func TestCreationRecoveryKeepsOriginalKeyAndRequiresPermission(t *testing.T) {
	for _, mode := range []string{"accepted", "retry", "unresolved", "identity-change"} {
		t.Run(mode, func(t *testing.T) {
			actions := []v2.CreationRecoveryAction{}
			mux := http.NewServeMux()
			mux.Handle(gulv2connect.SessionServiceRecoverCreationProcedure, connect.NewUnaryHandler(gulv2connect.SessionServiceRecoverCreationProcedure, func(_ context.Context, q *connect.Request[v2.RecoverCreationRequest]) (*connect.Response[v2.RecoverCreationResponse], error) {
				if q.Msg.ClientAttemptId != "original" {
					t.Error("recovery changed key")
				}
				actions = append(actions, q.Msg.Action)
				summary := &v2.CreationAttemptSummary{ClientAttemptId: "original", AttemptId: "attempt", Status: v2.AttemptStatus_ATTEMPT_STATUS_ACCEPTED}
				response := &v2.RecoverCreationResponse{Creation: summary, Session: &v2.SessionSummary{SessionId: "session"}}
				if mode == "unresolved" || mode == "identity-change" || (mode == "retry" && len(actions) == 1) {
					summary.Status = v2.AttemptStatus_ATTEMPT_STATUS_UNKNOWN
					response.Session = nil
					summary.Substate = v2.AttemptSubstate_ATTEMPT_SUBSTATE_RECOVERY_NEEDED
					if mode == "retry" {
						summary.RetryAllowed = true
						summary.Substate = v2.AttemptSubstate_ATTEMPT_SUBSTATE_RETRY_SAME_KEY
					}
					if mode == "identity-change" {
						summary.AttemptId = "different"
					}
				}
				return connect.NewResponse(response), nil
			}))
			server := httptest.NewServer(mux)
			defer server.Close()
			evidence, err := os.CreateTemp(t.TempDir(), "evidence")
			if err != nil {
				t.Fatal(err)
			}
			defer evidence.Close()
			r := &runner{http: server.Client(), origin: server.URL, evidence: evidence}
			failed := false
			func() {
				defer func() { failed = recover() != nil }()
				result := r.recoverCreation(&v2.CreateSessionResponse{Creation: &v2.CreationAttemptSummary{ClientAttemptId: "original", AttemptId: "attempt", Status: v2.AttemptStatus_ATTEMPT_STATUS_UNKNOWN}})
				if result.GetSession().GetSessionId() != "session" {
					t.Error("accepted creation lost")
				}
			}()
			if failed != (mode == "unresolved" || mode == "identity-change") {
				t.Fatalf("failed=%v", failed)
			}
			want := 1
			if mode == "retry" {
				want = 2
			}
			if len(actions) != want || actions[0] != v2.CreationRecoveryAction_CREATION_RECOVERY_ACTION_CHECK_STATUS {
				t.Fatalf("actions=%v", actions)
			}
			if want == 2 && actions[1] != v2.CreationRecoveryAction_CREATION_RECOVERY_ACTION_RETRY_SAME_KEY {
				t.Fatal("not original-key retry")
			}
		})
	}
}
