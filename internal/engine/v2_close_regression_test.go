package engine_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"connectrpc.com/connect"
	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/storage"
)

type rejectedLifecyclePort struct {
	*lifecyclePort
	action pb.RequiredClientAction
	code   string
	calls  int
}

func (p *rejectedLifecyclePort) reject(kind pb.OperationKind) (*pb.RunMutationResponse, error) {
	p.calls++
	code := p.code
	if code == "" {
		code = "CAPABILITY_UNSUPPORTED"
	}
	err := connect.NewError(connect.CodeFailedPrecondition, errors.New("private provider detail"))
	detail, _ := connect.NewErrorDetail(&pb.DolgoraeErrorDetail{
		DetailVersion: 2, DolgoraeErrorCode: code,
		OperationKind: kind, Classification: pb.FailureClassification_FAILURE_CLASSIFICATION_REJECTED,
		Effect: pb.EffectState_EFFECT_STATE_NONE, RetryClassification: pb.RetryClassification_RETRY_CLASSIFICATION_FORBIDDEN,
		Action: p.action,
	})
	err.AddDetail(detail)
	return nil, err
}
func (p *rejectedLifecyclePort) CloseRun(context.Context, *pb.CloseRunRequest) (*pb.RunMutationResponse, error) {
	return p.reject(pb.OperationKind_OPERATION_KIND_CLOSE_RUN)
}
func (p *rejectedLifecyclePort) RecoverRun(context.Context, *pb.RecoverRunRequest) (*pb.RunMutationResponse, error) {
	return p.reject(pb.OperationKind_OPERATION_KIND_RECOVER_RUN)
}
func (p *rejectedLifecyclePort) ReconcileRun(context.Context, *pb.ReconcileRunRequest) (*pb.RunMutationResponse, error) {
	return p.reject(pb.OperationKind_OPERATION_KIND_RECONCILE_RUN)
}

func (p *rejectedLifecyclePort) InterruptTurn(context.Context, *pb.InterruptTurnRequest) (*pb.RunMutationResponse, error) {
	return p.reject(pb.OperationKind_OPERATION_KIND_INTERRUPT_TURN)
}

func TestV2RejectedInterruptKeepsRefreshAndDoesNotRedispatch(t *testing.T) {
	_, e, base, id, _ := lifecycleFixture(t)
	base.run.ActiveTurn = &pb.TurnProjection{TurnId: "active-turn"}
	p := &rejectedLifecyclePort{lifecyclePort: base, action: pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_REFRESH_SNAPSHOT, code: "RUN_STATE_CONFLICT"}
	e.AttachV2(p, e.V2Store, e.Workspaces, e.Controllers, nil, e.ProvisioningFile)
	first, err := e.Interrupt(t.Context(), "sub-1", id, "rejected-stop", true)
	if err != nil || first.Status != "rejected" || first.Code != "PROVIDER_BLOCKED" || first.Action != "REFRESH_SNAPSHOT" || p.calls != 1 {
		t.Fatalf("transient Interrupt became permanent: %+v calls=%d err=%v", first, p.calls, err)
	}
	duplicate, err := e.Interrupt(t.Context(), "sub-1", id, "rejected-stop", true)
	if err != nil || duplicate != first || p.calls != 1 {
		t.Fatalf("rejected Interrupt redispatched: %+v calls=%d err=%v", duplicate, p.calls, err)
	}
}

