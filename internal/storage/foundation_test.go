package storage

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/provider"
)

func TestCreationModeCannotFollowWriterAndDirectGetIsSubjectBounded(t *testing.T) {
	s, _ := openTestStore(t)
	b := observationBinding(t, s)
	r := s.Engine()
	now := time.Now().UTC()
	batch := engine.Batch{Snapshot: provider.Snapshot{Mode: "can_edit", EffectiveAccess: "writer_verified", At: now}, Health: "READY", TimelineCursor: "opaque:token", EventCursor: "4", Items: []provider.Item{{Cursor: "4", TurnID: "turn", Kind: "assistant", Text: strings.Repeat("한🦊", 2000), At: now}}}
	if err := r.Commit(t.Context(), b.SubjectID, b.SessionID, batch); err != nil {
		t.Fatal(err)
	}
	got, err := r.Get(t.Context(), b.SubjectID, b.SessionID)
	if err != nil || got.Mode != "unknown" || got.Snapshot.EffectiveAccess != "writer_verified" || len([]rune(got.Preview)) != 200 {
		t.Fatal(got, err)
	}
	if _, err = r.Get(t.Context(), "foreign", b.SessionID); err != engine.ErrNotFound {
		t.Fatal("cross-subject read", err)
	}
	// A corrupt unrelated session must not enter this actor's direct query.
	for _, query := range []string{
		`INSERT INTO direct_session_presentations SELECT subject_id,'unrelated',workspace_id,'unrelated',hidden FROM direct_session_presentations WHERE session_id=?`,
		`INSERT INTO primary_session_bindings SELECT subject_id,'unrelated',workspace_id,'unrelated-run',controller_binding_id,provider_session_id,configuration_json,observed_at FROM primary_session_bindings WHERE session_id=?`,
		`INSERT INTO engine_snapshots SELECT subject_id,'unrelated',lifecycle,health,'corrupt-revision',timeline_cursor,event_cursor,pending_approvals,active,closed_at,observed_at FROM engine_snapshots WHERE session_id=?`,
	} {
		if _, err = s.writer.Exec(query, b.SessionID); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = r.Get(t.Context(), b.SubjectID, b.SessionID); err != nil {
		t.Fatal("direct Get read an unrelated session", err)
	}
	if err = r.RecordCreationMode(t.Context(), b.SubjectID, b.SessionID, "read_only"); err != nil {
		t.Fatal(err)
	}
	if err = r.RecordCreationMode(t.Context(), b.SubjectID, b.SessionID, "can_edit"); err == nil {
		t.Fatal("creation mode changed")
	}
	batch.Snapshot.Mode = "can_edit"
	batch.Snapshot.EffectiveAccess = "unverified"
	batch.TimelineCursor = "stale-token"
	if err = r.Commit(t.Context(), b.SubjectID, b.SessionID, batch); err != nil {
		t.Fatal(err)
	}
	got, err = r.Get(t.Context(), b.SubjectID, b.SessionID)
	if err != nil || got.Mode != "read_only" || got.Snapshot.EffectiveAccess != "unverified" || got.TimelineCursor != "opaque:token" {
		t.Fatal("observation changed immutable mode or history", got, err)
	}
	// A history page changes neither the fresh authority nor delivered checkpoint.
	if err = r.Commit(t.Context(), b.SubjectID, b.SessionID, engine.Batch{HistoryOnly: true, TimelineCursor: "next:signed", TimelineHead: "captured:head", HistoryStatus: "degraded"}); err != nil {
		t.Fatal(err)
	}
	got, err = r.Get(t.Context(), b.SubjectID, b.SessionID)
	if err != nil || got.EventCursor != "4" || got.Health != "READY" || got.TimelineCursor != "next:signed" || got.HistoryStatus != "degraded" {
		t.Fatal(got, err)
	}
}

func TestInflightHistoryCannotMarkClosedCacheComplete(t *testing.T) {
	s, _ := openTestStore(t)
	b := observationBinding(t, s)
	r := s.Engine()
	batch := engine.Batch{Snapshot: provider.Snapshot{Closed: true, At: time.Now().UTC()}, Health: "READY", TimelineCursor: "0", EventCursor: "4", HistoryStatus: "pending"}
	if err := r.Commit(t.Context(), b.SubjectID, b.SessionID, batch); err != nil {
		t.Fatal(err)
	}
	if err := r.Commit(t.Context(), b.SubjectID, b.SessionID, engine.Batch{HistoryOnly: true, TimelineCursor: "3", TimelineHead: "3", HistoryStatus: "ready"}); err != nil {
		t.Fatal(err)
	}
	got, err := r.Get(t.Context(), b.SubjectID, b.SessionID)
	if err != nil || !got.Snapshot.Closed || got.HistoryStatus != "pending" || got.EventCursor != "4" {
		t.Fatal("stale in-flight page erased closed recovery", got, err)
	}
}

func TestV13UpgradePreservesDigestUnknownAndRollbackImage(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	filename := filepath.Join(dir, "gul.sqlite")
	data, err := os.ReadFile("testdata/v12.golden.sqlite")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filename, data, 0600); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", databaseURL(filename, false))
	if err != nil {
		t.Fatal(err)
	}
	if err = applyMigration(t.Context(), db, 13); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`UPDATE session_modes SET mode='can_edit'`); err != nil {
		t.Fatal(err)
	}
	var before string
	if err = db.QueryRow(`SELECT digest FROM schema_migrations WHERE version=13`).Scan(&before); err != nil {
		t.Fatal(err)
	}
	db.Close()
	s, err := Open(t.Context(), filename)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	got, err := s.Engine().Get(t.Context(), "golden-subject", "golden-session")
	if err != nil || got.Mode != "unknown" {
		t.Fatal("derived v13 mode became immutable", got, err)
	}
	var after, state string
	var key, digest sql.NullString
	if err = s.reader.QueryRow(`SELECT digest FROM schema_migrations WHERE version=13`).Scan(&after); err != nil || after != before {
		t.Fatal("migration 13 rewritten", err)
	}
	if err = s.reader.QueryRow(`SELECT state,idempotency_key,request_digest FROM submit_attempts WHERE attempt_id='golden-unknown'`).Scan(&state, &key, &digest); err != nil || state != "manual" || key.Valid || digest.Valid {
		t.Fatal("unknown became replayable", err)
	}
	backups, err := filepath.Glob(filepath.Join(dir, ".gul-migration-v13-*.sqlite"))
	if err != nil || len(backups) != 1 {
		t.Fatal(backups, err)
	}
	// Restore only Gul data into scratch. No provider file is read or restored.
	backup, err := os.ReadFile(backups[0])
	if err != nil {
		t.Fatal(err)
	}
	restored := filepath.Join(dir, "restored.sqlite")
	if err = os.WriteFile(restored, backup, 0600); err != nil {
		t.Fatal(err)
	}
	rollback, err := sql.Open("sqlite", databaseURL(restored, true))
	if err != nil {
		t.Fatal(err)
	}
	defer rollback.Close()
	if err = verifyDatabaseVersion(t.Context(), rollback, 13); err != nil {
		t.Fatal("rollback image invalid", err)
	}
}

