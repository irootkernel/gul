package anchors

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

func fixtureGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	binary, err := newGitCommand()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(binary.binary, append([]string{"-C", dir, "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Env = append(binary.env, "GIT_ALLOW_PROTOCOL=file", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("Git fixture %v: %v: %s", args, err, out)
	}
	return strings.TrimSuffix(string(out), "\n")
}

func initRepository(t *testing.T, root string) {
	t.Helper()
	fixtureGit(t, root, "init", "-q", "--initial-branch=main", "--object-format=sha1")
}

func fixtureCommit(t *testing.T, root, message string) string {
	t.Helper()
	fixtureGit(t, root, "-c", "user.name=Anchor Fixture", "-c", "user.email=anchors@example.invalid",
		"commit", "-q", "--allow-empty", "--no-verify", "-m", message)
	return fixtureGit(t, root, "rev-parse", "HEAD")
}

func openFixture(t *testing.T, path string) *os.File {
	t.Helper()
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = file.Close() })
	return file
}

func discoverFixture(t *testing.T, path string) Discovery {
	t.Helper()
	result, err := Discover(t.Context(), openFixture(t, path))
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func diskFixturePath(t *testing.T, path string) string {
	t.Helper()
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatal(err)
	}
	return resolved
}

func expectedPathRef(kind, path string) Ref {
	return Ref(fmt.Sprintf("aq:git:%s:%x", kind, sha256.Sum256([]byte(path))))
}

func TestGitPathRefVectors(t *testing.T) {
	for _, vector := range []struct {
		kind, path string
		want       Ref
	}{
		{"repo", "/Users/example/src/project/.git", "aq:git:repo:def1d916fe498a7319bc673ab7ab69b8e31e6404cdaa56222bd5ea613a920ac4"},
		{"worktree", "/Users/example/src/project", "aq:git:worktree:af0505fdc612ecfe26f0a012a3955d641b8851a8f20eec2173e04537937331b1"},
	} {
		if got := pathRef(vector.kind, vector.path); got != vector.want {
			t.Errorf("ref = %s, want %s", got, vector.want)
		}
	}
}

func TestDiscoverUsesPhysicalPathBytes(t *testing.T) {
	parent := diskFixturePath(t, t.TempDir())
	name := " repo with\nembedded whitespace \t\n"
	root := filepath.Join(parent, name)
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	initRepository(t, root)
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(parent, alias); err != nil {
		t.Fatal(err)
	}
	got := discoverFixture(t, filepath.Join(alias, name))
	want := GitRefs{
		Repo:     expectedPathRef("repo", filepath.Join(root, ".git")),
		Worktree: expectedPathRef("worktree", root),
	}
	if got.GitRefs != want || !slices.Equal(got.Worktrees, []Ref{want.Worktree}) {
		t.Errorf("discover = %+v, want %+v and one worktree", got, want)
	}
}

func TestDiscoverLinkedWorktreeAndSubmodule(t *testing.T) {
	root := t.TempDir()
	initRepository(t, root)
	fixtureCommit(t, root, "initial")
	linked := filepath.Join(t.TempDir(), "linked worktree")
	fixtureGit(t, root, "worktree", "add", "-q", "--detach", linked)
	submoduleSource := t.TempDir()
	initRepository(t, submoduleSource)
	fixtureCommit(t, submoduleSource, "submodule source")
	fixtureGit(t, root, "submodule", "add", "-q", submoduleSource, "submodule")
	nested := filepath.Join(linked, "nested")
	if err := os.Mkdir(nested, 0o700); err != nil {
		t.Fatal(err)
	}
	main := discoverFixture(t, root)
	other := discoverFixture(t, nested)
	sub := discoverFixture(t, filepath.Join(root, "submodule"))
	if main.Repo != other.Repo || main.Worktree == other.Worktree || sub.Repo == main.Repo || sub.Repo == "" {
		t.Fatalf("unexpected Git identities: main=%+v linked=%+v submodule=%+v", main, other, sub)
	}
	if sub.Worktree == "" || !slices.Contains(sub.Worktrees, sub.Worktree) {
		t.Errorf("submodule discovery omitted its current worktree: %+v", sub)
	}
	want := []Ref{main.Worktree, other.Worktree}
	if !slices.Equal(main.Worktrees, want) || !slices.Equal(other.Worktrees, want) {
		t.Errorf("unexpected worktree order: main=%v linked=%v", main.Worktrees, other.Worktrees)
	}
}

