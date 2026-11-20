package engine_test

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"connectrpc.com/connect"
	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/provider"
	"google.golang.org/protobuf/proto"
)

func acceptedLookup(op *pb.OperationRef, runID, turnID string) *pb.LookupOperationResponse {
	subjects := &pb.SubjectIdentities{RunId: proto.String(runID)}
	if turnID != "" {
		subjects.TurnId = proto.String(turnID)
	}
	return &pb.LookupOperationResponse{Result: &pb.LookupOperationResponse_Accepted{Accepted: &pb.AcceptedOperation{
		CurrentOutcome: pb.OperationOutcome_OPERATION_OUTCOME_COMPLETED,
		Receipt: &pb.OperationReceipt{ReceiptId: "receipt-" + op.IdempotencyKey, Operation: op,
			Effect: pb.EffectState_EFFECT_STATE_ACCEPTED, AcceptedInputDigest: "sha256:" + strings.Repeat("a", 64), Subjects: subjects},
	}}}
}

func bindEdgeSession(t *testing.T, e *engine.Engine, p *stubV2Port) engine.CreateSessionResult {
	t.Helper()
	p.startRunFn = func(_ context.Context, req *pb.StartRunRequest) (*pb.StartRunResponse, error) {
		return &pb.StartRunResponse{Run: makeRunProjection("edge-run", "ws-prov-1", req.Controller.ExpectedControllerId,
			req.Controller.ExpectedControllerGeneration, req.RequestedMode, 1, "1", pb.RunLifecycle_RUN_LIFECYCLE_IDLE, false)}, nil
	}
	p.lookupOpFn = func(_ context.Context, req *pb.LookupOperationRequest) (*pb.LookupOperationResponse, error) {
		return acceptedLookup(req.Operation, "edge-run", "edge-turn"), nil
	}
	out, err := e.CreateSession(t.Context(), "sub-1", engine.CreateSessionInput{WorkspaceID: "ws-local-1", Mode: "can_edit", ClientAttemptID: "edge-create"})
	if err != nil || out.Session == nil || out.Creation.State != "accepted" {
		t.Fatal("session fixture did not bind", err)
	}
	p.getRunFn = func(_ context.Context, _ *pb.GetRunRequest) (*pb.GetRunResponse, error) {
		return &pb.GetRunResponse{Run: makeRunProjection("edge-run", "ws-prov-1", out.Creation.ControllerID,
			out.Creation.ControllerGen, pb.CreationMode_CREATION_MODE_WRITABLE, 1, "1", pb.RunLifecycle_RUN_LIFECYCLE_IDLE, false)}, nil
	}
	return out
}

