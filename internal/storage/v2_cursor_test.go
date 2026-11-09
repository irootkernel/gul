package storage

import (
	"strings"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/provider"
)

func TestSnapshotRefreshPreservesConcurrentConsumedCursorAcrossReopen(t *testing.T) {
	s, filename := openTestStore(t)
	observationBinding(t, s)
	ctx := t.Context()
	snapshot := provider.Snapshot{Lifecycle: "RUN_LIFECYCLE_IDLE", Revision: 18, Head: "18", At: time.Now().UTC()}
	if err := s.Engine().Commit(ctx, "owner", "session", engine.Batch{Snapshot: snapshot, Health: "READY", EventCursor: "13"}); err != nil {
		t.Fatal(err)
	}
	old, err := s.Engine().Get(ctx, "owner", "session")
	if err != nil {
		t.Fatal(err)
	}
	// An actor consumes another event after the mutation's initial read.
	if err := s.Engine().Commit(ctx, "owner", "session", engine.Batch{Snapshot: snapshot, Health: "READY", EventCursor: "14"}); err != nil {
		t.Fatal(err)
	}
	snapshot.Revision = 19
	snapshot.Head = "30"
	for _, cursor := range []string{old.EventCursor, "30"} {
		if err := s.Engine().Commit(ctx, "owner", "session", engine.Batch{Snapshot: snapshot, Health: "READY", EventCursor: cursor, PreserveEventCursor: true}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(ctx, filename)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	got, err := reopened.Engine().Get(ctx, "owner", "session")
	if err != nil || got.EventCursor != "14" || got.Snapshot.Revision != 19 {
		t.Fatalf("snapshot refresh changed consumed position: cursor=%q revision=%d err=%v", got.EventCursor, got.Snapshot.Revision, err)
	}
	snapshot.Revision = 18
	if err := reopened.Engine().Commit(ctx, "owner", "session", engine.Batch{Snapshot: snapshot, Health: "READY", PreserveEventCursor: true}); err == nil {
		t.Fatal("older snapshot replaced the newer Run revision")
	}
}

func TestV2SubmitKeepsCapturedHeadSeparateFromConsumedCursor(t *testing.T) {
	s, _ := openTestStore(t)
	observationBinding(t, s)
	repo := s.Engine()
	ctx := t.Context()
	if _, err := s.writer.Exec("INSERT OR IGNORE INTO controller_binding_references VALUES('controller','owner','controllers/current','controller','healthy')"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.writer.Exec("INSERT INTO controller_credential_metadata(binding_id,generation,instance_id,file_identity) VALUES('controller','1','instance','{}')"); err != nil {
		t.Fatal(err)
	}
	if err := repo.Commit(ctx, "owner", "session", engine.Batch{Snapshot: provider.Snapshot{Lifecycle: "RUN_LIFECYCLE_IDLE", Revision: 18, Head: "18", At: time.Now().UTC()}, Health: "READY", EventCursor: "13"}); err != nil {
		t.Fatal(err)
	}
	if err := repo.RecordCreationMode(ctx, "owner", "session", "can_edit"); err != nil {
		t.Fatal(err)
	}
	draft, err := repo.SaveDraft(ctx, "owner", "session", 0, "next instruction")
	if err != nil {
		t.Fatal(err)
	}
	attempt, created, err := repo.BeginSubmitAttempt(ctx, engine.SubmitAttempt{
		SubjectID: "owner", SessionID: "session", AttemptID: "new-submit", ClientAttemptID: "next-client",
		ConsumedDraftRevision: draft.Revision, ProviderWorkspaceID: "provider-workspace", RunID: "run",
		WriteIntent: "write", ExpectedStateRevision: 18, HeadBefore: "18", IdempotencyKey: "original-key",
		CredentialID: "controller", ControllerID: "controller", ControllerGen: 1, PrincipalRef: "sha256:" + strings.Repeat("1", 64),
		ReplayRelpath: "replay/next.pb", ReplaySHA256: strings.Repeat("2", 64),
	}, draft.Content, nil)
	if err != nil || !created || attempt.HeadBefore != "18" {
		t.Fatalf("captured head must not require consumed cursor equality: created=%v head=%q err=%v", created, attempt.HeadBefore, err)
	}
	var cursor string
	if err := s.reader.QueryRow("SELECT event_cursor FROM engine_snapshots WHERE subject_id='owner' AND session_id='session'").Scan(&cursor); err != nil || cursor != "13" {
		t.Fatalf("consumed cursor=%q err=%v", cursor, err)
	}
}