func TestDiscoverNonGitAndBare(t *testing.T) {
	nonGit, bare := t.TempDir(), t.TempDir()
	fixtureGit(t, bare, "init", "--bare", "-q")
	for _, dir := range []string{nonGit, bare} {
		if got := discoverFixture(t, dir); got.Repo != "" || got.Worktree != "" || len(got.Worktrees) != 0 {
			t.Errorf("unexpected refs: %+v", got)
		}
	}
}

func testGitScript(t *testing.T, body string) string {
	t.Helper()
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte("#!/bin/sh\nset -eu\n"+body), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	return bin
}

func TestDiscoverRevalidatesEveryListedWorktree(t *testing.T) {
	root := t.TempDir()
	initRepository(t, root)
	fixtureCommit(t, root, "initial")
	stale := filepath.Join(root, "stale")
	if err := os.Mkdir(stale, 0o700); err != nil {
		t.Fatal(err)
	}
	other := t.TempDir()
	initRepository(t, other)
	linked := filepath.Join(t.TempDir(), "linked")
	fixtureGit(t, root, "worktree", "add", "-q", "--detach", linked)
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(root, alias); err != nil {
		t.Fatal(err)
	}
	list := filepath.Join(t.TempDir(), "list")
	data := "worktree " + stale + "\x00HEAD fixture\x00\x00" +
		"worktree " + other + "\x00HEAD fixture\x00\x00" +
		"worktree " + linked + "\x00prunable fixture\x00\x00" +
		"worktree " + linked + "\x00bare\x00\x00" +
		"worktree " + filepath.Join(root, "missing") + "\x00\x00" +
		"worktree " + root + "\x00HEAD fixture\x00\x00" +
		"worktree " + alias + "\x00HEAD fixture\x00\x00"
	if err := os.WriteFile(list, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	git, err := newGitCommand()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("ANCHOR_TEST_GIT", git.binary)
	t.Setenv("ANCHOR_TEST_LIST", list)
	testGitScript(t, `if [ "$8" = worktree ]; then
    exec /bin/cat "$ANCHOR_TEST_LIST"
fi
exec "$ANCHOR_TEST_GIT" "$@"
`)
	got := discoverFixture(t, root)
	if !slices.Equal(got.Worktrees, []Ref{got.Worktree}) {
		t.Errorf("discover kept stale, foreign, excluded or duplicate worktrees: %+v", got)
	}
}

func TestGitCommandUsesAbsolutePathAndSanitizedEnvironment(t *testing.T) {
	root := t.TempDir()
	initRepository(t, root)
	git, err := newGitCommand()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("ANCHOR_TEST_GIT", git.binary)
	for _, key := range []string{
		"GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_CONFIG_COUNT", "GIT_TRACE",
		"AQUARIUM_CONTEXT", "AQUARIUM_TEST_OVERRIDE", "DOLGORAE_ACTOR_TOKEN", "DOLGORAE_TEST_OVERRIDE",
	} {
		t.Setenv(key, "must-not-reach-git")
	}
	bin := testGitScript(t, `
[ "$1" = --no-optional-locks ] && [ "$2" = -c ] && [ "$3" = core.fsmonitor=false ]
[ "$4" = -c ] && [ "$5" = core.hooksPath=/dev/null ] && [ "$6" = -C ]
[ -z "$GIT_ALLOW_PROTOCOL" ] && [ "$GIT_TERMINAL_PROMPT" = 0 ]
[ -z "$( /usr/bin/env | /usr/bin/grep -E '^(GIT_(DIR|WORK_TREE|COMMON_DIR|CONFIG_COUNT|TRACE)=|(AQUARIUM|DOLGORAE)_)' )" ]
exec "$ANCHOR_TEST_GIT" "$@"
`)
	local := t.TempDir()
	if err := os.Symlink(bin, filepath.Join(local, "relative")); err != nil {
		t.Fatal(err)
	}
	t.Chdir(local)
	t.Setenv("PATH", ":relative")
	if _, err := newGitCommand(); !errors.Is(err, errGitUnavailable) {
		t.Fatalf("relative-only PATH: %v", err)
	}
	t.Setenv("PATH", ":relative:"+bin)
	if got := discoverFixture(t, root); got.Repo == "" || len(got.Worktrees) != 1 {
		t.Errorf("sanitized discovery failed: %+v", got)
	}
}

func TestGitErrorsExcludePathAndOutput(t *testing.T) {
	root := t.TempDir()
	testGitScript(t, `printf '%s\n' 'private-output-marker' "$7" >&2
exit 2
`)
	got, err := Discover(t.Context(), openFixture(t, root))
	if !errors.Is(err, errGitFailed) || strings.Contains(err.Error(), "private-output-marker") ||
		strings.Contains(err.Error(), root) || got.Repo != "" || got.Worktree != "" || len(got.Worktrees) != 0 {
		t.Fatalf("unexpected failed discovery: %+v, %v", got, err)
	}
}

func TestGitCommandCaps(t *testing.T) {
	dir := t.TempDir()
	testGitScript(t, `/usr/bin/head -c "$9" /dev/zero
/usr/bin/head -c "$8" /dev/zero >&2
`)
	git, err := newGitCommand()
	if err != nil {
		t.Fatal(err)
	}
	for _, limit := range []int64{gitHeadLimit, gitPathLimit, gitListLimit} {
		got, err := git.run(t.Context(), dir, limit, "4096", fmt.Sprint(limit))
		if err != nil || int64(len(got.stdout)) != limit || len(got.stderr) != 4096 {
			t.Fatalf("exact stdout cap %d: stdout=%d stderr=%d err=%v", limit, len(got.stdout), len(got.stderr), err)
		}
		got, err = git.run(t.Context(), dir, limit, "0", fmt.Sprint(limit+1))
		if !errors.Is(err, errGitOverflow) || got.stdout != nil || got.stderr != nil {
			t.Fatalf("stdout overflow %d: stdout=%d stderr=%d err=%v", limit, len(got.stdout), len(got.stderr), err)
		}
	}
}

func TestGitCommandKillsProcessGroup(t *testing.T) {
	for _, tc := range []struct {
		mode string
		want error
	}{
		{"timeout", context.DeadlineExceeded},
		{"cancel", context.Canceled},
		{"stdout", errGitOverflow},
		{"stderr", errGitOverflow},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			pids := filepath.Join(t.TempDir(), "pids")
			t.Setenv("ANCHOR_TEST_PIDS", pids)
			testGitScript(t, `/bin/sleep 30 &
printf '%s %s\n' "$$" "$!" > "$ANCHOR_TEST_PIDS"
case "$8" in
    timeout) exit 0 ;;
    cancel) wait ;;
    stdout) /usr/bin/yes private-output ;;
    stderr) /usr/bin/yes private-output >&2 ;;
esac
`)
			git, err := newGitCommand()
			if err != nil {
				t.Fatal(err)
			}
			timeout := 3 * time.Second
			if tc.mode == "timeout" {
				timeout = 500 * time.Millisecond
			}
			ctx, stop := context.WithTimeout(t.Context(), timeout)
			defer stop()
			if tc.mode == "cancel" {
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				defer cancel()
				go func() {
					for ctx.Err() == nil {
						if data, err := os.ReadFile(pids); err == nil && strings.HasSuffix(string(data), "\n") {
							cancel()
							return
						}
						time.Sleep(5 * time.Millisecond)
					}
				}()
			}
			got, err := git.run(ctx, t.TempDir(), gitHeadLimit, tc.mode)
			data, readErr := os.ReadFile(pids)
			var leader, child int
			if _, scanErr := fmt.Sscan(string(data), &leader, &child); readErr != nil || scanErr != nil || leader <= 1 || child <= 1 {
				t.Fatalf("read fixture pids: %v %v", readErr, scanErr)
			}
			if !errors.Is(err, tc.want) || got.stdout != nil || got.stderr != nil {
				t.Errorf("git completion: stdout=%d stderr=%d err=%v, want %v", len(got.stdout), len(got.stderr), err, tc.want)
			}
			if err := syscall.Kill(leader, 0); !errors.Is(err, syscall.ESRCH) {
				t.Errorf("Git leader was not reaped: %v", err)
			}
			for deadline := time.Now().Add(time.Second); ; time.Sleep(10 * time.Millisecond) {
				status, err := exec.Command("/bin/ps", "-o", "stat=", "-p", fmt.Sprint(child)).Output()
				if errors.Is(syscall.Kill(child, 0), syscall.ESRCH) || err == nil && strings.HasPrefix(strings.TrimSpace(string(status)), "Z") {
					break
				}
				if time.Now().After(deadline) {
					_ = syscall.Kill(child, syscall.SIGKILL)
					t.Fatal("Git child survived process group cancellation")
				}
			}
		})
	}
}