func TestEngineMutationFailureBranchesKeepExactIdentity(t *testing.T) {
	for _, kind := range []string{"creation", "submit"} {
		for _, row := range []struct {
			name, state, substate string
			class                 pb.FailureClassification
			effect                pb.EffectState
			action                pb.RequiredClientAction
			malformed, mismatch   bool
		}{
			{"retry", "rejected", "retry_same_key", pb.FailureClassification_FAILURE_CLASSIFICATION_RETRY_SAME_KEY, pb.EffectState_EFFECT_STATE_NONE, pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_RETRY_EXACT_IDEMPOTENCY_KEY, false, false},
			{"recovery", "unknown", "recovery_needed", pb.FailureClassification_FAILURE_CLASSIFICATION_RECOVERY_NEEDED, pb.EffectState_EFFECT_STATE_UNRESOLVED, pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_RECONCILE_OPERATION, false, false},
			{"missing-detail", "unknown", "none", 0, 0, 0, true, false},
			{"mismatched-identity", "unknown", "none", pb.FailureClassification_FAILURE_CLASSIFICATION_REJECTED, pb.EffectState_EFFECT_STATE_NONE, pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_REFRESH_SNAPSHOT, false, true},
		} {
			t.Run(kind+"/"+row.name, func(t *testing.T) {
				store, e, p, _, _, _, _ := newV2EngineHarness(t)
				failure := func(op *pb.OperationRef) error {
					if row.malformed {
						return connect.NewError(connect.CodeUnknown, errors.New("untyped failure"))
					}
					if row.mismatch {
						op = proto.Clone(op).(*pb.OperationRef)
						op.IdempotencyKey = "different-original"
					}
					return makeDolgoraeConnectError(connect.CodeAborted, op, op.OperationKind, row.class, row.effect, row.action, "RUN_STATE_CONFLICT")
				}
				if kind == "creation" {
					p.startRunFn = func(_ context.Context, q *pb.StartRunRequest) (*pb.StartRunResponse, error) {
						principal, _ := provider.PrincipalRef(q.Controller.ExpectedControllerId, "inst-1", "interactive_client", "sub-1")
						return nil, failure(provider.StartRunOperationRef(principal, "ws-prov-1", q.IdempotencyKey, 1))
					}
					out, err := e.CreateSession(t.Context(), "sub-1", engine.CreateSessionInput{WorkspaceID: "ws-local-1", Mode: "can_edit", ClientAttemptID: "classify-create"})
					if err != nil || out.Creation.State != row.state || out.Creation.Substate != row.substate {
						t.Fatalf("unexpected creation classification: state=%s substate=%s err=%v", out.Creation.State, out.Creation.Substate, err)
					}
					retained, err := store.Engine().GetCreationAttempt(t.Context(), "sub-1", "classify-create")
					if err != nil || retained.IdempotencyKey == "" || len(p.startRequests) != 1 {
						t.Fatal("original creation was not retained")
					}
				} else {
					created := bindEdgeSession(t, e, p)
					draft, err := e.SaveDraft(t.Context(), "sub-1", created.Session.ID, 0, "classification prompt")
					if err != nil {
						t.Fatal(err)
					}
					p.submitTurnFn = func(_ context.Context, q *pb.SubmitTurnRequest) (*pb.SubmitTurnAccepted, error) {
						principal, _ := provider.PrincipalRef(q.Controller.ExpectedControllerId, "inst-1", "interactive_client", "sub-1")
						return nil, failure(provider.SubmitTurnOperationRef(principal, "ws-prov-1", "edge-run", q.IdempotencyKey, 1))
					}
					out, err := e.Submit(t.Context(), "sub-1", created.Session.ID, draft.Revision, "classify-submit", "")
					if err != nil || out.Attempt.State != row.state || out.Attempt.Substate != row.substate || !out.Attempt.Locked {
						t.Fatalf("unexpected submit classification: state=%s substate=%s locked=%v err=%v", out.Attempt.State, out.Attempt.Substate, out.Attempt.Locked, err)
					}
					if len(p.submitRequests) != 1 || out.Draft.Content != "classification prompt" {
						t.Fatal("classification changed payload or retried automatically")
					}
				}
			})
		}
	}
}

