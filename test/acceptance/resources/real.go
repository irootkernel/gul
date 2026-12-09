package resources

import (
	"bufio"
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
	"syscall"
	"testing"
	"time"

	"github.com/rootkernel/gul/test/acceptance/checks"
)

// HaepariV011 pins the isolated haepari v0.1.1 build (cc50d76).
var HaepariV011 = checks.BinaryPin{Env: "GUL_E26_HAEPARI_BIN", SHA256: "68bfb770540a51721d4890501a0caeae8a4b3f219a40cb68f6e097c497e7bd3d"}

// Isolated is one foreground v0.1.1 controller under an isolated HOME and an
// explicit state root. It never touches the system installation.
type Isolated struct {
	Home, Root, Socket, Binary string
	// Installation is read from /v1/hello by the harness only.
	Installation string

	t      testing.TB
	tmp    [2]string // The /tmp spellings of Home and Root.
	cmd    *exec.Cmd
	exited chan struct{}
	output bytes.Buffer
	client *http.Client
}

// StartIsolated verifies the pinned binary, executes only a re-hashed copy,
// and waits for the controller socket.
func StartIsolated(t testing.TB) *Isolated {
	t.Helper()
	source := HaepariV011.Require(t)
	h := &Isolated{t: t, exited: make(chan struct{})}
	for i, prefix := range []string{"e26hh.", "e26h."} {
		dir, err := os.MkdirTemp("/tmp", prefix)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(dir) })
		if err := os.Chmod(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		h.tmp[i] = dir
	}
	var err error
	if h.Home, err = filepath.EvalSymlinks(h.tmp[0]); err != nil {
		t.Fatal(err)
	}
	if h.Root, err = filepath.EvalSymlinks(h.tmp[1]); err != nil {
		t.Fatal(err)
	}
	h.Socket = filepath.Join(h.Root, "control.sock")
	if !strings.HasPrefix(h.Root, "/private/tmp/") || !strings.HasPrefix(h.Home, "/private/tmp/") || len(h.Socket) > 103 {
		t.Fatalf("isolated root %q is not a short physical /private/tmp path", h.Root)
	}
	h.Binary = filepath.Join(h.Home, "haepari")
	h.copyBinary(source)
	h.client = &http.Client{Transport: &http.Transport{DisableKeepAlives: true,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", h.Socket)
		}}}

	h.cmd = exec.Command(h.Binary, "daemon", "run", "--backend", "local", "--root", h.tmp[1])
	h.cmd.Env, h.cmd.Dir = h.environment(), h.Home
	h.cmd.Stdout, h.cmd.Stderr = &h.output, &h.output
	if err := h.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() {
		_ = h.cmd.Wait()
		close(h.exited)
	}()
	t.Cleanup(h.Stop)
	deadline := time.Now().Add(10 * time.Second)
	for {
		if info, err := os.Lstat(h.Socket); err == nil && info.Mode()&os.ModeSocket != 0 {
			break
		}
		select {
		case <-h.exited:
			t.Fatalf("isolated controller exited: %s", h.output.String())
		case <-time.After(20 * time.Millisecond):
		}
		if time.Now().After(deadline) {
			t.Fatal("isolated controller socket did not appear within 10 s")
		}
	}
	status, _, body := h.Get(t, "/v1/hello", "", map[string]string{"X-Haepari-Protocol-Min": "1", "X-Haepari-Protocol-Max": "1"})
	var hello struct {
		Data struct {
			InstallationID string `json:"installation_id"`
		} `json:"data"`
	}
	if status != http.StatusOK || json.Unmarshal(body, &hello) != nil || hello.Data.InstallationID == "" {
		t.Fatalf("hello: HTTP %d %s", status, body)
	}
	h.Installation = hello.Data.InstallationID
	return h
}

// copyBinary closes the time-of-check gap: only the re-hashed copy runs.
func (h *Isolated) copyBinary(source string) {
	in, err := os.Open(source)
	if err != nil {
		h.t.Fatal(err)
	}
	defer in.Close()
	out, err := os.OpenFile(h.Binary, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o700)
	if err != nil {
		h.t.Fatal(err)
	}
	hash := sha256.New()
	if _, err := io.Copy(io.MultiWriter(out, hash), in); err != nil {
		h.t.Fatal(err)
	}
	if err := out.Close(); err != nil {
		h.t.Fatal(err)
	}
	if got := hex.EncodeToString(hash.Sum(nil)); got != HaepariV011.SHA256 {
		h.t.Fatalf("copied binary SHA-256 = %s", got)
	}
	raw, err := os.ReadFile(h.Binary)
	if err != nil {
		h.t.Fatal(err)
	}
	if sum := sha256.Sum256(raw); hex.EncodeToString(sum[:]) != HaepariV011.SHA256 {
		h.t.Fatal("copied binary changed after copy")
	}
}

