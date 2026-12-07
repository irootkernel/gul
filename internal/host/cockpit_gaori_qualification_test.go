package host

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/anchors"
	"github.com/rootkernel/gul/internal/cockpit/clirunner"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/fanin"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/domain"
	"github.com/rootkernel/gul/test/acceptance/checks"
)

func TestCockpitGaoriOBSRV006Qualification(t *testing.T) {
	binary := checks.OBSRV006.Require(t)
	for _, scenario := range []struct {
		name string
		run  func(*testing.T, gaoriQualification)
	}{
		{"RunningToPassed", func(t *testing.T, q gaoriQualification) { q.liveness(t, false) }},
		{"KilledToAbandoned", func(t *testing.T, q gaoriQualification) { q.liveness(t, true) }},
		{"ExcerptIntegrity", gaoriQualificationExcerptIntegrity},
		{"ScopedRerunCollision", gaoriQualificationScopedRerun},
		{"FailureFilePrivacy", gaoriQualificationFailureFilePrivacy},
		{"UnconfiguredToConfiguredEmpty", gaoriQualificationEmpty},
	} {
		var root string
		t.Run(scenario.name, func(t *testing.T) {
			env := checks.IsolatedEnvironment(t)
			root = filepath.Dir(env["TMPDIR"])
			scenario.run(t, newGaoriQualification(t, env, binary))
		})
		// The fixture owns the host, sockets and Gaori environment under this
		// physical root. Check it after all the subtest cleanups have run.
		if root != "" {
			if _, err := os.Lstat(root); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("%s: fixture root %s did not reach ENOENT: %v", scenario.name, root, err)
			}
		}
	}
}

type gaoriQualification struct {
	f         *platformFixture
	env       map[string]string
	binary    string
	repo      string
	workspace string
	ref       anchors.Ref
}

func newGaoriQualification(t *testing.T, env map[string]string, binary string) gaoriQualification {
	t.Helper()
	t.Setenv("TMPDIR", env["TMPDIR"])
	sockets := filepath.Join(env["TMPDIR"], "sockets")
	platformMkdir(t, sockets)
	f := platformWithProvider(t, config(t), sockets, "")
	repo := filepath.Join(f.root, "Workspace")
	platformFixtureGit(t, repo, env["HOME"], "commit", "-q", "--allow-empty", "-m", "Gaori qualification")
	id := f.register(t, ".")
	reg := checks.Registration(binary, env["HOME"])
	reg.CLI.Environment = env
	savePlatformCLIRegistration(t, f, reg, id)
	platformRow(t, f.remote.list(t, "gaori", id), domain.ToolGaori, domain.ToolCompatible)
	q := gaoriQualification{f: f, env: env, binary: binary, repo: repo, workspace: id}
	q.ref = podwayJSON[router.Worktrees](t, q.worktrees(t, f.remote)).CurrentWorktreeRef
	if q.ref == "" {
		t.Fatal("Gaori checkout has no worktree ref")
	}
	return q
}

func (q gaoriQualification) worktrees(t *testing.T, browser platformBrowser) []byte {
	t.Helper()
	return browser.request(t, "/gul.v2.Cockpit/ListWorktrees",
		map[string]string{"tool": "gaori", "workspace": q.workspace}, http.StatusOK, nil)
}

func (q gaoriQualification) invoke(t *testing.T, browser platformBrowser, operation string, params *clirunner.ReadParams, status int) []byte {
	t.Helper()
	return browser.invoke(t, router.Request{
		Tool: domain.ToolGaori, Workspace: q.workspace, WorktreeRef: string(q.ref), Operation: operation, CLI: params,
	}, status)
}

func (q gaoriQualification) list(t *testing.T, browser platformBrowser) []byte {
	t.Helper()
	return q.invoke(t, browser, "runs list", &clirunner.ReadParams{Scope: "all", IncludeRunning: true}, http.StatusOK)
}

func (q gaoriQualification) nativeList(t *testing.T) map[string]any {
	t.Helper()
	envelope := gaoriRealWire(t, q.env, q.binary, q.repo, "runs", "list", "--scope", "all", "--include-running")
	return podwayJSON[map[string]any](t, envelope.Data)
}

