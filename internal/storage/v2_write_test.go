package storage

import (
	"database/sql"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	bindingmodel "github.com/rootkernel/gul/internal/controller/model"
	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/provider"
	"github.com/rootkernel/gul/internal/workspace"
)

func TestLastUsedWorkspaceUsesAcceptedCreationAndUserActivity(t *testing.T) {
	store, filename := openTestStore(t)
	observationBinding(t, store)
	ctx := t.Context()
	attached := workspace.Attachment{SubjectID: "owner", ID: "other", CanonicalRoot: "/other", ProviderID: "other-provider", FileDevice: "1", FileInode: "3", DisplayName: "Other"}
	if err := store.Presentation().CreateAttachment(ctx, attached); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Presentation().InsertBinding(ctx, bindingmodel.Binding{SubjectID: "owner", ID: "other-session", WorkspaceID: "other", RunID: "other-run", ControllerBindingID: "other-controller", ProviderSessionID: "other-provider-session"}); err != nil {
		t.Fatal(err)
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := store.writer.ExecContext(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	wantWorkspace := func(subject, want string) {
		t.Helper()
		if got, err := store.Engine().LastUsedWorkspace(ctx, subject); err != nil || got != want {
			t.Fatalf("last Workspace for %q = %q, %v; want %q", subject, got, err, want)
		}
	}
	now := time.Now().UTC()
	wantWorkspace("owner", "")
	exec(`INSERT INTO creation_attempts VALUES('owner','create-client','create-attempt','accepted',?)`, timestamp(now))
	exec(`INSERT INTO creation_attempt_details
(subject_id,client_attempt_id,workspace_id,provider_workspace_id,session_id,session_name,requested_mode,idempotency_key,credential_id,controller_id,controller_generation,principal_ref,replay_relpath,replay_sha256,updated_at)
VALUES('owner','create-client','other','other-provider','other-session','Other','read_only','create-key','other-controller','other-controller',1,'principal','replay/create',?,?)`, strings.Repeat("a", 64), timestamp(now))
	wantWorkspace("owner", "other")
	exec(`INSERT INTO conversation_items VALUES('owner','session','1','turn','assistant','reply',NULL,?)`, timestamp(now.Add(time.Minute)))
	wantWorkspace("owner", "other")
	exec(`INSERT INTO conversation_items VALUES('owner','session','2','turn','user','prompt',NULL,?)`, timestamp(now.Add(time.Second)))
	wantWorkspace("owner", "ws")
	wantWorkspace("another-subject", "")
	exec(`INSERT INTO engine_snapshots
		(subject_id, session_id, lifecycle, health, revision, timeline_cursor, event_cursor, pending_approvals, active, closed_at, observed_at)
		VALUES('owner','session','closed','ready','1','2','2',0,0,?,?)
		ON CONFLICT(subject_id,session_id) DO UPDATE SET closed_at=excluded.closed_at`, timestamp(now), timestamp(now))
	if err := store.Engine().Prune(ctx, now.Add(time.Hour), time.Minute); err != nil {
		t.Fatal(err)
	}
	var retained int
	if err := store.reader.QueryRowContext(ctx, "SELECT count(*) FROM conversation_items WHERE subject_id='owner' AND session_id='session'").Scan(&retained); err != nil || retained != 0 {
		t.Fatalf("pruning retained conversation content: %d, %v", retained, err)
	}
	wantWorkspace("owner", "ws")
	if err := store.Presentation().SetWorkspaceHidden(ctx, "owner", "ws", true); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	var err error
	store, err = Open(ctx, filename)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	wantWorkspace("owner", "other")
}

func seedV2Submit(t *testing.T, s *Store) {
	t.Helper()
	for _, q := range []string{
		`INSERT INTO submit_attempts VALUES('modern','owner','session','original-key','local-hash','head','7','pending','now')`,
		`INSERT INTO submit_attempt_details
(subject_id,session_id,attempt_id,client_attempt_id,consumed_draft_revision,provider_workspace_id,run_id,write_intent,expected_state_revision,head_before,idempotency_key,credential_id,controller_id,controller_generation,principal_ref,replay_relpath,replay_sha256,updated_at)
VALUES('owner','session','modern','client',1,'provider-workspace','run','write',7,'head','original-key','controller','controller',1,'principal','replay/modern','` + strings.Repeat("a", 64) + `','now')`,
		`INSERT INTO session_submit_locks VALUES('owner','session','modern')`,
	} {
		if _, err := s.writer.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
}

func TestV2InterruptedSubmitKeepsIdentityAndExcludesLegacyMutation(t *testing.T) {
	s, filename := openTestStore(t)
	observationBinding(t, s)
	seedV2Submit(t, s)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err := Open(t.Context(), filename)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var state, key, digest, run string
	var priorUnknown, locks int
	if err := s.reader.QueryRow(`SELECT a.state,a.idempotency_key,a.request_digest,d.run_id,d.had_unknown
FROM submit_attempts a JOIN submit_attempt_details d USING(attempt_id) WHERE a.attempt_id='modern'`).Scan(&state, &key, &digest, &run, &priorUnknown); err != nil {
		t.Fatal(err)
	}
	if state != "unknown" || key != "original-key" || digest != "local-hash" || run != "run" || priorUnknown != 1 {
		t.Fatal("recovery changed frozen identity", state, key, digest, run, priorUnknown)
	}
	if err := s.reader.QueryRow("SELECT COUNT(*) FROM session_submit_locks").Scan(&locks); err != nil || locks != 1 {
		t.Fatal("recovery lost open-submit lock", locks, err)
	}
	now := time.Now().UTC()
	candidate := MutationAttempt{OperationAttempt: OperationAttempt{
		OperationID: "legacy", SubjectID: "owner", Kind: "SubmitTurn",
		RequestSHA256: strings.Repeat("b", 64), State: "pending", CreatedAt: now,
		ControllerReferences: []ControllerReference{{Role: "source", BindingID: "controller", ExpectedControllerID: "controller"}},
	}, TargetRef: "run", DeadlineAt: now.Add(time.Minute), ReconciliationRoute: "run_timeline"}
	if _, _, err := s.Attempts().BeginMutation(t.Context(), candidate); !errors.Is(err, ErrMutationConflict) {
		t.Fatal("legacy mutation bypassed modern lock", err)
	}
	rows, err := s.reader.Query("PRAGMA foreign_key_check")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	if rows.Next() || rows.Err() != nil {
		t.Fatal("foreign key violation", rows.Err())
	}
}

func TestV2RecoveryRollsBackPartialUnknownTransition(t *testing.T) {
	s, _ := openTestStore(t)
	observationBinding(t, s)
	seedV2Submit(t, s)
	if _, err := s.writer.Exec(`CREATE TRIGGER reject_unknown BEFORE UPDATE OF state ON submit_attempts
WHEN NEW.state='unknown' BEGIN SELECT RAISE(ABORT,'injected'); END`); err != nil {
		t.Fatal(err)
	}
	if err := recoverInterruptedV2Writes(t.Context(), s.writer); err == nil {
		t.Fatal("missing injected failure")
	}
	var state string
	var priorUnknown int
	if err := s.reader.QueryRow(`SELECT a.state,d.had_unknown FROM submit_attempts a JOIN submit_attempt_details d USING(attempt_id)`).Scan(&state, &priorUnknown); err != nil || state != "pending" || priorUnknown != 0 {
		t.Fatal("partial recovery committed", state, priorUnknown, err)
	}
}

func TestV2AttachmentLimits(t *testing.T) {
	s, _ := openTestStore(t)
	observationBinding(t, s)
	for _, tc := range []struct {
		name, media, detail string
		size                int
		valid               bool
	}{
		{"limit", "image/png", "auto", 4194304, true},
		{"too-large", "image/png", "auto", 4194305, false},
		{"empty", "image/png", "auto", 0, false},
		{"original", "image/png", "original", 1, false},
		{"svg", "image/svg+xml", "auto", 1, false},
		{"jpeg", "image/jpeg", "high", 1, true},
		{"gif", "image/gif", "low", 1, true},
		{"webp", "image/webp", "auto", 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := s.writer.Exec(`INSERT INTO session_attachments
(subject_id,session_id,attachment_id,media_type,byte_length,sha256,detail,relative_name,created_at)
VALUES('owner','session',?,?,?,?,?,'image','now')`, tc.name, tc.media, tc.size, strings.Repeat("a", 64), tc.detail)
			if (err == nil) != tc.valid {
				t.Fatal("attachment admission", err)
			}
		})
	}
}

func TestV2CreationRetainsUnallocatedCredentialAcrossRestart(t *testing.T) {
	s, filename := openTestStore(t)
	observationBinding(t, s)
	for _, q := range []string{
		`INSERT INTO controller_binding_references VALUES('new-carrier','owner','controllers/new','new-controller','healthy')`,
		`INSERT INTO controller_credential_metadata(binding_id,generation,instance_id,file_identity) VALUES('new-carrier','1','instance','{}')`,
		`INSERT INTO creation_attempts VALUES('owner','create-client','create-attempt','pending','now')`,
		`INSERT INTO creation_attempt_details
(subject_id,client_attempt_id,workspace_id,provider_workspace_id,session_id,session_name,requested_mode,idempotency_key,credential_id,controller_id,controller_generation,principal_ref,replay_relpath,replay_sha256,updated_at)
VALUES('owner','create-client','ws','provider-workspace','new-session','New','read_only','create-key','new-carrier','new-controller',1,'principal','replay/create','` + strings.Repeat("c", 64) + `','now')`,
	} {
		if _, err := s.writer.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Presentation().ReserveCredentialRemoval(t.Context(), "owner", "new-carrier"); err == nil {
		t.Fatal("pending creation lost carrier before allocation")
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err := Open(t.Context(), filename)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var state, key string
	var priorUnknown int
	if err := s.reader.QueryRow(`SELECT a.state,d.idempotency_key,d.had_unknown FROM creation_attempts a JOIN creation_attempt_details d USING(subject_id,client_attempt_id)`).Scan(&state, &key, &priorUnknown); err != nil || state != "unknown" || key != "create-key" || priorUnknown != 1 {
		t.Fatal("creation recovery", state, key, priorUnknown, err)
	}
	if err := s.Presentation().ReserveCredentialRemoval(t.Context(), "owner", "new-carrier"); err == nil {
		t.Fatal("unknown creation lost carrier")
	}
	if _, err := s.writer.Exec("UPDATE creation_attempts SET state='rejected'"); err != nil {
		t.Fatal(err)
	}
	if err := s.Presentation().ReserveCredentialRemoval(t.Context(), "owner", "new-carrier"); err != nil {
		t.Fatal("terminal unallocated creation retained removal lock", err)
	}
}

func TestV14UpgradeRetainsLegacySubmitIdentity(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	filename := filepath.Join(dir, "gul.sqlite")
	data, err := os.ReadFile("testdata/v12.golden.sqlite")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filename, data, 0600); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", databaseURL(filename, false))
	if err != nil {
		t.Fatal(err)
	}
	for _, version := range []int{13, 14} {
		if err := applyMigration(t.Context(), db, version); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`INSERT INTO submit_attempts VALUES('legacy-v14','golden-subject','golden-session','retain-key','retain-hash','head','3','unknown','now')`); err != nil {
		t.Fatal(err)
	}
	var before string
	if err := db.QueryRow("SELECT digest FROM schema_migrations WHERE version=14").Scan(&before); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	s, err := Open(t.Context(), filename)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var state, key, digest, after string
	if err := s.reader.QueryRow("SELECT state,idempotency_key,request_digest FROM submit_attempts WHERE attempt_id='legacy-v14'").Scan(&state, &key, &digest); err != nil || state != "manual" || key != "retain-key" || digest != "retain-hash" {
		t.Fatal("legacy identity lost or made replayable", state, key, digest, err)
	}
	if err := s.reader.QueryRow("SELECT digest FROM schema_migrations WHERE version=14").Scan(&after); err != nil || after != before {
		t.Fatal("historical migration changed", before, after, err)
	}
}

func TestV2WriteRepositoryCreateSubmitAndRegressionsR1ToR5(t *testing.T) {
	s, filename := openTestStore(t)
	observationBinding(t, s)
	repo := s.Engine()
	ctx := t.Context()

	// Seed a new unallocated credential for creation test
	for _, q := range []string{
		`INSERT INTO controller_binding_references VALUES('cred-create','owner','controllers/create','ctrl-create','healthy')`,
		`INSERT INTO controller_credential_metadata(binding_id,generation,instance_id,file_identity) VALUES('cred-create','1','instance','{}')`,
	} {
		if _, err := s.writer.Exec(q); err != nil {
			t.Fatal(err)
		}
	}

	// 1. Creation attempt lifecycle + AcceptCreationAttempt with initial draft
	ca, created, err := repo.BeginCreationAttempt(ctx, engine.CreationAttempt{
		SubjectID:           "owner",
		ClientAttemptID:     "c-attempt-1",
		AttemptID:           "op-create-1",
		WorkspaceID:         "ws",
		ProviderWorkspaceID: "provider-workspace",
		SessionID:           "sess-created",
		SessionName:         "Created Session",
		RequestedMode:       "can_edit",
		ModelID:             "gpt-5",
		Effort:              "high",
		IdempotencyKey:      "idem-create-1",
		CredentialID:        "cred-create",
		ControllerID:        "ctrl-create",
		ControllerGen:       1,
		PrincipalRef:        "sha256:" + strings.Repeat("1", 64),
		ReplayRelpath:       "replay/op-create-1.pb",
		ReplaySHA256:        strings.Repeat("2", 64),
		HasInitialDraft:     true,
		InitialDraftRelpath: "initial-drafts/c-attempt-1.txt",
		InitialDraftSHA256:  strings.Repeat("3", 64),
	})
	if err != nil || !created || ca.State != "pending" {
		t.Fatalf("BeginCreationAttempt: created=%v state=%s err=%v", created, ca.State, err)
	}
	// Deduplication with same client_attempt_id returns existing attempt
	caDup, createdDup, err := repo.BeginCreationAttempt(ctx, ca)
	if err != nil || createdDup || caDup.AttemptID != ca.AttemptID {
		t.Fatalf("BeginCreationAttempt dedup: created=%v err=%v", createdDup, err)
	}
	// AcceptCreationAttempt binds primary_session_bindings, session_foundation, engine_snapshots, and initial draft rev 1
	acceptedCA, initDraft, err := repo.AcceptCreationAttempt(ctx, "owner", "c-attempt-1", "run-created", "psess-created", `{"ControlMode":"can_edit"}`, "rcpt-create-1", "sha256:"+strings.Repeat("4", 64), provider.Snapshot{
		Lifecycle:       "RUN_LIFECYCLE_IDLE",
		Head:            "0",
		RequestedAccess: "WRITABLE",
		EffectiveAccess: "WRITABLE",
		Revision:        1,
		At:              time.Now().UTC(),
	}, "initial prompt A", false)
	if err != nil || acceptedCA.State != "accepted" || initDraft.Revision != 1 || initDraft.Content != "initial prompt A" {
		t.Fatalf("AcceptCreationAttempt: state=%s draft=%+v err=%v", acceptedCA.State, initDraft, err)
	}

	// Verify session summary and foundation creation_mode
	summary, err := repo.Get(ctx, "owner", "sess-created")
	if err != nil || summary.Mode != "can_edit" || summary.Snapshot.Revision != 1 {
		t.Fatalf("Get created session: summary=%+v err=%v", summary, err)
	}

	// R3: Two clients save from same base revision (1); first succeeds (rev 2), second gets Conflict=true with zero writes
	dA, err := repo.SaveDraft(ctx, "owner", "sess-created", 1, "Prompt A")
	if err != nil || dA.Conflict || dA.Revision != 2 || dA.Content != "Prompt A" {
		t.Fatalf("SaveDraft first client: %+v err=%v", dA, err)
	}
	dConflict, err := repo.SaveDraft(ctx, "owner", "sess-created", 1, "Stale overwrite")
	if err != nil || !dConflict.Conflict || dConflict.Revision != 2 || dConflict.Content != "Prompt A" {
		t.Fatalf("R3 conflict expected: %+v err=%v", dConflict, err)
	}

	// Stage two attachments (att-shared and att-only-a) for R5
	if err := repo.StageAttachment(ctx, "owner", "sess-created", engine.Attachment{
		ID: "att-shared", MediaType: "image/png", ByteLength: 128, SHA256: strings.Repeat("a", 64), Detail: "auto", RelativeName: "att-shared.png",
	}); err != nil {
		t.Fatal(err)
	}
	if err := repo.StageAttachment(ctx, "owner", "sess-created", engine.Attachment{
		ID: "att-only-a", MediaType: "image/jpeg", ByteLength: 256, SHA256: strings.Repeat("b", 64), Detail: "high", RelativeName: "att-only-a.jpg",
	}); err != nil {
		t.Fatal(err)
	}
	dWithAtts, tomb, err := repo.SaveDraftWithAttachments(ctx, "owner", "sess-created", 2, "Prompt A with images", []string{"att-shared", "att-only-a"}, true)
	if err != nil || dWithAtts.Conflict || dWithAtts.Revision != 3 || len(tomb) != 0 || len(dWithAtts.Attachments) != 2 {
		t.Fatalf("SaveDraftWithAttachments: %+v tomb=%v err=%v", dWithAtts, tomb, err)
	}

	// Reject attachment-only submit when draft text is empty
	if _, _, err := repo.BeginSubmitAttempt(ctx, engine.SubmitAttempt{
		SubjectID: "owner", SessionID: "sess-created", AttemptID: "sub-invalid", ClientAttemptID: "csub-invalid",
		ConsumedDraftRevision: 3, ProviderWorkspaceID: "provider-workspace", RunID: "run-created",
		WriteIntent: "read", ExpectedStateRevision: 1, HeadBefore: "0", IdempotencyKey: "idem-bad",
		CredentialID: "cred-create", ControllerID: "ctrl-create", ControllerGen: 1,
		PrincipalRef: "sha256:" + strings.Repeat("1", 64), ReplayRelpath: "replay/bad.pb", ReplaySHA256: strings.Repeat("9", 64),
	}, "Prompt A with images", []string{"att-shared", "att-only-a"}); !errors.Is(err, engine.ErrInvalid) {
		t.Fatalf("expected mode-mismatch write_intent rejection, got %v", err)
	}

	// R1 & R2 & R5: BeginSubmitAttempt for A (rev 3), then user edits and saves B (rev 4, keeping only att-shared) while A is pending/unknown
	subA, subCreated, err := repo.BeginSubmitAttempt(ctx, engine.SubmitAttempt{
		SubjectID:             "owner",
		SessionID:             "sess-created",
		AttemptID:             "sub-a",
		ClientAttemptID:       "csub-a",
		ConsumedDraftRevision: 3,
		ProviderWorkspaceID:   "provider-workspace",
		RunID:                 "run-created",
		WriteIntent:           "write",
		Effort:                "high",
		ExpectedStateRevision: 1,
		HeadBefore:            "0",
		IdempotencyKey:        "idem-sub-a",
		CredentialID:          "cred-create",
		ControllerID:          "ctrl-create",
		ControllerGen:         1,
		PrincipalRef:          "sha256:" + strings.Repeat("1", 64),
		ReplayRelpath:         "replay/sub-a.pb",
		ReplaySHA256:          strings.Repeat("5", 64),
	}, "Prompt A with images", []string{"att-shared", "att-only-a"})
	if err != nil || !subCreated || !subA.Locked || len(subA.Attachments) != 2 {
		t.Fatalf("BeginSubmitAttempt A: %+v created=%v err=%v", subA, subCreated, err)
	}

	// Save B while A is pending: removes att-only-a from draft B, keeps att-shared.
	// Because A still references att-only-a, att-only-a MUST NOT be tombstoned yet (R5)!
	dB, tombOnSaveB, err := repo.SaveDraftWithAttachments(ctx, "owner", "sess-created", 3, "Draft B", []string{"att-shared"}, true)
	if err != nil || dB.Conflict || dB.Revision != 4 || len(tombOnSaveB) != 0 {
		t.Fatalf("SaveDraft B while A pending: dB=%+v tomb=%v err=%v", dB, tombOnSaveB, err)
	}

	// Simulate Gul restart (R2): close and reopen store; A transitions pending -> unknown, B stays rev 4
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(ctx, filename)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	repo = s.Engine()

	afterRestartA, err := repo.GetSubmitAttempt(ctx, "owner", "sess-created", "sub-a")
	if err != nil || afterRestartA.State != "unknown" || !afterRestartA.HadUnknown || !afterRestartA.Locked {
		t.Fatalf("R2 after restart A: %+v err=%v", afterRestartA, err)
	}

	// Late/lookup acceptance of A (consumed rev 3) while current draft is B (rev 4):
	// B (rev 4) MUST remain intact, att-only-a is now tombstoned, and att-shared (still held by B) MUST NOT be tombstoned!
	accA, preservedB, tombAfterA, err := repo.AcceptSubmitAttempt(ctx, "owner", "sess-created", "sub-a", "turn-1", "rcpt-sub-a", "sha256:"+strings.Repeat("6", 64))
	if err != nil || accA.State != "accepted" || accA.Locked {
		t.Fatalf("AcceptSubmitAttempt A: %+v err=%v", accA, err)
	}
	if preservedB.Content != "Draft B" || preservedB.Revision != 4 || len(preservedB.Attachments) != 1 || preservedB.Attachments[0].ID != "att-shared" {
		t.Fatalf("R1/R2 failed to preserve Draft B: %+v", preservedB)
	}
	if len(tombAfterA) != 1 || tombAfterA[0] != "att-only-a.jpg" {
		t.Fatalf("R5 expected only att-only-a tombstoned after A accepted, got %v", tombAfterA)
	}

	// R4: Submit B (consumed rev 4) and accept while current revision is still 4:
	// clears draft content and attachments and advances to non-reused revision 5 (tombstoning att-shared)
	subB, subBCreated, err := repo.BeginSubmitAttempt(ctx, engine.SubmitAttempt{
		SubjectID:             "owner",
		SessionID:             "sess-created",
		AttemptID:             "sub-b",
		ClientAttemptID:       "csub-b",
		ConsumedDraftRevision: 4,
		ProviderWorkspaceID:   "provider-workspace",
		RunID:                 "run-created",
		WriteIntent:           "write",
		ExpectedStateRevision: 1,
		HeadBefore:            "0",
		IdempotencyKey:        "idem-sub-b",
		CredentialID:          "cred-create",
		ControllerID:          "ctrl-create",
		ControllerGen:         1,
		PrincipalRef:          "sha256:" + strings.Repeat("1", 64),
		ReplayRelpath:         "replay/sub-b.pb",
		ReplaySHA256:          strings.Repeat("7", 64),
	}, "Draft B", []string{"att-shared"})
	if err != nil || !subBCreated || !subB.Locked {
		t.Fatalf("BeginSubmitAttempt B: %+v err=%v", subB, err)
	}
	_, clearedDraft, tombAfterB, err := repo.AcceptSubmitAttempt(ctx, "owner", "sess-created", "sub-b", "turn-2", "rcpt-sub-b", "sha256:"+strings.Repeat("8", 64))
	if err != nil || clearedDraft.Content != "" || clearedDraft.Revision != 5 || len(clearedDraft.Attachments) != 0 {
		t.Fatalf("R4 expected cleared draft at rev 5, got %+v err=%v", clearedDraft, err)
	}
	if len(tombAfterB) != 1 || tombAfterB[0] != "att-shared.png" {
		t.Fatalf("R5 expected att-shared tombstoned after B accepted and cleared, got %v", tombAfterB)
	}

	// Signed64 high-water exhaustion check
	if _, err := s.writer.Exec(`UPDATE draft_revisions SET current_revision=?, high_water_revision=? WHERE subject_id='owner' AND session_id='sess-created'`, int64(math.MaxInt64), int64(math.MaxInt64)); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.SaveDraft(ctx, "owner", "sess-created", uint64(math.MaxInt64), "overflow"); !errors.Is(err, engine.ErrInvalid) {
		t.Fatalf("expected ErrInvalid on signed64 high-water exhaustion, got %v", err)
	}
}
