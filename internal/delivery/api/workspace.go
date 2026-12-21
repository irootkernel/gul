package api

import (
	"context"
	"errors"

	"connectrpc.com/connect"
	gulv2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
	"github.com/rootkernel/gul/internal/app"
	"github.com/rootkernel/gul/internal/workspace"
)

// PrincipalResolver is supplied by the authenticated host, never a browser field.
type PrincipalResolver func(context.Context) (app.Principal, error)

type WorkspaceHandler struct {
	Core               *app.Core
	Workspaces         *workspace.Service
	Metadata           *workspace.MetadataService
	Principal          PrincipalResolver
	Boundary           *BrowserBoundary
	ValidateRoots      func([]string) error // Host private-material policy also applies to saved roots.
	OnWorkspaceRemoved func(workspaceID string)
}

func accessError(status connect.Code, message string) error {
	result := connect.NewError(status, errors.New(message))
	if detail, err := connect.NewErrorDetail(&gulv2.DomainError{
		Code: gulv2.ErrorCode_ERROR_CODE_UNAUTHORIZED, Action: gulv2.ActionClass_ACTION_CLASS_ABORT,
	}); err == nil {
		result.AddDetail(detail)
	}
	return result
}

func (h *WorkspaceHandler) access(ctx context.Context) (string, error) {
	if h == nil || h.Core == nil || h.Workspaces == nil || h.Principal == nil {
		return "", accessError(connect.CodeUnauthenticated, "product access unavailable")
	}
	principal, err := h.Principal(ctx)
	if err != nil || principal.Subject == "" {
		return "", accessError(connect.CodeUnauthenticated, "authentication required")
	}
	if err := h.Core.RequireProductAccess(ctx, principal); err != nil {
		if errors.Is(err, app.ErrAccessDenied) {
			return "", accessError(connect.CodePermissionDenied, "product access denied")
		}
		return "", workspaceError(err)
	}
	return principal.Subject, nil
}

func localAccess(ctx context.Context, core *app.Core, resolve PrincipalResolver) (string, error) {
	if core == nil || resolve == nil {
		return "", accessError(connect.CodeUnauthenticated, "product access unavailable")
	}
	principal, err := resolve(ctx)
	if err != nil || principal.Subject == "" {
		return "", accessError(connect.CodeUnauthenticated, "authentication required")
	}
	if err := core.RequireLocalAccess(ctx, principal); err != nil {
		if errors.Is(err, app.ErrAccessDenied) {
			return "", accessError(connect.CodePermissionDenied, "product access denied")
		}
		return "", presentationError(err)
	}
	return principal.Subject, nil
}

