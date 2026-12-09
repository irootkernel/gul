package reviews

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/rootkernel/gul/test/acceptance/checks"
)

// Mulgae027e31a pins the isolated, unreleased Mulgae 027e31a build
// (v0.1.28-16-g027e31a), which prints mulgae-command-result.v27 documents.
var Mulgae027e31a = checks.BinaryPin{Env: "GUL_E26_MULGAE_BIN", SHA256: "053a3aefa474ac0de0220041451bfbb30dfcee6b661914a7bfb24d36c37370d1"}

// Isolated is one 0700 /tmp/e26m.* root holding the re-hashed binary copy,
// an isolated HOME, XDG and TMPDIR, HAEPARI_HOME and a Git project.
type Isolated struct {
	Env     map[string]string
	Project string
	Binary  string // The re-hashed copy; the pinned source never runs.

	root, link string
	before     map[string][]string
}

// IsolatedEnvironment verifies the pinned binary and builds the isolated
// root. Cleanups run after the caller's later ones (host and broker close):
// the orphan scan and file check first, then RemoveAll.
func IsolatedEnvironment(t testing.TB) *Isolated {
	t.Helper()
	source := Mulgae027e31a.Require(t)
	link, err := os.MkdirTemp("/tmp", "e26m.")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(link) })
	if err := os.Chmod(link, 0o700); err != nil {
		t.Fatal(err)
	}
	root, err := filepath.EvalSymlinks(link)
	if err != nil {
		t.Fatal(err)
	}
	i := &Isolated{root: root, link: link, Project: filepath.Join(root, "project"), Binary: filepath.Join(root, "bin", "mulgae"),
		Env: map[string]string{"PATH": "/usr/bin:/bin", "GIT_CONFIG_NOSYSTEM": "1", "GIT_CONFIG_GLOBAL": "/dev/null"}}
	for key, dir := range map[string]string{"HOME": "home", "XDG_CONFIG_HOME": "config", "XDG_DATA_HOME": "data",
		"XDG_CACHE_HOME": "cache", "TMPDIR": "tmp", "HAEPARI_HOME": "haepari"} {
		i.Env[key] = filepath.Join(root, dir)
	}
	for _, dir := range []string{i.Env["HOME"], i.Env["XDG_CONFIG_HOME"], i.Env["XDG_DATA_HOME"], i.Env["XDG_CACHE_HOME"],
		i.Env["TMPDIR"], i.Env["HAEPARI_HOME"], i.Project, filepath.Dir(i.Binary)} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for key, value := range i.Env {
		if strings.HasPrefix(key, "HAEPARI_") && key != "HAEPARI_HOME" { // No carrier or second state root.
			t.Fatalf("unexpected %s in the isolated environment", key)
		}
		if strings.HasPrefix(value, "/") && !strings.HasPrefix(value, "/private/tmp/") && key != "PATH" && key != "GIT_CONFIG_GLOBAL" {
			t.Fatalf("%s=%s is outside /private/tmp", key, value)
		}
	}
	i.copyBinary(t, source)
	git := exec.CommandContext(t.Context(), "/usr/bin/git", "-C", i.Project, "-c", "core.hooksPath=/dev/null", "init", "-q")
	git.Env = i.environ()
	if out, err := git.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, out)
	}
	i.before = i.files(t)
	t.Cleanup(func() {
		if leaked := i.scan(); len(leaked) != 0 {
			t.Errorf("isolated Mulgae processes outlived the test and were killed: %v", leaked)
		}
		if after := i.files(t); !maps(after, i.before) {
			t.Errorf("isolated Mulgae roots changed: before %v after %v", i.before, after)
		}
	})
	return i
}

func maps(a, b map[string][]string) bool {
	if len(a) != len(b) {
		return false
	}
	for key, value := range a {
		if !slices.Equal(value, b[key]) {
			return false
		}
	}
	return true
}

