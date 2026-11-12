package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	engine "github.com/rootkernel/gul/internal/engine"
)

var ErrMutationConflict = engine.ErrAttemptConflict

// MutationAttempt extends the common non-secret attempt with its recovery
// route. OutcomeRef is a validated provider identity, never history authority.
type MutationAttempt = engine.MutationAttempt

type mutationQuerier interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func readMutation(ctx context.Context, q mutationQuerier, id string) (MutationAttempt, error) {
	var a MutationAttempt
	var replay, writerRevision, writerGeneration, writerRunRevision, interruptTurn, interruptRevision, interruptHead sql.NullString
	var writerFinished sql.NullBool
	var interruptFinished sql.NullBool
	var refs, created, deadline string
	err := q.QueryRowContext(ctx, `SELECT p.subject_id,p.operation_kind,p.request_sha256,p.replay_key,p.replay_available,
p.controller_references,p.state,p.created_at,d.target_ref,d.deadline_at,d.reconciliation_route,d.outcome_ref,
w.writer_revision_before,w.writer_generation_before,vw.run_revision_before,w.dispatch_finished,i.turn_id,i.run_revision_before,i.head_before,i.dispatch_finished
FROM provider_operation_attempts p JOIN mutation_attempt_details d ON d.operation_id=p.operation_id
LEFT JOIN writer_attempt_details w ON w.operation_id=p.operation_id
LEFT JOIN v2_writer_attempt_details vw ON vw.operation_id=p.operation_id
LEFT JOIN interrupt_attempt_details i ON i.operation_id=p.operation_id WHERE p.operation_id=?`, id).
		Scan(&a.SubjectID, &a.Kind, &a.RequestSHA256, &replay, &a.ReplayAvailable, &refs, &a.State, &created,
			&a.TargetRef, &deadline, &a.ReconciliationRoute, &a.OutcomeRef, &writerRevision, &writerGeneration, &writerRunRevision, &writerFinished,
			&interruptTurn, &interruptRevision, &interruptHead, &interruptFinished)
	if err != nil {
		return MutationAttempt{}, err
	}
	a.OperationID, a.ReplayKey = id, replay.String
	if err := json.Unmarshal([]byte(refs), &a.ControllerReferences); err != nil {
		return MutationAttempt{}, err
	}
	a.CreatedAt, err = time.Parse(time.RFC3339Nano, created)
	if err != nil {
		return MutationAttempt{}, err
	}
	a.DeadlineAt, err = time.Parse(time.RFC3339Nano, deadline)
	if err != nil {
		return MutationAttempt{}, err
	}
	if writerRevision.Valid {
		a.WriterRevisionBefore, err = strconv.ParseUint(writerRevision.String, 10, 64)
		if err != nil {
			return MutationAttempt{}, err
		}
	}
	if writerGeneration.Valid {
		a.WriterGenerationBefore, err = strconv.ParseUint(writerGeneration.String, 10, 64)
		if err != nil {
			return MutationAttempt{}, err
		}
	}
	if writerRunRevision.Valid {
		a.WriterRunRevisionBefore, err = strconv.ParseUint(writerRunRevision.String, 10, 64)
		if err != nil {
			return MutationAttempt{}, err
		}
	}
	a.WriterDispatchFinished = writerFinished.Bool
	if interruptRevision.Valid {
		a.InterruptRevisionBefore, err = strconv.ParseUint(interruptRevision.String, 10, 64)
	}
	a.InterruptTurnID, a.InterruptHeadBefore, a.InterruptDispatchFinished = interruptTurn.String, interruptHead.String, interruptFinished.Bool
	return a, err
}

func (r AttemptRepository) Mutation(ctx context.Context, id string) (MutationAttempt, error) {
	a, err := readMutation(ctx, r.store.reader, id)
	if errors.Is(err, sql.ErrNoRows) {
		return MutationAttempt{}, engine.ErrAttemptNotFound
	}
	return a, err
}

