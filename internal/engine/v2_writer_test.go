package engine_test

import (
	"context"
	"errors"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/provider"
	"github.com/rootkernel/gul/internal/storage"
	"google.golang.org/protobuf/proto"
)

type releasePort struct {
	*lifecyclePort
	writer             *pb.WriterState
	changeCaps         func(*pb.GetCapabilitiesResponse)
	stalePendingStamp  bool
	advancePendingHead bool
	releases           atomic.Int32
}

func (p *releasePort) GetCapabilities(ctx context.Context, q *pb.GetCapabilitiesRequest) (*pb.GetCapabilitiesResponse, error) {
	c, err := p.lifecyclePort.GetCapabilities(ctx, q)
	c.SupportedMethods = append(c.SupportedMethods, "WriterService.ReleaseWriter")
	c.Features.ReaderWriterAccess = false // A non-admission feature must not gate safe release.
	c.Features.DurableWriterAuthority = true
	c.Lanes = &pb.LaneCapabilities{Items: []*pb.LaneCapability{{Lane: pb.ExecutionLane_EXECUTION_LANE_DEDICATED, WriterSupport: true}}}
	if p.changeCaps != nil {
		p.changeCaps(c)
	}
	return c, err
}
func (p *releasePort) ListPendingInteractions(ctx context.Context, q *pb.ListPendingInteractionsRequest) (*pb.ListPendingInteractionsResponse, error) {
	out, err := p.lifecyclePort.ListPendingInteractions(ctx, q)
	if p.stalePendingStamp {
		out.Stamp.InteractionStateRevision--
	}
	if p.advancePendingHead {
		out.Stamp.RunStateRevision++
		out.Stamp.CapturedHeadCursor = strconv.FormatUint(out.Stamp.RunStateRevision, 10)
	}
	return out, err
}
func (p *releasePort) GetWorkspaceWriterStatus(context.Context, *pb.GetWorkspaceWriterStatusRequest) (*pb.GetWorkspaceWriterStatusResponse, error) {
	p.guard.Lock()
	defer p.guard.Unlock()
	return &pb.GetWorkspaceWriterStatusResponse{Writer: proto.Clone(p.writer).(*pb.WriterState)}, nil
}
func (p *releasePort) ReleaseWriter(_ context.Context, q *pb.ReleaseWriterRequest) (*pb.WriterState, error) {
	p.releases.Add(1)
	if q.ExpectedStateRevision != 7 || q.GetController().GetExpectedControllerId() == "" {
		p.t.Error("release lost exact Run revision or Controller")
	}
	return nil, errors.New("injected tokenless response loss")
}
func releaseFixture(t *testing.T) (*storage.Store, *engine.Engine, *releasePort, string, string) {
	t.Helper()
	store, e, base, id, root := lifecycleFixture(t)
	p := &releasePort{lifecyclePort: base}
	p.run.Lifecycle = pb.RunLifecycle_RUN_LIFECYCLE_IDLE
	p.run.ExecutionLane = pb.ExecutionLane_EXECUTION_LANE_DEDICATED
	p.run.WriterAuthority = &pb.WriterAuthorityProjection{State: pb.WriterAuthorityState_WRITER_AUTHORITY_STATE_ACTIVE, WriterGeneration: 3, ReconciliationAction: pb.ReconciliationAction_RECONCILIATION_ACTION_NONE}
	p.run.Stamp.WriterStateRevision = 5
	// Unknown/unverified best-effort access alone must not prevent safe release.
	p.run.EffectivePolicy = &pb.EffectivePolicyProjection{Access: pb.EffectiveAccess_EFFECTIVE_ACCESS_UNKNOWN, Verification: pb.PolicyVerification_POLICY_VERIFICATION_UNVERIFIED}
	p.writer = &pb.WriterState{WorkspaceId: "ws-prov-1", OwnerRunId: proto.String(p.run.RunId), AuthorityState: pb.WriterAuthorityState_WRITER_AUTHORITY_STATE_ACTIVE, WriterGeneration: 3, StateRevision: 5, Stamp: proto.Clone(p.run.Stamp).(*pb.ProjectionStamp), ExecutionLane: pb.ExecutionLane_EXECUTION_LANE_DEDICATED, ReconciliationAction: pb.ReconciliationAction_RECONCILIATION_ACTION_NONE}
	e.AttachV2(p, e.V2Store, e.Workspaces, e.Controllers, nil, e.ProvisioningFile)
	return store, e, p, id, root
}

