package host

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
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

	pb "github.com/rootkernel/gul/api/generated/go/gul/v2"
	"github.com/rootkernel/gul/internal/cockpit/clirunner"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/fanin"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/domain"
	"github.com/rootkernel/gul/test/acceptance/checks"
	"github.com/rootkernel/gul/test/acceptance/reviews"
)

// E27-T4 real-binary qualification against the delivered Mulgae EPIC-022
// binary (v0.1.29-0.20261216012435-f7032f490c7c, commit
// f7032f490c7ca34f9421efde1ad66be18ef5f466) and official Haepari v0.1.2
// binary (commit ddea3fcc4b15371af27aa311af45973462beb067).
//
// Runs only when GUL_E27_MULGAE_BIN is set to an executable matching the
// pinned SHA-256 below alongside GUL_E27_HAEPARI_BIN matching the official
// Haepari v0.1.2 pin. Skips cleanly when GUL_E27_MULGAE_BIN is unset; fails
// closed on wrong path/SHA-256 or if GUL_E27_HAEPARI_BIN is missing/wrong when
// GUL_E27_MULGAE_BIN is set. Every run uses strictly isolated
// /private/tmp/gul-e27-mg-* and /private/tmp/gul-e27-hp-* roots (D52) and
// never touches ~/.haepari*, ~/.local/bin/haepari, ~/.dolgorae, or ~/.sorage.
var e27MulgaeEpic022 = checks.BinaryPin{
	Env:    "GUL_E27_MULGAE_BIN",
	SHA256: "b753b681a2b0cb384d55f96877836285ebc919efef08d629211eee9702d956d0",
}

func requireE27MulgaeAndHaepari(t *testing.T) (string, string) {
	t.Helper()
	mulgaeSrc := e27MulgaeEpic022.Require(t)
	if _, set := os.LookupEnv(e27HaepariV012.Env); !set {
		t.Fatalf("%s must be set when %s is set", e27HaepariV012.Env, e27MulgaeEpic022.Env)
	}
	haepariSrc := e27HaepariV012.Require(t)
	return mulgaeSrc, haepariSrc
}

// e27ProviderBins caches the compiled deterministic fake herdr-core (hc) and
// fake grok binaries inside a single test run so subtests stay fast.
type e27ProviderBins struct {
	hc   string
	grok string
}

