package api

import (
	"connectrpc.com/connect"
	v1 "github.com/rootkernel/gul/api/generated/go/gul/v1"
	v2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
	rpc "github.com/rootkernel/gul/api/generated/go/gul/v2/gulv2connect"
	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/provider"
	"strings"
	"testing"
)

func TestV2RunActionRejectionCarriesOnlyClosedDomainFields(t *testing.T) {
	for _, input := range []struct {
		code, action string
		wantCode     v1.ErrorCode
		wantAction   v1.ActionClass
		wantOperator v2.OperatorAction
	}{
		{"PROVIDER_BLOCKED", "REFRESH_SNAPSHOT", v1.ErrorCode_ERROR_CODE_PROVIDER_BLOCKED, v1.ActionClass_ACTION_CLASS_REFRESH_SNAPSHOT, v2.OperatorAction_OPERATOR_ACTION_REFRESH},
		{"RUN_STATE_CONFLICT", "REFRESH_SNAPSHOT", v1.ErrorCode_ERROR_CODE_RUN_STATE_CONFLICT, v1.ActionClass_ACTION_CLASS_REFRESH_SNAPSHOT, v2.OperatorAction_OPERATOR_ACTION_REFRESH},
		{"CONTROLLER_MISMATCH", "OPERATOR_REPAIR", v1.ErrorCode_ERROR_CODE_CONTROLLER_MISMATCH, v1.ActionClass_ACTION_CLASS_OPERATOR_REPAIR, v2.OperatorAction_OPERATOR_ACTION_EXTERNAL_REPAIR},
		{"INVALID_REQUEST", "OPERATOR_REPAIR", v1.ErrorCode_ERROR_CODE_INVALID_REQUEST, v1.ActionClass_ACTION_CLASS_OPERATOR_REPAIR, v2.OperatorAction_OPERATOR_ACTION_EXTERNAL_REPAIR},
		{"private-provider-code", "private-provider-action", v1.ErrorCode_ERROR_CODE_PROVIDER_BLOCKED, v1.ActionClass_ACTION_CLASS_OPERATOR_REPAIR, v2.OperatorAction_OPERATOR_ACTION_EXTERNAL_REPAIR},
	} {
		out := operatorRunActionResponse(engine.RunActionResult{AttemptID: "local-attempt", Status: "rejected", Code: input.code, Action: input.action})
		if out.Rejection == nil || out.Rejection.Code != input.wantCode || out.Rejection.Action != input.wantAction || out.Action != input.wantOperator {
			t.Fatalf("rejection code/action diverged: %+v", out)
		}
		if strings.Contains(out.String(), "private-provider") {
			t.Fatal("provider payload crossed response boundary")
		}
	}
	for _, status := range []string{"in_progress", "requested", "confirmed", "unknown", "recovery_required", "state_observed"} {
		if out := operatorRunActionResponse(engine.RunActionResult{Status: status, Code: "INVALID_REQUEST", Action: "REFRESH_SNAPSHOT"}); out.Rejection != nil {
			t.Fatalf("non-rejected status %s acquired rejection", status)
		}
	}
}

func TestV2OperatorBoundaryRequiresOwnSessionAndCSRF(t *testing.T) {
	f, _ := readFixture(t)
	token, csrf := loginFixture(t, f, "")
	client := rpc.NewOperatorServiceClient(f.server.Client(), f.server.URL)
	for _, credentials := range [][2]string{{"", csrf}, {token, ""}} {
		if _, err := client.GetOperatorState(t.Context(), authHeaders(f, &v2.GetOperatorStateRequest{SessionId: "v2-session"}, credentials[0], credentials[1])); err == nil {
			t.Fatal("operator read bypassed auth/CSRF")
		}
		if _, err := client.ResolveInteraction(t.Context(), authHeaders(f, &v2.ResolveInteractionRequest{SessionId: "v2-session"}, credentials[0], credentials[1])); err == nil {
			t.Fatal("interaction bypassed auth/CSRF")
		}
		if _, err := client.Interrupt(t.Context(), authHeaders(f, &v2.InterruptRequest{SessionId: "v2-session", Confirmed: true}, credentials[0], credentials[1])); err == nil {
			t.Fatal("Stop bypassed auth/CSRF")
		}
		if _, err := client.ReleaseWriter(t.Context(), authHeaders(f, &v2.ReleaseWriterRequest{SessionId: "v2-session", ClientRequestId: "release", Confirmed: true}, credentials[0], credentials[1])); err == nil {
			t.Fatal("writer release bypassed auth/CSRF")
		}
		if _, err := client.Close(t.Context(), authHeaders(f, &v2.CloseRequest{SessionId: "v2-session", Confirmed: true}, credentials[0], credentials[1])); err == nil {
			t.Fatal("Close bypassed auth/CSRF")
		}
		if _, err := client.RecoverRun(t.Context(), authHeaders(f, &v2.RecoverRunRequest{SessionId: "v2-session", Confirmed: true}, credentials[0], credentials[1])); err == nil {
			t.Fatal("Recover bypassed auth/CSRF")
		}
		if _, err := client.ReconcileRun(t.Context(), authHeaders(f, &v2.ReconcileRunRequest{SessionId: "v2-session", Confirmed: true}, credentials[0], credentials[1])); err == nil {
			t.Fatal("Reconcile bypassed auth/CSRF")
		}
	}
	if _, err := client.ListInteractions(t.Context(), authHeaders(f, &v2.ListInteractionsRequest{SessionId: "foreign"}, token, csrf)); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatal("foreign interactions", err)
	}
	if _, err := client.GetOperatorState(t.Context(), authHeaders(f, &v2.GetOperatorStateRequest{SessionId: "foreign"}, token, csrf)); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatal("foreign operator state", err)
	}
}

