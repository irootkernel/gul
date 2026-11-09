package engine_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/storage"
	"google.golang.org/protobuf/proto"
)

type retainedCloseRecoveryPort struct{ *lifecyclePort }

func (p retainedCloseRecoveryPort) CloseRun(context.Context, *pb.CloseRunRequest) (*pb.RunMutationResponse, error) {
	p.closeCalls++
	p.aggregate.Lifecycle = pb.OrchestratedSessionLifecycle_ORCHESTRATED_SESSION_LIFECYCLE_ABORTING
	p.aggregate.CloseIntent = pb.SessionCloseIntent_SESSION_CLOSE_INTENT_ABORT
	p.aggregate.CloseProgress = pb.SessionCloseProgress_SESSION_CLOSE_PROGRESS_SETTLING
	p.aggregate.CloseOperationId = proto.String("original-close-operation")
	p.run.Recovery.State = pb.RecoveryState_RECOVERY_STATE_REQUIRED
	p.run.Recovery.RequiredAction = pb.RecoveryAction_RECOVERY_ACTION_RECOVER_RUN
	return nil, errors.New("close response lost after retained intent")
}
func (p retainedCloseRecoveryPort) RecoverRun(context.Context, *pb.RecoverRunRequest) (*pb.RunMutationResponse, error) {
	p.recoverCalls++
	p.run.Lifecycle = pb.RunLifecycle_RUN_LIFECYCLE_CLOSED
	p.run.WriterAuthority.State = pb.WriterAuthorityState_WRITER_AUTHORITY_STATE_NONE
	p.run.Recovery.State = pb.RecoveryState_RECOVERY_STATE_NOT_REQUIRED
	p.run.Recovery.RequiredAction = pb.RecoveryAction_RECOVERY_ACTION_NONE
	p.run.StateRevision++
	p.run.Stamp.RunStateRevision = p.run.StateRevision
	p.run.EventCursor = "8"
	p.run.Stamp.CapturedHeadCursor = "8"
	p.aggregate.Lifecycle = pb.OrchestratedSessionLifecycle_ORCHESTRATED_SESSION_LIFECYCLE_ABORTED
	p.aggregate.CloseProgress = pb.SessionCloseProgress_SESSION_CLOSE_PROGRESS_ABORTED
	return &pb.RunMutationResponse{Run: proto.Clone(p.run).(*pb.RunProjection)}, nil
}

type lostNamedRecoveryPort struct{ retainedCloseRecoveryPort }

func (p lostNamedRecoveryPort) RecoverRun(context.Context, *pb.RecoverRunRequest) (*pb.RunMutationResponse, error) {
	p.recoverCalls++
	return nil, errors.New("recovery reply lost")
}

func TestNamedRecoveryConfirmsAfterOriginalCloseCommitsClosed(t *testing.T) {
	_, e, base, id, root := lifecycleFixture(t)
	p := lostNamedRecoveryPort{retainedCloseRecoveryPort{base}}
	e.AttachV2(p, e.V2Store, e.Workspaces, e.Controllers, nil, e.ProvisioningFile)
	if first, err := e.Close(t.Context(), "sub-1", id, "original-close", true, true); err != nil || first.Status == "confirmed" {
		t.Fatal("expected retained close", first, err)
	}
	if recovery, err := e.RecoverRun(t.Context(), "sub-1", id, "original-recovery"); err != nil || recovery.Status == "confirmed" || base.recoverCalls != 1 {
		t.Fatal("expected retained recovery", recovery, err)
	}
	base.run.Lifecycle = pb.RunLifecycle_RUN_LIFECYCLE_CLOSED
	base.run.WriterAuthority.State = pb.WriterAuthorityState_WRITER_AUTHORITY_STATE_NONE
	base.run.Recovery.State = pb.RecoveryState_RECOVERY_STATE_NOT_REQUIRED
	base.run.Recovery.RequiredAction = pb.RecoveryAction_RECOVERY_ACTION_NONE
	base.run.StateRevision++
	base.run.Stamp.RunStateRevision = base.run.StateRevision
	base.run.EventCursor = "8"
	base.run.Stamp.CapturedHeadCursor = "8"
	base.aggregate.Lifecycle = pb.OrchestratedSessionLifecycle_ORCHESTRATED_SESSION_LIFECYCLE_ABORTED
	base.aggregate.CloseProgress = pb.SessionCloseProgress_SESSION_CLOSE_PROGRESS_ABORTED
	// The original Close is older and commits Closed before the recovery is observed.
	if err := e.ObserveSessionActions(t.Context(), "sub-1", id); err != nil {
		t.Fatal(err)
	}
	reopened, err := storage.Open(t.Context(), filepath.Join(root, "gul.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	other := engine.New(reopened.Engine(), nil, nil, nil)
	other.AttachV2(p, e.V2Store, e.Workspaces, e.Controllers, nil, e.ProvisioningFile)
	for _, key := range []string{"original-close", "original-recovery"} {
		var result engine.RunActionResult
		if key == "original-close" {
			result, err = other.Close(t.Context(), "sub-1", id, key, true, true)
		} else {
			result, err = other.RecoverRun(t.Context(), "sub-1", id, key)
		}
		if err != nil || result.Status != "confirmed" {
			t.Fatal("terminal guard stranded an observed operation", key, result, err)
		}
	}
	if base.closeCalls != 1 || base.recoverCalls != 1 {
		t.Fatal("terminal confirmation replayed provider mutation", base.closeCalls, base.recoverCalls)
	}
}

func TestNamedRecoverySettlesOriginalCloseAndPersistsLocalClosed(t *testing.T) {
	store, e, base, id, root := lifecycleFixture(t)
	p := retainedCloseRecoveryPort{base}
	e.AttachV2(p, e.V2Store, e.Workspaces, e.Controllers, nil, e.ProvisioningFile)
	first, err := e.Close(t.Context(), "sub-1", id, "original-close", true, true)
	if err != nil || first.Status == "confirmed" || base.closeCalls != 1 {
		t.Fatal("ambiguous close invalid", first, err)
	}
	state, err := e.OperatorState(t.Context(), "sub-1", id)
	if err != nil || !state.CanRecover {
		t.Fatal("named recovery unavailable", state, err)
	}
	recovered, err := e.RecoverRun(t.Context(), "sub-1", id, "original-close-recover")
	if err != nil || recovered.Status != "confirmed" || base.recoverCalls != 1 {
		t.Fatal("recovery did not settle provider", recovered, err)
	}
	if err = e.ObserveSessionActions(t.Context(), "sub-1", id); err != nil {
		t.Fatal(err)
	}
	local, err := store.Engine().Get(t.Context(), "sub-1", id)
	if err != nil || !local.Snapshot.Closed {
		t.Fatal("confirmed recovery did not yield observed local Closed", local, err)
	}
	reopened, err := storage.Open(t.Context(), filepath.Join(root, "gul.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	other := engine.New(reopened.Engine(), nil, nil, nil)
	other.AttachV2(p, e.V2Store, e.Workspaces, e.Controllers, nil, e.ProvisioningFile)
	done, err := other.Close(t.Context(), "sub-1", id, "original-close", true, true)
	if err != nil || done.Status != "confirmed" || base.closeCalls != 1 || base.recoverCalls != 1 {
		t.Fatal("reopen replayed or lost original close", done, err)
	}
}
