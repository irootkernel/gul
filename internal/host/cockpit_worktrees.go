package host

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"

	"github.com/rootkernel/gul/internal/cockpit/anchors"
	"github.com/rootkernel/gul/internal/cockpit/clirunner"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	"github.com/rootkernel/gul/internal/domain"
	"github.com/rootkernel/gul/internal/workspace"
)

type inventoryKey struct {
	subject, workspace string
}

type cachedInventory struct {
	attachment workspace.Attachment
	inventory  anchors.Inventory
}

// worktreeInventory is called only by Watch connection and ListWorktrees.
func (r *cockpitRegistry) worktreeInventory(ctx context.Context, attachment workspace.Attachment) (anchors.Inventory, error) {
	inventory, err := attachment.ListWorktrees(ctx)
	if err != nil {
		return anchors.Inventory{}, err
	}
	inventory.Rows = slices.DeleteFunc(inventory.Rows, func(row anchors.Worktree) bool {
		return slices.ContainsFunc(row.Binding.PrivatePaths(), workspace.IsPrivatePath)
	})
	if !slices.ContainsFunc(inventory.Rows, func(row anchors.Worktree) bool { return row.Ref == inventory.Worktree }) {
		inventory.Worktree = ""
	}
	key := inventoryKey{attachment.SubjectID, attachment.ID}
	r.inventoryMu.Lock()
	defer r.inventoryMu.Unlock()
	const limit = 32
	if _, exists := r.inventories[key]; !exists && len(r.inventories) == limit {
		delete(r.inventories, r.inventoryOrder[0])
		r.inventoryOrder = r.inventoryOrder[1:]
	}
	r.inventoryOrder = slices.DeleteFunc(r.inventoryOrder, func(old inventoryKey) bool { return old == key })
	r.inventoryOrder = append(r.inventoryOrder, key)
	r.inventories[key] = cachedInventory{attachment, inventory}
	return inventory, nil
}

func (r *cockpitRegistry) cachedWorktrees(key inventoryKey) cachedInventory {
	r.inventoryMu.Lock()
	defer r.inventoryMu.Unlock()
	return r.inventories[key]
}

func sameAttachment(a, b workspace.Attachment) bool {
	return a.ID == b.ID && a.SubjectID == b.SubjectID && a.CanonicalRoot == b.CanonicalRoot &&
		a.ProviderID == b.ProviderID && a.FileDevice == b.FileDevice && a.FileInode == b.FileInode
}

func cliWorktree(workspaceID string, row, anchor anchors.Worktree) clirunner.Target {
	return clirunner.Target{WorkspaceID: workspaceID, Root: row.Binding.Root, Git: row.Binding, Anchor: anchor.Binding}
}

// worktreeTarget uses the latest authorized inventory for sibling refs. A
// default or explicit current checkout also works before inventory discovery.
func (r *cockpitRegistry) worktreeTarget(ctx context.Context, attachment workspace.Attachment, ref anchors.Ref) (clirunner.Target, error) {
	current, err := attachment.CurrentWorktree(ctx)
	if err != nil {
		return clirunner.Target{}, err
	}
	if current.Ref == "" || slices.ContainsFunc(current.Binding.PrivatePaths(), workspace.IsPrivatePath) {
		return clirunner.Target{}, clirunner.ErrTarget
	}
	if ref == "" || ref == current.Ref {
		if strings.ContainsAny(current.Binding.Root, "\r\n") {
			return clirunner.Target{}, clirunner.ErrTarget
		}
		return cliWorktree(attachment.ID, current, current), nil
	}
	key := inventoryKey{attachment.SubjectID, attachment.ID}
	cached := r.cachedWorktrees(key)
	if sameAttachment(attachment, cached.attachment) {
		for _, row := range cached.inventory.Rows {
			if row.Ref == ref && row.Binding.SameRepository(current.Binding) && row.Binding.Valid() {
				return cliWorktree(attachment.ID, row, current), nil
			}
		}
	}
	return clirunner.Target{}, clirunner.ErrTarget
}

func (r *cockpitRegistry) listWorktrees(ctx context.Context, tool domain.ToolID, id string, remote bool) (router.Worktrees, error) {
	if !router.WorktreeTools(tool) || r.principals.sessions == nil || r.workspaces == nil {
		return router.Worktrees{}, clirunner.ErrRemote
	}
	reg, err := r.scopedRegistration(tool, id, remote)
	if err != nil {
		return router.Worktrees{}, err
	}
	session, err := r.principals.sessions.Current(ctx)
	if err != nil {
		return router.Worktrees{}, clirunner.ErrRemote
	}
	attachment, err := r.workspaces.VerifyLocalIdentity(ctx, session.SubjectID, id)
	if errors.Is(err, workspace.ErrReattachRequired) {
		return router.Worktrees{}, errors.Join(clirunner.ErrRemote, err)
	}
	if err != nil {
		return router.Worktrees{}, err
	}
	inventory, err := r.worktreeInventory(ctx, attachment)
	if err != nil {
		return router.Worktrees{}, err
	}
	latest, err := r.scopedRegistration(tool, id, remote)
	if err != nil || !reflect.DeepEqual(latest, reg) {
		return router.Worktrees{}, clirunner.ErrRemote
	}
	current, err := r.workspaces.VerifyLocalIdentity(ctx, session.SubjectID, id)
	if err != nil || !sameAttachment(current, attachment) {
		return router.Worktrees{}, serviceclient.ErrUnavailable
	}
	return worktreeDTO(attachment, inventory), nil
}

func worktreeDTO(attachment workspace.Attachment, inventory anchors.Inventory) router.Worktrees {
	dto := router.Worktrees{Workspace: attachment.ID, RepoRef: inventory.Repo, CurrentWorktreeRef: inventory.Worktree,
		Worktrees: make([]router.WorktreeRow, 0, len(inventory.Rows))}
	paths := append([]string{attachment.CanonicalRoot}, inventory.Current.Binding.PrivatePaths()...)
	for _, row := range inventory.Rows {
		paths = append(paths, row.Binding.PrivatePaths()...)
	}
	for _, row := range inventory.Rows {
		display := router.WorktreeRow{WorktreeRef: row.Ref, Detached: row.Detached, Primary: row.Primary}
		if branch := contracts.WorktreeBranchLabel(row.Branch, paths); branch != "" {
			display.Branch = &branch
		}
		if row.HeadOID != "" {
			display.HeadOID = new(row.HeadOID)
		}
		dto.Worktrees = append(dto.Worktrees, display)
	}
	return dto
}
