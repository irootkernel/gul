// Package sanhofixture prepares local Git worktrees for pinned Sanho qualification.
package sanhofixture

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/rootkernel/gul/internal/domain"
)

const (
	BinaryEnv    = "GUL_E24_SANHO_BIN"
	BinaryPath   = "/tmp/init04-isolated-bins/sanho-v0.2.10"
	BinaryCommit = "510ac3fd3c200c6bc3402f80ed1914ec931eabd1"
	BinarySHA256 = "98d8a987b82a93e81b34fdc9eb25187d1fe1bf7857ef9e4fd664352280c58a27"

	EPIC004BinaryEnv    = "GUL_E25_SANHO_BIN"
	EPIC004BinaryPath   = "/tmp/init04-isolated-bins/sanho-epic004"
	EPIC004BinaryCommit = "d3dca29881ed547c9a4a81403863d613aa2582e2"
	EPIC004BinarySHA256 = "06cdcb3fce090ed645e5ccd6441f99b24f058357514e76bed4ad43634a348b2c"

	DevBinaryEnv    = "GUL_E25_SANHO_DEV_BIN"
	DevBinaryPath   = "/tmp/init04-isolated-bins/sanho-dev"
	DevBinarySHA256 = "200616675c19e659b9da0e6dea7f285c99d868faab9ff4d2f83f0ddb28052405"

	ActorEmail  = "sanho-fixture@gul.invalid"
	DisplayText = "<script>"
)

func requirePinnedBinary(t *testing.T, envName, wantPath, wantSHA string) string {
	t.Helper()
	binary := os.Getenv(envName)
	if binary == "" {
		t.Skip(envName + " is unset")
	}
	if binary != wantPath {
		t.Fatalf("%s must identify %s", envName, wantPath)
	}
	info, err := os.Stat(binary)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 {
		t.Fatalf("Sanho pin %s is not executable: %v", binary, err)
	}
	raw, err := os.ReadFile(binary)
	if err != nil {
		t.Fatal(err)
	}
	if digest := fmt.Sprintf("%x", sha256.Sum256(raw)); digest != wantSHA {
		t.Fatalf("Sanho SHA-256 = %s, want %s", digest, wantSHA)
	}
	return binary
}

func RequireBinary(t *testing.T) string {
	t.Helper()
	return requirePinnedBinary(t, BinaryEnv, BinaryPath, BinarySHA256)
}

func RequireEPIC004Binary(t *testing.T) string {
	t.Helper()
	return requirePinnedBinary(t, EPIC004BinaryEnv, EPIC004BinaryPath, EPIC004BinarySHA256)
}

func RequireDevBinary(t *testing.T) string {
	t.Helper()
	return requirePinnedBinary(t, DevBinaryEnv, DevBinaryPath, DevBinarySHA256)
}

type Fixture struct {
	Root         string
	Registration domain.ToolRegistration
	binary       string
	git          string
	gitCalls     string
}

type Repository struct {
	Root, Subdirectory, Unmanaged, NeverFetched  string
	CanonicalURL, CanonicalHead, NeverFetchedURL string
	Worktrees                                    map[string]string
	StandaloneRegistration                       domain.ToolRegistration
	indexes                                      map[string]indexState
}

type indexState struct {
	path string
	info os.FileInfo
	raw  []byte
}

// Open creates a disposable home and records every Git invocation by Sanho v0.2.10.
func Open(t *testing.T) Fixture {
	t.Helper()
	return openBinary(t, RequireBinary(t), domain.TargetCWD, "", nil)
}

// OpenEPIC004 creates a disposable home for the EPIC-004 hardened Sanho binary.
func OpenEPIC004(t *testing.T) Fixture {
	t.Helper()
	return openBinary(t, RequireEPIC004Binary(t), domain.TargetFlag, "-C", []string{"version", "--contract", "--json"})
}

// OpenDev creates a disposable home for the Sanho prerelease/dev binary.
func OpenDev(t *testing.T) Fixture {
	t.Helper()
	return openBinary(t, RequireDevBinary(t), domain.TargetFlag, "-C", []string{"version", "--contract", "--json"})
}

