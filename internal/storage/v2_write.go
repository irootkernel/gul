package storage

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/provider"
	"github.com/rootkernel/gul/internal/workspace"
)

type rowQuerier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func readDraftStateTx(ctx context.Context, q rowQuerier, subject, sessionID string) (string, uint64, uint64, error) {
	var content, updatedAt string
	var currentRev uint64
	err := q.QueryRowContext(ctx, `SELECT content,updated_at FROM drafts WHERE subject_id=? AND session_id=?`, subject, sessionID).Scan(&content, &updatedAt)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", 0, 0, err
	}
	if err == nil {
		currentRev = parseDraftRevision(updatedAt)
	}
	var sidecarRev, highWater uint64
	errSidecar := q.QueryRowContext(ctx, `SELECT current_revision,high_water_revision FROM draft_revisions WHERE subject_id=? AND session_id=?`, subject, sessionID).Scan(&sidecarRev, &highWater)
	if errSidecar != nil && !errors.Is(errSidecar, sql.ErrNoRows) {
		return "", 0, 0, errSidecar
	}
	if errSidecar == nil {
		if sidecarRev > currentRev {
			currentRev = sidecarRev
		}
		if highWater < currentRev {
			highWater = currentRev
		}
	} else {
		highWater = currentRev
	}
	return content, currentRev, highWater, nil
}

func (r EngineRepository) readDraftAttachments(ctx context.Context, q rowQuerier, subject, sessionID string) ([]engine.Attachment, error) {
	return readDraftAttachmentsTx(ctx, q, subject, sessionID)
}

func readDraftAttachmentsTx(ctx context.Context, q rowQuerier, subject, sessionID string) ([]engine.Attachment, error) {
	rows, err := q.QueryContext(ctx, `SELECT a.attachment_id,a.media_type,a.byte_length,a.sha256,a.detail,a.relative_name
FROM draft_attachment_refs r
JOIN session_attachments a USING(subject_id,session_id,attachment_id)
WHERE r.subject_id=? AND r.session_id=? AND a.tombstoned=0
ORDER BY r.ordinal ASC`, subject, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []engine.Attachment
	for rows.Next() {
		var a engine.Attachment
		if err := rows.Scan(&a.ID, &a.MediaType, &a.ByteLength, &a.SHA256, &a.Detail, &a.RelativeName); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func replaceDraftAttachmentsTx(ctx context.Context, tx *sql.Conn, subject, sessionID string, attachmentIDs []string) error {
	if len(attachmentIDs) > 8 {
		return engine.ErrInvalid
	}
	seen := make(map[string]bool, len(attachmentIDs))
	for _, id := range attachmentIDs {
		if id == "" || seen[id] {
			return engine.ErrInvalid
		}
		seen[id] = true
		var count int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM session_attachments WHERE subject_id=? AND session_id=? AND attachment_id=? AND tombstoned=0`, subject, sessionID, id).Scan(&count); err != nil {
			return err
		}
		if count != 1 {
			return engine.ErrInvalid
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM draft_attachment_refs WHERE subject_id=? AND session_id=?`, subject, sessionID); err != nil {
		return err
	}
	for i, id := range attachmentIDs {
		if _, err := tx.ExecContext(ctx, `INSERT INTO draft_attachment_refs(subject_id,session_id,ordinal,attachment_id) VALUES(?,?,?,?)`, subject, sessionID, i, id); err != nil {
			return err
		}
	}
	return nil
}

func sweepUnreferencedAttachmentsTx(ctx context.Context, tx *sql.Conn, subject, sessionID string) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT attachment_id,relative_name FROM session_attachments
WHERE subject_id=? AND session_id=? AND tombstoned=0
  AND NOT EXISTS (
	SELECT 1 FROM draft_attachment_refs r
	WHERE r.subject_id=session_attachments.subject_id
	  AND r.session_id=session_attachments.session_id
	  AND r.attachment_id=session_attachments.attachment_id
  )
  AND NOT EXISTS (
	SELECT 1 FROM submit_attempt_attachments sa
	JOIN submit_attempt_details d USING(subject_id,session_id,attempt_id)
	JOIN submit_attempts a ON a.attempt_id=d.attempt_id
	WHERE sa.subject_id=session_attachments.subject_id
	  AND sa.session_id=session_attachments.session_id
	  AND sa.attachment_id=session_attachments.attachment_id
	  AND (
		EXISTS (SELECT 1 FROM session_submit_locks l WHERE l.subject_id=d.subject_id AND l.session_id=d.session_id AND l.attempt_id=d.attempt_id)
		OR a.state IN ('pending','unknown')
		OR d.substate IN ('retry_same_key','not_accepted_retryable','recovery_needed')
	  )
  )`, subject, sessionID)
	if err != nil {
		return nil, err
	}
	var ids, rels []string
	for rows.Next() {
		var id, rel string
		if err := rows.Scan(&id, &rel); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
		rels = append(rels, rel)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	for _, id := range ids {
		if _, err := tx.ExecContext(ctx, `UPDATE session_attachments SET tombstoned=1 WHERE subject_id=? AND session_id=? AND attachment_id=?`, subject, sessionID, id); err != nil {
			return nil, err
		}
	}
	return rels, nil
}

func validStagedAttachment(a engine.Attachment) bool {
	return a.ID != "" && len(a.ID) <= 256 && a.MediaType != "" && a.ByteLength > 0 && a.ByteLength <= 4194304 && len(a.SHA256) == 64 &&
		a.SHA256 == strings.ToLower(a.SHA256) && a.RelativeName != "" && !strings.ContainsAny(a.RelativeName, "/\\") && !strings.Contains(a.RelativeName, "..")
}

func insertAttachmentTx(ctx context.Context, tx *sql.Conn, subject, sessionID string, a engine.Attachment) error {
	if a.Detail == "" {
		a.Detail = "auto"
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO session_attachments(subject_id,session_id,attachment_id,media_type,byte_length,sha256,detail,relative_name,tombstoned,created_at) VALUES(?,?,?,?,?,?,?,?,0,?)`,
		subject, sessionID, a.ID, a.MediaType, a.ByteLength, a.SHA256, a.Detail, a.RelativeName, timestamp(time.Now().UTC()))
	if err != nil {
		return engine.ErrInvalid
	}
	return nil
}

func (r EngineRepository) StageAttachment(ctx context.Context, subject, sessionID string, a engine.Attachment) error {
	if !validStagedAttachment(a) {
		return engine.ErrInvalid
	}
	tx, err := r.store.writer.Conn(ctx)
	if err != nil {
		return err
	}
	defer tx.Close()
	if _, err = tx.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return err
	}
	defer tx.ExecContext(context.Background(), "ROLLBACK")
	var exists int
	if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM primary_session_bindings WHERE subject_id=? AND session_id=?`, subject, sessionID).Scan(&exists); err != nil {
		return err
	}
	if exists != 1 {
		return engine.ErrNotFound
	}
	if err = insertAttachmentTx(ctx, tx, subject, sessionID, a); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "COMMIT")
	return err
}

func (r EngineRepository) ListTombstonedAttachments(ctx context.Context) ([]string, error) {
	rows, err := r.store.reader.QueryContext(ctx, `SELECT relative_name FROM session_attachments WHERE tombstoned=1`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var rel string
		if err := rows.Scan(&rel); err != nil {
			return nil, err
		}
		out = append(out, rel)
	}
	return out, rows.Err()
}

func scanCreationAttempt(row interface{ Scan(...any) error }) (engine.CreationAttempt, error) {
	var c engine.CreationAttempt
	var hadUnknown, hasInitialDraft, retryUsed int
	var createdRaw, updatedRaw string
	err := row.Scan(
		&c.SubjectID, &c.ClientAttemptID, &c.AttemptID, &c.State, &createdRaw,
		&c.WorkspaceID, &c.ProviderWorkspaceID, &c.SessionID, &c.SessionName,
		&c.RequestedMode, &c.ModelID, &c.Effort, &c.IdempotencyKey,
		&c.CredentialID, &c.ControllerID, &c.ControllerGen, &c.PrincipalRef,
		&c.ReplayRelpath, &c.ReplaySHA256, &hadUnknown, &c.Substate,
		&hasInitialDraft, &c.InitialDraftRelpath, &c.InitialDraftSHA256,
		&retryUsed, &c.LookupProof, &c.RetainedFence, &c.ReceiptID,
		&c.AcceptedInputDigest, &c.AllocatedRunID, &c.RefusalCode, &c.RefusalAction,
		&updatedRaw, &c.InitialInputUnavailable, &c.HolderRunID, &c.HolderProfile,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return engine.CreationAttempt{}, engine.ErrNotFound
		}
		return engine.CreationAttempt{}, err
	}
	c.HadUnknown = hadUnknown != 0
	c.HasInitialDraft = hasInitialDraft != 0
	c.RetryUsed = retryUsed != 0
	c.CreatedAt, _ = time.Parse(time.RFC3339Nano, createdRaw)
	c.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updatedRaw)
	return c, nil
}

const selectCreationAttemptSQL = `SELECT
	a.subject_id,a.client_attempt_id,a.attempt_id,a.state,a.created_at,
	d.workspace_id,d.provider_workspace_id,d.session_id,d.session_name,
	d.requested_mode,d.model_id,d.effort,d.idempotency_key,
	d.credential_id,d.controller_id,d.controller_generation,d.principal_ref,
	d.replay_relpath,d.replay_sha256,d.had_unknown,d.substate,
	d.has_initial_draft,d.initial_draft_relpath,d.initial_draft_sha256,
	d.retry_used,d.lookup_proof,d.retained_fence,d.receipt_id,
	d.accepted_input_digest,d.allocated_run_id,d.refusal_code,d.refusal_action,
	d.updated_at,d.initial_input_unavailable,d.holder_run_id,d.holder_profile
FROM creation_attempts a
JOIN creation_attempt_details d USING(subject_id,client_attempt_id)`

func (r EngineRepository) GetCreationAttempt(ctx context.Context, subject, clientAttemptID string) (engine.CreationAttempt, error) {
	row := r.store.reader.QueryRowContext(ctx, selectCreationAttemptSQL+` WHERE a.subject_id=? AND a.client_attempt_id=?`, subject, clientAttemptID)
	return scanCreationAttempt(row)
}

func (r EngineRepository) ListOpenCreations(ctx context.Context, subject string) ([]engine.CreationAttempt, error) {
	rows, err := r.store.reader.QueryContext(ctx, selectCreationAttemptSQL+`
WHERE a.subject_id=? AND a.state IN ('pending','unknown','rejected')
ORDER BY a.created_at DESC, a.client_attempt_id ASC`, subject)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []engine.CreationAttempt
	for rows.Next() {
		c, err := scanCreationAttempt(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (r EngineRepository) BeginCreationAttempt(ctx context.Context, c engine.CreationAttempt) (engine.CreationAttempt, bool, error) {
	if c.SubjectID == "" || c.ClientAttemptID == "" || c.AttemptID == "" || c.WorkspaceID == "" || c.ProviderWorkspaceID == "" ||
		c.SessionID == "" || c.SessionName == "" || (c.RequestedMode != "can_edit" && c.RequestedMode != "read_only") ||
		c.IdempotencyKey == "" || c.CredentialID == "" || c.ControllerID == "" || c.ControllerGen == 0 ||
		c.PrincipalRef == "" || c.ReplayRelpath == "" || len(c.ReplaySHA256) != 64 {
		return engine.CreationAttempt{}, false, engine.ErrInvalid
	}
	tx, err := r.store.writer.Conn(ctx)
	if err != nil {
		return engine.CreationAttempt{}, false, err
	}
	defer tx.Close()
	if _, err = tx.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return engine.CreationAttempt{}, false, err
	}
	defer tx.ExecContext(context.Background(), "ROLLBACK")
	existing, err := scanCreationAttempt(tx.QueryRowContext(ctx, selectCreationAttemptSQL+` WHERE a.subject_id=? AND a.client_attempt_id=?`, c.SubjectID, c.ClientAttemptID))
	if err == nil {
		if existing.WorkspaceID != c.WorkspaceID || existing.RequestedMode != c.RequestedMode ||
			existing.SessionName != c.SessionName || existing.ModelID != c.ModelID ||
			existing.Effort != c.Effort || existing.HasInitialDraft != c.HasInitialDraft ||
			existing.InitialDraftSHA256 != c.InitialDraftSHA256 {
			return engine.CreationAttempt{}, false, engine.ErrConflict
		}
		return existing, false, nil
	}
	if !errors.Is(err, engine.ErrNotFound) {
		return engine.CreationAttempt{}, false, err
	}
	var wsProvider string
	if err = tx.QueryRowContext(ctx, `SELECT provider_workspace_id FROM workspace_attachments WHERE subject_id=? AND workspace_id=?`, c.SubjectID, c.WorkspaceID).Scan(&wsProvider); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return engine.CreationAttempt{}, false, engine.ErrNotFound
		}
		return engine.CreationAttempt{}, false, err
	}
	if wsProvider != c.ProviderWorkspaceID {
		return engine.CreationAttempt{}, false, engine.ErrConflict
	}
	var openCount int
	if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM creation_attempts a JOIN creation_attempt_details d USING(subject_id,client_attempt_id)
WHERE a.subject_id=? AND (a.state IN ('pending','unknown') OR d.substate IN ('retry_same_key','not_accepted_retryable','recovery_needed'))
  AND (d.controller_id=? OR d.credential_id=?)`,
		c.SubjectID, c.ControllerID, c.CredentialID).Scan(&openCount); err != nil {
		return engine.CreationAttempt{}, false, err
	}
	if openCount > 0 {
		return engine.CreationAttempt{}, false, engine.ErrAttemptLocked
	}
	var legacyOpen int
	if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM provider_operation_attempts a
