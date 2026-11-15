package engine_test

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"connectrpc.com/connect"
	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	session "github.com/rootkernel/gul/internal/controller/model"
	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/provider"
	"github.com/rootkernel/gul/internal/storage"
	"github.com/rootkernel/gul/internal/workspace"
)

type preflightPort struct {
	*lifecyclePort
	stage             provider.ReadStage
	failure           error
	afterCapabilities func()
}

func (p *preflightPort) GetCapabilities(ctx context.Context, q *pb.GetCapabilitiesRequest) (*pb.GetCapabilitiesResponse, error) {
	if p.stage == provider.ReadCapabilities {
		return nil, p.failure
	}
	out, err := p.lifecyclePort.GetCapabilities(ctx, q)
	if p.afterCapabilities != nil {
		next := p.afterCapabilities
		p.afterCapabilities = nil
		next()
	}
	return out, err
}
func (p *preflightPort) GetRun(ctx context.Context, q *pb.GetRunRequest) (*pb.GetRunResponse, error) {
	if p.stage == provider.ReadRun {
		return nil, p.failure
	}
	return p.lifecyclePort.GetRun(ctx, q)
}
func (p *preflightPort) VerifyController(ctx context.Context, q *pb.VerifyControllerRequest) (*pb.VerifyControllerResponse, error) {
	if p.stage == provider.ReadVerifyController {
		return nil, p.failure
	}
	return p.lifecyclePort.VerifyController(ctx, q)
}
func (p *preflightPort) GetOrchestratedSession(ctx context.Context, q *pb.GetOrchestratedSessionRequest) (*pb.GetOrchestratedSessionResponse, error) {
	if p.stage == provider.ReadAggregate {
		return nil, p.failure
	}
	return p.lifecyclePort.GetOrchestratedSession(ctx, q)
}
func (p *preflightPort) GetWorkspaceWriterStatus(ctx context.Context, q *pb.GetWorkspaceWriterStatusRequest) (*pb.GetWorkspaceWriterStatusResponse, error) {
	if p.stage == provider.ReadWriter {
		return nil, p.failure
	}
	return p.lifecyclePort.GetWorkspaceWriterStatus(ctx, q)
}
func (p *preflightPort) ListPendingInteractions(ctx context.Context, q *pb.ListPendingInteractionsRequest) (*pb.ListPendingInteractionsResponse, error) {
	if p.stage == provider.ReadInteractions {
		return nil, p.failure
	}
	return p.lifecyclePort.ListPendingInteractions(ctx, q)
}

type preflightRepository struct {
	storage.EngineRepository
	stage   provider.ReadStage
	failure error
}

func (r preflightRepository) Get(ctx context.Context, subject, id string) (engine.Summary, error) {
	if r.stage == provider.ReadSession {
		return engine.Summary{}, r.failure
	}
	return r.EngineRepository.Get(ctx, subject, id)
}
func (r preflightRepository) Binding(ctx context.Context, subject, id string) (session.Binding, error) {
	if r.stage == provider.ReadBinding {
		return session.Binding{}, r.failure
	}
	return r.EngineRepository.Binding(ctx, subject, id)
}

type preflightWorkspace struct {
	engine.WorkspaceRevalidator
	failure error
}

func (w preflightWorkspace) Revalidate(context.Context, string, string) (workspace.Attachment, error) {
	return workspace.Attachment{}, w.failure
}

type preflightController struct {
	engine.V2ControllerStore
	failure error
}

func (c preflightController) Resolve(ctx context.Context, subject, id string) (session.Carrier, string, error) {
	if c.failure != nil {
		return session.Carrier{}, "", c.failure
	}
	carrier, _, err := c.V2ControllerStore.Resolve(ctx, subject, id)
	return carrier, "", err
}

func callPreflightAction(e *engine.Engine, ctx context.Context, id, key, kind string) (engine.RunActionResult, error) {
	switch kind {
	case "recover":
		return e.RecoverRun(ctx, "sub-1", id, key)
	case "reconcile":
		return e.ReconcileRun(ctx, "sub-1", id, key)
	default:
		return e.Close(ctx, "sub-1", id, key, true, false)
	}
}
func assertPreflightEffectsAbsent(t *testing.T, store *storage.Store, p *lifecyclePort, id string) {
	t.Helper()
	if p.closeCalls+p.recoverCalls+p.reconcileCalls != 0 {
		t.Fatal("preflight failure dispatched lifecycle mutation")
	}
	if _, found, err := store.Engine().LatestClose(t.Context(), "sub-1", id); err != nil || found {
		t.Fatal("preflight failure allocated lifecycle attempt", found, err)
	}
}