func (q gaoriQualification) watch(t *testing.T, browser platformBrowser, forbid ...string) *platformStream {
	t.Helper()
	stream := browser.openCockpitWatch(t, map[string]any{
		"tool": "gaori", "workspace": q.workspace, "worktree_ref": q.ref,
	}, 20*time.Second)
	stream.forbid = forbid
	return stream
}

func (q gaoriQualification) snapshot(t *testing.T, stream *platformStream, state string) fanin.Frame {
	t.Helper()
	frame := stream.until(t, func(frame fanin.Frame) bool {
		return frame.Type == "snapshot" && frame.Tool == domain.ToolGaori && frame.WorktreeRef == q.ref
	})
	if frame.State != state || frame.ObservedAt == nil || frame.ObservedAt.IsZero() {
		t.Fatalf("Watch state=%q or missing observed_at, want %q: %+v", frame.State, state, frame)
	}
	return frame
}

func (q gaoriQualification) tickWatch(t *testing.T) {
	t.Helper()
	platformEventually(t, q.f.clock.hasTimer)
	q.f.clock.advance(10 * time.Second)
}

func (q gaoriQualification) liveness(t *testing.T, kill bool) {
	run := checks.StartGatedRun(t, q.env, q.binary, q.repo)
	native := gaoriRunAt(t, q.nativeList(t), 0)
	for _, key := range []string{"native_id", "attempt_id", "started_at"} {
		if value, _ := native[key].(string); value == "" {
			t.Fatalf("producer's running marker is missing %s: %+v", key, native)
		}
	}
	requireGaoriRunState(t, native, native, nil, "running")
	requireList := func(status, liveness any) {
		t.Helper()
		list := podwayJSON[router.Result](t, q.list(t, q.f.remote))
		if list.ObservedAt == nil || list.ObservedAt.IsZero() {
			t.Fatalf("Gul list is missing observed_at: %+v", list)
		}
		requireGaoriRunState(t, gaoriRunAt(t, podwayJSON[map[string]any](t, list.Data), 0), native, status, liveness)
	}
	requireList(nil, "running")
	stream := q.watch(t, q.f.remote)
	defer stream.close()
	before := q.snapshot(t, stream, "current")
	requireGaoriRunState(t, gaoriRunAt(t, before.Data, 0), native, nil, "running")

	var status, liveness any = "passed", nil
	if kill {
		run.KillGaori(t)
		status, liveness = nil, "abandoned"
	} else {
		run.Release(t)
	}
	requireGaoriRunState(t, gaoriRunAt(t, q.nativeList(t), 0), native, status, liveness)
	requireList(status, liveness)
	q.tickWatch(t)
	after := q.snapshot(t, stream, "current")
	requireGaoriRunState(t, gaoriRunAt(t, after.Data, 0), native, status, liveness)
	if !after.ObservedAt.After(*before.ObservedAt) {
		t.Fatalf("Watch observed_at did not advance: %v then %v", before.ObservedAt, after.ObservedAt)
	}
	if kill {
		run.RequireHeld(t)
	}
}

func requireGaoriRunState(t *testing.T, row, identity map[string]any, status, liveness any) {
	t.Helper()
	if row["native_id"] != identity["native_id"] || row["attempt_id"] != identity["attempt_id"] ||
		row["status"] != status || row["liveness"] != liveness ||
		liveness != nil && row["started_at"] != identity["started_at"] {
		t.Fatalf("want run %v attempt %v status %v liveness %v, got %+v",
			identity["native_id"], identity["attempt_id"], status, liveness, row)
	}
}

type gaoriQualificationFailure struct {
	ID       string   `json:"id"`
	File     string   `json:"file"`
	StackTop []string `json:"stack_top"`
	Digest   string   `json:"excerpt_sha256"`
}

type gaoriQualificationDetail struct {
	NativeID  string                      `json:"native_id"`
	AttemptID string                      `json:"attempt_id"`
	Status    string                      `json:"status"`
	Failures  []gaoriQualificationFailure `json:"failures"`
}

type gaoriQualificationEvidence struct {
	params  clirunner.ReadParams
	failure gaoriQualificationFailure
	content string
	summary string
}

func (q gaoriQualification) configureFailure(t *testing.T) string {
	t.Helper()
	output := filepath.Join(q.env["TMPDIR"], "fail-output")
	argv, err := json.Marshal([]string{"/bin/sh", "-c",
		`while IFS= read -r line; do printf '%s\n' "$line"; done < "$1"; exit 1`,
		"fail-check", output,
	})
	if err != nil {
		t.Fatal(err)
	}
	checks.WriteTester(t, q.repo, fmt.Sprintf(`version: 2
commands:
  fail-check:
    command: %s
    tags: [unit]
    parser: go-test
    timeout_sec: 30
`, argv))
	return output
}