func TestV2LifecycleRejectionPreservesActionAcrossReopen(t *testing.T) {
	for _, kind := range []engine.CloseKind{engine.CloseRunKind, engine.RecoverRunKind, engine.ReconcileRunKind} {
		for _, input := range []struct {
			name           string
			action         pb.RequiredClientAction
			want           string
			code, wantCode string
		}{
			{"permanent", pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_FIX_REQUEST, "OPERATOR_REPAIR", "CAPABILITY_UNSUPPORTED", "PROVIDER_BLOCKED"},
			{"refresh", pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_REFRESH_SNAPSHOT, "REFRESH_SNAPSHOT", "RUN_BUSY", "RUN_STATE_CONFLICT"},
			{"invalid", pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_FIX_REQUEST, "OPERATOR_REPAIR", "INVALID_ARGUMENT", "INVALID_REQUEST"},
			{"controller", pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_VERIFY_CONTROLLER, "OPERATOR_REPAIR", "CONTROLLER_MISMATCH", "CONTROLLER_MISMATCH"},
			{"unsupported-action", pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_RETRY_EXACT_IDEMPOTENCY_KEY, "OPERATOR_REPAIR", "CAPABILITY_UNSUPPORTED", "PROVIDER_BLOCKED"},
		} {
			t.Run(string(kind)+"/"+input.name, func(t *testing.T) {
				store, e, base, id, root := lifecycleFixture(t)
				switch kind {
				case engine.RecoverRunKind:
					base.aggregate.RequiredAction = pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_RECOVER_RUN
				case engine.ReconcileRunKind:
					base.aggregate.RequiredAction = pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_RECONCILE_RUN
				}
				p := &rejectedLifecyclePort{lifecyclePort: base, action: input.action, code: input.code}
				e.AttachV2(p, e.V2Store, e.Workspaces, e.Controllers, nil, e.ProvisioningFile)
				call := func(current *engine.Engine) (engine.RunActionResult, error) {
					switch kind {
					case engine.RecoverRunKind:
						return current.RecoverRun(t.Context(), "sub-1", id, "original-key")
					case engine.ReconcileRunKind:
						return current.ReconcileRun(t.Context(), "sub-1", id, "original-key")
					default:
						return current.Close(t.Context(), "sub-1", id, "original-key", true, false)
					}
				}
				first, err := call(e)
				if err != nil || first.Status != "rejected" || first.Action != input.want || p.calls != 1 {
					t.Fatalf("typed lifecycle rejection changed: result=%+v calls=%d err=%v", first, p.calls, err)
				}
				saved, found, err := store.Engine().FindClose(t.Context(), "sub-1", id, "original-key")
				if err != nil || !found || saved.Outcome.Code != input.wantCode || first.Code != input.wantCode {
					t.Fatalf("safe provider code was lost: %+v found=%v err=%v", saved.Outcome, found, err)
				}
				reopened, err := storage.Open(t.Context(), filepath.Join(root, "gul.db"))
				if err != nil {
					t.Fatal(err)
				}
				defer reopened.Close()
				other := engine.New(reopened.Engine(), nil, nil, nil)
				other.AttachV2(p, e.V2Store, e.Workspaces, e.Controllers, nil, e.ProvisioningFile)
				duplicate, err := call(other)
				if err != nil || duplicate != first || p.calls != 1 {
					t.Fatalf("reopened rejection resent or changed: first=%+v duplicate=%+v calls=%d err=%v", first, duplicate, p.calls, err)
				}
			})
		}
	}
}

type interleavedCloseRepository struct {
	storage.EngineRepository
	advance func(context.Context, string, string) error
}

func (r *interleavedCloseRepository) Commit(ctx context.Context, subject, id string, batch engine.Batch) error {
	if r.advance != nil {
		advance := r.advance
		r.advance = nil
		if err := advance(ctx, subject, id); err != nil {
			return err
		}
	}
	return r.EngineRepository.Commit(ctx, subject, id, batch)
}

