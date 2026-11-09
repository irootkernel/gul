package storage

// Migration 17 adds only non-secret context for newly dispatched lifecycle
// attempts. Applied migrations 1..16 and legacy attempts remain unchanged.
var lifecycleContextStatements = []string{
	`CREATE TABLE v2_lifecycle_attempt_context (
attempt_id TEXT PRIMARY KEY REFERENCES session_close_attempts(attempt_id) ON DELETE CASCADE,
authority_sha256 TEXT NOT NULL
)`,
}
