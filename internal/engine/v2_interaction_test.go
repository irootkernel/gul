package engine_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/provider"
	"github.com/rootkernel/gul/internal/storage"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type interactionPort struct {
	t *testing.T
	*stubV2Port
	guard         sync.Mutex
	run           *pb.RunProjection
	card          *pb.ControllerInteraction
	requests      []*pb.ResolveInteractionRequest
	resolve       func(*pb.ResolveInteractionRequest) (*pb.ResolveInteractionResponse, error)
	reads         int
	responseLimit uint32
}

func (p *interactionPort) GetCapabilities(context.Context, *pb.GetCapabilitiesRequest) (*pb.GetCapabilitiesResponse, error) {
	limit := p.responseLimit
	if limit == 0 {
		limit = 65536
	}
	return &pb.GetCapabilitiesResponse{Context: &pb.ResponseContext{ProtocolVersion: 2, ServerInstanceId: "fixture-instance"}, DolgoraeVersion: "0.1.4", DescriptorSha256: provider.H1Descriptor, SupportedMethods: provider.RequiredT2MethodsV2(), Features: &pb.RuntimeFeatureCapabilities{}, Interactions: &pb.InteractionCapabilities{KnownKinds: []pb.InteractionKind{pb.InteractionKind_INTERACTION_KIND_USER_INPUT, pb.InteractionKind_INTERACTION_KIND_PERMISSION_REQUEST}, Items: []*pb.InteractionCapability{{Kind: pb.InteractionKind_INTERACTION_KIND_USER_INPUT, Support: pb.InteractionSupport_INTERACTION_SUPPORT_SUPPORTED}, {Kind: pb.InteractionKind_INTERACTION_KIND_PERMISSION_REQUEST, Support: pb.InteractionSupport_INTERACTION_SUPPORT_SUPPORTED}}, MaximumResponseBytes: limit, MaximumSafePayloadBytes: 16 << 20}}, nil
}
func (p *interactionPort) GetRun(context.Context, *pb.GetRunRequest) (*pb.GetRunResponse, error) {
	p.guard.Lock()
	defer p.guard.Unlock()
	p.reads++
	return &pb.GetRunResponse{Run: proto.Clone(p.run).(*pb.RunProjection)}, nil
}
func (p *interactionPort) GetControllerInteraction(context.Context, *pb.GetControllerInteractionRequest) (*pb.GetControllerInteractionResponse, error) {
	p.guard.Lock()
	defer p.guard.Unlock()
	p.reads++
	return &pb.GetControllerInteractionResponse{Interaction: proto.Clone(p.card).(*pb.ControllerInteraction)}, nil
}
func (p *interactionPort) ListPendingInteractions(context.Context, *pb.ListPendingInteractionsRequest) (*pb.ListPendingInteractionsResponse, error) {
	p.guard.Lock()
	defer p.guard.Unlock()
	out := &pb.ListPendingInteractionsResponse{Stamp: proto.Clone(p.run.Stamp).(*pb.ProjectionStamp)}
	if p.card.Summary.Status == pb.InteractionStatus_INTERACTION_STATUS_PENDING {
		out.Items = []*pb.InteractionSummary{proto.Clone(p.card.Summary).(*pb.InteractionSummary)}
	}
	return out, nil
}
func (p *interactionPort) VerifyController(context.Context, *pb.VerifyControllerRequest) (*pb.VerifyControllerResponse, error) {
	p.guard.Lock()
	defer p.guard.Unlock()
	return &pb.VerifyControllerResponse{RunId: p.run.RunId, Controller: proto.Clone(p.run.Controller).(*pb.ControllerProjection), VerifiedAt: timestamppb.Now()}, nil
}
func (p *interactionPort) ResolveInteraction(ctx context.Context, q *pb.ResolveInteractionRequest) (*pb.ResolveInteractionResponse, error) {
	p.guard.Lock()
	defer p.guard.Unlock()
	assertEngineDeadline(p.t, ctx, 20*time.Second)
	p.requests = append(p.requests, proto.Clone(q).(*pb.ResolveInteractionRequest))
	return p.resolve(q)
}

