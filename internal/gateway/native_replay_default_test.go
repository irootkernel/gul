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
	spec := map[string]string{"schema": "gul.native-presend-fault/v1", "approval_sha256": hex.EncodeToString(make([]byte, 32)), "h3_sha256": FixedH3SHA256, "workspace": root, "message_sha256": hex.EncodeToString(sum[:])}
	body, err := json.Marshal(spec)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(root, "gate-b-presend-fault.json"), body, 0600); err != nil {
		t.Fatal(err)
	}
	g := New(Config{DevelopmentCandidate: FixedH3Candidate, Home: root, WorkspaceRoots: []string{root}})
	q := &pb.SubmitTurnRequest{IdempotencyKey: "original", Run: &pb.RunRef{RunId: "run", Workspace: &pb.WorkspaceRef{AbsolutePath: root, ExpectedWorkspaceId: "workspace"}}, Message: message, ExpectedStateRevision: 7}
	if err = g.nativeReplayBeforeSend(q); err != nil {
		t.Fatal(err)
	}
	if err = g.nativeReplayObserveLookup(nil, nil); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"gate-b-presend-receipt.json", "gate-b-presend-lookups.jsonl"} {
		if _, err = os.Stat(filepath.Join(root, name)); !os.IsNotExist(err) {
			t.Fatal("inert build produced a fault artifact", name, err)
		}
	}
}
