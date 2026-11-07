package storage

import (
	"errors"
	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/provider"
	"testing"
)

func TestV2InteractionReferencesSurviveResolutionAndRestart(t *testing.T) {
	s, path := interactionStore(t)
	cards := []provider.Card{{ID: "provider-interaction", Kind: "input"}}
	if err := s.Engine().RegisterInteractionReferences(t.Context(), "owner", "session", cards); err != nil {
		t.Fatal(err)
	}
	ref := engine.OperatorReference("owner", "session", "interaction", cards[0].ID)
	if ref == cards[0].ID || len(ref) != 64 {
		t.Fatal("provider identity exposed")
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	id, err := reopened.Engine().ResolveInteractionReference(t.Context(), "owner", "session", ref)
	if err != nil || id != cards[0].ID {
		t.Fatal("resolved/absent pending card lost issued local reference", err)
	}
	for _, scope := range [][2]string{{"foreign", "session"}, {"owner", "foreign"}} {
		if _, err := reopened.Engine().ResolveInteractionReference(t.Context(), scope[0], scope[1], ref); !errors.Is(err, engine.ErrNotFound) {
			t.Fatal("reference crossed owner/session", err)
		}
	}
}
