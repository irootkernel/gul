//go:build native_gate_b && !release && darwin

package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/provider"
	"github.com/rootkernel/gul/internal/session"
)

func snapshotNonSyntheticDatabaseState(t *testing.T, ctx context.Context, db *sql.DB) string {
	t.Helper()
	tables := []struct {
		name  string
		query string
	}{
		{"provider_operation_attempts", "SELECT operation_id,subject_id,operation_kind,request_sha256,COALESCE(replay_key,''),replay_available,controller_references,state,created_at FROM provider_operation_attempts ORDER BY operation_id"},
		{"session_close_attempts", "SELECT attempt_id,subject_id,session_id,request_id,request_sha256,operation_kind,interrupt,created_at,dispatch_finished,outcome_status,operation_ref,code,next_action FROM session_close_attempts ORDER BY attempt_id"},
		{"writer_attempt_details", "SELECT operation_id,writer_revision_before,writer_generation_before,dispatch_finished FROM writer_attempt_details ORDER BY operation_id"},
		{"interrupt_attempt_details", "SELECT operation_id,turn_id,run_revision_before,head_before,dispatch_finished FROM interrupt_attempt_details ORDER BY operation_id"},
		{"creation_attempts", "SELECT subject_id,client_attempt_id,attempt_id,state,created_at FROM creation_attempts ORDER BY subject_id,client_attempt_id"},
		{"creation_attempt_details", "SELECT subject_id,client_attempt_id,workspace_id,session_id,had_unknown,substate,updated_at FROM creation_attempt_details ORDER BY subject_id,client_attempt_id"},
		{"submit_attempts", "SELECT attempt_id,subject_id,session_id,state,created_at FROM submit_attempts ORDER BY attempt_id"},
		{"submit_attempt_details", "SELECT subject_id,session_id,attempt_id,client_attempt_id,had_unknown,substate,updated_at FROM submit_attempt_details ORDER BY subject_id,session_id,attempt_id"},
		{"runtime_projection_cache", "SELECT subject_id,session_id,aggregate_kind,projection_stamp,freshness,invalidation_floor FROM runtime_projection_cache ORDER BY subject_id,session_id,aggregate_kind"},
		{"observation_refreshes", "SELECT subject_id,session_id,refresh_mask FROM observation_refreshes ORDER BY subject_id,session_id"},
		{"direct_session_presentations_active", "SELECT subject_id,session_id,workspace_id,display_name,hidden FROM direct_session_presentations WHERE session_id NOT LIKE 'm2-synthetic-closed-%' ORDER BY subject_id,session_id"},
		{"primary_session_bindings_active", "SELECT subject_id,session_id,workspace_id,run_id,controller_binding_id,provider_session_id,configuration_json,COALESCE(observed_at,'') FROM primary_session_bindings WHERE session_id NOT LIKE 'm2-synthetic-closed-%' ORDER BY subject_id,session_id"},
		{"engine_snapshots_active", "SELECT subject_id,session_id,lifecycle,health,revision,timeline_cursor,event_cursor,pending_approvals,active,COALESCE(closed_at,''),observed_at FROM engine_snapshots WHERE session_id NOT LIKE 'm2-synthetic-closed-%' ORDER BY subject_id,session_id"},
		{"session_foundation_all", "SELECT subject_id,session_id,creation_mode,requested_access,effective_access,attention,history_status,timeline_head FROM session_foundation ORDER BY subject_id,session_id"},
		{"v2_close_observations_all", "SELECT subject_id,session_id,signature,progress_at,closing,attention FROM v2_close_observations ORDER BY subject_id,session_id"},
	}
	dump := make(map[string][][]string, len(tables))
	for _, tbl := range tables {
		rows, err := db.QueryContext(ctx, tbl.query)
		if err != nil {
			t.Fatalf("query %s: %v", tbl.name, err)
		}
		cols, err := rows.Columns()
		if err != nil {
			_ = rows.Close()
			t.Fatalf("columns %s: %v", tbl.name, err)
		}
		var tableRows [][]string
		for rows.Next() {
			vals := make([]any, len(cols))
			ptrs := make([]any, len(cols))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			if err := rows.Scan(ptrs...); err != nil {
				_ = rows.Close()
				t.Fatalf("scan %s: %v", tbl.name, err)
			}
			rowStrs := make([]string, len(cols))
			for i, v := range vals {
				rowStrs[i] = fmt.Sprint(v)
			}
			tableRows = append(tableRows, rowStrs)
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			t.Fatalf("rows err %s: %v", tbl.name, err)
		}
		_ = rows.Close()
		dump[tbl.name] = tableRows
	}
	raw, err := json.Marshal(dump)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestNativeM2ActorReadsCoexistWith500SyntheticClosedRowsWithoutHistoryScan(t *testing.T) {
	ctx := t.Context()
	root, err := os.MkdirTemp("/tmp", "gul-m2-actor-meter-")
	if err != nil {
		t.Fatal(err)
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	if err := os.Chmod(root, 0o700); err != nil {
		t.Fatal(err)
	}

	// Verify read-only and existing-writer helpers never create a missing DB file,
	// including raw mode=rw DSN opening if a race occurs after file validation.
	missingDB := filepath.Join(root, "does-not-exist.sqlite")
	if rwDB, err := sql.Open("sqlite", databaseURL(missingDB, false)+"&mode=rw"); err == nil {
		if pingErr := rwDB.PingContext(ctx); pingErr == nil {
			_ = rwDB.Close()
			t.Fatal("expected mode=rw SQLite open to fail on missing DB")
		}
		_ = rwDB.Close()
	}
	if _, err := ResolveNativeM2PersistedProviderRunID(ctx, missingDB, "session"); err == nil {
		t.Fatal("expected error resolving binding from missing DB")
	}
	if _, err := MeasureNativeM2LocalActorReads(ctx, missingDB, []string{"session"}, 500, ""); err == nil {
		t.Fatal("expected error measuring reads on missing DB")
	}
	if _, err := SeedNativeM2ClosedBenchmarkRows(ctx, missingDB, 10, root, ""); err == nil {
		t.Fatal("expected error seeding rows into missing DB")
	}
	for _, candidate := range []string{missingDB, missingDB + "-wal", missingDB + "-shm"} {
		if _, statErr := os.Lstat(candidate); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("missing DB artifact %s was spuriously created: err=%v", candidate, statErr)
		}
	}

	dbPath := filepath.Join(root, "gul.sqlite")
	store, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	// Keep store OPEN during seed, measure, and binding lookup to prove live-owner safety.
	defer store.Close()

	binding := observationBinding(t, store)
	repo := store.Engine()
	now := time.Date(2026, 11, 10, 0, 0, 0, 0, time.UTC)
	if err := repo.Commit(ctx, binding.SubjectID, binding.SessionID, engine.Batch{
		Snapshot: provider.Snapshot{
			Lifecycle:              "RUN_LIFECYCLE_WAITING_FOR_APPROVAL",
			Revision:               7,
			Pending:                3,
			Active:                 true,
			Attention:              true,
			Closing:                true,
			CloseProgressSignature: "closing-sig-live",
			RequestedAccess:        "can_edit",
			EffectiveAccess:        "can_edit",
			At:                     now,
		},
		Health:         "READY",
		TimelineCursor: "0",
		EventCursor:    "1",
		HistoryStatus:  "ready",
		TimelineHead:   "1",
		Items:          []provider.Item{{Cursor: "1", TurnID: "seed", Kind: "assistant", Text: strings.Repeat("한🦊", 10000), At: now}},
	}); err != nil {
		t.Fatal(err)
	}

	tx, err := store.writer.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE primary_session_bindings SET configuration_json='{"purpose_label":"LiveTemplate","model_id":"gpt-5.6-luna"}', observed_at=? WHERE subject_id=? AND session_id=?`, now.Format(time.RFC3339Nano), binding.SubjectID, binding.SessionID); err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	activeIDs := []string{binding.SessionID}
	for i := 1; i < 10; i++ {
		id := fmt.Sprintf("native-active-run-%02d", i)
		runID := fmt.Sprintf("provider-active-run-%02d", i)
		ctrlID := fmt.Sprintf("controller-active-%02d", i)
		provSessID := fmt.Sprintf("provider-session-active-%02d", i)
		activeIDs = append(activeIDs, id)
		if _, err := tx.ExecContext(ctx, `INSERT INTO direct_session_presentations (subject_id,session_id,workspace_id,display_name,hidden) VALUES (?,?,?,?,0)`, binding.SubjectID, id, "ws", id); err != nil {
			_ = tx.Rollback()
			t.Fatal(err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO primary_session_bindings (subject_id,session_id,workspace_id,run_id,controller_binding_id,provider_session_id,configuration_json,observed_at) VALUES (?,?,?,?,?,?,'{"purpose_label":"ActivePool"}',?)`, binding.SubjectID, id, "ws", runID, ctrlID, provSessID, now.Format(time.RFC3339Nano)); err != nil {
			_ = tx.Rollback()
			t.Fatal(err)
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO engine_snapshots SELECT subject_id,?,lifecycle,health,revision,timeline_cursor,event_cursor,pending_approvals,1,'',observed_at FROM engine_snapshots WHERE session_id=?", id, binding.SessionID); err != nil {
			_ = tx.Rollback()
			t.Fatal(err)
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO conversation_items SELECT subject_id,?,cursor,turn_id,kind,content,artifact_json,occurred_at FROM conversation_items WHERE session_id=?", id, binding.SessionID); err != nil {
			_ = tx.Rollback()
			t.Fatal(err)
		}
	}

	// Populate live pending/freshness/refresh rows that storage.Open would clobber if called.
	sha := strings.Repeat("a", 64)
	ts := now.Format(time.RFC3339Nano)
	for _, stmt := range []string{
		fmt.Sprintf(`INSERT INTO provider_operation_attempts (operation_id,subject_id,operation_kind,request_sha256,replay_key,replay_available,controller_references,state,created_at) VALUES ('op-close-1',%q,'CloseRun',%q,NULL,0,'[]','pending',%q)`, binding.SubjectID, sha, ts),
		fmt.Sprintf(`INSERT INTO provider_operation_attempts (operation_id,subject_id,operation_kind,request_sha256,replay_key,replay_available,controller_references,state,created_at) VALUES ('op-writer-1',%q,'AcquireWriter',%q,NULL,0,'[]','pending',%q)`, binding.SubjectID, sha, ts),
		fmt.Sprintf(`INSERT INTO provider_operation_attempts (operation_id,subject_id,operation_kind,request_sha256,replay_key,replay_available,controller_references,state,created_at) VALUES ('op-int-1',%q,'InterruptTurn',%q,NULL,0,'[]','pending',%q)`, binding.SubjectID, sha, ts),
		fmt.Sprintf(`INSERT INTO session_close_attempts (attempt_id,subject_id,session_id,request_id,request_sha256,operation_kind,interrupt,created_at,dispatch_finished,outcome_status,operation_ref,code,next_action) VALUES ('op-close-1',%q,%q,'req-close-1',%q,'CloseRun',1,%q,0,'in_progress','op-ref-1','IN_PROGRESS','WAIT')`, binding.SubjectID, binding.SessionID, sha, ts),
		`INSERT INTO writer_attempt_details (operation_id,writer_revision_before,writer_generation_before,dispatch_finished) VALUES ('op-writer-1','1','1',0)`,
		`INSERT INTO interrupt_attempt_details (operation_id,turn_id,run_revision_before,head_before,dispatch_finished) VALUES ('op-int-1','turn-1','1','1',0)`,
		fmt.Sprintf(`INSERT INTO creation_attempts (subject_id,client_attempt_id,attempt_id,state,created_at) VALUES (%q,'ca-client-1','ca-attempt-1','pending',%q)`, binding.SubjectID, ts),
		fmt.Sprintf(`INSERT INTO creation_attempt_details (subject_id,client_attempt_id,workspace_id,provider_workspace_id,session_id,session_name,requested_mode,idempotency_key,credential_id,controller_id,controller_generation,principal_ref,replay_relpath,replay_sha256,had_unknown,substate,updated_at) VALUES (%q,'ca-client-1','ws','provider-workspace','creating-sess-1','Creating','can_edit','idem-create-1','cred-1','ctrl-1',1,'principal-1','replay/create-1',%q,0,'none',%q)`, binding.SubjectID, sha, ts),
		fmt.Sprintf(`INSERT INTO submit_attempts (attempt_id,subject_id,session_id,idempotency_key,request_digest,head_before,revision_before,state,created_at) VALUES ('sub-attempt-1',%q,%q,'idem-sub-1',%q,'1','7','pending',%q)`, binding.SubjectID, binding.SessionID, sha, ts),
		fmt.Sprintf(`INSERT INTO submit_attempt_details (subject_id,session_id,attempt_id,client_attempt_id,consumed_draft_revision,provider_workspace_id,run_id,had_unknown,substate,write_intent,expected_state_revision,head_before,idempotency_key,credential_id,controller_id,controller_generation,principal_ref,replay_relpath,replay_sha256,updated_at) VALUES (%q,%q,'sub-attempt-1','sub-client-1',1,'provider-workspace',%q,0,'none','write',7,'1','idem-sub-1','cred-1','ctrl-1',1,'principal-1','replay/sub-1',%q,%q)`, binding.SubjectID, binding.SessionID, binding.RunID, sha, ts),
		fmt.Sprintf(`INSERT INTO runtime_projection_cache (subject_id,session_id,aggregate_kind,projection_stamp,freshness,invalidation_floor) VALUES (%q,%q,'run','{"head":"1"}','fresh','{"head":"0"}')`, binding.SubjectID, binding.SessionID),
		fmt.Sprintf(`DELETE FROM observation_refreshes WHERE subject_id=%q`, binding.SubjectID),
		fmt.Sprintf(`INSERT INTO observation_refreshes (subject_id,session_id,refresh_mask) VALUES (%q,%q,1)`, binding.SubjectID, binding.SessionID),
	} {
		if _, err := tx.ExecContext(ctx, stmt); err != nil {
			_ = tx.Rollback()
			t.Fatalf("seed live state (%s): %v", stmt, err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	baselineState := snapshotNonSyntheticDatabaseState(t, ctx, store.reader)

	// 1. Resolve persisted provider RunID while owning Store is still open.
	resolvedRunID, err := ResolveNativeM2PersistedProviderRunID(ctx, dbPath, binding.SessionID)
	if err != nil || resolvedRunID != binding.RunID {
		t.Fatalf("ResolveNativeM2PersistedProviderRunID = %q, %v (want %q)", resolvedRunID, err, binding.RunID)
	}
	if afterResolve := snapshotNonSyntheticDatabaseState(t, ctx, store.reader); afterResolve != baselineState {
		t.Fatalf("ResolveNativeM2PersistedProviderRunID mutated live database state:\ngot:  %s\nwant: %s", afterResolve, baselineState)
	}

	// 2. Seed 500 synthetic CLOSED rows while owning Store is still open.
	seedReceiptPath := filepath.Join(root, "m2-closed-seed-receipt.json")
	seedReceipt, err := SeedNativeM2ClosedBenchmarkRows(ctx, dbPath, 500, root, seedReceiptPath)
	if err != nil {
		t.Fatal(err)
	}
	if seedReceipt.SeededCount != 500 || seedReceipt.ProviderRunsFabricated {
		t.Fatalf("unexpected seed receipt: %+v", seedReceipt)
	}
	if afterSeed := snapshotNonSyntheticDatabaseState(t, ctx, store.reader); afterSeed != baselineState {
		t.Fatalf("SeedNativeM2ClosedBenchmarkRows mutated non-synthetic live database state:\ngot:  %s\nwant: %s", afterSeed, baselineState)
	}

	// Verify B-F2: synthetic closed rows must have Pending==0, Active==false, Attention==false, Closing==false,
	// and distinct synthetic controller/provider-session/run identities rather than cloning active template authority.
	if _, err := ResolveNativeM2PersistedProviderRunID(ctx, dbPath, "m2-synthetic-closed-000"); err == nil {
		t.Fatal("expected ResolveNativeM2PersistedProviderRunID to reject synthetic closed cache row")
	}
	allSummaries, err := store.Engine().List(ctx, binding.SubjectID)
	if err != nil {
		t.Fatal(err)
	}
	syntheticSummaries := 0
	for _, s := range allSummaries {
		if strings.HasPrefix(s.ID, "m2-synthetic-closed-") {
			syntheticSummaries++
			if !s.Snapshot.Closed || s.Snapshot.Active || s.Snapshot.Pending != 0 || s.Snapshot.Attention || s.Snapshot.Closing || s.Snapshot.Lifecycle != "RUN_LIFECYCLE_CLOSED" {
				t.Fatalf("synthetic closed summary %s cloned active/pending/attention state: %+v", s.ID, s.Snapshot)
			}
		}
	}
	if syntheticSummaries != 500 {
		t.Fatalf("expected 500 synthetic closed summaries, got %d", syntheticSummaries)
	}
	allBindings, err := store.Engine().Bindings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range allBindings {
		if strings.HasPrefix(b.ID, "m2-synthetic-closed-") {
			if b.ControllerBindingID == "controller" || !strings.HasPrefix(b.ControllerBindingID, "m2-synthetic-closed-controller-") {
				t.Fatalf("synthetic binding %s cloned real controller_binding_id: %+v", b.ID, b)
			}
			if b.ProviderSessionID == "provider-session" || !strings.HasPrefix(b.ProviderSessionID, "m2-synthetic-closed-provider-session-") {
				t.Fatalf("synthetic binding %s cloned real provider_session_id: %+v", b.ID, b)
			}
			if b.RunID != b.ID || !reflect.DeepEqual(b.Configuration, session.Configuration{}) {
				t.Fatalf("synthetic binding %s unexpected RunID or non-empty Configuration: %+v", b.ID, b)
			}
		}
	}

	// 3. Measure local actor reads while owning Store is still open.
	measureReceiptPath := filepath.Join(root, "m2-actor-read-measurement.json")
	measurement, err := MeasureNativeM2LocalActorReads(ctx, dbPath, activeIDs, 500, measureReceiptPath)
	if err != nil {
		t.Fatal(err)
	}
	if afterMeasure := snapshotNonSyntheticDatabaseState(t, ctx, store.reader); afterMeasure != baselineState {
		t.Fatalf("MeasureNativeM2LocalActorReads mutated live database state:\ngot:  %s\nwant: %s", afterMeasure, baselineState)
	}
	if measurement.TotalRowsInDB != 510 || measurement.CoexistingSyntheticClosedRows != 500 || measurement.ActiveNativeSessionCount != 10 {
		t.Fatalf("expected 510 total rows (10 active + 500 synthetic closed), got %+v", measurement)
	}
	if measurement.OperationsMeasured != 200 || measurement.SQLQueries != 200 || measurement.ReturnedRows != 200 || !measurement.AllQueriesScopedBySessionID || measurement.UnscopedHistoryScans != 0 {
		t.Fatalf("expected 200 scoped single-row queries across 20 repeats of 10 active sessions, got %+v", measurement)
	}
	if measurement.PhysicalDiskIO != "not measured" || measurement.ReturnedValueBytes == 0 || measurement.ReturnedValueBytes > 400000 {
		t.Fatalf("unexpected byte or disk IO reporting: %+v", measurement)
	}
	for _, p := range []string{seedReceiptPath, measureReceiptPath} {
		if err := validateOwnerOnlyComponent(p, false); err != nil {
			t.Fatalf("receipt %s failed owner-only 0600 validation: %v", p, err)
		}
	}
	if leftover, _ := filepath.Glob(filepath.Join(root, ".gul-native-m2-*")); len(leftover) != 0 {
		t.Fatalf("unexpected temporary receipt files left behind: %v", leftover)
	}
}
