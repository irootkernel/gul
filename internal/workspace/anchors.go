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

func withAnchorRoot[T any](ctx context.Context, s *Service, subjectID, workspaceID string, query func(context.Context, *os.File) (T, error)) (T, error) {
	var zero T
	entry, err := s.Revalidate(ctx, subjectID, workspaceID)
	if err != nil {
		return zero, err
	}
	dir, err := openDirectory(entry.CanonicalRoot)
	if err != nil {
		return zero, ErrReattachRequired
	}
	defer dir.file.Close()
	path, err := anchors.DirectoryPath(dir.file)
	if err != nil || !matchesAnchorAttachment(dir.file, entry) {
		return zero, ErrReattachRequired
	}
	result, queryErr := query(ctx, dir.file)
	live, err := anchors.DirectoryPath(dir.file)
	if err != nil || live != path || !matchesAnchorAttachment(dir.file, entry) {
		return zero, ErrReattachRequired
	}
	return result, queryErr
}

func matchesAnchorAttachment(root *os.File, entry Attachment) bool {
	info, err := root.Stat()
	if err != nil {
		return false
	}
	device, inode, ok := fileIdentity(info)
	if !ok || device != entry.FileDevice || inode != entry.FileInode {
		return false
	}
	registered, err := os.Stat(entry.CanonicalRoot)
	return err == nil && os.SameFile(info, registered)
}