func openBinary(t *testing.T, binary string, targetMode, targetFlag string, probe []string) Fixture {
	t.Helper()
	git, err := exec.LookPath("git")
	if err != nil || !filepath.IsAbs(git) {
		t.Fatal("Sanho fixture requires Git on an absolute PATH entry")
	}
	tmp, err := filepath.EvalSymlinks("/tmp")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", tmp)
	root, err := os.MkdirTemp(tmp, "gul-e25-sanho-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(root); err != nil {
			t.Errorf("remove Sanho fixture: %v", err)
		}
		if _, err := os.Lstat(root); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("Sanho fixture root did not reach ENOENT: %v", err)
		}
	})
	home, bin, scratch := filepath.Join(root, "home"), filepath.Join(root, "bin"), filepath.Join(root, "tmp")
	for _, dir := range []string{home, bin, scratch} {
		mkdir(t, dir)
	}
	calls := filepath.Join(root, "git.calls")
	write(t, filepath.Join(bin, "git"), gitShim, 0700)
	return Fixture{
		Root: root, binary: binary, git: git, gitCalls: calls,
		Registration: domain.ToolRegistration{
			ID: domain.ToolSanho, Enabled: true, Remote: true,
			Locator: domain.ToolLocator{Kind: domain.LocatorBinary, Path: binary},
			Pin:     domain.ToolPin{Kind: domain.PinVersionRange, Min: "v0.2.10"},
			CLI: &domain.ToolCLI{
				TargetMode: targetMode, TargetFlag: targetFlag, HandshakeArgv: probe,
				Environment: map[string]string{
					"HOME": home, "SANHO_HOME": filepath.Join(root, "sanho-home"), "TMPDIR": scratch,
					"PATH": bin + ":/usr/bin:/bin", "GIT_OPTIONAL_LOCKS": "0",
					"GIT_CONFIG_NOSYSTEM": "1", "GIT_CONFIG_GLOBAL": "/dev/null",
					"GIT_ALLOW_PROTOCOL": "file", "GIT_TERMINAL_PROMPT": "0",
					"GIT_AUTHOR_NAME": "Gul fixture", "GIT_AUTHOR_EMAIL": ActorEmail,
					"GIT_COMMITTER_NAME": "Gul fixture", "GIT_COMMITTER_EMAIL": ActorEmail,
					"GUL_SANHO_REAL_GIT": git, "GUL_SANHO_GIT_CALLS": calls,
				},
			},
		},
	}
}

type HomeSnapshot struct {
	Root   string
	Exists bool
	Mode   os.FileMode
	Files  map[string][]byte
	Modes  map[string]os.FileMode
}

// SnapshotHome records the exact bytes and modes under SANHO_HOME (including ENOENT).
func SnapshotHome(t *testing.T, dir string) HomeSnapshot {
	t.Helper()
	snap := HomeSnapshot{Root: dir, Files: map[string][]byte{}, Modes: map[string]os.FileMode{}}
	info, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return snap
	}
	if err != nil {
		t.Fatal(err)
	}
	snap.Exists, snap.Mode = true, info.Mode()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		path := filepath.Join(dir, entry.Name())
		fi, err := os.Lstat(path)
		if err != nil {
			t.Fatal(err)
		}
		snap.Modes[entry.Name()] = fi.Mode()
		if fi.Mode().IsRegular() {
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			snap.Files[entry.Name()] = raw
		}
	}
	return snap
}

// AssertHomeUnchanged verifies SANHO_HOME stayed byte-for-byte and mode-for-mode identical.
func AssertHomeUnchanged(t *testing.T, before HomeSnapshot) {
	t.Helper()
	after := SnapshotHome(t, before.Root)
	if before.Exists != after.Exists || before.Mode != after.Mode {
		t.Fatalf("SANHO_HOME changed existence/mode: before=(exists=%t mode=%v) after=(exists=%t mode=%v)",
			before.Exists, before.Mode, after.Exists, after.Mode)
	}
	if !maps.Equal(before.Modes, after.Modes) {
		t.Fatalf("SANHO_HOME entries/modes changed: before=%v after=%v", before.Modes, after.Modes)
	}
	if len(before.Files) != len(after.Files) {
		t.Fatalf("SANHO_HOME file count changed: before=%d after=%d", len(before.Files), len(after.Files))
	}
	for name, raw := range before.Files {
		if !bytes.Equal(raw, after.Files[name]) {
			t.Fatalf("SANHO_HOME file %q changed bytes during observation", name)
		}
	}
}

