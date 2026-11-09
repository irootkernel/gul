package engine_test

import (
	"context"
	"path/filepath"
	"testing"

	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/sessionclose"
	"github.com/rootkernel/gul/internal/storage"
)

func lifecycleCall(t *testing.T, e *engine.Engine, kind sessionclose.Kind, id, key string) (engine.RunActionResult, error) {
	t.Helper()
	switch kind {
	case sessionclose.Recover:
		return e.RecoverRun(t.Context(), "sub-1", id, key)
	case sessionclose.Reconcile:
		return e.ReconcileRun(t.Context(), "sub-1", id, key)
	default:
		return e.Close(t.Context(), "sub-1", id, key, true, false)
	}
}

func TestV2PermanentLifecycleRejectionFencesNewKeysAcrossReopen(t *testing.T) {
	for _, kind := range []sessionclose.Kind{sessionclose.Close, sessionclose.Recover, sessionclose.Reconcile} {
		t.Run(string(kind), func(t *testing.T) {
			_, e, base, id, root := lifecycleFixture(t)
			if kind == sessionclose.Recover {
				base.aggregate.RequiredAction = pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_RECOVER_RUN
			}
			if kind == sessionclose.Reconcile {
				base.aggregate.RequiredAction = pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_RECONCILE_RUN
			}
			p := &rejectedLifecyclePort{lifecyclePort: base, action: pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_FIX_REQUEST}
			e.AttachV2(p, e.V2Store, e.Workspaces, e.Controllers, nil, e.ProvisioningFile)
			first, err := lifecycleCall(t, e, kind, id, "original-rejection")
			if err != nil || first.Status != "rejected" || p.calls != 1 {
				t.Fatal(first, err, p.calls)
			}
			reopened, err := storage.Open(t.Context(), filepath.Join(root, "gul.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer reopened.Close()
			other := engine.New(reopened.Engine(), nil, nil, nil)
			other.AttachV2(p, e.V2Store, e.Workspaces, e.Controllers, nil, e.ProvisioningFile)
			state, err := other.OperatorState(t.Context(), "sub-1", id)
			if err != nil || state.Action != "OPERATOR_REPAIR" || !state.Attention || state.CanClose || state.CanInterrupt || state.CanRecover || state.CanReconcile {
				t.Fatal(state, err)
			}
			blocked, err := lifecycleCall(t, other, kind, id, "new-client-key")
			if err != nil || blocked.Status != "rejected" || blocked.Action != "OPERATOR_REPAIR" || blocked.Code != "PROVIDER_BLOCKED" || blocked.AttemptID != "" || p.calls != 1 {
				t.Fatal("new key did not return a no-dispatch repair rejection", blocked, err, p.calls)
			}
			stopped, err := other.Interrupt(t.Context(), "sub-1", id, "blocked-interrupt", true)
			if err != nil || stopped != blocked || p.calls != 1 {
				t.Fatal("Interrupt did not retain the repair classification", stopped, err, p.calls)
			}
			if _, found, err := reopened.Engine().FindClose(t.Context(), "sub-1", id, "new-client-key"); err != nil || found {
				t.Fatal("blocked call persisted an attempt", found, err)
			}
			duplicate, err := lifecycleCall(t, other, kind, id, "original-rejection")
			if err != nil || duplicate != first || p.calls != 1 {
				t.Fatal("duplicate outcome changed", duplicate, err, p.calls)
			}
			base.run.StateRevision++
			base.run.Stamp.RunStateRevision = base.run.StateRevision
			base.run.EventCursor = "8"
			base.run.Stamp.CapturedHeadCursor = "8"
			if _, err = lifecycleCall(t, other, kind, id, "fresh-authority-key"); err != nil || p.calls != 2 {
				t.Fatal("genuine authority progress stayed blocked", err, p.calls)
			}
		})
	}
}

type staleLifecycleRead struct{ storage.EngineRepository }

func (staleLifecycleRead) LatestClose(context.Context, string, string) (sessionclose.Attempt, bool, error) {
	return sessionclose.Attempt{}, false, nil
}

func TestV2LifecycleRepairFenceIsAtomicWithAttemptAdmission(t *testing.T) {
	store, e, base, id, _ := lifecycleFixture(t)
	p := &rejectedLifecyclePort{lifecyclePort: base, action: pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_FIX_REQUEST}
	e.AttachV2(p, e.V2Store, e.Workspaces, e.Controllers, nil, e.ProvisioningFile)
	if _, err := e.Close(t.Context(), "sub-1", id, "first", true, false); err != nil {
		t.Fatal(err)
	}
	e.Repo = staleLifecycleRead{store.Engine()}
	blocked, err := e.Close(t.Context(), "sub-1", id, "racing-client", true, false)
	if err != nil || blocked.Status != "rejected" || blocked.Action != "OPERATOR_REPAIR" || blocked.Code != "PROVIDER_BLOCKED" || blocked.AttemptID != "" || p.calls != 1 {
		t.Fatal("atomic guard lost the no-dispatch repair classification", blocked, err, p.calls)
	}
	if _, found, err := store.Engine().FindClose(t.Context(), "sub-1", id, "racing-client"); err != nil || found {
		t.Fatal("atomic refusal inserted an attempt", found, err)
	}
}

func TestV2LifecycleRepairFenceIgnoresCaptureOnlyChanges(t *testing.T) {
	_, e, base, id, _ := lifecycleFixture(t)
	p := &rejectedLifecyclePort{lifecyclePort: base, action: pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_FIX_REQUEST}
	e.AttachV2(p, e.V2Store, e.Workspaces, e.Controllers, nil, e.ProvisioningFile)
	if _, err := e.Close(t.Context(), "sub-1", id, "first", true, false); err != nil {
		t.Fatal(err)
	}
	base.aggregate.AggregateRevision++
	base.aggregate.SourceRevision++
	blocked, err := e.Close(t.Context(), "sub-1", id, "heartbeat-only", true, false)
	if err != nil || blocked.Status != "rejected" || blocked.Action != "OPERATOR_REPAIR" || blocked.AttemptID != "" || p.calls != 1 {
		t.Fatal("capture-only change cleared repair", blocked, err, p.calls)
	}
	base.aggregate.RequiredAction = pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_RECOVER_RUN
	if _, err := e.RecoverRun(t.Context(), "sub-1", id, "new-named-authority"); err != nil || p.calls != 2 {
		t.Fatal("fresh public recovery authority stayed blocked", err, p.calls)
	}
}

func TestV2RefreshRejectionDoesNotCreatePermanentRepairFence(t *testing.T) {
	_, e, base, id, _ := lifecycleFixture(t)
	p := &rejectedLifecyclePort{lifecyclePort: base, action: pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_REFRESH_SNAPSHOT}
	e.AttachV2(p, e.V2Store, e.Workspaces, e.Controllers, nil, e.ProvisioningFile)
	for _, key := range []string{"first", "after-refresh"} {
		if _, err := e.Close(t.Context(), "sub-1", id, key, true, false); err != nil {
			t.Fatal(err)
		}
	}
	if p.calls != 2 {
		t.Fatal(p.calls)
	}
	state, err := e.OperatorState(t.Context(), "sub-1", id)
	if err != nil || state.Action != "NONE" || !state.CanClose {
		t.Fatal(state, err)
	}
}
