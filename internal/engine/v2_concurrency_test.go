package engine_test

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"connectrpc.com/connect"
	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/provider"
	"github.com/rootkernel/gul/internal/storage"
)

func TestV2InteractionTwoClientsConvergeToFirstProviderAcceptance(t *testing.T) {
	store, e, p, id, _, _ := interactionFixture(t, false)
	other := engine.New(store.Engine(), nil, nil, nil)
	other.AttachV2(p, e.V2Store, e.Workspaces, e.Controllers, nil, e.ProvisioningFile)
	accepted := 0
	p.resolve = func(q *pb.ResolveInteractionRequest) (*pb.ResolveInteractionResponse, error) {
		if p.card.Summary.Status == pb.InteractionStatus_INTERACTION_STATUS_RESOLVED {
			principal, _ := provider.PrincipalRef(q.Controller.ExpectedControllerId, "inst-1", "interactive_client", "sub-1")
			op := provider.ResolveInteractionOperationRef(principal, "ws-prov-1", "edge-run", q.IdempotencyKey, q.Controller.ExpectedControllerGeneration)
			return nil, makeDolgoraeConnectError(connect.CodeFailedPrecondition, op, pb.OperationKind_OPERATION_KIND_RESOLVE_INTERACTION, pb.FailureClassification_FAILURE_CLASSIFICATION_REJECTED, pb.EffectState_EFFECT_STATE_NONE, pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_REFETCH_INTERACTION, "INTERACTION_ALREADY_RESOLVED")
		}
		accepted++
		p.card.Summary.Status = pb.InteractionStatus_INTERACTION_STATUS_RESOLVED
		return &pb.ResolveInteractionResponse{InteractionId: q.InteractionId, Status: pb.InteractionStatus_INTERACTION_STATUS_RESOLVED, ResolutionReceipt: "first-provider-receipt"}, nil
	}
	var wg sync.WaitGroup
	start := make(chan struct{})
	results := make([]engine.ResolveInteractionResult, 2)
	errs := make([]error, 2)
	for i, client := range []*engine.Engine{e, other} {
		wg.Add(1)
		go func(i int, client *engine.Engine) {
			defer wg.Done()
			<-start
			in := engine.ResolveInteractionInput{ClientAttemptID: []string{"client-one", "client-two"}[i], InteractionID: "input-1", ExpectedInteractionRevision: 4, ExpectedRunRevision: 7, ExpectedTurnID: "turn-active", ExpectedThreadGeneration: 2, Decision: "answer", Answers: []engine.QuestionAnswerInput{{QuestionID: "q", Answers: []string{[]string{"one", "two"}[i]}}}}
			results[i], errs[i] = client.ResolveInteraction(t.Context(), "sub-1", id, in)
		}(i, client)
	}
	close(start)
	wg.Wait()
	if accepted != 1 {
		t.Fatal("provider accepted multiple clients", accepted)
	}
	success := 0
	for i := range results {
		if errs[i] == nil && results[i].Attempt.State == "accepted" {
			success++
		}
	}
	if success != 1 {
		t.Fatal("first acceptance was not retained", errs)
	}
	for _, client := range []*engine.Engine{e, other} {
		card, err := client.InteractionCard(t.Context(), "sub-1", id, "input-1")
		if err != nil || card.Status != "resolved" || card.ResolutionState != "resolved_elsewhere" || card.Supported {
			t.Fatal("clients failed to converge on resolved provider card", err)
		}
	}
}

type failingInterruptSave struct{ storage.EngineRepository }

func (failingInterruptSave) FinishInterrupt(context.Context, string, string) error {
	return errors.New("injected completion persistence failure")
}
func TestV2UnscopedWhitespaceUnknownBlocksSubmit(t *testing.T) {
	_, e, p, _, _, _, root := newV2EngineHarness(t)
	created := bindEdgeSession(t, e, p)
	d, err := e.SaveDraft(t.Context(), "sub-1", created.Session.ID, 0, "retained draft")
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", filepath.Join(root, "gul.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(`INSERT INTO provider_operation_attempts(operation_id,subject_id,operation_kind,request_sha256,replay_available,controller_references,state,created_at)VALUES('unscoped','sub-1','legacy',?,0,'[ ]','outcome_unknown','2026-11-08T00:00:00Z')`, strings.Repeat("a", 64)); err != nil {
		t.Fatal(err)
	}
	if _, err = e.Submit(t.Context(), "sub-1", created.Session.ID, d.Revision, "new-submit", ""); !errors.Is(err, engine.ErrAttemptLocked) || len(p.submitRequests) != 0 {
		t.Fatal("unscoped valid empty JSON bypassed admission", err)
	}
}
func TestV2InterruptPersistenceFailureRestartNeverResends(t *testing.T) {
	store, e, p, id, root := lifecycleFixture(t)
	p.run.ActiveTurn = &pb.TurnProjection{TurnId: "captured"}
	e.Repo = failingInterruptSave{store.Engine()}
	out, err := e.Interrupt(t.Context(), "sub-1", id, "interrupted-save", true)
	if err == nil || out.Status != "unknown" || p.interruptCalls != 1 {
		t.Fatal("missing persistence failure", err)
	}
	reopened, err := storage.Open(t.Context(), filepath.Join(root, "gul.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	other := engine.New(reopened.Engine(), nil, nil, nil)
	other.AttachV2(p, e.V2Store, e.Workspaces, e.Controllers, nil, e.ProvisioningFile)
	recovered, err := other.Interrupt(t.Context(), "sub-1", id, "interrupted-save", true)
	if err != nil || recovered.Status != "unknown" || recovered.AttemptID != out.AttemptID || p.interruptCalls != 1 {
		t.Fatal("restart resent tokenless interrupt", err)
	}
}