WHERE a.subject_id=? AND a.state IN ('pending','outcome_unknown')
  AND (NOT json_valid(a.controller_references) OR EXISTS(
	SELECT 1 FROM json_each(CASE WHEN json_valid(a.controller_references) THEN a.controller_references ELSE '[]' END) j
	WHERE json_extract(j.value,'$.ExpectedControllerID')=? OR json_extract(j.value,'$.BindingID')=?
  ))`, c.SubjectID, c.ControllerID, c.CredentialID).Scan(&legacyOpen); err != nil {
		return engine.CreationAttempt{}, false, err
	}
	if legacyOpen > 0 {
		return engine.CreationAttempt{}, false, engine.ErrAttemptLocked
	}
	res, err := tx.ExecContext(ctx, `UPDATE controller_credential_metadata
SET allocation_started=1,allocation_key=?,allocation_workspace=?
WHERE binding_id=? AND removing=0 AND (allocation_started=0 OR (allocation_key=? AND allocation_workspace=?))
  AND EXISTS(SELECT 1 FROM controller_binding_references WHERE binding_id=? AND subject_id=? AND expected_controller_id=?)`,
		c.IdempotencyKey, c.ProviderWorkspaceID, c.CredentialID, c.IdempotencyKey, c.ProviderWorkspaceID, c.CredentialID, c.SubjectID, c.ControllerID)
	if err != nil {
		return engine.CreationAttempt{}, false, err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return engine.CreationAttempt{}, false, engine.ErrConflict
	}
	now := time.Now().UTC()
	nowRaw := timestamp(now)
	c.State = "pending"
	if c.Substate == "" {
		c.Substate = "none"
	}
	c.CreatedAt = now
	c.UpdatedAt = now
	hasDraft := 0
	if c.HasInitialDraft {
		hasDraft = 1
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO creation_attempts(subject_id,client_attempt_id,attempt_id,state,created_at) VALUES(?,?,?,?,?)`,
		c.SubjectID, c.ClientAttemptID, c.AttemptID, c.State, nowRaw); err != nil {
		return engine.CreationAttempt{}, false, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO creation_attempt_details(
subject_id,client_attempt_id,workspace_id,provider_workspace_id,session_id,session_name,
requested_mode,model_id,effort,idempotency_key,credential_id,controller_id,controller_generation,
principal_ref,replay_relpath,replay_sha256,had_unknown,substate,has_initial_draft,
initial_draft_relpath,initial_draft_sha256,retry_used,lookup_proof,retained_fence,
receipt_id,accepted_input_digest,allocated_run_id,refusal_code,refusal_action,updated_at
) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,0,?,?,?,?,0,'','','','','','','',?)`,
		c.SubjectID, c.ClientAttemptID, c.WorkspaceID, c.ProviderWorkspaceID, c.SessionID, c.SessionName,
		c.RequestedMode, c.ModelID, c.Effort, c.IdempotencyKey, c.CredentialID, c.ControllerID, c.ControllerGen,
		c.PrincipalRef, c.ReplayRelpath, c.ReplaySHA256, c.Substate, hasDraft,
		c.InitialDraftRelpath, c.InitialDraftSHA256, nowRaw); err != nil {
		return engine.CreationAttempt{}, false, err
	}
	if _, err = tx.ExecContext(ctx, "COMMIT"); err != nil {
		return engine.CreationAttempt{}, false, err
	}
	return c, true, nil
}

func (r EngineRepository) UpdateCreationAttemptOutcome(ctx context.Context, subject, clientAttemptID, state, substate string, hadUnknown, retryUsed bool, lookupProof, retainedFence, refusalCode, refusalAction string) (engine.CreationAttempt, error) {
	tx, err := r.store.writer.Conn(ctx)
	if err != nil {
		return engine.CreationAttempt{}, err
	}
	defer tx.Close()
	if _, err = tx.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return engine.CreationAttempt{}, err
	}
	defer tx.ExecContext(context.Background(), "ROLLBACK")
	current, err := scanCreationAttempt(tx.QueryRowContext(ctx, selectCreationAttemptSQL+` WHERE a.subject_id=? AND a.client_attempt_id=?`, subject, clientAttemptID))
	if err != nil {
		return engine.CreationAttempt{}, err
	}
	if current.State == "accepted" || current.State == "retired" || current.ClosedWithoutAcceptance() {
		return current, nil
	}
	hu := 0
	if current.HadUnknown || hadUnknown || state == "unknown" {
		hu = 1
	}
	ru := 0
	if current.RetryUsed || retryUsed {
		ru = 1
	}
	if substate == "" {
		substate = "none"
	}
	nowRaw := timestamp(time.Now().UTC())
	if _, err = tx.ExecContext(ctx, `UPDATE creation_attempts SET state=? WHERE subject_id=? AND client_attempt_id=?`, state, subject, clientAttemptID); err != nil {
		return engine.CreationAttempt{}, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE creation_attempt_details
SET had_unknown=?,substate=?,retry_used=?,lookup_proof=?,retained_fence=?,refusal_code=?,refusal_action=?,updated_at=?
WHERE subject_id=? AND client_attempt_id=?`,
		hu, substate, ru, lookupProof, retainedFence, refusalCode, refusalAction, nowRaw, subject, clientAttemptID); err != nil {
		return engine.CreationAttempt{}, err
	}
	if (state == "rejected" && substate == "none" && hu == 0) || state == "retired" {
		if _, err = tx.ExecContext(ctx, `UPDATE controller_credential_metadata
SET allocation_started=0,allocation_key='',allocation_workspace=''
WHERE binding_id=? AND NOT EXISTS(SELECT 1 FROM primary_session_bindings WHERE controller_binding_id=?)`,
			current.CredentialID, current.CredentialID); err != nil {
			return engine.CreationAttempt{}, err
		}
	}
	updated, err := scanCreationAttempt(tx.QueryRowContext(ctx, selectCreationAttemptSQL+` WHERE a.subject_id=? AND a.client_attempt_id=?`, subject, clientAttemptID))
	if err != nil {
		return engine.CreationAttempt{}, err
	}
	if _, err = tx.ExecContext(ctx, "COMMIT"); err != nil {
		return engine.CreationAttempt{}, err
	}
	return updated, nil
}

