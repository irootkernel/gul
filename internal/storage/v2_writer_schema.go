package storage

// Append-only v2 context; historical writer receipts and migration bytes stay
// unchanged. The common attempt still owns overlap and dispatch settlement.
var v2WriterStatements = []string{
	`CREATE TABLE v2_writer_attempt_details (
operation_id TEXT PRIMARY KEY REFERENCES provider_operation_attempts(operation_id) ON DELETE CASCADE,
run_revision_before TEXT NOT NULL
)`,
	`CREATE TABLE controller_adoption_refresh (
subject_id TEXT NOT NULL,
session_id TEXT NOT NULL,
binding_id TEXT NOT NULL REFERENCES controller_binding_references(binding_id),
pending INTEGER NOT NULL CHECK(pending IN (0,1)),
PRIMARY KEY(subject_id,session_id)
)`,
}
