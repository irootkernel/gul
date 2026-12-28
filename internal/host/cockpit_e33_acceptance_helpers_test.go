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
	"net/http/httptest"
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
	rpc "github.com/rootkernel/gul/api/generated/go/gul/v2/gulv2connect"
	"github.com/rootkernel/gul/internal/auth"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	configstore "github.com/rootkernel/gul/internal/config"
	"github.com/rootkernel/gul/internal/delivery/api"
	"github.com/rootkernel/gul/internal/domain"
)

const (
	e33AcceptanceEnv               = "GUL_E33_INIT08_ACCEPTANCE"
	e33EvidenceOutEnv              = "GUL_E33_EVIDENCE_OUT"
	e33SorageBinEnv                = "GUL_E33_SORAGE_BIN"
	e33SoragePrevBinEnv            = "GUL_E33_SORAGE_PREV_BIN"
	e33SorageV016BinEnv            = "GUL_E33_SORAGE_V016_BIN"
	e33HaeryongBinEnv              = "GUL_E33_HAERYONG_BIN"
	e33HaeryongK10BinEnv           = "GUL_E33_HAERYONG_K10_BIN"
	e33SorageEPIC027Pin            = "sha256:5fed19c57521981c99f76af827336b91c1b01647ed4445dc51512804378e711e"
	e33SorageEPIC027OpenAPIDigest  = "sha256:1ff2e45ea03e3cd4fd45b25ff4851ca971905fad74c7dc6d1bd56f8a7ff88b3a"
	e33SorageEPIC027ManifestDigest = "sha256:5644910baa010837319ebb32a2a210182fa54da79a061eba766bc9e99dbe7d27"
	e33SorageEPIC028Pin            = "sha256:285f951cc7518d8f1f98a668c5658d78b8e061ec739c0353ea8cc6ef7e1b87d4"
	e33SorageV016Pin               = "sha256:31e2a3ec197b03ce4c3f99779cd271c7482d78e1e0da3169d3ffc074b595b228"
	e33HaeryongEPIC015Pin          = "sha256:d3fa9887ba419d8ba49bfc9bb07d060e7526e65c6a3f21a80bb2dc5902ad0adf"
	e33HaeryongK10Pin              = "sha256:e4033111ca409d13f8b9d29336ba590a24a3dc4e7393ac1b105b4d1175111209"
	e33HaeryongK10Schema           = "sha256:ad0b1d769f2dbaa7bf6cb4ef92101a61f438ae9aef4d634b5ab824c7f9328b91"
	e33LoaderJSSHA256              = "sha256:d310fd58b634eb69cff6bde91f21d364b18e3c0cd6932a8f304c9e0b2bc7f955"
	e33E32ReleaseCommit            = "5624be704d4825805fc2e13de70053041b1e7a0c"
	e33E32ReleaseAppSHA            = "sha256:c32a0c7a23b9386f3629fb960082cdc106345b2da7aaf02dacaef7a54ba3d610"
	e33E32ReleaseManSHA            = "sha256:4545849511a5d1f39b6e27642d6fb713d8c4d0c78eb341f0c9de1b7a6d9f0092"
)

type e33Bins struct {
	SorageEPIC027   string
	SorageEPIC028   string
	SorageV016      string
	HaeryongEPIC015 string
	HaeryongK10     string
}

func resolveE33Bins(t *testing.T) e33Bins {
	t.Helper()
	return e33Bins{
		SorageEPIC027:   resolveE32ProducerBin(t, e33SorageBinEnv, filepath.Join("init08-bins", "sorage-epic027", "sorage"), e33SorageEPIC027Pin),
		SorageEPIC028:   resolveE32ProducerBin(t, e33SoragePrevBinEnv, filepath.Join("init07-bins", "sorage-epic028", "sorage"), e33SorageEPIC028Pin),
		SorageV016:      resolveE32ProducerBin(t, e33SorageV016BinEnv, filepath.Join("init06-bins", "sorage-v0.1.6", "sorage"), e33SorageV016Pin),
		HaeryongEPIC015: resolveE32ProducerBin(t, e33HaeryongBinEnv, filepath.Join("init08-bins", "haeryong-epic015", "haeryong"), e33HaeryongEPIC015Pin),
		HaeryongK10:     resolveE32ProducerBin(t, e33HaeryongK10BinEnv, filepath.Join("k10-haeryong-epic018", "haeryong"), e33HaeryongK10Pin),
	}
}

type e33ProtectedBaseline struct {
	realHome string
	items    []struct {
		label string
		path  string
		snap  e30TreeSnapshot
	}
}