func (r EngineRepository) ClaimCreationRetry(ctx context.Context, subject, clientAttemptID string) (engine.CreationAttempt, error) {
	tx, err := r.store.writer.Conn(ctx)
	if err != nil {
		return engine.CreationAttempt{}, err
	}
	defer tx.Close()
	if _, err = tx.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return engine.CreationAttempt{}, err
	}
	defer tx.ExecContext(context.Background(), "ROLLBACK")
	current, err := scanCreationAttempt(tx.QueryRowContext(ctx, selectCreationAttemptSQL+` WHERE a.subject_id=? AND a.client_attempt_id=?`, subject, clientAttemptID))
	if err != nil {
		return engine.CreationAttempt{}, err
	}
	if current.State == "retired" || current.ClosedWithoutAcceptance() || current.RetryUsed ||
		(current.Substate != "retry_same_key" && current.LookupProof != "absent" && current.LookupProof != "not_accepted_retryable") {
		return engine.CreationAttempt{}, engine.ErrConflict
	}
	nowRaw := timestamp(time.Now().UTC())
	if _, err = tx.ExecContext(ctx, `UPDATE creation_attempts SET state='pending' WHERE subject_id=? AND client_attempt_id=?`, subject, clientAttemptID); err != nil {
		return engine.CreationAttempt{}, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE creation_attempt_details SET substate='none',retry_used=1,updated_at=? WHERE subject_id=? AND client_attempt_id=?`, nowRaw, subject, clientAttemptID); err != nil {
		return engine.CreationAttempt{}, err
	}
	updated, err := scanCreationAttempt(tx.QueryRowContext(ctx, selectCreationAttemptSQL+` WHERE a.subject_id=? AND a.client_attempt_id=?`, subject, clientAttemptID))
	if err != nil {
		return engine.CreationAttempt{}, err
	}
	if _, err = tx.ExecContext(ctx, "COMMIT"); err != nil {
		return engine.CreationAttempt{}, err
	}
	return updated, nil
}

func (r EngineRepository) AcceptCreationAttempt(ctx context.Context, subject, clientAttemptID, runID, providerSessionID, configJSON, receiptID, acceptedDigest string, snap provider.Snapshot, initialDraftText string, initialInputUnavailable bool) (engine.CreationAttempt, engine.Draft, error) {
	if runID == "" || configJSON == "" {
		return engine.CreationAttempt{}, engine.Draft{}, engine.ErrInvalid
	}
	if providerSessionID == "" {
		providerSessionID = runID
	}
	tx, err := r.store.writer.Conn(ctx)
	if err != nil {
		return engine.CreationAttempt{}, engine.Draft{}, err
	}
	defer tx.Close()
	if _, err = tx.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return engine.CreationAttempt{}, engine.Draft{}, err
	}
	defer tx.ExecContext(context.Background(), "ROLLBACK")
	current, err := scanCreationAttempt(tx.QueryRowContext(ctx, selectCreationAttemptSQL+` WHERE a.subject_id=? AND a.client_attempt_id=?`, subject, clientAttemptID))
	if err != nil {
		return engine.CreationAttempt{}, engine.Draft{}, err
	}
	if current.State == "retired" || current.ClosedWithoutAcceptance() {
		return engine.CreationAttempt{}, engine.Draft{}, engine.ErrConflict
	}
	now := time.Now().UTC()
	nowRaw := timestamp(now)
	if _, err = tx.ExecContext(ctx, `INSERT INTO direct_session_presentations(subject_id,session_id,workspace_id,display_name) VALUES(?,?,?,?) ON CONFLICT(subject_id,session_id) DO NOTHING`,
		subject, current.SessionID, current.WorkspaceID, current.SessionName); err != nil {
		return engine.CreationAttempt{}, engine.Draft{}, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO primary_session_bindings(subject_id,session_id,workspace_id,run_id,controller_binding_id,provider_session_id,configuration_json) VALUES(?,?,?,?,?,?,?) ON CONFLICT(subject_id,session_id) DO NOTHING`,
		subject, current.SessionID, current.WorkspaceID, runID, current.CredentialID, providerSessionID, configJSON); err != nil {
		return engine.CreationAttempt{}, engine.Draft{}, err
	}
	head := snap.Head
	if head == "" {
		head = "0"
	}
	attentionInt := 0
	if snap.Attention {
		attentionInt = 1
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO session_foundation(subject_id,session_id,creation_mode,requested_access,effective_access,attention,history_status,timeline_head) VALUES(?,?,?,?,?,?,'ready',?) ON CONFLICT(subject_id,session_id) DO UPDATE SET creation_mode=excluded.creation_mode,requested_access=excluded.requested_access,effective_access=excluded.effective_access,attention=excluded.attention,history_status=excluded.history_status,timeline_head=excluded.timeline_head WHERE session_foundation.creation_mode IN ('unknown',excluded.creation_mode)`,
		subject, current.SessionID, current.RequestedMode, snap.RequestedAccess, snap.EffectiveAccess, attentionInt, head); err != nil {
		return engine.CreationAttempt{}, engine.Draft{}, err
	}
	if snap.Revision > 0 {
		active := 0
		if snap.Active {
			active = 1
		}
		var closed any
		if snap.Closed {
			closed = nowRaw
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO engine_snapshots VALUES(?,?,?,'READY',?,'0',?,?,?,?,?) ON CONFLICT(subject_id,session_id) DO UPDATE SET lifecycle=excluded.lifecycle,health='READY',revision=excluded.revision,event_cursor=excluded.event_cursor,pending_approvals=excluded.pending_approvals,active=excluded.active,closed_at=COALESCE(engine_snapshots.closed_at,excluded.closed_at),observed_at=excluded.observed_at`,
			subject, current.SessionID, snap.Lifecycle, strconv.FormatUint(snap.Revision, 10), head, snap.Pending, active, closed, nowRaw); err != nil {
			return engine.CreationAttempt{}, engine.Draft{}, err
		}
	}
	var savedDraft engine.Draft
	content, currRev, highWater, err := readDraftStateTx(ctx, tx, subject, current.SessionID)
	if err != nil {
		return engine.CreationAttempt{}, engine.Draft{}, err
	}
	if current.HasInitialDraft && initialDraftText != "" && utf8.ValidString(initialDraftText) && currRev == 0 && highWater == 0 {
		if max(currRev, highWater) >= uint64(math.MaxInt64) {
			return engine.CreationAttempt{}, engine.Draft{}, engine.ErrInvalid
		}
		stamped := "1|" + nowRaw
		if _, err = tx.ExecContext(ctx, `INSERT INTO drafts(subject_id,session_id,content,updated_at) VALUES(?,?,?,?) ON CONFLICT(subject_id,session_id) DO UPDATE SET content=excluded.content,updated_at=excluded.updated_at`,
			subject, current.SessionID, initialDraftText, stamped); err != nil {
			return engine.CreationAttempt{}, engine.Draft{}, err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO draft_revisions(subject_id,session_id,current_revision,high_water_revision,updated_at) VALUES(?,?,1,1,?) ON CONFLICT(subject_id,session_id) DO UPDATE SET current_revision=1,high_water_revision=MAX(high_water_revision,1),updated_at=excluded.updated_at`,
			subject, current.SessionID, nowRaw); err != nil {
			return engine.CreationAttempt{}, engine.Draft{}, err
		}
		savedDraft = engine.Draft{Content: initialDraftText, Revision: 1}
	} else {
		savedDraft = engine.Draft{Content: content, Revision: currRev}
	}
	if _, err = tx.ExecContext(ctx, `UPDATE creation_attempts SET state='accepted' WHERE subject_id=? AND client_attempt_id=?`, subject, clientAttemptID); err != nil {
		return engine.CreationAttempt{}, engine.Draft{}, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE creation_attempt_details SET substate='none',allocated_run_id=?,receipt_id=?,accepted_input_digest=?,refusal_code='',refusal_action='',initial_input_unavailable=?,updated_at=? WHERE subject_id=? AND client_attempt_id=?`,
		runID, receiptID, acceptedDigest, initialInputUnavailable, nowRaw, subject, clientAttemptID); err != nil {
		return engine.CreationAttempt{}, engine.Draft{}, err
	}
	updated, err := scanCreationAttempt(tx.QueryRowContext(ctx, selectCreationAttemptSQL+` WHERE a.subject_id=? AND a.client_attempt_id=?`, subject, clientAttemptID))
	if err != nil {
		return engine.CreationAttempt{}, engine.Draft{}, err
	}
	if _, err = tx.ExecContext(ctx, "COMMIT"); err != nil {
		return engine.CreationAttempt{}, engine.Draft{}, err
	}
	return updated, savedDraft, nil
}