func TestEngineLookupRefusalPermissionAndNamedRecovery(t *testing.T) {
	for _, kind := range []string{"creation", "submit"} {
		for _, outcome := range []string{"not-permitted", "permitted", "unresolved"} {
			t.Run(kind+"/"+outcome, func(t *testing.T) {
				store, e, p, _, _, _, _ := newV2EngineHarness(t)
				var creation engine.CreateSessionResult
				var submission engine.SubmitResult
				var err error
				lost := connect.NewError(connect.CodeUnavailable, errors.New("lost"))
				if kind == "creation" {
					p.startRunFn = func(context.Context, *pb.StartRunRequest) (*pb.StartRunResponse, error) { return nil, lost }
					creation, err = e.CreateSession(t.Context(), "sub-1", engine.CreateSessionInput{WorkspaceID: "ws-local-1", Mode: "can_edit", ClientAttemptID: "lookup-create"})
				} else {
					creation = bindEdgeSession(t, e, p)
					var d engine.Draft
					d, err = e.SaveDraft(t.Context(), "sub-1", creation.Session.ID, 0, "preserved")
					if err != nil {
						t.Fatal(err)
					}
					p.submitTurnFn = func(context.Context, *pb.SubmitTurnRequest) (*pb.SubmitTurnAccepted, error) { return nil, lost }
					submission, err = e.Submit(t.Context(), "sub-1", creation.Session.ID, d.Revision, "lookup-submit", "")
				}
				if err != nil {
					t.Fatal(err)
				}
				p.lookupOpFn = func(_ context.Context, q *pb.LookupOperationRequest) (*pb.LookupOperationResponse, error) {
					if outcome == "unresolved" {
						return &pb.LookupOperationResponse{Result: &pb.LookupOperationResponse_Unresolved{Unresolved: &pb.UnresolvedOperation{Operation: q.Operation, Effect: pb.EffectState_EFFECT_STATE_UNRESOLVED, RequiredAction: pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_RESTORE_STATE}}}, nil
					}
					return &pb.LookupOperationResponse{Result: &pb.LookupOperationResponse_NotAccepted{NotAccepted: &pb.NotAcceptedOperation{Operation: q.Operation, InputDigest: "sha256:" + strings.Repeat("b", 64), DefinitiveRefusalCode: "RUN_STATE_CONFLICT", OriginalKeyRetryPermitted: outcome == "permitted"}}}, nil
				}
				if kind == "creation" {
					got, err := e.RecoverCreation(t.Context(), "sub-1", "lookup-create", "CHECK_STATUS")
					if err != nil {
						t.Fatal(err)
					}
					if outcome == "unresolved" {
						if got.Creation.State != "unknown" || got.Creation.Substate != "recovery_needed" || got.Creation.RefusalAction != "REQUIRED_CLIENT_ACTION_RESTORE_STATE" {
							t.Fatal("named recovery lost")
						}
						return
					}
					if got.Creation.RetryAllowed != (outcome == "permitted") {
						t.Fatal("provider retry permission not preserved")
					}
					if outcome == "not-permitted" {
						if _, err := store.Engine().ClaimCreationRetry(t.Context(), "sub-1", "lookup-create"); !errors.Is(err, engine.ErrConflict) {
							t.Fatal("durable guard permitted forbidden retry")
						}
						_, _ = e.RecoverCreation(t.Context(), "sub-1", "lookup-create", "RETRY_SAME_KEY")
						if len(p.startRequests) != 1 {
							t.Fatal("forbidden resend")
						}
						return
					}
					// A retry receives authoritative acceptance under the exact original key.
					key := p.startRequests[0].IdempotencyKey
					p.startRunFn = func(_ context.Context, q *pb.StartRunRequest) (*pb.StartRunResponse, error) {
						if q.IdempotencyKey != key {
							t.Fatal("retry changed original key")
						}
						return &pb.StartRunResponse{Run: makeRunProjection("retry-run", "ws-prov-1", q.Controller.ExpectedControllerId, 1, q.RequestedMode, 1, "1", pb.RunLifecycle_RUN_LIFECYCLE_IDLE, false)}, nil
					}
					p.lookupOpFn = func(_ context.Context, q *pb.LookupOperationRequest) (*pb.LookupOperationResponse, error) {
						return acceptedLookup(q.Operation, "retry-run", ""), nil
					}
					retried, err := e.RecoverCreation(t.Context(), "sub-1", "lookup-create", "RETRY_SAME_KEY")
					if err != nil || retried.Creation.State != "accepted" || !retried.Creation.RetryUsed || len(p.startRequests) != 2 {
						t.Fatal("permitted exact creation retry did not converge", err)
					}
					_, err = e.RecoverCreation(t.Context(), "sub-1", "lookup-create", "RETRY_SAME_KEY")
					if err != nil || len(p.startRequests) != 2 {
						t.Fatal("accepted retry dispatched again")
					}
				} else {
					got, err := e.ResolveUnknownSubmit(t.Context(), "sub-1", creation.Session.ID, submission.Attempt.AttemptID, "CHECK_STATUS")
					if err != nil {
						t.Fatal(err)
					}
					if outcome == "unresolved" {
						if !got.Attempt.Locked || got.Attempt.Substate != "recovery_needed" || got.Attempt.RefusalAction != "REQUIRED_CLIENT_ACTION_RESTORE_STATE" {
							t.Fatal("submit named recovery lost")
						}
					} else if got.Attempt.Locked != (outcome == "permitted") || got.Attempt.ReplayAllowed != (outcome == "permitted") {
						t.Fatal("submit refusal permission/lock lost")
					}
					if len(p.submitRequests) != 1 || got.Draft.Content != "preserved" {
						t.Fatal("lookup sent or destroyed draft")
					}
				}
			})
		}
	}
}

type startReconciliationFixture struct {
	*stubV2Port
	reconcile func(*pb.ReconcileStartOperationRequest) (*pb.LookupOperationResponse, error)
}

func (p startReconciliationFixture) SupportsStartReconciliation() bool { return true }

func (p startReconciliationFixture) ReconcileStartOperation(_ context.Context, q *pb.ReconcileStartOperationRequest) (*pb.LookupOperationResponse, error) {
	return p.reconcile(q)
}