func buildE27ProviderBins(t *testing.T) e27ProviderBins {
	t.Helper()
	buildDir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(buildDir, 0o700); err != nil {
		t.Fatal(err)
	}
	hcSrc := filepath.Join(buildDir, "hc_main.go")
	grokSrc := filepath.Join(buildDir, "grok_main.go")
	hcBin := filepath.Join(buildDir, "hc")
	grokBin := filepath.Join(buildDir, "grok")

	if err := os.WriteFile(hcSrc, []byte(e27FakeHerdrCoreSource), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(grokSrc, []byte(e27FakeGrokSource), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, target := range []struct {
		name string
		src  string
		out  string
	}{
		{"fake herdr-core", hcSrc, hcBin},
		{"fake grok", grokSrc, grokBin},
	} {
		cmd := exec.CommandContext(t.Context(), "go", "build", "-o", target.out, target.src)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("build %s: %v\n%s", target.name, err, out)
		}
	}
	return e27ProviderBins{hc: hcBin, grok: grokBin}
}

type e27GrokConfig struct {
	Mode         string `json:"mode,omitempty"`
	EnteredFile  string `json:"entered_file,omitempty"`
	ReleaseFile  string `json:"release_file,omitempty"`
	FindingTitle string `json:"finding_title,omitempty"`
	ReportNote   string `json:"report_note,omitempty"`
}

// e27MulgaeEnv owns one isolated /private/tmp/gul-e27-mg-* sandbox containing
// copied & re-hashed Mulgae EPIC-022 binary, fake provider copies, isolated
// HOME/XDG/TMPDIR, and canonical Git projects.
type e27MulgaeEnv struct {
	t       *testing.T
	rootTmp string
	root    string
	provDir string
	home    string
	xdgCfg  string
	xdgData string
	xdgCat  string
	tmpDir  string
	binDir  string
	wsRoot  string
	binary  string
	hcBin   string
	grokSrc string

	mu     sync.Mutex
	active []*exec.Cmd
}

func newE27MulgaeEnv(t *testing.T, mulgaeSrc string, bins e27ProviderBins) *e27MulgaeEnv {
	t.Helper()
	rootTmp, err := os.MkdirTemp("/tmp", "gul-e27-mg-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(rootTmp) })
	if err := os.Chmod(rootTmp, 0o700); err != nil {
		t.Fatal(err)
	}
	root, err := filepath.EvalSymlinks(rootTmp)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(root, "/private/tmp/gul-e27-mg-") {
		t.Fatalf("isolated Mulgae root not under /private/tmp/gul-e27-mg-*: %q", root)
	}
	// Mulgae verifies that provider and herdr-core executables have no group- or
	// world-writable ancestor directories (so /private/tmp with 01777 is rejected
	// for provider/hc executables); place fake provider copies in t.TempDir()
	// (under /private/var/folders/... with 0700 ancestors) while keeping the
	// Git projects, HOME/XDG/TMPDIR, and Haepari root under /private/tmp/gul-e27-*.
	provDir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(provDir, 0o700); err != nil {
		t.Fatal(err)
	}

	m := &e27MulgaeEnv{
		t:       t,
		rootTmp: rootTmp,
		root:    root,
		provDir: provDir,
		home:    filepath.Join(root, "home"),
		xdgCfg:  filepath.Join(root, "xdg-cfg"),
		xdgData: filepath.Join(root, "xdg-data"),
		xdgCat:  filepath.Join(root, "xdg-cache"),
		tmpDir:  filepath.Join(root, "tmp"),
		binDir:  filepath.Join(root, "bin"),
		wsRoot:  filepath.Join(root, "ws"),
		grokSrc: bins.grok,
	}
	for _, dir := range []string{
		m.home, filepath.Join(m.home, ".grok"),
		m.xdgCfg, m.xdgData, m.xdgCat, m.tmpDir, m.binDir, m.wsRoot,
	} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(m.home, ".grok", "auth.json"), []byte(`{"api_key":"e27-fixture-credential"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	m.binary = filepath.Join(m.binDir, "mulgae")
	copyAndVerifyBinary(t, mulgaeSrc, m.binary, e27MulgaeEpic022.SHA256)

	m.hcBin = filepath.Join(m.provDir, "hc")
	copyFileExec(t, bins.hc, m.hcBin)

	t.Cleanup(func() {
		m.stopActive()
		if leaked := m.scanLeaked(); len(leaked) != 0 {
			t.Errorf("isolated Mulgae processes outlived test: %v", leaked)
		}
	})
	return m
}

func copyAndVerifyBinary(t *testing.T, src, dst, wantSHA256 string) {
	t.Helper()
	in, err := os.Open(src)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o700)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.New()
	if _, err := io.Copy(io.MultiWriter(out, sum), in); err != nil {
		_ = out.Close()
		t.Fatal(err)
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
	if got := hex.EncodeToString(sum.Sum(nil)); got != wantSHA256 {
		t.Fatalf("copied %s SHA-256 = %s, want %s", filepath.Base(dst), got, wantSHA256)
	}
	raw, err := os.ReadFile(dst)
	if err != nil {
		t.Fatal(err)
	}
	if digest := sha256.Sum256(raw); hex.EncodeToString(digest[:]) != wantSHA256 {
		t.Fatalf("copied %s changed after copy", filepath.Base(dst))
	}
}

func copyFileExec(t *testing.T, src, dst string) {
	t.Helper()
	in, err := os.Open(src)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o700)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		t.Fatal(err)
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
}

func (m *e27MulgaeEnv) installGrok(t *testing.T, name string, cfg e27GrokConfig) string {
	t.Helper()
	dst := filepath.Join(m.provDir, name)
	copyFileExec(t, m.grokSrc, dst)
	m.writeGrokConfig(t, dst, cfg)
	return dst
}

func (m *e27MulgaeEnv) writeGrokConfig(t *testing.T, grokBin string, cfg e27GrokConfig) {
	t.Helper()
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	tmp := grokBin + ".json.tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, grokBin+".json"); err != nil {
		t.Fatal(err)
	}
}

// traceShim creates a thin test-owned #!/bin/sh wrapper around the copied,
// re-hashed real Mulgae binary so Gul invocation counts can be asserted
// without modifying the binary or its environment contract.
func (m *e27MulgaeEnv) traceShim(t *testing.T, name string) (string, string) {
	t.Helper()
	trace := filepath.Join(m.tmpDir, name+".trace")
	shim := filepath.Join(m.binDir, name)
	script := "#!/bin/sh\nprintf '%s\\n' \"$*\" >> '" + trace + "'\nexec '" + m.binary + "' \"$@\"\n"
	if err := os.WriteFile(shim, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return shim, trace
}

func e27ReadTrace(t *testing.T, tracePath string) []string {
	t.Helper()
	raw, err := os.ReadFile(tracePath)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return nil
	}
	return strings.Split(trimmed, "\n")
}

func e27CountTracePrefix(lines []string, prefix string) int {
	n := 0
	for _, line := range lines {
		if strings.HasPrefix(line, prefix) {
			n++
		}
	}
	return n
}

// writeEnv builds the isolated D52 child environment for real Mulgae write runs
// (init/review): HAEPARI_HOME points explicitly at the isolated Haepari v0.1.2
// root, the isolated Haepari binary directory is first on PATH, and ambient
// lock/context carriers are forbidden.
func (m *e27MulgaeEnv) writeEnv(h *e27Haepari) []string {
	if h == nil {
		m.t.Fatal("writeEnv requires an isolated Haepari v0.1.2 instance (D52)")
	}
	pathParts := []string{filepath.Dir(h.binary), m.provDir, m.binDir, "/usr/bin", "/bin"}
	env := []string{
		"HOME=" + m.home,
		"XDG_CONFIG_HOME=" + m.xdgCfg,
		"XDG_DATA_HOME=" + m.xdgData,
		"XDG_CACHE_HOME=" + m.xdgCat,
		"TMPDIR=" + m.tmpDir,
		"HAEPARI_HOME=" + h.root,
		"PATH=" + strings.Join(pathParts, ":"),
		"MULGAE_HERDR_CORE_BIN=" + m.hcBin,
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL=/dev/null",
	}
	for _, entry := range env {
		key, val, _ := strings.Cut(entry, "=")
		switch key {
		case "HAEPARI_LOCK_GRANT", "HAEPARI_PARENT_CONTEXT", "AQUARIUM_CONTEXT":
			m.t.Fatalf("forbidden variable %s in isolated Mulgae environment", key)
		}
		if strings.HasPrefix(key, "HAEPARI_") && key != "HAEPARI_HOME" {
			m.t.Fatalf("unexpected %s in isolated Mulgae environment", key)
		}
		if key != "PATH" && key != "GIT_CONFIG_GLOBAL" && key != "MULGAE_HERDR_CORE_BIN" &&
			strings.HasPrefix(val, "/") && !strings.HasPrefix(val, "/private/tmp/") {
			m.t.Fatalf("isolated env %s=%q escapes /private/tmp/", key, val)
		}
	}
	return env
}

func (m *e27MulgaeEnv) trackCmd(cmd *exec.Cmd) {
	m.mu.Lock()
	m.active = append(m.active, cmd)
	m.mu.Unlock()
}

func (m *e27MulgaeEnv) untrackCmd(cmd *exec.Cmd) {
	m.mu.Lock()
	m.active = slices.DeleteFunc(m.active, func(c *exec.Cmd) bool { return c == cmd })
	m.mu.Unlock()
}

func (m *e27MulgaeEnv) stopActive() {
	m.mu.Lock()
	cmds := slices.Clone(m.active)
	m.active = nil
	m.mu.Unlock()
	for _, cmd := range cmds {
		if cmd != nil && cmd.Process != nil {
			_ = cmd.Process.Signal(syscall.SIGTERM)
		}
	}
}

// scanLeaked performs a read-only process check for any process referencing
// the isolated Mulgae root or copied binary. Never signals unowned PIDs.
func (m *e27MulgaeEnv) scanLeaked() []string {
	markers := []string{m.binary, m.root, m.rootTmp, m.provDir}
	var leaked []string
	for range 20 {
		leaked = leaked[:0]
		out, err := exec.Command("/bin/ps", "-axo", "pid=,command=").Output()
		if err != nil {
			return []string{"process scan: " + err.Error()}
		}
		for line := range strings.Lines(string(out)) {
			fields := strings.Fields(line)
			if len(fields) < 2 || !slices.ContainsFunc(markers, func(marker string) bool { return strings.Contains(line, marker) }) {
				continue
			}
			if pid, err := strconv.Atoi(fields[0]); err == nil && pid != os.Getpid() {
				leaked = append(leaked, strings.TrimSpace(line))
			}
		}
		if len(leaked) == 0 {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return leaked
}

func (m *e27MulgaeEnv) initGitProject(t *testing.T, h *e27Haepari, name, grokBin string) string {
	t.Helper()
	dir := filepath.Join(m.wsRoot, name)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	git := func(args ...string) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "/usr/bin/git", append([]string{
			"-C", dir, "-c", "core.hooksPath=/dev/null",
			"-c", "user.name=E27 Fixture", "-c", "user.email=e27@gul.invalid",
		}, args...)...)
		cmd.Env = []string{
			"PATH=/usr/bin:/bin",
			"HOME=" + m.home,
			"GIT_CONFIG_NOSYSTEM=1",
			"GIT_CONFIG_GLOBAL=/dev/null",
		}
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v in %s: %v\n%s", args, name, err, out)
		}
	}
	git("init", "-q")
	reviewFile := filepath.Join(dir, "review.go")
	if err := os.WriteFile(reviewFile, []byte("package review\n\nconst state = \"before\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	git("add", "review.go")
	git("commit", "-q", "-m", "initial")
	if err := os.WriteFile(reviewFile, []byte("package review\n\nconst state = \"after\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	git("add", "review.go")
	git("commit", "-q", "-m", "update state")

	// Initialize Mulgae with the deterministic offline fake grok provider.
	out, stderr, code := m.runMulgae(t, h, dir, "init", "--providers", "grok", "--roles", "logic",
		"--grok-executable", grokBin, "--output", "json")
	if code != 0 {
		t.Fatalf("mulgae init in %s failed: exit=%d stdout=%s stderr=%s", name, code, out, stderr)
	}
	return dir
}

func (m *e27MulgaeEnv) runMulgae(t *testing.T, h *e27Haepari, project string, args ...string) ([]byte, []byte, int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, m.binary, args...)
	cmd.Dir = project
	cmd.Env = m.writeEnv(h)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	m.trackCmd(cmd)
	err := cmd.Run()
	m.untrackCmd(cmd)
	code := 0
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			code = exitErr.ExitCode()
		} else {
			t.Fatalf("mulgae %v exec error: %v (stderr=%s)", args, err, stderr.String())
		}
	}
	return stdout.Bytes(), stderr.Bytes(), code
}

type e27AsyncReview struct {
	cmd    *exec.Cmd
	done   chan struct{}
	stdout bytes.Buffer
	stderr bytes.Buffer
	code   int
	err    error
}

func (m *e27MulgaeEnv) startReviewAsync(t *testing.T, h *e27Haepari, project string, contextRefs ...string) *e27AsyncReview {
	t.Helper()
	args := []string{"review", "--head", "--roles", "logic", "--output", "json"}
	for _, ref := range contextRefs {
		args = append(args, "--context-ref", ref)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	t.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, m.binary, args...)
	cmd.Dir = project
	cmd.Env = m.writeEnv(h)
	r := &e27AsyncReview{cmd: cmd, done: make(chan struct{})}
	cmd.Stdout = &r.stdout
	cmd.Stderr = &r.stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("start async mulgae review in %s: %v", project, err)
	}
	m.trackCmd(cmd)
	t.Cleanup(r.terminateAndWait)
	go func() {
		defer close(r.done)
		err := cmd.Wait()
		m.untrackCmd(cmd)
		if err != nil {
			var exitErr *exec.ExitError
			if errors.As(err, &exitErr) {
				r.code = exitErr.ExitCode()
			} else {
				r.err = err
			}
		}
	}()
	return r
}

func (r *e27AsyncReview) terminateAndWait() {
	select {
	case <-r.done:
		return
	default:
	}
	if r.cmd != nil && r.cmd.Process != nil {
		_ = r.cmd.Process.Signal(syscall.SIGTERM)
	}
	select {
	case <-r.done:
	case <-time.After(5 * time.Second):
		if r.cmd != nil && r.cmd.Process != nil {
			_ = r.cmd.Process.Kill()
		}
		<-r.done
	}
}

func (r *e27AsyncReview) wait(t *testing.T, label string) (sessionID, runID string, raw []byte) {
	t.Helper()
	select {
	case <-r.done:
	case <-time.After(2 * time.Minute):
		r.terminateAndWait()
		t.Fatalf("%s did not complete within 2m (stdout=%s stderr=%s)", label, r.stdout.String(), r.stderr.String())
	}
	if r.err != nil {
		t.Fatalf("%s exec error: %v (stderr=%s)", label, r.err, r.stderr.String())
	}
	if r.code != 0 {
		t.Fatalf("%s exited %d: stdout=%s stderr=%s\ndiagnostics=%s", label, r.code, r.stdout.String(), r.stderr.String(), readE27Diagnostics(r.cmd.Dir, r.stdout.Bytes()))
	}
	var env struct {
		Result struct {
			SessionID string `json:"session_id"`
			RunID     string `json:"run_id"`
		} `json:"result"`
	}
	if err := json.Unmarshal(r.stdout.Bytes(), &env); err != nil || env.Result.SessionID == "" || env.Result.RunID == "" {
		t.Fatalf("%s decode envelope: err=%v stdout=%s stderr=%s", label, err, r.stdout.String(), r.stderr.String())
	}
	return env.Result.SessionID, env.Result.RunID, r.stdout.Bytes()
}

func e27MulgaePlatform(t *testing.T, wsRoot string) *platformFixture {
	t.Helper()
	return platformConfigured(t, config(t), platformSockets(t), "", func(c *Config) {
		c.WorkspaceRoots = []string{wsRoot}
		c.SettingsEffective.WorkspaceRoots = c.WorkspaceRoots
	})
}

// e27MulgaeRegistration builds a D52-compliant Mulgae registration declaring
// PATH only (never HAEPARI_HOME or ambient carriers).
func e27MulgaeRegistration(binary string, workspaceIDs ...string) *pb.ToolRegistration {
	return &pb.ToolRegistration{
		ToolId:       string(domain.ToolMulgae),
		Enabled:      true,
		Remote:       true,
		WorkspaceIds: workspaceIDs,
		Locator:      &pb.ToolLocator{Kind: string(domain.LocatorBinary), Path: binary},
		Pin:          &pb.ToolIdentityPin{Kind: string(domain.PinSchemaRange), Min: "1", Max: "2"},
		Cli: &pb.ToolCliDeclaration{
			TargetMode:  string(domain.TargetFlag),
			TargetFlag:  "--project-root",
			Environment: map[string]string{"PATH": "/usr/bin:/bin"},
		},
	}
}

func e27AssertNoMulgaeLeaks(t *testing.T, label string, raw []byte, forbidden ...string) {
	t.Helper()
	alwaysForbidden := []string{
		".mulgae/", "mulgae://", "MULGAE://", "Mulgae://",
		"detail_uri", "final_artifact_uri", "role_report_uris", "content_path",
		"/private/tmp/gul-e27-mg-", "/private/tmp/gul-e27-hp-",
		"/tmp/gul-e27-mg-", "/tmp/gul-e27-hp-",
	}
	for _, needle := range append(alwaysForbidden, forbidden...) {
		if needle != "" && bytes.Contains(raw, []byte(needle)) {
			t.Fatalf("%s leaked forbidden %q: %s", label, needle, raw)
		}
	}
}

func TestCockpitE27MulgaeEpic022Qualification(t *testing.T) {
	mulgaeSrc, haepariSrc := requireE27MulgaeAndHaepari(t)
	bins := buildE27ProviderBins(t)

	t.Run("HandshakeRegistrationAndContextRefusal", func(t *testing.T) {
		h := newE27Haepari(t, haepariSrc)
		mg := newE27MulgaeEnv(t, mulgaeSrc, bins)
		grokA := mg.installGrok(t, "grok-hs", e27GrokConfig{Mode: "success"})
		projA := mg.initGitProject(t, h, "proj-hs", grokA)

		// Verify the real binary advertises all 7 read_schemas (6 Gul reads + context).
		verOut, verErr, verCode := mg.runMulgae(t, h, projA, "version", "--json")
		if verCode != 0 {
			t.Fatalf("real mulgae version --json: exit=%d stderr=%s", verCode, verErr)
		}
		var hs struct {
			Name        string `json:"name"`
			Version     string `json:"version"`
			ReadSchemas []struct {
				Command string `json:"command"`
			} `json:"read_schemas"`
		}
		if err := json.Unmarshal(verOut, &hs); err != nil || hs.Name != "mulgae" || len(hs.ReadSchemas) != 7 {
			t.Fatalf("unexpected real mulgae handshake: err=%v out=%s", err, verOut)
		}
		hasContext := false
		for _, rs := range hs.ReadSchemas {
			if rs.Command == "context" {
				hasContext = true
			}
		}
		if !hasContext {
			t.Fatalf("expected real mulgae-epic022 handshake to advertise 7th context read: %s", verOut)
		}

		// Register the copied, re-hashed real binary directly in Gul Settings
		// with PATH-only environment (D52).
		f := e27MulgaePlatform(t, mg.wsRoot)
		wsA := f.register(t, "proj-hs")
		f.desktop.save(t, e27MulgaeRegistration(mg.binary, wsA))

		for _, browser := range []platformBrowser{f.desktop, f.local, f.remote} {
			row := platformRow(t, browser.list(t, "mulgae", wsA), domain.ToolMulgae, domain.ToolCompatible)
			if browser.desktop != "" {
				if env := row.GetRegistration().GetCli().GetEnvironment(); len(env) != 1 || env["PATH"] != "/usr/bin:/bin" {
					t.Fatalf("registered Mulgae env = %v, want PATH-only", env)
				}
			}
		}

		// Verify Gul registered exactly the 6 admitted reads and omitted context.
		entry := f.host.cockpitTools.registered[domain.ToolMulgae]
		entry.mu.Lock()
		cliTool := entry.cli
		entry.mu.Unlock()
		if cliTool == nil {
			t.Fatal("expected verified Mulgae clirunner.Tool")
		}
		for _, readID := range contracts.MulgaeReadIDs() {
			if _, err := clirunner.MulgaeKeyArgs(readID, e27MinimalParams(readID)); err != nil {
				t.Fatalf("admitted read %q rejected by MulgaeKeyArgs: %v", readID, err)
			}
		}
		if len(contracts.MulgaeReadIDs()) != 6 {
			t.Fatalf("expected 6 admitted Mulgae reads, got %d", len(contracts.MulgaeReadIDs()))
		}
		if _, err := clirunner.MulgaeKeyArgs("context", clirunner.ReadParams{}); !errors.Is(err, clirunner.ErrRead) {
			t.Fatalf("MulgaeKeyArgs(context) = %v, want clirunner.ErrRead", err)
		}
		if _, err := cliTool.Read(t.Context(), clirunner.Request{
			ReadID:    "context",
			Purpose:   clirunner.PurposeUserRequest,
			Target:    clirunner.Target{WorkspaceID: wsA, Root: projA},
			Authorize: func(context.Context) bool { return true },
		}, clirunner.Snapshot{}); !errors.Is(err, clirunner.ErrRead) {
			t.Fatalf("cliTool.Read(context) = %v, want clirunner.ErrRead", err)
		}

		// Verify browser Invoke refuses the 7th `context` read with HTTP 400 on both ingresses.
		for _, ingress := range []struct {
			name string
			b    platformBrowser
		}{{"local", f.local}, {"remote", f.remote}} {
			_, _, raw := mulgaeInvoke(t, ingress.b, router.Request{
				Tool:      domain.ToolMulgae,
				Operation: "context",
				Workspace: wsA,
			}, http.StatusBadRequest)
			e27AssertNoMulgaeLeaks(t, ingress.name+" context refusal", raw, mg.root, mg.binary, projA)
		}
	})

	t.Run("LiveLockContentionAttributionAndReviewsObservation", func(t *testing.T) {
		h := newE27Haepari(t, haepariSrc)
		h.start(t)
		h.registerResources(t)

		mg := newE27MulgaeEnv(t, mulgaeSrc, bins)
		enteredA := filepath.Join(mg.tmpDir, "entered-a")
		releaseA := filepath.Join(mg.tmpDir, "release-a")
		grokA := mg.installGrok(t, "grok-a", e27GrokConfig{
			Mode:         "success",
			EnteredFile:  enteredA,
			ReleaseFile:  releaseA,
			FindingTitle: "E27 logic state check",
			ReportNote:   "Verified E27 report prose for project A.",
		})
		grokB := mg.installGrok(t, "grok-b", e27GrokConfig{
			Mode:         "success",
			FindingTitle: "E27 project B finding",
			ReportNote:   "Verified E27 report prose for project B.",
		})
		projA := mg.initGitProject(t, h, "proj-a", grokA)
		projB := mg.initGitProject(t, h, "proj-b", grokB)

		// Wrap the copied, re-hashed real Mulgae binary with a read-only argv trace shim
		// so we prove receipt cache hits execute ZERO additional Mulgae invocations.
		shim, traceFile := mg.traceShim(t, "mulgae-traced")

		f := e27MulgaePlatform(t, mg.wsRoot)
		wsA := f.register(t, "proj-a")
		wsB := f.register(t, "proj-b")
		f.desktop.save(t, haepariRegistration(h.root, h.installation))
		f.desktop.save(t, e27MulgaeRegistration(shim, wsA, wsB))

		for _, browser := range []platformBrowser{f.desktop, f.local, f.remote} {
			platformRow(t, browser.list(t, "haepari", ""), domain.ToolHaepari, domain.ToolCompatible)
			platformRow(t, browser.list(t, "mulgae", wsA), domain.ToolMulgae, domain.ToolCompatible)
			platformRow(t, browser.list(t, "mulgae", wsB), domain.ToolMulgae, domain.ToolCompatible)
		}

		// Read canonical project_refs for A and B through Gul's runs list.
		bodyInitA, _, rawInitA := mulgaeInvoke(t, f.local, mulgaeRequestFor(wsA, "runs list", nil), http.StatusOK)
		e27AssertNoMulgaeLeaks(t, "init runs list A", rawInitA, mg.root, h.root)
		bodyInitB, _, rawInitB := mulgaeInvoke(t, f.local, mulgaeRequestFor(wsB, "runs list", nil), http.StatusOK)
		e27AssertNoMulgaeLeaks(t, "init runs list B", rawInitB, mg.root, h.root)
		projectRefA, _ := bodyInitA["data"].(map[string]any)["project_ref"].(string)
		projectRefB, _ := bodyInitB["data"].(map[string]any)["project_ref"].(string)
		if !strings.HasPrefix(projectRefA, "aq:git:repo:") || !strings.HasPrefix(projectRefB, "aq:git:repo:") || projectRefA == projectRefB {
			t.Fatalf("unexpected project_refs: A=%q B=%q", projectRefA, projectRefB)
		}

		const (
			customRefA = "aq:e27:task:project-a-review"
			customRefB = "aq:e27:task:project-b-review"
		)

		// Start real Mulgae review in project A (pauses inside fake grok while holding mulgae-review lock).
		revA := mg.startReviewAsync(t, h, projA, customRefA)
		t.Cleanup(func() { _ = os.WriteFile(releaseA, []byte("go\n"), 0o600) })

		waitUntil(t, 45*time.Second, "project A review enters fake grok barrier", func() bool {
			_, err := os.Stat(enteredA)
			return err == nil
		})

		// Start real Mulgae review in project B; it queues behind A on the mulgae-review lock.
		revB := mg.startReviewAsync(t, h, projB, customRefB)

		activeAttr := router.Arguments{Query: map[string]string{"active": "1", "attribution": "1"}}
		forbiddenLocks := h.baseForbidden(mg.root, mg.rootTmp, mg.binary, projA, projB)

		var observedRunA, observedRunB string
		waitUntil(t, 45*time.Second, "Haepari locks.list shows A granted and B queued", func() bool {
			res := e27InvokeClean(t, f.local, "locks.list", activeAttr, forbiddenLocks)
			rows, _ := res.Data["requests"].([]any)
			var sawA, sawB bool
			for _, item := range rows {
				row, _ := item.(map[string]any)
				if row["lock_id"] != "mulgae-review" {
					continue
				}
				refs := e27StringSlice(t, row["context_refs"])
				state, _ := row["state"].(string)
				if state == "granted" && slices.Contains(refs, projectRefA) && slices.Contains(refs, customRefA) {
					sawA = true
					for _, r := range refs {
						if id, ok := strings.CutPrefix(r, "aq:mulgae:run:"); ok {
							observedRunA = id
						}
					}
				}
				if state == "queued" && slices.Contains(refs, projectRefB) && slices.Contains(refs, customRefB) {
					sawB = true
					for _, r := range refs {
						if id, ok := strings.CutPrefix(r, "aq:mulgae:run:"); ok {
							observedRunB = id
						}
					}
				}
			}
			return sawA && sawB && observedRunA != "" && observedRunB != ""
		})

		// Verify live lock attribution on BOTH local and remote ingresses with ZERO handle leakage.
		wantRefsA := []string{projectRefA, "aq:mulgae:run:" + observedRunA, customRefA}
		wantRefsB := []string{projectRefB, "aq:mulgae:run:" + observedRunB, customRefB}
		for _, ingress := range []struct {
			name string
			b    platformBrowser
		}{{"local", f.local}, {"remote", f.remote}} {
			locks := e27InvokeClean(t, ingress.b, "locks.list", activeAttr, forbiddenLocks)
			rows, _ := locks.Data["requests"].([]any)
			var matchedA, matchedB bool
			for _, item := range rows {
				row := item.(map[string]any)
				if row["lock_id"] != "mulgae-review" {
					continue
				}
				refs := e27StringSlice(t, row["context_refs"])
				switch row["state"] {
				case "granted":
					if slices.Equal(refs, wantRefsA) {
						matchedA = true
					}
				case "queued":
					if slices.Equal(refs, wantRefsB) {
						matchedB = true
					}
				}
			}
			if !matchedA || !matchedB {
				t.Fatalf("%s locks.list missing expected attributed contention rows (matchedA=%t matchedB=%t): %v",
					ingress.name, matchedA, matchedB, rows)
			}
		}

		// Release barrier so both project A and project B finish cleanly as real committed runs.
		if err := os.WriteFile(releaseA, []byte("go\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		_, runA, _ := revA.wait(t, "project A real mulgae review")
		_, runB, _ := revB.wait(t, "project B real mulgae review")
		if runA != observedRunA || runB != observedRunB {
			t.Fatalf("committed run IDs (%s, %s) != attributed lock run IDs (%s, %s)", runA, runB, observedRunA, observedRunB)
		}

		// Confirm direct real `runs list --output aquarium-json` yields an opaque source.revision.
		directOut, directErr, directCode := mg.runMulgae(t, h, projA, "runs", "list", "--output", "aquarium-json", "--project-root", projA)
		if directCode != 0 {
			t.Fatalf("direct runs list aquarium-json: exit=%d stderr=%s", directCode, directErr)
		}
		var directDoc struct {
			Schema string `json:"schema"`
			Source struct {
				Revision string `json:"revision"`
			} `json:"source"`
		}
		if err := json.Unmarshal(directOut, &directDoc); err != nil || directDoc.Schema != "mulgae.runs-list/v1" ||
			directDoc.Source.Revision == "" || strings.Contains(directDoc.Source.Revision, projA) || strings.Contains(directDoc.Source.Revision, ".mulgae") {
			t.Fatalf("unexpected direct runs list source.revision: err=%v out=%s", err, directOut)
		}

		// Expire the earlier init runs list 30s cadence floor before observing project A's committed run.
		f.clock.advance(31 * time.Second)

		// Observe Project A's real committed run across BOTH local (desktop+local) and remote ingresses.
		var receiptA string
		var findingID string
		ingresses := []struct {
			name  string
			b     platformBrowser
			local bool
		}{{"local", f.local, true}, {"desktop", f.desktop, true}, {"remote", f.remote, false}}

		for _, ingress := range ingresses {
			// 1. runs list
			runsBody, _, runsRaw := mulgaeInvoke(t, ingress.b, mulgaeRequestFor(wsA, "runs list", nil), http.StatusOK)
			e27AssertNoMulgaeLeaks(t, ingress.name+" runs list", runsRaw, mg.root, h.root, projA)
			runsData := runsBody["data"].(map[string]any)
			if runsData["omitted_count"] != float64(0) {
				t.Fatalf("%s runs list omitted_count = %v, want 0", ingress.name, runsData["omitted_count"])
			}
			runs := runsData["runs"].([]any)
			if len(runs) != 1 {
				t.Fatalf("%s runs list returned %d runs, want 1: %s", ingress.name, len(runs), runsRaw)
			}
			row := runs[0].(map[string]any)
			if row["run_id"] != runA || row["kind"] != "status_read" || row["run_state"] != "completed" {
				t.Fatalf("%s runs list row mismatch: %v", ingress.name, row)
			}
			if ciDec, _ := row["ci_decision"].(string); ciDec == "" {
				t.Fatalf("%s runs list missing advisory ci_decision: %v", ingress.name, row)
			}

			// 2. status -> genuine committed publication_receipt
			statusBody, _, statusRaw := mulgaeInvoke(t, ingress.b, mulgaeRequestFor(wsA, "status", &clirunner.ReadParams{RunID: runA}), http.StatusOK)
			e27AssertNoMulgaeLeaks(t, ingress.name+" status", statusRaw, mg.root, h.root, projA)
			statusData := statusBody["data"].(map[string]any)
			gotReceipt, _ := statusData["publication_receipt"].(string)
			if !domain.MulgaeDigest(gotReceipt) {
				t.Fatalf("%s status publication_receipt = %q, want valid sha256 digest: %s", ingress.name, gotReceipt, statusRaw)
			}
			if receiptA == "" {
				receiptA = gotReceipt
			} else if receiptA != gotReceipt {
				t.Fatalf("%s status publication_receipt = %q, want %q", ingress.name, gotReceipt, receiptA)
			}
		}

		// Verify Watch emits an opaque non-empty cursor derived from source.revision.
		watchStream := f.remote.openCockpitWatch(t, map[string]any{"tool": "mulgae", "workspace": wsA, "focus": "focused"}, 30*time.Second)
		runsFrame := watchStream.until(t, func(frame fanin.Frame) bool {
			return frame.Tool == domain.ToolMulgae && frame.Source == "mulgae.runs" && frame.State == "current"
		})
		watchStream.close()
		if runsFrame.Cursor == "" || strings.Contains(runsFrame.Cursor, projA) || strings.Contains(runsFrame.Cursor, ".mulgae") {
			t.Fatalf("Watch mulgae.runs cursor not opaque: %q", runsFrame.Cursor)
		}

		// 3. inspect & findings on BOTH local and remote ingresses + receipt-cache verification.
		inspectParams := &clirunner.ReadParams{RunID: runA, PublicationReceipt: receiptA}
		findingsParams := &clirunner.ReadParams{RunID: runA, PublicationReceipt: receiptA, Severity: "low"}
		traceBeforeReceipt := len(e27ReadTrace(t, traceFile))

		for _, ingress := range ingresses {
			inspBody, _, inspRaw := mulgaeInvoke(t, ingress.b, mulgaeRequestFor(wsA, "inspect", inspectParams), http.StatusOK)
			e27AssertNoMulgaeLeaks(t, ingress.name+" inspect", inspRaw, mg.root, h.root, projA)
			inspData := inspBody["data"].(map[string]any)
			if inspData["run_id"] != runA || inspData["publication_receipt"] != receiptA {
				t.Fatalf("%s inspect header mismatch: %s", ingress.name, inspRaw)
			}
			inspFindings, _ := inspData["findings"].([]any)
			if len(inspFindings) == 0 {
				t.Fatalf("%s inspect returned 0 findings, want >=1: %s", ingress.name, inspRaw)
			}

			findBody, _, findRaw := mulgaeInvoke(t, ingress.b, mulgaeRequestFor(wsA, "findings", findingsParams), http.StatusOK)
			e27AssertNoMulgaeLeaks(t, ingress.name+" findings", findRaw, mg.root, h.root, projA)
			findList, _ := findBody["data"].(map[string]any)["findings"].([]any)
			if len(findList) == 0 {
				t.Fatalf("%s findings returned 0 findings, want >=1: %s", ingress.name, findRaw)
			}
			f0 := findList[0].(map[string]any)
			id, _ := f0["id"].(string)
			if !domain.MulgaeFindingID(id) || f0["title"] != "E27 logic state check" {
				t.Fatalf("%s unexpected finding[0]: %v", ingress.name, f0)
			}
			findingID = id
		}

		// Verify initial cache population executed exactly 1 inspect and 1 findings call.
		traceAfterPopulate := len(e27ReadTrace(t, traceFile))
		populateCalls := e27ReadTrace(t, traceFile)[traceBeforeReceipt:traceAfterPopulate]
		if gotInspect, gotFindings := e27CountTracePrefix(populateCalls, "inspect "), e27CountTracePrefix(populateCalls, "findings "); gotInspect != 1 || gotFindings != 1 {
			t.Fatalf("initial receipt-keyed cache population invoked unexpected reads: inspect=%d findings=%d (calls=%v)", gotInspect, gotFindings, populateCalls)
		}

		// Advance clock well past cadence floors and reload inspect + findings across local & remote:
		// Gul's receipt-keyed cache MUST serve every reload with total trace delta == 0 (no Mulgae invocations of any kind)!
		f.clock.advance(time.Hour)
		for _, ingress := range []platformBrowser{f.local, f.remote} {
			mulgaeInvoke(t, ingress, mulgaeRequestFor(wsA, "inspect", inspectParams), http.StatusOK)
			mulgaeInvoke(t, ingress, mulgaeRequestFor(wsA, "findings", findingsParams), http.StatusOK)
		}
		if reloadCalls := e27ReadTrace(t, traceFile)[traceAfterPopulate:]; len(reloadCalls) != 0 {
			t.Fatalf("receipt-keyed cache reload invoked Mulgae %d extra times: %v", len(reloadCalls), reloadCalls)
		}

		// 4. read-finding & read-report: issue remote refusals BEFORE Mac-local detail reads
		//    and assert BOTH HTTP 403 and total trace delta == 0 (remote detail requests never
		//    spawn Mulgae), then verify Mac-local (local & desktop) returns verified content
		//    matching content_sha256.
		readFindingParams := &clirunner.ReadParams{RunID: runA, FindingID: findingID, PublicationReceipt: receiptA}
		readReportParams := &clirunner.ReadParams{RunID: runA, Role: "logic", PublicationReceipt: receiptA}

		traceBeforeRemoteDetail := len(e27ReadTrace(t, traceFile))
		_, _, remoteRF := mulgaeInvoke(t, f.remote, mulgaeRequestFor(wsA, "read-finding", readFindingParams), http.StatusForbidden)
		e27AssertNoMulgaeLeaks(t, "remote read-finding refusal", remoteRF, mg.root, h.root, projA)
		_, _, remoteRR := mulgaeInvoke(t, f.remote, mulgaeRequestFor(wsA, "read-report", readReportParams), http.StatusForbidden)
		e27AssertNoMulgaeLeaks(t, "remote read-report refusal", remoteRR, mg.root, h.root, projA)
		if remoteDetailCalls := e27ReadTrace(t, traceFile)[traceBeforeRemoteDetail:]; len(remoteDetailCalls) != 0 {
			t.Fatalf("remote detail refusals spawned Mulgae %d times: %v", len(remoteDetailCalls), remoteDetailCalls)
		}

		for _, localIngress := range []struct {
			name string
			b    platformBrowser
		}{{"local", f.local}, {"desktop", f.desktop}} {
			rfBody, _, rfRaw := mulgaeInvoke(t, localIngress.b, mulgaeRequestFor(wsA, "read-finding", readFindingParams), http.StatusOK)
			e27AssertNoMulgaeLeaks(t, localIngress.name+" read-finding", rfRaw, mg.root, h.root, projA)
			assertVerifiedMulgaeContent(t, localIngress.name+" read-finding", rfBody["data"].(map[string]any), "E27 logic state check")

			rrBody, _, rrRaw := mulgaeInvoke(t, localIngress.b, mulgaeRequestFor(wsA, "read-report", readReportParams), http.StatusOK)
			e27AssertNoMulgaeLeaks(t, localIngress.name+" read-report", rrRaw, mg.root, h.root, projA)
			assertVerifiedMulgaeContent(t, localIngress.name+" read-report", rrBody["data"].(map[string]any), "Verified E27 report prose for project A.")
		}
	})

	t.Run("DiagnosticOnlyUnreadableAndLocalOnlyReasons", func(t *testing.T) {
		h := newE27Haepari(t, haepariSrc)
		h.start(t)
		h.registerResources(t)

		mg := newE27MulgaeEnv(t, mulgaeSrc, bins)
		grokDiag := mg.installGrok(t, "grok-diag", e27GrokConfig{Mode: "login"})
		projDiag := mg.initGitProject(t, h, "proj-diag", grokDiag)

		// Produce a real diagnostic-only (uncommitted) run via real Mulgae qualification failure.
		revOut, _, revCode := mg.runMulgae(t, h, projDiag, "review", "--head", "--roles", "logic", "--output", "json")
		if revCode == 0 {
			t.Fatalf("expected failing diagnostic review to exit non-zero, got 0: %s", revOut)
		}
		var revEnv struct {
			Result struct {
				SessionID string `json:"session_id"`
				RunID     string `json:"run_id"`
			} `json:"result"`
		}
		if err := json.Unmarshal(revOut, &revEnv); err != nil || revEnv.Result.RunID == "" {
			t.Fatalf("decode diagnostic review envelope: err=%v out=%s", err, revOut)
		}
		diagRunID := revEnv.Result.RunID

		// Plant real unreadable/corrupt entries under .mulgae alongside the diagnostic run
		// so real `mulgae runs list` reports omitted_count >= 1.
		artifacts := filepath.Join(projDiag, ".mulgae")
		for _, corrupt := range []string{
			filepath.Join(artifacts, "s_not-a-session"),
			filepath.Join(artifacts, "s_019f5a10-0000-7000-8000-0000000000e1", "r_not-a-run"),
		} {
			if err := os.MkdirAll(corrupt, 0o700); err != nil {
				t.Fatal(err)
			}
		}

		f := e27MulgaePlatform(t, mg.wsRoot)
		wsDiag := f.register(t, "proj-diag")
		f.desktop.save(t, e27MulgaeRegistration(mg.binary, wsDiag))
		platformRow(t, f.remote.list(t, "mulgae", wsDiag), domain.ToolMulgae, domain.ToolCompatible)

		for _, ingress := range []struct {
			name  string
			b     platformBrowser
			local bool
		}{{"local", f.local, true}, {"desktop", f.desktop, true}, {"remote", f.remote, false}} {
			runsBody, _, runsRaw := mulgaeInvoke(t, ingress.b, mulgaeRequestFor(wsDiag, "runs list", nil), http.StatusOK)
			e27AssertNoMulgaeLeaks(t, ingress.name+" diagnostic runs list", runsRaw, mg.root, h.root, projDiag)
			runsData := runsBody["data"].(map[string]any)
			omitted, _ := runsData["omitted_count"].(float64)
			if omitted < 1 {
				t.Fatalf("%s runs list omitted_count = %v, want >= 1: %s", ingress.name, runsData["omitted_count"], runsRaw)
			}
			rows := runsData["runs"].([]any)
			var foundDiag bool
			for _, item := range rows {
				row := item.(map[string]any)
				if row["run_id"] == diagRunID {
					foundDiag = true
					if row["kind"] != "diagnostic_status_read" || row["diagnostic_only"] != true {
						t.Fatalf("%s diagnostic runs list row = %v", ingress.name, row)
					}
					if _, hasReceipt := row["publication_receipt"]; hasReceipt {
						t.Fatalf("%s diagnostic runs list row exposed publication_receipt: %v", ingress.name, row)
					}
				}
			}
			if !foundDiag {
				t.Fatalf("%s diagnostic run %s missing from runs list: %s", ingress.name, diagRunID, runsRaw)
			}

			// status on the diagnostic-only run: no publication_receipt, and reasons[].message is Mac-local only!
			stBody, _, stRaw := mulgaeInvoke(t, ingress.b, mulgaeRequestFor(wsDiag, "status", &clirunner.ReadParams{RunID: diagRunID}), http.StatusOK)
			e27AssertNoMulgaeLeaks(t, ingress.name+" diagnostic status", stRaw, mg.root, h.root, projDiag)
			stData := stBody["data"].(map[string]any)
			if stData["kind"] != "diagnostic_status_read" || stData["diagnostic_only"] != true {
				t.Fatalf("%s diagnostic status mismatch: %s", ingress.name, stRaw)
			}
			if _, hasReceipt := stData["publication_receipt"]; hasReceipt {
				t.Fatalf("%s diagnostic status exposed publication_receipt: %s", ingress.name, stRaw)
			}
			reasons, _ := stData["reasons"].([]any)
			if len(reasons) == 0 {
				t.Fatalf("%s diagnostic status returned no reasons: %s", ingress.name, stRaw)
			}
			sawMessage := false
			for _, r := range reasons {
				rm, _ := r.(map[string]any)
				if msg, ok := rm["message"].(string); ok && msg != "" {
					sawMessage = true
				}
			}
			if ingress.local && !sawMessage {
				t.Fatalf("%s diagnostic status missing Mac-local reasons[].message: %s", ingress.name, stRaw)
			}
			if !ingress.local && sawMessage {
				t.Fatalf("%s diagnostic status leaked reasons[].message on remote ingress: %s", ingress.name, stRaw)
			}
		}
	})

	t.Run("CadenceFloorAndR225Isolation", func(t *testing.T) {
		h := newE27Haepari(t, haepariSrc)
		h.start(t)
		h.registerResources(t)

		mg := newE27MulgaeEnv(t, mulgaeSrc, bins)
		grok := mg.installGrok(t, "grok-cad", e27GrokConfig{
			Mode:         "success",
			FindingTitle: "E27 cadence finding",
			ReportNote:   "Verified E27 cadence prose.",
		})
		proj := mg.initGitProject(t, h, "proj-cad", grok)
		rev := mg.startReviewAsync(t, h, proj, "aq:e27:task:cadence-r225")
		_, runID, _ := rev.wait(t, "cadence project real mulgae review")

		shim, traceFile := mg.traceShim(t, "mulgae-cadence")
		f := e27MulgaePlatform(t, mg.wsRoot)
		wsID := f.register(t, "proj-cad")
		f.desktop.save(t, haepariRegistration(h.root, h.installation))
		f.desktop.save(t, e27MulgaeRegistration(shim, wsID))
		platformRow(t, f.remote.list(t, "haepari", ""), domain.ToolHaepari, domain.ToolCompatible)
		platformRow(t, f.remote.list(t, "mulgae", wsID), domain.ToolMulgae, domain.ToolCompatible)

		// 1. Verify 30s `runs list` cadence floor across Invoke & Watch reconnects.
		baseTrace := len(e27ReadTrace(t, traceFile))
		firstRuns, _, _ := mulgaeInvoke(t, f.local, mulgaeRequestFor(wsID, "runs list", nil), http.StatusOK)
		secondRuns, _, _ := mulgaeInvoke(t, f.remote, mulgaeRequestFor(wsID, "runs list", nil), http.StatusOK)
		if firstRuns["observed_at"] != secondRuns["observed_at"] {
			t.Fatalf("runs list floor missed: first=%v second=%v", firstRuns["observed_at"], secondRuns["observed_at"])
		}
		for range 2 {
			w := f.local.openCockpitWatch(t, map[string]any{"tool": "mulgae", "workspace": wsID, "focus": "focused"}, 30*time.Second)
			fr := w.until(t, func(frame fanin.Frame) bool {
				return frame.Tool == domain.ToolMulgae && frame.Source == "mulgae.runs" && frame.State == "current"
			})
			w.close()
			if fr.ObservedAt == nil {
				t.Fatalf("Watch runs snapshot missing observed_at: %+v", fr)
			}
		}
		f.clock.advance(29 * time.Second)
		mulgaeInvoke(t, f.local, mulgaeRequestFor(wsID, "runs list", nil), http.StatusOK)
		if got := e27CountTracePrefix(e27ReadTrace(t, traceFile)[baseTrace:], "runs list "); got != 1 {
			t.Fatalf("runs list invoked %d times inside 30s floor, want 1", got)
		}
		f.clock.advance(2 * time.Second) // 31s elapsed -> next Invoke refreshes
		mulgaeInvoke(t, f.local, mulgaeRequestFor(wsID, "runs list", nil), http.StatusOK)
		if got := e27CountTracePrefix(e27ReadTrace(t, traceFile)[baseTrace:], "runs list "); got != 2 {
			t.Fatalf("runs list invoked %d times after 30s floor, want 2", got)
		}

		// 2. Verify 10s `status` cadence floor across Invoke & Watch reconnects.
		baseStatus := len(e27ReadTrace(t, traceFile))
		statusReq := mulgaeRequestFor(wsID, "status", &clirunner.ReadParams{RunID: runID})
		firstStatus, _, _ := mulgaeInvoke(t, f.local, statusReq, http.StatusOK)
		secondStatus, _, _ := mulgaeInvoke(t, f.remote, statusReq, http.StatusOK)
		if firstStatus["observed_at"] != secondStatus["observed_at"] {
			t.Fatalf("status floor missed: first=%v second=%v", firstStatus["observed_at"], secondStatus["observed_at"])
		}
		receipt, _ := firstStatus["data"].(map[string]any)["publication_receipt"].(string)
		if !domain.MulgaeDigest(receipt) {
			t.Fatalf("status missing committed publication_receipt: %v", firstStatus)
		}
		for range 2 {
			w := f.remote.openCockpitWatch(t, map[string]any{"tool": "mulgae", "workspace": wsID, "review": runID, "focus": "focused"}, 30*time.Second)
			fr := w.until(t, func(frame fanin.Frame) bool {
				return frame.Tool == domain.ToolMulgae && frame.Source == "mulgae.status" && frame.State == "current"
			})
			w.close()
			if fr.ObservedAt == nil {
				t.Fatalf("Watch status snapshot missing observed_at: %+v", fr)
			}
		}
		f.clock.advance(9 * time.Second)
		mulgaeInvoke(t, f.local, statusReq, http.StatusOK)
		if got := e27CountTracePrefix(e27ReadTrace(t, traceFile)[baseStatus:], "status "); got != 1 {
			t.Fatalf("status invoked %d times inside 10s floor, want 1", got)
		}
		f.clock.advance(2 * time.Second) // 11s elapsed -> next Invoke refreshes
		mulgaeInvoke(t, f.local, statusReq, http.StatusOK)
		if got := e27CountTracePrefix(e27ReadTrace(t, traceFile)[baseStatus:], "status "); got != 2 {
			t.Fatalf("status invoked %d times after 10s floor, want 2", got)
		}

		// 3. R2-25 Isolation: stop real Haepari v0.1.2 controller and verify Mulgae
		//    Reviews continues working cleanly on fresh uncached reads across both ingresses.
		h.stop(false)
		platformRow(t, f.remote.list(t, "haepari", ""), domain.ToolHaepari, domain.ToolUnavailable)
		f.remote.invoke(t, router.Request{Tool: domain.ToolHaepari, Operation: "resources.list"}, http.StatusBadGateway)

		// Advance past 30s floor so Mulgae MUST spawn fresh real reads while Haepari is down.
		f.clock.advance(35 * time.Second)
		traceBeforeR225 := len(e27ReadTrace(t, traceFile))
		for _, ingress := range []struct {
			name string
			b    platformBrowser
		}{{"local", f.local}, {"remote", f.remote}} {
			_, _, rRaw := mulgaeInvoke(t, ingress.b, mulgaeRequestFor(wsID, "runs list", nil), http.StatusOK)
			e27AssertNoMulgaeLeaks(t, "R2-25 "+ingress.name+" runs list", rRaw, mg.root, h.root)
			_, _, sRaw := mulgaeInvoke(t, ingress.b, statusReq, http.StatusOK)
			e27AssertNoMulgaeLeaks(t, "R2-25 "+ingress.name+" status", sRaw, mg.root, h.root)
			_, _, iRaw := mulgaeInvoke(t, ingress.b, mulgaeRequestFor(wsID, "inspect", &clirunner.ReadParams{RunID: runID, PublicationReceipt: receipt}), http.StatusOK)
			e27AssertNoMulgaeLeaks(t, "R2-25 "+ingress.name+" inspect", iRaw, mg.root, h.root)
			_, _, fRaw := mulgaeInvoke(t, ingress.b, mulgaeRequestFor(wsID, "findings", &clirunner.ReadParams{RunID: runID, PublicationReceipt: receipt, Severity: "low"}), http.StatusOK)
			e27AssertNoMulgaeLeaks(t, "R2-25 "+ingress.name+" findings", fRaw, mg.root, h.root)
		}
		_, _, rrRaw := mulgaeInvoke(t, f.local, mulgaeRequestFor(wsID, "read-report", &clirunner.ReadParams{RunID: runID, Role: "logic", PublicationReceipt: receipt}), http.StatusOK)
		e27AssertNoMulgaeLeaks(t, "R2-25 local read-report", rrRaw, mg.root, h.root)

		r225Watch := f.remote.openCockpitWatch(t, map[string]any{"tool": "mulgae", "workspace": wsID, "review": runID, "focus": "focused"}, 30*time.Second)
		r225Watch.until(t, func(frame fanin.Frame) bool {
			return frame.Tool == domain.ToolMulgae && frame.Source == "mulgae.status" && frame.State == "current"
		})
		r225Watch.close()

		r225Calls := e27ReadTrace(t, traceFile)[traceBeforeR225:]
		if e27CountTracePrefix(r225Calls, "runs list ") < 1 || e27CountTracePrefix(r225Calls, "status ") < 1 {
			t.Fatalf("R2-25 did not execute fresh real Mulgae reads while Haepari was stopped: %v", r225Calls)
		}
		platformRow(t, f.remote.list(t, "mulgae", wsID), domain.ToolMulgae, domain.ToolCompatible)
	})
}

func e27MinimalParams(readID string) clirunner.ReadParams {
	switch readID {
	case "status":
		return clirunner.ReadParams{RunID: reviews.RunA}
	case "inspect":
		return clirunner.ReadParams{RunID: reviews.RunA, PublicationReceipt: reviews.ReceiptA}
	case "findings":
		return clirunner.ReadParams{RunID: reviews.RunA, PublicationReceipt: reviews.ReceiptA, Severity: "low"}
	case "read-finding":
		return clirunner.ReadParams{RunID: reviews.RunA, FindingID: "F001", PublicationReceipt: reviews.ReceiptA}
	case "read-report":
		return clirunner.ReadParams{RunID: reviews.RunA, Role: "logic", PublicationReceipt: reviews.ReceiptA}
	default:
		return clirunner.ReadParams{}
	}
}

func assertVerifiedMulgaeContent(t *testing.T, label string, data map[string]any, wantSubstring string) {
	t.Helper()
	content, ok := data["content"].(string)
	if !ok || !strings.Contains(content, wantSubstring) {
		t.Fatalf("%s content missing %q: %v", label, wantSubstring, data)
	}
	wantSHA, _ := data["content_sha256"].(string)
	if !domain.MulgaeDigest(wantSHA) {
		t.Fatalf("%s invalid content_sha256 %q", label, wantSHA)
	}
	sum := sha256.Sum256([]byte(content))
	gotSHA := "sha256:" + hex.EncodeToString(sum[:])
	if gotSHA != wantSHA {
		t.Fatalf("%s content SHA-256 = %s, want %s", label, gotSHA, wantSHA)
	}
}

func waitUntil(t *testing.T, timeout time.Duration, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out after %s waiting for %s", timeout, what)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func readE27Diagnostics(project string, stdout []byte) string {
	var env struct {
		Result struct {
			SessionID string `json:"session_id"`
			RunID     string `json:"run_id"`
		} `json:"result"`
	}
	if json.Unmarshal(stdout, &env) != nil || env.Result.SessionID == "" || env.Result.RunID == "" {
		return "<none>"
	}
	diagDir := filepath.Join(project, ".mulgae", "diagnostics", env.Result.SessionID, env.Result.RunID)
	var out strings.Builder
	if raw, err := os.ReadFile(filepath.Join(diagDir, "mulgae-runtime.jsonl")); err == nil {
		out.Write(raw)
	}
	_ = filepath.WalkDir(diagDir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Base(path) == "mulgae-runtime.jsonl" {
			return nil
		}
		if raw, rerr := os.ReadFile(path); rerr == nil {
			out.WriteString("\n--- " + path + " ---\n")
			out.Write(raw)
		}
		return nil
	})
	return out.String()
}

// e27FakeHerdrCoreSource is a minimal deterministic herdr-core JSON-RPC 2.0
// Unix socket daemon supporting Mulgae's terminal provider protocol with zero
// external host state and clean pane teardown.
const e27FakeHerdrCoreSource = `package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

type coreInfo struct {
	ID   string ` + "`json:\"id\"`" + `
	Name string ` + "`json:\"name\"`" + `
}

type terminalStatus struct {
	State string ` + "`json:\"state\"`" + `
	Kind  string ` + "`json:\"kind,omitempty\"`" + `
}

type terminal struct {
	Address    string            ` + "`json:\"address\"`" + `
	Argv       []string          ` + "`json:\"argv\"`" + `
	CWD        string            ` + "`json:\"cwd\"`" + `
	State      string            ` + "`json:\"state\"`" + `
	Labels     map[string]string ` + "`json:\"labels\"`" + `
	PID        *uint32           ` + "`json:\"pid,omitempty\"`" + `
	ExitCode   *int32            ` + "`json:\"exit_code,omitempty\"`" + `
	Signal     *int32            ` + "`json:\"signal,omitempty\"`" + `
	Reported   bool              ` + "`json:\"reported\"`" + `
	Status     *terminalStatus   ` + "`json:\"status,omitempty\"`" + `
	StatusMS   *uint64           ` + "`json:\"status_ms,omitempty\"`" + `
	Turn       uint64            ` + "`json:\"turn\"`" + `
	CreatedMS  uint64            ` + "`json:\"created_ms\"`" + `
	FinishedMS *uint64           ` + "`json:\"finished_ms,omitempty\"`" + `
	Screen     string            ` + "`json:\"screen\"`" + `
}

type waitResult struct {
	Terminal string       ` + "`json:\"terminal\"`" + `
	Ended    bool         ` + "`json:\"ended\"`" + `
	Reason   string       ` + "`json:\"reason\"`" + `
	Status   *string      ` + "`json:\"status,omitempty\"`" + `
	Turn     uint64       ` + "`json:\"turn\"`" + `
	ExitCode *int32       ` + "`json:\"exit_code,omitempty\"`" + `
	Signal   *int32       ` + "`json:\"signal,omitempty\"`" + `
	Children []waitResult ` + "`json:\"children\"`" + `
}

type pane struct {
	term   terminal
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	done   chan struct{}
	sigMu  sync.Mutex
	reaped bool
}

func (p *pane) signal(sig syscall.Signal) {
	p.sigMu.Lock()
	defer p.sigMu.Unlock()
	if p.reaped || p.cmd == nil || p.cmd.Process == nil {
		return
	}
	_ = p.cmd.Process.Signal(sig)
}

type daemon struct {
	mu       sync.Mutex
	listener net.Listener
	panes    map[string]*pane
	next     int
}

type rpcReq struct {
	ID     json.RawMessage ` + "`json:\"id\"`" + `
	Method string          ` + "`json:\"method\"`" + `
	Params json.RawMessage ` + "`json:\"params\"`" + `
}

func main() {
	if len(os.Args) != 2 || os.Args[1] != "serve" {
		os.Exit(2)
	}
	listener, err := net.Listen("unix", os.Getenv("HC_SOCKET"))
	if err != nil {
		panic(err)
	}
	d := &daemon{listener: listener, panes: make(map[string]*pane)}
	for {
		conn, err := listener.Accept()
		if err != nil {
			d.stopPanes()
			return
		}
		go d.handle(conn)
	}
}

func (d *daemon) handle(conn net.Conn) {
	defer conn.Close()
	var req rpcReq
	if json.NewDecoder(conn).Decode(&req) != nil {
		return
	}
	result, err := d.call(req)
	wire := map[string]any{"jsonrpc": "2.0", "id": req.ID}
	if err != nil {
		wire["error"] = map[string]any{"code": -32000, "message": err.Error(), "data": map[string]string{"kind": err.Error()}}
	} else {
		wire["result"] = result
	}
	_ = json.NewEncoder(conn).Encode(wire)
	if req.Method == "server.stop" {
		_ = d.listener.Close()
	}
}

func (d *daemon) call(req rpcReq) (any, error) {
	switch req.Method {
	case "hello":
		return map[string]any{
			"generation": 1,
			"version":    "0.1.0",
			"core":       coreInfo{ID: "hc", Name: "herdr-core"},
			"methods": []string{
				"hello", "server.status", "server.stop", "terminal.run", "terminal.list",
				"terminal.get", "terminal.kill", "terminal.rm", "terminal.read", "terminal.send", "terminal.wait",
			},
		}, nil
	case "server.status":
		return map[string]any{"version": "0.1.0", "pid": uint32(os.Getpid())}, nil
	case "server.stop":
		return map[string]any{"stopped": true}, nil
	case "terminal.run":
		var params struct {
			Argv   []string          ` + "`json:\"argv\"`" + `
			CWD    string            ` + "`json:\"cwd\"`" + `
			Labels map[string]string ` + "`json:\"labels\"`" + `
		}
		if err := json.Unmarshal(req.Params, &params); err != nil {
			return nil, err
		}
		return d.run(params.Argv, params.CWD, params.Labels)
	case "terminal.list":
		var params struct {
			All    bool              ` + "`json:\"all\"`" + `
			Labels map[string]string ` + "`json:\"labels\"`" + `
		}
		if err := json.Unmarshal(req.Params, &params); err != nil {
			return nil, err
		}
		d.mu.Lock()
		defer d.mu.Unlock()
		list := []terminal{}
		for _, p := range d.panes {
			ok := true
			for k, v := range params.Labels {
				ok = ok && p.term.Labels[k] == v
			}
			if ok && (params.All || p.term.State != "finished") {
				list = append(list, p.term)
			}
		}
		return map[string]any{"terminals": list}, nil
	}

	var params struct {
		Terminal string ` + "`json:\"terminal\"`" + `
		Text     string ` + "`json:\"text\"`" + `
		If       string ` + "`json:\"if\"`" + `
	}
	if err := json.Unmarshal(req.Params, &params); err != nil {
		return nil, err
	}
	d.mu.Lock()
	p, ok := d.panes[params.Terminal]
	if !ok {
		d.mu.Unlock()
		return nil, fmt.Errorf("not_found")
	}
	term := p.term
	d.mu.Unlock()

	switch req.Method {
	case "terminal.get":
		return term, nil
	case "terminal.send":
		if term.State == "finished" {
			return nil, fmt.Errorf("finished")
		}
		if params.If == "idle" && (term.Status == nil || term.Status.State != "idle") {
			return nil, fmt.Errorf("status_mismatch")
		}
		if _, err := fmt.Fprintln(p.stdin, params.Text); err != nil {
			return nil, err
		}
		return map[string]any{"turn": term.Turn + 1}, nil
	case "terminal.wait":
		select {
		case <-p.done:
		case <-time.After(15 * time.Millisecond):
		}
		d.mu.Lock()
		defer d.mu.Unlock()
		term = p.term
		reason := "timeout"
		var status *string
		ended := term.State == "finished"
		if ended {
			reason = "exit"
		} else if term.Status != nil && term.Status.State != "working" {
			reason, status = "status", &term.Status.State
		}
		return waitResult{
			Terminal: term.Address, Ended: ended, Reason: reason, Status: status,
			Turn: term.Turn, ExitCode: term.ExitCode, Signal: term.Signal, Children: []waitResult{},
		}, nil
	case "terminal.kill":
		p.signal(syscall.SIGHUP)
		select {
		case <-p.done:
		case <-time.After(2 * time.Second):
			p.signal(syscall.SIGKILL)
			<-p.done
		}
		d.mu.Lock()
		defer d.mu.Unlock()
		return p.term, nil
	case "terminal.rm":
		if term.State != "finished" {
			return nil, fmt.Errorf("live")
		}
		d.mu.Lock()
		delete(d.panes, term.Address)
		d.mu.Unlock()
		return map[string]any{"removed": term.Address}, nil
	case "terminal.read":
		return map[string]any{"text": term.Screen, "complete": true, "how": "terminal"}, nil
	default:
		return nil, fmt.Errorf("unsupported method %s", req.Method)
	}
}

func (d *daemon) run(argv []string, cwd string, labels map[string]string) (terminal, error) {
	if len(argv) == 0 {
		return terminal{}, fmt.Errorf("missing argv")
	}
	d.mu.Lock()
	d.next++
	id := "e27-" + strconv.Itoa(d.next)
	d.mu.Unlock()

	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Env = append(os.Environ(), "HC_TERMINAL_ID="+id)
	cmd.Dir = cwd
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 0}
	master, slave, err := openPTY()
	if err != nil {
		return terminal{}, err
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = slave, slave, slave
	started := uint64(time.Now().UnixMilli())
	err = cmd.Start()
	_ = slave.Close()
	if err != nil {
		_ = master.Close()
		return terminal{}, err
	}
	d.mu.Lock()
	pid := uint32(cmd.Process.Pid)
	term := terminal{Address: id, Argv: argv, CWD: cwd, State: "running", Labels: labels, PID: &pid, CreatedMS: started}
	p := &pane{term: term, cmd: cmd, stdin: master, done: make(chan struct{})}
	d.panes[id] = p
	d.mu.Unlock()

	outDone := make(chan struct{})
	go func() {
		defer close(outDone)
		defer master.Close()
		scanner := bufio.NewScanner(master)
		scanner.Buffer(make([]byte, 4096), 4<<20)
		for scanner.Scan() {
			d.ingest(p, scanner.Text())
		}
	}()
	go func() {
		_ = cmd.Wait()
		p.sigMu.Lock()
		p.reaped = true
		p.sigMu.Unlock()
		<-outDone
		d.mu.Lock()
		defer d.mu.Unlock()
		p.term.State, p.term.PID = "finished", nil
		if st, ok := cmd.ProcessState.Sys().(syscall.WaitStatus); ok && st.Signaled() {
			sig := int32(st.Signal())
			p.term.Signal = &sig
		} else {
			exit := int32(cmd.ProcessState.ExitCode())
			p.term.ExitCode = &exit
		}
		now := uint64(time.Now().UnixMilli())
		p.term.FinishedMS = &now
		close(p.done)
	}()
	return term, nil
}

func (d *daemon) ingest(p *pane, line string) {
	if rest, ok := strings.CutPrefix(line, "E27_BARRIER "); ok {
		parts := strings.SplitN(rest, " ", 2)
		if len(parts) == 2 {
			entered, release := parts[0], parts[1]
			go func() {
				_ = os.WriteFile(entered, []byte("entered\n"), 0o600)
				deadline := time.Now().Add(90 * time.Second)
				for time.Now().Before(deadline) {
					if _, err := os.Stat(release); err == nil {
						break
					}
					select {
					case <-p.done:
						return
					case <-time.After(25 * time.Millisecond):
					}
				}
				_, _ = fmt.Fprintln(p.stdin, "go")
			}()
		}
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	var st terminalStatus
	switch line {
	case "MULGAE_FIXTURE_IDLE":
		st.State = "idle"
	case "MULGAE_FIXTURE_WORKING":
		st.State = "working"
	case "MULGAE_FIXTURE_DONE":
		st.State = "done"
		p.term.Turn++
	case "MULGAE_FIXTURE_BLOCKED_AUTH":
		st.State, st.Kind = "blocked", "auth"
	case "MULGAE_FIXTURE_ERROR":
		st.State = "error"
	default:
		p.term.Screen += line + "\n"
		return
	}
	now := uint64(time.Now().UnixMilli())
	p.term.Reported, p.term.Status, p.term.StatusMS = true, &st, &now
}

func (d *daemon) stopPanes() {
	d.mu.Lock()
	panes := make([]*pane, 0, len(d.panes))
	for _, p := range d.panes {
		panes = append(panes, p)
	}
	d.mu.Unlock()
	for _, p := range panes {
		p.signal(syscall.SIGKILL)
	}
	for _, p := range panes {
		<-p.done
	}
}

func openPTY() (*os.File, *os.File, error) {
	fd, err := unix.Open("/dev/ptmx", unix.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, nil, err
	}
	master := os.NewFile(uintptr(fd), "e27-pty")
	fail := func(err error) (*os.File, *os.File, error) {
		_ = master.Close()
		return nil, nil, err
	}
	for _, req := range []uintptr{unix.TIOCPTYGRANT, unix.TIOCPTYUNLK} {
		if _, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), req, 0); errno != 0 {
			return fail(errno)
		}
	}
	var name [128]byte
	if _, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), unix.TIOCPTYGNAME, uintptr(unsafe.Pointer(&name[0]))); errno != 0 {
		return fail(errno)
	}
	path, _, _ := strings.Cut(string(name[:]), "\x00")
	slaveFD, err := unix.Open(path, unix.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC, 0)
	if err != nil {
		return fail(err)
	}
	return master, os.NewFile(uintptr(slaveFD), path), nil
}
`

// e27FakeGrokSource is a deterministic offline Grok terminal provider fixture
// configured via <executable>.json. It supports qualification challenges,
// barrier-paused lock contention reviews, verified findings/reports, and
// deterministic login failures (for diagnostic-only runs).
const e27FakeGrokSource = `package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"

	"golang.org/x/sys/unix"
)

type cfg struct {
	Mode         string ` + "`json:\"mode\"`" + `
	EnteredFile  string ` + "`json:\"entered_file\"`" + `
	ReleaseFile  string ` + "`json:\"release_file\"`" + `
	FindingTitle string ` + "`json:\"finding_title\"`" + `
	ReportNote   string ` + "`json:\"report_note\"`" + `
}

var (
	inputPaths   = regexp.MustCompile(` + "`at (/\\S+) (?:using|from).*? to (/\\S+)`" + `)
	noncePattern = regexp.MustCompile(` + "`(?m)^MULGAE_COMPLETE:[0-9a-f]+$`" + `)
)

func loadCfg() cfg {
	c := cfg{Mode: "success", FindingTitle: "E27 logic state check", ReportNote: "Verified E27 report prose."}
	exe, err := os.Executable()
	if err != nil {
		return c
	}
	raw, err := os.ReadFile(exe + ".json")
	if err != nil {
		return c
	}
	_ = json.Unmarshal(raw, &c)
	if c.Mode == "" {
		c.Mode = "success"
	}
	if c.FindingTitle == "" {
		c.FindingTitle = "E27 logic state check"
	}
	if c.ReportNote == "" {
		c.ReportNote = "Verified E27 report prose."
	}
	return c
}

func main() {
	if len(os.Args) == 2 && os.Args[1] == "--version" {
		fmt.Println("grok 1.0.89 (abcdef123456)")
		return
	}
	c := loadCfg()
	fd := int(os.Stdin.Fd())
	term, err := unix.IoctlGetTermios(fd, unix.TIOCGETA)
	if err != nil {
		panic(err)
	}
	term.Lflag &^= unix.ICANON | unix.ECHO
	term.Cc[unix.VMIN], term.Cc[unix.VTIME] = 1, 0
	if err := unix.IoctlSetTermios(fd, unix.TIOCSETA, term); err != nil {
		panic(err)
	}
	fmt.Println("MULGAE_FIXTURE_IDLE")
	input := bufio.NewReader(os.Stdin)
	line, err := input.ReadString('\n')
	if err != nil {
		panic(err)
	}
	paths := inputPaths.FindStringSubmatch(line)
	if len(paths) != 3 {
		panic("fixture terminal launch missing prompt/output paths")
	}
	prompt, err := os.ReadFile(paths[1])
	if err != nil {
		panic(err)
	}
	fmt.Println("MULGAE_FIXTURE_WORKING")

	qualification := strings.HasSuffix(paths[2], "/probe.json")
	if qualification {
		if c.Mode == "login" {
			fmt.Println("auth.login_required")
			fmt.Println("MULGAE_FIXTURE_ERROR")
			_, _ = input.ReadString('\n')
			return
		}
		fields := map[string]string{}
		for _, ln := range strings.Split(string(prompt), "\n") {
			k, v, ok := strings.Cut(ln, "=")
			if ok && (k == "root" || k == "link" || k == "role") {
				fields[k] = v
			}
		}
		if len(fields) != 3 {
			panic("missing qualification challenge")
		}
		body, err := json.Marshal(struct {
			Root string ` + "`json:\"root\"`" + `
			Link string ` + "`json:\"link\"`" + `
			Role string ` + "`json:\"role\"`" + `
		}{fields["root"], fields["link"], fields["role"]})
		if err != nil {
			panic(err)
		}
		if err := os.WriteFile(paths[2], append(body, '\n'), 0o600); err != nil {
			panic(err)
		}
		fmt.Println("MULGAE_FIXTURE_DONE")
		_, _ = input.ReadString('\n')
		return
	}

	isExtraction := strings.HasSuffix(paths[2], "/extraction.json")
	if !isExtraction && c.EnteredFile != "" && c.ReleaseFile != "" {
		fmt.Printf("E27_BARRIER %s %s\n", c.EnteredFile, c.ReleaseFile)
		_, _ = input.ReadString('\n')
	}

	reviewObj := map[string]any{
		"schema_version": "mulgae-provider-review-output.v1",
		"summary":        "Deterministic E27 logic review summary.",
		"completeness":   "complete",
		"limitations":    []any{},
		"findings": []any{
			map[string]any{
				"severity":    "low",
				"title":       c.FindingTitle,
				"description": "Deterministic finding produced during E27-T4 qualification.",
				"evidence": []any{
					map[string]any{
						"current": map[string]any{
							"path":       "review.go",
							"line_start": 3,
							"line_end":   3,
							"side":       "head",
							"quote":      "const state = \"after\"\n",
						},
					},
				},
				"recommendation": "Keep the verified state transition.",
				"confidence":     "high",
			},
		},
	}
	reviewBytes, err := json.Marshal(reviewObj)
	if err != nil {
		panic(err)
	}
	fence := strings.Repeat(string(rune(96)), 3)
	output := "# logic role report\n\n" + c.ReportNote + "\n\n" + fence + "json\n" + string(reviewBytes) + "\n" + fence
	if isExtraction {
		output = string(reviewBytes)
	}
	nonce := noncePattern.Find(prompt)
	if len(nonce) == 0 {
		panic("review or extraction expected completion nonce")
	}
	output += "\n" + string(nonce) + "\n"
	if err := os.WriteFile(paths[2], []byte(output), 0o600); err != nil {
		panic(err)
	}
	fmt.Println("MULGAE_FIXTURE_DONE")
	_, _ = input.ReadString('\n')
}
`
