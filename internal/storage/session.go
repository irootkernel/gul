package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	bindingmodel "github.com/rootkernel/gul/internal/controller/model"
	"github.com/rootkernel/gul/internal/workspace"
)

// InsertBinding creates the local presentation and Primary binding atomically.
// Rediscovery of the same subject/workspace/Run retains local metadata.
func (r PresentationRepository) InsertBinding(ctx context.Context, binding bindingmodel.Binding) (bindingmodel.Binding, error) {
	if binding.SubjectID == "" || binding.ID == "" || binding.WorkspaceID == "" || binding.RunID == "" ||
		binding.ControllerBindingID == "" || binding.ProviderSessionID == "" {
		return bindingmodel.Binding{}, bindingmodel.ErrInvalid
	}
	config, err := json.Marshal(binding.Configuration)
	if err != nil {
		return bindingmodel.Binding{}, err
	}
	tx, err := r.store.writer.BeginTx(ctx, nil)
	if err != nil {
		return bindingmodel.Binding{}, err
	}
	defer tx.Rollback()
	var existingID, existingController, existingProvider string
	err = tx.QueryRowContext(ctx, `SELECT session_id, controller_binding_id, provider_session_id FROM primary_session_bindings
WHERE subject_id = ? AND workspace_id = ? AND run_id = ?`, binding.SubjectID, binding.WorkspaceID, binding.RunID).
		Scan(&existingID, &existingController, &existingProvider)
	if err == nil {
		if existingController != binding.ControllerBindingID || existingProvider != binding.ProviderSessionID {
			return bindingmodel.Binding{}, bindingmodel.ErrBindingConflict
		}
		return r.Binding(ctx, binding.SubjectID, existingID)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return bindingmodel.Binding{}, err
	}
	var reused int
	if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM primary_session_bindings WHERE controller_binding_id=?`, binding.ControllerBindingID).Scan(&reused); err != nil {
		return bindingmodel.Binding{}, err
	}
	if reused != 0 {
		return bindingmodel.Binding{}, bindingmodel.ErrBindingConflict
	}
	var removing int
	if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM controller_credential_metadata WHERE binding_id=? AND removing=1`, binding.ControllerBindingID).Scan(&removing); err != nil || removing != 0 {
		return bindingmodel.Binding{}, bindingmodel.ErrBindingConflict
	}
	name := binding.Configuration.PurposeLabel
	if !workspace.ValidName(name) {
		name = "Session"
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO direct_session_presentations(subject_id, session_id, workspace_id, display_name)
VALUES (?, ?, ?, ?)`, binding.SubjectID, binding.ID, binding.WorkspaceID, name); err != nil {
		return bindingmodel.Binding{}, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO primary_session_bindings
(subject_id, session_id, workspace_id, run_id, controller_binding_id, provider_session_id, configuration_json)
VALUES (?, ?, ?, ?, ?, ?, ?)`, binding.SubjectID, binding.ID, binding.WorkspaceID, binding.RunID,
		binding.ControllerBindingID, binding.ProviderSessionID, string(config)); err != nil {
		return bindingmodel.Binding{}, err
	}
	if err := tx.Commit(); err != nil {
		return bindingmodel.Binding{}, err
	}
	return binding, nil
}

func (r PresentationRepository) Binding(ctx context.Context, subjectID, sessionID string) (bindingmodel.Binding, error) {
	binding := bindingmodel.Binding{SubjectID: subjectID, ID: sessionID}
	var config string
	err := r.store.reader.QueryRowContext(ctx, `SELECT workspace_id, run_id, controller_binding_id, provider_session_id, configuration_json
FROM primary_session_bindings WHERE subject_id = ? AND session_id = ?`, subjectID, sessionID).
		Scan(&binding.WorkspaceID, &binding.RunID, &binding.ControllerBindingID, &binding.ProviderSessionID, &config)
	if errors.Is(err, sql.ErrNoRows) {
		return bindingmodel.Binding{}, bindingmodel.ErrNotFound
	}
	if err != nil {
		return bindingmodel.Binding{}, err
	}
	if err := json.Unmarshal([]byte(config), &binding.Configuration); err != nil {
		return bindingmodel.Binding{}, err
	}
	return binding, nil
}

func (r PresentationRepository) ListBindings(ctx context.Context, subjectID, workspaceID string) ([]bindingmodel.Binding, error) {
	rows, err := r.store.reader.QueryContext(ctx, `SELECT session_id, run_id, controller_binding_id, provider_session_id, configuration_json
FROM primary_session_bindings WHERE subject_id = ? AND workspace_id = ? ORDER BY session_id`, subjectID, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	bindings := []bindingmodel.Binding{}
	for rows.Next() {
		binding := bindingmodel.Binding{SubjectID: subjectID, WorkspaceID: workspaceID}
		var config string
		if err := rows.Scan(&binding.ID, &binding.RunID, &binding.ControllerBindingID, &binding.ProviderSessionID, &config); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(config), &binding.Configuration); err != nil {
			return nil, err
		}
		bindings = append(bindings, binding)
	}
	return bindings, rows.Err()
}

// BoundSessions supplies persisted backend bindings to host startup recovery.
// It is never exposed as a cross-subject browser listing.
func (r PresentationRepository) BoundSessions(ctx context.Context) ([]bindingmodel.Binding, error) {
	rows, err := r.store.reader.QueryContext(ctx, `SELECT subject_id, session_id, workspace_id, run_id, controller_binding_id, provider_session_id, configuration_json FROM primary_session_bindings ORDER BY subject_id, session_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []bindingmodel.Binding
	for rows.Next() {
		var b bindingmodel.Binding
		var config string
		if err = rows.Scan(&b.SubjectID, &b.ID, &b.WorkspaceID, &b.RunID, &b.ControllerBindingID, &b.ProviderSessionID, &config); err != nil {
			return nil, err
		}
		if err = json.Unmarshal([]byte(config), &b.Configuration); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}