func (q gaoriQualification) failCheck(t *testing.T, output, location, message, scope string) gaoriQualificationEvidence {
	t.Helper()
	payload := fmt.Sprintf("--- FAIL: TestQualification (0.01s)\n    %s:12: %s\nFAIL\n", location, message)
	if err := os.WriteFile(output, []byte(payload), 0600); err != nil {
		t.Fatal(err)
	}
	argv := []string{"run", "fail-check", "--json", "--repo", q.repo}
	if scope != "" {
		argv = append(argv, "--run-id", scope)
	}
	raw, err := checks.Command(t, q.env, q.binary, argv...).Output()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 {
		t.Fatalf("Gaori fail-check did not exit 1: %s (%v)", raw, err)
	}
	type runOutput struct {
		Status  string `json:"status"`
		Summary string `json:"summary_json"`
	}
	seed := podwayJSON[runOutput](t, raw)
	if seed.Status != "failed" || seed.Summary == "" {
		t.Fatalf("Gaori did not publish a failed run: %s", raw)
	}
	row := gaoriRunAt(t, q.nativeList(t), 0)
	id, _ := row["native_id"].(string)
	attempt, _ := row["attempt_id"].(string)
	if id == "" || attempt == "" || row["status"] != "failed" || row["command_id"] != "fail-check" {
		t.Fatalf("missing failed run identity: %+v", row)
	}
	read := gaoriRealWire(t, q.env, q.binary, q.repo, "runs", "show", "--attempt-id", attempt, id)
	detail := podwayJSON[gaoriQualificationDetail](t, read.Data)
	if detail.NativeID != id || detail.AttemptID != attempt || detail.Status != "failed" ||
		len(detail.Failures) != 1 || detail.Failures[0].ID == "" {
		t.Fatalf("Gaori show did not return the expected failure: %s", read.Data)
	}
	failure := detail.Failures[0]
	read = gaoriRealWire(t, q.env, q.binary, q.repo, "excerpt", "--attempt-id", attempt, id, failure.ID)
	excerpt := podwayJSON[map[string]any](t, read.Data)
	content, _ := excerpt["content"].(string)
	if excerpt["native_id"] != id || excerpt["attempt_id"] != attempt || excerpt["failure_id"] != failure.ID ||
		excerpt["digest_status"] != "verified" || excerpt["excerpt_sha256"] != failure.Digest ||
		failure.Digest != contracts.RawDigest([]byte(content)) {
		t.Fatalf("Gaori show, excerpt and content digests do not agree: %s", read.Data)
	}
	return gaoriQualificationEvidence{
		params:  clirunner.ReadParams{RunID: id, AttemptID: attempt, FindingID: failure.ID},
		failure: failure, content: content, summary: seed.Summary,
	}
}

func requireGaoriExcerpt(t *testing.T, raw []byte, evidence gaoriQualificationEvidence, text string) string {
	t.Helper()
	result := podwayJSON[router.Result](t, raw)
	data := podwayJSON[map[string]any](t, result.Data)
	content, _ := data["content"].(string)
	if data["attempt_id"] != evidence.params.AttemptID || data["failure_id"] != evidence.params.FindingID ||
		data["digest_status"] != "verified" || data["redaction_configured"] != false || !strings.Contains(content, text) {
		t.Fatalf("Gul excerpt did not return verified evidence: %s", raw)
	}
	return content
}

