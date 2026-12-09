package router

import (
	"context"

	"github.com/rootkernel/gul/internal/cockpit/anchors"
)

// WorkspaceRef maps one of the caller's own Workspaces to its Git repository
// ref (D12). No path, root, device or inode leaves the host.
type WorkspaceRef struct {
	Workspace   string      `json:"workspace"`
	DisplayName string      `json:"display_name"`
	RepoRef     anchors.Ref `json:"repo_ref"`
}

// WorkspaceRefs is the tool-independent mapping Resources and Reviews use to
// name aq:git:repo refs. UnresolvedCount counts Workspaces whose ref could not
// be read for this response, so an unmapped ref is not necessarily foreign.
type WorkspaceRefs struct {
	Workspaces      []WorkspaceRef `json:"workspaces"`
	UnresolvedCount int            `json:"unresolved_count"`
}

type ListWorkspaceRefs func(context.Context) (WorkspaceRefs, error)

// WithWorkspaceRefs installs the host's Workspace ref hook.
func (r *Router) WithWorkspaceRefs(list ListWorkspaceRefs) *Router {
	r.workspaceRefs = list
	return r
}

// ListWorkspaceRefs serves the caller's own Workspace refs on the Mac-local,
// desktop and remote ingress. It depends on no tool registration.
func (r *Router) ListWorkspaceRefs(ctx context.Context, access Access) (WorkspaceRefs, *Failure) {
	if r == nil || access.Ingress != Local && access.Ingress != Desktop && access.Ingress != Remote {
		return WorkspaceRefs{}, denied()
	}
	if _, failure := access.identity(ctx); failure != nil {
		return WorkspaceRefs{}, failure
	}
	if r.workspaceRefs == nil {
		return WorkspaceRefs{}, denied()
	}
	refs, err := r.workspaceRefs(ctx)
	if err != nil {
		return WorkspaceRefs{}, classify(err)
	}
	if refs.Workspaces == nil {
		refs.Workspaces = []WorkspaceRef{}
	}
	return refs, nil
}
