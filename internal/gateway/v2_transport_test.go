package gateway

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	clientv2 "github.com/rootkernel/gul/contract/generated/go/clientv2"
	v1 "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v1"
	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	rpc "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2/dolgoraev2connect"
	"github.com/rootkernel/gul/internal/provider"
)

func assertV2Deadline(t *testing.T, ctx context.Context, want time.Duration) {
	t.Helper()
	deadline, ok := ctx.Deadline()
	remaining := time.Until(deadline)
	if !ok || remaining < want-2*time.Second || remaining > want {
		t.Errorf("RPC deadline = %v, present = %v, want %v", remaining, ok, want)
	}
}

type transportV2Runtime struct {
	rpc.UnimplementedRuntimeServiceHandler
	t               *testing.T
	bad             atomic.Bool
	omitObservation atomic.Bool
	currentContract atomic.Bool
}

func (s *transportV2Runtime) GetCapabilities(_ context.Context, q *connect.Request[pb.GetCapabilitiesRequest]) (*connect.Response[pb.GetCapabilitiesResponse], error) {
	// Fixed H3 checks the v2 context before handling capability negotiation.
	if q.Msg.GetContext().GetProtocolVersion() != 2 || q.Msg.GetContext().GetClientRequestId() == "" || q.Msg.GetContext().GetClientInstanceId() == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("public-v2 context is required"))
	}
	version := uint32(2)
	if s.bad.Load() {
		version = 99
	}
	methods := provider.RequiredT8MethodsV2()
	if s.omitObservation.Load() {
		methods = nil
		for _, method := range provider.RequiredT8MethodsV2() {
			if method != "ObservationService.WatchRunEvents" && method != "ObservationService.ListRunTimelineItems" {
				methods = append(methods, method)
			}
		}
	}
	descriptor := provider.H1Descriptor
	if s.currentContract.Load() {
		descriptor = clientv2.StartReconciliationDescriptorSHA256
		methods = append(methods, startReconciliationMethod)
	}
	return connect.NewResponse(&pb.GetCapabilitiesResponse{Context: &pb.ResponseContext{ProtocolVersion: version, ServerInstanceId: "v2-fixture-server"}, DolgoraeVersion: "0.1.4", DescriptorSha256: descriptor, SupportedMethods: methods, Features: &pb.RuntimeFeatureCapabilities{}}), nil
}

type transportV2Operations struct {
	rpc.UnimplementedOperationServiceHandler
	reconciles atomic.Int32
}

func (s *transportV2Operations) ReconcileStartOperation(_ context.Context, q *connect.Request[pb.ReconcileStartOperationRequest]) (*connect.Response[pb.LookupOperationResponse], error) {
	s.reconciles.Add(1)
	if q.Msg.GetContext().GetProtocolVersion() != 2 || q.Msg.GetOperation().GetIdempotencyKey() != "original-start" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("expected original Start operation and context"))
	}
	return connect.NewResponse(&pb.LookupOperationResponse{
		Context: &pb.ResponseContext{ProtocolVersion: 2, ServerInstanceId: "v2-fixture-server"},
		Result: &pb.LookupOperationResponse_ClosedWithoutAcceptance{ClosedWithoutAcceptance: &pb.ClosedStartOperation{
			Operation: q.Msg.Operation, ClosureReceiptDigest: "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
			DurableWatermark: 1, OriginalKeyPermanentlyClosed: true,
		}},
	}), nil
}

type transportV2Interaction struct {
	rpc.UnimplementedInteractionServiceHandler
	t        *testing.T
	gets     atomic.Int32
	resolves atomic.Int32
}

func (s *transportV2Interaction) GetControllerInteraction(_ context.Context, q *connect.Request[pb.GetControllerInteractionRequest]) (*connect.Response[pb.GetControllerInteractionResponse], error) {
	s.gets.Add(1)
	if q.Msg.GetContext().GetProtocolVersion() != 2 || q.Msg.GetContext().GetClientRequestId() == "" || q.Msg.GetController().GetExpectedControllerId() == "" {
		s.t.Error("invalid GetControllerInteraction request context or controller")
	}
	return connect.NewResponse(&pb.GetControllerInteractionResponse{
		Context: &pb.ResponseContext{ProtocolVersion: 2, ServerInstanceId: "v2-fixture-server"},
	}), nil
}

