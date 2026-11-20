package engine_test

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"github.com/rootkernel/gul/internal/engine"
)

func TestPrivateV2ReplayRetainsExclusiveBytesAndRejectsUnsafeReads(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(base, 0700); err != nil {
		t.Fatal(err)
	}
	store := engine.V2WriteStore{Root: filepath.Join(base, "writes")}
	req := &pb.StartRunRequest{IdempotencyKey: "original-key", Workspace: &pb.WorkspaceRef{AbsolutePath: "/private/workspace", ExpectedWorkspaceId: "ws"}, Controller: &pb.ControllerCarrierRef{AbsoluteFilePath: "/private/carrier", ExpectedControllerId: "controller", ExpectedControllerGeneration: 1}}
	rel, digest, err := store.WriteStartRun("original", req)
	if err != nil {
		t.Fatal(err)
	}
	full := filepath.Join(store.Root, rel)
	original, err := os.ReadFile(full)
	if err != nil || bytes.Contains(original, []byte("/private/")) {
		t.Fatal("transient path persisted", err)
	}
	for _, path := range []string{store.Root, filepath.Dir(full), full} {
		info, err := os.Stat(path)
		expected := os.FileMode(0700)
		if path == full {
			expected = 0600
		}
		if err != nil || info.Mode().Perm() != expected {
			t.Fatal("private mode", path, err)
		}
	}
	req.IdempotencyKey = "different-key"
	if _, _, err := store.WriteStartRun("original", req); err == nil {
		t.Fatal("exclusive replay overwritten")
	}
	verify := func() {
		t.Helper()
		data, err := os.ReadFile(full)
		if err != nil || !bytes.Equal(data, original) {
			t.Fatal("original replay changed", err)
		}
	}
	verify()
	got, err := store.ReadStartRun(rel, digest)
	if err != nil || got.IdempotencyKey != "original-key" || got.Controller.AbsoluteFilePath != "" || got.Workspace.AbsolutePath != "" {
		t.Fatal("original identity changed", err)
	}
	if err := os.Chmod(full, 0644); err != nil {
		t.Fatal(err)
	}
	if got, err := store.ReadStartRun(rel, digest); err == nil || got != nil {
		t.Fatal("unsafe file mode accepted")
	}
	if err := os.Chmod(full, 0600); err != nil {
		t.Fatal(err)
	}
	verify()
	damaged := append([]byte(nil), original...)
	damaged[0] ^= 1
	if err := os.WriteFile(full, damaged, 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := store.ReadStartRun(rel, digest); err == nil || got != nil {
		t.Fatal("digest mismatch exposed partial message")
	}
	if err := os.WriteFile(full, original, 0600); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(base, "retained")
	if err := os.WriteFile(target, original, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(full); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, full); err != nil {
		t.Fatal(err)
	}
	if got, err := store.ReadStartRun(rel, digest); err == nil || got != nil {
		t.Fatal("symlink replay accepted")
	}
	if data, err := os.ReadFile(target); err != nil || !bytes.Equal(data, original) {
		t.Fatal("symlink target changed", err)
	}
	if err := os.Remove(full); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, original, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(store.Root, 0755); err != nil {
		t.Fatal(err)
	}
	if got, err := store.ReadStartRun(rel, digest); err == nil || got != nil {
		t.Fatal("unsafe directory accepted")
	}
	if err := os.Chmod(store.Root, 0700); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"../retained", "replay/../retained", "replay//original.pb", "/absolute"} {
		if got, err := store.ReadStartRun(bad, digest); err == nil || got != nil {
			t.Fatal("unsafe reference accepted", bad)
		}
	}
	verify()
}
