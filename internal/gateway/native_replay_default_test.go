//go:build !native_gate_b || release || !darwin

package gateway

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
)

func TestNativeReplayFaultIsAbsentFromOrdinaryAndReleaseBuilds(t *testing.T) {
	for candidate, digest := range map[string]string{
		FixedH3Candidate:              FixedH3SHA256,
		CurrentQualificationCandidate: CurrentQualificationSHA256,
		Codex169Candidate:             Codex169SHA256,
	} {
		t.Run(candidate, func(t *testing.T) { testNativeReplayInert(t, candidate, digest) })
	}
}

func testNativeReplayInert(t *testing.T, candidate, digest string) {
	root, err := os.MkdirTemp("/tmp", "gul-inert-replay-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(root)
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	message := "native replay fixture"
	sum := sha256.Sum256([]byte(message))
	spec := map[string]string{"schema": "gul.native-presend-fault/v1", "approval_sha256": hex.EncodeToString(make([]byte, 32)), "h3_sha256": digest, "workspace": root, "message_sha256": hex.EncodeToString(sum[:])}
	body, err := json.Marshal(spec)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(root, "gate-b-presend-fault.json"), body, 0600); err != nil {
		t.Fatal(err)
	}
	timelineSpec := map[string]any{"schema": "gul.native-m2-timeline-fault/v1", "approval_sha256": hex.EncodeToString(make([]byte, 32)), "h3_sha256": digest, "workspace": root, "run_id": "run"}
	timelineBody, err := json.Marshal(timelineSpec)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(root, "m2-timeline-fault.json"), timelineBody, 0600); err != nil {
		t.Fatal(err)
	}
	g := New(Config{DevelopmentCandidate: candidate, Home: root, WorkspaceRoots: []string{root}})
	runRef := &pb.RunRef{RunId: "run", Workspace: &pb.WorkspaceRef{AbsolutePath: root, ExpectedWorkspaceId: "workspace"}}
	q := &pb.SubmitTurnRequest{IdempotencyKey: "original", Run: runRef, Message: message, ExpectedStateRevision: 7}
	if err = g.nativeReplayBeforeSend(q); err != nil {
		t.Fatal(err)
	}
	if err = g.nativeTimelineBeforeRead(&pb.ListRunTimelineItemsRequest{Run: runRef}); err != nil {
		t.Fatal(err)
	}
	if err = g.nativeReplayObserveLookup(nil, nil); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"gate-b-presend-receipt.json", "gate-b-presend-lookups.jsonl", "m2-timeline-fault-receipt.json", "m2-mid-submit-lookups.jsonl"} {
		if _, err = os.Stat(filepath.Join(root, name)); !os.IsNotExist(err) {
			t.Fatal("inert build produced a fault artifact", name, err)
		}
	}
}