func (p *interactionPort) GetOrchestratedSession(context.Context, *pb.GetOrchestratedSessionRequest) (*pb.GetOrchestratedSessionResponse, error) {
	p.guard.Lock()
	defer p.guard.Unlock()
	return &pb.GetOrchestratedSessionResponse{Session: &pb.OrchestratedSessionProjection{SessionId: "edge-run", PrimaryRun: &pb.RunRef{RunId: "edge-run", Workspace: &pb.WorkspaceRef{ExpectedWorkspaceId: "ws-prov-1"}}, AggregateRevision: 1, SourceRevision: 1, CapturedAt: timestamppb.Now(), Lifecycle: pb.OrchestratedSessionLifecycle_ORCHESTRATED_SESSION_LIFECYCLE_ACTIVE, CloseIntent: pb.SessionCloseIntent_SESSION_CLOSE_INTENT_NONE, CloseProgress: pb.SessionCloseProgress_SESSION_CLOSE_PROGRESS_NONE, RequiredAction: pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_NONE, RecoveryClassification: pb.RecoveryClassification_RECOVERY_CLASSIFICATION_NONE, Availability: pb.OrchestratedSessionAvailability_ORCHESTRATED_SESSION_AVAILABILITY_AVAILABLE}}, nil
}
func (p *interactionPort) GetWorkspaceWriterStatus(context.Context, *pb.GetWorkspaceWriterStatusRequest) (*pb.GetWorkspaceWriterStatusResponse, error) {
	return &pb.GetWorkspaceWriterStatusResponse{Writer: &pb.WriterState{WorkspaceId: "ws-prov-1", AuthorityState: pb.WriterAuthorityState_WRITER_AUTHORITY_STATE_NONE, Stamp: &pb.ProjectionStamp{}}}, nil
}