// environment is built from scratch: no inherited HAEPARI_* or carriers.
func (h *Isolated) environment() []string {
	env := []string{"HOME=" + h.Home, "HAEPARI_HOME=" + h.tmp[1], "PATH=/usr/bin:/bin", "TMPDIR=" + h.Home}
	for _, entry := range env {
		if key, _, _ := strings.Cut(entry, "="); strings.HasPrefix(key, "HAEPARI_") && key != "HAEPARI_HOME" {
			h.t.Fatalf("unexpected %s in the isolated environment", key)
		}
	}
	return env
}

// CLI runs one client command against the isolated controller.
func (h *Isolated) CLI(args ...string) ([]byte, error) {
	if len(args) == 0 || args[0] == "service" || args[0] == "daemon" {
		h.t.Fatalf("refused isolated CLI command %v", args)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, h.Binary, args...)
	cmd.Env, cmd.Dir = h.environment(), h.Home
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		err = fmt.Errorf("haepari %s: %w: %s %s", args[0], err, out, stderr.Bytes())
	}
	return out, err
}

// Get sends one request to the isolated socket with the given headers.
func (h *Isolated) Get(t testing.TB, path, rawQuery string, headers map[string]string) (int, string, []byte) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	resp := h.request(t, ctx, path, rawQuery, headers)
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, resp.Header.Get("Content-Type"), body
}

