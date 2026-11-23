package storage

import (
	"context"
	"crypto/sha256"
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
	pending, err := r.Conversation(t.Context(), b.SubjectID, b.SessionID, "", "", 2)
	if err != nil || len(pending.Items) != 2 || pending.Items[1].PromptOrdinal != 0 {
		t.Fatal("numbered an unverified prefix", pending, err)
	}
	batch.HistoryStatus, batch.TimelineHead = "ready", batch.TimelineCursor
	if err = r.Commit(t.Context(), b.SubjectID, b.SessionID, batch); err != nil {
		t.Fatal(err)
	}
	page, err := r.Conversation(t.Context(), b.SubjectID, b.SessionID, "", "", 2)
	if err != nil || len(page.Items) != 2 || page.Items[0].Cursor != "20" || page.Items[0].PromptOrdinal != 0 ||
		page.Items[1].Cursor != "10" || page.Items[1].PromptOrdinal != 3 || page.Before != "10" {
		t.Fatal(page, err)
	}
	older, err := r.Conversation(t.Context(), b.SubjectID, b.SessionID, page.Before, "", 2)
	if err != nil || len(older.Items) != 2 || older.Items[0].Cursor != "9" || older.Items[0].PromptOrdinal != 2 ||
		older.Items[1].Cursor != "2" || older.Items[1].PromptOrdinal != 1 || older.Before != "" {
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

func TestRetainedInlineConversationOriginalSurvivesRestartWithoutProvider(t *testing.T) {
	ctx := t.Context()
	s, filename := openTestStore(t)
	b := observationBinding(t, s)
	body := strings.Repeat("수락된 프롬프트\r\n", 16000)
	a := &provider.Artifact{ID: "1", SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(body))), Length: uint64(len(body))}
	now := time.Now().UTC()
	batch := engine.Batch{HistoryOnly: true, HistoryStatus: "degraded", TimelineCursor: "1", TimelineHead: "1",
		Items: []provider.Item{{Cursor: a.ID, TurnID: "turn", Kind: "user", Artifact: a, At: now}}}
	if err := s.Engine().Commit(ctx, b.SubjectID, b.SessionID, batch); err != nil {
		t.Fatal(err)
	}
	batch.InlineOriginals = map[string]string{a.ID: body}
	if err := s.Engine().Commit(ctx, b.SubjectID, b.SessionID, batch); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(ctx, filename)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	repo := reopened.Engine()
	page, err := repo.Conversation(ctx, b.SubjectID, b.SessionID, "", "", 1)
	if err != nil || len(page.Items) != 1 || len(page.Items[0].Text) >= 1024 || page.Items[0].Artifact.SHA256 != a.SHA256 {
		t.Fatalf("unbounded or unbound preview: %v", err)
	}
	read := engine.New(repo, nil, nil, nil)
	got, err := read.Original(ctx, b.SubjectID, b.SessionID, a.ID)
	if err != nil || string(got) != body {
		t.Fatalf("full original unavailable with no provider: got %d bytes: %v", len(got), err)
	}
	if _, err := read.Original(ctx, "foreign", b.SessionID, a.ID); err == nil {
		t.Fatal("the retained original escaped its subject")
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

func TestTimelineInvalidationKeepsKnownDegradationUntilRepair(t *testing.T) {
	store, _ := openTestStore(t)
	binding := observationBinding(t, store)
	repo := store.Engine()
	ctx := t.Context()
	snapshot := engine.Batch{
		Snapshot: provider.Snapshot{Lifecycle: "RUN_LIFECYCLE_IDLE", At: time.Now().UTC()},
		Health:   "READY", HistoryStatus: "pending", TimelineCursor: "0", EventCursor: "0",
	}
	if err := repo.Commit(ctx, binding.SubjectID, binding.SessionID, snapshot); err != nil {
		t.Fatal(err)
	}
	for _, status := range []string{"degraded", "ready"} {
		if err := repo.Commit(ctx, binding.SubjectID, binding.SessionID, engine.Batch{HistoryOnly: true, HistoryStatus: status, TimelineCursor: "0"}); err != nil {
			t.Fatal(err)
		}
		if status == "degraded" {
			if err := repo.Commit(ctx, binding.SubjectID, binding.SessionID, snapshot); err != nil {
				t.Fatal(err)
			}
		}
		current, err := repo.Get(ctx, binding.SubjectID, binding.SessionID)
		if err != nil || current.HistoryStatus != status {
			t.Fatalf("wanted history status %s, got %s: %v", status, current.HistoryStatus, err)
		}
	}
}

func TestKnownOrdinalSurvivesReadyPendingAndDegradation(t *testing.T) {
	store, _ := openTestStore(t)
	b := observationBinding(t, store)
	repo := store.Engine()
	ctx := t.Context()
	now := time.Now().UTC()
	snapshot := engine.Batch{
		Snapshot: provider.Snapshot{Lifecycle: "RUN_LIFECYCLE_IDLE", At: now},
		Health:   "READY", HistoryStatus: "pending", TimelineCursor: "1", EventCursor: "1",
	}
	if err := repo.Commit(ctx, b.SubjectID, b.SessionID, snapshot); err != nil {
		t.Fatal(err)
	}
	page := engine.Batch{HistoryOnly: true, HistoryStatus: "ready", TimelineHead: "1", TimelineCursor: "1",
		Items: []provider.Item{{Cursor: "1", Kind: "user", Text: "accepted prompt", At: now}}}
	if err := repo.Commit(ctx, b.SubjectID, b.SessionID, page); err != nil {
		t.Fatal(err)
	}
	if err := repo.Commit(ctx, b.SubjectID, b.SessionID, snapshot); err != nil {
		t.Fatal(err)
	}
	view, err := repo.Get(ctx, b.SubjectID, b.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.Commit(ctx, b.SubjectID, b.SessionID, engine.Batch{HistoryOnly: true, HistoryStatus: "degraded", TimelineCursor: view.TimelineCursor, TimelineHead: view.TimelineHead}); err != nil {
		t.Fatal(err)
	}
	got, err := repo.Conversation(ctx, b.SubjectID, b.SessionID, "", "", 1)
	if err != nil || len(got.Items) != 1 || got.Items[0].PromptOrdinal != 1 {
		t.Fatalf("ordinals=%+v, error=%v", got, err)
	}
}

func TestCommitVerifiesInlineOriginalSHA256(t *testing.T) {
	ctx := t.Context()
	s, _ := openTestStore(t)
	b := observationBinding(t, s)
	body := strings.Repeat("a", provider.MaximumInline+10)
	badArtifact := &provider.Artifact{ID: "1", SHA256: strings.Repeat("0", 64), Length: uint64(len(body))}
	err := s.Engine().Commit(ctx, b.SubjectID, b.SessionID, engine.Batch{
		HistoryOnly: true, HistoryStatus: "ready", TimelineCursor: "1", TimelineHead: "1",
		Items:           []provider.Item{{Cursor: "1", TurnID: "t1", Kind: "user", Artifact: badArtifact, At: time.Now().UTC()}},
		InlineOriginals: map[string]string{"1": body},
	})
	if err != engine.ErrInvalid {
		t.Fatalf("mismatched inline original sha256 was admitted: %v", err)
	}
}

func TestConversationQueryFilterKindAroundAndContiguousPrefixOrdinals(t *testing.T) {
	ctx := t.Context()
	s, _ := openTestStore(t)
	b := observationBinding(t, s)
	r := s.Engine()
	now := time.Now().UTC()

	// Seed snapshot first, then commit verified prefix up to cursor 6 while tail up to 20 is still pending.
	if err := r.Commit(ctx, b.SubjectID, b.SessionID, engine.Batch{
		Snapshot: provider.Snapshot{Lifecycle: "RUN_LIFECYCLE_IDLE", Mode: "read_only", Head: "20", Revision: 20, At: now},
		Health:   "READY", HistoryStatus: "pending", TimelineCursor: "0", EventCursor: "20",
	}); err != nil {
		t.Fatal(err)
	}
	// Commit seeded suffix item 20 first (timeline_cursor still "0") -> must remain unnumbered.
	if err := r.Commit(ctx, b.SubjectID, b.SessionID, engine.Batch{
		HistoryOnly: true, HistoryStatus: "pending", TimelineCursor: "0", TimelineHead: "20",
		Items: []provider.Item{{Cursor: "20", TurnID: "t10", Kind: "user", Text: "suffix prompt", At: now}},
	}); err != nil {
		t.Fatal(err)
	}
	seeded, err := r.ConversationQuery(ctx, b.SubjectID, b.SessionID, engine.ConversationQuery{Limit: 10})
	if err != nil || len(seeded.Items) != 1 || seeded.Items[0].PromptOrdinal != 0 {
		t.Fatalf("seeded suffix was numbered before prefix backfill: %+v err=%v", seeded, err)
	}

	// Commit verified contiguous prefix 1..6 while status remains pending (head is 20).
	prefixItems := []provider.Item{
		{Cursor: "1", TurnID: "t1", Kind: "user", Text: "p1", At: now},
		{Cursor: "2", TurnID: "t1", Kind: "assistant", Text: "a1", At: now},
		{Cursor: "3", TurnID: "t2", Kind: "user", Text: "p2", At: now},
		{Cursor: "4", TurnID: "t2", Kind: "assistant", Text: "a2", At: now},
		{Cursor: "5", TurnID: "t3", Kind: "user", Text: "p3", At: now},
		{Cursor: "6", TurnID: "t3", Kind: "assistant", Text: "a3", At: now},
	}
	if err := r.Commit(ctx, b.SubjectID, b.SessionID, engine.Batch{
		HistoryOnly: true, HistoryStatus: "pending", TimelineCursor: "6", TimelineHead: "20",
		Items: prefixItems,
	}); err != nil {
		t.Fatal(err)
	}

	// Prefix items <= 6 MUST keep 1-based ordinals; suffix item 20 (> 6) MUST remain 0.
	allPage, err := r.ConversationQuery(ctx, b.SubjectID, b.SessionID, engine.ConversationQuery{Limit: 10})
	if err != nil || len(allPage.Items) != 7 {
		t.Fatalf("allPage=%+v err=%v", allPage, err)
	}
	if allPage.Items[0].Cursor != "20" || allPage.Items[0].PromptOrdinal != 0 {
		t.Fatalf("unverified suffix got ordinal: %+v", allPage.Items[0])
	}
	if allPage.Items[2].Cursor != "5" || allPage.Items[2].PromptOrdinal != 3 ||
		allPage.Items[4].Cursor != "3" || allPage.Items[4].PromptOrdinal != 2 ||
		allPage.Items[6].Cursor != "1" || allPage.Items[6].PromptOrdinal != 1 {
		t.Fatalf("verified prefix lost ordinals during pending tail: %+v", allPage.Items)
	}

	// Mark history ready up to 20 and test filter_kind + around cursor windows.
	if err := r.Commit(ctx, b.SubjectID, b.SessionID, engine.Batch{
		HistoryOnly: true, HistoryStatus: "ready", TimelineCursor: "20", TimelineHead: "20",
	}); err != nil {
		t.Fatal(err)
	}
	usersOnly, err := r.ConversationQuery(ctx, b.SubjectID, b.SessionID, engine.ConversationQuery{Kind: "user", Limit: 10})
	if err != nil || len(usersOnly.Items) != 4 ||
		usersOnly.Items[0].Cursor != "20" || usersOnly.Items[0].PromptOrdinal != 4 ||
		usersOnly.Items[1].Cursor != "5" || usersOnly.Items[1].PromptOrdinal != 3 ||
		usersOnly.Items[2].Cursor != "3" || usersOnly.Items[2].PromptOrdinal != 2 ||
		usersOnly.Items[3].Cursor != "1" || usersOnly.Items[3].PromptOrdinal != 1 {
		t.Fatalf("user filter mismatch: %+v err=%v", usersOnly, err)
	}

	// Around cursor "3" with limit 4 -> wantNewer = 1 ("4"), takeOlder = 3 ("3","2","1"), no older left.
	aroundMid, err := r.ConversationQuery(ctx, b.SubjectID, b.SessionID, engine.ConversationQuery{Around: "3", Limit: 4})
	if err != nil || len(aroundMid.Items) != 4 ||
		aroundMid.Items[0].Cursor != "4" || aroundMid.Items[1].Cursor != "3" || aroundMid.Items[1].PromptOrdinal != 2 ||
		aroundMid.Items[3].Cursor != "1" || aroundMid.Items[3].PromptOrdinal != 1 || aroundMid.Before != "" || aroundMid.After != "4" {
		t.Fatalf("aroundMid mismatch: %+v err=%v", aroundMid, err)
	}

	// Around cursor "5" with limit 3 -> wantNewer = 1 ("6"), takeOlder = 2 ("5","4"), older items exist so Before="4".
	aroundHasMore, err := r.ConversationQuery(ctx, b.SubjectID, b.SessionID, engine.ConversationQuery{Around: "5", Limit: 3})
	if err != nil || len(aroundHasMore.Items) != 3 ||
		aroundHasMore.Items[0].Cursor != "6" || aroundHasMore.Items[1].Cursor != "5" || aroundHasMore.Items[1].PromptOrdinal != 3 ||
		aroundHasMore.Items[2].Cursor != "4" || aroundHasMore.Before != "4" || aroundHasMore.After != "6" {
		t.Fatalf("aroundHasMore mismatch: %+v err=%v", aroundHasMore, err)
	}

	// Dual anchor must fail with ErrInvalid.
	if _, err := r.ConversationQuery(ctx, b.SubjectID, b.SessionID, engine.ConversationQuery{Before: "5", Around: "3", Limit: 5}); err != engine.ErrInvalid {
		t.Fatalf("dual anchor accepted: %v", err)
	}
}

func TestPruneMaintenanceExpiresIdleDraftsPreservesHighWaterAndSubmitAttachments(t *testing.T) {
	ctx := t.Context()
	s, _ := openTestStore(t)
	b := observationBinding(t, s)
	r := s.Engine()

	// Create a second session with a fresh draft that must NOT expire.
	b2 := bindingmodel.Binding{SubjectID: b.SubjectID, ID: "fresh-session", WorkspaceID: "ws", RunID: "run-2", ControllerBindingID: "binding-2", ProviderSessionID: "provider-session-2"}
	if _, err := s.Presentation().InsertBinding(ctx, b2); err != nil {
		t.Fatal(err)
	}

	// Stage two attachments on b: att-unref (only in draft) and att-held (also referenced by an unresolved submit attempt).
	attUnref := engine.Attachment{ID: "att-unref", MediaType: "image/jpeg", ByteLength: 12, SHA256: strings.Repeat("a", 64), Detail: "auto", RelativeName: "unref.jpg"}
	attHeld := engine.Attachment{ID: "att-held", MediaType: "image/jpeg", ByteLength: 12, SHA256: strings.Repeat("b", 64), Detail: "auto", RelativeName: "held.jpg"}
	d, _, err := r.StageDraftAttachment(ctx, b.SubjectID, b.SessionID, 0, attUnref)
	if err != nil {
		t.Fatal(err)
	}
	d, _, err = r.StageDraftAttachment(ctx, b.SubjectID, b.SessionID, d.Revision, attHeld)
	if err != nil {
		t.Fatal(err)
	}
	d, _, err = r.SaveDraftWithAttachments(ctx, b.SubjectID, b.SessionID, d.Revision, "stale draft text", []string{attUnref.ID, attHeld.ID}, true)
	if err != nil {
		t.Fatal(err)
	}
	// Reference att-held from an unresolved submit attempt (unknown state, no lock so draft itself is editable).
	oldTime := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	oldStamp := timestamp(oldTime)
	if _, err := s.writer.ExecContext(ctx, `INSERT INTO submit_attempts(attempt_id,subject_id,session_id,head_before,revision_before,state,created_at) VALUES('sub-held',?,?,'0','1','unknown',?)`, b.SubjectID, b.SessionID, oldStamp); err != nil {
		t.Fatal(err)
	}
	if _, err := s.writer.ExecContext(ctx, `INSERT INTO submit_attempt_details(subject_id,session_id,attempt_id,client_attempt_id,consumed_draft_revision,provider_workspace_id,run_id,had_unknown,substate,write_intent,effort,expected_state_revision,head_before,idempotency_key,credential_id,controller_id,controller_generation,principal_ref,replay_relpath,replay_sha256,updated_at)
VALUES(?,?,'sub-held','client-held',1,'pw','run',1,'recovery_needed','write','',1,'0','idem-1','cred','ctrl',1,'prin','replay/sub.pb',?,?)`, b.SubjectID, b.SessionID, strings.Repeat("c", 64), oldStamp); err != nil {
		t.Fatal(err)
	}
	if _, err := s.writer.ExecContext(ctx, `INSERT INTO submit_attempt_attachments(subject_id,session_id,attempt_id,ordinal,attachment_id) VALUES(?,?,'sub-held',0,?)`, b.SubjectID, b.SessionID, attHeld.ID); err != nil {
		t.Fatal(err)
	}

	// Backdate b's draft to 31 days ago; keep b2's draft fresh.
	if _, err := s.writer.ExecContext(ctx, `UPDATE drafts SET updated_at=? WHERE subject_id=? AND session_id=?`, fmt.Sprintf("%d|%s", d.Revision, oldStamp), b.SubjectID, b.SessionID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.writer.ExecContext(ctx, `UPDATE draft_revisions SET updated_at=? WHERE subject_id=? AND session_id=?`, oldStamp, b.SubjectID, b.SessionID); err != nil {
		t.Fatal(err)
	}
	if _, err := r.SaveDraft(ctx, b2.SubjectID, b2.ID, 0, "fresh draft text"); err != nil {
		t.Fatal(err)
	}
	now := oldTime.Add(31 * 24 * time.Hour)
	freshStamp := timestamp(now.Add(-24 * time.Hour))
	if _, err := s.writer.ExecContext(ctx, `UPDATE drafts SET updated_at=? WHERE subject_id=? AND session_id=?`, "1|"+freshStamp, b2.SubjectID, b2.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.writer.ExecContext(ctx, `UPDATE draft_revisions SET updated_at=? WHERE subject_id=? AND session_id=?`, freshStamp, b2.SubjectID, b2.ID); err != nil {
		t.Fatal(err)
	}

	// Simulate legacy provider_replay_material table with one expired and one unexpired row.
	if _, err := s.writer.ExecContext(ctx, `CREATE TABLE provider_replay_material (id TEXT PRIMARY KEY, expires_at TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.writer.ExecContext(ctx, `INSERT INTO provider_replay_material VALUES('expired', ?), ('live', ?)`, timestamp(now.Add(-time.Hour)), timestamp(now.Add(time.Hour))); err != nil {
		t.Fatal(err)
	}

	tombstoned, err := r.PruneMaintenance(ctx, now, 30*24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	// Only unref.jpg must be tombstoned; held.jpg must survive for the unresolved submit attempt.
	if len(tombstoned) != 1 || tombstoned[0] != "unref.jpg" {
		t.Fatalf("unexpected tombstoned attachments: %v", tombstoned)
	}
	afterStale, err := r.GetDraft(ctx, b.SubjectID, b.SessionID)
	if err != nil || afterStale.Content != "" || len(afterStale.Attachments) != 0 || afterStale.Revision <= d.Revision {
		t.Fatalf("stale draft did not expire cleanly with monotonic revision: before=%d after=%+v err=%v", d.Revision, afterStale, err)
	}
	var highWater uint64
	if err := s.reader.QueryRowContext(ctx, `SELECT high_water_revision FROM draft_revisions WHERE subject_id=? AND session_id=?`, b.SubjectID, b.SessionID).Scan(&highWater); err != nil || highWater < d.Revision {
		t.Fatalf("high_water_revision regressed: %d < %d (err=%v)", highWater, d.Revision, err)
	}
	afterFresh, err := r.GetDraft(ctx, b2.SubjectID, b2.ID)
	if err != nil || afterFresh.Content != "fresh draft text" {
		t.Fatalf("fresh draft was expired: %+v err=%v", afterFresh, err)
	}
	var remainingLegacy int
	if err := s.reader.QueryRowContext(ctx, `SELECT COUNT(*) FROM provider_replay_material`).Scan(&remainingLegacy); err != nil || remainingLegacy != 1 {
		t.Fatalf("legacy provider_replay_material purge failed: remaining=%d err=%v", remainingLegacy, err)
	}
}