const gitShim = `#!/bin/sh
line="${GIT_OPTIONAL_LOCKS-unset}	$PWD"
for arg do line="$line	$arg"; done
printf '%s\n' "$line" >> "$GUL_SANHO_GIT_CALLS"
exec "$GUL_SANHO_REAL_GIT" "$@"
`

// NewRepository places all application checkouts below the approved parent.
func (f Fixture) NewRepository(t *testing.T, parent string) Repository {
	t.Helper()
	canonical, empty := filepath.Join(f.Root, "canonical.git"), filepath.Join(f.Root, "empty.git")
	for _, dir := range []string{canonical, empty} {
		f.gitRun(t, f.Root, "init", "-q", "--bare", "-b", "main", dir)
	}
	repo := Repository{
		Root: filepath.Join(parent, "app"), Unmanaged: filepath.Join(parent, "unmanaged"),
		NeverFetched: filepath.Join(parent, "never-fetched"),
		CanonicalURL: "file://" + canonical, NeverFetchedURL: "file://" + empty,
		StandaloneRegistration: f.Registration.Clone(),
		Worktrees:              map[string]string{}, indexes: map[string]indexState{},
	}
	repo.Subdirectory = filepath.Join(repo.Root, "sub")
	repo.StandaloneRegistration.CLI.Environment["SANHO_HOME"] = filepath.Join(f.Root, "standalone-home")
	for _, dir := range []string{repo.Root, repo.Unmanaged, repo.NeverFetched} {
		f.gitRun(t, parent, "init", "-q", "-b", "main", dir)
		f.gitRun(t, dir, "commit", "-q", "--allow-empty", "-m", "Application seed")
	}
	mkdir(t, repo.Subdirectory)
	repo.Worktrees["main"] = repo.Root
	for _, name := range []string{"behind", "ahead", "unknown", "blocked"} {
		dir := filepath.Join(parent, name)
		f.gitRun(t, repo.Root, "worktree", "add", "-q", "-b", name, dir)
		repo.Worktrees[name] = dir
	}
	install := func(dir, url string, reg domain.ToolRegistration) {
		t.Helper()
		f.Sanho(t, reg, dir, "init", "--project", "gul-qualification", "--docs-repo-url", url,
			"--actor-email", ActorEmail, "--force", "-y")
		f.gitRun(t, dir, "add", ".gitignore")
		f.gitRun(t, dir, "commit", "-q", "-m", "Adopt fixture docs")
	}
	install(repo.NeverFetched, repo.NeverFetchedURL, repo.StandaloneRegistration)
	// Init records a successful fetch even for an empty remote. Remove only
	// this isolated clone's age marker to model a cache with no prior fetch.
	marker := filepath.Join(repo.NeverFetched, ".git", "sanho", "canonical", "sanho-last-fetch")
	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}
	install(repo.Worktrees["unknown"], repo.CanonicalURL, f.Registration)

	canonicalCommit := func(parent, content, subject string) string {
		t.Helper()
		blob := strings.TrimSpace(string(f.command(t, f.Registration, canonical, f.git, content, "hash-object", "-w", "--stdin")))
		tree := strings.TrimSpace(string(f.command(t, f.Registration, canonical, f.git,
			fmt.Sprintf("100644 blob %s\tconflict.md\n", blob), "mktree")))
		args := []string{"commit-tree", tree, "-m", subject}
		if parent != "" {
			args = append(args, "-p", parent)
		}
		commit := f.gitRun(t, canonical, args...)
		f.gitRun(t, canonical, "update-ref", "refs/heads/main", commit)
		return commit
	}
	c0 := canonicalCommit("", "original\n", "Canonical C0")
	for _, name := range []string{"behind", "blocked"} {
		install(repo.Worktrees[name], repo.CanonicalURL, f.Registration)
	}
	blocked := repo.Worktrees["blocked"]
	write(t, filepath.Join(blocked, "docs", "conflict.md"), "application edit\n", 0600)
	f.gitRun(t, blocked, "add", "docs/conflict.md")
	f.gitRun(t, blocked, "commit", "-q", "-m", "Conflicting application edit")

	repo.CanonicalHead = canonicalCommit(c0, "canonical edit\n", "Canonical C1 "+DisplayText+" "+filepath.Join(f.Root, "private-log-path"))
	install(repo.Root, repo.CanonicalURL, f.Registration)
	canonicalCommit(repo.CanonicalHead, "later edit\n", "Canonical C2")
	install(repo.Worktrees["ahead"], repo.CanonicalURL, f.Registration)
	f.gitRun(t, canonical, "update-ref", "refs/heads/main", repo.CanonicalHead)
	f.Sanho(t, f.Registration, repo.Root, "status", "--refresh", "--json")
	return repo
}

