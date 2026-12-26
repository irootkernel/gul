//go:build unix

package host

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/clirunner"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/correlation"
	"github.com/rootkernel/gul/internal/cockpit/fanin"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	"github.com/rootkernel/gul/internal/delivery/api"
	"github.com/rootkernel/gul/internal/domain"
	"github.com/rootkernel/gul/test/acceptance/checks"
)

const (
	e31GaoriBinEnv                 = "GUL_E31_GAORI_BIN"
	e31GaoriSHA                    = "45a8ab7770d0b371ef14d4831b273ab0d67d836cd4cdc606fba999f7a5099d63"
	e31SorageBinEnv                = "GUL_E31_SORAGE_BIN"
	e31SorageSHA                   = "285f951cc7518d8f1f98a668c5658d78b8e061ec739c0353ea8cc6ef7e1b87d4"
	e31SorageEPIC028OpenAPIDigest  = "sha256:5db6253e93072bdc52ac40e9aabd0b8311b8a02a40d36a52bb792a1670ef940c"
	e31SorageEPIC028ManifestDigest = "sha256:81cd77c5fb7f7ee951e402bdc811617f009991447720c54148b55df979e84922"
)

var e31GaoriPin = checks.BinaryPin{Env: e31GaoriBinEnv, SHA256: e31GaoriSHA}

func e31IsolatedGaoriEnv(t *testing.T) (string, map[string]string) {
	t.Helper()
	dir, err := os.MkdirTemp("/private/tmp", "e31-g-*")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	env := map[string]string{
		"PATH":                "/usr/bin:/bin",
		"GIT_CONFIG_NOSYSTEM": "1",
		"GIT_CONFIG_GLOBAL":   "/dev/null",
	}
	for key, subdir := range map[string]string{
		"HOME":            "home",
		"XDG_CONFIG_HOME": "config",
		"XDG_DATA_HOME":   "data",
		"XDG_CACHE_HOME":  "cache",
		"TMPDIR":          "tmp",
	} {
		env[key] = filepath.Join(root, subdir)
		if err := os.MkdirAll(env[key], 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return root, env
}

func e31NewUDSHTTPClient(sockPath string) *http.Client {
	return &http.Client{
		Timeout: 15 * time.Second,
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(ctx, "unix", sockPath)
			},
		},
	}
}

// TestCockpitE31GaoriPreCTXRFFailClosed verifies that a non-CTXRF Gaori
// handshake (missing capabilities:["context_refs"]) refuses runs list with
// ContextRef fail-closed (HTTP 400 / clirunner.ErrRead) with zero upstream spawns.
func TestCockpitE31GaoriPreCTXRFFailClosed(t *testing.T) {
	f := newPlatform(t)
	home := t.TempDir()
	repo := filepath.Join(f.root, "Workspace")
	platformFixtureGit(t, repo, home, "commit", "-q", "--allow-empty", "-m", "Pre-CTXRF check")
	canonicalRepo, err := filepath.EvalSymlinks(repo)
	if err != nil {
		t.Fatal(err)
	}
	bin := checks.Build(t, t.TempDir())
	checks.Write(t, bin, checks.Config{
		Handshake: checks.Handshake(), // Default OBSRV fixture has no "context_refs" capability.
		Targets:   map[string]checks.Checkout{canonicalRepo: {}},
	})
	wsID := f.register(t, ".")
	savePlatformCLIRegistration(t, f, checks.Registration(bin, home), wsID)
	platformRow(t, f.remote.list(t, "gaori", wsID), domain.ToolGaori, domain.ToolCompatible)

	inv := podwayJSON[router.Worktrees](t, f.remote.request(t, "/gul.v2.Cockpit/ListWorktrees",
		map[string]string{"tool": "gaori", "workspace": wsID}, http.StatusOK, nil))
	if inv.CurrentWorktreeRef == "" {
		t.Fatalf("missing current worktree ref: %+v", inv)
	}
	beforeCalls := len(checks.Calls(t, bin))
	f.remote.invoke(t, router.Request{
		Tool:        domain.ToolGaori,
		Workspace:   wsID,
		WorktreeRef: string(inv.CurrentWorktreeRef),
		Operation:   "runs list",
		CLI: &clirunner.ReadParams{
			Scope:          "all",
			IncludeRunning: true,
			ContextRef:     "aq:podway:session:11111111-1111-4111-8111-111111111111",
		},
	}, http.StatusBadRequest)
	afterCalls := len(checks.Calls(t, bin))
	if afterCalls != beforeCalls {
		t.Fatalf("pre-CTXRF runs list --context-ref spawned Gaori (%d -> %d)", beforeCalls, afterCalls)
	}
}

