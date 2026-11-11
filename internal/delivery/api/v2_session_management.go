package api

import (
	"context"

	"connectrpc.com/connect"
	pb "github.com/rootkernel/gul/api/generated/go/gul/v2"
	"github.com/rootkernel/gul/internal/config"
	"github.com/rootkernel/gul/internal/engine"
)

func (h *SettingsHandler) AdoptController(ctx context.Context, q *connect.Request[pb.AdoptControllerRequest]) (*connect.Response[pb.AdoptControllerResponse], error) {
	subject, err := h.access(ctx)
	if err != nil {
		return nil, err
	}
	if !h.desktop(ctx) {
		return nil, accessError(connect.CodePermissionDenied, "desktop authority required")
	}
	if !cleanOperatorMessage(q.Msg) || !q.Msg.Confirmed || q.Msg.SessionId == "" || len(q.Msg.SessionId) > 256 {
		return nil, settingsError(config.ErrInvalid)
	}
	if h.ControllerAdopter == nil {
		return nil, accessError(connect.CodeUnavailable, "native Controller selection unavailable")
	}
	if err := h.ControllerAdopter(ctx, subject, q.Msg.SessionId); err != nil {
		return nil, settingsError(err)
	}
	return connect.NewResponse(&pb.AdoptControllerResponse{}), nil
}

func (h *ReadHandler) ReleaseWriter(ctx context.Context, q *connect.Request[pb.ReleaseWriterRequest]) (*connect.Response[pb.RunActionResponse], error) {
	subject, err := h.access(ctx)
	if err != nil {
		return nil, err
	}
	if !cleanOperatorMessage(q.Msg) || !q.Msg.Confirmed {
		return nil, readError(engine.ErrInvalid)
	}
	out, err := h.Engine.ReleaseWriter(ctx, subject, q.Msg.SessionId, q.Msg.ClientRequestId, q.Msg.Confirmed)
	if err != nil {
		return nil, readError(err)
	}
	return connect.NewResponse(operatorRunActionResponse(out)), nil
}
