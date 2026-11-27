package api

import (
	"context"

	"connectrpc.com/connect"
	gulv2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
	"github.com/rootkernel/gul/internal/dolgoraev2"
	"github.com/rootkernel/gul/internal/engine"
)

func roleOptionProto(ro dolgoraev2.RoleSummary) *gulv2.RoleOption {
	entry := &gulv2.RoleOption{
		Name:           ro.Name,
		Source:         ro.Source,
		Access:         ro.Access,
		ApprovalPolicy: ro.ApprovalPolicy,
	}
	if ro.Driver != nil {
		entry.Driver = *ro.Driver
	}
	if ro.Model != nil {
		entry.Model = *ro.Model
	}
	if ro.Effort != nil {
		entry.Effort = *ro.Effort
	}
	return entry
}

func roleDetailProto(detail dolgoraev2.RoleDetail) *gulv2.RoleDetailResponse {
	return &gulv2.RoleDetailResponse{
		Meta:             roleOptionProto(detail.RoleSummary),
		Instructions:     detail.Instructions,
		OutputSchemaJson: string(detail.OutputSchema),
	}
}

func (h *ReadHandler) ListRoles(ctx context.Context, r *connect.Request[gulv2.ListRolesRequest]) (*connect.Response[gulv2.ListRolesResponse], error) {
	subject, err := h.access(ctx)
	if err != nil {
		return nil, err
	}
	roles, err := h.Engine.ListRoles(ctx, subject, r.Msg.WorkspaceId)
	if err != nil {
		return nil, readError(err)
	}
	out := &gulv2.ListRolesResponse{Roles: make([]*gulv2.RoleOption, 0, len(roles))}
	for _, ro := range roles {
		out.Roles = append(out.Roles, roleOptionProto(ro))
	}
	return connect.NewResponse(out), nil
}

func (h *ReadHandler) GetRole(ctx context.Context, r *connect.Request[gulv2.GetRoleRequest]) (*connect.Response[gulv2.RoleDetailResponse], error) {
	subject, err := h.access(ctx)
	if err != nil {
		return nil, err
	}
	detail, err := h.Engine.GetRole(ctx, subject, r.Msg.WorkspaceId, r.Msg.Name)
	if err != nil {
		return nil, readError(err)
	}
	return connect.NewResponse(roleDetailProto(detail)), nil
}

func (h *ReadHandler) SaveWorkspaceRole(ctx context.Context, r *connect.Request[gulv2.SaveWorkspaceRoleRequest]) (*connect.Response[gulv2.RoleDetailResponse], error) {
	subject, err := h.access(ctx)
	if err != nil {
		return nil, err
	}
	m := r.Msg
	if err := h.validateApprovalPolicy(ctx, m.ApprovalPolicy); err != nil {
		return nil, readError(err)
	}
	detail, err := h.Engine.SaveWorkspaceRole(ctx, subject, engine.SaveRoleParams{
		WorkspaceID:    m.WorkspaceId,
		Name:           m.Name,
		Driver:         m.Driver,
		Model:          m.Model,
		Effort:         m.Effort,
		Access:         m.Access,
		ApprovalPolicy: m.ApprovalPolicy,
		Instructions:   m.Instructions,
	})
	if err != nil {
		return nil, readError(err)
	}
	return connect.NewResponse(roleDetailProto(detail)), nil
}
