package anchors

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/rootkernel/gul/internal/testutil"
)

func TestDeployInt_DarwinAPFSStoredCase(t *testing.T) {
	testutil.RequireDeploy(t)
	requireAPFS := os.Getenv("GUL_REQUIRE_APFS_ANCHOR_TEST") == "1"
	unavailable := func(message string, detail any) {
		t.Helper()
		if requireAPFS {
			t.Fatalf("%s: %v", message, detail)
		}
		t.Skipf("%s: %v", message, detail)
	}

	parent := diskFixturePath(t, t.TempDir())
	var fs unix.Statfs_t
	if err := unix.Statfs(parent, &fs); err != nil {
		unavailable("cannot check APFS fixture volume", err)
	}
	if name := unix.ByteSliceToString(fs.Fstypename[:]); name != "apfs" {
		unavailable("fixture volume is not APFS", name)
	}
	const stored = "MiXeD-Workspace"
	real := filepath.Join(parent, stored)
	if err := os.Mkdir(real, 0o700); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(parent, strings.ToLower(stored))
	aliasInfo, err := os.Stat(alias)
	if errors.Is(err, os.ErrNotExist) {
		unavailable("APFS fixture volume is case-sensitive", err)
	}
	if err != nil {
		t.Fatal(err)
	}
	realInfo, err := os.Stat(real)
	if err != nil || !os.SameFile(aliasInfo, realInfo) {
		t.Fatalf("case alias does not name the stored directory: %v", err)
	}

	initRepository(t, real)
	// Read the stored spelling from directory entries. The expected digest
	// uses neither F_GETPATH nor the discovery implementation.
	entries, err := os.ReadDir(parent)
	if err != nil || len(entries) != 1 || entries[0].Name() != stored {
		t.Fatalf("unexpected workspace spelling on disk: %v, %v", entries, err)
	}
	storedRoot := filepath.Join(parent, entries[0].Name())
	entries, err = os.ReadDir(storedRoot)
	if err != nil || len(entries) != 1 || entries[0].Name() != ".git" {
		t.Fatalf("unexpected common directory spelling on disk: %v, %v", entries, err)
	}
	want := GitRefs{
		Repo:     expectedPathRef("repo", filepath.Join(storedRoot, entries[0].Name())),
		Worktree: expectedPathRef("worktree", storedRoot),
	}
	if path, err := DirectoryPath(openFixture(t, alias)); err != nil || path != storedRoot {
		t.Fatalf("F_GETPATH returned %q, want %q: %v", path, storedRoot, err)
	}
	fromAlias, fromReal := discoverFixture(t, alias), discoverFixture(t, real)
	if fromAlias.GitRefs != fromReal.GitRefs {
		t.Errorf("alias refs %+v differ from real refs %+v", fromAlias.GitRefs, fromReal.GitRefs)
	}
	if fromAlias.GitRefs != want || fromReal.GitRefs != want {
		t.Errorf("alias refs %+v and real refs %+v, want stored-case hashes %+v", fromAlias.GitRefs, fromReal.GitRefs, want)
	}
}
