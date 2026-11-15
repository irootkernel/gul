//go:build !native_gate_b || release || !darwin

package gateway

import (
	"context"
	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestNativeM2AcceptedLossIsInertOutsideNativeBuild(t *testing.T) {
	root, err := os.MkdirTemp("/tmp", "gul-mid-submit-inert-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(root) })
	before := filepath.Join(root, "m2-mid-submit-fault.json")
	if err := os.WriteFile(before, []byte("unsafe test control"), 0644); err != nil {
		t.Fatal(err)
	}
	g := New(Config{Home: root, DevelopmentCandidate: FixedH3Candidate, WorkspaceRoots: []string{root}})
	if err := g.nativeM2BeforeSend(&pb.SubmitTurnRequest{}); err != nil {
		t.Fatal(err)
	}
	if err := g.nativeM2AfterAccepted(context.Background(), nil, nil); err != nil {
		t.Fatal(err)
	}
	expired, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	if err := g.nativeM2AfterAccepted(expired, nil, nil); err != nil {
		t.Fatal(err)
	}
	canceled, stop := context.WithCancel(context.Background())
	stop()
	if err := g.nativeM2AfterAccepted(canceled, nil, nil); err != nil {
		t.Fatal(err)
	}
	files, err := os.ReadDir(root)
	if err != nil || len(files) != 1 {
		t.Fatalf("ordinary/release build accessed native fault controls: %v %v", files, err)
	}
}
