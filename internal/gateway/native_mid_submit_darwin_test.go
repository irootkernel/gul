//go:build native_gate_b && !release && darwin

package gateway

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect"
	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"google.golang.org/protobuf/proto"
)

func nativeM2Fixture(t *testing.T) (*Gateway, *pb.SubmitTurnRequest, *pb.SubmitTurnAccepted) {
	t.Helper()
	root, err := os.MkdirTemp("/tmp", "gul-native-mid-submit-")
	if err != nil {
		t.Fatal(err)
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(root) })
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	g := New(Config{Home: root, DevelopmentCandidate: FixedH3Candidate, WorkspaceRoots: []string{root}})
	q := &pb.SubmitTurnRequest{Run: &pb.RunRef{RunId: "run", Workspace: &pb.WorkspaceRef{AbsolutePath: root, ExpectedWorkspaceId: "workspace"}}, IdempotencyKey: "original-key", Message: "M2 accepted ACK fault", ExpectedStateRevision: 7}
	digest := sha256.Sum256([]byte(q.Message))
	spec := nativeReplaySpec{Schema: "gul.native-m2-mid-submit-fault/v1", Approval: hex.EncodeToString(make([]byte, 32)), H3: FixedH3SHA256, Workspace: root, Message: hex.EncodeToString(digest[:])}
	body, _ := json.Marshal(spec)
	if err := os.WriteFile(filepath.Join(root, "m2-mid-submit-fault.json"), body, 0600); err != nil {
		t.Fatal(err)
	}
	accepted := &pb.SubmitTurnAccepted{IdempotencyKey: q.IdempotencyKey, Run: &pb.RunProjection{RunId: q.Run.RunId}, AcceptedTurn: &pb.TurnProjection{TurnId: "accepted-turn"}, CorrelationId: "first-response"}
	return g, q, accepted
}

func nativeM2Proof(g *Gateway, b nativeM2Boundary) nativeM2KilledGateway {
	var proof nativeM2KilledGateway
	proof.Schema = "gul.native-m2-mid-submit-gateway-loss-receipt/v1"
	proof.Approval, proof.H3, proof.Run, proof.Key = b.Approval, FixedH3SHA256, b.Run, b.Key
	proof.Forwarded, proof.Handoff = true, true
	p := &proof.Process
	p.Role, p.UID, p.PID, p.PGID, p.Birth = "h3_gateway", os.Getuid(), 999999999, 999999999, "unit fixture birth"
	p.Image = filepath.Join(g.config.Home, "Library/Caches/Gul/runtime", "i-"+FixedH3SHA256[:10], "dolgorae")
	p.Argv, p.SHA = []string{p.Image, "serve", "--socket", "unit-fixture"}, FixedH3SHA256
	s := &proof.Signal
	s.Role, s.PID, s.PGID, s.Birth, s.SHA = p.Role, p.PID, p.PGID, p.Birth, p.SHA
	s.Signal, s.Rechecked, s.Absent, s.Samples, s.At = "SIGTERM", true, true, 5, 1
	return proof
}

func TestNativeM2LookupObservedBeforeGatewayLossReceipt(t *testing.T) {
	g, q, _ := nativeM2Fixture(t)
	if err := g.nativeM2BeforeSend(q); err != nil {
		t.Fatal(err)
	}
	request := &pb.LookupOperationRequest{Operation: &pb.OperationRef{
		OperationKind:  pb.OperationKind_OPERATION_KIND_SUBMIT_TURN,
		IdempotencyKey: q.IdempotencyKey,
		CallerScope:    &pb.CallerScope{Aggregate: &pb.CallerScope_RunId{RunId: q.Run.RunId}},
	}}
	response := &pb.LookupOperationResponse{Result: &pb.LookupOperationResponse_Absent{Absent: &pb.AbsentOperation{}}}
	if err := g.nativeReplayObserveLookup(request, response); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(g.config.Home, "m2-mid-submit-lookups.jsonl")
	first, err := os.ReadFile(path)
	if err != nil || len(first) == 0 {
		t.Fatalf("automatic lookup before gateway proof was lost: %q / %v", first, err)
	}
	request.Operation.CallerScope.Aggregate = &pb.CallerScope_RunId{RunId: "another-run"}
	if err := g.nativeReplayObserveLookup(request, response); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(path)
	if err != nil || string(first) != string(after) {
		t.Fatalf("unrelated Run lookup changed original operation log: %v", err)
	}
}

