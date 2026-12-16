//go:build unix

package clirunner

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/anchors"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/domain"
)

const fixtureName = "gul-cli-fixture"
const fixtureVersion = "v0.2.10"
const podwayPin = contracts.PodwayV0219Digest

type fixtureSpec struct {
	HandshakeArgv []string
	Handshake     string
	Profile       fixtureReply
	Mode          string
	Body, Stderr  string
	Exit          int
	NextBody      string
	Scripted      []fixtureReply
	TermDelay     time.Duration
}

type fixtureReply struct {
	Body string
	Exit int
}

type fixtureEvent struct {
	Kind      string
	Argv, Env []string
	Dir       string
	PID       int
}

type fixture struct {
	dir string
	reg domain.ToolRegistration
}

func fixturePodwayIdentity(version, digest string) string {
	return fmt.Sprintf(`{"command":"version","generated_at":"2026-12-07T13:31:02.190Z","request_id":"c4cbbad4-e135-40fa-93e1-9c8ec5bcb3c4","result":{"build_identity":"sha256:4faa324d9f48e4966c3d5974f258deb7157c27c54a4bdd7c4fbbfe4bf20e34b7","contract_manifest_digest":%q,"contract_manifest_schema":"podway.contract-manifest/v2","product":"podway","schema":"podway.version-result/v2","source_commit":null,"target":"aarch64-apple-darwin","version":"%s"},"schema":"podway.output/v4","warnings":[]}`, digest, version)
}

func fixtureSanhoContract(version string, hardened bool) string {
	return fmt.Sprintf(`{"name":"sanho","version":%q,"observation_reads_hardened":%t,"read_schemas":[`+
		`{"command":"status","schema":"sanho.status/v1","target":"worktree","remote":true,"network_flags":["--refresh"],"local_flags":[],"local_effects":["cache","lock"]},`+
		`{"command":"log","schema":"sanho.log/v1","target":"worktree","remote":true,"network_flags":["--refresh"],"local_flags":["--path","--workspace"],"local_effects":[]},`+
		`{"command":"preview","schema":"sanho.preview/v1","target":"worktree","remote":true,"network_flags":["--refresh"],"local_flags":[],"local_effects":["cache","lock"]},`+
		`{"command":"sync --inspect","schema":"sanho.sync-inspect/v1","target":"worktree","remote":true,"network_flags":[],"local_flags":[],"local_effects":["cache"]},`+
		`{"command":"version","schema":"sanho.version/v1","target":"none","remote":true,"network_flags":[],"local_flags":[],"local_effects":[]},`+
		`{"command":"state --all","schema":"sanho.state/v1","target":"none","remote":false,"network_flags":[],"local_flags":[],"local_effects":["lock"]},`+
		`{"command":"show","schema":"sanho.show/v1","target":"worktree","remote":false,"network_flags":["--refresh"],"local_flags":["--path"],"local_effects":[]}`+
		`],"errors":[`+
		`{"code":"not_in_workspace","exit_code":1,"action_class":"empty","retryable":false},`+
		`{"code":"v1_workspace","exit_code":1,"action_class":"target_incompatible","retryable":false},`+
		`{"code":"registry_lock_timeout","exit_code":1,"action_class":"retry","retryable":true},`+
		`{"code":"internal","exit_code":2,"action_class":"operator_repair","retryable":false}`+
		`]}`, version, hardened)
}

func fixtureGaebokchiHandshake(version string) string {
	return fmt.Sprintf(`{"name":"gaebokchi","version":%q,"read_schemas":[`+
		`{"command":"","schema":"gaebokchi.usage-snapshot/v1","remote":true,"class":"read_with_effect","effects":["provider-network"],"target":"none"}`+
		`],"errors":[`+
		`{"exit_code":1,"action_class":"operator_repair","retryable":false},`+
		`{"exit_code":2,"action_class":"operator_repair","retryable":false},`+
		`{"exit_code":130,"action_class":"empty","retryable":false},`+
		`{"exit_code":143,"action_class":"empty","retryable":false}`+
		`]}`, version)
}

