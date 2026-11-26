package domain

import (
	"testing"

	gulv2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
)

func TestBrowserDomainError(t *testing.T) {
	got := BrowserDomainError(ProviderError{Code: "INVALID_REQUEST", Action: "FIX_REQUEST"})
	if got.Code != gulv2.ErrorCode_ERROR_CODE_INVALID_REQUEST || got.Action != gulv2.ActionClass_ACTION_CLASS_FIX_REQUEST {
		t.Fatalf("unexpected mapping: %+v", got)
	}
	unknown := BrowserDomainError(ProviderError{Code: "NO_SUCH_CODE", Action: "NONE"})
	if unknown.Code != gulv2.ErrorCode_ERROR_CODE_PROVIDER_BLOCKED || unknown.Action != gulv2.ActionClass_ACTION_CLASS_OPERATOR_REPAIR {
		t.Fatalf("expected fail-closed blocked error, got %+v", unknown)
	}
}
