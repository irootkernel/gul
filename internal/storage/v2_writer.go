package storage

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/operation"
	"github.com/rootkernel/gul/internal/provider"
)

// Completed tokenless v2 release dispatch does not make a separately guarded
// Submit, Interaction or lifecycle request unsafe. It still excludes another release.
const finishedV2ReleaseIDsSQL = `SELECT w.operation_id FROM v2_writer_attempt_details w
JOIN writer_attempt_details d USING(operation_id)
JOIN mutation_attempt_details m USING(operation_id)
JOIN provider_operation_attempts a USING(operation_id)
WHERE a.operation_kind='ReleaseWriter' AND m.reconciliation_route='v2_run_writer'
AND w.run_revision_before<>'0' AND d.dispatch_finished=1`

func releaseAttemptID(subject, session, request string) string {
	digest := sha256.Sum256([]byte(subject + "\x00" + session + "\x00" + request))
	return "release_" + hex.EncodeToString(digest[:])
}

func (r EngineRepository) FindV2Release(ctx context.Context, subject, session, request string) (operation.MutationAttempt, bool, error) {
	a, err := r.store.Attempts().Mutation(ctx, releaseAttemptID(subject, session, request))
	if errors.Is(err, operation.ErrNotFound) {
		return a, false, nil
	}
	if err != nil {
		return a, false, err
	}
	if a.SubjectID != subject || a.Kind != "ReleaseWriter" || a.WriterRunRevisionBefore == 0 {
		return a, false, engine.ErrConflict
	}
	return a, true, nil
}

func (r EngineRepository) BeginV2Release(ctx context.Context, b provider.Bound, request string, revision uint64, before provider.WriterStatusV2) (operation.MutationAttempt, bool, error) {
	now := time.Now().UTC()
	raw, _ := json.Marshal([]any{b.Binding.SubjectID, b.Binding.ID, b.Binding.RunID, b.Binding.ControllerBindingID, b.Carrier.ControllerID, b.Carrier.Generation, revision, before.StateRevision, before.WriterGeneration})
	digest := sha256.Sum256(raw)
	return r.store.Attempts().BeginMutation(ctx, MutationAttempt{
		OperationAttempt: OperationAttempt{OperationID: releaseAttemptID(b.Binding.SubjectID, b.Binding.ID, request), SubjectID: b.Binding.SubjectID, Kind: "ReleaseWriter", RequestSHA256: hex.EncodeToString(digest[:]), ControllerReferences: []ControllerReference{{Role: "source", BindingID: b.Binding.ControllerBindingID, ExpectedControllerID: b.Carrier.ControllerID}}, State: "pending", CreatedAt: now},
		TargetRef:        b.Binding.RunID, DeadlineAt: now.Add(15 * time.Second), ReconciliationRoute: "v2_run_writer",
		WriterRevisionBefore: before.StateRevision, WriterGenerationBefore: before.WriterGeneration, WriterRunRevisionBefore: revision,
	})
}

func (r EngineRepository) PendingV2Releases(ctx context.Context, subject, id string) ([]operation.MutationAttempt, error) {
	binding, err := r.Binding(ctx, subject, id)
	if err != nil {
		return nil, err
	}
	rows, err := r.store.reader.QueryContext(ctx, `SELECT p.operation_id FROM provider_operation_attempts p JOIN mutation_attempt_details d USING(operation_id) JOIN v2_writer_attempt_details w USING(operation_id) WHERE p.subject_id=? AND d.target_ref=? AND d.reconciliation_route='v2_run_writer' AND p.state IN ('pending','outcome_unknown') AND w.run_revision_before<>'0' ORDER BY p.created_at,p.operation_id LIMIT 257`, subject, binding.RunID)
	if err != nil {
		return nil, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	if len(ids) > 256 {
		return nil, engine.ErrConflict
	}
	out := make([]operation.MutationAttempt, 0, len(ids))
	for _, id := range ids {
		a, err := r.store.Attempts().Mutation(ctx, id)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, nil
}

func (r EngineRepository) FinishV2Release(ctx context.Context, id, outcome string) error {
	err := r.store.WriterAttempts().FinishWriter(ctx, id, outcome)
	if errors.Is(err, ErrMutationConflict) && outcome != "" {
		current, readErr := r.store.Attempts().Mutation(ctx, id)
		if readErr == nil && current.Kind == "ReleaseWriter" && current.WriterRunRevisionBefore > 0 && current.State == "resolved" {
			return nil
		}
	}
	return err
}

// Only initial Engine.Start calls this. Host ownership excludes a prior live
// dispatcher; a crash before/after send is still unknown and is never resent.
func (r EngineRepository) RecoverV2Releases(ctx context.Context) error {
	tx, err := r.store.writer.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `UPDATE provider_operation_attempts SET state='outcome_unknown' WHERE state='pending' AND operation_id IN (SELECT d.operation_id FROM mutation_attempt_details d JOIN v2_writer_attempt_details w USING(operation_id) WHERE d.reconciliation_route='v2_run_writer' AND w.run_revision_before<>'0')`); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE writer_attempt_details SET dispatch_finished=1 WHERE operation_id IN (SELECT p.operation_id FROM provider_operation_attempts p JOIN mutation_attempt_details d USING(operation_id) JOIN v2_writer_attempt_details vw USING(operation_id) WHERE p.state='outcome_unknown' AND d.reconciliation_route='v2_run_writer' AND vw.run_revision_before<>'0')`); err != nil {
		return err
	}
	return tx.Commit()
}
