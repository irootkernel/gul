package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	publicv1 "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v1"
	bindingmodel "github.com/rootkernel/gul/internal/controller/model"
	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/provider"
	"github.com/rootkernel/gul/internal/workspace"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestV12GoldenMigrationPreservesBindingsAndManualUnknown(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	bytes, err := os.ReadFile("testdata/v12.golden.sqlite")
	if err != nil {
		t.Fatal(err)
	}
	filename := filepath.Join(dir, "gul.sqlite")
	if err = os.WriteFile(filename, bytes, 0600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(t.Context(), filename)
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.Presentation().Binding(t.Context(), "golden-subject", "golden-session")
	if err != nil || b.RunID != "golden-run" || b.ControllerBindingID != "golden-binding" {
		t.Fatal("binding lost", b, err)
	}
	var state string
	var key, digest sql.NullString
	if err = s.reader.QueryRow(`SELECT state,idempotency_key,request_digest FROM submit_attempts WHERE attempt_id='golden-unknown'`).Scan(&state, &key, &digest); err != nil || state != "manual" || key.Valid || digest.Valid {
		t.Fatal("legacy attempt became replayable", state, key, digest, err)
	}
	backups, err := filepath.Glob(filepath.Join(dir, ".gul-migration-v12-*.sqlite"))
	if err != nil || len(backups) != 1 {
		t.Fatal(backups, err)
	}
	info, err := os.Stat(backups[0])
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("backup mode", err)
	}
	backup, err := sql.Open("sqlite", databaseURL(backups[0], true))
	if err != nil {
		t.Fatal(err)
	}
	defer backup.Close()
	var version int
	if err = backup.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != 12 {
		t.Fatal("rollback image is not v12", version, err)
	}
	var n int
	if err = backup.QueryRow(`SELECT COUNT(*) FROM primary_session_bindings WHERE session_id='golden-session'`).Scan(&n); err != nil || n != 1 {
		t.Fatal("backup lost session", n, err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(t.Context(), filename)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	again, _ := filepath.Glob(filepath.Join(dir, ".gul-migration-v12-*.sqlite"))
	if len(again) != 1 {
		t.Fatal("reopen repeated migration", again)
	}
}
func TestEngineCacheNewestPagingCommitRollbackAndRetention(t *testing.T) {
	s, _ := openTestStore(t)
	b := observationBinding(t, s)
	r := s.Engine()
	now := time.Now().UTC()
	batch := engine.Batch{Snapshot: provider.Snapshot{Lifecycle: "RUN_LIFECYCLE_IDLE", Mode: "read_only", Head: "20", Revision: 20, At: now}, Health: "READY", TimelineCursor: "20", EventCursor: "20"}
	for _, cursor := range []string{"2", "9", "10", "20"} {
		batch.Items = append(batch.Items, provider.Item{Cursor: cursor, TurnID: "turn", Kind: "user", Text: "PROMPT-CANARY", At: now})
	}
	batch.Items[3].Kind = "assistant"
	batch.Items[3].Text = "ANSWER-CANARY"
	if err := r.Commit(t.Context(), b.SubjectID, b.SessionID, batch); err != nil {
		t.Fatal(err)
	}
	page, err := r.Conversation(t.Context(), b.SubjectID, b.SessionID, "", "", 2)
	if err != nil || len(page.Items) != 2 || page.Items[0].Cursor != "20" || page.Items[1].Cursor != "10" || page.Before != "10" {
		t.Fatal(page, err)
	}
	older, err := r.Conversation(t.Context(), b.SubjectID, b.SessionID, page.Before, "", 2)
	if err != nil || older.Items[0].Cursor != "9" || older.Items[1].Cursor != "2" || older.Before != "" {
		t.Fatal(older, err)
	}
	newer, err := r.Conversation(t.Context(), b.SubjectID, b.SessionID, "", "9", 100)
	if err != nil || len(newer.Items) != 2 {
		t.Fatal(newer, err)
	}
	if _, err = r.Conversation(t.Context(), "foreign", b.SessionID, "", "", 2); err == nil {
		t.Fatal("foreign session content leaked")
	}
	if _, err = r.Conversation(t.Context(), b.SubjectID, b.SessionID, "9", "10", 2); err == nil {
		t.Fatal("accepted ambiguous cursor")
	}
	// A late failure rolls back both new content and the cursor checkpoint.
	if _, err = s.writer.Exec(`CREATE TRIGGER t4_fault BEFORE INSERT ON engine_snapshots BEGIN SELECT RAISE(ABORT,'fault'); END`); err != nil {
		t.Fatal(err)
	}
	batch.Items = []provider.Item{{Cursor: "21", TurnID: "turn", Kind: "user", Text: "ROLLBACK-CANARY", At: now}}
	batch.EventCursor = "21"
	if err = r.Commit(t.Context(), b.SubjectID, b.SessionID, batch); err == nil {
		t.Fatal("fault committed")
	}
	s.writer.Exec(`DROP TRIGGER t4_fault`)
	var n int
	if err = s.reader.QueryRow(`SELECT COUNT(*) FROM conversation_items WHERE cursor='21'`).Scan(&n); err != nil || n != 0 {
		t.Fatal("partial content", n, err)
	}
	got, err := r.Get(t.Context(), b.SubjectID, b.SessionID)
	if err != nil || got.EventCursor != "20" {
		t.Fatal("partial cursor", got, err)
	}
	batch.Items = nil
	batch.EventCursor = "20"
	batch.Snapshot.Closed = true
	batch.Snapshot.At = now.Add(-31 * 24 * time.Hour)
	if err = r.Commit(t.Context(), b.SubjectID, b.SessionID, batch); err != nil {
		t.Fatal(err)
	}
	if err = r.Prune(t.Context(), now, 30*24*time.Hour); err != nil {
		t.Fatal(err)
	}
	page, err = r.Conversation(t.Context(), b.SubjectID, b.SessionID, "", "", 100)
	if err != nil || len(page.Items) != 0 {
		t.Fatal("closed retention", page, err)
	}
}
func TestEngineStorageClassesAndThirtyTurnActivity(t *testing.T) {
	s, _ := openTestStore(t)
	b := observationBinding(t, s)
	r := s.Engine()
	now := time.Now().UTC()
	batch := engine.Batch{Snapshot: provider.Snapshot{Mode: "read_only", At: now}, Health: "READY", TimelineCursor: "0", EventCursor: "0", Items: []provider.Item{{Cursor: "1", Kind: "user", Text: "PROMPT-CANARY", At: now}, {Cursor: "2", Kind: "assistant", Text: "ANSWER-CANARY", At: now}}}
	for i := 1; i <= 35; i++ {
		cursor := time.Unix(int64(i), 0).Format("05")
		batch.Activities = append(batch.Activities, provider.Activity{Cursor: cursor, TurnID: cursor, Kind: "ReasoningSuppressed", ReasoningCount: 1, At: now.Add(time.Duration(i) * time.Second)})
	}
	if err := r.Commit(t.Context(), b.SubjectID, b.SessionID, batch); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := s.reader.QueryRow(`SELECT COUNT(DISTINCT turn_id) FROM activity_events`).Scan(&n); err != nil || n != 30 {
		t.Fatal("activity retention", n, err)
	}
	rows, err := s.reader.QueryContext(t.Context(), `SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%'`)
	if err != nil {
		t.Fatal(err)
	}
	var tables []string
	for rows.Next() {
		var name string
		rows.Scan(&name)
		tables = append(tables, name)
	}
	rows.Close()
	for _, table := range tables {
		rows, err = s.reader.QueryContext(context.Background(), `SELECT * FROM "`+table+`"`)
		if err != nil {
			t.Fatal(err)
		}
		cols, _ := rows.Columns()
		for rows.Next() {
			values := make([]any, len(cols))
			refs := make([]any, len(cols))
			for i := range values {
				refs[i] = &values[i]
			}
			if err = rows.Scan(refs...); err != nil {
				t.Fatal(err)
			}
			data, _ := json.Marshal(values)
			for _, secret := range []string{"PROMPT-CANARY", "ANSWER-CANARY"} {
				if table != "conversation_items" && strings.Contains(string(data), secret) {
					t.Fatal("content escaped class", table)
				}
			}
		}
		rows.Close()
	}
}

func TestLargeAdmittedWorkspaceEventAdvancesDurableCheckpoint(t *testing.T) {
	s, _ := openTestStore(t)
	b := observationBinding(t, s)
	bound := provider.Bound{Binding: bindingmodel.Binding{SubjectID: b.SubjectID, ID: b.SessionID, RunID: b.RunID}, Workspace: workspace.Attachment{ProviderID: b.WorkspaceID, CanonicalRoot: b.AbsoluteRoot}}
	paths := make([]*publicv1.PathProjection, 1000)
	for i := range paths {
		paths[i] = &publicv1.PathProjection{Value: &publicv1.PathProjection_Utf8Path{Utf8Path: fmt.Sprintf("src/%04d/%s.ts", i, strings.Repeat("x", 80))}}
	}
	event := &publicv1.DurableRunEvent{Cursor: "4", EventId: "fixture", OccurredAt: timestamppb.Now(), WorkspaceId: b.WorkspaceID, RunId: b.RunID, ServerKey: "fixture", ServerEpoch: 1, Projection: publicv1.ProjectionProfile_PROJECTION_PROFILE_OPERATIONAL, ProjectionVersion: 1, Stamp: &publicv1.ProjectionStamp{CapturedHeadCursor: "4", RunStateRevision: 4}, Event: &publicv1.DurableRunEvent_WorkspaceChanges{WorkspaceChanges: &publicv1.WorkspaceChanges{Paths: paths}}}
	decoded, err := provider.Decode(&publicv1.RunEventEnvelope{Item: &publicv1.RunEventEnvelope_DurableEvent{DurableEvent: event}}, bound)
	if err != nil || decoded.Activity == nil {
		t.Fatal("legal event rejected", err)
	}
	batch := engine.Batch{Snapshot: provider.Snapshot{Mode: "read_only", At: time.Now().UTC()}, Health: "READY", TimelineCursor: "4", EventCursor: decoded.Cursor, Activities: []provider.Activity{*decoded.Activity}}
	if err = s.Engine().Commit(t.Context(), b.SubjectID, b.SessionID, batch); err != nil {
		t.Fatal("admitted event poisons checkpoint", err)
	}
	fresh, err := s.Engine().Get(t.Context(), b.SubjectID, b.SessionID)
	if err != nil || fresh.EventCursor != "4" {
		t.Fatal("checkpoint did not advance", fresh, err)
	}
	var retained string
	if err = s.reader.QueryRow("SELECT data_json FROM activity_events WHERE cursor='4'").Scan(&retained); err != nil || len(retained) > 32768 {
		t.Fatal("unbounded projection", len(retained), err)
	}
}
