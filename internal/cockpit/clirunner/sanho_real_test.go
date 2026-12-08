//go:build unix

package clirunner

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/domain"
)

func TestSanhoV0210Contract(t *testing.T) {
	binary := os.Getenv("GUL_E24_SANHO_BIN")
	if binary == "" {
		t.Skip("set GUL_E24_SANHO_BIN to the isolated sanho-v0.2.10 executable")
	}
	if !filepath.IsAbs(binary) {
		t.Fatal("GUL_E24_SANHO_BIN must be absolute")
	}
	raw, err := os.ReadFile(binary)
	if err != nil {
		t.Fatal(err)
	}
	const digest = "sha256:98d8a987b82a93e81b34fdc9eb25187d1fe1bf7857ef9e4fd664352280c58a27"
	if got := contracts.RawDigest(raw); got != digest {
		t.Fatalf("Sanho digest %s, want %s", got, digest)
	}

	t.Setenv("TMPDIR", "/tmp")
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	home, gitDir, temp := filepath.Join(root, "home"), filepath.Join(root, "bin"), filepath.Join(root, "tmp")
	for _, dir := range []string{home, gitDir, temp} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	git, err := exec.LookPath("git")
	if err != nil || !filepath.IsAbs(git) {
		t.Fatalf("fixture needs Git on an absolute PATH entry: %q %v", git, err)
	}
	gitCalls := filepath.Join(root, "git.calls")
	const shim = `#!/bin/sh
printf '%s\n' "${GIT_OPTIONAL_LOCKS-unset}" >> "$GUL_SANHO_GIT_CALLS"
exec "$GUL_SANHO_REAL_GIT" "$@"
`
	if err := os.WriteFile(filepath.Join(gitDir, "git"), []byte(shim), 0700); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{
		"HOME": home, "SANHO_HOME": filepath.Join(root, "sanho-home"), "TMPDIR": temp,
		"PATH": gitDir + ":/usr/bin:/bin", "GIT_OPTIONAL_LOCKS": "0",
		"GIT_CONFIG_NOSYSTEM": "1", "GIT_CONFIG_GLOBAL": "/dev/null",
		"GIT_ALLOW_PROTOCOL": "file", "GIT_TERMINAL_PROMPT": "0",
		"GIT_AUTHOR_NAME": "Gul fixture", "GIT_AUTHOR_EMAIL": "fixture@gul.invalid",
		"GIT_COMMITTER_NAME": "Gul fixture", "GIT_COMMITTER_EMAIL": "fixture@gul.invalid",
		"GUL_SANHO_REAL_GIT": git, "GUL_SANHO_GIT_CALLS": gitCalls,
	}
	command := func(dir, executable, input string, args ...string) []byte {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), executable, args...)
		cmd.Dir = dir
		cmd.Env = commandEnvironment(env, os.LookupEnv)
		cmd.Stdin = strings.NewReader(input)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s %v: %v\n%s", filepath.Base(executable), args, err, out)
		}
		return out
	}
	reg := domain.ToolRegistration{ID: domain.ToolSanho, Enabled: true, Remote: true,
		Locator: domain.ToolLocator{Kind: domain.LocatorBinary, Path: binary},
		Pin:     domain.ToolPin{Kind: domain.PinVersionRange, Min: "v0.2.10"},
		CLI:     &domain.ToolCLI{TargetMode: domain.TargetCWD, Environment: env},
	}
	version, err := contracts.ReadHandshake(command("/", binary, "", "version", "--json"), reg)
	if err != nil || version.Version != "v0.2.10" {
		t.Fatalf("Sanho handshake version %q: %v", version.Version, err)
	}

	docs, app, unmanaged := filepath.Join(root, "canonical.git"), filepath.Join(root, "app"), filepath.Join(root, "unmanaged")
	command(root, git, "", "init", "-q", "--bare", "-b", "main", docs)
	command(root, git, "", "init", "-q", "-b", "main", app)
	command(root, git, "", "init", "-q", "-b", "main", unmanaged)
	gitObject := func(dir, input string, args ...string) string {
		t.Helper()
		return strings.TrimSpace(string(command(dir, git, input, args...)))
	}
	blob := gitObject(docs, "# Fixture docs\n", "hash-object", "-w", "--stdin")
	tree := gitObject(docs, fmt.Sprintf("100644 blob %s\tREADME.md\n", blob), "mktree")
	head := gitObject(docs, "", "commit-tree", tree, "-m", "Canonical docs")
	command(docs, git, "", "update-ref", "refs/heads/main", head)
	tree = gitObject(app, "", "mktree")
	head = gitObject(app, "", "commit-tree", tree, "-m", "App checkout")
	command(app, git, "", "update-ref", "refs/heads/main", head)
	command(app, git, "", "read-tree", "HEAD")
	command(app, binary, "", "init", "--project", "gul-fixture", "--docs-repo-url", docs,
		"--actor-email", "fixture@gul.invalid", "--force", "-y")

	index := filepath.Join(app, ".git", "index")
	before, err := os.ReadFile(index)
	if err != nil {
		t.Fatal(err)
	}
	beforeInfo, err := os.Stat(index)
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, gitCalls, nil)
	tool, err := New().Register(t.Context(), reg)
	if err != nil {
		t.Fatal(err)
	}
	target := bindGitTarget(t, Target{WorkspaceID: "app", Root: app})
	for _, id := range []string{"status", "log", "preview", "sync --inspect", "state --all"} {
		req := userRead(id, target)
		req.Remote = true
		if id == "state --all" {
			req.Target, req.Remote = Target{}, false
		}
		result, err := tool.Read(t.Context(), req, Snapshot{})
		if err != nil || !result.Read.HasData() || result.Read.Metadata().Schema != contracts.SanhoReadSchema(id) {
			failure, _ := result.Read.Failure()
			body, stderr := result.LocalDiagnostics()
			t.Fatalf("%s: %v %+v %s %s", id, err, failure, body, stderr)
		}
		if req.Remote {
			if _, err := result.ProjectRemote(); err != nil {
				t.Fatalf("%s DTO: %v", id, err)
			}
		}
	}
	outside := bindGitTarget(t, Target{WorkspaceID: "unmanaged", Root: unmanaged})
	result, err := tool.Read(t.Context(), userRead("status", outside), Snapshot{})
	failure, failed := result.Read.Failure()
	if err != nil || !failed || failure.Code != "not_in_workspace" || failure.Class != contracts.ActionEmpty {
		t.Fatalf("unmanaged workspace: %+v %v", failure, err)
	}
	calls, err := os.ReadFile(gitCalls)
	if err != nil || len(calls) == 0 {
		t.Fatalf("missing real Git child observations: %s %v", calls, err)
	}
	for _, value := range strings.Fields(string(calls)) {
		if value != "0" {
			t.Fatalf("Git child GIT_OPTIONAL_LOCKS = %q", value)
		}
	}
	after, err := os.ReadFile(index)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("fixture index bytes changed: %v", err)
	}
	afterInfo, err := os.Stat(index)
	if err != nil || !os.SameFile(beforeInfo, afterInfo) || !beforeInfo.ModTime().Equal(afterInfo.ModTime()) {
		t.Fatalf("fixture index rewritten: %v", err)
	}
	t.Log("pinned v0.2.10 identity, five observations, native empty error and Git child/index checks passed")
}
