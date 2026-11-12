package controller

import (
	"context"
	"path/filepath"

	session "github.com/rootkernel/gul/internal/controller/model"
)

// SelectionKey accepts only an existing native selection in this exact private
// installation root. It neither copies credentials nor accepts browser paths.
func (s *Store) SelectionKey(ctx context.Context, selected string) (string, error) {
	if s == nil || ctx.Err() != nil || !filepath.IsAbs(selected) || filepath.Clean(selected) != selected || filepath.Dir(selected) != s.root {
		return "", session.ErrCarrierUnavailable
	}
	key := filepath.Base(selected)
	if !logicalKey.MatchString(key) {
		return "", session.ErrCarrierUnavailable
	}
	root, err := s.openRoot(false)
	if err != nil {
		return "", session.ErrCarrierUnavailable
	}
	defer root.Close()
	return key, nil
}
