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
		if privateDirectoriesOverlap(selected, root) {
			return "", workspace.ErrSelectionUnavailable
		}
	}
	return selected, nil
}

// Compare lexical containment and ancestor identities, including aliases and
// not-yet-created private descendants. A filesystem error fails closed.
func privateDirectoriesOverlap(a, b string) bool {
	// Resolve an existing directory (or the nearest existing ancestor of a
	// future directory), so ancestry follows a symlink target rather than
	// the alias's lexical parent.
	resolve := func(path string) (string, error) {
		tail := ""
		for {
			actual, err := filepath.EvalSymlinks(path)
			if err == nil {
				return filepath.Join(actual, tail), nil
			}
			parent := filepath.Dir(path)
			if !os.IsNotExist(err) || parent == path {
				return "", err
			}
			tail = filepath.Join(filepath.Base(path), tail)
			path = parent
		}
	}
	var err error
	a, err = resolve(a)
	if err != nil {
		return true
	}
	b, err = resolve(b)
	if err != nil {
		return true
	}
	for _, pair := range [][2]string{{a, b}, {b, a}} {
		rel, err := filepath.Rel(pair[0], pair[1])
		if err != nil || rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return true
		}
		info, err := os.Stat(pair[0])
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return true
		}
		for path := pair[1]; ; path = filepath.Dir(path) {
			other, err := os.Stat(path)
			if err == nil && os.SameFile(info, other) || err != nil && !os.IsNotExist(err) {
				return true
			}
			if filepath.Dir(path) == path {
				break
			}
		}
	}
	return false
}
