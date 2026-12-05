package workspace

import (
	"context"
	"os"

	"github.com/rootkernel/gul/internal/cockpit/anchors"
)

// DiscoverAnchors returns advisory Git refs for a revalidated attachment.
func (s *Service) DiscoverAnchors(ctx context.Context, subjectID, workspaceID string) (anchors.Discovery, error) {
	return withAnchorRoot(ctx, s, subjectID, workspaceID, anchors.Discover)
}

// SessionAnchorRefs reads current Git and roadmap refs for session creation.
func (s *Service) SessionAnchorRefs(ctx context.Context, subjectID, workspaceID string, roadmap anchors.RoadmapAnchors) ([]anchors.Ref, error) {
	return withAnchorRoot(ctx, s, subjectID, workspaceID, func(ctx context.Context, root *os.File) ([]anchors.Ref, error) {
		return anchors.SessionRefs(ctx, root, roadmap)
	})
}

// CreationAnchorRefs reads advisory refs from an already authorized attachment.
func (entry Attachment) CreationAnchorRefs(ctx context.Context, roadmap anchors.RoadmapAnchors) ([]anchors.Ref, error) {
	return withAttachmentAnchorRoot(ctx, entry, func(ctx context.Context, root *os.File) ([]anchors.Ref, error) {
		return anchors.SessionRefs(ctx, root, roadmap)
	})
}

func (entry Attachment) ListWorktrees(ctx context.Context) (anchors.Inventory, error) {
	return withAttachmentAnchorRoot(ctx, entry, anchors.ListWorktrees)
}

func (entry Attachment) CurrentWorktree(ctx context.Context) (anchors.Worktree, error) {
	return withAttachmentAnchorRoot(ctx, entry, anchors.CurrentWorktree)
}

func withAttachmentAnchorRoot[T any](ctx context.Context, entry Attachment, query func(context.Context, *os.File) (T, error)) (T, error) {
	var zero T
	root, err := openDirectory(entry.CanonicalRoot)
	if err != nil {
		return zero, ErrReattachRequired
	}
	defer root.file.Close()
	info, err := root.file.Stat()
	if err != nil || root.path != entry.CanonicalRoot {
		return zero, ErrReattachRequired
	}
	device, inode, ok := fileIdentity(info)
	if !ok || (entry.FileDevice != "" && entry.FileDevice != "0" && entry.FileDevice != device) ||
		(entry.FileInode != "" && entry.FileInode != "0" && entry.FileInode != inode) {
		return zero, ErrReattachRequired
	}
	result, err := query(ctx, root.file)
	if live, pathErr := anchors.DirectoryPath(root.file); pathErr != nil || live != entry.CanonicalRoot {
		return zero, ErrReattachRequired
	}
	return result, err
}

func withAnchorRoot[T any](ctx context.Context, s *Service, subjectID, workspaceID string, query func(context.Context, *os.File) (T, error)) (T, error) {
	var zero T
	entry, root, err := s.openVerifiedAttachment(ctx, subjectID, workspaceID)
	if err != nil {
		return zero, err
	}
	defer root.Close()
	path, err := anchors.DirectoryPath(root)
	if err != nil || !matchesAnchorAttachment(root, entry) {
		return zero, ErrReattachRequired
	}
	result, queryErr := query(ctx, root)
	live, err := anchors.DirectoryPath(root)
	if err != nil || live != path || !matchesAnchorAttachment(root, entry) {
		return zero, ErrReattachRequired
	}
	return result, queryErr
}

func matchesAnchorAttachment(root *os.File, entry Attachment) bool {
	info, err := root.Stat()
	if err != nil || !matchesFileIdentity(info, entry) {
		return false
	}
	registered, err := os.Stat(entry.CanonicalRoot)
	return err == nil && os.SameFile(info, registered)
}
