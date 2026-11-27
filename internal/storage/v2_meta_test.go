package storage

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/auth"
	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/push"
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
	// Empty recency returns ("", nil) without error
	if got, err := meta.LastUsedWorkspace(ctx, "subj-1"); err != nil || got != "" {
		t.Fatalf("LastUsedWorkspace empty = %q, %v; want '', nil", got, err)
	}
}

func TestV2PushLifecycleWithoutLegacyBindings(t *testing.T) {
	store, _ := openTestStore(t)
	ctx := context.Background()
	subject := provisionPassword(t, store, []byte("v2 push test password"))
	creds, err := auth.NewSessions(store.Auth()).Issue(ctx, subject)
	if err != nil {
		t.Fatal(err)
	}
	digest := auth.SecretDigest(creds.Token)
	if err := store.V2Meta().UpsertSessionMeta(ctx, engine.DirectSessionMetadata{
		SubjectID:   subject,
		SessionID:   "sess-v2-1",
		WorkspaceID: "ws-1",
		DisplayName: "V2 Push Actor",
	}); err != nil {
		t.Fatal(err)
	}

	priv, err := push.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	pub, err := push.PublicKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	sub, err := store.Push().Subscribe(ctx, push.Subscription{
		Subject:  subject,
		Digest:   digest,
		Endpoint: "https://fcm.googleapis.com/fcm/send/v2-push-test",
		Public:   pub,
		Auth:     make([]byte, 16),
	})
	if err != nil {
		t.Fatalf("Subscribe failed: %v", err)
	}

	// 1. RecordV2Push for interaction_requested (no primary_session_bindings row exists!)
	if err := store.Push().RecordV2Push(ctx, "sess-v2-1", "intr-1", "interaction_requested"); err != nil {
		t.Fatalf("RecordV2Push interaction_requested failed: %v", err)
	}
	job, ok, err := store.Push().Claim(ctx)
	if err != nil || !ok || job.Payload.Session != "sess-v2-1" || job.Payload.Kind != "approval" || job.BindingID != "dolgorae-v2" {
		t.Fatalf("Claim approval failed: job=%+v ok=%v err=%v", job, ok, err)
	}
	if current, err := store.Push().Current(ctx, job); err != nil || !current {
		t.Fatalf("Current(approval) = %v, %v; want true, nil", current, err)
	}
	if err := store.Push().Finish(ctx, job, push.Accepted); err != nil {
		t.Fatalf("Finish(approval) failed: %v", err)
	}

	// 2. RecordV2Push for turn_completed + deduplication on repeat cursor
	if err := store.Push().RecordV2Push(ctx, "sess-v2-1", "42", "turn_completed"); err != nil {
		t.Fatalf("RecordV2Push turn_completed failed: %v", err)
	}
	if err := store.Push().RecordV2Push(ctx, "sess-v2-1", "42", "turn_completed"); err != nil {
		t.Fatalf("duplicate RecordV2Push failed: %v", err)
	}
	job2, ok, err := store.Push().Claim(ctx)
	if err != nil || !ok || job2.Payload.Kind != "done" {
		t.Fatalf("Claim done failed: job=%+v ok=%v err=%v", job2, ok, err)
	}
	if err := store.Push().Finish(ctx, job2, push.Accepted); err != nil {
		t.Fatalf("Finish(done) failed: %v", err)
	}
	if _, ok, err := store.Push().Claim(ctx); err != nil || ok {
		t.Fatalf("expected deduplicated queue to be empty, got ok=%v err=%v", ok, err)
	}

	// 3. QueueTest succeeds for owned v2 session and fails for unknown session
	if err := store.Push().QueueTest(ctx, subject, digest, sub.ID, "sess-v2-1"); err != nil {
		t.Fatalf("QueueTest for v2 session failed: %v", err)
	}
	job3, ok, err := store.Push().Claim(ctx)
	if err != nil || !ok || job3.Payload.Session != "sess-v2-1" || job3.Payload.Kind != "done" {
		t.Fatalf("Claim QueueTest failed: job=%+v ok=%v err=%v", job3, ok, err)
	}
	if current, err := store.Push().Current(ctx, job3); err != nil || !current {
		t.Fatalf("Current(QueueTest) = %v, %v; want true, nil", current, err)
	}
	if err := store.Push().QueueTest(ctx, subject, digest, sub.ID, "missing-session"); err != push.ErrNotFound {
		t.Fatalf("expected ErrNotFound for unknown session, got %v", err)
	}
}
