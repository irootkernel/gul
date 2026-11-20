//go:build native_gate_b && !release && darwin

package gateway

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"connectrpc.com/connect"
	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

func TestNativeReplayFaultIsOneShotAndFencesMaterial(t *testing.T) {
	for candidate, digest := range map[string]string{
		FixedH3Candidate:              FixedH3SHA256,
		CurrentQualificationCandidate: CurrentQualificationSHA256,
		Codex169Candidate:             Codex169SHA256,
	} {
		t.Run(candidate, func(t *testing.T) { testNativeReplayMaterial(t, candidate, digest) })
	}
}

func testNativeReplayMaterial(t *testing.T, candidate, digest string) {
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
	spec := nativeReplaySpec{Schema: "gul.native-presend-fault/v1", Approval: hex.EncodeToString(make([]byte, 32)), H3: digest, Workspace: root, Message: hex.EncodeToString(sum[:])}
	body, _ := json.Marshal(spec)
	path := filepath.Join(root, "gate-b-presend-fault.json")
	if err = os.WriteFile(path, body, 0600); err != nil {
		t.Fatal(err)
	}
	g := New(Config{Home: root, DevelopmentCandidate: candidate, WorkspaceRoots: []string{root}})
	q := &pb.SubmitTurnRequest{IdempotencyKey: "original", Run: &pb.RunRef{RunId: "run", Workspace: &pb.WorkspaceRef{AbsolutePath: root, ExpectedWorkspaceId: "workspace"}}, Message: message, ExpectedStateRevision: 7}
	mixed := spec
	mixed.H3 = FixedH3SHA256
	if mixed.H3 == digest {
		mixed.H3 = CurrentQualificationSHA256
	}
	mixedBody, _ := json.Marshal(mixed)
	if err := os.WriteFile(path, mixedBody, 0600); err != nil {
		t.Fatal(err)
	}
	if err := g.nativeReplayBeforeSend(q); !errors.Is(err, ErrIdentity) {
		t.Fatal("cross-candidate fault spec admitted", err)
	}
	if _, err := os.Lstat(filepath.Join(root, "gate-b-presend-receipt.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("rejected spec created a receipt", err)
	}
	if err := os.WriteFile(path, body, 0600); err != nil {
		t.Fatal(err)
	}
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

func TestNativeReplayNewCandidateFiltersM2AndLogsOnlyMatchingPresend(t *testing.T) {
	for _, candidate := range []string{CurrentQualificationCandidate, Codex169Candidate} {
		t.Run(candidate, func(t *testing.T) { testNativeReplayCandidateFilters(t, candidate) })
	}
}

func testNativeReplayCandidateFilters(t *testing.T, candidate string) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	g := New(Config{Home: root, DevelopmentCandidate: candidate, WorkspaceRoots: []string{root}})
	receipt := nativeReplayReceipt{Schema: "gul.native-m2-pending/v1", Run: "run", Key: "original"}
	body, _ := json.Marshal(receipt)
	if err := os.WriteFile(filepath.Join(root, "m2-mid-submit-pending.json"), body, 0600); err != nil {
		t.Fatal(err)
	}
	request := &pb.LookupOperationRequest{Operation: &pb.OperationRef{
		IdempotencyKey: "original", CallerScope: &pb.CallerScope{Aggregate: &pb.CallerScope_RunId{RunId: "run"}},
	}}
	response := &pb.LookupOperationResponse{Context: &pb.ResponseContext{ServerInstanceId: "server"}}
	if err := g.nativeReplayObserveLookup(request, response); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"m2-mid-submit-lookups.jsonl", "gate-b-presend-lookups.jsonl"} {
		if _, err := os.Lstat(filepath.Join(root, name)); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("M2 receipt activated new candidate lookup", name, err)
		}
	}
	receipt.Schema = "gul.native-presend-receipt/v1"
	body, _ = json.Marshal(receipt)
	path := filepath.Join(root, "gate-b-presend-receipt.json")
	if err := os.WriteFile(path, body, 0600); err != nil {
		t.Fatal(err)
	}
	foreign := proto.Clone(request).(*pb.LookupOperationRequest)
	foreign.Operation.IdempotencyKey = "different-key"
	if err := g.nativeReplayObserveLookup(foreign, response); err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(root, "gate-b-presend-lookups.jsonl")
	if _, err := os.Lstat(log); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("foreign operation activated lookup evidence", err)
	}
	if err := g.nativeReplayObserveLookup(request, response); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(log)
	want, marshalErr := protojson.Marshal(response)
	if err != nil || marshalErr != nil || !bytes.Equal(got, append(want, '\n')) {
		t.Fatal("original public response was not preserved", err, marshalErr)
	}
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	if err := g.nativeReplayObserveLookup(request, response); !errors.Is(err, ErrIdentity) {
		t.Fatal("unsafe receipt admitted", err)
	}
	if err := g.nativeTimelineBeforeRead(&pb.ListRunTimelineItemsRequest{}); err != nil {
		t.Fatal("new candidate enabled timeline fault", err)
	}
	if err := g.nativeM2BeforeSend(&pb.SubmitTurnRequest{}); err != nil {
		t.Fatal("new candidate enabled mid-submit fault", err)
	}
}

func TestNativeSpecialistCandidateCannotActivateReplaySeams(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	g := New(Config{Home: root, DevelopmentCandidate: NativeSpecialistCandidate, WorkspaceRoots: []string{root}})
	message := "native specialist fixture"
	sum := sha256.Sum256([]byte(message))
	spec := nativeReplaySpec{Schema: "gul.native-presend-fault/v1", Approval: hex.EncodeToString(make([]byte, 32)),
		H3: NativeSpecialistSHA256, Workspace: root, Message: hex.EncodeToString(sum[:])}
	body, _ := json.Marshal(spec)
	path := filepath.Join(root, "gate-b-presend-fault.json")
	if err := os.WriteFile(path, body, 0600); err != nil {
		t.Fatal(err)
	}
	request := &pb.SubmitTurnRequest{IdempotencyKey: "original", Message: message,
		Run: &pb.RunRef{RunId: "run", Workspace: &pb.WorkspaceRef{AbsolutePath: root, ExpectedWorkspaceId: "workspace"}}}
	if err := g.nativeReplayBeforeSend(request); err != nil {
		t.Fatal("third candidate injected fault", err)
	}
	if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, body) {
		t.Fatal("marker consumed", err)
	}
	receiptPath := filepath.Join(root, "gate-b-presend-receipt.json")
	if _, err := os.Lstat(receiptPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("inert call created receipt", err)
	}
	receipt, _ := json.Marshal(nativeReplayReceipt{Schema: "gul.native-presend-receipt/v1", Run: "run", Key: "original"})
	if err := os.WriteFile(receiptPath, receipt, 0600); err != nil {
		t.Fatal(err)
	}
	lookup := &pb.LookupOperationRequest{Operation: &pb.OperationRef{IdempotencyKey: "original",
		CallerScope: &pb.CallerScope{Aggregate: &pb.CallerScope_RunId{RunId: "run"}}}}
	if err := g.nativeReplayObserveLookup(lookup, &pb.LookupOperationResponse{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(root, "gate-b-presend-lookups.jsonl")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("third candidate activated lookup evidence", err)
	}
	// Admission must be inert before reading even an unsafe matching marker.
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	if err := g.nativeReplayBeforeSend(request); err != nil {
		t.Fatal("inert candidate read marker", err)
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