func TestV2CloseObservationPreservesConcurrentCursor(t *testing.T) {
	store, e, p, id, root := lifecycleFixture(t)
	ctx := t.Context()
	local, err := store.Engine().Get(ctx, "sub-1", id)
	if err != nil {
		t.Fatal(err)
	}
	local.Snapshot.Revision = p.run.StateRevision
	local.Snapshot.Head = p.run.EventCursor
	if err = store.Engine().Commit(ctx, "sub-1", id, engine.Batch{Snapshot: local.Snapshot, Health: "READY", EventCursor: "3"}); err != nil {
		t.Fatal(err)
	}
	repo := &interleavedCloseRepository{EngineRepository: store.Engine()}
	repo.advance = func(ctx context.Context, subject, id string) error {
		return store.Engine().Commit(ctx, subject, id, engine.Batch{Snapshot: local.Snapshot, Health: "READY", EventCursor: "4"})
	}
	e.Repo = repo
	out, err := e.Close(ctx, "sub-1", id, "cursor-close", true, false)
	if err != nil || out.Status != "in_progress" || p.closeCalls != 1 {
		t.Fatal(out, err, p.closeCalls)
	}
	reopened, err := storage.Open(ctx, filepath.Join(root, "gul.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	got, err := reopened.Engine().Get(ctx, "sub-1", id)
	if err != nil || got.EventCursor != "4" {
		t.Fatalf("close rewound consumed cursor: %q err=%v", got.EventCursor, err)
	}
}

type terminalClosePort struct{ *lifecyclePort }

func (p *terminalClosePort) CloseRun(ctx context.Context, q *pb.CloseRunRequest) (*pb.RunMutationResponse, error) {
	response, err := p.lifecyclePort.CloseRun(ctx, q)
	p.run.Lifecycle = pb.RunLifecycle_RUN_LIFECYCLE_CLOSED
	p.run.WriterAuthority.State = pb.WriterAuthorityState_WRITER_AUTHORITY_STATE_NONE
	p.aggregate.Lifecycle = pb.OrchestratedSessionLifecycle_ORCHESTRATED_SESSION_LIFECYCLE_COMPLETED
	p.aggregate.CloseProgress = pb.SessionCloseProgress_SESSION_CLOSE_PROGRESS_COMPLETED
	return response, err
}

func TestV2CloseNewerActorRevisionKeepsPendingUntilFreshObservation(t *testing.T) {
	store, e, base, id, root := lifecycleFixture(t)
	ctx := t.Context()
	p := &terminalClosePort{lifecyclePort: base}
	e.AttachV2(p, e.V2Store, e.Workspaces, e.Controllers, nil, e.ProvisioningFile)
	local, err := store.Engine().Get(ctx, "sub-1", id)
	if err != nil {
		t.Fatal(err)
	}
	local.Snapshot.Revision = p.run.StateRevision
	local.Snapshot.Head = p.run.EventCursor
	if err = store.Engine().Commit(ctx, "sub-1", id, engine.Batch{Snapshot: local.Snapshot, Health: "READY", EventCursor: "3"}); err != nil {
		t.Fatal(err)
	}
	repo := &interleavedCloseRepository{EngineRepository: store.Engine()}
	repo.advance = func(ctx context.Context, subject, id string) error {
		newer := local.Snapshot
		newer.Revision++
		return store.Engine().Commit(ctx, subject, id, engine.Batch{Snapshot: newer, Health: "READY", EventCursor: "4"})
	}
	e.Repo = repo
	first, err := e.Close(ctx, "sub-1", id, "revision-close", true, false)
	if err != nil || first.Status != "in_progress" || first.OperationRef == "" || p.closeCalls != 1 {
		t.Fatalf("stale terminal proof was finalized: %+v calls=%d err=%v", first, p.closeCalls, err)
	}
	saved, _, err := store.Engine().FindClose(ctx, "sub-1", id, "revision-close")
	current, readErr := store.Engine().Get(ctx, "sub-1", id)
	if err != nil || readErr != nil || saved.Outcome.Status == engine.CloseConfirmed || current.Snapshot.Closed || current.EventCursor != "4" {
		t.Fatalf("missing snapshot acquired final receipt: outcome=%+v local=%+v err=%v/%v", saved.Outcome, current.Snapshot, err, readErr)
	}
	p.run.StateRevision++
	p.run.EventCursor = "8"
	p.run.Stamp.RunStateRevision = p.run.StateRevision
	p.run.Stamp.CapturedHeadCursor = "8"
	confirmed, err := e.Close(ctx, "sub-1", id, "revision-close", true, false)
	if err != nil || confirmed.Status != "confirmed" || confirmed.AttemptID != first.AttemptID || confirmed.OperationRef != first.OperationRef || p.closeCalls != 1 {
		t.Fatalf("same-key observation did not settle: %+v calls=%d err=%v", confirmed, p.closeCalls, err)
	}
	reopened, err := storage.Open(ctx, filepath.Join(root, "gul.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	current, err = reopened.Engine().Get(ctx, "sub-1", id)
	if err != nil || !current.Snapshot.Closed || current.EventCursor != "4" {
		t.Fatalf("final snapshot not durable: %+v cursor=%q err=%v", current.Snapshot, current.EventCursor, err)
	}
}

type terminalRecoveryPort struct{ *lifecyclePort }

func (p *terminalRecoveryPort) finishTerminal() {
	p.run.Lifecycle = pb.RunLifecycle_RUN_LIFECYCLE_CLOSED
	p.run.WriterAuthority.State = pb.WriterAuthorityState_WRITER_AUTHORITY_STATE_NONE
	p.run.Recovery = &pb.RecoveryProjection{State: pb.RecoveryState_RECOVERY_STATE_NOT_REQUIRED}
	p.aggregate.Lifecycle = pb.OrchestratedSessionLifecycle_ORCHESTRATED_SESSION_LIFECYCLE_COMPLETED
	p.aggregate.CloseIntent = pb.SessionCloseIntent_SESSION_CLOSE_INTENT_COMPLETE
	p.aggregate.CloseProgress = pb.SessionCloseProgress_SESSION_CLOSE_PROGRESS_COMPLETED
	p.aggregate.RequiredAction = pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_NONE
	p.aggregate.RecoveryClassification = pb.RecoveryClassification_RECOVERY_CLASSIFICATION_NONE
	opID := "op-terminal-recover"
	p.aggregate.CloseOperationId = &opID
}

func (p *terminalRecoveryPort) RecoverRun(ctx context.Context, q *pb.RecoverRunRequest) (*pb.RunMutationResponse, error) {
	resp, err := p.lifecyclePort.RecoverRun(ctx, q)
	p.finishTerminal()
	return resp, err
}

func (p *terminalRecoveryPort) ReconcileRun(ctx context.Context, q *pb.ReconcileRunRequest) (*pb.RunMutationResponse, error) {
	resp, err := p.lifecyclePort.ReconcileRun(ctx, q)
	p.finishTerminal()
	return resp, err
}

func TestV2RecoverAndReconcileTerminalClosureCommitsClosedSnapshot(t *testing.T) {
	for _, kind := range []engine.CloseKind{engine.RecoverRunKind, engine.ReconcileRunKind} {
		t.Run(string(kind), func(t *testing.T) {
			store, e, base, id, _ := lifecycleFixture(t)
			if kind == engine.RecoverRunKind {
				base.aggregate.RequiredAction = pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_RECOVER_RUN
			} else {
				base.aggregate.RequiredAction = pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_RECONCILE_RUN
			}
			p := &terminalRecoveryPort{lifecyclePort: base}
			e.AttachV2(p, e.V2Store, e.Workspaces, e.Controllers, nil, e.ProvisioningFile)
			var out engine.RunActionResult
			var err error
			if kind == engine.RecoverRunKind {
				out, err = e.RecoverRun(t.Context(), "sub-1", id, "recover-terminal")
			} else {
				out, err = e.ReconcileRun(t.Context(), "sub-1", id, "reconcile-terminal")
			}
			if err != nil || out.Status != "confirmed" {
				t.Fatalf("%s terminal closure not confirmed: %+v err=%v", kind, out, err)
			}
			got, err := store.Engine().Get(t.Context(), "sub-1", id)
			if err != nil || !got.Snapshot.Closed {
				t.Fatalf("%s reset snapshot.Closed to false: %+v err=%v", kind, got.Snapshot, err)
			}
		})
	}
}