func TestEngineReconcileUnknownCreation(t *testing.T) {
	for _, outcome := range []string{"closed", "lost-closure-response", "wrong-scope", "accepted", "old-provider"} {
		t.Run(outcome, func(t *testing.T) {
			store, e, p, ws, ctrl, writeStore, base := newV2EngineHarness(t)
			ctx := t.Context()
			attachment := ws.attachments["sub-1\x00ws-local-1"]
			attachment.ID = "reconcile-workspace"
			attachment.ProviderID = strings.Repeat("a", 64)
			attachment.CanonicalRoot = filepath.Join(base, "reconcile-workspace")
			attachment.FileInode = "2"
			if err := os.Mkdir(attachment.CanonicalRoot, 0700); err != nil {
				t.Fatal(err)
			}
			ws.attachments["sub-1\x00"+attachment.ID] = attachment
			if err := store.Presentation().CreateAttachment(ctx, attachment); err != nil {
				t.Fatal(err)
			}
			provisioning := writeProvisioningFile(t, base, makeProvisioningSnapshot(
				attachment.ProviderID, attachment.CanonicalRoot, pb.CreationMode_CREATION_MODE_WRITABLE, "gpt-5", "medium"))
			var original *pb.OperationRef
			p.startRunFn = func(_ context.Context, q *pb.StartRunRequest) (*pb.StartRunResponse, error) {
				principal, _ := provider.PrincipalRef(q.Controller.ExpectedControllerId, "inst-1", "interactive_client", "sub-1")
				original = provider.StartRunOperationRef(principal, attachment.ProviderID, q.IdempotencyKey, 1)
				return nil, makeDolgoraeConnectError(connect.CodeInternal, original, original.OperationKind,
					pb.FailureClassification_FAILURE_CLASSIFICATION_UNKNOWN, pb.EffectState_EFFECT_STATE_UNRESOLVED,
					pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_RECONCILE_OPERATION, "INTERNAL_ERROR")
			}
			closure := func(op *pb.OperationRef) *pb.LookupOperationResponse {
				return &pb.LookupOperationResponse{Result: &pb.LookupOperationResponse_ClosedWithoutAcceptance{
					ClosedWithoutAcceptance: &pb.ClosedStartOperation{
						Operation: op, ClosureReceiptDigest: "sha256:" + strings.Repeat("b", 64),
						DurableWatermark: 1, OriginalKeyPermanentlyClosed: true,
					},
				}}
			}
			calls := 0
			var port provider.PublicV2Port = p
			if outcome != "old-provider" {
				port = startReconciliationFixture{p, func(q *pb.ReconcileStartOperationRequest) (*pb.LookupOperationResponse, error) {
					calls++
					if !proto.Equal(q.Operation, original) || !proto.Equal(q.Controller, p.startRequests[0].Controller) {
						t.Fatal("reconciliation changed original authority")
					}
					switch outcome {
					case "lost-closure-response":
						return nil, connect.NewError(connect.CodeUnavailable, errors.New("lost closure response"))
					case "wrong-scope":
						wrong := proto.Clone(original).(*pb.OperationRef)
						wrong.IdempotencyKey += "-other"
						return closure(wrong), nil
					case "accepted":
						return acceptedLookup(original, "recovered-run", ""), nil
					default:
						return closure(original), nil
					}
				}}
			}
			e.AttachV2(port, writeStore, ws, ctrl, nil, provisioning)
			p.lookupOpFn = func(_ context.Context, q *pb.LookupOperationRequest) (*pb.LookupOperationResponse, error) {
				if outcome == "lost-closure-response" && calls > 0 {
					return closure(q.Operation), nil
				}
				return &pb.LookupOperationResponse{Result: &pb.LookupOperationResponse_Unresolved{Unresolved: &pb.UnresolvedOperation{
					Operation: q.Operation, Effect: pb.EffectState_EFFECT_STATE_UNRESOLVED,
					RequiredAction: pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_RESTORE_STATE,
				}}}, nil
			}
			input := engine.CreateSessionInput{WorkspaceID: attachment.ID, Mode: "can_edit", ClientAttemptID: "unknown-start", InitialPrompt: "Preserved prompt"}
			first, err := e.CreateSession(ctx, "sub-1", input)
			if err != nil || first.Creation.State != "unknown" || first.Creation.ReconcileAllowed != (outcome != "old-provider") {
				t.Fatalf("creation: %+v, %v", first.Creation, err)
			}
			check, err := e.RecoverCreation(ctx, "sub-1", input.ClientAttemptID, "CHECK_STATUS")
			if err != nil || calls != 0 || check.Creation.RefusalCode != "INTERNAL_ERROR" ||
				check.Creation.RefusalAction != "REQUIRED_CLIENT_ACTION_RECONCILE_OPERATION" {
				t.Fatalf("lookup changed original diagnostics or dispatched reconciliation: %+v, %v", check.Creation, err)
			}
			p.getRunFn = func(_ context.Context, q *pb.GetRunRequest) (*pb.GetRunResponse, error) {
				return &pb.GetRunResponse{Run: makeRunProjection(q.GetRun().GetRunId(), attachment.ProviderID, first.Creation.ControllerID,
					1, pb.CreationMode_CREATION_MODE_WRITABLE, 1, "1", pb.RunLifecycle_RUN_LIFECYCLE_IDLE, false)}, nil
			}
			result, err := e.RecoverCreation(ctx, "sub-1", input.ClientAttemptID, "RECONCILE_START")
			if outcome == "old-provider" {
				if !errors.Is(err, engine.ErrConflict) || calls != 0 {
					t.Fatalf("unsupported capability reached reconciliation: %v", err)
				}
				return
			}
			if err != nil || calls != 1 {
				t.Fatalf("reconcile: %v, calls=%d", err, calls)
			}
			if len(p.startRequests) != 1 || len(p.submitRequests) != 0 {
				t.Fatal("recovery dispatched a start or turn")
			}
			switch outcome {
			case "accepted":
				if result.Creation.State != "accepted" || result.Session == nil || result.Draft == nil || result.Draft.Content != input.InitialPrompt {
					t.Fatal("accepted Run or initial draft was not recovered")
				}
				return
			case "wrong-scope", "lost-closure-response":
				if result.Creation.State != "unknown" || result.Creation.RetryAllowed || result.Creation.DiscardAllowed {
					t.Fatal("unverified closure changed the attempt")
				}
				if outcome == "wrong-scope" {
					return
				}
				result, err = e.RecoverCreation(ctx, "sub-1", input.ClientAttemptID, "CHECK_STATUS")
				if err != nil || calls != 1 {
					t.Fatalf("read-only recovery of lost closure: %v", err)
				}
			}
			if !result.Creation.ClosedWithoutAcceptance() ||
				result.Creation.RetryAllowed || !result.Creation.DiscardAllowed || result.Creation.InitialPrompt != input.InitialPrompt {
				t.Fatal("verified closure did not preserve the draft or disable original dispatch")
			}
			reopened := engine.New(store.Engine(), nil, nil, nil)
			reopened.AttachV2(port, writeStore, ws, ctrl, nil, provisioning)
			repeat, err := reopened.RecoverCreation(ctx, "sub-1", input.ClientAttemptID, "RECONCILE_START")
			if err != nil || !repeat.Creation.ClosedWithoutAcceptance() || calls != 1 {
				t.Fatal("stored closure did not survive reopening", err)
			}
			if _, err = reopened.RecoverCreation(ctx, "sub-1", input.ClientAttemptID, "RETRY_SAME_KEY"); !errors.Is(err, engine.ErrConflict) {
				t.Fatal("closed original key was eligible for replay", err)
			}
			repeatedCreate, err := reopened.CreateSession(ctx, "sub-1", input)
			if err != nil || !repeatedCreate.Creation.ClosedWithoutAcceptance() || len(p.startRequests) != 1 {
				t.Fatal("repeating CreateSession dispatched the closed key", err)
			}
			retired, err := reopened.RecoverCreation(ctx, "sub-1", input.ClientAttemptID, "DISCARD_REFUSED")
			if err != nil || retired.Creation.State != "retired" || !retired.Creation.ClosedWithoutAcceptance() {
				t.Fatal("explicit draft restoration did not retain the closure record", err)
			}
			carrier, err := store.Presentation().ControllerCredential(ctx, "sub-1", first.Creation.CredentialID)
			if err != nil || carrier.AllocationStarted {
				t.Fatal("closed and retired key still fences the original local carrier", err)
			}
		})
	}
}

