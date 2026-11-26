package storage

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/engine"
)

func openTestStore(t *testing.T) (*Store, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "state")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	filename := filepath.Join(dir, "gul.sqlite")
	store, err := Open(context.Background(), filename)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store, filename
}

func TestV2MetaAndDraftsLifecycle(t *testing.T) {
	store, _ := openTestStore(t)
	ctx := context.Background()
	if err := store.Auth().CreateAccount(ctx, "subj-1", time.Now()); err != nil {
		t.Fatal(err)
	}
	meta := store.V2Meta()

	if err := meta.UpsertSessionMeta(ctx, engine.DirectSessionMetadata{
		SubjectID:   "subj-1",
		SessionID:   "sess-1",
		WorkspaceID: "ws-1",
		DisplayName: "My Actor",
	}); err != nil {
		t.Fatal(err)
	}
	fav := true
	updated, err := meta.UpdateSessionFlags(ctx, "subj-1", "sess-1", nil, &fav, nil)
	if err != nil || !updated.Favorite || updated.DisplayName != "My Actor" {
		t.Fatalf("unexpected updated meta: %+v err=%v", updated, err)
	}

	// Draft CAS + attachment staging + consume
	d, conflict, _, err := meta.SaveDraft(ctx, "subj-1", "sess-1", 0, "hello world", nil, false)
	if err != nil || conflict || d.Revision != 1 || d.Content != "hello world" {
		t.Fatalf("SaveDraft failed: %+v conflict=%v err=%v", d, conflict, err)
	}
	// Stale revision reports conflict without overwriting
	cur, conflict, _, err := meta.SaveDraft(ctx, "subj-1", "sess-1", 0, "stale", nil, false)
	if err != nil || !conflict || cur.Content != "hello world" || cur.Revision != 1 {
		t.Fatalf("expected conflict on stale draft save: %+v conflict=%v err=%v", cur, conflict, err)
	}
	d2, err := meta.StageAttachment(ctx, "subj-1", "sess-1", 1, engine.Attachment{
		ID: "att-1", MediaType: "image/jpeg", ByteLength: 100, SHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
	})
	if err != nil || d2.Revision != 2 || len(d2.Attachments) != 1 {
		t.Fatalf("StageAttachment failed: %+v err=%v", d2, err)
	}
	d3, _, err := meta.ConsumeDraft(ctx, "subj-1", "sess-1", 2)
	if err != nil || d3.Revision != 3 || d3.Content != "" || len(d3.Attachments) != 0 {
		t.Fatalf("ConsumeDraft failed: %+v err=%v", d3, err)
	}
}