func gaoriQualificationExcerptIntegrity(t *testing.T, q gaoriQualification) {
	const path = "/Users/gaori-integrity-canary/private.go"
	const markup = "<b>canary</b>"
	evidence := q.failCheck(t, q.configureFailure(t), path, markup, "")
	raw := q.invoke(t, q.f.remote, "excerpt", &evidence.params, http.StatusOK)
	content := requireGaoriExcerpt(t, raw, evidence, markup)
	if !strings.Contains(evidence.content, path) || !strings.Contains(content, "[path redacted]") ||
		bytes.Contains(raw, []byte(path)) || bytes.Contains(raw, []byte(markup)) ||
		!bytes.Contains(raw, []byte(`\u003cb\u003ecanary\u003c/b\u003e`)) {
		t.Fatalf("Gul did not redact paths and escape markup: %s", raw)
	}

	repo, err := os.OpenRoot(q.repo)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	excerptFile := filepath.Join(filepath.Dir(evidence.summary), "excerpts", evidence.params.FindingID+".log")
	onDisk, err := repo.ReadFile(excerptFile)
	if err != nil || string(onDisk) != evidence.content {
		t.Fatalf("fixture excerpt differs from verified content: %v", err)
	}
	if err := repo.WriteFile(excerptFile, []byte("e23-t3-unverified-tamper-token"), 0600); err != nil {
		t.Fatal(err)
	}
	platformStaticError(t, q.invoke(t, q.f.remote, "excerpt", &evidence.params, http.StatusBadGateway),
		"artifact_integrity_error", contracts.ActionOperatorRepair)
}

func gaoriQualificationScopedRerun(t *testing.T, q gaoriQualification) {
	const firstToken, secondToken = "e23-t3-first-attempt", "e23-t3-second-attempt"
	output := q.configureFailure(t)
	first := q.failCheck(t, output, "fixture.go", firstToken, "collision")
	requireGaoriExcerpt(t, q.invoke(t, q.f.remote, "excerpt", &first.params, http.StatusOK), first, firstToken)
	second := q.failCheck(t, output, "fixture.go", secondToken, "collision")
	const runID = "scoped.collision.fail-check"
	if first.params.RunID != runID || second.params.RunID != runID ||
		first.params.AttemptID == second.params.AttemptID || first.failure.Digest == second.failure.Digest ||
		!strings.Contains(first.content, firstToken) || !strings.Contains(second.content, secondToken) {
		t.Fatalf("rerun did not replace the scoped slot with a distinct attempt and excerpt: %+v then %+v", first, second)
	}
	for _, operation := range []string{"runs show", "excerpt"} {
		stale := first.params
		if operation == "runs show" {
			stale.FindingID = ""
		}
		platformStaticError(t, q.invoke(t, q.f.remote, operation, &stale, http.StatusConflict),
			"attempt_mismatch", contracts.ActionRefresh)
	}
	requireGaoriDetail(t, q, q.f.remote, second)
	content := requireGaoriExcerpt(t, q.invoke(t, q.f.remote, "excerpt", &second.params, http.StatusOK), second, secondToken)
	if strings.Contains(content, firstToken) {
		t.Fatalf("Gul included the previous excerpt: %s", content)
	}
}

func requireGaoriDetail(t *testing.T, q gaoriQualification, browser platformBrowser, evidence gaoriQualificationEvidence) []byte {
	t.Helper()
	params := clirunner.ReadParams{RunID: evidence.params.RunID, AttemptID: evidence.params.AttemptID}
	raw := q.invoke(t, browser, "runs show", &params, http.StatusOK)
	result := podwayJSON[router.Result](t, raw)
	detail := podwayJSON[gaoriQualificationDetail](t, result.Data)
	if detail.NativeID != params.RunID || detail.AttemptID != params.AttemptID || detail.Status != "failed" ||
		len(detail.Failures) != 1 || detail.Failures[0].ID != evidence.params.FindingID {
		t.Fatalf("Gul show did not return the addressed failure: %s", raw)
	}
	return raw
}

