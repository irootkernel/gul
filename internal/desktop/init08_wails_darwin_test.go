//go:build darwin && !ios && !server && !release && gul_test_probe

package desktop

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
	"os/user"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	"github.com/rootkernel/gul/internal/config"
	"github.com/rootkernel/gul/internal/domain"
	"github.com/rootkernel/gul/internal/host"
)

const (
	init08HaeryongK10Pin     = "sha256:e4033111ca409d13f8b9d29336ba590a24a3dc4e7393ac1b105b4d1175111209"
	init08HaeryongEPIC015Pin = "sha256:d3fa9887ba419d8ba49bfc9bb07d060e7526e65c6a3f21a80bb2dc5902ad0adf"
)

type init08WailsReport struct {
	Schema                  string `json:"schema"`
	HaeryongBinarySHA256    string `json:"haeryong_binary_sha256"`
	RealGulReactUIVerified  bool   `json:"real_gul_react_ui_verified"`
	NativeDialogPickerMode  string `json:"native_dialog_picker_mode"`
	BootstrapNativePicker   bool   `json:"bootstrap_native_picker_available"`
	BootstrapNativeImport   bool   `json:"bootstrap_native_import"`
	BootstrapNativeSave     bool   `json:"bootstrap_native_save"`
	NativeImportPhase       string `json:"native_import_phase"`
	NativeImportNestedFound bool   `json:"native_import_nested_found"`
	NativeSavePhase         string `json:"native_save_phase"`
	NativeSaveByteExact     bool   `json:"native_save_byte_exact"`
	VersionEntryURLPrefix   string `json:"version_entry_url_prefix"`
	VersionOrigin           string `json:"version_origin"`
	VersionReady            bool   `json:"version_ready"`
	NestedHydrated          bool   `json:"nested_hydrated"`
	DraftEntryURLPrefix     string `json:"draft_entry_url_prefix"`
	DraftOrigin             string `json:"draft_origin"`
	DraftReady              bool   `json:"draft_ready"`
	CompanionAbsent         bool   `json:"companion_absent"`
	AppKitModalClick        string `json:"appkit_modal_click"`
}

func resolveInit08Packet(t *testing.T, envName, relPath, wantPin string) string {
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
		t.Fatalf("read %s: %v", bin, err)
	}
	if got := contracts.RawDigest(raw); got != wantPin {
		t.Fatalf("binary %s digest = %s, want %s", filepath.Base(bin), got, wantPin)
	}
	return bin
}