var helperArgv []string

func TestMain(m *testing.M) {
	if filepath.Base(os.Args[0]) == fixtureName {
		helperArgv = os.Args[1:]
		os.Args = []string{os.Args[0], "-test.run=^TestHelperProcess$"}
	}
	os.Exit(m.Run())
}

func TestHelperProcess(t *testing.T) {
	if helperArgv == nil {
		return
	}
	dir := filepath.Dir(os.Args[0])
	var spec fixtureSpec
	raw, err := os.ReadFile(filepath.Join(dir, "spec.json"))
	if err != nil || json.Unmarshal(raw, &spec) != nil {
		t.Fatal("cannot load helper fixture")
	}
	logEvent := func(kind string) {
		cwd, _ := os.Getwd()
		event := fixtureEvent{Kind: kind, Argv: helperArgv, Env: os.Environ(), Dir: cwd, PID: os.Getpid()}
		raw, _ := json.Marshal(event)
		file, err := os.OpenFile(filepath.Join(dir, "events"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := file.Write(append(raw, '\n')); err != nil {
			t.Fatal(err)
		}
		file.Close()
	}
	exitWith := func(body string, code int) {
		fmt.Fprint(os.Stdout, body)
		fmt.Fprint(os.Stderr, spec.Stderr)
		syscall.Exit(code)
	}

	if slices.Equal(helperArgv, spec.HandshakeArgv) {
		logEvent("handshake")
		exitWith(spec.Handshake, 0)
	}

	if slices.Equal(helperArgv, []string{"version", "--json", "--read-schemas"}) ||
		slices.Equal(helperArgv, []string{"version", "--contract", "--json"}) && spec.Profile.Body != "" {
		logEvent("handshake")
		exitWith(spec.Profile.Body, spec.Profile.Exit)
	}

	term := make(chan os.Signal, 1)
	switch {
	case slices.Equal(helperArgv, []string{"fixture-child"}):
		signal.Notify(term, syscall.SIGTERM)
		if spec.Mode == "orphan-closed-pipes" {
			os.Stdout.Close()
			os.Stderr.Close()
		}
		logEvent("child")
		if err := os.WriteFile(filepath.Join(dir, "child-ready"), nil, 0600); err != nil {
			t.Fatal(err)
		}
		<-term
		logEvent("child-term")
		fmt.Fprint(os.Stderr, "child drained on TERM")
		<-term // Exits only when the runner kills the group.
	case spec.Mode == "orphan" || spec.Mode == "orphan-closed-pipes":
		child := exec.Command(os.Args[0], "fixture-child")
		child.Env = []string{}
		child.Stdout, child.Stderr = os.Stdout, os.Stderr
		if err := child.Start(); err != nil {
			t.Fatal(err)
		}
		logEvent("read")
		for {
			if _, err := os.Stat(filepath.Join(dir, "child-ready")); err == nil {
				break
			}
			time.Sleep(time.Millisecond)
		}
		exitWith(spec.Body, spec.Exit)
	case spec.Mode == "term" || spec.Mode == "ignore":
		signal.Notify(term, syscall.SIGTERM)
		logEvent("read")
		<-term
		logEvent("term")
		if spec.Mode == "ignore" {
			fmt.Fprint(os.Stderr, spec.Stderr)
			<-term // Observe TERM, then require KILL.
		}
		time.Sleep(spec.TermDelay)
		exitWith(spec.Body, spec.Exit)
	case spec.Mode == "signal":
		logEvent("read")
		fmt.Fprint(os.Stdout, spec.Body)
		_ = syscall.Kill(os.Getpid(), syscall.SIGKILL)
		select {}
	case spec.Mode == "gate":
		logEvent("read")
		for {
			if _, err := os.Stat(filepath.Join(dir, "release")); err == nil {
				break
			}
			time.Sleep(time.Millisecond)
		}
		exitWith(spec.Body, spec.Exit)
	default:
		logEvent("read")
		if len(spec.Scripted) > 0 {
			raw, err := os.ReadFile(filepath.Join(dir, "events"))
			if err != nil {
				t.Fatal(err)
			}
			index := strings.Count(string(raw), `"Kind":"read"`) - 1
			if index < 0 || index >= len(spec.Scripted) {
				t.Fatalf("unexpected scripted read %d", index)
			}
			reply := spec.Scripted[index]
			exitWith(reply.Body, reply.Exit)
		}
		if spec.NextBody != "" {
			flag, err := os.OpenFile(filepath.Join(dir, "first"), os.O_CREATE|os.O_EXCL, 0600)
			if os.IsExist(err) {
				exitWith(spec.NextBody, 0)
			}
			if err != nil {
				t.Fatal(err)
			}
			flag.Close()
		}
		exitWith(spec.Body, spec.Exit)
	}
	t.Fatal("helper unexpectedly survived termination")
}

func scratchDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "gul-clirunner-test.")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	physical, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	return physical
}

