package storage

import (
	"errors"
	"testing"

	"github.com/rootkernel/gul/internal/workspace"
)

func TestWorkspaceRemovalRetainsUnknownInteractionAfterClosedSnapshot(t *testing.T) {
	s, _ := interactionStore(t)
	defer s.Close()
	ctx := t.Context()
	a := interactionCandidate()
	if _, dispatch, err := s.Engine().BeginInteractionAttempt(ctx, a); err != nil || !dispatch {
		t.Fatalf("begin: dispatch=%t err=%v", dispatch, err)
	}
	if err := s.Attempts().MarkOutcomeUnknown(ctx, a.AttemptID); err != nil {
		t.Fatal(err)
	}
	// A later closed projection must not erase an unsettled operation's recovery identity.
	if _, err := s.writer.ExecContext(ctx, `INSERT INTO engine_snapshots VALUES ('owner','session','closed','healthy','2','1','1',0,0,'2026-11-12T00:00:00Z','2026-11-12T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if err := s.Presentation().RemoveWorkspace(ctx, "owner", "ws"); !errors.Is(err, workspace.ErrMetadataBusy) {
		t.Fatalf("removed workspace with unknown interaction: %v", err)
	}
	retained, err := s.Engine().GetInteractionAttempt(ctx, "owner", "session", a.AttemptID)
	if err != nil || retained.IdempotencyKey != a.IdempotencyKey {
		t.Fatalf("lost recovery identity: %+v %v", retained, err)
	}
	if _, err := s.writer.ExecContext(ctx, "UPDATE provider_operation_attempts SET state='resolved' WHERE operation_id=?", a.AttemptID); err != nil {
		t.Fatal(err)
	}
	if err := s.Presentation().RemoveWorkspace(ctx, "owner", "ws"); err != nil {
		t.Fatalf("settled closed workspace remained blocked: %v", err)
	}
}

func TestWorkspaceRemovalPreservesClosedSessionSubmitAndControllerAttempts(t *testing.T) {
	for _, state := range []string{"pending", "unknown", "manual"} {
		t.Run("submit-"+state, func(t *testing.T) {
			store, _ := openTestStore(t)
			defer store.Close()
			observationBinding(t, store)
			seedV2Submit(t, store)
			if _, err := store.writer.ExecContext(t.Context(), "UPDATE submit_attempts SET state=? WHERE attempt_id='modern'", state); err != nil {
				t.Fatal(err)
			}
			if _, err := store.writer.ExecContext(t.Context(), `INSERT INTO engine_snapshots VALUES ('owner','session','closed','healthy','2','1','1',0,0,'2026-11-12T00:00:00Z','2026-11-12T00:00:00Z')`); err != nil {
				t.Fatal(err)
			}
			if err := store.Presentation().RemoveWorkspace(t.Context(), "owner", "ws"); !errors.Is(err, workspace.ErrMetadataBusy) {
				t.Fatal("removed unresolved submit", state, err)
			}
			var key string
			if err := store.reader.QueryRowContext(t.Context(), "SELECT idempotency_key FROM submit_attempt_details WHERE attempt_id='modern'").Scan(&key); err != nil || key != "original-key" {
				t.Fatal("lost submit identity", key, err)
			}
		})
	}
	for _, state := range []string{"pending", "outcome_unknown", "malformed-references"} {
		t.Run("controller-"+state, func(t *testing.T) {
			store, _ := interactionStore(t)
			defer store.Close()
			a := interactionCandidate()
			if _, _, err := store.Engine().BeginInteractionAttempt(t.Context(), a); err != nil {
				t.Fatal(err)
			}
			if state == "malformed-references" {
				if _, err := store.writer.ExecContext(t.Context(), "UPDATE provider_operation_attempts SET controller_references='invalid-json' WHERE operation_id=?", a.AttemptID); err != nil {
					t.Fatal(err)
				}
			} else if _, err := store.writer.ExecContext(t.Context(), "UPDATE provider_operation_attempts SET state=? WHERE operation_id=?", state, a.AttemptID); err != nil {
				t.Fatal(err)
			}
			if _, err := store.writer.ExecContext(t.Context(), `INSERT INTO engine_snapshots VALUES ('owner','session','closed','healthy','2','1','1',0,0,'2026-11-12T00:00:00Z','2026-11-12T00:00:00Z')`); err != nil {
				t.Fatal(err)
			}
			if err := store.Presentation().RemoveWorkspace(t.Context(), "owner", "ws"); !errors.Is(err, workspace.ErrMetadataBusy) {
				t.Fatal("removed unresolved controller operation", state, err)
			}
			var count int
			if err := store.reader.QueryRowContext(t.Context(), "SELECT count(*) FROM provider_operation_attempts WHERE operation_id=?", a.AttemptID).Scan(&count); err != nil || count != 1 {
				t.Fatal("lost operation", count, err)
			}
		})
	}
}