const selectSubmitAttemptSQL = `SELECT
	d.subject_id,d.session_id,d.attempt_id,d.client_attempt_id,
	a.state,d.substate,d.had_unknown,
	CASE WHEN l.attempt_id IS NOT NULL THEN 1 ELSE 0 END,
	d.consumed_draft_revision,d.provider_workspace_id,d.run_id,
	d.write_intent,d.effort,d.expected_state_revision,d.head_before,
	d.idempotency_key,d.credential_id,d.controller_id,d.controller_generation,
	d.principal_ref,d.replay_relpath,d.replay_sha256,
	d.retry_used,d.lookup_proof,d.retained_fence,d.receipt_id,
	d.accepted_input_digest,d.accepted_turn_id,d.refusal_code,d.refusal_action,
	a.created_at,d.updated_at,d.holder_run_id,d.holder_profile
FROM submit_attempt_details d
JOIN submit_attempts a ON a.attempt_id=d.attempt_id AND a.subject_id=d.subject_id AND a.session_id=d.session_id
LEFT JOIN session_submit_locks l ON l.subject_id=d.subject_id AND l.session_id=d.session_id AND l.attempt_id=d.attempt_id`

func scanSubmitAttempt(row interface{ Scan(...any) error }) (engine.SubmitAttempt, error) {
	var s engine.SubmitAttempt
	var hadUnknown, locked, retryUsed int
	var createdRaw, updatedRaw string
	err := row.Scan(
		&s.SubjectID, &s.SessionID, &s.AttemptID, &s.ClientAttemptID,
		&s.State, &s.Substate, &hadUnknown, &locked,
		&s.ConsumedDraftRevision, &s.ProviderWorkspaceID, &s.RunID,
		&s.WriteIntent, &s.Effort, &s.ExpectedStateRevision, &s.HeadBefore,
		&s.IdempotencyKey, &s.CredentialID, &s.ControllerID, &s.ControllerGen,
		&s.PrincipalRef, &s.ReplayRelpath, &s.ReplaySHA256,
		&retryUsed, &s.LookupProof, &s.RetainedFence, &s.ReceiptID,
		&s.AcceptedInputDigest, &s.AcceptedTurnID, &s.RefusalCode, &s.RefusalAction,
		&createdRaw, &updatedRaw, &s.HolderRunID, &s.HolderProfile,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return engine.SubmitAttempt{}, engine.ErrNotFound
		}
		return engine.SubmitAttempt{}, err
	}
	s.HadUnknown = hadUnknown != 0
	s.Locked = locked != 0
	s.RetryUsed = retryUsed != 0
	s.CreatedAt, _ = time.Parse(time.RFC3339Nano, createdRaw)
	s.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updatedRaw)
	return s, nil
}