func TestEngineExactReplayRetryBudgetExhaustion(t *testing.T) {
	_, e, p, _, _, _, _ := newV2EngineHarness(t)
	created := bindEdgeSession(t, e, p)
	d, err := e.SaveDraft(t.Context(), "sub-1", created.Session.ID, 0, "frozen retry prompt")
	if err != nil {
		t.Fatal(err)
	}
	p.submitTurnFn = func(_ context.Context, q *pb.SubmitTurnRequest) (*pb.SubmitTurnAccepted, error) {
		principal, _ := provider.PrincipalRef(q.Controller.ExpectedControllerId, "inst-1", "interactive_client", "sub-1")
		op := provider.SubmitTurnOperationRef(principal, "ws-prov-1", "edge-run", q.IdempotencyKey, 1)
		return nil, makeDolgoraeConnectError(connect.CodeAborted, op, op.OperationKind, pb.FailureClassification_FAILURE_CLASSIFICATION_RETRY_SAME_KEY, pb.EffectState_EFFECT_STATE_NONE, pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_RETRY_EXACT_IDEMPOTENCY_KEY, "RUN_STATE_CONFLICT")
	}
	first, err := e.Submit(t.Context(), "sub-1", created.Session.ID, d.Revision, "budget-submit", "")
	if err != nil || first.Attempt.Substate != "retry_same_key" || !first.Attempt.Locked {
		t.Fatal("first retry instruction lost", err)
	}
	p.lookupOpFn = func(_ context.Context, q *pb.LookupOperationRequest) (*pb.LookupOperationResponse, error) {
		return &pb.LookupOperationResponse{Result: &pb.LookupOperationResponse_Absent{Absent: &pb.AbsentOperation{Operation: q.Operation, CompleteAuthoritativeLookup: true, RetainedNamespaceFence: "retained-fence"}}}, nil
	}
	replayed, err := e.ResolveUnknownSubmit(t.Context(), "sub-1", created.Session.ID, first.Attempt.AttemptID, "REPLAY_EXACT")
	if err != nil || !replayed.Attempt.RetryUsed || replayed.Attempt.Locked || replayed.Attempt.State != "rejected" {
		t.Fatal("definitive retry exhaustion did not settle original attempt", err)
	}
	if len(p.submitRequests) != 2 || p.submitRequests[0].IdempotencyKey != p.submitRequests[1].IdempotencyKey || p.submitRequests[1].Message != "frozen retry prompt" {
		t.Fatal("exact retry changed identity or payload")
	}
	_, _ = e.ResolveUnknownSubmit(t.Context(), "sub-1", created.Session.ID, first.Attempt.AttemptID, "REPLAY_EXACT")
	if len(p.submitRequests) != 2 {
		t.Fatal("retry budget dispatched a third mutation")
	}
}

