package gateway

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"

	"connectrpc.com/connect"
	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	rpc "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2/dolgoraev2connect"
	"github.com/rootkernel/gul/internal/provider"
)

type resultCapabilityRuntime struct {
	rpc.UnimplementedRuntimeServiceHandler
	instance, omit   string
	hold             atomic.Bool
	failure          atomic.Int32
	entered, release chan struct{}
}

func (s *resultCapabilityRuntime) GetCapabilities(ctx context.Context, _ *connect.Request[pb.GetCapabilitiesRequest]) (*connect.Response[pb.GetCapabilitiesResponse], error) {
	if s.hold.Load() {
		select {
		case s.entered <- struct{}{}:
		default:
		}
		select {
		case <-s.release:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if s.failure.Load() == 1 {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("old capability transport failed"))
	}
	version := uint32(2)
	if s.failure.Load() == 2 {
		version = 99
	}
	methods := slices.DeleteFunc(provider.RequiredT8MethodsV2(), func(m string) bool { return m == s.omit })
	return connect.NewResponse(&pb.GetCapabilitiesResponse{Context: &pb.ResponseContext{ProtocolVersion: version, ServerInstanceId: s.instance}, DescriptorSha256: provider.H1Descriptor, SupportedMethods: methods}), nil
}

type resultCapabilityBroker struct {
	rpc.UnimplementedBrokerServiceHandler
	calls atomic.Int32
}

func (s *resultCapabilityBroker) CollectSpecialistTask(context.Context, *connect.Request[pb.CollectSpecialistTaskRequest]) (*connect.Response[pb.CollectSpecialistTaskResponse], error) {
	s.calls.Add(1)
	return nil, connect.NewError(connect.CodeUnavailable, errors.New("unsupported result method dispatched"))
}
func resultCapabilityGateway(t *testing.T, runtime *resultCapabilityRuntime) (*Gateway, *resultCapabilityBroker) {
	t.Helper()
	root, err := os.MkdirTemp("/tmp", "gul-result-rpc-")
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
	if err := os.Chmod(socket, 0600); err != nil {
		t.Fatal(err)
	}
	broker := &resultCapabilityBroker{}
	mux := http.NewServeMux()
	mux.Handle(rpc.NewRuntimeServiceHandler(runtime))
	mux.Handle(rpc.NewBrokerServiceHandler(broker))
	protocols := new(http.Protocols)
	protocols.SetUnencryptedHTTP2(true)
	server := &http.Server{Handler: mux, Protocols: protocols}
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() { _ = server.Close() })
	g := New(Config{})
	if err := g.AttachSocketV2(t.Context(), socket); err != nil {
		t.Fatal(err)
	}
	c := g.channel
	t.Cleanup(func() { c.close(context.Background()) })
	return g, broker
}
func installResultReplacement(g, replacement *Gateway) {
	replacement.mu.Lock()
	c, caps, status := replacement.channel, replacement.negotiatedV2, replacement.status
	replacement.mu.Unlock()
	g.mu.Lock()
	g.channel, g.negotiatedV2, g.status, g.err = c, caps, status, nil
	g.mu.Unlock()
}
func TestV2ResultBaselineAndRequestInstanceFence(t *testing.T) {
	a := &resultCapabilityRuntime{instance: "A"}
	g, _ := resultCapabilityGateway(t, a)
	caps, err := g.V2().GetCapabilities(t.Context(), &pb.GetCapabilitiesRequest{MinimumProtocolVersion: 2, MaximumProtocolVersion: 2})
	if err != nil {
		t.Fatal(err)
	}
	ctx := provider.ResultReadContext(t.Context(), caps.Context.ServerInstanceId)
	b := &resultCapabilityRuntime{instance: "B", omit: "BrokerService.CollectSpecialistTask"}
	replacement, broker := resultCapabilityGateway(t, b)
	installResultReplacement(g, replacement)
	if _, err := g.V2().GetCapabilities(t.Context(), &pb.GetCapabilitiesRequest{MinimumProtocolVersion: 2, MaximumProtocolVersion: 2}); err != nil {
		t.Fatal("missing Broker poisoned baseline", err)
	}
	port := g.V2().(provider.ResultsV2Port)
	if _, err := port.CollectSpecialistTask(ctx, &pb.CollectSpecialistTaskRequest{}); !errors.Is(err, provider.ErrResultReadReplaced) || broker.calls.Load() != 0 {
		t.Fatal("old admission dispatched on B", err, broker.calls.Load())
	}
	if _, err := port.GetCapabilities(ctx, &pb.GetCapabilitiesRequest{MinimumProtocolVersion: 2, MaximumProtocolVersion: 2}); !errors.Is(err, provider.ErrResultReadReplaced) {
		t.Fatal(err)
	}
	if s := g.Status(); s.Health != "ready" || !s.ChannelReady {
		t.Fatal("replacement refusal poisoned B", s)
	}
}
func TestV2FencedCapabilityFailureCannotPoisonReplacement(t *testing.T) {
	for _, failure := range []int32{0, 1, 2} {
		t.Run(string(rune('0'+failure)), func(t *testing.T) {
			a := &resultCapabilityRuntime{instance: "A", entered: make(chan struct{}, 1), release: make(chan struct{})}
			g, _ := resultCapabilityGateway(t, a)
			b, _ := resultCapabilityGateway(t, &resultCapabilityRuntime{instance: "B", omit: "BrokerService.CollectSpecialistTask"})
			a.hold.Store(true)
			done := make(chan error, 1)
			go func() {
				_, err := g.V2().GetCapabilities(provider.ResultReadContext(t.Context(), "A"), &pb.GetCapabilitiesRequest{MinimumProtocolVersion: 2, MaximumProtocolVersion: 2})
				done <- err
			}()
			<-a.entered
			installResultReplacement(g, b)
			before := g.Status()
			a.failure.Store(failure)
			close(a.release)
			err := <-done
			if failure == 0 && !errors.Is(err, provider.ErrResultReadReplaced) || failure == 1 && connect.CodeOf(err) != connect.CodeUnavailable || failure == 2 && !errors.Is(err, provider.ErrIncompatible) {
				t.Fatal("old error classification changed", err)
			}
			after := g.Status()
			g.mu.Lock()
			stored := g.err
			g.mu.Unlock()
			if after.Health != before.Health || after.ChannelReady != before.ChannelReady || after.RestartsRemaining != before.RestartsRemaining || stored != nil {
				t.Fatal("stale A changed B", before, after, stored)
			}
		})
	}
}
func TestV2FencedCurrentCapabilityFailureStillInvalidatesHealth(t *testing.T) {
	for _, failure := range []int32{1, 2} {
		t.Run(string(rune('0'+failure)), func(t *testing.T) {
			a := &resultCapabilityRuntime{instance: "A"}
			g, _ := resultCapabilityGateway(t, a)
			a.failure.Store(failure)
			_, err := g.V2().GetCapabilities(provider.ResultReadContext(t.Context(), "A"), &pb.GetCapabilitiesRequest{MinimumProtocolVersion: 2, MaximumProtocolVersion: 2})
			if err == nil || g.Status().ChannelReady {
				t.Fatal("current failure was ignored", err, g.Status())
			}
			if failure == 2 && (g.Status().Health != "incompatible" || g.Status().RestartsRemaining != 0) {
				t.Fatal(g.Status())
			}
		})
	}
}
func TestV2FencedCallerCancellationDoesNotInvalidateHealth(t *testing.T) {
	g, _ := resultCapabilityGateway(t, &resultCapabilityRuntime{instance: "A"})
	ctx, cancel := context.WithCancel(provider.ResultReadContext(t.Context(), "A"))
	cancel()
	if _, err := g.V2().GetCapabilities(ctx, &pb.GetCapabilitiesRequest{MinimumProtocolVersion: 2, MaximumProtocolVersion: 2}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if s := g.Status(); s.Health != "ready" || !s.ChannelReady {
		t.Fatal(s)
	}
}
