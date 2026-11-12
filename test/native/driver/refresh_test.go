package main

import (
	"errors"
	"testing"

	"connectrpc.com/connect"
	gulv2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
)

func TestRefreshConflictRequiresExplicitTypedNoDispatchConflict(t *testing.T) {
	for _, test := range []struct {
		name   string
		code   connect.Code
		domain gulv2.ErrorCode
		action gulv2.ActionClass
		want   bool
	}{
		{"explicit refresh", connect.CodeFailedPrecondition, gulv2.ErrorCode_ERROR_CODE_RUN_STATE_CONFLICT, gulv2.ActionClass_ACTION_CLASS_REFRESH_SNAPSHOT, true},
		{"provider repair", connect.CodeFailedPrecondition, gulv2.ErrorCode_ERROR_CODE_PROVIDER_BLOCKED, gulv2.ActionClass_ACTION_CLASS_OPERATOR_REPAIR, false},
		{"conflict requiring repair", connect.CodeFailedPrecondition, gulv2.ErrorCode_ERROR_CODE_RUN_STATE_CONFLICT, gulv2.ActionClass_ACTION_CLASS_OPERATOR_REPAIR, false},
		{"transport unknown", connect.CodeUnavailable, gulv2.ErrorCode_ERROR_CODE_RUN_STATE_CONFLICT, gulv2.ActionClass_ACTION_CLASS_REFRESH_SNAPSHOT, false},
		{"lost response", connect.CodeDeadlineExceeded, gulv2.ErrorCode_ERROR_CODE_RUN_STATE_CONFLICT, gulv2.ActionClass_ACTION_CLASS_REFRESH_SNAPSHOT, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			failure := connect.NewError(test.code, errors.New("public failure"))
			detail, err := connect.NewErrorDetail(&gulv2.DomainError{Code: test.domain, Action: test.action})
			if err != nil {
				t.Fatal(err)
			}
			failure.AddDetail(detail)
			if got := refreshConflict(failure); got != test.want {
				t.Fatalf("refresh=%v want %v", got, test.want)
			}
		})
	}
	if refreshConflict(errors.New("not a typed public rejection")) {
		t.Fatal("untyped error retried")
	}
	if refreshConflict(connect.NewError(connect.CodeFailedPrecondition, errors.New("missing proof"))) {
		t.Fatal("missing detail retried")
	}
}
