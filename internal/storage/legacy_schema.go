package storage

// Legacy migration DDL preserved strictly so existing v1..v21 SQLite files
// pass historical migration checksum verification before upgrading to v22.
var controllerStoreStatements = []string{
	`CREATE TABLE app_installation (
singleton INTEGER PRIMARY KEY CHECK(singleton = 1),
installation_id TEXT NOT NULL
)`,
	`CREATE TABLE controller_credential_metadata (
binding_id TEXT PRIMARY KEY REFERENCES controller_binding_references(binding_id) ON DELETE CASCADE,
generation TEXT NOT NULL,
instance_id TEXT NOT NULL,
file_identity TEXT NOT NULL,
removing INTEGER NOT NULL DEFAULT 0 CHECK(removing IN (0,1)),
allocation_started INTEGER NOT NULL DEFAULT 0 CHECK(allocation_started IN (0,1)),
allocation_key TEXT NOT NULL DEFAULT '',
allocation_workspace TEXT NOT NULL DEFAULT ''
)`,
}

var creationStatements = []string{`CREATE TABLE session_creations (
operation_id TEXT PRIMARY KEY,
subject_id TEXT NOT NULL,
workspace_id TEXT NOT NULL,
attempt_id TEXT NOT NULL,
choice_json TEXT NOT NULL,
controller_binding_id TEXT NOT NULL,
created_at TEXT NOT NULL
)`}
