package storage

import (
	"context"
	"database/sql"
	"errors"

	"github.com/rootkernel/gul/internal/workspace"
)

var _ workspace.MetadataRepository = PresentationRepository{}

// RemoveWorkspace deletes only Gul-owned rows. It never invokes the provider.
func (r PresentationRepository) RemoveWorkspace(ctx context.Context, subjectID, workspaceID string) error {
	tx, err := r.store.writer.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var busy bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (
 SELECT 1 FROM primary_session_bindings b LEFT JOIN engine_snapshots s USING(subject_id,session_id)
 WHERE b.subject_id=? AND b.workspace_id=? AND (
 s.closed_at IS NULL OR EXISTS (SELECT 1 FROM submit_attempts a WHERE a.subject_id=b.subject_id AND a.session_id=b.session_id AND a.state IN ('pending','unknown','manual'))
 OR EXISTS (SELECT 1 FROM provider_operation_attempts a WHERE a.subject_id=b.subject_id AND a.state IN ('pending','outcome_unknown')
 AND (NOT json_valid(a.controller_references) OR EXISTS (
 SELECT 1 FROM json_each(CASE WHEN json_valid(a.controller_references) THEN a.controller_references ELSE '[]' END) j
 WHERE json_extract(j.value,'$.BindingID')=b.controller_binding_id)))))
 OR EXISTS (SELECT 1 FROM creation_attempt_details d JOIN creation_attempts a USING(subject_id,client_attempt_id)
 WHERE d.subject_id=? AND d.workspace_id=? AND a.state NOT IN ('accepted','retired'))`,
		subjectID, workspaceID, subjectID, workspaceID).Scan(&busy); err != nil {
		return err
	}
	if busy {
		return workspace.ErrMetadataBusy
	}
	if _, err := tx.ExecContext(ctx, `UPDATE navigation_state SET workspace_id = NULL, session_id = NULL
WHERE subject_id = ? AND workspace_id = ?`, subjectID, workspaceID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM direct_session_presentations WHERE subject_id = ? AND workspace_id = ?`, subjectID, workspaceID); err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, `DELETE FROM workspace_entries WHERE subject_id = ? AND workspace_id = ?`, subjectID, workspaceID)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return workspace.ErrMetadataNotFound
	}
	return tx.Commit()
}

func changedOne(result sql.Result, err error) error {
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return workspace.ErrMetadataNotFound
	}
	return nil
}

func (r PresentationRepository) RenameWorkspace(ctx context.Context, subjectID, workspaceID, name string) error {
	if subjectID == "" || workspaceID == "" || !workspace.ValidName(name) {
		return workspace.ErrMetadataInvalid
	}
	return changedOne(r.store.writer.ExecContext(ctx, `UPDATE workspace_entries SET display_name = ?
WHERE subject_id = ? AND workspace_id = ? AND EXISTS (
  SELECT 1 FROM workspace_attachments WHERE subject_id = ? AND workspace_id = ?)`,
		name, subjectID, workspaceID, subjectID, workspaceID))
}

