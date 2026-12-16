package reviews

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/rootkernel/gul/internal/cockpit/clirunner"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/domain"
)

func readRegistration(id string) contracts.ReadRegistration {
	return contracts.ReadRegistration{Tool: domain.ToolMulgae, ID: id, Profile: contracts.ProfileAquarium, ToolVersion: Version,
		Schemas: []string{contracts.MulgaeReadBinding(id)}, Remote: true, Errors: Handshake().Errors}
}

func readID(key string) string {
	words := strings.Split(key, "\x00")
	if words[0] == "runs" {
		return "runs list"
	}
	return words[0]
}

func TestScenarioDocumentsDecode(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for key, response := range Scenario(root).Responses {
		id := readID(key)
		got, err := contracts.DecodeRead(readRegistration(id), contracts.ReadInput{Body: []byte(response.Stdout), ExitCode: &response.Exit})
		if err != nil {
			t.Fatalf("%q: %v", key, err)
		}
		if failure, failed := got.Failure(); response.Exit != 0 && (!failed || failure.Code == "UNKNOWN_TOOL_ERROR") || response.Exit == 0 && failed {
			t.Fatalf("%q: exit %d classified %+v", key, response.Exit, failure)
		}
	}
	for _, kind := range []string{"path-cursor", "private-cursor", "number-cursor", "encoded-text-cursor", "missing-omitted", "command-result", "empty-usage"} {
		response := Negative(kind)
		if _, err := contracts.DecodeRead(readRegistration("runs list"), contracts.ReadInput{Body: []byte(response.Stdout), ExitCode: &response.Exit}); !errors.Is(err, contracts.ErrIncompatible) {
			t.Fatalf("negative %s decoded: %v", kind, err)
		}
	}
	if session, run, ok := domain.MulgaeHolder(LockWaitingHolder()); !ok || session != SessionC || run != RunC {
		t.Fatalf("holder %q", LockWaitingHolder())
	}
	if len(ContextRefs("")) != 18 || !contracts.MulgaeCursorSafe(RunsCursor) || !contracts.MulgaeCursorSafe(InspectCursor) || !contracts.MulgaeCursorSafe(FindingsCursor) {
		t.Fatal("scenario refs or cursors")
	}
}

func TestFixtureAnswersByCanonicalArgv(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	binary := Build(t, dir)
	project := filepath.Join(dir, "project")
	if err := os.Mkdir(project, 0o700); err != nil {
		t.Fatal(err)
	}
	Write(t, binary, Config{Handshake: Handshake(), Projects: map[string]Project{project: Scenario(project)}})
	run := func(args ...string) (int, string) {
		cmd := exec.CommandContext(t.Context(), binary, args...)
		cmd.Dir, cmd.Env = "/", []string{"PATH=/usr/bin:/bin", "HAEPARI_HOME=/tmp/isolated"}
		out, err := cmd.Output()
		var exit *exec.ExitError
		if err != nil && !errors.As(err, &exit) {
			t.Fatal(err)
		}
		return cmd.ProcessState.ExitCode(), string(out)
	}
	if exit, out := run("version", "--json"); exit != 0 || !strings.Contains(out, `"read_schemas"`) {
		t.Fatalf("handshake: %d %s", exit, out)
	}
	if exit, out := run("status", "--run", RunA, "--output", "aquarium-json", "--project-root", project); exit != 0 || !strings.Contains(out, "mulgae.run-status/v1") {
		t.Fatalf("status: %d %s", exit, out)
	}
	for _, args := range [][]string{
		{"status", "--run", RunA, "--project-root", project},
		{"status", "--run", RunA, "--output", "json", "--project-root", project},
		{"status", "--run", RunA, "--output", "aquarium-json", "--project-root", dir},
		{"status", "--run", RunA, "--output", "aquarium-json", "--project-root", "relative"},
	} {
		if exit, out := run(args...); exit != 2 || !strings.Contains(out, `"invalid_command_usage"`) {
			t.Fatalf("%v: %d %s", args, exit, out)
		}
	}
	if exit, out := run("status", "--run", RunC+"x", "--output", "aquarium-json", "--project-root", project); exit != 7 || !strings.Contains(out, "artifact_unavailable") {
		t.Fatalf("unknown argv: %d %s", exit, out)
	}
	calls := Calls(t, binary)
	if len(calls) != 7 || len(Reads(t, binary)) != 6 {
		t.Fatalf("calls %d", len(calls))
	}
	for _, call := range calls {
		if call.Dir != "/" || !slices.Equal(call.Env, []string{"HAEPARI_HOME", "PATH"}) {
			t.Fatalf("call record %+v", call)
		}
	}
	entries, err := os.ReadDir(project)
	if err != nil || len(entries) != 0 {
		t.Fatalf("fixture wrote into the project: %v", entries)
	}
	var handshake contracts.Handshake
	if err := json.Unmarshal([]byte(HandshakeJSON), &handshake); err != nil || len(handshake.ReadSchemas) != 7 || len(handshake.Errors) != 14 {
		t.Fatal("handshake testdata")
	}
}

