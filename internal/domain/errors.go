package domain

import (
	gulv2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
	"github.com/rootkernel/gul/contract/port"
)

// BrowserDomainError converts the typed consumer-port disposition to the
// generated Gul browser enums. An unknown internal symbol remains blocked.
func BrowserDomainError(provider port.ProviderError) *gulv2.DomainError {
	code, codeOK := gulv2.ErrorCode_value["ERROR_CODE_"+provider.Code]
	action, actionOK := gulv2.ActionClass_value["ACTION_CLASS_"+provider.Action]
	if !codeOK || !actionOK || code == 0 || action == 0 {
		return &gulv2.DomainError{
			Code:   gulv2.ErrorCode_ERROR_CODE_PROVIDER_BLOCKED,
			Action: gulv2.ActionClass_ACTION_CLASS_OPERATOR_REPAIR,
		}
	}
	return &gulv2.DomainError{Code: gulv2.ErrorCode(code), Action: gulv2.ActionClass(action)}
}