func TestNativeM2AcceptedBoundaryLosesAckOnceAfterBoundKill(t *testing.T) {
	g, q, accepted := nativeM2Fixture(t)
	if err := g.nativeM2BeforeSend(q); err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	go func() { result <- g.nativeM2AfterAccepted(ctx, q, accepted) }()
	var boundary nativeM2Boundary
	path := filepath.Join(g.config.Home, "m2-accepted-boundary.json")
	for {
		if err := readNativeReplayFile(path, &boundary); err == nil {
			break
		}
		select {
		case err := <-result:
			t.Fatalf("returned before accepted boundary: %v", err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(time.Millisecond):
		}
	}
	if boundary.Run != "run" || boundary.Key != "original-key" || boundary.Turn != "accepted-turn" || !boundary.Forwarded {
		t.Fatalf("lost actual response binding: %+v", boundary)
	}
	select {
	case err := <-result:
		t.Fatalf("ACK lost without kill proof: %v", err)
	default:
	}
	proof := nativeM2Proof(g, boundary)
	if !g.nativeM2KillMatches(proof, boundary) {
		t.Fatal("fixture proof mismatch")
	}
	if _, err := createNativeM2Evidence(filepath.Join(g.config.Home, "m2-mid-submit-gateway-loss-receipt.json"), proof); err != nil {
		t.Fatal(err)
	}
	if err := <-result; connect.CodeOf(err) != connect.CodeUnavailable {
		t.Fatalf("expected transport loss after proof: %v", err)
	}
	var injected nativeM2Boundary
	if err := readNativeReplayFile(filepath.Join(g.config.Home, "m2-accepted-loss-injected.json"), &injected); err != nil || injected != boundary {
		t.Fatalf("first loss did not retain its one-shot marker: %+v / %+v / %v", injected, boundary, err)
	}
	replay := proto.Clone(q).(*pb.SubmitTurnRequest)
	replay.Context = &pb.RequestContext{ClientRequestId: "fresh-request"}
	replay.ExpectedStateRevision++
	if err := g.nativeM2BeforeSend(replay); err != nil {
		t.Fatal("exact replay refused", err)
	}
	accepted.CorrelationId = "fresh-response"
	if err := g.nativeM2AfterAccepted(t.Context(), replay, accepted); err != nil {
		t.Fatal("ACK lost twice or correlation treated as material", err)
	}
	for _, change := range []func(*pb.SubmitTurnRequest){
		func(q *pb.SubmitTurnRequest) { q.IdempotencyKey = "new-key" },
		func(q *pb.SubmitTurnRequest) { q.Run.RunId = "another-run" },
		func(q *pb.SubmitTurnRequest) { q.WriteIntent = pb.WriteIntent_WRITE_INTENT_WRITE },
	} {
		changed := proto.Clone(q).(*pb.SubmitTurnRequest)
		change(changed)
		if err := g.nativeM2BeforeSend(changed); !errors.Is(err, ErrIdentity) {
			t.Fatalf("changed replay forwarded: %v", err)
		}
	}
}

func TestNativeM2RequiresRealAcceptedShapeAndKillIdentity(t *testing.T) {
	g, q, accepted := nativeM2Fixture(t)
	if err := g.nativeM2BeforeSend(q); err != nil {
		t.Fatal(err)
	}
	if err := g.nativeM2AfterAccepted(t.Context(), q, nil); connect.CodeOf(err) != connect.CodeUnavailable {
		t.Fatalf("ambiguous post-call shape became a no-effect refusal: %v", err)
	}
	material, _, err := g.nativeM2Material(q)
	if err != nil {
		t.Fatal(err)
	}
	b := nativeM2Boundary{nativeReplayReceipt: material, Turn: accepted.AcceptedTurn.TurnId}
	for _, change := range []func(*nativeM2KilledGateway){
		func(p *nativeM2KilledGateway) { p.Key = "new-key" },
		func(p *nativeM2KilledGateway) { p.Process.UID++ },
		func(p *nativeM2KilledGateway) { p.Signal.PID++ },
		func(p *nativeM2KilledGateway) { p.Signal.Rechecked = false },
		func(p *nativeM2KilledGateway) { p.Signal.Absent = false },
		func(p *nativeM2KilledGateway) { p.Signal.Samples = 4 },
		func(p *nativeM2KilledGateway) { p.H3 = "another-build" },
	} {
		proof := nativeM2Proof(g, b)
		change(&proof)
		if g.nativeM2KillMatches(proof, b) {
			t.Fatal("changed kill identity admitted")
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := g.nativeM2AfterAccepted(ctx, q, accepted); !errors.Is(err, context.Canceled) {
		t.Fatalf("missing kill proof ignored cancellation: %v", err)
	}
	path := filepath.Join(g.config.Home, "m2-mid-submit-fault.json")
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	if err := g.nativeM2BeforeSend(q); !errors.Is(err, ErrIdentity) {
		t.Fatalf("unsafe spec forwarded: %v", err)
	}
}
