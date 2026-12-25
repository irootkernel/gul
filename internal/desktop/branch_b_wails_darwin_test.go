//go:build darwin && !ios && !server && !release && gul_test_probe

package desktop

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/rootkernel/gul/internal/auth"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	"github.com/rootkernel/gul/internal/delivery/api"
	"github.com/rootkernel/gul/internal/domain"
	"github.com/rootkernel/gul/internal/storage"
)

const branchBK8BinaryPin = "sha256:58cac8de865d04c8fbdd7d115b81adf2d0b80e5384e86c7872aa37a8e9e17c05"

// TestBranchBWKWebViewLiveHaeryong exercises Branch B in a real macOS WKWebView
// against the isolated Gate K10 haeryong binary: same-origin http://127.0.0.1:<port>
// /r/{token}/... and /rd/{token}/... reverse proxy, opaque sandbox origin === "null"
// LibraryViewerChannel v3 handshake with session_proof, and N1 nested relative iframe
// hydration.
func TestBranchBWKWebViewLiveHaeryong(t *testing.T) {
	if os.Getenv("GUL_RUN_NATIVE_WAILS_TEST") != "1" {
		t.Skip("set GUL_RUN_NATIVE_WAILS_TEST=1 on an interactive macOS desktop")
	}
	if os.Getenv("GUL_BRANCH_B_CHILD") == "1" {
		root, err := os.Getwd()
		tmp, tmpErr := filepath.EvalSymlinks("/tmp")
		info, statErr := os.Stat(root)
		if err != nil || tmpErr != nil || statErr != nil || filepath.Dir(root) != tmp ||
			!strings.HasPrefix(filepath.Base(root), "gul-e34t4-wk-") ||
			info.Mode().Perm() != 0o700 || os.Getenv("HOME") != root ||
			os.Getenv("CFFIXED_USER_HOME") != root || os.Getenv("TMPDIR") != root {
			t.Fatal("Branch B WKWebView child requires private /tmp/gul-e34t4-wk-* directory")
		}
		runBranchBWKWebViewLiveHaeryongChild(t, root)
		return
	}

	binPath, err := filepath.Abs(filepath.Join("..", "..", "..", ".producer-packets", "init08-bins", "haeryong-epic012", "haeryong"))
	if err != nil {
		t.Fatal(err)
	}
	binRaw, err := os.ReadFile(binPath)
	if err != nil {
		t.Fatalf("missing Gate K8 haeryong binary at %s: %v", binPath, err)
	}
	if contracts.RawDigest(binRaw) != branchBK8BinaryPin {
		t.Fatalf("Gate K8 haeryong binary pin mismatch: %s", contracts.RawDigest(binRaw))
	}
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

	root, err := os.MkdirTemp("/tmp", "gul-e34t4-wk-")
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
	isolatedExe := filepath.Join(root, "branch-b-wails.test")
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

	cmd := exec.Command(isolatedExe, "-test.run=^TestBranchBWKWebViewLiveHaeryong$", "-test.v", "-test.timeout=85s")
	cmd.Dir = root
	cmd.Env = []string{
		"HOME=" + root,
		"CFFIXED_USER_HOME=" + root,
		"TMPDIR=" + root,
		"PATH=/usr/bin:/bin:/usr/sbin:/sbin",
		"LANG=en_US.UTF-8",
		"GUL_RUN_NATIVE_WAILS_TEST=1",
		"GUL_BRANCH_B_CHILD=1",
		"GUL_K10_HAERYONG_BIN=" + binPath,
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := syscall.Kill(-cmd.Process.Pid, 0); err == nil {
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			t.Error("Branch B WKWebView process group remained after exit")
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
				t.Error("Branch B scratch open files not empty")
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
			t.Fatalf("Branch B WKWebView child failed: %v", err)
		}
	case <-time.After(90 * time.Second):
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		<-done
		t.Fatal("Branch B WKWebView child timed out")
	}
}

