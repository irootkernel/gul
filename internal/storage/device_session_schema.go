package storage

import "strings"

var deviceSessionColumns = []string{
	"session_id TEXT",
	"principal_ref TEXT",
	"device_label TEXT",
	"origin TEXT",
	"created_at TEXT",
	"step_up_at TEXT",
	"step_up_until TEXT",
	"ended_at TEXT",
	"end_reason TEXT",
}

var deviceSessionObjects = []string{
	`CREATE UNIQUE INDEX web_sessions_session_id ON web_sessions(session_id)`,
	`CREATE UNIQUE INDEX web_sessions_principal_ref ON web_sessions(principal_ref)`,
	`CREATE INDEX web_sessions_active_expiry ON web_sessions(expires_at,session_id)
WHERE revoked_at IS NULL AND ended_at IS NULL`,
	`CREATE TABLE principal_cleanup_jobs (
job_id INTEGER PRIMARY KEY,
principal_ref TEXT NOT NULL REFERENCES web_sessions(principal_ref) ON DELETE RESTRICT,
tool_id TEXT NOT NULL,
endpoint_id TEXT NOT NULL,
pin_id TEXT NOT NULL,
instance_id TEXT NOT NULL,
cleanup_mode TEXT NOT NULL CHECK(cleanup_mode IN ('principal_end','close','lease')),
handle_id TEXT NOT NULL DEFAULT '',
open_pending INTEGER NOT NULL DEFAULT 1 CHECK(open_pending IN (0,1)),
status TEXT NOT NULL DEFAULT 'tracked' CHECK(status IN ('tracked','pending','done','abandoned')),
attempts INTEGER NOT NULL DEFAULT 0,
lease_until TEXT,
next_attempt_at TEXT,
last_error TEXT,
terminal_reason TEXT
)`,
	`CREATE INDEX principal_cleanup_due ON principal_cleanup_jobs(status,next_attempt_at,job_id)`,
	`CREATE INDEX principal_cleanup_principal ON principal_cleanup_jobs(principal_ref,open_pending)`,
	`CREATE INDEX principal_cleanup_target ON principal_cleanup_jobs(principal_ref,tool_id,endpoint_id,pin_id,instance_id,cleanup_mode,status,job_id)`,
}

const backfillDeviceSessions = `UPDATE web_sessions
SET session_id=lower(hex(randomblob(16))), principal_ref='gul-session:' || lower(hex(randomblob(16))),
ended_at=COALESCE(revoked_at, CASE WHEN expires_at<=?1 THEN expires_at END),
end_reason=CASE WHEN revoked_at IS NOT NULL THEN 'revoked' WHEN expires_at<=?1 THEN 'expired' END`

func deviceSessionMigration() []string {
	var statements []string
	for _, column := range deviceSessionColumns {
		statements = append(statements, "ALTER TABLE web_sessions ADD COLUMN "+column)
	}
	statements = append(statements, backfillDeviceSessions,
		`UPDATE web_sessions SET revoked_at=ended_at WHERE ended_at IS NOT NULL AND revoked_at IS NULL`,
		`DELETE FROM push_subscriptions WHERE session_digest IN (SELECT token_sha256 FROM web_sessions WHERE ended_at IS NOT NULL)`)
	return append(statements, deviceSessionObjects...)
}

func deviceSessionDDL(previous string) string {
	return strings.TrimSuffix(previous, ")") + ", " + strings.Join(deviceSessionColumns, ", ") + ")"
}