func TestCockpitE31GaoriCTXRF(t *testing.T) {
	binary := e31GaoriPin.Require(t)
	workRoot, env := e31IsolatedGaoriEnv(t)

	// 1. Live handshake verification: assert capabilities:["context_refs"],
	// 9 read_schemas[], 14 errors[] without asserting version == "v0.2.0" (E31-PLAN-F02).
	probeRaw, err := checks.Command(t, env, binary, "version", "--json").Output()
	if err != nil {
		t.Fatalf("gaori-ctxrf version --json failed: %v\n%s", err, probeRaw)
	}
	var handshake struct {
		Name         string            `json:"name"`
		Version      string            `json:"version"`
		Capabilities []string          `json:"capabilities"`
		ReadSchemas  []json.RawMessage `json:"read_schemas"`
		Errors       []json.RawMessage `json:"errors"`
	}
	if err := json.Unmarshal(probeRaw, &handshake); err != nil {
		t.Fatalf("parse gaori-ctxrf handshake: %v (%s)", err, probeRaw)
	}
	if handshake.Name != "gaori" || !slices.Contains(handshake.Capabilities, "context_refs") ||
		len(handshake.ReadSchemas) != 9 || len(handshake.Errors) != 14 {
		t.Fatalf("unexpected gaori-ctxrf handshake: name=%q ver=%q caps=%v schemas=%d errors=%d",
			handshake.Name, handshake.Version, handshake.Capabilities, len(handshake.ReadSchemas), len(handshake.Errors))
	}

	// Prepare isolated Git repository & tester.yaml.
	f := newPlatform(t)
	repo := filepath.Join(f.root, "Workspace")
	platformFixtureGit(t, repo, env["HOME"], "commit", "-q", "--allow-empty", "-m", "E31 live Gaori CTXRF")

	gateDir := filepath.Join(workRoot, "gate")
	if err := os.MkdirAll(gateDir, 0o700); err != nil {
		t.Fatal(err)
	}
	readyFile := filepath.Join(gateDir, "ready")
	releaseFile := filepath.Join(gateDir, "release")
	heldScript := fmt.Sprintf(
		`touch %q; while [ ! -f %q ]; do sleep 0.05; done; echo held-ok`,
		readyFile, releaseFile,
	)
	cfgYAML := fmt.Sprintf(`version: 2
commands:
  ok-check:
    command: ["/bin/echo", "e31-deterministic-ok"]
    tags: [unit]
    parser: generic
    timeout_sec: 30
  held-check:
    command: ["/bin/sh", "-c", %q]
    tags: [unit]
    parser: generic
    timeout_sec: 30
`, heldScript)
	checks.WriteTester(t, repo, cfgYAML)

	wsID := f.register(t, ".")
	reg := checks.Registration(binary, env["HOME"])
	reg.CLI.Environment = env
	savePlatformCLIRegistration(t, f, reg, wsID)
	platformRow(t, f.remote.list(t, "gaori", wsID), domain.ToolGaori, domain.ToolCompatible)

	// Confirm SupportsContextRefFilter() == true on the live registered CLI tool.
	gaoriEntry := f.host.cockpitTools.registered[domain.ToolGaori]
	if gaoriEntry == nil {
		t.Fatal("missing registered Gaori entry")
	}
	gaoriEntry.mu.Lock()
	supportsCtxRef := gaoriEntry.cli != nil && gaoriEntry.cli.SupportsContextRefFilter()
	gaoriEntry.mu.Unlock()
	if !supportsCtxRef {
		t.Fatal("expected live gaori-ctxrf SupportsContextRefFilter()==true")
	}

	inventory := podwayJSON[router.Worktrees](t, f.remote.request(t, "/gul.v2.Cockpit/ListWorktrees",
		map[string]string{"tool": "gaori", "workspace": wsID}, http.StatusOK, nil))
	wtRef := string(inventory.CurrentWorktreeRef)
	if wtRef == "" {
		t.Fatalf("missing current worktree ref: %+v", inventory)
	}

	podwayRef := "aq:podway:session:11111111-1111-4111-8111-e31000000001"
	dolgoraeRef := "aq:dolgorae:session:11111111-1111-4111-8111-e31000000002"
	taskRef := "aq:aquarium:task:E31-T1"
	handleCanary := "aq:haepari:lock-request:e31-gaori-secret-req-99"

	// 2. R4-21: Run identical ok-check WITHOUT refs and WITH refs; verify
	// summary.json contains zero context_refs and is identical modulo execution
	// instance metadata (attempt_id/timestamps/raw_log), summary_sha256 matches
	// summary.json bytes, and status.json stores context_refs outside status_hash.
	runNoRefsOut, err := checks.Command(t, env, binary, "run", "ok-check", "--json", "--repo", repo).Output()
	if err != nil {
		t.Fatalf("gaori run without refs failed: %v\n%s", err, runNoRefsOut)
	}
	noRefsDoc := podwayJSON[map[string]any](t, runNoRefsOut)
	noRefsSumRel, _ := noRefsDoc["summary_json"].(string)
	noRefsStatRel, _ := noRefsDoc["status_json"].(string)
	noRefsNativeID := filepath.Base(filepath.Dir(noRefsSumRel))
	if noRefsSumRel == "" || noRefsStatRel == "" || noRefsNativeID == "" {
		t.Fatalf("missing summary_json/status_json in unreferenced run output: %s", runNoRefsOut)
	}

	runWithRefsOut, err := checks.Command(t, env, binary, "run", "ok-check",
		"--context-ref", podwayRef,
		"--context-ref", dolgoraeRef,
		"--context-ref", taskRef,
		"--context-ref", handleCanary,
		"--json", "--repo", repo).Output()
	if err != nil {
		t.Fatalf("gaori run with refs failed: %v\n%s", err, runWithRefsOut)
	}
	withRefsDoc := podwayJSON[map[string]any](t, runWithRefsOut)
	withRefsSumRel, _ := withRefsDoc["summary_json"].(string)
	withRefsStatRel, _ := withRefsDoc["status_json"].(string)
	withRefsNativeID := filepath.Base(filepath.Dir(withRefsSumRel))
	if withRefsSumRel == "" || withRefsStatRel == "" || withRefsNativeID == "" {
		t.Fatalf("missing summary_json/status_json in referenced run output: %s", runWithRefsOut)
	}

	sumNoRefs, err := os.ReadFile(filepath.Join(repo, noRefsSumRel))
	if err != nil {
		t.Fatalf("read unreferenced summary_json: %v", err)
	}
	sumWithRefs, err := os.ReadFile(filepath.Join(repo, withRefsSumRel))
	if err != nil {
		t.Fatalf("read referenced summary_json: %v", err)
	}
	if bytes.Contains(sumWithRefs, []byte("context_refs")) || bytes.Contains(sumWithRefs, []byte(podwayRef)) {
		t.Fatalf("R4-21 violation: summary.json contains context_refs: %s", sumWithRefs)
	}
	normalizeSummary := func(raw []byte) string {
		doc := podwayJSON[map[string]any](t, raw)
		for _, volatile := range []string{"attempt_id", "started_at", "ended_at", "duration_ms", "raw_log"} {
			delete(doc, volatile)
		}
		b, _ := json.Marshal(doc)
		return string(b)
	}
	if normNo, normWith := normalizeSummary(sumNoRefs), normalizeSummary(sumWithRefs); normNo != normWith {
		t.Fatalf("R4-21 summary.json schema/content diverged:\nnoRefs:  %s\nwithRefs:%s", normNo, normWith)
	}
	readStatus := func(rel string) map[string]any {
		t.Helper()
		raw, err := os.ReadFile(filepath.Join(repo, rel))
		if err != nil {
			t.Fatalf("read %s: %v", rel, err)
		}
		return podwayJSON[map[string]any](t, raw)
	}
	stNoRefs := readStatus(noRefsStatRel)
	stWithRefs := readStatus(withRefsStatRel)
	if stNoRefs["summary_sha256"] != contracts.RawDigest(sumNoRefs) || stWithRefs["summary_sha256"] != contracts.RawDigest(sumWithRefs) {
		t.Fatalf("summary_sha256 mismatch against summary.json bytes: noRefs=%v/%s withRefs=%v/%s",
			stNoRefs["summary_sha256"], contracts.RawDigest(sumNoRefs), stWithRefs["summary_sha256"], contracts.RawDigest(sumWithRefs))
	}
	if stNoRefs["raw_log_sha256"] == "" || stNoRefs["raw_log_sha256"] != stWithRefs["raw_log_sha256"] {
		t.Fatalf("raw_log_sha256 diverged: %v vs %v", stNoRefs["raw_log_sha256"], stWithRefs["raw_log_sha256"])
	}
	if gotRefs, ok := stWithRefs["context_refs"].([]any); !ok || len(gotRefs) != 4 {
		t.Fatalf("expected 4 context_refs stored in status.json, got %+v", stWithRefs["context_refs"])
	}
	if _, hasNoRefs := stNoRefs["context_refs"]; hasNoRefs {
		t.Fatalf("expected unreferenced status.json to omit context_refs: %+v", stNoRefs)
	}
	if hashStr, _ := stWithRefs["status_hash"].(string); !strings.HasPrefix(hashStr, "sha256:") {
		t.Fatalf("expected sha256 status_hash in status.json, got %v", stWithRefs["status_hash"])
	}
	// M2: Recompute Gaori's exact 10-input ComputeStatusHash (excluding context_refs)
	// and verify both unreferenced and referenced status.json match it byte-for-byte.
	recomputeStatusHash := func(st map[string]any) string {
		strField := func(k string) string {
			v, _ := st[k].(string)
			return v
		}
		joinStrings := func(k string) string {
			raw, _ := st[k].([]any)
			parts := make([]string, 0, len(raw))
			for _, item := range raw {
				if s, ok := item.(string); ok {
					parts = append(parts, s)
				}
			}
			return strings.Join(parts, ",")
		}
		exitCode := 0
		if num, ok := st["exit_code"].(float64); ok {
			exitCode = int(num)
		}
		ordered := []string{
			strField("command_id"),
			joinStrings("tags"),
			strField("status"),
			strconv.Itoa(exitCode),
			strField("extractor_status"),
			strField("raw_log_sha256"),
			joinStrings("failure_signatures"),
			joinStrings("warning_signatures"),
			strField("summary_path"),
			strField("raw_log_path"),
		}
		return contracts.RawDigest([]byte(strings.Join(ordered, "\n")))
	}
	for label, st := range map[string]map[string]any{"noRefs": stNoRefs, "withRefs": stWithRefs} {
		wantHash := recomputeStatusHash(st)
		if gotHash, _ := st["status_hash"].(string); gotHash != wantHash {
			t.Fatalf("R4-21 %s status_hash=%q does not match 10-input hash excluding context_refs %q", label, gotHash, wantHash)
		}
	}

	// 2b. Verify live .running.json carries context_refs while check is running.
	{
		heldRef := "aq:podway:session:11111111-1111-4111-8111-e31000000099"
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		cmd := checks.Command(t, env, binary, "run", "held-check", "--context-ref", heldRef, "--json", "--repo", repo)
		cmd = exec.CommandContext(ctx, cmd.Path, cmd.Args[1:]...)
		cmd.Dir = "/"
		cmd.Env = func() []string {
			out := make([]string, 0, len(env))
			for k, v := range env {
				out = append(out, k+"="+v)
			}
			return out
		}()
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		heldLogPath := filepath.Join(t.TempDir(), "held-check.log")
		heldLogFile, err := os.Create(heldLogPath)
		if err != nil {
			cancel()
			t.Fatalf("create held-check log: %v", err)
		}
		cmd.Stdout, cmd.Stderr = heldLogFile, heldLogFile
		if err := cmd.Start(); err != nil {
			_ = heldLogFile.Close()
			cancel()
			t.Fatalf("start held-check: %v", err)
		}
		done := make(chan struct{})
		var waitErr error
		go func() {
			waitErr = cmd.Wait()
			_ = heldLogFile.Close()
			close(done)
		}()
		t.Cleanup(func() {
			_ = os.WriteFile(releaseFile, []byte("go\n"), 0o600)
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
				<-done
			}
			cancel()
		})

		waitDeadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(waitDeadline) {
			if _, err := os.Stat(readyFile); err == nil {
				break
			}
			time.Sleep(25 * time.Millisecond)
		}
		if _, err := os.Stat(readyFile); err != nil {
			logBytes, _ := os.ReadFile(heldLogPath)
			t.Fatalf("held-check did not reach ready state: %v (out=%s)", err, logBytes)
		}

		// Locate *.running.json under .gaori/ and verify heldRef is persisted.
		var runningBytes []byte
		_ = filepath.Walk(filepath.Join(repo, ".gaori"), func(path string, info os.FileInfo, walkErr error) error {
			if walkErr == nil && !info.IsDir() && strings.HasSuffix(info.Name(), ".running.json") {
				if raw, rerr := os.ReadFile(path); rerr == nil && bytes.Contains(raw, []byte(heldRef)) {
					runningBytes = raw
				}
			}
			return nil
		})
		if len(runningBytes) == 0 {
			t.Fatalf("expected live .running.json containing %s under %s/.gaori", heldRef, repo)
		}
		// Also verify live runs list --include-running --context-ref through Gul sees the running check!
		liveRunRaw := f.remote.invoke(t, router.Request{
			Tool: domain.ToolGaori, Workspace: wsID, WorktreeRef: wtRef, Operation: "runs list",
			CLI: &clirunner.ReadParams{Scope: "all", IncludeRunning: true, ContextRef: heldRef},
		}, http.StatusOK)
		if !strings.Contains(string(liveRunRaw), `"held-check"`) || !strings.Contains(string(liveRunRaw), heldRef) {
			t.Fatalf("expected live running check in runs list --context-ref: %s", liveRunRaw)
		}

		// Release and wait for clean completion.
		if err := os.WriteFile(releaseFile, []byte("go\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		select {
		case <-done:
			if waitErr != nil {
				logBytes, _ := os.ReadFile(heldLogPath)
				t.Fatalf("held-check exit error: %v\n%s", waitErr, logBytes)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("held-check did not finish after release")
		}
	}

	// 3. Live >187-byte scoped.<run-id>.<command-id> run (R1-27 / R4-18).
	longRunID := "e31-" + strings.Repeat("a", 180)
	scopedOut, err := checks.Command(t, env, binary, "--run-id", longRunID, "run", "ok-check",
		"--context-ref", podwayRef,
		"--context-ref", dolgoraeRef,
		"--context-ref", handleCanary,
		"--json", "--repo", repo).Output()
	if err != nil {
		t.Fatalf("gaori >187B scoped run failed: %v\n%s", err, scopedOut)
	}
	scopedNativeID := "scoped." + longRunID + ".ok-check"
	if len(scopedNativeID) <= 187 {
		t.Fatalf("expected >187B scoped native_id, got %d", len(scopedNativeID))
	}

	// 4. Live runs list --context-ref via Gul Invoke (local AND remote):
	// returns ONLY matching runs (withRefsNativeID + scopedNativeID, NOT noRefsNativeID),
	// strips handleCanary on BOTH local and remote, and omits run_ref on >187B scoped run.
	for _, br := range []platformBrowser{f.local, f.remote} {
		listRaw := br.invoke(t, router.Request{
			Tool: domain.ToolGaori, Workspace: wsID, WorktreeRef: wtRef, Operation: "runs list",
			CLI: &clirunner.ReadParams{Scope: "all", IncludeRunning: true, ContextRef: podwayRef},
		}, http.StatusOK)
		if strings.Contains(string(listRaw), "e31-gaori-secret-req-99") || strings.Contains(string(listRaw), "lock-request") {
			t.Fatalf("runs list leaked private handle canary: %s", listRaw)
		}
		res := podwayJSON[router.Result](t, listRaw)
		data := podwayJSON[map[string]any](t, res.Data)
		rows, _ := data["runs"].([]any)
		if len(rows) != 2 {
			t.Fatalf("expected exactly 2 matching runs for %s, got %d: %s", podwayRef, len(rows), res.Data)
		}
		var sawNormal, sawOversize bool
		for _, item := range rows {
			row := item.(map[string]any)
			nid, _ := row["native_id"].(string)
			if nid == noRefsNativeID {
				t.Fatalf("unreferenced run %s unexpectedly matched context-ref filter", noRefsNativeID)
			}
			if nid == withRefsNativeID {
				sawNormal = true
				if row["run_ref"] != "aq:gaori:run:"+withRefsNativeID {
					t.Fatalf("expected run_ref on normal run, got %+v", row)
				}
			}
			if nid == scopedNativeID {
				sawOversize = true
				if _, hasRunRef := row["run_ref"]; hasRunRef {
					t.Fatalf("R1-27 violation: >187B scoped run must omit run_ref, got %+v", row)
				}
				refs, _ := row["context_refs"].([]any)
				if !slices.Contains(refs, any(podwayRef)) {
					t.Fatalf("R1-27: >187B scoped run missing caller context_ref %s: %+v", podwayRef, row)
				}
			}
		}
		if !sawNormal || !sawOversize {
			t.Fatalf("missing expected runs (normal=%t oversize=%t) in %s", sawNormal, sawOversize, res.Data)
		}

		// runs show on >187B scoped run also succeeds, keeps caller refs, omits run_ref & handle canary.
		showRaw := br.invoke(t, router.Request{
			Tool: domain.ToolGaori, Workspace: wsID, WorktreeRef: wtRef, Operation: "runs show",
			CLI: &clirunner.ReadParams{RunID: scopedNativeID},
		}, http.StatusOK)
		if strings.Contains(string(showRaw), "e31-gaori-secret-req-99") || strings.Contains(string(showRaw), "lock-request") {
			t.Fatalf("runs show leaked private handle canary: %s", showRaw)
		}
		showRes := podwayJSON[router.Result](t, showRaw)
		showData := podwayJSON[map[string]any](t, showRes.Data)
		if showData["native_id"] != scopedNativeID {
			t.Fatalf("runs show native_id=%v want %s", showData["native_id"], scopedNativeID)
		}
		if _, hasRunRef := showData["run_ref"]; hasRunRef {
			t.Fatalf("runs show >187B must omit run_ref: %s", showRes.Data)
		}
	}

	// Reject private/malformed ContextRef on runs list fail-closed (HTTP 400).
	for _, badRef := range []string{handleCanary, "aq:git:commit:abc123", "not-a-ref"} {
		f.remote.invoke(t, router.Request{
			Tool: domain.ToolGaori, Workspace: wsID, WorktreeRef: wtRef, Operation: "runs list",
			CLI: &clirunner.ReadParams{Scope: "all", IncludeRunning: true, ContextRef: badRef},
		}, http.StatusBadRequest)
	}

	// 5. Cold bounded reverse lookup via GetCorrelationLinks: clear graph first,
	// select dolgoraeRef (default Dolgorae scope), confirm both normal and >187B scoped runs resolve cleanly!
	f.host.cockpitTools.correlation.clearTool(domain.ToolGaori)
	corrRaw := f.remote.request(t, cockpitCorrelationPath, api.CorrelationRequest{
		WorkspaceID: wsID,
		WorktreeRef: wtRef,
		ActiveTool:  domain.ToolDolgorae,
		TargetRef:   dolgoraeRef,
	}, http.StatusOK, nil)
	if strings.Contains(string(corrRaw), "e31-gaori-secret-req-99") || strings.Contains(string(corrRaw), "lock-request") {
		t.Fatalf("GetCorrelationLinks leaked handle canary: %s", corrRaw)
	}
	var corrResp api.CorrelationLinksResponse
	if err := json.Unmarshal(corrRaw, &corrResp); err != nil {
		t.Fatal(err)
	}
	var resolvedGaoriIDs []string
	for _, link := range corrResp.Links {
		if link.Tool == domain.ToolGaori && link.Status == correlation.StatusResolved {
			resolvedGaoriIDs = append(resolvedGaoriIDs, link.RecordID)
		}
	}
	if !slices.Contains(resolvedGaoriIDs, withRefsNativeID) || !slices.Contains(resolvedGaoriIDs, scopedNativeID) {
		t.Fatalf("cold reverse lookup missed expected Gaori runs: got=%v want=%q,%q (raw=%s)",
			resolvedGaoriIDs, withRefsNativeID, scopedNativeID, corrRaw)
	}

	// Outgoing correlation lookup from the >187B scoped run itself resolves podwayRef without error.
	oversizeOutRaw := f.remote.request(t, cockpitCorrelationPath, api.CorrelationRequest{
		WorkspaceID: wsID,
		WorktreeRef: wtRef,
		ActiveTool:  domain.ToolGaori,
		Tool:        domain.ToolGaori,
		Kind:        "run",
		RecordID:    scopedNativeID,
	}, http.StatusOK, nil)
	if !strings.Contains(string(oversizeOutRaw), podwayRef) || strings.Contains(string(oversizeOutRaw), "lock-request") {
		t.Fatalf(">187B scoped run outgoing links mismatch: %s", oversizeOutRaw)
	}

	// 6. Unreferenced Gaori run -> 0 links, HTTP 200, 0 errors.
	f.remote.invoke(t, router.Request{
		Tool: domain.ToolGaori, Workspace: wsID, WorktreeRef: wtRef, Operation: "runs show",
		CLI: &clirunner.ReadParams{RunID: noRefsNativeID},
	}, http.StatusOK)
	unrefRaw := f.remote.request(t, cockpitCorrelationPath, api.CorrelationRequest{
		WorkspaceID: wsID,
		WorktreeRef: wtRef,
		ActiveTool:  domain.ToolGaori,
		Tool:        domain.ToolGaori,
		Kind:        "run",
		RecordID:    noRefsNativeID,
	}, http.StatusOK, nil)
	var unrefResp api.CorrelationLinksResponse
	if err := json.Unmarshal(unrefRaw, &unrefResp); err != nil {
		t.Fatal(err)
	}
	if len(unrefResp.Links) != 0 {
		t.Fatalf("unreferenced Gaori run expected 0 links, got %+v", unrefResp.Links)
	}

	// 7. Fail-closed >16 explicit refs on live gaori run --context-ref before any domain record effect.
	runsDir := filepath.Join(repo, ".gaori", "runs", "standalone")
	beforeEntries, err := os.ReadDir(runsDir)
	if err != nil {
		t.Fatalf("read %s: %v", runsDir, err)
	}
	over16Args := []string{"run", "ok-check"}
	for i := 0; i < 17; i++ {
		// Include duplicate ref to verify pre-dedup cap enforcement (§7.5).
		idx := i
		if i == 16 {
			idx = 0
		}
		over16Args = append(over16Args, "--context-ref", fmt.Sprintf("aq:aquarium:task:E31-OVER-%02d", idx))
	}
	over16Args = append(over16Args, "--json", "--repo", repo)
	overOut, overErr := checks.Command(t, env, binary, over16Args...).CombinedOutput()
	if overErr == nil {
		t.Fatalf("expected >16 explicit refs on gaori run to fail closed, succeeded: %s", overOut)
	}
	afterEntries, err := os.ReadDir(runsDir)
	if err != nil {
		t.Fatalf("re-read %s: %v", runsDir, err)
	}
	if len(afterEntries) != len(beforeEntries) {
		t.Fatalf(">16 explicit refs created domain record side effect: %d -> %d entries", len(beforeEntries), len(afterEntries))
	}
}

func TestCockpitE31SorageEPIC028(t *testing.T) {
	workRoot, binCopy, sorageHome, _, _, sorageEnv, stopDaemon := prepareIsolatedSorageBinary(
		t, e31SorageBinEnv, e31SorageSHA, "e31-s-*",
	)
	senderDir := filepath.Join(workRoot, "ws", "alpha")
	recipientDir := filepath.Join(workRoot, "ws", "beta")
	for _, dir := range []string{senderDir, recipientDir} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}

	port := freeLoopbackPort(t)
	runIsolatedSorage(t, binCopy, workRoot, sorageEnv, "init", "--non-interactive", "--port", strconv.Itoa(port), "--json")

	// Register two projects (alpha, beta).
	alphaOut := runIsolatedSorage(t, binCopy, workRoot, sorageEnv, "project", "add", "--name", "Alpha", "--slug", "alpha", "--dir", senderDir, "--json")
	var alphaResp struct {
		OK   bool `json:"ok"`
		Data struct {
			Project struct {
				ID string `json:"id"`
			} `json:"project"`
		} `json:"data"`
	}
	if err := json.Unmarshal(alphaOut, &alphaResp); err != nil || !alphaResp.OK || alphaResp.Data.Project.ID == "" {
		t.Fatalf("project add alpha: %s err=%v", alphaOut, err)
	}
	alphaID := alphaResp.Data.Project.ID
	runIsolatedSorage(t, binCopy, workRoot, sorageEnv, "project", "add", "--name", "Beta", "--slug", "beta", "--dir", recipientDir, "--json")

	// Seed two real Channels (open + closed) and capture the open Channel UUID.
	chCreateOut := runIsolatedSorage(t, binCopy, workRoot, sorageEnv, "channel", "create", "ops-e31", "--title", "Real E31 Channel", "--main", "lead", "--json")
	var chCreateResp struct {
		OK   bool `json:"ok"`
		Data struct {
			Channel struct {
				ID string `json:"id"`
			} `json:"channel"`
		} `json:"data"`
	}
	if err := json.Unmarshal(chCreateOut, &chCreateResp); err != nil || !chCreateResp.OK || chCreateResp.Data.Channel.ID == "" {
		t.Fatalf("channel create ops-e31: %s err=%v", chCreateOut, err)
	}
	channelUUID := chCreateResp.Data.Channel.ID
	channelRef := "aq:sorage:channel:" + channelUUID
	podwayRef := "aq:podway:session:22222222-2222-4222-8222-e31000000001"
	taskRef := "aq:aquarium:task:E31-T1"
	headerOnlyRef := "aq:aquarium:task:E31-HEADER-AUDIT-ONLY"
	handleCanary := "aq:haepari:lock-request:e31-sorage-secret-req-77"

	runIsolatedSorage(t, binCopy, workRoot, sorageEnv, "channel", "add", "ops-e31", "worker-1", "--role", "worker", "--json")
	runIsolatedSorage(t, binCopy, workRoot, sorageEnv, "channel", "add", "ops-e31", "judge-1", "--role", "judge", "--json")
	runIsolatedSorage(t, binCopy, workRoot, sorageEnv, "channel", "post", "ops-e31", "--from", "worker-1", "--kind", "report", "--ref", "E31-T1", "--body", "Handled report message", "--json")
	runIsolatedSorage(t, binCopy, workRoot, sorageEnv, "channel", "ack", "ops-e31", "1", "--note", "Acked seq 1", "--json")
	runIsolatedSorage(t, binCopy, workRoot, sorageEnv, "channel", "post", "ops-e31", "--from", "worker-1", "--kind", "question", "--ref", "E31-T1", "--body", "Unhandled question message", "--json")
	runIsolatedSorage(t, binCopy, workRoot, sorageEnv, "channel", "post", "ops-e31", "--from", "judge-1", "--kind", "relay_request", "--to", "worker-1", "--body", "Unhandled relay message", "--json")
	runIsolatedSorage(t, binCopy, workRoot, sorageEnv, "channel", "create", "archive-e31", "--title", "Closed E31 Channel", "--main", "lead", "--json")
	runIsolatedSorage(t, binCopy, workRoot, sorageEnv, "channel", "close", "archive-e31", "--json")

	// Seed Handoff 1 via CLI `sorage send --context-ref` (carrying public refs,
	// channelRef, and handleCanary for R3-09 verbatim return + Gul publicContextRefs check)
	// and Handoff 2 without refs.
	h1Out := runIsolatedSorage(t, binCopy, senderDir, sorageEnv,
		"send", "--to", "beta", "--title", "Real EPIC-028 Handoff 1",
		"--body", "# Hello from Sorage EPIC-028\n\nArtifact body bytes.\n",
		"--context-ref", podwayRef,
		"--context-ref", channelRef,
		"--context-ref", handleCanary,
		"--json")
	var h1Resp struct {
		OK   bool `json:"ok"`
		Data struct {
			Handoffs []struct {
				HandoffID string `json:"handoffId"`
			} `json:"handoffs"`
		} `json:"data"`
	}
	if err := json.Unmarshal(h1Out, &h1Resp); err != nil || !h1Resp.OK || len(h1Resp.Data.Handoffs) != 1 || h1Resp.Data.Handoffs[0].HandoffID == "" {
		t.Fatalf("sorage send --context-ref: %s err=%v", h1Out, err)
	}
	h1ID := h1Resp.Data.Handoffs[0].HandoffID
	runIsolatedSorage(t, binCopy, senderDir, sorageEnv,
		"send", "--to", "beta", "--title", "Real EPIC-028 Handoff 2",
		"--body", "Second artifact body.\n", "--json")

	// Seed Memo via CLI `sorage memo add --context-ref` + D11 key-replay-only check with altered refs!
	cliMemoKey := "11111111-1111-4111-8111-e31000000010"
	m1Out := runIsolatedSorage(t, binCopy, workRoot, sorageEnv,
		"memo", "add", "--project", "alpha",
		"--title", "Real EPIC-028 CLI Memo",
		"--body", "CLI memo body",
		"--idempotency-key", cliMemoKey,
		"--context-ref", podwayRef,
		"--context-ref", taskRef,
		"--context-ref", handleCanary,
		"--json")
	var m1Resp struct {
		OK   bool `json:"ok"`
		Data struct {
			Memo struct {
				ID          string   `json:"id"`
				ContextRefs []string `json:"context_refs"`
			} `json:"memo"`
			Replayed bool `json:"replayed"`
		} `json:"data"`
	}
	if err := json.Unmarshal(m1Out, &m1Resp); err != nil || !m1Resp.OK || m1Resp.Data.Memo.ID == "" {
		t.Fatalf("sorage memo add --context-ref: %s err=%v", m1Out, err)
	}
	cliMemoID := m1Resp.Data.Memo.ID
	if !slices.Equal(m1Resp.Data.Memo.ContextRefs, []string{podwayRef, taskRef, handleCanary}) {
		t.Fatalf("sorage memo add verbatim context_refs=%v", m1Resp.Data.Memo.ContextRefs)
	}
	// D11: Replay same idempotency key with ALTERED --context-ref -> must replay cleanly!
	m1ReplayOut := runIsolatedSorage(t, binCopy, workRoot, sorageEnv,
		"memo", "add", "--project", "alpha",
		"--title", "Real EPIC-028 CLI Memo",
		"--body", "CLI memo body",
		"--idempotency-key", cliMemoKey,
		"--replay-only",
		"--context-ref", "aq:aquarium:task:E31-ALTERED-REF",
		"--json")
	var m1ReplayResp struct {
		OK   bool `json:"ok"`
		Data struct {
			Memo struct {
				ID          string   `json:"id"`
				ContextRefs []string `json:"context_refs"`
			} `json:"memo"`
			Replayed bool `json:"replayed"`
		} `json:"data"`
	}
	if err := json.Unmarshal(m1ReplayOut, &m1ReplayResp); err != nil || !m1ReplayResp.OK ||
		!m1ReplayResp.Data.Replayed || m1ReplayResp.Data.Memo.ID != cliMemoID ||
		!slices.Equal(m1ReplayResp.Data.Memo.ContextRefs, []string{podwayRef, taskRef, handleCanary}) {
		t.Fatalf("D11 memo replay-only with altered refs failed: %s err=%v", m1ReplayOut, err)
	}

	// Start isolated sorage-epic028 daemon over UDS.
	runIsolatedSorage(t, binCopy, workRoot, sorageEnv, "daemon", "start", "--json")

	sockPath, err := serviceclient.SorageSocketPath(sorageHome)
	if err != nil {
		t.Fatalf("SorageSocketPath(%q): %v", sorageHome, err)
	}
	if len(sockPath) > 103 {
		t.Fatalf("socket path exceeds 103B: %d (%s)", len(sockPath), sockPath)
	}
	udsClient := e31NewUDSHTTPClient(sockPath)

	// 1. Verify live /aquarium/v1/describe & /aquarium/v1/operations digests + capabilities:["context_refs"].
	descResp, err := udsClient.Get("http://localhost/aquarium/v1/describe")
	if err != nil {
		t.Fatalf("GET /aquarium/v1/describe: %v", err)
	}
	descRaw, _ := io.ReadAll(descResp.Body)
	_ = descResp.Body.Close()
	if descResp.StatusCode != http.StatusOK {
		t.Fatalf("describe status=%d body=%s", descResp.StatusCode, descRaw)
	}
	var descDoc struct {
		Capabilities []string `json:"capabilities"`
		API          []struct {
			Digest string `json:"digest"`
		} `json:"api"`
	}
	if err := json.Unmarshal(descRaw, &descDoc); err != nil {
		t.Fatalf("parse describe: %v (%s)", err, descRaw)
	}
	if !slices.Contains(descDoc.Capabilities, "context_refs") || !slices.Contains(descDoc.Capabilities, "channels.read") {
		t.Fatalf("describe.capabilities=%v missing context_refs/channels.read", descDoc.Capabilities)
	}
	if len(descDoc.API) == 0 || descDoc.API[0].Digest != e31SorageEPIC028OpenAPIDigest {
		t.Fatalf("describe api digest=%+v want %s", descDoc.API, e31SorageEPIC028OpenAPIDigest)
	}
	opsResp, err := udsClient.Get("http://localhost" + contracts.SorageManifestPath)
	if err != nil {
		t.Fatalf("GET %s: %v", contracts.SorageManifestPath, err)
	}
	opsRaw, _ := io.ReadAll(opsResp.Body)
	_ = opsResp.Body.Close()
	if opsResp.StatusCode != http.StatusOK || contracts.RawDigest(opsRaw) != e31SorageEPIC028ManifestDigest {
		t.Fatalf("operations digest=%s want %s (status=%d)", contracts.RawDigest(opsRaw), e31SorageEPIC028ManifestDigest, opsResp.StatusCode)
	}

	// 2. Direct producer HTTP verification of R1-28/SVC-009:
	// - First confirm UDS client context refuses local_only handoff.import_path (403 FORBIDDEN_ACTOR).
	// - Then exercise JSON POST /api/v1/handoffs/import-path, multipart POST /api/v1/handoffs/upload
	//   (over the isolated daemon's loopback root API before locking state/api-token for Gul),
	//   and UDS JSON/multipart POST /api/v1/memos: explicit request-field context_refs persist,
	//   Aquarium-Context header stays audit-only, >16 explicit refs fail closed with 422, and
	//   raw UDS list+detail return context_refs verbatim (R3-09, including handleCanary).
	{
		// 2a. UDS client context refuses local_only handoff.import_path.
		udsForbiddenBody, _ := json.Marshal(map[string]any{
			"to": "beta", "title": "Should Be Refused On UDS", "body": "x", "senderPath": senderDir,
		})
		udsForbReq, _ := http.NewRequest(http.MethodPost, "http://localhost/api/v1/handoffs/import-path", bytes.NewReader(udsForbiddenBody))
		udsForbReq.Header.Set("Content-Type", "application/json")
		udsForbReq.Header.Set("Aquarium-Actor", "user")
		udsForbResp, err := udsClient.Do(udsForbReq)
		if err != nil {
			t.Fatalf("UDS POST /api/v1/handoffs/import-path: %v", err)
		}
		_, _ = io.ReadAll(udsForbResp.Body)
		_ = udsForbResp.Body.Close()
		if udsForbResp.StatusCode != http.StatusForbidden {
			t.Fatalf("expected 403 FORBIDDEN_ACTOR for local_only import-path on UDS client context, got %d", udsForbResp.StatusCode)
		}

		// Read isolated daemon root token strictly before locking it to 0000 for Gul's UDS lifecycle.
		rawTok, err := os.ReadFile(filepath.Join(sorageHome, "state", "api-token"))
		if err != nil {
			t.Fatalf("read isolated test daemon api-token: %v", err)
		}
		rootToken := strings.TrimSpace(string(rawTok))
		rootBase := fmt.Sprintf("http://127.0.0.1:%d", port)
		rootClient := &http.Client{Timeout: 15 * time.Second}

		// 2b. JSON POST /api/v1/handoffs/import-path with explicit context_refs + Aquarium-Context header.
		jsonReqBody, _ := json.Marshal(map[string]any{
			"as":           "alpha",
			"to":           "beta",
			"title":        "HTTP JSON R1-28 Handoff",
			"body":         "JSON created handoff",
			"senderPath":   senderDir,
			"context_refs": []string{podwayRef, handleCanary},
		})
		req, _ := http.NewRequest(http.MethodPost, rootBase+"/api/v1/handoffs/import-path", bytes.NewReader(jsonReqBody))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+rootToken)
		req.Header.Set("Aquarium-Context", headerOnlyRef)
		resp, err := rootClient.Do(req)
		if err != nil {
			t.Fatalf("POST /api/v1/handoffs/import-path: %v", err)
		}
		raw, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
			t.Fatalf("JSON import-path status=%d body=%s", resp.StatusCode, raw)
		}
		var jsonHResp struct {
			Data struct {
				Handoffs []struct {
					HandoffID string `json:"handoffId"`
				} `json:"handoffs"`
			} `json:"data"`
		}
		if err := json.Unmarshal(raw, &jsonHResp); err != nil || len(jsonHResp.Data.Handoffs) != 1 || jsonHResp.Data.Handoffs[0].HandoffID == "" {
			t.Fatalf("parse JSON import-path response: %s (err=%v)", raw, err)
		}
		jsonHandoffID := jsonHResp.Data.Handoffs[0].HandoffID

		// 2c. Multipart POST /api/v1/handoffs/upload with explicit context_refs + Aquarium-Context header.
		var mpBuf bytes.Buffer
		mw := multipart.NewWriter(&mpBuf)
		_ = mw.WriteField("as", "alpha")
		_ = mw.WriteField("to", "beta")
		_ = mw.WriteField("title", "HTTP Multipart R1-28 Handoff")
		_ = mw.WriteField("body", "Multipart created handoff")
		refsJSON, _ := json.Marshal([]string{taskRef, handleCanary})
		_ = mw.WriteField("context_refs", string(refsJSON))
		_ = mw.Close()
		mpReq, _ := http.NewRequest(http.MethodPost, rootBase+"/api/v1/handoffs/upload", &mpBuf)
		mpReq.Header.Set("Content-Type", mw.FormDataContentType())
		mpReq.Header.Set("Authorization", "Bearer "+rootToken)
		mpReq.Header.Set("Aquarium-Context", headerOnlyRef)
		mpResp, err := rootClient.Do(mpReq)
		if err != nil {
			t.Fatalf("POST /api/v1/handoffs/upload: %v", err)
		}
		mpRaw, _ := io.ReadAll(mpResp.Body)
		_ = mpResp.Body.Close()
		if mpResp.StatusCode != http.StatusCreated && mpResp.StatusCode != http.StatusOK {
			t.Fatalf("multipart upload status=%d body=%s", mpResp.StatusCode, mpRaw)
		}
		var mpHResp struct {
			Data struct {
				Handoffs []struct {
					HandoffID string `json:"handoffId"`
				} `json:"handoffs"`
			} `json:"data"`
		}
		if err := json.Unmarshal(mpRaw, &mpHResp); err != nil || len(mpHResp.Data.Handoffs) != 1 || mpHResp.Data.Handoffs[0].HandoffID == "" {
			t.Fatalf("parse multipart upload response: %s (err=%v)", mpRaw, err)
		}
		mpHandoffID := mpHResp.Data.Handoffs[0].HandoffID

		// Verify persisted refs on both JSON- and multipart-created handoffs via UDS GET:
		// explicit request-field refs persisted, Aquarium-Context header NOT persisted!
		for _, tc := range []struct {
			id      string
			wantRef string
		}{
			{jsonHandoffID, podwayRef},
			{mpHandoffID, taskRef},
		} {
			gReq, _ := http.NewRequest(http.MethodGet, "http://localhost/api/v1/handoffs/"+tc.id+"?asUser=true", nil)
			gReq.Header.Set("Aquarium-Actor", "user")
			gResp, err := udsClient.Do(gReq)
			if err != nil {
				t.Fatalf("GET handoff %s: %v", tc.id, err)
			}
			gRaw, _ := io.ReadAll(gResp.Body)
			_ = gResp.Body.Close()
			if gResp.StatusCode != http.StatusOK ||
				!strings.Contains(string(gRaw), tc.wantRef) ||
				!strings.Contains(string(gRaw), handleCanary) ||
				strings.Contains(string(gRaw), headerOnlyRef) {
				t.Fatalf("R1-28 persisted refs check failed for %s (status=%d): %s", tc.id, gResp.StatusCode, gRaw)
			}
		}

		// 2c2. Positive HTTP JSON & multipart POST /api/v1/memos with explicit context_refs +
		// audit-only Aquarium-Context header (R1-28/SVC-009, M3).
		{
			memoJSONBody, _ := json.Marshal(map[string]any{
				"projectId":    alphaID,
				"title":        "HTTP JSON R1-28 Memo",
				"body":         "JSON created memo with refs",
				"context_refs": []string{podwayRef, handleCanary},
			})
			mjReq, _ := http.NewRequest(http.MethodPost, "http://localhost/api/v1/memos", bytes.NewReader(memoJSONBody))
			mjReq.Header.Set("Content-Type", "application/json")
			mjReq.Header.Set("Aquarium-Actor", "user")
			mjReq.Header.Set("Aquarium-Context", headerOnlyRef)
			mjReq.Header.Set("Idempotency-Key", "99999999-9999-4999-8999-e31000000011")
			mjResp, err := udsClient.Do(mjReq)
			if err != nil {
				t.Fatalf("POST JSON /api/v1/memos: %v", err)
			}
			mjRaw, _ := io.ReadAll(mjResp.Body)
			_ = mjResp.Body.Close()
			if mjResp.StatusCode != http.StatusOK && mjResp.StatusCode != http.StatusCreated {
				t.Fatalf("POST JSON /api/v1/memos status=%d body=%s", mjResp.StatusCode, mjRaw)
			}
			var mjDoc struct {
				Data struct {
					Memo struct {
						ID          string   `json:"id"`
						ContextRefs []string `json:"context_refs"`
					} `json:"memo"`
				} `json:"data"`
			}
			if err := json.Unmarshal(mjRaw, &mjDoc); err != nil || mjDoc.Data.Memo.ID == "" ||
				!slices.Equal(mjDoc.Data.Memo.ContextRefs, []string{podwayRef, handleCanary}) {
				t.Fatalf("R1-28 JSON memo context_refs mismatch (want [%s %s], no header ref): %s err=%v", podwayRef, handleCanary, mjRaw, err)
			}

			// Multipart POST /api/v1/memos carries context_refs inside the meta JSON part.
			var mmBuf bytes.Buffer
			mmw := multipart.NewWriter(&mmBuf)
			metaJSON, _ := json.Marshal(map[string]any{
				"projectId":    alphaID,
				"title":        "HTTP Multipart R1-28 Memo",
				"context_refs": []string{taskRef, handleCanary},
			})
			_ = mmw.WriteField("meta", string(metaJSON))
			_ = mmw.WriteField("body", "Multipart created memo body\n")
			_ = mmw.Close()
			mmReq, _ := http.NewRequest(http.MethodPost, "http://localhost/api/v1/memos", &mmBuf)
			mmReq.Header.Set("Content-Type", mmw.FormDataContentType())
			mmReq.Header.Set("Aquarium-Actor", "user")
			mmReq.Header.Set("Aquarium-Context", headerOnlyRef)
			mmReq.Header.Set("Idempotency-Key", "99999999-9999-4999-8999-e31000000012")
			mmResp, err := udsClient.Do(mmReq)
			if err != nil {
				t.Fatalf("POST multipart /api/v1/memos: %v", err)
			}
			mmRaw, _ := io.ReadAll(mmResp.Body)
			_ = mmResp.Body.Close()
			if mmResp.StatusCode != http.StatusOK && mmResp.StatusCode != http.StatusCreated {
				t.Fatalf("POST multipart /api/v1/memos status=%d body=%s", mmResp.StatusCode, mmRaw)
			}
			var mmDoc struct {
				Data struct {
					Memo struct {
						ID          string   `json:"id"`
						ContextRefs []string `json:"context_refs"`
					} `json:"memo"`
				} `json:"data"`
			}
			if err := json.Unmarshal(mmRaw, &mmDoc); err != nil || mmDoc.Data.Memo.ID == "" ||
				!slices.Equal(mmDoc.Data.Memo.ContextRefs, []string{taskRef, handleCanary}) {
				t.Fatalf("R1-28 multipart memo context_refs mismatch (want [%s %s], no header ref): %s err=%v", taskRef, handleCanary, mmRaw, err)
			}
		}

		// 2d. Fail-closed >16 explicit refs on JSON handoff creation AND UDS memo creation.
		over17 := make([]string, 17)
		for i := range over17 {
			over17[i] = fmt.Sprintf("aq:aquarium:task:E31-SORAGE-%02d", i)
		}
		badHandoffBody, _ := json.Marshal(map[string]any{
			"as": "alpha", "to": "beta", "title": "Should Fail >16", "body": "x", "senderPath": senderDir, "context_refs": over17,
		})
		badHReq, _ := http.NewRequest(http.MethodPost, rootBase+"/api/v1/handoffs/import-path", bytes.NewReader(badHandoffBody))
		badHReq.Header.Set("Content-Type", "application/json")
		badHReq.Header.Set("Authorization", "Bearer "+rootToken)
		badHResp, err := rootClient.Do(badHReq)
		if err != nil {
			t.Fatalf("POST >16 handoff: %v", err)
		}
		badHRaw, _ := io.ReadAll(badHResp.Body)
		_ = badHResp.Body.Close()
		if badHResp.StatusCode != http.StatusUnprocessableEntity {
			t.Fatalf("expected 422 on >16 handoff context_refs, got %d: %s", badHResp.StatusCode, badHRaw)
		}

		badMemoBody, _ := json.Marshal(map[string]any{
			"projectId": alphaID, "title": "Should Fail >16 Memo", "body": "x", "context_refs": over17,
		})
		badMReq, _ := http.NewRequest(http.MethodPost, "http://localhost/api/v1/memos", bytes.NewReader(badMemoBody))
		badMReq.Header.Set("Content-Type", "application/json")
		badMReq.Header.Set("Aquarium-Actor", "user")
		badMReq.Header.Set("Idempotency-Key", "99999999-9999-4999-8999-e31000000099")
		badMResp, err := udsClient.Do(badMReq)
		if err != nil {
			t.Fatalf("POST >16 memo: %v", err)
		}
		badMRaw, _ := io.ReadAll(badMResp.Body)
		_ = badMResp.Body.Close()
		if badMResp.StatusCode != http.StatusUnprocessableEntity {
			t.Fatalf("expected 422 on >16 memo context_refs, got %d: %s", badMResp.StatusCode, badMRaw)
		}

		// 2e. Raw UDS list+detail return context_refs verbatim (R3-09, including handleCanary).
		for _, path := range []string{
			"/api/v1/handoffs?asUser=true&limit=20",
			"/api/v1/handoffs/" + h1ID + "?asUser=true",
			"/api/v1/memos?allProjects=true&limit=20",
			"/api/v1/memos/" + cliMemoID,
		} {
			rReq, _ := http.NewRequest(http.MethodGet, "http://localhost"+path, nil)
			rReq.Header.Set("Aquarium-Actor", "user")
			rResp, err := udsClient.Do(rReq)
			if err != nil {
				t.Fatalf("raw UDS GET %s: %v", path, err)
			}
			rRaw, _ := io.ReadAll(rResp.Body)
			_ = rResp.Body.Close()
			if rResp.StatusCode != http.StatusOK {
				t.Fatalf("raw UDS GET %s status=%d body=%s", path, rResp.StatusCode, rRaw)
			}
			if !strings.Contains(string(rRaw), handleCanary) {
				t.Fatalf("R3-09 expected verbatim handleCanary in raw UDS %s: %s", path, rRaw)
			}
			if strings.Contains(string(rRaw), "Should Fail >16") {
				t.Fatalf(">16 rejected record persisted in %s: %s", path, rRaw)
			}
		}
	}

	// Lock state/api-token to 0000 for Gul's entire UDS lifecycle (REQ-SORAGE-002).
	stateTokenPath := filepath.Join(sorageHome, "state", "api-token")
	lockStateToken := func() {
		t.Helper()
		if err := os.Chmod(stateTokenPath, 0o000); err != nil {
			t.Fatalf("chmod 0000 %s: %v", stateTokenPath, err)
		}
		if _, err := os.ReadFile(stateTokenPath); !errors.Is(err, os.ErrPermission) {
			t.Fatalf("expected permission error reading chmod-0000 %s, got %v", stateTokenPath, err)
		}
	}
	unlockStateToken := func() { _ = os.Chmod(stateTokenPath, 0o600) }
	t.Cleanup(unlockStateToken)
	lockStateToken()

	// Boot authenticated Gul Host registered against sorageHome.
	f := platformConfigured(t, config(t), platformSockets(t), "", func(c *Config) {
		c.CockpitServices = nil
	})
	f.desktop.save(t, sorageRegistrationPB(sorageHome))
	// After E33-T1 re-pins Gul to Sorage EPIC-027 (1ff2e45e..., 71 ops), live
	// sorage-epic028 (5db6253e..., 74 ops) must fail closed as ToolIncompatible / HTTP 409.
	if contracts.SorageContractPin != e31SorageEPIC028OpenAPIDigest {
		platformRow(t, f.desktop.list(t, string(domain.ToolSorage), ""), domain.ToolSorage, domain.ToolIncompatible)
		f.remote.invokeNoPace(t, router.Request{Tool: domain.ToolSorage, Operation: "project.list"}, http.StatusConflict)
		f.desktop.invokeNoPace(t, router.Request{Tool: domain.ToolSorage, Operation: "runtime.identity"}, http.StatusConflict)
		f.remote.invokeNoPace(t, router.Request{Tool: domain.ToolSorage, Operation: "handoff.list"}, http.StatusConflict)
		return
	}
	platformRow(t, f.desktop.list(t, string(domain.ToolSorage), ""), domain.ToolSorage, domain.ToolCompatible)

	// 3. Verify Gul browser DTOs (local AND remote) expose public context_refs on
	// BOTH list and detail while stripping handleCanary via PublicContextRefs!
	for _, br := range []platformBrowser{f.local, f.remote} {
		for _, tc := range []struct {
			op   string
			args router.Arguments
			want []string
		}{
			{"handoff.list", router.Arguments{Query: map[string]string{"limit": "20"}}, []string{podwayRef, channelRef}},
			{"handoff.get", router.Arguments{Params: map[string]string{"id": h1ID}}, []string{podwayRef, channelRef}},
			{"memo.list", router.Arguments{Query: map[string]string{"allProjects": "true", "limit": "20"}}, []string{podwayRef, taskRef}},
			{"memo.get", router.Arguments{Params: map[string]string{"id": cliMemoID}}, []string{podwayRef, taskRef}},
		} {
			raw := br.invokeNoPace(t, router.Request{Tool: domain.ToolSorage, Operation: tc.op, Arguments: tc.args}, http.StatusOK)
			if strings.Contains(string(raw), "e31-sorage-secret-req-77") || strings.Contains(string(raw), "lock-request") {
				t.Fatalf("%s leaked handle canary to browser: %s", tc.op, raw)
			}
			if bytes.Contains(raw, []byte(sorageHome)) || bytes.Contains(raw, []byte(workRoot)) {
				t.Fatalf("%s leaked host path to browser: %s", tc.op, raw)
			}
			for _, w := range tc.want {
				if !strings.Contains(string(raw), w) {
					t.Fatalf("%s missing public context_ref %s: %s", tc.op, w, raw)
				}
			}
		}
	}

	// 4. Full live UDS compatibility checks (runtime.identity, runtime.changes,
	// Watch sorage.changes, pagination, downloads 200/206/416, Handoff mutations,
	// Memo CRUD + replay-only, read-only Channels, Mac-local admin_config,
	// UDS wire proxy audit, and daemon stop -> unavailable -> restart recovery).
	idRaw := f.remote.invokeNoPace(t, router.Request{Tool: domain.ToolSorage, Operation: "runtime.identity"}, http.StatusOK)
	if bytes.Contains(idRaw, []byte(sorageHome)) || bytes.Contains(idRaw, []byte(workRoot)) {
		t.Fatalf("runtime.identity leaked host path: %s", idRaw)
	}
	chRaw := f.remote.invokeNoPace(t, router.Request{Tool: domain.ToolSorage, Operation: "runtime.changes"}, http.StatusOK)
	var chDoc struct {
		Data struct {
			Epoch   string `json:"epoch"`
			Marker  string `json:"marker"`
			Domains struct {
				Handoffs string `json:"handoffs"`
				Memos    string `json:"memos"`
				Channels string `json:"channels"`
			} `json:"domains"`
		} `json:"data"`
	}
	if err := json.Unmarshal(chRaw, &chDoc); err != nil || chDoc.Data.Epoch == "" || chDoc.Data.Marker == "" || chDoc.Data.Domains.Handoffs == "" {
		t.Fatalf("runtime.changes unexpected response: %s (err=%v)", chRaw, err)
	}

	stream := f.remote.openCockpitWatch(t, map[string]any{"tool": "sorage", "focus": "focused"}, 30*time.Second)
	defer stream.close()
	watchFrames := make(chan fanin.Frame, 64)
	go func() {
		defer close(watchFrames)
		for {
			var raw json.RawMessage
			if err := stream.decode.Decode(&raw); err != nil {
				return
			}
			var fr fanin.Frame
			if json.Unmarshal(raw, &fr) == nil {
				watchFrames <- fr
			}
		}
	}()
	waitWatch := func(desc string, match func(fanin.Frame) bool) fanin.Frame {
		t.Helper()
		deadline := time.NewTimer(10 * time.Second)
		defer deadline.Stop()
		tick := time.NewTicker(50 * time.Millisecond)
		defer tick.Stop()
		var seen []fanin.Frame
		for {
			select {
			case fr, ok := <-watchFrames:
				if !ok {
					t.Fatalf("Watch closed before %s (seen=%+v)", desc, seen)
				}
				seen = append(seen, fr)
				if match(fr) {
					return fr
				}
			case <-tick.C:
				f.clock.advance(2 * time.Second)
			case <-deadline.C:
				t.Fatalf("timed out waiting for %s (seen=%+v)", desc, seen)
			}
		}
	}
	type watchChanges struct {
		Epoch   string `json:"epoch"`
		Marker  string `json:"marker"`
		Domains struct {
			Handoffs string `json:"handoffs"`
			Memos    string `json:"memos"`
			Channels string `json:"channels"`
		} `json:"domains"`
	}
	decodeWatchChanges := func(fr fanin.Frame) (watchChanges, bool) {
		raw, err := json.Marshal(fr.Data)
		if err != nil {
			return watchChanges{}, false
		}
		var out watchChanges
		return out, json.Unmarshal(raw, &out) == nil
	}
	snap1 := waitWatch("initial real sorage.changes snapshot", func(fr fanin.Frame) bool {
		return fr.Tool == domain.ToolSorage && fr.Source == SorageChangesDataKey && fr.Type == "snapshot" && len(fr.Data) > 0
	})
	wc1, ok := decodeWatchChanges(snap1)
	if !ok || wc1.Domains.Handoffs == "" {
		t.Fatalf("decode initial real sorage.changes: %+v", snap1.Data)
	}

	// Handoff pagination (string + explicit null cursor), artifact/events metadata, and download (200/206/416).
	page1 := decodeInvokeResult(t, f.remote.invokeNoPace(t, router.Request{
		Tool: domain.ToolSorage, Operation: "handoff.list",
		Arguments: router.Arguments{Query: map[string]string{"limit": "1"}},
	}, http.StatusOK))
	var nextCur string
	if page1.Page == nil || json.Unmarshal(page1.Page.NextCursor, &nextCur) != nil || nextCur == "" {
		t.Fatalf("expected non-null nextCursor on handoff.list page 1: %+v", page1.Page)
	}
	reachedNullHandoffCursor := false
	for steps := 0; steps < 20; steps++ {
		pageNext := decodeInvokeResult(t, f.remote.invokeNoPace(t, router.Request{
			Tool: domain.ToolSorage, Operation: "handoff.list",
			Arguments: router.Arguments{Query: map[string]string{"limit": "1", "cursor": nextCur}},
		}, http.StatusOK))
		if pageNext.Page == nil {
			t.Fatalf("handoff.list page %d missing Page metadata", steps+2)
		}
		if string(pageNext.Page.NextCursor) == "null" {
			reachedNullHandoffCursor = true
			break
		}
		if json.Unmarshal(pageNext.Page.NextCursor, &nextCur) != nil || nextCur == "" {
			t.Fatalf("handoff.list page %d invalid nextCursor: %+v", steps+2, pageNext.Page)
		}
	}
	if !reachedNullHandoffCursor {
		t.Fatalf("expected null nextCursor on final handoff.list page within 20 pages")
	}
	artRaw := f.remote.invokeNoPace(t, router.Request{
		Tool: domain.ToolSorage, Operation: "handoff.artifact",
		Arguments: router.Arguments{Params: map[string]string{"id": h1ID}},
	}, http.StatusOK)
	if bytes.Contains(artRaw, []byte(sorageHome)) || bytes.Contains(artRaw, []byte(workRoot)) || bytes.Contains(artRaw, []byte(`"storageKey"`)) {
		t.Fatalf("handoff.artifact leaked host path or storageKey: %s", artRaw)
	}
	evRaw := f.remote.invokeNoPace(t, router.Request{
		Tool: domain.ToolSorage, Operation: "handoff.events",
		Arguments: router.Arguments{Params: map[string]string{"id": h1ID}},
	}, http.StatusOK)
	if bytes.Contains(evRaw, []byte(sorageHome)) || bytes.Contains(evRaw, []byte(workRoot)) {
		t.Fatalf("handoff.events leaked host path: %s", evRaw)
	}
	dlResp, dlBody := f.remote.downloadResp(t, router.Request{
		Tool: domain.ToolSorage, Operation: "handoff.content",
		Arguments: router.Arguments{Params: map[string]string{"id": h1ID}},
	}, http.StatusOK)
	if len(dlBody) == 0 || !strings.HasPrefix(dlResp.Header.Get("Content-Disposition"), "attachment;") ||
		dlResp.Header.Get("X-Content-Type-Options") != "nosniff" || dlResp.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("download headers=%v body=%q", dlResp.Header, dlBody)
	}
	resp206, part := f.remote.downloadResp(t, router.Request{
		Tool: domain.ToolSorage, Operation: "handoff.content",
		Arguments: router.Arguments{Params: map[string]string{"id": h1ID}, Headers: map[string]string{"Range": "bytes=0-5"}},
	}, http.StatusPartialContent)
	if len(part) != 6 || !strings.HasPrefix(resp206.Header.Get("Content-Range"), "bytes 0-5/") {
		t.Fatalf("206 part=%q range=%q", part, resp206.Header.Get("Content-Range"))
	}
	resp416, _ := f.remote.downloadResp(t, router.Request{
		Tool: domain.ToolSorage, Operation: "handoff.content",
		Arguments: router.Arguments{Params: map[string]string{"id": h1ID}, Headers: map[string]string{"Range": "bytes=99999-100000"}},
	}, http.StatusRequestedRangeNotSatisfiable)
	if !strings.HasPrefix(resp416.Header.Get("Content-Range"), "bytes */") {
		t.Fatalf("416 Content-Range=%q", resp416.Header.Get("Content-Range"))
	}

	// Handoff pin/unpin/accept with mandatory expectedRowVersion + Watch bump.
	readHandoffVersion := func() (int, int) {
		t.Helper()
		raw := f.remote.invokeNoPace(t, router.Request{
			Tool: domain.ToolSorage, Operation: "handoff.get",
			Arguments: router.Arguments{Params: map[string]string{"id": h1ID}},
		}, http.StatusOK)
		var doc struct {
			Data struct {
				Revision   int `json:"revision"`
				RowVersion int `json:"rowVersion"`
			} `json:"data"`
		}
		if err := json.Unmarshal(raw, &doc); err != nil || doc.Data.RowVersion == 0 {
			t.Fatalf("handoff.get=%s err=%v", raw, err)
		}
		return doc.Data.Revision, doc.Data.RowVersion
	}
	// Omitting expectedRowVersion on pin fails closed locally (400).
	f.remote.invoke(t, router.Request{
		Tool: domain.ToolSorage, Operation: "handoff.pin",
		Arguments: router.Arguments{Params: map[string]string{"id": h1ID}},
	}, http.StatusBadRequest)
	_, rv := readHandoffVersion()
	f.remote.invoke(t, router.Request{
		Tool: domain.ToolSorage, Operation: "handoff.pin",
		Arguments: router.Arguments{Params: map[string]string{"id": h1ID}, Body: json.RawMessage(`{"expectedRowVersion":` + strconv.Itoa(rv) + `}`)},
	}, http.StatusOK)
	_, rv = readHandoffVersion()
	f.remote.invoke(t, router.Request{
		Tool: domain.ToolSorage, Operation: "handoff.unpin",
		Arguments: router.Arguments{Params: map[string]string{"id": h1ID}, Body: json.RawMessage(`{"expectedRowVersion":` + strconv.Itoa(rv) + `}`)},
	}, http.StatusOK)
	rev, rv := readHandoffVersion()
	acceptBody, _ := json.Marshal(map[string]any{"expectedRevision": rev, "expectedRowVersion": rv})
	acceptRaw := f.remote.invoke(t, router.Request{
		Tool: domain.ToolSorage, Operation: "handoff.accept",
		Arguments: router.Arguments{Params: map[string]string{"id": h1ID}, Body: acceptBody},
	}, http.StatusOK)
	if !strings.Contains(string(acceptRaw), `"accepted"`) {
		t.Fatalf("handoff.accept=%s", acceptRaw)
	}
	var wcAfterHandoff watchChanges
	waitWatch("real sorage.changes domains.handoffs bump", func(fr fanin.Frame) bool {
		if fr.Tool != domain.ToolSorage || fr.Source != SorageChangesDataKey || len(fr.Data) == 0 {
			return false
		}
		if wc, ok := decodeWatchChanges(fr); ok && wc.Domains.Handoffs != wc1.Domains.Handoffs {
			wcAfterHandoff = wc
			return true
		}
		return false
	})

	// All 5 Memo mutations through Gul router + replay-only + pagination (string & null nextCursor) + Watch bump.
	memoKey := "aaaaaaaa-aaaa-4aaa-8aaa-e31000000001"
	memoAddBody, _ := json.Marshal(map[string]any{
		"projectId": alphaID,
		"title":     "Real EPIC-028 Router Memo",
		"body":      "Created through Gul Cockpit over UDS",
	})
	memoAddRaw := f.remote.invoke(t, router.Request{
		Tool: domain.ToolSorage, Operation: "memo.add", Key: memoKey,
		Arguments: router.Arguments{Body: memoAddBody},
	}, http.StatusOK)
	var memoResp struct {
		Data struct {
			Memo struct {
				ID         string `json:"id"`
				RowVersion int    `json:"rowVersion"`
			} `json:"memo"`
		} `json:"data"`
	}
	if err := json.Unmarshal(memoAddRaw, &memoResp); err != nil || memoResp.Data.Memo.ID == "" {
		t.Fatalf("memo.add=%s err=%v", memoAddRaw, err)
	}
	memoID := memoResp.Data.Memo.ID
	replayRaw := f.remote.invoke(t, router.Request{
		Tool: domain.ToolSorage, Operation: "memo.add", Key: memoKey, Recover: true,
		Arguments: router.Arguments{Body: memoAddBody},
	}, http.StatusOK)
	if !strings.Contains(string(replayRaw), memoID) {
		t.Fatalf("memo.add replay=%s want id %s", replayRaw, memoID)
	}
	waitWatch("real sorage.changes domains.memos bump", func(fr fanin.Frame) bool {
		if fr.Tool != domain.ToolSorage || fr.Source != SorageChangesDataKey || len(fr.Data) == 0 {
			return false
		}
		wc, ok := decodeWatchChanges(fr)
		return ok && wc.Domains.Memos != wcAfterHandoff.Domains.Memos
	})
	mPage1Raw := f.remote.invokeNoPace(t, router.Request{
		Tool: domain.ToolSorage, Operation: "memo.list",
		Arguments: router.Arguments{Query: map[string]string{"allProjects": "true", "limit": "1"}},
	}, http.StatusOK)
	mPage1 := decodeInvokeResult(t, mPage1Raw)
	var memoCur string
	if mPage1.Page == nil || json.Unmarshal(mPage1.Page.NextCursor, &memoCur) != nil || memoCur == "" {
		t.Fatalf("real memo.list page 1 missing nextCursor: page=%+v raw=%s", mPage1.Page, mPage1Raw)
	}
	reachedNullMemoCursor := false
	for steps := 0; steps < 20; steps++ {
		mPageNextRaw := f.remote.invokeNoPace(t, router.Request{
			Tool: domain.ToolSorage, Operation: "memo.list",
			Arguments: router.Arguments{Query: map[string]string{"allProjects": "true", "limit": "1", "cursor": memoCur}},
		}, http.StatusOK)
		mPageNext := decodeInvokeResult(t, mPageNextRaw)
		if mPageNext.Page == nil {
			t.Fatalf("real memo.list page %d missing Page metadata: raw=%s", steps+2, mPageNextRaw)
		}
		if string(mPageNext.Page.NextCursor) == "null" {
			reachedNullMemoCursor = true
			break
		}
		if json.Unmarshal(mPageNext.Page.NextCursor, &memoCur) != nil || memoCur == "" {
			t.Fatalf("real memo.list page %d invalid nextCursor: page=%+v raw=%s", steps+2, mPageNext.Page, mPageNextRaw)
		}
	}
	if !reachedNullMemoCursor {
		t.Fatalf("real memo.list expected null nextCursor within 20 pages")
	}
	mrv := memoResp.Data.Memo.RowVersion
	updBody, _ := json.Marshal(map[string]any{
		"expectedRowVersion": mrv,
		"projectId":          alphaID,
		"title":              "Updated Real EPIC-028 Memo",
		"body":               "Updated body",
	})
	updRaw := f.remote.invoke(t, router.Request{
		Tool: domain.ToolSorage, Operation: "memo.update",
		Key:       "bbbbbbbb-bbbb-4bbb-8bbb-e31000000002",
		Arguments: router.Arguments{Params: map[string]string{"id": memoID}, Body: updBody},
	}, http.StatusOK)
	if err := json.Unmarshal(updRaw, &memoResp); err != nil {
		t.Fatalf("memo.update=%s err=%v", updRaw, err)
	}
	mrv = memoResp.Data.Memo.RowVersion
	for _, step := range []struct {
		op  string
		key string
	}{
		{"memo.done", "cccccccc-cccc-4ccc-8ccc-e31000000001"},
		{"memo.reopen", "cccccccc-cccc-4ccc-8ccc-e31000000002"},
		{"memo.dismiss", "cccccccc-cccc-4ccc-8ccc-e31000000003"},
	} {
		stateBody, _ := json.Marshal(map[string]any{
			"expectedRowVersion": mrv,
			"projectId":          alphaID,
		})
		stRaw := f.remote.invoke(t, router.Request{
			Tool: domain.ToolSorage, Operation: step.op,
			Key:       step.key,
			Arguments: router.Arguments{Params: map[string]string{"id": memoID}, Body: stateBody},
		}, http.StatusOK)
		if err := json.Unmarshal(stRaw, &memoResp); err != nil {
			t.Fatalf("%s=%s err=%v", step.op, stRaw, err)
		}
		mrv = memoResp.Data.Memo.RowVersion
	}

	// Read-only Channels checks (REQ-SORAGE-008): pagination (string & null cursor),
	// state filter, channel.get (roster + counts + nil Page), channel.messages
	// (default all=false on local & remote, all=true, after+limit, kind+from,
	// wait=true -> 400, channel.post -> 403), and live domains.channels Watch bump.
	chPage1Raw := f.remote.invokeNoPace(t, router.Request{
		Tool: domain.ToolSorage, Operation: "channel.list",
		Arguments: router.Arguments{Query: map[string]string{"limit": "1"}},
	}, http.StatusOK)
	if bytes.Contains(chPage1Raw, []byte(sorageHome)) || bytes.Contains(chPage1Raw, []byte(workRoot)) || bytes.Contains(chPage1Raw, []byte(`"bodyPath"`)) {
		t.Fatalf("real channel.list leaked path: %s", chPage1Raw)
	}
	chPage1 := decodeInvokeResult(t, chPage1Raw)
	var chCur string
	if chPage1.Page == nil || json.Unmarshal(chPage1.Page.NextCursor, &chCur) != nil || chCur == "" {
		t.Fatalf("real channel.list page 1 missing nextCursor: page=%+v raw=%s", chPage1.Page, chPage1Raw)
	}
	chPage2Raw := f.remote.invokeNoPace(t, router.Request{
		Tool: domain.ToolSorage, Operation: "channel.list",
		Arguments: router.Arguments{Query: map[string]string{"limit": "1", "cursor": chCur}},
	}, http.StatusOK)
	chPage2 := decodeInvokeResult(t, chPage2Raw)
	if chPage2.Page == nil || string(chPage2.Page.NextCursor) != "null" {
		t.Fatalf("real channel.list page 2 expected null nextCursor: page=%+v raw=%s", chPage2.Page, chPage2Raw)
	}
	chListRaw := f.remote.invokeNoPace(t, router.Request{
		Tool: domain.ToolSorage, Operation: "channel.list",
		Arguments: router.Arguments{Query: map[string]string{"state": "open"}},
	}, http.StatusOK)
	if !strings.Contains(string(chListRaw), `"ops-e31"`) || strings.Contains(string(chListRaw), `"archive-e31"`) {
		t.Fatalf("channel.list state=open mismatch: %s", chListRaw)
	}
	chGetRaw := f.remote.invokeNoPace(t, router.Request{
		Tool: domain.ToolSorage, Operation: "channel.get",
		Arguments: router.Arguments{Params: map[string]string{"channel": "ops-e31"}},
	}, http.StatusOK)
	if bytes.Contains(chGetRaw, []byte(sorageHome)) || bytes.Contains(chGetRaw, []byte(workRoot)) {
		t.Fatalf("channel.get leaked path: %s", chGetRaw)
	}
	if res := decodeInvokeResult(t, chGetRaw); res.Page != nil {
		t.Fatalf("channel.get must have nil Page, got %+v", res.Page)
	}
	if !strings.Contains(string(chGetRaw), `"worker-1"`) || !strings.Contains(string(chGetRaw), `"messageCount":3`) || !strings.Contains(string(chGetRaw), `"unhandledCount":2`) {
		t.Fatalf("channel.get unexpected payload: %s", chGetRaw)
	}
	for _, br := range []platformBrowser{f.local, f.remote} {
		defRaw := br.invokeNoPace(t, router.Request{
			Tool: domain.ToolSorage, Operation: "channel.messages",
			Arguments: router.Arguments{Params: map[string]string{"channel": "ops-e31"}},
		}, http.StatusOK)
		if bytes.Contains(defRaw, []byte(`"bodyPath"`)) || bytes.Contains(defRaw, []byte(sorageHome)) || bytes.Contains(defRaw, []byte(workRoot)) {
			t.Fatalf("channel.messages default leaked bodyPath or host path: %s", defRaw)
		}
		if res := decodeInvokeResult(t, defRaw); res.Page != nil {
			t.Fatalf("channel.messages must have nil Page, got %+v", res.Page)
		}
		if strings.Contains(string(defRaw), `"Handled report message"`) || !strings.Contains(string(defRaw), `"Unhandled question message"`) {
			t.Fatalf("channel.messages default all=false mismatch: %s", defRaw)
		}
	}
	chMsgRaw := f.remote.invokeNoPace(t, router.Request{
		Tool: domain.ToolSorage, Operation: "channel.messages",
		Arguments: router.Arguments{Params: map[string]string{"channel": "ops-e31"}, Query: map[string]string{"all": "true"}},
	}, http.StatusOK)
	if bytes.Contains(chMsgRaw, []byte(`"bodyPath"`)) || !strings.Contains(string(chMsgRaw), `"Handled report message"`) || !strings.Contains(string(chMsgRaw), `"Acked seq 1"`) {
		t.Fatalf("channel.messages all=true mismatch: %s", chMsgRaw)
	}
	afterRaw := f.remote.invokeNoPace(t, router.Request{
		Tool: domain.ToolSorage, Operation: "channel.messages",
		Arguments: router.Arguments{Params: map[string]string{"channel": "ops-e31"}, Query: map[string]string{"all": "true", "after": "2", "limit": "1"}},
	}, http.StatusOK)
	if !strings.Contains(string(afterRaw), `"Unhandled relay message"`) || strings.Contains(string(afterRaw), `"Unhandled question message"`) {
		t.Fatalf("channel.messages after=2 limit=1 mismatch: %s", afterRaw)
	}
	kindFromRaw := f.remote.invokeNoPace(t, router.Request{
		Tool: domain.ToolSorage, Operation: "channel.messages",
		Arguments: router.Arguments{Params: map[string]string{"channel": "ops-e31"}, Query: map[string]string{"all": "true", "kind": "question", "from": "worker-1"}},
	}, http.StatusOK)
	if !strings.Contains(string(kindFromRaw), `"Unhandled question message"`) || strings.Contains(string(kindFromRaw), `"Handled report message"`) {
		t.Fatalf("channel.messages kind/from mismatch: %s", kindFromRaw)
	}
	f.remote.invokeNoPace(t, router.Request{
		Tool: domain.ToolSorage, Operation: "channel.messages",
		Arguments: router.Arguments{Params: map[string]string{"channel": "ops-e31"}, Query: map[string]string{"wait": "true"}},
	}, http.StatusBadRequest)
	f.remote.invoke(t, router.Request{
		Tool: domain.ToolSorage, Operation: "channel.post",
	}, http.StatusForbidden)
	beforeChMarker := chDoc.Data.Domains.Channels
	unlockStateToken()
	runIsolatedSorage(t, binCopy, workRoot, sorageEnv, "channel", "post", "ops-e31", "--from", "worker-1", "--kind", "report", "--body", "Live Watch domains.channels bump", "--json")
	lockStateToken()
	waitWatch("real sorage.changes domains.channels bump", func(fr fanin.Frame) bool {
		if fr.Tool != domain.ToolSorage || fr.Source != SorageChangesDataKey || len(fr.Data) == 0 {
			return false
		}
		wc, ok := decodeWatchChanges(fr)
		return ok && wc.Domains.Channels != "" && wc.Domains.Channels != beforeChMarker
	})

	// Mac-local admin_config (runtime.reload & config.update) vs remote 403.
	f.remote.stepUp(t)
	f.remote.invoke(t, router.Request{Tool: domain.ToolSorage, Operation: "runtime.reload", Confirmed: true}, http.StatusForbidden)
	f.desktop.stepUp(t)
	f.desktop.invoke(t, router.Request{Tool: domain.ToolSorage, Operation: "runtime.reload", Confirmed: true}, http.StatusOK)

	cfgResp, err := udsClient.Get("http://localhost/api/v1/config")
	if err != nil {
		t.Fatalf("GET /api/v1/config: %v", err)
	}
	cfgBody, _ := io.ReadAll(cfgResp.Body)
	_ = cfgResp.Body.Close()
	cfgETag := cfgResp.Header.Get("ETag")
	var cfgDoc struct {
		Data struct {
			Config struct {
				ConfigRevision int `json:"configRevision"`
			} `json:"config"`
		} `json:"data"`
	}
	if err := json.Unmarshal(cfgBody, &cfgDoc); err != nil || cfgETag == "" || cfgDoc.Data.Config.ConfigRevision <= 0 {
		t.Fatalf("parse GET /api/v1/config etag=%q body=%s err=%v", cfgETag, cfgBody, err)
	}
	cfgUpdBody, _ := json.Marshal(map[string]any{
		"key": "gitBackup.largeArtifactWarningBytes", "value": "10485760",
		"expectedRevision": cfgDoc.Data.Config.ConfigRevision,
	})
	f.desktop.invoke(t, router.Request{
		Tool: domain.ToolSorage, Operation: "config.update", Confirmed: true,
		Arguments: router.Arguments{Headers: map[string]string{"If-Match": cfgETag}, Body: cfgUpdBody},
	}, http.StatusOK)

	// Wire-level header audit via local UDS pass-through proxy.
	{
		proxyHome := filepath.Join(workRoot, "p")
		proxyRun := filepath.Join(proxyHome, "run")
		if err := os.MkdirAll(proxyRun, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(proxyRun, 0o700); err != nil {
			t.Fatal(err)
		}
		proxySock := filepath.Join(proxyRun, "daemon.sock")
		rawDaemon, err := os.ReadFile(serviceclient.SorageDaemonRecordPath(sorageHome))
		if err != nil {
			t.Fatal(err)
		}
		var realRec serviceclient.SorageDaemonRecord
		if err := json.Unmarshal(rawDaemon, &realRec); err != nil {
			t.Fatal(err)
		}
		realRec.SocketPath = proxySock
		proxyDaemonRaw, _ := json.Marshal(realRec)
		if err := os.WriteFile(filepath.Join(proxyRun, "daemon.json"), proxyDaemonRaw, 0o600); err != nil {
			t.Fatal(err)
		}
		proxyLn, err := net.Listen("unix", proxySock)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(proxySock, 0o600); err != nil {
			_ = proxyLn.Close()
			t.Fatal(err)
		}
		type wireRec struct {
			method, path string
			headers      http.Header
		}
		var recMu sync.Mutex
		var wireCalls []wireRec
		targetURL, _ := url.Parse("http://localhost")
		rp := httputil.NewSingleHostReverseProxy(targetURL)
		rp.Transport = udsClient.Transport
		proxySrv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			recMu.Lock()
			wireCalls = append(wireCalls, wireRec{method: r.Method, path: r.URL.Path, headers: r.Header.Clone()})
			recMu.Unlock()
			rp.ServeHTTP(w, r)
		})}
		go func() { _ = proxySrv.Serve(proxyLn) }()
		defer func() {
			_ = proxySrv.Close()
			_ = proxyLn.Close()
		}()

		pf := platformConfigured(t, config(t), platformSockets(t), "", func(c *Config) {
			c.CockpitServices = nil
		})
		pf.desktop.save(t, sorageRegistrationPB(proxyHome))
		platformRow(t, pf.desktop.list(t, string(domain.ToolSorage), ""), domain.ToolSorage, domain.ToolCompatible)
		pf.remote.invokeNoPace(t, router.Request{Tool: domain.ToolSorage, Operation: "handoff.list"}, http.StatusOK)
		pf.remote.invokeNoPace(t, router.Request{Tool: domain.ToolSorage, Operation: "memo.list", Arguments: router.Arguments{Query: map[string]string{"allProjects": "true"}}}, http.StatusOK)
		pf.remote.invokeNoPace(t, router.Request{Tool: domain.ToolSorage, Operation: "channel.list"}, http.StatusOK)
		pf.remote.invokeNoPace(t, router.Request{
			Tool: domain.ToolSorage, Operation: "channel.get",
			Arguments: router.Arguments{Params: map[string]string{"channel": "ops-e31"}},
		}, http.StatusOK)
		pf.remote.invokeNoPace(t, router.Request{
			Tool: domain.ToolSorage, Operation: "channel.messages",
			Arguments: router.Arguments{Params: map[string]string{"channel": "ops-e31"}},
		}, http.StatusOK)
		pf.remote.downloadResp(t, router.Request{
			Tool: domain.ToolSorage, Operation: "handoff.content",
			Arguments: router.Arguments{Params: map[string]string{"id": h1ID}},
		}, http.StatusOK)
		pStream := pf.remote.openCockpitWatch(t, map[string]any{"tool": "sorage", "focus": "focused"}, 15*time.Second)
		pDone := make(chan struct{})
		go func() {
			defer close(pDone)
			for {
				var raw json.RawMessage
				if err := pStream.decode.Decode(&raw); err != nil {
					return
				}
				var fr fanin.Frame
				if json.Unmarshal(raw, &fr) == nil && fr.Tool == domain.ToolSorage && fr.Source == SorageChangesDataKey && fr.Type == "snapshot" && len(fr.Data) > 0 {
					return
				}
			}
		}()
		select {
		case <-pDone:
		case <-time.After(10 * time.Second):
			t.Fatal("timed out waiting for real sorage.changes snapshot via UDS wire recorder")
		}
		pStream.close()

		recMu.Lock()
		recorded := append([]wireRec(nil), wireCalls...)
		recMu.Unlock()
		if len(recorded) == 0 {
			t.Fatal("expected wire calls through UDS proxy")
		}
		seenPaths := map[string]bool{}
		for _, call := range recorded {
			seenPaths[call.path] = true
			if auth := call.headers.Get("Authorization"); auth != "" {
				t.Fatalf("wire call %s %s sent unexpected Authorization: %q", call.method, call.path, auth)
			}
			if actor := call.headers.Get("Aquarium-Actor"); actor != "user" {
				t.Fatalf("wire call %s %s Aquarium-Actor=%q want user", call.method, call.path, actor)
			}
			if via := call.headers.Get("Aquarium-Actor-Via"); via != "gul" {
				t.Fatalf("wire call %s %s Aquarium-Actor-Via=%q want gul", call.method, call.path, via)
			}
			if client := call.headers.Get("Aquarium-Client"); client == "" {
				t.Fatalf("wire call %s %s missing Aquarium-Client", call.method, call.path)
			}
		}
		for _, wantPath := range []string{
			"/aquarium/v1/describe",
			contracts.SorageManifestPath,
			"/api/v1/changes",
			"/api/v1/handoffs",
			"/api/v1/memos",
			"/api/v1/handoffs/" + h1ID + "/artifact/content",
			"/api/v1/channels",
			"/api/v1/channels/ops-e31",
			"/api/v1/channels/ops-e31/messages",
		} {
			if !seenPaths[wantPath] {
				t.Fatalf("wire recorder missed %s; saw %v", wantPath, seenPaths)
			}
		}
	}

	// Stop daemon -> unavailable (502); restart -> compatible (200).
	unlockStateToken()
	stopDaemon()
	platformRow(t, f.desktop.list(t, string(domain.ToolSorage), ""), domain.ToolSorage, domain.ToolUnavailable)
	f.remote.invokeNoPace(t, router.Request{Tool: domain.ToolSorage, Operation: "project.list"}, http.StatusBadGateway)

	runIsolatedSorage(t, binCopy, workRoot, sorageEnv, "daemon", "start", "--json")
	lockStateToken()
	platformRow(t, f.desktop.list(t, string(domain.ToolSorage), ""), domain.ToolSorage, domain.ToolCompatible)
	f.remote.invokeNoPace(t, router.Request{Tool: domain.ToolSorage, Operation: "project.list"}, http.StatusOK)
}