func captureE33Protected(t *testing.T) e33ProtectedBaseline {
	t.Helper()
	realHome := e30RealHomeDir(t)
	targets := []struct{ label, path string }{
		{"dolgorae", filepath.Join(realHome, ".dolgorae")},
		{"sorage", filepath.Join(realHome, ".sorage")},
		{"haepari", filepath.Join(realHome, ".haepari")},
		{"gul_app_support", filepath.Join(realHome, "Library", "Application Support", "Gul")},
		{"haeryong_origin_state", filepath.Join(realHome, "Library", "Application Support", "Haeryong", "origin-state")},
		{"haeryong_clients", filepath.Join(realHome, "Library", "Application Support", "Haeryong", "clients")},
		{"applications_gul_app", "/Applications/Gul.app"},
	}
	// Also snapshot ../.producer-packets/init08-bins/gul-e32-release if present.
	dir, err := os.Getwd()
	if err == nil {
		for range 8 {
			cand := filepath.Join(dir, ".producer-packets", "init08-bins", "gul-e32-release")
			if st, serr := os.Stat(cand); serr == nil && st.IsDir() {
				targets = append(targets, struct{ label, path string }{"gul_e32_release_packet", cand})
				break
			}
			parent := filepath.Dir(dir)
			if parent == dir {
				break
			}
			dir = parent
		}
	}
	base := e33ProtectedBaseline{realHome: realHome}
	for _, pt := range targets {
		base.items = append(base.items, struct {
			label string
			path  string
			snap  e30TreeSnapshot
		}{label: pt.label, path: pt.path, snap: e30SnapshotTree(t, pt.label, pt.path)})
	}
	return base
}

func (b e33ProtectedBaseline) verify(t *testing.T) (bool, []string, []string) {
	t.Helper()
	var violations []string
	var tolerated []string
	isSQLiteOrRuntimeTick := func(label, k string) bool {
		if e31IsSQLiteRuntimeFile(k) || strings.HasSuffix(k, "/db") || k == "db" {
			return true
		}
		if label == "haepari" {
			// Active system Haepari controller outside Gul (D52) may tick its own runtime SQLite/WAL/heartbeat files,
			// never adding/deleting arbitrary user artifacts.
			base := filepath.Base(k)
			return strings.HasSuffix(base, ".db") || strings.HasSuffix(base, "-wal") || strings.HasSuffix(base, "-shm") || strings.HasSuffix(base, ".sqlite")
		}
		return false
	}
	for _, item := range b.items {
		after := e30SnapshotTree(t, item.label, item.path)
		if reflect.DeepEqual(item.snap, after) {
			continue
		}
		if item.snap.Exists != after.Exists {
			violations = append(violations, fmt.Sprintf("protected tree %s existence changed (%t -> %t)", item.label, item.snap.Exists, after.Exists))
			continue
		}
		// Symmetric diff across BOTH before.Entries and after.Entries so additions, modifications, AND deletions are all checked.
		var unexpected []string
		var allowedTicks []string
		for k, av := range after.Entries {
			bv, ok := item.snap.Entries[k]
			if ok && bv == av {
				continue
			}
			if (item.label == "sorage" || item.label == "haepari") && ok && isSQLiteOrRuntimeTick(item.label, k) {
				allowedTicks = append(allowedTicks, k)
				continue
			}
			if !ok {
				unexpected = append(unexpected, "added:"+k)
			} else {
				unexpected = append(unexpected, "modified:"+k)
			}
		}
		for k := range item.snap.Entries {
			if _, ok := after.Entries[k]; !ok {
				unexpected = append(unexpected, "deleted:"+k)
			}
		}
		sort.Strings(unexpected)
		sort.Strings(allowedTicks)
		if len(unexpected) > 0 {
			violations = append(violations, fmt.Sprintf("protected tree %s mutated (%s)", item.label, strings.Join(unexpected, ",")))
			continue
		}
		if len(allowedTicks) > 0 {
			tolerated = append(tolerated, fmt.Sprintf("%s:sqlite_runtime_ticks=%d", item.label, len(allowedTicks)))
		}
	}
	return len(violations) == 0, violations, tolerated
}

func e33ReadSorageDaemonRecord(t *testing.T, sorageHome string) serviceclient.SorageDaemonRecord {
	t.Helper()
	raw, err := os.ReadFile(serviceclient.SorageDaemonRecordPath(sorageHome))
	if err != nil {
		t.Fatalf("read sorage daemon.json: %v", err)
	}
	var rec serviceclient.SorageDaemonRecord
	if err := json.Unmarshal(raw, &rec); err != nil {
		t.Fatalf("decode sorage daemon.json: %v", err)
	}
	return rec
}

type e33RenderTCPCall struct {
	Method string
	Path   string
	Header http.Header
}

type e33RenderTCPAuditProxy struct {
	server *httptest.Server
	mu     sync.Mutex
	calls  []e33RenderTCPCall
}

func e33StartRenderTCPAuditProxy(t *testing.T, targetOrigin string) *e33RenderTCPAuditProxy {
	t.Helper()
	u, err := url.Parse(targetOrigin)
	if err != nil {
		t.Fatalf("parse render target %q: %v", targetOrigin, err)
	}
	rp := httputil.NewSingleHostReverseProxy(u)
	origDirector := rp.Director
	rp.Director = func(req *http.Request) {
		origDirector(req)
		req.Host = u.Host
	}
	p := &e33RenderTCPAuditProxy{}
	p.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		p.calls = append(p.calls, e33RenderTCPCall{
			Method: r.Method,
			Path:   r.URL.Path,
			Header: r.Header.Clone(),
		})
		p.mu.Unlock()
		rp.ServeHTTP(w, r)
	}))
	t.Cleanup(p.server.Close)
	return p
}

func (p *e33RenderTCPAuditProxy) URL() string { return p.server.URL }

func (p *e33RenderTCPAuditProxy) snapshot() []e33RenderTCPCall {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]e33RenderTCPCall, len(p.calls))
	copy(out, p.calls)
	return out
}

func (p *e33RenderTCPAuditProxy) stop() {
	if p != nil && p.server != nil {
		p.server.Close()
	}
}

