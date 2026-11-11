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

func TestNativeTimelineFaultIsOneShotAndFencesMaterial(t *testing.T) {
	root, err := os.MkdirTemp("/tmp", "gul-native-timeline-")
	if err != nil {
		t.Fatal(err)
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(root) })
	os.Chmod(root, 0700)
	spec := nativeTimelineFaultSpec{
		Schema:      "gul.native-m2-timeline-fault/v1",
		Approval:    hex.EncodeToString(make([]byte, 32)),
		H3:          FixedH3SHA256,
		Workspace:   root,
		Run:         "run-500",
		AfterCursor: "opaque-cursor-40",
	}
	body, _ := json.Marshal(spec)
	path := filepath.Join(root, "m2-timeline-fault.json")
	if err = os.WriteFile(path, body, 0600); err != nil {
		t.Fatal(err)
	}
	g := New(Config{Home: root, DevelopmentCandidate: FixedH3Candidate, WorkspaceRoots: []string{root}})
	runRef := &pb.RunRef{RunId: "run-500", Workspace: &pb.WorkspaceRef{AbsolutePath: root, ExpectedWorkspaceId: "workspace"}}
	firstPage := &pb.ListRunTimelineItemsRequest{Run: runRef, AfterCursor: ""}
	if err = g.nativeTimelineBeforeRead(firstPage); err != nil {
		t.Fatalf("first page before AfterCursor=%q should pass through: %v", spec.AfterCursor, err)
	}
	secondPage := &pb.ListRunTimelineItemsRequest{Run: runRef, AfterCursor: "opaque-cursor-40"}
	if err = g.nativeTimelineBeforeRead(secondPage); connect.CodeOf(err) != connect.CodeUnavailable {
		t.Fatalf("expected unavailable on armed page, got %v", err)
	}
	var rpc *connect.Error
	if !errors.As(err, &rpc) || len(rpc.Details()) != 0 {
		t.Fatal("fabricated provider detail", err)
	}
	receiptPath := filepath.Join(root, "m2-timeline-fault-receipt.json")
	var receipt nativeTimelineFaultReceipt
	if err = readNativeReplayFile(receiptPath, &receipt); err != nil {
		t.Fatal(err)
	}
	if receipt.Forwarded || receipt.Synthesized || receipt.Run != "run-500" || receipt.AfterCursor != "opaque-cursor-40" {
		t.Fatalf("unexpected timeline fault receipt: %+v", receipt)
	}
	// A receipt must not release the fault while newer Run/Interaction work advances.
	if err = g.nativeTimelineBeforeRead(secondPage); connect.CodeOf(err) != connect.CodeUnavailable {
		t.Fatalf("expected fault to remain armed after receipt, got %v", err)
	}
	os.Chmod(path, 0644)
	if err = g.nativeTimelineBeforeRead(secondPage); !errors.Is(err, ErrIdentity) {
		t.Fatal("unsafe timeline fault spec admitted", err)
	}
	if err = os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err = g.nativeTimelineBeforeRead(secondPage); err != nil {
		t.Fatalf("removed spec did not release fault: %v", err)
	}
}