func workspaceError(err error) error {
	if errors.Is(err, context.Canceled) {
		return connect.NewError(connect.CodeCanceled, errors.New("workspace request cancelled"))
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return connect.NewError(connect.CodeDeadlineExceeded, errors.New("workspace request timed out"))
	}
	code := gulv2.ErrorCode_ERROR_CODE_PROVIDER_BLOCKED
	action := gulv2.ActionClass_ACTION_CLASS_OPERATOR_REPAIR
	connectCode := connect.CodeFailedPrecondition
	message := "workspace provider blocked"
	switch {
	case errors.Is(err, workspace.ErrProviderUnavailable):
		code, action, connectCode = gulv2.ErrorCode_ERROR_CODE_TRANSPORT_UNAVAILABLE, gulv2.ActionClass_ACTION_CLASS_REFRESH_SNAPSHOT, connect.CodeUnavailable
		message = "workspace provider unavailable"
	case errors.Is(err, workspace.ErrHostSelectionUnavailable):
		code, action, connectCode = gulv2.ErrorCode_ERROR_CODE_WORKSPACE_SELECTION_UNAVAILABLE, gulv2.ActionClass_ACTION_CLASS_OPERATOR_REPAIR, connect.CodeUnavailable
		message = "host workspace selection unavailable"
	case errors.Is(err, workspace.ErrSelectionUnavailable):
		code, action, connectCode = gulv2.ErrorCode_ERROR_CODE_WORKSPACE_SELECTION_UNAVAILABLE, gulv2.ActionClass_ACTION_CLASS_FIX_REQUEST, connect.CodeInvalidArgument
		message = "workspace selection unavailable"
	case errors.Is(err, workspace.ErrWorkspaceUninitialized):
		code = gulv2.ErrorCode_ERROR_CODE_WORKSPACE_NOT_PROVISIONED
		message = "workspace is not initialized"
	case errors.Is(err, workspace.ErrProfileMissing):
		code = gulv2.ErrorCode_ERROR_CODE_PROFILE_MISSING
		message = "workspace profile is unavailable"
	case errors.Is(err, workspace.ErrProfileServerUnavailable):
		code = gulv2.ErrorCode_ERROR_CODE_PROFILE_SERVER_UNAVAILABLE
		message = "profile server unavailable"
	case errors.Is(err, workspace.ErrIdentityMismatch), errors.Is(err, workspace.ErrReattachRequired):
		code = gulv2.ErrorCode_ERROR_CODE_WORKSPACE_IDENTITY_MISMATCH
		action = gulv2.ActionClass_ACTION_CLASS_REFRESH_SNAPSHOT
		message = "workspace reattachment required"
	case errors.Is(err, workspace.ErrPersistenceUnavailable), errors.Is(err, app.ErrPersistenceUnavailable):
		code = gulv2.ErrorCode_ERROR_CODE_PERSISTENCE_UNAVAILABLE
		connectCode = connect.CodeUnavailable
		message = "workspace storage unavailable"
	case errors.Is(err, app.ErrCoreNotRunning):
		code = gulv2.ErrorCode_ERROR_CODE_SOURCE_UNAVAILABLE
		connectCode = connect.CodeUnavailable
		message = "workspace service unavailable"
	case errors.Is(err, app.ErrProviderUnavailable):
		connectCode = connect.CodeUnavailable
		message = "workspace service unavailable"
	}
	result := connect.NewError(connectCode, errors.New(message))
	detail, detailErr := connect.NewErrorDetail(&gulv2.DomainError{Code: code, Action: action})
	if detailErr == nil {
		result.AddDetail(detail)
	}
	return result
}

func presentationError(err error) error {
	if errors.Is(err, context.Canceled) {
		return connect.NewError(connect.CodeCanceled, errors.New("presentation request cancelled"))
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return connect.NewError(connect.CodeDeadlineExceeded, errors.New("presentation request timed out"))
	}
	code := gulv2.ErrorCode_ERROR_CODE_PERSISTENCE_UNAVAILABLE
	action := gulv2.ActionClass_ACTION_CLASS_OPERATOR_REPAIR
	connectCode := connect.CodeUnavailable
	message := "presentation unavailable"
	switch {
	case errors.Is(err, app.ErrCoreNotRunning):
		code, message = gulv2.ErrorCode_ERROR_CODE_SOURCE_UNAVAILABLE, "presentation service unavailable"
	case errors.Is(err, workspace.ErrMetadataBusy):
		code, action, connectCode, message = gulv2.ErrorCode_ERROR_CODE_RUN_STATE_CONFLICT, gulv2.ActionClass_ACTION_CLASS_ABORT, connect.CodeFailedPrecondition, "close or resolve sessions before removing the workspace"
	case errors.Is(err, workspace.ErrMetadataInvalid):
		code, action, connectCode, message = gulv2.ErrorCode_ERROR_CODE_INVALID_REQUEST, gulv2.ActionClass_ACTION_CLASS_FIX_REQUEST, connect.CodeInvalidArgument, "invalid presentation request"
	case errors.Is(err, workspace.ErrMetadataNotFound):
		code, action, connectCode, message = gulv2.ErrorCode_ERROR_CODE_SOURCE_UNAVAILABLE, gulv2.ActionClass_ACTION_CLASS_REFRESH_SNAPSHOT, connect.CodeNotFound, "presentation not found"
	}
	result := connect.NewError(connectCode, errors.New(message))
	if detail, detailErr := connect.NewErrorDetail(&gulv2.DomainError{Code: code, Action: action}); detailErr == nil {
		result.AddDetail(detail)
	}
	return result
}