func readSubmitAttemptAttachmentsTx(ctx context.Context, q rowQuerier, subject, sessionID, attemptID string) ([]engine.Attachment, error) {
	rows, err := q.QueryContext(ctx, `SELECT a.attachment_id,a.media_type,a.byte_length,a.sha256,a.detail,a.relative_name
FROM submit_attempt_attachments sa
JOIN session_attachments a USING(subject_id,session_id,attachment_id)
WHERE sa.subject_id=? AND sa.session_id=? AND sa.attempt_id=?
ORDER BY sa.ordinal ASC`, subject, sessionID, attemptID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []engine.Attachment
	for rows.Next() {
		var a engine.Attachment
		if err := rows.Scan(&a.ID, &a.MediaType, &a.ByteLength, &a.SHA256, &a.Detail, &a.RelativeName); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (r EngineRepository) GetSubmitAttempt(ctx context.Context, subject, sessionID, attemptID string) (engine.SubmitAttempt, error) {
	s, err := scanSubmitAttempt(r.store.reader.QueryRowContext(ctx, selectSubmitAttemptSQL+` WHERE d.subject_id=? AND d.session_id=? AND d.attempt_id=?`, subject, sessionID, attemptID))
	if err != nil {
		return engine.SubmitAttempt{}, err
	}
	atts, err := readSubmitAttemptAttachmentsTx(ctx, r.store.reader, subject, sessionID, attemptID)
	if err != nil {
		return engine.SubmitAttempt{}, err
	}
	s.Attachments = atts
	return s, nil
}

func (r EngineRepository) GetSubmitAttemptByClientID(ctx context.Context, subject, sessionID, clientAttemptID string) (engine.SubmitAttempt, error) {
	s, err := scanSubmitAttempt(r.store.reader.QueryRowContext(ctx, selectSubmitAttemptSQL+` WHERE d.subject_id=? AND d.session_id=? AND d.client_attempt_id=?`, subject, sessionID, clientAttemptID))
	if err != nil {
		return engine.SubmitAttempt{}, err
	}
	atts, err := readSubmitAttemptAttachmentsTx(ctx, r.store.reader, subject, sessionID, s.AttemptID)
	if err != nil {
		return engine.SubmitAttempt{}, err
	}
	s.Attachments = atts
	return s, nil
}

func (r EngineRepository) ListSessionSubmitAttempts(ctx context.Context, subject, sessionID string) ([]engine.SubmitAttempt, error) {
	rows, err := r.store.reader.QueryContext(ctx, selectSubmitAttemptSQL+`
WHERE d.subject_id=? AND d.session_id=?
ORDER BY a.created_at DESC, d.attempt_id ASC`, subject, sessionID)
	if err != nil {
		return nil, err
	}
	var out []engine.SubmitAttempt
	for rows.Next() {
		s, err := scanSubmitAttempt(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	for i := range out {
		atts, err := readSubmitAttemptAttachmentsTx(ctx, r.store.reader, subject, sessionID, out[i].AttemptID)
		if err != nil {
			return nil, err
		}
		out[i].Attachments = atts
	}
	legacyRows, err := r.store.reader.QueryContext(ctx, `SELECT attempt_id,COALESCE(idempotency_key,''),COALESCE(head_before,''),COALESCE(revision_before,'0'),state,created_at
FROM submit_attempts a
WHERE a.subject_id=? AND a.session_id=? AND NOT EXISTS (
	SELECT 1 FROM submit_attempt_details d WHERE d.attempt_id=a.attempt_id
)
ORDER BY a.created_at DESC, a.attempt_id ASC`, subject, sessionID)
	if err != nil {
		return nil, err
	}
	defer legacyRows.Close()
	for legacyRows.Next() {
		var s engine.SubmitAttempt
		var revStr, createdRaw string
		if err := legacyRows.Scan(&s.AttemptID, &s.IdempotencyKey, &s.HeadBefore, &revStr, &s.State, &createdRaw); err != nil {
			return nil, err
		}
		s.SubjectID = subject
		s.SessionID = sessionID
		s.ClientAttemptID = s.AttemptID
		s.Substate = "none"
		s.ExpectedStateRevision, _ = strconv.ParseUint(revStr, 10, 64)
		s.CreatedAt, _ = time.Parse(time.RFC3339Nano, createdRaw)
		s.UpdatedAt = s.CreatedAt
		out = append(out, s)
	}
	return out, legacyRows.Err()
}

func (r EngineRepository) BeginSubmitAttempt(ctx context.Context, s engine.SubmitAttempt, expectedContent string, expectedAttachmentIDs []string) (engine.SubmitAttempt, bool, error) {
	if s.SubjectID == "" || s.SessionID == "" || s.AttemptID == "" || s.ClientAttemptID == "" ||
		s.ConsumedDraftRevision == 0 || s.ConsumedDraftRevision >= uint64(math.MaxInt64) || s.ProviderWorkspaceID == "" || s.RunID == "" ||
		(s.WriteIntent != "read" && s.WriteIntent != "write") || s.ExpectedStateRevision == 0 ||
		s.HeadBefore == "" || s.IdempotencyKey == "" || s.CredentialID == "" || s.ControllerID == "" ||
		s.ControllerGen == 0 || s.PrincipalRef == "" || s.ReplayRelpath == "" || len(s.ReplaySHA256) != 64 {
		return engine.SubmitAttempt{}, false, engine.ErrInvalid
	}
	tx, err := r.store.writer.Conn(ctx)
	if err != nil {
		return engine.SubmitAttempt{}, false, err
	}
	defer tx.Close()
	if _, err = tx.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return engine.SubmitAttempt{}, false, err
	}
	defer tx.ExecContext(context.Background(), "ROLLBACK")
	existing, err := scanSubmitAttempt(tx.QueryRowContext(ctx, selectSubmitAttemptSQL+` WHERE d.subject_id=? AND d.session_id=? AND d.client_attempt_id=?`, s.SubjectID, s.SessionID, s.ClientAttemptID))
	if err == nil {
		if existing.ConsumedDraftRevision != s.ConsumedDraftRevision || existing.Effort != s.Effort {
			return engine.SubmitAttempt{}, false, engine.ErrConflict
		}
		atts, err := readSubmitAttemptAttachmentsTx(ctx, tx, s.SubjectID, s.SessionID, existing.AttemptID)
		if err != nil {
			return engine.SubmitAttempt{}, false, err
		}
		existing.Attachments = atts
		return existing, false, nil
	}
	if !errors.Is(err, engine.ErrNotFound) {
		return engine.SubmitAttempt{}, false, err
	}
	var bindRunID, bindCtrlID, bindWSID, providerWSID string
	if err = tx.QueryRowContext(ctx, `SELECT b.run_id,b.controller_binding_id,b.workspace_id,w.provider_workspace_id
FROM primary_session_bindings b
JOIN workspace_attachments w ON w.subject_id=b.subject_id AND w.workspace_id=b.workspace_id
WHERE b.subject_id=? AND b.session_id=?`, s.SubjectID, s.SessionID).Scan(&bindRunID, &bindCtrlID, &bindWSID, &providerWSID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return engine.SubmitAttempt{}, false, engine.ErrNotFound
		}
		return engine.SubmitAttempt{}, false, err
	}
	if bindRunID != s.RunID || bindCtrlID != s.CredentialID || providerWSID != s.ProviderWorkspaceID {
		return engine.SubmitAttempt{}, false, engine.ErrConflict
	}
	var creationMode string
	if err = tx.QueryRowContext(ctx, `SELECT creation_mode FROM session_foundation WHERE subject_id=? AND session_id=?`, s.SubjectID, s.SessionID).Scan(&creationMode); err != nil {
		return engine.SubmitAttempt{}, false, engine.ErrInvalid
	}
	wantIntent := ""
	switch creationMode {
	case "can_edit":
		wantIntent = "write"
	case "read_only":
		wantIntent = "read"
	default:
		return engine.SubmitAttempt{}, false, engine.ErrInvalid
	}
	if s.WriteIntent != wantIntent {
		return engine.SubmitAttempt{}, false, engine.ErrInvalid
	}
	var removing int
	if err = tx.QueryRowContext(ctx, `SELECT removing FROM controller_credential_metadata WHERE binding_id=?`, s.CredentialID).Scan(&removing); err != nil || removing != 0 {
		return engine.SubmitAttempt{}, false, engine.ErrConflict
	}
	var lockCount int
	if err = tx.QueryRowContext(ctx, `SELECT
(SELECT COUNT(*) FROM session_submit_locks WHERE subject_id=? AND session_id=?) +
(SELECT COUNT(*) FROM submit_attempts WHERE subject_id=? AND session_id=? AND state IN ('pending','unknown','manual')) +
(SELECT COUNT(*) FROM session_close_attempts WHERE subject_id=? AND session_id=? AND (dispatch_finished=0 OR outcome_status IN ('in_progress','recovery_required','outcome_unknown'))) +
(SELECT COUNT(*) FROM provider_operation_attempts a WHERE a.subject_id=? AND a.state IN ('pending','outcome_unknown')
  AND a.operation_id NOT IN (`+mappedLegacySubmitOperationsSQL+`) AND a.operation_id NOT IN (`+finishedV2ReleaseIDsSQL+`) AND (
	EXISTS (SELECT 1 FROM mutation_attempt_details m WHERE m.operation_id=a.operation_id AND (m.target_ref=? OR m.target_ref=?))
	OR NOT json_valid(a.controller_references)
	OR json_array_length(CASE WHEN json_valid(a.controller_references) THEN a.controller_references ELSE '[]' END)=0
	OR EXISTS (SELECT 1 FROM json_each(CASE WHEN json_valid(a.controller_references) THEN a.controller_references ELSE '[]' END) j
		WHERE json_extract(j.value,'$.ExpectedControllerID')=? OR json_extract(j.value,'$.BindingID')=?)
))`,
		s.SubjectID, s.SessionID,
		s.SubjectID, s.SessionID,
		s.SubjectID, s.SessionID,
		s.SubjectID, s.SessionID, s.RunID, s.ControllerID, s.CredentialID).Scan(&lockCount); err != nil {
		return engine.SubmitAttempt{}, false, err
	}
	if lockCount > 0 {
		return engine.SubmitAttempt{}, false, engine.ErrAttemptLocked
	}
	var snapRevStr string
	var snapActive int
	var snapClosed sql.NullString
	if err = tx.QueryRowContext(ctx, `SELECT revision,active,closed_at FROM engine_snapshots WHERE subject_id=? AND session_id=?`, s.SubjectID, s.SessionID).Scan(&snapRevStr, &snapActive, &snapClosed); err != nil {
		return engine.SubmitAttempt{}, false, engine.ErrConflict
	}
	snapRev, err := strconv.ParseUint(snapRevStr, 10, 64)
	// HeadBefore is the provider snapshot head, not the consumed Watch cursor.
	if err != nil || snapRev != s.ExpectedStateRevision || snapActive != 0 || snapClosed.Valid {
		return engine.SubmitAttempt{}, false, engine.ErrConflict
	}
	currContent, currRev, highWater, err := readDraftStateTx(ctx, tx, s.SubjectID, s.SessionID)
	if err != nil {
		return engine.SubmitAttempt{}, false, err
	}
	if currRev >= uint64(math.MaxInt64) || highWater >= uint64(math.MaxInt64) {
		return engine.SubmitAttempt{}, false, engine.ErrInvalid
	}
	currAtts, err := readDraftAttachmentsTx(ctx, tx, s.SubjectID, s.SessionID)
	if err != nil {
		return engine.SubmitAttempt{}, false, err
	}
	if currRev != s.ConsumedDraftRevision || currContent != expectedContent || len(currAtts) != len(expectedAttachmentIDs) {
		return engine.SubmitAttempt{}, false, engine.ErrConflict
	}
	for i := range currAtts {
		if currAtts[i].ID != expectedAttachmentIDs[i] {
			return engine.SubmitAttempt{}, false, engine.ErrConflict
		}
	}
	if strings.TrimSpace(currContent) == "" {
		return engine.SubmitAttempt{}, false, engine.ErrInvalid
	}
	now := time.Now().UTC()
	nowRaw := timestamp(now)
	s.State = "pending"
	if s.Substate == "" {
		s.Substate = "none"
	}
	s.Locked = true
	s.Attachments = currAtts
	s.CreatedAt = now
	s.UpdatedAt = now
	if _, err = tx.ExecContext(ctx, `INSERT INTO submit_attempts(attempt_id,subject_id,session_id,idempotency_key,request_digest,head_before,revision_before,state,created_at) VALUES(?,?,?,?,?,?,?,'pending',?)`,
		s.AttemptID, s.SubjectID, s.SessionID, s.IdempotencyKey, s.ReplaySHA256, s.HeadBefore, strconv.FormatUint(s.ExpectedStateRevision, 10), nowRaw); err != nil {
		return engine.SubmitAttempt{}, false, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO submit_attempt_details(
subject_id,session_id,attempt_id,client_attempt_id,consumed_draft_revision,
provider_workspace_id,run_id,had_unknown,substate,write_intent,effort,
expected_state_revision,head_before,idempotency_key,credential_id,
controller_id,controller_generation,principal_ref,replay_relpath,replay_sha256,
retry_used,lookup_proof,retained_fence,receipt_id,accepted_input_digest,
accepted_turn_id,refusal_code,refusal_action,updated_at
) VALUES(?,?,?,?,?,?,?,0,?,?,?,?,?,?,?,?,?,?,?,?,0,'','','','','','','',?)`,
		s.SubjectID, s.SessionID, s.AttemptID, s.ClientAttemptID, s.ConsumedDraftRevision,
		s.ProviderWorkspaceID, s.RunID, s.Substate, s.WriteIntent, s.Effort,
		s.ExpectedStateRevision, s.HeadBefore, s.IdempotencyKey, s.CredentialID,
		s.ControllerID, s.ControllerGen, s.PrincipalRef, s.ReplayRelpath, s.ReplaySHA256,
		nowRaw); err != nil {
		return engine.SubmitAttempt{}, false, err
	}
	for i, att := range currAtts {
		if _, err = tx.ExecContext(ctx, `INSERT INTO submit_attempt_attachments(subject_id,session_id,attempt_id,ordinal,attachment_id) VALUES(?,?,?,?,?)`,
			s.SubjectID, s.SessionID, s.AttemptID, i, att.ID); err != nil {
			return engine.SubmitAttempt{}, false, err
		}
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO session_submit_locks(subject_id,session_id,attempt_id) VALUES(?,?,?)`,
		s.SubjectID, s.SessionID, s.AttemptID); err != nil {
		return engine.SubmitAttempt{}, false, err
	}
	if _, err = tx.ExecContext(ctx, "COMMIT"); err != nil {
		return engine.SubmitAttempt{}, false, err
	}
	return s, true, nil
}

func (r EngineRepository) UpdateSubmitAttemptOutcome(ctx context.Context, subject, sessionID, attemptID, state, substate string, hadUnknown, retryUsed bool, lookupProof, retainedFence, refusalCode, refusalAction string, releaseLock bool) (engine.SubmitAttempt, []string, error) {
	tx, err := r.store.writer.Conn(ctx)
	if err != nil {
		return engine.SubmitAttempt{}, nil, err
	}
	defer tx.Close()
	if _, err = tx.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return engine.SubmitAttempt{}, nil, err
	}
	defer tx.ExecContext(context.Background(), "ROLLBACK")
	current, err := scanSubmitAttempt(tx.QueryRowContext(ctx, selectSubmitAttemptSQL+` WHERE d.subject_id=? AND d.session_id=? AND d.attempt_id=?`, subject, sessionID, attemptID))
	if err != nil {
		return engine.SubmitAttempt{}, nil, err
	}
	if current.State == "accepted" {
		atts, _ := readSubmitAttemptAttachmentsTx(ctx, tx, subject, sessionID, attemptID)
		current.Attachments = atts
		return current, nil, nil
	}
	hu := 0
	if current.HadUnknown || hadUnknown || state == "unknown" {
		hu = 1
	}
	ru := 0
	if current.RetryUsed || retryUsed {
		ru = 1
	}
	if substate == "" {
		substate = "none"
	}
	nowRaw := timestamp(time.Now().UTC())
	if _, err = tx.ExecContext(ctx, `UPDATE submit_attempts SET state=? WHERE attempt_id=? AND subject_id=? AND session_id=?`, state, attemptID, subject, sessionID); err != nil {
		return engine.SubmitAttempt{}, nil, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE submit_attempt_details
SET had_unknown=?,substate=?,retry_used=?,lookup_proof=?,retained_fence=?,refusal_code=?,refusal_action=?,updated_at=?
WHERE subject_id=? AND session_id=? AND attempt_id=?`,
		hu, substate, ru, lookupProof, retainedFence, refusalCode, refusalAction, nowRaw, subject, sessionID, attemptID); err != nil {
		return engine.SubmitAttempt{}, nil, err
	}
	var tombstoned []string
	if releaseLock {
		if _, err = tx.ExecContext(ctx, `DELETE FROM session_submit_locks WHERE subject_id=? AND session_id=? AND attempt_id=?`, subject, sessionID, attemptID); err != nil {
			return engine.SubmitAttempt{}, nil, err
		}
		tombstoned, err = sweepUnreferencedAttachmentsTx(ctx, tx, subject, sessionID)
		if err != nil {
			return engine.SubmitAttempt{}, nil, err
		}
	}
	updated, err := scanSubmitAttempt(tx.QueryRowContext(ctx, selectSubmitAttemptSQL+` WHERE d.subject_id=? AND d.session_id=? AND d.attempt_id=?`, subject, sessionID, attemptID))
	if err != nil {
		return engine.SubmitAttempt{}, nil, err
	}
	atts, err := readSubmitAttemptAttachmentsTx(ctx, tx, subject, sessionID, attemptID)
	if err != nil {
		return engine.SubmitAttempt{}, nil, err
	}
	updated.Attachments = atts
	if _, err = tx.ExecContext(ctx, "COMMIT"); err != nil {
		return engine.SubmitAttempt{}, nil, err
	}
	return updated, tombstoned, nil
}

func (r EngineRepository) ClaimSubmitReplay(ctx context.Context, subject, sessionID, attemptID string, newExpectedRevision uint64, newHeadBefore string) (engine.SubmitAttempt, error) {
	if newExpectedRevision == 0 || newHeadBefore == "" {
		return engine.SubmitAttempt{}, engine.ErrInvalid
	}
	tx, err := r.store.writer.Conn(ctx)
	if err != nil {
		return engine.SubmitAttempt{}, err
	}
	defer tx.Close()
	if _, err = tx.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return engine.SubmitAttempt{}, err
	}
	defer tx.ExecContext(context.Background(), "ROLLBACK")
	current, err := scanSubmitAttempt(tx.QueryRowContext(ctx, selectSubmitAttemptSQL+` WHERE d.subject_id=? AND d.session_id=? AND d.attempt_id=?`, subject, sessionID, attemptID))
	if err != nil {
		return engine.SubmitAttempt{}, err
	}
	if !current.Locked || current.RetryUsed ||
		(current.Substate != "retry_same_key" && current.LookupProof != "absent" && current.LookupProof != "not_accepted_retryable") {
		return engine.SubmitAttempt{}, engine.ErrConflict
	}
	nowRaw := timestamp(time.Now().UTC())
	if _, err = tx.ExecContext(ctx, `UPDATE submit_attempts SET state='pending' WHERE attempt_id=? AND subject_id=? AND session_id=?`,
		attemptID, subject, sessionID); err != nil {
		return engine.SubmitAttempt{}, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE submit_attempt_details SET substate='none',retry_used=1,updated_at=? WHERE subject_id=? AND session_id=? AND attempt_id=?`,
		nowRaw, subject, sessionID, attemptID); err != nil {
		return engine.SubmitAttempt{}, err
	}
	updated, err := scanSubmitAttempt(tx.QueryRowContext(ctx, selectSubmitAttemptSQL+` WHERE d.subject_id=? AND d.session_id=? AND d.attempt_id=?`, subject, sessionID, attemptID))
	if err != nil {
		return engine.SubmitAttempt{}, err
	}
	atts, err := readSubmitAttemptAttachmentsTx(ctx, tx, subject, sessionID, attemptID)
	if err != nil {
		return engine.SubmitAttempt{}, err
	}
	updated.Attachments = atts
	if _, err = tx.ExecContext(ctx, "COMMIT"); err != nil {
		return engine.SubmitAttempt{}, err
	}
	return updated, nil
}

func (r EngineRepository) AcceptSubmitAttempt(ctx context.Context, subject, sessionID, attemptID, turnID, receiptID, acceptedDigest string) (engine.SubmitAttempt, engine.Draft, []string, error) {
	if turnID == "" {
		return engine.SubmitAttempt{}, engine.Draft{}, nil, engine.ErrInvalid
	}
	tx, err := r.store.writer.Conn(ctx)
	if err != nil {
		return engine.SubmitAttempt{}, engine.Draft{}, nil, err
	}
	defer tx.Close()
	if _, err = tx.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return engine.SubmitAttempt{}, engine.Draft{}, nil, err
	}
	defer tx.ExecContext(context.Background(), "ROLLBACK")
	current, err := scanSubmitAttempt(tx.QueryRowContext(ctx, selectSubmitAttemptSQL+` WHERE d.subject_id=? AND d.session_id=? AND d.attempt_id=?`, subject, sessionID, attemptID))
	if err != nil {
		return engine.SubmitAttempt{}, engine.Draft{}, nil, err
	}
	if current.State == "accepted" {
		currContent, currRev, _, err := readDraftStateTx(ctx, tx, subject, sessionID)
		if err != nil {
			return engine.SubmitAttempt{}, engine.Draft{}, nil, err
		}
		currAtts, err := readDraftAttachmentsTx(ctx, tx, subject, sessionID)
		if err != nil {
			return engine.SubmitAttempt{}, engine.Draft{}, nil, err
		}
		atts, _ := readSubmitAttemptAttachmentsTx(ctx, tx, subject, sessionID, attemptID)
		current.Attachments = atts
		return current, engine.Draft{Content: currContent, Revision: currRev, Attachments: currAtts}, nil, nil
	}
	nowRaw := timestamp(time.Now().UTC())
	if _, err = tx.ExecContext(ctx, `UPDATE submit_attempts SET state='accepted' WHERE attempt_id=? AND subject_id=? AND session_id=?`, attemptID, subject, sessionID); err != nil {
		return engine.SubmitAttempt{}, engine.Draft{}, nil, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE submit_attempt_details SET substate='none',accepted_turn_id=?,receipt_id=?,accepted_input_digest=?,refusal_code='',refusal_action='',updated_at=? WHERE subject_id=? AND session_id=? AND attempt_id=?`,
		turnID, receiptID, acceptedDigest, nowRaw, subject, sessionID, attemptID); err != nil {
		return engine.SubmitAttempt{}, engine.Draft{}, nil, err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM session_submit_locks WHERE subject_id=? AND session_id=? AND attempt_id=?`, subject, sessionID, attemptID); err != nil {
		return engine.SubmitAttempt{}, engine.Draft{}, nil, err
	}
	currContent, currRev, highWater, err := readDraftStateTx(ctx, tx, subject, sessionID)
	if err != nil {
		return engine.SubmitAttempt{}, engine.Draft{}, nil, err
	}
	var outDraft engine.Draft
	if currRev == current.ConsumedDraftRevision {
		if max(currRev, highWater) >= uint64(math.MaxInt64) {
			return engine.SubmitAttempt{}, engine.Draft{}, nil, engine.ErrInvalid
		}
		nextRev := max(currRev, highWater) + 1
		stamped := strconv.FormatUint(nextRev, 10) + "|" + nowRaw
		if _, err = tx.ExecContext(ctx, `INSERT INTO drafts(subject_id,session_id,content,updated_at) VALUES(?,?,'',?) ON CONFLICT(subject_id,session_id) DO UPDATE SET content='',updated_at=excluded.updated_at`,
			subject, sessionID, stamped); err != nil {
			return engine.SubmitAttempt{}, engine.Draft{}, nil, err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO draft_revisions(subject_id,session_id,current_revision,high_water_revision,updated_at) VALUES(?,?,?,?,?) ON CONFLICT(subject_id,session_id) DO UPDATE SET current_revision=excluded.current_revision,high_water_revision=excluded.high_water_revision,updated_at=excluded.updated_at`,
			subject, sessionID, nextRev, nextRev, nowRaw); err != nil {
			return engine.SubmitAttempt{}, engine.Draft{}, nil, err
		}
		if _, err = tx.ExecContext(ctx, `DELETE FROM draft_attachment_refs WHERE subject_id=? AND session_id=?`, subject, sessionID); err != nil {
			return engine.SubmitAttempt{}, engine.Draft{}, nil, err
		}
		outDraft = engine.Draft{Content: "", Revision: nextRev}
	} else {
		newHW := max(highWater, max(currRev, current.ConsumedDraftRevision))
		if newHW > uint64(math.MaxInt64) || currRev > uint64(math.MaxInt64) {
			return engine.SubmitAttempt{}, engine.Draft{}, nil, engine.ErrInvalid
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO draft_revisions(subject_id,session_id,current_revision,high_water_revision,updated_at) VALUES(?,?,?,?,?) ON CONFLICT(subject_id,session_id) DO UPDATE SET current_revision=excluded.current_revision,high_water_revision=MAX(high_water_revision,excluded.high_water_revision),updated_at=excluded.updated_at`,
			subject, sessionID, currRev, newHW, nowRaw); err != nil {
			return engine.SubmitAttempt{}, engine.Draft{}, nil, err
		}
		currAtts, err := readDraftAttachmentsTx(ctx, tx, subject, sessionID)
		if err != nil {
			return engine.SubmitAttempt{}, engine.Draft{}, nil, err
		}
		outDraft = engine.Draft{Content: currContent, Revision: currRev, Attachments: currAtts}
	}
	tombstoned, err := sweepUnreferencedAttachmentsTx(ctx, tx, subject, sessionID)
	if err != nil {
		return engine.SubmitAttempt{}, engine.Draft{}, nil, err
	}
	updated, err := scanSubmitAttempt(tx.QueryRowContext(ctx, selectSubmitAttemptSQL+` WHERE d.subject_id=? AND d.session_id=? AND d.attempt_id=?`, subject, sessionID, attemptID))
	if err != nil {
		return engine.SubmitAttempt{}, engine.Draft{}, nil, err
	}
	atts, err := readSubmitAttemptAttachmentsTx(ctx, tx, subject, sessionID, attemptID)
	if err != nil {
		return engine.SubmitAttempt{}, engine.Draft{}, nil, err
	}
	updated.Attachments = atts
	if _, err = tx.ExecContext(ctx, "COMMIT"); err != nil {
		return engine.SubmitAttempt{}, engine.Draft{}, nil, err
	}
	return updated, outDraft, tombstoned, nil
}

func (r EngineRepository) DiscardRefusedCreation(ctx context.Context, subject, clientAttemptID string) (engine.CreationAttempt, error) {
	tx, err := r.store.writer.Conn(ctx)
	if err != nil {
		return engine.CreationAttempt{}, err
	}
	defer tx.Close()
	if _, err = tx.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return engine.CreationAttempt{}, err
	}
	defer tx.ExecContext(context.Background(), "ROLLBACK")
	current, err := scanCreationAttempt(tx.QueryRowContext(ctx, selectCreationAttemptSQL+` WHERE a.subject_id=? AND a.client_attempt_id=?`, subject, clientAttemptID))
	if err != nil {
		return engine.CreationAttempt{}, err
	}
	if current.State == "retired" {
		return current, nil
	}
	if current.State != "rejected" || current.Substate == "recovery_needed" {
		return engine.CreationAttempt{}, engine.ErrConflict
	}
	nowRaw := timestamp(time.Now().UTC())
	if _, err = tx.ExecContext(ctx, `UPDATE creation_attempts SET state='retired' WHERE subject_id=? AND client_attempt_id=?`, subject, clientAttemptID); err != nil {
		return engine.CreationAttempt{}, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE creation_attempt_details SET substate='none',updated_at=? WHERE subject_id=? AND client_attempt_id=?`, nowRaw, subject, clientAttemptID); err != nil {
		return engine.CreationAttempt{}, err
	}
	if !current.HadUnknown || current.LookupProof == "absent" || current.LookupProof == "not_accepted_retryable" || current.ClosedWithoutAcceptance() {
		if _, err = tx.ExecContext(ctx, `UPDATE controller_credential_metadata
SET allocation_started=0,allocation_key='',allocation_workspace=''
WHERE binding_id=? AND allocation_key=? AND allocation_workspace=?
  AND NOT EXISTS(SELECT 1 FROM primary_session_bindings WHERE controller_binding_id=?)`,
			current.CredentialID, current.IdempotencyKey, current.ProviderWorkspaceID, current.CredentialID); err != nil {
			return engine.CreationAttempt{}, err
		}
	}
	updated, err := scanCreationAttempt(tx.QueryRowContext(ctx, selectCreationAttemptSQL+` WHERE a.subject_id=? AND a.client_attempt_id=?`, subject, clientAttemptID))
	if err != nil {
		return engine.CreationAttempt{}, err
	}
	if _, err = tx.ExecContext(ctx, "COMMIT"); err != nil {
		return engine.CreationAttempt{}, err
	}
	return updated, nil
}

func (r EngineRepository) DismissSubmitAttempt(ctx context.Context, subject, sessionID, attemptID string) (engine.SubmitAttempt, []string, error) {
	tx, err := r.store.writer.Conn(ctx)
	if err != nil {
		return engine.SubmitAttempt{}, nil, err
	}
	defer tx.Close()
	if _, err = tx.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return engine.SubmitAttempt{}, nil, err
	}
	defer tx.ExecContext(context.Background(), "ROLLBACK")
	current, err := scanSubmitAttempt(tx.QueryRowContext(ctx, selectSubmitAttemptSQL+` WHERE d.subject_id=? AND d.session_id=? AND d.attempt_id=?`, subject, sessionID, attemptID))
	if err != nil {
		if !errors.Is(err, engine.ErrNotFound) {
			return engine.SubmitAttempt{}, nil, err
		}
		var state, createdRaw string
		if err = tx.QueryRowContext(ctx, `SELECT state,created_at FROM submit_attempts WHERE attempt_id=? AND subject_id=? AND session_id=?`, attemptID, subject, sessionID).Scan(&state, &createdRaw); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return engine.SubmitAttempt{}, nil, engine.ErrNotFound
			}
			return engine.SubmitAttempt{}, nil, err
		}
		// Retiring an unsupported legacy manual row records only a local
		// acknowledgement. Its original identity remains; no provider outcome
		// or replay permission is created.
		if state != "manual" && state != "rejected" && state != "retired" {
			return engine.SubmitAttempt{}, nil, engine.ErrConflict
		}
		if _, err = tx.ExecContext(ctx, `UPDATE submit_attempts SET state='retired' WHERE attempt_id=? AND subject_id=? AND session_id=?`, attemptID, subject, sessionID); err != nil {
			return engine.SubmitAttempt{}, nil, err
		}
		if _, err = tx.ExecContext(ctx, "COMMIT"); err != nil {
			return engine.SubmitAttempt{}, nil, err
		}
		created, _ := time.Parse(time.RFC3339Nano, createdRaw)
		return engine.SubmitAttempt{SubjectID: subject, SessionID: sessionID, AttemptID: attemptID, ClientAttemptID: attemptID, State: "retired", Substate: "none", CreatedAt: created, UpdatedAt: time.Now().UTC()}, nil, nil
	}
	if current.State == "retired" {
		atts, _ := readSubmitAttemptAttachmentsTx(ctx, tx, subject, sessionID, attemptID)
		current.Attachments = atts
		return current, nil, nil
	}
	if current.State != "rejected" || current.Substate == "recovery_needed" || current.Locked {
		return engine.SubmitAttempt{}, nil, engine.ErrConflict
	}
	nowRaw := timestamp(time.Now().UTC())
	if _, err = tx.ExecContext(ctx, `UPDATE submit_attempts SET state='retired' WHERE attempt_id=? AND subject_id=? AND session_id=?`, attemptID, subject, sessionID); err != nil {
		return engine.SubmitAttempt{}, nil, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE submit_attempt_details SET substate='none',updated_at=? WHERE subject_id=? AND session_id=? AND attempt_id=?`, nowRaw, subject, sessionID, attemptID); err != nil {
		return engine.SubmitAttempt{}, nil, err
	}
	tombstoned, err := sweepUnreferencedAttachmentsTx(ctx, tx, subject, sessionID)
	if err != nil {
		return engine.SubmitAttempt{}, nil, err
	}
	updated, err := scanSubmitAttempt(tx.QueryRowContext(ctx, selectSubmitAttemptSQL+` WHERE d.subject_id=? AND d.session_id=? AND d.attempt_id=?`, subject, sessionID, attemptID))
	if err != nil {
		return engine.SubmitAttempt{}, nil, err
	}
	atts, err := readSubmitAttemptAttachmentsTx(ctx, tx, subject, sessionID, attemptID)
	if err != nil {
		return engine.SubmitAttempt{}, nil, err
	}
	updated.Attachments = atts
	if _, err = tx.ExecContext(ctx, "COMMIT"); err != nil {
		return engine.SubmitAttempt{}, nil, err
	}
	return updated, tombstoned, nil
}

