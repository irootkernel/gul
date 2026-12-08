package router

import (
	"context"
	"errors"

	"github.com/rootkernel/gul/internal/cockpit/anchors"
	"github.com/rootkernel/gul/internal/domain"
)

var ErrSanhoSubdirectory = errors.New("Sanho requires an explicit worktree for a workspace subdirectory")

// Worktrees and WorktreeRow are browser DTOs for the shared Git inventory.
type Worktrees struct {
	Workspace          string        `json:"workspace"`
	RepoRef            anchors.Ref   `json:"repo_ref"`
	CurrentWorktreeRef anchors.Ref   `json:"current_worktree_ref"`
	Worktrees          []WorktreeRow `json:"worktrees"`
}

type WorktreeRow struct {
	WorktreeRef anchors.Ref `json:"worktree_ref"`
	Branch      *string     `json:"branch"`
	HeadOID     *string     `json:"head_oid"`
	Detached    bool        `json:"detached"`
	Primary     bool        `json:"primary"`
}

// WorktreeTools is the current caller-selectable worktree allowlist.
func WorktreeTools(tool domain.ToolID) bool {
	return tool == domain.ToolPodway || tool == domain.ToolGaori || tool == domain.ToolSanho
}

type ResolveWorktree func(context.Context, domain.ToolID, string, anchors.Ref, bool) (Target, error)
type ListWorktrees func(context.Context, domain.ToolID, string, bool) (Worktrees, error)

func NewWithWorktrees(resolve Resolver, worktree ResolveWorktree, list ListWorktrees) *Router {
	r := New(resolve)
	r.worktree, r.worktrees = worktree, list
	return r
}

func (r *Router) ListWorktrees(ctx context.Context, access Access, tool domain.ToolID, workspace string) (Worktrees, *Failure) {
	if r == nil || r.worktrees == nil || access.Ingress != Local && access.Ingress != Desktop && access.Ingress != Remote {
		return Worktrees{}, denied()
	}
	if _, failure := access.identity(ctx); failure != nil {
		return Worktrees{}, failure
	}
	if !WorktreeTools(tool) || workspace == "" {
		return Worktrees{}, invalid()
	}
	rows, err := r.worktrees(ctx, tool, workspace, access.Ingress == Remote)
	if err != nil {
		return Worktrees{}, classify(err)
	}
	return rows, nil
}