// e33StartRewritingUDSProxy starts a UDS auditing proxy like e32StartUDSAuditProxy
// and rewrites describe content_origins from realOrigin -> auditOrigin so every
// Gul LibraryRenderProxy request (/r/, /rd/, /__haeryong/loader.js) is audited.
func e33StartRewritingUDSProxy(t *testing.T, listenSock, targetSock, realOrigin, auditOrigin string) *e32UDSAuditProxy {
	t.Helper()
	_ = os.Remove(listenSock)
	if err := os.MkdirAll(filepath.Dir(listenSock), 0o700); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("unix", listenSock)
	if err != nil {
		t.Fatalf("listen rewriting UDS proxy %s: %v", listenSock, err)
	}
	if err := os.Chmod(listenSock, 0o600); err != nil {
		_ = ln.Close()
		t.Fatal(err)
	}
	tr := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, "unix", targetSock)
		},
	}
	p := &e32UDSAuditProxy{}
	rp := &httputil.ReverseProxy{
		Director: func(req *http.Request) {
			req.URL.Scheme = "http"
			req.URL.Host = "localhost"
		},
		Transport: tr,
		ModifyResponse: func(resp *http.Response) error {
			if realOrigin == "" || auditOrigin == "" || resp.Request == nil || resp.Request.URL.Path != "/aquarium/v1/describe" {
				return nil
			}
			raw, err := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if err != nil {
				return err
			}
			rewritten := bytes.ReplaceAll(raw, []byte(realOrigin), []byte(auditOrigin))
			resp.Body = io.NopCloser(bytes.NewReader(rewritten))
			resp.ContentLength = int64(len(rewritten))
			resp.Header.Set("Content-Length", strconv.Itoa(len(rewritten)))
			return nil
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
	p.stop = sync.OnceFunc(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		_ = srv.Shutdown(ctx)
		cancel()
		tr.CloseIdleConnections()
		_ = ln.Close()
		_ = os.Remove(listenSock)
	})
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(p.stop)
	return p
}

func e33SQLiteQuery(t *testing.T, dbPath, sql string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/bin/sqlite3", dbPath, sql)
	cmd.Env = []string{"PATH=/usr/bin:/bin"}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("sqlite3 %q on %s failed: %v\n%s", sql, dbPath, err, out)
	}
	return strings.TrimSpace(string(out))
}

type e33AssembledHost struct {
	host        *Host
	root        string
	logDir      string
	tailnetHost string
	subject     string
	desktop     platformBrowser
	local       platformBrowser
	remote      platformBrowser
	bc          *advancingClock
}

