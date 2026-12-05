//go:build unix

// Package podwayfixture seeds disposable Stores for Gul's acceptance tests.
package podwayfixture

import (
	"bytes"
	"encoding/json"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/domain"
)

const binarySHA = "sha256:03d8817bec6969c53c739acfefe36978d2334478b268d67897357c08c428eab4"
const ItemCanary = "Retained proof"

type Fixture struct {
	Root   string
	binary string
	env    map[string]string
}

func Open(t *testing.T) Fixture {
	t.Helper()
	binary, set := os.LookupEnv("GUL_E22_PODWAY_BIN")
	if !set {
		t.Skip("GUL_E22_PODWAY_BIN is unset")
	}
	if !filepath.IsAbs(binary) {
		t.Fatal("GUL_E22_PODWAY_BIN must be absolute")
	}
	raw, err := os.ReadFile(binary)
	if err != nil {
		t.Fatal(err)
	}
	if got := contracts.RawDigest(raw); got != binarySHA {
		t.Fatalf("binary SHA-256 = %s, want %s", got, binarySHA)
	}
	root, err := os.MkdirTemp("/tmp", "gul-e22-podway-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	physical, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	f := Fixture{Root: physical, binary: binary}
	f.env = map[string]string{
		"PATH": "/usr/bin:/bin", "GIT_CONFIG_NOSYSTEM": "1",
	}
	for _, name := range []string{"HOME", "TMPDIR", "XDG_CACHE_HOME", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME", "XDG_RUNTIME_DIR"} {
		dir := filepath.Join(f.Root, strings.ToLower(name))
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
		f.env[name] = dir
	}
	identity := f.run(t, "/", f.binary, nil, "version", "--json", "--identity")
	handshake, err := contracts.ReadHandshake(identity, f.Registration())
	if err != nil || handshake.Version != "0.2.19" && handshake.Version != "v0.2.19" ||
		handshake.ContractManifestDigest != contracts.PodwayV0219Digest {
		t.Fatalf("binary contract identity: %s, %v", identity, err)
	}
	return f
}

func (f Fixture) Registration() domain.ToolRegistration {
	return domain.ToolRegistration{
		ID: domain.ToolPodway, Enabled: true, Remote: true,
		Pin:     domain.ToolPin{Kind: domain.PinDigest, Value: contracts.PodwayV0219Digest},
		Locator: domain.ToolLocator{Kind: domain.LocatorBinary, Path: f.binary},
		CLI: &domain.ToolCLI{TargetMode: domain.TargetFlag, TargetFlag: "--worktree",
			HandshakeArgv: []string{"version", "--json", "--identity"}, Environment: maps.Clone(f.env)},
	}
}

func (f Fixture) run(t *testing.T, dir, executable string, stdin []byte, args ...string) []byte {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), executable, args...)
	cmd.Dir = dir
	cmd.Env = make([]string, 0, len(f.env))
	for _, key := range slices.Sorted(maps.Keys(f.env)) {
		cmd.Env = append(cmd.Env, key+"="+f.env[key])
	}
	cmd.Stdin = bytes.NewReader(stdin)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("%s %v: %v\n%s\n%s", filepath.Base(executable), args, err, out, stderr.Bytes())
	}
	return out
}

func (f Fixture) Pod(t *testing.T, worktree string, stdin []byte, args ...string) map[string]any {
	t.Helper()
	argv := append(append([]string{"--contract-generation", "2"}, args...), "--json")
	if args[0] != "procedure" {
		argv = append(argv, "--worktree", worktree)
	}
	raw := f.run(t, worktree, f.binary, stdin, argv...)
	doc, err := contracts.RequestObject(raw)
	if err != nil {
		t.Fatal(err)
	}
	result, ok := doc["result"].(map[string]any)
	if !ok {
		t.Fatalf("missing Podway fixture result: %s", raw)
	}
	return result
}

func (f Fixture) NewRepository(t *testing.T, root string) {
	t.Helper()
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	NewRepository(t, root, f.env["HOME"])
}

func NewRepository(t *testing.T, root, home string) {
	t.Helper()
	git := Fixture{env: map[string]string{"PATH": "/usr/bin:/bin", "HOME": home, "GIT_CONFIG_NOSYSTEM": "1", "GIT_CONFIG_GLOBAL": "/dev/null"}}
	git.run(t, root, "/usr/bin/git", nil, "init", "-q", "--initial-branch=main")
	tree := strings.TrimSpace(string(git.run(t, root, "/usr/bin/git", nil, "mktree")))
	commit := strings.TrimSpace(string(git.run(t, root, "/usr/bin/git", nil,
		"-c", "user.name=Gul fixture", "-c", "user.email=fixture@gul.invalid", "commit-tree", tree, "-m", "Podway fixture")))
	git.run(t, root, "/usr/bin/git", nil, "update-ref", "HEAD", commit)
}

func (f Fixture) LinkedWorktree(t *testing.T, repo, path, branch string) {
	t.Helper()
	f.run(t, repo, "/usr/bin/git", nil, "-c", "core.hooksPath=/dev/null", "worktree", "add", "-q", "-b", branch, path)
}

func (f Fixture) Init(t *testing.T, worktree string) {
	t.Helper()
	f.Pod(t, worktree, nil, "init", "--idempotency-key", "init")
}

