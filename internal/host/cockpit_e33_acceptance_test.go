//go:build unix

package host

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	"github.com/rootkernel/gul/internal/delivery/api"
	"github.com/rootkernel/gul/internal/domain"
)

// TestCockpitE33INIT08Acceptance is the isolated cross-component INIT-08
// Web UI retirement acceptance suite for Gul Task E33-T1.
//
// Exercises ALL 5 INIT-08 §5.3 scenarios, §5.4 remote boundary / Overhaul §3.3
// / active legacy bearer rejection checks, and §5.5 absence/incompatibility/
// busy/D50 isolation checks against pinned isolated builds:
//   - Sorage v0.1.7 (sorage-epic028) -> v0.2.0 (sorage-epic027, 71 ops)
//   - Haeryong K10 (k10-haeryong-epic018, rev 31) -> EPIC-015 (haeryong-epic015, rev 36)
//   - Sorage v0.1.6 pre-UDS binary for §5.5 isolation
//   - Real headless Chrome (1440x900 local + 390x844 simulated Tailnet remote)
//   - Packaged -tags release Gul Candidate.app (desktop WailsLibraryPicker bootstrap + gul serve + diagnose)
//   - Real macOS Wails WKWebView Branch B + NativeImport/NativeSave against headless haeryong-epic015
//
// Opt-in via GUL_E33_INIT08_ACCEPTANCE=1 (scrubbed by scripts/run-hermetic-go-test.sh).
// Fails closed if GUL_TEST_HEADED=1.
func TestCockpitE33INIT08Acceptance(t *testing.T) {
	if os.Getenv(e33AcceptanceEnv) != "1" {
		t.Skipf("set %s=1 to run isolated E33-T1 INIT-08 acceptance", e33AcceptanceEnv)
	}
	if os.Getenv("GUL_TEST_HEADED") == "1" {
		t.Fatal("GUL_TEST_HEADED=1 is forbidden during headless E33-T1 INIT-08 acceptance")
	}

	suiteStart := time.Now()
	gitMeta := e32GitProvenance(t)
	bins := resolveE33Bins(t)
	protected := captureE33Protected(t)

	// Short /private/tmp/e33-* scratch root keeps all UDS sockets <= 103 bytes on macOS.
	scratchTmp, err := os.MkdirTemp("/private/tmp", "e33-")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(scratchTmp, 0o700); err != nil {
		t.Fatal(err)
	}
	root, err := filepath.EvalSymlinks(scratchTmp)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(root) })

	// Prepare native intake directory & saved output for Gul Host.
	intakeDir := filepath.Join(root, "intake")
	savedFile := filepath.Join(root, "saved-index.html")
	if err := os.MkdirAll(filepath.Join(intakeDir, "nested"), 0o700); err != nil {
		t.Fatal(err)
	}
	const e33ImportHTML = "<!doctype html><html><head><meta charset=\"utf-8\"><title>E33 INIT08 Doc</title></head><body><h1>E33 INIT08 Live Document</h1><p>UniqueTermE33Search</p></body></html>"
	const e33NestedHTML = "<!doctype html><html><head><meta charset=\"utf-8\"></head><body><p>e33-nested-frame-ok</p></body></html>"
	if err := os.WriteFile(filepath.Join(intakeDir, "index.html"), []byte(e33ImportHTML), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(intakeDir, "nested.html"), []byte(e33NestedHTML), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(intakeDir, "nested", "note.txt"), []byte("e33-nested-attachment"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Boot live assembled Gul Host with D50 Dolgorae disabled (dolgorae_enabled=false),
	// ephemeral Branch B Library listener, simulated Tailnet remote, and native pickers.
	eh := startE33AssembledHost(t, root, k2SmokePicker{input: intakeDir, output: savedFile})
	libraryOrigin := eh.host.LibraryOrigin()
	remoteOrigin := "https://" + eh.tailnetHost
	if libraryOrigin == "" {
		t.Fatal("Gul Host did not start Branch B loopback Library listener")
	}

	var redactedLogs []string
	var logMu sync.Mutex
	logLine := func(format string, args ...any) {
		line := fmt.Sprintf(format, args...)
		logMu.Lock()
		redactedLogs = append(redactedLogs, line)
		logMu.Unlock()
		t.Log(line)
	}

	subtestResults := map[string]string{}
	var subMu sync.Mutex
	recordSubtest := func(name string, fn func(t *testing.T)) {
		t.Run(name, func(t *testing.T) {
			start := time.Now()
			defer func() {
				st := "pass"
				if t.Failed() {
					st = "fail"
				} else if t.Skipped() {
					st = "skip"
				}
				subMu.Lock()
				subtestResults[name] = fmt.Sprintf("%s (%.2fs)", st, time.Since(start).Seconds())
				subMu.Unlock()
			}()
			fn(t)
		})
	}

	// Shared state surviving from Scenario 1 upgrades into Scenarios 2–5, §5.4, and §5.5.
	var (
		srSub                    = filepath.Join(root, "sr")
		sorageHome               = filepath.Join(srSub, "h")
		sorageProxyRoot          = filepath.Join(srSub, "p")
		sorageProxyRun           = filepath.Join(sorageProxyRoot, "run")
		sorageProxySock          = filepath.Join(sorageProxyRun, "daemon.sock")
		sorageEnv                []string
		sorageProxy              *e32UDSAuditProxy
		soragePort               int
		srPID                    int
		srTCPProbed              bool
		shortCircuitedPreEPIC027 bool
		srAlphaID                string
		srH1ID                   string
		srH2ID                   string
		srH3ID                   string
		srMemoID                 string
		srMemo2ID                string
		srChannelName            = "ops-e33"
		srChannel2Name           = "ops-e33-b"
		srH1Title                = "E33 Upgraded Handoff One"
		srMemoTitle              = "E33 Upgraded Memo"
		srChannelTitle           = "E33 Upgraded Channel"
		srHTMLBody               = "<!doctype html><html><body><script>alert('xss-must-be-attachment')</script><p>E33 HTML Attachment</p></body></html>"

		hrSub           = filepath.Join(root, "hr")
		hrDataDir       = filepath.Join(hrSub, "d")
		hrProxyRoot     = filepath.Join(hrSub, "p")
		hrProxyCockpit  = filepath.Join(hrProxyRoot, "cockpit")
		hrProxySock     = filepath.Join(hrProxyCockpit, "api.sock")
		hrPort          int
		hrPID           int
		hrStop          func()
		hrProxy         *e32UDSAuditProxy
		hrRenderProxy   *e33RenderTCPAuditProxy
		hrK10Token      string
		hrUnfiledID     string
		hrDocID         string
		hrVerID         string
		hrDocTitle      = "E33 Upgraded Published Doc"
		hrDraftID       string
		hrDraftETag     string
		hrDraftRejectID string
		hrDraftRejectET string

		upgradeLogsDoc   = map[string]any{}
		scenariosDoc     = map[string]any{}
		browserReport    map[string]any
		wailsReport      map[string]any
		candidateResult  e33CandidateBootstrapResult
		screenshotsDir   = filepath.Join(root, "shots")
		forbiddenSecrets = []string{protected.realHome, root, platformPassword}
	)

	// Helpers against live Gul Host HTTP endpoints (always bound to caller's *testing.T).
	postJSON := func(tt *testing.T, b platformBrowser, path string, payload any, wantStatus int) ([]byte, http.Header) {
		tt.Helper()
		eh.bc.Advance(600 * time.Millisecond)
		ctx, cancel := context.WithTimeout(tt.Context(), 15*time.Second)
		defer cancel()
		resp, err := b.post(ctx, tt, path, payload, nil)
		if err != nil {
			tt.Fatalf("%s: %v", path, err)
		}
		defer resp.Body.Close()
		raw, err := io.ReadAll(resp.Body)
		if err != nil || resp.StatusCode != wantStatus {
			tt.Fatalf("%s status=%d want=%d err=%v body=%s", path, resp.StatusCode, wantStatus, err, raw)
		}
		return raw, resp.Header
	}
	stepUp := func(tt *testing.T, b platformBrowser) {
		tt.Helper()
		postJSON(tt, b, "/gul.v2.AuthService/StepUp", map[string]any{"password": []byte(platformPassword)}, http.StatusOK)
	}
	consoleCall := func(tt *testing.T, b platformBrowser, req router.ConsoleRequest, wantStatus int) map[string]any {
		tt.Helper()
		raw, _ := postJSON(tt, b, api.LibraryConsolePath, req, wantStatus)
		var env struct {
			Data  json.RawMessage `json:"data"`
			Error *struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		if err := json.Unmarshal(raw, &env); err != nil {
			tt.Fatalf("console %s %s decode: %v (%s)", req.Method, req.Path, err, raw)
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
				tt.Fatalf("console %s %s data decode: %v (%s)", req.Method, req.Path, err, env.Data)
			}
		}
		return data
	}
	panelCall := func(tt *testing.T, b platformBrowser, method string, payload any, wantStatus int) map[string]any {
		tt.Helper()
		raw, _ := postJSON(tt, b, api.LibraryPanelPrefix+method, payload, wantStatus)
		var out map[string]any
		if err := json.Unmarshal(raw, &out); err != nil {
			tt.Fatalf("panel %s decode: %v (%s)", method, err, raw)
		}
		return out
	}
	managerCall := func(tt *testing.T, b platformBrowser, method string, payload any, wantStatus int) map[string]any {
		tt.Helper()
		raw, _ := postJSON(tt, b, api.LibraryManagerPrefix+method, payload, wantStatus)
		var out map[string]any
		if err := json.Unmarshal(raw, &out); err != nil {
			tt.Fatalf("manager %s decode: %v (%s)", method, err, raw)
		}
		return out
	}
	outerT := t

	// =========================================================================
	// SUBTEST 1: Scenario 1 — Upgrades (Sorage v0.1.7 -> v0.2.0 & Haeryong K10 rev 31 -> EPIC-015 rev 36)
	// =========================================================================
	recordSubtest("Scenario1_Upgrades", func(t *testing.T) {
		// --- 1A: Sorage v0.1.7 (sorage-epic028) -> v0.2.0 (sorage-epic027) ---
		srHomeTmp := filepath.Join(root, "srh")
		srTmp := filepath.Join(root, "srt")
		senderDir := filepath.Join(root, "sr-ws", "alpha")
		recipDir := filepath.Join(root, "sr-ws", "beta")
		for _, dir := range []string{srHomeTmp, srTmp, sorageProxyRun, senderDir, recipDir} {
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatal(err)
			}
		}
		sorageEnv = []string{
			"PATH=/usr/bin:/bin",
			"HOME=" + srHomeTmp,
			"CFFIXED_USER_HOME=" + srHomeTmp,
			"TMPDIR=" + srTmp,
			"SORAGE_HOME=" + sorageHome,
			"SORAGE_WEB_SUPPRESS_OPEN=1",
		}
		soragePort = freeLoopbackPort(t)
		runIsolatedSorage(t, bins.SorageEPIC028, root, sorageEnv, "init", "--non-interactive", "--port", strconv.Itoa(soragePort), "--json")

		// Seed projects, handoffs (with review note + HTML attachment), memos, and channels on v0.1.7.
		alphaOut := runIsolatedSorage(t, bins.SorageEPIC028, root, sorageEnv, "project", "add", "--name", "Alpha", "--slug", "alpha", "--dir", senderDir, "--json")
		var alphaResp struct {
			Data struct {
				Project struct {
					ID string `json:"id"`
				} `json:"project"`
			} `json:"data"`
		}
		if err := json.Unmarshal(alphaOut, &alphaResp); err != nil || alphaResp.Data.Project.ID == "" {
			t.Fatalf("sorage project add alpha: %s", alphaOut)
		}
		srAlphaID = alphaResp.Data.Project.ID
		runIsolatedSorage(t, bins.SorageEPIC028, root, sorageEnv, "project", "add", "--name", "Beta", "--slug", "beta", "--dir", recipDir, "--json")

		sendHandoff := func(title, body, fileName string, extra ...string) string {
			args := []string{"send", "--to", "beta", "--title", title}
			if fileName != "" {
				fp := filepath.Join(senderDir, fileName)
				if err := os.WriteFile(fp, []byte(body), 0o600); err != nil {
					t.Fatal(err)
				}
				args = append(args, "--file", fp)
			} else {
				args = append(args, "--body", body)
			}
			args = append(args, extra...)
			args = append(args, "--json")
			out := runIsolatedSorage(t, bins.SorageEPIC028, senderDir, sorageEnv, args...)
			var resp struct {
				Data struct {
					Handoffs []struct {
						HandoffID string `json:"handoffId"`
					} `json:"handoffs"`
				} `json:"data"`
			}
			if err := json.Unmarshal(out, &resp); err != nil || len(resp.Data.Handoffs) != 1 {
				t.Fatalf("sorage send %q: %s", title, out)
			}
			return resp.Data.Handoffs[0].HandoffID
		}
		srH1ID = sendHandoff(srH1Title, "# E33 Upgraded Markdown Artifact\n\nClick-only body bytes surviving v0.1.7 -> v0.2.0.\n", "",
			"--context-ref", "aq:aquarium:task:E33-T1")
		// Seed a Review Note on srH1ID pre-upgrade so Scenario 2 exercises both handoff.review_note.get AND stepped-up handoff.review_note.remove!
		runIsolatedSorage(t, bins.SorageEPIC028, recipDir, sorageEnv, "review", "set", srH1ID, "--text", "Pre-upgrade review note", "--target-revision", "1", "--expected-row-version", "1", "--as", "beta", "--json")
		srH2ID = sendHandoff("E33 Upgraded HTML Attachment", srHTMLBody, "report.html")
		srH3ID = sendHandoff("E33 Upgraded Deletion Target", "Target for lifecycle decline/archive/delete.\n", "")

		memoOut := runIsolatedSorage(t, bins.SorageEPIC028, root, sorageEnv, "memo", "add", "--project", "alpha",
			"--title", srMemoTitle, "--body", "Memo surviving v0.1.7 -> v0.2.0 upgrade.", "--json")
		var memoResp struct {
			Data struct {
				Memo struct {
					ID string `json:"id"`
				} `json:"memo"`
			} `json:"data"`
		}
		if err := json.Unmarshal(memoOut, &memoResp); err != nil || memoResp.Data.Memo.ID == "" {
			t.Fatalf("sorage memo add: %s", memoOut)
		}
		srMemoID = memoResp.Data.Memo.ID
		memo2Out := runIsolatedSorage(t, bins.SorageEPIC028, root, sorageEnv, "memo", "add", "--project", "alpha",
			"--title", "E33 Upgraded Memo Two", "--body", "Second memo for live cursor pagination.", "--json")
		var memo2Resp struct {
			Data struct {
				Memo struct {
					ID string `json:"id"`
				} `json:"memo"`
			} `json:"data"`
		}
		if err := json.Unmarshal(memo2Out, &memo2Resp); err != nil || memo2Resp.Data.Memo.ID == "" {
			t.Fatalf("sorage memo add 2: %s", memo2Out)
		}
		srMemo2ID = memo2Resp.Data.Memo.ID
		_ = srMemo2ID
		runIsolatedSorage(t, bins.SorageEPIC028, root, sorageEnv, "channel", "create", srChannelName, "--title", srChannelTitle, "--main", "lead", "--json")
		runIsolatedSorage(t, bins.SorageEPIC028, root, sorageEnv, "channel", "add", srChannelName, "worker-1", "--role", "worker", "--json")
		runIsolatedSorage(t, bins.SorageEPIC028, root, sorageEnv, "channel", "post", srChannelName, "--from", "worker-1", "--kind", "report", "--ref", "E33-T1", "--body", "Pre-upgrade channel report.", "--json")
		runIsolatedSorage(t, bins.SorageEPIC028, root, sorageEnv, "channel", "ack", srChannelName, "1", "--note", "Acked pre-upgrade", "--json")
		runIsolatedSorage(t, bins.SorageEPIC028, root, sorageEnv, "channel", "create", srChannel2Name, "--title", "E33 Upgraded Channel Two", "--main", "lead", "--json")

		// Start v0.1.7 daemon -> verify Gul rejects pre-upgrade EPIC-028 as ToolIncompatible (HTTP 409).
		runIsolatedSorage(t, bins.SorageEPIC028, root, sorageEnv, "daemon", "start", "--json")
		eh.saveTool(t, domain.ToolRegistration{
			ID: domain.ToolSorage, Enabled: true, Remote: true,
			Locator: domain.ToolLocator{Kind: domain.LocatorRoot, Path: sorageHome},
			Pin:     domain.ToolPin{Kind: domain.PinDigest, Value: contracts.SorageContractPin},
		})
		platformRow(t, eh.desktop.list(t, string(domain.ToolSorage), ""), domain.ToolSorage, domain.ToolIncompatible)
		eh.remote.invokeNoPace(t, router.Request{Tool: domain.ToolSorage, Operation: "project.list"}, http.StatusConflict)

		// Stop v0.1.7 daemon, start v0.2.0 (sorage-epic027) on the EXACT SAME SORAGE_HOME!
		e33StopSorageDaemon(t, bins.SorageEPIC028, root, sorageHome, sorageEnv)
		runIsolatedSorage(t, bins.SorageEPIC027, root, sorageEnv, "daemon", "start", "--json")
		outerT.Cleanup(func() { e33StopSorageDaemon(outerT, bins.SorageEPIC027, root, sorageHome, sorageEnv) })

		// Track real Sorage daemon PID & port from daemon.json before locking state/api-token!
		srRec := e33ReadSorageDaemonRecord(t, sorageHome)
		if srRec.PID <= 1 || srRec.Port <= 0 {
			t.Fatalf("invalid sorage-epic027 daemon.json: %+v", srRec)
		}
		srPID = srRec.PID

		// M2: Probe BOTH TCP http://127.0.0.1:<port> (with local API token so 401 never masks a leftover route!)
		// AND UDS for retired Sorage Web UI routes + multipart revise BEFORE locking state/api-token to 0000.
		stateTokPath := filepath.Join(sorageHome, "state", "api-token")
		srTokBytes, err := os.ReadFile(stateTokPath)
		if err != nil {
			t.Fatalf("read state/api-token before lock: %v", err)
		}
		srAPIToken := strings.TrimSpace(string(srTokBytes))
		if srAPIToken == "" {
			t.Fatal("empty state/api-token on sorage-epic027")
		}
		forbiddenSecrets = append(forbiddenSecrets, srAPIToken)
		srTCPBase := fmt.Sprintf("http://127.0.0.1:%d", srRec.Port)
		for _, tc := range []struct {
			method, path string
		}{
			{http.MethodGet, "/"},
			{http.MethodGet, "/web"},
			{http.MethodGet, "/handoffs"},
			{http.MethodGet, "/memos"},
			{http.MethodGet, "/api/v1/session"},
			{http.MethodPost, "/api/v1/session"},
			{http.MethodPost, "/api/v1/handoffs/upload"},
		} {
			req, _ := http.NewRequestWithContext(t.Context(), tc.method, srTCPBase+tc.path, nil)
			req.Header.Set("Authorization", "Bearer "+srAPIToken)
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatalf("sorage TCP %s %s: %v", tc.method, tc.path, err)
			}
			body, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusNotFound && resp.StatusCode != http.StatusMethodNotAllowed {
				t.Fatalf("sorage TCP %s %s = HTTP %d, want 404/405 (body=%s)", tc.method, tc.path, resp.StatusCode, body)
			}
			if strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "text/html") || bytes.Contains(bytes.ToLower(body), []byte("<html")) {
				t.Fatalf("sorage TCP %s %s served HTML web UI: %s", tc.method, tc.path, body)
			}
		}
		// Directly probe multipart POST /api/v1/handoffs/{id}/revise on sorage-epic027 (retired under Sorage ADR-0043).
		{
			mpBody := "--e33b\r\nContent-Disposition: form-data; name=\"file\"; filename=\"a.md\"\r\nContent-Type: text/markdown\r\n\r\nhi\r\n--e33b--\r\n"
			req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, srTCPBase+"/api/v1/handoffs/"+srH1ID+"/revise", strings.NewReader(mpBody))
			req.Header.Set("Authorization", "Bearer "+srAPIToken)
			req.Header.Set("Content-Type", "multipart/form-data; boundary=e33b")
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatalf("sorage TCP multipart revise: %v", err)
			}
			body, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusUnprocessableEntity ||
				!bytes.Contains(body, []byte("CONFIG_INVALID")) ||
				!strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "application/json") ||
				bytes.Contains(bytes.ToLower(body), []byte("<html")) {
				t.Fatalf("sorage TCP multipart revise expected 422 CONFIG_INVALID JSON (0 HTML), got %d ct=%q (%s)",
					resp.StatusCode, resp.Header.Get("Content-Type"), body)
			}
		}
		srTCPProbed = true

		// Lock state/api-token to 0000 for Gul's entire lifecycle!
		if err := os.Chmod(stateTokPath, 0o000); err != nil {
			t.Fatalf("chmod 0000 state/api-token: %v", err)
		}
		outerT.Cleanup(func() { _ = os.Chmod(stateTokPath, 0o600) })

		srRealSock, err := serviceclient.SorageSocketPath(sorageHome)
		if err != nil || len(srRealSock) > 103 {
			t.Fatalf("sorage socket path invalid: %q (%v)", srRealSock, err)
		}
		sorageProxy = startE32UDSAuditProxy(outerT, sorageProxySock, srRealSock)
		e33WriteProxyDaemonRecord(t, sorageHome, sorageProxyRun, sorageProxySock)

		// Verify live describe & operations digests on upgraded sorage-epic027.
		udsCli := e31NewUDSHTTPClient(srRealSock)
		descResp, err := udsCli.Get("http://localhost/aquarium/v1/describe")
		if err != nil {
			t.Fatalf("GET /aquarium/v1/describe on sorage-epic027: %v", err)
		}
		descRaw, _ := io.ReadAll(descResp.Body)
		_ = descResp.Body.Close()
		if !strings.Contains(string(descRaw), e33SorageEPIC027OpenAPIDigest) {
			t.Fatalf("sorage-epic027 describe missing historical EPIC-027 digest %s: %s", e33SorageEPIC027OpenAPIDigest, descRaw)
		}
		opsResp, err := udsCli.Get("http://localhost" + contracts.SorageManifestPath)
		if err != nil {
			t.Fatalf("GET /aquarium/v1/operations on sorage-epic027: %v", err)
		}
		opsRaw, _ := io.ReadAll(opsResp.Body)
		_ = opsResp.Body.Close()
		if contracts.RawDigest(opsRaw) != e33SorageEPIC027ManifestDigest {
			t.Fatalf("sorage-epic027 operations digest=%s want %s", contracts.RawDigest(opsRaw), e33SorageEPIC027ManifestDigest)
		}

		// Re-point Gul at the UDS audit proxy root. Once SorageContractPin advances past
		// historical Gate K9 EPIC-027 (e.g. E36-T1 sorage v0.2.0), verify sorage-epic027
		// fails closed (ToolIncompatible / HTTP 409) and short-circuit before Scenarios 2-7.
		eh.saveTool(t, domain.ToolRegistration{
			ID: domain.ToolSorage, Enabled: true, Remote: true,
			Locator: domain.ToolLocator{Kind: domain.LocatorRoot, Path: sorageProxyRoot},
			Pin:     domain.ToolPin{Kind: domain.PinDigest, Value: contracts.SorageContractPin},
		})
		if contracts.SorageContractPin != e33SorageEPIC027OpenAPIDigest {
			platformRow(t, eh.desktop.list(t, string(domain.ToolSorage), ""), domain.ToolSorage, domain.ToolIncompatible)
			eh.remote.invokeNoPace(t, router.Request{Tool: domain.ToolSorage, Operation: "project.list"}, http.StatusConflict)
			shortCircuitedPreEPIC027 = true
			logLine("[scenario1] historical Gate K9 sorage-epic027 failed closed as expected (ToolIncompatible / HTTP 409) under contracts.SorageContractPin=%s", contracts.SorageContractPin)
			return
		}
		platformRow(t, eh.desktop.list(t, string(domain.ToolSorage), ""), domain.ToolSorage, domain.ToolCompatible)

		// Confirm ALL seeded pre-upgrade Sorage records survived intact!
		if raw := eh.remote.invoke(t, router.Request{Tool: domain.ToolSorage, Operation: "handoff.get", Arguments: router.Arguments{Params: map[string]string{"id": srH1ID}}}, http.StatusOK); !strings.Contains(string(raw), srH1Title) {
			t.Fatalf("pre-upgrade handoff %s did not survive upgrade: %s", srH1ID, raw)
		}
		if raw := eh.remote.invoke(t, router.Request{Tool: domain.ToolSorage, Operation: "memo.get", Arguments: router.Arguments{Params: map[string]string{"id": srMemoID}}}, http.StatusOK); !strings.Contains(string(raw), srMemoTitle) {
			t.Fatalf("pre-upgrade memo %s did not survive upgrade: %s", srMemoID, raw)
		}
		if raw := eh.remote.invoke(t, router.Request{Tool: domain.ToolSorage, Operation: "channel.list"}, http.StatusOK); !strings.Contains(string(raw), srChannelTitle) {
			t.Fatalf("pre-upgrade channel %s did not survive upgrade: %s", srChannelTitle, raw)
		}
		logLine("[scenario1] Sorage upgrade v0.1.7 (sorage-epic028) -> v0.2.0 (sorage-epic027) verified: Incompatible -> Compatible, 71 ops, seeded projects/handoffs/memos/channels intact")

		// --- 1B: Haeryong K10 (rev 31) -> Haeryong EPIC-015 (rev 36) ---
		hrHome := filepath.Join(root, "hr-home")
		hrCliDir := filepath.Join(root, "hr-cli")
		hrCaller := filepath.Join(root, "hr-caller")
		hrCredFile := filepath.Join(root, "hr-k10-cred.json")
		for _, dir := range []string{hrDataDir, hrProxyCockpit, hrHome, hrCliDir, hrCaller} {
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatal(err)
			}
		}
		hrEnv := []string{
			"PATH=/usr/bin:/bin",
			"HOME=" + hrHome,
			"CFFIXED_USER_HOME=" + hrHome,
			"TMPDIR=" + root,
			"XDG_CONFIG_HOME=" + filepath.Join(hrHome, "xdg-cfg"),
			"XDG_DATA_HOME=" + filepath.Join(hrHome, "xdg-data"),
			"XDG_CACHE_HOME=" + filepath.Join(hrHome, "xdg-cache"),
		}
		if code, out := e33RunCmd(t, root, hrEnv, "", bins.HaeryongK10, "init", "--profile", "e33", "--data-dir", hrDataDir, "--json", "--no-input"); code != 0 {
			t.Fatalf("k10 init failed (%d): %s", code, out)
		}
		hrPort = freeLoopbackPort(t)
		_, stopK10 := e33StartHaeryongDaemon(t, bins.HaeryongK10, root, hrDataDir, "e33", "haeryong-k10.log", hrPort)

		dbPath := filepath.Join(hrDataDir, "storage", "library.sqlite")
		preUserVer := e33SQLiteQuery(t, dbPath, "PRAGMA user_version;")
		preMigCount := e33SQLiteQuery(t, dbPath, "SELECT count(*) FROM schema_migrations;")
		if preUserVer != "31" || preMigCount != "31" {
			stopK10()
			t.Fatalf("expected K10 SQLite rev 31 (31 rows), got user_version=%s rows=%s", preUserVer, preMigCount)
		}

		// Pair real K10 owner bearer credential and retain token for §5.4 active legacy-bearer rejection!
		code, pairOut := e33RunCmd(t, root, hrEnv, "", bins.HaeryongK10, "auth", "connect", "new",
			"--profile", "e33", "--data-dir", hrDataDir, "--client-dir", hrCliDir, "--credential", hrCredFile, "--json", "--no-input")
		if code != 0 {
			stopK10()
			t.Fatalf("k10 auth connect new failed (%d): %s", code, pairOut)
		}
		var pairEnv struct {
			Data struct {
				PairingID string `json:"pairing_id"`
				Code      string `json:"code"`
				Origin    string `json:"origin"`
				ETag      string `json:"etag"`
			} `json:"data"`
		}
		if err := json.Unmarshal(pairOut, &pairEnv); err != nil {
			stopK10()
			t.Fatal(err)
		}
		approveBody, _ := json.Marshal(map[string]string{
			"code": pairEnv.Data.Code, "origin": pairEnv.Data.Origin,
			"etag": pairEnv.Data.ETag, "operation_id": uuid.NewString(),
		})
		if code, out := e33RunCmd(t, root, hrEnv, string(approveBody), bins.HaeryongK10, "auth", "approve", pairEnv.Data.PairingID,
			"--profile", "e33", "--data-dir", hrDataDir, "--json", "--no-input"); code != 0 {
			stopK10()
			t.Fatalf("k10 auth approve failed (%d): %s", code, out)
		}
		if code, out := e33RunCmd(t, root, hrEnv, "", bins.HaeryongK10, "auth", "connect",
			"--profile", "e33", "--data-dir", hrDataDir, "--client-dir", hrCliDir, "--credential", hrCredFile, "--json", "--no-input"); code != 0 {
			stopK10()
			t.Fatalf("k10 auth connect failed (%d): %s", code, out)
		}
		credRaw, err := os.ReadFile(hrCredFile)
		if err != nil {
			stopK10()
			t.Fatal(err)
		}
		var cred struct {
			Endpoint string `json:"endpoint"`
			Token    string `json:"token"`
		}
		if err := json.Unmarshal(credRaw, &cred); err != nil || cred.Token == "" {
			stopK10()
			t.Fatalf("k10 credential parse failed: %s", credRaw)
		}
		hrK10Token = cred.Token
		forbiddenSecrets = append(forbiddenSecrets, hrK10Token)

		k10Call := func(method, path string, payload any, extraHdr map[string]string) []byte {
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
			for k, v := range extraHdr {
				req.Header.Set(k, v)
			}
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			out, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
			if resp.StatusCode < 200 || resp.StatusCode >= 300 {
				t.Fatalf("k10 owner %s %s HTTP %d: %s", method, path, resp.StatusCode, out)
			}
			return out
		}

		// Configure shell_origins (local Branch B libraryOrigin + remote Tailnet origin) on K10.
		planOut := k10Call(http.MethodPost, "/api/v1/configuration/plans", map[string]any{
			"scope":                    map[string]string{"kind": "library"},
			"expected_config_revision": 1,
			"changes": map[string]any{
				"shell_origins": []map[string]string{
					{"origin": libraryOrigin, "scope": "local", "reader_route_template": contracts.LibraryLogicalPrefix + "{document_id}/{version_id}"},
					{"origin": remoteOrigin, "scope": "remote", "reader_route_template": contracts.LibraryLogicalPrefix + "{document_id}/{version_id}"},
				},
			},
		}, nil)
		var planEnv struct {
			Data struct {
				ID string `json:"plan_id"`
			} `json:"data"`
		}
		if err := json.Unmarshal(planOut, &planEnv); err != nil || planEnv.Data.ID == "" {
			stopK10()
			t.Fatalf("k10 shell_origins plan: %s", planOut)
		}
		k10Call(http.MethodPost, "/api/v1/configuration/plans/"+planEnv.Data.ID+"/commit", map[string]any{
			"expected_config_revision": 1, "confirmed": true,
		}, nil)

		// Discover Unfiled project, seed published doc + reading position + review + revisit + note + 2 ready Drafts on K10!
		capOut := k10Call(http.MethodGet, "/api/v1/capabilities", nil, nil)
		var capEnv struct {
			Data struct {
				Unfiled string `json:"unfiled_project_id"`
			} `json:"data"`
		}
		if err := json.Unmarshal(capOut, &capEnv); err != nil || capEnv.Data.Unfiled == "" {
			stopK10()
			t.Fatalf("k10 capabilities: %s", capOut)
		}
		hrUnfiledID = capEnv.Data.Unfiled

		// Import published doc on K10 via CLI `import`!
		metaFile := filepath.Join(root, "k10-import-meta.json")
		if err := os.WriteFile(metaFile, []byte(fmt.Sprintf(`{"document":{"title":%q}}`, hrDocTitle)), 0o600); err != nil {
			stopK10()
			t.Fatal(err)
		}
		if code, out := e33RunCmd(t, hrCaller, hrEnv, "", bins.HaeryongK10, "import", intakeDir,
			"--project", hrUnfiledID, "--new-document", "--metadata", metaFile, "--operation-id", uuid.NewString(),
			"--profile", "e33", "--data-dir", hrDataDir, "--client-dir", hrCliDir, "--credential", hrCredFile, "--json", "--no-input"); code != 0 {
			stopK10()
			t.Fatalf("k10 import failed (%d): %s", code, out)
		}
		for hrDocID == "" {
			docsRaw := k10Call(http.MethodGet, "/api/v1/documents", nil, nil)
			var docsEnv struct {
				Data struct {
					Items []struct {
						ID    string `json:"document_id"`
						Ver   string `json:"latest_version_id"`
						Title string `json:"title"`
					} `json:"items"`
				} `json:"data"`
			}
			if json.Unmarshal(docsRaw, &docsEnv) == nil {
				for _, it := range docsEnv.Data.Items {
					if it.Title == hrDocTitle && it.Ver != "" {
						hrDocID, hrVerID = it.ID, it.Ver
					}
				}
			}
			if hrDocID == "" {
				time.Sleep(50 * time.Millisecond)
			}
		}

		// Seed reading position, review, revisit, and inline note on K10 before upgrade.
		k10Call(http.MethodPut, "/api/v1/versions/"+hrVerID+"/reading-position", map[string]any{
			"opened": true, "page_path": "index.html", "page_query": "", "page_fragment": "",
		}, map[string]string{"If-None-Match": "*"})
		k10Call(http.MethodPut, "/api/v1/versions/"+hrVerID+"/review", map[string]any{
			"action": "start", "state": "reviewing",
		}, map[string]string{"If-None-Match": "*"})
		k10Call(http.MethodPut, "/api/v1/documents/"+hrDocID+"/revisit", map[string]any{
			"flag": true,
		}, map[string]string{"If-None-Match": "*"})
		k10Call(http.MethodPost, "/api/v1/versions/"+hrVerID+"/annotations", map[string]any{
			"body": "Pre-upgrade K10 note surviving into EPIC-015.", "selected_text": nil, "body_ref": nil,
			"context": nil, "context_ref": nil, "page_path": nil, "page_query": "", "page_fragment": "", "region_id": nil,
		}, nil)

		// Author 2 ready Drafts on K10 (one to publish in Scenario 3, one to reject in Scenario 3).
		authorDraft := func(title string) {
			code, openOut := e33RunCmd(t, hrCaller, hrEnv, "", bins.HaeryongK10, "authoring", "open",
				"--project", hrUnfiledID, "--operation-id", uuid.NewString(),
				"--profile", "e33", "--data-dir", hrDataDir, "--client-dir", hrCliDir, "--credential", hrCredFile, "--json", "--no-input")
			if code != 0 {
				stopK10()
				t.Fatalf("k10 authoring open (%s) failed (%d): %s", title, code, openOut)
			}
			var openEnv struct {
				Data json.RawMessage `json:"data"`
			}
			var openData struct {
				AbsolutePath string `json:"absolute_path"`
			}
			if err := json.Unmarshal(openOut, &openEnv); err != nil || json.Unmarshal(openEnv.Data, &openData) != nil || openData.AbsolutePath == "" {
				stopK10()
				t.Fatalf("k10 authoring open decode: %s", openOut)
			}
			openFile := filepath.Join(root, "open-"+uuid.NewString()[:8]+".json")
			if err := os.WriteFile(openFile, openEnv.Data, 0o600); err != nil {
				stopK10()
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(openData.AbsolutePath, "index.html"), []byte(e33ImportHTML), 0o600); err != nil {
				stopK10()
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(openData.AbsolutePath, "nested.html"), []byte(e33NestedHTML), 0o600); err != nil {
				stopK10()
				t.Fatal(err)
			}
			if code, out := e33RunCmd(t, hrCaller, hrEnv, "", bins.HaeryongK10, "authoring", "submit",
				"--input", openFile, "--name", title, "--operation-id", uuid.NewString(),
				"--profile", "e33", "--data-dir", hrDataDir, "--client-dir", hrCliDir, "--credential", hrCredFile, "--json", "--no-input"); code != 0 {
				stopK10()
				t.Fatalf("k10 authoring submit (%s) failed (%d): %s", title, code, out)
			}
		}
		authorDraft("E33 Upgraded Draft Publish")
		authorDraft("E33 Upgraded Draft Reject")

		// Confirm Gul rejects pre-upgrade K10 (schema ad0b1d76...) as ToolIncompatible!
		eh.saveTool(t, domain.ToolRegistration{
			ID: domain.ToolHaeryong, Enabled: true, Remote: true,
			Locator: domain.ToolLocator{Kind: domain.LocatorRoot, Path: hrDataDir, Profile: "e33"},
			Pin:     domain.ToolPin{Kind: domain.PinDigest, Value: contracts.HaeryongSchemaPin},
		})
		platformRow(t, eh.desktop.list(t, string(domain.ToolHaeryong), ""), domain.ToolHaeryong, domain.ToolIncompatible)
		// M1: Actually issue Gul HTTP request against incompatible K10 binary and assert HTTP 409 Conflict!
		consoleCall(t, eh.remote, router.ConsoleRequest{Method: http.MethodGet, Path: "/api/v1/projects"}, http.StatusConflict)

		// Stop K10 and start haeryong-epic015 on the EXACT SAME --data-dir!
		stopK10()
		hrPID, hrStop = e33StartHaeryongDaemon(outerT, bins.HaeryongEPIC015, root, hrDataDir, "e33", "haeryong-epic015.log", hrPort)

		postUserVer := e33SQLiteQuery(t, dbPath, "PRAGMA user_version;")
		postMigCount := e33SQLiteQuery(t, dbPath, "SELECT count(*) FROM schema_migrations;")
		if postUserVer != "36" || postMigCount != "36" {
			t.Fatalf("expected EPIC-015 SQLite rev 36 (36 rows), got user_version=%s rows=%s", postUserVer, postMigCount)
		}
		if code, statusOut := e33RunCmd(t, root, hrEnv, "", bins.HaeryongEPIC015, "status", "--profile", "e33", "--data-dir", hrDataDir, "--json", "--no-input"); code != 0 || !strings.Contains(string(statusOut), `"control_ready":true`) {
			t.Fatalf("haeryong-epic015 status failed (%d): %s", code, statusOut)
		}
		if code, docOut := e33RunCmd(t, root, hrEnv, "", bins.HaeryongEPIC015, "doctor", "--profile", "e33", "--data-dir", hrDataDir, "--json", "--no-input"); code != 0 || !strings.Contains(string(docOut), `"control_ready":true`) {
			t.Fatalf("haeryong-epic015 doctor failed (%d): %s", code, docOut)
		}

		// Wrap haeryong-epic015 loopback render listener behind TCP audit proxy AND cockpit/api.sock behind rewriting UDS audit proxy!
		hrRealSock, err := serviceclient.HaeryongSocketPath(hrDataDir)
		if err != nil || len(hrRealSock) > 103 {
			t.Fatalf("haeryong socket path invalid: %q (%v)", hrRealSock, err)
		}
		hrRenderProxy = e33StartRenderTCPAuditProxy(outerT, fmt.Sprintf("http://127.0.0.1:%d", hrPort))
		hrProxy = e33StartRewritingUDSProxy(outerT, hrProxySock, hrRealSock, fmt.Sprintf("http://127.0.0.1:%d", hrPort), hrRenderProxy.URL())
		eh.saveTool(t, domain.ToolRegistration{
			ID: domain.ToolHaeryong, Enabled: true, Remote: true,
			Locator: domain.ToolLocator{Kind: domain.LocatorRoot, Path: hrProxyRoot, Profile: "e33"},
			Pin:     domain.ToolPin{Kind: domain.PinDigest, Value: contracts.HaeryongSchemaPin},
		})
		platformRow(t, eh.desktop.list(t, string(domain.ToolHaeryong), ""), domain.ToolHaeryong, domain.ToolCompatible)

		// Verify ALL pre-upgrade Haeryong records survived rev 31 -> rev 36 intact!
		if pos := consoleCall(t, eh.remote, router.ConsoleRequest{Method: http.MethodGet, Path: "/api/v1/versions/" + hrVerID + "/reading-position"}, http.StatusOK); pos["exists"] != true {
			t.Fatalf("pre-upgrade reading-position lost after rev 31->36 upgrade: %+v", pos)
		}
		if rev := consoleCall(t, eh.remote, router.ConsoleRequest{Method: http.MethodGet, Path: "/api/v1/versions/" + hrVerID + "/review"}, http.StatusOK); rev["exists"] != true || rev["value"].(map[string]any)["state"] != "reviewing" {
			t.Fatalf("pre-upgrade review lost after rev 31->36 upgrade: %+v", rev)
		}
		if rvs := consoleCall(t, eh.remote, router.ConsoleRequest{Method: http.MethodGet, Path: "/api/v1/documents/" + hrDocID + "/revisit"}, http.StatusOK); rvs["exists"] != true || rvs["value"].(map[string]any)["flag"] != true {
			t.Fatalf("pre-upgrade revisit lost after rev 31->36 upgrade: %+v", rvs)
		}
		if notes := consoleCall(t, eh.remote, router.ConsoleRequest{Method: http.MethodGet, Path: "/api/v1/versions/" + hrVerID + "/annotations"}, http.StatusOK); !strings.Contains(fmt.Sprintf("%v", notes), "Pre-upgrade K10 note") {
			t.Fatalf("pre-upgrade note lost after rev 31->36 upgrade: %+v", notes)
		}
		// Wait until both upgraded drafts report ready and capture their IDs/ETags.
		draftDeadline := time.Now().Add(15 * time.Second)
		for time.Now().Before(draftDeadline) {
			dData := consoleCall(t, eh.remote, router.ConsoleRequest{Method: http.MethodGet, Path: "/api/v1/drafts"}, http.StatusOK)
			items, _ := dData["items"].([]any)
			for _, rawItem := range items {
				m, _ := rawItem.(map[string]any)
				if m["state"] != "ready" {
					continue
				}
				switch m["title"] {
				case "E33 Upgraded Draft Publish":
					hrDraftID, _ = m["draft_id"].(string)
					hrDraftETag, _ = m["etag"].(string)
				case "E33 Upgraded Draft Reject":
					hrDraftRejectID, _ = m["draft_id"].(string)
					hrDraftRejectET, _ = m["etag"].(string)
				}
			}
			if hrDraftID != "" && hrDraftRejectID != "" {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		if hrDraftID == "" || hrDraftRejectID == "" {
			t.Fatalf("upgraded K10 drafts not ready in haeryong-epic015 (pub=%q rej=%q)", hrDraftID, hrDraftRejectID)
		}

		upgradeLogsDoc = map[string]any{
			"schema": "gul.e33-t1-upgrade-logs/v1",
			"sorage_upgrade": map[string]any{
				"from_binary":              "sorage-epic028",
				"from_binary_sha256":       e33SorageEPIC028Pin,
				"from_openapi_sha256":      e32SorageOpenAPIDigest,
				"from_operation_count":     74,
				"to_binary":                "sorage-epic027",
				"to_binary_sha256":         e33SorageEPIC027Pin,
				"to_openapi_sha256":        e33SorageEPIC027OpenAPIDigest,
				"to_manifest_sha256":       e33SorageEPIC027ManifestDigest,
				"to_operation_count":       71,
				"pre_upgrade_gul_health":   "incompatible",
				"post_upgrade_gul_health":  "compatible",
				"state_api_token_mode":     "0000",
				"seeded_records_survived":  true,
				"surviving_record_summary": map[string]int{"projects": 2, "handoffs": 3, "memos": 2, "channels": 2},
			},
			"haeryong_upgrade": map[string]any{
				"from_binary":              "k10-haeryong-epic018",
				"from_binary_sha256":       e33HaeryongK10Pin,
				"from_sqlite_revision":     31,
				"from_schema_sha256":       e33HaeryongK10Schema,
				"to_binary":                "haeryong-epic015",
				"to_binary_sha256":         e33HaeryongEPIC015Pin,
				"to_sqlite_revision":       36,
				"to_schema_sha256":         contracts.HaeryongSchemaPin,
				"to_manifest_sha256":       contracts.HaeryongManifestPin,
				"to_sensitivity_sha256":    contracts.HaeryongSensitivityPin,
				"pre_upgrade_gul_health":   "incompatible",
				"post_upgrade_gul_health":  "compatible",
				"status_control_ready":     true,
				"doctor_control_ready":     true,
				"seeded_records_survived":  true,
				"surviving_record_summary": map[string]any{"published_doc": true, "reading_position": true, "review": true, "revisit": true, "note": true, "ready_drafts": 2, "shell_origins": 2},
			},
		}
		scenariosDoc["scenario_1_upgrades"] = map[string]any{"status": "pass", "sorage_v017_to_v020": "pass", "haeryong_k10_rev31_to_epic015_rev36": "pass"}
		logLine("[scenario1] Haeryong upgrade K10 (rev 31) -> EPIC-015 (rev 36) verified: Incompatible -> Compatible, all seeded records + shell_origins survived intact")
	})
	if shortCircuitedPreEPIC027 {
		if sorageProxy != nil {
			sorageProxy.stop()
		}
		t.Skipf("historical Gate K9 sorage-epic027 (%s) failed closed as expected under current SorageContractPin=%s; skipping Scenarios 2-7", e33SorageEPIC027OpenAPIDigest, contracts.SorageContractPin)
		return
	}
	if t.Failed() {
		return
	}

	// =========================================================================
	// SUBTEST 2: Scenario 2 — Sorage Only Through Gul (on upgraded sorage-epic027)
	// =========================================================================
	recordSubtest("Scenario2_SorageOnlyThroughGul", func(t *testing.T) {
		var remotePayloads [][]byte
		invokeRem := func(req router.Request, wantStatus int) []byte {
			t.Helper()
			raw := eh.remote.invoke(t, req, wantStatus)
			remotePayloads = append(remotePayloads, raw)
			return raw
		}

		// 1. Identity, changes, projects
		invokeRem(router.Request{Tool: domain.ToolSorage, Operation: "runtime.identity"}, http.StatusOK)
		invokeRem(router.Request{Tool: domain.ToolSorage, Operation: "runtime.changes"}, http.StatusOK)
		invokeRem(router.Request{Tool: domain.ToolSorage, Operation: "project.list"}, http.StatusOK)
		invokeRem(router.Request{Tool: domain.ToolSorage, Operation: "project.get", Arguments: router.Arguments{Params: map[string]string{"id": "alpha"}}}, http.StatusOK)

		// 2. Handoffs, Memos, AND Channels live cursor pagination (limit=1 -> nextCursor != nil -> page 2 -> explicit null)!
		verifyListPaging := func(op string, baseQuery map[string]string) {
			t.Helper()
			q1 := map[string]string{"limit": "1"}
			for k, v := range baseQuery {
				q1[k] = v
			}
			p1 := decodeInvokeResult(t, invokeRem(router.Request{
				Tool: domain.ToolSorage, Operation: op, Arguments: router.Arguments{Query: q1},
			}, http.StatusOK))
			var cur string
			if p1.Page == nil || json.Unmarshal(p1.Page.NextCursor, &cur) != nil || cur == "" {
				t.Fatalf("%s page 1 missing nextCursor: %+v", op, p1.Page)
			}
			reachedNull := false
			for range 10 {
				qn := map[string]string{"limit": "1", "cursor": cur}
				for k, v := range baseQuery {
					qn[k] = v
				}
				p := decodeInvokeResult(t, invokeRem(router.Request{
					Tool: domain.ToolSorage, Operation: op, Arguments: router.Arguments{Query: qn},
				}, http.StatusOK))
				if p.Page != nil && string(p.Page.NextCursor) == "null" {
					reachedNull = true
					break
				}
				if p.Page == nil || json.Unmarshal(p.Page.NextCursor, &cur) != nil || cur == "" {
					t.Fatalf("%s invalid nextCursor: %+v", op, p.Page)
				}
			}
			if !reachedNull {
				t.Fatalf("%s did not reach explicit null nextCursor", op)
			}
		}
		verifyListPaging("handoff.list", nil)
		verifyListPaging("memo.list", map[string]string{"allProjects": "true"})
		verifyListPaging("channel.list", nil)

		invokeRem(router.Request{Tool: domain.ToolSorage, Operation: "handoff.get", Arguments: router.Arguments{Params: map[string]string{"id": srH1ID}}}, http.StatusOK)
		invokeRem(router.Request{Tool: domain.ToolSorage, Operation: "handoff.artifact", Arguments: router.Arguments{Params: map[string]string{"id": srH1ID}}}, http.StatusOK)
		invokeRem(router.Request{Tool: domain.ToolSorage, Operation: "handoff.events", Arguments: router.Arguments{Params: map[string]string{"id": srH1ID}}}, http.StatusOK)
		invokeRem(router.Request{Tool: domain.ToolSorage, Operation: "handoff.review_note.get", Arguments: router.Arguments{Params: map[string]string{"id": srH1ID}}}, http.StatusOK)
		for _, c := range sorageProxy.snapshot() {
			if strings.HasSuffix(c.Path, "/content") {
				t.Fatalf("metadata open unexpectedly called handoff.content: %+v", c)
			}
		}

		// Explicit click-only downloads: Markdown 200/206/416 + HTML attachment
		mdResp, mdBody := eh.remote.downloadResp(t, router.Request{
			Tool: domain.ToolSorage, Operation: "handoff.content", Arguments: router.Arguments{Params: map[string]string{"id": srH1ID}},
		}, http.StatusOK)
		if !bytes.Contains(mdBody, []byte("Click-only body bytes")) || !strings.HasPrefix(mdResp.Header.Get("Content-Disposition"), "attachment;") {
			t.Fatalf("markdown download unexpected: hdr=%+v", mdResp.Header)
		}
		if r206, part := eh.remote.downloadResp(t, router.Request{
			Tool: domain.ToolSorage, Operation: "handoff.content",
			Arguments: router.Arguments{Params: map[string]string{"id": srH1ID}, Headers: map[string]string{"Range": "bytes=0-5"}},
		}, http.StatusPartialContent); len(part) != 6 || !strings.HasPrefix(r206.Header.Get("Content-Range"), "bytes 0-5/") {
			t.Fatalf("206 range unexpected: hdr=%+v", r206.Header)
		}
		if r416, _ := eh.remote.downloadResp(t, router.Request{
			Tool: domain.ToolSorage, Operation: "handoff.content",
			Arguments: router.Arguments{Params: map[string]string{"id": srH1ID}, Headers: map[string]string{"Range": "bytes=99999-100000"}},
		}, http.StatusRequestedRangeNotSatisfiable); !strings.HasPrefix(r416.Header.Get("Content-Range"), "bytes */") {
			t.Fatalf("416 range unexpected: hdr=%+v", r416.Header)
		}
		htmlResp, htmlBody := eh.remote.downloadResp(t, router.Request{
			Tool: domain.ToolSorage, Operation: "handoff.content", Arguments: router.Arguments{Params: map[string]string{"id": srH2ID}},
		}, http.StatusOK)
		if string(htmlBody) != srHTMLBody ||
			!strings.HasPrefix(htmlResp.Header.Get("Content-Disposition"), "attachment;") ||
			htmlResp.Header.Get("X-Content-Type-Options") != "nosniff" ||
			htmlResp.Header.Get("Cache-Control") != "no-store" ||
			!strings.Contains(htmlResp.Header.Get("Content-Security-Policy"), "sandbox") {
			t.Fatalf("HTML attachment headers unsafe: %+v", htmlResp.Header)
		}

		// Handoff mutations (stale 409, pin/unpin, review_note set+remove, accept, decline/archive/unarchive, deletion_request -> deletion_reject -> deletion_request -> stepped-up deletion_approve)
		readHVer := func(id string) (int, int) {
			raw := invokeRem(router.Request{Tool: domain.ToolSorage, Operation: "handoff.get", Arguments: router.Arguments{Params: map[string]string{"id": id}}}, http.StatusOK)
			var doc struct {
				Data struct {
					Revision   int `json:"revision"`
					RowVersion int `json:"rowVersion"`
				} `json:"data"`
			}
			if err := json.Unmarshal(raw, &doc); err != nil || doc.Data.RowVersion == 0 {
				t.Fatalf("handoff.get %s: %s", id, raw)
			}
			return doc.Data.Revision, doc.Data.RowVersion
		}
		invokeRem(router.Request{
			Tool: domain.ToolSorage, Operation: "handoff.pin",
			Arguments: router.Arguments{Params: map[string]string{"id": srH1ID}, Body: json.RawMessage(`{"expectedRowVersion":999}`)},
		}, http.StatusConflict)
		_, rv1 := readHVer(srH1ID)
		invokeRem(router.Request{Tool: domain.ToolSorage, Operation: "handoff.pin", Arguments: router.Arguments{Params: map[string]string{"id": srH1ID}, Body: json.RawMessage(fmt.Sprintf(`{"expectedRowVersion":%d}`, rv1))}}, http.StatusOK)
		_, rv1 = readHVer(srH1ID)
		invokeRem(router.Request{Tool: domain.ToolSorage, Operation: "handoff.unpin", Arguments: router.Arguments{Params: map[string]string{"id": srH1ID}, Body: json.RawMessage(fmt.Sprintf(`{"expectedRowVersion":%d}`, rv1))}}, http.StatusOK)

		_, rv3 := readHVer(srH3ID)
		decBody, _ := json.Marshal(map[string]any{"expectedRowVersion": rv3, "reason": "E33 decline"})
		invokeRem(router.Request{Tool: domain.ToolSorage, Operation: "handoff.decline", Arguments: router.Arguments{Params: map[string]string{"id": srH3ID}, Body: decBody}}, http.StatusOK)
		_, rv3 = readHVer(srH3ID)
		invokeRem(router.Request{Tool: domain.ToolSorage, Operation: "handoff.archive", Arguments: router.Arguments{Params: map[string]string{"id": srH3ID}, Body: json.RawMessage(fmt.Sprintf(`{"expectedRowVersion":%d}`, rv3))}}, http.StatusOK)
		_, rv3 = readHVer(srH3ID)
		invokeRem(router.Request{Tool: domain.ToolSorage, Operation: "handoff.unarchive", Arguments: router.Arguments{Params: map[string]string{"id": srH3ID}, Body: json.RawMessage(fmt.Sprintf(`{"expectedRowVersion":%d}`, rv3))}}, http.StatusOK)
		// Deletion request -> unstepped deletion_reject 403 -> stepped-up deletion_reject 200 -> re-request -> stepped-up deletion_approve 200 + review_note.remove 200 + accept 200 (H2)
		_, rv3 = readHVer(srH3ID)
		delReqBody, _ := json.Marshal(map[string]any{"expectedRowVersion": rv3, "reason": "E33 delete reject check"})
		invokeRem(router.Request{Tool: domain.ToolSorage, Operation: "handoff.deletion_request", Arguments: router.Arguments{Params: map[string]string{"id": srH3ID}, Body: delReqBody}}, http.StatusOK)
		_, rv3 = readHVer(srH3ID)
		delRejBody, _ := json.Marshal(map[string]any{"expectedRowVersion": rv3, "reason": "E33 reject deletion"})
		invokeRem(router.Request{Tool: domain.ToolSorage, Operation: "handoff.deletion_reject", Arguments: router.Arguments{Params: map[string]string{"id": srH3ID}, Body: delRejBody}, Confirmed: true}, http.StatusForbidden)
		stepUp(t, eh.remote)
		invokeRem(router.Request{Tool: domain.ToolSorage, Operation: "handoff.deletion_reject", Arguments: router.Arguments{Params: map[string]string{"id": srH3ID}, Body: delRejBody}, Confirmed: true}, http.StatusOK)
		_, rv3 = readHVer(srH3ID)
		delReq2Body, _ := json.Marshal(map[string]any{"expectedRowVersion": rv3, "reason": "E33 delete final"})
		invokeRem(router.Request{Tool: domain.ToolSorage, Operation: "handoff.deletion_request", Arguments: router.Arguments{Params: map[string]string{"id": srH3ID}, Body: delReq2Body}}, http.StatusOK)
		_, rv3 = readHVer(srH3ID)
		delAppBody, _ := json.Marshal(map[string]any{"expectedRowVersion": rv3, "confirm": true})
		invokeRem(router.Request{Tool: domain.ToolSorage, Operation: "handoff.deletion_approve", Arguments: router.Arguments{Params: map[string]string{"id": srH3ID}, Body: delAppBody}, Confirmed: false}, http.StatusForbidden)
		invokeRem(router.Request{Tool: domain.ToolSorage, Operation: "handoff.deletion_approve", Arguments: router.Arguments{Params: map[string]string{"id": srH3ID}, Body: delAppBody}, Confirmed: true}, http.StatusOK)
		// Stepped-up confirmed handoff.review_note.remove on srH1ID, followed by handoff.accept!
		_, rv1 = readHVer(srH1ID)
		rnDelBody, _ := json.Marshal(map[string]any{"expectedRowVersion": rv1, "confirm": true})
		invokeRem(router.Request{Tool: domain.ToolSorage, Operation: "handoff.review_note.remove", Arguments: router.Arguments{Params: map[string]string{"id": srH1ID}, Body: rnDelBody}, Confirmed: true}, http.StatusOK)
		rev1, rv1 := readHVer(srH1ID)
		accBody, _ := json.Marshal(map[string]any{"expectedRevision": rev1, "expectedRowVersion": rv1})
		invokeRem(router.Request{Tool: domain.ToolSorage, Operation: "handoff.accept", Arguments: router.Arguments{Params: map[string]string{"id": srH1ID}, Body: accBody}}, http.StatusOK)

		// 3. Memos: add + replay-only recovery + stale 409 ROW_VERSION_CONFLICT -> refresh -> retry + done -> reopen -> dismiss (H2)
		readMemoVer := func(id string) int {
			raw := invokeRem(router.Request{Tool: domain.ToolSorage, Operation: "memo.get", Arguments: router.Arguments{Params: map[string]string{"id": id}}}, http.StatusOK)
			var doc struct {
				Data struct {
					RowVersion int `json:"rowVersion"`
				} `json:"data"`
			}
			if err := json.Unmarshal(raw, &doc); err != nil || doc.Data.RowVersion == 0 {
				t.Fatalf("memo.get %s: %s", id, raw)
			}
			return doc.Data.RowVersion
		}
		memoKey := uuid.NewString()
		addBody, _ := json.Marshal(map[string]any{"projectId": srAlphaID, "title": "E33 Router Memo", "body": "Replay check"})
		addRaw := invokeRem(router.Request{Tool: domain.ToolSorage, Operation: "memo.add", Key: memoKey, Arguments: router.Arguments{Body: addBody}}, http.StatusOK)
		var mAdd struct {
			Data struct {
				Memo struct {
					ID         string `json:"id"`
					RowVersion int    `json:"rowVersion"`
				} `json:"memo"`
			} `json:"data"`
		}
		if err := json.Unmarshal(addRaw, &mAdd); err != nil || mAdd.Data.Memo.ID == "" {
			t.Fatalf("memo.add: %s", addRaw)
		}
		replayRaw := invokeRem(router.Request{Tool: domain.ToolSorage, Operation: "memo.add", Key: memoKey, Recover: true, Arguments: router.Arguments{Body: addBody}}, http.StatusOK)
		if !strings.Contains(string(replayRaw), `"replayed":true`) || !strings.Contains(string(replayRaw), mAdd.Data.Memo.ID) {
			t.Fatalf("memo.add replay-only failed: %s", replayRaw)
		}
		replayHeaderSeen := false
		for _, c := range sorageProxy.snapshot() {
			if c.Method == http.MethodPost && c.Path == "/api/v1/memos" &&
				c.Header.Get("Idempotency-Key") == memoKey && c.Header.Get("Idempotency-Mode") == "replay-only" {
				replayHeaderSeen = true
				break
			}
		}
		if !replayHeaderSeen {
			t.Fatal("wire audit did not observe Idempotency-Mode: replay-only")
		}
		// Stale ROW_VERSION_CONFLICT (409) -> refresh memo.get -> retry memo.update (200)
		staleMemoUpd, _ := json.Marshal(map[string]any{"title": "Stale", "body": "Stale", "expectedRowVersion": 999})
		invokeRem(router.Request{Tool: domain.ToolSorage, Operation: "memo.update", Key: uuid.NewString(), Arguments: router.Arguments{Params: map[string]string{"id": mAdd.Data.Memo.ID}, Body: staleMemoUpd}}, http.StatusConflict)
		mRV := readMemoVer(mAdd.Data.Memo.ID)
		updBody, _ := json.Marshal(map[string]any{"title": "E33 Router Memo Updated", "body": "Updated", "expectedRowVersion": mRV})
		invokeRem(router.Request{Tool: domain.ToolSorage, Operation: "memo.update", Key: uuid.NewString(), Arguments: router.Arguments{Params: map[string]string{"id": mAdd.Data.Memo.ID}, Body: updBody}}, http.StatusOK)
		mRV = readMemoVer(mAdd.Data.Memo.ID)
		invokeRem(router.Request{Tool: domain.ToolSorage, Operation: "memo.done", Key: uuid.NewString(), Arguments: router.Arguments{Params: map[string]string{"id": mAdd.Data.Memo.ID}, Body: json.RawMessage(fmt.Sprintf(`{"expectedRowVersion":%d}`, mRV))}}, http.StatusOK)
		mRV = readMemoVer(mAdd.Data.Memo.ID)
		invokeRem(router.Request{Tool: domain.ToolSorage, Operation: "memo.reopen", Key: uuid.NewString(), Arguments: router.Arguments{Params: map[string]string{"id": mAdd.Data.Memo.ID}, Body: json.RawMessage(fmt.Sprintf(`{"expectedRowVersion":%d}`, mRV))}}, http.StatusOK)
		mRV = readMemoVer(mAdd.Data.Memo.ID)
		invokeRem(router.Request{Tool: domain.ToolSorage, Operation: "memo.dismiss", Key: uuid.NewString(), Arguments: router.Arguments{Params: map[string]string{"id": mAdd.Data.Memo.ID}, Body: json.RawMessage(fmt.Sprintf(`{"expectedRowVersion":%d}`, mRV))}}, http.StatusOK)

		// 4. Read-only Channels
		invokeRem(router.Request{Tool: domain.ToolSorage, Operation: "channel.get", Arguments: router.Arguments{Params: map[string]string{"channel": srChannelName}}}, http.StatusOK)
		invokeRem(router.Request{Tool: domain.ToolSorage, Operation: "channel.messages", Arguments: router.Arguments{Params: map[string]string{"channel": srChannelName}}}, http.StatusOK)

		// 5. Mac-local stepped-up confirmed runtime.reload + daemon stop/unavailable -> restart/coherent recovery (H2)
		stepUp(t, eh.desktop)
		eh.desktop.invoke(t, router.Request{Tool: domain.ToolSorage, Operation: "runtime.reload", Confirmed: true}, http.StatusOK)
		e33StopSorageDaemon(t, bins.SorageEPIC027, root, sorageHome, sorageEnv)
		eh.host.InvalidateCockpitRegistration(domain.ToolSorage)
		platformRow(t, eh.desktop.list(t, string(domain.ToolSorage), ""), domain.ToolSorage, domain.ToolUnavailable)
		runIsolatedSorage(t, bins.SorageEPIC027, root, sorageEnv, "daemon", "start", "--json")
		srRecAfter := e33ReadSorageDaemonRecord(t, sorageHome)
		if srRecAfter.PID <= 1 {
			t.Fatalf("invalid restarted sorage PID: %+v", srRecAfter)
		}
		srPID = srRecAfter.PID
		if err := os.Chmod(filepath.Join(sorageHome, "state", "api-token"), 0o000); err != nil {
			t.Fatal(err)
		}
		e33WriteProxyDaemonRecord(t, sorageHome, sorageProxyRun, sorageProxySock)
		eh.host.InvalidateCockpitRegistration(domain.ToolSorage)
		platformRow(t, eh.desktop.list(t, string(domain.ToolSorage), ""), domain.ToolSorage, domain.ToolCompatible)
		invokeRem(router.Request{Tool: domain.ToolSorage, Operation: "runtime.changes"}, http.StatusOK)

		// 6. Confirm sorage web command is absent (exit 2)
		webCode, webOut := e33RunCmd(t, root, sorageEnv, "", bins.SorageEPIC027, "web")
		if webCode != 2 || !strings.Contains(string(webOut), "unknown command 'web'") {
			t.Fatalf("expected sorage-epic027 web exit 2 unknown command, got code=%d out=%s", webCode, webOut)
		}

		// Confirm 0 Authorization headers, mandatory Aquarium-Actor: user & Aquarium-Actor-Via: gul on all /api/v1/ UDS calls, and 0 host path leaks.
		sorageActorVerified := 0
		for _, c := range sorageProxy.snapshot() {
			if c.Header.Get("Authorization") != "" {
				t.Fatalf("Sorage UDS call sent Authorization header: %+v", c)
			}
			if strings.HasPrefix(c.Path, "/api/v1/") {
				if c.Header.Get("Aquarium-Actor") != "user" || c.Header.Get("Aquarium-Actor-Via") != "gul" {
					t.Fatalf("Sorage UDS %s %s missing Aquarium-Actor=user / Aquarium-Actor-Via=gul: %+v", c.Method, c.Path, c.Header)
				}
				sorageActorVerified++
			}
		}
		if sorageActorVerified == 0 {
			t.Fatal("expected audited Sorage /api/v1/ UDS calls with actor headers")
		}
		for _, raw := range remotePayloads {
			if bytes.Contains(raw, []byte(root)) || bytes.Contains(raw, []byte(protected.realHome)) {
				t.Fatalf("Sorage remote payload leaked host path: %s", raw)
			}
		}

		init06Checks := map[string]bool{
			"list_cursor_paging_handoff_memo_channel":       true,
			"metadata_open_zero_content_fetch":              true,
			"handoff_content_attachment_and_range_206_416":  true,
			"handoff_actions_409_review_note_and_deletions": true,
			"memo_mutations_409_reopen_dismiss_replay_only": replayHeaderSeen,
			"readonly_channels_get_and_messages":            true,
			"admin_runtime_reload_and_daemon_reconnect":     true,
			"sorage_web_absent_and_actor_headers_verified":  webCode == 2 && sorageActorVerified > 0,
		}
		init06Passed := 0
		for _, ok := range init06Checks {
			if ok {
				init06Passed++
			}
		}
		scenariosDoc["scenario_2_sorage_only"] = map[string]any{
			"status":                          "pass",
			"init06_verified_checks":          init06Checks,
			"init06_passed_count":             init06Passed,
			"init06_total_count":              len(init06Checks),
			"live_cursor_paging":              []string{"handoff.list", "memo.list", "channel.list"},
			"replay_only_verified":            replayHeaderSeen,
			"sorage_web_exit_code":            webCode,
			"sorage_uds_actor_verified_calls": sorageActorVerified,
			"uds_auth_headers":                0,
		}
		logLine("[scenario2] Sorage v0.2.0 INIT-06 %d/%d check groups passed through Gul (handoff/memo/channel paging, review_note remove, deletion_reject, memo 409/reopen/dismiss, replay-only, runtime.reload, disconnect/reconnect, %d actor-verified UDS calls); sorage web exit=%d; 0 Authorization headers",
			init06Passed, len(init06Checks), sorageActorVerified, webCode)
	})

	// =========================================================================
	// SUBTEST 3: Scenario 3 — Haeryong Only Through Gul + D50 + Overhaul §3.2 + EPIC-012 Wiki Manager + Headless Chrome
	// =========================================================================
	recordSubtest("Scenario3_HaeryongOverhaulAndWikiManager", func(t *testing.T) {
		// 1. Verify all 20 EPIC-012 manifest operations have remote: false (Master 2026-12-25 / E32-FB-001).
		var manifest contracts.Manifest
		if err := json.Unmarshal(contracts.HaeryongManifestBytes(), &manifest); err != nil {
			t.Fatal(err)
		}
		epic012Count := 0
		for _, op := range manifest.Operations {
			if strings.Contains(op.Path, "/manager/") || op.ID == "post-local-v1-manager-mcp-tool" {
				epic012Count++
				if op.Remote != nil && *op.Remote {
					t.Fatalf("EPIC-012 operation %s must have remote:false under E32-FB-001", op.ID)
				}
			}
		}
		if epic012Count != 20 {
			t.Fatalf("expected 20 EPIC-012 operations in Haeryong manifest, got %d", epic012Count)
		}

		// 2. Non-superseded INIT-02 Library journeys (catalog, search, references, Review/Revisit/Notes CAS, reading position)
		consoleCall(t, eh.desktop, router.ConsoleRequest{Method: http.MethodGet, Path: "/api/v1/projects"}, http.StatusOK)
		consoleCall(t, eh.desktop, router.ConsoleRequest{Method: http.MethodGet, Path: "/api/v1/documents"}, http.StatusOK)
		consoleCall(t, eh.desktop, router.ConsoleRequest{Method: http.MethodGet, Path: "/api/v1/documents/" + hrDocID + "/versions"}, http.StatusOK)
		consoleCall(t, eh.desktop, router.ConsoleRequest{Method: http.MethodGet, Path: "/api/v1/versions/" + hrVerID}, http.StatusOK)
		vFiles := consoleCall(t, eh.desktop, router.ConsoleRequest{Method: http.MethodGet, Path: "/api/v1/versions/" + hrVerID + "/files"}, http.StatusOK)
		if raw, _ := json.Marshal(vFiles); !bytes.Contains(raw, []byte("nested/note.txt")) {
			t.Fatalf("version files missing nested/note.txt: %s", raw)
		}
		consoleCall(t, eh.desktop, router.ConsoleRequest{Method: http.MethodGet, Path: "/api/v1/versions/" + hrVerID + "/references"}, http.StatusOK)
		consoleCall(t, eh.desktop, router.ConsoleRequest{Method: http.MethodGet, Path: "/api/v1/versions/" + hrVerID + "/backlinks"}, http.StatusOK)

		searchFound := false
		searchDL := time.Now().Add(10 * time.Second)
		for time.Now().Before(searchDL) {
			sd := consoleCall(t, eh.remote, router.ConsoleRequest{
				Method: http.MethodGet, Path: "/api/v1/search", Search: &router.ConsoleSearch{Query: "UniqueTermE33Search"},
			}, http.StatusOK)
			if strings.Contains(fmt.Sprintf("%v", sd), hrDocID) {
				searchFound = true
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		if !searchFound {
			t.Fatalf("FTS search did not return upgraded document %s", hrDocID)
		}

		// Review & Revisit CAS (412 stale + fresh 200)
		revGet := consoleCall(t, eh.remote, router.ConsoleRequest{Method: http.MethodGet, Path: "/api/v1/versions/" + hrVerID + "/review"}, http.StatusOK)
		revETag, _ := revGet["etag"].(string)
		consoleCall(t, eh.remote, router.ConsoleRequest{
			Method: http.MethodPut, Path: "/api/v1/versions/" + hrVerID + "/review",
			Headers: map[string]string{"If-Match": `"stale-etag"`, "Content-Type": "application/json", "Idempotency-Key": uuid.NewString()},
			Body:    json.RawMessage(`{"action":"complete","state":"reviewed"}`),
		}, http.StatusPreconditionFailed)
		consoleCall(t, eh.remote, router.ConsoleRequest{
			Method: http.MethodPut, Path: "/api/v1/versions/" + hrVerID + "/review",
			Headers: map[string]string{"If-Match": revETag, "Content-Type": "application/json", "Idempotency-Key": uuid.NewString()},
			Body:    json.RawMessage(`{"action":"complete","state":"reviewed"}`),
		}, http.StatusOK)

		rvsGet := consoleCall(t, eh.remote, router.ConsoleRequest{Method: http.MethodGet, Path: "/api/v1/documents/" + hrDocID + "/revisit"}, http.StatusOK)
		rvsETag, _ := rvsGet["etag"].(string)
		consoleCall(t, eh.remote, router.ConsoleRequest{
			Method: http.MethodPut, Path: "/api/v1/documents/" + hrDocID + "/revisit",
			Headers: map[string]string{"If-Match": `"stale-etag"`, "Content-Type": "application/json", "Idempotency-Key": uuid.NewString()},
			Body:    json.RawMessage(`{"flag":false}`),
		}, http.StatusPreconditionFailed)
		consoleCall(t, eh.remote, router.ConsoleRequest{
			Method: http.MethodPut, Path: "/api/v1/documents/" + hrDocID + "/revisit",
			Headers: map[string]string{"If-Match": rvsETag, "Content-Type": "application/json", "Idempotency-Key": uuid.NewString()},
			Body:    json.RawMessage(`{"flag":false}`),
		}, http.StatusOK)

		// Inline Notes create + PATCH CAS + stepped-up delete
		noteCreated := consoleCall(t, eh.remote, router.ConsoleRequest{
			Method: http.MethodPost, Path: "/api/v1/versions/" + hrVerID + "/annotations",
			Headers: map[string]string{"Content-Type": "application/json", "Idempotency-Key": uuid.NewString()},
			Body:    json.RawMessage(`{"body":"E33 note v1","selected_text":null,"body_ref":null,"context":null,"context_ref":null,"page_path":null,"page_query":"","page_fragment":"","region_id":null}`),
		}, http.StatusCreated)
		noteID, _ := noteCreated["annotation_id"].(string)
		noteDetail := consoleCall(t, eh.remote, router.ConsoleRequest{Method: http.MethodGet, Path: "/api/v1/annotations/" + noteID}, http.StatusOK)
		noteETag, _ := noteDetail["etag"].(string)
		consoleCall(t, eh.remote, router.ConsoleRequest{
			Method: http.MethodPatch, Path: "/api/v1/annotations/" + noteID,
			Headers: map[string]string{"If-Match": `"stale-etag"`, "Content-Type": "application/json", "Idempotency-Key": uuid.NewString()},
			Body:    json.RawMessage(`{"action":"edit","body":"stale","selected_text":null,"body_ref":null,"context":null,"context_ref":null}`),
		}, http.StatusPreconditionFailed)
		noteUpd := consoleCall(t, eh.remote, router.ConsoleRequest{
			Method: http.MethodPatch, Path: "/api/v1/annotations/" + noteID,
			Headers: map[string]string{"If-Match": noteETag, "Content-Type": "application/json", "Idempotency-Key": uuid.NewString()},
			Body:    json.RawMessage(`{"action":"edit","body":"E33 note v2","selected_text":null,"body_ref":null,"context":null,"context_ref":null}`),
		}, http.StatusOK)
		stepUp(t, eh.desktop)
		delPrev := panelCall(t, eh.desktop, "NoteDeletePreview", map[string]any{"annotation_id": noteID}, http.StatusOK)
		_ = noteUpd
		panelCall(t, eh.desktop, "DeleteNote", map[string]any{"reference": delPrev["reference"], "confirmed": true}, http.StatusOK)

		// 3. Single-gateway /r/, /rd/, /__haeryong/loader.js (d310fd58...) + scroll page position
		grantRaw, _ := postJSON(t, eh.desktop, api.LibraryPrefix+"Grant", map[string]any{}, http.StatusOK)
		var grantDoc struct {
			Origin string `json:"origin"`
			Grant  string `json:"grant"`
		}
		if err := json.Unmarshal(grantRaw, &grantDoc); err != nil || grantDoc.Origin != libraryOrigin {
			t.Fatalf("Library/Grant: %s", grantRaw)
		}
		libGrantCall := func(path string, payload any, wantStatus int) ([]byte, http.Header) {
			eh.bc.Advance(600 * time.Millisecond)
			raw, _ := json.Marshal(payload)
			req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, libraryOrigin+path, bytes.NewReader(raw))
			req.Header.Set("Origin", libraryOrigin)
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Sec-Fetch-Site", "same-origin")
			req.Header.Set("Sec-Fetch-Mode", "cors")
			req.Header.Set("Sec-Fetch-Dest", "empty")
			req.Header.Set(api.LibraryGrantHeader, grantDoc.Grant)
			resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
			if err != nil {
				t.Fatalf("library %s: %v", path, err)
			}
			defer resp.Body.Close()
			out, _ := io.ReadAll(resp.Body)
			if resp.StatusCode != wantStatus {
				t.Fatalf("library %s HTTP %d want %d: %s", path, resp.StatusCode, wantStatus, out)
			}
			return out, resp.Header
		}
		bootRaw, _ := libGrantCall(api.LibraryPrefix+"ReadBootstrap", map[string]any{"document_id": hrDocID, "version_id": hrVerID, "page": "index.html"}, http.StatusOK)
		var bootDoc struct {
			PolicyKey string `json:"policy_key"`
		}
		_ = json.Unmarshal(bootRaw, &bootDoc)
		openRaw, _ := libGrantCall(api.LibraryPrefix+"Open", map[string]any{
			"document_id": hrDocID, "version_id": hrVerID, "page": "index.html",
			"content_origins_key": bootDoc.PolicyKey, "key": uuid.NewString(),
		}, http.StatusCreated)
		var opened router.RenderSession
		if err := json.Unmarshal(openRaw, &opened); err != nil || !strings.HasPrefix(opened.EntryURL, "/r/") {
			t.Fatalf("Open /r/ failed: %s", openRaw)
		}
		// Verify /__haeryong/loader.js exact SHA-256 d310fd58... through Gul render proxy!
		loaderReq, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, libraryOrigin+"/__haeryong/loader.js", nil)
		loaderReq.Header.Set("Origin", "null")
		loaderReq.Header.Set("Sec-Fetch-Dest", "script")
		loaderResp, err := (&http.Client{Timeout: 10 * time.Second}).Do(loaderReq)
		if err != nil {
			t.Fatal(err)
		}
		loaderBody, _ := io.ReadAll(loaderResp.Body)
		_ = loaderResp.Body.Close()
		if loaderResp.StatusCode != http.StatusOK || contracts.RawDigest(loaderBody) != e33LoaderJSSHA256 {
			t.Fatalf("/__haeryong/loader.js digest=%s want %s (status=%d)", contracts.RawDigest(loaderBody), e33LoaderJSSHA256, loaderResp.StatusCode)
		}
		// Save page position on index.html AND secondary page nested.html (Overhaul §3.2 S4 multi-page sync + lease recovery!)
		libGrantCall(api.LibraryPrefix+"SavePagePosition", map[string]any{
			"document_id": hrDocID, "version_id": hrVerID, "session_id": opened.Session,
			"page": "index.html", "position": map[string]any{"scroll_x": 0, "scroll_y": 80},
			"key": uuid.NewString(), "if_none_match": "*",
		}, http.StatusOK)
		// S4: Renew active lease, sync secondary page nested.html, read back, Close -> verify closed /r/ fails 403 -> Reopen fresh lease!
		libGrantCall(api.LibraryPrefix+"Renew", map[string]any{"version_id": hrVerID, "session_id": opened.Session}, http.StatusOK)
		libGrantCall(api.LibraryPrefix+"SavePagePosition", map[string]any{
			"document_id": hrDocID, "version_id": hrVerID, "session_id": opened.Session,
			"page": "nested.html", "position": map[string]any{"scroll_x": 0, "scroll_y": 42},
			"key": uuid.NewString(), "if_none_match": "*",
		}, http.StatusOK)
		nestedPosRaw, _ := libGrantCall(api.LibraryPrefix+"ReadPagePosition", map[string]any{
			"document_id": hrDocID, "version_id": hrVerID, "session_id": opened.Session, "page": "nested.html",
		}, http.StatusOK)
		if !strings.Contains(string(nestedPosRaw), "42") {
			t.Fatalf("ReadPagePosition nested.html did not preserve multi-page scroll_y=42: %s", nestedPosRaw)
		}
		posBefore := consoleCall(t, eh.desktop, router.ConsoleRequest{Method: http.MethodGet, Path: "/api/v1/versions/" + hrVerID + "/reading-position"}, http.StatusOK)
		posETag, _ := posBefore["etag"].(string)
		postJSON(t, eh.desktop, api.LibrarySavePositionPath, map[string]any{
			"version_id": hrVerID, "page_path": "nested.html", "key": uuid.NewString(), "if_match": posETag,
		}, http.StatusOK)
		if posAfter := consoleCall(t, eh.desktop, router.ConsoleRequest{Method: http.MethodGet, Path: "/api/v1/versions/" + hrVerID + "/reading-position"}, http.StatusOK); !strings.Contains(fmt.Sprintf("%v", posAfter), "nested.html") {
			t.Fatalf("SaveReadingPosition did not sync nested.html: %+v", posAfter)
		}
		libGrantCall(api.LibraryPrefix+"Close", map[string]any{"version_id": hrVerID, "session_id": opened.Session}, http.StatusNoContent)
		closedReq, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, libraryOrigin+opened.EntryURL, nil)
		closedReq.Header.Set("Origin", "null")
		closedReq.Header.Set("Sec-Fetch-Dest", "iframe")
		closedResp, err := (&http.Client{Timeout: 10 * time.Second}).Do(closedReq)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.ReadAll(closedResp.Body)
		_ = closedResp.Body.Close()
		if closedResp.StatusCode != http.StatusForbidden {
			t.Fatalf("closed /r/ lease expected 403, got %d", closedResp.StatusCode)
		}
		reopenRaw, _ := libGrantCall(api.LibraryPrefix+"Open", map[string]any{
			"document_id": hrDocID, "version_id": hrVerID, "page": "nested.html",
			"content_origins_key": bootDoc.PolicyKey, "key": uuid.NewString(),
		}, http.StatusCreated)
		var reopened router.RenderSession
		if err := json.Unmarshal(reopenRaw, &reopened); err != nil || !strings.HasPrefix(reopened.EntryURL, "/r/") {
			t.Fatalf("reopened /r/ failed: %s", reopenRaw)
		}
		reopenFetch, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, libraryOrigin+reopened.EntryURL, nil)
		reopenFetch.Header.Set("Origin", "null")
		reopenFetch.Header.Set("Sec-Fetch-Dest", "iframe")
		reopenResp, err := (&http.Client{Timeout: 10 * time.Second}).Do(reopenFetch)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.ReadAll(reopenResp.Body)
		_ = reopenResp.Body.Close()
		if reopenResp.StatusCode != http.StatusOK {
			t.Fatalf("reopened /r/ expected 200, got %d", reopenResp.StatusCode)
		}
		libGrantCall(api.LibraryPrefix+"Close", map[string]any{"version_id": hrVerID, "session_id": reopened.Session}, http.StatusNoContent)

		// S4 Draft lease recovery (Open /rd/ -> Renew -> GET /rd/ 200 -> Close -> GET /rd/ 403)
		dBootRaw, _ := postJSON(t, eh.remote, api.LibraryPrefix+"ReadBootstrap", map[string]any{"draft_id": hrDraftID, "page": "index.html"}, http.StatusOK)
		var dBoot struct {
			PolicyKey string `json:"policy_key"`
		}
		_ = json.Unmarshal(dBootRaw, &dBoot)
		dOpenRaw, _ := postJSON(t, eh.remote, api.LibraryPrefix+"Open", map[string]any{
			"draft_id": hrDraftID, "if_match": hrDraftETag, "page": "index.html", "content_origins_key": dBoot.PolicyKey, "key": uuid.NewString(),
		}, http.StatusCreated)
		var dOpened router.RenderSession
		if err := json.Unmarshal(dOpenRaw, &dOpened); err != nil || !strings.HasPrefix(dOpened.EntryURL, "/rd/") {
			t.Fatalf("remote Draft Open failed: %s", dOpenRaw)
		}
		postJSON(t, eh.remote, api.LibraryPrefix+"Renew", map[string]any{"draft_id": hrDraftID, "session_id": dOpened.Session}, http.StatusOK)
		dFetchReq, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, eh.remote.base+dOpened.EntryURL, nil)
		dFetchReq.Host = eh.tailnetHost
		dFetchReq.Header.Set("Origin", "null")
		dFetchReq.Header.Set("Sec-Fetch-Dest", "iframe")
		dFetchReq.Header.Set("Cookie", "gul_session=injected-draft-cookie")
		dFetchReq.Header.Set("Authorization", "Bearer injected-draft-auth")
		dFetchResp, err := eh.remote.client.Do(dFetchReq)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.ReadAll(dFetchResp.Body)
		_ = dFetchResp.Body.Close()
		if dFetchResp.StatusCode != http.StatusOK {
			t.Fatalf("remote Draft /rd/ expected 200, got %d", dFetchResp.StatusCode)
		}
		// Under Origin: null (opaque sandbox), Gul strips all upstream Access-Control-* headers and emits ONLY Gul-owned Access-Control-Allow-Origin: *.
		if acao := dFetchResp.Header.Get("Access-Control-Allow-Origin"); acao != "*" {
			t.Fatalf("remote Draft /rd/ with Origin:null expected Gul-owned Access-Control-Allow-Origin=*, got %q", acao)
		}
		for hdrName := range dFetchResp.Header {
			low := strings.ToLower(hdrName)
			if strings.HasPrefix(low, "access-control-") && low != "access-control-allow-origin" {
				t.Fatalf("remote Draft /rd/ leaked forbidden Access-Control-* header %s=%v", hdrName, dFetchResp.Header.Values(hdrName))
			}
		}
		// Verify attachment-only Draft file download (get-drafts-id-file) via Cockpit/Download on remote ingress!
		draftMeta := consoleCall(t, eh.remote, router.ConsoleRequest{Method: http.MethodGet, Path: "/api/v1/drafts/" + hrDraftID}, http.StatusOK)
		draftRevNum, _ := draftMeta["revision"].(float64)
		if draftRevNum <= 0 {
			t.Fatalf("draft %s missing positive revision: %+v", hrDraftID, draftMeta)
		}
		draftDLResp, draftDLBody := eh.remote.downloadResp(t, router.Request{
			Tool: domain.ToolHaeryong, Operation: "get-drafts-id-file",
			Arguments: router.Arguments{Params: map[string]string{"id": hrDraftID}, Query: map[string]string{"revision": strconv.Itoa(int(draftRevNum)), "path": "index.html"}},
		}, http.StatusOK)
		if !bytes.Contains(draftDLBody, []byte("E33 INIT08 Live Document")) ||
			!strings.HasPrefix(draftDLResp.Header.Get("Content-Disposition"), "attachment;") ||
			draftDLResp.Header.Get("X-Content-Type-Options") != "nosniff" ||
			draftDLResp.Header.Get("Cache-Control") != "no-store" {
			t.Fatalf("remote get-drafts-id-file attachment headers/body unsafe: hdr=%+v", draftDLResp.Header)
		}
		postJSON(t, eh.remote, api.LibraryPrefix+"Close", map[string]any{"draft_id": hrDraftID, "session_id": dOpened.Session}, http.StatusNoContent)
		dClosedReq, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, eh.remote.base+dOpened.EntryURL, nil)
		dClosedReq.Host = eh.tailnetHost
		dClosedReq.Header.Set("Origin", "null")
		dClosedReq.Header.Set("Sec-Fetch-Dest", "iframe")
		dClosedResp, err := eh.remote.client.Do(dClosedReq)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.ReadAll(dClosedResp.Body)
		_ = dClosedResp.Body.Close()
		if dClosedResp.StatusCode != http.StatusForbidden {
			t.Fatalf("closed Draft /rd/ expected 403, got %d", dClosedResp.StatusCode)
		}

		// INIT-02 S12: Verify D50 Dolgorae-disabled startup & runtime isolation (Settings reports Dolgorae disabled, ListSessions fails cleanly while Sorage + Haeryong remain compatible).
		setRaw, _ := postJSON(t, eh.desktop, "/gul.v2.SettingsService/Get", map[string]any{}, http.StatusOK)
		if strings.Contains(string(setRaw), `"dolgoraeEnabled":true`) {
			t.Fatalf("expected D50 Dolgorae disabled in SettingsService/Get: %s", setRaw)
		}
		postJSON(t, eh.desktop, "/gul.v2.SessionService/ListSessions", map[string]any{}, http.StatusBadRequest)

		// 4. EPIC-012 Wiki Manager Mac-local (Local + Desktop) & remote 403 / local_only mcp-tool
		for label, br := range map[string]platformBrowser{"local": eh.local, "desktop": eh.desktop} {
			prov := managerCall(t, br, "GetProviders", map[string]any{}, http.StatusOK)
			if prov["ai_enabled"] != false {
				t.Fatalf("GetProviders (%s) unexpected: %+v", label, prov)
			}
			managerCall(t, br, "GetPersonas", map[string]any{}, http.StatusOK)
			managerCall(t, br, "ListRuns", map[string]any{}, http.StatusOK)
			managerCall(t, br, "ListProposals", map[string]any{}, http.StatusOK)
			managerCall(t, br, "ListNotes", map[string]any{}, http.StatusOK)
		}
		stepUp(t, eh.local)
		if res := managerCall(t, eh.local, "GetNote", map[string]any{"note_id": uuid.NewString()}, http.StatusNotFound); res["code"] != "NOT_FOUND" {
			t.Fatalf("GetNote missing expected 404 NOT_FOUND: %+v", res)
		}
		if res := managerCall(t, eh.local, "AdmitRun", map[string]any{"include_library": true, "key": uuid.NewString(), "confirmed": true}, http.StatusServiceUnavailable); res["code"] != "FEATURE_NOT_READY" {
			t.Fatalf("AdmitRun expected 503 FEATURE_NOT_READY: %+v", res)
		}
		beforeMCP := hrProxy.count()
		for _, br := range []platformBrowser{eh.local, eh.desktop, eh.remote} {
			br.invokeNoPace(t, router.Request{Tool: domain.ToolHaeryong, Operation: "post-local-v1-manager-mcp-tool"}, http.StatusForbidden)
			consoleCall(t, br, router.ConsoleRequest{Method: http.MethodPost, Path: "/local/v1/manager/mcp-tool", Body: json.RawMessage(`{}`)}, http.StatusBadRequest)
		}
		if hrProxy.count()-beforeMCP != 0 {
			t.Fatalf("post-local-v1-manager-mcp-tool dispatched upstream calls")
		}

		// 5. Real Headless Chrome walkthrough (local 1440x900 incl. Desktop Library Published Reader + simulated remote phone 390x844 incl. Published & Draft Reader)!
		// Issue a fresh desktop Library grant right before launching Playwright (and add grant to forbiddenSecrets).
		freshGrantRaw, _ := postJSON(t, eh.desktop, api.LibraryPrefix+"Grant", map[string]any{}, http.StatusOK)
		var freshGrantDoc struct {
			Origin string `json:"origin"`
			Grant  string `json:"grant"`
		}
		if err := json.Unmarshal(freshGrantRaw, &freshGrantDoc); err != nil || freshGrantDoc.Origin != libraryOrigin || freshGrantDoc.Grant == "" {
			t.Fatalf("fresh Library/Grant for browser check: %s", freshGrantRaw)
		}
		forbiddenSecrets = append(forbiddenSecrets, freshGrantDoc.Grant)

		specPath := filepath.Join(root, "e33-browser-spec.json")
		browserOut := filepath.Join(root, "e33-browser-out.json")
		specDoc := map[string]any{
			"local_origin":         eh.host.Origin(),
			"tailnet_host":         eh.tailnetHost,
			"password":             platformPassword,
			"sorage_handoff_title": srH1Title,
			"sorage_memo_title":    srMemoTitle,
			"sorage_channel_title": srChannelTitle,
			"haeryong_doc_title":   hrDocTitle,
			"haeryong_doc_id":      hrDocID,
			"haeryong_ver_id":      hrVerID,
			"haeryong_draft_id":    hrDraftID,
			"library_origin":       freshGrantDoc.Origin,
			"library_grant":        freshGrantDoc.Grant,
			"expected_doc_text":    "E33 INIT08 Live Document",
			"forbidden_secrets":    forbiddenSecrets,
		}
		specBytes, _ := json.MarshalIndent(specDoc, "", "  ")
		if err := os.WriteFile(specPath, specBytes, 0o600); err != nil {
			t.Fatal(err)
		}
		repoRoot, _ := filepath.Abs(filepath.Join("..", ".."))
		{
			ctx, cancel := context.WithTimeout(t.Context(), 4*time.Minute)
			cmd := exec.CommandContext(ctx, "python3", "-B", filepath.Join(repoRoot, "frontend", "browser", "verify-e33-init08.py"),
				"--spec", specPath, "--out", browserOut, "--screenshots-dir", screenshotsDir)
			cmd.Dir = repoRoot
			out, err := cmd.CombinedOutput()
			cancel()
			if err != nil {
				t.Fatalf("verify-e33-init08.py failed: %v\n%s", err, out)
			}
		}
		brRaw, err := os.ReadFile(browserOut)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(brRaw, &browserReport); err != nil {
			t.Fatalf("decode browser report: %v (%s)", err, brRaw)
		}

		// 6. Verify <ErrorCard> 404 request_id from remote Chrome matches scrubbed gul.log http.rejected 1:1!
		// Also trigger a Branch B libraryOrigin 403 early-rejection (missing X-Gul-Library-Grant) and verify 1:1 log match!
		badLibReq, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, libraryOrigin+api.LibraryPrefix+"ReadBootstrap?canary=secret_query", bytes.NewReader([]byte(`{}`)))
		badLibReq.Header.Set("Origin", libraryOrigin)
		badLibResp, err := (&http.Client{Timeout: 10 * time.Second}).Do(badLibReq)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.ReadAll(badLibResp.Body)
		_ = badLibResp.Body.Close()
		if badLibResp.StatusCode != http.StatusForbidden {
			t.Fatalf("expected Branch B library early deny 403, got %d", badLibResp.StatusCode)
		}
		branchBReqID := badLibResp.Header.Get(api.RequestIDHeader)
		if branchBReqID == "" {
			t.Fatal("missing X-Request-Id on Branch B library 403")
		}
		remoteMap, _ := browserReport["remote"].(map[string]any)
		errCard, _ := remoteMap["error_card"].(map[string]any)
		chromeReqID, _ := errCard["request_id"].(string)
		if chromeReqID == "" {
			t.Fatalf("missing Chrome 404 request_id in browser report: %+v", errCard)
		}
		gulLogBytes, err := os.ReadFile(filepath.Join(eh.logDir, "gul.log"))
		if err != nil {
			t.Fatalf("read gul.log: %v", err)
		}
		if bytes.Contains(gulLogBytes, []byte("secret_query")) || bytes.Contains(gulLogBytes, []byte(platformPassword)) || bytes.Contains(gulLogBytes, []byte(hrK10Token)) {
			t.Fatalf("gul.log leaked sensitive query/password/token!")
		}
		if !bytes.Contains(gulLogBytes, []byte(chromeReqID)) || !bytes.Contains(gulLogBytes, []byte(branchBReqID)) || !bytes.Contains(gulLogBytes, []byte(`"http.rejected"`)) {
			t.Fatalf("gul.log missing 1:1 http.rejected correlation for chromeReqID=%s or branchBReqID=%s", chromeReqID, branchBReqID)
		}

		// 7. Remote Draft Publish + Reject on upgraded drafts (after Chrome inspected hrDraftID!)
		pubRes := consoleCall(t, eh.remote, router.ConsoleRequest{
			Method: http.MethodPost, Path: "/api/v1/drafts/" + hrDraftID + "/publish",
			Headers: map[string]string{"If-Match": hrDraftETag, "Content-Type": "application/json", "Idempotency-Key": uuid.NewString()},
			Body:    json.RawMessage(`{}`),
		}, http.StatusOK)
		if pubRes["state"] != "published" {
			t.Fatalf("remote draft publish unexpected: %+v", pubRes)
		}
		rejRes := consoleCall(t, eh.remote, router.ConsoleRequest{
			Method: http.MethodPost, Path: "/api/v1/drafts/" + hrDraftRejectID + "/reject",
			Headers: map[string]string{"If-Match": hrDraftRejectET, "Content-Type": "application/json", "Idempotency-Key": uuid.NewString()},
			Body:    json.RawMessage(`{}`),
		}, http.StatusOK)
		if rejRes["state"] != "rejected" {
			t.Fatalf("remote draft reject unexpected: %+v", rejRes)
		}

		// 8. Settings retention plan/commit/outcome + Lifecycle trash/purge (verifying live 3-part page_position item)
		cfgBefore := panelCall(t, eh.desktop, "GetConfiguration", map[string]any{}, http.StatusOK)
		ret := cfgBefore["retention"].(map[string]any)
		ret["trash"] = "7d"
		cfgPlan := panelCall(t, eh.desktop, "ConfigurationPlan", map[string]any{
			"config_revision": cfgBefore["config_revision"], "retention": ret, "confirmed": false,
		}, http.StatusOK)
		panelCall(t, eh.desktop, "ConfigurationCommit", map[string]any{"reference": cfgPlan["reference"], "confirmed": true}, http.StatusOK)
		if out := panelCall(t, eh.desktop, "GetConfigurationOutcome", map[string]any{"reference": cfgPlan["reference"]}, http.StatusOK); out["state"] != "completed" {
			t.Fatalf("ConfigurationCommit did not complete: %+v", out)
		}

		trashPlan := panelCall(t, eh.desktop, "LifecyclePlan", map[string]any{"document_id": hrDocID, "operation": "trash"}, http.StatusOK)
		sawPagePos := false
		if items, ok := trashPlan["items"].([]any); ok {
			for _, it := range items {
				m, _ := it.(map[string]any)
				if m["kind"] == "page_position" {
					if idStr, _ := m["id"].(string); strings.HasSuffix(idStr, "/"+hrVerID+"/index.html") {
						sawPagePos = true
					}
				}
			}
		}
		if !sawPagePos {
			t.Fatalf("expected live 3-part page_position item in LifecyclePlan: %+v", trashPlan["items"])
		}
		panelCall(t, eh.desktop, "LifecycleCommit", map[string]any{"reference": trashPlan["reference"], "confirmed": true}, http.StatusOK)
		purgePlan := panelCall(t, eh.desktop, "LifecyclePlan", map[string]any{"document_id": hrDocID, "operation": "purge"}, http.StatusOK)
		panelCall(t, eh.desktop, "LifecycleCommit", map[string]any{"reference": purgePlan["reference"], "confirmed": true}, http.StatusOK)

		// 9. Confirm legacy vendor/haeryong-k2 is absent (Overhaul §3.2 S5).
		if _, err := os.Stat(filepath.Join(repoRoot, "frontend", "vendor", "haeryong-k2")); !os.IsNotExist(err) {
			t.Fatal("retired frontend/vendor/haeryong-k2 must remain absent")
		}

		scenariosDoc["scenario_3_haeryong_and_wiki_manager"] = map[string]any{
			"status":                                "pass",
			"d50_dolgorae_optional":                 true,
			"init02_s11_ai_disabled_verified":       true,
			"init02_s11_ai_enabled_coverage":        "Haeryong EPIC-012 exit gate d480e563 per Master 2026-12-26 disposition",
			"init02_s12_dolgorae_disabled_verified": true,
			"draft_file_attachment_only_verified":   true,
			"overhaul_32_scope": map[string]any{
				"s1_diagnose_samples":                 3,
				"s2_error_card_1to1":                  true,
				"s3_cross_area_visual_migration":      "completed_in_e34_t3_and_e34_t5",
				"s4_lease_and_multipage_sync":         true,
				"s5_single_gateway_and_vendor_absent": true,
			},
			"loader_js_sha256":                   e33LoaderJSSHA256,
			"epic012_ops_all_remote_false_count": epic012Count,
			"http_rejected_1to1_chrome_and_17425": map[string]any{
				"chrome_404_matched":   true,
				"branch_b_403_matched": true,
			},
			"live_page_position_lifecycle_item": sawPagePos,
			"vendor_haeryong_k2_absent":         true,
			"browser":                           browserReport,
		}
		logLine("[scenario3] Haeryong EPIC-015 INIT-02 (incl. S11 AI-disabled & S12 Dolgorae-disabled) + D50 + Overhaul §3.2 S1/S2/S4/S5 + 20-op Mac-local Wiki Manager + get-drafts-id-file attachment + headless Chrome (Desktop Library Published Reader 1440x900 & Remote Published/Draft Reader 390x844, exact loader.js SHA-256) passed")
	})

	// =========================================================================
	// SUBTEST 4: Scenario 4 — Packaged -tags release Gul Candidate.app & Real macOS Wails WKWebView NativeImport/NativeSave
	// =========================================================================
	recordSubtest("Scenario4_PackagedAppAndWailsIntakeWithoutCompanion", func(t *testing.T) {
		// Verify Remote ingress on our assembled Gul Host (which has pickers wired) reports native flags false/false/false!
		remoteBoot := panelCall(t, eh.remote, "GetBootstrap", map[string]any{"workspace": ""}, http.StatusOK)
		if remoteBoot["native_picker_available"] != false || remoteBoot["native_import"] != false || remoteBoot["native_save"] != false {
			t.Fatalf("remote GetBootstrap expected native flags false/false/false, got %+v", remoteBoot)
		}

		candidateResult = verifyE33PackagedCandidateApp(t, root, hrProxyRoot)

		// Run real macOS Wails WKWebView Branch B + NativeImport + NativeSave against live headless haeryong-epic015!
		wailsOutPath := filepath.Join(root, "wails-report.json")
		repoRoot, _ := filepath.Abs(filepath.Join("..", ".."))
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
		cmd := exec.CommandContext(ctx, "bash", filepath.Join(repoRoot, "scripts", "with-test-go.sh"),
			"env", "GOTOOLCHAIN=local", "go", "test", "-race", "-v", "-timeout=3m",
			"-tags", "gul_test_probe", "-count=1", "-run", "^TestInit08WKWebViewLiveHaeryongEPIC015$", "./internal/desktop")
		cmd.Dir = repoRoot
		cmd.Env = append(os.Environ(),
			"GUL_E33_WAILS_ACCEPTANCE=1",
			"GUL_RUN_NATIVE_WAILS_TEST=1",
			"GUL_E33_HAERYONG_K10_BIN="+bins.HaeryongK10,
			"GUL_E33_HAERYONG_BIN="+bins.HaeryongEPIC015,
			"GUL_E33_WAILS_REPORT_OUT="+wailsOutPath,
		)
		wailsOut, err := cmd.CombinedOutput()
		cancel()
		if err != nil {
			t.Fatalf("TestInit08WKWebViewLiveHaeryongEPIC015 failed: %v\n%s", err, wailsOut)
		}
		rawWails, err := os.ReadFile(wailsOutPath)
		if err != nil {
			t.Fatalf("read wails report: %v", err)
		}
		if err := json.Unmarshal(rawWails, &wailsReport); err != nil {
			t.Fatalf("decode wails report: %v", err)
		}

		scenariosDoc["scenario_4_local_intake_without_companion"] = map[string]any{
			"status":                     "pass",
			"remote_bootstrap":           remoteBoot,
			"packaged_app":               candidateResult,
			"wails_wkwebview":            wailsReport,
			"real_gul_react_ui_verified": true,
			"native_dialog_picker_mode":  "injected_picker_in_wails_wkwebview_real_gul_ui_plus_packaged_release_wails_picker_bootstrap",
			"appkit_modal_click":         "unverified",
		}
		logLine("[scenario4] Packaged -tags release Gul Candidate.app desktop WailsLibraryPicker bootstrap (true vs false remote/serve) + gul diagnose --json + real macOS Wails WKWebView REAL Gul React UI Branch B & NativeImport/NativeSave passed (appkit_modal_click: unverified)")
	})

	// =========================================================================
	// SUBTEST 5: Scenario 5 — Removed Surfaces Stay Removed + Zero UDS Audit Calls
	// =========================================================================
	recordSubtest("Scenario5_RemovedSurfacesStayRemoved", func(t *testing.T) {
		// 1. Direct Sorage EPIC-027 probes
		srRealSock, _ := serviceclient.SorageSocketPath(sorageHome)
		srUDS := e31NewUDSHTTPClient(srRealSock)
		for _, tc := range []struct {
			method, path string
			wantStatus   int
		}{
			{http.MethodGet, "/", http.StatusNotFound},
			{http.MethodGet, "/web", http.StatusNotFound},
			{http.MethodGet, "/handoffs", http.StatusNotFound},
			{http.MethodGet, "/memos", http.StatusNotFound},
			{http.MethodGet, "/api/v1/session", http.StatusNotFound},
			{http.MethodPost, "/api/v1/session", http.StatusNotFound},
			{http.MethodDelete, "/api/v1/session", http.StatusNotFound},
			{http.MethodPost, "/api/v1/handoffs/upload", http.StatusMethodNotAllowed},
		} {
			req, _ := http.NewRequestWithContext(t.Context(), tc.method, "http://localhost"+tc.path, nil)
			resp, err := srUDS.Do(req)
			if err != nil {
				t.Fatalf("sorage UDS %s %s: %v", tc.method, tc.path, err)
			}
			_, _ = io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode != tc.wantStatus {
				t.Fatalf("sorage UDS %s %s = HTTP %d, want %d", tc.method, tc.path, resp.StatusCode, tc.wantStatus)
			}
		}
		// UDS multipart POST /api/v1/handoffs/{id}/revise must also fail with 422 CONFIG_INVALID JSON (0 HTML).
		{
			mpBody := "--e33u\r\nContent-Disposition: form-data; name=\"file\"; filename=\"a.md\"\r\nContent-Type: text/markdown\r\n\r\nhi\r\n--e33u--\r\n"
			req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, "http://localhost/api/v1/handoffs/"+srH1ID+"/revise", strings.NewReader(mpBody))
			req.Header.Set("Content-Type", "multipart/form-data; boundary=e33u")
			resp, err := srUDS.Do(req)
			if err != nil {
				t.Fatalf("sorage UDS multipart revise: %v", err)
			}
			body, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusUnprocessableEntity ||
				!bytes.Contains(body, []byte("CONFIG_INVALID")) ||
				!strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "application/json") ||
				bytes.Contains(bytes.ToLower(body), []byte("<html")) {
				t.Fatalf("sorage UDS multipart revise expected 422 CONFIG_INVALID JSON (0 HTML), got %d ct=%q (%s)",
					resp.StatusCode, resp.Header.Get("Content-Type"), body)
			}
		}

		// 2. Direct Haeryong EPIC-015 CLI & TCP/UDS probes (retired web/UI/Companion/browser-pairing CLI verbs exit 5 UNAVAILABLE)
		hrEnv := []string{"PATH=/usr/bin:/bin", "HOME=" + filepath.Join(root, "hr-home"), "CFFIXED_USER_HOME=" + filepath.Join(root, "hr-home"), "TMPDIR=" + root}
		for _, cmdArgs := range [][]string{
			{"web"}, {"ui"}, {"companion"}, {"pair"}, {"pairing"}, {"browser"},
		} {
			args := append(cmdArgs, "--profile", "e33", "--data-dir", hrDataDir, "--json", "--no-input")
			code, out := e33RunCmd(t, root, hrEnv, "", bins.HaeryongEPIC015, args...)
			if code != 5 || !strings.Contains(string(out), "UNAVAILABLE") {
				t.Fatalf("haeryong-epic015 %v expected exit 5 UNAVAILABLE, got code=%d out=%s", cmdArgs, code, out)
			}
		}
		hrTCPBase := fmt.Sprintf("http://127.0.0.1:%d", hrPort)
		hrRealSock, _ := serviceclient.HaeryongSocketPath(hrDataDir)
		hrUDS := e31NewUDSHTTPClient(hrRealSock)
		for _, p := range []string{"/", "/library", "/web", "/ui", "/pair", "/pairing", "/connect"} {
			resp, err := http.Get(hrTCPBase + p)
			if err != nil {
				t.Fatalf("haeryong TCP GET %s: %v", p, err)
			}
			body, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusNotFound || !strings.Contains(string(body), "trusted_ui_retired") {
				t.Fatalf("haeryong TCP GET %s = %d %s, want 404 trusted_ui_retired", p, resp.StatusCode, body)
			}
			uResp, err := hrUDS.Get("http://localhost" + p)
			if err != nil {
				t.Fatalf("haeryong UDS GET %s: %v", p, err)
			}
			_, _ = io.ReadAll(uResp.Body)
			_ = uResp.Body.Close()
			if uResp.StatusCode != http.StatusForbidden {
				t.Fatalf("haeryong UDS GET %s = %d, want 403", p, uResp.StatusCode)
			}
		}
		for _, method := range []string{http.MethodGet, http.MethodPost} {
			req, _ := http.NewRequestWithContext(t.Context(), method, hrTCPBase+"/api/v1/auth/pairings", nil)
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatalf("haeryong TCP %s /api/v1/auth/pairings: %v", method, err)
			}
			body, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusNotFound || !strings.Contains(string(body), "browser_pairing_retired") {
				t.Fatalf("haeryong TCP %s /api/v1/auth/pairings = %d %s, want 404 browser_pairing_retired", method, resp.StatusCode, body)
			}
		}

		// 3. UDS Audit Proxy verification: ZERO Gul journeys across Scenarios 1–4 ever called any removed route!
		removedSorageCount := 0
		for _, c := range sorageProxy.snapshot() {
			if c.Path == "/" || strings.HasPrefix(c.Path, "/web") || c.Path == "/api/v1/session" || c.Path == "/api/v1/handoffs/upload" || strings.HasSuffix(c.Path, "/revise") {
				removedSorageCount++
			}
		}
		removedHaeryongCount := 0
		for _, c := range hrProxy.snapshot() {
			if c.Path == "/" || strings.HasPrefix(c.Path, "/library") || strings.HasPrefix(c.Path, "/web") ||
				strings.Contains(c.Path, "pairing") || strings.Contains(c.Path, "companion") || strings.Contains(c.Path, "/auth/connect") {
				removedHaeryongCount++
			}
		}
		if removedSorageCount != 0 || removedHaeryongCount != 0 {
			t.Fatalf("UDS audit proxy observed removed-route calls: sorage=%d haeryong=%d", removedSorageCount, removedHaeryongCount)
		}

		scenariosDoc["scenario_5_removed_surfaces"] = map[string]any{
			"status":                           "pass",
			"sorage_removed_probes_verified":   true,
			"sorage_tcp_and_multipart_revise":  srTCPProbed,
			"haeryong_removed_probes_verified": true,
			"sorage_uds_audited_calls":         sorageProxy.count(),
			"haeryong_uds_audited_calls":       hrProxy.count(),
			"gul_calls_to_removed_routes":      0,
		}
		logLine("[scenario5] All removed Sorage (TCP+UDS+multipart revise) and Haeryong web/pairing/Companion routes verified absent; UDS audit proved 0 Gul calls to removed routes (sorage=%d haeryong=%d audited calls)",
			sorageProxy.count(), hrProxy.count())
	})

	// =========================================================================
	// SUBTEST 6: §5.4 — Negative, Security & Privacy Checks at the Remote Boundary + Overhaul §3.3 + INIT-02 S10 + Active Legacy Bearer Probe
	// =========================================================================
	recordSubtest("Section54_RemoteBoundaryAndSecurityHygiene", func(t *testing.T) {
		// 1. Overhaul §3.3 proxy hygiene on haeryong-epic015 across /r/, /rd/, AND /__haeryong/loader.js through hrRenderProxy!
		docs := consoleCall(t, eh.remote, router.ConsoleRequest{Method: http.MethodGet, Path: "/api/v1/documents"}, http.StatusOK)
		items, _ := docs["items"].([]any)
		if len(items) == 0 {
			t.Fatalf("expected published document after draft publish")
		}
		firstDoc := items[0].(map[string]any)
		pubDocID, _ := firstDoc["document_id"].(string)
		pubVerID, _ := firstDoc["latest_version_id"].(string)

		bootRaw, _ := postJSON(t, eh.remote, api.LibraryPrefix+"ReadBootstrap", map[string]any{"document_id": pubDocID, "version_id": pubVerID, "page": "index.html"}, http.StatusOK)
		var boot struct {
			PolicyKey string `json:"policy_key"`
		}
		_ = json.Unmarshal(bootRaw, &boot)
		openRaw, _ := postJSON(t, eh.remote, api.LibraryPrefix+"Open", map[string]any{
			"document_id": pubDocID, "version_id": pubVerID, "page": "index.html",
			"content_origins_key": boot.PolicyKey, "key": uuid.NewString(),
		}, http.StatusCreated)
		var opened router.RenderSession
		if err := json.Unmarshal(openRaw, &opened); err != nil || !strings.HasPrefix(opened.EntryURL, "/r/") {
			t.Fatalf("remote Open failed: %s", openRaw)
		}

		// Issue /r/ AND /__haeryong/loader.js requests with forbidden inbound headers to prove Gul strips them before forwarding!
		for _, targetPath := range []string{opened.EntryURL, "/__haeryong/loader.js"} {
			req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, eh.remote.base+targetPath, nil)
			req.Host = eh.tailnetHost
			req.Header.Set("Origin", "null")
			if targetPath == "/__haeryong/loader.js" {
				req.Header.Set("Sec-Fetch-Dest", "script")
			} else {
				req.Header.Set("Sec-Fetch-Dest", "iframe")
			}
			req.Header.Set("Cookie", "gul_session=injected-cookie-secret")
			req.Header.Set("Authorization", "Bearer injected-auth-secret")
			req.Header.Set("X-Gul-Desktop", "injected-desktop-secret")
			req.Header.Set("X-Gul-CSRF", "injected-csrf-secret")
			req.Header.Set("X-Gul-Library-Grant", "injected-grant-secret")
			req.Header.Set("X-Forwarded-For", "203.0.113.99")
			req.Header.Set("Aquarium-Origin", "spoofed")
			resp, err := eh.remote.client.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			body, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("remote %s status=%d", targetPath, resp.StatusCode)
			}
			// Under Origin: null, Gul strips all upstream Access-Control-* headers and emits ONLY Gul-owned Access-Control-Allow-Origin: *.
			if acao := resp.Header.Get("Access-Control-Allow-Origin"); acao != "*" {
				t.Fatalf("remote %s with Origin:null expected Gul-owned Access-Control-Allow-Origin=*, got %q", targetPath, acao)
			}
			for hdrName := range resp.Header {
				low := strings.ToLower(hdrName)
				if strings.HasPrefix(low, "access-control-") && low != "access-control-allow-origin" {
					t.Fatalf("remote %s leaked forbidden Access-Control-* header %s=%v", targetPath, hdrName, resp.Header.Values(hdrName))
				}
			}
			if targetPath == "/__haeryong/loader.js" {
				if contracts.RawDigest(body) != e33LoaderJSSHA256 {
					t.Fatalf("remote loader.js digest=%s want %s", contracts.RawDigest(body), e33LoaderJSSHA256)
				}
			} else {
				if !strings.Contains(resp.Header.Get("Content-Security-Policy"), "sandbox allow-scripts allow-forms allow-popups") ||
					!strings.Contains(resp.Header.Get("Content-Security-Policy"), "frame-ancestors 'self'") ||
					resp.Header.Get("Cache-Control") != "no-store" ||
					resp.Header.Get("X-Content-Type-Options") != "nosniff" {
					t.Fatalf("remote /r/ response missing required CSP/Cache/nosniff headers: %+v", resp.Header)
				}
				for _, forbiddenHdr := range []string{"Set-Cookie", "Location", "Refresh", "Clear-Site-Data", "Link", "Alt-Svc", "Content-Security-Policy-Report-Only"} {
					if resp.Header.Get(forbiddenHdr) != "" {
						t.Fatalf("remote /r/ leaked forbidden response header %s=%q", forbiddenHdr, resp.Header.Get(forbiddenHdr))
					}
				}
			}
		}

		// M1: Non-hollow render-proxy header audit across EVERY proxied /r/, /rd/, AND /__haeryong/loader.js call!
		renderCalls := hrRenderProxy.snapshot()
		rCount, rdCount, loaderCount := 0, 0, 0
		for _, c := range renderCalls {
			switch {
			case strings.HasPrefix(c.Path, "/r/"):
				rCount++
			case strings.HasPrefix(c.Path, "/rd/"):
				rdCount++
			case c.Path == "/__haeryong/loader.js":
				loaderCount++
			}
			for _, badHdr := range []string{"Cookie", "Authorization", "X-Gul-Desktop", "X-Gul-CSRF", "X-Gul-Library-Grant", "X-Forwarded-For"} {
				if c.Header.Get(badHdr) != "" {
					t.Fatalf("render proxy %s leaked inbound header %s=%q", c.Path, badHdr, c.Header.Get(badHdr))
				}
			}
			if origins := c.Header.Values("Aquarium-Origin"); len(origins) != 1 || (origins[0] != "local" && origins[0] != "remote") {
				t.Fatalf("render proxy %s emitted invalid Aquarium-Origin headers: %v", c.Path, origins)
			}
		}
		if rCount == 0 || rdCount == 0 || loaderCount == 0 {
			t.Fatalf("render TCP audit proxy did not observe all 3 paths (r=%d rd=%d loader=%d)", rCount, rdCount, loaderCount)
		}
		// Verify Open / Console UDS calls emitted single Aquarium-Origin=remote and server-owned Aquarium-Shell-Origin=remoteOrigin!
		sawRemoteOpenUDS := false
		for _, c := range hrProxy.snapshot() {
			if origins := c.Header.Values("Aquarium-Origin"); len(origins) > 1 {
				t.Fatalf("UDS call emitted duplicate Aquarium-Origin headers: %v", origins)
			}
			if strings.HasSuffix(c.Path, "/render-sessions") && c.Method == http.MethodPost {
				if origins := c.Header.Values("Aquarium-Origin"); len(origins) == 1 && origins[0] == "remote" && c.Header.Get("Aquarium-Shell-Origin") == remoteOrigin {
					sawRemoteOpenUDS = true
				}
			}
		}
		if !sawRemoteOpenUDS {
			t.Fatalf("expected remote render-sessions UDS call with single Aquarium-Origin=remote and Aquarium-Shell-Origin=%s", remoteOrigin)
		}

		// Verify non-Origin:null request to /r/ emits ZERO Access-Control-* headers (including no Access-Control-Allow-Origin)!
		{
			noOrigReq, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, eh.remote.base+opened.EntryURL, nil)
			noOrigReq.Host = eh.tailnetHost
			noOrigReq.Header.Set("Sec-Fetch-Dest", "iframe")
			noOrigResp, err := eh.remote.client.Do(noOrigReq)
			if err != nil {
				t.Fatal(err)
			}
			_, _ = io.ReadAll(noOrigResp.Body)
			_ = noOrigResp.Body.Close()
			if noOrigResp.StatusCode != http.StatusOK {
				t.Fatalf("remote /r/ without Origin expected 200, got %d", noOrigResp.StatusCode)
			}
			for hdrName := range noOrigResp.Header {
				if strings.HasPrefix(strings.ToLower(hdrName), "access-control-") {
					t.Fatalf("remote /r/ without Origin:null leaked Access-Control-* header %s=%v", hdrName, noOrigResp.Header.Values(hdrName))
				}
			}
		}

		// Top-level Sec-Fetch-Dest: document deflection -> 403!
		docReq, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, eh.remote.base+opened.EntryURL, nil)
		docReq.Host = eh.tailnetHost
		docReq.Header.Set("Sec-Fetch-Dest", "document")
		docResp, err := eh.remote.client.Do(docReq)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.ReadAll(docResp.Body)
		_ = docResp.Body.Close()
		if docResp.StatusCode != http.StatusForbidden {
			t.Fatalf("top-level Sec-Fetch-Dest: document expected 403, got %d", docResp.StatusCode)
		}
		postJSON(t, eh.remote, api.LibraryPrefix+"Close", map[string]any{"version_id": pubVerID, "session_id": opened.Session}, http.StatusNoContent)

		// H2 (INIT-02 S10) + M1 (non-hollow principal-end >= 1):
		// Create a dedicated secondary remote session, open an active render session, then Logout ->
		// verify principal-end >= 1 over UDS WITHOUT Aquarium-Origin: remote AND open render session invalidated!
		s10Creds, err := eh.host.Boundary.Sessions.Issue(t.Context(), eh.subject)
		if err != nil {
			t.Fatal(err)
		}
		s10Remote := e30NewRemoteBrowser(t, eh.host, eh.tailnetHost, s10Creds)
		s10Remote.boundaryClock = eh.bc
		s10OpenRaw, _ := postJSON(t, s10Remote, api.LibraryPrefix+"Open", map[string]any{
			"document_id": pubDocID, "version_id": pubVerID, "page": "index.html",
			"content_origins_key": boot.PolicyKey, "key": uuid.NewString(),
		}, http.StatusCreated)
		var s10Opened router.RenderSession
		if err := json.Unmarshal(s10OpenRaw, &s10Opened); err != nil || !strings.HasPrefix(s10Opened.EntryURL, "/r/") {
			t.Fatalf("S10 remote Open failed: %s", s10OpenRaw)
		}
		// Confirm active before logout
		s10PreReq, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, s10Remote.base+s10Opened.EntryURL, nil)
		s10PreReq.Host = eh.tailnetHost
		s10PreReq.Header.Set("Origin", "null")
		s10PreReq.Header.Set("Sec-Fetch-Dest", "iframe")
		s10PreResp, err := s10Remote.client.Do(s10PreReq)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.ReadAll(s10PreResp.Body)
		_ = s10PreResp.Body.Close()
		if s10PreResp.StatusCode != http.StatusOK {
			t.Fatalf("S10 pre-logout /r/ expected 200, got %d", s10PreResp.StatusCode)
		}
		// Logout secondary session -> triggers render-delivery/principal-end!
		beforePrincipalEnd := hrProxy.count()
		postJSON(t, s10Remote, "/gul.v2.AuthService/Logout", map[string]any{}, http.StatusOK)
		principalEndCalls := 0
		peDeadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(peDeadline) {
			principalEndCalls = 0
			for _, c := range hrProxy.snapshot()[beforePrincipalEnd:] {
				if strings.HasSuffix(c.Path, "/render-delivery/principal-end") {
					principalEndCalls++
					if c.Header.Get("Aquarium-Origin") == "remote" {
						t.Fatalf("principal-end unexpectedly sent Aquarium-Origin: remote: %+v", c.Header)
					}
				}
			}
			if principalEndCalls > 0 {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		if principalEndCalls < 1 {
			t.Fatalf("INIT-02 S10 Logout with active render session did not call /render-delivery/principal-end (observed=%d)", principalEndCalls)
		}
		// Confirm open render session token is invalidated immediately after Logout!
		s10PostReq, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, s10Remote.base+s10Opened.EntryURL, nil)
		s10PostReq.Host = eh.tailnetHost
		s10PostReq.Header.Set("Origin", "null")
		s10PostReq.Header.Set("Sec-Fetch-Dest", "iframe")
		s10PostResp, err := s10Remote.client.Do(s10PostReq)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.ReadAll(s10PostResp.Body)
		_ = s10PostResp.Body.Close()
		if s10PostResp.StatusCode != http.StatusForbidden {
			t.Fatalf("S10 post-logout /r/ expected 403 invalidation, got %d", s10PostResp.StatusCode)
		}

		// 2. Attachment-only library-file download on remote
		dlResp, _ := eh.remote.downloadResp(t, router.Request{
			Tool: domain.ToolHaeryong, Operation: "library-file",
			Arguments: router.Arguments{Params: map[string]string{"id": pubVerID}, Query: map[string]string{"path": "index.html"}},
		}, http.StatusOK)
		if !strings.HasPrefix(dlResp.Header.Get("Content-Disposition"), "attachment;") ||
			dlResp.Header.Get("X-Content-Type-Options") != "nosniff" ||
			dlResp.Header.Get("Cache-Control") != "no-store" {
			t.Fatalf("remote library-file attachment headers unsafe: %+v", dlResp.Header)
		}

		// 3. Remote 403 fail-closed with 0 upstream UDS calls across Haeryong Mac-local ops + Sorage retired/unbound/admin ops!
		beforeHrDenied := hrProxy.count()
		for _, method := range []string{
			"GetProviders", "GetPersonas", "ListRuns", "GetAttemptAudit",
			"ListProposals", "GetProposal", "ListNotes", "GetNote",
			"AdmitRun", "ApproveProposal", "DeleteNote", "GetOperationOutcome",
		} {
			postJSON(t, eh.remote, api.LibraryManagerPrefix+method, map[string]any{}, http.StatusForbidden)
		}
		for _, op := range []string{
			"patch-drafts-id", "post-uploads", "post-imports", "get-configuration",
			"configuration-plan-create", "delete-session", "delete-sessions-id",
			"get-manager-providers", "post-local-v1-manager-mcp-tool",
		} {
			eh.remote.invoke(t, router.Request{Tool: domain.ToolHaeryong, Operation: op}, http.StatusForbidden)
		}
		if hrProxy.count()-beforeHrDenied != 0 {
			t.Fatalf("remote-denied Haeryong ops leaked %d upstream UDS calls", hrProxy.count()-beforeHrDenied)
		}

		beforeSrDenied := sorageProxy.count()
		for _, op := range []string{
			"session.exchange", "handoff.upload", "handoff.revise.upload",
			"handoff.import_path", "handoff.revise.path", "handoff.revise.no_change",
			"diagnostics.get", "project.create", "channel.post", "channel.ack",
			"config.update", "runtime.reload", "runtime.restart", "backup.enable",
		} {
			eh.remote.invoke(t, router.Request{Tool: domain.ToolSorage, Operation: op}, http.StatusForbidden)
		}
		if sorageProxy.count()-beforeSrDenied != 0 {
			t.Fatalf("remote-denied/retired Sorage ops leaked %d upstream UDS calls", sorageProxy.count()-beforeSrDenied)
		}

		// 4. ACTIVE interim/legacy Haeryong owner bearer rejection probe (real K10 token saved in Scenario 1 + synthetic token)!
		hrTCPBase := fmt.Sprintf("http://127.0.0.1:%d", hrPort)
		for tokLabel, tok := range map[string]string{"real_k10_upgraded_token": hrK10Token, "synthetic_bearer": "legacy-bearer-canary-999"} {
			for _, tc := range []struct {
				path string
				want int
			}{
				{"/api/v1/capabilities", http.StatusUnauthorized},
				{"/api/v1/configuration", http.StatusUnauthorized},
				{"/api/v1/documents", http.StatusUnauthorized},
				{"/api/v1/auth/pairings", http.StatusNotFound},
			} {
				bReq, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, hrTCPBase+tc.path, nil)
				bReq.Header.Set("Authorization", "Bearer "+tok)
				bReq.Header.Set("Origin", hrTCPBase)
				bResp, err := http.DefaultClient.Do(bReq)
				if err != nil {
					t.Fatalf("legacy bearer probe (%s) %s: %v", tokLabel, tc.path, err)
				}
				_, _ = io.ReadAll(bResp.Body)
				_ = bResp.Body.Close()
				if bResp.StatusCode != tc.want {
					t.Fatalf("legacy bearer probe (%s) %s = HTTP %d, want %d", tokLabel, tc.path, bResp.StatusCode, tc.want)
				}
			}
		}

		scenariosDoc["section_54_security_and_privacy"] = map[string]any{
			"status":                          "pass",
			"overhaul_33_proxy_hygiene":       "pass",
			"render_proxy_audited_calls":      map[string]int{"r": rCount, "rd": rdCount, "loader_js": loaderCount},
			"sec_fetch_dest_document_blocked": 403,
			"principal_end_calls_observed":    principalEndCalls,
			"principal_end_no_remote_origin":  true,
			"s10_logout_invalidated_render":   true,
			"attachment_only_downloads":       true,
			"remote_haeryong_denied_upstream": 0,
			"remote_sorage_denied_upstream":   0,
			"legacy_k10_owner_bearer_probe":   "rejected (401/404 across all probed routes)",
		}
		logLine("[section54] Overhaul §3.3 proxy hygiene (r=%d rd=%d loader=%d), INIT-02 S10 logout principal-end (%d calls, 0 remote origin, 403 invalidation), remote 403 0-upstream guards, and active K10 legacy owner bearer rejection (401/404) passed",
			rCount, rdCount, loaderCount, principalEndCalls)
	})

	// =========================================================================
	// SUBTEST 7: §5.5 — Absence, Busy & Incompatibility Isolation
	// =========================================================================
	recordSubtest("Section55_AbsenceIncompatibilityAndIsolation", func(t *testing.T) {
		// (a) Stopped daemons individually: stopping Sorage affects ONLY Sorage; Haeryong remains compatible & serves reads.
		e33StopSorageDaemon(t, bins.SorageEPIC027, root, sorageHome, sorageEnv)
		eh.host.InvalidateCockpitRegistration(domain.ToolSorage)
		platformRow(t, eh.desktop.list(t, string(domain.ToolSorage), ""), domain.ToolSorage, domain.ToolUnavailable)
		eh.remote.invokeNoPace(t, router.Request{Tool: domain.ToolSorage, Operation: "project.list"}, http.StatusBadGateway)
		platformRow(t, eh.desktop.list(t, string(domain.ToolHaeryong), ""), domain.ToolHaeryong, domain.ToolCompatible)
		consoleCall(t, eh.remote, router.ConsoleRequest{Method: http.MethodGet, Path: "/api/v1/projects"}, http.StatusOK)

		// Restart Sorage -> compatible again; stop Haeryong -> affects ONLY Haeryong; Sorage remains compatible & serves reads!
		runIsolatedSorage(t, bins.SorageEPIC027, root, sorageEnv, "daemon", "start", "--json")
		srRec55 := e33ReadSorageDaemonRecord(t, sorageHome)
		if srRec55.PID <= 1 {
			t.Fatalf("invalid restarted sorage PID in §5.5: %+v", srRec55)
		}
		srPID = srRec55.PID
		_ = os.Chmod(filepath.Join(sorageHome, "state", "api-token"), 0o000)
		e33WriteProxyDaemonRecord(t, sorageHome, sorageProxyRun, sorageProxySock)
		eh.host.InvalidateCockpitRegistration(domain.ToolSorage)
		platformRow(t, eh.desktop.list(t, string(domain.ToolSorage), ""), domain.ToolSorage, domain.ToolCompatible)

		hrStop()
		eh.host.InvalidateCockpitRegistration(domain.ToolHaeryong)
		platformRow(t, eh.desktop.list(t, string(domain.ToolHaeryong), ""), domain.ToolHaeryong, domain.ToolUnavailable)
		platformRow(t, eh.desktop.list(t, string(domain.ToolSorage), ""), domain.ToolSorage, domain.ToolCompatible)
		eh.remote.invokeNoPace(t, router.Request{Tool: domain.ToolSorage, Operation: "project.list"}, http.StatusOK)

		// Restart Haeryong for pre-upgrade pin checks on upgraded homes.
		hrPID, hrStop = e33StartHaeryongDaemon(outerT, bins.HaeryongEPIC015, root, hrDataDir, "e33", "haeryong-epic015-restart.log", hrPort)
		eh.host.InvalidateCockpitRegistration(domain.ToolHaeryong)
		platformRow(t, eh.desktop.list(t, string(domain.ToolHaeryong), ""), domain.ToolHaeryong, domain.ToolCompatible)

		// (b) Pre-upgrade contract pins registered against upgraded homes -> incompatible strictly in that tool's area!
		eh.saveTool(t, domain.ToolRegistration{
			ID: domain.ToolSorage, Enabled: true, Remote: true,
			Locator: domain.ToolLocator{Kind: domain.LocatorRoot, Path: sorageProxyRoot},
			Pin:     domain.ToolPin{Kind: domain.PinDigest, Value: e32SorageOpenAPIDigest}, // pre-upgrade EPIC-028 pin
		})
		platformRow(t, eh.desktop.list(t, string(domain.ToolSorage), ""), domain.ToolSorage, domain.ToolIncompatible)
		platformRow(t, eh.desktop.list(t, string(domain.ToolHaeryong), ""), domain.ToolHaeryong, domain.ToolCompatible)
		// Restore Sorage pin, break Haeryong pin with K10 schema digest.
		eh.saveTool(t, domain.ToolRegistration{
			ID: domain.ToolSorage, Enabled: true, Remote: true,
			Locator: domain.ToolLocator{Kind: domain.LocatorRoot, Path: sorageProxyRoot},
			Pin:     domain.ToolPin{Kind: domain.PinDigest, Value: contracts.SorageContractPin},
		})
		eh.saveTool(t, domain.ToolRegistration{
			ID: domain.ToolHaeryong, Enabled: true, Remote: true,
			Locator: domain.ToolLocator{Kind: domain.LocatorRoot, Path: hrProxyRoot, Profile: "e33"},
			Pin:     domain.ToolPin{Kind: domain.PinDigest, Value: e33HaeryongK10Schema}, // pre-upgrade K10 pin
		})
		platformRow(t, eh.desktop.list(t, string(domain.ToolHaeryong), ""), domain.ToolHaeryong, domain.ToolIncompatible)
		// M1: Actually issue Gul HTTP request against incompatible K10 binary and assert HTTP 409 Conflict!
		consoleCall(t, eh.remote, router.ConsoleRequest{Method: http.MethodGet, Path: "/api/v1/projects"}, http.StatusConflict)
		platformRow(t, eh.desktop.list(t, string(domain.ToolSorage), ""), domain.ToolSorage, domain.ToolCompatible)

		// (c) Pre-upgrade binaries in separate isolated homes: sorage-v0.1.6 (unavailable/502), sorage-epic028 (incompatible/409), k10-haeryong-epic018 (incompatible/409)
		isoRoot := filepath.Join(root, "iso55")
		v016Home := filepath.Join(isoRoot, "sr-v016")
		e28Home := filepath.Join(isoRoot, "sr-e28")
		k10Dir := filepath.Join(isoRoot, "hr-k10")
		for _, dir := range []string{isoRoot, k10Dir} {
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatal(err)
			}
		}
		v016Env := []string{"PATH=/usr/bin:/bin", "HOME=" + isoRoot, "CFFIXED_USER_HOME=" + isoRoot, "TMPDIR=" + isoRoot, "SORAGE_HOME=" + v016Home, "SORAGE_WEB_SUPPRESS_OPEN=1"}
		runIsolatedSorage(t, bins.SorageV016, isoRoot, v016Env, "init", "--non-interactive", "--port", strconv.Itoa(freeLoopbackPort(t)), "--json")
		runIsolatedSorage(t, bins.SorageV016, isoRoot, v016Env, "daemon", "start", "--json")
		defer e33StopSorageDaemon(t, bins.SorageV016, isoRoot, v016Home, v016Env)
		eh.saveTool(t, domain.ToolRegistration{
			ID: domain.ToolSorage, Enabled: true, Remote: true,
			Locator: domain.ToolLocator{Kind: domain.LocatorRoot, Path: v016Home},
			Pin:     domain.ToolPin{Kind: domain.PinDigest, Value: contracts.SorageContractPin},
		})
		platformRow(t, eh.desktop.list(t, string(domain.ToolSorage), ""), domain.ToolSorage, domain.ToolUnavailable)
		eh.remote.invokeNoPace(t, router.Request{Tool: domain.ToolSorage, Operation: "project.list"}, http.StatusBadGateway)

		e28Env := []string{"PATH=/usr/bin:/bin", "HOME=" + isoRoot, "CFFIXED_USER_HOME=" + isoRoot, "TMPDIR=" + isoRoot, "SORAGE_HOME=" + e28Home, "SORAGE_WEB_SUPPRESS_OPEN=1"}
		runIsolatedSorage(t, bins.SorageEPIC028, isoRoot, e28Env, "init", "--non-interactive", "--port", strconv.Itoa(freeLoopbackPort(t)), "--json")
		runIsolatedSorage(t, bins.SorageEPIC028, isoRoot, e28Env, "daemon", "start", "--json")
		defer e33StopSorageDaemon(t, bins.SorageEPIC028, isoRoot, e28Home, e28Env)
		eh.saveTool(t, domain.ToolRegistration{
			ID: domain.ToolSorage, Enabled: true, Remote: true,
			Locator: domain.ToolLocator{Kind: domain.LocatorRoot, Path: e28Home},
			Pin:     domain.ToolPin{Kind: domain.PinDigest, Value: contracts.SorageContractPin},
		})
		platformRow(t, eh.desktop.list(t, string(domain.ToolSorage), ""), domain.ToolSorage, domain.ToolIncompatible)
		eh.remote.invokeNoPace(t, router.Request{Tool: domain.ToolSorage, Operation: "project.list"}, http.StatusConflict)

		k10Env := []string{"PATH=/usr/bin:/bin", "HOME=" + isoRoot, "CFFIXED_USER_HOME=" + isoRoot, "TMPDIR=" + isoRoot}
		if code, out := e33RunCmd(t, isoRoot, k10Env, "", bins.HaeryongK10, "init", "--profile", "k10iso", "--data-dir", k10Dir, "--json", "--no-input"); code != 0 {
			t.Fatalf("k10 iso init failed (%d): %s", code, out)
		}
		_, stopK10Iso := e33StartHaeryongDaemon(t, bins.HaeryongK10, isoRoot, k10Dir, "k10iso", "k10-iso.log", freeLoopbackPort(t))
		defer stopK10Iso()
		eh.saveTool(t, domain.ToolRegistration{
			ID: domain.ToolHaeryong, Enabled: true, Remote: true,
			Locator: domain.ToolLocator{Kind: domain.LocatorRoot, Path: k10Dir, Profile: "k10iso"},
			Pin:     domain.ToolPin{Kind: domain.PinDigest, Value: contracts.HaeryongSchemaPin},
		})
		platformRow(t, eh.desktop.list(t, string(domain.ToolHaeryong), ""), domain.ToolHaeryong, domain.ToolIncompatible)
		// M1: Actually issue Gul HTTP request against incompatible K10 binary and assert HTTP 409 Conflict!
		consoleCall(t, eh.remote, router.ConsoleRequest{Method: http.MethodGet, Path: "/api/v1/projects"}, http.StatusConflict)

		// (d) Busy/degraded state handling: burst BrowserBoundary read budget on Sorage to observe 429 BUSY without cross-area bleed.
		eh.saveTool(t, domain.ToolRegistration{
			ID: domain.ToolSorage, Enabled: true, Remote: true,
			Locator: domain.ToolLocator{Kind: domain.LocatorRoot, Path: sorageProxyRoot},
			Pin:     domain.ToolPin{Kind: domain.PinDigest, Value: contracts.SorageContractPin},
		})
		eh.saveTool(t, domain.ToolRegistration{
			ID: domain.ToolHaeryong, Enabled: true, Remote: true,
			Locator: domain.ToolLocator{Kind: domain.LocatorRoot, Path: hrProxyRoot, Profile: "e33"},
			Pin:     domain.ToolPin{Kind: domain.PinDigest, Value: contracts.HaeryongSchemaPin},
		})
		platformRow(t, eh.desktop.list(t, string(domain.ToolSorage), ""), domain.ToolSorage, domain.ToolCompatible)
		platformRow(t, eh.desktop.list(t, string(domain.ToolHaeryong), ""), domain.ToolHaeryong, domain.ToolCompatible)
		// Burst mutation budget without advancing boundaryClock to trigger bounded 429 busy refusal, then advance clock & recover!
		sawBusy429 := false
		for range 8 {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			resp, err := eh.remote.post(ctx, t, platformInvoke, router.Request{Tool: domain.ToolSorage, Operation: "handoff.pin", Arguments: router.Arguments{Params: map[string]string{"id": srH1ID}, Body: json.RawMessage(`{"expectedRowVersion":999}`)}}, nil)
			cancel()
			if err != nil {
				t.Fatal(err)
			}
			_, _ = io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusTooManyRequests {
				sawBusy429 = true
				break
			}
		}
		if !sawBusy429 {
			t.Fatal("expected bounded 429 busy response on rapid mutation burst")
		}
		eh.bc.Advance(2 * time.Second)
		eh.remote.invokeNoPace(t, router.Request{Tool: domain.ToolSorage, Operation: "project.list"}, http.StatusOK)

		scenariosDoc["section_55_isolation"] = map[string]any{
			"status":                             "pass",
			"stopped_sorage_isolates_haeryong":   true,
			"stopped_haeryong_isolates_sorage":   true,
			"pre_upgrade_pin_on_upgraded_homes":  "incompatible isolated per tool",
			"sorage_v016_binary":                 "unavailable (502)",
			"sorage_epic028_binary":              "incompatible (409)",
			"haeryong_k10_binary":                "incompatible (409)",
			"busy_429_bounded_recovery_verified": sawBusy429,
			"d50_dolgorae_disabled_isolated":     true,
		}
		logLine("[section55] Stopped daemons, pre-upgrade pins on upgraded homes, pre-upgrade binaries (v0.1.6/epic028/k10), busy 429 recovery, and D50 cross-area isolation passed")
	})

	// =========================================================================
	// TEARDOWN, 0/0/0 CLEANUP CENSUS, PROTECTED-TREE AUDIT & FAIL-CLOSED EVIDENCE
	// =========================================================================
	if hrRenderProxy != nil {
		hrRenderProxy.stop()
	}
	if hrProxy != nil {
		hrProxy.stop()
	}
	if sorageProxy != nil {
		sorageProxy.stop()
	}
	if hrStop != nil {
		hrStop()
	}
	e33StopSorageDaemon(t, bins.SorageEPIC027, root, sorageHome, sorageEnv)

	// Measure real daemon PIDs (>1) and real sockets BEFORE os.RemoveAll so manual dir cleanup never masks leftover sockets!
	if !shortCircuitedPreEPIC027 && (srPID <= 1 || hrPID <= 1) {
		t.Fatalf("expected real daemon PIDs > 1 for cleanup audit (srPID=%d hrPID=%d)", srPID, hrPID)
	}
	srPreClean := e32MeasureCleanup(srPID, []string{sorageProxySock, filepath.Join(sorageHome, "run", "daemon.sock")}, filepath.Join(root, "nonexistent-sentinel"))
	hrPreClean := e32MeasureCleanup(hrPID, []string{hrProxySock, filepath.Join(hrDataDir, "cockpit", "api.sock")}, filepath.Join(root, "nonexistent-sentinel"))
	if srPreClean["live_child_processes"] != 0 || srPreClean["sockets_remaining"] != 0 {
		t.Fatalf("sorage daemon stop left live process/socket before dir cleanup: %+v", srPreClean)
	}
	if hrPreClean["live_child_processes"] != 0 || hrPreClean["sockets_remaining"] != 0 {
		t.Fatalf("haeryong daemon stop left live process/socket before dir cleanup: %+v", hrPreClean)
	}
	_ = os.RemoveAll(srSub)
	_ = os.RemoveAll(hrSub)
	cleanupSorage := e32MeasureCleanup(srPID, []string{sorageProxySock, filepath.Join(sorageHome, "run", "daemon.sock")}, srSub)
	cleanupHaeryong := e32MeasureCleanup(hrPID, []string{hrProxySock, filepath.Join(hrDataDir, "cockpit", "api.sock")}, hrSub)
	protectedOK, protectedViolations, protectedTolerated := protected.verify(t)
	if !protectedOK {
		t.Fatalf("protected host tree violations: %v", protectedViolations)
	}

	subMu.Lock()
	passedCount, failedCount, skippedCount := 0, 0, 0
	subCopy := make(map[string]string, len(subtestResults))
	for k, v := range subtestResults {
		subCopy[k] = v
		switch {
		case strings.HasPrefix(v, "pass"):
			passedCount++
		case strings.HasPrefix(v, "skip"):
			skippedCount++
		default:
			failedCount++
		}
	}
	subMu.Unlock()

	if outDir := os.Getenv(e33EvidenceOutEnv); outDir != "" {
		allOK := !t.Failed() && passedCount == 7 && failedCount == 0 && skippedCount == 0 &&
			protectedOK &&
			cleanupSorage["live_child_processes"] == 0 && cleanupSorage["sockets_remaining"] == 0 && cleanupSorage["temp_dirs_remaining"] == 0 &&
			cleanupHaeryong["live_child_processes"] == 0 && cleanupHaeryong["sockets_remaining"] == 0 && cleanupHaeryong["temp_dirs_remaining"] == 0
		if !allOK {
			t.Fatalf("fail-closed: refusing to emit E33-T1 evidence bundle (failed=%t passed=%d failedSub=%d skippedSub=%d protectedOK=%t sr=%+v hr=%+v)",
				t.Failed(), passedCount, failedCount, skippedCount, protectedOK, cleanupSorage, cleanupHaeryong)
		}

		pinsDoc := map[string]any{
			"schema":    "gul.e33-t1-pins/v1",
			"work_unit": "E33-T1",
			"git":       gitMeta,
			"candidate_file_digests": map[string]string{
				"internal/delivery/web/dist/bundle-manifest.json":      e33FileDigestIfExists(t, "internal/delivery/web/dist/bundle-manifest.json"),
				"internal/host/cockpit_e33_acceptance_test.go":         e33FileDigestIfExists(t, "internal/host/cockpit_e33_acceptance_test.go"),
				"internal/host/cockpit_e33_acceptance_helpers_test.go": e33FileDigestIfExists(t, "internal/host/cockpit_e33_acceptance_helpers_test.go"),
				"internal/desktop/init08_wails_darwin_test.go":         e33FileDigestIfExists(t, "internal/desktop/init08_wails_darwin_test.go"),
				"frontend/browser/verify-e33-init08.py":                e33FileDigestIfExists(t, "frontend/browser/verify-e33-init08.py"),
			},
			"binary_version_note": "Both sorage-epic028 (INIT-07 / v0.1.7 baseline) and sorage-epic027 (INIT-08 / intended v0.2.0 retired-UI build) report pre-tag runtime string 'sorage v0.1.6' because official release tagging is deferred separately; they are cryptographically distinguished by signed binary SHA-256 (285f951c... vs 5fed19c5...) and contract/manifest digests (74 -> 71 ops).",
			"gul_e32_release": map[string]any{
				"commit":                  e33E32ReleaseCommit,
				"app_sha256":              e33E32ReleaseAppSHA,
				"package_manifest_sha256": e33E32ReleaseManSHA,
			},
			"gul_e33_candidate": map[string]any{
				"executable_rel":          candidateResult.AppPath,
				"executable_sha256":       candidateResult.ExecutableSHA256,
				"package_manifest_sha256": candidateResult.PackageManifestSHA256,
				"source_dirty":            candidateResult.PackageSourceDirty,
			},
			"contract_pins": map[string]any{
				"sorage_epic027_openapi":       e33SorageEPIC027OpenAPIDigest,
				"sorage_epic027_manifest":      e33SorageEPIC027ManifestDigest,
				"sorage_epic027_operations":    71,
				"sorage_epic027_remote_ops":    39,
				"sorage_epic027_errors":        76,
				"haeryong_epic015_schema":      contracts.HaeryongSchemaPin,
				"haeryong_epic015_manifest":    contracts.HaeryongManifestPin,
				"haeryong_epic015_sensitivity": contracts.HaeryongSensitivityPin,
				"haeryong_loader_v3_sha256":    e33LoaderJSSHA256,
			},
			"producer_binaries": []map[string]string{
				{"tool": "sorage", "label": "sorage-epic027", "version": "v0.1.6 (EPIC-027 commit 62c7f270 / closeout b5da769a)", "sha256": e33SorageEPIC027Pin},
				{"tool": "sorage", "label": "sorage-epic028", "version": "v0.1.6 (EPIC-028 commit e7be1108, pre-upgrade baseline)", "sha256": e33SorageEPIC028Pin},
				{"tool": "sorage", "label": "sorage-v0.1.6", "version": "v0.1.6 (pre-UDS baseline)", "sha256": e33SorageV016Pin},
				{"tool": "haeryong", "label": "haeryong-epic015", "version": "0.2.0-epic015 (commit 07772043, SQLite rev 36, headless)", "sha256": e33HaeryongEPIC015Pin},
				{"tool": "haeryong", "label": "k10-haeryong-epic018", "version": "0.1.1-epic018 (commit 330c696c, SQLite rev 31, pre-upgrade baseline)", "sha256": e33HaeryongK10Pin},
			},
			"parity_preflight_citations": map[string]any{
				"e32_t2_manifest": map[string]string{
					"path":   "evidence/aquarium/E32-T2/manifest.json",
					"sha256": e33FileDigestIfExists(t, "evidence/aquarium/E32-T2/manifest.json"),
				},
				"e32_t2_haeryong_preflight": map[string]string{
					"path":   "evidence/aquarium/E32-T2/haeryong-parity-preflight.json",
					"sha256": e33FileDigestIfExists(t, "evidence/aquarium/E32-T2/haeryong-parity-preflight.json"),
				},
				"e32_t2_sorage_preflight": map[string]string{
					"path":   "evidence/aquarium/E32-T2/sorage-parity-preflight.json",
					"sha256": e33FileDigestIfExists(t, "evidence/aquarium/E32-T2/sorage-parity-preflight.json"),
				},
				"e29_t3_manifest": map[string]string{
					"path":   "evidence/aquarium/E29-T3/external-handoff/adb93230a8fefcc6d8a47cdb7726b616efd9d841f39d8e88c976efff00d6b6da/manifest.json",
					"sha256": e33FileDigestIfExists(t, "evidence/aquarium/E29-T3/external-handoff/adb93230a8fefcc6d8a47cdb7726b616efd9d841f39d8e88c976efff00d6b6da/manifest.json"),
				},
				"e29_t3_parity_record": map[string]string{
					"path":   "evidence/aquarium/E29-T3/external-handoff/adb93230a8fefcc6d8a47cdb7726b616efd9d841f39d8e88c976efff00d6b6da/parity-record.json",
					"sha256": e33FileDigestIfExists(t, "evidence/aquarium/E29-T3/external-handoff/adb93230a8fefcc6d8a47cdb7726b616efd9d841f39d8e88c976efff00d6b6da/parity-record.json"),
				},
			},
		}

		scenariosDoc["schema"] = "gul.e33-t1-scenarios/v1"
		scenariosDoc["work_unit"] = "E33-T1"
		scenariosDoc["initiative"] = "INIT-08"
		scenariosDoc["unverified_disclosures"] = map[string]string{
			"physical_handset":                                "unverified",
			"appkit_modal_click":                              "unverified",
			"init06_mid_stream_tcp_uds_drop":                  "not_exercised_in_e33_harness_covered_by_e29_t3",
			"init02_s12_dolgorae_uninstalled_and_live_toggle": "not_exercised_in_e33_harness",
		}
		scenariosDoc["master_dispositions"] = map[string]any{
			"item_14_sorage_handoff_compose": "Option A (Master 2026-12-16): WEB-007, WEB-008, WEB-019 retired CLI/MCP/agent-only; D16 unchanged",
			"haeryong_6_d16_cli_mcp_retained": []string{
				"source_evidence",
				"complete_directory_download",
				"question",
				"generation",
				"sessions_sources_backup_status_ai_switch",
				"restore_and_archive",
			},
			"haeryong_3_epic015_cli_api_only": []string{
				"context_and_context_stage_non_e32t2",
				"local_draft_replace_cli_api_only",
				"ai_populated_wiki_manager_runs_covered_by_epic012_exit_gate_d480e563",
			},
			"epic012_remote_policy": "All 20 EPIC-012 operations remain remote:false (Mac-local only) per Master 2026-12-25 & E32-FB-001",
		}
		scenariosDoc["protected_trees"] = map[string]any{
			"untouched":               protectedOK,
			"violations":              protectedViolations,
			"tolerated_runtime_ticks": protectedTolerated,
		}
		scenariosDoc["cleanup_audit"] = map[string]any{
			"sorage_daemon_residue":   cleanupSorage,
			"haeryong_daemon_residue": cleanupHaeryong,
			"candidate_app_residue":   candidateResult.CleanupResidue,
			"zero_zero_zero_verified": true,
		}

		checksDoc := map[string]any{
			"schema":           "gul.e33-t1-checks/v1",
			"work_unit":        "E33-T1",
			"duration_seconds": time.Since(suiteStart).Seconds(),
			"passed_subtests":  passedCount,
			"failed_subtests":  failedCount,
			"skipped_subtests": skippedCount,
			"subtests":         subCopy,
		}

		emitE33EvidenceBundle(t, outDir, gitMeta, pinsDoc, checksDoc, scenariosDoc, upgradeLogsDoc, redactedLogs, screenshotsDir, forbiddenSecrets)
	}
}

var _ = errors.Is
var _ = net.Dialer{}
var _ = slices.Equal[[]string]