func (h *Isolated) request(t testing.TB, ctx context.Context, path, rawQuery string, headers map[string]string) *http.Response {
	t.Helper()
	target := "http://haepari" + path
	if rawQuery != "" {
		target += "?" + rawQuery
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		t.Fatal(err)
	}
	for name, value := range headers {
		req.Header.Set(name, value)
	}
	resp, err := h.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

var protocolHeaders = map[string]string{"X-Haepari-Protocol-Min": "1", "X-Haepari-Protocol-Max": "1", "X-Haepari-Protocol": protocol}

// Capture records one observer read with its status.
func (h *Isolated) Capture(t testing.TB, path, rawQuery string) Capture {
	t.Helper()
	status, contentType, body := h.Get(t, path, rawQuery, protocolHeaders)
	return Capture{Method: http.MethodGet, Path: path, RawQuery: rawQuery, Status: status, ContentType: contentType, Body: body}
}

// CaptureFollow records a follow=1 stream until end (untilEnd) or its first
// page record. Heartbeats are not recorded.
func (h *Isolated) CaptureFollow(t testing.TB, path, rawQuery string, untilEnd bool) Capture {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	resp := h.request(t, ctx, path, rawQuery, protocolHeaders)
	defer resp.Body.Close()
	capture := Capture{Method: http.MethodGet, Path: path, RawQuery: rawQuery, Status: resp.StatusCode, ContentType: resp.Header.Get("Content-Type")}
	if resp.StatusCode != http.StatusOK {
		capture.Body, _ = io.ReadAll(resp.Body)
		return capture
	}
	reader := bufio.NewReader(resp.Body)
	for {
		line, err := reader.ReadBytes('\n')
		if err != nil {
			t.Fatalf("follow %s: %v after %s", path, err, capture.Body)
		}
		var record struct{ Type string }
		if json.Unmarshal(line, &record) != nil {
			t.Fatalf("follow record: %s", line)
		}
		if record.Type == "heartbeat" {
			continue
		}
		capture.Body = append(capture.Body, line...)
		if record.Type == "end" || record.Type == "error" || record.Type == "page" && !untilEnd {
			return capture
		}
	}
}

// Seeded is the real-binary capture set (PLAN §4 steps 1–8).
type Seeded struct {
	Live, Purged []Capture
	AutoJob      string
	ManualJob    string
	Canaries     []string
	PurgeRefusal string // S3: set when purge refused the finished job.
	autoCursor   int64
	manualCursor int64
}

func envelopeData(t testing.TB, raw []byte) map[string]any {
	t.Helper()
	var envelope struct {
		OK   bool           `json:"ok"`
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil || !envelope.OK {
		t.Fatalf("envelope: %s", raw)
	}
	return envelope.Data
}

func findString(value any, key string) string {
	switch v := value.(type) {
	case map[string]any:
		if text, ok := v[key].(string); ok && text != "" {
			return text
		}
		for _, child := range v {
			if text := findString(child, key); text != "" {
				return text
			}
		}
	case []any:
		for _, child := range v {
			if text := findString(child, key); text != "" {
				return text
			}
		}
	}
	return ""
}

func (h *Isolated) writeJSON(name string, value any) string {
	raw, err := json.MarshalIndent(value, "", " ")
	if err != nil {
		h.t.Fatal(err)
	}
	path := filepath.Join(h.Home, name)
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		h.t.Fatal(err)
	}
	return path
}

// treeDigest is the public haepari-tree-sha256/v1 digest.
func treeDigest(t testing.TB, root string, selected []string) string {
	t.Helper()
	digest := sha256.New()
	digest.Write([]byte("haepari-tree-sha256/v1\x00"))
	for _, name := range slices.Sorted(slices.Values(selected)) {
		path := filepath.Join(root, name)
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		var executable byte
		if info.Mode()&0o111 != 0 {
			executable = 1
		}
		content := sha256.Sum256(raw)
		digest.Write(binary.BigEndian.AppendUint64(nil, uint64(len(name))))
		digest.Write([]byte(name))
		digest.Write([]byte{executable})
		digest.Write(binary.BigEndian.AppendUint64(nil, uint64(len(raw))))
		digest.Write(content[:])
	}
	return hex.EncodeToString(digest.Sum(nil))
}

func (h *Isolated) jobSpec(t testing.TB, bundle, mode string) map[string]any {
	selected := []string{"source/input.txt"}
	deadlines := map[string]any{"queue_seconds": 30, "prepare_seconds": 10, "run_seconds": 20, "collect_seconds": 10, "cleanup_seconds": 10}
	spec := map[string]any{"schema": "haepari.job/v1", "execution_mode": "managed", "resource_id": "e26-local", "mode": mode,
		"suite":       "e26-" + mode,
		"environment": map[string]any{"profile_id": "local", "profile_digest": strings.Repeat("0", 64)},
		"workload": map[string]any{"argv": []string{"/bin/sh", "-c", "mkdir -p ../results; cat input.txt > ../results/out.txt"},
			"cwd": "source", "required_outputs": []string{"results/out.txt"}},
		"effects": map[string]any{"mode": "offline", "authorization_reference": "e26-observer-capture"},
		"provenance": map[string]any{"candidate_digest": strings.Repeat("0", 64), "tests_digest": strings.Repeat("0", 64),
			"target_profile_digest": strings.Repeat("0", 64), "evidence_class": "development"},
	}
	if mode == "manual" {
		selected = append(selected, "source/scenarios.md")
		delete(deadlines, "run_seconds")
		deadlines["manual_seconds"] = 600
		spec["manual"] = map[string]any{"scenario_document": "source/scenarios.md", "required_scenarios": []string{"e26-check"}}
	}
	spec["deadlines"] = deadlines
	spec["input"] = map[string]any{"root": bundle, "selected_files": selected, "inventory_digest": treeDigest(t, bundle, selected)}
	return spec
}

func (h *Isolated) cli(t testing.TB, args ...string) map[string]any {
	t.Helper()
	out, err := h.CLI(args...)
	if err != nil {
		t.Fatal(err)
	}
	return envelopeData(t, out)
}

func (h *Isolated) submit(t testing.TB, spec map[string]any, key string) string {
	t.Helper()
	path := h.writeJSON(key+".json", spec)
	var last error
	for range 2 { // S1: stop after two refusals.
		out, err := h.CLI("submit", "--spec", path, "--request-key", key, "--json")
		if err == nil {
			if id := findString(envelopeData(t, out), "job_id"); id != "" {
				return id
			}
			err = fmt.Errorf("submit returned no job_id: %s", out)
		}
		last = err
	}
	t.Fatalf("S1: job seeding stopped: %v", last)
	return ""
}

func batchCursor(t testing.TB, capture Capture) int64 {
	t.Helper()
	data := envelopeData(t, capture.Body)
	cursor, ok := data["next_cursor"].(float64)
	if !ok {
		t.Fatalf("events batch without next_cursor: %s", capture.Body)
	}
	return int64(cursor)
}

// Seed registers resources, acquires locks, runs and captures jobs, then
// purges the finished job (PLAN §4 steps 1–8).
func (h *Isolated) Seed(t testing.TB) Seeded {
	t.Helper()
	var s Seeded
	local := map[string]any{"schema": "haepari.resource/v1", "id": "e26-local", "kind": "local", "execution_mode": "managed",
		"capacity": 1, "revision": 1, "adapter": map[string]any{"qualification_reference": "haepari-package-example"},
		"cleanup": map[string]any{"policy_reference": "owned-workspace"}}
	lock := map[string]any{"schema": "haepari.resource/v1", "kind": "lock", "id": "e26-lock", "capacity": 1,
		"liveness_seconds": 120, "max_hold_seconds": 21600}
	for name, spec := range map[string]map[string]any{"resource-local.json": local, "resource-lock.json": lock} {
		h.cli(t, "resource", "register", "--file", h.writeJSON(name, spec), "--json")
	}
	for _, acquire := range [][]string{
		{"--request-key", "e26-lk-1", "--holder", "mulgae:s1:r1"},
		{"--request-key", "e26-lk-2", "--holder", "<b>x</b>", "--queue-seconds", "120"},
	} {
		reply := h.cli(t, append(append([]string{"lock", "acquire", "e26-lock"}, acquire...), "--json")...)
		for _, key := range []string{"grant_id", "request_id"} {
			if value := findString(reply, key); value != "" {
				s.Canaries = append(s.Canaries, value)
			}
		}
		s.Canaries = append(s.Canaries, acquire[1])
	}
	s.Live = append(s.Live, h.Capture(t, "/v1/locks", ""), h.Capture(t, "/v1/locks", "limit=1"))

	bundle := filepath.Join(h.Home, "bundle")
	if err := os.MkdirAll(filepath.Join(bundle, "source"), 0o700); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{"input.txt": "e26 observer capture\n", "scenarios.md": "# Scenarios\n\n## e26-check\n\nObserve the job.\n"} {
		if err := os.WriteFile(filepath.Join(bundle, "source", name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	s.Canaries = append(s.Canaries, "e26-job-auto", "e26-job-manual", h.Root, h.Home, h.tmp[0], h.tmp[1], h.Installation)
	s.AutoJob = h.submit(t, h.jobSpec(t, bundle, "auto"), "e26-job-auto")
	if _, err := h.CLI("wait", s.AutoJob, "--timeout", "60s", "--json"); err != nil {
		t.Fatalf("auto job did not pass: %v", err)
	}
	autoInspect := h.Capture(t, "/v1/jobs/"+s.AutoJob, "")
	autoEvents := h.Capture(t, "/v1/jobs/"+s.AutoJob+"/events", "")
	s.autoCursor = batchCursor(t, autoEvents)
	s.Live = append(s.Live, autoInspect, autoEvents)

	s.ManualJob = h.submit(t, h.jobSpec(t, bundle, "manual"), "e26-job-manual")
	manualEvents := h.Capture(t, "/v1/jobs/"+s.ManualJob+"/events", "")
	s.manualCursor = batchCursor(t, manualEvents)
	s.Live = append(s.Live, h.Capture(t, "/v1/resources", ""), h.Capture(t, "/v1/resources", "limit=1"),
		h.Capture(t, "/v1/resources/e26-local", ""), h.Capture(t, "/v1/jobs", ""), h.Capture(t, "/v1/jobs", "limit=1"),
		h.Capture(t, "/v1/jobs/"+s.ManualJob, ""), manualEvents)
	for _, capture := range s.Live {
		for _, key := range []string{"request_key", "grant_id", "request_id", "next_cursor", "object_id", "submitted_digest", "input_digest"} {
			var doc any
			if json.Unmarshal(capture.Body, &doc) == nil {
				if value := findString(doc, key); value != "" {
					s.Canaries = append(s.Canaries, value)
				}
			}
		}
	}

	s.Live = append(s.Live,
		h.CaptureFollow(t, "/v1/jobs/"+s.AutoJob+"/events", fmt.Sprintf("after=%d&follow=1", s.autoCursor), true),
		h.CaptureFollow(t, "/v1/jobs/"+s.ManualJob+"/events", fmt.Sprintf("after=%d&follow=1", s.manualCursor), false))

	revision := int64(envelopeData(t, autoInspect.Body)["receipt"].(map[string]any)["job_revision"].(float64))
	if out, err := h.CLI("purge", s.AutoJob, "--expected-revision", strconv.FormatInt(revision, 10), "--json"); err != nil {
		s.PurgeRefusal = fmt.Sprintf("%v %s", err, out) // S3
		return s
	}
	s.Purged = []Capture{h.Capture(t, "/v1/jobs/"+s.AutoJob, ""), h.Capture(t, "/v1/jobs/"+s.AutoJob+"/events", ""),
		h.CaptureFollow(t, "/v1/jobs/"+s.AutoJob+"/events", fmt.Sprintf("after=%d&follow=1", s.autoCursor), true)}
	return s
}

// AutoCursor and ManualCursor are the snapshot next_cursor values Gul resumes from.
func (s Seeded) AutoCursor() int64   { return s.autoCursor }
func (s Seeded) ManualCursor() int64 { return s.manualCursor }

// Stop cancels the manual job, stops the controller, scans for orphans and
// fails on any (PLAN §4 step 9). It is safe to call more than once.
func (h *Isolated) Stop() {
	if h.cmd == nil || h.cmd.Process == nil {
		return
	}
	select {
	case <-h.exited:
	default:
		h.cancelRunning()
		_ = h.cmd.Process.Signal(syscall.SIGTERM)
		select {
		case <-h.exited:
		case <-time.After(10 * time.Second):
			_ = h.cmd.Process.Kill()
			<-h.exited
		}
	}
	h.cmd = nil
	if leaked := h.scan(); len(leaked) != 0 {
		h.t.Errorf("isolated Haepari processes outlived the controller and were killed: %v", leaked)
	}
}

func (h *Isolated) cancelRunning() {
	out, err := h.CLI("jobs", "list", "--json")
	if err != nil {
		h.t.Errorf("list jobs before cleanup: %v", err)
		return
	}
	var envelope struct {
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
	if err := json.Unmarshal(out, &envelope); err != nil {
		h.t.Errorf("jobs: %s", out)
		return
	}
	for _, job := range envelope.Data.Jobs {
		receipt := job.Receipt
		if receipt.JobState == "finished" {
			continue
		}
		if _, err := h.CLI("cancel", receipt.JobID, "--expected-revision", strconv.FormatInt(receipt.JobRevision, 10), "--json"); err != nil {
			h.t.Errorf("cancel %s: %v", receipt.JobID, err)
			continue
		}
		// A terminal verdict exits 0, 1, 3 or 4 (CANCELLED); anything else
		// is not a terminal answer.
		_, err := h.CLI("wait", receipt.JobID, "--timeout", "30s", "--json")
		var exit *exec.ExitError
		if err != nil && (!errors.As(err, &exit) || !slices.Contains([]int{1, 3, 4}, exit.ExitCode())) {
			h.t.Errorf("wait for cancelled %s: %v", receipt.JobID, err)
		}
	}
}

// scan kills and reports any process that references the isolated paths.
func (h *Isolated) scan() []string {
	out, err := exec.Command("/bin/ps", "-axo", "pid=,command=").Output()
	if err != nil {
		h.t.Errorf("process scan: %v", err)
		return nil
	}
	markers := []string{h.Binary, h.Root, h.Home, h.tmp[0], h.tmp[1]}
	var leaked []string
	for line := range strings.Lines(string(out)) {
		fields := strings.Fields(line)
		if len(fields) < 2 || !slices.ContainsFunc(markers, func(marker string) bool { return strings.Contains(line, marker) }) {
			continue
		}
		if pid, err := strconv.Atoi(fields[0]); err == nil && pid != os.Getpid() {
			_ = syscall.Kill(pid, syscall.SIGKILL)
			leaked = append(leaked, strings.TrimSpace(line))
		}
	}
	return leaked
}

// RootLink is the root's /tmp spelling, which resolves through a symlink.
func (h *Isolated) RootLink() string { return h.tmp[1] }

// Output is the controller's combined output, for failure diagnostics.
func (h *Isolated) Output() string { return h.output.String() }
