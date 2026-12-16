package host

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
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
	"syscall"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/fanin"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	"github.com/rootkernel/gul/internal/domain"
	"github.com/rootkernel/gul/test/acceptance/checks"
	"github.com/rootkernel/gul/test/acceptance/resources"
)

// E27-T3 real-binary qualification against the official released Haepari v0.1.2
// binary (commit ddea3fcc4b15371af27aa311af45973462beb067).
//
// Runs only when GUL_E27_HAEPARI_BIN is set to an executable matching the
// pinned SHA-256 below (skips cleanly when unset; fails closed on wrong path
// or digest). Every run uses strictly isolated /private/tmp/gul-e27-hp-* roots
// (D52) and never touches ~/.haepari*, ~/.local/bin/haepari, ~/.dolgorae, or
// ~/.sorage.
//
// G-24 disclosure: per-Job event-stream `resync` (Ledger.PurgeEventsThrough)
// remains fixture-only / unverified on real Haepari v0.1.2 because no public
// v0.1.2 trigger invokes Ledger.PurgeEventsThrough (covered on fixtures by
// TestCockpitHaepariJobStreamFaults and TestHaepariPurgedJobIsPerSourceReplacement).
// The public path for a purged Job on real v0.1.2 is RESULT_UNAVAILABLE.
var e27HaepariV012 = checks.BinaryPin{
	Env:    "GUL_E27_HAEPARI_BIN",
	SHA256: "cfd557f6182adcc11bba7e1f132b934aa22363c0c3b37f81937d323a68db4cc5",
}

const (
	e27RepoRefA    = "aq:git:repo:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	e27MulgaeRun   = "aq:mulgae:run:e27-run-001"
	e27LockReqRef  = "aq:haepari:lock-request:abcdef0123456789abcdef0123456789"
	e27WrongInstID = "local-0000000000000000"
)

// e27Haepari manages one isolated foreground Haepari v0.1.2 controller and its
// copied, re-hashed binary under private /private/tmp/gul-e27-* directories.
type e27Haepari struct {
	t            *testing.T
	homeTmp      string
	rootTmp      string
	home         string
	root         string
	socket       string
	binary       string
	installation string

	mu     sync.Mutex
	cmd    *exec.Cmd
	exited chan struct{}
	output bytes.Buffer
	client *http.Client
}

func newE27Haepari(t *testing.T, source string) *e27Haepari {
	t.Helper()
	h := &e27Haepari{t: t}

	homeTmp, err := os.MkdirTemp("/tmp", "gul-e27-hph-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(homeTmp) })
	if err := os.Chmod(homeTmp, 0o700); err != nil {
		t.Fatal(err)
	}

	rootTmp, err := os.MkdirTemp("/tmp", "gul-e27-hp-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(rootTmp) })
	if err := os.Chmod(rootTmp, 0o700); err != nil {
		t.Fatal(err)
	}

	h.homeTmp, h.rootTmp = homeTmp, rootTmp
	if h.home, err = filepath.EvalSymlinks(homeTmp); err != nil {
		t.Fatal(err)
	}
	if h.root, err = filepath.EvalSymlinks(rootTmp); err != nil {
		t.Fatal(err)
	}
	h.socket = filepath.Join(h.root, "control.sock")
	if !strings.HasPrefix(h.root, "/private/tmp/gul-e27-hp-") || !strings.HasPrefix(h.home, "/private/tmp/gul-e27-hph-") {
		t.Fatalf("isolated paths not under /private/tmp/gul-e27-*: root=%q home=%q", h.root, h.home)
	}
	if len(h.socket) > 103 {
		t.Fatalf("isolated socket %q exceeds 103 bytes (%d)", h.socket, len(h.socket))
	}

	binDir := filepath.Join(h.home, "bin")
	if err := os.Mkdir(binDir, 0o700); err != nil {
		t.Fatal(err)
	}
	h.binary = filepath.Join(binDir, "haepari")
	h.copyBinary(t, source)

	h.client = &http.Client{
		Transport: &http.Transport{
			DisableKeepAlives: true,
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, "unix", h.socket)
			},
		},
	}
	t.Cleanup(func() { h.stop(true) })
	return h
}

func (h *e27Haepari) copyBinary(t *testing.T, source string) {
	t.Helper()
	in, err := os.Open(source)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	out, err := os.OpenFile(h.binary, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o700)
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
	if got := hex.EncodeToString(sum.Sum(nil)); got != e27HaepariV012.SHA256 {
		t.Fatalf("copied haepari SHA-256 = %s, want %s", got, e27HaepariV012.SHA256)
	}
	raw, err := os.ReadFile(h.binary)
	if err != nil {
		t.Fatal(err)
	}
	if digest := sha256.Sum256(raw); hex.EncodeToString(digest[:]) != e27HaepariV012.SHA256 {
		t.Fatal("copied haepari binary changed after copy")
	}
}

// environment builds a minimal isolated child environment with HAEPARI_HOME
// set explicitly, the isolated binary directory prepended to PATH, and all
// ambient lock/context variables excluded (D52).
func (h *e27Haepari) environment() []string {
	env := []string{
		"HOME=" + h.home,
		"TMPDIR=" + h.home,
		"HAEPARI_HOME=" + h.root,
		"PATH=" + filepath.Dir(h.binary) + ":/usr/bin:/bin",
	}
	for _, entry := range env {
		key, _, _ := strings.Cut(entry, "=")
		switch key {
		case "HAEPARI_LOCK_GRANT", "HAEPARI_PARENT_CONTEXT", "AQUARIUM_CONTEXT":
			h.t.Fatalf("forbidden variable %s in isolated environment", key)
		}
		if strings.HasPrefix(key, "HAEPARI_") && key != "HAEPARI_HOME" {
			h.t.Fatalf("unexpected %s in isolated environment", key)
		}
	}
	return env
}

