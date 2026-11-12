package storage

import "context"

// DiagnosticState contains only aggregate local facts. Stored checkpoints and
// bindings are not evidence of fresh provider authority.
type DiagnosticState struct {
	Version          uint32
	HasCheckpoint    bool
	HasBinding       bool
	UnhealthyBinding bool
}

func (s *Store) DiagnosticState(ctx context.Context, subject string) (DiagnosticState, error) {
	state := DiagnosticState{Version: schemaVersion}
	err := s.reader.QueryRowContext(ctx, `SELECT
EXISTS(SELECT 1 FROM engine_snapshots WHERE subject_id=?),
EXISTS(SELECT 1 FROM controller_binding_references WHERE subject_id=?),
EXISTS(SELECT 1 FROM controller_binding_references WHERE subject_id=? AND health!='healthy')`,
		subject, subject, subject).Scan(&state.HasCheckpoint, &state.HasBinding, &state.UnhealthyBinding)
	return state, err
}