func interactionFixture(t *testing.T, secret bool) (*storage.Store, *engine.Engine, *interactionPort, string, string, engine.ResolveInteractionInput) {
	t.Helper()
	store, e, base, ws, ctrl, writes, root := newV2EngineHarness(t)
	created := bindEdgeSession(t, e, base)
	run := makeRunProjection("edge-run", "ws-prov-1", created.Creation.ControllerID, created.Creation.ControllerGen, pb.CreationMode_CREATION_MODE_WRITABLE, 7, "7", pb.RunLifecycle_RUN_LIFECYCLE_RUNNING, true)
	run.Controller.SubjectId = proto.String("sub-1")
	run.Controller.InstanceId = "inst-1"
	run.Thread = &pb.ThreadProjection{ThreadId: "thread", ThreadGeneration: 2}
	run.RecordCompatibility = pb.RecordCompatibility_RECORD_COMPATIBILITY_MODERN
	run.PendingInteractionCount = 1
	run.Recovery = &pb.RecoveryProjection{State: pb.RecoveryState_RECOVERY_STATE_NOT_REQUIRED, RequiredAction: pb.RecoveryAction_RECOVERY_ACTION_NONE}
	run.Stamp.InteractionStateRevision = 4
	card := &pb.ControllerInteraction{Summary: &pb.InteractionSummary{InteractionId: "input-1", RunId: "edge-run", Kind: pb.InteractionKind_INTERACTION_KIND_USER_INPUT, Status: pb.InteractionStatus_INTERACTION_STATUS_PENDING, SafeTitle: "Question", ControllerKind: pb.ControllerKind_CONTROLLER_KIND_INTERACTIVE_CLIENT, ContainsProtectedInput: secret, CreatedAt: timestamppb.Now(), StateRevision: 3}, Stamp: proto.Clone(run.Stamp).(*pb.ProjectionStamp), ResponseSchemaId: "dolgorae.interaction.user-input/v1", Payload: &pb.ControllerInteraction_UserInput{UserInput: &pb.UserInputInteraction{IsBlocking: true, Questions: []*pb.InteractionQuestion{{Id: "q", Question: "Enter a value", IsSecret: secret}}}}}
	p := &interactionPort{t: t, stubV2Port: base, run: run, card: card}
	p.resolve = func(q *pb.ResolveInteractionRequest) (*pb.ResolveInteractionResponse, error) {
		return &pb.ResolveInteractionResponse{InteractionId: q.InteractionId, Status: pb.InteractionStatus_INTERACTION_STATUS_RESOLVED, ResolutionReceipt: "receipt-answer"}, nil
	}
	base.lookupOpFn = func(_ context.Context, q *pb.LookupOperationRequest) (*pb.LookupOperationResponse, error) {
		return &pb.LookupOperationResponse{Result: &pb.LookupOperationResponse_Absent{Absent: &pb.AbsentOperation{Operation: q.Operation, RetainedNamespaceFence: "fence", CompleteAuthoritativeLookup: true}}}, nil
	}
	e.AttachV2(p, writes, ws, ctrl, nil, filepath.Join(root, "provisioning-input.json"))
	in := engine.ResolveInteractionInput{ClientAttemptID: "answer-client", InteractionID: "input-1", ExpectedInteractionRevision: 4, ExpectedRunRevision: 7, ExpectedTurnID: "turn-active", ExpectedThreadGeneration: 2, Decision: "answer", Answers: []engine.QuestionAnswerInput{{QuestionID: "q", Answers: []string{"answer-canary-unique"}}}}
	return store, e, p, created.Session.ID, root, in
}
func TestNativeProtectedPermissionDispatchUsesFreshNativeKeyWithoutReplay(t *testing.T) {
	_, e, p, id, _, in := interactionFixture(t, true)
	binding, err := e.Repo.Binding(t.Context(), "sub-1", id)
	if err != nil {
		t.Fatal(err)
	}
	ws, err := e.Workspaces.Revalidate(t.Context(), "sub-1", binding.WorkspaceID)
	if err != nil {
		t.Fatal(err)
	}
	native := "filesystem_read:" + ws.CanonicalRoot
	p.card.Summary.Kind = pb.InteractionKind_INTERACTION_KIND_PERMISSION_REQUEST
	p.card.ResponseSchemaId = "dolgorae.interaction.permission/v2"
	p.card.Decisions = []pb.InteractionDecision{pb.InteractionDecision_INTERACTION_DECISION_ACCEPT_ONCE, pb.InteractionDecision_INTERACTION_DECISION_DECLINE}
	p.card.Payload = &pb.ControllerInteraction_Permission{Permission: &pb.PermissionInteraction{Title: "Permission", Reason: "Review", RequestedPermissions: []string{native}}}
	card, err := e.InteractionCard(t.Context(), "sub-1", id, "input-1")
	if err != nil {
		t.Fatal(err)
	}
	if !card.Supported || !card.ContainsProtectedInput || len(card.Permission.RequestedPermissions) != 1 || card.Permission.RequestedPermissions[0] != "filesystem_read:[workspace]" {
		t.Fatal("public permission not safe", card.Permission)
	}
	in.Decision = "accept_once"
	in.Answers = nil
	in.GrantedPermissions = append([]string(nil), card.Permission.RequestedPermissions...)
	p.resolve = func(q *pb.ResolveInteractionRequest) (*pb.ResolveInteractionResponse, error) {
		if len(q.Answer.GrantedPermissions) != 1 || q.Answer.GrantedPermissions[0] != native {
			t.Fatal("native grant changed")
		}
		return nil, errors.New("lost protected permission response")
	}
	out, err := e.ResolveInteraction(t.Context(), "sub-1", id, in)
	if err != nil || out.Attempt.State != "unknown" || !out.Attempt.ContainsProtectedInput || out.Attempt.RetryAllowed || out.Attempt.MemoryAnswerAvailable || len(p.requests) != 1 {
		t.Fatal("protected permission retained or rejected", out.Attempt, err)
	}
	if _, ok := out.Card.Permission.ResolveGrants(in.GrantedPermissions); ok {
		t.Fatal("native keys retained in returned card")
	}
	if _, err = e.ResolveInteraction(t.Context(), "sub-1", id, in); err != nil || len(p.requests) != 1 {
		t.Fatal("duplicate permission replayed", err)
	}
	if _, err = e.RecoverInteraction(t.Context(), "sub-1", id, out.Attempt.AttemptID, "RETRY_SAME_KEY", engine.ResolveInteractionInput{}); err == nil || len(p.requests) != 1 {
		t.Fatal("protected permission replay allowed", err)
	}
}

