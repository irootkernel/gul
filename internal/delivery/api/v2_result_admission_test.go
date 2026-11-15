package api

import (
	"context"
	"errors"
	"testing"

	"connectrpc.com/connect"
	v2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/provider"
)

func TestResultReadFailuresKeepTypedRepairAndRefresh(t *testing.T) {
	for _, test := range []struct {
		cause  error
		code   connect.Code
		domain v2.ErrorCode
		action v2.ActionClass
	}{
		{engine.ErrResultUnavailable, connect.CodeFailedPrecondition, v2.ErrorCode_ERROR_CODE_SOURCE_UNAVAILABLE, v2.ActionClass_ACTION_CLASS_OPERATOR_REPAIR},
		{provider.ErrResultReadReplaced, connect.CodeFailedPrecondition, v2.ErrorCode_ERROR_CODE_RUN_STATE_CONFLICT, v2.ActionClass_ACTION_CLASS_REFRESH_SNAPSHOT},
		{errors.New("provider transport failure"), connect.CodeUnavailable, v2.ErrorCode_ERROR_CODE_SOURCE_UNAVAILABLE, v2.ActionClass_ACTION_CLASS_REFRESH_SNAPSHOT},
	} {
		err := readError(test.cause)
		if connect.CodeOf(err) != test.code {
			t.Fatal(err)
		}
		var rpcErr *connect.Error
		if !errors.As(err, &rpcErr) || len(rpcErr.Details()) != 1 {
			t.Fatal(err)
		}
		detail, err := rpcErr.Details()[0].Value()
		if err != nil {
			t.Fatal(err)
		}
		domain, ok := detail.(*v2.DomainError)
		if !ok || domain.Code != test.domain || domain.Action != test.action {
			t.Fatal(detail)
		}
	}
	for _, test := range []struct {
		cause error
		code  connect.Code
	}{{context.Canceled, connect.CodeCanceled}, {context.DeadlineExceeded, connect.CodeDeadlineExceeded}} {
		if err := readError(test.cause); connect.CodeOf(err) != test.code {
			t.Fatal(err)
		}
	}
}