func TestV2ClosePreflightPreservesEveryReadCauseBeforeAnyEffect(t *testing.T) {
	stages := []provider.ReadStage{provider.ReadSession, provider.ReadReadiness, provider.ReadBinding, provider.ReadWorkspace, provider.ReadController, provider.ReadPrincipal, provider.ReadCapabilities, provider.ReadRun, provider.ReadVerifyController, provider.ReadAggregate, provider.ReadWriter, provider.ReadInteractions}
	for _, kind := range []string{"close", "recover", "reconcile"} {
		for _, stage := range stages {
			t.Run(kind+"/"+stage.String(), func(t *testing.T) {
				store, e, base, id, _ := lifecycleFixture(t)
				original := connect.NewError(connect.CodeUnavailable, errors.New("PRIVATE-CARRIER /private/secret"))
				p := &preflightPort{lifecyclePort: base, stage: stage, failure: original}
				e.AttachV2(p, e.V2Store, e.Workspaces, e.Controllers, nil, e.ProvisioningFile)
				switch stage {
				case provider.ReadSession, provider.ReadBinding:
					e.Repo = preflightRepository{store.Engine(), stage, original}
				case provider.ReadReadiness:
					e.Ready = func(context.Context) error { return original }
				case provider.ReadWorkspace:
					e.Workspaces = preflightWorkspace{e.Workspaces, original}
				case provider.ReadController:
					e.Controllers = preflightController{V2ControllerStore: e.Controllers, failure: original}
				case provider.ReadPrincipal:
					e.Controllers = preflightController{V2ControllerStore: e.Controllers}
				}
				_, err := callPreflightAction(e, t.Context(), id, "preflight-key", kind)
				var failure *provider.ReadFailure
				if !errors.As(err, &failure) || failure.Stage != stage {
					t.Fatal("read phase was lost", stage, err)
				}
				if stage != provider.ReadPrincipal {
					var rpc *connect.Error
					if !errors.Is(err, original) || !errors.As(err, &rpc) || rpc != original {
						t.Fatal("original error identity lost", err)
					}
				}
				if strings.Contains(err.Error(), "PRIVATE") || strings.Contains(err.Error(), "/private") {
					t.Fatal("private cause rendered", err)
				}
				assertPreflightEffectsAbsent(t, store, base, id)
			})
		}
	}
}

func TestV2ClosePreflightInvalidProofRemainsClosed(t *testing.T) {
	for _, stage := range []provider.ReadStage{provider.ReadCapabilities, provider.ReadRun, provider.ReadVerifyController, provider.ReadAggregate, provider.ReadWriter, provider.ReadInteractions} {
		t.Run(stage.String(), func(t *testing.T) {
			store, e, base, id, _ := lifecycleFixture(t)
			p := &preflightPort{lifecyclePort: base, stage: stage}
			e.AttachV2(p, e.V2Store, e.Workspaces, e.Controllers, nil, e.ProvisioningFile)
			_, err := e.Close(t.Context(), "sub-1", id, "invalid-proof", true, false)
			var failure *provider.ReadFailure
			if !errors.As(err, &failure) || failure.Stage != stage || failure.Disposition().Action != "OPERATOR_REPAIR" {
				t.Fatal("invalid proof became benign or lost its stage", stage, err)
			}
			assertPreflightEffectsAbsent(t, store, base, id)
		})
	}
}

func TestV2OperatorStatePreservesReadFailureStage(t *testing.T) {
	_, e, base, id, _ := lifecycleFixture(t)
	original := connect.NewError(connect.CodeUnavailable, errors.New("private read failure"))
	p := &preflightPort{lifecyclePort: base, stage: provider.ReadAggregate, failure: original}
	e.AttachV2(p, e.V2Store, e.Workspaces, e.Controllers, nil, e.ProvisioningFile)
	_, err := e.OperatorState(t.Context(), "sub-1", id)
	var failure *provider.ReadFailure
	if !errors.As(err, &failure) || failure.Stage != provider.ReadAggregate || !errors.Is(err, original) {
		t.Fatal("OperatorState swallowed staged cause", err)
	}
}

type interactionPreflightPort struct {
	*interactionPort
	failure error
}

func (p *interactionPreflightPort) GetOrchestratedSession(context.Context, *pb.GetOrchestratedSessionRequest) (*pb.GetOrchestratedSessionResponse, error) {
	return nil, p.failure
}