func TestV2WriterReleaseConcurrentDuplicateAndCurrentStateOnly(t *testing.T) {
	for _, mode := range []string{"none_same_generation", "foreign", "reacquired", "releasing", "blocked"} {
		t.Run(mode, func(t *testing.T) {
			_, e, p, id, _ := releaseFixture(t)
			state, err := e.OperatorState(t.Context(), "sub-1", id)
			if err != nil || !state.CanReleaseWriter {
				t.Fatal("safe unverified-policy release not offered", state, err)
			}
			var wg sync.WaitGroup
			for range 6 {
				wg.Add(1)
				go func() {
					defer wg.Done()
					out, err := e.ReleaseWriter(t.Context(), "sub-1", id, "release-request", true)
					if err != nil || out.Status != "unknown" {
						t.Errorf("first/duplicate %+v %v", out, err)
					}
				}()
			}
			wg.Wait()
			if p.releases.Load() != 1 {
				t.Fatal("tokenless release dispatched more than once", p.releases.Load())
			}
			p.guard.Lock()
			p.run.StateRevision = 8
			p.run.EventCursor = "8"
			p.run.Stamp.RunStateRevision = 8
			p.run.Stamp.CapturedHeadCursor = "8"
			p.run.Stamp.WriterStateRevision = 6
			p.run.WriterAuthority.State = pb.WriterAuthorityState_WRITER_AUTHORITY_STATE_NONE
			p.writer.StateRevision = 6
			p.writer.Stamp.WriterStateRevision = 6
			if mode == "none_same_generation" {
				p.writer.AuthorityState = pb.WriterAuthorityState_WRITER_AUTHORITY_STATE_NONE
				p.writer.OwnerRunId = nil
				p.writer.Stamp = &pb.ProjectionStamp{WriterStateRevision: 6}
			} else {
				p.writer.Stamp = proto.Clone(p.run.Stamp).(*pb.ProjectionStamp)
				switch mode {
				case "foreign":
					p.writer.OwnerRunId = proto.String("other-run")
				case "reacquired":
					p.run.WriterAuthority.State = pb.WriterAuthorityState_WRITER_AUTHORITY_STATE_ACTIVE
					p.run.WriterAuthority.WriterGeneration = 4
					p.writer.WriterGeneration = 4
				case "releasing":
					p.writer.AuthorityState = pb.WriterAuthorityState_WRITER_AUTHORITY_STATE_RELEASING
				case "blocked":
					p.writer.AuthorityState = pb.WriterAuthorityState_WRITER_AUTHORITY_STATE_BLOCKED_UNKNOWN
				}
			}
			p.guard.Unlock()
			_, err = e.OperatorState(t.Context(), "sub-1", id)
			if err != nil {
				t.Fatal(err)
			}
			out, err := e.ReleaseWriter(t.Context(), "sub-1", id, "release-request", true)
			if err != nil {
				t.Fatal(err)
			}
			want := "unknown"
			if mode == "none_same_generation" || mode == "foreign" {
				want = "state_observed"
			}
			if out.Status != want || p.releases.Load() != 1 {
				t.Fatal("unsafe settlement or replay", mode, out, p.releases.Load())
			}
		})
	}
}

