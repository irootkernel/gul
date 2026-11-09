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
