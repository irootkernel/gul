package storage

import (
	"context"
	"time"

	"github.com/rootkernel/gul/internal/auth"
)

func (r AuthRepository) BeginPrincipalOpen(ctx context.Context, ref string, target auth.CleanupTarget, mode auth.CleanupMode, now, leaseUntil time.Time) (int64, error) {
	result, err := r.store.writer.ExecContext(ctx, `INSERT INTO principal_cleanup_jobs
(principal_ref,tool_id,endpoint_id,pin_id,instance_id,cleanup_mode,lease_until)
SELECT principal_ref,?,?,?,?,?,? FROM web_sessions WHERE principal_ref=? AND `+activeSession,
		target.ToolID, target.EndpointID, target.PinID, target.InstanceID, mode, nullableTimestamp(leaseUntil), ref, timestamp(now))
	if err != nil {
		return 0, err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return 0, err
	}
	if count != 1 {
		return 0, auth.ErrInvalidSession
	}
	return result.LastInsertId()
}

func (r AuthRepository) FinishPrincipalOpen(ctx context.Context, id int64, handle string) error {
	_, err := r.store.writer.ExecContext(ctx, `UPDATE principal_cleanup_jobs SET open_pending=0,handle_id=?,
cleanup_mode=CASE WHEN cleanup_mode='lease' AND ?<>'' THEN 'close' ELSE cleanup_mode END,
next_attempt_at=CASE WHEN status='pending' AND cleanup_mode='lease' AND ?<>'' THEN
(SELECT ended_at FROM web_sessions WHERE principal_ref=principal_cleanup_jobs.principal_ref) ELSE next_attempt_at END
WHERE job_id=? AND open_pending=1`, handle, handle, handle, id)
	return err
}

func (r AuthRepository) DuePrincipalCleanup(ctx context.Context, now time.Time, limit int) ([]auth.CleanupJob, error) {
	rows, err := r.store.reader.QueryContext(ctx, `SELECT j.job_id,j.principal_ref,j.tool_id,j.endpoint_id,j.pin_id,j.instance_id,j.cleanup_mode,j.handle_id,j.attempts
FROM principal_cleanup_jobs j WHERE j.status='pending' AND j.next_attempt_at<=?
AND NOT EXISTS (SELECT 1 FROM principal_cleanup_jobs o WHERE o.principal_ref=j.principal_ref AND o.open_pending=1)
AND (j.cleanup_mode<>'principal_end' OR j.job_id=(
SELECT min(p.job_id) FROM principal_cleanup_jobs p WHERE p.principal_ref=j.principal_ref AND p.tool_id=j.tool_id
AND p.endpoint_id=j.endpoint_id AND p.pin_id=j.pin_id AND p.instance_id=j.instance_id
AND p.status='pending' AND p.cleanup_mode='principal_end'))
ORDER BY j.next_attempt_at,j.job_id LIMIT ?`, timestamp(now), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var jobs []auth.CleanupJob
	for rows.Next() {
		var job auth.CleanupJob
		if err := rows.Scan(&job.ID, &job.PrincipalRef, &job.Target.ToolID, &job.Target.EndpointID, &job.Target.PinID,
			&job.Target.InstanceID, &job.Mode, &job.HandleID, &job.Attempts); err != nil {
			return nil, err
		}
		jobs = append(jobs, job)
	}
	return jobs, rows.Err()
}

func (r AuthRepository) RecordPrincipalCleanup(ctx context.Context, job auth.CleanupJob, now, next time.Time, failure, reason string) error {
	if job.Mode == auth.CleanupPrincipalEnd && failure == "" && reason == "" {
		return r.recordPrincipalEndAcknowledgement(ctx, job, now)
	}
	status := "done"
	switch {
	case reason != "":
		status = "abandoned"
	case failure != "":
		status = "pending"
	case job.Mode == auth.CleanupLease:
		reason = "tool_lease_expired"
	}
	target := job.Target
	_, err := r.store.writer.ExecContext(ctx, `UPDATE principal_cleanup_jobs
SET status=?,attempts=attempts+1,next_attempt_at=?,last_error=NULLIF(?,''),terminal_reason=NULLIF(?,'')
WHERE status='pending' AND (job_id=? OR (?='principal_end' AND cleanup_mode='principal_end' AND principal_ref=?
AND tool_id=? AND endpoint_id=? AND pin_id=? AND instance_id=?))`,
		status, nullableTimestamp(next), failure, reason, job.ID, job.Mode, job.PrincipalRef,
		target.ToolID, target.EndpointID, target.PinID, target.InstanceID)
	return err
}

func (r AuthRepository) recordPrincipalEndAcknowledgement(ctx context.Context, job auth.CleanupJob, now time.Time) error {
	// open_pending fences local work. An empty handle still means the tool
	// could finish the open after this acknowledgement. Wait out its lease.
	target := job.Target
	_, err := r.store.writer.ExecContext(ctx, `UPDATE principal_cleanup_jobs SET
status=CASE
  WHEN handle_id='' AND lease_until IS NULL THEN 'abandoned'
  WHEN handle_id='' AND lease_until>?1 THEN 'pending'
  ELSE 'done' END,
cleanup_mode=CASE WHEN handle_id='' AND lease_until>?1 THEN 'lease' ELSE cleanup_mode END,
next_attempt_at=CASE WHEN handle_id='' AND lease_until>?1 THEN lease_until END,
attempts=attempts+1,last_error=NULL,
terminal_reason=CASE
  WHEN handle_id='' AND lease_until IS NULL THEN 'unconfirmed_open_lease_unknown'
  WHEN handle_id='' AND lease_until<=?1 THEN 'tool_lease_expired' END
WHERE status='pending' AND cleanup_mode='principal_end' AND principal_ref=?2
AND tool_id=?3 AND endpoint_id=?4 AND pin_id=?5 AND instance_id=?6`,
		timestamp(now), job.PrincipalRef, target.ToolID, target.EndpointID, target.PinID, target.InstanceID)
	return err
}

// OwnsPrincipalHandle uses the confirmed-open rows for the exact verified
// producer instance. Ambiguous ownership fails closed.
func (r AuthRepository) OwnsPrincipalHandle(ctx context.Context, principal string, target auth.CleanupTarget, handle string) (bool, error) {
	var owner string
	var count int
	err := r.store.reader.QueryRowContext(ctx, `SELECT COALESCE(min(j.principal_ref),''),count(DISTINCT j.principal_ref)
FROM principal_cleanup_jobs j JOIN web_sessions s ON s.principal_ref=j.principal_ref
WHERE j.tool_id=? AND j.endpoint_id=? AND j.pin_id=? AND j.instance_id=? AND j.handle_id=?
AND j.open_pending=0 AND j.status='tracked' AND j.handle_id<>'' AND `+activeSession,
		target.ToolID, target.EndpointID, target.PinID, target.InstanceID, handle, timestamp(r.store.now())).Scan(&owner, &count)
	return err == nil && count == 1 && owner == principal, err
}

// ClosePrincipalHandle drops the confirmed handle for an acknowledged explicit
// close. Pending cleanup for other handles or principals stays available.
func (r AuthRepository) ClosePrincipalHandle(ctx context.Context, principal string, target auth.CleanupTarget, handle string) error {
	_, err := r.store.writer.ExecContext(ctx, `DELETE FROM principal_cleanup_jobs
WHERE principal_ref=? AND tool_id=? AND endpoint_id=? AND pin_id=? AND instance_id=?
AND handle_id=? AND open_pending=0 AND status='tracked'`,
		principal, target.ToolID, target.EndpointID, target.PinID, target.InstanceID, handle)
	return err
}
