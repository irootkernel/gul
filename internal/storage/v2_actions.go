package storage

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/rootkernel/gul/internal/engine"
)

const resolveInteractionV2Kind = "ResolveInteractionV2"

type v2InteractionAttemptMeta struct {
	Schema                 string `json:"schema"`
	ClientAttemptID        string `json:"client_attempt_id"`
	SessionID              string `json:"session_id"`
	WorkspaceID            string `json:"workspace_id"`
	ProviderWorkspaceID    string `json:"provider_workspace_id"`
	RunID                  string `json:"run_id"`
	InteractionID          string `json:"interaction_id"`
	InteractionKind        string `json:"interaction_kind"`
	AppState               string `json:"app_state"`
	Substate               string `json:"substate"`
	HadUnknown             bool   `json:"had_unknown"`
	CredentialID           string `json:"credential_id"`
	ControllerID           string `json:"controller_id"`
	ControllerGen          uint64 `json:"controller_gen"`
	PrincipalRef           string `json:"principal_ref"`
	ExpectedInteractionRev uint64 `json:"expected_interaction_rev"`
	ExpectedRunRev         uint64 `json:"expected_run_rev"`
	ExpectedTurnID         string `json:"expected_turn_id"`
	ExpectedThreadGen      uint64 `json:"expected_thread_gen"`
	ContainsProtectedInput bool   `json:"contains_protected_input"`
	RetryUsed              bool   `json:"retry_used"`
	LookupProof            string `json:"lookup_proof"`
	ReceiptID              string `json:"receipt_id"`
	ResolvedInteractionRev uint64 `json:"resolved_interaction_rev"`
	ResolutionReason       string `json:"resolution_reason"`
	RefusalCode            string `json:"refusal_code"`
	RefusalAction          string `json:"refusal_action"`
	HolderRunID            string `json:"holder_run_id"`
	HolderProfile          string `json:"holder_profile"`
}

