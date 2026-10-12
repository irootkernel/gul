package storage

// Migration 13 and its digests remain immutable. Its mode cache was derived
// from writer observations, so it is never trusted as creation provenance.
var foundationStatements = []string{
	`CREATE TABLE session_foundation (
subject_id TEXT NOT NULL,
session_id TEXT NOT NULL,
creation_mode TEXT NOT NULL DEFAULT 'unknown' CHECK(creation_mode IN ('unknown','read_only','can_edit')),
requested_access TEXT NOT NULL DEFAULT '',
effective_access TEXT NOT NULL DEFAULT '',
attention INTEGER NOT NULL DEFAULT 0 CHECK(attention IN (0,1)),
history_status TEXT NOT NULL DEFAULT 'pending' CHECK(history_status IN ('pending','ready','degraded')),
timeline_head TEXT NOT NULL DEFAULT '',
PRIMARY KEY(subject_id,session_id),
FOREIGN KEY(subject_id,session_id) REFERENCES primary_session_bindings(subject_id,session_id) ON DELETE CASCADE
)`,
	`CREATE INDEX conversation_latest ON conversation_items(subject_id,session_id,length(cursor) DESC,cursor DESC)`,
	`CREATE INDEX conversation_activity ON conversation_items(subject_id,session_id,occurred_at DESC)`,
}
