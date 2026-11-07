package storage

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/engine"
)

func interactionCandidate() engine.InteractionAttempt {
	return engine.InteractionAttempt{SubjectID: "owner", SessionID: "session", WorkspaceID: "ws", ProviderWorkspaceID: "provider-workspace", AttemptID: "resolve-1", ClientAttemptID: "client-1", RunID: "run", InteractionID: "interaction", InteractionKind: "input", IdempotencyKey: "original-resolve-key", CredentialID: "controller", ControllerID: "controller", ControllerGen: 1, PrincipalRef: "sha256:" + strings.Repeat("a", 64), ExpectedInteractionRev: 1, ExpectedRunRev: 1, ExpectedTurnID: "turn", ExpectedThreadGen: 1}
}
func interactionStore(t *testing.T) (*Store, string) {
	t.Helper()
	s, path := openTestStore(t)
	observationBinding(t, s)
	if _, err := s.writer.Exec("INSERT INTO controller_binding_references VALUES('controller','owner','controllers/controller','controller','healthy')"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.writer.Exec(`INSERT INTO controller_credential_metadata(binding_id,generation,instance_id,file_identity) VALUES('controller','1','instance','{}')`); err != nil {
		t.Fatal(err)
	}
	return s, path
}
func TestV2InteractionAdmissionRestartAndOriginalIdentity(t *testing.T) {
	s, path := interactionStore(t)
	ctx := t.Context()
	a := interactionCandidate()
	got, dispatch, err := s.Engine().BeginInteractionAttempt(ctx, a)
	if err != nil || !dispatch || got.State != "pending" {
		t.Fatal("begin", got, dispatch, err)
	}
	duplicate := a
	duplicate.AttemptID = "different-random-id"
	duplicate.IdempotencyKey = "different-random-key"
	again, dispatch, err := s.Engine().BeginInteractionAttempt(ctx, duplicate)
	if err != nil || dispatch || again.AttemptID != a.AttemptID || again.IdempotencyKey != a.IdempotencyKey {
		t.Fatal("duplicate lost original identity", again, dispatch, err)
	}
	var physicalState string
	if err := s.reader.QueryRow(`SELECT state FROM provider_operation_attempts WHERE operation_id=?`, a.AttemptID).Scan(&physicalState); err != nil || physicalState != "pending" {
		t.Fatal(physicalState, err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	retained, err := reopened.Engine().GetInteractionAttempt(ctx, "owner", "session", a.AttemptID)
	if err != nil || retained.State != "unknown" || !retained.HadUnknown || retained.IdempotencyKey != a.IdempotencyKey || retained.ControllerGen != 1 {
		t.Fatal("restart uncertainty", retained, err)
	}
	if _, err := reopened.Engine().ClaimInteractionRetry(ctx, "owner", "session", a.AttemptID, false); !errors.Is(err, engine.ErrConflict) {
		t.Fatal("retry without proof", err)
	}
	retained.Substate = "retry_same_key"
	retained.LookupProof = "absent"
	retained, err = reopened.Engine().UpdateInteractionAttemptOutcome(ctx, retained)
	if err != nil {
		t.Fatal(err)
	}
	altered := retained
	altered.ControllerGen++
	if _, err := reopened.Engine().UpdateInteractionAttemptOutcome(ctx, altered); !errors.Is(err, engine.ErrConflict) {
		t.Fatal("original authority changed", err)
	}
	claimed, err := reopened.Engine().ClaimInteractionRetry(ctx, "owner", "session", a.AttemptID, false)
	if err != nil || !claimed.RetryUsed || claimed.IdempotencyKey != a.IdempotencyKey {
		t.Fatal("exact-key claim", claimed, err)
	}
	claimed.State = "accepted"
	claimed.Substate = "none"
	claimed.ReceiptID = "provider-receipt"
	if _, err := reopened.Engine().UpdateInteractionAttemptOutcome(ctx, claimed); err != nil {
		t.Fatal("finish", err)
	}
	if err := reopened.reader.QueryRow(`SELECT state FROM provider_operation_attempts WHERE operation_id=?`, a.AttemptID).Scan(&physicalState); err != nil || physicalState != "resolved" {
		t.Fatal("physical state", physicalState, err)
	}
	if _, err := reopened.Engine().GetInteractionAttempt(ctx, "foreign", "session", a.AttemptID); !errors.Is(err, engine.ErrNotFound) {
		t.Fatal("foreign read", err)
	}
}
func TestV2InteractionCrossOperationAdmission(t *testing.T) {
	t.Run("modern-submit-blocks-resolve", func(t *testing.T) {
		s, _ := interactionStore(t)
		seedV2Submit(t, s)
		if _, _, err := s.Engine().BeginInteractionAttempt(t.Context(), interactionCandidate()); !errors.Is(err, engine.ErrAttemptLocked) {
			t.Fatal("modern lock bypassed", err)
		}
	})
	t.Run("resolve-blocks-legacy-mutation", func(t *testing.T) {
		s, _ := interactionStore(t)
		if _, _, err := s.Engine().BeginInteractionAttempt(t.Context(), interactionCandidate()); err != nil {
			t.Fatal(err)
		}
		now := time.Now().UTC()
		candidate := MutationAttempt{OperationAttempt: OperationAttempt{OperationID: "interrupt", SubjectID: "owner", Kind: "ResolveInteraction", RequestSHA256: strings.Repeat("b", 64), State: "pending", CreatedAt: now, ControllerReferences: []ControllerReference{{Role: "source", BindingID: "controller", ExpectedControllerID: "controller"}}}, TargetRef: "run", DeadlineAt: now.Add(time.Minute), ReconciliationRoute: "interaction_refresh"}
		if _, _, err := s.Attempts().BeginMutation(t.Context(), candidate); !errors.Is(err, ErrMutationConflict) {
			t.Fatal("reverse admission bypass", err)
		}
	})
	t.Run("distinct-client-race", func(t *testing.T) {
		s, _ := interactionStore(t)
		var wg sync.WaitGroup
		results := make(chan bool, 2)
		failures := make(chan error, 2)
		for _, id := range []string{"one", "two"} {
			wg.Add(1)
			go func(id string) {
				defer wg.Done()
				a := interactionCandidate()
				a.AttemptID = id
				a.ClientAttemptID = id
				a.IdempotencyKey = id
				_, dispatch, err := s.Engine().BeginInteractionAttempt(t.Context(), a)
				if err != nil && !errors.Is(err, engine.ErrAttemptLocked) {
					failures <- err
				}
				results <- dispatch
			}(id)
		}
		wg.Wait()
		close(results)
		close(failures)
		for err := range failures {
			t.Fatal(err)
		}
		count := 0
		for won := range results {
			if won {
				count++
			}
		}
		if count != 1 {
			t.Fatal("dispatch winners", count)
		}
	})
}