func interactionFenceSHA256(a engine.InteractionAttempt) string {
	// Only immutable non-secret authority and original-key identity; never answers.
	raw, _ := json.Marshal([]any{a.SubjectID, a.ClientAttemptID, a.SessionID, a.WorkspaceID, a.ProviderWorkspaceID, a.RunID, a.InteractionID, a.InteractionKind, a.IdempotencyKey, a.CredentialID, a.ControllerID, a.ControllerGen, a.PrincipalRef, a.ExpectedInteractionRev, a.ExpectedRunRev, a.ExpectedTurnID, a.ExpectedThreadGen, a.ContainsProtectedInput})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func mapInteractionDBState(appState string) string {
	switch appState {
	case "pending":
		return "pending"
	case "unknown":
		return "outcome_unknown"
	default:
		return "resolved"
	}
}

func decorateInteractionFlags(a *engine.InteractionAttempt) {
	if a.State == "unknown" || a.Substate == "unknown" || a.Substate == "retry_same_key" || a.Substate == "reentry_required" {
		a.HadUnknown = true
	}
	a.RetryAllowed = !a.ContainsProtectedInput && !a.RetryUsed && a.MemoryAnswerAvailable && a.Substate == "retry_same_key"
	a.ReentryRequired = a.ContainsProtectedInput && a.Substate == "reentry_required"
	a.DismissAllowed = a.State == "refused" || a.State == "resolved_elsewhere" || a.State == "accepted"
}

func encodeInteractionMeta(a engine.InteractionAttempt) (string, error) {
	meta := v2InteractionAttemptMeta{
		Schema:                 "gul.v2.interaction-attempt/v1",
		ClientAttemptID:        a.ClientAttemptID,
		SessionID:              a.SessionID,
		WorkspaceID:            a.WorkspaceID,
		ProviderWorkspaceID:    a.ProviderWorkspaceID,
		RunID:                  a.RunID,
		InteractionID:          a.InteractionID,
		InteractionKind:        a.InteractionKind,
		AppState:               a.State,
		Substate:               a.Substate,
		HadUnknown:             a.HadUnknown,
		CredentialID:           a.CredentialID,
		ControllerID:           a.ControllerID,
		ControllerGen:          a.ControllerGen,
		PrincipalRef:           a.PrincipalRef,
		ExpectedInteractionRev: a.ExpectedInteractionRev,
		ExpectedRunRev:         a.ExpectedRunRev,
		ExpectedTurnID:         a.ExpectedTurnID,
		ExpectedThreadGen:      a.ExpectedThreadGen,
		ContainsProtectedInput: a.ContainsProtectedInput,
		RetryUsed:              a.RetryUsed,
		LookupProof:            a.LookupProof,
		ReceiptID:              a.ReceiptID,
		ResolvedInteractionRev: a.ResolvedInteractionRev,
		ResolutionReason:       a.ResolutionReason,
		RefusalCode:            a.RefusalCode,
		RefusalAction:          a.RefusalAction,
		HolderRunID:            a.HolderRunID,
		HolderProfile:          a.HolderProfile,
	}
	raw, err := json.Marshal(meta)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

func decodeInteractionRow(opID, subjectID, dbState, replayKey, createdAtRaw, updatedAtRaw, routeJSON, outcomeRef string) (engine.InteractionAttempt, error) {
	var meta v2InteractionAttemptMeta
	if err := json.Unmarshal([]byte(routeJSON), &meta); err != nil {
		return engine.InteractionAttempt{}, err
	}
	if meta.Schema != "gul.v2.interaction-attempt/v1" {
		return engine.InteractionAttempt{}, engine.ErrInvalid
	}
	createdAt, err := time.Parse(time.RFC3339Nano, createdAtRaw)
	if err != nil {
		return engine.InteractionAttempt{}, err
	}
	updatedAt, err := time.Parse(time.RFC3339Nano, updatedAtRaw)
	if err != nil {
		return engine.InteractionAttempt{}, err
	}
	appState := meta.AppState
	if dbState == "outcome_unknown" && appState == "pending" {
		appState = "unknown"
		meta.HadUnknown = true
		meta.Substate = "none"
	}
	switch appState {
	case "pending":
		if dbState != "pending" {
			return engine.InteractionAttempt{}, engine.ErrInvalid
		}
	case "unknown":
		if dbState != "outcome_unknown" {
			return engine.InteractionAttempt{}, engine.ErrInvalid
		}
	case "accepted", "refused", "resolved_elsewhere":
		if dbState != "resolved" {
			return engine.InteractionAttempt{}, engine.ErrInvalid
		}
	default:
		return engine.InteractionAttempt{}, engine.ErrInvalid
	}
	receiptID := meta.ReceiptID
	if receiptID == "" {
		receiptID = outcomeRef
	}
	out := engine.InteractionAttempt{
		AttemptID:              opID,
		ClientAttemptID:        meta.ClientAttemptID,
		SubjectID:              subjectID,
		SessionID:              meta.SessionID,
		WorkspaceID:            meta.WorkspaceID,
		ProviderWorkspaceID:    meta.ProviderWorkspaceID,
		RunID:                  meta.RunID,
		InteractionID:          meta.InteractionID,
		InteractionKind:        meta.InteractionKind,
		State:                  appState,
		Substate:               meta.Substate,
		HadUnknown:             meta.HadUnknown,
		IdempotencyKey:         replayKey,
		CredentialID:           meta.CredentialID,
		ControllerID:           meta.ControllerID,
		ControllerGen:          meta.ControllerGen,
		PrincipalRef:           meta.PrincipalRef,
		ExpectedInteractionRev: meta.ExpectedInteractionRev,
		ExpectedRunRev:         meta.ExpectedRunRev,
		ExpectedTurnID:         meta.ExpectedTurnID,
		ExpectedThreadGen:      meta.ExpectedThreadGen,
		ContainsProtectedInput: meta.ContainsProtectedInput,
		RetryUsed:              meta.RetryUsed,
		LookupProof:            meta.LookupProof,
		ReceiptID:              receiptID,
		ResolvedInteractionRev: meta.ResolvedInteractionRev,
		ResolutionReason:       meta.ResolutionReason,
		RefusalCode:            meta.RefusalCode,
		RefusalAction:          meta.RefusalAction,
		HolderRunID:            meta.HolderRunID,
		HolderProfile:          meta.HolderProfile,
		CreatedAt:              createdAt,
		UpdatedAt:              updatedAt,
	}
	decorateInteractionFlags(&out)
	return out, nil
}

const selectInteractionAttemptSQL = `SELECT a.operation_id,a.subject_id,a.state,d.idempotency_key,a.created_at,d.updated_at,d.metadata_json,m.outcome_ref
FROM provider_operation_attempts a
JOIN mutation_attempt_details m USING(operation_id)
JOIN v2_interaction_attempt_details d USING(operation_id)`

func findInteractionAttemptByClientIDTx(ctx context.Context, q rowQuerier, subject, sessionID, clientAttemptID string) (engine.InteractionAttempt, bool, error) {
	rows, err := q.QueryContext(ctx, selectInteractionAttemptSQL+` WHERE a.subject_id=? AND a.operation_kind=? AND d.session_id=? AND d.client_attempt_id=? ORDER BY a.created_at DESC`, subject, resolveInteractionV2Kind, sessionID, clientAttemptID)
	if err != nil {
		return engine.InteractionAttempt{}, false, err
	}
	defer rows.Close()
	for rows.Next() {
		var opID, subj, dbState, replayKey, createdRaw, updatedRaw, routeJSON, outcomeRef string
		if err := rows.Scan(&opID, &subj, &dbState, &replayKey, &createdRaw, &updatedRaw, &routeJSON, &outcomeRef); err != nil {
			return engine.InteractionAttempt{}, false, err
		}
		item, err := decodeInteractionRow(opID, subj, dbState, replayKey, createdRaw, updatedRaw, routeJSON, outcomeRef)
		if err != nil {
			return engine.InteractionAttempt{}, false, err
		}
		if item.ClientAttemptID == clientAttemptID {
			if sessionID != "" && item.SessionID != sessionID {
				return engine.InteractionAttempt{}, false, engine.ErrConflict
			}
			return item, true, nil
		}
	}
	if err := rows.Err(); err != nil {
		return engine.InteractionAttempt{}, false, err
	}
	return engine.InteractionAttempt{}, false, nil
}

func checkCrossMutationLocksTx(ctx context.Context, tx *sql.Conn, subject, sessionID, runID, controllerID, credentialID, excludeAttemptID string) error {
	var count int
	err := tx.QueryRowContext(ctx, `SELECT
 (SELECT COUNT(*) FROM session_submit_locks WHERE subject_id=? AND session_id=?) +
 (SELECT COUNT(*) FROM submit_attempts a LEFT JOIN submit_attempt_details d USING(subject_id,session_id,attempt_id)
 WHERE a.subject_id=? AND (a.state IN ('pending','unknown','manual') OR d.substate IN ('retry_same_key','not_accepted_retryable','recovery_needed'))
 AND (a.session_id=? OR d.run_id=? OR d.controller_id=? OR d.credential_id=?)) +
 (SELECT COUNT(*) FROM creation_attempts a JOIN creation_attempt_details d USING(subject_id,client_attempt_id)
 WHERE a.subject_id=? AND (a.state IN ('pending','unknown') OR d.substate IN ('retry_same_key','not_accepted_retryable','recovery_needed'))
 AND (d.controller_id=? OR d.credential_id=?)) +
 (SELECT COUNT(*) FROM session_close_attempts c LEFT JOIN primary_session_bindings b USING(subject_id,session_id)
 WHERE c.subject_id=? AND (c.dispatch_finished=0 OR c.outcome_status IN ('in_progress','recovery_required','outcome_unknown')) AND (c.session_id=? OR b.run_id=?))`,
		subject, sessionID, subject, sessionID, runID, controllerID, credentialID, subject, controllerID, credentialID, subject, sessionID, runID).Scan(&count)
	if err != nil {
		return err
	}
	if count > 0 {
		return engine.ErrAttemptLocked
	}
	rows, err := tx.QueryContext(ctx, `SELECT a.controller_references,COALESCE(m.target_ref,'') FROM provider_operation_attempts a
 LEFT JOIN mutation_attempt_details m USING(operation_id) WHERE a.subject_id=? AND a.operation_id<>? AND a.state IN ('pending','outcome_unknown')
  AND a.operation_id NOT IN (`+mappedLegacySubmitOperationsSQL+`) AND a.operation_id NOT IN (`+finishedV2ReleaseIDsSQL+`)`, subject, excludeAttemptID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var encoded, target string
		if err := rows.Scan(&encoded, &target); err != nil {
			return err
		}
		if target == sessionID || target == runID {
			return engine.ErrAttemptLocked
		}
		var refs []ControllerReference
		if json.Unmarshal([]byte(encoded), &refs) != nil || len(refs) == 0 {
			return engine.ErrAttemptLocked
		}
		for _, ref := range refs {
			if (ref.BindingID == "" && ref.ExpectedControllerID == "") || ref.ExpectedControllerID == controllerID || (credentialID != "" && ref.BindingID == credentialID) {
				return engine.ErrAttemptLocked
			}
		}
	}
	return rows.Err()
}

// BeginInteractionAttempt atomically admits a v2 interaction resolution attempt
// in a single BEGIN IMMEDIATE transaction across T1 and T2 attempt tables.
// No response body, secret value, or secret digest is ever written to SQLite.
func (r EngineRepository) BeginInteractionAttempt(ctx context.Context, c engine.InteractionAttempt) (engine.InteractionAttempt, bool, error) {
	if strings.TrimSpace(c.SubjectID) == "" ||
		strings.TrimSpace(c.SessionID) == "" ||
		strings.TrimSpace(c.ClientAttemptID) == "" ||
		strings.TrimSpace(c.AttemptID) == "" ||
		strings.TrimSpace(c.RunID) == "" ||
		strings.TrimSpace(c.InteractionID) == "" ||
		strings.TrimSpace(c.InteractionKind) == "" ||
		strings.TrimSpace(c.IdempotencyKey) == "" ||
		strings.TrimSpace(c.ControllerID) == "" ||
		c.ControllerGen == 0 ||
		c.ExpectedInteractionRev == 0 ||
		c.ExpectedRunRev == 0 {
		return engine.InteractionAttempt{}, false, engine.ErrInvalid
	}
	tx, err := r.store.writer.Conn(ctx)
	if err != nil {
		return engine.InteractionAttempt{}, false, err
	}
	defer tx.Close()
	if _, err = tx.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return engine.InteractionAttempt{}, false, err
	}
	defer tx.ExecContext(context.Background(), "ROLLBACK")

	existing, found, err := findInteractionAttemptByClientIDTx(ctx, tx, c.SubjectID, c.SessionID, c.ClientAttemptID)
	if err != nil {
		return engine.InteractionAttempt{}, false, err
	}
	if found {
		if existing.RunID != c.RunID ||
			existing.InteractionID != c.InteractionID ||
			existing.InteractionKind != c.InteractionKind ||
			existing.ContainsProtectedInput != c.ContainsProtectedInput {
			return engine.InteractionAttempt{}, false, engine.ErrConflict
		}
		return existing, false, nil
	}

	var removing int
	var boundRun, boundCredential, workspaceID, providerWorkspace, expectedController, generation string
	err = tx.QueryRowContext(ctx, `SELECT b.run_id,b.controller_binding_id,b.workspace_id,w.provider_workspace_id,c.expected_controller_id,m.generation,m.removing
 FROM primary_session_bindings b JOIN workspace_attachments w USING(subject_id,workspace_id)
 JOIN controller_binding_references c ON c.binding_id=b.controller_binding_id AND c.subject_id=b.subject_id
 JOIN controller_credential_metadata m ON m.binding_id=c.binding_id WHERE b.subject_id=? AND b.session_id=?`, c.SubjectID, c.SessionID).Scan(&boundRun, &boundCredential, &workspaceID, &providerWorkspace, &expectedController, &generation, &removing)
	if err != nil || removing != 0 || boundRun != c.RunID || boundCredential != c.CredentialID || workspaceID != c.WorkspaceID || providerWorkspace != c.ProviderWorkspaceID || expectedController != c.ControllerID || generation != strconv.FormatUint(c.ControllerGen, 10) {
		return engine.InteractionAttempt{}, false, engine.ErrConflict
	}

	var closedCount int
	if err := tx.QueryRowContext(ctx, `SELECT
(SELECT COUNT(*) FROM engine_snapshots WHERE subject_id=? AND session_id=? AND closed_at IS NOT NULL) +
(SELECT COUNT(*) FROM session_close_attempts WHERE subject_id=? AND session_id=? AND outcome_status='confirmed' AND operation_kind='CloseRun')`,
		c.SubjectID, c.SessionID, c.SubjectID, c.SessionID).Scan(&closedCount); err != nil {
		return engine.InteractionAttempt{}, false, err
	}
	if closedCount > 0 {
		return engine.InteractionAttempt{}, false, engine.ErrConflict
	}

	if err := checkCrossMutationLocksTx(ctx, tx, c.SubjectID, c.SessionID, c.RunID, c.ControllerID, c.CredentialID, ""); err != nil {
		return engine.InteractionAttempt{}, false, err
	}

	now := time.Now().UTC()
	nowRaw := timestamp(now)
	deadlineRaw := timestamp(now.Add(20 * time.Second))
	c.State = "pending"
	if c.Substate == "" {
		c.Substate = "none"
	}
	c.CreatedAt = now
	c.UpdatedAt = now
	decorateInteractionFlags(&c)

	refsJSON, err := json.Marshal([]ControllerReference{{
		Role: "source", BindingID: c.CredentialID, ExpectedControllerID: c.ControllerID,
	}})
	if err != nil {
		return engine.InteractionAttempt{}, false, err
	}
	routeJSON, err := encodeInteractionMeta(c)
	if err != nil {
		return engine.InteractionAttempt{}, false, err
	}
	fenceHash := interactionFenceSHA256(c)

	if _, err := tx.ExecContext(ctx, `INSERT INTO provider_operation_attempts(operation_id,subject_id,operation_kind,state,request_sha256,replay_available,controller_references,created_at)
VALUES(?,?,?,?,?,0,?,?)`,
		c.AttemptID, c.SubjectID, resolveInteractionV2Kind, mapInteractionDBState(c.State), fenceHash, string(refsJSON), nowRaw); err != nil {
		return engine.InteractionAttempt{}, false, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO mutation_attempt_details(operation_id,target_ref,deadline_at,reconciliation_route,outcome_ref)
VALUES(?,?,?,?,?)`,
		c.AttemptID, c.RunID, deadlineRaw, "v2_interaction_lookup", c.ReceiptID); err != nil {
		return engine.InteractionAttempt{}, false, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO v2_interaction_attempt_details(operation_id,subject_id,session_id,client_attempt_id,idempotency_key,metadata_json,updated_at) VALUES(?,?,?,?,?,?,?)`, c.AttemptID, c.SubjectID, c.SessionID, c.ClientAttemptID, c.IdempotencyKey, routeJSON, nowRaw); err != nil {
		return engine.InteractionAttempt{}, false, err
	}
	if _, err := tx.ExecContext(ctx, "COMMIT"); err != nil {
		return engine.InteractionAttempt{}, false, err
	}
	return c, true, nil
}

func readInteractionAttemptTx(ctx context.Context, q rowQuerier, subject, sessionID, attemptID string) (engine.InteractionAttempt, error) {
	var opID, subj, dbState, replayKey, createdRaw, updatedRaw, routeJSON, outcomeRef string
	err := q.QueryRowContext(ctx, selectInteractionAttemptSQL+` WHERE a.subject_id=? AND a.operation_id=? AND a.operation_kind=?`,
		subject, attemptID, resolveInteractionV2Kind).Scan(&opID, &subj, &dbState, &replayKey, &createdRaw, &updatedRaw, &routeJSON, &outcomeRef)
	if errors.Is(err, sql.ErrNoRows) {
		return engine.InteractionAttempt{}, engine.ErrNotFound
	}
	if err != nil {
		return engine.InteractionAttempt{}, err
	}
	item, err := decodeInteractionRow(opID, subj, dbState, replayKey, createdRaw, updatedRaw, routeJSON, outcomeRef)
	if err != nil {
		return engine.InteractionAttempt{}, err
	}
	if sessionID != "" && item.SessionID != sessionID {
		return engine.InteractionAttempt{}, engine.ErrNotFound
	}
	return item, nil
}

func (r EngineRepository) GetInteractionAttempt(ctx context.Context, subject, sessionID, attemptID string) (engine.InteractionAttempt, error) {
	return readInteractionAttemptTx(ctx, r.store.reader, subject, sessionID, attemptID)
}

func (r EngineRepository) GetInteractionAttemptByClientID(ctx context.Context, subject, sessionID, clientAttemptID string) (engine.InteractionAttempt, error) {
	item, found, err := findInteractionAttemptByClientIDTx(ctx, r.store.reader, subject, sessionID, clientAttemptID)
	if err != nil {
		return engine.InteractionAttempt{}, err
	}
	if !found {
		return engine.InteractionAttempt{}, engine.ErrNotFound
	}
	return item, nil
}

func (r EngineRepository) ListSessionInteractionAttempts(ctx context.Context, subject, sessionID string) ([]engine.InteractionAttempt, error) {
	rows, err := r.store.reader.QueryContext(ctx, selectInteractionAttemptSQL+` WHERE a.subject_id=? AND a.operation_kind=? AND d.session_id=? AND (a.state IN ('pending','outcome_unknown') OR a.operation_id IN (SELECT x.operation_id FROM v2_interaction_attempt_details x JOIN provider_operation_attempts p USING(operation_id) WHERE x.subject_id=? AND x.session_id=? AND p.state='resolved' ORDER BY p.created_at DESC LIMIT 256)) ORDER BY a.created_at DESC LIMIT 513`, subject, resolveInteractionV2Kind, sessionID, subject, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []engine.InteractionAttempt
	for rows.Next() {
		var opID, subj, dbState, replayKey, createdRaw, updatedRaw, routeJSON, outcomeRef string
		if err := rows.Scan(&opID, &subj, &dbState, &replayKey, &createdRaw, &updatedRaw, &routeJSON, &outcomeRef); err != nil {
			return nil, err
		}
		item, err := decodeInteractionRow(opID, subj, dbState, replayKey, createdRaw, updatedRaw, routeJSON, outcomeRef)
		if err != nil {
			return nil, err
		}
		if item.SessionID == sessionID {
			out = append(out, item)
			if len(out) > 512 {
				return nil, engine.ErrProviderBlocked
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func (r EngineRepository) UpdateInteractionAttemptOutcome(ctx context.Context, updated engine.InteractionAttempt) (engine.InteractionAttempt, error) {
	tx, err := r.store.writer.Conn(ctx)
	if err != nil {
		return engine.InteractionAttempt{}, err
	}
	defer tx.Close()
	if _, err = tx.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return engine.InteractionAttempt{}, err
	}
	defer tx.ExecContext(context.Background(), "ROLLBACK")

	current, err := readInteractionAttemptTx(ctx, tx, updated.SubjectID, updated.SessionID, updated.AttemptID)
	if err != nil {
		return engine.InteractionAttempt{}, err
	}
	if interactionFenceSHA256(updated) != interactionFenceSHA256(current) {
		return engine.InteractionAttempt{}, engine.ErrConflict
	}
	switch updated.State {
	case "pending", "unknown", "accepted", "refused", "resolved_elsewhere":
	default:
		return engine.InteractionAttempt{}, engine.ErrInvalid
	}
	switch updated.Substate {
	case "", "none", "retry_same_key", "reentry_required", "recovery_needed":
	default:
		return engine.InteractionAttempt{}, engine.ErrInvalid
	}
	if current.State == "accepted" || current.State == "refused" || current.State == "resolved_elsewhere" {
		return current, nil
	}
	if current.HadUnknown {
		updated.HadUnknown = true
	}
	now := time.Now().UTC()
	updated.CreatedAt = current.CreatedAt
	updated.UpdatedAt = now
	decorateInteractionFlags(&updated)

	routeJSON, err := encodeInteractionMeta(updated)
	if err != nil {
		return engine.InteractionAttempt{}, err
	}
	if interactionFenceSHA256(updated) != interactionFenceSHA256(current) {
		return engine.InteractionAttempt{}, engine.ErrConflict
	}
	dbState := mapInteractionDBState(updated.State)
	nowRaw := timestamp(now)

	if _, err := tx.ExecContext(ctx, `UPDATE provider_operation_attempts SET state=? WHERE operation_id=? AND subject_id=?`,
		dbState, updated.AttemptID, updated.SubjectID); err != nil {
		return engine.InteractionAttempt{}, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE mutation_attempt_details SET outcome_ref=? WHERE operation_id=?`,
		updated.ReceiptID, updated.AttemptID); err != nil {
		return engine.InteractionAttempt{}, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE v2_interaction_attempt_details SET metadata_json=?,updated_at=? WHERE operation_id=?`, routeJSON, nowRaw, updated.AttemptID); err != nil {
		return engine.InteractionAttempt{}, err
	}
	if _, err := tx.ExecContext(ctx, "COMMIT"); err != nil {
		return engine.InteractionAttempt{}, err
	}
	return updated, nil
}

func (r EngineRepository) ClaimInteractionRetry(ctx context.Context, subject, sessionID, attemptID string, allowProtectedReentry bool) (engine.InteractionAttempt, error) {
	tx, err := r.store.writer.Conn(ctx)
	if err != nil {
		return engine.InteractionAttempt{}, err
	}
	defer tx.Close()
	if _, err = tx.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return engine.InteractionAttempt{}, err
	}
	defer tx.ExecContext(context.Background(), "ROLLBACK")

	current, err := readInteractionAttemptTx(ctx, tx, subject, sessionID, attemptID)
	if err != nil {
		return engine.InteractionAttempt{}, err
	}
	if current.State != "unknown" || (current.LookupProof != "absent" && current.LookupProof != "not_accepted_retryable") {
		return engine.InteractionAttempt{}, engine.ErrConflict
	}
	if current.ContainsProtectedInput {
		if !allowProtectedReentry || (current.Substate != "reentry_required" && current.LookupProof != "absent" && current.LookupProof != "not_accepted_retryable") {
			return engine.InteractionAttempt{}, engine.ErrConflict
		}
	} else {
		if current.RetryUsed || (current.Substate != "retry_same_key" && current.LookupProof != "absent" && current.LookupProof != "not_accepted_retryable") {
			return engine.InteractionAttempt{}, engine.ErrConflict
		}
	}

	if err := checkCrossMutationLocksTx(ctx, tx, subject, sessionID, current.RunID, current.ControllerID, current.CredentialID, current.AttemptID); err != nil {
		return engine.InteractionAttempt{}, err
	}

	now := time.Now().UTC()
	nowRaw := timestamp(now)
	current.State = "pending"
	current.Substate = "none"
	current.RetryUsed = true
	current.LookupProof = ""
	current.UpdatedAt = now
	decorateInteractionFlags(&current)

	routeJSON, err := encodeInteractionMeta(current)
	if err != nil {
		return engine.InteractionAttempt{}, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE provider_operation_attempts SET state='pending' WHERE operation_id=? AND subject_id=?`,
		current.AttemptID, subject); err != nil {
		return engine.InteractionAttempt{}, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE v2_interaction_attempt_details SET metadata_json=?,updated_at=? WHERE operation_id=?`,
		routeJSON, nowRaw, current.AttemptID); err != nil {
		return engine.InteractionAttempt{}, err
	}
	if _, err := tx.ExecContext(ctx, "COMMIT"); err != nil {
		return engine.InteractionAttempt{}, err
	}
	return current, nil
}