func TestV2OperatorReceiptKeepsAcceptanceAndUnknownDistinct(t *testing.T) {
	for _, status := range []string{"pending", "resolved"} {
		for _, resolution := range []string{"accepted", "provider_failed", "expired", "cancelled"} {
			card := provider.CardDetail{InteractionID: "interaction", Kind: "command", Status: status, Supported: status == "pending", ResolutionState: "resolved_elsewhere"}
			a := engine.InteractionAttempt{InteractionID: "interaction", State: "accepted", ReceiptID: "own-receipt", ResolutionReason: resolution}
			got := operatorCardWithAttempts("subject", "session", card, []engine.InteractionAttempt{a})
			want := map[string]v2.InteractionState{"accepted": v2.InteractionState_INTERACTION_STATE_ACKNOWLEDGED, "provider_failed": v2.InteractionState_INTERACTION_STATE_PROVIDER_FAILED, "expired": v2.InteractionState_INTERACTION_STATE_EXPIRED, "cancelled": v2.InteractionState_INTERACTION_STATE_CANCELLED}[resolution]
			if got.State != want || got.Supported || len(got.Decisions) != 0 || got.State == v2.InteractionState_INTERACTION_STATE_RESOLVED_ELSEWHERE || operatorAttempt("subject", "session", a).Resolution != want {
				t.Fatal("own receipt attributed elsewhere or answerable again", got)
			}
		}
	}
	a := engine.InteractionAttempt{InteractionID: "interaction", State: "unknown"}
	if got := operatorAttempt("subject", "session", a); got.Status != v2.AttemptStatus_ATTEMPT_STATUS_UNKNOWN || got.Resolution != v2.InteractionState_INTERACTION_STATE_UNSPECIFIED {
		t.Fatal("unresolved answer promoted", got)
	}
	card := provider.CardDetail{InteractionID: "interaction", Kind: "command", Status: "resolved", ResolutionState: "resolved_elsewhere"}
	if got := operatorCardWithAttempts("subject", "session", card, nil); got.State != v2.InteractionState_INTERACTION_STATE_RESOLVED_ELSEWHERE {
		t.Fatal("elsewhere result lost", got)
	}
}

func TestV2OperatorInputErrorRequiresProvenNoDispatch(t *testing.T) {
	for _, input := range []struct {
		err    error
		code   connect.Code
		domain v1.ErrorCode
		action v1.ActionClass
	}{
		{engine.ErrInteractionInputRejected, connect.CodeInvalidArgument, v1.ErrorCode_ERROR_CODE_INVALID_REQUEST, v1.ActionClass_ACTION_CLASS_FIX_REQUEST},
		{engine.ErrInvalid, connect.CodeUnavailable, v1.ErrorCode_ERROR_CODE_SOURCE_UNAVAILABLE, v1.ActionClass_ACTION_CLASS_REFRESH_SNAPSHOT},
	} {
		err := operatorWriteError(input.err).(*connect.Error)
		if err.Code() != input.code || len(err.Details()) != 1 {
			t.Fatal("unsafe input error classification", err)
		}
		detail, decodeErr := err.Details()[0].Value()
		domain, ok := detail.(*v1.DomainError)
		if decodeErr != nil || !ok || domain.Code != input.domain || domain.Action != input.action {
			t.Fatal("unsafe error detail", detail, decodeErr)
		}
	}
}

func TestV2OperatorWireRejectsUnknownAndClearsProtectedValues(t *testing.T) {
	q := &v2.ResolveInteractionRequest{SessionId: "s", Answers: []*v2.InteractionAnswer{{QuestionId: "q", Values: []string{"protected-canary"}}}}
	if !cleanOperatorMessage(q) {
		t.Fatal("valid typed input refused")
	}
	q.Answers[0].ProtoReflect().SetUnknown([]byte{0xf8, 0x7f, 1})
	if cleanOperatorMessage(q) {
		t.Fatal("nested unknown fields admitted")
	}
	clearAnswers(q.Answers)
	if len(q.Answers[0].Values) != 0 || strings.Contains(q.String(), "protected-canary") {
		t.Fatal("owned input not cleared")
	}
}
