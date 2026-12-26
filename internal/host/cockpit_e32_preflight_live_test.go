//go:build unix

package host

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/google/uuid"
	pb "github.com/rootkernel/gul/api/generated/go/gul/v2"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	"github.com/rootkernel/gul/internal/delivery/api"
	"github.com/rootkernel/gul/internal/domain"
)

const (
	e32PreflightEnv         = "GUL_E32_PARITY_PREFLIGHT"
	e32HaeryongBinEnv       = "GUL_E32_HAERYONG_BIN"
	e32SorageBinEnv         = "GUL_E32_SORAGE_BIN"
	e32EvidenceOutEnv       = "GUL_E32_EVIDENCE_OUT"
	e32SorageBinaryPin      = "sha256:" + e31SorageSHA
	e32SorageOpenAPIDigest  = "sha256:5db6253e93072bdc52ac40e9aabd0b8311b8a02a40d36a52bb792a1670ef940c"
	e32SorageManifestDigest = "sha256:81cd77c5fb7f7ee951e402bdc811617f009991447720c54148b55df979e84922"
)

type e32GitMeta struct {
	SubjectCommit        string `json:"subject_commit"`
	WorkingTreeDirty     bool   `json:"working_tree_dirty"`
	StagedChangesPresent bool   `json:"staged_changes_present"`
}

func e32GitProvenance(t *testing.T) e32GitMeta {
	t.Helper()
	runGit := func(args ...string) (string, error) {
		cmd := exec.CommandContext(t.Context(), "git", args...)
		out, err := cmd.CombinedOutput()
		return strings.TrimSpace(string(out)), err
	}
	head, err := runGit("rev-parse", "HEAD")
	if err != nil || len(head) != 40 {
		t.Fatalf("git rev-parse HEAD failed: %v (%q)", err, head)
	}
	porcelain, err := runGit("status", "--porcelain")
	if err != nil {
		t.Fatalf("git status --porcelain failed: %v", err)
	}
	_, stagedErr := runGit("diff", "--cached", "--quiet")
	return e32GitMeta{
		SubjectCommit:        head,
		WorkingTreeDirty:     porcelain != "",
		StagedChangesPresent: stagedErr != nil,
	}
}

func e32MeasureCleanup(pid int, sockets []string, root string) map[string]any {
	liveProcs := 0
	if pid > 1 && syscall.Kill(pid, 0) == nil {
		liveProcs++
	}
	socketsRemaining := 0
	for _, s := range sockets {
		if _, err := os.Stat(s); !os.IsNotExist(err) {
			socketsRemaining++
		}
	}
	tempDirsRemaining := 0
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		tempDirsRemaining++
	}
	return map[string]any{
		"live_child_processes": liveProcs,
		"sockets_remaining":    socketsRemaining,
		"temp_dirs_remaining":  tempDirsRemaining,
	}
}

type e32UDSAuditCall struct {
	Method string
	Path   string
	Query  string
	Header http.Header
}

type e32UDSAuditProxy struct {
	mu    sync.Mutex
	calls []e32UDSAuditCall
	stop  func()
}

func startE32UDSAuditProxy(t *testing.T, proxySock, targetSock string) *e32UDSAuditProxy {
	t.Helper()
	_ = os.Remove(proxySock)
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: proxySock, Net: "unix"})
	if err != nil {
		t.Fatalf("listen UDS audit proxy %s: %v", proxySock, err)
	}
	if err := os.Chmod(proxySock, 0o600); err != nil {
		_ = ln.Close()
		t.Fatalf("chmod UDS audit proxy %s: %v", proxySock, err)
	}
	p := &e32UDSAuditProxy{}
	upstreamURL, _ := url.Parse("http://localhost")
	rp := httputil.NewSingleHostReverseProxy(upstreamURL)
	rp.Transport = &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", targetSock)
		},
	}
	srv := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p.mu.Lock()
			p.calls = append(p.calls, e32UDSAuditCall{
				Method: r.Method,
				Path:   r.URL.Path,
				Query:  r.URL.RawQuery,
				Header: r.Header.Clone(),
			})
			p.mu.Unlock()
			rp.ServeHTTP(w, r)
		}),
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = srv.Serve(ln)
	}()
	var stopped atomic.Bool
	p.stop = func() {
		if stopped.Swap(true) {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
		_ = ln.Close()
		<-done
		_ = os.Remove(proxySock)
	}
	t.Cleanup(p.stop)
	return p
}

func (p *e32UDSAuditProxy) count() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.calls)
}

func (p *e32UDSAuditProxy) snapshot() []e32UDSAuditCall {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]e32UDSAuditCall, len(p.calls))
	copy(out, p.calls)
	return out
}

func resolveE32ProducerBin(t *testing.T, envName, relPath, wantPin string) string {
	t.Helper()
	bin := os.Getenv(envName)
	if bin == "" {
		dir, err := os.Getwd()
		if err != nil {
			t.Fatal(err)
		}
		for range 8 {
			cand := filepath.Join(dir, ".producer-packets", relPath)
			if st, serr := os.Stat(cand); serr == nil && st.Mode().IsRegular() {
				bin = cand
				break
			}
			parent := filepath.Dir(dir)
			if parent == dir {
				break
			}
			dir = parent
		}
	}
	if bin == "" {
		t.Fatalf("missing %s and unable to locate .producer-packets/%s", envName, relPath)
	}
	raw, err := os.ReadFile(bin)
	if err != nil {
		t.Fatalf("read producer binary %s: %v", bin, err)
	}
	if got := contracts.RawDigest(raw); got != wantPin {
		t.Fatalf("producer binary %s digest = %s, want %s", filepath.Base(bin), got, wantPin)
	}
	return bin
}

type e32SubItemResult struct {
	ID        string `json:"id"`
	Status    string `json:"status"`
	ScopeNote string `json:"scope_note,omitempty"`
	Evidence  string `json:"evidence"`
}

type e32CategoryResult struct {
	ID       string             `json:"id"`
	Title    string             `json:"title"`
	Verdict  string             `json:"verdict"`
	SubItems []e32SubItemResult `json:"sub_items"`
	Checks   []string           `json:"checks"`
}

func e32ComputeCategoryVerdict(items []e32SubItemResult) string {
	if len(items) == 0 {
		return "Indeterminate"
	}
	hasIndeterminate := false
	for _, it := range items {
		switch it.Status {
		case "Fail":
			return "Fail"
		case "Indeterminate":
			hasIndeterminate = true
		case "Pass":
		default:
			return "Indeterminate"
		}
	}
	if hasIndeterminate {
		return "Indeterminate"
	}
	return "Pass"
}

func e32MakeCategory(id, title string, items []e32SubItemResult) e32CategoryResult {
	checks := make([]string, 0, len(items))
	for _, it := range items {
		label := fmt.Sprintf("%s=%s: %s", it.ID, it.Status, it.Evidence)
		checks = append(checks, label)
	}
	return e32CategoryResult{
		ID:       id,
		Title:    title,
		Verdict:  e32ComputeCategoryVerdict(items),
		SubItems: items,
		Checks:   checks,
	}
}

type e32HaeryongPreflightReport struct {
	Schema                  string              `json:"schema"`
	WorkUnit                string              `json:"work_unit"`
	Initiative              string              `json:"initiative"`
	HandoffStatus           string              `json:"handoff_status"`
	Git                     e32GitMeta          `json:"git"`
	Producer                map[string]any      `json:"producer"`
	VerdictCounts           map[string]int      `json:"verdict_counts"`
	Categories              []e32CategoryResult `json:"categories"`
	SecurityAudit           map[string]any      `json:"security_audit"`
	UnverifiedDisclosures   map[string]string   `json:"unverified_disclosures"`
	Cleanup                 map[string]any      `json:"cleanup"`
	ProtectedTreesUntouched bool                `json:"protected_trees_untouched"`
	ReadinessStatement      string              `json:"readiness_statement"`
}

type e32SoragePreflightReport struct {
	Schema                  string              `json:"schema"`
	WorkUnit                string              `json:"work_unit"`
	Initiative              string              `json:"initiative"`
	HandoffStatus           string              `json:"handoff_status"`
	Git                     e32GitMeta          `json:"git"`
	Producer                map[string]any      `json:"producer"`
	Item14Disposition       string              `json:"item_14_disposition"`
	VerdictCounts           map[string]int      `json:"verdict_counts"`
	Journeys                []e32CategoryResult `json:"journeys"`
	SecurityAudit           map[string]any      `json:"security_audit"`
	UnverifiedDisclosures   map[string]string   `json:"unverified_disclosures"`
	Cleanup                 map[string]any      `json:"cleanup"`
	ProtectedTreesUntouched bool                `json:"protected_trees_untouched"`
	ReadinessStatement      string              `json:"readiness_statement"`
}

func e32CountVerdicts(items []e32CategoryResult) map[string]int {
	counts := map[string]int{"Pass": 0, "Fail": 0, "Indeterminate": 0}
	for _, item := range items {
		counts[item.Verdict]++
	}
	return counts
}

// TestCockpitE32ParityPreflight runs opt-in real isolated-home parity
// preflights against Haeryong Gate K8 (haeryong-epic012) and Sorage EPIC-028
// (sorage-epic028) through Gul's real Host/BrowserBoundary/Router stack and
// optionally emits bounded redacted promoted evidence under GUL_E32_EVIDENCE_OUT.
func TestCockpitE32ParityPreflight(t *testing.T) {
	if os.Getenv(e32PreflightEnv) != "1" {
		t.Skipf("set %s=1 to run isolated Haeryong Gate K8 & Sorage EPIC-028 parity preflights", e32PreflightEnv)
	}

	gitMeta := e32GitProvenance(t)
	haeryongBin := resolveE32ProducerBin(t, e32HaeryongBinEnv, filepath.Join("init08-bins", "haeryong-epic012", "haeryong"), haeryongK8BinaryPin)
	sorageBin := resolveE32ProducerBin(t, e32SorageBinEnv, filepath.Join("init07-bins", "sorage-epic028", "sorage"), e32SorageBinaryPin)

	realHome := e30RealHomeDir(t)
	protectedPaths := []struct{ label, path string }{
		{"dolgorae", filepath.Join(realHome, ".dolgorae")},
		{"sorage", filepath.Join(realHome, ".sorage")},
		{"gul_app_support", filepath.Join(realHome, "Library", "Application Support", "Gul")},
		{"haeryong_origin_state", filepath.Join(realHome, "Library", "Application Support", "Haeryong", "origin-state")},
		{"haeryong_clients", filepath.Join(realHome, "Library", "Application Support", "Haeryong", "clients")},
	}
	beforeSnaps := make([]e30TreeSnapshot, len(protectedPaths))
	for i, pt := range protectedPaths {
		beforeSnaps[i] = e30SnapshotTree(t, pt.label, pt.path)
	}
	checkProtectedTrees := func() bool {
		allClean := true
		for i, pt := range protectedPaths {
			after := e30SnapshotTree(t, pt.label, pt.path)
			if !reflect.DeepEqual(beforeSnaps[i], after) {
				t.Errorf("protected host tree %s mutated during E32 preflight", pt.label)
				allClean = false
			}
		}
		return allClean
	}
	t.Cleanup(func() { _ = checkProtectedTrees() })

	var redactedLogs []string
	logLine := func(format string, args ...any) {
		line := fmt.Sprintf(format, args...)
		redactedLogs = append(redactedLogs, line)
		t.Log(line)
	}

	// --- Part A: Haeryong EPIC-015 Parity Preflight (Gate K8 haeryong-epic012) ---
	hrCats, hrAudit, hrRoot, hrStop, hrMeasure := runE32HaeryongPreflight(t, haeryongBin, logLine)
	hrStop()
	if err := os.RemoveAll(hrRoot); err != nil {
		t.Fatalf("cleanup haeryong scratch root: %v", err)
	}
	hrCleanup := hrMeasure()
	if hrCleanup["live_child_processes"] != 0 || hrCleanup["sockets_remaining"] != 0 || hrCleanup["temp_dirs_remaining"] != 0 {
		t.Fatalf("haeryong cleanup left non-zero residue: %+v", hrCleanup)
	}
	logLine("[haeryong] isolated daemon stopped and scratch root removed (measured %v/%v/%v residue)",
		hrCleanup["live_child_processes"], hrCleanup["sockets_remaining"], hrCleanup["temp_dirs_remaining"])

	// --- Part B: Sorage EPIC-027 Parity Preflight (sorage-epic028) ---
	srJourneys, srAudit, srRoot, srStop, srMeasure := runE32SoragePreflight(t, sorageBin, realHome, logLine)
	srStop()
	if err := os.RemoveAll(srRoot); err != nil {
		t.Fatalf("cleanup sorage scratch root: %v", err)
	}
	srCleanup := srMeasure()
	if srCleanup["live_child_processes"] != 0 || srCleanup["sockets_remaining"] != 0 || srCleanup["temp_dirs_remaining"] != 0 {
		t.Fatalf("sorage cleanup left non-zero residue: %+v", srCleanup)
	}
	logLine("[sorage] isolated daemon stopped and scratch root removed (measured %v/%v/%v residue)",
		srCleanup["live_child_processes"], srCleanup["sockets_remaining"], srCleanup["temp_dirs_remaining"])

	// Verify protected real user trees remain 100% untouched before finalizing evidence.
	protectedClean := checkProtectedTrees()
	if !protectedClean {
		t.Fatal("real user-state mutation detected")
	}
	logLine("[host] verified all 5 protected user trees untouched (~/.dolgorae, ~/.sorage, ~/Library/Application Support/Gul, ~/Library/Application Support/Haeryong/{origin-state,clients})")

	hrCounts := e32CountVerdicts(hrCats)
	srCounts := e32CountVerdicts(srJourneys)
	if len(hrCats) != 7 || hrCounts["Pass"] != 1 || hrCounts["Fail"] != 5 || hrCounts["Indeterminate"] != 1 {
		t.Fatalf("Haeryong EPIC-015 computed verdicts = %+v, want 1 Pass / 5 Fail (D16/CLI-retained absent sub-items pending owner disposition) / 1 Indeterminate (AI-populated manager records)", hrCounts)
	}
	if contracts.SorageContractPin == e32SorageOpenAPIDigest {
		if len(srJourneys) != 5 || srCounts["Pass"] != 5 || srCounts["Fail"] != 0 || srCounts["Indeterminate"] != 0 {
			t.Fatalf("Sorage EPIC-027 computed verdicts = %+v, want 5 Pass / 0 Fail / 0 Indeterminate", srCounts)
		}
	} else if len(srJourneys) != 1 || srCounts["Pass"] != 1 || srCounts["Fail"] != 0 {
		t.Fatalf("post-E33 Sorage EPIC-028 fail-closed verdict = %+v, want 1 Pass / 0 Fail", srCounts)
	}

	hrReport := e32HaeryongPreflightReport{
		Schema:        "gul.haeryong-parity-preflight/v1",
		WorkUnit:      "E32-T2",
		Initiative:    "INIT-08",
		HandoffStatus: "pending_e32_t3_release",
		Git:           gitMeta,
		Producer: map[string]any{
			"name":                        "haeryong-epic012",
			"gate":                        "K8",
			"commit":                      "090b78e",
			"sqlite_schema_revision":      35,
			"binary_sha256":               haeryongK8BinaryPin,
			"schema_sha256":               contracts.HaeryongSchemaPin,
			"operation_manifest_sha256":   contracts.HaeryongManifestPin,
			"response_sensitivity_sha256": contracts.HaeryongSensitivityPin,
			"operation_count":             223,
			"error_count":                 40,
		},
		VerdictCounts: hrCounts,
		Categories:    hrCats,
		SecurityAudit: hrAudit,
		UnverifiedDisclosures: map[string]string{
			"physical_handset":                       "unverified",
			"appkit_native_file_dialog_manual_click": "unverified",
			"context_and_local_draft_replace":        "unexercised in this preflight (Context/ContextStage and NativeReplaceDraft)",
			"live_ai_populated_manager_records":      "unverified (isolated AI-disabled preflight without live Dolgorae LLM session)",
		},
		Cleanup:                 hrCleanup,
		ProtectedTreesUntouched: protectedClean,
		ReadinessStatement:      "E32-T2 delivers this factual Haeryong EPIC-015 parity record against isolated Gate K8 haeryong-epic012 through Gul's real Host/BrowserBoundary/Router stack with zero real user-state mutation and measured 0/0/0 cleanup residue. Every exercised Gul surface passed live (unexercised: Context/ContextStage, local Draft replacement, live-LLM EPIC-012 runs; 1 Pass / 5 Fail / 1 Indeterminate across the 7 EPIC-015 categories). Per haeryong/docs/epics/EPIC-015.md, TASK-015-01 entry requires Master's explicit owner disposition on the listed D16/CLI-retained absent sub-items (source_evidence, complete_directory_download, question, generation, sessions/sources/backup_status/ai_switch, restore/archive) and unverified AI-populated Wiki Manager records before removing Haeryong's trusted UI. Handoff to Haeryong EPIC-015 occurs at Epic start after E32-T3 per INIT-08 §8 (handoff_status: pending_e32_t3_release).",
	}

	srReadiness := "All 5 INIT-06 Sorage parity journeys passed (5/5 Pass, 0 Fail, 0 Indeterminate) against isolated sorage-epic028 over same-UID bearer-free UDS through Gul's real Host/BrowserBoundary/Router stack with zero real user-state mutation and measured 0/0/0 cleanup residue. Handoff to Sorage EPIC-027 occurs at Epic start after E32-T3 per INIT-08 §8 (handoff_status: pending_e32_t3_release)."
	if contracts.SorageContractPin != e32SorageOpenAPIDigest {
		srReadiness = "Post-E33 fail-closed pin mismatch verified: historical sorage-epic028 (74-op) cleanly reports ToolIncompatible / HTTP 409 under the post-E33 Sorage EPIC-027 (71-op) contract pin with zero real user-state mutation and measured 0/0/0 cleanup residue."
	}

	srReport := e32SoragePreflightReport{
		Schema:        "gul.sorage-parity-preflight/v1",
		WorkUnit:      "E32-T2",
		Initiative:    "INIT-08",
		HandoffStatus: "pending_e32_t3_release",
		Git:           gitMeta,
		Producer: map[string]any{
			"name":                      "sorage-epic028",
			"commit":                    "e7be1108e4bf4db96a87cc35f1584646a2562099",
			"runtime_version":           "0.1.6",
			"binary_sha256":             e32SorageBinaryPin,
			"openapi_sha256":            e32SorageOpenAPIDigest,
			"operation_manifest_sha256": e32SorageManifestDigest,
			"operation_count":           74,
			"error_count":               76,
		},
		Item14Disposition: "Option A (Master resolved 2026-12-16): Handoff compose & upload (WEB-007, WEB-008, WEB-019) retire CLI/MCP/agent-only via sorage send / MCP handoff_send; D16 unchanged.",
		VerdictCounts:     srCounts,
		Journeys:          srJourneys,
		SecurityAudit:     srAudit,
		UnverifiedDisclosures: map[string]string{
			"physical_handset": "unverified",
		},
		Cleanup:                 srCleanup,
		ProtectedTreesUntouched: protectedClean,
		ReadinessStatement:      srReadiness,
	}

	if outDir := os.Getenv(e32EvidenceOutEnv); outDir != "" {
		emitE32Evidence(t, outDir, gitMeta, hrReport, srReport, redactedLogs, []string{realHome, hrRoot, srRoot, platformPassword})
	}
}

