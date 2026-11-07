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

	"connectrpc.com/connect"
	v1 "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v1"
	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	rpc "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2/dolgoraev2connect"
	"github.com/rootkernel/gul/internal/provider"
	"github.com/rootkernel/gul/internal/recovery"
)

type transportV2Runtime struct {
	rpc.UnimplementedRuntimeServiceHandler
	t   *testing.T
	bad atomic.Bool
}

func (s *transportV2Runtime) GetCapabilities(_ context.Context, q *connect.Request[pb.GetCapabilitiesRequest]) (*connect.Response[pb.GetCapabilitiesResponse], error) {
	if q.Msg.GetContext().GetProtocolVersion() != 0 || q.Msg.GetContext().GetClientRequestId() == "" || q.Msg.GetContext().GetClientInstanceId() == "" {
		s.t.Error("invalid bootstrap request context")
	}
	version := uint32(2)
	if s.bad.Load() {
		version = 99
	}
	return connect.NewResponse(&pb.GetCapabilitiesResponse{Context: &pb.ResponseContext{ProtocolVersion: version, ServerInstanceId: "v2-fixture-server"}, DolgoraeVersion: "0.1.4", DescriptorSha256: provider.H1Descriptor, SupportedMethods: provider.RequiredT1MethodsV2(), Features: &pb.RuntimeFeatureCapabilities{}}), nil
}

type transportV2Run struct {
	rpc.UnimplementedRunServiceHandler
	t       *testing.T
	submits atomic.Int32
	gets    atomic.Int32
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
func (s *transportV2Run) SubmitTurn(_ context.Context, q *connect.Request[pb.SubmitTurnRequest]) (*connect.Response[pb.SubmitTurnAccepted], error) {
	s.submits.Add(1)
	if q.Msg.GetContext().GetProtocolVersion() != 2 || q.Msg.GetContext().GetClientRequestId() == "" {
		s.t.Error("invalid mutation context")
	}
	return nil, connect.NewError(connect.CodeUnavailable, errors.New("lost mutation response"))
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
	mux := http.NewServeMux()
	mux.Handle(rpc.NewRuntimeServiceHandler(runtime))
	mux.Handle(rpc.NewRunServiceHandler(run))
	protocols := new(http.Protocols)
	protocols.SetUnencryptedHTTP2(true)
	server := &http.Server{Handler: mux, Protocols: protocols}
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() { _ = server.Close() })

	g := New(Config{})
	runtime.bad.Store(true)
	if err = g.AttachSocketV2(t.Context(), socket); !errors.Is(err, recovery.ErrIncompatible) {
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
	for _, id := range []string{"normal", "changed-server", "missing-context"} {
		q := &pb.GetRunRequest{Run: &pb.RunRef{RunId: id}}
		_, err := g.V2().GetRun(t.Context(), q)
		if id == "normal" && err != nil || id != "normal" && !errors.Is(err, recovery.ErrIncompatible) {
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
}