func runBranchBWKWebViewLiveHaeryongChild(t *testing.T, root string) {
	t.Helper()
	binary := os.Getenv("GUL_K10_HAERYONG_BIN")
	if binary == "" {
		t.Fatal("missing GUL_K10_HAERYONG_BIN")
	}

	profile := filepath.Join(root, "hprof")
	callerDir := filepath.Join(root, "caller")
	if err := os.MkdirAll(profile, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(callerDir, 0o700); err != nil {
		t.Fatal(err)
	}
	clientDir := filepath.Join(root, "hcli")
	credFile := filepath.Join(root, "hcred.json")

	runCtx, cancelDaemon := context.WithTimeout(t.Context(), 80*time.Second)
	defer cancelDaemon()

	cli := func(stdin string, args ...string) []byte {
		t.Helper()
		cmd := exec.CommandContext(runCtx, binary, args...)
		cmd.Dir = callerDir
		cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + root, "TMPDIR=" + root}
		if stdin != "" {
			cmd.Stdin = strings.NewReader(stdin)
		}
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("haeryong %v failed: %v (%s)", args, err, out)
		}
		return out
	}

	cli("", "init", "--profile", "e34t4", "--data-dir", profile, "--json", "--no-input")

	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	haeryongPort := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()

	daemonLog, err := os.Create(filepath.Join(root, "haeryong-daemon.log"))
	if err != nil {
		t.Fatal(err)
	}
	defer daemonLog.Close()

	daemon := exec.CommandContext(runCtx, binary, "daemon", "run",
		"--port", strconv.Itoa(haeryongPort),
		"--profile", "e34t4",
		"--data-dir", profile,
		"--json", "--no-input")
	daemon.Dir = root
	daemon.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + root, "TMPDIR=" + root}
	daemon.Stdout, daemon.Stderr = daemonLog, daemonLog
	daemon.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := daemon.Start(); err != nil {
		t.Fatal(err)
	}
	daemonDone := make(chan error, 1)
	go func() { daemonDone <- daemon.Wait() }()
	stopDaemon := sync.OnceFunc(func() {
		_ = syscall.Kill(-daemon.Process.Pid, syscall.SIGTERM)
		select {
		case <-daemonDone:
		case <-time.After(3 * time.Second):
			_ = syscall.Kill(-daemon.Process.Pid, syscall.SIGKILL)
			<-daemonDone
		}
	})
	defer stopDaemon()

	socketPath, err := serviceclient.HaeryongSocketPath(profile)
	if err != nil {
		t.Fatal(err)
	}
	for {
		if info, err := os.Lstat(socketPath); err == nil && info.Mode()&os.ModeSocket != 0 {
			break
		}
		select {
		case <-runCtx.Done():
			raw, _ := os.ReadFile(daemonLog.Name())
			t.Fatalf("K10 socket unavailable: %v (%s)", runCtx.Err(), raw)
		case <-time.After(25 * time.Millisecond):
		}
	}

	tool := domain.ToolRegistration{
		ID:      domain.ToolHaeryong,
		Enabled: true,
		Remote:  false,
		Locator: domain.ToolLocator{Kind: domain.LocatorRoot, Path: profile, Profile: "e34t4"},
		Pin:     domain.ToolPin{Kind: domain.PinDigest, Value: contracts.HaeryongSchemaPin},
	}
	reg, err := serviceclient.HaeryongK2Registration(tool)
	if err != nil {
		t.Fatal(err)
	}
	client, err := serviceclient.Connect(runCtx, reg)
	if err != nil {
		t.Fatal(err)
	}
	defer client.CloseIdleConnections()

	const principal = "gul-session:e34t4-branch-b-wk"
	trusted := func(idem string) http.Header {
		h := http.Header{
			"Aquarium-Principal-Ref": {principal},
			"Aquarium-Origin":        {"local"},
			"Aquarium-Client":        {"gul/0.2.0"},
			"Aquarium-Actor":         {"user"},
			"Aquarium-Actor-Via":     {"gul"},
			"Aquarium-Auth-Strength": {"session"},
			"Aquarium-Request-Id":    {uuid.NewString()},
		}
		if idem != "" {
			h.Set("Idempotency-Key", idem)
		}
		return h
	}
	udsCall := func(op string, req serviceclient.Request, out any, okStatuses ...int) {
		t.Helper()
		h := trusted("")
		for k, v := range req.TrustedHeader {
			h[k] = v
		}
		req.TrustedHeader = h
		resp, err := client.Do(runCtx, op, req)
		if err != nil {
			t.Fatalf("%s failed: %v", op, err)
		}
		defer resp.Body.Close()
		raw, err := io.ReadAll(io.LimitReader(resp.Body, serviceclient.MaxControlBytes))
		if err != nil {
			t.Fatal(err)
		}
		matched := false
		for _, code := range okStatuses {
			if resp.StatusCode == code {
				matched = true
				break
			}
		}
		if !matched {
			t.Fatalf("%s HTTP %d: %s", op, resp.StatusCode, raw)
		}
		if out != nil {
			if err := contracts.DecodeHaeryongData(resp.StatusCode, raw, out); err != nil {
				t.Fatalf("%s decode: %v (%s)", op, err, raw)
			}
		}
	}

	// Prepare isolated Gul auth, BrowserBoundary, Router, and Branch B Library HTTP origin.
	privateDir := filepath.Join(root, "auth")
	if err := os.MkdirAll(privateDir, 0o700); err != nil {
		t.Fatal(err)
	}
	store, err := storage.Open(runCtx, filepath.Join(privateDir, "gul.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	accounts := auth.NewService(store.Auth())
	grant, err := accounts.GrantLocalSetup(runCtx)
	if err != nil {
		t.Fatal(err)
	}
	const pw = "branch-b-live-haeryong-password"
	if _, err := accounts.FirstRunSetup(runCtx, grant, []byte(pw)); err != nil {
		t.Fatal(err)
	}
	sessions := auth.NewSessions(store.Auth())

	var (
		boundary      *api.BrowserBoundary
		routes        *router.Router
		libraryURL    string
		doneCh        = make(chan branchBProbeReport, 1)
		renderedCh    = make(chan struct{}, 1)
		secondGrantCh = make(chan string, 1)
		librarySrv    *httptest.Server
		docID, verID  string
		draftID       string
		draftETag     string
	)

	var (
		principalsMu sync.Mutex
		principals   = make(map[string]bool)
	)
	routes = router.New(func(context.Context, domain.ToolID, string, bool) (router.Target, error) {
		return router.Target{
			Registration: tool,
			Service:      client,
			Policies:     router.HaeryongLibraryPolicies(),
			OwnsPrincipal: func(_ context.Context, handle string) (bool, error) {
				principalsMu.Lock()
				defer principalsMu.Unlock()
				return principals[handle], nil
			},
			OpenPrincipal: func(ctx context.Context, op string, in serviceclient.Request, confirm func(*serviceclient.Response) (string, error), publish func(string) error) error {
				resp, err := client.Do(ctx, op, in)
				if err != nil {
					return err
				}
				defer resp.Body.Close()
				h, err := confirm(resp)
				if err != nil {
					return err
				}
				principalsMu.Lock()
				principals[h] = true
				principalsMu.Unlock()
				return publish(h)
			},
			ClosePrincipal: func(_ context.Context, _ string, handle string) error {
				principalsMu.Lock()
				delete(principals, handle)
				principalsMu.Unlock()
				return nil
			},
		}, nil
	})

	var httpsSrv *httptest.Server
	libraryHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if contracts.IsRenderProxyPath(r.URL.EscapedPath()) {
			boundary.LibraryRenderProxy(routes).ServeHTTP(w, r)
			return
		}
		if strings.HasPrefix(r.URL.Path, api.LibraryPrefix) {
			boundary.ProtectLibrary(boundary.LibraryRoutes(routes), false).ServeHTTP(w, r)
			return
		}
		if r.URL.Path == "/branch-b-second-grant" && r.Method == http.MethodPost {
			nextPath := contracts.LibraryViewPath + "?draft_id=" + url.QueryEscape(draftID) + "&page=second.html"
			select {
			case secondGrantCh <- nextPath:
			default:
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.URL.Path == "/branch-b-done" && r.Method == http.MethodPost {
			var report branchBProbeReport
			if err := json.NewDecoder(io.LimitReader(r.Body, 8192)).Decode(&report); err != nil {
				http.Error(w, "bad report", http.StatusBadRequest)
				return
			}
			select {
			case doneCh <- report:
			default:
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.URL.Path == contracts.LibraryViewPath {
			boundary.ProtectLibrary(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				w.Header().Set("Content-Security-Policy",
					"default-src 'self'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self'; connect-src 'self'; object-src 'none'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'; frame-src 'self'")
				_, _ = io.WriteString(w, branchBShellHTML(docID, verID, draftID, draftETag))
			}), true).ServeHTTP(w, r)
			return
		}
		http.NotFound(w, r)
	})
	librarySrv = httptest.NewServer(libraryHandler)
	defer librarySrv.Close()
	libraryURL = librarySrv.URL

	// Pair isolated owner credential so we can configure shell_origins and submit a draft.
	pairOut := cli("", "auth", "connect", "new", "--profile", "e34t4", "--data-dir", profile, "--client-dir", clientDir, "--credential", credFile, "--json", "--no-input")
	var pairEnv struct {
		Data struct {
			PairingID string `json:"pairing_id"`
			Code      string `json:"code"`
			Origin    string `json:"origin"`
			ETag      string `json:"etag"`
		} `json:"data"`
	}
	if err := json.Unmarshal(pairOut, &pairEnv); err != nil {
		t.Fatal(err)
	}
	approveJSON, _ := json.Marshal(map[string]string{
		"code":         pairEnv.Data.Code,
		"origin":       pairEnv.Data.Origin,
		"etag":         pairEnv.Data.ETag,
		"operation_id": uuid.NewString(),
	})
	cli(string(approveJSON), "auth", "approve", pairEnv.Data.PairingID, "--profile", "e34t4", "--data-dir", profile, "--json", "--no-input")
	cli("", "auth", "connect", "--profile", "e34t4", "--data-dir", profile, "--client-dir", clientDir, "--credential", credFile, "--json", "--no-input")

	credRaw, err := os.ReadFile(credFile)
	if err != nil {
		t.Fatal(err)
	}
	var cred struct {
		Endpoint string `json:"endpoint"`
		Token    string `json:"token"`
	}
	if err := json.Unmarshal(credRaw, &cred); err != nil || cred.Endpoint == "" || cred.Token == "" {
		t.Fatalf("invalid haeryong cred: %v (%s)", err, credRaw)
	}

	// Configure K10 shell_origins with our http://127.0.0.1:<libraryPort> Branch B origin.
	var cfg struct {
		Revision int64 `json:"config_revision"`
	}
	udsCall("get-configuration", serviceclient.Request{}, &cfg, http.StatusOK)
	ownerPost := func(path string, payload any) []byte {
		t.Helper()
		raw, _ := json.Marshal(payload)
		req, err := http.NewRequestWithContext(runCtx, http.MethodPost, cred.Endpoint+path, bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+cred.Token)
		req.Header.Set("Origin", cred.Endpoint)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", uuid.NewString())
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		out, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
			t.Fatalf("owner POST %s HTTP %d: %s", path, resp.StatusCode, out)
		}
		return out
	}
	planOut := ownerPost("/api/v1/configuration/plans", map[string]any{
		"scope":                    map[string]string{"kind": "library"},
		"expected_config_revision": cfg.Revision,
		"changes": map[string]any{
			"shell_origins": []map[string]string{{
				"origin":                libraryURL,
				"scope":                 "local",
				"reader_route_template": contracts.LibraryLogicalPrefix + "{document_id}/{version_id}",
			}},
		},
	})
	var plan struct {
		Data struct {
			ID string `json:"plan_id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(planOut, &plan); err != nil || plan.Data.ID == "" {
		t.Fatalf("decode config plan: %v (%s)", err, planOut)
	}
	ownerPost("/api/v1/configuration/plans/"+plan.Data.ID+"/commit", map[string]any{
		"expected_config_revision": cfg.Revision,
		"confirmed":                true,
	})

	// Upload + import multi-file published directory (index.html + nested.html)
	var caps struct {
		Unfiled string `json:"unfiled_project_id"`
	}
	udsCall("library-capabilities", serviceclient.Request{}, &caps, http.StatusOK)
	indexHTML := `<!doctype html><html><head><meta charset="utf-8"><title>Branch B</title></head><body>
<div id="top-marker">branch-b-top</div>
<iframe id="nested-frame" src="nested.html" sandbox="allow-scripts allow-forms allow-popups"></iframe>
<script>
const probeTimer = setInterval(() => {
  const child = document.getElementById("nested-frame");
  if (!child) return;
  const hydrated = child.getAttribute("data-haeryong-hydrated-src") || "";
  const doc = child.getAttribute("srcdoc") || "";
  if (hydrated && doc.includes("nested-branch-b-ok")) {
    clearInterval(probeTimer);
    window.parent.postMessage({
      type: "branch_b_nested_ok",
      origin: window.origin,
      hydrated: hydrated,
      hasMarker: doc.includes("nested-branch-b-ok")
    }, "*");
  }
}, 25);
</script></body></html>`
	nestedHTML := `<!doctype html><html><head><meta charset="utf-8"></head><body><p id="nested">nested-branch-b-ok</p></body></html>`

	upCreate, _ := json.Marshal(map[string]any{
		"purpose":        "result",
		"input_mode":     "directory",
		"selection_name": "branch-b-bundle",
		"target":         map[string]any{"project_id": caps.Unfiled, "document_id": nil},
	})
	var up struct {
		ID string `json:"upload_id"`
	}
	udsCall("post-uploads", serviceclient.Request{
		Body:          io.NopCloser(bytes.NewReader(upCreate)),
		ContentLength: new(int64(len(upCreate))),
		TrustedHeader: http.Header{"Content-Type": {"application/json"}, "Idempotency-Key": {uuid.NewString()}},
	}, &up, http.StatusCreated)
	for name, content := range map[string]string{"index.html": indexHTML, "nested.html": nestedHTML} {
		udsCall("upload-entry-put", serviceclient.Request{
			Params:        map[string]string{"id": up.ID},
			Query:         url.Values{"path": {name}, "kind": {"file"}},
			TrustedHeader: http.Header{"Content-Type": {"application/octet-stream"}},
			Header: http.Header{
				"Haeryong-Upload-Offset":       {"0"},
				"Haeryong-Upload-Chunk-SHA256": {strings.TrimPrefix(contracts.RawDigest([]byte(content)), "sha256:")},
				"Haeryong-Upload-Length":       {strconv.Itoa(len(content))},
				"Haeryong-Upload-Final":        {"true"},
			},
			Body:          io.NopCloser(strings.NewReader(content)),
			ContentLength: new(int64(len(content))),
		}, new(map[string]any), http.StatusOK, http.StatusCreated)
	}
	var upDetail struct {
		Checkpoint json.RawMessage `json:"checkpoint"`
		State      string          `json:"state"`
	}
	udsCall("get-uploads-id", serviceclient.Request{Params: map[string]string{"id": up.ID}}, &upDetail, http.StatusOK)
	var cp struct {
		Generation uint64 `json:"generation"`
		Inventory  string `json:"inventory_sha256"`
		Accepted   string `json:"accepted_bytes"`
		Complete   bool   `json:"complete_input"`
	}
	if err := json.Unmarshal(upDetail.Checkpoint, &cp); err != nil {
		t.Fatal(err)
	}
	cp.Generation++
	cp.Complete = true
	completeBody, _ := json.Marshal(map[string]any{"checkpoint": cp})
	udsCall("post-uploads-id-complete", serviceclient.Request{
		Params:        map[string]string{"id": up.ID},
		Body:          io.NopCloser(bytes.NewReader(completeBody)),
		ContentLength: new(int64(len(completeBody))),
		TrustedHeader: http.Header{"Content-Type": {"application/json"}, "Idempotency-Key": {up.ID}},
	}, new(map[string]any), http.StatusOK, http.StatusAccepted)
	for upDetail.State != "sealed" {
		time.Sleep(25 * time.Millisecond)
		udsCall("get-uploads-id", serviceclient.Request{Params: map[string]string{"id": up.ID}}, &upDetail, http.StatusOK)
	}
	impBody, _ := json.Marshal(map[string]any{
		"upload_id":   up.ID,
		"document_id": nil,
		"metadata":    map[string]any{"document": map[string]string{"title": "Branch B Live Version"}},
	})
	udsCall("post-imports", serviceclient.Request{
		Body:          io.NopCloser(bytes.NewReader(impBody)),
		ContentLength: new(int64(len(impBody))),
		TrustedHeader: http.Header{"Content-Type": {"application/json"}, "Idempotency-Key": {uuid.NewString()}},
	}, new(map[string]any), http.StatusOK, http.StatusCreated, http.StatusAccepted)

	for docID == "" || verID == "" {
		var docs struct {
			Items []struct {
				ID      string `json:"document_id"`
				Version string `json:"latest_version_id"`
			} `json:"items"`
		}
		udsCall("library-documents", serviceclient.Request{}, &docs, http.StatusOK)
		if len(docs.Items) > 0 {
			docID, verID = docs.Items[0].ID, docs.Items[0].Version
			break
		}
		time.Sleep(25 * time.Millisecond)
	}

	// Create a real Draft with index.html + nested.html using the paired owner CLI.
	openOut := cli("", "authoring", "open", "--project", caps.Unfiled, "--operation-id", uuid.NewString(),
		"--profile", "e34t4", "--data-dir", profile, "--client-dir", clientDir, "--credential", credFile, "--json", "--no-input")
	var openEnv struct {
		Data json.RawMessage `json:"data"`
	}
	var openData struct {
		AbsolutePath string `json:"absolute_path"`
	}
	if err := json.Unmarshal(openOut, &openEnv); err != nil || json.Unmarshal(openEnv.Data, &openData) != nil || openData.AbsolutePath == "" {
		t.Fatalf("unexpected authoring open response: %s", openOut)
	}
	openFile := filepath.Join(root, "authoring-open.json")
	if err := os.WriteFile(openFile, openEnv.Data, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(openData.AbsolutePath, "index.html"), []byte(indexHTML), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(openData.AbsolutePath, "nested.html"), []byte(nestedHTML), 0o600); err != nil {
		t.Fatal(err)
	}
	cli("", "authoring", "submit", "--input", openFile, "--name", "Branch B Draft", "--operation-id", uuid.NewString(),
		"--profile", "e34t4", "--data-dir", profile, "--client-dir", clientDir, "--credential", credFile, "--json", "--no-input")

	for draftID == "" {
		var drafts struct {
			Items []struct {
				ID    string `json:"draft_id"`
				State string `json:"state"`
				ETag  string `json:"etag"`
			} `json:"items"`
		}
		udsCall("get-drafts", serviceclient.Request{}, &drafts, http.StatusOK)
		if len(drafts.Items) > 0 && drafts.Items[0].State == "ready" {
			draftID, draftETag = drafts.Items[0].ID, drafts.Items[0].ETag
			break
		}
		time.Sleep(25 * time.Millisecond)
	}

	// Build HTTPS desktop gateway to drive WKWebView -> Grant -> Branch B http://127.0.0.1:<libraryPort>.
	cert := nativeProbeCertificate(t)
	var apiHandler http.Handler
	httpsSrv = httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			_, _ = fmt.Fprintf(w, `<!doctype html><main id="branch-b">Branch B Desktop</main><script>
addEventListener("DOMContentLoaded", async () => {
  const boot = window.__GUL_NATIVE_BOOTSTRAP__;
  const h = {"X-Gul-Request":"1","X-Gul-Desktop":boot.desktopCredential,"Content-Type":"application/json","Connect-Protocol-Version":"1"};
  const login = await fetch("/gul.v2.AuthService/Login", {method:"POST", headers:h, body:JSON.stringify({password:btoa(%q)})});
  const sess = (await login.json()).session;
  h["X-Gul-CSRF"] = sess.csrfToken;
  const grantRes = await fetch("/gul.v2.Library/Grant", {method:"POST", headers:h, body:JSON.stringify({workspace:""})});
  const grant = await grantRes.json();
  await fetch("/https-ready", {method:"POST"});
  window.webkit.messageHandlers.gulLibraryOpen.postMessage({origin: grant.origin, grant: grant.grant, path: %q, revision: 1});
  const nextRes = await fetch("/await-second-grant", {method:"POST"});
  if (nextRes.ok) {
    const {path: nextPath} = await nextRes.json();
    const grant2Res = await fetch("/gul.v2.Library/Grant", {method:"POST", headers:h, body:JSON.stringify({workspace:""})});
    const grant2 = await grant2Res.json();
    window.webkit.messageHandlers.gulLibraryOpen.postMessage({origin: grant2.origin, grant: grant2.grant, path: nextPath, revision: 1});
  }
}, {once:true});
</script>`, pw, contracts.LibraryViewPath+"?draft_id="+url.QueryEscape(draftID)+"&page=index.html")
		case "/await-second-grant":
			select {
			case nextPath := <-secondGrantCh:
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]string{"path": nextPath})
			case <-r.Context().Done():
				return
			}
		case "/https-ready":
			select {
			case renderedCh <- struct{}{}:
			default:
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			apiHandler.ServeHTTP(w, r)
		}
	}))
	httpsOrigin := "https://" + httpsSrv.Listener.Addr().String()
	boundary, err = api.NewBrowserBoundary(accounts, sessions, httpsOrigin)
	if err != nil {
		t.Fatal(err)
	}
	boundary.ConfigureLibrary(libraryURL)
	apiHandler, err = api.NewAuthenticatedRoutes(boundary, api.FeatureHandlers{
		Cockpit:             routes,
		Library:             routes,
		LibraryPrivatePaths: []string{privateDir},
	})
	if err != nil {
		t.Fatal(err)
	}
	desktopCred := boundary.GrantNativeDesktop()
	httpsSrv.Config.ErrorLog = log.New(os.Stderr, "branch-b TLS: ", 0)
	httpsSrv.TLS = &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}
	httpsSrv.StartTLS()
	defer httpsSrv.Close()

	wkCtx, cancelWK := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancelWK()
	wails := WailsHost{
		URL:               httpsSrv.URL,
		CertificateDER:    cert.Certificate[0],
		DesktopCredential: desktopCred,
		LibraryOrigin:     libraryURL,
	}
	shown := make(chan struct{})
	call := nativeInvocation{done: make(chan error, 1), run: func() error {
		return wails.run(wkCtx, nil, 25*time.Second, func() { close(shown) })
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
			t.Error("Branch B Wails window did not close")
		}
	}()

	var gotReport branchBProbeReport
	gotRendered, gotShown, gotDone := false, false, false
	for !gotRendered || !gotShown || !gotDone {
		select {
		case <-renderedCh:
			gotRendered = true
		case <-shown:
			gotShown = true
		case gotReport = <-doneCh:
			gotDone = true
		case err := <-call.done:
			t.Fatalf("Branch B WKWebView exited early: %v", err)
		case <-wkCtx.Done():
			t.Fatalf("Branch B WKWebView timed out (rendered=%t shown=%t done=%t)", gotRendered, gotShown, gotDone)
		}
	}

	t.Logf("Branch B WKWebView live Haeryong K10 report: %+v", gotReport)
	if gotReport.Error != "" {
		rawLog, _ := os.ReadFile(daemonLog.Name())
		t.Logf("Haeryong daemon log:\n%s", rawLog)
	}
	if gotReport.Error != "" || !gotReport.VersionReady || gotReport.VersionOrigin != "null" ||
		!strings.HasPrefix(gotReport.VersionEntryURL, "/r/") ||
		!gotReport.NestedHydrated || gotReport.NestedOrigin != "null" || !gotReport.NestedHasMarker ||
		!gotReport.DraftReady || gotReport.DraftOrigin != "null" ||
		!strings.HasPrefix(gotReport.DraftEntryURL, "/rd/") ||
		!gotReport.VersionClosed || !gotReport.DraftRenewed || !gotReport.DraftClosed {
		t.Fatalf("Branch B WKWebView verification failed: %+v", gotReport)
	}
}

type branchBProbeReport struct {
	Error           string `json:"error,omitempty"`
	VersionEntryURL string `json:"version_entry_url"`
	VersionOrigin   string `json:"version_origin"`
	VersionReady    bool   `json:"version_ready"`
	VersionClosed   bool   `json:"version_closed"`
	NestedHydrated  bool   `json:"nested_hydrated"`
	NestedOrigin    string `json:"nested_origin"`
	NestedHasMarker bool   `json:"nested_has_marker"`
	DraftEntryURL   string `json:"draft_entry_url"`
	DraftOrigin     string `json:"draft_origin"`
	DraftReady      bool   `json:"draft_ready"`
	DraftRenewed    bool   `json:"draft_renewed"`
	DraftClosed     bool   `json:"draft_closed"`
}

func branchBShellHTML(docID, verID, draftID, draftETag string) string {
	return fmt.Sprintf(`<!doctype html><html><head><meta charset="utf-8"><title>Branch B Probe</title></head><body>
<div id="mount"></div>
<script>
let grant = window.__GUL_LIBRARY_BOOTSTRAP__;
delete window.__GUL_LIBRARY_BOOTSTRAP__;
let grantRotated = false;
window.addEventListener("gul-library-grant", ev => {
  if (ev.detail?.grant && ev.detail.grant !== grant) {
    grant = ev.detail.grant;
    grantRotated = true;
  }
});
const docId = %q;
const verId = %q;
const draftId = %q;
const draftEtag = %q;

async function libCall(method, body) {
  const res = await fetch("/gul.v2.Library/" + method, {
    method: "POST",
    headers: {"Content-Type": "application/json", "X-Gul-Library-Grant": grant},
    body: JSON.stringify(body),
  });
  return {status: res.status, json: res.status === 204 ? null : await res.json().catch(() => null)};
}

function runFrame(opened, expectNested) {
  return new Promise((resolve, reject) => {
    const timer = setTimeout(() => reject(new Error("frame timeout for " + opened.entry_url)), 15000);
    const frame = document.createElement("iframe");
    frame.sandbox = "allow-scripts allow-forms allow-popups";
    let loadedOrigin = "";
    let readyOK = false;
    let nestedOK = !expectNested;
    let nestedOrigin = "";
    let nestedHasMarker = false;
    let port1 = null;

    function maybeDone() {
      if (readyOK && nestedOK) {
        clearTimeout(timer);
        window.removeEventListener("message", onMsg);
        port1?.close();
        frame.remove();
        resolve({origin: loadedOrigin, ready: readyOK, nestedHydrated: nestedOK, nestedOrigin, nestedHasMarker});
      }
    }

    function onMsg(event) {
      if (event.source !== frame.contentWindow) return;
      const msg = event.data;
      if (!msg || typeof msg !== "object") return;
      if (msg.type === "branch_b_nested_ok") {
        nestedOrigin = event.origin;
        nestedOK = Boolean(msg.hydrated && msg.hasMarker && event.origin === "null");
        nestedHasMarker = Boolean(msg.hasMarker);
        maybeDone();
        return;
      }
      if (msg.type === "viewer.loaded" && event.origin === "null" &&
          msg.session_id === opened.session_id && msg.session_proof === opened.session_proof) {
        loadedOrigin = event.origin;
        const mc = new MessageChannel();
        port1 = mc.port1;
        const binding = {
          document_id: msg.document_id,
          version_id: msg.version_id,
          page_path: msg.page_path,
          render_instance_id: msg.render_instance_id
        };
        port1.onmessage = ev => {
          if (ev.data?.type === "viewer.ready" && ev.data?.payload?.profile === "html_js_v1") {
            readyOK = true;
            maybeDone();
          }
        };
        frame.contentWindow.postMessage({
          type: "host.connect",
          announcement_id: msg.announcement_id,
          binding,
          parent_origin: location.origin,
          session_id: opened.session_id
        }, "*", [mc.port2]);
      }
    }
    window.addEventListener("message", onMsg);
    frame.src = opened.entry_url;
    document.getElementById("mount").append(frame);
  });
}

addEventListener("load", async () => {
  try {
    const boot = await libCall("ReadBootstrap", {workspace: "", document_id: docId, version_id: verId, page: "index.html"});
    const policyKey = boot.json.policy_key;
    const draftBoot = await libCall("ReadBootstrap", {workspace: "", draft_id: draftId, page: "index.html"});
    const draftPolicyKey = draftBoot.json.policy_key;
    if (!draftPolicyKey) throw new Error("draft ReadBootstrap missing policy_key");

    const verOpen = await libCall("Open", {workspace: "", document_id: docId, version_id: verId, page: "index.html", content_origins_key: policyKey});
    if (verOpen.status !== 201) throw new Error("ver Open " + verOpen.status + " " + JSON.stringify(verOpen.json));
    const verRes = await runFrame(verOpen.json, true);
    const verClose = await libCall("Close", {workspace: "", version_id: verId, session_id: verOpen.json.session_id});

    const draftOpen = await libCall("Open", {workspace: "", draft_id: draftId, if_match: draftEtag, page: "index.html", content_origins_key: draftPolicyKey});
    if (draftOpen.status !== 201) throw new Error("draft Open " + draftOpen.status + " " + JSON.stringify(draftOpen.json));
    const draftRes = await runFrame(draftOpen.json, false);
    const navDone = new Promise((resolve, reject) => {
      const t = setTimeout(() => reject(new Error("same-target grant rotate timeout")), 10000);
      window.addEventListener("gul-library-navigate", ev => {
        clearTimeout(t);
        resolve(ev.detail);
      }, {once: true});
    });
    await fetch("/branch-b-second-grant", {method: "POST"});
    const navDetail = await navDone;
    if (!grantRotated || navDetail?.page !== "second.html") throw new Error("expected grant rotation & nav detail: " + JSON.stringify({grantRotated, navDetail}));
    const draftRenew = await libCall("Renew", {workspace: "", draft_id: draftId, session_id: draftOpen.json.session_id});
    if (draftRenew.status !== 200) throw new Error("draft Renew after second Grant failed: " + draftRenew.status);
    const draftClose = await libCall("Close", {workspace: "", draft_id: draftId, session_id: draftOpen.json.session_id});

    await fetch("/branch-b-done", {
      method: "POST",
      headers: {"Content-Type": "application/json", "X-Gul-Library-Grant": grant},
      body: JSON.stringify({
        version_entry_url: verOpen.json.entry_url,
        version_origin: verRes.origin,
        version_ready: verRes.ready,
        version_closed: verClose.status === 204,
        nested_hydrated: verRes.nestedHydrated,
        nested_origin: verRes.nestedOrigin,
        nested_has_marker: verRes.nestedHasMarker,
        draft_entry_url: draftOpen.json.entry_url,
        draft_origin: draftRes.origin,
        draft_ready: draftRes.ready,
        draft_renewed: draftRenew.status === 200,
        draft_closed: draftClose.status === 204
      })
    });
  } catch (err) {
    await fetch("/branch-b-done", {
      method: "POST",
      headers: {"Content-Type": "application/json", "X-Gul-Library-Grant": grant},
      body: JSON.stringify({error: String(err)})
    });
  }
}, {once: true});
</script></body></html>`, docID, verID, draftID, draftETag)
}