func TestListWorktreeLabelsAndBindings(t *testing.T) {
	root := diskFixturePath(t, t.TempDir())
	initRepository(t, root)
	unborn, err := ListWorktrees(t.Context(), openFixture(t, root))
	if err != nil || len(unborn.Rows) != 1 || unborn.Rows[0].HeadOID != "" || unborn.Rows[0].Branch != "main" {
		t.Fatalf("unborn inventory: %+v, %v", unborn, err)
	}
	oid := fixtureCommit(t, root, "initial")
	parent := diskFixturePath(t, t.TempDir())
	linked := filepath.Join(parent, "linked worktree")
	fixtureGit(t, root, "worktree", "add", "-q", "--detach", linked)
	fixtureGit(t, root, "worktree", "lock", linked)
	fixtureGit(t, root, "worktree", "add", "-q", "--detach", filepath.Join(parent, "excluded\npath"))
	nested := filepath.Join(linked, "nested")
	if err := os.Mkdir(nested, 0o700); err != nil {
		t.Fatal(err)
	}

	inventory, err := ListWorktrees(t.Context(), openFixture(t, nested))
	if err != nil || len(inventory.Rows) != 2 || inventory.Worktree != expectedPathRef("worktree", linked) {
		t.Fatalf("linked inventory: %+v, %v", inventory, err)
	}
	main, detached := inventory.Rows[0], inventory.Rows[1]
	if !main.Primary || main.Detached || main.Branch != "main" || main.HeadOID != oid ||
		detached.Primary || !detached.Detached || detached.Branch != "" || detached.HeadOID != oid ||
		!detached.Binding.SameRepository(main.Binding) {
		t.Fatalf("inventory labels/bindings: %+v", inventory.Rows)
	}

	foreign := diskFixturePath(t, t.TempDir())
	initRepository(t, foreign)
	if err := os.WriteFile(filepath.Join(linked, ".git"), []byte("gitdir: "+filepath.Join(foreign, ".git")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if id, _ := DirectoryID(linked); id != detached.Binding.RootID || detached.Binding.Valid() || !main.Binding.Valid() {
		t.Fatal("rewriting a linked gitfile did not invalidate only its binding")
	}
	nonGit, err := ListWorktrees(t.Context(), openFixture(t, t.TempDir()))
	if err != nil || len(nonGit.Rows) != 0 || nonGit.Repo != "" || nonGit.Worktree != "" {
		t.Fatalf("non-Git inventory: %+v, %v", nonGit, err)
	}
}
