package storage

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/action"

	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/sessionclose"
)

func TestMigratedLegacySubmitFencesOnlyItsSession(t *testing.T) {
	for _, tc := range []struct {
		name, legacyState, operationState, kind string
		own, unmapped, allowed                  bool
	}{
		{"unrelated-manual", "manual", "outcome_unknown", "SubmitTurn", false, false, true},
		{"unrelated-retired", "retired", "outcome_unknown", "SubmitTurn", false, false, true},
		{"own-manual", "manual", "outcome_unknown", "SubmitTurn", true, false, false},
		{"own-retired", "retired", "outcome_unknown", "SubmitTurn", true, false, true},
		{"unmapped", "manual", "outcome_unknown", "SubmitTurn", false, true, false},
		{"other-operation", "manual", "outcome_unknown", "CloseRun", false, false, false},
		{"pending-call", "manual", "pending", "SubmitTurn", false, false, false},
		{"modern-unknown", "unknown", "outcome_unknown", "SubmitTurn", false, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, _ := openTestStore(t)
			defer s.Close()
			b := closeBound(t, s)
			legacyID, legacyRun := b.Binding.ID, b.Binding.RunID
			if !tc.own {
				legacyID, legacyRun = "legacy-session", "legacy-run"
				if _, err := s.writer.Exec(`INSERT INTO direct_session_presentations
SELECT subject_id,'legacy-session',workspace_id,'legacy',0 FROM direct_session_presentations WHERE subject_id='owner' AND session_id='session'`); err != nil {
					t.Fatal(err)
				}
				if _, err := s.writer.Exec(`INSERT INTO primary_session_bindings
SELECT subject_id,'legacy-session',workspace_id,'legacy-run','legacy-controller','legacy-run',configuration_json,observed_at
FROM primary_session_bindings WHERE subject_id='owner' AND session_id='session'`); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := s.writer.Exec(`INSERT INTO submit_attempts VALUES('legacy-source','owner',?,NULL,NULL,'','0',?,'now')`, legacyID, tc.legacyState); err != nil {
				t.Fatal(err)
			}
			if _, err := s.writer.Exec(`INSERT INTO provider_operation_attempts VALUES('legacy-source','owner',?,?,NULL,0,'[]',?,'now')`, tc.kind, strings.Repeat("a", 64), tc.operationState); err != nil {
				t.Fatal(err)
			}
			if tc.unmapped {
				legacyRun = "unmapped-run"
			}
			if _, err := s.writer.Exec(`INSERT INTO mutation_attempt_details(operation_id,target_ref,deadline_at,reconciliation_route) VALUES('legacy-source',?,'now','manual')`, legacyRun); err != nil {
				t.Fatal(err)
			}

			conn, err := s.writer.Conn(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			err = checkCrossMutationLocksTx(t.Context(), conn, "owner", b.Binding.ID, b.Binding.RunID, b.Carrier.ControllerID, b.Binding.ControllerBindingID, "")
			conn.Close()
			if tc.allowed && err != nil || !tc.allowed && !errors.Is(err, engine.ErrAttemptLocked) {
				t.Fatalf("interaction admission = %v, allowed %v", err, tc.allowed)
			}
			local, err := s.Actions("dolgorae").LocalState(t.Context(), b)
			if err != nil || (local.Operation == action.NoOperation) != tc.allowed {
				t.Fatalf("action admission = %+v/%v, allowed %v", local, err, tc.allowed)
			}
			_, dispatch, err := s.Attempts().BeginMutation(t.Context(), MutationAttempt{OperationAttempt: OperationAttempt{
				OperationID: "new-writer", SubjectID: "owner", Kind: "AcquireWriter", RequestSHA256: strings.Repeat("b", 64),
				State: "pending", CreatedAt: time.Now(), ControllerReferences: []ControllerReference{{Role: "source", BindingID: b.Binding.ControllerBindingID, ExpectedControllerID: b.Carrier.ControllerID}},
			}, TargetRef: b.Binding.RunID, DeadlineAt: time.Now().Add(time.Minute), ReconciliationRoute: "run_writer", WriterRevisionBefore: 1})
			if tc.allowed && (err != nil || !dispatch) || !tc.allowed && !errors.Is(err, ErrMutationConflict) {
				t.Fatalf("writer admission = %v/%v, allowed %v", dispatch, err, tc.allowed)
			}
			if dispatch {
				if err := s.Attempts().MarkResolved(t.Context(), "new-writer"); err != nil {
					t.Fatal(err)
				}
			}
			_, dispatched, err := s.SessionClose().Begin(t.Context(), b, closeAttempt("new-close", sessionclose.Close))
			if tc.allowed && (err != nil || !dispatched) || !tc.allowed && !errors.Is(err, sessionclose.ErrConflict) {
				t.Fatalf("close admission = %v/%v, allowed %v", dispatched, err, tc.allowed)
			}
			var state, refs string
			if err := s.reader.QueryRow(`SELECT state,controller_references FROM provider_operation_attempts WHERE operation_id='legacy-source'`).Scan(&state, &refs); err != nil || state != tc.operationState || refs != "[]" {
				t.Fatal("original provider uncertainty changed", state, refs, err)
			}
		})
	}
}
