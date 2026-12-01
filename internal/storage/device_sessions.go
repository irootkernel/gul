package storage

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/rootkernel/gul/internal/auth"
)

func (r AuthRepository) LookupSessionIdentity(ctx context.Context, digest string) (auth.SessionIdentity, error) {
	var id auth.SessionIdentity
	err := r.store.reader.QueryRowContext(ctx, "SELECT session_id,principal_ref FROM web_sessions WHERE token_sha256=?", digest).
		Scan(&id.SessionID, &id.PrincipalRef)
	return id, sessionLookupError(err)
}

func (r AuthRepository) LookupDeviceSession(ctx context.Context, subject, sessionID string) (auth.SessionIdentity, error) {
	var id auth.SessionIdentity
	err := r.store.reader.QueryRowContext(ctx, "SELECT session_id,principal_ref FROM web_sessions WHERE subject_id=? AND session_id=?", subject, sessionID).
		Scan(&id.SessionID, &id.PrincipalRef)
	return id, sessionLookupError(err)
}

const deviceAuditHistoryLimit = 100

func (r AuthRepository) ListDeviceSessions(ctx context.Context, subject string, now time.Time) ([]auth.DeviceSession, error) {
	const columns = "session_id,device_label,origin,created_at,expires_at,ended_at,end_reason"
	at := timestamp(now)
	rows, err := r.store.reader.QueryContext(ctx, `WITH recent_ended AS (
  SELECT `+columns+`,0 AS active FROM web_sessions WHERE subject_id=? AND NOT (`+activeSession+`)
  ORDER BY COALESCE(ended_at,revoked_at,expires_at) DESC,session_id LIMIT ?
), audit AS (
  SELECT `+columns+`,1 AS active FROM web_sessions WHERE subject_id=? AND `+activeSession+`
  UNION ALL SELECT `+columns+`,active FROM recent_ended
)
SELECT session_id,COALESCE(device_label,''),COALESCE(origin,''),created_at,expires_at,ended_at,COALESCE(end_reason,''),active
FROM audit ORDER BY created_at DESC,session_id`, subject, at, deviceAuditHistoryLimit, subject, at)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var sessions []auth.DeviceSession
	for rows.Next() {
		var session auth.DeviceSession
		var created, expiry, ended sql.NullString
		if err := rows.Scan(&session.SessionID, &session.Device.Label, &session.Device.Origin, &created,
			&expiry, &ended, &session.EndReason, &session.Active); err != nil {
			return nil, err
		}
		if err := errors.Join(parseSessionTime(created, &session.CreatedAt), parseSessionTime(expiry, &session.ExpiresAt),
			parseSessionTime(ended, &session.EndedAt)); err != nil {
			return nil, err
		}
		sessions = append(sessions, session)
	}
	return sessions, rows.Err()
}

func (r AuthRepository) GrantStepUp(ctx context.Context, id string, at, until time.Time) error {
	result, err := r.store.writer.ExecContext(ctx, "UPDATE web_sessions SET step_up_at=?,step_up_until=? WHERE session_id=? AND "+activeSession,
		timestamp(at), timestamp(until), id, timestamp(at))
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err == nil && count != 1 {
		return auth.ErrInvalidSession
	}
	return err
}

func (r AuthRepository) EndSession(ctx context.Context, id auth.SessionIdentity, actor string, reason auth.EndReason, now time.Time) error {
	tx, err := r.store.writer.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	at := timestamp(now)
	if actor != "" {
		var allowed int
		err := tx.QueryRowContext(ctx, "SELECT 1 FROM web_sessions WHERE session_id=? AND "+activeSession, actor, at).Scan(&allowed)
		if err := sessionLookupError(err); err != nil {
			return err
		}
	}
	// A late sweep records when the principal actually expired.
	result, err := tx.ExecContext(ctx, `UPDATE web_sessions
SET ended_at=CASE WHEN expires_at<=? THEN expires_at ELSE ? END,
revoked_at=CASE WHEN expires_at<=? THEN expires_at ELSE ? END,
end_reason=CASE WHEN expires_at<=? THEN 'expired' ELSE ? END,step_up_at=NULL,step_up_until=NULL
WHERE session_id=? AND principal_ref=? AND revoked_at IS NULL AND ended_at IS NULL`, at, at, at, at, at, reason, id.SessionID, id.PrincipalRef)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil || count == 0 {
		return err // The target previously ended.
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM push_subscriptions WHERE session_digest=(SELECT token_sha256 FROM web_sessions WHERE session_id=?)", id.SessionID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE principal_cleanup_jobs
SET status='pending',next_attempt_at=CASE WHEN cleanup_mode='lease' THEN lease_until ELSE ? END
WHERE principal_ref=? AND status='tracked'`, at, id.PrincipalRef); err != nil {
		return err
	}
	return tx.Commit()
}

func (r AuthRepository) ExpiredSessions(ctx context.Context, now time.Time, limit int) ([]auth.SessionIdentity, error) {
	rows, err := r.store.reader.QueryContext(ctx, `SELECT session_id,principal_ref FROM web_sessions
WHERE revoked_at IS NULL AND ended_at IS NULL AND expires_at<=? ORDER BY expires_at,session_id LIMIT ?`, timestamp(now), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []auth.SessionIdentity
	for rows.Next() {
		var id auth.SessionIdentity
		if err := rows.Scan(&id.SessionID, &id.PrincipalRef); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
