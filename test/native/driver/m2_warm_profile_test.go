package main

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2/dolgoraev2connect"
)

type testWarmProfileRuntimeService struct {
	dolgoraev2connect.UnimplementedRuntimeServiceHandler
	calls          atomic.Int64
	serverInstance atomic.Value
}

func (s *testWarmProfileRuntimeService) GetProfile(
	_ context.Context,
	req *connect.Request[pb.GetProfileRequest],
) (*connect.Response[pb.GetProfileResponse], error) {
	if req.Msg.GetContext().GetProtocolVersion() != 2 ||
		req.Msg.GetContext().GetClientInstanceId() == "" ||
		req.Msg.GetContext().GetClientRequestId() == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid RequestContext"))
	}
	if req.Msg.GetProfileName() != m2WarmProfileDefaultName {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("unexpected profile_name"))
	}
	s.calls.Add(1)
	srvID, _ := s.serverInstance.Load().(string)
	if srvID == "" {
		srvID = "test-h3-server-instance"
	}
	return connect.NewResponse(&pb.GetProfileResponse{
		Context: &pb.ResponseContext{
			ProtocolVersion:  2,
			ServerInstanceId: srvID,
		},
		Profile: &pb.ProfileProjection{
			Name:          req.Msg.GetProfileName(),
			Compatibility: pb.ProfileCompatibility_PROFILE_COMPATIBILITY_COMPATIBLE,
		},
	}), nil
}

func TestM2WarmProfileProbeWaitsForWarmupResolvesOwnedSocketAndWritesReceipt(t *testing.T) {
	home, err := os.MkdirTemp("/tmp", "m2-wp-")
	if err != nil {
		t.Fatal(err)
	}
	home, err = filepath.EvalSymlinks(home)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(home) })
	if err := os.Chmod(home, 0o700); err != nil {
		t.Fatal(err)
	}

	runtimeRoot := filepath.Join(home, "Library/Caches/Gul/runtime")
	staleDir := filepath.Join(runtimeRoot, "g-01stale")
	liveDir := filepath.Join(runtimeRoot, "g-02live")
	for _, d := range []string{staleDir, liveDir} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}

	approval := strings.Repeat("a", 64)
	h3SHA := strings.Repeat("b", 64)

	staleOwner := m2GatewayOwner{
		Version: 1,
		Host:    m2GatewayProcessIdentity{PID: 1001, Seconds: 1700000000, Microseconds: 10},
		Child:   m2GatewayProcessIdentity{PID: 1002, Seconds: 1700000001, Microseconds: 20},
		SHA256:  h3SHA,
	}
	if err := writeM2PrivateReceiptAtomic(filepath.Join(staleDir, "owner.json"), staleOwner); err != nil {
		t.Fatal(err)
	}

	liveOwner := m2GatewayOwner{
		Version: 1,
		Host:    m2GatewayProcessIdentity{PID: 2001, Seconds: 1700000100, Microseconds: 111},
		Child:   m2GatewayProcessIdentity{PID: 2002, Seconds: 1700000101, Microseconds: 222},
		SHA256:  h3SHA,
	}
	if err := writeM2PrivateReceiptAtomic(filepath.Join(liveDir, "owner.json"), liveOwner); err != nil {
		t.Fatal(err)
	}

	sockPath := filepath.Join(liveDir, "rpc.sock")
	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	if err := os.Chmod(sockPath, 0o600); err != nil {
		t.Fatal(err)
	}

	svc := &testWarmProfileRuntimeService{}
	svc.serverInstance.Store("pinned-h3-instance-1")
	mux := http.NewServeMux()
	path, handler := dolgoraev2connect.NewRuntimeServiceHandler(svc)
	mux.Handle(path, handler)
	protocols := new(http.Protocols)
	protocols.SetHTTP1(true)
	protocols.SetUnencryptedHTTP2(true)
	srv := &http.Server{
		Handler:   mux,
		Protocols: protocols,
	}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })

	identityFn := func(pid int) (m2GatewayProcessIdentity, error) {
		switch pid {
		case 2001:
			return liveOwner.Host, nil
		case 2002:
			return liveOwner.Child, nil
		default:
			return m2GatewayProcessIdentity{}, errors.New("no such process")
		}
	}

	spec := m2D4TelemetrySpecForProfile{
		Schema:               "gul.native-m2-d4-telemetry-spec/v1",
		ApprovalSHA256:       approval,
		H3SHA256:             h3SHA,
		WarmupEndMonotonicNS: 1_000_000_000,
		ActiveRunIDs:         []string{"run-1"},
		ClosedSessionPrefix:  "m2-synthetic-closed-",
	}
	if err := writeM2PrivateReceiptAtomic(filepath.Join(home, "m2-d4-profile-measurement-spec.json"), spec); err != nil {
		t.Fatal(err)
	}

	var fakeClock atomic.Int64
	fakeClock.Store(950_000_000)
	nowFn := func() int64 {
		return fakeClock.Add(25_000_000)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	receipt, err := runM2WarmProfileProbeWithDeps(ctx, home, approval, h3SHA, 0, nowFn, identityFn)
	if err != nil {
		t.Fatalf("runM2WarmProfileProbeWithDeps failed: %v", err)
	}
	if svc.calls.Load() != 220 {
		t.Fatalf("expected 20 warmup + 200 timed GetProfile calls (220 total), got %d", svc.calls.Load())
	}
	if receipt.SourceClass != m2WarmProfileSourceClass || receipt.GulInProcess || receipt.SampleCount != 200 || receipt.ErrorCount != 0 {
		t.Fatalf("unexpected warm profile receipt: %+v", receipt)
	}

	receiptPath := filepath.Join(home, "m2-warm-profile-receipt.json")
	validated, err := validateM2WarmProfileReceipt(receiptPath, approval, h3SHA, 50.0)
	if err != nil || validated.GatewayChildPID != 2002 {
		t.Fatalf("validateM2WarmProfileReceipt failed: %+v err=%v", validated, err)
	}

	// Verify ServerInstanceId pinning across calls: changing server_instance_id mid-stream fails invokeDirectGetProfileOnce.
	httpClient, closeIdle, err := newUnixPublicV2HTTPClient(sockPath)
	if err != nil {
		t.Fatal(err)
	}
	defer closeIdle()
	rtClient := dolgoraev2connect.NewRuntimeServiceClient(httpClient, "http://localhost", connect.WithGRPC(), connect.WithReadMaxBytes(8<<20), connect.WithSendMaxBytes(8<<20))
	pinned := "pinned-h3-instance-1"
	svc.serverInstance.Store("different-h3-instance-2")
	if _, err := invokeDirectGetProfileOnce(ctx, rtClient, "01950000-0000-7000-8000-000000000001", &pinned, nowFn); err == nil {
		t.Fatal("expected error when GetProfile server_instance_id changed from pinned value")
	}

	// Reject legacy ChildPID schema in owner.json.
	legacyDir := filepath.Join(runtimeRoot, "g-03legacy")
	if err := os.MkdirAll(legacyDir, 0o700); err != nil {
		t.Fatal(err)
	}
	legacyBytes, _ := json.Marshal(map[string]any{"ChildPID": 2002})
	if err := os.WriteFile(filepath.Join(legacyDir, "owner.json"), legacyBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	gotSocket, _, err := resolveOwnedPrimaryGatewaySocket(home, h3SHA, identityFn)
	if err != nil || gotSocket != sockPath {
		t.Fatalf("expected legacy ChildPID owner.json to be ignored and live g-02live selected, got %q err=%v", gotSocket, err)
	}
}
