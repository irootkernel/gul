package engine

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestConversationRetentionIsValidAndFixedBeforeStart(t *testing.T) {
	e := New(&testRepo{}, nil, nil, nil)
	for _, invalid := range []time.Duration{0, -time.Hour} {
		if err := e.SetConversationRetention(invalid); !errors.Is(err, ErrInvalid) {
			t.Fatal("invalid retention accepted", err)
		}
	}
	if err := e.SetConversationRetention(7 * 24 * time.Hour); err != nil {
		t.Fatal(err)
	}
	if err := e.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := e.SetConversationRetention(time.Hour); !errors.Is(err, ErrConflict) {
		t.Fatal("running engine changed retention", err)
	}
	if err := e.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := e.SetConversationRetention(time.Hour); !errors.Is(err, ErrConflict) {
		t.Fatal("started engine changed retention", err)
	}
}
