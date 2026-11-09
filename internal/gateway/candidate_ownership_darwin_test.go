package gateway

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestCandidateOwnerRecordKeepsExactImageNamespace(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	parent := filepath.Join(root, "g-candidate")
	if err = os.Mkdir(parent, 0700); err != nil {
		t.Fatal(err)
	}
	if err = writeOwnerForDigest(parent, os.Getpid(), FixedH3SHA256); err != nil {
		t.Fatal(err)
	}
	owner, err := readOwner(parent, FixedH3SHA256)
	if err != nil || owner.SHA256 != FixedH3SHA256 {
		t.Fatalf("candidate owner identity: %v", err)
	}
	if _, err = readOwner(parent, releasedExecutableDigest()); !errors.Is(err, ErrSocket) {
		t.Fatal("candidate owner was accepted in the released namespace")
	}
	if err = settleSelectedOrphans(t.Context(), root, FixedH3SHA256); !errors.Is(err, ErrAlreadyRunning) {
		t.Fatal("matching live host did not retain candidate ownership")
	}
	if err = settleSelectedOrphans(t.Context(), root, releasedExecutableDigest()); !errors.Is(err, ErrSocket) {
		t.Fatal("released namespace admitted a candidate owner")
	}
}
