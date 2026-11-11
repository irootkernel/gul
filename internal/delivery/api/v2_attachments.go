package api

import (
	"context"

	"connectrpc.com/connect"
	v2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
	"github.com/rootkernel/gul/internal/engine"
)

func attachmentDraft(d engine.Draft) *connect.Response[v2.SaveDraftResponse] {
	return connect.NewResponse(&v2.SaveDraftResponse{Content: d.Content, Revision: d.Revision, Conflict: d.Conflict, Attachments: draftAttachmentsProto(d.Attachments)})
}

func (h *ReadHandler) StageAttachment(ctx context.Context, request *connect.Request[v2.StageAttachmentRequest]) (*connect.Response[v2.SaveDraftResponse], error) {
	subject, err := h.access(ctx)
	if err != nil {
		return nil, err
	}
	draft, err := h.Engine.StageAttachment(ctx, subject, request.Msg.SessionId, request.Msg.ExpectedRevision, request.Msg.Jpeg, request.Msg.Detail)
	if err != nil {
		return nil, readError(err)
	}
	return attachmentDraft(draft), nil
}

func (h *ReadHandler) DiscardAttachment(ctx context.Context, request *connect.Request[v2.DiscardAttachmentRequest]) (*connect.Response[v2.SaveDraftResponse], error) {
	subject, err := h.access(ctx)
	if err != nil {
		return nil, err
	}
	draft, err := h.Engine.DiscardAttachment(ctx, subject, request.Msg.SessionId, request.Msg.ExpectedRevision, request.Msg.AttachmentId)
	if err != nil {
		return nil, readError(err)
	}
	return attachmentDraft(draft), nil
}