func TestV2WriterReleaseGuardsPreventDispatch(t *testing.T) {
	for _, mode := range []string{"unconfirmed", "foreign-subject", "foreign-writer", "running", "background", "legacy", "mismatched-revision", "pending-card", "unknown-operation", "writer-revision", "interaction-revision", "pending-list-stamp", "pending-head", "writer-generation", "writer-background", "writer-recovery", "no-release-method", "no-durable-authority", "no-writer-lane", "unknown-aggregate"} {
		t.Run(mode, func(t *testing.T) {
			store, e, p, id, _ := releaseFixture(t)
			subject, confirmed := "sub-1", true
			switch mode {
			case "unconfirmed":
				confirmed = false
			case "foreign-subject":
				subject = "other"
			case "foreign-writer":
				p.writer.OwnerRunId = proto.String("foreign-run")
			case "running":
				p.run.Lifecycle = pb.RunLifecycle_RUN_LIFECYCLE_RUNNING
			case "background":
				p.run.BackgroundExecution.State = pb.BackgroundExecutionState_BACKGROUND_EXECUTION_STATE_ACTIVE
			case "legacy":
				p.run.RecordCompatibility = pb.RecordCompatibility_RECORD_COMPATIBILITY_ACCEPTED_LEGACY_READ_RECOVER_CLOSE
			case "mismatched-revision":
				p.writer.Stamp.RunStateRevision = 6
			case "writer-revision":
				p.writer.StateRevision = 4
				p.writer.Stamp.WriterStateRevision = 4
			case "interaction-revision":
				p.writer.Stamp.InteractionStateRevision--
			case "pending-list-stamp":
				p.stalePendingStamp = true
			case "pending-head":
				p.advancePendingHead = true
			case "writer-generation":
				p.writer.WriterGeneration++
			case "writer-background":
				p.writer.BackgroundExecutionBlocker = proto.String("BACKGROUND_EXECUTION_ACTIVE")
			case "writer-recovery":
				p.writer.RecoveryBlocker = proto.String("RECOVERY_REQUIRED")
			case "no-release-method":
				p.changeCaps = func(c *pb.GetCapabilitiesResponse) {
					c.SupportedMethods = c.SupportedMethods[:len(c.SupportedMethods)-1]
				}
			case "no-durable-authority":
				p.changeCaps = func(c *pb.GetCapabilitiesResponse) { c.Features.DurableWriterAuthority = false }
			case "no-writer-lane":
				p.changeCaps = func(c *pb.GetCapabilitiesResponse) { c.Lanes.Items[0].WriterSupport = false }
			case "unknown-aggregate":
				p.aggregate.UnknownOutcomeTaskCount = 1
			case "pending-card":
				p.pending = true
				p.run.PendingInteractionCount = 1
			case "unknown-operation":
				b, err := store.Engine().Binding(t.Context(), subject, id)
				if err != nil {
					t.Fatal(err)
				}
				now := time.Now().UTC()
				_, _, err = store.Attempts().BeginMutation(t.Context(), storage.MutationAttempt{OperationAttempt: storage.OperationAttempt{OperationID: "original-unknown", SubjectID: subject, Kind: "SubmitTurn", RequestSHA256: strings.Repeat("a", 64), ControllerReferences: []storage.ControllerReference{{Role: "source", BindingID: b.ControllerBindingID, ExpectedControllerID: p.run.Controller.ControllerId}}, State: "pending", CreatedAt: now}, TargetRef: b.RunID, DeadlineAt: now.Add(time.Minute), ReconciliationRoute: "run_timeline"})
				if err != nil {
					t.Fatal(err)
				}
				if err = store.Attempts().MarkOutcomeUnknown(t.Context(), "original-unknown"); err != nil {
					t.Fatal(err)
				}
			}
			if out, err := e.ReleaseWriter(t.Context(), subject, id, "guarded-release", confirmed); err == nil {
				t.Fatal("unsafe release accepted", out)
			}
			if p.releases.Load() != 0 {
				t.Fatal("guard allowed provider mutation")
			}
		})
	}
}

func TestV2WriterReleaseCrashReservationSurvivesDatabaseReopen(t *testing.T) {
	store, e, p, id, root := releaseFixture(t)
	b, err := store.Engine().Binding(t.Context(), "sub-1", id)
	if err != nil {
		t.Fatal(err)
	}
	ws, err := e.Workspaces.Revalidate(t.Context(), "sub-1", b.WorkspaceID)
	if err != nil {
		t.Fatal(err)
	}
	carrier, _, err := e.Controllers.Resolve(t.Context(), "sub-1", b.ControllerBindingID)
	if err != nil {
		t.Fatal(err)
	}
	before, _ := provider.ValidateWriterStateV2(p.writer, "ws-prov-1")
	a, dispatch, err := store.Engine().BeginV2Release(t.Context(), provider.Bound{Binding: b, Workspace: ws, Carrier: carrier}, "crash-before-or-after-send", 7, before)
	if err != nil || !dispatch {
		t.Fatal(a, dispatch, err)
	}
	// Simulate process death before dispatch completion was recorded.
	if err = store.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := storage.Open(t.Context(), filepath.Join(root, "gul.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	other := engine.New(reopened.Engine(), nil, nil, nil)
	other.AttachV2(p, e.V2Store, e.Workspaces, e.Controllers, nil, e.ProvisioningFile)
	if err = other.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := other.Stop(ctx); err != nil {
			t.Error(err)
		}
	})
	same, err := other.ReleaseWriter(t.Context(), "sub-1", id, "crash-before-or-after-send", true)
	if err != nil || same.Status != "unknown" {
		t.Fatal("startup lost original reservation", same, err)
	}
	if _, err = other.ReleaseWriter(t.Context(), "sub-1", id, "new-key-after-restart", true); err == nil {
		t.Fatal("new key replayed crash-uncertain release")
	}
	got, found, err := reopened.Engine().FindV2Release(t.Context(), "sub-1", id, "crash-before-or-after-send")
	if err != nil || !found || got.State != "outcome_unknown" || !got.WriterDispatchFinished || got.WriterRunRevisionBefore != 7 {
		t.Fatal("reservation lost on reopen", got, err)
	}
	if p.releases.Load() != 0 {
		t.Fatal("recovery dispatched an RPC")
	}
}
