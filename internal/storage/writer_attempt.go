package storage

import (
	"context"
	"errors"
)

type WriterAttemptRepository struct{ store *Store }

func (s *Store) WriterAttempts() WriterAttemptRepository { return WriterAttemptRepository{s} }

func (r WriterAttemptRepository) FinishWriter(ctx context.Context, id, outcome string) error {
	if id == "" || len(outcome) > 256 {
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
	a, err := readMutation(ctx, conn, id)
	if err != nil || a.Kind != "AcquireWriter" && a.Kind != "ReleaseWriter" {
		return errors.Join(err, ErrMutationConflict)
	}
	if a.WriterRunRevisionBefore != 0 && outcome != "" {
		if len(a.ControllerReferences) != 1 {
			return ErrMutationConflict
		}
		var count int
		if err := conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM primary_session_bindings WHERE subject_id=? AND run_id=? AND controller_binding_id=?`, a.SubjectID, a.TargetRef, a.ControllerReferences[0].BindingID).Scan(&count); err != nil || count != 1 {
			return ErrMutationConflict
		}
	}
	state := "outcome_unknown"
	if outcome != "" {
		state = "resolved"
	}
	if a.State == "resolved" && (state != "resolved" || a.OutcomeRef != outcome) {
		return ErrMutationConflict
	}
	if _, err := conn.ExecContext(ctx, `UPDATE provider_operation_attempts SET state=? WHERE operation_id=?`, state, id); err != nil {
		return err
	}
	if _, err := conn.ExecContext(ctx, `UPDATE mutation_attempt_details SET outcome_ref=? WHERE operation_id=?`, outcome, id); err != nil {
		return err
	}
	result, err := conn.ExecContext(ctx, `UPDATE writer_attempt_details SET dispatch_finished=1 WHERE operation_id=?`, id)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		return errors.Join(err, ErrMutationConflict)
	}
	_, err = conn.ExecContext(ctx, "COMMIT")
	return err
}
