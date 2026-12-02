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
