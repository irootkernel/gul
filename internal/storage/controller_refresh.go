package storage

import (
	"context"
	"database/sql"
	"errors"

	bindingmodel "github.com/rootkernel/gul/internal/controller/model"
)

func (r EngineRepository) ControllerRefreshPending(ctx context.Context, binding string) (bool, error) {
	return r.store.Presentation().ControllerRefreshPending(ctx, binding)
}

func (r PresentationRepository) ControllerRefreshPending(ctx context.Context, binding string) (bool, error) {
	var pending bool
	err := r.store.reader.QueryRowContext(ctx, `SELECT pending FROM controller_adoption_refresh WHERE binding_id=?`, binding).Scan(&pending)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return pending, err
}

func (r PresentationRepository) CompleteControllerRefresh(ctx context.Context, b bindingmodel.Binding) error {
	tx, err := r.store.writer.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var current string
	if err = tx.QueryRowContext(ctx, `SELECT controller_binding_id FROM primary_session_bindings WHERE subject_id=? AND session_id=?`, b.SubjectID, b.ID).Scan(&current); err != nil || current != b.ControllerBindingID {
		return bindingmodel.ErrBindingConflict
	}
	result, err := tx.ExecContext(ctx, `UPDATE controller_adoption_refresh SET pending=0 WHERE subject_id=? AND session_id=? AND binding_id=?`, b.SubjectID, b.ID, b.ControllerBindingID)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		return bindingmodel.ErrBindingConflict
	}
	return tx.Commit()
}