func newFixture(t *testing.T, id domain.ToolID, spec fixtureSpec) fixture {
	t.Helper()
	dir := scratchDir(t)
	binary := filepath.Join(dir, fixtureName)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(exe, binary); err != nil {
		t.Fatal(err)
	}
	cli := &domain.ToolCLI{}
	pin := domain.ToolPin{Kind: domain.PinSchemaRange, Min: "1", Max: "3"}
	switch id {
	case domain.ToolGaori:
		cli.TargetMode, cli.TargetFlag = domain.TargetFlag, "--repo"
	case domain.ToolMulgae:
		cli.TargetMode, cli.TargetFlag = domain.TargetFlag, "--project-root"
		cli.Environment = map[string]string{"PATH": "/usr/bin:/bin"}
	case domain.ToolPodway:
		cli.TargetMode, cli.TargetFlag = domain.TargetFlag, "--worktree"
		cli.HandshakeArgv = []string{"version", "--json", "--identity"}
		pin = domain.ToolPin{Kind: domain.PinDigest, Value: podwayPin}
	case domain.ToolSanho:
		cli.TargetMode, cli.TargetFlag = domain.TargetFlag, "-C"
		cli.HandshakeArgv = []string{"version", "--contract", "--json"}
		cli.Environment = map[string]string{"PATH": "/usr/bin:/bin", "GIT_OPTIONAL_LOCKS": "0", "SANHO_HOME": dir}
		pin = domain.ToolPin{Kind: domain.PinVersionRange, Min: fixtureVersion}
	case domain.ToolGaebokchi:
		cli.TargetMode = domain.TargetNone
		cli.Environment = map[string]string{"PATH": "", "HOME": "", "TMPDIR": ""}
		cli.DeadlineMillis = 5000
		pin = domain.ToolPin{Kind: domain.PinSchemaRange, Min: "1"}
	default:
		t.Fatalf("unknown fixture tool %q", id)
	}
	if spec.HandshakeArgv != nil {
		cli.HandshakeArgv = spec.HandshakeArgv
	}
	spec.HandshakeArgv = cli.EffectiveHandshake()
	if spec.Handshake == "" && id == domain.ToolPodway {
		spec.Handshake = fixturePodwayIdentity("v0.2.19", podwayPin)
	}
	if spec.Handshake == "" && id == domain.ToolSanho {
		spec.Handshake = fixtureSanhoContract("v0.2.11", true)
	}
	if spec.Handshake == "" && id == domain.ToolGaebokchi {
		spec.Handshake = fixtureGaebokchiHandshake("v0.1.2")
	}
	if spec.Handshake == "" {
		spec.Handshake = fmt.Sprintf(`{"name":%q,"version":%q,"contract_manifest_digest":%q}`, id, fixtureVersion, podwayPin)
	}
	writeTestFile(t, filepath.Join(dir, "spec.json"), jsonValue(t, spec))
	return fixture{dir, domain.ToolRegistration{ID: id, Enabled: true, Remote: true,
		Locator: domain.ToolLocator{Kind: domain.LocatorBinary, Path: binary}, Pin: pin, CLI: cli}}
}

func writeTestFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
}

func jsonValue(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func (f fixture) events(t *testing.T, kind string) []fixtureEvent {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(f.dir, "events"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	var events []fixtureEvent
	for line := range strings.Lines(string(raw)) {
		var event fixtureEvent
		if json.Unmarshal([]byte(line), &event) == nil && event.Kind == kind {
			events = append(events, event)
		}
	}
	return events
}

func (f fixture) waitEvents(t *testing.T, kind string, count int) []fixtureEvent {
	t.Helper()
	eventually(t, func() bool { return len(f.events(t, kind)) >= count }, kind)
	return f.events(t, kind)
}

func eventually(t *testing.T, condition func() bool, description string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !condition() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", description)
		}
		time.Sleep(time.Millisecond)
	}
}

func registerFixture(t *testing.T, r *Runner, f fixture) *Tool {
	t.Helper()
	tool, err := r.Register(t.Context(), f.reg)
	if err != nil {
		t.Fatal(err)
	}
	return tool
}

func testRunner() *Runner {
	r := New()
	r.grace, r.retryDelay = 80*time.Millisecond, 5*time.Millisecond
	r.lookupEnv = func(string) (string, bool) { return "", false }
	return r
}

func published(tool domain.ToolID, reads, entries string) string {
	return fmt.Sprintf(`{"name":%q,"version":%q,"contract_manifest_digest":%q,"read_schemas":%s,"errors":%s}`,
		tool, fixtureVersion, podwayPin, reads, entries)
}

func aquariumSuccess(schema string) string {
	if schema == "mulgae.run-status/v1" {
		return fmt.Sprintf(`{"schema":%q,"tool_version":%q,"source":{"revision":"r"},"data":{"kind":"diagnostic_status_read","run_id":%q,"run_state":"running","omitted_count":2,"private_path":"/secret"}}`, schema, fixtureVersion, fixtureMulgaeRun)
	}
	if schema == gaoriListSchema {
		return fmt.Sprintf(`{"schema":%q,"tool_version":%q,"source":{"revision":"r"},"data":{"runs":[{"native_id":"20261207T142401","private_path":"/secret"}],"skipped_runs":0},"page":{"next_cursor":null}}`, schema, fixtureVersion)
	}
	return fmt.Sprintf(`{"schema":%q,"tool_version":%q,"source":{"revision":"r"},"data":{"omitted_count":2,"private_path":"/secret"}}`, schema, fixtureVersion)
}

func newTarget(t *testing.T) Target {
	t.Helper()
	return Target{WorkspaceID: "workspace", Root: scratchDir(t)}
}

func newGitTarget(t *testing.T) Target {
	t.Helper()
	target := newTarget(t)
	cmd := exec.Command("/usr/bin/git", "-C", target.Root, "init", "-q")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("init Git fixture: %v: %s", err, out)
	}
	return bindGitTarget(t, target)
}

func bindGitTarget(t *testing.T, target Target) Target {
	t.Helper()
	dir, err := os.Open(target.Root)
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	row, err := anchors.CurrentWorktree(t.Context(), dir)
	if err != nil || row.Ref == "" {
		t.Fatalf("resolve Git fixture: %v", err)
	}
	target.Git, target.Anchor = row.Binding, row.Binding
	return target
}

func userRead(id string, target Target) Request {
	return Request{ReadID: id, Target: target, Purpose: PurposeUserRequest}
}

type readResponse struct {
	result Result
	err    error
}

func asyncRead(t *testing.T, ctx context.Context, tool *Tool, req Request, previous Snapshot) <-chan readResponse {
	t.Helper()
	done := make(chan readResponse, 1)
	go func() {
		result, err := tool.Read(ctx, req, previous)
		done <- readResponse{result, err}
	}()
	return done
}

func awaitRead(t *testing.T, done <-chan readResponse) readResponse {
	t.Helper()
	select {
	case response := <-done:
		return response
	case <-time.After(5 * time.Second):
		t.Fatal("CLI read did not finish")
		return readResponse{}
	}
}
