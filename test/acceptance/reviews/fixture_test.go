package reviews

import (
	"encoding/json"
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
	if len(ContextRefs("")) != 18 || !contracts.MulgaeCursorSafe(RunsCursor) || !contracts.MulgaeCursorSafe(FindingsCursor) {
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
		if exit, out := run(args...); exit != 2 || !strings.Contains(out, `"usage"`) {
			t.Fatalf("%v: %d %s", args, exit, out)
		}
	}
	if exit, out := run("status", "--run", RunC+"x", "--output", "aquarium-json", "--project-root", project); exit != 4 || !strings.Contains(out, "run_not_found") {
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
	if err := json.Unmarshal([]byte(HandshakeJSON), &handshake); err != nil || len(handshake.ReadSchemas) != 6 || len(handshake.Errors) != 8 {
		t.Fatal("handshake testdata")
	}
}
