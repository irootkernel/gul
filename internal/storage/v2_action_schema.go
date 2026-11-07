package storage

// A typed, non-secret sidecar keeps v2 authority/lookup metadata separate from
// the immutable applied attempt schema and from Submit's replay material.
var v2ActionStatements = []string{
	`CREATE TABLE v2_interaction_references (
subject_id TEXT NOT NULL,
session_id TEXT NOT NULL,
reference TEXT NOT NULL,
provider_interaction_id TEXT NOT NULL,
PRIMARY KEY(subject_id,session_id,reference),
UNIQUE(subject_id,session_id,provider_interaction_id),
FOREIGN KEY(subject_id,session_id) REFERENCES primary_session_bindings(subject_id,session_id) ON DELETE CASCADE
)`,
	`CREATE TABLE v2_interaction_attempt_details (
operation_id TEXT PRIMARY KEY REFERENCES provider_operation_attempts(operation_id) ON DELETE CASCADE,
subject_id TEXT NOT NULL,
session_id TEXT NOT NULL,
client_attempt_id TEXT NOT NULL,
idempotency_key TEXT NOT NULL,
metadata_json TEXT NOT NULL,
updated_at TEXT NOT NULL,
UNIQUE(subject_id,session_id,client_attempt_id),
FOREIGN KEY(subject_id,session_id) REFERENCES primary_session_bindings(subject_id,session_id) ON DELETE CASCADE
)`,
	`CREATE TABLE v2_close_observations (
subject_id TEXT NOT NULL,
session_id TEXT NOT NULL,
signature TEXT NOT NULL,
progress_at TEXT NOT NULL,
closing INTEGER NOT NULL CHECK(closing IN (0,1)),
attention INTEGER NOT NULL CHECK(attention IN (0,1)),
PRIMARY KEY(subject_id,session_id),
FOREIGN KEY(subject_id,session_id) REFERENCES primary_session_bindings(subject_id,session_id) ON DELETE CASCADE
)`,
}
