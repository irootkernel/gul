package engine_test

import (
	"context"
	"errors"
	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/storage"
	"testing"
)

type invalidInteractionOutcome struct{ storage.EngineRepository }

func (r invalidInteractionOutcome) UpdateInteractionAttemptOutcome(context.Context, engine.InteractionAttempt) (engine.InteractionAttempt, error) {
	return engine.InteractionAttempt{}, engine.ErrInvalid
}

func TestV2InteractionValidationIsDistinctFromPostDispatchStorageFailure(t *testing.T) {
	t.Run("empty answer before admission", func(t *testing.T) {
		store, e, p, id, _, in := interactionFixture(t, false)
		in.Answers[0].Answers = nil
		_, err := e.ResolveInteraction(t.Context(), "sub-1", id, in)
		if !errors.Is(err, engine.ErrInteractionInputRejected) || len(p.requests) != 0 {
			t.Fatal("validation did not prove no dispatch", err, len(p.requests))
		}
		attempts, err := store.Engine().ListSessionInteractionAttempts(t.Context(), "sub-1", id)
		if err != nil || len(attempts) != 0 {
			t.Fatal("invalid answer created attempt", attempts, err)
		}
	})
	t.Run("outcome storage after dispatch", func(t *testing.T) {
		store, e, p, id, _, in := interactionFixture(t, false)
		e.Repo = invalidInteractionOutcome{store.Engine()}
		_, err := e.ResolveInteraction(t.Context(), "sub-1", id, in)
		if !errors.Is(err, engine.ErrInvalid) || errors.Is(err, engine.ErrInteractionInputRejected) || len(p.requests) != 1 {
			t.Fatal("post-dispatch failure became safe validation", err, len(p.requests))
		}
	})
}
