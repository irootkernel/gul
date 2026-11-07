package storage

import (
	"errors"
	"testing"

	"github.com/rootkernel/gul/internal/action"
	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/session"
	"github.com/rootkernel/gul/internal/sessionclose"
)

func TestV2ConfirmedRecoveryDoesNotCloseInteractionAdmission(t *testing.T) {
	for _, kind := range []sessionclose.Kind{sessionclose.Recover, sessionclose.Reconcile} {
		t.Run(string(kind), func(t *testing.T) {
			s, _ := interactionStore(t)
			binding, err := s.Engine().Binding(t.Context(), "owner", "session")
			if err != nil {
				t.Fatal(err)
			}
			b := action.Bound{Binding: binding, Carrier: session.Carrier{ControllerID: "controller", Generation: 1}}
			a, dispatch, err := s.SessionClose().Begin(t.Context(), b, closeAttempt("recovered", kind))
			if err != nil || !dispatch {
				t.Fatal(err)
			}
			a.DispatchFinished = true
			a.Outcome.Status = sessionclose.Confirmed
			a.Outcome.NextAction = "ABORT"
			if err = s.SessionClose().Save(t.Context(), a); err != nil {
				t.Fatal(err)
			}
			if _, dispatch, err = s.Engine().BeginInteractionAttempt(t.Context(), interactionCandidate()); err != nil || !dispatch {
				t.Fatal("confirmed recovery treated as whole-session close", err)
			}
		})
	}
}
func TestV2CorruptInteractionMetadataCannotFabricateRefusal(t *testing.T) {
	s, _ := interactionStore(t)
	a, _, err := s.Engine().BeginInteractionAttempt(t.Context(), interactionCandidate())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.writer.Exec("UPDATE v2_interaction_attempt_details SET metadata_json=json_remove(metadata_json,'$.app_state') WHERE operation_id=?", a.AttemptID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Engine().GetInteractionAttempt(t.Context(), "owner", "session", a.AttemptID); !errors.Is(err, engine.ErrInvalid) {
		t.Fatal("missing state became a known refusal", err)
	}
	var state string
	if err = s.reader.QueryRow("SELECT state FROM provider_operation_attempts WHERE operation_id=?", a.AttemptID).Scan(&state); err != nil || state != "pending" {
		t.Fatal("corrupt read changed unknown identity", err)
	}
}
func TestV2UnknownRecoveryKindCannotDispatchAgain(t *testing.T) {
	s, _ := interactionStore(t)
	binding, err := s.Engine().Binding(t.Context(), "owner", "session")
	if err != nil {
		t.Fatal(err)
	}
	b := action.Bound{Binding: binding, Carrier: session.Carrier{ControllerID: "controller", Generation: 1}}
	a, _, err := s.SessionClose().Begin(t.Context(), b, closeAttempt("first", sessionclose.Recover))
	if err != nil {
		t.Fatal(err)
	}
	a.DispatchFinished = true
	a.Outcome.Status = sessionclose.OutcomeUnknown
	if err = s.SessionClose().Save(t.Context(), a); err != nil {
		t.Fatal(err)
	}
	if _, dispatch, err := s.SessionClose().Begin(t.Context(), b, closeAttempt("different-client", sessionclose.Recover)); !errors.Is(err, sessionclose.ErrConflict) || dispatch {
		t.Fatal("unknown recovery acquired a new dispatch identity", err)
	}
}