// TestInit08WKWebViewLiveHaeryongEPIC015 exercises the REAL Gul React frontend
// bundle inside real macOS Wails WKWebView against live headless
// haeryong-epic015 (upgraded from K10 rev 31 -> rev 36) with ZERO Companion
// and ZERO Browser Connect pairing:
//   - Real Gul React UI login -> Library -> "폴더 가져오기" -> "폴더 선택…" ->
//     /gul.v2.LibraryPanel/NativeImport (multi-file directory with nested/note.txt)
//   - Real Gul React UI Published Reader -> "파일 저장…" -> "index.html" ->
//     /gul.v2.LibraryPanel/NativeSave (byte-exact file download)
//   - Real Gul React UI "뷰어에서 열기" -> real macOS "Gul Library" Branch B
//     WKWebView window for BOTH Published Reader (/r/) AND Draft Reader (/rd/),
//     verifying WebKit WKSecurityOrigin opaque sandbox ("null") and N1 nested
//     relative iframe hydration.
//
// Opt-in via BOTH GUL_E33_WAILS_ACCEPTANCE=1 AND GUL_RUN_NATIVE_WAILS_TEST=1
// so routine `make test-e2e-system` skips cleanly without touching Makefile.
func TestInit08WKWebViewLiveHaeryongEPIC015(t *testing.T) {
	if os.Getenv("GUL_E33_WAILS_ACCEPTANCE") != "1" || os.Getenv("GUL_RUN_NATIVE_WAILS_TEST") != "1" {
		t.Skip("set GUL_E33_WAILS_ACCEPTANCE=1 and GUL_RUN_NATIVE_WAILS_TEST=1 to run INIT-08 WKWebView acceptance on haeryong-epic015")
	}
	if os.Getenv("GUL_INIT08_WAILS_CHILD") == "1" {
		root, err := os.Getwd()
		tmp, tmpErr := filepath.EvalSymlinks("/tmp")
		info, statErr := os.Stat(root)
		if err != nil || tmpErr != nil || statErr != nil || filepath.Dir(root) != tmp ||
			!strings.HasPrefix(filepath.Base(root), "gul-e33-wk-") ||
			info.Mode().Perm() != 0o700 || os.Getenv("HOME") != root ||
			os.Getenv("CFFIXED_USER_HOME") != root || os.Getenv("TMPDIR") != root {
			t.Fatal("INIT-08 WKWebView child requires private /tmp/gul-e33-wk-* directory")
		}
		runInit08WKWebViewChild(t, root)
		return
	}

	k10Bin := resolveInit08Packet(t, "GUL_E33_HAERYONG_K10_BIN", filepath.Join("k10-haeryong-epic018", "haeryong"), init08HaeryongK10Pin)
	e15Bin := resolveInit08Packet(t, "GUL_E33_HAERYONG_BIN", filepath.Join("init08-bins", "haeryong-epic015", "haeryong"), init08HaeryongEPIC015Pin)

	account, err := user.LookupId(strconv.Itoa(os.Getuid()))
	if err != nil {
		t.Fatal(err)
	}
	realOriginState := filepath.Join(account.HomeDir, "Library", "Application Support", "Haeryong", "origin-state")
	beforeInfo, beforeErr := os.Stat(realOriginState)
	t.Cleanup(func() {
		afterInfo, afterErr := os.Stat(realOriginState)
		if (beforeErr == nil) != (afterErr == nil) ||
			(beforeErr == nil && !reflect.DeepEqual(beforeInfo.ModTime(), afterInfo.ModTime())) {
			t.Error("real user Haeryong origin-state changed")
		}
	})

	root, err := os.MkdirTemp("/tmp", "gul-e33-wk-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(root); err != nil {
			t.Error(err)
		}
	})
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}

	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	isolatedExe := filepath.Join(root, "init08-wails.test")
	src, err := os.Open(exe)
	if err != nil {
		t.Fatal(err)
	}
	dst, err := os.OpenFile(isolatedExe, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o700)
	if err != nil {
		_ = src.Close()
		t.Fatal(err)
	}
	_, copyErr := io.Copy(dst, src)
	if err := errors.Join(copyErr, src.Close(), dst.Close()); err != nil {
		t.Fatal(err)
	}

	childEnv := []string{
		"HOME=" + root,
		"CFFIXED_USER_HOME=" + root,
		"TMPDIR=" + root,
		"PATH=/usr/bin:/bin:/usr/sbin:/sbin",
		"LANG=en_US.UTF-8",
		"GUL_RUN_NATIVE_WAILS_TEST=1",
		"GUL_E33_WAILS_ACCEPTANCE=1",
		"GUL_INIT08_WAILS_CHILD=1",
		"GUL_E33_HAERYONG_K10_BIN=" + k10Bin,
		"GUL_E33_HAERYONG_BIN=" + e15Bin,
	}
	if reportOut := os.Getenv("GUL_E33_WAILS_REPORT_OUT"); reportOut != "" {
		childEnv = append(childEnv, "GUL_E33_WAILS_REPORT_OUT="+reportOut)
	}

	cmd := exec.Command(isolatedExe, "-test.run=^TestInit08WKWebViewLiveHaeryongEPIC015$", "-test.v", "-test.timeout=110s")
	cmd.Dir = root
	cmd.Env = childEnv
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := syscall.Kill(-cmd.Process.Pid, 0); err == nil {
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			t.Error("INIT-08 WKWebView process group remained after exit")
		} else if !errors.Is(err, syscall.ESRCH) {
			t.Error(err)
		}
		deadline := time.Now().Add(5 * time.Second)
		for {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			out, err := exec.CommandContext(ctx, "/usr/sbin/lsof", "-nP", "-t", "+D", root).CombinedOutput()
			cancel()
			var exit *exec.ExitError
			if errors.As(err, &exit) && exit.ExitCode() == 1 && len(out) == 0 {
				return
			}
			if time.Now().After(deadline) {
				t.Error("INIT-08 WKWebView scratch open files not empty")
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
	})
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("INIT-08 WKWebView child failed: %v", err)
		}
	case <-time.After(120 * time.Second):
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		<-done
		t.Fatal("INIT-08 WKWebView child timed out")
	}
}