type Session struct {
	ID, BaseDigest, GroupID, GroupDigest, Node, AttemptID string
}

func (f Fixture) Seed(t *testing.T, worktree string) Session {
	t.Helper()
	pod := func(stdin []byte, args ...string) map[string]any {
		t.Helper()
		return f.Pod(t, worktree, stdin, args...)
	}
	write(t, filepath.Join(worktree, "base.json"), []byte(baseProcedure))
	baseDigest := pod(nil, "procedure", "preview", "base.json")["digest"].(string)
	pod(nil, "start", "--procedure", "base.json", "--expect-procedure-digest", baseDigest,
		"--task", "Gul contract fixture", "--idempotency-key", "start")
	pod(nil, "begin", "--goal", "Verify Gul reads", "--criterion", "read=Observe the retained state.",
		"--actor", "fixture", "--idempotency-key", "begin")
	pod(nil, "set", "plan-note", "Record a plan", "--idempotency-key", "plan-note")

	write(t, filepath.Join(worktree, "group.json"), []byte(groupProcedure))
	groupDigest := pod(nil, "procedure", "preview", "group.json")["digest"].(string)
	ready := pod(nil, "observe")
	var activation map[string]any
	for _, value := range ready["mutation_templates"].([]any) {
		template := value.(map[string]any)
		if template["command"] == "group.activate" {
			var err error
			activation, err = contracts.RequestObject([]byte(template["stdin_template"].(string)))
			if err != nil {
				t.Fatal(err)
			}
			break
		}
	}
	if activation == nil {
		t.Fatal("fixture is missing the group activation template")
	}
	activation["context"].(map[string]any)["idempotency_key"] = "activate"
	activation["source"] = map[string]string{"kind": "document", "format": "json", "source": groupProcedure}
	activation["expected_definition"] = groupDigest
	activation["working_copy_basis"] = map[string]string{"descriptor": "Fixture base document", "digest": contracts.RawDigest([]byte(baseProcedure))}
	groupID := pod(encode(t, activation), "group", "activate", "--stdin")["execution_id"].(string)
	observation := pod(nil, "observe")
	cursor := observation["cursor"].(map[string]any)
	session := cursor["session"].(string)
	current := cursor["attempt"].(map[string]any)
	return Session{
		ID: session, BaseDigest: baseDigest, GroupID: groupID, GroupDigest: groupDigest,
		Node: current["node"].(string), AttemptID: current["attempt"].(string),
	}
}

func (f Fixture) Archive(t *testing.T, worktree string) {
	t.Helper()
	f.Pod(t, worktree, nil, "cancel", "--reason", "Retain the test group", "--idempotency-key", "cancel")
	f.Pod(t, worktree, nil, "disposition", "not-required", "--reason", "Fixture", "--idempotency-key", "disposition")
	f.Pod(t, worktree, nil, "archive", "--idempotency-key", "archive")
}

func write(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
}

func encode(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

const baseProcedure = `{
  "schema":"podway.procedure/v3","id":"gul-contract","version":"1",
  "name":"Gul contract","purpose":"Exercise the retained read contract.","goal_tracking":true,
  "node_definitions":{
    "plan":{"type":"action","title":"Plan","intent":"Record the plan.","items":[
      {"id":"plan-note","type":"text","prompt":"Plan the work.","required":true}]},
    "assess":{"type":"decision","title":"Assess","objective":"Assess the result.","prompt":"Is the goal achieved?",
      "options":[{"id":"achieved","label":"Achieved"},{"id":"not-achieved","label":"Not achieved"},{"id":"superseded","label":"Superseded"}],
      "reason":{"required":true},"assessment":{"target":"session_goal","outcomes":{
        "achieved":"achieved","not-achieved":"not_achieved","superseded":"superseded"}}},
    "finish":{"type":"action","title":"Finish","intent":"Close the work.","items":[
      {"id":"closeout","type":"text","prompt":"Record the closeout.","required":true}]}
  },
  "graph":{"entry":"plan","nodes":[{"id":"plan","use":"plan","next":"assess"},
    {"id":"assess","use":"assess","evidence_from":[{"scope":"execution_result","required":true,"items":["result"]}],
      "routes":{"achieved":{"effect":"advance","to":"finish"},"not-achieved":{"effect":"advance","to":"finish"},"superseded":{"effect":"advance","to":"finish"}}},
    {"id":"finish","use":"finish","terminal":true}]},
  "execution_group":{"anchor":"plan","success_return":"assess","plan_inputs":["plan-note"],
    "result_items":[{"id":"result","type":"text","prompt":"Record the result.","required":true}],"replan_decisions":[]}
}`

const groupProcedure = `{
  "schema":"podway.execution-group/v1","id":"gul-fixture-group","version":"1",
  "name":"Gul fixture group","purpose":"Retain a recorded item for the CLI test.",
  "plan_inputs":[{"id":"plan-note","type":"text","prompt":"Plan the work.","required":true}],
  "node_definitions":{"work":{"type":"action","title":"Work","intent":"Record the result.","items":[
    {"id":"result","type":"text","prompt":"Record the result.","required":true}]}},
  "graph":{"entry":"work","nodes":[{"id":"work","use":"work","terminal":true,
    "evidence_from":[{"scope":"plan","required":true,"items":["plan-note"]}]}]}
}`