// TestReviewsFixtureCommand drives cmd/reviews-fixture with scripted stdin
// and checks each transition through the fixture's own answers and calls.
func TestReviewsFixtureCommand(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	binary := Build(t, dir)
	command := filepath.Join(dir, "reviews-fixture")
	_, file, _, _ := runtime.Caller(0)
	build := exec.CommandContext(t.Context(), "go", "build", "-o", command, "./cmd/reviews-fixture")
	build.Dir = filepath.Dir(file)
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build reviews-fixture: %v: %s", err, out)
	}
	roots := map[string]string{}
	for _, name := range []string{"a", "b"} {
		root := filepath.Join(dir, "project-"+name)
		if err := os.Mkdir(root, 0o700); err != nil {
			t.Fatal(err)
		}
		git := exec.CommandContext(t.Context(), "/usr/bin/git", "-C", root, "-c", "core.hooksPath=/dev/null", "init", "-q")
		git.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + dir, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null"}
		if out, err := git.CombinedOutput(); err != nil {
			t.Fatalf("git init: %v: %s", err, out)
		}
		roots[name] = root
	}
	// A symlinked path resolves to the physical root the fixture answers.
	link := filepath.Join(dir, "link-a")
	if err := os.Symlink(roots["a"], link); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), command, "--binary", binary, "--project-a", link, "--project-b", roots["b"], "--scenario", "t4")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	decode := json.NewDecoder(stdout)
	var ready struct {
		Binary   string            `json:"binary"`
		Projects map[string]string `json:"projects"`
		Runs     map[string]string `json:"runs"`
		Receipts map[string]string `json:"receipts"`
		Holder   string            `json:"holder"`
	}
	if err := decode.Decode(&ready); err != nil {
		t.Fatal(err)
	}
	if ready.Binary != binary || !reflect.DeepEqual(ready.Projects, roots) || ready.Runs["c"] != RunC || ready.Receipts["b"] != ReceiptB ||
		ready.Holder != LockWaitingHolder() {
		t.Fatalf("ready line %+v", ready)
	}
	send := func(line string) map[string]any {
		t.Helper()
		if _, err := io.WriteString(stdin, line+"\n"); err != nil {
			t.Fatal(err)
		}
		var reply map[string]any
		if err := decode.Decode(&reply); err != nil {
			t.Fatal(err)
		}
		return reply
	}
	native := func(project, id string, params clirunner.ReadParams) (int, map[string]any) {
		t.Helper()
		key, err := clirunner.MulgaeKeyArgs(id, params)
		if err != nil {
			t.Fatal(err)
		}
		args := append(strings.Split(key, "\x00"), "--output", "aquarium-json", "--project-root", roots[project])
		run := exec.CommandContext(t.Context(), binary, args...)
		run.Dir, run.Env = "/", []string{"PATH=/usr/bin:/bin", "HAEPARI_HOME=/tmp/isolated"}
		out, err := run.Output()
		var exit *exec.ExitError
		if err != nil && !errors.As(err, &exit) {
			t.Fatal(err)
		}
		var doc map[string]any
		if err := json.Unmarshal(out, &doc); err != nil {
			t.Fatalf("%s: %s", key, out)
		}
		return run.ProcessState.ExitCode(), doc
	}
	data := func(doc map[string]any) map[string]any { value, _ := doc["data"].(map[string]any); return value }
	code := func(doc map[string]any) string {
		value, _ := doc["error"].(map[string]any)
		text, _ := value["code"].(string)
		return text
	}
	runs := func(project string) []any {
		t.Helper()
		exit, doc := native(project, "runs list", clirunner.ReadParams{})
		if exit != 0 {
			t.Fatalf("runs list %s: %d %v", project, exit, doc)
		}
		rows, _ := data(doc)["runs"].([]any)
		return rows
	}
	statusA := func(project string) string {
		t.Helper()
		_, doc := native(project, "status", clirunner.ReadParams{RunID: RunA})
		state, _ := data(doc)["run_state"].(string)
		return state
	}

	// The t4 scenario: advisory decisions on row (b) and the REQ-1 report, in both projects.
	for _, project := range []string{"a", "b"} {
		rows := runs(project)
		row := rows[1].(map[string]any)
		if len(rows) != 3 || row["ci_decision"] != "pass" || row["content_verdict"] != "pass" || rows[0].(map[string]any)["ci_decision"] != nil {
			t.Fatalf("t4 runs page %s: %v", project, rows)
		}
		exit, doc := native(project, "read-report", clirunner.ReadParams{RunID: RunB, Requirement: "REQ-1", PublicationReceipt: ReceiptB})
		if exit != 0 || data(doc)["requirement_id"] != "REQ-1" || data(doc)["content_sha256"] != ContentF001 {
			t.Fatalf("REQ-1 report %s: %d %v", project, exit, doc)
		}
	}
	for _, step := range []struct {
		line  string
		check func()
	}{
		{"complete-a", func() {
			if statusA("a") != "completed" || statusA("b") != "completed" {
				t.Fatal("complete-a")
			}
		}},
		{"running-a", func() {
			if statusA("a") != "running" {
				t.Fatal("running-a")
			}
		}},
		{"fail a status a configuration_rejected", func() {
			if exit, doc := native("a", "status", clirunner.ReadParams{RunID: RunA}); exit == 0 || code(doc) != "configuration_rejected" || statusA("b") != "running" {
				t.Fatalf("fail status: %d %v", exit, doc)
			}
		}},
		{"fail b runs list artifact_unavailable", func() {
			if exit, doc := native("b", "runs list", clirunner.ReadParams{}); exit == 0 || code(doc) != "artifact_unavailable" {
				t.Fatalf("fail runs list: %d %v", exit, doc)
			}
		}},
		{"restore", func() {
			if len(runs("b")) != 3 || statusA("a") != "running" {
				t.Fatal("restore")
			}
		}},
		{"empty a", func() {
			if len(runs("a")) != 0 || len(runs("b")) != 3 {
				t.Fatal("empty a")
			}
		}},
		{"negative b missing-omitted", func() {
			if _, ok := data(func() map[string]any { _, doc := native("b", "runs list", clirunner.ReadParams{}); return doc }())["omitted_count"]; ok {
				t.Fatal("negative b")
			}
		}},
		{"handshake legacy", func() {
			raw, err := os.ReadFile(binary + ".json")
			var config Config
			if err != nil || json.Unmarshal(raw, &config) != nil || config.Handshake.ReadSchemas != nil {
				t.Fatal("handshake legacy")
			}
		}},
		{"handshake draft", func() {
			raw, err := os.ReadFile(binary + ".json")
			var config Config
			if err != nil || json.Unmarshal(raw, &config) != nil || len(config.Handshake.ReadSchemas) != 7 {
				t.Fatal("handshake draft")
			}
		}},
	} {
		if reply := send(step.line); reply["ok"] != true {
			t.Fatalf("%s: %v", step.line, reply)
		}
		step.check()
	}
	for _, bad := range []string{"fail c status a x", "negative a unknown-kind", "handshake other", "bogus"} {
		if reply := send(bad); reply["error"] == nil {
			t.Fatalf("%s accepted: %v", bad, reply)
		}
	}
	// calls and commands agree with the fixture's own record.
	counts := send("calls")
	reads := Reads(t, binary)
	projects, _ := counts["projects"].(map[string]any)
	if counts["total"] != float64(len(Calls(t, binary))) || projects["a"].(float64)+projects["b"].(float64) != float64(len(reads)) {
		t.Fatalf("calls %v, %d reads", counts, len(reads))
	}
	commands := send("commands")["commands"].([]any)
	if !reflect.DeepEqual(commands, []any{"read-report", "runs list", "status"}) {
		t.Fatalf("commands %v", commands)
	}
	if reply := send("quit"); reply["ok"] != true {
		t.Fatalf("quit: %v", reply)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatal(err)
	}
	for _, root := range roots {
		if entries, err := os.ReadDir(root); err != nil || len(entries) != 1 || entries[0].Name() != ".git" {
			t.Fatalf("fixture wrote into %s: %v", root, entries)
		}
	}
}