func assertInteractionReadFailure(t *testing.T, err, original error) {
	t.Helper()
	var failure *provider.ReadFailure
	if !errors.As(err, &failure) || failure.Stage != provider.ReadAggregate || !errors.Is(err, original) {
		t.Fatal("Interaction discarded staged read cause", err)
	}
	if strings.Contains(err.Error(), "PRIVATE") || strings.Contains(err.Error(), "/private") {
		t.Fatal("Interaction rendered private cause", err)
	}
}

func TestV2InteractionPreflightPreservesStageWithoutNewAttempt(t *testing.T) {
	store, e, base, id, _, in := interactionFixture(t, false)
	original := connect.NewError(connect.CodeUnavailable, errors.New("PRIVATE /private/carrier"))
	p := &interactionPreflightPort{interactionPort: base, failure: original}
	e.AttachV2(p, e.V2Store, e.Workspaces, e.Controllers, nil, e.ProvisioningFile)
	_, err := e.ResolveInteraction(t.Context(), "sub-1", id, in)
	assertInteractionReadFailure(t, err, original)
	attempts, err := store.Engine().ListSessionInteractionAttempts(t.Context(), "sub-1", id)
	if err != nil || len(attempts) != 0 || len(base.requests) != 0 {
		t.Fatal("Interaction preflight allocated or dispatched", attempts, err)
	}
}

func TestV2InteractionPreflightPreservesUnknownAttemptWithoutRedispatch(t *testing.T) {
	for _, secret := range []bool{false, true} {
		t.Run(map[bool]string{false: "ordinary", true: "protected"}[secret], func(t *testing.T) {
			store, e, base, id, _, in := interactionFixture(t, secret)
			base.resolve = func(*pb.ResolveInteractionRequest) (*pb.ResolveInteractionResponse, error) {
				return nil, errors.New("lost response")
			}
			first, err := e.ResolveInteraction(t.Context(), "sub-1", id, in)
			if err != nil || first.Attempt.State != "unknown" || len(base.requests) != 1 {
				t.Fatal("fixture did not retain dispatched uncertainty", first, err)
			}
			original := connect.NewError(connect.CodeUnavailable, errors.New("PRIVATE /private/carrier"))
			p := &interactionPreflightPort{interactionPort: base, failure: original}
			e.AttachV2(p, e.V2Store, e.Workspaces, e.Controllers, nil, e.ProvisioningFile)
			action := "RETRY_SAME_KEY"
			replacement := engine.ResolveInteractionInput{}
			if secret {
				action = "REENTER"
				replacement.Decision = "answer"
				replacement.Answers = []engine.QuestionAnswerInput{{QuestionID: "q", Answers: []string{"fresh-protected-answer"}}}
			}
			_, err = e.RecoverInteraction(t.Context(), "sub-1", id, first.Attempt.AttemptID, action, replacement)
			assertInteractionReadFailure(t, err, original)
			attempts, err := store.Engine().ListSessionInteractionAttempts(t.Context(), "sub-1", id)
			if err != nil || len(attempts) != 1 {
				t.Fatal("read failure changed attempt count", attempts, err)
			}
			got := attempts[0]
			before := first.Attempt
			if got.State != "unknown" || got.AttemptID != before.AttemptID || got.IdempotencyKey != before.IdempotencyKey ||
				got.RetryUsed || got.ContainsProtectedInput != secret || !got.CreatedAt.Equal(before.CreatedAt) || len(base.requests) != 1 {
				t.Fatal("read failure changed dispatch uncertainty or replayed", got)
			}
		})
	}
}

func preflightStoredDeadline(t *testing.T, root, operation string) string {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(root, "gul.db")+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var deadline string
	if err = db.QueryRow("SELECT deadline_at FROM mutation_attempt_details WHERE operation_id=?", operation).Scan(&deadline); err != nil {
		t.Fatal(err)
	}
	return deadline
}