func TestEngineSendEligibilityMatrix(t *testing.T) {
	base := engine.Summary{Health: "READY", Mode: "can_edit", Snapshot: provider.Snapshot{Lifecycle: "RUN_LIFECYCLE_IDLE", Revision: 1}}
	for _, row := range []struct {
		name   string
		mutate func(*engine.Summary)
		open   *engine.SubmitAttempt
		want   bool
	}{
		{"idle", func(*engine.Summary) {}, nil, true},
		{"read-only", func(s *engine.Summary) { s.Mode = "read_only" }, nil, true},
		{"history-degraded", func(s *engine.Summary) { s.HistoryStatus = "degraded" }, nil, true},
		{"offline", func(s *engine.Summary) { s.Health = "OFFLINE" }, nil, false},
		{"active", func(s *engine.Summary) { s.Snapshot.Active = true }, nil, false},
		{"approval", func(s *engine.Summary) { s.Snapshot.Pending = 1 }, nil, false},
		{"attention", func(s *engine.Summary) { s.Snapshot.Attention = true }, nil, false},
		{"closed", func(s *engine.Summary) { s.Snapshot.Closed = true }, nil, false},
		{"legacy-manual", func(s *engine.Summary) { s.ManualResolution = true }, nil, false},
		{"unknown-mode", func(s *engine.Summary) { s.Mode = "unknown" }, nil, false},
		{"zero-revision", func(s *engine.Summary) { s.Snapshot.Revision = 0 }, nil, false},
		{"non-idle", func(s *engine.Summary) { s.Snapshot.Lifecycle = "RUN_LIFECYCLE_RECONCILIATION_REQUIRED" }, nil, false},
		{"locked", func(*engine.Summary) {}, &engine.SubmitAttempt{Locked: true}, false},
		{"pending", func(*engine.Summary) {}, &engine.SubmitAttempt{State: "pending"}, false},
		{"unknown", func(*engine.Summary) {}, &engine.SubmitAttempt{State: "unknown"}, false},
		{"refused", func(*engine.Summary) {}, &engine.SubmitAttempt{State: "rejected"}, true},
	} {
		t.Run(row.name, func(t *testing.T) {
			s := base
			row.mutate(&s)
			if got := (&engine.Engine{}).SendEligible(s, row.open); got != row.want {
				t.Fatalf("eligible=%v want=%v", got, row.want)
			}
		})
	}
}

