package settings

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/config"
	"github.com/rootkernel/gul/internal/dolgoraev2"
	"github.com/rootkernel/gul/internal/domain"
)

func TestLiveHostSettingsApplyOnlyAfterCAS(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	initial := config.Record{Port: 17423}
	store, err := config.Open(root, initial)
	if err != nil {
		t.Fatal(err)
	}
	manager := dolgoraev2.NewManager(dolgoraev2.ManagerConfig{SocketPath: filepath.Join(root, "fixture.sock"), AutoStart: true})
	service := &Service{Store: store, Effective: initial, Manager: manager}
	change := func(record *config.Record) error {
		off := false
		record.DolgoraeEnabled, record.DolgoraeAutoStart = &off, &off
		record.Port = 17425
		record.WorkspaceRoots = []string{root}
		return nil
	}
	if err := service.Update(9, true, change); !errors.Is(err, config.ErrConflict) {
		t.Fatalf("stale update = %v", err)
	}
	if enabled, auto := manager.Mode(); !enabled || !auto {
		t.Fatal("stale CAS changed the manager")
	}
	if err := service.Update(1, true, change); err != nil {
		t.Fatal(err)
	}
	saved, active, err := service.HostSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	if enabled, auto := active.DolgoraeMode(); enabled || auto || saved.Port != 17425 || active.Port != initial.Port ||
		active.DolgoraeSocket != manager.SocketPath() || saved.DolgoraeSocket != initial.DolgoraeSocket ||
		len(active.WorkspaceRoots) != 1 || active.WorkspaceRoots[0] != root {
		t.Fatalf("saved=%+v active=%+v mode=(%v,%v)", saved, active, enabled, auto)
	}
	row := BuiltInDolgoraeRow("", dolgoraev2.APIVersion, dolgoraev2.ConsumerOpenAPIDigest, domain.ToolUnavailable, false)
	for _, tool := range []domain.ToolID{"", domain.ToolDolgorae} {
		_, rows, err := service.ListToolSelection(row, true, tool, "", nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, got := range rows {
			if got.ID == domain.ToolDolgorae {
				t.Fatalf("disabled Dolgorae appeared in remote selection %q", tool)
			}
		}
	}
}

type blockingPicker struct {
	entered chan struct{}
}

func (p blockingPicker) PickFile(ctx context.Context, _ string) (string, error) {
	close(p.entered)
	<-ctx.Done()
	return "", ctx.Err()
}

func TestHostSnapshotDoesNotWaitForNativePicker(t *testing.T) {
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
	picker := blockingPicker{entered: make(chan struct{})}
	service := &Service{Store: store, Picker: picker}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	picked := make(chan error, 1)
	go func() { _, err := service.ChooseHostFile(ctx, "executable", 1); picked <- err }()
	select {
	case <-picker.entered:
	case err := <-picked:
		t.Fatalf("picker did not open: %v", err)
	case <-ctx.Done():
		t.Fatal("picker did not open before timeout")
	}
	snapshot := make(chan error, 1)
	go func() { _, _, err := service.HostSnapshot(); snapshot <- err }()
	select {
	case err := <-snapshot:
		if err != nil || ctx.Err() != nil {
			t.Fatalf("snapshot did not complete during picker: %v, %v", err, ctx.Err())
		}
	case <-ctx.Done():
		t.Fatal("snapshot waited for the native picker")
	}
	cancel()
	<-picked
}
