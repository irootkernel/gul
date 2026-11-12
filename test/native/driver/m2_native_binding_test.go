//go:build native_gate_b && !release && darwin

package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	bindingmodel "github.com/rootkernel/gul/internal/controller/model"
	"github.com/rootkernel/gul/internal/storage"
	"github.com/rootkernel/gul/internal/workspace"
)

func TestM2ResolvePersistedProviderRunID(t *testing.T) {
	ctx := t.Context()
	dbDir := t.TempDir()
	if err := os.Chmod(dbDir, 0o700); err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(dbDir, "gul.sqlite")
	store, err := storage.Open(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Auth().CreateAccount(ctx, "owner", time.Now()); err != nil {
		_ = store.Close()
		t.Fatal(err)
	}
	if err := store.Presentation().CreateAttachment(ctx, workspace.Attachment{
		SubjectID:     "owner",
		ID:            "ws-1",
		CanonicalRoot: "/workspace",
		ProviderID:    "provider-ws-1",
		FileDevice:    "1",
		FileInode:     "2",
		DisplayName:   "Workspace",
	}); err != nil {
		_ = store.Close()
		t.Fatal(err)
	}
	const (
		gulSessionID  = "gul-session-case3-distinct"
		providerRunID = "01950000-0000-7000-8000-000000000333"
	)
	if _, err := store.Presentation().InsertBinding(ctx, bindingmodel.Binding{
		SubjectID:           "owner",
		ID:                  gulSessionID,
		WorkspaceID:         "ws-1",
		RunID:               providerRunID,
		ControllerBindingID: "ctrl-binding-1",
		ProviderSessionID:   "provider-sess-1",
	}); err != nil {
		_ = store.Close()
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	resolved, err := resolvePersistedProviderRunID(ctx, dbPath, gulSessionID)
	if err != nil {
		t.Fatalf("resolvePersistedProviderRunID failed: %v", err)
	}
	if resolved != providerRunID || resolved == gulSessionID {
		t.Fatalf("expected distinct provider RunID %q, got %q", providerRunID, resolved)
	}
	if _, err := resolvePersistedProviderRunID(ctx, dbPath, "unknown-gul-session"); err == nil {
		t.Fatal("expected error when resolving unknown Gul session ID")
	}

}