func TestEngineWriteCanariesStayOutOfAttemptMetadataAndLogs(t *testing.T) {
	_, e, p, _, _, _, root := newV2EngineHarness(t)
	var logs bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(previous) })
	const promptCanary = "PRIVATE-PROMPT-CANARY-E16"
	const credentialCanary = "PRIVATE-CAPABILITY-CANARY-E16"
	created := bindEdgeSession(t, e, p)
	d, err := e.SaveDraft(t.Context(), "sub-1", created.Session.ID, 0, promptCanary)
	if err != nil {
		t.Fatal(err)
	}
	p.submitTurnFn = func(context.Context, *pb.SubmitTurnRequest) (*pb.SubmitTurnAccepted, error) {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New(credentialCanary))
	}
	out, err := e.Submit(t.Context(), "sub-1", created.Session.ID, d.Revision, "canary-submit", "")
	if err != nil || out.Attempt.State != "unknown" {
		t.Fatal("canary attempt did not persist")
	}
	_, err = e.SaveDraft(t.Context(), "sub-1", created.Session.ID, d.Revision, promptCanary)
	if err != nil {
		t.Fatal(err)
	}
	_, err = e.ResolveUnknownSubmit(t.Context(), "sub-1", created.Session.ID, out.Attempt.AttemptID, "CHECK_STATUS")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = e.Submit(t.Context(), "sub-1", created.Session.ID, d.Revision+1, "canary-submit", ""); !errors.Is(err, engine.ErrConflict) {
		t.Fatal("changed payload binding reused browser intent")
	}
	next, err := e.Submit(t.Context(), "sub-1", created.Session.ID, d.Revision+1, "distinct-same-text", "")
	if err != nil || next.Attempt.AttemptID == out.Attempt.AttemptID || next.Attempt.IdempotencyKey == out.Attempt.IdempotencyKey || len(p.submitRequests) != 2 {
		t.Fatal("same text after resolution did not create a distinct operation")
	}
	db, err := sql.Open("sqlite", "file:"+filepath.Join(root, "gul.db")+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, table := range []string{"creation_attempts", "creation_attempt_details", "submit_attempts", "submit_attempt_details", "submit_attempt_attachments", "session_submit_locks"} {
		rows, err := db.QueryContext(t.Context(), "SELECT * FROM "+table)
		if err != nil {
			t.Fatal(err)
		}
		cols, err := rows.Columns()
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			values := make([]any, len(cols))
			ptrs := make([]any, len(cols))
			for i := range values {
				ptrs[i] = &values[i]
			}
			if err := rows.Scan(ptrs...); err != nil {
				t.Fatal(err)
			}
			for _, v := range values {
				var text string
				switch v := v.(type) {
				case string:
					text = v
				case []byte:
					text = string(v)
				}
				for _, secret := range []string{promptCanary, credentialCanary, "CANARY-CARRIER-PATH"} {
					if strings.Contains(text, secret) {
						t.Fatal("private canary in forbidden attempt metadata")
					}
				}
			}
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		rows.Close()
	}
	for _, secret := range []string{promptCanary, credentialCanary, "CANARY-CARRIER-PATH"} {
		if strings.Contains(logs.String(), secret) {
			t.Fatal("private canary in logs")
		}
	}
	draft, err := e.GetDraft(t.Context(), "sub-1", created.Session.ID)
	if err != nil || draft.Content != promptCanary {
		t.Fatal("canary scan erased an allowed private draft")
	}
}
