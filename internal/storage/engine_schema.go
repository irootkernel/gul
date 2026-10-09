package storage

var engineStatements = []string{
	`CREATE TABLE session_read_marks (
subject_id TEXT NOT NULL,
session_id TEXT NOT NULL,
cursor TEXT NOT NULL,
PRIMARY KEY(subject_id,session_id),
FOREIGN KEY(subject_id,session_id) REFERENCES primary_session_bindings(subject_id,session_id) ON DELETE CASCADE
)`,
	`CREATE TABLE session_modes (
subject_id TEXT NOT NULL,
session_id TEXT NOT NULL,
mode TEXT NOT NULL CHECK(mode IN ('unknown','read_only','can_edit')),
PRIMARY KEY(subject_id,session_id),
FOREIGN KEY(subject_id,session_id) REFERENCES primary_session_bindings(subject_id,session_id) ON DELETE CASCADE
)`,
	`CREATE TABLE engine_snapshots (
subject_id TEXT NOT NULL,
session_id TEXT NOT NULL,
lifecycle TEXT NOT NULL,
health TEXT NOT NULL,
revision TEXT NOT NULL,
timeline_cursor TEXT NOT NULL,
event_cursor TEXT NOT NULL,
pending_approvals INTEGER NOT NULL,
active INTEGER NOT NULL CHECK(active IN (0,1)),
closed_at TEXT,
observed_at TEXT NOT NULL,
PRIMARY KEY(subject_id,session_id),
FOREIGN KEY(subject_id,session_id) REFERENCES primary_session_bindings(subject_id,session_id) ON DELETE CASCADE
)`,
	`CREATE TABLE conversation_items (
subject_id TEXT NOT NULL,
session_id TEXT NOT NULL,
cursor TEXT NOT NULL,
turn_id TEXT NOT NULL,
kind TEXT NOT NULL CHECK(kind IN ('user','assistant')),
content TEXT,
artifact_json TEXT,
occurred_at TEXT NOT NULL,
PRIMARY KEY(subject_id,session_id,cursor),
FOREIGN KEY(subject_id,session_id) REFERENCES primary_session_bindings(subject_id,session_id) ON DELETE CASCADE
)`,
	`CREATE TABLE activity_events (
subject_id TEXT NOT NULL,
session_id TEXT NOT NULL,
cursor TEXT NOT NULL,
turn_id TEXT NOT NULL,
kind TEXT NOT NULL,
data_json TEXT NOT NULL,
occurred_at TEXT NOT NULL,
PRIMARY KEY(subject_id,session_id,cursor),
FOREIGN KEY(subject_id,session_id) REFERENCES primary_session_bindings(subject_id,session_id) ON DELETE CASCADE
)`,
	`CREATE TABLE submit_attempts (
attempt_id TEXT PRIMARY KEY,
subject_id TEXT NOT NULL,
session_id TEXT NOT NULL,
idempotency_key TEXT,
request_digest TEXT,
head_before TEXT NOT NULL,
revision_before TEXT NOT NULL,
state TEXT NOT NULL CHECK(state IN ('pending','unknown','manual','accepted','rejected','retired')),
created_at TEXT NOT NULL,
FOREIGN KEY(subject_id,session_id) REFERENCES primary_session_bindings(subject_id,session_id) ON DELETE CASCADE
)`,
	`CREATE TABLE drafts (
subject_id TEXT NOT NULL,
session_id TEXT NOT NULL,
content TEXT NOT NULL,
updated_at TEXT NOT NULL,
PRIMARY KEY(subject_id,session_id),
FOREIGN KEY(subject_id,session_id) REFERENCES primary_session_bindings(subject_id,session_id) ON DELETE CASCADE
)`,
}

var engineMigrationData = []string{
	`INSERT INTO session_modes SELECT subject_id,session_id,'unknown' FROM primary_session_bindings`,
	`INSERT INTO submit_attempts(attempt_id,subject_id,session_id,idempotency_key,request_digest,head_before,revision_before,state,created_at)
SELECT p.operation_id,p.subject_id,b.session_id,NULL,NULL,'','0','manual',p.created_at
FROM provider_operation_attempts p JOIN mutation_attempt_details d USING(operation_id)
JOIN primary_session_bindings b ON b.subject_id=p.subject_id AND b.run_id=d.target_ref
WHERE p.operation_kind='SubmitTurn' AND p.state IN ('pending','outcome_unknown')`,
}
