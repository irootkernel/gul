package settings

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	"github.com/rootkernel/gul/internal/config"
	"github.com/rootkernel/gul/internal/domain"
)

func TestSaveHaepariRootSocketBoundary(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	store, err := config.Open(root, config.Record{Port: 17423})
	if err != nil {
		t.Fatal(err)
	}
	s := Service{Store: store}
	base, err := os.MkdirTemp("/tmp", "e26s.")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(base) })
	physical, err := filepath.EvalSymlinks(base)
	if err != nil {
		t.Fatal(err)
	}
	// A child whose control socket path has exactly the given length.
	rootFor := func(length int) string {
		name := strings.Repeat("r", length-len(physical)-len("/")-len("/control.sock"))
		dir := filepath.Join(physical, name)
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	save := func(revision uint64, path string) error {
		return s.SaveTool(t.Context(), revision, domain.ToolRegistration{ID: domain.ToolHaepari, Enabled: true,
			Locator: domain.ToolLocator{Kind: domain.LocatorRoot, Path: path},
			Pin:     domain.ToolPin{Kind: domain.PinProtocolRange, Min: "1", InstallationID: "fixture"}}, "owner", nil)
	}
	err = save(1, rootFor(104))
	if !errors.Is(err, serviceclient.ErrHaepariSocketPathLength) || !strings.Contains(err.Error(), "Haepari") {
		t.Fatalf("104-byte socket path: %v", err)
	}
	if err := save(1, rootFor(103)); err != nil {
		t.Fatalf("103-byte socket path: %v", err)
	}
	if err := save(2, filepath.Join(physical, "missing")); !errors.Is(err, serviceclient.ErrUnavailable) {
		t.Fatalf("missing root: %v", err)
	}
	// A symlinked root is saved as its physical target.
	link := filepath.Join(physical, "link")
	if err := os.Symlink(rootFor(60), link); err != nil {
		t.Fatal(err)
	}
	if err := save(2, link); err != nil {
		t.Fatal(err)
	}
	if record, err := store.Get(); err != nil || record.Tools[domain.ToolHaepari].Locator.Path != rootFor(60) {
		t.Fatalf("symlinked root persisted as %q: %v", record.Tools[domain.ToolHaepari].Locator.Path, err)
	}
}
