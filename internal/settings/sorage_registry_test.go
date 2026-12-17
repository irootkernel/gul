package settings

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	"github.com/rootkernel/gul/internal/config"
	"github.com/rootkernel/gul/internal/domain"
)

func TestSaveSorageRootSocketBoundary(t *testing.T) {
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
	base, err := os.MkdirTemp("/tmp", "e29s.")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(base) })
	physical, err := filepath.EvalSymlinks(base)
	if err != nil {
		t.Fatal(err)
	}
	rootFor := func(length int) string {
		name := strings.Repeat("s", length-len(physical)-len("/")-len("/run/daemon.sock"))
		dir := filepath.Join(physical, name)
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	save := func(revision uint64, path string) error {
		return s.SaveTool(t.Context(), revision, domain.ToolRegistration{
			ID:      domain.ToolSorage,
			Enabled: true,
			Locator: domain.ToolLocator{Kind: domain.LocatorRoot, Path: path},
			Pin:     domain.ToolPin{Kind: domain.PinDigest, Value: contracts.SorageContractPin},
		}, "owner", nil)
	}
	err = save(1, rootFor(104))
	if !errors.Is(err, serviceclient.ErrSorageSocketPathLength) || !strings.Contains(err.Error(), "Sorage") {
		t.Fatalf("104-byte socket path: %v", err)
	}
	if err := save(1, rootFor(103)); err != nil {
		t.Fatalf("103-byte socket path: %v", err)
	}
	if err := save(2, filepath.Join(physical, "missing")); !errors.Is(err, serviceclient.ErrUnavailable) {
		t.Fatalf("missing root: %v", err)
	}
	link := filepath.Join(physical, "link")
	if err := os.Symlink(rootFor(64), link); err != nil {
		t.Fatal(err)
	}
	if err := save(2, link); err != nil {
		t.Fatal(err)
	}
	if record, err := store.Get(); err != nil || record.Tools[domain.ToolSorage].Locator.Path != rootFor(64) {
		t.Fatalf("symlinked root persisted as %q: %v", record.Tools[domain.ToolSorage].Locator.Path, err)
	}
}
