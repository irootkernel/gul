package host

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/clirunner"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/fanin"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/domain"
	"github.com/rootkernel/gul/test/acceptance/checks"
)

const gaoriRealConfig = `version: 2
commands:
  ok-check:
    command: ["/bin/echo", "ok"]
    tags: [unit]
    parser: generic
    timeout_sec: 30
  fail-check:
    command: ["/bin/sh", "-c", "printf '%s\\n' '--- FAIL: TestCanary (0.01s)' '    /Users/canary/secret.go:12: boom' FAIL; exit 1"]
    tags: [unit]
    parser: go-test
    timeout_sec: 30
`

func TestCockpitGaoriOBSRV006(t *testing.T) {
	binary := checks.OBSRV006.Require(t)
	env := checks.IsolatedEnvironment(t)
	probe, err := checks.Command(t, env, binary, "version", "--json").Output()
	if err != nil || strings.TrimSpace(string(probe)) != strings.TrimSpace(checks.OBSRV006Handshake) {
		t.Fatalf("Gaori handshake differs from the pinned 9 reads and 14 errors: %s (%v)", probe, err)
	}

	f := newPlatform(t)
	repo := filepath.Join(f.root, "Workspace")
	sibling := filepath.Join(repo, "empty sibling")
	platformFixtureGit(t, repo, env["HOME"], "commit", "-q", "--allow-empty", "-m", "Isolated Gaori observations")
	platformFixtureGit(t, repo, env["HOME"], "worktree", "add", "-q", "--detach", sibling)
	checks.WriteTester(t, repo, gaoriRealConfig)
	for _, seed := range []struct {
		id, status string
		exit       int
	}{{"ok-check", "passed", 0}, {"fail-check", "failed", 1}} {
		raw, err := checks.Command(t, env, binary, "run", seed.id, "--json", "--repo", repo).Output()
		var failure *exec.ExitError
		if seed.exit == 0 && err != nil || seed.exit != 0 && (!errors.As(err, &failure) || failure.ExitCode() != seed.exit) {
			t.Fatalf("seed %s: %s (%v)", seed.id, raw, err)
		}
		result := podwayJSON[map[string]any](t, raw)
		if result["status"] != seed.status || result["failures"] != float64(seed.exit) {
			t.Fatalf("seed %s: %s", seed.id, raw)
		}
	}
	id := f.register(t, ".")
	reg := checks.Registration(binary, env["HOME"])
	reg.CLI.Environment = env
	savePlatformCLIRegistration(t, f, reg, id)
	platformRow(t, f.remote.list(t, "gaori", id), domain.ToolGaori, domain.ToolCompatible)
	inventory := podwayJSON[router.Worktrees](t, f.remote.request(t, "/gul.v2.Cockpit/ListWorktrees",
		map[string]string{"tool": "gaori", "workspace": id}, http.StatusOK, nil))
	first := inventory.CurrentWorktreeRef
	var second string
	for _, row := range inventory.Worktrees {
		if row.WorktreeRef != first {
			second = string(row.WorktreeRef)
		}
	}
	if first == "" || second == "" || len(inventory.Worktrees) != 2 {
		t.Fatalf("isolated Gaori worktrees: %+v", inventory)
	}

	request := router.Request{Tool: domain.ToolGaori, Workspace: id, WorktreeRef: string(first), Operation: "runs list"}
	invoke := func(browser platformBrowser, request router.Request) router.Result {
		t.Helper()
		raw := browser.invoke(t, request, http.StatusOK)
		for _, forbidden := range []string{repo, "canary/secret.go", "command_argv", "run_dir", "summary_json", "status_json", "raw_span", "stack_top", "excerpt_sha256", "latest_summary_path"} {
			if bytes.Contains(raw, []byte(forbidden)) {
				t.Fatalf("private Gaori data reached the browser: %s", raw)
			}
		}
		return podwayJSON[router.Result](t, raw)
	}
	request.CLI = &clirunner.ReadParams{Limit: 1, IncludeRunning: true, Scope: "all"}
	one := invoke(f.remote, request)
	if one.ObservedAt == nil || one.Page == nil || string(one.Page.NextCursor) == "null" {
		t.Fatalf("Gaori keyset first page: %+v", one)
	}
	request.CLI.Cursor = podwayJSON[string](t, one.Page.NextCursor)
	if !strings.HasPrefix(request.CLI.Cursor, "v1.") {
		t.Fatalf("Gaori native cursor = %q", request.CLI.Cursor)
	}
	two := invoke(f.remote, request)
	if two.Page == nil || string(two.Page.NextCursor) != "null" {
		t.Fatalf("Gaori keyset final page: %+v", two)
	}
	failed := map[string]any{}
	for _, result := range []router.Result{one, two} {
		data := podwayJSON[map[string]any](t, result.Data)
		rows := data["runs"].([]any)
		if len(rows) != 1 || data["skipped_runs"] != float64(0) {
			t.Fatalf("keyset page: %s", result.Data)
		}
		row := rows[0].(map[string]any)
		if row["liveness"] != nil || row["scope"] != "standalone" {
			t.Fatalf("terminal list row: %+v", row)
		}
		if row["status"] == "failed" {
			failed = row
		}
	}
	nativeID, _ := failed["native_id"].(string)
	attempt, _ := failed["attempt_id"].(string)
	if nativeID == "" || attempt == "" {
		t.Fatalf("failed run missing from keyset pages: %s %s", one.Data, two.Data)
	}

	rawList := gaoriRealWire(t, env, binary, repo, "runs", "list", "--scope", "all", "--include-running", "--limit", "1")
	if string(rawList.Page) != `{"next_cursor":`+string(one.Page.NextCursor)+`}` {
		t.Fatalf("native cursor did not round-trip: %s", rawList.Page)
	}
	show := gaoriRealWire(t, env, binary, repo, "runs", "show", "--attempt-id", attempt, nativeID)
	nativeDetail := podwayJSON[map[string]any](t, show.Data)
	failure := nativeDetail["failures"].([]any)[0].(map[string]any)
	if _, present := nativeDetail["command_argv"]; present || failure["file"] != "/Users/canary/secret.go" ||
		nativeDetail["liveness"] != nil || nativeDetail["duration_ms"] == nil {
		t.Fatalf("unexpected native detail: %s", show.Data)
	}
	finding := failure["id"].(string)
	excerpt := gaoriRealWire(t, env, binary, repo, "excerpt", "--attempt-id", attempt, nativeID, finding)
	wire := podwayJSON[map[string]any](t, excerpt.Data)
	if wire["digest_status"] != "verified" || wire["excerpt_sha256"] != failure["excerpt_sha256"] ||
		wire["excerpt_sha256"] != contracts.RawDigest([]byte(wire["content"].(string))) {
		t.Fatalf("Gaori excerpt digest chain: %s", excerpt.Data)
	}
	request.Operation, request.CLI = "runs show", &clirunner.ReadParams{RunID: nativeID, AttemptID: attempt}
	for _, browser := range []platformBrowser{f.local, f.remote} {
		detail := invoke(browser, request)
		data := podwayJSON[map[string]any](t, detail.Data)
		if detail.ObservedAt == nil || data["attempt_id"] != attempt || data["duration_ms"] != nativeDetail["duration_ms"] ||
			data["redaction_configured"] != false || data["failures"].([]any)[0].(map[string]any)["file"] != nil {
			t.Fatalf("Gaori detail projection: %s", detail.Data)
		}
	}
	wrong := gaoriAttempt
	if attempt == wrong {
		wrong = gaoriOtherAttempt
	}
	stale := request
	stale.CLI = &clirunner.ReadParams{RunID: nativeID, AttemptID: wrong}
	platformStaticError(t, f.remote.invoke(t, stale, http.StatusConflict), "attempt_mismatch", contracts.ActionRefresh)
	request.Operation, request.CLI.FindingID = "excerpt", finding
	dto := podwayJSON[map[string]any](t, invoke(f.remote, request).Data)
	content, _ := dto["content"].(string)
	if dto["digest_status"] != "verified" || dto["attempt_id"] != attempt || !strings.Contains(content, "[path redacted]") {
		t.Fatalf("Gaori excerpt projection: %+v", dto)
	}
	stale.Operation, stale.CLI.FindingID = "excerpt", finding
	platformStaticError(t, f.remote.invoke(t, stale, http.StatusConflict), "attempt_mismatch", contracts.ActionRefresh)

	for _, read := range []struct{ id, schema string }{
		{"runs stats", "gaori-command-stats.v1"}, {"runs estimate", "gaori-command-estimate.v1"},
	} {
		request.Operation, request.WorktreeRef = read.id, ""
		request.CLI = &clirunner.ReadParams{CommandID: "ok-check"}
		if read.id == "runs estimate" {
			request.CLI.ElapsedMillis = 500
		}
		data := podwayJSON[map[string]any](t, invoke(f.remote, request).Data)
		if data["schema"] != read.schema || (read.id == "runs estimate" && (data["elapsed_ms"] != float64(500) || data["conditional_remaining"] == nil)) {
			t.Fatalf("Gaori %s projection: %+v", read.id, data)
		}
	}

	stream := f.remote.openCockpitWatch(t, map[string]any{
		"tool": "gaori", "workspace": id, "worktree_ref": first, "worktree_refs": []string{string(first), second},
	}, 15*time.Second)
	defer stream.close()
	seen := map[string]fanin.Frame{}
	for len(seen) < 2 {
		frame := stream.next(t)
		if frame.Type == "snapshot" && frame.Tool == domain.ToolGaori {
			seen[string(frame.WorktreeRef)] = frame
		}
	}
	current, empty := seen[string(first)], seen[second]
	if current.State != "current" || current.ObservedAt == nil || len(current.Data["runs"].([]any)) != 2 ||
		empty.State != "empty" || empty.ObservedAt == nil || empty.Data != nil {
		t.Fatalf("Gaori Watch baseline: %+v", seen)
	}
	request.Operation, request.WorktreeRef, request.CLI = "runs list", second, nil
	if empty := invoke(f.remote, request); empty.State != "empty" || empty.Data != nil {
		t.Fatalf("unconfigured sibling: %+v", empty)
	}
}

type gaoriObservationEnvelope struct {
	Source struct{ Revision string } `json:"source"`
	Data   json.RawMessage           `json:"data"`
	Page   json.RawMessage           `json:"page"`
}

func gaoriRealWire(t *testing.T, env map[string]string, binary, repo string, argv ...string) gaoriObservationEnvelope {
	t.Helper()
	raw, err := checks.Command(t, env, binary, append(argv, "--json", "--repo", repo)...).Output()
	if err != nil {
		t.Fatalf("Gaori wire %v: %s (%v)", argv, raw, err)
	}
	envelope := podwayJSON[gaoriObservationEnvelope](t, raw)
	revisionInput := envelope.Data
	if len(envelope.Page) != 0 {
		revisionInput = bytes.Join([][]byte{envelope.Data, envelope.Page}, []byte{'\n'})
	}
	if envelope.Source.Revision != contracts.RawDigest(revisionInput) {
		t.Fatalf("Gaori source revision does not match raw data and page: %s", raw)
	}
	return envelope
}
