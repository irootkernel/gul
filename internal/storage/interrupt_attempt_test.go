package storage

import (
	"errors"
	"testing"

	"github.com/rootkernel/gul/internal/engine"
	observation "github.com/rootkernel/gul/internal/provider/observation"
)

// Policy and exact terminal observation are exercised through Engine.Interrupt.
// These checks retain the independent persistence and crash boundaries.
func TestPrimaryInterruptUnknownSurvivesRestartWithoutReplay(t *testing.T) {
	s, filename := openTestStore(t)
	b := closeBound(t, s)
	stamp := observation.Stamp{Head: "4", Run: 4, Writer: 2, Interaction: 3}
	a, dispatch, err := s.InterruptAttempts().Begin(t.Context(), b, "request", "captured-turn", stamp)
	if err != nil || !dispatch {
		t.Fatal(a, dispatch, err)
	}
	if err := s.InterruptAttempts().Finish(t.Context(), a.ID, ""); err != nil {
		t.Fatal(err)
	}
	raw, err := s.Attempts().Mutation(t.Context(), a.ID)
	if err != nil || raw.ReplayAvailable || raw.ReplayKey != "" || !raw.InterruptDispatchFinished || raw.State != "outcome_unknown" {
		t.Fatal(raw, err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(t.Context(), filename)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	got, dispatch, err := s.InterruptAttempts().Begin(t.Context(), b, "request", "captured-turn", stamp)
	if err != nil || dispatch || got.ID != a.ID || got.State != "outcome_unknown" || got.TurnID != "captured-turn" {
		t.Fatal(got, dispatch, err)
	}
	if _, dispatch, err := s.InterruptAttempts().Begin(t.Context(), b, "another-request", "captured-turn", stamp); !errors.Is(err, engine.ErrAttemptLocked) || dispatch {
		t.Fatal(dispatch, err)
	}
	pending, err := s.InterruptAttempts().Pending(t.Context(), b)
	if err != nil || len(pending) != 1 || pending[0].ID != a.ID {
		t.Fatal(pending, err)
	}
	if err := s.InterruptAttempts().Finish(t.Context(), a.ID, "state_observed"); err != nil {
		t.Fatal(err)
	}
	got, found, err := s.InterruptAttempts().Find(t.Context(), b, "request")
	if err != nil || !found || got.State != "resolved" || got.Outcome != "state_observed" {
		t.Fatal(got, found, err)
	}
}

func TestPrimaryInterruptAcceptedReceiptAndPendingCannotReplay(t *testing.T) {
	s, _ := openTestStore(t)
	b := closeBound(t, s)
	stamp := observation.Stamp{Head: "4", Run: 4}
	a, dispatch, err := s.InterruptAttempts().Begin(t.Context(), b, "accepted", "turn", stamp)
	if err != nil || !dispatch {
		t.Fatal(a, dispatch, err)
	}
	if err := s.InterruptAttempts().Finish(t.Context(), a.ID, "accepted"); err != nil {
		t.Fatal(err)
	}
	got, dispatch, err := s.InterruptAttempts().Begin(t.Context(), b, "accepted", "turn", stamp)
	if err != nil || dispatch || got.Outcome != "accepted" {
		t.Fatal(got, dispatch, err)
	}
	pending, err := s.InterruptAttempts().Pending(t.Context(), b)
	if err != nil || len(pending) != 0 {
		t.Fatal(pending, err)
	}
	a, dispatch, err = s.InterruptAttempts().Begin(t.Context(), b, "inflight", "next-turn", stamp)
	if err != nil || !dispatch {
		t.Fatal(a, dispatch, err)
	}
	if err := s.InterruptAttempts().Finish(t.Context(), a.ID, "state_observed"); !errors.Is(err, ErrMutationConflict) {
		t.Fatal(err)
	}
	pending, err = s.InterruptAttempts().Pending(t.Context(), b)
	if err != nil || len(pending) != 0 {
		t.Fatal("inflight observation admitted", pending, err)
	}
	raw, err := s.Attempts().Mutation(t.Context(), a.ID)
	if err != nil || raw.State != "pending" || raw.InterruptDispatchFinished {
		t.Fatal(raw, err)
	}
	foreign := b
	foreign.Carrier.ControllerID = "foreign"
	if _, _, err := s.InterruptAttempts().Find(t.Context(), foreign, "inflight"); !errors.Is(err, ErrMutationConflict) {
		t.Fatal("foreign controller accepted", err)
	}
}
