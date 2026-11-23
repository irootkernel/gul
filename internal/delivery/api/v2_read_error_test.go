package api

import (
	"context"
	"errors"
	"strings"
	"testing"

	"connectrpc.com/connect"
	v2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	session "github.com/rootkernel/gul/internal/controller/model"
	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/provider"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
)

func stagedAPIRPC(t *testing.T, code connect.Code, detail proto.Message) *connect.Error {
	t.Helper()
	out := connect.NewError(code, errors.New("PRIVATE-MESSAGE /private/carrier/SECRET"))
	if detail != nil {
		d, err := connect.NewErrorDetail(detail)
		if err != nil {
			t.Fatal(err)
		}
		out.AddDetail(d)
	}
	return out
}
func TestV2ReadFailureClosedMappingAndPrivacy(t *testing.T) {
	conflict := &pb.DolgoraeErrorDetail{DetailVersion: 2, DolgoraeErrorCode: "RUN_STATE_CONFLICT", OperationKind: pb.OperationKind_OPERATION_KIND_GET_RUN, Effect: pb.EffectState_EFFECT_STATE_NONE, Classification: pb.FailureClassification_FAILURE_CLASSIFICATION_REJECTED, RetryClassification: pb.RetryClassification_RETRY_CLASSIFICATION_FORBIDDEN, RecoveryClassification: pb.RecoveryClassification_RECOVERY_CLASSIFICATION_SNAPSHOT_REQUIRED, Action: pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_REFRESH_SNAPSHOT, RunId: proto.String("bound-root")}
	terminal := proto.Clone(conflict).(*pb.DolgoraeErrorDetail)
	terminal.DolgoraeErrorCode = "CONTROLLER_MISMATCH"
	terminal.OperationKind = pb.OperationKind_OPERATION_KIND_VERIFY_CONTROLLER
	terminal.RecoveryClassification = pb.RecoveryClassification_RECOVERY_CLASSIFICATION_NONE
	terminal.Action = pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_FIX_REQUEST
	for _, test := range []struct {
		name   string
		stage  provider.ReadStage
		cause  error
		status connect.Code
		code   v2.ErrorCode
		action v2.ActionClass
	}{
		{"read conflict", provider.ReadRun, stagedAPIRPC(t, connect.CodeAborted, conflict), connect.CodeFailedPrecondition, v2.ErrorCode_ERROR_CODE_RUN_STATE_CONFLICT, v2.ActionClass_ACTION_CLASS_REFRESH_SNAPSHOT},
		{"unavailable", provider.ReadRun, stagedAPIRPC(t, connect.CodeUnavailable, nil), connect.CodeUnavailable, v2.ErrorCode_ERROR_CODE_TRANSPORT_UNAVAILABLE, v2.ActionClass_ACTION_CLASS_REFRESH_SNAPSHOT},
		{"deadline", provider.ReadRun, context.DeadlineExceeded, connect.CodeDeadlineExceeded, v2.ErrorCode_ERROR_CODE_DEADLINE_EXCEEDED, v2.ActionClass_ACTION_CLASS_REFRESH_SNAPSHOT},
		{"canceled", provider.ReadRun, context.Canceled, connect.CodeCanceled, v2.ErrorCode_ERROR_CODE_SOURCE_UNAVAILABLE, v2.ActionClass_ACTION_CLASS_ABORT},
		{"controller", provider.ReadVerifyController, errors.Join(stagedAPIRPC(t, connect.CodePermissionDenied, terminal), context.DeadlineExceeded), connect.CodeFailedPrecondition, v2.ErrorCode_ERROR_CODE_CONTROLLER_MISMATCH, v2.ActionClass_ACTION_CLASS_OPERATOR_REPAIR},
		{"missing carrier", provider.ReadController, stagedAPIRPC(t, connect.CodeUnauthenticated, nil), connect.CodeUnauthenticated, v2.ErrorCode_ERROR_CODE_UNAUTHORIZED, v2.ActionClass_ACTION_CLASS_ABORT},
		{"integrity", provider.ReadRun, stagedAPIRPC(t, connect.CodeDataLoss, nil), connect.CodeFailedPrecondition, v2.ErrorCode_ERROR_CODE_PROVIDER_BLOCKED, v2.ActionClass_ACTION_CLASS_OPERATOR_REPAIR},
		{"invalid projection", provider.ReadRun, provider.ErrInvalid, connect.CodeFailedPrecondition, v2.ErrorCode_ERROR_CODE_PROTOCOL_INCOMPATIBLE, v2.ActionClass_ACTION_CLASS_OPERATOR_REPAIR},
		{"foreign session", provider.ReadSession, engine.ErrNotFound, connect.CodeNotFound, v2.ErrorCode_ERROR_CODE_SOURCE_UNAVAILABLE, v2.ActionClass_ACTION_CLASS_REFRESH_SNAPSHOT},
		{"missing binding", provider.ReadBinding, session.ErrNotFound, connect.CodeNotFound, v2.ErrorCode_ERROR_CODE_SOURCE_UNAVAILABLE, v2.ActionClass_ACTION_CLASS_REFRESH_SNAPSHOT},
		{"local conflict", provider.ReadBinding, engine.ErrConflict, connect.CodeFailedPrecondition, v2.ErrorCode_ERROR_CODE_RUN_STATE_CONFLICT, v2.ActionClass_ACTION_CLASS_REFRESH_SNAPSHOT},
		{"invalid stored read", provider.ReadBinding, engine.ErrInvalid, connect.CodeFailedPrecondition, v2.ErrorCode_ERROR_CODE_PROVIDER_BLOCKED, v2.ActionClass_ACTION_CLASS_OPERATOR_REPAIR},
		{"unknown", provider.ReadReadiness, errors.New("PRIVATE-MESSAGE"), connect.CodeFailedPrecondition, v2.ErrorCode_ERROR_CODE_PROVIDER_BLOCKED, v2.ActionClass_ACTION_CLASS_OPERATOR_REPAIR},
		{"replacement fence", provider.ReadRun, provider.ErrResultReadReplaced, connect.CodeFailedPrecondition, v2.ErrorCode_ERROR_CODE_RUN_STATE_CONFLICT, v2.ActionClass_ACTION_CLASS_REFRESH_SNAPSHOT},
		{"unknown stage", 0, engine.ErrConflict, connect.CodeFailedPrecondition, v2.ErrorCode_ERROR_CODE_PROVIDER_BLOCKED, v2.ActionClass_ACTION_CLASS_OPERATOR_REPAIR},
		{"invalid before transport", provider.ReadRun, errors.Join(provider.ErrInvalid, stagedAPIRPC(t, connect.CodeUnavailable, nil)), connect.CodeFailedPrecondition, v2.ErrorCode_ERROR_CODE_PROTOCOL_INCOMPATIBLE, v2.ActionClass_ACTION_CLASS_OPERATOR_REPAIR},
		{"transport before invalid", provider.ReadRun, errors.Join(stagedAPIRPC(t, connect.CodeUnavailable, nil), provider.ErrInvalid), connect.CodeFailedPrecondition, v2.ErrorCode_ERROR_CODE_PROTOCOL_INCOMPATIBLE, v2.ActionClass_ACTION_CLASS_OPERATOR_REPAIR},
		{"authority before transport", provider.ReadController, errors.Join(engine.ErrProviderBlocked, stagedAPIRPC(t, connect.CodeUnavailable, nil)), connect.CodeFailedPrecondition, v2.ErrorCode_ERROR_CODE_PROVIDER_BLOCKED, v2.ActionClass_ACTION_CLASS_OPERATOR_REPAIR},
		{"transport before authority", provider.ReadController, errors.Join(stagedAPIRPC(t, connect.CodeUnavailable, nil), engine.ErrProviderBlocked), connect.CodeFailedPrecondition, v2.ErrorCode_ERROR_CODE_PROVIDER_BLOCKED, v2.ActionClass_ACTION_CLASS_OPERATOR_REPAIR},
		{"authority with deadline", provider.ReadController, errors.Join(engine.ErrProviderBlocked, context.DeadlineExceeded), connect.CodeFailedPrecondition, v2.ErrorCode_ERROR_CODE_PROVIDER_BLOCKED, v2.ActionClass_ACTION_CLASS_OPERATOR_REPAIR},
		{"transient RPC before terminal RPC", provider.ReadVerifyController, errors.Join(stagedAPIRPC(t, connect.CodeUnavailable, nil), stagedAPIRPC(t, connect.CodePermissionDenied, terminal)), connect.CodeFailedPrecondition, v2.ErrorCode_ERROR_CODE_PROVIDER_BLOCKED, v2.ActionClass_ACTION_CLASS_OPERATOR_REPAIR},
		{"terminal RPC before transient RPC", provider.ReadVerifyController, errors.Join(stagedAPIRPC(t, connect.CodePermissionDenied, terminal), stagedAPIRPC(t, connect.CodeUnavailable, nil)), connect.CodeFailedPrecondition, v2.ErrorCode_ERROR_CODE_PROVIDER_BLOCKED, v2.ActionClass_ACTION_CLASS_OPERATOR_REPAIR},
		{"timeline conflict", provider.ReadTimeline, engine.ErrConflict, connect.CodeFailedPrecondition, v2.ErrorCode_ERROR_CODE_RUN_STATE_CONFLICT, v2.ActionClass_ACTION_CLASS_REFRESH_SNAPSHOT},
		{"timeline blocked", provider.ReadTimeline, engine.ErrProviderBlocked, connect.CodeFailedPrecondition, v2.ErrorCode_ERROR_CODE_PROVIDER_BLOCKED, v2.ActionClass_ACTION_CLASS_OPERATOR_REPAIR},
		{"interactions snapshot race", provider.ReadInteractions, provider.ErrSnapshotRace, connect.CodeFailedPrecondition, v2.ErrorCode_ERROR_CODE_RUN_STATE_CONFLICT, v2.ActionClass_ACTION_CLASS_REFRESH_SNAPSHOT},
	} {
		t.Run(test.name, func(t *testing.T) {
			staged := provider.ReadFailed(test.stage, "bound-root", test.cause)
			err := readError(staged)
			operator := operatorWriteError(staged)
			if operator.Error() != err.Error() {
				t.Fatal("Interaction translation lost staged diagnostics", operator, err)
			}
			var rpc *connect.Error
			if !errors.As(err, &rpc) || rpc.Code() != test.status || len(rpc.Details()) != 1 {
				t.Fatal(err)
			}
			msg, e := rpc.Details()[0].Value()
			d, ok := msg.(*v2.DomainError)
			if e != nil || !ok || d.Code != test.code || d.Action != test.action {
				t.Fatal(msg, e)
			}
			var operatorRPC *connect.Error
			if !errors.As(operator, &operatorRPC) || operatorRPC.Code() != rpc.Code() || len(operatorRPC.Details()) != 1 {
				t.Fatal("Interaction translation changed status or detail", operator)
			}
			operatorDetail, operatorErr := operatorRPC.Details()[0].Value()
			if operatorErr != nil || !proto.Equal(operatorDetail, d) {
				t.Fatal("Interaction translation changed staged domain error", operatorDetail, operatorErr)
			}
			if strings.Contains(err.Error(), "PRIVATE") || strings.Contains(err.Error(), "/private") || strings.Contains(err.Error(), "bound-root") || !strings.Contains(err.Error(), test.stage.String()) {
				t.Fatal("unsafe or missing diagnostic stage", err)
			}
			if !errors.Is(staged, test.cause) {
				t.Fatal("private cause discarded")
			}
		})
	}
	for _, detail := range []proto.Message{
		&anypb.Any{TypeUrl: "type.googleapis.com/" + string(proto.MessageName(&pb.DolgoraeErrorDetail{})), Value: []byte{0xff}},
		&pb.GetRunRequest{},
	} {
		cause := stagedAPIRPC(t, connect.CodeUnavailable, detail)
		err := readError(provider.ReadFailed(provider.ReadRun, "bound-root", cause)).(*connect.Error)
		d, _ := err.Details()[0].Value()
		if d.(*v2.DomainError).Action != v2.ActionClass_ACTION_CLASS_OPERATOR_REPAIR {
			t.Fatal("present invalid detail was treated as status-only")
		}
	}
}