func TestCockpitE31CrossToolLiveLinks(t *testing.T) {
	gaoriBin := e31GaoriPin.Require(t)
	workRoot, sorageBin, sorageHome, _, _, sorageEnv, _ := prepareIsolatedSorageBinary(
		t, e31SorageBinEnv, e31SorageSHA, "e31-x-*",
	)
	_, gaoriEnv := e31IsolatedGaoriEnv(t)

	// Setup Sorage projects + open Channel.
	senderDir := filepath.Join(workRoot, "ws", "alpha")
	recipientDir := filepath.Join(workRoot, "ws", "beta")
	for _, dir := range []string{senderDir, recipientDir} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	port := freeLoopbackPort(t)
	runIsolatedSorage(t, sorageBin, workRoot, sorageEnv, "init", "--non-interactive", "--port", strconv.Itoa(port), "--json")
	runIsolatedSorage(t, sorageBin, workRoot, sorageEnv, "project", "add", "--name", "Alpha", "--slug", "alpha", "--dir", senderDir, "--json")
	runIsolatedSorage(t, sorageBin, workRoot, sorageEnv, "project", "add", "--name", "Beta", "--slug", "beta", "--dir", recipientDir, "--json")
	chOut := runIsolatedSorage(t, sorageBin, workRoot, sorageEnv, "channel", "create", "cross-e31", "--title", "Cross E31 Channel", "--main", "lead", "--json")
	var chResp struct {
		Data struct {
			Channel struct {
				ID string `json:"id"`
			} `json:"channel"`
		} `json:"data"`
	}
	if err := json.Unmarshal(chOut, &chResp); err != nil || chResp.Data.Channel.ID == "" {
		t.Fatalf("channel create: %s err=%v", chOut, err)
	}
	channelUUID := chResp.Data.Channel.ID
	channelRef := "aq:sorage:channel:" + channelUUID

	// Setup Gul Host with isolated Git repo + Gaori CTXRF + Sorage EPIC-028.
	f := platformConfigured(t, config(t), platformSockets(t), "", func(c *Config) {
		c.CockpitServices = nil
	})
	repo := filepath.Join(f.root, "Workspace")
	platformFixtureGit(t, repo, gaoriEnv["HOME"], "commit", "-q", "--allow-empty", "-m", "E31 cross-tool correlation")
	checks.WriteTester(t, repo, `version: 2
commands:
  unit:
    command: ["/bin/echo", "cross-ok"]
    tags: [unit]
    parser: generic
    timeout_sec: 30
`)
	wsID := f.register(t, ".")
	gReg := checks.Registration(gaoriBin, gaoriEnv["HOME"])
	gReg.CLI.Environment = gaoriEnv
	savePlatformCLIRegistration(t, f, gReg, wsID)
	platformRow(t, f.remote.list(t, "gaori", wsID), domain.ToolGaori, domain.ToolCompatible)

	inv := podwayJSON[router.Worktrees](t, f.remote.request(t, "/gul.v2.Cockpit/ListWorktrees",
		map[string]string{"tool": "gaori", "workspace": wsID}, http.StatusOK, nil))
	wtRef := string(inv.CurrentWorktreeRef)
	repoRef := string(inv.RepoRef)
	if wtRef == "" || repoRef == "" {
		t.Fatalf("missing anchors: %+v", inv)
	}

	sharedRef := "aq:dolgorae:session:33333333-3333-4333-8333-e31000000001"
	taskRef := "aq:aquarium:task:E31-T1"
	handleCanary := "aq:haepari:lock-request:e31-cross-secret-88"

	// 1. Seed live Gaori CTXRF run carrying sharedRef, taskRef, repoRef, and handleCanary.
	gOut, err := checks.Command(t, gaoriEnv, gaoriBin, "run", "unit",
		"--context-ref", sharedRef,
		"--context-ref", taskRef,
		"--context-ref", repoRef,
		"--context-ref", handleCanary,
		"--json", "--repo", repo).Output()
	if err != nil {
		t.Fatalf("gaori run failed: %v\n%s", err, gOut)
	}
	gDoc := podwayJSON[map[string]any](t, gOut)
	sumRel, _ := gDoc["summary_json"].(string)
	gaoriNativeID := filepath.Base(filepath.Dir(sumRel))
	if sumRel == "" || gaoriNativeID == "" {
		t.Fatalf("missing summary_json in gaori run output: %s", gOut)
	}
	gaoriRunRef := "aq:gaori:run:" + gaoriNativeID

	// 2. Seed live Sorage Handoff (referencing sharedRef, gaoriRunRef, channelRef,
	// repoRef, wtRef for worktree disambiguation of Gaori run, and handleCanary)
	// and live Sorage Memo (referencing sharedRef, taskRef, repoRef, handleCanary).
	hOut := runIsolatedSorage(t, sorageBin, senderDir, sorageEnv,
		"send", "--to", "beta", "--title", "Cross-Link Live Handoff",
		"--body", "Links to Gaori run and Channel",
		"--context-ref", sharedRef,
		"--context-ref", gaoriRunRef,
		"--context-ref", channelRef,
		"--context-ref", repoRef,
		"--context-ref", wtRef,
		"--context-ref", handleCanary,
		"--json")
	var hResp struct {
		Data struct {
			Handoffs []struct {
				HandoffID string `json:"handoffId"`
			} `json:"handoffs"`
		} `json:"data"`
	}
	if err := json.Unmarshal(hOut, &hResp); err != nil || len(hResp.Data.Handoffs) != 1 || hResp.Data.Handoffs[0].HandoffID == "" {
		t.Fatalf("sorage send: %s err=%v", hOut, err)
	}
	handoffID := hResp.Data.Handoffs[0].HandoffID

	mOut := runIsolatedSorage(t, sorageBin, workRoot, sorageEnv,
		"memo", "add", "--project", "alpha",
		"--title", "Cross-Link Live Memo",
		"--body", "Links to shared session and task",
		"--context-ref", sharedRef,
		"--context-ref", taskRef,
		"--context-ref", repoRef,
		"--context-ref", handleCanary,
		"--json")
	var mResp struct {
		Data struct {
			Memo struct {
				ID string `json:"id"`
			} `json:"memo"`
		} `json:"data"`
	}
	if err := json.Unmarshal(mOut, &mResp); err != nil || mResp.Data.Memo.ID == "" {
		t.Fatalf("sorage memo add: %s err=%v", mOut, err)
	}
	memoID := mResp.Data.Memo.ID

	// Start Sorage daemon and register it in Gul.
	runIsolatedSorage(t, sorageBin, workRoot, sorageEnv, "daemon", "start", "--json")
	f.desktop.save(t, sorageRegistrationPB(sorageHome))
	if contracts.SorageContractPin != e31SorageEPIC028OpenAPIDigest {
		// Post-E33 EPIC-027 (71-op) contract re-pin: historical EPIC-028 (74-op) fails closed cleanly.
		platformRow(t, f.desktop.list(t, string(domain.ToolSorage), ""), domain.ToolSorage, domain.ToolIncompatible)
		f.remote.invokeNoPace(t, router.Request{Tool: domain.ToolSorage, Operation: "channel.list"}, http.StatusConflict)
		t.Skipf("post-E33 Sorage EPIC-027 (71-op) pin %s superseded historical EPIC-028 (74-op) cross-link pin %s; verified fail-closed ToolIncompatible / HTTP 409",
			contracts.SorageContractPin, e31SorageEPIC028OpenAPIDigest)
	}
	platformRow(t, f.desktop.list(t, string(domain.ToolSorage), ""), domain.ToolSorage, domain.ToolCompatible)

	// Passively index Channels via channel.list so target-only channelRef resolves.
	f.remote.invokeNoPace(t, router.Request{Tool: domain.ToolSorage, Operation: "channel.list"}, http.StatusOK)

	// 3. Cold selection #1 on sharedRef (remote) -> resolves live Gaori run + live Sorage Handoff.
	// Selection #2 brings live Sorage Memo into Graph too (respecting <=1 Sorage read per selection).
	checkNoHandleLeak := func(label string, raw []byte) {
		t.Helper()
		if strings.Contains(string(raw), "e31-cross-secret-88") || strings.Contains(string(raw), "lock-request") {
			t.Fatalf("%s leaked handle canary: %s", label, raw)
		}
	}
	raw1 := f.remote.request(t, cockpitCorrelationPath, api.CorrelationRequest{
		WorkspaceID: wsID, WorktreeRef: wtRef, ActiveTool: domain.ToolDolgorae, TargetRef: sharedRef,
	}, http.StatusOK, nil)
	checkNoHandleLeak("sharedRef#1", raw1)

	raw2 := f.remote.request(t, cockpitCorrelationPath, api.CorrelationRequest{
		WorkspaceID: wsID, WorktreeRef: wtRef, ActiveTool: domain.ToolDolgorae, TargetRef: sharedRef,
	}, http.StatusOK, nil)
	checkNoHandleLeak("sharedRef#2", raw2)
	var sharedResp api.CorrelationLinksResponse
	if err := json.Unmarshal(raw2, &sharedResp); err != nil {
		t.Fatal(err)
	}
	var sawGaori, sawHandoff, sawMemo bool
	for _, link := range sharedResp.Links {
		if link.Status != correlation.StatusResolved {
			continue
		}
		if link.Tool == domain.ToolGaori && link.RecordID == gaoriNativeID {
			sawGaori = true
		}
		if link.Tool == domain.ToolSorage && link.Kind == "handoff" && link.RecordID == handoffID {
			sawHandoff = true
		}
		if link.Tool == domain.ToolSorage && link.Kind == "memo" && link.RecordID == memoID {
			sawMemo = true
		}
	}
	if !sawGaori || !sawHandoff || !sawMemo {
		t.Fatalf("sharedRef cross-links incomplete (gaori=%t handoff=%t memo=%t): %s", sawGaori, sawHandoff, sawMemo, raw2)
	}

	// 4. Handoff selection -> resolves outgoing live Gaori run AND target-only Sorage Channel!
	for _, br := range []platformBrowser{f.local, f.remote} {
		hCorrRaw := br.request(t, cockpitCorrelationPath, api.CorrelationRequest{
			WorkspaceID: wsID, WorktreeRef: wtRef, ActiveTool: domain.ToolSorage,
			Tool: domain.ToolSorage, Kind: "handoff", RecordID: handoffID,
		}, http.StatusOK, nil)
		checkNoHandleLeak("handoff-selection", hCorrRaw)
		var hCorr api.CorrelationLinksResponse
		if err := json.Unmarshal(hCorrRaw, &hCorr); err != nil {
			t.Fatal(err)
		}
		var outGaori, outChannel bool
		for _, link := range hCorr.Links {
			if link.Status != correlation.StatusResolved {
				continue
			}
			if link.Tool == domain.ToolGaori && link.RecordID == gaoriNativeID {
				outGaori = true
			}
			if link.Tool == domain.ToolSorage && link.Kind == "channel" && link.RecordID == channelUUID && link.TargetOnly {
				outChannel = true
			}
		}
		if !outGaori || !outChannel {
			t.Fatalf("Handoff outgoing links missing Gaori (%t) or target-only Channel (%t): %s", outGaori, outChannel, hCorrRaw)
		}
	}

	// 5. Gaori run selection (local & remote) -> resolves incoming live Sorage Handoff referencing gaoriRunRef!
	for _, br := range []platformBrowser{f.local, f.remote} {
		gCorrRaw := br.request(t, cockpitCorrelationPath, api.CorrelationRequest{
			WorkspaceID: wsID, WorktreeRef: wtRef, ActiveTool: domain.ToolGaori,
			Tool: domain.ToolGaori, Kind: "run", RecordID: gaoriNativeID,
		}, http.StatusOK, nil)
		checkNoHandleLeak("gaori-selection", gCorrRaw)
		var gCorr api.CorrelationLinksResponse
		if err := json.Unmarshal(gCorrRaw, &gCorr); err != nil {
			t.Fatal(err)
		}
		var incHandoff bool
		for _, link := range gCorr.Links {
			if link.Status == correlation.StatusResolved && link.Direction == correlation.DirectionIncoming &&
				link.Tool == domain.ToolSorage && link.Kind == "handoff" && link.RecordID == handoffID {
				incHandoff = true
			}
		}
		if !incHandoff {
			t.Fatalf("Gaori run missing incoming Sorage Handoff link: %s", gCorrRaw)
		}

		// 6. Task anchor selection (local & remote) -> resolves both live Gaori run and live Sorage Memo!
		taskCorrRaw := br.request(t, cockpitCorrelationPath, api.CorrelationRequest{
			WorkspaceID: wsID, WorktreeRef: wtRef, TargetRef: taskRef, IsAnchor: true,
		}, http.StatusOK, nil)
		checkNoHandleLeak("task-anchor", taskCorrRaw)
		var taskCorr api.CorrelationLinksResponse
		if err := json.Unmarshal(taskCorrRaw, &taskCorr); err != nil {
			t.Fatal(err)
		}
		var anchorGaori, anchorMemo bool
		for _, link := range taskCorr.Links {
			if link.Status != correlation.StatusResolved {
				continue
			}
			if link.Tool == domain.ToolGaori && link.RecordID == gaoriNativeID {
				anchorGaori = true
			}
			if link.Tool == domain.ToolSorage && link.Kind == "memo" && link.RecordID == memoID {
				anchorMemo = true
			}
		}
		if !anchorGaori || !anchorMemo {
			t.Fatalf("task anchor missing Gaori (%t) or Memo (%t): %s", anchorGaori, anchorMemo, taskCorrRaw)
		}
	}
}