// Sanho runs a native fixture command without inheriting the test process environment.
func (f Fixture) Sanho(t *testing.T, reg domain.ToolRegistration, dir string, args ...string) []byte {
	t.Helper()
	return f.command(t, reg, dir, f.binary, "", args...)
}

func (f Fixture) gitRun(t *testing.T, dir string, args ...string) string {
	t.Helper()
	args = append([]string{"-c", "core.hooksPath=/dev/null"}, args...)
	return strings.TrimSpace(string(f.command(t, f.Registration, dir, f.git, "", args...)))
}

func (f Fixture) command(t *testing.T, reg domain.ToolRegistration, dir, program, input string, args ...string) []byte {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), program, args...)
	cmd.Dir, cmd.Stdin = dir, strings.NewReader(input)
	for _, key := range slices.Sorted(maps.Keys(reg.CLI.Environment)) {
		cmd.Env = append(cmd.Env, key+"="+reg.CLI.Environment[key])
	}
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("Sanho fixture %s command %q failed: %v", filepath.Base(program), args[0], err)
	}
	return out
}

// BeginObservation discards setup calls and records the physical Git indexes.
func (f Fixture) BeginObservation(t *testing.T, repo *Repository) {
	t.Helper()
	for name, dir := range repo.Worktrees {
		repo.indexes[name] = readIndex(t, f.gitRun(t, dir, "rev-parse", "--path-format=absolute", "--git-path", "index"))
	}
	repo.indexes["standalone"] = readIndex(t, f.gitRun(t, repo.NeverFetched, "rev-parse", "--path-format=absolute", "--git-path", "index"))
	write(t, f.gitCalls, "", 0600)
}

// AssertReadOnlyGit checks the producer's Git child environment and the real indexes.
func (f Fixture) AssertReadOnlyGit(t *testing.T, repo Repository) {
	t.Helper()
	raw, err := os.ReadFile(f.gitCalls)
	if err != nil || len(raw) == 0 {
		t.Fatalf("missing Sanho Git child records: %v", err)
	}
	for line := range strings.Lines(string(raw)) {
		fields := strings.Split(strings.TrimSuffix(line, "\n"), "\t")
		if len(fields) < 3 || fields[0] != "0" || !filepath.IsAbs(fields[1]) {
			t.Fatal("Sanho Git child lacked the recorded cwd, argv or GIT_OPTIONAL_LOCKS=0")
		}
	}
	for name, before := range repo.indexes {
		after := readIndex(t, before.path)
		if !os.SameFile(before.info, after.info) || !before.info.ModTime().Equal(after.info.ModTime()) || !bytes.Equal(before.raw, after.raw) {
			t.Errorf("%s Git index changed during observation", name)
		}
	}
}

func readIndex(t *testing.T, path string) indexState {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return indexState{path: path, info: info, raw: raw}
}

func mkdir(t *testing.T, path string) {
	t.Helper()
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
}

func write(t *testing.T, path, body string, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), mode); err != nil {
		t.Fatal(err)
	}
}
