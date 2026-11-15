package api

import (
	"errors"

	"connectrpc.com/connect"
	"github.com/rootkernel/gul/contract/port"
	session "github.com/rootkernel/gul/internal/controller/model"
	"github.com/rootkernel/gul/internal/domain"
	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/provider"
)

func stagedReadError(failure *provider.ReadFailure) error {
	disposition := failure.Disposition()
	var rpc *connect.Error
	validStage := failure.Stage >= provider.ReadSession && failure.Stage <= provider.ReadInteractions
	if validStage && errors.Is(failure, engine.ErrProviderBlocked) {
		disposition = provider.ReadDisposition{Status: connect.CodeFailedPrecondition, Code: "PROVIDER_BLOCKED", Action: "OPERATOR_REPAIR"}
	} else if validStage && !errors.As(failure.Unwrap(), &rpc) &&
		!errors.Is(failure, provider.ErrInvalid) && !errors.Is(failure, provider.ErrIncompatible) {
		switch {
		case errors.Is(failure, engine.ErrConflict), errors.Is(failure, engine.ErrAttemptLocked), errors.Is(failure, provider.ErrResultReadReplaced):
			disposition.Status, disposition.Code, disposition.Action = connect.CodeFailedPrecondition, "RUN_STATE_CONFLICT", "REFRESH_SNAPSHOT"
		case errors.Is(failure, engine.ErrNotFound), errors.Is(failure, session.ErrNotFound):
			disposition.Status, disposition.Code, disposition.Action = connect.CodeNotFound, "SOURCE_UNAVAILABLE", "REFRESH_SNAPSHOT"
		case errors.Is(failure, engine.ErrSetupRequired):
			disposition.Status, disposition.Code, disposition.Action = connect.CodeFailedPrecondition, "WORKSPACE_NOT_PROVISIONED", "OPERATOR_REPAIR"
		}
	}
	message := "session operation unavailable at " + failure.Stage.String()
	if disposition.SourceCode != "" {
		message += " (" + disposition.SourceCode + ")"
	}
	out := connect.NewError(disposition.Status, errors.New(message))
	if detail, err := connect.NewErrorDetail(domain.BrowserDomainError(port.ProviderError{Code: disposition.Code, Action: disposition.Action})); err == nil {
		out.AddDetail(detail)
	}
	return out
}