// BeginMutation serializes same-key browser retries and overlapping unknown
// Controller effects before any provider call. No transaction spans file or RPC I/O.
func (r AttemptRepository) BeginMutation(ctx context.Context, candidate MutationAttempt) (MutationAttempt, bool, error) {
	if err := validateAttempt(candidate.OperationAttempt); err != nil || candidate.TargetRef == "" || len(candidate.TargetRef) > 256 ||
		candidate.DeadlineAt.IsZero() || !candidate.DeadlineAt.After(candidate.CreatedAt) || candidate.ReconciliationRoute == "" || candidate.OutcomeRef != "" ||
		len(candidate.ControllerReferences) == 0 {
		return MutationAttempt{}, false, ErrMutationConflict
	}
	writerAttempt := candidate.Kind == "AcquireWriter" || candidate.Kind == "ReleaseWriter"
	if writerAttempt && candidate.WriterRevisionBefore == 0 || candidate.WriterDispatchFinished || !writerAttempt && (candidate.WriterRevisionBefore != 0 || candidate.WriterGenerationBefore != 0 || candidate.WriterRunRevisionBefore != 0) {
		return MutationAttempt{}, false, ErrMutationConflict
	}
	interruptAttempt := candidate.Kind == "InterruptTurn"
	if interruptAttempt && (candidate.InterruptTurnID == "" || len(candidate.InterruptTurnID) > 256 || candidate.InterruptRevisionBefore == 0 || candidate.InterruptHeadBefore != strconv.FormatUint(candidate.InterruptRevisionBefore, 10) || candidate.InterruptDispatchFinished) ||
		!interruptAttempt && (candidate.InterruptTurnID != "" || candidate.InterruptRevisionBefore != 0 || candidate.InterruptHeadBefore != "" || candidate.InterruptDispatchFinished) {
		return MutationAttempt{}, false, ErrMutationConflict
	}
	conn, err := r.store.writer.Conn(ctx)
	if err != nil {
		return MutationAttempt{}, false, err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return MutationAttempt{}, false, err
	}
	defer conn.ExecContext(context.Background(), "ROLLBACK")
	for _, reference := range candidate.ControllerReferences {
		var removing int
		if err := conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM controller_credential_metadata m JOIN controller_binding_references b USING(binding_id) WHERE m.binding_id=? AND b.subject_id=? AND m.removing=1`, reference.BindingID, candidate.SubjectID).Scan(&removing); err != nil {
			return MutationAttempt{}, false, err
		}
		if removing != 0 {
			return MutationAttempt{}, false, ErrMutationConflict
		}
	}
	if candidate.WriterRunRevisionBefore != 0 {
		if candidate.Kind != "ReleaseWriter" || len(candidate.ControllerReferences) != 1 {
			return MutationAttempt{}, false, ErrMutationConflict
		}
		var count int
		ref := candidate.ControllerReferences[0]
		if err := conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM primary_session_bindings WHERE subject_id=? AND run_id=? AND controller_binding_id=?`, candidate.SubjectID, candidate.TargetRef, ref.BindingID).Scan(&count); err != nil || count != 1 {
			return MutationAttempt{}, false, ErrMutationConflict
		}
	}
	old, err := readMutation(ctx, conn, candidate.OperationID)
	if err == nil {
		if old.SubjectID != candidate.SubjectID || old.Kind != candidate.Kind || old.RequestSHA256 != candidate.RequestSHA256 ||
			old.TargetRef != candidate.TargetRef || old.ReconciliationRoute != candidate.ReconciliationRoute {
			return MutationAttempt{}, false, ErrMutationConflict
		}
		return old, false, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return MutationAttempt{}, false, err
	}
	rows, err := conn.QueryContext(ctx, `SELECT controller_references FROM provider_operation_attempts WHERE subject_id=? AND state IN ('pending','outcome_unknown') AND operation_id NOT IN (`+mappedLegacySubmitOperationsSQL+`) AND (? OR operation_id NOT IN (`+finishedV2ReleaseIDsSQL+`))`, candidate.SubjectID, writerAttempt)
	if err != nil {
		return MutationAttempt{}, false, err
	}
	conflict := false
	for rows.Next() {
		var encoded string
		if err = rows.Scan(&encoded); err != nil {
			break
		}
		var refs []ControllerReference
		if json.Unmarshal([]byte(encoded), &refs) != nil || len(refs) == 0 {
			conflict = true
			break
		}
		for _, existing := range refs {
			for _, proposed := range candidate.ControllerReferences {
				if existing.ExpectedControllerID == proposed.ExpectedControllerID ||
					existing.BindingID != "" && existing.BindingID == proposed.BindingID {
					conflict = true
				}
			}
		}
		if conflict {
			break
		}
	}
	if err == nil {
		err = rows.Err()
	}
	rows.Close()
	if err != nil {
		return MutationAttempt{}, false, err
	}
	if !conflict {
		var openModern int
		if err := conn.QueryRowContext(ctx, `SELECT
(SELECT COUNT(*) FROM session_submit_locks l JOIN submit_attempt_details d USING(subject_id,session_id,attempt_id) JOIN primary_session_bindings b USING(subject_id,session_id) WHERE l.subject_id=? AND (l.session_id=? OR b.run_id=? OR d.run_id=?)) +
(SELECT COUNT(*) FROM submit_attempts a LEFT JOIN submit_attempt_details d USING(subject_id,session_id,attempt_id) LEFT JOIN primary_session_bindings b USING(subject_id,session_id) WHERE a.subject_id=? AND (a.state IN ('pending','unknown','manual') OR d.substate IN ('retry_same_key','not_accepted_retryable','recovery_needed')) AND (a.session_id=? OR d.run_id=? OR b.run_id=?)) +
(SELECT COUNT(*) FROM session_close_attempts c LEFT JOIN primary_session_bindings b USING(subject_id,session_id) WHERE c.subject_id=? AND (c.dispatch_finished=0 OR c.outcome_status IN ('in_progress','recovery_required','outcome_unknown')) AND (c.session_id=? OR b.run_id=?))`,
			candidate.SubjectID, candidate.TargetRef, candidate.TargetRef, candidate.TargetRef,
			candidate.SubjectID, candidate.TargetRef, candidate.TargetRef, candidate.TargetRef,
			candidate.SubjectID, candidate.TargetRef, candidate.TargetRef).Scan(&openModern); err != nil {
			return MutationAttempt{}, false, err
		}
		if openModern > 0 {
			conflict = true
		}
	}
	if !conflict {
		for _, proposed := range candidate.ControllerReferences {
			var openCtrl int
			if err := conn.QueryRowContext(ctx, `SELECT
(SELECT COUNT(*) FROM submit_attempts a JOIN primary_session_bindings b USING(subject_id,session_id) WHERE a.subject_id=? AND a.state='manual' AND b.controller_binding_id=?) +
(SELECT COUNT(*) FROM submit_attempt_details d JOIN submit_attempts a USING(subject_id,session_id,attempt_id)
WHERE d.subject_id=? AND (a.state IN ('pending','unknown','manual') OR d.substate IN ('retry_same_key','not_accepted_retryable','recovery_needed') OR EXISTS (SELECT 1 FROM session_submit_locks l WHERE l.subject_id=d.subject_id AND l.session_id=d.session_id AND l.attempt_id=d.attempt_id)) AND (d.controller_id=? OR (? <> '' AND d.credential_id=?))) +
(SELECT COUNT(*) FROM creation_attempt_details d JOIN creation_attempts a USING(subject_id,client_attempt_id)
WHERE d.subject_id=? AND (a.state IN ('pending','unknown') OR d.substate IN ('retry_same_key','not_accepted_retryable','recovery_needed')) AND (d.controller_id=? OR (? <> '' AND d.credential_id=?))) +
(SELECT COUNT(*) FROM session_close_attempts c LEFT JOIN primary_session_bindings b USING(subject_id,session_id) LEFT JOIN session_close_operations o USING(subject_id,session_id) LEFT JOIN provider_operation_attempts p ON p.operation_id=c.attempt_id
WHERE c.subject_id=? AND (c.dispatch_finished=0 OR c.outcome_status IN ('in_progress','recovery_required','outcome_unknown')) AND (
	(? <> '' AND (b.controller_binding_id=? OR o.controller_binding_id=?))
	OR EXISTS (SELECT 1 FROM json_each(CASE WHEN json_valid(p.controller_references) THEN p.controller_references ELSE '[]' END) j
		WHERE json_extract(j.value,'$.ExpectedControllerID')=? OR (? <> '' AND json_extract(j.value,'$.BindingID')=?))
))`,
				candidate.SubjectID, proposed.BindingID,
				candidate.SubjectID, proposed.ExpectedControllerID, proposed.BindingID, proposed.BindingID,
				candidate.SubjectID, proposed.ExpectedControllerID, proposed.BindingID, proposed.BindingID,
				candidate.SubjectID, proposed.BindingID, proposed.BindingID, proposed.BindingID, proposed.ExpectedControllerID, proposed.BindingID, proposed.BindingID).Scan(&openCtrl); err != nil {
				return MutationAttempt{}, false, err
			}
			if openCtrl > 0 {
				conflict = true
				break
			}
		}
	}
	if conflict {
		return MutationAttempt{}, false, ErrMutationConflict
	}
	refs, err := json.Marshal(candidate.ControllerReferences)
	if err != nil {
		return MutationAttempt{}, false, err
	}
	_, err = conn.ExecContext(ctx, `INSERT INTO provider_operation_attempts
(operation_id,subject_id,operation_kind,request_sha256,replay_key,replay_available,controller_references,state,created_at)
VALUES (?,?,?,?,?,?,?,?,?)`, candidate.OperationID, candidate.SubjectID, candidate.Kind, candidate.RequestSHA256,
		nullIfEmpty(candidate.ReplayKey), candidate.ReplayAvailable, string(refs), candidate.State, timestamp(candidate.CreatedAt))
	if err != nil {
		return MutationAttempt{}, false, err
	}
	_, err = conn.ExecContext(ctx, `INSERT INTO mutation_attempt_details(operation_id,target_ref,deadline_at,reconciliation_route,outcome_ref)
VALUES (?,?,?,?,?)`, candidate.OperationID, candidate.TargetRef, timestamp(candidate.DeadlineAt), candidate.ReconciliationRoute, "")
	if err != nil {
		return MutationAttempt{}, false, err
	}
	if writerAttempt {
		_, err = conn.ExecContext(ctx, `INSERT INTO writer_attempt_details(operation_id,writer_revision_before,writer_generation_before)
VALUES (?,?,?)`, candidate.OperationID, strconv.FormatUint(candidate.WriterRevisionBefore, 10), strconv.FormatUint(candidate.WriterGenerationBefore, 10))
		if err != nil {
			return MutationAttempt{}, false, err
		}
	}
	if candidate.WriterRunRevisionBefore != 0 {
		if _, err = conn.ExecContext(ctx, `INSERT INTO v2_writer_attempt_details(operation_id,run_revision_before) VALUES (?,?)`, candidate.OperationID, strconv.FormatUint(candidate.WriterRunRevisionBefore, 10)); err != nil {
			return MutationAttempt{}, false, err
		}
	}
	if interruptAttempt {
		_, err = conn.ExecContext(ctx, `INSERT INTO interrupt_attempt_details(operation_id,turn_id,run_revision_before,head_before) VALUES (?,?,?,?)`,
			candidate.OperationID, candidate.InterruptTurnID, strconv.FormatUint(candidate.InterruptRevisionBefore, 10), candidate.InterruptHeadBefore)
		if err != nil {
			return MutationAttempt{}, false, err
		}
	}
	_, err = conn.ExecContext(ctx, "COMMIT")
	return candidate, err == nil, err
}

