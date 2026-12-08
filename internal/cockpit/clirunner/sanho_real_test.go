//go:build unix

package clirunner

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/domain"
	"github.com/rootkernel/gul/test/acceptance/sanhofixture"
)

func TestSanhoV0210Contract(t *testing.T) {
	binary := sanhofixture.RequireBinary(t)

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
		cmd.Env = commandEnvironment(domain.ToolSanho, env, os.LookupEnv)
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
	if tool.PollSafe() {
		t.Fatal("v0.2.10 fallback must not enable background polling")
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
	t.Log("pinned v0.2.10 fallback identity, explicit-only gate, five observations, native empty error and Git child/index checks passed")
}

func TestSanhoEPIC004ContractAndPollSafety(t *testing.T) {
	f := sanhofixture.OpenEPIC004(t)
	parent := filepath.Join(f.Root, "workspaces")
	if err := os.Mkdir(parent, 0700); err != nil {
		t.Fatal(err)
	}
	repo := f.NewRepository(t, parent)
	f.BeginObservation(t, &repo)

	tool, err := New().Register(t.Context(), f.Registration)
	if err != nil {
		t.Fatalf("register sanho-epic004: %v", err)
	}
	if !tool.PollSafe() {
		t.Fatal("sanho-epic004 did not report PollSafe() == true")
	}

	target := bindGitTarget(t, Target{WorkspaceID: "app", Root: repo.Root})
	allowPoll := func(context.Context) bool { return true }
	for _, tc := range []struct {
		id      string
		target  Target
		purpose Purpose
		remote  bool
	}{
		{"status", target, PurposePoll, true},
		{"status", target, PurposeUserRequest, true},
		{"log", target, PurposeUserRequest, true},
		{"preview", target, PurposeUserRequest, true},
		{"sync --inspect", target, PurposeUserRequest, true},
		{"version", Target{}, PurposeUserRequest, true},
		{"state --all", Target{}, PurposeUserRequest, false},
	} {
		req := Request{ReadID: tc.id, Target: tc.target, Purpose: tc.purpose, Remote: tc.remote}
		if tc.purpose == PurposePoll {
			req.Authorize = allowPoll
		}
		res, err := tool.Read(t.Context(), req, Snapshot{})
		if err != nil || !res.Read.HasData() || res.Read.Metadata().Schema != contracts.SanhoReadSchema(tc.id) {
			failure, _ := res.Read.Failure()
			body, stderr := res.LocalDiagnostics()
			t.Fatalf("%s (%d): %v %+v %s %s", tc.id, tc.purpose, err, failure, body, stderr)
		}
		if tc.id == "status" {
			dto, err := res.ProjectRemote()
			if err != nil {
				t.Fatalf("status DTO: %v", err)
			}
			var doc struct {
				SiblingsStatus *struct {
					Known  bool    `json:"known"`
					Reason *string `json:"reason"`
				} `json:"siblings_status"`
			}
			if err := json.Unmarshal(dto, &doc); err != nil || doc.SiblingsStatus == nil || !doc.SiblingsStatus.Known || doc.SiblingsStatus.Reason != nil {
				t.Fatalf("healthy siblings_status mismatch: %s (%v)", dto, err)
			}
		}
	}

	if _, err := tool.Read(t.Context(), userRead("show", target), Snapshot{}); !errors.Is(err, ErrRead) {
		t.Fatalf("show entered sanho-epic004 allowlist: %v", err)
	}
	outside := bindGitTarget(t, Target{WorkspaceID: "unmanaged", Root: repo.Unmanaged})
	if res, err := tool.Read(t.Context(), userRead("status", outside), Snapshot{}); err != nil {
		t.Fatal(err)
	} else if fail, ok := res.Read.Failure(); !ok || fail.Code != "not_in_workspace" || fail.Class != contracts.ActionEmpty {
		t.Fatalf("unmanaged workspace: %+v", fail)
	}

	// Verify byte-for-byte unchanged SANHO_HOME under missing dir, 0755 dir mode,
	// corrupt primary with intact .bak (registry_backup), and corrupt primary without .bak (registry_unreadable).
	t.Run("SANHO_HOME immutable across poll-safe cases", func(t *testing.T) {
		// Case 1: missing SANHO_HOME stays ENOENT.
		missingReg := f.Registration.Clone()
		missingHome := filepath.Join(f.Root, "missing-sanho-home")
		missingReg.CLI.Environment["SANHO_HOME"] = missingHome
		missingTool, err := New().Register(t.Context(), missingReg)
		if err != nil {
			t.Fatal(err)
		}
		before := sanhofixture.SnapshotHome(t, missingHome)
		if _, err := missingTool.Read(t.Context(), Request{ReadID: "status", Target: target, Purpose: PurposePoll, Authorize: allowPoll}, Snapshot{}); err != nil {
			t.Fatal(err)
		}
		sanhofixture.AssertHomeUnchanged(t, before)

		// Case 2: 0755 SANHO_HOME keeps exact 0755 permissions without chmod.
		wideReg := f.Registration.Clone()
		wideHome := filepath.Join(f.Root, "wide-sanho-home")
		if err := os.Mkdir(wideHome, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(wideHome, 0755); err != nil {
			t.Fatal(err)
		}
		wideReg.CLI.Environment["SANHO_HOME"] = wideHome
		wideTool, err := New().Register(t.Context(), wideReg)
		if err != nil {
			t.Fatal(err)
		}
		before = sanhofixture.SnapshotHome(t, wideHome)
		if _, err := wideTool.Read(t.Context(), Request{ReadID: "status", Target: target, Purpose: PurposePoll, Authorize: allowPoll}, Snapshot{}); err != nil {
			t.Fatal(err)
		}
		sanhofixture.AssertHomeUnchanged(t, before)

		// Case 3: corrupt state.json + intact .bak -> known:true, reason:"registry_backup", unchanged bytes.
		sanhoHome := f.Registration.CLI.Environment["SANHO_HOME"]
		statePath := filepath.Join(sanhoHome, "state.json")
		bakPath := filepath.Join(sanhoHome, "state.json.bak")
		origState, err := os.ReadFile(statePath)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(bakPath, origState, 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(statePath, []byte("{corrupt"), 0600); err != nil {
			t.Fatal(err)
		}
		before = sanhofixture.SnapshotHome(t, sanhoHome)
		res, err := tool.Read(t.Context(), Request{ReadID: "status", Target: target, Purpose: PurposePoll, Authorize: allowPoll}, Snapshot{})
		if err != nil {
			t.Fatal(err)
		}
		sanhofixture.AssertHomeUnchanged(t, before)
		dto, err := res.ProjectRemote()
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Contains(dto, []byte(`"siblings_status":{"known":true,"reason":"registry_backup"}`)) {
			t.Fatalf("expected registry_backup in %s", dto)
		}

		// Case 4: corrupt state.json + no .bak -> known:false, reason:"registry_unreadable", unchanged bytes.
		if err := os.Remove(bakPath); err != nil {
			t.Fatal(err)
		}
		before = sanhofixture.SnapshotHome(t, sanhoHome)
		res, err = tool.Read(t.Context(), Request{ReadID: "status", Target: target, Purpose: PurposePoll, Authorize: allowPoll}, Snapshot{})
		if err != nil {
			t.Fatal(err)
		}
		sanhofixture.AssertHomeUnchanged(t, before)
		if reason, degraded := res.Read.SanhoSiblingsDegraded(); !degraded || reason != "registry_unreadable" {
			t.Fatalf("expected SanhoSiblingsDegraded registry_unreadable, got (%q, %t)", reason, degraded)
		}
		dto, err = res.ProjectRemote()
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Contains(dto, []byte(`"siblings_status":{"known":false,"reason":"registry_unreadable"}`)) {
			t.Fatalf("expected registry_unreadable in %s", dto)
		}
	})

	f.AssertReadOnlyGit(t, repo)
}

func TestSanhoDevIncompatible(t *testing.T) {
	f := sanhofixture.OpenDev(t)
	if _, err := New().Register(t.Context(), f.Registration); !errors.Is(err, contracts.ErrIncompatible) {
		t.Fatalf("sanho-dev must be rejected as incompatible, got %v", err)
	}
}