func runE32HaeryongPreflight(t *testing.T, binSrc string, logLine func(string, ...any)) (
	categories []e32CategoryResult,
	audit map[string]any,
	workRoot string,
	stopAll func(),
	measureCleanup func() map[string]any,
) {
	// Short /private/tmp path keeps <dataDir>/cockpit/api.sock well under 103 bytes.
	var err error
	workRoot, err = os.MkdirTemp("/private/tmp", "e32hr-*")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(workRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	workRoot, err = filepath.EvalSymlinks(workRoot)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(workRoot) })

	binCopy := filepath.Join(workRoot, "haeryong")
	rawBin, err := os.ReadFile(binSrc)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(binCopy, rawBin, 0o700); err != nil {
		t.Fatal(err)
	}

	homeDir := filepath.Join(workRoot, "h")
	dataDir := filepath.Join(workRoot, "d")
	proxyRoot := filepath.Join(workRoot, "p")
	proxyCockpit := filepath.Join(proxyRoot, "cockpit")
	clientDir := filepath.Join(workRoot, "cli")
	callerDir := filepath.Join(workRoot, "caller")
	intakeDir := filepath.Join(workRoot, "intake")
	for _, dir := range []string{homeDir, dataDir, proxyCockpit, clientDir, callerDir, filepath.Join(intakeDir, "nested")} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	savedFile := filepath.Join(workRoot, "saved-index.html")
	const importHTML = "<!doctype html><html><head><title>E32 Preflight Doc</title></head><body><h1>E32 Parity Preflight Document</h1><p>UniqueTermE32Search</p></body></html>"
	if err := os.WriteFile(filepath.Join(intakeDir, "index.html"), []byte(importHTML), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(intakeDir, "nested", "note.txt"), []byte("nested attachment"), 0o600); err != nil {
		t.Fatal(err)
	}

	hrEnv := []string{
		"PATH=/usr/bin:/bin",
		"HOME=" + homeDir,
		"CFFIXED_USER_HOME=" + homeDir,
		"TMPDIR=" + workRoot,
		"XDG_CONFIG_HOME=" + filepath.Join(homeDir, "xdg-cfg"),
		"XDG_DATA_HOME=" + filepath.Join(homeDir, "xdg-data"),
		"XDG_CACHE_HOME=" + filepath.Join(homeDir, "xdg-cache"),
	}
	runCLI := func(dir, stdin string, args ...string) []byte {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, binCopy, args...)
		cmd.Dir = dir
		cmd.Env = hrEnv
		if stdin != "" {
			cmd.Stdin = strings.NewReader(stdin)
		}
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("haeryong CLI %v failed: %v\n%s", args, err, out)
		}
		return out
	}

	runCLI(workRoot, "", "init", "--profile", "e32", "--data-dir", dataDir, "--json", "--no-input")

	port := freeLoopbackPort(t)
	logFile, err := os.Create(filepath.Join(workRoot, "haeryong.log"))
	if err != nil {
		t.Fatal(err)
	}
	daemon := exec.Command(binCopy, "daemon", "run", "--port", strconv.Itoa(port), "--profile", "e32", "--data-dir", dataDir, "--json", "--no-input")
	daemon.Dir = workRoot
	daemon.Env = hrEnv
	daemon.Stdout, daemon.Stderr = logFile, logFile
	daemon.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := daemon.Start(); err != nil {
		_ = logFile.Close()
		t.Fatalf("start Gate K8 haeryong: %v", err)
	}
	_ = logFile.Close()
	daemonPID := daemon.Process.Pid
	var exitErr error
	daemonDone := make(chan struct{})
	go func() {
		exitErr = daemon.Wait()
		close(daemonDone)
	}()
	var stopped atomic.Bool
	stopDaemon := func() {
		if stopped.Swap(true) {
			return
		}
		select {
		case <-daemonDone:
			return
		default:
		}
		_ = syscall.Kill(-daemonPID, syscall.SIGTERM)
		select {
		case <-daemonDone:
		case <-time.After(4 * time.Second):
			_ = syscall.Kill(-daemonPID, syscall.SIGKILL)
			<-daemonDone
		}
	}
	t.Cleanup(stopDaemon)

	realSock, err := serviceclient.HaeryongSocketPath(dataDir)
	if err != nil || len(realSock) > 103 {
		t.Fatalf("invalid real haeryong socket path %q: %v", realSock, err)
	}
	waitDeadline := time.Now().Add(20 * time.Second)
	for {
		if info, lerr := os.Lstat(realSock); lerr == nil && info.Mode()&os.ModeSocket != 0 {
			if conn, derr := (&net.Dialer{Timeout: 250 * time.Millisecond}).Dial("unix", realSock); derr == nil {
				_ = conn.Close()
				break
			}
		}
		select {
		case <-daemonDone:
			rawLog, _ := os.ReadFile(filepath.Join(workRoot, "haeryong.log"))
			t.Fatalf("haeryong exited early: %v\n%s", exitErr, rawLog)
		default:
		}
		if time.Now().After(waitDeadline) {
			rawLog, _ := os.ReadFile(filepath.Join(workRoot, "haeryong.log"))
			t.Fatalf("haeryong socket not ready: %s", rawLog)
		}
		time.Sleep(30 * time.Millisecond)
	}

	proxySock := filepath.Join(proxyCockpit, "api.sock")
	if len(proxySock) > 103 {
		t.Fatalf("proxy haeryong socket path too long (%d): %s", len(proxySock), proxySock)
	}
	proxy := startE32UDSAuditProxy(t, proxySock, realSock)

	// Boot real Gul Host with ephemeral Desktop Library listener + NativeImport/NativeSave pickers!
	picker := k2SmokePicker{input: intakeDir, output: savedFile}
	f := platformConfigured(t, config(t), platformSockets(t), "", func(c *Config) {
		c.CockpitServices = nil
		c.LibraryPort = -1
		c.LibraryImportPicker = picker
		c.LibrarySavePicker = picker
	})
	libraryOrigin := f.host.LibraryOrigin()
	if libraryOrigin == "" {
		t.Fatal("Host did not start loopback Library listener")
	}

	// Pair isolated owner credential to configure shell_origins (local LibraryOrigin + platformRemote) and author drafts.
	credFile := filepath.Join(workRoot, "hrcred.json")
	pairOut := runCLI(workRoot, "", "auth", "connect", "new", "--profile", "e32", "--data-dir", dataDir, "--client-dir", clientDir, "--credential", credFile, "--json", "--no-input")
	var pairEnv struct {
		Data struct {
			PairingID string `json:"pairing_id"`
			Code      string `json:"code"`
			Origin    string `json:"origin"`
			ETag      string `json:"etag"`
		} `json:"data"`
	}
	if err := json.Unmarshal(pairOut, &pairEnv); err != nil {
		t.Fatalf("parse pairing response: %v (%s)", err, pairOut)
	}
	approveJSON, _ := json.Marshal(map[string]string{
		"code": pairEnv.Data.Code, "origin": pairEnv.Data.Origin,
		"etag": pairEnv.Data.ETag, "operation_id": uuid.NewString(),
	})
	runCLI(workRoot, string(approveJSON), "auth", "approve", pairEnv.Data.PairingID, "--profile", "e32", "--data-dir", dataDir, "--json", "--no-input")
	runCLI(workRoot, "", "auth", "connect", "--profile", "e32", "--data-dir", dataDir, "--client-dir", clientDir, "--credential", credFile, "--json", "--no-input")
	credRaw, err := os.ReadFile(credFile)
	if err != nil {
		t.Fatal(err)
	}
	var cred struct {
		Endpoint string `json:"endpoint"`
		Token    string `json:"token"`
	}
	if err := json.Unmarshal(credRaw, &cred); err != nil {
		t.Fatal(err)
	}

	// Register shell_origins on isolated Haeryong daemon so real /r/ and /rd/ opaque-sandbox rendering works on DesktopLibrary and Remote!
	ownerCall := func(method, path string, payload any) []byte {
		t.Helper()
		var body io.Reader
		if payload != nil {
			raw, _ := json.Marshal(payload)
			body = bytes.NewReader(raw)
		}
		req, err := http.NewRequestWithContext(t.Context(), method, cred.Endpoint+path, body)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+cred.Token)
		req.Header.Set("Origin", cred.Endpoint)
		if payload != nil {
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Idempotency-Key", uuid.NewString())
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		out, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
			t.Fatalf("owner %s %s HTTP %d: %s", method, path, resp.StatusCode, out)
		}
		return out
	}
	cfgOut := ownerCall(http.MethodGet, "/api/v1/configuration", nil)
	var cfgEnv struct {
		Data struct {
			Revision int64 `json:"config_revision"`
		} `json:"data"`
	}
	if err := json.Unmarshal(cfgOut, &cfgEnv); err != nil || cfgEnv.Data.Revision < 1 {
		t.Fatalf("parse haeryong config: %s", cfgOut)
	}
	planOut := ownerCall(http.MethodPost, "/api/v1/configuration/plans", map[string]any{
		"scope":                    map[string]string{"kind": "library"},
		"expected_config_revision": cfgEnv.Data.Revision,
		"changes": map[string]any{
			"shell_origins": []map[string]string{
				{"origin": libraryOrigin, "scope": "local", "reader_route_template": contracts.LibraryLogicalPrefix + "{document_id}/{version_id}"},
				{"origin": platformRemote, "scope": "remote", "reader_route_template": contracts.LibraryLogicalPrefix + "{document_id}/{version_id}"},
			},
		},
	})
	var planEnv struct {
		Data struct {
			ID string `json:"plan_id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(planOut, &planEnv); err != nil || planEnv.Data.ID == "" {
		t.Fatalf("parse shell_origins plan: %s", planOut)
	}
	ownerCall(http.MethodPost, "/api/v1/configuration/plans/"+planEnv.Data.ID+"/commit", map[string]any{
		"expected_config_revision": cfgEnv.Data.Revision,
		"confirmed":                true,
	})

	// Register Haeryong in Gul Host pointing at the counting UDS proxy root.
	f.desktop.save(t, &pb.ToolRegistration{
		ToolId:  string(domain.ToolHaeryong),
		Enabled: true,
		Remote:  true,
		Locator: &pb.ToolLocator{Kind: string(domain.LocatorRoot), Path: proxyRoot, Profile: "e32"},
		Pin:     &pb.ToolIdentityPin{Kind: string(domain.PinDigest), Value: contracts.HaeryongSchemaPin},
	})
	platformRow(t, f.desktop.list(t, string(domain.ToolHaeryong), ""), domain.ToolHaeryong, domain.ToolCompatible)
	logLine("[haeryong] registered isolated Gate K8 haeryong-epic012 through Gul Host (ToolCompatible)")

	// Helper wrappers against Gul's real HTTP endpoints.
	advanceBudget := func() { f.boundaryClock.Advance(600 * time.Millisecond) }
	postJSON := func(b platformBrowser, path string, payload any, wantStatus int) ([]byte, http.Header) {
		t.Helper()
		advanceBudget()
		ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
		defer cancel()
		resp, err := b.post(ctx, t, path, payload, nil)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		defer resp.Body.Close()
		raw, err := io.ReadAll(resp.Body)
		if err != nil || resp.StatusCode != wantStatus {
			t.Fatalf("%s status=%d want=%d err=%v body=%s", path, resp.StatusCode, wantStatus, err, raw)
		}
		return raw, resp.Header
	}
	consoleCall := func(b platformBrowser, req router.ConsoleRequest, wantStatus int) map[string]any {
		t.Helper()
		raw, _ := postJSON(b, api.LibraryConsolePath, req, wantStatus)
		var env struct {
			Data  json.RawMessage `json:"data"`
			Error *struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		if err := json.Unmarshal(raw, &env); err != nil {
			t.Fatalf("console %s %s decode: %v (%s)", req.Method, req.Path, err, raw)
		}
		if wantStatus >= 400 {
			out := map[string]any{}
			if env.Error != nil {
				out["error_code"] = env.Error.Code
			}
			return out
		}
		var data map[string]any
		if len(env.Data) > 0 {
			if err := json.Unmarshal(env.Data, &data); err != nil {
				t.Fatalf("console %s %s data decode: %v (%s)", req.Method, req.Path, err, env.Data)
			}
		}
		return data
	}
	panelCall := func(b platformBrowser, method string, payload any, wantStatus int) map[string]any {
		t.Helper()
		raw, _ := postJSON(b, api.LibraryPanelPrefix+method, payload, wantStatus)
		var out map[string]any
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatalf("panel %s decode: %v (%s)", method, err, raw)
		}
		return out
	}
	nativeStreamCall := func(b platformBrowser, method string, payload any, wantPhase string) {
		t.Helper()
		raw, _ := postJSON(b, api.LibraryPanelPrefix+method, payload, http.StatusOK)
		lines := bytes.Split(bytes.TrimSpace(raw), []byte("\n"))
		var last map[string]any
		if err := json.Unmarshal(lines[len(lines)-1], &last); err != nil || last["phase"] != wantPhase {
			t.Fatalf("native %s did not reach phase %s: %s", method, wantPhase, raw)
		}
	}
	managerCall := func(b platformBrowser, method string, payload any, wantStatus int) map[string]any {
		t.Helper()
		raw, _ := postJSON(b, api.LibraryManagerPrefix+method, payload, wantStatus)
		var out map[string]any
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatalf("manager %s decode: %v (%s)", method, err, raw)
		}
		return out
	}
	stepUp := func(b platformBrowser) {
		t.Helper()
		postJSON(b, "/gul.v2.AuthService/StepUp", map[string]any{"password": []byte(platformPassword)}, http.StatusOK)
	}
	libGrantCall := func(grant, path string, payload any, wantStatus int) []byte {
		t.Helper()
		advanceBudget()
		raw, _ := json.Marshal(payload)
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, libraryOrigin+path, bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Origin", libraryOrigin)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		req.Header.Set("Sec-Fetch-Mode", "cors")
		req.Header.Set("Sec-Fetch-Dest", "empty")
		req.Header.Set(api.LibraryGrantHeader, grant)
		resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
		if err != nil {
			t.Fatalf("library %s: %v", path, err)
		}
		defer resp.Body.Close()
		out, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != wantStatus {
			t.Fatalf("library %s status=%d want=%d body=%s", path, resp.StatusCode, wantStatus, out)
		}
		return out
	}
	fetchSandbox := func(cli *http.Client, targetURL, hostOverride, secFetchDest string) (int, http.Header, []byte) {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, targetURL, nil)
		if err != nil {
			t.Fatal(err)
		}
		if hostOverride != "" {
			req.Host = hostOverride
		}
		req.Header.Set("Origin", "null")
		req.Header.Set("Sec-Fetch-Dest", secFetchDest)
		resp, err := cli.Do(req)
		if err != nil {
			t.Fatalf("sandbox fetch %s: %v", targetURL, err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, resp.Header, body
	}

	// Discover Unfiled project via LibraryConsole.
	caps := consoleCall(f.desktop, router.ConsoleRequest{Method: http.MethodGet, Path: "/api/v1/capabilities"}, http.StatusOK)
	unfiledProjectID, _ := caps["unfiled_project_id"].(string)
	if !contracts.LibraryID(unfiledProjectID) {
		t.Fatalf("missing unfiled_project_id: %+v", caps)
	}

	// =========================================================================
	// Category 3 (run first to produce the live imported document): import_download
	// =========================================================================
	catImportChecks := []string{}
	nativeStreamCall(f.desktop, "NativeImport", map[string]any{
		"project_id": unfiledProjectID,
		"title":      "E32 Preflight Imported Doc",
	}, "imported")
	catImportChecks = append(catImportChecks, "desktop LibraryPanel/NativeImport streamed to phase=imported over post-uploads/upload-entry-put/post-imports")

	// Find imported document & version via LibraryConsole.
	docsData := consoleCall(f.desktop, router.ConsoleRequest{Method: http.MethodGet, Path: "/api/v1/documents"}, http.StatusOK)
	var docID, verID string
	for _, item := range docsData["items"].([]any) {
		m := item.(map[string]any)
		if m["title"] == "E32 Preflight Imported Doc" {
			docID, _ = m["document_id"].(string)
			verID, _ = m["latest_version_id"].(string)
		}
	}
	if !contracts.ConsoleUUID(docID) || !contracts.ConsoleUUID(verID) {
		t.Fatalf("imported doc not found in library-documents: %+v", docsData)
	}

	// Verify Remote NativeImport + direct post-uploads/post-imports fail closed 403 with 0 upstream UDS calls.
	beforeRemoteImport := proxy.count()
	postJSON(f.remote, api.LibraryPanelPrefix+"NativeImport", map[string]any{"project_id": unfiledProjectID, "title": "Remote Blocked"}, http.StatusForbidden)
	f.remote.invokeNoPace(t, router.Request{Tool: domain.ToolHaeryong, Operation: "post-uploads"}, http.StatusForbidden)
	f.remote.invokeNoPace(t, router.Request{Tool: domain.ToolHaeryong, Operation: "post-imports"}, http.StatusForbidden)
	remoteImportUpstream := proxy.count() - beforeRemoteImport
	if remoteImportUpstream != 0 {
		t.Fatalf("remote import/upload dispatched %d upstream UDS calls, want 0", remoteImportUpstream)
	}
	catImportChecks = append(catImportChecks, "remote NativeImport, post-uploads, and post-imports failed closed HTTP 403 with 0 upstream UDS calls")

	// Verify authenticated remote file attachment download (Content-Disposition: attachment, nosniff, no-store, sandbox CSP, zero inline HTML).
	dlResp, dlBody := f.remote.downloadResp(t, router.Request{
		Tool: domain.ToolHaeryong, Operation: "library-file",
		Arguments: router.Arguments{Params: map[string]string{"id": verID}, Query: map[string]string{"path": "index.html"}},
	}, http.StatusOK)
	if string(dlBody) != importHTML {
		t.Fatalf("remote library-file body mismatch: got %d bytes", len(dlBody))
	}
	if !strings.HasPrefix(dlResp.Header.Get("Content-Disposition"), "attachment;") ||
		dlResp.Header.Get("X-Content-Type-Options") != "nosniff" ||
		dlResp.Header.Get("Cache-Control") != "no-store" ||
		!strings.Contains(dlResp.Header.Get("Content-Security-Policy"), "sandbox") {
		t.Fatalf("remote library-file missing safe attachment headers: %+v", dlResp.Header)
	}
	catImportChecks = append(catImportChecks, "remote Cockpit/Download library-file returned 200 with Content-Disposition: attachment, nosniff, no-store, sandbox CSP, exact HTML bytes (zero inline HTML)")

	// Verify Mac-local Desktop NativeSave writes exact bytes.
	nativeStreamCall(f.desktop, "NativeSave", map[string]any{"document_id": docID, "version_id": verID, "path": "index.html"}, "saved")
	if gotSaved, err := os.ReadFile(savedFile); err != nil || string(gotSaved) != importHTML {
		t.Fatalf("NativeSave output mismatch: err=%v len=%d", err, len(gotSaved))
	}
	catImportChecks = append(catImportChecks, "desktop LibraryPanel/NativeSave streamed to phase=saved with byte-exact content")

	// =========================================================================
	// Category 1: library_search_reader
	// =========================================================================
	consoleCall(f.desktop, router.ConsoleRequest{Method: http.MethodGet, Path: "/api/v1/projects"}, http.StatusOK)
	consoleCall(f.desktop, router.ConsoleRequest{Method: http.MethodGet, Path: "/api/v1/documents"}, http.StatusOK)
	consoleCall(f.desktop, router.ConsoleRequest{Method: http.MethodGet, Path: "/api/v1/documents/" + docID + "/versions"}, http.StatusOK)
	consoleCall(f.desktop, router.ConsoleRequest{Method: http.MethodGet, Path: "/api/v1/versions/" + verID}, http.StatusOK)
	versionFiles := consoleCall(f.desktop, router.ConsoleRequest{Method: http.MethodGet, Path: "/api/v1/versions/" + verID + "/files"}, http.StatusOK)
	if versionFilesRaw, _ := json.Marshal(versionFiles); !bytes.Contains(versionFilesRaw, []byte("nested/note.txt")) {
		t.Fatalf("imported version files missing nested/note.txt: %s", versionFilesRaw)
	}
	consoleCall(f.desktop, router.ConsoleRequest{Method: http.MethodGet, Path: "/api/v1/versions/" + verID + "/references"}, http.StatusOK)
	consoleCall(f.desktop, router.ConsoleRequest{Method: http.MethodGet, Path: "/api/v1/versions/" + verID + "/backlinks"}, http.StatusOK)
	var searchData map[string]any
	searchDeadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(searchDeadline) {
		searchData = consoleCall(f.remote, router.ConsoleRequest{
			Method: http.MethodGet,
			Path:   "/api/v1/search",
			Search: &router.ConsoleSearch{Query: "UniqueTermE32Search"},
		}, http.StatusOK)
		if strings.Contains(fmt.Sprintf("%v", searchData), docID) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !strings.Contains(fmt.Sprintf("%v", searchData), docID) {
		t.Fatalf("library-search did not return imported document %s: %+v", docID, searchData)
	}

	// Obtain DesktopLibrary grant & verify ReadBootstrap + Open + /r/ + /__haeryong/loader.js + SavePagePosition + Close on DesktopLibrary AND Remote!
	grantRaw, _ := postJSON(f.desktop, api.LibraryPrefix+"Grant", map[string]any{}, http.StatusOK)
	var grantDoc struct {
		Origin string `json:"origin"`
		Grant  string `json:"grant"`
	}
	if err := json.Unmarshal(grantRaw, &grantDoc); err != nil || grantDoc.Grant == "" || grantDoc.Origin != libraryOrigin {
		t.Fatalf("invalid library grant: %s", grantRaw)
	}
	bootDesktopRaw := libGrantCall(grantDoc.Grant, api.LibraryPrefix+"ReadBootstrap", map[string]any{
		"document_id": docID, "version_id": verID, "page": "index.html",
	}, http.StatusOK)
	var bootDesktop struct {
		ContentOriginsKey string `json:"policy_key"`
	}
	if err := json.Unmarshal(bootDesktopRaw, &bootDesktop); err != nil || bootDesktop.ContentOriginsKey == "" {
		t.Fatalf("desktop ReadBootstrap missing content_origins_key: %s", bootDesktopRaw)
	}
	openDesktopRaw := libGrantCall(grantDoc.Grant, api.LibraryPrefix+"Open", map[string]any{
		"document_id": docID, "version_id": verID, "page": "index.html",
		"content_origins_key": bootDesktop.ContentOriginsKey, "key": uuid.NewString(),
	}, http.StatusCreated)
	var openedDesktop router.RenderSession
	if err := json.Unmarshal(openDesktopRaw, &openedDesktop); err != nil || !strings.HasPrefix(openedDesktop.EntryURL, "/r/") {
		t.Fatalf("desktop Open invalid: %s", openDesktopRaw)
	}
	plainClient := &http.Client{Timeout: 10 * time.Second}
	st, hdr, renderBody := fetchSandbox(plainClient, libraryOrigin+openedDesktop.EntryURL, "", "iframe")
	if st != http.StatusOK || !strings.Contains(hdr.Get("Content-Security-Policy"), "sandbox ") ||
		hdr.Get("Access-Control-Allow-Origin") != "*" || !bytes.Contains(renderBody, []byte("E32 Parity Preflight Document")) {
		t.Fatalf("desktop /r/ render proxy failed: status=%d hdr=%+v", st, hdr)
	}
	if lst, lhdr, lbody := fetchSandbox(plainClient, libraryOrigin+"/__haeryong/loader.js", "", "script"); lst != http.StatusOK || len(lbody) == 0 || !strings.Contains(lhdr.Get("Content-Security-Policy"), "sandbox ") {
		t.Fatalf("desktop /__haeryong/loader.js failed: status=%d len=%d", lst, len(lbody))
	}
	if topSt, _, _ := fetchSandbox(plainClient, libraryOrigin+openedDesktop.EntryURL, "", "document"); topSt != http.StatusForbidden {
		t.Fatalf("top-level Sec-Fetch-Dest: document was not blocked on /r/: status=%d", topSt)
	}
	// Save and read back scroll page position BEFORE LifecyclePlan so Haeryong emits a live 3-part page_position item!
	libGrantCall(grantDoc.Grant, api.LibraryPrefix+"SavePagePosition", map[string]any{
		"document_id":   docID,
		"version_id":    verID,
		"session_id":    openedDesktop.Session,
		"page":          "index.html",
		"position":      map[string]any{"scroll_x": 0, "scroll_y": 120},
		"key":           uuid.NewString(),
		"if_none_match": "*",
	}, http.StatusOK)
	pagePosRaw := libGrantCall(grantDoc.Grant, api.LibraryPrefix+"ReadPagePosition", map[string]any{
		"document_id": docID,
		"version_id":  verID,
		"session_id":  openedDesktop.Session,
		"page":        "index.html",
	}, http.StatusOK)
	if !strings.Contains(string(pagePosRaw), `"exists":true`) {
		t.Fatalf("ReadPagePosition did not observe saved page position: %s", pagePosRaw)
	}
	libGrantCall(grantDoc.Grant, api.LibraryPrefix+"Close", map[string]any{
		"version_id": verID, "session_id": openedDesktop.Session,
	}, http.StatusNoContent)

	// Remote Published Reader Open + /r/ + /__haeryong/loader.js + Close!
	bootRemoteRaw, _ := postJSON(f.remote, api.LibraryPrefix+"ReadBootstrap", map[string]any{
		"document_id": docID, "version_id": verID, "page": "index.html",
	}, http.StatusOK)
	var bootRemote struct {
		ContentOriginsKey string `json:"policy_key"`
	}
	if err := json.Unmarshal(bootRemoteRaw, &bootRemote); err != nil || bootRemote.ContentOriginsKey == "" {
		t.Fatalf("remote ReadBootstrap missing content_origins_key: %s", bootRemoteRaw)
	}
	openRemoteRaw, _ := postJSON(f.remote, api.LibraryPrefix+"Open", map[string]any{
		"document_id": docID, "version_id": verID, "page": "index.html",
		"content_origins_key": bootRemote.ContentOriginsKey, "key": uuid.NewString(),
	}, http.StatusCreated)
	var openedRemote router.RenderSession
	if err := json.Unmarshal(openRemoteRaw, &openedRemote); err != nil || !strings.HasPrefix(openedRemote.EntryURL, "/r/") {
		t.Fatalf("remote Open invalid: %s", openRemoteRaw)
	}
	remoteHost := strings.TrimPrefix(platformRemote, "https://")
	rst, rhdr, rbody := fetchSandbox(f.remote.client, f.remote.base+openedRemote.EntryURL, remoteHost, "iframe")
	if rst != http.StatusOK || !strings.Contains(rhdr.Get("Content-Security-Policy"), "sandbox ") || !bytes.Contains(rbody, []byte("E32 Parity Preflight Document")) {
		t.Fatalf("remote /r/ render proxy failed: status=%d hdr=%+v", rst, rhdr)
	}
	if rlst, _, rlbody := fetchSandbox(f.remote.client, f.remote.base+"/__haeryong/loader.js", remoteHost, "script"); rlst != http.StatusOK || len(rlbody) == 0 {
		t.Fatalf("remote /__haeryong/loader.js failed: status=%d len=%d", rlst, len(rlbody))
	}
	postJSON(f.remote, api.LibraryPrefix+"Close", map[string]any{
		"version_id": verID, "session_id": openedRemote.Session,
	}, http.StatusNoContent)

	// Reading position save/read!
	postJSON(f.remote, api.LibrarySavePositionPath, router.SaveReadingPosition{
		Version: verID, Page: "index.html", Key: uuid.NewString(), IfNoneMatch: "*",
	}, http.StatusOK)
	posData := consoleCall(f.remote, router.ConsoleRequest{Method: http.MethodGet, Path: "/api/v1/versions/" + verID + "/reading-position"}, http.StatusOK)
	if posData["exists"] != true {
		t.Fatalf("reading-position not saved: %+v", posData)
	}

	// =========================================================================
	// Category 2: review_revisit_notes (including real 412 CAS conflict checks!)
	// =========================================================================
	consoleCall(f.remote, router.ConsoleRequest{Method: http.MethodGet, Path: "/api/v1/versions/" + verID + "/review"}, http.StatusOK)
	reviewStartBody, _ := json.Marshal(map[string]any{"action": "start", "state": "reviewing"})
	consoleCall(f.remote, router.ConsoleRequest{
		Method:  http.MethodPut,
		Path:    "/api/v1/versions/" + verID + "/review",
		Headers: map[string]string{"Content-Type": "application/json", "Idempotency-Key": uuid.NewString(), "If-None-Match": "*"},
		Body:    reviewStartBody,
	}, http.StatusOK)
	reviewState := consoleCall(f.remote, router.ConsoleRequest{Method: http.MethodGet, Path: "/api/v1/versions/" + verID + "/review"}, http.StatusOK)
	reviewETag, _ := reviewState["etag"].(string)
	if reviewETag == "" {
		t.Fatalf("review GET missing etag: %+v", reviewState)
	}
	reviewCompleteBody, _ := json.Marshal(map[string]any{"action": "complete", "state": "reviewed"})
	consoleCall(f.remote, router.ConsoleRequest{
		Method:  http.MethodPut,
		Path:    "/api/v1/versions/" + verID + "/review",
		Headers: map[string]string{"Content-Type": "application/json", "Idempotency-Key": uuid.NewString(), "If-Match": `"stale-review-etag"`},
		Body:    reviewCompleteBody,
	}, http.StatusPreconditionFailed)
	consoleCall(f.remote, router.ConsoleRequest{
		Method:  http.MethodPut,
		Path:    "/api/v1/versions/" + verID + "/review",
		Headers: map[string]string{"Content-Type": "application/json", "Idempotency-Key": uuid.NewString(), "If-Match": reviewETag},
		Body:    reviewCompleteBody,
	}, http.StatusOK)
	consoleCall(f.remote, router.ConsoleRequest{Method: http.MethodGet, Path: "/api/v1/versions/" + verID + "/review/history"}, http.StatusOK)

	consoleCall(f.remote, router.ConsoleRequest{Method: http.MethodGet, Path: "/api/v1/documents/" + docID + "/revisit"}, http.StatusOK)
	revisitTrueBody, _ := json.Marshal(map[string]any{"flag": true})
	consoleCall(f.remote, router.ConsoleRequest{
		Method:  http.MethodPut,
		Path:    "/api/v1/documents/" + docID + "/revisit",
		Headers: map[string]string{"Content-Type": "application/json", "Idempotency-Key": uuid.NewString(), "If-None-Match": "*"},
		Body:    revisitTrueBody,
	}, http.StatusOK)
	revisitState := consoleCall(f.remote, router.ConsoleRequest{Method: http.MethodGet, Path: "/api/v1/documents/" + docID + "/revisit"}, http.StatusOK)
	revisitETag, _ := revisitState["etag"].(string)
	if revisitETag == "" {
		t.Fatalf("revisit GET missing etag: %+v", revisitState)
	}
	revisitFalseBody, _ := json.Marshal(map[string]any{"flag": false})
	consoleCall(f.remote, router.ConsoleRequest{
		Method:  http.MethodPut,
		Path:    "/api/v1/documents/" + docID + "/revisit",
		Headers: map[string]string{"Content-Type": "application/json", "Idempotency-Key": uuid.NewString(), "If-Match": `"stale-revisit-etag"`},
		Body:    revisitFalseBody,
	}, http.StatusPreconditionFailed)
	consoleCall(f.remote, router.ConsoleRequest{
		Method:  http.MethodPut,
		Path:    "/api/v1/documents/" + docID + "/revisit",
		Headers: map[string]string{"Content-Type": "application/json", "Idempotency-Key": uuid.NewString(), "If-Match": revisitETag},
		Body:    revisitFalseBody,
	}, http.StatusOK)

	noteCreateBody, _ := json.Marshal(map[string]any{
		"body": "[literal](mailto:e32@gul.invalid)", "selected_text": nil, "body_ref": nil,
		"context": nil, "context_ref": nil, "page_path": nil, "page_query": "", "page_fragment": "", "region_id": nil,
	})
	createdNote := consoleCall(f.remote, router.ConsoleRequest{
		Method:  http.MethodPost,
		Path:    "/api/v1/versions/" + verID + "/annotations",
		Headers: map[string]string{"Content-Type": "application/json", "Idempotency-Key": uuid.NewString()},
		Body:    noteCreateBody,
	}, http.StatusCreated)
	noteID, _ := createdNote["annotation_id"].(string)
	noteDetail := consoleCall(f.remote, router.ConsoleRequest{Method: http.MethodGet, Path: "/api/v1/annotations/" + noteID}, http.StatusOK)
	noteETag, _ := noteDetail["etag"].(string)
	if noteDetail["editability"] != "editable" || noteETag == "" {
		t.Fatalf("unexpected note detail: %+v", noteDetail)
	}
	notePatchBody, _ := json.Marshal(map[string]any{
		"action": "edit", "body": "<b>plain text edit</b>", "selected_text": nil, "body_ref": nil, "context": nil, "context_ref": nil,
	})
	consoleCall(f.remote, router.ConsoleRequest{
		Method:  http.MethodPatch,
		Path:    "/api/v1/annotations/" + noteID,
		Headers: map[string]string{"Content-Type": "application/json", "Idempotency-Key": uuid.NewString(), "If-Match": noteETag},
		Body:    notePatchBody,
	}, http.StatusOK)
	// Stale ETag on Note PATCH -> 412 Precondition Failed, then fresh ETag -> 200 OK!
	notePatchBody2, _ := json.Marshal(map[string]any{
		"action": "edit", "body": "plain text edit 2", "selected_text": nil, "body_ref": nil, "context": nil, "context_ref": nil,
	})
	consoleCall(f.remote, router.ConsoleRequest{
		Method:  http.MethodPatch,
		Path:    "/api/v1/annotations/" + noteID,
		Headers: map[string]string{"Content-Type": "application/json", "Idempotency-Key": uuid.NewString(), "If-Match": noteETag},
		Body:    notePatchBody2,
	}, http.StatusPreconditionFailed)
	noteDetail2 := consoleCall(f.remote, router.ConsoleRequest{Method: http.MethodGet, Path: "/api/v1/annotations/" + noteID}, http.StatusOK)
	noteETag2, _ := noteDetail2["etag"].(string)
	consoleCall(f.remote, router.ConsoleRequest{
		Method:  http.MethodPatch,
		Path:    "/api/v1/annotations/" + noteID,
		Headers: map[string]string{"Content-Type": "application/json", "Idempotency-Key": uuid.NewString(), "If-Match": noteETag2},
		Body:    notePatchBody2,
	}, http.StatusOK)
	consoleCall(f.remote, router.ConsoleRequest{Method: http.MethodGet, Path: "/api/v1/annotations/" + noteID + "/history"}, http.StatusOK)
	consoleCall(f.remote, router.ConsoleRequest{Method: http.MethodGet, Path: "/api/v1/versions/" + verID + "/annotations"}, http.StatusOK)

	// Step-Up + DeleteNote via LibraryPanel!
	if unstepped := panelCall(f.desktop, "NoteDeletePreview", map[string]any{"annotation_id": noteID}, http.StatusForbidden); unstepped["code"] != "STEP_UP_REQUIRED" {
		t.Fatalf("unstepped NoteDeletePreview expected STEP_UP_REQUIRED, got %+v", unstepped)
	}
	stepUp(f.desktop)
	notePreview := panelCall(f.desktop, "NoteDeletePreview", map[string]any{"annotation_id": noteID}, http.StatusOK)
	panelCall(f.desktop, "DeleteNote", map[string]any{"reference": notePreview["reference"], "confirmed": true}, http.StatusOK)
	if out := panelCall(f.desktop, "GetMutationOutcome", map[string]any{"reference": notePreview["reference"]}, http.StatusOK); out["state"] != "completed" {
		t.Fatalf("DeleteNote did not reconcile: %+v", out)
	}

	// =========================================================================
	// Category 4: drafts_maintenance
	// =========================================================================
	catDraftsChecks := []string{}
	seedDraft := func(name string) (string, string) {
		t.Helper()
		openOut := runCLI(callerDir, "", "authoring", "open", "--project", unfiledProjectID, "--operation-id", uuid.NewString(),
			"--profile", "e32", "--data-dir", dataDir, "--client-dir", clientDir, "--credential", credFile, "--json", "--no-input")
		var openEnv struct {
			Data json.RawMessage `json:"data"`
		}
		var openData struct {
			AbsolutePath string `json:"absolute_path"`
		}
		if err := json.Unmarshal(openOut, &openEnv); err != nil || json.Unmarshal(openEnv.Data, &openData) != nil || openData.AbsolutePath == "" {
			t.Fatalf("authoring open failed: %s", openOut)
		}
		openFile := filepath.Join(workRoot, "open-"+uuid.NewString()+".json")
		if err := os.WriteFile(openFile, openEnv.Data, 0o600); err != nil {
			t.Fatal(err)
		}
		draftHTML := fmt.Sprintf("<!doctype html><html><body><h1>%s</h1></body></html>", name)
		if err := os.WriteFile(filepath.Join(openData.AbsolutePath, "index.html"), []byte(draftHTML), 0o600); err != nil {
			t.Fatal(err)
		}
		runCLI(callerDir, "", "authoring", "submit", "--input", openFile, "--name", name, "--operation-id", uuid.NewString(),
			"--profile", "e32", "--data-dir", dataDir, "--client-dir", clientDir, "--credential", credFile, "--json", "--no-input")
		dl := time.Now().Add(20 * time.Second)
		for time.Now().Before(dl) {
			list := consoleCall(f.desktop, router.ConsoleRequest{Method: http.MethodGet, Path: "/api/v1/drafts"}, http.StatusOK)
			for _, item := range list["items"].([]any) {
				m := item.(map[string]any)
				if m["title"] == name && m["state"] == "ready" {
					id, _ := m["draft_id"].(string)
					etag, _ := m["etag"].(string)
					return id, etag
				}
			}
			time.Sleep(40 * time.Millisecond)
		}
		t.Fatalf("draft %q did not reach state=ready", name)
		return "", ""
	}
	draft1ID, draft1ETag := seedDraft("E32 Draft Publish")
	draft2ID, draft2ETag := seedDraft("E32 Draft Reject")

	// Remote Draft list/detail/files read!
	consoleCall(f.remote, router.ConsoleRequest{Method: http.MethodGet, Path: "/api/v1/drafts"}, http.StatusOK)
	d1Detail := consoleCall(f.remote, router.ConsoleRequest{Method: http.MethodGet, Path: "/api/v1/drafts/" + draft1ID}, http.StatusOK)
	if et, _ := d1Detail["etag"].(string); et != "" {
		draft1ETag = et
	}
	d1Rev := int64(1)
	if revNum, ok := d1Detail["revision"].(float64); ok && revNum >= 1 {
		d1Rev = int64(revNum)
	}
	consoleCall(f.remote, router.ConsoleRequest{Method: http.MethodGet, Path: fmt.Sprintf("/api/v1/drafts/%s/files?revision=%d", draft1ID, d1Rev)}, http.StatusOK)
	catDraftsChecks = append(catDraftsChecks, "Drafts list, detail, and files verified on Desktop and Remote")

	// Draft preview /rd/ on DesktopLibrary AND Remote!
	dBootDesktopRaw := libGrantCall(grantDoc.Grant, api.LibraryPrefix+"ReadBootstrap", map[string]any{"draft_id": draft1ID, "revision": d1Rev, "page": "index.html"}, http.StatusOK)
	var dBootDesktop struct {
		ContentOriginsKey string `json:"policy_key"`
	}
	_ = json.Unmarshal(dBootDesktopRaw, &dBootDesktop)
	dOpenDesktopRaw := libGrantCall(grantDoc.Grant, api.LibraryPrefix+"Open", map[string]any{
		"draft_id": draft1ID, "if_match": draft1ETag, "page": "index.html",
		"content_origins_key": dBootDesktop.ContentOriginsKey, "key": uuid.NewString(),
	}, http.StatusCreated)
	var dOpenedDesktop router.RenderSession
	if err := json.Unmarshal(dOpenDesktopRaw, &dOpenedDesktop); err != nil || !strings.HasPrefix(dOpenedDesktop.EntryURL, "/rd/") {
		t.Fatalf("desktop draft Open invalid: %s", dOpenDesktopRaw)
	}
	if dst, dhdr, dbody := fetchSandbox(plainClient, libraryOrigin+dOpenedDesktop.EntryURL, "", "iframe"); dst != http.StatusOK || !strings.Contains(dhdr.Get("Content-Security-Policy"), "sandbox ") || !bytes.Contains(dbody, []byte("E32 Draft Publish")) {
		t.Fatalf("desktop /rd/ preview failed: status=%d hdr=%+v", dst, dhdr)
	}
	libGrantCall(grantDoc.Grant, api.LibraryPrefix+"Close", map[string]any{
		"draft_id": draft1ID, "session_id": dOpenedDesktop.Session,
	}, http.StatusNoContent)

	dBootRemoteRaw, _ := postJSON(f.remote, api.LibraryPrefix+"ReadBootstrap", map[string]any{"draft_id": draft1ID, "revision": d1Rev, "page": "index.html"}, http.StatusOK)
	var dBootRemote struct {
		ContentOriginsKey string `json:"policy_key"`
	}
	_ = json.Unmarshal(dBootRemoteRaw, &dBootRemote)
	dOpenRemoteRaw, _ := postJSON(f.remote, api.LibraryPrefix+"Open", map[string]any{
		"draft_id": draft1ID, "if_match": draft1ETag, "page": "index.html",
		"content_origins_key": dBootRemote.ContentOriginsKey, "key": uuid.NewString(),
	}, http.StatusCreated)
	var dOpenedRemote router.RenderSession
	if err := json.Unmarshal(dOpenRemoteRaw, &dOpenedRemote); err != nil || !strings.HasPrefix(dOpenedRemote.EntryURL, "/rd/") {
		t.Fatalf("remote draft Open invalid: %s", dOpenRemoteRaw)
	}
	if rdst, rdhdr, rdbody := fetchSandbox(f.remote.client, f.remote.base+dOpenedRemote.EntryURL, remoteHost, "iframe"); rdst != http.StatusOK || !strings.Contains(rdhdr.Get("Content-Security-Policy"), "sandbox ") || !bytes.Contains(rdbody, []byte("E32 Draft Publish")) {
		t.Fatalf("remote /rd/ preview failed: status=%d hdr=%+v", rdst, rdhdr)
	}
	postJSON(f.remote, api.LibraryPrefix+"Close", map[string]any{
		"draft_id": draft1ID, "session_id": dOpenedRemote.Session,
	}, http.StatusNoContent)
	catDraftsChecks = append(catDraftsChecks, "Draft preview /rd/ verified on DesktopLibrary and Remote with sandbox CSP and clean Close")

	// Remote 403 fail-closed on PATCH /api/v1/drafts/{id} and NativeReplaceDraft with 0 upstream UDS calls.
	beforeRemoteDraftWrite := proxy.count()
	consoleCall(f.remote, router.ConsoleRequest{
		Method:  http.MethodPatch,
		Path:    "/api/v1/drafts/" + draft1ID,
		Headers: map[string]string{"Content-Type": "application/json", "Idempotency-Key": uuid.NewString(), "If-Match": draft1ETag},
		Body:    json.RawMessage(`{"title":"Blocked Remote Patch"}`),
	}, http.StatusForbidden)
	postJSON(f.remote, api.LibraryPanelPrefix+"NativeReplaceDraft", map[string]any{"draft_id": draft1ID, "if_match": draft1ETag}, http.StatusForbidden)
	if delta := proxy.count() - beforeRemoteDraftWrite; delta != 0 {
		t.Fatalf("remote draft PATCH / NativeReplaceDraft made %d upstream UDS calls, want 0", delta)
	}
	catDraftsChecks = append(catDraftsChecks, "remote PATCH /api/v1/drafts/{id} and NativeReplaceDraft failed closed HTTP 403 with 0 upstream UDS calls")

	// Publish Draft 1 & Reject Draft 2!
	pubData := consoleCall(f.remote, router.ConsoleRequest{
		Method:  http.MethodPost,
		Path:    "/api/v1/drafts/" + draft1ID + "/publish",
		Headers: map[string]string{"Content-Type": "application/json", "Idempotency-Key": uuid.NewString(), "If-Match": draft1ETag},
		Body:    json.RawMessage(`{}`),
	}, http.StatusOK)
	if pubData["state"] != "published" || pubData["published_version_id"] == "" {
		t.Fatalf("draft publish unexpected response: %+v", pubData)
	}
	d2Detail := consoleCall(f.remote, router.ConsoleRequest{Method: http.MethodGet, Path: "/api/v1/drafts/" + draft2ID}, http.StatusOK)
	if et, _ := d2Detail["etag"].(string); et != "" {
		draft2ETag = et
	}
	rejData := consoleCall(f.remote, router.ConsoleRequest{
		Method:  http.MethodPost,
		Path:    "/api/v1/drafts/" + draft2ID + "/reject",
		Headers: map[string]string{"Content-Type": "application/json", "Idempotency-Key": uuid.NewString(), "If-Match": draft2ETag},
		Body:    json.RawMessage(`{}`),
	}, http.StatusOK)
	if rejData["state"] != "rejected" {
		t.Fatalf("draft reject unexpected response: %+v", rejData)
	}
	catDraftsChecks = append(catDraftsChecks, "Draft publish (state=published, published_version_id) and reject (state=rejected) verified")

	// Maintenance Jobs list/detail/cancel!
	jobsData := consoleCall(f.remote, router.ConsoleRequest{Method: http.MethodGet, Path: "/api/v1/jobs"}, http.StatusOK)
	jobItems, _ := jobsData["items"].([]any)
	if len(jobItems) == 0 {
		t.Fatalf("expected >=1 job in GET /api/v1/jobs after import & draft submit")
	}
	firstJobID, _ := jobItems[0].(map[string]any)["job_id"].(string)
	consoleCall(f.remote, router.ConsoleRequest{Method: http.MethodGet, Path: "/api/v1/jobs/" + firstJobID}, http.StatusOK)
	// Exercise post-jobs-id-cancel through LibraryConsole: accepts either 200
	// (live job cancelling/cancelled) or 409 (already terminal job conflict).
	advanceBudget()
	cancelCtx, cancelCancel := context.WithTimeout(t.Context(), 10*time.Second)
	cancelResp, err := f.remote.post(cancelCtx, t, api.LibraryConsolePath, router.ConsoleRequest{
		Method:  http.MethodPost,
		Path:    "/api/v1/jobs/" + firstJobID + "/cancel",
		Headers: map[string]string{"Content-Type": "application/json", "Idempotency-Key": uuid.NewString()},
		Body:    json.RawMessage(`{}`),
	}, nil)
	cancelCancel()
	if err != nil {
		t.Fatalf("post-jobs-id-cancel failed: %v", err)
	}
	cancelRaw, _ := io.ReadAll(cancelResp.Body)
	_ = cancelResp.Body.Close()
	if cancelResp.StatusCode != http.StatusOK && cancelResp.StatusCode != http.StatusConflict {
		t.Fatalf("post-jobs-id-cancel status=%d want 200 or 409 body=%s", cancelResp.StatusCode, cancelRaw)
	}
	catDraftsChecks = append(catDraftsChecks, fmt.Sprintf("Maintenance jobs GET /api/v1/jobs, GET /api/v1/jobs/{id}, and POST /api/v1/jobs/{id}/cancel wired (HTTP %d)", cancelResp.StatusCode))

	// =========================================================================
	// Category 5: epic012_wiki_manager
	// =========================================================================
	catWikiChecks := []string{}
	localIDRaw, _ := postJSON(f.local, api.LibraryConsoleIdentityPath, map[string]any{}, http.StatusOK)
	remoteIDRaw, _ := postJSON(f.remote, api.LibraryConsoleIdentityPath, map[string]any{}, http.StatusOK)
	if !strings.Contains(string(localIDRaw), `"local_ingress":true`) || !strings.Contains(string(remoteIDRaw), `"local_ingress":false`) {
		t.Fatalf("ConsoleIdentity local_ingress mismatch: local=%s remote=%s", localIDRaw, remoteIDRaw)
	}
	for label, br := range map[string]platformBrowser{"local": f.local, "desktop": f.desktop} {
		prov := managerCall(br, "GetProviders", map[string]any{}, http.StatusOK)
		if prov["ai_enabled"] != false {
			t.Fatalf("GetProviders (%s) unexpected ai_enabled: %+v", label, prov)
		}
		pers := managerCall(br, "GetPersonas", map[string]any{}, http.StatusOK)
		if _, hasRoles := pers["role_contracts"]; !hasRoles {
			t.Fatalf("GetPersonas (%s) missing role_contracts: %+v", label, pers)
		}
		for _, listAct := range []string{"ListRuns", "ListProposals", "ListNotes"} {
			res := managerCall(br, listAct, map[string]any{}, http.StatusOK)
			if _, hasItems := res["items"]; !hasItems {
				t.Fatalf("%s (%s) missing items: %+v", listAct, label, res)
			}
		}
	}
	missingID := uuid.NewString()
	stepUp(f.local)
	for _, tc := range []struct {
		method  string
		payload map[string]any
	}{
		{"GetNote", map[string]any{"note_id": missingID}},
		{"GetProposal", map[string]any{"proposal_id": missingID}},
		{"DeleteNote", map[string]any{"note_id": missingID, "confirmed": true}},
	} {
		res := managerCall(f.local, tc.method, tc.payload, http.StatusNotFound)
		if res["code"] != "NOT_FOUND" {
			t.Fatalf("manager %s expected 404 NOT_FOUND, got %+v", tc.method, res)
		}
	}
	admitRes := managerCall(f.local, "AdmitRun", map[string]any{
		"include_library": true, "key": uuid.NewString(), "confirmed": true,
	}, http.StatusServiceUnavailable)
	if admitRes["code"] != "FEATURE_NOT_READY" {
		t.Fatalf("manager AdmitRun expected 503 FEATURE_NOT_READY, got %+v", admitRes)
	}
	catWikiChecks = append(catWikiChecks, "Mac-local (Local + Desktop) /gul.v2.LibraryManager/* GetProviders, GetPersonas, ListRuns, ListProposals, ListNotes, 3-field 404 NOT_FOUND, and 503 FEATURE_NOT_READY verified")

	// Remote 403 fail-closed across ALL 12 LibraryManager endpoints with 0 upstream UDS calls!
	beforeRemoteMgr := proxy.count()
	allManagerMethods := []string{
		"GetProviders", "GetPersonas", "ListRuns", "GetAttemptAudit",
		"ListProposals", "GetProposal", "ListNotes", "GetNote",
		"AdmitRun", "ApproveProposal", "DeleteNote", "GetOperationOutcome",
	}
	for _, method := range allManagerMethods {
		postJSON(f.remote, api.LibraryManagerPrefix+method, map[string]any{}, http.StatusForbidden)
	}
	remoteManagerUpstream := proxy.count() - beforeRemoteMgr
	if remoteManagerUpstream != 0 {
		t.Fatalf("remote LibraryManager dispatched %d upstream UDS calls, want 0", remoteManagerUpstream)
	}
	catWikiChecks = append(catWikiChecks, "Remote HTTP 403 fail-closed verified across all 12 /gul.v2.LibraryManager/* endpoints with 0 upstream UDS calls")

	// post-local-v1-manager-mcp-tool (local_only) blocked on ALL ingresses with 0 upstream UDS calls!
	beforeMCP := proxy.count()
	for _, br := range []platformBrowser{f.local, f.desktop, f.remote} {
		br.invokeNoPace(t, router.Request{Tool: domain.ToolHaeryong, Operation: "post-local-v1-manager-mcp-tool"}, http.StatusForbidden)
		consoleCall(br, router.ConsoleRequest{Method: http.MethodPost, Path: "/local/v1/manager/mcp-tool", Body: json.RawMessage(`{}`)}, http.StatusBadRequest)
	}
	mcpUpstream := proxy.count() - beforeMCP
	if mcpUpstream != 0 {
		t.Fatalf("post-local-v1-manager-mcp-tool dispatched %d upstream UDS calls, want 0", mcpUpstream)
	}
	catWikiChecks = append(catWikiChecks, "post-local-v1-manager-mcp-tool (local_only) blocked on Local, Desktop, and Remote (Invoke 403 / Console 400) with 0 upstream UDS calls")

	// =========================================================================
	// Category 6: settings
	// =========================================================================
	catSettingsChecks := []string{}
	cfgBefore := panelCall(f.desktop, "GetConfiguration", map[string]any{}, http.StatusOK)
	retention := cfgBefore["retention"].(map[string]any)
	retention["trash"] = "7d"
	cfgPlan := panelCall(f.desktop, "ConfigurationPlan", map[string]any{
		"config_revision": cfgBefore["config_revision"], "retention": retention, "confirmed": false,
	}, http.StatusOK)
	panelCall(f.desktop, "ConfigurationCommit", map[string]any{"reference": cfgPlan["reference"], "confirmed": true}, http.StatusOK)
	if out := panelCall(f.desktop, "GetConfigurationOutcome", map[string]any{"reference": cfgPlan["reference"]}, http.StatusOK); out["state"] != "completed" {
		t.Fatalf("ConfigurationCommit did not reconcile: %+v", out)
	}
	cfgAfter := panelCall(f.desktop, "GetConfiguration", map[string]any{}, http.StatusOK)
	if cfgAfter["config_revision"] == cfgBefore["config_revision"] || cfgAfter["retention"].(map[string]any)["trash"] != "7d" {
		t.Fatalf("configuration readback did not advance: before=%+v after=%+v", cfgBefore, cfgAfter)
	}
	beforeRemoteCfg := proxy.count()
	postJSON(f.remote, api.LibraryPanelPrefix+"GetConfiguration", map[string]any{}, http.StatusForbidden)
	postJSON(f.remote, api.LibraryPanelPrefix+"ConfigurationPlan", map[string]any{}, http.StatusForbidden)
	postJSON(f.remote, api.LibraryPanelPrefix+"ConfigurationCommit", map[string]any{}, http.StatusForbidden)
	f.remote.invokeNoPace(t, router.Request{Tool: domain.ToolHaeryong, Operation: "get-configuration"}, http.StatusForbidden)
	remoteSettingsUpstream := proxy.count() - beforeRemoteCfg
	if remoteSettingsUpstream != 0 {
		t.Fatalf("remote settings admin_config dispatched %d upstream UDS calls, want 0", remoteSettingsUpstream)
	}
	catSettingsChecks = append(catSettingsChecks,
		"Desktop GetConfiguration -> ConfigurationPlan -> ConfigurationCommit -> GetConfigurationOutcome advanced config_revision and retention.trash=7d",
		"Remote admin_config endpoints failed closed HTTP 403 with 0 upstream UDS calls",
	)

	// =========================================================================
	// Category 7: lifecycle
	// =========================================================================
	trashPlan := panelCall(f.desktop, "LifecyclePlan", map[string]any{"document_id": docID, "operation": "trash"}, http.StatusOK)
	// Confirm live 3-part page_position item (<principal>/<version>/index.html) passed lifecyclePanelView!
	sawPagePositionItem := false
	if planItems, ok := trashPlan["items"].([]any); ok {
		for _, rawItem := range planItems {
			m, _ := rawItem.(map[string]any)
			if m["kind"] == "page_position" {
				if idStr, _ := m["id"].(string); strings.HasSuffix(idStr, "/"+verID+"/index.html") {
					sawPagePositionItem = true
				}
			}
		}
	}
	if !sawPagePositionItem {
		t.Fatalf("expected live page_position 3-part item (<principal>/%s/index.html) in LifecyclePlan items: %+v", verID, trashPlan["items"])
	}
	panelCall(f.desktop, "LifecycleCommit", map[string]any{"reference": trashPlan["reference"], "confirmed": true}, http.StatusOK)
	trashPage := panelCall(f.desktop, "GetTrash", map[string]any{}, http.StatusOK)
	trashRaw, _ := json.Marshal(trashPage["items"])
	if !bytes.Contains(trashRaw, []byte(docID)) {
		t.Fatalf("trashed document %s missing from GetTrash: %s", docID, trashRaw)
	}
	purgePlan := panelCall(f.desktop, "LifecyclePlan", map[string]any{"document_id": docID, "operation": "purge"}, http.StatusOK)
	if purgePlan["to_lifecycle"] != "purged" {
		t.Fatalf("unexpected purge plan: %+v", purgePlan)
	}
	purgeCommit := panelCall(f.desktop, "LifecycleCommit", map[string]any{"reference": purgePlan["reference"], "confirmed": true}, http.StatusOK)
	purgeJobID, _ := purgeCommit["job_id"].(string)
	if !contracts.ConsoleUUID(purgeJobID) {
		t.Fatalf("purge commit missing job_id: %+v", purgeCommit)
	}
	purgeDeadline := time.Now().Add(10 * time.Second)
	for {
		obs := panelCall(f.desktop, "GetMutationOutcome", map[string]any{"reference": purgePlan["reference"]}, http.StatusOK)
		job, _ := obs["job"].(map[string]any)
		progress, _ := job["result"].(map[string]any)
		protectedGC := job["state"] == "paused" && progress["metadata_removed"] == true && progress["stage"] == "gc" && progress["reason"] == "protected"
		if job["job_id"] == purgeJobID && (job["state"] == "completed" || protectedGC) {
			break
		}
		if time.Now().After(purgeDeadline) {
			t.Fatalf("purge job did not reach completed or protected GC: %+v", obs)
		}
		time.Sleep(150 * time.Millisecond)
	}
	afterPurge := panelCall(f.desktop, "GetTrash", map[string]any{}, http.StatusOK)
	if afterRaw, _ := json.Marshal(afterPurge["items"]); bytes.Contains(afterRaw, []byte(docID)) {
		t.Fatalf("purged document %s still listed in GetTrash", docID)
	}
	// Remote read-only GetTrash succeeds (remote: true), while unstepped remote
	// LifecyclePlan/LifecycleCommit and direct Cockpit/Invoke bypass fail closed 403 with 0 upstream UDS calls!
	panelCall(f.remote, "GetTrash", map[string]any{}, http.StatusOK)
	beforeRemoteLifecycle := proxy.count()
	if res := panelCall(f.remote, "LifecyclePlan", map[string]any{"document_id": docID, "operation": "trash"}, http.StatusForbidden); res["code"] != "STEP_UP_REQUIRED" {
		t.Fatalf("unstepped remote LifecyclePlan expected STEP_UP_REQUIRED, got %+v", res)
	}
	if res := panelCall(f.remote, "LifecycleCommit", map[string]any{"reference": "ref", "confirmed": true}, http.StatusForbidden); res["code"] != "STEP_UP_REQUIRED" {
		t.Fatalf("unstepped remote LifecycleCommit expected STEP_UP_REQUIRED, got %+v", res)
	}
	f.remote.invokeNoPace(t, router.Request{Tool: domain.ToolHaeryong, Operation: "lifecycle-plan-commit"}, http.StatusForbidden)
	remoteLifecycleUpstream := proxy.count() - beforeRemoteLifecycle
	if remoteLifecycleUpstream != 0 {
		t.Fatalf("remote unstepped/bypass lifecycle calls dispatched %d upstream UDS calls, want 0", remoteLifecycleUpstream)
	}

	categories = []e32CategoryResult{
		e32MakeCategory("library_search_reader", "Library, Search, Published Reader & Reading Position", []e32SubItemResult{
			{ID: "library", Status: "Pass", Evidence: "catalog GET /api/v1/projects and /api/v1/documents verified"},
			{ID: "search", Status: "Pass", Evidence: "library-search FTS returned imported document"},
			{ID: "reader", Status: "Pass", Evidence: "/r/ opaque-sandbox proxy + /__haeryong/loader.js + ReadBootstrap + Close verified on DesktopLibrary and Remote (top-level nav blocked 403)"},
			{ID: "files", Status: "Pass", Evidence: "GET /api/v1/versions/{id}/files verified (including nested/note.txt from directory import)"},
			{ID: "context", Status: "Indeterminate", ScopeNote: "not_exercised_in_preflight", Evidence: "DesktopLibrary Context/ContextStage routes were not exercised in this preflight"},
			{ID: "versions", Status: "Pass", Evidence: "GET /api/v1/documents/{id}/versions and GET /api/v1/versions/{id} verified"},
			{ID: "links", Status: "Pass", Evidence: "GET /api/v1/versions/{id}/references and /backlinks verified"},
			{ID: "source_evidence", Status: "Fail", ScopeNote: "absent_in_gul_d16_allowlist", Evidence: "source-evidence route is not exposed in Gul D16 allowlist; requires owner disposition prior to Haeryong TASK-015-01"},
		}),
		e32MakeCategory("review_revisit_notes", "Review CAS, Revisit CAS, Reading State & Inline Plain-Text Notes", []e32SubItemResult{
			{ID: "review_cas", Status: "Pass", Evidence: "Review GET/PUT (If-None-Match: *), stale If-Match 412 conflict, fresh If-Match 200, and review/history verified"},
			{ID: "revisit_cas", Status: "Pass", Evidence: "Revisit GET/PUT (If-None-Match: *), stale If-Match 412 conflict, and fresh If-Match 200 verified"},
			{ID: "notes_inline_and_delete", Status: "Pass", Evidence: "Notes POST/GET/PATCH (If-Match), stale If-Match 412 conflict, fresh If-Match 200, history, and stepped-up NoteDeletePreview/DeleteNote/GetMutationOutcome verified"},
			{ID: "reading_state", Status: "Pass", Evidence: "SaveReadingPosition + GET reading-position (exists=true) and SavePagePosition + ReadPagePosition (exists=true) verified"},
		}),
		e32MakeCategory("import_download", "Local Import/Upload & Safe Attachment Download", []e32SubItemResult{
			{ID: "native_import", Status: "Pass", Evidence: strings.Join(catImportChecks[:2], "; ") + "; imported version files confirmed nested/note.txt"},
			{ID: "attachment_download", Status: "Pass", Evidence: catImportChecks[2]},
			{ID: "native_save", Status: "Pass", Evidence: catImportChecks[3]},
			{ID: "complete_directory_download", Status: "Fail", ScopeNote: "absent_in_gul_d16_allowlist", Evidence: "get-versions-id-package is not routed in Gul (Gul supports single-file attachment download per INIT-08 §5.1 while EPIC-015.md names complete result directory download); requires Master owner disposition prior to Haeryong TASK-015-01"},
		}),
		e32MakeCategory("drafts_maintenance", "Drafts Preview/Publish/Reject & Maintenance Jobs", []e32SubItemResult{
			{ID: "drafts", Status: "Pass", Evidence: strings.Join(catDraftsChecks[:4], "; ")},
			{ID: "maintenance_jobs", Status: "Pass", Evidence: catDraftsChecks[4]},
			{ID: "question", Status: "Fail", ScopeNote: "absent_in_gul_d16_allowlist", Evidence: "question flow is not exposed in Gul D16 allowlist (CLI/MCP-retained); requires owner disposition prior to Haeryong TASK-015-01"},
			{ID: "generation", Status: "Fail", ScopeNote: "absent_in_gul_d16_allowlist", Evidence: "generation flow is not exposed in Gul D16 allowlist (CLI/MCP-retained); requires owner disposition prior to Haeryong TASK-015-01"},
		}),
		e32MakeCategory("epic012_wiki_manager", "EPIC-012 Wiki Manager (Mac-Local + Remote 403 + local_only)", []e32SubItemResult{
			{ID: "mac_local_endpoints", Status: "Pass", Evidence: catWikiChecks[0]},
			{ID: "remote_and_local_only_guards", Status: "Pass", Evidence: strings.Join(catWikiChecks[1:], "; ")},
			{ID: "live_ai_populated_records", Status: "Indeterminate", ScopeNote: "unverified_without_live_dolgorae_llm", Evidence: "AI-populated run, attempt audit, proposal approve, and note records are unverified without a live Dolgorae LLM session; requires live-LLM or fixture disposition"},
		}),
		e32MakeCategory("settings", "Library Settings & Retention Configuration (admin_config)", []e32SubItemResult{
			{ID: "retention_config", Status: "Pass", Evidence: strings.Join(catSettingsChecks, "; ")},
			{ID: "sessions_sources_backup_ai_switch", Status: "Fail", ScopeNote: "absent_in_gul_retention_only_settings_panel", Evidence: "sessions, sources, backup_status, and ai_switch settings are not exposed in Gul retention-only Settings panel; requires owner disposition prior to Haeryong TASK-015-01"},
		}),
		e32MakeCategory("lifecycle", "Trash Listing & Lifecycle Trash/Purge Plan/Commit", []e32SubItemResult{
			{ID: "trash_and_purge", Status: "Pass", Evidence: "Desktop LifecyclePlan(trash) incl. live 3-part page_position item -> LifecycleCommit -> GetTrash -> LifecyclePlan(purge) -> LifecycleCommit -> GetMutationOutcome verified; Remote GetTrash 200, unstepped remote LifecyclePlan/LifecycleCommit 403 STEP_UP_REQUIRED and direct Invoke bypass 403 with 0 upstream calls"},
			{ID: "restore_and_archive", Status: "Fail", ScopeNote: "absent_in_gul_lifecycle_allowlist", Evidence: "restore and archive lifecycle operations are not exposed in Gul library_panel_confirmation.go allowlist; requires owner disposition prior to Haeryong TASK-015-01"},
		}),
	}

	totalUDS := proxy.count()
	audit = map[string]any{
		"total_audited_uds_calls":                  totalUDS,
		"remote_manager_upstream_calls":            remoteManagerUpstream,
		"remote_import_upstream_calls":             remoteImportUpstream,
		"remote_settings_upstream_calls":           remoteSettingsUpstream,
		"remote_lifecycle_upstream_calls":          remoteLifecycleUpstream,
		"local_only_mcp_tool_upstream_calls":       mcpUpstream,
		"top_level_render_document_blocked_status": http.StatusForbidden,
		"live_page_position_lifecycle_item_proven": sawPagePositionItem,
	}
	stopAll = func() {
		proxy.stop()
		stopDaemon()
	}
	measureCleanup = func() map[string]any {
		return e32MeasureCleanup(daemonPID, []string{realSock, proxySock}, workRoot)
	}
	hrCounts := e32CountVerdicts(categories)
	logLine("[haeryong] EPIC-015 computed verdicts: %d Pass / %d Fail (D16/CLI-retained absent sub-items) / %d Indeterminate (%d audited UDS calls; 0 remote-blocked/local_only leaks)",
		hrCounts["Pass"], hrCounts["Fail"], hrCounts["Indeterminate"], totalUDS)
	return categories, audit, workRoot, stopAll, measureCleanup
}

func runE32SoragePreflight(t *testing.T, binSrc, realHome string, logLine func(string, ...any)) (
	journeys []e32CategoryResult,
	audit map[string]any,
	workRoot string,
	stopAll func(),
	measureCleanup func() map[string]any,
) {
	var err error
	workRoot, err = os.MkdirTemp("/private/tmp", "e32sr-*")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(workRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	workRoot, err = filepath.EvalSymlinks(workRoot)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(workRoot) })

	binCopy := filepath.Join(workRoot, "sorage")
	rawBin, err := os.ReadFile(binSrc)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(binCopy, rawBin, 0o700); err != nil {
		t.Fatal(err)
	}

	homeDir := filepath.Join(workRoot, "h")
	sorageHome := filepath.Join(workRoot, "s")
	tmpDir := filepath.Join(workRoot, "t")
	senderDir := filepath.Join(workRoot, "ws", "alpha")
	recipientDir := filepath.Join(workRoot, "ws", "beta")
	proxyRoot := filepath.Join(workRoot, "p")
	proxyRun := filepath.Join(proxyRoot, "run")
	for _, dir := range []string{homeDir, tmpDir, senderDir, recipientDir, proxyRun} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	sorageEnv := []string{
		"PATH=/usr/bin:/bin",
		"HOME=" + homeDir,
		"TMPDIR=" + tmpDir,
		"SORAGE_HOME=" + sorageHome,
		"SORAGE_WEB_SUPPRESS_OPEN=1",
	}

	port := freeLoopbackPort(t)
	runIsolatedSorage(t, binCopy, workRoot, sorageEnv, "init", "--non-interactive", "--port", strconv.Itoa(port), "--json")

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
		t.Fatalf("sorage project add alpha: %s", alphaOut)
	}
	alphaID := alphaResp.Data.Project.ID
	runIsolatedSorage(t, binCopy, workRoot, sorageEnv, "project", "add", "--name", "Beta", "--slug", "beta", "--dir", recipientDir, "--json")

	// Seed read-only Channel with 2 messages (including an HTML canary string).
	chOut := runIsolatedSorage(t, binCopy, workRoot, sorageEnv, "channel", "create", "ops-e32-preflight", "--title", "E32 Sorage Channel", "--main", "lead", "--json")
	var chResp struct {
		OK   bool `json:"ok"`
		Data struct {
			Channel struct {
				ID string `json:"id"`
			} `json:"channel"`
		} `json:"data"`
	}
	if err := json.Unmarshal(chOut, &chResp); err != nil || !chResp.OK || chResp.Data.Channel.ID == "" {
		t.Fatalf("sorage channel create: %s", chOut)
	}
	channelID := chResp.Data.Channel.ID
	runIsolatedSorage(t, binCopy, workRoot, sorageEnv, "channel", "add", "ops-e32-preflight", "worker-1", "--role", "worker", "--json")
	runIsolatedSorage(t, binCopy, workRoot, sorageEnv, "channel", "post", "ops-e32-preflight", "--from", "worker-1", "--kind", "report", "--ref", "E32-T2", "--body", "First E32 report <b>xss-canary</b>", "--json")
	runIsolatedSorage(t, binCopy, workRoot, sorageEnv, "channel", "post", "ops-e32-preflight", "--from", "worker-1", "--kind", "question", "--ref", "E32-T2", "--body", "Second E32 follow-up message", "--json")

	// Seed 3 Handoffs:
	// h1: Markdown text handoff (accept/pin/unpin + Range 200/206/416)
	// h2: HTML file attachment (safe attachment download, zero inline HTML)
	// h3: Archive/unarchive + deletion_request/deletion_approve (step-up destructive)
	sendHandoff := func(args ...string) string {
		t.Helper()
		out := runIsolatedSorage(t, binCopy, senderDir, sorageEnv, append([]string{"send"}, args...)...)
		var resp struct {
			OK   bool `json:"ok"`
			Data struct {
				Handoffs []struct {
					HandoffID string `json:"handoffId"`
				} `json:"handoffs"`
			} `json:"data"`
		}
		if err := json.Unmarshal(out, &resp); err != nil || !resp.OK || len(resp.Data.Handoffs) != 1 {
			t.Fatalf("sorage send %v: %s", args, out)
		}
		return resp.Data.Handoffs[0].HandoffID
	}
	h1ID := sendHandoff("--to", "beta", "--title", "E32 Markdown Handoff", "--body", "# E32 Handoff\n\nClick-only body verification.\n", "--json")
	htmlAttach := filepath.Join(senderDir, "e32-attach.html")
	const htmlAttachBody = "<!doctype html><html><body><script>alert('xss')</script>E32 HTML attachment</body></html>"
	if err := os.WriteFile(htmlAttach, []byte(htmlAttachBody), 0o600); err != nil {
		t.Fatal(err)
	}
	h2ID := sendHandoff("--to", "beta", "--title", "E32 HTML Attachment Handoff", "--file", htmlAttach, "--json")
	h3ID := sendHandoff("--to", "beta", "--title", "E32 Destructive Lifecycle Handoff", "--body", "For archive & stepped-up deletion test.", "--json")

	// Seed initial CLI Memo so memo.list pagination has >= 2 memos once Gul creates one!
	runIsolatedSorage(t, binCopy, workRoot, sorageEnv, "memo", "add", "--project", "alpha", "--title", "E32 Seeded Memo", "--body", "Seeded via CLI", "--json")

	// Start isolated sorage-epic028 daemon!
	runIsolatedSorage(t, binCopy, workRoot, sorageEnv, "daemon", "start", "--json")
	stateTokenPath := filepath.Join(sorageHome, "state", "api-token")
	if err := os.Chmod(stateTokenPath, 0o000); err != nil {
		t.Fatalf("chmod 0000 %s: %v", stateTokenPath, err)
	}
	unlockToken := func() { _ = os.Chmod(stateTokenPath, 0o600) }
	t.Cleanup(unlockToken)
	if _, err := os.ReadFile(stateTokenPath); !errors.Is(err, os.ErrPermission) {
		t.Fatalf("expected permission error on chmod 0000 api-token, got %v", err)
	}

	var daemonPID int
	if raw, err := os.ReadFile(serviceclient.SorageDaemonRecordPath(sorageHome)); err == nil {
		var rec serviceclient.SorageDaemonRecord
		if json.Unmarshal(raw, &rec) == nil {
			daemonPID = rec.PID
		}
	}
	var daemonStopped atomic.Bool
	stopDaemon := func() {
		if daemonStopped.Swap(true) {
			return
		}
		unlockToken()
		pid := daemonPID
		if pid <= 1 {
			if raw, err := os.ReadFile(serviceclient.SorageDaemonRecordPath(sorageHome)); err == nil {
				var rec serviceclient.SorageDaemonRecord
				if json.Unmarshal(raw, &rec) == nil {
					pid = rec.PID
					daemonPID = pid
				}
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, binCopy, "daemon", "stop", "--json")
		cmd.Dir = workRoot
		cmd.Env = sorageEnv
		stopOut, stopErr := cmd.CombinedOutput()
		if pid > 1 {
			dl := time.Now().Add(5 * time.Second)
			for time.Now().Before(dl) {
				if err := syscall.Kill(pid, 0); err != nil {
					return
				}
				time.Sleep(50 * time.Millisecond)
			}
			_ = syscall.Kill(pid, syscall.SIGKILL)
			killDL := time.Now().Add(2 * time.Second)
			for time.Now().Before(killDL) {
				if err := syscall.Kill(pid, 0); err != nil {
					break
				}
				time.Sleep(50 * time.Millisecond)
			}
			t.Errorf("sorage daemon pid %d required SIGKILL (stopErr=%v out=%s)", pid, stopErr, stopOut)
		} else if stopErr != nil {
			lower := strings.ToLower(string(stopOut))
			if !strings.Contains(lower, "not running") && !strings.Contains(lower, "no live daemon") {
				t.Errorf("sorage daemon stop failed without pid: %v (%s)", stopErr, stopOut)
			}
		}
	}
	t.Cleanup(stopDaemon)

	realSock, err := serviceclient.SorageSocketPath(sorageHome)
	if err != nil || len(realSock) > 103 {
		t.Fatalf("invalid sorage socket path %q: %v", realSock, err)
	}
	proxySock := filepath.Join(proxyRun, "daemon.sock")
	proxy := startE32UDSAuditProxy(t, proxySock, realSock)

	rawDaemon, err := os.ReadFile(serviceclient.SorageDaemonRecordPath(sorageHome))
	if err != nil {
		t.Fatal(err)
	}
	var daemonRec map[string]any
	if err := json.Unmarshal(rawDaemon, &daemonRec); err != nil {
		t.Fatal(err)
	}
	daemonRec["socketPath"] = proxySock
	proxyDaemonRaw, _ := json.Marshal(daemonRec)
	if err := os.WriteFile(filepath.Join(proxyRun, "daemon.json"), proxyDaemonRaw, 0o600); err != nil {
		t.Fatal(err)
	}

	// Boot real Gul Host and register Sorage pointing at proxyRoot.
	f := platformConfigured(t, config(t), platformSockets(t), "", func(c *Config) {
		c.CockpitServices = nil
	})
	f.desktop.save(t, sorageRegistrationPB(proxyRoot))
	if contracts.SorageContractPin != e32SorageOpenAPIDigest {
		platformRow(t, f.desktop.list(t, string(domain.ToolSorage), ""), domain.ToolSorage, domain.ToolIncompatible)
		f.remote.invokeNoPace(t, router.Request{Tool: domain.ToolSorage, Operation: "project.list"}, http.StatusConflict)
		f.desktop.invokeNoPace(t, router.Request{Tool: domain.ToolSorage, Operation: "runtime.identity"}, http.StatusConflict)
		journeys = []e32CategoryResult{
			e32MakeCategory("post_e33_pin_mismatch_fail_closed", "Post-E33 Sorage EPIC-028 Fail-Closed Guard", []e32SubItemResult{
				{ID: "pin_mismatch_incompatible", Status: "Pass", Evidence: "sorage-epic028 (5db6253e..., 74 ops) failed closed as ToolIncompatible / HTTP 409 against re-pinned EPIC-027 contract (1ff2e45e..., 71 ops)"},
			}),
		}
		audit = map[string]any{
			"total_audited_uds_calls":  proxy.count(),
			"superseded_openapi":       e32SorageOpenAPIDigest,
			"current_contract_pin":     contracts.SorageContractPin,
			"fail_closed_incompatible": true,
		}
		stopAll = func() {
			proxy.stop()
			stopDaemon()
		}
		measureCleanup = func() map[string]any {
			return e32MeasureCleanup(daemonPID, []string{realSock, proxySock}, workRoot)
		}
		logLine("[sorage] post-E33 pin mismatch guard verified: sorage-epic028 failed closed ToolIncompatible / HTTP 409")
		return journeys, audit, workRoot, stopAll, measureCleanup
	}
	platformRow(t, f.desktop.list(t, string(domain.ToolSorage), ""), domain.ToolSorage, domain.ToolCompatible)
	logLine("[sorage] registered isolated sorage-epic028 through Gul Host (ToolCompatible, state/api-token chmod 0000)")

	var remotePayloads [][]byte
	invokeRemote := func(req router.Request, wantStatus int) []byte {
		t.Helper()
		raw := f.remote.invoke(t, req, wantStatus)
		remotePayloads = append(remotePayloads, raw)
		return raw
	}
	stepUpBrowser := func(b platformBrowser) {
		t.Helper()
		f.boundaryClock.Advance(600 * time.Millisecond)
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		resp, err := b.post(ctx, t, "/gul.v2.AuthService/StepUp", map[string]any{"password": []byte(platformPassword)}, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			body, _ := io.ReadAll(resp.Body)
			t.Fatalf("StepUp status=%d body=%s", resp.StatusCode, body)
		}
	}

	// =========================================================================
	// Journey 1: uds_discovery_handshake
	// =========================================================================
	j1Checks := []string{
		"daemon.json UDS discovery (<SORAGE_HOME>/run/daemon.sock <= 103B, 0700/0600) verified with state/api-token chmod 0000",
		"live /aquarium/v1/describe + /aquarium/v1/operations handshake verified ToolCompatible against SorageContractPin (5db6253e...) and manifest (81cd77c5..., 74 ops)",
	}
	invokeRemote(router.Request{Tool: domain.ToolSorage, Operation: "runtime.identity"}, http.StatusOK)
	invokeRemote(router.Request{Tool: domain.ToolSorage, Operation: "runtime.changes"}, http.StatusOK)
	invokeRemote(router.Request{Tool: domain.ToolSorage, Operation: "project.list"}, http.StatusOK)
	invokeRemote(router.Request{Tool: domain.ToolSorage, Operation: "project.get", Arguments: router.Arguments{Params: map[string]string{"id": "alpha"}}}, http.StatusOK)

	// =========================================================================
	// Journey 2: handoffs_lifecycle
	// =========================================================================
	j2Checks := []string{}
	// Pagination (limit=1 -> non-null nextCursor -> null nextCursor)
	hPage1 := decodeInvokeResult(t, invokeRemote(router.Request{
		Tool: domain.ToolSorage, Operation: "handoff.list", Arguments: router.Arguments{Query: map[string]string{"limit": "1"}},
	}, http.StatusOK))
	var hCur string
	if hPage1.Page == nil || json.Unmarshal(hPage1.Page.NextCursor, &hCur) != nil || hCur == "" {
		t.Fatalf("handoff.list page 1 missing nextCursor: %+v", hPage1.Page)
	}
	reachedNull := false
	for range 10 {
		nextP := decodeInvokeResult(t, invokeRemote(router.Request{
			Tool: domain.ToolSorage, Operation: "handoff.list", Arguments: router.Arguments{Query: map[string]string{"limit": "1", "cursor": hCur}},
		}, http.StatusOK))
		if nextP.Page != nil && string(nextP.Page.NextCursor) == "null" {
			reachedNull = true
			break
		}
		if nextP.Page == nil || json.Unmarshal(nextP.Page.NextCursor, &hCur) != nil || hCur == "" {
			t.Fatalf("handoff.list invalid nextCursor: %+v", nextP.Page)
		}
	}
	if !reachedNull {
		t.Fatal("handoff.list did not reach explicit null nextCursor")
	}

	// Detail open metadata reads must issue 0 handoff.content calls (click-only body boundary!).
	invokeRemote(router.Request{Tool: domain.ToolSorage, Operation: "handoff.get", Arguments: router.Arguments{Params: map[string]string{"id": h1ID}}}, http.StatusOK)
	invokeRemote(router.Request{Tool: domain.ToolSorage, Operation: "handoff.artifact", Arguments: router.Arguments{Params: map[string]string{"id": h1ID}}}, http.StatusOK)
	invokeRemote(router.Request{Tool: domain.ToolSorage, Operation: "handoff.events", Arguments: router.Arguments{Params: map[string]string{"id": h1ID}}}, http.StatusOK)
	invokeRemote(router.Request{Tool: domain.ToolSorage, Operation: "handoff.review_note.get", Arguments: router.Arguments{Params: map[string]string{"id": h1ID}}}, http.StatusOK)
	for _, c := range proxy.snapshot() {
		if strings.HasSuffix(c.Path, "/content") {
			t.Fatalf("detail open unexpectedly fetched handoff.content: %+v", c)
		}
	}
	j2Checks = append(j2Checks, "handoff.list nextCursor pagination + handoff.get/artifact/events/review_note.get verified with 0 automatic handoff.content calls")

	// Explicit click-only downloads: Markdown (200/206/416) + HTML attachment (Content-Disposition: attachment, nosniff, no-store, sandbox CSP, zero inline HTML).
	mdResp, mdBody := f.remote.downloadResp(t, router.Request{
		Tool: domain.ToolSorage, Operation: "handoff.content", Arguments: router.Arguments{Params: map[string]string{"id": h1ID}},
	}, http.StatusOK)
	if !bytes.Contains(mdBody, []byte("Click-only body verification")) || !strings.HasPrefix(mdResp.Header.Get("Content-Disposition"), "attachment;") {
		t.Fatalf("markdown download unexpected: hdr=%+v body=%q", mdResp.Header, mdBody)
	}
	r206, part := f.remote.downloadResp(t, router.Request{
		Tool: domain.ToolSorage, Operation: "handoff.content",
		Arguments: router.Arguments{Params: map[string]string{"id": h1ID}, Headers: map[string]string{"Range": "bytes=0-5"}},
	}, http.StatusPartialContent)
	if len(part) != 6 || !strings.HasPrefix(r206.Header.Get("Content-Range"), "bytes 0-5/") {
		t.Fatalf("206 range unexpected: hdr=%+v", r206.Header)
	}
	r416, _ := f.remote.downloadResp(t, router.Request{
		Tool: domain.ToolSorage, Operation: "handoff.content",
		Arguments: router.Arguments{Params: map[string]string{"id": h1ID}, Headers: map[string]string{"Range": "bytes=99999-100000"}},
	}, http.StatusRequestedRangeNotSatisfiable)
	if !strings.HasPrefix(r416.Header.Get("Content-Range"), "bytes */") {
		t.Fatalf("416 range unexpected: hdr=%+v", r416.Header)
	}
	htmlResp, htmlBody := f.remote.downloadResp(t, router.Request{
		Tool: domain.ToolSorage, Operation: "handoff.content", Arguments: router.Arguments{Params: map[string]string{"id": h2ID}},
	}, http.StatusOK)
	if string(htmlBody) != htmlAttachBody ||
		!strings.HasPrefix(htmlResp.Header.Get("Content-Disposition"), "attachment;") ||
		htmlResp.Header.Get("X-Content-Type-Options") != "nosniff" ||
		htmlResp.Header.Get("Cache-Control") != "no-store" ||
		!strings.Contains(htmlResp.Header.Get("Content-Security-Policy"), "sandbox") {
		t.Fatalf("HTML attachment download missing safe headers: hdr=%+v", htmlResp.Header)
	}
	j2Checks = append(j2Checks, "explicit click-only handoff.content (200/206/416) and HTML attachment download verified with Content-Disposition: attachment, nosniff, no-store, sandbox CSP (zero inline HTML)")

	// Handoff lifecycle actions (stale 409, pin/unpin/accept, archive/unarchive, stepped-up destructive deletion_request/deletion_approve).
	readHVer := func(id string) (int, int) {
		t.Helper()
		raw := invokeRemote(router.Request{Tool: domain.ToolSorage, Operation: "handoff.get", Arguments: router.Arguments{Params: map[string]string{"id": id}}}, http.StatusOK)
		var doc struct {
			Data struct {
				Revision   int `json:"revision"`
				RowVersion int `json:"rowVersion"`
			} `json:"data"`
		}
		if err := json.Unmarshal(raw, &doc); err != nil || doc.Data.RowVersion == 0 {
			t.Fatalf("handoff.get %s failed: %s", id, raw)
		}
		return doc.Data.Revision, doc.Data.RowVersion
	}
	// Stale expectedRowVersion -> 409 conflict
	invokeRemote(router.Request{
		Tool: domain.ToolSorage, Operation: "handoff.pin",
		Arguments: router.Arguments{Params: map[string]string{"id": h1ID}, Body: json.RawMessage(`{"expectedRowVersion":999}`)},
	}, http.StatusConflict)
	_, rv1 := readHVer(h1ID)
	invokeRemote(router.Request{
		Tool: domain.ToolSorage, Operation: "handoff.pin",
		Arguments: router.Arguments{Params: map[string]string{"id": h1ID}, Body: json.RawMessage(`{"expectedRowVersion":` + strconv.Itoa(rv1) + `}`)},
	}, http.StatusOK)
	_, rv1 = readHVer(h1ID)
	invokeRemote(router.Request{
		Tool: domain.ToolSorage, Operation: "handoff.unpin",
		Arguments: router.Arguments{Params: map[string]string{"id": h1ID}, Body: json.RawMessage(`{"expectedRowVersion":` + strconv.Itoa(rv1) + `}`)},
	}, http.StatusOK)
	rev1, rv1 := readHVer(h1ID)
	acceptBody, _ := json.Marshal(map[string]any{"expectedRevision": rev1, "expectedRowVersion": rv1})
	acceptRaw := invokeRemote(router.Request{
		Tool: domain.ToolSorage, Operation: "handoff.accept",
		Arguments: router.Arguments{Params: map[string]string{"id": h1ID}, Body: acceptBody},
	}, http.StatusOK)
	if !strings.Contains(string(acceptRaw), `"accepted"`) {
		t.Fatalf("handoff.accept unexpected: %s", acceptRaw)
	}

	// Decline -> Archive -> Unarchive -> Destructive deletion_request / deletion_approve with Step-Up + confirmation on h3!
	_, rv3 := readHVer(h3ID)
	declineBody, _ := json.Marshal(map[string]any{"expectedRowVersion": rv3, "reason": "E32 preflight decline"})
	invokeRemote(router.Request{
		Tool: domain.ToolSorage, Operation: "handoff.decline",
		Arguments: router.Arguments{Params: map[string]string{"id": h3ID}, Body: declineBody},
	}, http.StatusOK)
	_, rv3 = readHVer(h3ID)
	invokeRemote(router.Request{
		Tool: domain.ToolSorage, Operation: "handoff.archive",
		Arguments: router.Arguments{Params: map[string]string{"id": h3ID}, Body: json.RawMessage(`{"expectedRowVersion":` + strconv.Itoa(rv3) + `}`)},
	}, http.StatusOK)
	_, rv3 = readHVer(h3ID)
	invokeRemote(router.Request{
		Tool: domain.ToolSorage, Operation: "handoff.unarchive",
		Arguments: router.Arguments{Params: map[string]string{"id": h3ID}, Body: json.RawMessage(`{"expectedRowVersion":` + strconv.Itoa(rv3) + `}`)},
	}, http.StatusOK)
	_, rv3 = readHVer(h3ID)
	delReqBody, _ := json.Marshal(map[string]any{"expectedRowVersion": rv3, "reason": "E32 preflight cleanup"})
	invokeRemote(router.Request{
		Tool: domain.ToolSorage, Operation: "handoff.deletion_request",
		Arguments: router.Arguments{Params: map[string]string{"id": h3ID}, Body: delReqBody},
	}, http.StatusOK)
	_, rv3 = readHVer(h3ID)
	delApproveBody, _ := json.Marshal(map[string]any{"expectedRowVersion": rv3, "confirm": true})
	// Unstepped destructive deletion_approve fails closed 403!
	invokeRemote(router.Request{
		Tool: domain.ToolSorage, Operation: "handoff.deletion_approve",
		Arguments: router.Arguments{Params: map[string]string{"id": h3ID}, Body: delApproveBody},
		Confirmed: true,
	}, http.StatusForbidden)
	// Step up remote browser, then unconfirmed still fails 403, then confirmed succeeds 200!
	stepUpBrowser(f.remote)
	invokeRemote(router.Request{
		Tool: domain.ToolSorage, Operation: "handoff.deletion_approve",
		Arguments: router.Arguments{Params: map[string]string{"id": h3ID}, Body: delApproveBody},
		Confirmed: false,
	}, http.StatusForbidden)
	invokeRemote(router.Request{
		Tool: domain.ToolSorage, Operation: "handoff.deletion_approve",
		Arguments: router.Arguments{Params: map[string]string{"id": h3ID}, Body: delApproveBody},
		Confirmed: true,
	}, http.StatusOK)
	j2Checks = append(j2Checks, "Handoff stale-version 409, pin/unpin/accept, archive/unarchive, and stepped-up+confirmed deletion_request/deletion_approve verified")

	// Item 14 Option A: CLI/MCP-owned compose/upload/revise + project.create + diagnostics.get blocked 403 with 0 upstream UDS calls!
	beforeUnbound := proxy.count()
	for _, op := range []string{
		"handoff.upload", "handoff.import_path", "handoff.revise.upload",
		"handoff.revise.path", "handoff.revise.no_change", "project.create", "diagnostics.get",
	} {
		invokeRemote(router.Request{Tool: domain.ToolSorage, Operation: op}, http.StatusForbidden)
	}
	unboundUpstream := proxy.count() - beforeUnbound
	if unboundUpstream != 0 {
		t.Fatalf("unbound Item-14/CLI-owned ops dispatched %d upstream UDS calls, want 0", unboundUpstream)
	}
	j2Checks = append(j2Checks, "Item 14 Option A CLI/MCP-owned compose/upload/revise, project.create, and diagnostics.get failed closed HTTP 403 with 0 upstream UDS calls")

	// =========================================================================
	// Journey 3: memos_recovery
	// =========================================================================
	j3Checks := []string{}
	memoKey := uuid.NewString()
	memoAddBody, _ := json.Marshal(map[string]any{
		"projectId": alphaID, "title": "E32 Router Memo", "body": "Initial body for E32 recovery check",
	})
	memoAddRaw := invokeRemote(router.Request{
		Tool: domain.ToolSorage, Operation: "memo.add", Key: memoKey,
		Arguments: router.Arguments{Body: memoAddBody},
	}, http.StatusOK)
	var mAddDoc struct {
		Data struct {
			Memo struct {
				ID         string `json:"id"`
				RowVersion int    `json:"rowVersion"`
			} `json:"memo"`
		} `json:"data"`
	}
	if err := json.Unmarshal(memoAddRaw, &mAddDoc); err != nil || mAddDoc.Data.Memo.ID == "" {
		t.Fatalf("memo.add decode: %s", memoAddRaw)
	}
	memoID := mAddDoc.Data.Memo.ID
	memoRV := mAddDoc.Data.Memo.RowVersion

	// Replay-only lost-connection recovery (REQ-SORAGE-007): same Key + Recover: true -> Idempotency-Mode: replay-only header, same memo ID, 0 duplicates!
	memoReplayRaw := invokeRemote(router.Request{
		Tool: domain.ToolSorage, Operation: "memo.add", Key: memoKey, Recover: true,
		Arguments: router.Arguments{Body: memoAddBody},
	}, http.StatusOK)
	var mReplayDoc struct {
		Data struct {
			Memo struct {
				ID string `json:"id"`
			} `json:"memo"`
			Replayed bool `json:"replayed"`
		} `json:"data"`
	}
	if err := json.Unmarshal(memoReplayRaw, &mReplayDoc); err != nil || !mReplayDoc.Data.Replayed || mReplayDoc.Data.Memo.ID != memoID {
		t.Fatalf("memo.add replay-only recovery failed: %s", memoReplayRaw)
	}
	replayHeaderVerified := false
	for _, c := range proxy.snapshot() {
		if c.Method == http.MethodPost && c.Path == "/api/v1/memos" &&
			c.Header.Get("Idempotency-Key") == memoKey && c.Header.Get("Idempotency-Mode") == "replay-only" {
			replayHeaderVerified = true
			break
		}
	}
	if !replayHeaderVerified {
		t.Fatal("wire audit did not observe Idempotency-Mode: replay-only with identical Idempotency-Key")
	}

	// Pagination (limit=1 -> non-null nextCursor -> null nextCursor) + memo.get
	mP1 := decodeInvokeResult(t, invokeRemote(router.Request{
		Tool: domain.ToolSorage, Operation: "memo.list", Arguments: router.Arguments{Query: map[string]string{"allProjects": "true", "limit": "1"}},
	}, http.StatusOK))
	var mCur string
	if mP1.Page == nil || json.Unmarshal(mP1.Page.NextCursor, &mCur) != nil || mCur == "" {
		t.Fatalf("memo.list page 1 missing nextCursor: %+v", mP1.Page)
	}
	mP2 := decodeInvokeResult(t, invokeRemote(router.Request{
		Tool: domain.ToolSorage, Operation: "memo.list", Arguments: router.Arguments{Query: map[string]string{"allProjects": "true", "limit": "1", "cursor": mCur}},
	}, http.StatusOK))
	if mP2.Page == nil || string(mP2.Page.NextCursor) != "null" {
		t.Fatalf("memo.list page 2 expected null nextCursor: %+v", mP2.Page)
	}
	invokeRemote(router.Request{Tool: domain.ToolSorage, Operation: "memo.get", Arguments: router.Arguments{Params: map[string]string{"id": memoID}}}, http.StatusOK)

	// Remaining 4 lifecycle mutations (update, done, reopen, dismiss) + stale-version 409!
	readMemoRV := func() int {
		t.Helper()
		raw := invokeRemote(router.Request{Tool: domain.ToolSorage, Operation: "memo.get", Arguments: router.Arguments{Params: map[string]string{"id": memoID}}}, http.StatusOK)
		var d struct {
			Data struct {
				RowVersion int `json:"rowVersion"`
			} `json:"data"`
		}
		if err := json.Unmarshal(raw, &d); err != nil || d.Data.RowVersion == 0 {
			t.Fatalf("memo.get failed: %s", raw)
		}
		return d.Data.RowVersion
	}
	// Stale rowVersion -> 409
	updStale, _ := json.Marshal(map[string]any{"expectedRowVersion": 999, "title": "Stale"})
	invokeRemote(router.Request{
		Tool: domain.ToolSorage, Operation: "memo.update", Key: uuid.NewString(),
		Arguments: router.Arguments{Params: map[string]string{"id": memoID}, Body: updStale},
	}, http.StatusConflict)
	updBody, _ := json.Marshal(map[string]any{"expectedRowVersion": memoRV, "title": "E32 Router Memo Edited"})
	invokeRemote(router.Request{
		Tool: domain.ToolSorage, Operation: "memo.update", Key: uuid.NewString(),
		Arguments: router.Arguments{Params: map[string]string{"id": memoID}, Body: updBody},
	}, http.StatusOK)
	memoRV = readMemoRV()
	invokeRemote(router.Request{
		Tool: domain.ToolSorage, Operation: "memo.done", Key: uuid.NewString(),
		Arguments: router.Arguments{Params: map[string]string{"id": memoID}, Body: json.RawMessage(`{"expectedRowVersion":` + strconv.Itoa(memoRV) + `}`)},
	}, http.StatusOK)
	memoRV = readMemoRV()
	invokeRemote(router.Request{
		Tool: domain.ToolSorage, Operation: "memo.reopen", Key: uuid.NewString(),
		Arguments: router.Arguments{Params: map[string]string{"id": memoID}, Body: json.RawMessage(`{"expectedRowVersion":` + strconv.Itoa(memoRV) + `}`)},
	}, http.StatusOK)
	memoRV = readMemoRV()
	invokeRemote(router.Request{
		Tool: domain.ToolSorage, Operation: "memo.dismiss", Key: uuid.NewString(),
		Arguments: router.Arguments{Params: map[string]string{"id": memoID}, Body: json.RawMessage(`{"expectedRowVersion":` + strconv.Itoa(memoRV) + `}`)},
	}, http.StatusOK)
	j3Checks = append(j3Checks,
		"memo.list nextCursor pagination + memo.get + all 5 mutations (add/update/done/reopen/dismiss) with expectedRowVersion & stale-version 409 verified",
		"REQ-SORAGE-007 lost-connection replay-only recovery verified on wire (Idempotency-Mode: replay-only + identical Idempotency-Key -> replayed=true, 0 duplicates)",
	)

	// =========================================================================
	// Journey 4: channels_readonly
	// =========================================================================
	j4Checks := []string{}
	chListRaw := invokeRemote(router.Request{Tool: domain.ToolSorage, Operation: "channel.list", Arguments: router.Arguments{Query: map[string]string{"limit": "10"}}}, http.StatusOK)
	if !strings.Contains(string(chListRaw), channelID) {
		t.Fatalf("channel.list missing seeded channel %s: %s", channelID, chListRaw)
	}
	chShowRaw := invokeRemote(router.Request{Tool: domain.ToolSorage, Operation: "channel.get", Arguments: router.Arguments{Params: map[string]string{"channel": "ops-e32-preflight"}}}, http.StatusOK)
	if !strings.Contains(string(chShowRaw), "worker-1") {
		t.Fatalf("channel.get missing roster member: %s", chShowRaw)
	}
	chMsgAllRaw := invokeRemote(router.Request{
		Tool: domain.ToolSorage, Operation: "channel.messages",
		Arguments: router.Arguments{Params: map[string]string{"channel": "ops-e32-preflight"}, Query: map[string]string{"all": "true"}},
	}, http.StatusOK)
	if !strings.Contains(string(chMsgAllRaw), "First E32 report") || !strings.Contains(string(chMsgAllRaw), "Second E32 follow-up") || strings.Contains(string(chMsgAllRaw), "bodyPath") {
		t.Fatalf("channel.messages all=true unexpected or leaked bodyPath: %s", chMsgAllRaw)
	}
	chMsgAfterRaw := invokeRemote(router.Request{
		Tool: domain.ToolSorage, Operation: "channel.messages",
		Arguments: router.Arguments{Params: map[string]string{"channel": "ops-e32-preflight"}, Query: map[string]string{"all": "true", "after": "1"}},
	}, http.StatusOK)
	if strings.Contains(string(chMsgAfterRaw), "First E32 report") || !strings.Contains(string(chMsgAfterRaw), "Second E32 follow-up") {
		t.Fatalf("channel.messages after=1 continuation unexpected: %s", chMsgAfterRaw)
	}

	// Zero writes / wait blocked from Gul with 0 upstream UDS calls!
	beforeChWrites := proxy.count()
	for _, op := range []string{"channel.post", "channel.create", "channel.ack"} {
		invokeRemote(router.Request{Tool: domain.ToolSorage, Operation: op}, http.StatusForbidden)
	}
	invokeRemote(router.Request{
		Tool: domain.ToolSorage, Operation: "channel.messages",
		Arguments: router.Arguments{Params: map[string]string{"channel": "ops-e32-preflight"}, Query: map[string]string{"wait": "true"}},
	}, http.StatusBadRequest)
	chWriteUpstream := proxy.count() - beforeChWrites
	if chWriteUpstream != 0 {
		t.Fatalf("channel write/wait ops dispatched %d upstream UDS calls, want 0", chWriteUpstream)
	}
	j4Checks = append(j4Checks,
		"REQ-SORAGE-008 read-only channel.list, channel.get (roster), and channel.messages (all=true, after=1 continuation) verified with bodyPath stripped",
		"channel.post, channel.create, channel.ack (403) and wait=true (400) blocked with 0 upstream UDS calls",
	)

	// =========================================================================
	// Journey 5: remote_security_boundary
	// =========================================================================
	j5Checks := []string{}
	// Remote admin_config (runtime.reload, config.update) fails closed 403 with 0 upstream calls;
	// Mac-local Desktop stepped-up + confirmed runtime.reload succeeds 200!
	beforeRemoteAdmin := proxy.count()
	invokeRemote(router.Request{Tool: domain.ToolSorage, Operation: "runtime.reload", Confirmed: true}, http.StatusForbidden)
	invokeRemote(router.Request{Tool: domain.ToolSorage, Operation: "config.update", Confirmed: true}, http.StatusForbidden)
	remoteAdminUpstream := proxy.count() - beforeRemoteAdmin
	if remoteAdminUpstream != 0 {
		t.Fatalf("remote admin_config dispatched %d upstream UDS calls, want 0", remoteAdminUpstream)
	}
	// Unstepped desktop runtime.reload fails 403; stepped-up confirmed succeeds 200.
	f.desktop.invoke(t, router.Request{Tool: domain.ToolSorage, Operation: "runtime.reload", Confirmed: true}, http.StatusForbidden)
	stepUpBrowser(f.desktop)
	f.desktop.invoke(t, router.Request{Tool: domain.ToolSorage, Operation: "runtime.reload", Confirmed: false}, http.StatusForbidden)
	f.desktop.invoke(t, router.Request{Tool: domain.ToolSorage, Operation: "runtime.reload", Confirmed: true}, http.StatusOK)

	// Sweep ALL captured remote responses (including remote admin_config 403s) for host paths, secrets, and mac_only fields.
	forbiddenSubstrings := []string{workRoot, sorageHome, senderDir, recipientDir, realHome, `"storageKey"`, `"vaultPath"`, `"bodyPath"`}
	sweptPayloads := len(remotePayloads)
	for _, payload := range remotePayloads {
		for _, bad := range forbiddenSubstrings {
			if bad != "" && bytes.Contains(payload, []byte(bad)) {
				t.Fatalf("remote Sorage response leaked forbidden token %q: %s", bad, payload)
			}
		}
	}

	// Audit 100% of UDS calls: zero Authorization header, zero /api/v1/diagnostics calls, 100% Aquarium-Actor: user on /api/v1/ calls!
	calls := proxy.snapshot()
	if len(calls) == 0 {
		t.Fatal("expected audited Sorage UDS calls")
	}
	authHeaderCount := 0
	diagnosticsCount := 0
	apiCallsChecked := 0
	for _, c := range calls {
		if c.Header.Get("Authorization") != "" {
			authHeaderCount++
		}
		if strings.Contains(c.Path, "/diagnostics") {
			diagnosticsCount++
		}
		if strings.HasPrefix(c.Path, "/api/v1/") {
			apiCallsChecked++
			if c.Header.Get("Aquarium-Actor") != "user" || c.Header.Get("Aquarium-Actor-Via") != "gul" || c.Header.Get("Aquarium-Client") == "" {
				t.Fatalf("missing required UDS actor headers on %s %s: %+v", c.Method, c.Path, c.Header)
			}
		}
	}
	if authHeaderCount != 0 || diagnosticsCount != 0 || apiCallsChecked == 0 {
		t.Fatalf("Sorage UDS audit failed: authHeaders=%d diagnostics=%d apiCalls=%d", authHeaderCount, diagnosticsCount, apiCallsChecked)
	}
	j5Checks = append(j5Checks,
		fmt.Sprintf("swept %d remote Sorage payloads: 0 host-path, storageKey, vaultPath, or bodyPath leaks", sweptPayloads),
		"remote admin_config (runtime.reload, config.update) blocked HTTP 403 with 0 upstream calls; stepped-up confirmed Desktop runtime.reload succeeded 200",
		fmt.Sprintf("audited %d UDS calls (%d /api/v1/ calls): 100%% Aquarium-Actor: user / Aquarium-Actor-Via: gul / Aquarium-Client, 0 Authorization headers, 0 /api/v1/diagnostics calls", len(calls), apiCallsChecked),
	)

	// Prove Gul NEVER auto-starts Sorage daemon when stopped (finishes Journey 1 proof cleanly!).
	proxy.stop()
	stopDaemon()
	if _, err := os.Stat(realSock); !os.IsNotExist(err) {
		_ = os.Remove(realSock)
	}
	platformRow(t, f.desktop.list(t, string(domain.ToolSorage), ""), domain.ToolSorage, domain.ToolUnavailable)
	f.remote.invokeNoPace(t, router.Request{Tool: domain.ToolSorage, Operation: "handoff.list"}, http.StatusBadGateway)
	if _, err := os.Stat(realSock); !os.IsNotExist(err) {
		t.Fatalf("Gul unexpectedly respawned Sorage daemon socket %s", realSock)
	}
	j1Checks = append(j1Checks, "stopped daemon reported ToolUnavailable / HTTP 502 with zero daemon restart by Gul (D33)")

	journeys = []e32CategoryResult{
		e32MakeCategory("uds_discovery_handshake", "UDS Discovery, Bearer-Free Handshake & Never-Auto-Start", []e32SubItemResult{
			{ID: "uds_discovery", Status: "Pass", Evidence: j1Checks[0]},
			{ID: "describe_operations_pin", Status: "Pass", Evidence: j1Checks[1]},
			{ID: "never_auto_start", Status: "Pass", Evidence: j1Checks[2]},
		}),
		e32MakeCategory("handoffs_lifecycle", "Handoffs Lifecycle, Click-Only Content, Safe Attachments & Item 14 Boundary", []e32SubItemResult{
			{ID: "list_detail_click_only", Status: "Pass", Evidence: j2Checks[0]},
			{ID: "attachment_download_safe", Status: "Pass", Evidence: j2Checks[1]},
			{ID: "lifecycle_actions_and_step_up", Status: "Pass", Evidence: j2Checks[2]},
			{ID: "item14_cli_mcp_boundary", Status: "Pass", Evidence: j2Checks[3]},
		}),
		e32MakeCategory("memos_recovery", "Memos CRUD & Lost-Connection Replay-Only Recovery (REQ-SORAGE-007)", []e32SubItemResult{
			{ID: "memo_crud_and_pagination", Status: "Pass", Evidence: j3Checks[0]},
			{ID: "replay_only_recovery", Status: "Pass", Evidence: j3Checks[1]},
		}),
		e32MakeCategory("channels_readonly", "Read-Only Channels List/Show/Messages (REQ-SORAGE-008)", []e32SubItemResult{
			{ID: "channels_read_surface", Status: "Pass", Evidence: j4Checks[0]},
			{ID: "channels_write_wait_blocked", Status: "Pass", Evidence: j4Checks[1]},
		}),
		e32MakeCategory("remote_security_boundary", "Remote Scrubbing, Step-Up, Admin-Config & Header/Diagnostics Audit", []e32SubItemResult{
			{ID: "remote_scrubbing", Status: "Pass", Evidence: j5Checks[0]},
			{ID: "admin_config_local_only", Status: "Pass", Evidence: j5Checks[1]},
			{ID: "uds_actor_and_zero_diagnostics_audit", Status: "Pass", Evidence: j5Checks[2]},
		}),
	}

	audit = map[string]any{
		"total_audited_uds_calls":    len(calls),
		"api_calls_actor_verified":   apiCallsChecked,
		"authorization_header_count": authHeaderCount,
		"diagnostics_call_count":     diagnosticsCount,
		"unbound_op_upstream_calls":  unboundUpstream,
		"channel_write_upstream":     chWriteUpstream,
		"remote_admin_upstream":      remoteAdminUpstream,
		"remote_payloads_swept":      sweptPayloads,
		"host_path_leaks":            0,
		"state_api_token_mode":       "0000",
		"replay_only_header_proven":  replayHeaderVerified,
	}
	stopAll = func() {
		proxy.stop()
		stopDaemon()
	}
	measureCleanup = func() map[string]any {
		return e32MeasureCleanup(daemonPID, []string{realSock, proxySock}, workRoot)
	}
	srCounts := e32CountVerdicts(journeys)
	logLine("[sorage] INIT-06 Sorage computed verdicts: %d Pass / %d Fail / %d Indeterminate (%d audited UDS calls; 0 auth headers; 0 diagnostics; 0 leaks)",
		srCounts["Pass"], srCounts["Fail"], srCounts["Indeterminate"], len(calls))
	return journeys, audit, workRoot, stopAll, measureCleanup
}

func renderHaeryongPreflightMD(r e32HaeryongPreflightReport) string {
	var b strings.Builder
	b.WriteString("# INIT-08 Haeryong EPIC-015 Parity Preflight Record (Gul E32-T2)\n\n")
	b.WriteString("## 1. Pinned Identities\n\n")
	b.WriteString("| Field | Value |\n| --- | --- |\n")
	fmt.Fprintf(&b, "| Schema | `%s` |\n", r.Schema)
	fmt.Fprintf(&b, "| Work Unit | `%s` (`%s`) |\n", r.WorkUnit, r.Initiative)
	fmt.Fprintf(&b, "| Handoff Status | `%s` |\n", r.HandoffStatus)
	fmt.Fprintf(&b, "| Gul Subject Commit | `%s` (`working_tree_dirty: %v`, `staged_changes_present: %v`) |\n",
		r.Git.SubjectCommit, r.Git.WorkingTreeDirty, r.Git.StagedChangesPresent)
	fmt.Fprintf(&b, "| Haeryong Gate K8 Binary (`haeryong-epic012`) | `%s` (commit `%s`, SQLite rev `%v`) |\n",
		r.Producer["binary_sha256"], r.Producer["commit"], r.Producer["sqlite_schema_revision"])
	fmt.Fprintf(&b, "| Haeryong Schema (`schema.json`) | `%s` |\n", r.Producer["schema_sha256"])
	fmt.Fprintf(&b, "| Haeryong Operation Manifest (`operation-manifest.json`) | `%s` (`%v` ops, `%v` errors) |\n",
		r.Producer["operation_manifest_sha256"], r.Producer["operation_count"], r.Producer["error_count"])
	fmt.Fprintf(&b, "| Haeryong Response Sensitivity (`response-sensitivity.json`) | `%s` |\n", r.Producer["response_sensitivity_sha256"])
	fmt.Fprintf(&b, "| Computed Verdict Summary | `%d` Pass / `%d` Fail / `%d` Indeterminate |\n\n",
		r.VerdictCounts["Pass"], r.VerdictCounts["Fail"], r.VerdictCounts["Indeterminate"])

	b.WriteString("## 2. EPIC-015 Category Parity Matrix (Computed from Sub-Items)\n\n")
	b.WriteString("| Category ID | Surface | Verdict | Sub-Item Evidence & Disposition Notes |\n| --- | --- | --- | --- |\n")
	for _, cat := range r.Categories {
		fmt.Fprintf(&b, "| `%s` | %s | `%s` | %s |\n", cat.ID, cat.Title, cat.Verdict, strings.Join(cat.Checks, "; "))
	}

	b.WriteString("\n## 3. Security Boundary & Host-Isolation Audit\n\n")
	b.WriteString("| Check | Observed |\n| --- | --- |\n")
	fmt.Fprintf(&b, "| Total Audited UDS Calls | `%v` |\n", r.SecurityAudit["total_audited_uds_calls"])
	fmt.Fprintf(&b, "| Live `page_position` 3-Part Lifecycle Item Proven | `%v` |\n", r.SecurityAudit["live_page_position_lifecycle_item_proven"])
	fmt.Fprintf(&b, "| Remote Wiki Manager Upstream UDS Calls | `%v` (all 12 endpoints HTTP `403`) |\n", r.SecurityAudit["remote_manager_upstream_calls"])
	fmt.Fprintf(&b, "| Remote Import/Upload Upstream UDS Calls | `%v` (HTTP `403`) |\n", r.SecurityAudit["remote_import_upstream_calls"])
	fmt.Fprintf(&b, "| Remote Settings (`admin_config`) Upstream UDS Calls | `%v` (HTTP `403`) |\n", r.SecurityAudit["remote_settings_upstream_calls"])
	fmt.Fprintf(&b, "| Remote Unstepped/Bypass Lifecycle Upstream UDS Calls | `%v` (HTTP `403`) |\n", r.SecurityAudit["remote_lifecycle_upstream_calls"])
	fmt.Fprintf(&b, "| `post-local-v1-manager-mcp-tool` (`local_only`) Upstream Calls | `%v` (HTTP `403` on all ingresses) |\n", r.SecurityAudit["local_only_mcp_tool_upstream_calls"])
	fmt.Fprintf(&b, "| Protected Host Trees Untouched | `%v` |\n", r.ProtectedTreesUntouched)
	fmt.Fprintf(&b, "| Measured Scratch Cleanup Residue | `%v/%v/%v` (processes/sockets/temp-dirs) |\n\n",
		r.Cleanup["live_child_processes"], r.Cleanup["sockets_remaining"], r.Cleanup["temp_dirs_remaining"])

	b.WriteString("## 4. Honest Unverified Disclosures\n\n")
	for _, k := range slices.Sorted(func(yield func(string) bool) {
		for key := range r.UnverifiedDisclosures {
			if !yield(key) {
				return
			}
		}
	}) {
		fmt.Fprintf(&b, "- `%s`: `%s`\n", k, r.UnverifiedDisclosures[k])
	}

	b.WriteString("\n## 5. Readiness & Owner-Disposition Statement\n\n")
	b.WriteString(r.ReadinessStatement + "\n")
	return b.String()
}

func renderSoragePreflightMD(r e32SoragePreflightReport) string {
	var b strings.Builder
	b.WriteString("# INIT-08 Sorage EPIC-027 Parity Preflight Record (Gul E32-T2)\n\n")
	b.WriteString("## 1. Pinned Identities\n\n")
	b.WriteString("| Field | Value |\n| --- | --- |\n")
	fmt.Fprintf(&b, "| Schema | `%s` |\n", r.Schema)
	fmt.Fprintf(&b, "| Work Unit | `%s` (`%s`) |\n", r.WorkUnit, r.Initiative)
	fmt.Fprintf(&b, "| Handoff Status | `%s` |\n", r.HandoffStatus)
	fmt.Fprintf(&b, "| Gul Subject Commit | `%s` (`working_tree_dirty: %v`, `staged_changes_present: %v`) |\n",
		r.Git.SubjectCommit, r.Git.WorkingTreeDirty, r.Git.StagedChangesPresent)
	fmt.Fprintf(&b, "| Sorage Binary (`sorage-epic028`) | `%s` (commit `%s`, runtime `%s`) |\n",
		r.Producer["binary_sha256"], r.Producer["commit"], r.Producer["runtime_version"])
	fmt.Fprintf(&b, "| Sorage OpenAPI 3.1 (`openapi-v1.json`) | `%s` |\n", r.Producer["openapi_sha256"])
	fmt.Fprintf(&b, "| Sorage Operation Manifest (`aquarium-operations.json`) | `%s` (`%v` ops, `%v` errors) |\n",
		r.Producer["operation_manifest_sha256"], r.Producer["operation_count"], r.Producer["error_count"])
	fmt.Fprintf(&b, "| Master Item 14 Disposition | %s |\n", r.Item14Disposition)
	fmt.Fprintf(&b, "| Computed Verdict Summary | `%d` Pass / `%d` Fail / `%d` Indeterminate |\n\n",
		r.VerdictCounts["Pass"], r.VerdictCounts["Fail"], r.VerdictCounts["Indeterminate"])

	fmt.Fprintf(&b, "## 2. INIT-06 Sorage Journey Parity Matrix (%d/%d Pass)\n\n", r.VerdictCounts["Pass"], len(r.Journeys))
	b.WriteString("| Journey ID | Surface | Verdict | Sub-Item Evidence |\n| --- | --- | --- | --- |\n")
	for _, j := range r.Journeys {
		fmt.Fprintf(&b, "| `%s` | %s | `%s` | %s |\n", j.ID, j.Title, j.Verdict, strings.Join(j.Checks, "; "))
	}

	b.WriteString("\n## 3. Security Boundary & Host-Isolation Audit\n\n")
	b.WriteString("| Check | Observed |\n| --- | --- |\n")
	fmt.Fprintf(&b, "| Total Audited UDS Calls | `%v` (`%v` `/api/v1/` actor-verified) |\n",
		r.SecurityAudit["total_audited_uds_calls"], r.SecurityAudit["api_calls_actor_verified"])
	fmt.Fprintf(&b, "| `Authorization` Headers Sent | `%v` (`state/api-token` mode `%v`) |\n",
		r.SecurityAudit["authorization_header_count"], r.SecurityAudit["state_api_token_mode"])
	fmt.Fprintf(&b, "| `/api/v1/diagnostics` Calls | `%v` |\n", r.SecurityAudit["diagnostics_call_count"])
	fmt.Fprintf(&b, "| Unbound Item-14 / CLI Ops Upstream Calls | `%v` (HTTP `403`) |\n", r.SecurityAudit["unbound_op_upstream_calls"])
	fmt.Fprintf(&b, "| Channel Write/Wait Upstream Calls | `%v` |\n", r.SecurityAudit["channel_write_upstream"])
	fmt.Fprintf(&b, "| Remote `admin_config` Upstream Calls | `%v` (HTTP `403`) |\n", r.SecurityAudit["remote_admin_upstream"])
	fmt.Fprintf(&b, "| Remote Payloads Swept / Host-Path Leaks | `%v` swept / `%v` leaks |\n",
		r.SecurityAudit["remote_payloads_swept"], r.SecurityAudit["host_path_leaks"])
	fmt.Fprintf(&b, "| `Idempotency-Mode: replay-only` Proven on Wire | `%v` |\n", r.SecurityAudit["replay_only_header_proven"])
	fmt.Fprintf(&b, "| Protected Host Trees Untouched | `%v` |\n", r.ProtectedTreesUntouched)
	fmt.Fprintf(&b, "| Measured Scratch Cleanup Residue | `%v/%v/%v` (processes/sockets/temp-dirs) |\n\n",
		r.Cleanup["live_child_processes"], r.Cleanup["sockets_remaining"], r.Cleanup["temp_dirs_remaining"])

	b.WriteString("## 4. Honest Unverified Disclosures\n\n")
	for _, k := range slices.Sorted(func(yield func(string) bool) {
		for key := range r.UnverifiedDisclosures {
			if !yield(key) {
				return
			}
		}
	}) {
		fmt.Fprintf(&b, "- `%s`: `%s`\n", k, r.UnverifiedDisclosures[k])
	}

	b.WriteString("\n## 5. Readiness Statement\n\n")
	b.WriteString(r.ReadinessStatement + "\n")
	return b.String()
}

func emitE32Evidence(
	t *testing.T,
	outDir string,
	gitMeta e32GitMeta,
	hr e32HaeryongPreflightReport,
	sr e32SoragePreflightReport,
	logs []string,
	forbidden []string,
) {
	t.Helper()
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("mkdir evidence dir %s: %v", outDir, err)
	}
	mustJSON := func(v any) []byte {
		t.Helper()
		b, err := json.MarshalIndent(v, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		return append(b, '\n')
	}

	pins := map[string]any{
		"git":            gitMeta,
		"handoff_status": "pending_e32_t3_release",
		"haeryong_k8":    hr.Producer,
		"sorage_epic028": sr.Producer,
	}
	checks := map[string]any{
		"work_unit":                 "E32-T2",
		"handoff_status":            "pending_e32_t3_release",
		"haeryong_verdict_counts":   hr.VerdictCounts,
		"sorage_verdict_counts":     sr.VerdictCounts,
		"protected_trees_untouched": hr.ProtectedTreesUntouched && sr.ProtectedTreesUntouched,
		"haeryong_cleanup":          hr.Cleanup,
		"sorage_cleanup":            sr.Cleanup,
	}

	files := []struct {
		name      string
		mediaType string
		content   []byte
	}{
		{"checks.json", "application/json", mustJSON(checks)},
		{"haeryong-parity-preflight.json", "application/json", mustJSON(hr)},
		{"haeryong-parity-preflight.md", "text/markdown", []byte(renderHaeryongPreflightMD(hr))},
		{"pins.json", "application/json", mustJSON(pins)},
		{"redacted-logs.txt", "text/plain", []byte(strings.Join(logs, "\n") + "\n")},
		{"sorage-parity-preflight.json", "application/json", mustJSON(sr)},
		{"sorage-parity-preflight.md", "text/markdown", []byte(renderSoragePreflightMD(sr))},
	}
	sort.Slice(files, func(i, j int) bool { return files[i].name < files[j].name })

	type manifestPayload struct {
		MediaType string `json:"media_type"`
		Path      string `json:"path"`
		SHA256    string `json:"sha256"`
	}
	payloads := make([]manifestPayload, 0, len(files))
	aggregateHash := sha256.New()

	for _, f := range files {
		for _, bad := range forbidden {
			if bad != "" && bytes.Contains(f.content, []byte(bad)) {
				t.Fatalf("evidence file %s leaked forbidden string %q", f.name, bad)
			}
		}
		if bytes.Contains(f.content, []byte("Authorization: Bearer")) {
			t.Fatalf("evidence file %s leaked Authorization header", f.name)
		}
		dest := filepath.Join(outDir, f.name)
		if err := os.WriteFile(dest, f.content, 0o644); err != nil {
			t.Fatalf("write evidence file %s: %v", dest, err)
		}
		digest := contracts.RawDigest(f.content)
		relPath := filepath.ToSlash(filepath.Join("evidence", "aquarium", "E32-T2", f.name))
		payloads = append(payloads, manifestPayload{
			MediaType: f.mediaType,
			Path:      relPath,
			SHA256:    digest,
		})
		_, _ = fmt.Fprintf(aggregateHash, "%s\x00%s\n", relPath, digest)
	}

	manifest := map[string]any{
		"schema":  "aquarium.promoted-evidence/v1",
		"purpose": "epic-preflight",
		"source": map[string]any{
			"tool": "gul-e32-t2-parity-preflight",
		},
		"target": map[string]any{
			"capture_kind":           "isolated-home-haeryong-k8-and-sorage-epic028-parity-preflights",
			"content_sha256":         "sha256:" + hex.EncodeToString(aggregateHash.Sum(nil)),
			"content_sha256_scope":   "sorted_payload_manifest_digest",
			"git_head":               gitMeta.SubjectCommit,
			"subject_commit":         gitMeta.SubjectCommit,
			"working_tree_dirty":     gitMeta.WorkingTreeDirty,
			"staged_changes_present": gitMeta.StagedChangesPresent,
		},
		"work_unit": map[string]any{
			"id":   "E32-T2",
			"kind": "task",
		},
		"payloads": payloads,
	}
	manifestBytes := mustJSON(manifest)
	for _, bad := range forbidden {
		if bad != "" && bytes.Contains(manifestBytes, []byte(bad)) {
			t.Fatalf("manifest.json leaked forbidden string %q", bad)
		}
	}
	if err := os.WriteFile(filepath.Join(outDir, "manifest.json"), manifestBytes, 0o644); err != nil {
		t.Fatalf("write manifest.json: %v", err)
	}
}