func TestV2InteractionAnswerAndDuplicateKeepDraft(t *testing.T) {
	_, e, p, id, _, in := interactionFixture(t, false)
	draft, err := e.SaveDraft(t.Context(), "sub-1", id, 0, "draft remains")
	if err != nil {
		t.Fatal(err)
	}
	out, err := e.ResolveInteraction(t.Context(), "sub-1", id, in)
	if err != nil || out.Attempt.State != "accepted" || out.Card.ResolutionState != "answered" {
		t.Fatalf("answer result: %+v %v", out, err)
	}
	if len(p.requests) != 1 || p.requests[0].ExpectedInteractionRevision != 4 || p.requests[0].Answer.GetDecision() != pb.InteractionDecision_INTERACTION_DECISION_ACCEPT_ONCE {
		t.Fatal("wrong wire answer/fence")
	}
	in.Answers = []engine.QuestionAnswerInput{{QuestionID: "q", Answers: []string{"changed"}}}
	again, err := e.ResolveInteraction(t.Context(), "sub-1", id, in)
	if err != nil || again.Attempt.AttemptID != out.Attempt.AttemptID || len(p.requests) != 1 {
		t.Fatal("duplicate dispatched", err)
	}
	got, err := e.GetDraft(t.Context(), "sub-1", id)
	if err != nil || got.Content != draft.Content || got.Revision != draft.Revision {
		t.Fatal("interaction consumed draft", err)
	}
}
func TestV2InteractionLostResponseMemoryAndRestart(t *testing.T) {
	for _, secret := range []bool{false, true} {
		t.Run(map[bool]string{false: "ordinary", true: "protected"}[secret], func(t *testing.T) {
			store, e, p, id, root, in := interactionFixture(t, secret)
			canary := in.Answers[0].Answers[0]
			p.resolve = func(*pb.ResolveInteractionRequest) (*pb.ResolveInteractionResponse, error) {
				return nil, errors.New("lost " + canary)
			}
			out, err := e.ResolveInteraction(t.Context(), "sub-1", id, in)
			if err != nil || out.Attempt.State != "unknown" || out.Attempt.DismissAllowed || len(p.requests) != 1 {
				t.Fatalf("lost: %+v %v", out.Attempt, err)
			}
			if secret {
				if !out.Attempt.ReentryRequired || out.Attempt.MemoryAnswerAvailable || out.Attempt.RetryAllowed {
					t.Fatal("protected answer retained")
				}
			} else if !out.Attempt.RetryAllowed {
				t.Fatal("in-process exact answer unavailable")
			}
			if err := store.Backup(t.Context(), filepath.Join(root, "answer-free-backup.sqlite")); err != nil {
				t.Fatal(err)
			}
			digest := sha256.Sum256([]byte(canary))
			if err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
				if err != nil {
					return err
				}
				if d.IsDir() {
					return nil
				}
				b, err := os.ReadFile(path)
				if err != nil {
					return err
				}
				if bytes.Contains(b, []byte(canary)) || bytes.Contains(b, []byte(hex.EncodeToString(digest[:]))) {
					t.Errorf("answer persisted in %s", filepath.Base(path))
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			// A fresh Engine has no ordinary answer. Protected input only offers explicit reentry.
			other := engine.New(store.Engine(), nil, nil, nil)
			other.AttachV2(p, e.V2Store, e.Workspaces, e.Controllers, nil, e.ProvisioningFile)
			result, err := other.RecoverInteraction(t.Context(), "sub-1", id, out.Attempt.AttemptID, "CHECK_STATUS", engine.ResolveInteractionInput{})
			if err != nil || result.Attempt.RetryAllowed || result.Attempt.MemoryAnswerAvailable || result.Attempt.State != "unknown" || len(p.requests) != 1 {
				t.Fatal("restart replayed or forgot unknown", err)
			}
			if result.Attempt.ReentryRequired != secret {
				t.Fatal("wrong restart recovery")
			}
			// Only an explicit user action may send again, always under the original key.
			p.resolve = func(q *pb.ResolveInteractionRequest) (*pb.ResolveInteractionResponse, error) {
				return &pb.ResolveInteractionResponse{InteractionId: q.InteractionId, Status: pb.InteractionStatus_INTERACTION_STATUS_RESOLVED, ResolutionReceipt: "receipt-retry"}, nil
			}
			actor := e
			action := "RETRY_SAME_KEY"
			replacement := engine.ResolveInteractionInput{}
			if secret {
				actor = other
				action = "REENTER"
				replacement.Decision = "answer"
				replacement.Answers = []engine.QuestionAnswerInput{{QuestionID: "q", Answers: []string{"fresh-protected-value"}}}
			}
			retry, err := actor.RecoverInteraction(t.Context(), "sub-1", id, out.Attempt.AttemptID, action, replacement)
			if err != nil || retry.Attempt.State != "accepted" || len(p.requests) != 2 || p.requests[0].IdempotencyKey != p.requests[1].IdempotencyKey {
				t.Fatal("explicit retry changed identity", err)
			}
			if !secret && !proto.Equal(p.requests[0].Answer, p.requests[1].Answer) {
				t.Fatal("ordinary retry changed response")
			}
		})
	}
}
func TestV2InteractionStaleMalformedAndExpiredNeverDispatch(t *testing.T) {
	for _, kind := range []string{"revision", "run-revision", "turn", "thread", "controller", "instance", "expired", "decision", "large", "unknown-field"} {
		t.Run(kind, func(t *testing.T) {
			_, e, p, id, _, in := interactionFixture(t, false)
			switch kind {
			case "revision":
				in.ExpectedInteractionRevision--
			case "run-revision":
				in.ExpectedRunRevision--
			case "turn":
				in.ExpectedTurnID = "other-turn"
			case "thread":
				in.ExpectedThreadGeneration++
			case "controller":
				p.run.Controller.Generation++
			case "instance":
				p.run.Controller.InstanceId = "other-instance"
			case "expired":
				p.card.Summary.ExpiresAt = timestamppb.New(time.Now().Add(-time.Minute))
			case "decision":
				in.Decision = "decline"
			case "large":
				in.Answers[0].Answers[0] = strings.Repeat("x", 65537)
			case "unknown-field":
				p.card.ProtoReflect().SetUnknown([]byte{0xf8, 0x7f, 1})
			}
			if _, err := e.ResolveInteraction(t.Context(), "sub-1", id, in); err == nil || len(p.requests) != 0 {
				t.Fatal("invalid answer dispatched", err)
			}
		})
	}
}
func TestV2InteractionLookupCannotRetireMismatchedReceipt(t *testing.T) {
	_, e, p, id, _, in := interactionFixture(t, false)
	p.resolve = func(*pb.ResolveInteractionRequest) (*pb.ResolveInteractionResponse, error) {
		return nil, errors.New("lost")
	}
	p.lookupOpFn = func(_ context.Context, q *pb.LookupOperationRequest) (*pb.LookupOperationResponse, error) {
		out := acceptedLookup(q.Operation, "other-run", "turn")
		out.GetAccepted().Receipt.Subjects.InteractionId = proto.String("input-1")
		return out, nil
	}
	out, err := e.ResolveInteraction(t.Context(), "sub-1", id, in)
	if err != nil || out.Attempt.State != "unknown" || out.Attempt.RetryAllowed || out.Attempt.DismissAllowed {
		t.Fatal("mismatched receipt settled identity", err)
	}
}