func TestV2ClosePreflightCompletionRaceMakesNoRecoveryAttempt(t *testing.T) {
	store, e, base, id, root := lifecycleFixture(t)
	first, err := e.Close(t.Context(), "sub-1", id, "original-close", true, false)
	if err != nil || base.closeCalls != 1 {
		t.Fatal(first, err)
	}
	before, found, err := store.Engine().FindClose(t.Context(), "sub-1", id, "original-close")
	if err != nil || !found {
		t.Fatal(err)
	}
	deadline := preflightStoredDeadline(t, root, before.ID)
	p := &preflightPort{lifecyclePort: base}
	p.afterCapabilities = func() {
		base.guard.Lock()
		defer base.guard.Unlock()
		base.run.Lifecycle = pb.RunLifecycle_RUN_LIFECYCLE_CLOSED
		base.run.StateRevision++
		base.run.Stamp.RunStateRevision = base.run.StateRevision
		base.run.EventCursor = "8"
		base.run.Stamp.CapturedHeadCursor = "8"
		base.run.WriterAuthority.State = pb.WriterAuthorityState_WRITER_AUTHORITY_STATE_NONE
		base.aggregate.Lifecycle = pb.OrchestratedSessionLifecycle_ORCHESTRATED_SESSION_LIFECYCLE_COMPLETED
		base.aggregate.CloseProgress = pb.SessionCloseProgress_SESSION_CLOSE_PROGRESS_COMPLETED
	}
	e.AttachV2(p, e.V2Store, e.Workspaces, e.Controllers, nil, e.ProvisioningFile)
	if _, err = e.RecoverRun(t.Context(), "sub-1", id, "unsent-recovery"); !errors.Is(err, engine.ErrConflict) {
		t.Fatal("completed Close did not refuse stale recovery eligibility", err)
	}
	if _, found, err = store.Engine().FindClose(t.Context(), "sub-1", id, "unsent-recovery"); err != nil || found {
		t.Fatal("unsent recovery got an attempt", err)
	}
	if base.closeCalls != 1 || base.recoverCalls != 0 || base.reconcileCalls != 0 {
		t.Fatal("completion race dispatched another mutation")
	}
	if err = e.ObserveSessionActions(t.Context(), "sub-1", id); err != nil {
		t.Fatal(err)
	}
	after, found, err := store.Engine().FindClose(t.Context(), "sub-1", id, "original-close")
	if err != nil || !found || after.ID != before.ID || after.Outcome.OperationRef != before.Outcome.OperationRef || !after.CreatedAt.Equal(before.CreatedAt) || after.Outcome.Status != engine.CloseConfirmed {
		t.Fatal("original Close identity or terminal settlement changed", after, err)
	}
	if preflightStoredDeadline(t, root, after.ID) != deadline {
		t.Fatal("original Close deadline changed")
	}
}

func TestV2ClosePreflightFailureDoesNotReclassifyDispatchedRecoveryLoss(t *testing.T) {
	store, e, base, id, root := lifecycleFixture(t)
	base.aggregate.RequiredAction = pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_RECOVER_RUN
	first, err := e.RecoverRun(t.Context(), "sub-1", id, "sent-recovery")
	if err != nil || base.recoverCalls != 1 || first.AttemptID == "" {
		t.Fatal(first, err)
	}
	original, found, err := store.Engine().FindClose(t.Context(), "sub-1", id, "sent-recovery")
	if err != nil || !found || !original.DispatchFinished {
		t.Fatal(original, err)
	}
	deadline := preflightStoredDeadline(t, root, original.ID)
	db, err := sql.Open("sqlite", "file:"+filepath.Join(root, "gul.db")+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var beforeState string
	if err = db.QueryRow("SELECT state FROM provider_operation_attempts WHERE operation_id=?", original.ID).Scan(&beforeState); err != nil || beforeState != "outcome_unknown" {
		t.Fatal("response-loss fixture did not retain actual dispatch uncertainty", beforeState, err)
	}
	fault := connect.NewError(connect.CodeUnavailable, errors.New("private read outage"))
	p := &preflightPort{lifecyclePort: base, stage: provider.ReadRun, failure: fault}
	e.AttachV2(p, e.V2Store, e.Workspaces, e.Controllers, nil, e.ProvisioningFile)
	repeated, err := e.RecoverRun(t.Context(), "sub-1", id, "sent-recovery")
	if err != nil || repeated.AttemptID != original.ID || base.recoverCalls != 1 {
		t.Fatal("post-dispatch observation failure replayed or fabricated failure", repeated, err)
	}
	after, _, err := store.Engine().FindClose(t.Context(), "sub-1", id, "sent-recovery")
	if err != nil || after.ID != original.ID || !after.DispatchFinished || after.Outcome.Status != original.Outcome.Status || preflightStoredDeadline(t, root, after.ID) != deadline {
		t.Fatal("dispatch uncertainty or deadline changed", after, err)
	}
	var afterState string
	if err = db.QueryRow("SELECT state FROM provider_operation_attempts WHERE operation_id=?", original.ID).Scan(&afterState); err != nil || afterState != beforeState {
		t.Fatal("read failure erased dispatched recovery uncertainty", afterState, err)
	}
}