func (s *transportV2Interaction) ResolveInteraction(ctx context.Context, q *connect.Request[pb.ResolveInteractionRequest]) (*connect.Response[pb.ResolveInteractionResponse], error) {
	s.resolves.Add(1)
	assertV2Deadline(s.t, ctx, 20*time.Second)
	if q.Msg.GetContext().GetProtocolVersion() != 2 || q.Msg.GetContext().GetClientRequestId() == "" || q.Msg.GetAnswer().GetProtectedInput() != nil {
		s.t.Error("invalid ResolveInteraction request context or forbidden protected_input ref")
	}
	return nil, connect.NewError(connect.CodeUnavailable, errors.New("lost interaction mutation response"))
}

type transportV2Writer struct {
	rpc.UnimplementedWriterServiceHandler
	t    *testing.T
	gets atomic.Int32
}

func (s *transportV2Writer) GetWorkspaceWriterStatus(_ context.Context, q *connect.Request[pb.GetWorkspaceWriterStatusRequest]) (*connect.Response[pb.GetWorkspaceWriterStatusResponse], error) {
	s.gets.Add(1)
	if q.Msg.GetContext().GetProtocolVersion() != 2 || q.Msg.GetContext().GetClientRequestId() == "" {
		s.t.Error("invalid GetWorkspaceWriterStatus request context")
	}
	server := "v2-fixture-server"
	if q.Msg.GetWorkspace().GetExpectedWorkspaceId() == "changed-server" {
		server = "different-server"
	}
	ctx := &pb.ResponseContext{ProtocolVersion: 2, ServerInstanceId: server}
	if q.Msg.GetWorkspace().GetExpectedWorkspaceId() == "missing-context" {
		ctx = nil
	}
	if q.Msg.GetWorkspace().GetExpectedWorkspaceId() == "ownerless" {
		return connect.NewResponse(&pb.GetWorkspaceWriterStatusResponse{
			Writer: &pb.WriterState{
				Context:            ctx,
				WorkspaceId:        "ownerless",
				AuthorityState:     pb.WriterAuthorityState_WRITER_AUTHORITY_STATE_NONE,
				EffectiveAccess:    pb.EffectiveAccess_EFFECTIVE_ACCESS_UNKNOWN,
				PolicyVerification: pb.PolicyVerification_POLICY_VERIFICATION_UNVERIFIED,
				StateRevision:      4,
				Stamp: &pb.ProjectionStamp{
					CapturedHeadCursor:       "",
					RunStateRevision:         0,
					WriterStateRevision:      4,
					InteractionStateRevision: 0,
				},
			},
		}), nil
	}
	owner := "run-1"
	return connect.NewResponse(&pb.GetWorkspaceWriterStatusResponse{
		Writer: &pb.WriterState{
			Context:          ctx,
			WorkspaceId:      q.Msg.GetWorkspace().GetExpectedWorkspaceId(),
			AuthorityState:   pb.WriterAuthorityState_WRITER_AUTHORITY_STATE_ACTIVE,
			OwnerRunId:       &owner,
			WriterGeneration: 1,
			StateRevision:    3,
			Stamp: &pb.ProjectionStamp{
				CapturedHeadCursor:       "2",
				RunStateRevision:         2,
				WriterStateRevision:      3,
				InteractionStateRevision: 1,
			},
		},
	}), nil
}

type transportV2Run struct {
	rpc.UnimplementedRunServiceHandler
	t          *testing.T
	starts     atomic.Int32
	submits    atomic.Int32
	gets       atomic.Int32
	interrupts atomic.Int32
	closes     atomic.Int32
	recovers   atomic.Int32
	reconciles atomic.Int32
}