func (r EngineRepository) SaveCreationHolder(ctx context.Context, subject, clientAttemptID, runID, profile string) error {
	_, err := r.store.writer.ExecContext(ctx, "UPDATE creation_attempt_details SET holder_run_id=?,holder_profile=? WHERE subject_id=? AND client_attempt_id=?", runID, profile, subject, clientAttemptID)
	return err
}

func (r EngineRepository) SaveSubmitHolder(ctx context.Context, subject, sessionID, attemptID, runID, profile string) error {
	_, err := r.store.writer.ExecContext(ctx, "UPDATE submit_attempt_details SET holder_run_id=?,holder_profile=? WHERE subject_id=? AND session_id=? AND attempt_id=?", runID, profile, subject, sessionID, attemptID)
	return err
}

func (r EngineRepository) ListWorkspaces(ctx context.Context, subject string) ([]workspace.Attachment, error) {
	all, err := r.store.Presentation().ListAttachments(ctx, subject)
	if err != nil {
		return nil, err
	}
	out := make([]workspace.Attachment, 0, len(all))
	for _, w := range all {
		if !w.Hidden {
			out = append(out, w)
		}
	}
	return out, nil
}

func (r EngineRepository) LastUsedWorkspace(ctx context.Context, subject string) (string, error) {
	var workspaceID string
	// Accepted creation receipts cover empty sessions. The indexed conversation
	// read covers later prompts and preexisting sessions without a receipt.
	err := r.store.reader.QueryRowContext(ctx, `WITH workspace_use(workspace_id, used_at) AS (
		SELECT d.workspace_id, d.updated_at
		FROM creation_attempts AS a JOIN creation_attempt_details AS d USING(subject_id, client_attempt_id)
		WHERE a.subject_id = ?1 AND a.state = 'accepted'
		UNION ALL
		SELECT p.workspace_id, (
			SELECT c.occurred_at FROM conversation_items AS c
			WHERE c.subject_id = p.subject_id AND c.session_id = p.session_id AND c.kind = 'user'
			ORDER BY c.occurred_at DESC LIMIT 1
		)
		FROM direct_session_presentations AS p WHERE p.subject_id = ?1
	UNION ALL
	SELECT workspace_id, used_at FROM pruned_workspace_usage WHERE subject_id = ?1
	)
SELECT u.workspace_id FROM workspace_use AS u
JOIN workspace_attachments AS a ON a.subject_id = ?1 AND a.workspace_id = u.workspace_id
JOIN workspace_entries AS e ON e.subject_id = a.subject_id AND e.workspace_id = a.workspace_id
WHERE u.used_at IS NOT NULL AND e.hidden = 0
ORDER BY u.used_at DESC, u.workspace_id LIMIT 1`, subject).Scan(&workspaceID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return workspaceID, err
}

func (r EngineRepository) ListRetainedV2WriteRelpaths(ctx context.Context) (map[string]bool, error) {
	retained := make(map[string]bool)
	rows, err := r.store.reader.QueryContext(ctx, `SELECT d.replay_relpath,d.initial_draft_relpath,a.state,d.substate
FROM creation_attempt_details d
JOIN creation_attempts a USING(subject_id,client_attempt_id)
WHERE a.state NOT IN ('accepted','retired')`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var replayRel, draftRel, state, substate string
		if err := rows.Scan(&replayRel, &draftRel, &state, &substate); err != nil {
			rows.Close()
			return nil, err
		}
		if replayRel != "" && !(state == "rejected" && substate == "none") {
			retained[replayRel] = true
		}
		if draftRel != "" {
			retained[draftRel] = true
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	srows, err := r.store.reader.QueryContext(ctx, `SELECT d.replay_relpath,a.state,d.substate
FROM submit_attempt_details d
JOIN submit_attempts a ON a.attempt_id=d.attempt_id
WHERE a.state NOT IN ('accepted','retired')`)
	if err != nil {
		return nil, err
	}
	for srows.Next() {
		var replayRel, state, substate string
		if err := srows.Scan(&replayRel, &state, &substate); err != nil {
			srows.Close()
			return nil, err
		}
		if replayRel != "" && !(state == "rejected" && substate == "none") {
			retained[replayRel] = true
		}
	}
	if err := srows.Err(); err != nil {
		srows.Close()
		return nil, err
	}
	srows.Close()

	arows, err := r.store.reader.QueryContext(ctx, `SELECT relative_name FROM session_attachments WHERE tombstoned=0`)
	if err != nil {
		return nil, err
	}
	for arows.Next() {
		var name string
		if err := arows.Scan(&name); err != nil {
			arows.Close()
			return nil, err
		}
		if name != "" {
			retained["attachments/"+name] = true
		}
	}
	if err := arows.Err(); err != nil {
		arows.Close()
		return nil, err
	}
	arows.Close()
	return retained, nil
}