// ResolveMutation records an exact response or authoritative reconciliation.
// The coordinator must first remove any durable replay file.
func (r AttemptRepository) ResolveMutation(ctx context.Context, id, outcomeRef string) error {
	if id == "" || outcomeRef == "" || len(outcomeRef) > 256 {
		return ErrMutationConflict
	}
	conn, err := r.store.writer.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return err
	}
	defer conn.ExecContext(context.Background(), "ROLLBACK")
	old, err := readMutation(ctx, conn, id)
	if err != nil {
		return err
	}
	if old.State == "resolved" {
		if old.OutcomeRef != outcomeRef {
			return ErrMutationConflict
		}
		return nil
	}
	if _, err := conn.ExecContext(ctx, `UPDATE mutation_attempt_details SET outcome_ref=? WHERE operation_id=?`, outcomeRef, id); err != nil {
		return err
	}
	if _, err := conn.ExecContext(ctx, `UPDATE provider_operation_attempts SET state='resolved', replay_key=NULL,replay_available=0 WHERE operation_id=?`, id); err != nil {
		return err
	}
	_, err = conn.ExecContext(ctx, "COMMIT")
	return err
}

func (r AttemptRepository) Replayable(ctx context.Context) ([]MutationAttempt, error) {
	rows, err := r.store.reader.QueryContext(ctx, `SELECT operation_id FROM provider_operation_attempts WHERE replay_available=1 ORDER BY created_at,operation_id`)
	if err != nil {
		return nil, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	var attempts []MutationAttempt
	for _, id := range ids {
		a, err := r.Mutation(ctx, id)
		if err != nil {
			return nil, err
		}
		attempts = append(attempts, a)
	}
	return attempts, nil
}
