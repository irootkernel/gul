package engine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"github.com/rootkernel/gul/internal/provider"
)

func OperatorReference(subject, session, kind, id string) string {
	sum := sha256.Sum256([]byte("gul-operator\x00" + subject + "\x00" + session + "\x00" + kind + "\x00" + id))
	return hex.EncodeToString(sum[:])
}

type interactionReferenceRepository interface {
	RegisterInteractionReferences(context.Context, string, string, []provider.Card) error
	ResolveInteractionReference(context.Context, string, string, string) (string, error)
}

func (e *Engine) InteractionReference(ctx context.Context, subject, id, reference string) (string, error) {
	if _, err := e.Repo.Get(ctx, subject, id); err != nil {
		return "", ErrNotFound
	}
	repo, ok := e.Repo.(interactionReferenceRepository)
	if !ok {
		return "", errNotReady
	}
	return repo.ResolveInteractionReference(ctx, subject, id, reference)
}
