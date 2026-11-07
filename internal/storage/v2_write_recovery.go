package storage

import (
	"context"
	"database/sql"
)

// Recovery retains frozen identities, replay material and submit locks. Only an
// explicit reconciliation may resolve an interrupted dispatch.
func recoverInterruptedV2Writes(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, statement := range []string{
		`UPDATE creation_attempt_details SET had_unknown=1
WHERE EXISTS (SELECT 1 FROM creation_attempts a
WHERE a.subject_id=creation_attempt_details.subject_id
AND a.client_attempt_id=creation_attempt_details.client_attempt_id AND a.state='pending')`,
		`UPDATE creation_attempts SET state='unknown' WHERE state='pending'`,
		`UPDATE submit_attempt_details SET had_unknown=1
WHERE EXISTS (SELECT 1 FROM submit_attempts a
WHERE a.attempt_id=submit_attempt_details.attempt_id AND a.state='pending')`,
		`UPDATE submit_attempts SET state='unknown' WHERE state='pending'
AND EXISTS (SELECT 1 FROM submit_attempt_details d WHERE d.attempt_id=submit_attempts.attempt_id)`,
	} {
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			return err
		}
	}
	return tx.Commit()
}