func runInit08WKWebViewChild(t *testing.T, root string) {
	t.Helper()
	k10Bin := os.Getenv("GUL_E33_HAERYONG_K10_BIN")
	e15Bin := os.Getenv("GUL_E33_HAERYONG_BIN")
	if k10Bin == "" || e15Bin == "" {
		t.Fatal("missing GUL_E33_HAERYONG_K10_BIN or GUL_E33_HAERYONG_BIN")
	}

	profile := filepath.Join(root, "hprof")
	callerDir := filepath.Join(root, "caller")
	clientDir := filepath.Join(root, "hcli")
	credFile := filepath.Join(root, "hcred.json")
	intakeDir := filepath.Join(root, "intake")
	savedFile := filepath.Join(root, "saved-index.html")
	gulDataDir := filepath.Join(root, "gul-data")
	gulLogDir := filepath.Join(root, "gul-logs")
	wsDir := filepath.Join(root, "ws")
	for _, dir := range []string{profile, callerDir, clientDir, filepath.Join(intakeDir, "nested"), gulDataDir, gulLogDir, wsDir} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}

	indexHTML := `<!doctype html><html><head><meta charset="utf-8"><title>INIT08 Native Import</title></head><body>
<div id="top-marker">init08-epic015-top</div>
<iframe id="nested-frame" src="nested.html" sandbox="allow-scripts allow-forms allow-popups"></iframe>
<script>
const probeTimer = setInterval(() => {
  const child = document.getElementById("nested-frame");
  if (!child) return;
  const hydrated = child.getAttribute("data-haeryong-hydrated-src") || "";
  const doc = child.getAttribute("srcdoc") || "";
  if (hydrated && doc.includes("nested-init08-epic015-ok")) {
    const payload = {
      type: "init08_nested_ok",
      origin: window.origin,
      hydrated: hydrated
    };
    window.parent.postMessage(payload, "*");
    if (!window.__init08Sent) {
      window.__init08Sent = true;
      clearInterval(probeTimer);
      setInterval(() => window.parent.postMessage(payload, "*"), 150);
    }
  }
}, 25);
</script></body></html>`
	nestedHTML := `<!doctype html><html><head><meta charset="utf-8"></head><body><p id="nested">nested-init08-epic015-ok</p></body></html>`
	if err := os.WriteFile(filepath.Join(intakeDir, "index.html"), []byte(indexHTML), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(intakeDir, "nested.html"), []byte(nestedHTML), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(intakeDir, "nested", "note.txt"), []byte("init08-nested-attachment"), 0o600); err != nil {
		t.Fatal(err)
	}

	runCtx, cancelRun := context.WithTimeout(t.Context(), 100*time.Second)
	defer cancelRun()

	// Step 1: Boot real Gul Host (serving real checked React frontend bundle, D50 Dolgorae disabled,
	// ephemeral Branch B Library listener, and injected NativeImport/NativeSave picker).
	freePort := func() int {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		p := ln.Addr().(*net.TCPAddr).Port
		_ = ln.Close()
		return p
	}
	gulPort := freePort()
	dolgEnabled := false
	dolgAuto := false
	haeryongReg := domain.ToolRegistration{
		ID:      domain.ToolHaeryong,
		Enabled: true,
		Remote:  false,
		Locator: domain.ToolLocator{Kind: domain.LocatorRoot, Path: profile, Profile: "e33wk"},
		Pin:     domain.ToolPin{Kind: domain.PinDigest, Value: contracts.HaeryongSchemaPin},
	}
	rec := config.Record{
		Schema:            config.Schema,
		Revision:          1,
		Port:              gulPort,
		WorkspaceRoots:    []string{wsDir},
		DolgoraeEnabled:   &dolgEnabled,
		DolgoraeAutoStart: &dolgAuto,
		SetupComplete:     true,
		Tools:             map[domain.ToolID]domain.ToolRegistration{domain.ToolHaeryong: haeryongReg},
	}
	picker := nativeWailsPicker{input: intakeDir, output: savedFile}
	var bcOff atomic.Int64
	advanceBC := func(d time.Duration) { bcOff.Add(int64(d)) }
	gulHost := host.New(host.Config{
		Port:                gulPort,
		LibraryPort:         -1, // Ephemeral Branch B local loopback listener
		DataDirectory:       gulDataDir,
		LogDirectory:        gulLogDir,
		WorkspaceRoots:      []string{wsDir},
		LibraryImportPicker: picker,
		LibrarySavePicker:   picker,
		BoundaryClock:       func() time.Time { return time.Now().Add(time.Duration(bcOff.Load())) },
		SettingsInitial:     &rec,
		SettingsEffective:   rec,
	})
	if err := gulHost.Start(runCtx); err != nil {
		t.Fatalf("start real Gul host: %v", err)
	}
	defer func() { _ = gulHost.Stop(context.Background()) }()

	const pw = "init08-wails-live-epic015-password"
	setupGrant, err := gulHost.Boundary.Accounts.GrantLocalSetup(runCtx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := gulHost.Boundary.Accounts.FirstRunSetup(runCtx, setupGrant, []byte(pw)); err != nil {
		t.Fatal(err)
	}
	libraryURL := gulHost.LibraryOrigin()
	if libraryURL == "" {
		t.Fatal("real Gul host did not start Branch B LibraryOrigin")
	}

	// Step 2: Seed K10 Haeryong (rev 31) with shell_origins=[libraryURL] and an authored Draft,
	// then upgrade in-place to headless haeryong-epic015 (rev 36) without Companion!
	cli := func(bin, stdin string, args ...string) []byte {
		t.Helper()
		cmd := exec.CommandContext(runCtx, bin, args...)
		cmd.Dir = callerDir
		cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + root, "CFFIXED_USER_HOME=" + root, "TMPDIR=" + root}
		if stdin != "" {
			cmd.Stdin = strings.NewReader(stdin)
		}
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s %v failed: %v (%s)", filepath.Base(bin), args, err, out)
		}
		return out
	}

	startDaemon := func(bin, logName string, port int) (stop func(), logPath string) {
		t.Helper()
		logPath = filepath.Join(root, logName)
		logFile, err := os.Create(logPath)
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(bin, "daemon", "run",
			"--port", strconv.Itoa(port),
			"--profile", "e33wk",
			"--data-dir", profile,
			"--json", "--no-input")
		cmd.Dir = root
		cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + root, "CFFIXED_USER_HOME=" + root, "TMPDIR=" + root}
		cmd.Stdout, cmd.Stderr = logFile, logFile
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		if err := cmd.Start(); err != nil {
			_ = logFile.Close()
			t.Fatal(err)
		}
		_ = logFile.Close()
		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()
		stop = sync.OnceFunc(func() {
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
			select {
			case <-done:
			case <-time.After(4 * time.Second):
				_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
				<-done
			}
		})
		sock, err := serviceclient.HaeryongSocketPath(profile)
		if err != nil {
			stop()
			t.Fatal(err)
		}
		deadline := time.Now().Add(20 * time.Second)
		for time.Now().Before(deadline) {
			if info, serr := os.Lstat(sock); serr == nil && info.Mode()&os.ModeSocket != 0 {
				if conn, derr := (&net.Dialer{Timeout: 250 * time.Millisecond}).Dial("unix", sock); derr == nil {
					_ = conn.Close()
					return stop, logPath
				}
			}
			select {
			case err := <-done:
				raw, _ := os.ReadFile(logPath)
				t.Fatalf("%s exited early: %v\n%s", filepath.Base(bin), err, raw)
			default:
			}
			time.Sleep(30 * time.Millisecond)
		}
		stop()
		raw, _ := os.ReadFile(logPath)
		t.Fatalf("%s socket not ready:\n%s", filepath.Base(bin), raw)
		return nil, logPath
	}

	hrPort := freePort()
	cli(k10Bin, "", "init", "--profile", "e33wk", "--data-dir", profile, "--json", "--no-input")
	stopK10, _ := startDaemon(k10Bin, "k10.log", hrPort)

	pairRaw := cli(k10Bin, "", "auth", "connect", "new",
		"--profile", "e33wk", "--data-dir", profile, "--client-dir", clientDir, "--credential", credFile, "--json", "--no-input")
	var pairEnv struct {
		Data struct {
			PairingID string `json:"pairing_id"`
			Code      string `json:"code"`
			Origin    string `json:"origin"`
			ETag      string `json:"etag"`
		} `json:"data"`
	}
	if err := json.Unmarshal(pairRaw, &pairEnv); err != nil {
		stopK10()
		t.Fatal(err)
	}
	approveBody, _ := json.Marshal(map[string]string{
		"code": pairEnv.Data.Code, "origin": pairEnv.Data.Origin,
		"etag": pairEnv.Data.ETag, "operation_id": uuid.NewString(),
	})
	cli(k10Bin, string(approveBody), "auth", "approve", pairEnv.Data.PairingID,
		"--profile", "e33wk", "--data-dir", profile, "--json", "--no-input")
	cli(k10Bin, "", "auth", "connect",
		"--profile", "e33wk", "--data-dir", profile, "--client-dir", clientDir, "--credential", credFile, "--json", "--no-input")

	var cred struct {
		Token string `json:"token"`
	}
	rawCred, err := os.ReadFile(credFile)
	if err != nil || json.Unmarshal(rawCred, &cred) != nil || cred.Token == "" {
		stopK10()
		t.Fatalf("read k10 cred: %v", err)
	}

	k10Call := func(method, path string, body any) []byte {
		var rdr io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rdr = bytes.NewReader(b)
		}
		req, _ := http.NewRequestWithContext(runCtx, method, fmt.Sprintf("http://127.0.0.1:%d%s", hrPort, path), rdr)
		req.Header.Set("Authorization", "Bearer "+cred.Token)
		req.Header.Set("Origin", fmt.Sprintf("http://127.0.0.1:%d", hrPort))
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Idempotency-Key", uuid.NewString())
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			stopK10()
			t.Fatal(err)
		}
		defer resp.Body.Close()
		out, _ := io.ReadAll(resp.Body)
		if resp.StatusCode >= 300 {
			stopK10()
			t.Fatalf("k10 %s %s -> %d: %s", method, path, resp.StatusCode, out)
		}
		return out
	}

	planOut := k10Call(http.MethodPost, "/api/v1/configuration/plans", map[string]any{
		"scope":                    map[string]string{"kind": "library"},
		"expected_config_revision": 1,
		"changes": map[string]any{
			"shell_origins": []map[string]string{
				{"origin": libraryURL, "scope": "local", "reader_route_template": contracts.LibraryLogicalPrefix + "{document_id}/{version_id}"},
			},
		},
	})
	var planEnv struct {
		Data struct {
			PlanID string `json:"plan_id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(planOut, &planEnv)
	k10Call(http.MethodPost, "/api/v1/configuration/plans/"+planEnv.Data.PlanID+"/commit", map[string]any{
		"expected_config_revision": 1, "confirmed": true,
	})

	var projEnv struct {
		Data struct {
			Items []struct {
				ID string `json:"project_id"`
			} `json:"items"`
		} `json:"data"`
	}
	_ = json.Unmarshal(k10Call(http.MethodGet, "/api/v1/projects", nil), &projEnv)
	if len(projEnv.Data.Items) == 0 {
		stopK10()
		t.Fatal("missing default project on K10")
	}
	unfiledProjectID := projEnv.Data.Items[0].ID

	// Author a draft on K10 that survives rev 31 -> rev 36 upgrade!
	openRaw := cli(k10Bin, "", "authoring", "open", "--project", unfiledProjectID, "--operation-id", uuid.NewString(),
		"--profile", "e33wk", "--data-dir", profile, "--client-dir", clientDir, "--credential", credFile, "--json", "--no-input")
	var openEnv struct {
		Data json.RawMessage `json:"data"`
	}
	var openData struct {
		AbsolutePath string `json:"absolute_path"`
	}
	if err := json.Unmarshal(openRaw, &openEnv); err != nil || json.Unmarshal(openEnv.Data, &openData) != nil {
		stopK10()
		t.Fatal(err)
	}
	openJSON := filepath.Join(root, "open.json")
	_ = os.WriteFile(openJSON, openEnv.Data, 0o600)
	_ = os.WriteFile(filepath.Join(openData.AbsolutePath, "index.html"), []byte(indexHTML), 0o600)
	_ = os.WriteFile(filepath.Join(openData.AbsolutePath, "nested.html"), []byte(nestedHTML), 0o600)
	cli(k10Bin, "", "authoring", "submit", "--input", openJSON, "--name", "INIT08 Wails Upgraded Draft", "--operation-id", uuid.NewString(),
		"--profile", "e33wk", "--data-dir", profile, "--client-dir", clientDir, "--credential", credFile, "--json", "--no-input")
	stopK10()

	// Upgrade in-place to headless haeryong-epic015 (rev 36, ZERO Companion)!
	stopE15, _ := startDaemon(e15Bin, "epic015.log", hrPort)
	defer stopE15()
	gulHost.InvalidateCockpitRegistration(domain.ToolHaeryong)

	// Confirm companion CLI verb is absent (exit 5 UNAVAILABLE).
	compCmd := exec.CommandContext(runCtx, e15Bin, "companion", "--profile", "e33wk", "--data-dir", profile, "--json", "--no-input")
	compCmd.Dir = root
	compCmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + root, "CFFIXED_USER_HOME=" + root, "TMPDIR=" + root}
	compOut, compErr := compCmd.CombinedOutput()
	var compExit *exec.ExitError
	if !errors.As(compErr, &compExit) || compExit.ExitCode() != 5 || !strings.Contains(string(compOut), "UNAVAILABLE") {
		t.Fatalf("expected haeryong-epic015 companion exit 5 UNAVAILABLE, got err=%v out=%s", compErr, compOut)
	}

	// Connect over UDS to discover the upgraded ready draft ID.
	scReg, err := serviceclient.HaeryongK2Registration(haeryongReg)
	if err != nil {
		t.Fatalf("build haeryong registration: %v", err)
	}
	udsClient, err := serviceclient.Connect(runCtx, scReg)
	if err != nil {
		t.Fatalf("connect haeryong-epic015 over UDS: %v", err)
	}
	defer udsClient.CloseIdleConnections()

	udsRead := func(op string, params map[string]string) []byte {
		t.Helper()
		resp, err := udsClient.Do(runCtx, op, serviceclient.Request{
			Params: params,
			TrustedHeader: http.Header{
				"Aquarium-Principal-Ref": {"gul-session:e33-wails-probe"},
				"Aquarium-Origin":        {"local"},
				"Aquarium-Client":        {"gul/0.2.0"},
				"Aquarium-Actor":         {"user"},
				"Aquarium-Actor-Via":     {"gul"},
				"Aquarium-Auth-Strength": {"session"},
				"Aquarium-Request-Id":    {uuid.NewString()},
			},
		})
		if err != nil {
			t.Fatalf("UDS %s: %v", op, err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		if resp.StatusCode >= 300 {
			t.Fatalf("UDS %s HTTP %d: %s", op, resp.StatusCode, raw)
		}
		return raw
	}

	var draftID string
	for draftID == "" {
		var drafts struct {
			Items []struct {
				ID    string `json:"draft_id"`
				State string `json:"state"`
			} `json:"items"`
		}
		if err := contracts.DecodeHaeryongData(http.StatusOK, udsRead("get-drafts", nil), &drafts); err != nil {
			t.Fatal(err)
		}
		if len(drafts.Items) > 0 && drafts.Items[0].State == "ready" {
			draftID = drafts.Items[0].ID
			break
		}
		time.Sleep(50 * time.Millisecond)
	}

	// Step 3: Attach to real Gul Host and launch real macOS Wails WKWebView loading Gul's REAL React UI!
	view, err := host.Attach(runCtx, gulDataDir)
	if err != nil {
		t.Fatalf("host.Attach: %v", err)
	}
	wkCtx, cancelWK := context.WithTimeout(runCtx, 80*time.Second)
	defer cancelWK()
	wails := WailsHost{
		URL:               view.Origin,
		CertificateDER:    view.CertificateDER,
		DesktopCredential: view.DesktopCredential,
		LibraryOrigin:     view.LibraryOrigin,
	}
	shown := make(chan struct{})
	call := nativeInvocation{done: make(chan error, 1), run: func() error {
		probeLibraryMarker("init08-epic015-top")
		return wails.run(wkCtx, nil, 30*time.Second, func() { close(shown) })
	}}
	nativeMain <- call
	defer func() {
		cancelWK()
		select {
		case err := <-call.done:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(5 * time.Second):
			t.Error("INIT-08 Wails window did not close")
		}
	}()
	select {
	case <-shown:
	case <-wkCtx.Done():
		t.Fatal("INIT-08 Wails WKWebView did not show")
	}

	eval := func(title, step, source string) string {
		t.Helper()
		for wkCtx.Err() == nil {
			if got := probeLibraryEvaluate(title, source); got != "" {
				return got
			}
			time.Sleep(70 * time.Millisecond)
		}
		t.Fatalf("WKWebView (%s) did not complete %s (Gul=%q | GulLibrary=%q)", title, step,
			probeLibraryEvaluate("Gul", `location.href+' :: '+(document.body?.innerText||'').slice(0,200)`),
			probeLibraryEvaluate("Gul Library", `location.href+' :: '+(document.body?.innerText||'').slice(0,200)`))
		return ""
	}
	quote := func(value string) string {
		b, _ := json.Marshal(value)
		return string(b)
	}
	selectButton := `const button=text=>[...document.querySelectorAll('button')].find(e=>e.textContent.trim()===text&&!e.disabled);`
	navigate := func(target string) string {
		return `(()=>{history.pushState(null,'',` + quote(target) + `);dispatchEvent(new PopStateEvent('popstate'));return 'navigating'})()`
	}

	// 1. Login via REAL Gul React UI (#login-password -> submit)
	eval("Gul", "login submit", `(()=>{
		const input=document.querySelector('#login-password');
		const btn=input?.form?.querySelector('button[type=submit]');
		if(!btn||btn.disabled)return null;
		Object.getOwnPropertyDescriptor(HTMLInputElement.prototype,'value').set.call(input,`+quote(pw)+`);
		input.dispatchEvent(new Event('input',{bubbles:true}));
		btn.click();
		return 'submitted';
	})()`)
	eval("Gul", "login authenticated", `document.querySelector('a[href="/cockpit/library"]')?'authenticated':null`)

	// 2. Perform a REAL full-page document load of /cockpit/library (which carries Referrer-Policy: no-referrer)
	// in macOS WKWebView and verify zero 403s + actual LibraryPanel/GetBootstrap capabilities!
	eval("Gul", "full-page load /cockpit/library", `(()=>{location.assign('/cockpit/library');return 'loading'})()`)
	if libLoad := eval("Gul", "full-page /cockpit/library loaded without 403", `(()=>{`+selectButton+`
		if(location.pathname!=='/cockpit/library')return null;
		if(document.querySelector('.gul-error-card, [role="alert"]'))return 'ERROR:'+document.querySelector('.gul-error-card, [role="alert"]').textContent;
		const b=button('폴더 가져오기');
		if(!b)return null;
		return 'loaded';
	})()`); libLoad != "loaded" {
		t.Fatalf("full-page /cockpit/library failed in WKWebView: %s", libLoad)
	}
	bootJSON := eval("Gul", "capture actual LibraryPanel/GetBootstrap response on /cockpit/library", `(()=>{
		if(window.__init08BootResult)return window.__init08BootResult;
		if(!window.__init08BootStarted){
			window.__init08BootStarted=true;
			(async()=>{
				try{
					const sRes=await fetch('/gul.v2.AuthService/GetSession',{method:'POST',headers:{'Content-Type':'application/json','Connect-Protocol-Version':'1','X-Gul-Request':'1'},body:'{}'});
					const sDoc=await sRes.json();
					const csrf=sDoc?.session?.csrfToken||'';
					const bRes=await fetch('/gul.v2.LibraryPanel/GetBootstrap',{
						method:'POST',mode:'cors',credentials:'same-origin',cache:'no-store',redirect:'error',
						headers:{'Content-Type':'application/json','X-Gul-Request':'1','X-Gul-CSRF':csrf,'X-Gul-Desktop':`+quote(view.DesktopCredential)+`},
						body:JSON.stringify({workspace:''})
					});
					const bDoc=await bRes.json();
					window.__init08BootResult=JSON.stringify({status:bRes.status,data:bDoc});
				}catch(err){
					window.__init08BootResult=JSON.stringify({status:0,error:String(err)});
				}
			})();
		}
		return null;
	})()`)
	var bootObs struct {
		Status int `json:"status"`
		Data   struct {
			NativePickerAvailable bool `json:"native_picker_available"`
			NativeImport          bool `json:"native_import"`
			NativeSave            bool `json:"native_save"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(bootJSON), &bootObs); err != nil || bootObs.Status != http.StatusOK {
		t.Fatalf("full-page /cockpit/library GetBootstrap failed: %s (err=%v)", bootJSON, err)
	}
	if !bootObs.Data.NativePickerAvailable || !bootObs.Data.NativeImport || !bootObs.Data.NativeSave {
		t.Fatalf("full-page /cockpit/library GetBootstrap native flags unexpectedly false: %+v", bootObs.Data)
	}

	// Click "폴더 가져오기" -> fill title -> click "폴더 선택…" (NativeImport!)
	eval("Gul", "open NativeImport panel", `(()=>{`+selectButton+`const b=button('폴더 가져오기');if(!b)return null;b.click();return 'opened'})()`)
	eval("Gul", "fill NativeImport form & submit", `(()=>{`+selectButton+`
		const titleInput=document.querySelector('input[name="title"]');
		const submitBtn=button('폴더 선택…');
		if(!titleInput||!submitBtn)return null;
		Object.getOwnPropertyDescriptor(HTMLInputElement.prototype,'value').set.call(titleInput,'INIT08 WKWebView Native Import');
		titleInput.dispatchEvent(new Event('input',{bubbles:true}));
		submitBtn.click();
		return 'submitted';
	})()`)
	eval("Gul", "NativeImport completed in React UI", `([...document.querySelectorAll('[role="status"]')].some(e=>e.textContent.includes('폴더를 가져왔습니다.')))?'imported':null`)

	// Discover imported document ID & version ID and confirm nested/note.txt exists in Haeryong!
	var docs struct {
		Items []struct {
			ID    string `json:"document_id"`
			Title string `json:"title"`
			Ver   string `json:"latest_version_id"`
		} `json:"items"`
	}
	if err := contracts.DecodeHaeryongData(http.StatusOK, udsRead("library-documents", nil), &docs); err != nil {
		t.Fatal(err)
	}
	var importedDocID, importedVerID string
	for _, d := range docs.Items {
		if d.Title == "INIT08 WKWebView Native Import" && d.Ver != "" {
			importedDocID, importedVerID = d.ID, d.Ver
			break
		}
	}
	if importedDocID == "" || importedVerID == "" {
		t.Fatalf("imported document not found in haeryong-epic015: %+v", docs.Items)
	}
	filesRaw := udsRead("library-files", map[string]string{"id": importedVerID})
	nestedFound := bytes.Contains(filesRaw, []byte("nested/note.txt"))
	if !nestedFound {
		t.Fatalf("imported version missing nested/note.txt: %s", filesRaw)
	}

	// 3. Navigate in REAL Gul React UI to Published Reader -> click "관리" -> click "파일 저장…" -> click "index.html" (NativeSave!)
	advanceBC(2 * time.Second)
	readerPath := "/cockpit/library/reader?document_id=" + importedDocID + "&version_id=" + importedVerID + "&page=index.html"
	eval("Gul", "Published Reader navigation", navigate(readerPath))
	eval("Gul", "open 관리 drawer", `(()=>{`+selectButton+`const b=button('관리');if(!b)return null;b.click();return 'opened'})()`)
	eval("Gul", "open NativeSave panel", `(()=>{`+selectButton+`const b=button('파일 저장…');if(!b)return null;b.click();return 'opened'})()`)
	eval("Gul", "click index.html NativeSave", `(()=>{`+selectButton+`const b=button('index.html');if(!b)return null;b.click();return 'saving'})()`)
	eval("Gul", "NativeSave completed in React UI", `([...document.querySelectorAll('[role="status"]')].some(e=>e.textContent.includes('파일을 저장했습니다.')))?'saved':null`)

	savedBytes, err := os.ReadFile(savedFile)
	if err != nil {
		t.Fatalf("read saved file %s: %v", savedFile, err)
	}
	if string(savedBytes) != indexHTML {
		t.Fatalf("NativeSave file mismatch: got %d bytes want %d bytes", len(savedBytes), len(indexHTML))
	}

	// 4. Open REAL Branch B "Gul Library" WKWebView window via REAL React UI "Gul 뷰어에서 열기" for Published (/r/)!
	// Wait until desktop authority has settled (link text === "Gul 뷰어에서 열기" so onClick={navigate} -> openNativeLibrary is wired).
	advanceBC(2 * time.Second)
	eval("Gul", "open Published Reader in Branch B window", `(()=>{
		const link=[...document.querySelectorAll('a[href^="/cockpit/library/view?"]')].find(a=>a.textContent.trim()==='Gul 뷰어에서 열기');
		if(!link)return null;
		link.click();
		return 'opened';
	})()`)
	// Register a message listener in "Gul Library" and wait directly for first-open iframe[sandbox] (zero retry masking!).
	eval("Gul Library", "attach nested probe listener and verify first-open iframe", `(()=>{
		if(!window.__init08NestedHook){
			window.__init08NestedHook=true;
			window.addEventListener('message',ev=>{if(ev.data&&ev.data.type==='init08_nested_ok')window.__init08NestedOK='ok';});
		}
		const iframe=document.querySelector('iframe[sandbox]');
		if(iframe&&(iframe.getAttribute('src')||'').includes('/r/'))return 'open';
		return null;
	})()`)
	verChildOrigin := eval("child frame", "Branch B Published /r/ opaque sandbox origin", "")
	if !strings.HasPrefix(verChildOrigin, "null@http://127.0.0.1:") || !strings.Contains(verChildOrigin, "/r/") {
		t.Fatalf("unexpected Branch B Published child origin %q", verChildOrigin)
	}
	eval("Gul Library", "N1 nested relative iframe hydration", `window.__init08NestedOK==='ok'?'hydrated':null`)

	// 5. Open REAL Branch B "Gul Library" WKWebView window via REAL React UI "Gul 뷰어에서 열기" for Draft (/rd/)!
	advanceBC(2 * time.Second)
	eval("Gul", "Draft Reader navigation", navigate("/cockpit/library/drafts/"+draftID))
	eval("Gul", "open Draft Reader in Branch B window", `(()=>{
		const link=[...document.querySelectorAll('a[href^="/cockpit/library/view?"]')].find(a=>a.textContent.trim()==='Gul 뷰어에서 열기');
		if(!link)return null;
		link.click();
		return 'opened';
	})()`)
	eval("Gul Library", "verify first-open Draft iframe in Branch B window", `(()=>{
		const iframe=document.querySelector('iframe[sandbox]');
		if(iframe&&(iframe.getAttribute('src')||'').includes('/rd/'))return 'open';
		return null;
	})()`)
	draftChildOrigin := ""
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		got := probeLibraryEvaluate("child frame", "")
		if strings.HasPrefix(got, "null@http://127.0.0.1:") && strings.Contains(got, "/rd/") {
			draftChildOrigin = got
			break
		}
		time.Sleep(80 * time.Millisecond)
	}
	if draftChildOrigin == "" {
		t.Fatalf("Branch B Draft /rd/ opaque sandbox origin was not observed (last=%q)", probeLibraryEvaluate("child frame", ""))
	}

	report := init08WailsReport{
		Schema:                  "gul.e33-t1-wails/v1",
		HaeryongBinarySHA256:    init08HaeryongEPIC015Pin,
		RealGulReactUIVerified:  true,
		NativeDialogPickerMode:  "injected_picker_in_wails_wkwebview_real_gul_ui_plus_packaged_release_wails_picker_bootstrap",
		BootstrapNativePicker:   bootObs.Data.NativePickerAvailable,
		BootstrapNativeImport:   bootObs.Data.NativeImport,
		BootstrapNativeSave:     bootObs.Data.NativeSave,
		NativeImportPhase:       "imported",
		NativeImportNestedFound: nestedFound,
		NativeSavePhase:         "saved",
		NativeSaveByteExact:     true,
		VersionEntryURLPrefix:   "/r/",
		VersionOrigin:           "null",
		VersionReady:            true,
		NestedHydrated:          true,
		DraftEntryURLPrefix:     "/rd/",
		DraftOrigin:             "null",
		DraftReady:              true,
		CompanionAbsent:         true,
		AppKitModalClick:        "unverified",
	}
	if outPath := os.Getenv("GUL_E33_WAILS_REPORT_OUT"); outPath != "" {
		raw, _ := json.MarshalIndent(report, "", "  ")
		if err := os.WriteFile(outPath, append(raw, '\n'), 0o600); err != nil {
			t.Fatalf("write wails report: %v", err)
		}
	}
	t.Logf("INIT-08 Real Gul React UI + macOS Wails WKWebView verified on live headless haeryong-epic015 (ver=%s draft=%s, NativeImport=imported, NativeSave=saved byte-exact, Companion absent, appkit_modal_click=unverified)",
		verChildOrigin, draftChildOrigin)
}