func startE33AssembledHost(t *testing.T, root string, picker k2SmokePicker) *e33AssembledHost {
	t.Helper()
	port := freeLoopbackPort(t)
	dataDir := filepath.Join(root, "gul-data")
	logDir := filepath.Join(root, "gul-logs")
	wsRoot := filepath.Join(root, "ws")
	for _, dir := range []string{dataDir, logDir, wsRoot} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	tailnetHost := fmt.Sprintf("gul.tail123.ts.net:%d", port)
	serveJSON := []byte(fmt.Sprintf(
		`{"TCP":{"%d":{"HTTPS":true}},"Web":{"%s":{"Handlers":{"/":{"Proxy":"https+insecure://127.0.0.1:%d"}}}},"AllowFunnel":{"%s":false}}`,
		port, tailnetHost, port, tailnetHost,
	))
	bc := &advancingClock{}
	dolgEnabled := false
	dolgAuto := false
	c := Config{
		Port:                port,
		LibraryPort:         -1, // Ephemeral Branch B local loopback listener
		DataDirectory:       dataDir,
		LogDirectory:        logDir,
		WorkspaceRoots:      []string{wsRoot},
		TailnetHost:         tailnetHost,
		ServeInspector:      &fixtureServe{status: serveJSON, source: true},
		BoundaryClock:       bc.Now,
		LibraryImportPicker: picker,
		LibrarySavePicker:   picker,
		SettingsEffective: configstore.Record{
			Schema:            configstore.Schema,
			Revision:          1,
			Port:              port,
			TailnetHost:       tailnetHost,
			WorkspaceRoots:    []string{wsRoot},
			DolgoraeEnabled:   &dolgEnabled,
			DolgoraeAutoStart: &dolgAuto,
			SetupComplete:     true,
		},
	}
	c.SettingsInitial = &c.SettingsEffective
	h := started(t, c)
	grant, err := h.Boundary.Accounts.GrantLocalSetup(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	subject, err := h.Boundary.Accounts.FirstRunSetup(t.Context(), grant, []byte(platformPassword))
	if err != nil {
		t.Fatal(err)
	}
	issue := func() auth.Credentials {
		s, err := h.Boundary.Sessions.Issue(t.Context(), subject)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	direct := client(t, h)
	directCopy := *direct
	directCopy.Timeout = 20 * time.Second
	origin := h.Origin()
	local := platformBrowser{base: origin, origin: origin, client: &directCopy, session: issue(), boundaryClock: bc}
	desktop := local
	view, err := Attach(t.Context(), dataDir)
	if err != nil {
		t.Fatal(err)
	}
	desktop.desktop = view.DesktopCredential
	remote := e30NewRemoteBrowser(t, h, tailnetHost, issue())
	remote.boundaryClock = bc
	return &e33AssembledHost{
		host:        h,
		root:        root,
		logDir:      logDir,
		tailnetHost: tailnetHost,
		subject:     subject,
		desktop:     desktop,
		local:       local,
		remote:      remote,
		bc:          bc,
	}
}

func (eh *e33AssembledHost) saveTool(t *testing.T, reg domain.ToolRegistration) {
	t.Helper()
	store := eh.host.cockpitTools.store
	current, err := store.Get()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Update(current.Revision, func(record *configstore.Record) error {
		if record.Tools == nil {
			record.Tools = make(map[domain.ToolID]domain.ToolRegistration)
		}
		record.Tools[reg.ID] = reg
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	eh.host.InvalidateCockpitRegistration(reg.ID)
}

func e33StartHaeryongDaemon(t *testing.T, bin, root, dataDir, profile, logName string, port int) (pid int, stop func()) {
	t.Helper()
	logPath := filepath.Join(root, logName)
	logFile, err := os.Create(logPath)
	if err != nil {
		t.Fatal(err)
	}
	hrEnv := []string{
		"PATH=/usr/bin:/bin",
		"HOME=" + filepath.Join(root, "hr-home"),
		"CFFIXED_USER_HOME=" + filepath.Join(root, "hr-home"),
		"TMPDIR=" + root,
		"XDG_CONFIG_HOME=" + filepath.Join(root, "hr-home", "xdg-cfg"),
		"XDG_DATA_HOME=" + filepath.Join(root, "hr-home", "xdg-data"),
		"XDG_CACHE_HOME=" + filepath.Join(root, "hr-home", "xdg-cache"),
	}
	if err := os.MkdirAll(filepath.Join(root, "hr-home"), 0o700); err != nil {
		_ = logFile.Close()
		t.Fatal(err)
	}
	cmd := exec.Command(bin, "daemon", "run",
		"--port", strconv.Itoa(port),
		"--profile", profile,
		"--data-dir", dataDir,
		"--json", "--no-input")
	cmd.Dir = root
	cmd.Env = hrEnv
	cmd.Stdout, cmd.Stderr = logFile, logFile
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		_ = logFile.Close()
		t.Fatalf("start %s: %v", filepath.Base(bin), err)
	}
	_ = logFile.Close()
	pid = cmd.Process.Pid
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	var stopped atomic.Bool
	stop = func() {
		if stopped.Swap(true) {
			return
		}
		_ = syscall.Kill(-pid, syscall.SIGTERM)
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			_ = syscall.Kill(-pid, syscall.SIGKILL)
			<-done
		}
	}
	t.Cleanup(stop)
	sock, err := serviceclient.HaeryongSocketPath(dataDir)
	if err != nil {
		stop()
		t.Fatal(err)
	}
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if info, serr := os.Lstat(sock); serr == nil && info.Mode()&os.ModeSocket != 0 {
			if conn, derr := (&net.Dialer{Timeout: 250 * time.Millisecond}).Dial("unix", sock); derr == nil {
				_ = conn.Close()
				return pid, stop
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
	return 0, stop
}

func e33RunCmd(t *testing.T, cwd string, env []string, stdin string, bin string, args ...string) (int, []byte) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = cwd
	cmd.Env = env
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	out, err := cmd.CombinedOutput()
	if err == nil {
		return 0, out
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode(), out
	}
	t.Fatalf("exec %s %v failed: %v", bin, args, err)
	return -1, out
}

func e33StopSorageDaemon(t *testing.T, bin, cwd, sorageHome string, env []string) {
	t.Helper()
	tokenPath := filepath.Join(sorageHome, "state", "api-token")
	_ = os.Chmod(tokenPath, 0o600)
	var pid int
	if raw, err := os.ReadFile(serviceclient.SorageDaemonRecordPath(sorageHome)); err == nil {
		var rec serviceclient.SorageDaemonRecord
		if json.Unmarshal(raw, &rec) == nil {
			pid = rec.PID
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	cmd := exec.CommandContext(ctx, bin, "daemon", "stop", "--json")
	cmd.Dir = cwd
	cmd.Env = env
	_, _ = cmd.CombinedOutput()
	cancel()
	if pid > 1 {
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			if syscall.Kill(pid, 0) != nil {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		_ = syscall.Kill(pid, syscall.SIGKILL)
		deadline = time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			if syscall.Kill(pid, 0) != nil {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
}

func e33WriteProxyDaemonRecord(t *testing.T, sorageHome, proxyRunDir, proxySock string) {
	t.Helper()
	rawDaemon, err := os.ReadFile(serviceclient.SorageDaemonRecordPath(sorageHome))
	if err != nil {
		t.Fatal(err)
	}
	var rec map[string]any
	if err := json.Unmarshal(rawDaemon, &rec); err != nil {
		t.Fatal(err)
	}
	rec["socketPath"] = proxySock
	out, _ := json.Marshal(rec)
	if err := os.WriteFile(filepath.Join(proxyRunDir, "daemon.json"), out, 0o600); err != nil {
		t.Fatal(err)
	}
}

type e33CandidateBootstrapResult struct {
	AppPath               string         `json:"app_path"`
	ExecutableSHA256      string         `json:"executable_sha256"`
	PackageManifestSHA256 string         `json:"package_manifest_sha256"`
	PackageSourceDirty    bool           `json:"package_source_dirty"`
	CLISmokeVerified      bool           `json:"cli_smoke_verified"`
	DesktopBootstrap      map[string]any `json:"desktop_bootstrap"`
	NonDesktopBootstrap   map[string]any `json:"non_desktop_bootstrap"`
	ServeBootstrap        map[string]any `json:"serve_bootstrap"`
	DiagnoseSamples       map[string]any `json:"diagnose_samples"`
	CleanupResidue        map[string]int `json:"cleanup_residue"`
}

// verifyE33PackagedCandidateApp packages an isolated `-tags release` Gul Candidate.app
// in /tmp, runs verify-cli-smoke.py --verify-release, exercises `gul diagnose --json`
// 5-state separation (Overhaul §3.2 S1), verifies desktop-mode WailsLibraryPicker
// bootstrap (`native_picker_available=true, native_import=true, native_save=true`
// on Desktop ingress vs `false/false/false` on non-desktop ingress and `gul serve`),
// and asserts lsof +D 0/0/0 cleanup (F-03).
func verifyE33PackagedCandidateApp(t *testing.T, root, haeryongProxyRoot string) e33CandidateBootstrapResult {
	t.Helper()
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	pkgOut := filepath.Join(root, "cand-pkg")
	{
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
		cmd := exec.CommandContext(ctx, "bash", filepath.Join(repoRoot, "scripts", "package-app.sh"), pkgOut, "candidate")
		cmd.Dir = repoRoot
		out, err := cmd.CombinedOutput()
		cancel()
		if err != nil {
			t.Fatalf("package Gul Candidate.app failed: %v\n%s", err, out)
		}
	}
	appPath := filepath.Join(pkgOut, "Gul Candidate.app")
	exePath := filepath.Join(appPath, "Contents", "MacOS", "gul")
	manifestPath := filepath.Join(pkgOut, "package-manifest.json")
	exeSHA, err := sha256File(exePath)
	if err != nil {
		t.Fatal(err)
	}
	manifestBytes, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	var pkgMan struct {
		Source struct {
			Dirty bool `json:"dirty"`
		} `json:"source"`
	}
	if err := json.Unmarshal(manifestBytes, &pkgMan); err != nil {
		t.Fatalf("parse package-manifest.json: %v", err)
	}

	// Run scripts/verify-cli-smoke.py --verify-release against the packaged candidate.
	{
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
		cmd := exec.CommandContext(ctx, "python3", "-B", filepath.Join(repoRoot, "scripts", "verify-cli-smoke.py"),
			"--binary", exePath, "--manifest", manifestPath, "--verify-release")
		cmd.Dir = repoRoot
		out, err := cmd.CombinedOutput()
		cancel()
		if err != nil {
			t.Fatalf("verify-cli-smoke.py --verify-release failed: %v\n%s", err, out)
		}
	}

	// Helper to launch packaged binary in either desktop mode (default) or `serve` mode,
	// attach via host.Attach, complete FirstRunSetup + Login, register haeryong-epic015,
	// query LibraryPanel/GetBootstrap with and without X-Gul-Desktop, then stop cleanly.
	exercisePackagedMode := func(mode string) (desktopBoot, nonDesktopBoot map[string]any, diagSamples map[string]any, residue map[string]int) {
		t.Helper()
		subRoot := filepath.Join(root, "cand-"+mode)
		homeDir := filepath.Join(subRoot, "h")
		dataDir := filepath.Join(subRoot, "d")
		tmpDir := filepath.Join(subRoot, "t")
		for _, dir := range []string{homeDir, dataDir, tmpDir} {
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatal(err)
			}
		}
		env := []string{
			"PATH=/usr/bin:/bin:/usr/sbin:/sbin",
			"HOME=" + homeDir,
			"CFFIXED_USER_HOME=" + homeDir,
			"TMPDIR=" + tmpDir,
			"LANG=en_US.UTF-8",
		}
		runDiag := func(extra ...string) (int, map[string]any) {
			args := append([]string{"diagnose", "--json", "--data-directory", dataDir}, extra...)
			ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, exePath, args...)
			cmd.Dir = subRoot
			cmd.Env = env
			var stdout, stderr bytes.Buffer
			cmd.Stdout = &stdout
			cmd.Stderr = &stderr
			err := cmd.Run()
			code := 0
			if err != nil {
				var exitErr *exec.ExitError
				if errors.As(err, &exitErr) {
					code = exitErr.ExitCode()
				} else {
					t.Fatalf("run diagnose %v: %v (stderr=%s)", args, err, stderr.String())
				}
			}
			var doc map[string]any
			if decErr := json.Unmarshal(stdout.Bytes(), &doc); decErr != nil {
				t.Fatalf("parse diagnose %v (code=%d): %v\nstdout=%s\nstderr=%s", args, code, decErr, stdout.String(), stderr.String())
			}
			return code, doc
		}
		var codeNotRun int
		var docNotRun map[string]any
		if mode == "serve" {
			codeNotRun, docNotRun = runDiag()
			if codeNotRun == 0 || docNotRun["ok"] != false {
				t.Fatalf("expected not_running diagnose exit!=0, got %d %v", codeNotRun, docNotRun)
			}
		}

		port := freeLoopbackPort(t)
		libPort := freeLoopbackPort(t)
		var args []string
		if mode == "serve" {
			args = []string{"serve", "--data-directory", dataDir, "--port", strconv.Itoa(port), "--library-port", strconv.Itoa(libPort)}
		} else {
			// Desktop mode: cmd/gul/main_darwin.go wires WailsLibraryPicker ONLY when mode == "desktop".
			args = []string{"--data-directory", dataDir, "--port", strconv.Itoa(port), "--library-port", strconv.Itoa(libPort)}
		}
		proc := exec.Command(exePath, args...)
		proc.Dir = subRoot
		proc.Env = env
		proc.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		logFile, err := os.Create(filepath.Join(subRoot, "gul-"+mode+".log"))
		if err != nil {
			t.Fatal(err)
		}
		proc.Stdout, proc.Stderr = logFile, logFile
		if err := proc.Start(); err != nil {
			_ = logFile.Close()
			t.Fatalf("start packaged %s: %v", mode, err)
		}
		_ = logFile.Close()
		pgid := proc.Process.Pid
		done := make(chan error, 1)
		go func() { done <- proc.Wait() }()
		stopProc := sync.OnceFunc(func() {
			_ = syscall.Kill(-pgid, syscall.SIGTERM)
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				_ = syscall.Kill(-pgid, syscall.SIGKILL)
				<-done
			}
		})
		defer stopProc()

		var view Attachment
		deadline := time.Now().Add(25 * time.Second)
		for time.Now().Before(deadline) {
			v, err := Attach(t.Context(), dataDir)
			if err == nil && v.DesktopCredential != "" && v.Origin != "" {
				view = v
				break
			}
			select {
			case err := <-done:
				rawLog, _ := os.ReadFile(filepath.Join(subRoot, "gul-"+mode+".log"))
				t.Fatalf("packaged %s exited early: %v\n%s", mode, err, rawLog)
			default:
			}
			time.Sleep(100 * time.Millisecond)
		}
		if view.DesktopCredential == "" {
			rawLog, _ := os.ReadFile(filepath.Join(subRoot, "gul-"+mode+".log"))
			t.Fatalf("packaged %s did not become attachable within 25s:\n%s", mode, rawLog)
		}

		cli := newAttachedTLSClient(t, view.CertificateDER)
		post := func(path string, payload any, hdrs map[string]string, cookies []*http.Cookie) (*http.Response, []byte) {
			raw, _ := json.Marshal(payload)
			req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, view.Origin+path, bytes.NewReader(raw))
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Connect-Protocol-Version", "1")
			req.Header.Set("Origin", view.Origin)
			req.Header.Set("X-Gul-Request", "1")
			req.Header.Set("Sec-Fetch-Site", "same-origin")
			req.Header.Set("Sec-Fetch-Mode", "cors")
			req.Header.Set("Sec-Fetch-Dest", "empty")
			for k, v := range hdrs {
				req.Header.Set(k, v)
			}
			for _, c := range cookies {
				req.AddCookie(c)
			}
			resp, err := cli.Do(req)
			if err != nil {
				t.Fatalf("packaged %s POST %s: %v", mode, path, err)
			}
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
			_ = resp.Body.Close()
			return resp, body
		}

		if r, b := post(rpc.AuthServiceFirstRunSetupProcedure, &pb.FirstRunSetupRequest{Password: []byte(platformPassword)},
			map[string]string{"X-Gul-Setup": view.SetupCredential}, nil); r.StatusCode != http.StatusOK {
			t.Fatalf("packaged %s FirstRunSetup HTTP %d: %s", mode, r.StatusCode, b)
		}
		loginResp, loginBody := post(rpc.AuthServiceLoginProcedure, &pb.LoginRequest{Password: []byte(platformPassword)}, nil, nil)
		if loginResp.StatusCode != http.StatusOK {
			t.Fatalf("packaged %s Login HTTP %d: %s", mode, loginResp.StatusCode, loginBody)
		}
		var loginDoc struct {
			Session struct {
				CSRFToken string `json:"csrfToken"`
			} `json:"session"`
		}
		if err := json.Unmarshal(loginBody, &loginDoc); err != nil || loginDoc.Session.CSRFToken == "" {
			t.Fatalf("packaged %s Login decode: %s", mode, loginBody)
		}
		cookies := loginResp.Cookies()
		desktopHdrs := map[string]string{"X-Gul-CSRF": loginDoc.Session.CSRFToken, "X-Gul-Desktop": view.DesktopCredential}
		localHdrs := map[string]string{"X-Gul-CSRF": loginDoc.Session.CSRFToken}

		// Register live haeryong-epic015 in packaged Candidate.app.
		listToolsResp, listToolsBody := post(rpc.SettingsServiceListToolsProcedure, &pb.ListToolsRequest{}, desktopHdrs, cookies)
		if listToolsResp.StatusCode != http.StatusOK {
			t.Fatalf("packaged %s ListTools HTTP %d: %s", mode, listToolsResp.StatusCode, listToolsBody)
		}
		var listDoc struct {
			Revision string `json:"revision"`
		}
		_ = json.Unmarshal(listToolsBody, &listDoc)
		rev, _ := strconv.ParseUint(listDoc.Revision, 10, 64)
		saveResp, saveBody := post(rpc.SettingsServiceSaveToolProcedure, &pb.SaveToolRequest{
			ExpectedRevision: rev,
			Registration: &pb.ToolRegistration{
				ToolId:  string(domain.ToolHaeryong),
				Enabled: true,
				Remote:  true,
				Locator: &pb.ToolLocator{Kind: string(domain.LocatorRoot), Path: haeryongProxyRoot, Profile: "e33"},
				Pin:     &pb.ToolIdentityPin{Kind: string(domain.PinDigest), Value: contracts.HaeryongSchemaPin},
			},
		}, desktopHdrs, cookies)
		if saveResp.StatusCode != http.StatusOK {
			t.Fatalf("packaged %s SaveTool haeryong HTTP %d: %s", mode, saveResp.StatusCode, saveBody)
		}

		// Query LibraryPanel/GetBootstrap with DesktopCredential vs non-desktop Local (omitting X-Gul-Desktop -> 403 DENIED).
		dResp, dBody := post(api.LibraryPanelPrefix+"GetBootstrap", map[string]any{"workspace": ""}, desktopHdrs, cookies)
		if dResp.StatusCode != http.StatusOK {
			t.Fatalf("packaged %s Desktop GetBootstrap HTTP %d: %s", mode, dResp.StatusCode, dBody)
		}
		if err := json.Unmarshal(dBody, &desktopBoot); err != nil {
			t.Fatalf("packaged %s Desktop GetBootstrap decode: %s", mode, dBody)
		}
		time.Sleep(600 * time.Millisecond)
		nResp, nBody := post(api.LibraryPanelPrefix+"GetBootstrap", map[string]any{"workspace": ""}, localHdrs, cookies)
		if nResp.StatusCode != http.StatusForbidden {
			t.Fatalf("packaged %s NonDesktop Local GetBootstrap expected HTTP 403 DENIED, got %d: %s", mode, nResp.StatusCode, nBody)
		}
		nonDesktopBoot = map[string]any{"status": nResp.StatusCode, "denied": true}

		if mode == "serve" {
			codeLocal, docLocal := runDiag()
			if codeLocal != 0 || docLocal["ok"] != true {
				t.Fatalf("expected local_only diagnose ok=true, got code=%d doc=%v", codeLocal, docLocal)
			}
			codeMismatch, docMismatch := runDiag("--tailnet-host", fmt.Sprintf("gul.tail123.ts.net:%d", port))
			if codeMismatch == 0 || docMismatch["ok"] != false {
				t.Fatalf("expected owner_remote_disabled diagnose ok=false, got code=%d doc=%v", codeMismatch, docMismatch)
			}
			diagSamples = map[string]any{
				"not_running":           map[string]any{"exit_code": codeNotRun, "report": docNotRun},
				"local_only":            map[string]any{"exit_code": codeLocal, "report": docLocal},
				"owner_remote_disabled": map[string]any{"exit_code": codeMismatch, "report": docMismatch},
			}
		}

		stopProc()
		// Verify PGID exited and lsof +D subRoot is empty.
		liveProcs := 0
		if syscall.Kill(-pgid, 0) == nil {
			liveProcs++
		}
		openFiles := -1
		lsofDL := time.Now().Add(5 * time.Second)
		for time.Now().Before(lsofDL) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			out, lerr := exec.CommandContext(ctx, "/usr/sbin/lsof", "-nP", "-t", "+D", subRoot).CombinedOutput()
			cancel()
			var exitErr *exec.ExitError
			if errors.As(lerr, &exitErr) && exitErr.ExitCode() == 1 && len(out) == 0 {
				openFiles = 0
				break
			}
			if lerr != nil {
				openFiles = -1
			} else {
				openFiles = len(bytes.Fields(out))
			}
			time.Sleep(100 * time.Millisecond)
		}
		_ = os.RemoveAll(subRoot)
		dirsLeft := 0
		if _, err := os.Stat(subRoot); !os.IsNotExist(err) {
			dirsLeft++
		}
		residue = map[string]int{
			"live_child_processes": liveProcs,
			"open_files":           openFiles,
			"temp_dirs_remaining":  dirsLeft,
		}
		if liveProcs != 0 || openFiles != 0 || dirsLeft != 0 {
			t.Fatalf("packaged %s teardown left residue: %+v", mode, residue)
		}
		return desktopBoot, nonDesktopBoot, diagSamples, residue
	}

	desktopBoot, nonDesktopBoot, _, desktopRes := exercisePackagedMode("desktop")
	if desktopBoot["native_picker_available"] != true || desktopBoot["native_import"] != true || desktopBoot["native_save"] != true {
		t.Fatalf("packaged desktop mode GetBootstrap expected native_picker_available/native_import/native_save=true, got %+v", desktopBoot)
	}
	if nonDesktopBoot["status"] != http.StatusForbidden || nonDesktopBoot["denied"] != true {
		t.Fatalf("packaged non-desktop Local ingress GetBootstrap expected 403 denied, got %+v", nonDesktopBoot)
	}

	serveBoot, _, diagSamples, serveRes := exercisePackagedMode("serve")
	if serveBoot["native_picker_available"] != false || serveBoot["native_import"] != false || serveBoot["native_save"] != false {
		t.Fatalf("packaged gul serve GetBootstrap expected false/false/false, got %+v", serveBoot)
	}

	_ = os.RemoveAll(pkgOut)
	return e33CandidateBootstrapResult{
		AppPath:               "Gul Candidate.app/Contents/MacOS/gul",
		ExecutableSHA256:      "sha256:" + exeSHA,
		PackageManifestSHA256: contracts.RawDigest(manifestBytes),
		PackageSourceDirty:    pkgMan.Source.Dirty,
		CLISmokeVerified:      true,
		DesktopBootstrap:      desktopBoot,
		NonDesktopBootstrap:   nonDesktopBoot,
		ServeBootstrap:        serveBoot,
		DiagnoseSamples:       diagSamples,
		CleanupResidue: map[string]int{
			"live_child_processes": desktopRes["live_child_processes"] + serveRes["live_child_processes"],
			"sockets_remaining":    desktopRes["open_files"] + serveRes["open_files"],
			"temp_dirs_remaining":  desktopRes["temp_dirs_remaining"] + serveRes["temp_dirs_remaining"],
		},
	}
}

func emitE33EvidenceBundle(
	t *testing.T,
	outDir string,
	gitMeta e32GitMeta,
	pinsDoc map[string]any,
	checksDoc map[string]any,
	scenariosDoc map[string]any,
	upgradeLogsDoc map[string]any,
	redactedLogs []string,
	screenshotsDir string,
	forbidden []string,
) {
	t.Helper()
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("mkdir evidence dir %s: %v", outDir, err)
	}
	mustJSON := func(v any) []byte {
		b, err := json.MarshalIndent(v, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		return append(b, '\n')
	}

	type payloadSpec struct {
		name      string
		mediaType string
		content   []byte
		isBinary  bool
	}
	files := []payloadSpec{
		{"checks.json", "application/json", mustJSON(checksDoc), false},
		{"pins.json", "application/json", mustJSON(pinsDoc), false},
		{"redacted-logs.txt", "text/plain", []byte(strings.Join(redactedLogs, "\n") + "\n"), false},
		{"scenarios.json", "application/json", mustJSON(scenariosDoc), false},
		{"upgrade-logs.json", "application/json", mustJSON(upgradeLogsDoc), false},
	}
	if screenshotsDir != "" {
		entries, err := os.ReadDir(screenshotsDir)
		if err != nil {
			t.Fatalf("read screenshots dir %s: %v", screenshotsDir, err)
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".png") {
				continue
			}
			raw, err := os.ReadFile(filepath.Join(screenshotsDir, e.Name()))
			if err != nil {
				t.Fatalf("read screenshot %s: %v", e.Name(), err)
			}
			files = append(files, payloadSpec{
				name:      e.Name(),
				mediaType: "image/png",
				content:   raw,
				isBinary:  true,
			})
		}
	}
	sort.Slice(files, func(i, j int) bool { return files[i].name < files[j].name })

	type manifestPayload struct {
		MediaType string `json:"media_type"`
		Path      string `json:"path"`
		SHA256    string `json:"sha256"`
	}
	payloads := make([]manifestPayload, 0, len(files))
	agg := sha256.New()

	for _, f := range files {
		if !f.isBinary {
			for _, bad := range forbidden {
				if bad != "" && bytes.Contains(f.content, []byte(bad)) {
					t.Fatalf("E33 evidence %s leaked forbidden string %q", f.name, bad)
				}
			}
			for _, badTok := range []string{"Authorization: Bearer", "X-Gul-Desktop", "gul_session="} {
				if bytes.Contains(f.content, []byte(badTok)) {
					t.Fatalf("E33 evidence %s leaked forbidden token %q", f.name, badTok)
				}
			}
		}
		dest := filepath.Join(outDir, f.name)
		if err := os.WriteFile(dest, f.content, 0o644); err != nil {
			t.Fatalf("write evidence %s: %v", dest, err)
		}
		digest := contracts.RawDigest(f.content)
		relPath := filepath.ToSlash(filepath.Join("evidence", "aquarium", "E33-T1", f.name))
		payloads = append(payloads, manifestPayload{
			MediaType: f.mediaType,
			Path:      relPath,
			SHA256:    digest,
		})
		_, _ = fmt.Fprintf(agg, "%s\x00%s\n", relPath, digest)
	}

	manifest := map[string]any{
		"schema":  "aquarium.promoted-evidence/v1",
		"purpose": "initiative-acceptance",
		"source": map[string]any{
			"tool": "gul-e33-t1-init08-acceptance",
		},
		"target": map[string]any{
			"capture_kind":           "isolated-init08-web-ui-retirement-acceptance",
			"content_sha256":         "sha256:" + hex.EncodeToString(agg.Sum(nil)),
			"content_sha256_scope":   "sorted_payload_manifest_digest",
			"git_head":               gitMeta.SubjectCommit,
			"subject_commit":         gitMeta.SubjectCommit,
			"working_tree_dirty":     gitMeta.WorkingTreeDirty,
			"staged_changes_present": gitMeta.StagedChangesPresent,
		},
		"work_unit": map[string]any{
			"id":   "E33-T1",
			"kind": "task",
		},
		"payloads": payloads,
	}
	manifestBytes := mustJSON(manifest)
	for _, bad := range forbidden {
		if bad != "" && bytes.Contains(manifestBytes, []byte(bad)) {
			t.Fatalf("E33 manifest.json leaked forbidden string %q", bad)
		}
	}
	if err := os.WriteFile(filepath.Join(outDir, "manifest.json"), manifestBytes, 0o644); err != nil {
		t.Fatalf("write E33 manifest.json: %v", err)
	}
}

func e33FileDigestIfExists(t *testing.T, rel string) string {
	t.Helper()
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(repoRoot, rel))
	if err != nil {
		t.Fatalf("read parity citation %s: %v", rel, err)
	}
	return contracts.RawDigest(raw)
}

var _ = slices.Contains[[]string, string]
var _ = uuid.NewString