func (h *e27Haepari) start(t *testing.T) {
	t.Helper()
	h.mu.Lock()
	if h.cmd != nil {
		h.mu.Unlock()
		t.Fatal("isolated Haepari controller is already running")
	}
	h.output.Reset()
	cmd := exec.Command(h.binary, "daemon", "run", "--backend", "local", "--root", h.root)
	cmd.Env = h.environment()
	cmd.Dir = h.home
	cmd.Stdout = &h.output
	cmd.Stderr = &h.output
	if err := cmd.Start(); err != nil {
		h.mu.Unlock()
		t.Fatal(err)
	}
	exited := make(chan struct{})
	h.cmd = cmd
	h.exited = exited
	h.mu.Unlock()

	go func() {
		_ = cmd.Wait()
		close(exited)
	}()

	deadline := time.Now().Add(10 * time.Second)
	for {
		if info, err := os.Lstat(h.socket); err == nil && info.Mode()&os.ModeSocket != 0 {
			if conn, dialErr := (&net.Dialer{Timeout: 500 * time.Millisecond}).Dial("unix", h.socket); dialErr == nil {
				_ = conn.Close()
				break
			}
		}
		select {
		case <-exited:
			h.mu.Lock()
			out := h.output.String()
			h.cmd = nil
			h.mu.Unlock()
			t.Fatalf("isolated Haepari v0.1.2 exited prematurely: %s", out)
		case <-time.After(20 * time.Millisecond):
		}
		if time.Now().After(deadline) {
			t.Fatalf("isolated Haepari socket %q did not become ready within 10s", h.socket)
		}
	}

	// Read installation_id via the documented operator CLI command (`haepari locks list --json`).
	locks := h.cliEnvelope(t, "locks", "list", "--json")
	id, _ := locks["installation_id"].(string)
	if id == "" {
		t.Fatalf("haepari locks list --json returned no installation_id: %v", locks)
	}
	if h.installation != "" && h.installation != id {
		t.Fatalf("installation_id changed across restart: got %q, want %q", id, h.installation)
	}
	h.installation = id
}

func (h *e27Haepari) stop(cancelJobs bool) {
	h.mu.Lock()
	cmd, exited := h.cmd, h.exited
	h.mu.Unlock()
	if cmd == nil || cmd.Process == nil {
		return
	}
	select {
	case <-exited:
	default:
		if cancelJobs {
			h.cancelRunning()
		}
		_ = cmd.Process.Signal(syscall.SIGTERM)
		select {
		case <-exited:
		case <-time.After(10 * time.Second):
			_ = cmd.Process.Kill()
			<-exited
		}
	}
	h.mu.Lock()
	if h.cmd == cmd {
		h.cmd = nil
	}
	h.mu.Unlock()
	if leaked := h.scanLeaked(); len(leaked) != 0 {
		h.t.Errorf("isolated Haepari processes outlived controller: %v", leaked)
	}
}

func (h *e27Haepari) cancelRunning() {
	out, err := h.cliRaw("jobs", "list", "--json")
	if err != nil {
		return
	}
	var env struct {
		OK   bool `json:"ok"`
		Data struct {
			Jobs []struct {
				Receipt struct {
					JobID       string `json:"job_id"`
					JobRevision int64  `json:"job_revision"`
					JobState    string `json:"job_state"`
				} `json:"receipt"`
			} `json:"jobs"`
		} `json:"data"`
	}
	if json.Unmarshal(out, &env) != nil || !env.OK {
		return
	}
	for _, job := range env.Data.Jobs {
		r := job.Receipt
		if r.JobState == "finished" {
			continue
		}
		if _, err := h.cliRaw("cancel", r.JobID, "--expected-revision", strconv.FormatInt(r.JobRevision, 10), "--json"); err != nil {
			continue
		}
		_, err := h.cliRaw("wait", r.JobID, "--timeout", "30s", "--json")
		var exit *exec.ExitError
		if err != nil && (!errors.As(err, &exit) || !slices.Contains([]int{1, 3, 4}, exit.ExitCode())) {
			h.t.Errorf("wait for cancelled %s: %v", r.JobID, err)
		}
	}
}

func (h *e27Haepari) scanLeaked() []string {
	out, err := exec.Command("/bin/ps", "-axo", "pid=,command=").Output()
	if err != nil {
		h.t.Errorf("process scan: %v", err)
		return nil
	}
	markers := []string{h.binary, h.root, h.home, h.rootTmp, h.homeTmp}
	var leaked []string
	for line := range strings.Lines(string(out)) {
		fields := strings.Fields(line)
		if len(fields) < 2 || !slices.ContainsFunc(markers, func(m string) bool { return strings.Contains(line, m) }) {
			continue
		}
		if pid, err := strconv.Atoi(fields[0]); err == nil && pid != os.Getpid() {
			leaked = append(leaked, strings.TrimSpace(line))
		}
	}
	return leaked
}

func (h *e27Haepari) cliRaw(args ...string) ([]byte, error) {
	if len(args) == 0 || args[0] == "service" || args[0] == "daemon" {
		h.t.Fatalf("refused isolated CLI subcommand %v", args)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, h.binary, args...)
	cmd.Env = h.environment()
	cmd.Dir = h.home
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		err = fmt.Errorf("haepari %v: %w: stdout=%s stderr=%s", args, err, out, stderr.Bytes())
	}
	return out, err
}