func TestSafeActivityPersistenceAndSubjectIsolation(t *testing.T) {
	s, _ := openTestStore(t)
	b := observationBinding(t, s)
	r := s.Engine()
	at := time.Now().UTC()
	status := int32(2)
	if err := r.Commit(t.Context(), b.SubjectID, b.SessionID, engine.Batch{Snapshot: provider.Snapshot{At: at}, EventCursor: "4", Health: "READY", Activities: []provider.Activity{{Cursor: "4", Kind: "CommandCompleted", Command: []string{"echo", "[redacted]"}, ExitStatus: &status, At: at}}}); err != nil {
		t.Fatal(err)
	}
	rows, err := r.Activity(t.Context(), b.SubjectID, b.SessionID)
	if err != nil || len(rows) != 1 || strings.Join(rows[0].Command, " ") != "echo [redacted]" || *rows[0].ExitStatus != 2 || !rows[0].At.Equal(at) {
		t.Fatal(rows, err)
	}
	if _, err = r.Activity(t.Context(), "foreign", b.SessionID); err != engine.ErrNotFound {
		t.Fatal(err)
	}
}

func TestDraftCASNonReusedRevisionsAndUpdateSessionIsolation(t *testing.T) {
	s, _ := openTestStore(t)
	b := observationBinding(t, s)
	r := s.Engine()
	empty, err := r.GetDraft(t.Context(), b.SubjectID, b.SessionID)
	if err != nil || empty.Revision != 0 || empty.Content != "" {
		t.Fatal("initial empty draft", empty, err)
	}
	if _, err = r.GetDraft(t.Context(), "foreign", b.SessionID); err != engine.ErrNotFound {
		t.Fatal("cross-subject draft read", err)
	}
	saved1, err := r.SaveDraft(t.Context(), b.SubjectID, b.SessionID, 0, "초안 A")
	if err != nil || saved1.Conflict || saved1.Revision != 1 || saved1.Content != "초안 A" {
		t.Fatal("first save", saved1, err)
	}
	// Stale base revision conflicts without overwriting current content.
	conflict, err := r.SaveDraft(t.Context(), b.SubjectID, b.SessionID, 0, "오래된 클라이언트")
	if err != nil || !conflict.Conflict || conflict.Revision != 1 || conflict.Content != "초안 A" {
		t.Fatal("expected CAS conflict", conflict, err)
	}
	// Clearing advances to a non-reused revision so a delayed save at rev 0 or 1 cannot match.
	cleared, err := r.SaveDraft(t.Context(), b.SubjectID, b.SessionID, 1, "")
	if err != nil || cleared.Conflict || cleared.Revision != 2 || cleared.Content != "" {
		t.Fatal("clear draft", cleared, err)
	}
	delayed, err := r.SaveDraft(t.Context(), b.SubjectID, b.SessionID, 0, "지연된 재작성")
	if err != nil || !delayed.Conflict || delayed.Revision != 2 || delayed.Content != "" {
		t.Fatal("delayed save matched cleared draft", delayed, err)
	}
	fav := true
	arch := true
	name := "개편된 자율 세션"
	updated, err := r.UpdateSession(t.Context(), b.SubjectID, b.SessionID, engine.SessionPatch{Name: &name, Favorite: &fav, Archived: &arch})
	if err != nil || updated.Name != name || !updated.Favorite || !updated.Archived {
		t.Fatal("update session", updated, err)
	}
	if _, err = r.UpdateSession(t.Context(), "foreign", b.SessionID, engine.SessionPatch{Favorite: &fav}); err != engine.ErrNotFound {
		t.Fatal("cross-subject update", err)
	}
}
