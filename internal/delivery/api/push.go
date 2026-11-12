package api

import (
	"context"
	"errors"

	"connectrpc.com/connect"
	pb "github.com/rootkernel/gul/api/generated/go/gul/v2"
	"github.com/rootkernel/gul/api/generated/go/gul/v2/gulv2connect"
	"github.com/rootkernel/gul/internal/app"
	"github.com/rootkernel/gul/internal/auth"
	"github.com/rootkernel/gul/internal/push"
)

type PushHandler struct {
	Core      *app.Core
	Service   *push.Service
	Boundary  *BrowserBoundary
	Principal PrincipalResolver
}

var _ gulv2connect.PushServiceHandler = (*PushHandler)(nil)

func (h *PushHandler) access(ctx context.Context) (string, string, error) {
	if h == nil || h.Service == nil || h.Boundary == nil {
		return "", "", accessError(connect.CodeUnavailable, "push unavailable")
	}
	subject, err := localAccess(ctx, h.Core, h.Principal)
	if err != nil {
		return "", "", err
	}
	state, ok := ctx.Value(authRequestKey{}).(*authRequest)
	if !ok || state.owner != h.Boundary || !auth.ValidSecret(state.token) {
		return "", "", accessError(connect.CodeUnauthenticated, "authentication required")
	}
	return subject, auth.SecretDigest(state.token), nil
}
func pushError(err error) error {
	code := connect.CodeUnavailable
	switch {
	case errors.Is(err, push.ErrInvalid):
		code = connect.CodeInvalidArgument
	case errors.Is(err, push.ErrNotFound):
		code = connect.CodeNotFound
	}
	return connect.NewError(code, errors.New("push unavailable"))
}
func (h *PushHandler) GetVapidKey(ctx context.Context, _ *connect.Request[pb.GetVapidKeyRequest]) (*connect.Response[pb.GetVapidKeyResponse], error) {
	subject, digest, err := h.access(ctx)
	if err != nil {
		return nil, err
	}
	status, err := h.Service.Status(ctx, subject, digest)
	if err != nil {
		return nil, pushError(err)
	}
	return connect.NewResponse(&pb.GetVapidKeyResponse{PublicKey: status.PublicKey, SubscriptionId: status.SubscriptionID}), nil
}
func (h *PushHandler) Subscribe(ctx context.Context, request *connect.Request[pb.SubscribeRequest]) (*connect.Response[pb.SubscribeResponse], error) {
	subject, digest, err := h.access(ctx)
	if err != nil {
		return nil, err
	}
	id, err := h.Service.Subscribe(ctx, push.Subscription{Subject: subject, Digest: digest, Endpoint: request.Msg.GetEndpoint(), Public: request.Msg.GetPublicKey(), Auth: request.Msg.GetAuthSecret()})
	if err != nil {
		return nil, pushError(err)
	}
	return connect.NewResponse(&pb.SubscribeResponse{SubscriptionId: id}), nil
}
func (h *PushHandler) Unsubscribe(ctx context.Context, request *connect.Request[pb.UnsubscribeRequest]) (*connect.Response[pb.UnsubscribeResponse], error) {
	subject, digest, err := h.access(ctx)
	if err != nil {
		return nil, err
	}
	if err = h.Service.Unsubscribe(ctx, subject, digest, request.Msg.GetSubscriptionId()); err != nil {
		return nil, pushError(err)
	}
	return connect.NewResponse(&pb.UnsubscribeResponse{}), nil
}
func (h *PushHandler) SendTest(ctx context.Context, request *connect.Request[pb.SendTestRequest]) (*connect.Response[pb.SendTestResponse], error) {
	subject, digest, err := h.access(ctx)
	if err != nil {
		return nil, err
	}
	if err = h.Service.SendTest(ctx, subject, digest, request.Msg.GetSubscriptionId(), request.Msg.GetSessionId()); err != nil {
		return nil, pushError(err)
	}
	// Queue admission does not prove vendor acceptance or displayed delivery.
	return connect.NewResponse(&pb.SendTestResponse{Queued: true}), nil
}