func (h *e27Haepari) cliEnvelope(t *testing.T, args ...string) map[string]any {
	t.Helper()
	out, err := h.cliRaw(args...)
	if err != nil {
		t.Fatal(err)
	}
	var env struct {
		OK   bool           `json:"ok"`
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(out, &env); err != nil || !env.OK {
		t.Fatalf("haepari %v envelope: %s", args, out)
	}
	return env.Data
}

func (h *e27Haepari) writeJSON(t *testing.T, name string, value any) string {
	t.Helper()
	raw, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(h.home, name)
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func (h *e27Haepari) registerResources(t *testing.T) {
	t.Helper()
	localRes := map[string]any{
		"schema":         "haepari.resource/v1",
		"id":             "e27-local",
		"kind":           "local",
		"execution_mode": "managed",
		"capacity":       2,
		"revision":       1,
		"adapter":        map[string]any{"qualification_reference": "haepari-package-example"},
		"cleanup":        map[string]any{"policy_reference": "owned-workspace"},
	}
	lockRes := map[string]any{
		"schema":           "haepari.resource/v1",
		"kind":             "lock",
		"id":               "mulgae-review",
		"capacity":         1,
		"liveness_seconds": 120,
		"max_hold_seconds": 21600,
	}
	h.cliEnvelope(t, "resource", "register", "--file", h.writeJSON(t, "res-local.json", localRes), "--json")
	h.cliEnvelope(t, "resource", "register", "--file", h.writeJSON(t, "res-lock.json", lockRes), "--json")
}

func (h *e27Haepari) writeJobBundle(t *testing.T) string {
	t.Helper()
	bundle := filepath.Join(h.home, "bundle")
	if err := os.MkdirAll(filepath.Join(bundle, "source"), 0o700); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{
		"input.txt":    "e27 haepari v0.1.2 qualification\n",
		"scenarios.md": "# E27 Scenarios\n\n## e27-check\n\nObserve active manual job.\n",
	} {
		if err := os.WriteFile(filepath.Join(bundle, "source", name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return bundle
}

func e27TreeDigest(t *testing.T, root string, selected []string) string {
	t.Helper()
	digest := sha256.New()
	digest.Write([]byte("haepari-tree-sha256/v1\x00"))
	for _, name := range slices.Sorted(slices.Values(selected)) {
		p := filepath.Join(root, name)
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		var execFlag byte
		if info.Mode()&0o111 != 0 {
			execFlag = 1
		}
		sum := sha256.Sum256(raw)
		digest.Write(binary.BigEndian.AppendUint64(nil, uint64(len(name))))
		digest.Write([]byte(name))
		digest.Write([]byte{execFlag})
		digest.Write(binary.BigEndian.AppendUint64(nil, uint64(len(raw))))
		digest.Write(sum[:])
	}
	return hex.EncodeToString(digest.Sum(nil))
}

func (h *e27Haepari) submitJob(t *testing.T, bundle, mode, requestKey string, refs ...string) string {
	t.Helper()
	selected := []string{"source/input.txt"}
	deadlines := map[string]any{
		"queue_seconds":   30,
		"prepare_seconds": 10,
		"run_seconds":     20,
		"collect_seconds": 10,
		"cleanup_seconds": 10,
	}
	spec := map[string]any{
		"schema":         "haepari.job/v1",
		"execution_mode": "managed",
		"resource_id":    "e27-local",
		"mode":           mode,
		"suite":          "e27-" + mode,
		"environment":    map[string]any{"profile_id": "local", "profile_digest": strings.Repeat("0", 64)},
		"workload": map[string]any{
			"argv":             []string{"/bin/sh", "-c", "mkdir -p ../results; cat input.txt > ../results/out.txt"},
			"cwd":              "source",
			"required_outputs": []string{"results/out.txt"},
		},
		"effects": map[string]any{"mode": "offline", "authorization_reference": "e27-qualification"},
		"provenance": map[string]any{
			"candidate_digest":      strings.Repeat("0", 64),
			"tests_digest":          strings.Repeat("0", 64),
			"target_profile_digest": strings.Repeat("0", 64),
			"evidence_class":        "development",
		},
	}
	if mode == "manual" {
		selected = append(selected, "source/scenarios.md")
		delete(deadlines, "run_seconds")
		deadlines["manual_seconds"] = 600
		spec["manual"] = map[string]any{
			"scenario_document":  "source/scenarios.md",
			"required_scenarios": []string{"e27-check"},
		}
	}
	spec["deadlines"] = deadlines
	spec["input"] = map[string]any{
		"root":             bundle,
		"selected_files":   selected,
		"inventory_digest": e27TreeDigest(t, bundle, selected),
	}

	specPath := h.writeJSON(t, requestKey+".json", spec)
	args := []string{"submit", "--spec", specPath, "--request-key", requestKey}
	for _, ref := range refs {
		args = append(args, "--context-ref", ref)
	}
	args = append(args, "--json")
	data := h.cliEnvelope(t, args...)
	jobID := e27FindString(data, "job_id")
	if jobID == "" {
		t.Fatalf("submit returned no job_id: %v", data)
	}
	return jobID
}

func (h *e27Haepari) get(t *testing.T, path, rawQuery string) (int, []byte) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	target := "http://localhost" + path
	if rawQuery != "" {
		target += "?" + rawQuery
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = "localhost"
	req.Header.Set("X-Haepari-Protocol-Min", "1")
	req.Header.Set("X-Haepari-Protocol-Max", "1")
	req.Header.Set("X-Haepari-Protocol", contracts.HaepariObserverProtocol)
	resp, err := h.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, body
}

func (h *e27Haepari) changeMarker(t *testing.T) serviceclient.ChangeMarker {
	t.Helper()
	status, body := h.get(t, "/v1/changes/wait", "after=none&timeout=0s")
	if status != http.StatusOK {
		t.Fatalf("direct changes.wait: HTTP %d %s", status, body)
	}
	var env struct {
		OK   bool `json:"ok"`
		Data struct {
			Epoch      string `json:"epoch"`
			Generation uint64 `json:"generation"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &env); err != nil || !env.OK || env.Data.Epoch == "" {
		t.Fatalf("direct changes.wait payload: %s", body)
	}
	return serviceclient.ChangeMarker{Epoch: env.Data.Epoch, Generation: env.Data.Generation}
}

func (h *e27Haepari) baseForbidden(extra ...string) []string {
	list := []string{
		h.root, h.home, h.rootTmp, h.homeTmp, h.binary, h.installation,
		e27LockReqRef, "aq:haepari:lock-request:",
		`"grant_id"`, `"request_id"`, `"request_key"`, `"mutation_key"`,
	}
	return append(list, extra...)
}

func e27FindString(value any, key string) string {
	switch v := value.(type) {
	case map[string]any:
		if s, ok := v[key].(string); ok && s != "" {
			return s
		}
		for _, child := range v {
			if s := e27FindString(child, key); s != "" {
				return s
			}
		}
	case []any:
		for _, child := range v {
			if s := e27FindString(child, key); s != "" {
				return s
			}
		}
	}
	return ""
}

func e27StringSlice(t *testing.T, value any) []string {
	t.Helper()
	items, ok := value.([]any)
	if !ok {
		t.Fatalf("expected []any, got %T (%v)", value, value)
	}
	out := make([]string, len(items))
	for i, item := range items {
		s, ok := item.(string)
		if !ok {
			t.Fatalf("element %d is %T, want string", i, item)
		}
		out[i] = s
	}
	return out
}

func e27RealClockPlatform(t *testing.T) *platformFixture {
	t.Helper()
	return platformConfigured(t, config(t), platformSockets(t), "", func(c *Config) {
		c.CockpitClock = nil // Real wall clock for E26-FB-001 / G-17 recovery timing.
	})
}

func e27InvokeClean(t *testing.T, b platformBrowser, op string, args router.Arguments, forbidden []string) haepariResult {
	t.Helper()
	raw := b.invoke(t, router.Request{Tool: domain.ToolHaepari, Operation: op, Arguments: args}, http.StatusOK)
	haepariClean(t, raw, forbidden)
	var result haepariResult
	if err := json.Unmarshal(raw, &result); err != nil || result.Data == nil || result.ObservedAt == nil {
		t.Fatalf("%s response: %s (%v)", op, raw, err)
	}
	haepariDTO(t, op, result.Data)
	return result
}

func TestCockpitE27HaepariV012Qualification(t *testing.T) {
	source := e27HaepariV012.Require(t)

	t.Run("BootstrapReadsAttributionAndHandleStripping", func(t *testing.T) {
		h := newE27Haepari(t, source)
		h.start(t)
		h.registerResources(t)

		f := newPlatform(t)
		f.desktop.save(t, haepariRegistration(h.root, h.installation))
		for _, browser := range []platformBrowser{f.desktop, f.local, f.remote} {
			row := platformRow(t, browser.list(t, "haepari", ""), domain.ToolHaepari, domain.ToolCompatible)
			if browser.desktop != "" && row.GetRegistration().GetLocator().GetPath() != h.root {
				t.Fatalf("saved root = %q, want %q", row.GetRegistration().GetLocator().GetPath(), h.root)
			}
		}

		// Submit attributed auto (finished) and manual (active) jobs via real v0.1.2 CLI.
		bundle := h.writeJobBundle(t)
		autoKey, manualKey := "e27-job-auto-key", "e27-job-manual-key"
		autoJob := h.submitJob(t, bundle, "auto", autoKey, e27RepoRefA, e27LockReqRef)
		if _, err := h.cliRaw("wait", autoJob, "--timeout", "60s", "--json"); err != nil {
			t.Fatalf("wait auto job %s: %v", autoJob, err)
		}
		manualJob := h.submitJob(t, bundle, "manual", manualKey, e27RepoRefA, e27LockReqRef)

		// Acquire attributed locks on mulgae-review (one granted, one queued waiter).
		lockKey1, lockKey2 := "e27-lock-req-1", "e27-lock-req-2"
		lock1 := h.cliEnvelope(t, "lock", "acquire", "mulgae-review",
			"--request-key", lockKey1, "--holder", "mulgae:s1:e27-run-001",
			"--context-ref", e27RepoRefA, "--context-ref", e27MulgaeRun, "--context-ref", e27LockReqRef, "--json")
		lock2 := h.cliEnvelope(t, "lock", "acquire", "mulgae-review",
			"--request-key", lockKey2, "--holder", "<b>e27-waiter</b>", "--queue-seconds", "120",
			"--context-ref", e27RepoRefA, "--context-ref", e27LockReqRef, "--json")

		forbidden := h.baseForbidden(
			autoKey, manualKey, lockKey1, lockKey2,
			e27FindString(lock1, "grant_id"), e27FindString(lock1, "request_id"),
			e27FindString(lock2, "grant_id"), e27FindString(lock2, "request_id"),
		)
		if e27FindString(lock1, "grant_id") == "" || e27FindString(lock1, "request_id") == "" {
			t.Fatalf("lock acquire did not return native handles to canary-check: %v", lock1)
		}

		idArgs := func(id string, query map[string]string) router.Arguments {
			return router.Arguments{Params: map[string]string{"id": id}, Query: query}
		}
		activeAttr := router.Arguments{Query: map[string]string{"active": "1", "attribution": "1"}}
		attrOnly := map[string]string{"attribution": "1"}

		// Verify all observer reads on BOTH local and remote ingresses.
		for _, ingress := range []struct {
			name    string
			browser platformBrowser
		}{{"local", f.local}, {"remote", f.remote}} {
			b := ingress.browser

			// 1. resources.list & resource.inspect
			resList := e27InvokeClean(t, b, "resources.list", router.Arguments{}, forbidden)
			resRows := resList.Data["resources"].([]any)
			var resIDs []string
			for _, row := range resRows {
				resIDs = append(resIDs, row.(map[string]any)["resource_id"].(string))
			}
			if !slices.Contains(resIDs, "e27-local") || !slices.Contains(resIDs, "mulgae-review") {
				t.Fatalf("%s resources.list missing registered resources: %v", ingress.name, resIDs)
			}
			e27InvokeClean(t, b, "resource.inspect", idArgs("e27-local", nil), forbidden)

			// 2. jobs.list (active=1&attribution=1): only active manual job returned, attributed & stripped.
			jobsActive := e27InvokeClean(t, b, "jobs.list", activeAttr, forbidden)
			jobRows := jobsActive.Data["jobs"].([]any)
			if len(jobRows) != 1 {
				t.Fatalf("%s jobs.list active=1 returned %d jobs, want 1 (%s): %v", ingress.name, len(jobRows), manualJob, jobRows)
			}
			row := jobRows[0].(map[string]any)
			if row["receipt"].(map[string]any)["job_id"] != manualJob || row["suite"] != "e27-manual" {
				t.Fatalf("%s jobs.list active=1 row: %v", ingress.name, row)
			}
			if refs := e27StringSlice(t, row["context_refs"]); !slices.Equal(refs, []string{e27RepoRefA}) {
				t.Fatalf("%s jobs.list context_refs = %v, want [%s]", ingress.name, refs, e27RepoRefA)
			}

			// 3. inspect (attribution=1) on both finished auto and active manual jobs.
			for jobID, wantSuite := range map[string]string{autoJob: "e27-auto", manualJob: "e27-manual"} {
				insp := e27InvokeClean(t, b, "inspect", idArgs(jobID, attrOnly), forbidden)
				if insp.Data["suite"] != wantSuite {
					t.Fatalf("%s inspect %s suite = %v, want %s", ingress.name, jobID, insp.Data["suite"], wantSuite)
				}
				if refs := e27StringSlice(t, insp.Data["context_refs"]); !slices.Equal(refs, []string{e27RepoRefA}) {
					t.Fatalf("%s inspect %s context_refs = %v, want [%s]", ingress.name, jobID, refs, e27RepoRefA)
				}
			}

			// 4. locks.list (active=1&attribution=1): aq:git:repo:* and aq:mulgae:run:* preserved, lock-request stripped.
			locksActive := e27InvokeClean(t, b, "locks.list", activeAttr, forbidden)
			lockRows := locksActive.Data["requests"].([]any)
			if len(lockRows) != 2 {
				t.Fatalf("%s locks.list active=1 returned %d rows, want 2: %v", ingress.name, len(lockRows), lockRows)
			}
			foundAttributed := false
			for _, item := range lockRows {
				lr := item.(map[string]any)
				if lr["holder"] == "mulgae:s1:e27-run-001" {
					foundAttributed = true
					refs := e27StringSlice(t, lr["context_refs"])
					if !slices.Contains(refs, e27RepoRefA) || !slices.Contains(refs, e27MulgaeRun) || len(refs) != 2 {
						t.Fatalf("%s lock context_refs = %v, want [%s %s]", ingress.name, refs, e27RepoRefA, e27MulgaeRun)
					}
				}
			}
			if !foundAttributed {
				t.Fatalf("%s attributed mulgae-review lock not found in %v", ingress.name, lockRows)
			}

			// 5. events on both finished auto and active manual jobs.
			autoEvents := e27InvokeClean(t, b, "events", idArgs(autoJob, nil), forbidden)
			if evs, _ := autoEvents.Data["events"].([]any); len(evs) == 0 {
				t.Fatalf("%s auto job events empty: %v", ingress.name, autoEvents.Data)
			}
			e27InvokeClean(t, b, "events", idArgs(manualJob, nil), forbidden)

			// 6. Per-job Watch stream on finished auto job delivers snapshot + end cleanly.
			jobFeed := haepariWatch(t, b, map[string]any{"tool": "haepari", "job": autoJob})
			jobFeed.forbidden = append(jobFeed.forbidden, forbidden...)
			snap := jobFeed.until(t, ingress.name+" finished job snapshot", haepariJob("snapshot"))
			haepariDTO(t, "events", snap.Data)
			end := jobFeed.until(t, ingress.name+" finished job end", func(frame fanin.Frame) bool {
				return haepariJob("event")(frame) && frame.Data["type"] == "end"
			})
			haepariDTO(t, "events", end.Data)
			jobFeed.close()
		}
	})

	t.Run("LiveChangesWaitEpochResyncAndFastRecovery", func(t *testing.T) {
		t.Run("RealV012LiveAdvanceAndRestartEpochResync", func(t *testing.T) {
			h := newE27Haepari(t, source)
			h.start(t)
			h.registerResources(t)

			markerA := h.changeMarker(t)
			f := e27RealClockPlatform(t)
			f.desktop.save(t, haepariRegistration(h.root, h.installation))
			platformRow(t, f.remote.list(t, "haepari", ""), domain.ToolHaepari, domain.ToolCompatible)

			forbidden := h.baseForbidden("e27-live-lk-1", "e27-live-lk-2")
			localFeed := haepariWatch(t, f.local, map[string]any{"tool": "haepari"})
			remoteFeed := haepariWatch(t, f.remote, map[string]any{"tool": "haepari"})
			localFeed.forbidden = append(localFeed.forbidden, forbidden...)
			remoteFeed.forbidden = append(remoteFeed.forbidden, forbidden...)
			defer localFeed.close()
			defer remoteFeed.close()

			initLocal := localFeed.until(t, "local initial current", haepariChanges("current"))
			initRemote := remoteFeed.until(t, "remote initial current", haepariChanges("current"))
			// Settle baseline marker after initial Watch subscription so we prove the
			// lock mutation itself produces a strictly newer Watch cursor on both ingresses.
			beforeLock1 := h.changeMarker(t)
			afterChange := func(prev fanin.Frame) func(fanin.Frame) bool {
				return func(fr fanin.Frame) bool {
					return haepariChanges("current")(fr) && fr.Cursor != "" && fr.Cursor != prev.Cursor
				}
			}

			// Real lock state change advances generation and delivers live invalidation on both ingresses.
			acquireStart := time.Now()
			h.cliEnvelope(t, "lock", "acquire", "mulgae-review",
				"--request-key", "e27-live-lk-1", "--holder", "e27-live-holder",
				"--context-ref", e27RepoRefA, "--json")
			markerAfterLock := h.changeMarker(t)
			if markerAfterLock.Epoch != beforeLock1.Epoch || markerAfterLock.Generation <= beforeLock1.Generation {
				t.Fatalf("change marker did not advance in same epoch: before=%+v after=%+v", beforeLock1, markerAfterLock)
			}
			localFeed.until(t, "local live lock invalidation", afterChange(initLocal))
			remoteFeed.until(t, "remote live lock invalidation", afterChange(initRemote))
			if elapsed := time.Since(acquireStart); elapsed > 10*time.Second {
				t.Fatalf("live lock invalidation took %s, want < 10s", elapsed)
			}
			// Verify the lock observed after invalidation matches the acquired holder on both ingresses.
			for _, ingress := range []struct {
				name string
				b    platformBrowser
			}{{"local", f.local}, {"remote", f.remote}} {
				got := e27InvokeClean(t, ingress.b, "locks.list", router.Arguments{Query: map[string]string{"active": "1"}}, forbidden)
				if !strings.Contains(fmt.Sprint(got.Data), "e27-live-holder") {
					t.Fatalf("%s locks.list after live invalidation missing e27-live-holder: %v", ingress.name, got.Data)
				}
			}

			// Stop and restart the isolated controller at the SAME root -> new epoch, same installation_id.
			restartStart := time.Now()
			h.stop(false)
			h.start(t)
			markerB := h.changeMarker(t)
			if markerB.Epoch == markerA.Epoch {
				t.Fatalf("controller restart kept epoch %q, want new epoch", markerB.Epoch)
			}

			// Observe fast recovery and tool-wide resync + fresh current on both ingresses.
			// If socket unlink occurred before the new daemon finished binding, Gul emits
			// binding_lost on the old Watch and reopening Watch delivers resync + current;
			// if the new socket was already bound when Refresh ran, the existing Watch
			// receives resync + current directly. Both must complete well under 25s.
			recoverFeed := func(name string, b platformBrowser, feed *haepariFeed) (*haepariFeed, fanin.Frame) {
				frame := feed.until(t, name+" resync or binding_lost after restart", func(fr fanin.Frame) bool {
					return haepariResync(fr) ||
						(haepariChanges("unavailable")(fr) && fr.Error != nil && fr.Error.Code == fanin.BindingLost)
				})
				if haepariResync(frame) {
					cur := feed.until(t, name+" post-restart current", haepariChanges("current"))
					return feed, cur
				}
				feed.close()
				reopened := haepariWatch(t, b, map[string]any{"tool": "haepari"})
				reopened.forbidden = append(reopened.forbidden, forbidden...)
				t.Cleanup(reopened.close)
				reopened.until(t, name+" reopened resync", haepariResync)
				cur := reopened.until(t, name+" reopened current", haepariChanges("current"))
				return reopened, cur
			}
			localAfter, localPostRestart := recoverFeed("local", f.local, localFeed)
			remoteAfter, remotePostRestart := recoverFeed("remote", f.remote, remoteFeed)
			if elapsed := time.Since(restartStart); elapsed > 12*time.Second {
				t.Fatalf("real controller restart recovery took %s, want well under 25s wait delay", elapsed)
			}

			// Subsequent live mutation on epoch B invalidates both ingresses immediately.
			beforeLock2 := h.changeMarker(t)
			h.cliEnvelope(t, "lock", "acquire", "mulgae-review",
				"--request-key", "e27-live-lk-2", "--holder", "e27-live-waiter", "--queue-seconds", "120", "--json")
			markerAfterLock2 := h.changeMarker(t)
			if markerAfterLock2.Epoch != beforeLock2.Epoch || markerAfterLock2.Generation <= beforeLock2.Generation {
				t.Fatalf("epoch-B change marker did not advance: before=%+v after=%+v", beforeLock2, markerAfterLock2)
			}
			localAfter.until(t, "local epoch-B live invalidation", afterChange(localPostRestart))
			remoteAfter.until(t, "remote epoch-B live invalidation", afterChange(remotePostRestart))
			for _, ingress := range []struct {
				name string
				b    platformBrowser
			}{{"local", f.local}, {"remote", f.remote}} {
				got := e27InvokeClean(t, ingress.b, "locks.list", router.Arguments{Query: map[string]string{"active": "1"}}, forbidden)
				if !strings.Contains(fmt.Sprint(got.Data), "e27-live-waiter") {
					t.Fatalf("%s locks.list after epoch-B invalidation missing e27-live-waiter: %v", ingress.name, got.Data)
				}
			}
		})

		t.Run("E26FB001InPlaceOutageFastRecovery", func(t *testing.T) {
			// Real wall-clock verification of E26-FB-001 / G-17: on an in-place
			// changes.wait outage (same socket inode) across an epoch change while
			// idle, WaitRecovery (1s) recovers with tool-wide resync + current well
			// under the old ~25s wait delay.
			f := e27RealClockPlatform(t)
			fx := resources.Start(t, resources.Options{})
			f.desktop.save(t, haepariRegistration(fx.Root, resources.DefaultInstallation))
			platformRow(t, f.remote.list(t, "haepari", ""), domain.ToolHaepari, domain.ToolCompatible)

			localFeed := haepariWatch(t, f.local, map[string]any{"tool": "haepari"})
			remoteFeed := haepariWatch(t, f.remote, map[string]any{"tool": "haepari"})
			defer localFeed.close()
			defer remoteFeed.close()

			localFeed.until(t, "local initial current", haepariChanges("current"))
			remoteFeed.until(t, "remote initial current", haepariChanges("current"))
			platformEventually(t, func() bool { return fx.Waiting() == 1 })

			// Trigger an in-place changes.wait outage.
			fx.Fail("changes.wait", "STORAGE_UNAVAILABLE")
			for name, feed := range map[string]*haepariFeed{"local": localFeed, "remote": remoteFeed} {
				outage := feed.until(t, name+" in-place outage", haepariChanges("unavailable"))
				if outage.Error == nil || outage.Error.Code != "STORAGE_UNAVAILABLE" {
					t.Fatalf("%s outage frame: %+v", name, outage)
				}
			}

			// Rotate epoch and restore service while idle (no further mutations).
			fx.RotateEpoch()
			recoverStart := time.Now()
			fx.Fail("changes.wait", "")
			for name, feed := range map[string]*haepariFeed{"local": localFeed, "remote": remoteFeed} {
				feed.until(t, name+" post-outage epoch resync", haepariResync)
				feed.until(t, name+" post-outage current", haepariChanges("current"))
			}
			elapsed := time.Since(recoverStart)
			if elapsed > 10*time.Second {
				t.Fatalf("E26-FB-001 in-place outage recovery took %s, want well under 25s", elapsed)
			}
			t.Logf("E26-FB-001 real-clock in-place outage recovery + epoch resync elapsed: %s", elapsed)

			fx.Advance()
			localFeed.until(t, "local post-recovery advance", haepariChanges("current"))
			remoteFeed.until(t, "remote post-recovery advance", haepariChanges("current"))
		})
	})

	t.Run("MismatchedInstallationIDFailsClosedAsUnavailable", func(t *testing.T) {
		h := newE27Haepari(t, source)
		h.start(t)
		if h.installation == e27WrongInstID {
			t.Fatalf("unexpected collision with wrong installation ID %q", e27WrongInstID)
		}

		f := newPlatform(t)
		f.desktop.save(t, haepariRegistration(h.root, e27WrongInstID))

		for _, browser := range []platformBrowser{f.desktop, f.local, f.remote} {
			platformRow(t, browser.list(t, "haepari", ""), domain.ToolHaepari, domain.ToolUnavailable)
		}

		reg, err := serviceclient.HaepariObserverRegistration(domain.ToolRegistration{
			ID: domain.ToolHaepari, Enabled: true, Remote: true,
			Locator: domain.ToolLocator{Kind: domain.LocatorRoot, Path: h.root},
			Pin:     domain.ToolPin{Kind: domain.PinProtocolRange, Min: "1", InstallationID: e27WrongInstID},
		})
		if err != nil {
			t.Fatal(err)
		}
		health, checkErr := serviceclient.CheckHealth(t.Context(), reg)
		if health != domain.ToolUnavailable || !errors.Is(checkErr, serviceclient.ErrUnavailable) || errors.Is(checkErr, contracts.ErrIncompatible) {
			t.Fatalf("CheckHealth(wrong installation_id) = (%s, %v), want (unavailable, ErrUnavailable)", health, checkErr)
		}

		forbidden := h.baseForbidden(e27WrongInstID)
		for _, ingress := range []struct {
			name    string
			browser platformBrowser
		}{{"local", f.local}, {"remote", f.remote}} {
			raw := ingress.browser.invoke(t, router.Request{Tool: domain.ToolHaepari, Operation: "resources.list"}, http.StatusBadGateway)
			haepariClean(t, raw, forbidden)
			if failure := haepariError(t, raw); failure.Class != contracts.ActionUnavailable {
				t.Fatalf("%s Invoke on mismatched installation_id: %s", ingress.name, raw)
			}
			watchRaw := ingress.browser.request(t, platformWatch, map[string]any{"tool": "haepari", "focus": "focused"}, http.StatusServiceUnavailable, nil)
			haepariClean(t, watchRaw, forbidden)
		}
	})

	t.Run("StorageUnavailableFaultDoubleAndRealK54SQLiteFault", func(t *testing.T) {
		t.Run("FaultDouble", func(t *testing.T) {
			f, fx := newHaepariPlatform(t, resources.Options{})
			platformRow(t, f.remote.list(t, "haepari", ""), domain.ToolHaepari, domain.ToolCompatible)

			for _, tc := range []struct {
				op   string
				args router.Arguments
			}{
				{"resources.list", router.Arguments{}},
				{"jobs.list", router.Arguments{}},
				{"inspect", router.Arguments{Params: map[string]string{"id": "job-auto"}}},
			} {
				fx.Fail(tc.op, "STORAGE_UNAVAILABLE")
				for _, browser := range []platformBrowser{f.local, f.remote} {
					raw := haepariInvoke(t, browser, tc.op, tc.args, http.StatusServiceUnavailable)
					failure := haepariError(t, raw)
					if failure.Code != "STORAGE_UNAVAILABLE" || failure.Class != contracts.ActionUnavailable || failure.Retryable {
						t.Fatalf("fault-double R1-40 %s: %+v", tc.op, failure)
					}
				}
				fx.Fail(tc.op, "")
			}
		})

		t.Run("RealK54SQLiteFault", func(t *testing.T) {
			// Separate disposable isolated v0.1.2 root per handoff §8 (K5-4).
			h := newE27Haepari(t, source)
			h.start(t)
			h.registerResources(t)

			bundle := h.writeJobBundle(t)
			finishedJob := h.submitJob(t, bundle, "auto", "e27-k54-job", e27RepoRefA)
			if _, err := h.cliRaw("wait", finishedJob, "--timeout", "60s", "--json"); err != nil {
				t.Fatalf("wait K5-4 job %s: %v", finishedJob, err)
			}

			// Stop controller, corrupt managed_jobs.result_json via sqlite3, restart controller.
			h.stop(false)
			dbPath := filepath.Join(h.root, "state.sqlite")
			if _, err := os.Stat(dbPath); err != nil {
				t.Fatalf("expected isolated state.sqlite at %q: %v", dbPath, err)
			}
			const sqliteBin = "/usr/bin/sqlite3"
			if _, err := os.Stat(sqliteBin); err != nil {
				t.Fatalf("required macOS system sqlite3 binary %q unavailable: %v", sqliteBin, err)
			}
			sqlStmt := fmt.Sprintf("UPDATE managed_jobs SET result_json=CAST('{' AS BLOB) WHERE id='%s'; SELECT changes();", finishedJob)
			sqlCmd := exec.Command(sqliteBin, dbPath, sqlStmt)
			sqlCmd.Env = h.environment()
			sqlCmd.Dir = h.home
			sqlOut, err := sqlCmd.CombinedOutput()
			if err != nil || strings.TrimSpace(string(sqlOut)) != "1" {
				t.Fatalf("sqlite3 K5-4 corruption: err=%v out=%q", err, sqlOut)
			}
			h.start(t)

			// Direct check: Describe and changes.wait stay HTTP 200.
			if status, body := h.get(t, "/aquarium/v1/describe", ""); status != http.StatusOK {
				t.Fatalf("Describe after K5-4 corruption: HTTP %d %s", status, body)
			}
			if status, body := h.get(t, "/v1/changes/wait", "after=none&timeout=0s"); status != http.StatusOK {
				t.Fatalf("changes.wait after K5-4 corruption: HTTP %d %s", status, body)
			}

			// End-to-end through Gul Host on both local and remote ingresses:
			// Describe/ListTools and Watch stay healthy while jobs.list and inspect
			// observe real HTTP 503 STORAGE_UNAVAILABLE mapped to class unavailable.
			f := newPlatform(t)
			f.desktop.save(t, haepariRegistration(h.root, h.installation))
			platformRow(t, f.local.list(t, "haepari", ""), domain.ToolHaepari, domain.ToolCompatible)
			platformRow(t, f.remote.list(t, "haepari", ""), domain.ToolHaepari, domain.ToolCompatible)

			forbidden := h.baseForbidden("e27-k54-job")
			for _, ingress := range []struct {
				name    string
				browser platformBrowser
			}{{"local", f.local}, {"remote", f.remote}} {
				feed := haepariWatch(t, ingress.browser, map[string]any{"tool": "haepari"})
				feed.forbidden = append(feed.forbidden, forbidden...)
				feed.until(t, ingress.name+" healthy Watch under K5-4 fault", haepariChanges("current"))
				feed.close()

				for _, req := range []router.Request{
					{Tool: domain.ToolHaepari, Operation: "jobs.list", Arguments: router.Arguments{}},
					{Tool: domain.ToolHaepari, Operation: "inspect", Arguments: router.Arguments{
						Params: map[string]string{"id": finishedJob},
						Query:  map[string]string{"attribution": "1"},
					}},
				} {
					raw := ingress.browser.invoke(t, req, http.StatusServiceUnavailable)
					haepariClean(t, raw, forbidden)
					failure := haepariError(t, raw)
					if failure.Code != "STORAGE_UNAVAILABLE" || failure.Class != contracts.ActionUnavailable || failure.Retryable {
						t.Fatalf("%s K5-4 %s: got %+v (raw=%s)", ingress.name, req.Operation, failure, raw)
					}
				}
			}
		})
	})

	t.Run("NoStormAuditReads", func(t *testing.T) {
		t.Run("FixtureAuditAdvancesNegativeControl", func(t *testing.T) {
			f, fx := newHaepariPlatform(t, resources.Options{})
			feed := haepariWatch(t, f.remote, map[string]any{"tool": "haepari"})
			defer feed.close()
			feed.until(t, "initial current", haepariChanges("current"))
			platformEventually(t, func() bool { return fx.Waiting() == 1 })

			for _, op := range []string{"resources.list", "jobs.list", "locks.list"} {
				haepariRead(t, f.remote, op, router.Arguments{})
			}
			feed.quiet(t, "unexpected storm invalidation", 500*time.Millisecond, haepariChanges("current"))

			// Negative control: enabling AuditAdvances must be caught immediately.
			fx.SetAuditAdvances(true)
			haepariRead(t, f.remote, "locks.list", router.Arguments{})
			fx.SetAuditAdvances(false)
			feed.until(t, "negative-control audited invalidation", haepariChanges("current"))
		})

		t.Run("RealV012RepeatedReadsNoStorm", func(t *testing.T) {
			h := newE27Haepari(t, source)
			h.start(t)
			h.registerResources(t)

			bundle := h.writeJobBundle(t)
			jobID := h.submitJob(t, bundle, "auto", "e27-nostorm-job", e27RepoRefA)
			if _, err := h.cliRaw("wait", jobID, "--timeout", "60s", "--json"); err != nil {
				t.Fatalf("wait no-storm job %s: %v", jobID, err)
			}
			h.cliEnvelope(t, "lock", "acquire", "mulgae-review",
				"--request-key", "e27-nostorm-lk", "--holder", "e27-nostorm-holder",
				"--context-ref", e27RepoRefA, "--json")

			f := e27RealClockPlatform(t)
			f.desktop.save(t, haepariRegistration(h.root, h.installation))
			platformRow(t, f.remote.list(t, "haepari", ""), domain.ToolHaepari, domain.ToolCompatible)

			forbidden := h.baseForbidden("e27-nostorm-job", "e27-nostorm-lk")
			remoteFeed := haepariWatch(t, f.remote, map[string]any{"tool": "haepari"})
			localFeed := haepariWatch(t, f.local, map[string]any{"tool": "haepari"})
			remoteFeed.forbidden = append(remoteFeed.forbidden, forbidden...)
			localFeed.forbidden = append(localFeed.forbidden, forbidden...)
			defer remoteFeed.close()
			defer localFeed.close()

			remoteFeed.until(t, "remote initial current", haepariChanges("current"))
			localFeed.until(t, "local initial current", haepariChanges("current"))

			// Allow any bounded G-16 initial/startup marker advance to settle, then
			// record the settled change marker before performing repeated audited reads.
			time.Sleep(200 * time.Millisecond)
			for drain := true; drain; {
				select {
				case <-remoteFeed.frames:
				case <-localFeed.frames:
				default:
					drain = false
				}
			}
			markerBefore := h.changeMarker(t)

			// Perform 30+ observer reads across local and remote ingresses (sending D9
			// Aquarium-Client / Aquarium-Actor-Via / Aquarium-Passive-Read headers).
			for range 5 {
				for _, b := range []platformBrowser{f.local, f.remote} {
					e27InvokeClean(t, b, "resources.list", router.Arguments{}, forbidden)
					e27InvokeClean(t, b, "jobs.list", router.Arguments{Query: map[string]string{"active": "1", "attribution": "1"}}, forbidden)
					e27InvokeClean(t, b, "inspect", router.Arguments{Params: map[string]string{"id": jobID}, Query: map[string]string{"attribution": "1"}}, forbidden)
					e27InvokeClean(t, b, "locks.list", router.Arguments{Query: map[string]string{"active": "1", "attribution": "1"}}, forbidden)
					e27InvokeClean(t, b, "events", router.Arguments{Params: map[string]string{"id": jobID}}, forbidden)
				}
			}

			// Repeated observer reads must not advance the change marker or storm Watch.
			remoteFeed.quiet(t, "remote audit-read storm", 1500*time.Millisecond, haepariChanges("current"))
			localFeed.quiet(t, "local audit-read storm", 500*time.Millisecond, haepariChanges("current"))
			markerAfter := h.changeMarker(t)
			if markerAfter.Epoch != markerBefore.Epoch || markerAfter.Generation != markerBefore.Generation {
				t.Fatalf("audited observer reads advanced real v0.1.2 change marker: before=%+v after=%+v", markerBefore, markerAfter)
			}
		})
	})
}