func gaoriQualificationFailureFilePrivacy(t *testing.T, q gaoriQualification) {
	const token = "e23-t3-failure-file-canary"
	path := "/Users/" + token + "/private.go"
	inside := filepath.Join(q.repo, "inside.go")
	evidence := q.failCheck(t, q.configureFailure(t), path, "boom\n    "+inside+":34: checkout", "")
	if evidence.failure.File != path || len(evidence.failure.StackTop) != 2 ||
		evidence.failure.StackTop[0] != path+":12" || evidence.failure.StackTop[1] != inside+":34" ||
		!strings.Contains(evidence.content, path) || !strings.Contains(evidence.content, inside) {
		t.Fatalf("producer did not retain both privacy canaries: %+v", evidence)
	}
	forbid := []string{path, token, q.repo}
	assertPrivate := func(operation string, raw []byte) {
		t.Helper()
		for _, value := range forbid {
			if bytes.Contains(raw, []byte(value)) {
				t.Fatalf("%s leaked %q: %s", operation, value, raw)
			}
		}
	}
	requireRow := func(data map[string]any) {
		t.Helper()
		row := gaoriRunAt(t, data, 0)
		if row["native_id"] != evidence.params.RunID || row["attempt_id"] != evidence.params.AttemptID || row["status"] != "failed" {
			t.Fatalf("Gul did not return the intended run: %+v", row)
		}
	}
	for _, browser := range []platformBrowser{q.f.local, q.f.remote} {
		inventory := q.worktrees(t, browser)
		assertPrivate("ListWorktrees", inventory)
		worktrees := podwayJSON[router.Worktrees](t, inventory)
		if worktrees.Workspace != q.workspace || worktrees.CurrentWorktreeRef != q.ref ||
			len(worktrees.Worktrees) != 1 || worktrees.Worktrees[0].WorktreeRef != q.ref {
			t.Fatalf("Gul did not return the intended worktree: %s", inventory)
		}
		stream := q.watch(t, browser, forbid...)
		requireRow(q.snapshot(t, stream, "current").Data)
		// Let the poll record its cooldown, then wait for the closed Watch's timer to stop.
		platformEventually(t, q.f.clock.hasTimer)
		stream.close()
		platformEventually(t, func() bool { return !q.f.clock.hasTimer() })
		q.f.clock.advance(10 * time.Second)
		list := q.list(t, browser)
		assertPrivate("runs list", list)
		requireRow(podwayJSON[map[string]any](t, podwayJSON[router.Result](t, list).Data))
		show := requireGaoriDetail(t, q, browser, evidence)
		assertPrivate("runs show", show)
		if bytes.Contains(show, []byte(`"file":`)) || bytes.Contains(show, []byte(`"stack_top":`)) {
			t.Fatalf("Gul included Mac-only failure fields: %s", show)
		}
		excerpt := q.invoke(t, browser, "excerpt", &evidence.params, http.StatusOK)
		assertPrivate("excerpt", excerpt)
		requireGaoriExcerpt(t, excerpt, evidence, "[path redacted]")
	}
}

func gaoriQualificationEmpty(t *testing.T, q gaoriQualification) {
	raw, err := checks.Command(t, q.env, q.binary, "config", "check", "--json", "--repo", q.repo).Output()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 2 {
		t.Fatalf("Gaori config check did not exit 2: %s (%v)", raw, err)
	}
	var failure struct {
		Error contracts.RemoteError `json:"error"`
	}
	if err := json.Unmarshal(raw, &failure); err != nil || failure.Error.Code != "config_not_found" {
		t.Fatalf("Gaori did not report config_not_found: %s (%v)", raw, err)
	}
	list := podwayJSON[router.Result](t, q.list(t, q.f.remote))
	if list.State != "empty" || list.Data != nil {
		t.Fatalf("unconfigured Gul list: %+v", list)
	}
	stream := q.watch(t, q.f.remote)
	defer stream.close()
	before := q.snapshot(t, stream, "empty")
	if before.Data != nil {
		t.Fatalf("unconfigured Watch has data: %+v", before)
	}
	checks.WriteTester(t, q.repo, gaoriRealConfig)
	config := gaoriRealWire(t, q.env, q.binary, q.repo, "config", "check")
	if podwayJSON[map[string]any](t, config.Data)["command_count"] != float64(2) {
		t.Fatalf("fixture config did not declare two commands: %s", config.Data)
	}
	requireEmpty := func(data map[string]any) {
		t.Helper()
		if rows, ok := data["runs"].([]any); !ok || len(rows) != 0 || data["skipped_runs"] != float64(0) {
			t.Fatalf("configured checkout did not return zero runs: %+v", data)
		}
	}
	list = podwayJSON[router.Result](t, q.list(t, q.f.remote))
	if list.State == "empty" || list.ObservedAt == nil || list.ObservedAt.IsZero() {
		t.Fatalf("configured Gul list did not return an observation: %+v", list)
	}
	requireEmpty(podwayJSON[map[string]any](t, list.Data))
	q.tickWatch(t)
	after := q.snapshot(t, stream, "current")
	requireEmpty(after.Data)
	if !after.ObservedAt.After(*before.ObservedAt) {
		t.Fatalf("Watch observed_at did not advance: %v then %v", before.ObservedAt, after.ObservedAt)
	}
}
