package api

import (
	"context"
	"errors"
	"slices"

	"connectrpc.com/connect"
	gulv1 "github.com/rootkernel/gul/api/generated/go/gul/v1"
	pb "github.com/rootkernel/gul/api/generated/go/gul/v2"
	"github.com/rootkernel/gul/api/generated/go/gul/v2/gulv2connect"
	"github.com/rootkernel/gul/internal/config"
	"github.com/rootkernel/gul/internal/settings"
	"github.com/rootkernel/gul/internal/workspace"
)

type WorkspaceV2Handler struct {
	Local    *WorkspaceHandler
	Settings *settings.Service
}

var _ gulv2connect.WorkspaceServiceHandler = (*WorkspaceV2Handler)(nil)

func (h *WorkspaceV2Handler) local(ctx context.Context) (string, error) {
	if h == nil || h.Local == nil {
		return "", accessError(connect.CodeUnavailable, "workspace unavailable")
	}
	return h.Local.presentationAccess(ctx)
}
func (h *WorkspaceV2Handler) workspaces() *workspace.Service {
	if h.Settings == nil {
		return h.Local.Workspaces
	}
	return h.Local.Workspaces.WithRoots(h.Settings.ActiveHost().WorkspaceRoots)
}
func workspaceMessage(w workspace.Attachment) *pb.WorkspaceDetails {
	return &pb.WorkspaceDetails{WorkspaceId: w.ID, DisplayName: w.DisplayName, Hidden: w.Hidden, Favorite: w.Favorite}
}
func (h *WorkspaceV2Handler) List(ctx context.Context, _ *connect.Request[pb.WorkspaceServiceListRequest]) (*connect.Response[pb.ListWorkspacesResponse], error) {
	subject, err := h.local(ctx)
	if err != nil {
		return nil, err
	}
	ws := h.workspaces()
	if ws == nil {
		return nil, workspaceError(workspace.ErrHostSelectionUnavailable)
	}
	entries, err := ws.List(ctx, subject)
	if err != nil {
		return nil, workspaceError(err)
	}
	out := &pb.ListWorkspacesResponse{NativePickerAvailable: h.Settings != nil && ws.HasNativePicker() && h.Local.Boundary != nil && h.Local.Boundary.DesktopAllowed(ctx)}
	for _, w := range entries {
		out.Workspaces = append(out.Workspaces, workspaceMessage(w))
	}
	return connect.NewResponse(out), nil
}
func (h *WorkspaceV2Handler) ListRoots(ctx context.Context, _ *connect.Request[pb.WorkspaceServiceListRootsRequest]) (*connect.Response[pb.ListWorkspaceRootsResponse], error) {
	if _, err := h.Local.access(ctx); err != nil {
		return nil, err
	}
	ws := h.workspaces()
	if ws == nil {
		return nil, workspaceError(workspace.ErrHostSelectionUnavailable)
	}
	if err := ws.RootConfigurationError(); err != nil {
		return nil, workspaceError(err)
	}
	out := &pb.ListWorkspaceRootsResponse{}
	for _, root := range ws.ListRegistrableRoots() {
		out.Roots = append(out.Roots, &pb.WorkspaceRoot{RootId: root.ID, Label: root.Label})
	}
	return connect.NewResponse(out), nil
}
func (h *WorkspaceV2Handler) Browse(ctx context.Context, r *connect.Request[pb.WorkspaceServiceBrowseRequest]) (*connect.Response[pb.BrowseWorkspaceResponse], error) {
	if _, err := h.Local.access(ctx); err != nil {
		return nil, err
	}
	ws := h.workspaces()
	if ws == nil {
		return nil, workspaceError(workspace.ErrHostSelectionUnavailable)
	}
	items, err := ws.BrowseRegistrableRoot(r.Msg.RootId, r.Msg.RelativePath)
	if err != nil {
		return nil, workspaceError(err)
	}
	out := &pb.BrowseWorkspaceResponse{}
	for _, item := range items {
		out.Directories = append(out.Directories, &pb.WorkspaceDirectory{Name: item.Name, RelativePath: item.RelativePath})
	}
	return connect.NewResponse(out), nil
}
func (h *WorkspaceV2Handler) Register(ctx context.Context, r *connect.Request[pb.WorkspaceServiceRegisterRequest]) (*connect.Response[pb.WorkspaceResponse], error) {
	subject, err := h.Local.access(ctx)
	if err != nil {
		return nil, err
	}
	ws := h.workspaces()
	if ws == nil {
		return nil, workspaceError(workspace.ErrHostSelectionUnavailable)
	}
	entry, err := ws.RegisterFromAllowlistPath(ctx, subject, r.Msg.RootId, r.Msg.RelativePath)
	if err != nil {
		return nil, workspaceError(err)
	}
	return connect.NewResponse(&pb.WorkspaceResponse{Workspace: workspaceMessage(entry)}), nil
}
func (h *WorkspaceV2Handler) RegisterFromNativePicker(ctx context.Context, r *connect.Request[pb.RegisterFromNativePickerRequest]) (*connect.Response[pb.WorkspaceResponse], error) {
	subject, err := h.local(ctx)
	if err != nil {
		return nil, err
	}
	if h.Local.Boundary == nil || !h.Local.Boundary.DesktopAllowed(ctx) {
		return nil, accessError(connect.CodePermissionDenied, "desktop authority required")
	}
	if _, err := h.Local.access(ctx); err != nil {
		return nil, err
	}
	if h.Settings == nil || h.Settings.Store == nil {
		return nil, workspaceError(workspace.ErrHostSelectionUnavailable)
	}
	saved, err := h.Settings.Store.Get()
	if err != nil {
		return nil, settingsError(err)
	}
	if saved.Revision != r.Msg.ExpectedRevision {
		return nil, settingsError(config.ErrConflict)
	}
	entry, err := h.workspaces().RegisterApprovedHostSelection(ctx, subject, func(root string) error {
		current, err := h.Settings.Store.Get()
		if err != nil {
			return err
		}
		if current.Revision != saved.Revision {
			return config.ErrConflict
		}
		if slices.Contains(current.WorkspaceRoots, root) {
			return nil
		}
		_, err = h.Settings.Store.Update(saved.Revision, func(c *config.Record) error {
			c.WorkspaceRoots = append(c.WorkspaceRoots, root)
			return nil
		})
		return err
	})
	if errors.Is(err, workspace.ErrSelectionCancelled) {
		return connect.NewResponse(&pb.WorkspaceResponse{Cancelled: true}), nil
	}
	if err != nil {
		if errors.Is(err, config.ErrConflict) || errors.Is(err, config.ErrInvalid) {
			return nil, settingsError(err)
		}
		return nil, workspaceError(err)
	}
	return connect.NewResponse(&pb.WorkspaceResponse{Workspace: workspaceMessage(entry)}), nil
}
func (h *WorkspaceV2Handler) Update(ctx context.Context, r *connect.Request[pb.WorkspaceServiceUpdateRequest]) (*connect.Response[pb.WorkspaceResponse], error) {
	if _, err := h.local(ctx); err != nil {
		return nil, err
	}
	// Exactly one metadata action is committed per request, with no partial patch.
	n := 0
	if r.Msg.DisplayName != nil {
		n++
	}
	if r.Msg.Hidden != nil {
		n++
	}
	if r.Msg.Favorite != nil {
		n++
	}
	if n != 1 {
		return nil, settingsError(config.ErrInvalid)
	}
	var response *gulv1.WorkspaceEntry
	if r.Msg.DisplayName != nil {
		v, err := h.Local.RenameWorkspace(ctx, connect.NewRequest(&gulv1.RenameWorkspaceRequest{WorkspaceId: r.Msg.WorkspaceId, DisplayName: *r.Msg.DisplayName}))
		if err != nil {
			return nil, err
		}
		response = v.Msg.Workspace
	} else if r.Msg.Hidden != nil {
		v, err := h.Local.SetWorkspaceHidden(ctx, connect.NewRequest(&gulv1.SetWorkspaceHiddenRequest{WorkspaceId: r.Msg.WorkspaceId, Hidden: *r.Msg.Hidden}))
		if err != nil {
			return nil, err
		}
		response = v.Msg.Workspace
	} else {
		v, err := h.Local.SetWorkspaceFavorite(ctx, connect.NewRequest(&gulv1.SetWorkspaceFavoriteRequest{WorkspaceId: r.Msg.WorkspaceId, Favorite: *r.Msg.Favorite}))
		if err != nil {
			return nil, err
		}
		response = v.Msg.Workspace
	}
	return connect.NewResponse(&pb.WorkspaceResponse{Workspace: &pb.WorkspaceDetails{WorkspaceId: response.WorkspaceId, DisplayName: response.DisplayName, Hidden: response.Hidden, Favorite: response.Favorite}}), nil
}
func (h *WorkspaceV2Handler) Remove(ctx context.Context, r *connect.Request[pb.WorkspaceServiceRemoveRequest]) (*connect.Response[pb.RemoveWorkspaceResponse], error) {
	subject, err := h.local(ctx)
	if err != nil {
		return nil, err
	}
	err = h.Local.Presentation.RemoveWorkspace(ctx, subject, r.Msg.WorkspaceId)
	if err != nil {
		return nil, presentationError(err)
	}
	return connect.NewResponse(&pb.RemoveWorkspaceResponse{}), nil
}
