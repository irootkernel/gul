package v2fixture

import (
	"testing"

	"connectrpc.com/connect"
	v1 "github.com/rootkernel/gul/api/generated/go/gul/v1"
	v2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
	"github.com/rootkernel/gul/api/generated/go/gul/v2/gulv2connect"
)

func TestPublicRetainedLifecycleRepairIsRejectedWithoutDispatch(t *testing.T) {
	f, workspace := prepared(t)
	c := login(t, f)
	created := createPublic(t, f, c, workspace, "repair", v2.SessionMode_SESSION_MODE_CAN_EDIT)
	id, run := created.Session.SessionId, f.Provider.IDs()[0]
	client := gulv2connect.NewOperatorServiceClient(f.HTTP, f.Host.Origin())
	if err := f.Provider.SetFault(run, "close-rejected", true); err != nil {
		t.Fatal(err)
	}
	first, err := client.Close(t.Context(), authorized(f, c, connect.NewRequest(&v2.CloseRequest{SessionId: id, ClientRequestId: "original", Confirmed: true, InterruptConsent: true}), true))
	if err != nil || first.Msg.Status != v2.RunActionStatus_RUN_ACTION_STATUS_REJECTED || first.Msg.AttemptId == "" {
		t.Fatal(first, err)
	}
	calls := f.Provider.Stats().Calls["CloseRun"]
	for _, key := range []string{"second-client", "third-client"} {
		blocked, err := client.Close(t.Context(), authorized(f, c, connect.NewRequest(&v2.CloseRequest{SessionId: id, ClientRequestId: key, Confirmed: true, InterruptConsent: true}), true))
		if err != nil || blocked.Msg.Status != v2.RunActionStatus_RUN_ACTION_STATUS_REJECTED || blocked.Msg.Action != v2.OperatorAction_OPERATOR_ACTION_EXTERNAL_REPAIR || blocked.Msg.AttemptId != "" || blocked.Msg.Rejection.GetCode() != v1.ErrorCode_ERROR_CODE_PROVIDER_BLOCKED || blocked.Msg.Rejection.GetAction() != v1.ActionClass_ACTION_CLASS_OPERATOR_REPAIR {
			t.Fatal("definitive admission refusal became uncertain", blocked, err)
		}
	}
	if f.Provider.Stats().Calls["CloseRun"] != calls {
		t.Fatal("retained repair dispatched another CloseRun")
	}
	duplicate, err := client.Close(t.Context(), authorized(f, c, connect.NewRequest(&v2.CloseRequest{SessionId: id, ClientRequestId: "original", Confirmed: true, InterruptConsent: true}), true))
	if err != nil || duplicate.Msg.AttemptId != first.Msg.AttemptId || duplicate.Msg.Status != first.Msg.Status || f.Provider.Stats().Calls["CloseRun"] != calls {
		t.Fatal("original receipt changed", duplicate, err)
	}
}
