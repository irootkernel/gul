package storage

var workspaceUsageStatements = []string{
	`CREATE TABLE pruned_workspace_usage (
subject_id TEXT NOT NULL,
workspace_id TEXT NOT NULL,
used_at TEXT NOT NULL,
PRIMARY KEY(subject_id, workspace_id),
FOREIGN KEY(subject_id, workspace_id) REFERENCES workspace_attachments(subject_id, workspace_id) ON DELETE CASCADE
)`,
}
