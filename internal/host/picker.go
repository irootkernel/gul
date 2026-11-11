package host

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"github.com/rootkernel/gul/internal/workspace"
)

type protectedDirectoryPicker struct {
	picker  workspace.Picker
	private []string
}

func (p protectedDirectoryPicker) PickDirectory(ctx context.Context) (string, error) {
	selected, err := p.picker.PickDirectory(ctx)
	if err != nil {
		return "", err
	}
	selected, err = filepath.EvalSymlinks(selected)
	if err != nil {
		return "", workspace.ErrSelectionUnavailable
	}
	for _, root := range p.private {
		root, err = filepath.EvalSymlinks(root)
		if err != nil {
			continue
		}
		for _, pair := range [][2]string{{selected, root}, {root, selected}} {
			rel, err := filepath.Rel(pair[0], pair[1])
			if err != nil || rel == "." || rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				return "", workspace.ErrSelectionUnavailable
			}
			// Compare ancestor inode identities to catch case aliases on macOS.
			info, err := os.Stat(pair[0])
			if err != nil {
				return "", workspace.ErrSelectionUnavailable
			}
			for path := pair[1]; ; path = filepath.Dir(path) {
				if other, err := os.Stat(path); err == nil && os.SameFile(info, other) {
					return "", workspace.ErrSelectionUnavailable
				}
				if filepath.Dir(path) == path {
					break
				}
			}
		}
	}
	return selected, nil
}
