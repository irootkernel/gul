//go:build unix

package clirunner

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/domain"
)

const podwayV0219BinarySHA = "sha256:03d8817bec6969c53c739acfefe36978d2334478b268d67897357c08c428eab4"

func TestPodwayV0219Contract(t *testing.T) {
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
	if got := contracts.RawDigest(raw); got != podwayV0219BinarySHA {
		t.Fatalf("binary SHA-256 = %s, want %s", got, podwayV0219BinarySHA)
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	worktree := filepath.Join(root, "repo")
	for _, dir := range []string{worktree, filepath.Join(root, "home"), filepath.Join(root, "tmp")} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	env := map[string]string{
		"PATH": "/usr/bin:/bin", "HOME": filepath.Join(root, "home"), "TMPDIR": filepath.Join(root, "tmp"),
		"GIT_CONFIG_NOSYSTEM": "1",
	}
	for _, name := range []string{"XDG_CACHE_HOME", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME", "XDG_RUNTIME_DIR"} {
		dir := filepath.Join(root, strings.ToLower(name))
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
		env[name] = dir
	}
	run := func(dir, executable string, stdin []byte, args ...string) []byte {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), executable, args...)
		cmd.Dir, cmd.Env = dir, commandEnvironment(env, os.LookupEnv)
		cmd.Stdin = bytes.NewReader(stdin)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("%s %v: %v\n%s\n%s", filepath.Base(executable), args, err, out, stderr.Bytes())
		}
		return out
	}
	identity := run("/", binary, nil, "version", "--json", "--identity")
	reg := domain.ToolRegistration{
		ID: domain.ToolPodway, Enabled: true, Remote: true, Pin: domain.ToolPin{Kind: domain.PinDigest, Value: podwayPin},
		Locator: domain.ToolLocator{Kind: domain.LocatorBinary, Path: binary},
		CLI: &domain.ToolCLI{TargetMode: domain.TargetFlag, TargetFlag: "--worktree",
			HandshakeArgv: []string{"version", "--json", "--identity"}, Environment: env},
	}
	handshake, err := contracts.ReadHandshake(identity, reg)
	if err != nil || handshake.Version != "0.2.19" && handshake.Version != "v0.2.19" ||
		handshake.ContractManifestDigest != "sha256:5adf1b330eadafaf6f5e72f3741d0289c76a6d1753fb39a88ee0fd3ccae0c5ea" {
		t.Fatalf("binary contract identity: %s, %v", identity, err)
	}

	run(worktree, "/usr/bin/git", nil, "init", "-q")
	pod := func(stdin []byte, args ...string) map[string]any {
		t.Helper()
		argv := append(append([]string{"--contract-generation", "2"}, args...), "--json")
		if args[0] != "procedure" {
			argv = append(argv, "--worktree", worktree)
		}
		raw := run(worktree, binary, stdin, argv...)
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
	pod(nil, "init", "--idempotency-key", "init")
	writeTestFile(t, filepath.Join(worktree, "base.json"), []byte(podwayFixtureBase))
	baseDigest := pod(nil, "procedure", "preview", "base.json")["digest"].(string)
	pod(nil, "start", "--procedure", "base.json", "--expect-procedure-digest", baseDigest,
		"--task", "Gul contract fixture", "--idempotency-key", "start")
	pod(nil, "begin", "--goal", "Verify Gul reads", "--criterion", "read=Observe the retained state.",
		"--actor", "fixture", "--idempotency-key", "begin")
	pod(nil, "set", "plan-note", "Record a plan", "--idempotency-key", "plan-note")

	writeTestFile(t, filepath.Join(worktree, "group.json"), []byte(podwayFixtureGroup))
	groupDigest := pod(nil, "procedure", "preview", "group.json")["digest"].(string)
	ready := pod(nil, "observe")
	var activation map[string]any
	for _, value := range ready["mutation_templates"].([]any) {
		template := value.(map[string]any)
		if template["command"] == "group.activate" {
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
	activation["source"] = map[string]string{"kind": "document", "format": "json", "source": podwayFixtureGroup}
	activation["expected_definition"] = groupDigest
	activation["working_copy_basis"] = map[string]string{"descriptor": "Fixture base document", "digest": contracts.RawDigest([]byte(podwayFixtureBase))}
	groupID := pod(jsonValue(t, activation), "group", "activate", "--stdin")["execution_id"].(string)
	observation := pod(nil, "observe")
	cursor := observation["cursor"].(map[string]any)
	session := cursor["session"].(string)
	current := cursor["attempt"].(map[string]any)
	attempt := &PodwayAttempt{BaseDigest: baseDigest, Node: current["node"].(string), AttemptID: current["attempt"].(string),
		GroupExecutionID: groupID, GroupDigest: groupDigest}
	pod(nil, "set", "result", "Retained proof", "--idempotency-key", "result")

	tool, err := New().Register(t.Context(), reg)
	if err != nil {
		t.Fatal(err)
	}
	target := bindPodwayTarget(t, Target{Root: worktree, WorkspaceID: "fixture"})
	read := func(id, schema string, params ReadParams, remote bool) Result {
		t.Helper()
		got, err := tool.Read(t.Context(), Request{ReadID: id, Target: target,
			Params: params, Remote: remote, Purpose: PurposeUserRequest}, Snapshot{})
		if failure, failed := got.Read.Failure(); failed || err != nil || got.Read.Metadata().Schema != schema || got.Snapshot.Data == nil {
			body, stderr := got.LocalDiagnostics()
			t.Fatalf("%s: err=%v failure=%+v schema=%q native=%s stderr=%s", id, err, failure, got.Read.Metadata().Schema, body, stderr)
		}
		if remote {
			if raw, err := got.ProjectRemote(); err != nil || bytes.Contains(raw, []byte(root)) {
				t.Fatalf("%s remote projection: %s, %v", id, raw, err)
			}
		}
		return got
	}
	read("status --compact", "podway.scoped-compact-status-result/v1", ReadParams{}, true)
	read(contracts.PodwayObserveID, "podway.observation-result/v8", ReadParams{}, true)
	dag := read("history dag", "podway.successor-history-dag-result/v1",
		ReadParams{SessionID: session, DefinitionDigest: groupDigest, ExecutionID: groupID}, true)
	if !bytes.Contains(dag.Snapshot.Data, []byte(`"graph":`)) {
		t.Fatalf("assembled DAG missing: %s", dag.Snapshot.Data)
	}
	read("history attempts", "podway.successor-history-attempts-result/v1",
		ReadParams{SessionID: session, DefinitionDigest: groupDigest, ExecutionID: groupID}, true)
	read("history blockers", "podway.successor-history-blockers-result/v1", ReadParams{SessionID: session, Attempt: attempt}, true)
	read("history goal-revisions", "podway.successor-goal-revision-history-result/v1", ReadParams{SessionID: session}, true)
	item := read("history item", "podway.successor-history-item-result/v1", ReadParams{SessionID: session, Attempt: attempt, ItemID: "result"}, false)
	if !bytes.Contains(item.Snapshot.Data, []byte("Retained proof")) {
		t.Fatalf("Mac-local item missing its value: %s", item.Snapshot.Data)
	}
	read("group list", "podway.successor-group-list-result/v1", ReadParams{SessionID: session}, true)
	read("group show", "podway.successor-group-show-result/v1", ReadParams{SessionID: session, ExecutionID: groupID}, true)
	read("group prior-work", "podway.successor-history-prior-work-result/v1",
		ReadParams{SessionID: session, ExecutionID: groupID, DefinitionDigest: groupDigest}, true)
	pod(nil, "cancel", "--reason", "Retain the test group", "--idempotency-key", "cancel")
	pod(nil, "disposition", "not-required", "--reason", "Fixture", "--idempotency-key", "disposition")
	pod(nil, "archive", "--idempotency-key", "archive")
	read("archive list", "podway.session-archive-list-result/v2", ReadParams{}, true)
	archived := read("archive show", "podway.successor-session-archive-show-result/v1", ReadParams{SessionID: session}, true)
	if !bytes.Contains(archived.Snapshot.Data, []byte(session)) {
		t.Fatalf("archive does not identify session %s", session)
	}
}

func TestPodwayGenerationTwoArgv(t *testing.T) {
	f := newFixture(t, domain.ToolPodway, fixtureSpec{})
	tool := registerFixture(t, testRunner(), f)
	target := newPodwayTarget(t)
	attempt := &PodwayAttempt{BaseDigest: "sha256:base", Node: "work", AttemptID: "attempt", GroupExecutionID: "group", GroupDigest: "sha256:group"}
	const scoped = `{"session":"s","base_digest":"sha256:base","scope":{"definition_digest":"sha256:group","group_execution_id":"group","kind":"group"},"node":"work","attempt":"attempt"}`
	cases := []struct {
		id     string
		params ReadParams
		args   []string
	}{
		{"status --compact", ReadParams{}, []string{"status", "--compact"}},
		{contracts.PodwayObserveID, ReadParams{}, []string{"observe"}},
		{"history dag", ReadParams{SessionID: "s", ExecutionID: "group", DefinitionDigest: "sha256:group", Archived: true},
			[]string{"history", "dag", "--session", "s", "--group-execution", "group", "--definition-digest", "sha256:group", "--archived"}},
		{"history attempts", ReadParams{SessionID: "s", DefinitionDigest: "sha256:base", Cursor: "cursor", Limit: 64},
			[]string{"history", "attempts", "--session", "s", "--definition-digest", "sha256:base", "--page-token", "cursor", "--limit", "64"}},
		{"history blockers", ReadParams{SessionID: "s", Attempt: attempt}, []string{"history", "blockers", "--session", "s", "--attempt", scoped, "--limit", "32"}},
		{"history goal-revisions", ReadParams{SessionID: "s"}, []string{"history", "goal-revisions", "--session", "s", "--limit", "32"}},
		{"history item", ReadParams{SessionID: "s", Attempt: attempt, ItemID: "result"},
			[]string{"history", "item", "--session", "s", "--attempt", scoped, "--item", "result"}},
		{"group list", ReadParams{SessionID: "s"}, []string{"group", "list", "--session", "s", "--limit", "32"}},
		{"group show", ReadParams{SessionID: "s", ExecutionID: "group"}, []string{"group", "show", "--session", "s", "--execution", "group", "--limit", "32"}},
		{"group prior-work", ReadParams{SessionID: "s", ExecutionID: "group", DefinitionDigest: "sha256:group"},
			[]string{"group", "prior-work", "--session", "s", "--execution", "group", "--definition-digest", "sha256:group", "--limit", "32"}},
		{"archive list", ReadParams{}, []string{"archive", "list"}},
		{"archive show", ReadParams{SessionID: "s"}, []string{"archive", "show", "--session-id", "s"}},
	}
	for _, tc := range cases {
		t.Run(tc.id, func(t *testing.T) {
			call, err := tool.prepare(Request{ReadID: tc.id, Target: target, Params: tc.params, Purpose: PurposeUserRequest})
			want := append(append([]string{"--contract-generation", "2"}, tc.args...), "--json", "--worktree", target.Root)
			if err != nil || !slices.Equal(call.argv, want) {
				t.Fatalf("argv=%q want=%q err=%v", call.argv, want, err)
			}
			if slices.Contains(tc.args, "--limit") {
				for _, limit := range []int{-1, 65} {
					params := tc.params
					params.Limit = limit
					if _, err := tool.prepare(Request{ReadID: tc.id, Target: target, Params: params, Purpose: PurposeUserRequest}); !errors.Is(err, ErrRead) {
						t.Fatalf("accepted row limit %d: %v", limit, err)
					}
				}
			}
		})
	}
}

const podwayFixtureBase = `{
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

const podwayFixtureGroup = `{
  "schema":"podway.execution-group/v1","id":"gul-fixture-group","version":"1",
  "name":"Gul fixture group","purpose":"Retain a recorded item for the CLI test.",
  "plan_inputs":[{"id":"plan-note","type":"text","prompt":"Plan the work.","required":true}],
  "node_definitions":{"work":{"type":"action","title":"Work","intent":"Record the result.","items":[
    {"id":"result","type":"text","prompt":"Record the result.","required":true}]}},
  "graph":{"entry":"work","nodes":[{"id":"work","use":"work","terminal":true,
    "evidence_from":[{"scope":"plan","required":true,"items":["plan-note"]}]}]}
}`