func (s *transportV2Run) StartRun(ctx context.Context, q *connect.Request[pb.StartRunRequest]) (*connect.Response[pb.StartRunResponse], error) {
	s.starts.Add(1)
	deadline, ok := ctx.Deadline()
	remaining := time.Until(deadline)
	if !ok || remaining < 73*time.Second || remaining > 75*time.Second {
		s.t.Errorf("StartRun deadline = %v, present = %v", remaining, ok)
	}
	if q.Msg.GetIdempotencyKey() != "original-start" {
		s.t.Error("StartRun identity changed")
	}
	return nil, connect.NewError(connect.CodeUnavailable, errors.New("lost startup response"))
}
func (s *transportV2Run) GetRun(_ context.Context, q *connect.Request[pb.GetRunRequest]) (*connect.Response[pb.GetRunResponse], error) {
	s.gets.Add(1)
	if q.Msg.GetContext().GetProtocolVersion() != 2 || q.Msg.GetContext().GetClientRequestId() == "" || q.Msg.GetContext().GetClientInstanceId() == "" {
		s.t.Error("invalid v2 request context")
	}
	server := "v2-fixture-server"
	if q.Msg.GetRun().GetRunId() == "changed-server" {
		server = "different-server"
	}
	context := &pb.ResponseContext{ProtocolVersion: 2, ServerInstanceId: server}
	if q.Msg.GetRun().GetRunId() == "missing-context" {
		context = nil
	}
	return connect.NewResponse(&pb.GetRunResponse{Context: context}), nil
}
func (s *transportV2Run) SubmitTurn(ctx context.Context, q *connect.Request[pb.SubmitTurnRequest]) (*connect.Response[pb.SubmitTurnAccepted], error) {
	s.submits.Add(1)
	assertV2Deadline(s.t, ctx, 20*time.Second)
	if q.Msg.GetContext().GetProtocolVersion() != 2 || q.Msg.GetContext().GetClientRequestId() == "" {
		s.t.Error("invalid mutation context")
	}
	return nil, connect.NewError(connect.CodeUnavailable, errors.New("lost mutation response"))
}
func (s *transportV2Run) InterruptTurn(ctx context.Context, q *connect.Request[pb.InterruptTurnRequest]) (*connect.Response[pb.RunMutationResponse], error) {
	s.interrupts.Add(1)
	assertV2Deadline(s.t, ctx, 10*time.Second)
	if q.Msg.GetContext().GetProtocolVersion() != 2 || q.Msg.GetContext().GetClientRequestId() == "" {
		s.t.Error("invalid InterruptTurn context")
	}
	return nil, connect.NewError(connect.CodeUnavailable, errors.New("lost interrupt response"))
}
func (s *transportV2Run) CloseRun(ctx context.Context, q *connect.Request[pb.CloseRunRequest]) (*connect.Response[pb.RunMutationResponse], error) {
	s.closes.Add(1)
	assertV2Deadline(s.t, ctx, 75*time.Second)
	if q.Msg.GetContext().GetProtocolVersion() != 2 || q.Msg.GetContext().GetClientRequestId() == "" {
		s.t.Error("invalid CloseRun context")
	}
	return nil, connect.NewError(connect.CodeUnavailable, errors.New("lost close response"))
}
func (s *transportV2Run) RecoverRun(ctx context.Context, q *connect.Request[pb.RecoverRunRequest]) (*connect.Response[pb.RunMutationResponse], error) {
	s.recovers.Add(1)
	assertV2Deadline(s.t, ctx, 60*time.Second)
	if q.Msg.GetContext().GetProtocolVersion() != 2 || q.Msg.GetContext().GetClientRequestId() == "" {
		s.t.Error("invalid RecoverRun context")
	}
	return nil, connect.NewError(connect.CodeUnavailable, errors.New("lost recover response"))
}
func (s *transportV2Run) ReconcileRun(ctx context.Context, q *connect.Request[pb.ReconcileRunRequest]) (*connect.Response[pb.RunMutationResponse], error) {
	s.reconciles.Add(1)
	assertV2Deadline(s.t, ctx, 60*time.Second)
	if q.Msg.GetContext().GetProtocolVersion() != 2 || q.Msg.GetContext().GetClientRequestId() == "" {
		s.t.Error("invalid ReconcileRun context")
	}
	return nil, connect.NewError(connect.CodeUnavailable, errors.New("lost reconcile response"))
}

