package host

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/rootkernel/gul/internal/workspace"
)

type fixedDirectoryPicker string

func (p fixedDirectoryPicker) PickDirectory(context.Context) (string, error) { return string(p), nil }

func TestProtectedPickerRejectsPrivateAliasesAndOverlap(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	private := filepath.Join(root, "state")
	child := filepath.Join(private, "nested")
	allowed := filepath.Join(root, "workspace")
	for _, dir := range []string{child, allowed} {
		if err = os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	alias := filepath.Join(root, "alias")
	if err = os.Symlink(private, alias); err != nil {
		t.Fatal(err)
	}
	for _, selected := range []string{private, child, root, alias} {
		p := protectedDirectoryPicker{picker: fixedDirectoryPicker(selected), private: []string{private}}
		if _, err = p.PickDirectory(t.Context()); !errors.Is(err, workspace.ErrSelectionUnavailable) {
			t.Fatalf("approved private overlap %q: %v", selected, err)
		}
	}
	p := protectedDirectoryPicker{picker: fixedDirectoryPicker(allowed), private: []string{private}}
	if got, err := p.PickDirectory(t.Context()); err != nil || got != allowed {
		t.Fatal(got, err)
	}
}
