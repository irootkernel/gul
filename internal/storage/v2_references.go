package storage

import (
	"context"
	"database/sql"
	"errors"
	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/provider"
	"unicode/utf8"
)

func (r EngineRepository) RegisterInteractionReferences(ctx context.Context, subject, session string, cards []provider.Card) error {
	if len(cards) > 256 {
		return engine.ErrInvalid
	}
	if len(cards) == 0 {
		return nil
	}
	tx, err := r.store.writer.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, card := range cards {
		if card.ID == "" || len(card.ID) > 256 || !utf8.ValidString(card.ID) {
			return engine.ErrInvalid
		}
		ref := engine.OperatorReference(subject, session, "interaction", card.ID)
		if _, err = tx.ExecContext(ctx, "INSERT INTO v2_interaction_references VALUES(?,?,?,?) ON CONFLICT(subject_id,session_id,reference) DO NOTHING", subject, session, ref, card.ID); err != nil {
			return err
		}
	}
	return tx.Commit()
}
func (r EngineRepository) ResolveInteractionReference(ctx context.Context, subject, session, ref string) (string, error) {
	if len(ref) != 64 {
		return "", engine.ErrInvalid
	}
	var id string
	err := r.store.reader.QueryRowContext(ctx, "SELECT provider_interaction_id FROM v2_interaction_references WHERE subject_id=? AND session_id=? AND reference=?", subject, session, ref).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", engine.ErrNotFound
	}
	return id, err
}