func TestV2ProductionTransportNegotiationContextCarrierAndNoReplay(t *testing.T) {
	root, err := os.MkdirTemp("/tmp", "gul-v2-rpc-")
	if err != nil {
		t.Fatal(err)
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	socket := filepath.Join(root, "rpc.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	listener.(*net.UnixListener).SetUnlinkOnClose(false)
	if err = os.Chmod(socket, 0600); err != nil {
		t.Fatal(err)
	}
	runtime := &transportV2Runtime{t: t}
	run := &transportV2Run{t: t}
	interaction := &transportV2Interaction{t: t}
	writer := &transportV2Writer{t: t}
	operations := &transportV2Operations{}
	mux := http.NewServeMux()
	mux.Handle(rpc.NewRuntimeServiceHandler(runtime))
	mux.Handle(rpc.NewRunServiceHandler(run))
	mux.Handle(rpc.NewInteractionServiceHandler(interaction))
	mux.Handle(rpc.NewWriterServiceHandler(writer))
	mux.Handle(rpc.NewOperationServiceHandler(operations))
	protocols := new(http.Protocols)
	protocols.SetUnencryptedHTTP2(true)
	server := &http.Server{Handler: mux, Protocols: protocols}
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() { _ = server.Close() })

	g := New(Config{})
	runtime.omitObservation.Store(true)
	if err = g.AttachSocketV2(t.Context(), socket); !errors.Is(err, provider.ErrIncompatible) || g.NegotiatedCapabilitiesV2() != nil {
		t.Fatal("missing required observation methods admitted", err)
	}
	runtime.omitObservation.Store(false)
	runtime.bad.Store(true)
	if err = g.AttachSocketV2(t.Context(), socket); !errors.Is(err, provider.ErrIncompatible) {
		t.Fatal("bad v2 negotiation admitted", err)
	}
	runtime.bad.Store(false)
	if err = g.AttachSocketV2(t.Context(), socket); err != nil {
		t.Fatal(err)
	}
	c := g.channel
	t.Cleanup(func() { c.close(context.Background()) })
	if c.protocol != 2 || c.server != "v2-fixture-server" || g.NegotiatedCapabilitiesV2() == nil || g.NegotiatedCapabilities() != nil {
		t.Fatal("v2 handshake state incorrect")
	}
	// Health probes and operator reads query capabilities after negotiation too.
	for i := 0; i < 2; i++ {
		request := &pb.GetCapabilitiesRequest{MinimumProtocolVersion: 2, MaximumProtocolVersion: 2}
		if _, err := g.V2().GetCapabilities(t.Context(), request); err != nil {
			t.Fatal("post-handshake v2 capability query failed", err)
		}
		if request.Context != nil {
			t.Fatal("transport mutated capability request")
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := g.V2().GetCapabilities(ctx, &pb.GetCapabilitiesRequest{MinimumProtocolVersion: 2, MaximumProtocolVersion: 2}); err == nil {
		t.Fatal("canceled v2 capability read succeeded")
	}
	if err := g.Ready(t.Context()); err != nil {
		t.Fatal("canceled v2 caller invalidated accepted health", err)
	}
	if err := g.probeHealth(ctx, true); err == nil || g.Ready(t.Context()) == nil {
		t.Fatal("v2 supervisor deadline did not invalidate health")
	}
	if _, err := g.V2().GetCapabilities(t.Context(), &pb.GetCapabilitiesRequest{MinimumProtocolVersion: 2, MaximumProtocolVersion: 2}); err != nil || g.Ready(t.Context()) != nil {
		t.Fatal("fresh v2 capabilities did not restore readiness", err)
	}
	for _, id := range []string{"normal", "changed-server", "missing-context"} {
		q := &pb.GetRunRequest{Run: &pb.RunRef{RunId: id}}
		_, err := g.V2().GetRun(t.Context(), q)
		if id == "normal" && err != nil || id != "normal" && !errors.Is(err, provider.ErrIncompatible) {
			t.Fatal("response identity check incorrect", id, err)
		}
		if q.Context != nil {
			t.Fatal("transport mutated caller request")
		}
	}
	var allowed atomic.Bool
	allowed.Store(true)
	var validations atomic.Int32
	c.validateCarrier = func(_ context.Context, method string, ref *v1.ControllerCarrierRef, _ *v1.StartRunRequest) error {
		validations.Add(1)
		if method != "RunService.SubmitTurn" || ref.GetExpectedControllerId() != "controller" || ref.GetExpectedControllerGeneration() != 7 {
			t.Error("v2 carrier guard lost original scope")
		}
		if !allowed.Load() {
			return connect.NewError(connect.CodeUnauthenticated, errors.New("revoked"))
		}
		return nil
	}
	q := &pb.SubmitTurnRequest{IdempotencyKey: "original-submit", Controller: &pb.ControllerCarrierRef{AbsoluteFilePath: "/private/controller-fixture", ExpectedControllerId: "controller", ExpectedControllerGeneration: 7}}
	for i := 0; i < cap(c.mutations); i++ {
		c.mutations <- struct{}{}
	}
	done := make(chan error, 1)
	go func() { _, err := g.V2().SubmitTurn(t.Context(), q); done <- err }()
	allowed.Store(false)
	<-c.mutations
	if err := <-done; connect.CodeOf(err) != connect.CodeUnauthenticated || run.submits.Load() != 0 || validations.Load() != 1 {
		t.Fatal("queued mutation bypassed fresh carrier validation", err)
	}
	for i := 0; i < cap(c.mutations)-1; i++ {
		<-c.mutations
	}
	allowed.Store(true)
	if _, err := g.V2().SubmitTurn(t.Context(), q); connect.CodeOf(err) != connect.CodeUnavailable {
		t.Fatal("mutation transport failure lost", err)
	}
	if run.submits.Load() != 1 || validations.Load() != 2 || q.Context != nil || q.IdempotencyKey != "original-submit" {
		t.Fatal("mutation replayed or caller identity mutated")
	}
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	_, err = g.V2().SubmitTurn(canceled, q)
	if !errors.Is(err, context.Canceled) || run.submits.Load() != 1 {
		t.Fatal("canceled mutation dispatched", err)
	}

	ctrl := &pb.ControllerCarrierRef{AbsoluteFilePath: "/private/controller-fixture", ExpectedControllerId: "controller", ExpectedControllerGeneration: 7}
	c.validateCarrier = func(_ context.Context, method string, ref *v1.ControllerCarrierRef, _ *v1.StartRunRequest) error {
		validations.Add(1)
		if ref.GetExpectedControllerId() != "controller" || ref.GetExpectedControllerGeneration() != 7 {
			t.Errorf("carrier mismatch on %s", method)
		}
		return nil
	}
	if _, err := g.V2().StartRun(t.Context(), &pb.StartRunRequest{Controller: ctrl, IdempotencyKey: "original-start"}); connect.CodeOf(err) != connect.CodeUnavailable || run.starts.Load() != 1 {
		t.Fatal("StartRun lost response replayed or deadline failed", err)
	}
	if _, err := g.V2().GetControllerInteraction(t.Context(), &pb.GetControllerInteractionRequest{
		Run:           &pb.RunRef{RunId: "run-1"},
		Controller:    ctrl,
		InteractionId: "ix-1",
	}); err != nil || interaction.gets.Load() != 1 {
		t.Fatal("GetControllerInteraction failed", err)
	}
	if _, err := g.V2().ResolveInteraction(t.Context(), &pb.ResolveInteractionRequest{
		Run:            &pb.RunRef{RunId: "run-1"},
		Controller:     ctrl,
		InteractionId:  "ix-1",
		IdempotencyKey: "k-1",
		Answer:         &pb.InteractionAnswer{ProtectedInput: &pb.ProtectedInputRef{AbsoluteFilePath: "/tmp/forbidden"}},
	}); !errors.Is(err, provider.ErrIncompatible) || interaction.resolves.Load() != 0 {
		t.Fatal("ProtectedInputRef was not rejected before transport", err)
	}
	if _, err := g.V2().ResolveInteraction(t.Context(), &pb.ResolveInteractionRequest{
		Run:            &pb.RunRef{RunId: "run-1"},
		Controller:     ctrl,
		InteractionId:  "ix-1",
		IdempotencyKey: "k-1",
		Answer:         &pb.InteractionAnswer{Decision: pb.InteractionDecision_INTERACTION_DECISION_ACCEPT_ONCE},
	}); connect.CodeOf(err) != connect.CodeUnavailable || interaction.resolves.Load() != 1 {
		t.Fatal("ResolveInteraction replayed or failed unexpectedly", err)
	}
	if _, err := g.V2().InterruptTurn(t.Context(), &pb.InterruptTurnRequest{Run: &pb.RunRef{RunId: "run-1"}, Controller: ctrl, ExpectedStateRevision: 2}); connect.CodeOf(err) != connect.CodeUnavailable || run.interrupts.Load() != 1 {
		t.Fatal("InterruptTurn replayed or failed unexpectedly", err)
	}
	if _, err := g.V2().CloseRun(t.Context(), &pb.CloseRunRequest{Run: &pb.RunRef{RunId: "run-1"}, Controller: ctrl, ExpectedStateRevision: 2}); connect.CodeOf(err) != connect.CodeUnavailable || run.closes.Load() != 1 {
		t.Fatal("CloseRun replayed or failed unexpectedly", err)
	}
	if _, err := g.V2().RecoverRun(t.Context(), &pb.RecoverRunRequest{Run: &pb.RunRef{RunId: "run-1"}, Controller: ctrl, ExpectedStateRevision: 2}); connect.CodeOf(err) != connect.CodeUnavailable || run.recovers.Load() != 1 {
		t.Fatal("RecoverRun replayed or failed unexpectedly", err)
	}
	if _, err := g.V2().ReconcileRun(t.Context(), &pb.ReconcileRunRequest{Run: &pb.RunRef{RunId: "run-1"}, Controller: ctrl, ExpectedStateRevision: 2}); connect.CodeOf(err) != connect.CodeUnavailable || run.reconciles.Load() != 1 {
		t.Fatal("ReconcileRun replayed or failed unexpectedly", err)
	}
	for _, wsID := range []string{"normal", "ownerless", "changed-server", "missing-context"} {
		resp, err := g.V2().GetWorkspaceWriterStatus(t.Context(), &pb.GetWorkspaceWriterStatusRequest{
			Workspace: &pb.WorkspaceRef{AbsolutePath: root, ExpectedWorkspaceId: wsID},
		})
		if ((wsID == "normal" || wsID == "ownerless") && err != nil) || (wsID != "normal" && wsID != "ownerless" && !errors.Is(err, provider.ErrIncompatible)) {
			t.Fatal("GetWorkspaceWriterStatus response context validation failed", wsID, err)
		}
		if wsID == "normal" || wsID == "ownerless" {
			if _, err := provider.ValidateWriterStateV2(resp.GetWriter(), wsID); err != nil {
				t.Fatal("ValidateWriterStateV2 failed on transport fixture", wsID, err)
			}
		}
	}
	reconcile := g.V2().(provider.StartReconciliationV2)
	original := provider.StartRunOperationRef("original-principal", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "original-start", 7)
	request := &pb.ReconcileStartOperationRequest{Controller: ctrl, Operation: original}
	if _, err = reconcile.ReconcileStartOperation(t.Context(), request); reconcile.SupportsStartReconciliation() ||
		!errors.Is(err, provider.ErrIncompatible) || operations.reconciles.Load() != 0 {
		t.Fatal("historical descriptor admitted optional reconciliation", err)
	}
	runtime.currentContract.Store(true)
	if err = g.AttachSocketV2(t.Context(), socket); err != nil || !reconcile.SupportsStartReconciliation() {
		t.Fatal("current candidate did not negotiate reconciliation", err)
	}
	current := g.channel
	t.Cleanup(func() { current.close(context.Background()) })
	g.channel.validateCarrier = func(_ context.Context, method string, ref *v1.ControllerCarrierRef, _ *v1.StartRunRequest) error {
		if method != startReconciliationMethod || ref.GetExpectedControllerId() != "controller" || ref.GetExpectedControllerGeneration() != 7 {
			t.Error("reconciliation did not validate the original carrier")
		}
		return nil
	}
	response, err := reconcile.ReconcileStartOperation(t.Context(), request)
	if err != nil || clientv2.ValidateLookup(response, original) != nil ||
		!response.GetClosedWithoutAcceptance().GetOriginalKeyPermanentlyClosed() ||
		operations.reconciles.Load() != 1 || run.starts.Load() != 1 || request.Context != nil {
		t.Fatal("optional reconciliation did not transport a validated closure without redispatch", err)
	}
}
