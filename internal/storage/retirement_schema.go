package storage

// Migration 20 follows all additive v2 features. Historical migrations and
// their data transforms remain immutable; these rows hold retired projections,
// never creation provenance or unresolved operation/replay authority.
var retirementStatements = []string{
	`DROP TABLE client_projection_notifications`,
	`DROP TABLE client_event_journal`,
	`DROP TABLE client_delivery_counter`,
	`DROP TABLE observation_checkpoint_stamps`,
	`DROP TABLE observation_checkpoints`,
	`DROP TABLE observation_refreshes`,
	`DROP TABLE runtime_projection_cache`,
	`DROP TABLE runtime_timeline_cache`,
	`DROP TABLE session_modes`,
	`DROP TABLE file_explorer_state`,
	`DROP TABLE runtime_attachments`,
}

// The final schema inventory deliberately removes only this reviewed list.
// Historical inventories through version 19 keep their original verification.
var retiredOperationalTables = []string{
	"client_projection_notifications",
	"client_event_journal",
	"client_delivery_counter",
	"observation_checkpoint_stamps",
	"observation_checkpoints",
	"observation_refreshes",
	"runtime_projection_cache",
	"runtime_timeline_cache",
	"session_modes",
	"file_explorer_state",
	"runtime_attachments",
}
