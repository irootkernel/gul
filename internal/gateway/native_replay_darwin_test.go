//go:build native_gate_b && !release && darwin

package gateway

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"connectrpc.com/connect"
	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"google.golang.org/protobuf/proto"
)

func TestNativeReplayFaultIsOneShotAndFencesMaterial(t *testing.T) {
	root, err := os.MkdirTemp("/tmp", "gul-native-replay-")
	if err != nil {
		t.Fatal(err)
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(root) })
	os.Chmod(root, 0700)
	message := "native replay fixture"
	sum := sha256.Sum256([]byte(message))
	spec := nativeReplaySpec{Schema: "gul.native-presend-fault/v1", Approval: hex.EncodeToString(make([]byte, 32)), H3: FixedH3SHA256, Workspace: root, Message: hex.EncodeToString(sum[:])}
	body, _ := json.Marshal(spec)
	path := filepath.Join(root, "gate-b-presend-fault.json")
	if err = os.WriteFile(path, body, 0600); err != nil {
		t.Fatal(err)
	}
	g := New(Config{Home: root, DevelopmentCandidate: FixedH3Candidate, WorkspaceRoots: []string{root}})
	q := &pb.SubmitTurnRequest{IdempotencyKey: "original", Run: &pb.RunRef{RunId: "run", Workspace: &pb.WorkspaceRef{AbsolutePath: root, ExpectedWorkspaceId: "workspace"}}, Message: message, ExpectedStateRevision: 7}
	if err = g.nativeReplayBeforeSend(q); connect.CodeOf(err) != connect.CodeUnavailable {
		t.Fatal(err)
	}
	var rpc *connect.Error
	if !errors.As(err, &rpc) || len(rpc.Details()) != 0 {
		t.Fatal("fabricated provider detail", err)
	}
	receipt := filepath.Join(root, "gate-b-presend-receipt.json")
	if info, err := os.Stat(receipt); err != nil || info.Mode().Perm() != 0600 {
		t.Fatal(info, err)
	}
	retry := proto.Clone(q).(*pb.SubmitTurnRequest)
	retry.ExpectedStateRevision = 8
	retry.Context = &pb.RequestContext{ClientRequestId: "new-context"}
	if err = g.nativeReplayBeforeSend(retry); err != nil {
		t.Fatal("exact replay with fresh precondition refused", err)
	}
	for _, change := range []func(*pb.SubmitTurnRequest){
		func(q *pb.SubmitTurnRequest) { q.IdempotencyKey = "new-key" },
		func(q *pb.SubmitTurnRequest) { q.Run.RunId = "new-run" },
		func(q *pb.SubmitTurnRequest) { q.WriteIntent = pb.WriteIntent_WRITE_INTENT_WRITE },
	} {
		changed := proto.Clone(q).(*pb.SubmitTurnRequest)
		change(changed)
		if err = g.nativeReplayBeforeSend(changed); !errors.Is(err, ErrIdentity) {
			t.Fatal("changed original material forwarded", err)
		}
	}
	os.Chmod(path, 0644)
	if err = g.nativeReplayBeforeSend(q); !errors.Is(err, ErrIdentity) {
		t.Fatal("unsafe spec admitted", err)
	}
}