// copyBinary closes the time-of-check gap: only the re-hashed copy runs.
func (i *Isolated) copyBinary(t testing.TB, source string) {
	in, err := os.Open(source)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	out, err := os.OpenFile(i.Binary, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o700)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(out, in); err != nil {
		t.Fatal(err)
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(i.Binary)
	if err != nil {
		t.Fatal(err)
	}
	if sum := sha256.Sum256(raw); hex.EncodeToString(sum[:]) != Mulgae027e31a.SHA256 {
		t.Fatal("copied Mulgae binary does not match its pin")
	}
}

func (i *Isolated) environ() []string {
	env := make([]string, 0, len(i.Env))
	for key, value := range i.Env {
		env = append(env, key+"="+value)
	}
	slices.Sort(env)
	return env
}

// Command runs the copy with exactly Env in dir. It refuses any argv other
// than version --json and the two v27 captures.
func (i *Isolated) Command(t testing.TB, dir string, args ...string) *exec.Cmd {
	t.Helper()
	allowed := slices.Equal(args, []string{"version", "--json"}) ||
		len(args) == 5 && (args[0] == "status" || args[0] == "inspect") && args[1] == "--run" && args[3] == "--output" && args[4] == "json"
	if !allowed {
		t.Fatalf("refused isolated Mulgae argv %v", args)
	}
	cmd := exec.CommandContext(t.Context(), i.Binary, args...)
	cmd.Dir, cmd.Env = dir, i.environ()
	return cmd
}

// files lists the project (without .git), HOME and HAEPARI_HOME.
func (i *Isolated) files(t testing.TB) map[string][]string {
	out := map[string][]string{}
	for _, dir := range []string{i.Project, i.Env["HOME"], i.Env["HAEPARI_HOME"]} {
		err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() && entry.Name() == ".git" && filepath.Dir(path) == i.Project {
				return filepath.SkipDir
			}
			out[dir] = append(out[dir], path)
			return nil
		})
		if err != nil {
			t.Errorf("list %s: %v", dir, err)
		}
	}
	return out
}

// Unchanged lists dir outside .git and returns a check that fails the test
// if any entry was added or removed since. Real-binary tests use it for the
// Gul Workspace, where Gul spawns the binary.
func Unchanged(t testing.TB, dir string) func() {
	t.Helper()
	list := func() []string {
		var out []string
		err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() && entry.Name() == ".git" && filepath.Dir(path) == dir {
				return filepath.SkipDir
			}
			out = append(out, path)
			return nil
		})
		if err != nil {
			t.Fatalf("list %s: %v", dir, err)
		}
		return out
	}
	before := list()
	return func() {
		t.Helper()
		if after := list(); !slices.Equal(before, after) {
			t.Errorf("%s changed: before %v after %v", dir, before, after)
		}
	}
}

// scan waits about 3 s (the SIGTERM to SIGKILL grace) for processes that
// reference the copy or either spelling of the root, then kills and reports
// any that remain.
func (i *Isolated) scan() []string {
	markers := []string{i.Binary, i.root, i.link}
	var leaked []string
	for attempt := 0; attempt < 30; attempt++ {
		leaked = leaked[:0]
		out, err := exec.Command("/bin/ps", "-axo", "pid=,command=").Output()
		if err != nil {
			return []string{"process scan: " + err.Error()}
		}
		for line := range strings.Lines(string(out)) {
			fields := strings.Fields(line)
			if len(fields) < 2 || !slices.ContainsFunc(markers, func(marker string) bool { return strings.Contains(line, marker) }) {
				continue
			}
			if pid, err := strconv.Atoi(fields[0]); err == nil && pid != os.Getpid() {
				leaked = append(leaked, strings.TrimSpace(line))
			}
		}
		if len(leaked) == 0 {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	for _, line := range leaked {
		if pid, err := strconv.Atoi(strings.Fields(line)[0]); err == nil {
			_ = syscall.Kill(pid, syscall.SIGKILL)
		}
	}
	return leaked
}