func (r PresentationRepository) SetWorkspaceFavorite(ctx context.Context, subjectID, workspaceID string, favorite bool) error {
	if subjectID == "" || workspaceID == "" {
		return workspace.ErrMetadataInvalid
	}
	tx, err := r.store.writer.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT 1 FROM workspace_attachments WHERE subject_id = ? AND workspace_id = ?`, subjectID, workspaceID).Scan(&exists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return workspace.ErrMetadataNotFound
		}
		return err
	}
	if favorite {
		_, err = tx.ExecContext(ctx, `INSERT INTO workspace_favorites(subject_id, workspace_id) VALUES (?, ?)
ON CONFLICT(subject_id, workspace_id) DO NOTHING`, subjectID, workspaceID)
	} else {
		_, err = tx.ExecContext(ctx, `DELETE FROM workspace_favorites WHERE subject_id = ? AND workspace_id = ?`, subjectID, workspaceID)
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (r PresentationRepository) SetWorkspaceHidden(ctx context.Context, subjectID, workspaceID string, hidden bool) error {
	if subjectID == "" || workspaceID == "" {
		return workspace.ErrMetadataInvalid
	}
	tx, err := r.store.writer.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := changedOne(tx.ExecContext(ctx, `UPDATE workspace_entries SET hidden = ?
WHERE subject_id = ? AND workspace_id = ? AND EXISTS (
  SELECT 1 FROM workspace_attachments WHERE subject_id = ? AND workspace_id = ?)`,
		hidden, subjectID, workspaceID, subjectID, workspaceID)); err != nil {
		return err
	}
	if hidden {
		if _, err := tx.ExecContext(ctx, `DELETE FROM navigation_state WHERE subject_id = ? AND workspace_id = ?`, subjectID, workspaceID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (r PresentationRepository) RenameDirectSession(ctx context.Context, subjectID, sessionID, name string) error {
	if subjectID == "" || sessionID == "" || !workspace.ValidName(name) {
		return workspace.ErrMetadataInvalid
	}
	return changedOne(r.store.writer.ExecContext(ctx, `UPDATE direct_session_presentations SET display_name = ?
WHERE subject_id = ? AND session_id = ?`, name, subjectID, sessionID))
}

func (r PresentationRepository) SetDirectSessionFavorite(ctx context.Context, subjectID, sessionID string, favorite bool) error {
	if subjectID == "" || sessionID == "" {
		return workspace.ErrMetadataInvalid
	}
	tx, err := r.store.writer.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT 1 FROM direct_session_presentations WHERE subject_id = ? AND session_id = ?`, subjectID, sessionID).Scan(&exists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return workspace.ErrMetadataNotFound
		}
		return err
	}
	if favorite {
		_, err = tx.ExecContext(ctx, `INSERT INTO direct_session_favorites(subject_id, session_id) VALUES (?, ?)
ON CONFLICT(subject_id, session_id) DO NOTHING`, subjectID, sessionID)
	} else {
		_, err = tx.ExecContext(ctx, `DELETE FROM direct_session_favorites WHERE subject_id = ? AND session_id = ?`, subjectID, sessionID)
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (r PresentationRepository) SetDirectSessionArchived(ctx context.Context, subjectID, sessionID string, archived bool) error {
	if subjectID == "" || sessionID == "" {
		return workspace.ErrMetadataInvalid
	}
	tx, err := r.store.writer.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := changedOne(tx.ExecContext(ctx, `UPDATE direct_session_presentations SET hidden = ?
WHERE subject_id = ? AND session_id = ?`, archived, subjectID, sessionID)); err != nil {
		return err
	}
	if archived {
		if _, err := tx.ExecContext(ctx, `UPDATE navigation_state SET session_id = NULL WHERE subject_id = ? AND session_id = ?`, subjectID, sessionID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (r PresentationRepository) Navigation(ctx context.Context, subjectID string) (workspace.Navigation, error) {
	if subjectID == "" {
		return workspace.Navigation{}, workspace.ErrMetadataInvalid
	}
	var value workspace.Navigation
	err := r.store.reader.QueryRowContext(ctx, `SELECT COALESCE(workspace_id, ''), COALESCE(session_id, '')
FROM navigation_state WHERE subject_id = ?`, subjectID).Scan(&value.WorkspaceID, &value.SessionID)
	if errors.Is(err, sql.ErrNoRows) {
		return workspace.Navigation{}, nil
	}
	return value, err
}

func (r PresentationRepository) SetNavigation(ctx context.Context, subjectID string, value workspace.Navigation) error {
	if subjectID == "" || value.SessionID != "" && value.WorkspaceID == "" {
		return workspace.ErrMetadataInvalid
	}
	tx, err := r.store.writer.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if value.WorkspaceID == "" {
		if _, err := tx.ExecContext(ctx, `DELETE FROM navigation_state WHERE subject_id = ?`, subjectID); err != nil {
			return err
		}
		return tx.Commit()
	}
	var exists int
	err = tx.QueryRowContext(ctx, `SELECT 1 FROM workspace_entries AS e
JOIN workspace_attachments AS a USING(subject_id, workspace_id)
WHERE e.subject_id = ? AND e.workspace_id = ? AND e.hidden = 0`, subjectID, value.WorkspaceID).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return workspace.ErrMetadataNotFound
	}
	if err != nil {
		return err
	}
	if value.SessionID != "" {
		err = tx.QueryRowContext(ctx, `SELECT 1 FROM direct_session_presentations
WHERE subject_id = ? AND session_id = ? AND workspace_id = ? AND hidden = 0`,
			subjectID, value.SessionID, value.WorkspaceID).Scan(&exists)
		if errors.Is(err, sql.ErrNoRows) {
			return workspace.ErrMetadataNotFound
		}
		if err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO navigation_state(subject_id, workspace_id, session_id) VALUES (?, ?, ?)
ON CONFLICT(subject_id) DO UPDATE SET workspace_id = excluded.workspace_id, session_id = excluded.session_id`,
		subjectID, value.WorkspaceID, value.SessionID)
	if err != nil {
		return err
	}
	return tx.Commit()
}
