package workspace

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestLocalInspectorCanonicalDirectoryIdentity(t *testing.T) {
	parent, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	real := filepath.Join(parent, "directory")
	alias := filepath.Join(parent, "alias")
	if err := os.Mkdir(real, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, alias); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(real))
	want := Inspection{CanonicalRoot: real, ProviderID: fmt.Sprintf("ws-%x", sum[:12]), Compatible: true}
	for _, path := range []string{real, alias} {
		got, err := (LocalInspector{}).InspectWorkspace(t.Context(), path, nil)
		if err != nil || got.CanonicalRoot != want.CanonicalRoot || got.ProviderID != want.ProviderID || !got.Compatible {
			t.Fatalf("inspect %s = %+v, %v, want %+v", path, got, err, want)
		}
	}
	file := filepath.Join(parent, "file")
	if err := os.WriteFile(file, nil, 0600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{file, filepath.Join(parent, "missing")} {
		if _, err := (LocalInspector{}).InspectWorkspace(t.Context(), path, nil); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("inspect %s = %v, want unavailable directory", path, err)
		}
	}
}
