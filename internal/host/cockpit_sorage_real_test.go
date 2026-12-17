package host

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/fanin"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	"github.com/rootkernel/gul/internal/domain"
)

const (
	sorageRealBinEnv      = "GUL_E29_SORAGE_BIN"
	sorageV016RealBinEnv  = "GUL_E29_SORAGE_V016_BIN"
	sorageEPIC026BinarySH = "1ee60019e3ecc781985eec30134c861ffb74d916eeed920fba0f1888dc86c2e1"
	sorageV016BinarySHA   = "31e2a3ec197b03ce4c3f99779cd271c7482d78e1e0da3169d3ffc074b595b228"
)

func sha256File(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func freeLoopbackPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

func runIsolatedSorage(t *testing.T, bin, cwd string, env []string, args ...string) []byte {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = cwd
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("sorage %v failed: %v\noutput:\n%s", args, err, out)
	}
	return out
}

func prepareIsolatedSorageBinary(t *testing.T, envName, wantSHA, prefix string) (workRoot, binCopy, sorageHome, homeDir, tmpDir string, sorageEnv []string, stopDaemon func()) {
	t.Helper()
	srcBin := os.Getenv(envName)
	if srcBin == "" {
		t.Skipf("set %s to run isolated real sorage binary tests", envName)
	}
	if !filepath.IsAbs(srcBin) {
		t.Fatalf("%s must be an absolute path, got %q", envName, srcBin)
	}
	info, err := os.Stat(srcBin)
	if err != nil || !info.Mode().IsRegular() {
		t.Fatalf("%s stat failed or not regular file: %v", srcBin, err)
	}
	gotHash, err := sha256File(srcBin)
	if err != nil {
		t.Fatalf("hash %s: %v", srcBin, err)
	}
	if gotHash != wantSHA {
		t.Fatalf("%s SHA-256=%s want=%s", srcBin, gotHash, wantSHA)
	}

	// Short /private/tmp path keeps <SORAGE_HOME>/run/daemon.sock well under 103 bytes.
	workRoot, err = os.MkdirTemp("/private/tmp", prefix)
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

	binCopy = filepath.Join(workRoot, "sorage")
	rawBin, err := os.ReadFile(srcBin)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(binCopy, rawBin, 0o700); err != nil {
		t.Fatal(err)
	}
	rehash, err := sha256File(binCopy)
	if err != nil || rehash != wantSHA {
		t.Fatalf("copied binary SHA-256=%s err=%v want=%s", rehash, err, wantSHA)
	}

	homeDir = filepath.Join(workRoot, "h")
	sorageHome = filepath.Join(workRoot, "s")
	tmpDir = filepath.Join(workRoot, "t")
	for _, dir := range []string{homeDir, tmpDir} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if sock, err := serviceclient.SorageSocketPath(sorageHome); err != nil {
		// sorageHome may not exist yet before init; check length directly.
		if len(filepath.Join(sorageHome, "run", "daemon.sock")) > 103 {
			t.Fatalf("sorage socket path too long (%d): %v", len(filepath.Join(sorageHome, "run", "daemon.sock")), err)
		}
	} else if len(sock) > 103 {
		t.Fatalf("sorage socket path too long: %s", sock)
	}

	sorageEnv = []string{
		"PATH=/usr/bin:/bin",
		"HOME=" + homeDir,
		"TMPDIR=" + tmpDir,
		"SORAGE_HOME=" + sorageHome,
		"SORAGE_WEB_SUPPRESS_OPEN=1",
	}

	var daemonStopped atomic.Bool
	stopOnce := func() {
		if daemonStopped.Swap(true) {
			return
		}
		var pid int
		if raw, err := os.ReadFile(serviceclient.SorageDaemonRecordPath(sorageHome)); err == nil {
			var rec serviceclient.SorageDaemonRecord
			if json.Unmarshal(raw, &rec) == nil {
				pid = rec.PID
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, binCopy, "daemon", "stop", "--json")
		cmd.Dir = workRoot
		cmd.Env = sorageEnv
		stopOut, stopErr := cmd.CombinedOutput()
		if pid <= 1 {
			if stopErr != nil && !strings.Contains(strings.ToLower(string(stopOut)), "not running") {
				t.Errorf("sorage daemon stop failed (no pid): %v\noutput:\n%s", stopErr, stopOut)
			}
			return
		}
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			if err := syscall.Kill(pid, 0); err != nil {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		psOut, psErr := exec.Command("ps", "-p", strconv.Itoa(pid), "-o", "command=").Output()
		cmdline := strings.TrimSpace(string(psOut))
		if psErr == nil && strings.Contains(cmdline, binCopy) {
			_ = syscall.Kill(pid, syscall.SIGKILL)
			killDeadline := time.Now().Add(2 * time.Second)
			for time.Now().Before(killDeadline) {
				if err := syscall.Kill(pid, 0); err != nil {
					break
				}
				time.Sleep(50 * time.Millisecond)
			}
			t.Errorf("owned sorage daemon pid %d (%q) required fallback SIGKILL (stopErr=%v out=%s)", pid, cmdline, stopErr, stopOut)
			return
		}
		if err := syscall.Kill(pid, 0); err == nil {
			t.Errorf("sorage daemon pid %d remained alive after stop with unexpected command %q (psErr=%v)", pid, cmdline, psErr)
		}
	}
	stopDaemon = func() {
		daemonStopped.Store(false)
		stopOnce()
	}
	t.Cleanup(stopDaemon)
	return workRoot, binCopy, sorageHome, homeDir, tmpDir, sorageEnv, stopDaemon
}

func TestSorageEPIC026RealUDSAdapter(t *testing.T) {
	workRoot, binCopy, sorageHome, _, _, sorageEnv, stopDaemon := prepareIsolatedSorageBinary(
		t, sorageRealBinEnv, sorageEPIC026BinarySH, "e29-*",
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

	// Register two projects (alpha, beta) and send two Handoffs.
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
	runIsolatedSorage(t, binCopy, senderDir, sorageEnv, "send", "--to", "beta", "--title", "Real K6 Handoff 1", "--body", "# Hello from Sorage EPIC-026\n\nArtifact body bytes.\n", "--json")
	runIsolatedSorage(t, binCopy, senderDir, sorageEnv, "send", "--to", "beta", "--title", "Real K6 Handoff 2", "--body", "Second artifact body.\n", "--json")

	// Seed two real Channels (open + closed), participants, messages (handled & unhandled)
	// before starting the daemon so E29-T2 live UDS Channel reads & pagination can be verified.
	runIsolatedSorage(t, binCopy, workRoot, sorageEnv, "channel", "create", "ops-e29", "--title", "Real E29 Channel", "--main", "lead", "--json")
	runIsolatedSorage(t, binCopy, workRoot, sorageEnv, "channel", "add", "ops-e29", "worker-1", "--role", "worker", "--json")
	runIsolatedSorage(t, binCopy, workRoot, sorageEnv, "channel", "add", "ops-e29", "judge-1", "--role", "judge", "--json")
	runIsolatedSorage(t, binCopy, workRoot, sorageEnv, "channel", "post", "ops-e29", "--from", "worker-1", "--kind", "report", "--ref", "E29-T1", "--body", "Handled report message", "--json")
	runIsolatedSorage(t, binCopy, workRoot, sorageEnv, "channel", "ack", "ops-e29", "1", "--note", "Acked seq 1", "--json")
	runIsolatedSorage(t, binCopy, workRoot, sorageEnv, "channel", "post", "ops-e29", "--from", "worker-1", "--kind", "question", "--ref", "E29-T2", "--body", "Unhandled question message", "--json")
	runIsolatedSorage(t, binCopy, workRoot, sorageEnv, "channel", "post", "ops-e29", "--from", "judge-1", "--kind", "relay_request", "--to", "worker-1", "--body", "Unhandled relay message", "--json")
	runIsolatedSorage(t, binCopy, workRoot, sorageEnv, "channel", "create", "archive-e29", "--title", "Closed E29 Channel", "--main", "lead", "--json")
	runIsolatedSorage(t, binCopy, workRoot, sorageEnv, "channel", "close", "archive-e29", "--json")

	// Start daemon over UDS without reading any token or opening a browser.
	runIsolatedSorage(t, binCopy, workRoot, sorageEnv, "daemon", "start", "--json")

	sockPath, err := serviceclient.SorageSocketPath(sorageHome)
	if err != nil {
		t.Fatalf("SorageSocketPath(%q): %v", sorageHome, err)
	}
	if _, err := os.Stat(sockPath); err != nil {
		t.Fatalf("expected live UDS at %s: %v", sockPath, err)
	}

	// REQ-SORAGE-002 runtime proof against real sorage-epic026: chmod state/api-token
	// to 0000 for Gul's entire UDS lifecycle (restoring 0600 in LIFO cleanup before
	// stopDaemon) so Gul literally cannot open or read Sorage's root token.
	stateTokenPath := filepath.Join(sorageHome, "state", "api-token")
	if _, err := os.Stat(stateTokenPath); err != nil {
		t.Fatalf("expected real sorage state/api-token at %s: %v", stateTokenPath, err)
	}
	lockStateToken := func() {
		t.Helper()
		if err := os.Chmod(stateTokenPath, 0o000); err != nil {
			t.Fatalf("chmod 0000 %s: %v", stateTokenPath, err)
		}
		if _, err := os.ReadFile(stateTokenPath); !errors.Is(err, os.ErrPermission) {
			t.Fatalf("expected permission error reading chmod-0000 %s, got %v", stateTokenPath, err)
		}
	}
	unlockStateToken := func() {
		_ = os.Chmod(stateTokenPath, 0o600)
	}
	t.Cleanup(unlockStateToken)
	lockStateToken()

	// Boot authenticated Gul Host wired solely to sorageHome (zero credential path).
	f := platformConfigured(t, config(t), platformSockets(t), "", func(c *Config) {
		c.CockpitServices = nil
	})
	f.desktop.save(t, sorageRegistrationPB(sorageHome))
	platformRow(t, f.desktop.list(t, string(domain.ToolSorage), ""), domain.ToolSorage, domain.ToolCompatible)

	// 1. Verify runtime.identity, runtime.changes, project.list, and project.get (stripping host paths).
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
	projListRaw := f.remote.invokeNoPace(t, router.Request{Tool: domain.ToolSorage, Operation: "project.list"}, http.StatusOK)
	if !strings.Contains(string(projListRaw), `"alpha"`) || bytes.Contains(projListRaw, []byte(senderDir)) {
		t.Fatalf("project.list=%s", projListRaw)
	}
	projGetRaw := f.remote.invokeNoPace(t, router.Request{
		Tool: domain.ToolSorage, Operation: "project.get",
		Arguments: router.Arguments{Params: map[string]string{"id": "alpha"}},
	}, http.StatusOK)
	if bytes.Contains(projGetRaw, []byte(senderDir)) || bytes.Contains(projGetRaw, []byte(workRoot)) {
		t.Fatalf("project.get leaked host directory path: %s", projGetRaw)
	}

	// 2. Open live Watch stream on sorage.changes and capture initial snapshot.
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
		if err := json.Unmarshal(raw, &out); err != nil {
			return watchChanges{}, false
		}
		return out, true
	}
	snap1 := waitWatch("initial real sorage.changes snapshot", func(fr fanin.Frame) bool {
		return fr.Tool == domain.ToolSorage && fr.Source == SorageChangesDataKey && fr.Type == "snapshot" && len(fr.Data) > 0
	})
	wc1, ok := decodeWatchChanges(snap1)
	if !ok || wc1.Domains.Handoffs == "" {
		t.Fatalf("decode initial real sorage.changes: %+v", snap1.Data)
	}

	// 3. Verify handoff.list pagination (limit=1 -> nextCursor string -> page 2 null).
	page1Raw := f.remote.invokeNoPace(t, router.Request{
		Tool: domain.ToolSorage, Operation: "handoff.list",
		Arguments: router.Arguments{Query: map[string]string{"limit": "1"}},
	}, http.StatusOK)
	if bytes.Contains(page1Raw, []byte(senderDir)) || bytes.Contains(page1Raw, []byte(sorageHome)) {
		t.Fatalf("handoff.list leaked host path: %s", page1Raw)
	}
	page1 := decodeInvokeResult(t, page1Raw)
	if page1.Page == nil || len(page1.Page.NextCursor) == 0 || string(page1.Page.NextCursor) == "null" {
		t.Fatalf("expected non-null nextCursor on page 1: page=%+v raw=%s", page1.Page, page1Raw)
	}
	var nextCur string
	if err := json.Unmarshal(page1.Page.NextCursor, &nextCur); err != nil || nextCur == "" {
		t.Fatalf("decode page1 nextCursor: %v (%s)", err, page1.Page.NextCursor)
	}
	var listData struct {
		Handoffs []struct {
			ID         string `json:"id"`
			Revision   int    `json:"revision"`
			RowVersion int    `json:"rowVersion"`
		} `json:"handoffs"`
	}
	if err := json.Unmarshal(page1.Data, &listData); err != nil || len(listData.Handoffs) != 1 {
		t.Fatalf("decode page1 handoffs: %v raw=%s", err, page1.Data)
	}
	handoffID := listData.Handoffs[0].ID

	page2Raw := f.remote.invokeNoPace(t, router.Request{
		Tool: domain.ToolSorage, Operation: "handoff.list",
		Arguments: router.Arguments{Query: map[string]string{"limit": "1", "cursor": nextCur}},
	}, http.StatusOK)
	page2 := decodeInvokeResult(t, page2Raw)
	if page2.Page == nil || string(page2.Page.NextCursor) != "null" {
		t.Fatalf("expected null nextCursor on page 2: page=%+v raw=%s", page2.Page, page2Raw)
	}

	// 4. Verify handoff.get, handoff.artifact, handoff.review_note.get, handoff.events.
	hGetRaw := f.remote.invokeNoPace(t, router.Request{
		Tool: domain.ToolSorage, Operation: "handoff.get",
		Arguments: router.Arguments{Params: map[string]string{"id": handoffID}},
	}, http.StatusOK)
	if bytes.Contains(hGetRaw, []byte(sorageHome)) || bytes.Contains(hGetRaw, []byte(senderDir)) {
		t.Fatalf("handoff.get leaked host path: %s", hGetRaw)
	}
	f.remote.invokeNoPace(t, router.Request{
		Tool: domain.ToolSorage, Operation: "handoff.artifact",
		Arguments: router.Arguments{Params: map[string]string{"id": handoffID}},
	}, http.StatusOK)
	f.remote.invokeNoPace(t, router.Request{
		Tool: domain.ToolSorage, Operation: "handoff.review_note.get",
		Arguments: router.Arguments{Params: map[string]string{"id": handoffID}},
	}, http.StatusOK)
	f.remote.invokeNoPace(t, router.Request{
		Tool: domain.ToolSorage, Operation: "handoff.events",
		Arguments: router.Arguments{Params: map[string]string{"id": handoffID}},
	}, http.StatusOK)

	// 5. Verify handoff.content via Cockpit/Download (?disposition=attachment injected, Range 206, Range 416).
	dlResp, dlBody := f.remote.downloadResp(t, router.Request{
		Tool: domain.ToolSorage, Operation: "handoff.content",
		Arguments: router.Arguments{Params: map[string]string{"id": handoffID}},
	}, http.StatusOK)
	if len(dlBody) == 0 || !strings.HasPrefix(dlResp.Header.Get("Content-Disposition"), "attachment;") ||
		dlResp.Header.Get("X-Content-Type-Options") != "nosniff" || dlResp.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("download headers=%v body=%q", dlResp.Header, dlBody)
	}
	resp206, part := f.remote.downloadResp(t, router.Request{
		Tool: domain.ToolSorage, Operation: "handoff.content",
		Arguments: router.Arguments{
			Params:  map[string]string{"id": handoffID},
			Headers: map[string]string{"Range": "bytes=0-5"},
		},
	}, http.StatusPartialContent)
	if len(part) != 6 || !strings.HasPrefix(resp206.Header.Get("Content-Range"), "bytes 0-5/") {
		t.Fatalf("206 part=%q range=%q", part, resp206.Header.Get("Content-Range"))
	}
	resp416, _ := f.remote.downloadResp(t, router.Request{
		Tool: domain.ToolSorage, Operation: "handoff.content",
		Arguments: router.Arguments{
			Params:  map[string]string{"id": handoffID},
			Headers: map[string]string{"Range": "bytes=99999-100000"},
		},
	}, http.StatusRequestedRangeNotSatisfiable)
	if !strings.HasPrefix(resp416.Header.Get("Content-Range"), "bytes */") {
		t.Fatalf("416 Content-Range=%q", resp416.Header.Get("Content-Range"))
	}

	// 6. Verify K6 Handoff mutations with mandatory expectedRowVersion (pin, unpin, accept)
	// and confirm Watch sorage.changes reflects the domains.handoffs bump!
	readHandoffVersion := func() (int, int) {
		t.Helper()
		raw := f.remote.invokeNoPace(t, router.Request{
			Tool: domain.ToolSorage, Operation: "handoff.get",
			Arguments: router.Arguments{Params: map[string]string{"id": handoffID}},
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

	// Omitting expectedRowVersion on pin fails closed locally at the router (400) against the K6 schema.
	f.remote.invoke(t, router.Request{
		Tool: domain.ToolSorage, Operation: "handoff.pin",
		Arguments: router.Arguments{Params: map[string]string{"id": handoffID}},
	}, http.StatusBadRequest)

	_, rv := readHandoffVersion()
	f.remote.invoke(t, router.Request{
		Tool: domain.ToolSorage, Operation: "handoff.pin",
		Arguments: router.Arguments{
			Params: map[string]string{"id": handoffID},
			Body:   json.RawMessage(`{"expectedRowVersion":` + strconv.Itoa(rv) + `}`),
		},
	}, http.StatusOK)

	_, rv = readHandoffVersion()
	f.remote.invoke(t, router.Request{
		Tool: domain.ToolSorage, Operation: "handoff.unpin",
		Arguments: router.Arguments{
			Params: map[string]string{"id": handoffID},
			Body:   json.RawMessage(`{"expectedRowVersion":` + strconv.Itoa(rv) + `}`),
		},
	}, http.StatusOK)

	rev, rv := readHandoffVersion()
	acceptBody, _ := json.Marshal(map[string]any{"expectedRevision": rev, "expectedRowVersion": rv})
	acceptRaw := f.remote.invoke(t, router.Request{
		Tool: domain.ToolSorage, Operation: "handoff.accept",
		Arguments: router.Arguments{Params: map[string]string{"id": handoffID}, Body: acceptBody},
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

	// 7. Verify all 5 Memo mutations + Idempotency-Mode: replay-only + pagination
	// and confirm Watch sorage.changes reflects domains.memos bump!
	memoKey := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	memoAddBody, _ := json.Marshal(map[string]any{
		"projectId": alphaID,
		"title":     "Real K6 Memo",
		"body":      "Created through Gul Cockpit against real sorage-epic026 over UDS",
	})
	memoAddRaw := f.remote.invoke(t, router.Request{
		Tool: domain.ToolSorage, Operation: "memo.add",
		Key:       memoKey,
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
		Tool: domain.ToolSorage, Operation: "memo.add",
		Key:       memoKey,
		Recover:   true,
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

	memo2Body, _ := json.Marshal(map[string]any{
		"projectId": alphaID,
		"title":     "Real K6 Memo /api/v1/memos",
		"body":      "Second memo for real sorage-epic026 pagination verification",
	})
	memo2Raw := f.remote.invoke(t, router.Request{
		Tool: domain.ToolSorage, Operation: "memo.add",
		Key:       "dddddddd-dddd-4ddd-8ddd-dddddddddddd",
		Arguments: router.Arguments{Body: memo2Body},
	}, http.StatusOK)
	if !strings.Contains(string(memo2Raw), `"Real K6 Memo /api/v1/memos"`) {
		t.Fatalf("real memo.add title mangled: %s", memo2Raw)
	}

	mPage1Raw := f.remote.invokeNoPace(t, router.Request{
		Tool: domain.ToolSorage, Operation: "memo.list",
		Arguments: router.Arguments{Query: map[string]string{"allProjects": "true", "limit": "1"}},
	}, http.StatusOK)
	mPage1 := decodeInvokeResult(t, mPage1Raw)
	var memoCur string
	if mPage1.Page == nil || json.Unmarshal(mPage1.Page.NextCursor, &memoCur) != nil || memoCur == "" {
		t.Fatalf("real memo.list page 1 missing nextCursor: page=%+v raw=%s", mPage1.Page, mPage1Raw)
	}
	mPage2Raw := f.remote.invokeNoPace(t, router.Request{
		Tool: domain.ToolSorage, Operation: "memo.list",
		Arguments: router.Arguments{Query: map[string]string{"allProjects": "true", "limit": "1", "cursor": memoCur}},
	}, http.StatusOK)
	mPage2 := decodeInvokeResult(t, mPage2Raw)
	if mPage2.Page == nil || string(mPage2.Page.NextCursor) != "null" {
		t.Fatalf("real memo.list page 2 expected null nextCursor: page=%+v raw=%s", mPage2.Page, mPage2Raw)
	}

	f.remote.invokeNoPace(t, router.Request{
		Tool: domain.ToolSorage, Operation: "memo.get",
		Arguments: router.Arguments{Params: map[string]string{"id": memoID}},
	}, http.StatusOK)

	mrv := memoResp.Data.Memo.RowVersion
	updBody, _ := json.Marshal(map[string]any{
		"expectedRowVersion": mrv,
		"projectId":          alphaID,
		"title":              "Updated Real K6 Memo",
		"body":               "Updated body",
	})
	updRaw := f.remote.invoke(t, router.Request{
		Tool: domain.ToolSorage, Operation: "memo.update",
		Key:       "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb",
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
		{"memo.done", "cccccccc-cccc-4ccc-8ccc-ccccccccccc1"},
		{"memo.reopen", "cccccccc-cccc-4ccc-8ccc-ccccccccccc2"},
		{"memo.dismiss", "cccccccc-cccc-4ccc-8ccc-ccccccccccc3"},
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

	// 7b. Verify E29-T2 read-only Channels over live real sorage-epic026 UDS:
	// channel.list (state + nextCursor), channel.get (roster + counts),
	// channel.messages (all=false default, all=true, after, limit, kind, from),
	// zero bodyPath/host-path leaks on local & remote, and domains.channels Watch bump.
	{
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
		openOnlyRaw := f.remote.invokeNoPace(t, router.Request{
			Tool: domain.ToolSorage, Operation: "channel.list",
			Arguments: router.Arguments{Query: map[string]string{"state": "open"}},
		}, http.StatusOK)
		if !strings.Contains(string(openOnlyRaw), `"ops-e29"`) || strings.Contains(string(openOnlyRaw), `"archive-e29"`) {
			t.Fatalf("real channel.list state=open mismatch: %s", openOnlyRaw)
		}

		chGetRaw := f.remote.invokeNoPace(t, router.Request{
			Tool: domain.ToolSorage, Operation: "channel.get",
			Arguments: router.Arguments{Params: map[string]string{"channel": "ops-e29"}},
		}, http.StatusOK)
		if bytes.Contains(chGetRaw, []byte(sorageHome)) || bytes.Contains(chGetRaw, []byte(workRoot)) {
			t.Fatalf("real channel.get leaked path: %s", chGetRaw)
		}
		if res := decodeInvokeResult(t, chGetRaw); res.Page != nil {
			t.Fatalf("real channel.get must have nil Page, got %+v", res.Page)
		}
		if !strings.Contains(string(chGetRaw), `"worker-1"`) || !strings.Contains(string(chGetRaw), `"messageCount":3`) || !strings.Contains(string(chGetRaw), `"unhandledCount":2`) {
			t.Fatalf("real channel.get unexpected payload: %s", chGetRaw)
		}

		// Default all=false: unhandled only (seq 2 & 3, NOT seq 1), zero bodyPath on BOTH local & remote!
		for _, br := range []platformBrowser{f.local, f.remote} {
			defRaw := br.invokeNoPace(t, router.Request{
				Tool: domain.ToolSorage, Operation: "channel.messages",
				Arguments: router.Arguments{Params: map[string]string{"channel": "ops-e29"}},
			}, http.StatusOK)
			if bytes.Contains(defRaw, []byte(`"bodyPath"`)) || bytes.Contains(defRaw, []byte(sorageHome)) || bytes.Contains(defRaw, []byte(workRoot)) {
				t.Fatalf("real channel.messages leaked bodyPath or host path: %s", defRaw)
			}
			if res := decodeInvokeResult(t, defRaw); res.Page != nil {
				t.Fatalf("real channel.messages must have nil Page, got %+v", res.Page)
			}
			if strings.Contains(string(defRaw), `"Handled report message"`) || !strings.Contains(string(defRaw), `"Unhandled question message"`) {
				t.Fatalf("real channel.messages default all=false mismatch: %s", defRaw)
			}
		}

		// Explicit all=true includes handled seq 1 + handleNote.
		allRaw := f.remote.invokeNoPace(t, router.Request{
			Tool: domain.ToolSorage, Operation: "channel.messages",
			Arguments: router.Arguments{
				Params: map[string]string{"channel": "ops-e29"},
				Query:  map[string]string{"all": "true"},
			},
		}, http.StatusOK)
		if !strings.Contains(string(allRaw), `"Handled report message"`) || !strings.Contains(string(allRaw), `"Acked seq 1"`) || bytes.Contains(allRaw, []byte(`"bodyPath"`)) {
			t.Fatalf("real channel.messages all=true mismatch: %s", allRaw)
		}

		// after + limit + kind + from filters.
		afterRaw := f.remote.invokeNoPace(t, router.Request{
			Tool: domain.ToolSorage, Operation: "channel.messages",
			Arguments: router.Arguments{
				Params: map[string]string{"channel": "ops-e29"},
				Query:  map[string]string{"all": "true", "after": "2", "limit": "1"},
			},
		}, http.StatusOK)
		if !strings.Contains(string(afterRaw), `"Unhandled relay message"`) || strings.Contains(string(afterRaw), `"Unhandled question message"`) {
			t.Fatalf("real channel.messages after=2 limit=1 mismatch: %s", afterRaw)
		}
		kindFromRaw := f.remote.invokeNoPace(t, router.Request{
			Tool: domain.ToolSorage, Operation: "channel.messages",
			Arguments: router.Arguments{
				Params: map[string]string{"channel": "ops-e29"},
				Query:  map[string]string{"all": "true", "kind": "question", "from": "worker-1"},
			},
		}, http.StatusOK)
		if !strings.Contains(string(kindFromRaw), `"Unhandled question message"`) || strings.Contains(string(kindFromRaw), `"Handled report message"`) {
			t.Fatalf("real channel.messages kind/from mismatch: %s", kindFromRaw)
		}

		// Blocking wait query & Channel write ops fail closed locally.
		f.remote.invokeNoPace(t, router.Request{
			Tool: domain.ToolSorage, Operation: "channel.messages",
			Arguments: router.Arguments{Params: map[string]string{"channel": "ops-e29"}, Query: map[string]string{"wait": "true"}},
		}, http.StatusBadRequest)
		f.remote.invoke(t, router.Request{
			Tool: domain.ToolSorage, Operation: "channel.post",
		}, http.StatusForbidden)

		// Post a live message via isolated CLI -> verify domains.channels marker bumps in live Watch!
		beforeChMarker := chDoc.Data.Domains.Channels
		unlockStateToken()
		runIsolatedSorage(t, binCopy, workRoot, sorageEnv, "channel", "post", "ops-e29", "--from", "worker-1", "--kind", "report", "--body", "Live Watch domains.channels bump", "--json")
		lockStateToken()
		waitWatch("real sorage.changes domains.channels bump", func(fr fanin.Frame) bool {
			if fr.Tool != domain.ToolSorage || fr.Source != SorageChangesDataKey || len(fr.Data) == 0 {
				return false
			}
			wc, ok := decodeWatchChanges(fr)
			return ok && wc.Domains.Channels != "" && wc.Domains.Channels != beforeChMarker
		})
	}

	// 8. Verify Mac-local admin_config (runtime.reload & config.update with If-Match + expectedRevision)
	// and confirm remote admin_config is denied.
	f.remote.stepUp(t)
	f.remote.invoke(t, router.Request{
		Tool: domain.ToolSorage, Operation: "runtime.reload", Confirmed: true,
	}, http.StatusForbidden)

	f.desktop.stepUp(t)
	reloadRaw := f.desktop.invoke(t, router.Request{
		Tool: domain.ToolSorage, Operation: "runtime.reload", Confirmed: true,
	}, http.StatusOK)
	if bytes.Contains(reloadRaw, []byte(sorageHome)) || bytes.Contains(reloadRaw, []byte(workRoot)) {
		t.Fatalf("runtime.reload leaked host path: %s", reloadRaw)
	}

	// Fetch live ETag & configRevision directly from the isolated UDS GET /api/v1/config
	// to exercise real config.update precondition parity through Gul Cockpit.
	udsClient := &http.Client{
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(ctx, "unix", sockPath)
			},
		},
	}
	cfgResp, err := udsClient.Get("http://localhost/api/v1/config")
	if err != nil {
		t.Fatalf("GET /api/v1/config over isolated UDS: %v", err)
	}
	cfgBody, _ := io.ReadAll(cfgResp.Body)
	_ = cfgResp.Body.Close()
	if cfgResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/v1/config status=%d body=%s", cfgResp.StatusCode, cfgBody)
	}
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
		"key":              "gitBackup.largeArtifactWarningBytes",
		"value":            "10485760",
		"expectedRevision": cfgDoc.Data.Config.ConfigRevision,
	})
	cfgUpdRaw := f.desktop.invoke(t, router.Request{
		Tool: domain.ToolSorage, Operation: "config.update",
		Confirmed: true,
		Arguments: router.Arguments{
			Headers: map[string]string{"If-Match": cfgETag},
			Body:    cfgUpdBody,
		},
	}, http.StatusOK)
	if bytes.Contains(cfgUpdRaw, []byte(sorageHome)) || bytes.Contains(cfgUpdRaw, []byte(workRoot)) {
		t.Fatalf("config.update leaked host path: %s", cfgUpdRaw)
	}

	// 8b. Wire-level header audit against real sorage-epic026 via a local UDS
	// pass-through proxy (verifying zero Authorization headers and mandatory
	// Aquarium-Actor: user on discovery, Watch, Invoke, and Download).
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
			t.Fatalf("read real daemon.json: %v", err)
		}
		var realRec serviceclient.SorageDaemonRecord
		if err := json.Unmarshal(rawDaemon, &realRec); err != nil {
			t.Fatalf("parse real daemon.json: %v", err)
		}
		realRec.SocketPath = proxySock
		proxyDaemonRaw, err := json.Marshal(realRec)
		if err != nil {
			t.Fatal(err)
		}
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
		rp.Transport = &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(ctx, "unix", sockPath)
			},
		}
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

		// Exercise Invoke (incl. Channel reads), Watch, and Download through the wire recorder to real sorage-epic026.
		pf.remote.invokeNoPace(t, router.Request{Tool: domain.ToolSorage, Operation: "handoff.list"}, http.StatusOK)
		pf.remote.invokeNoPace(t, router.Request{Tool: domain.ToolSorage, Operation: "channel.list"}, http.StatusOK)
		pf.remote.invokeNoPace(t, router.Request{
			Tool: domain.ToolSorage, Operation: "channel.get",
			Arguments: router.Arguments{Params: map[string]string{"channel": "ops-e29"}},
		}, http.StatusOK)
		pf.remote.invokeNoPace(t, router.Request{
			Tool: domain.ToolSorage, Operation: "channel.messages",
			Arguments: router.Arguments{Params: map[string]string{"channel": "ops-e29"}},
		}, http.StatusOK)
		pf.remote.downloadResp(t, router.Request{
			Tool: domain.ToolSorage, Operation: "handoff.content",
			Arguments: router.Arguments{Params: map[string]string{"id": handoffID}},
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
		seenPaths := map[string]bool{}
		for _, call := range recorded {
			seenPaths[call.path] = true
			if auth := call.headers.Get("Authorization"); auth != "" {
				t.Fatalf("real sorage wire call %s %s sent unexpected Authorization: %q", call.method, call.path, auth)
			}
			if actor := call.headers.Get("Aquarium-Actor"); actor != "user" {
				t.Fatalf("real sorage wire call %s %s Aquarium-Actor=%q, want user", call.method, call.path, actor)
			}
			if via := call.headers.Get("Aquarium-Actor-Via"); via != "gul" {
				t.Fatalf("real sorage wire call %s %s Aquarium-Actor-Via=%q, want gul", call.method, call.path, via)
			}
			if client := call.headers.Get("Aquarium-Client"); client == "" {
				t.Fatalf("real sorage wire call %s %s missing Aquarium-Client", call.method, call.path)
			}
		}
		for _, wantPath := range []string{
			"/aquarium/v1/describe",
			contracts.SorageManifestPath,
			"/api/v1/changes",
			"/api/v1/handoffs",
			"/api/v1/handoffs/" + handoffID + "/artifact/content",
			"/api/v1/channels",
			"/api/v1/channels/ops-e29",
			"/api/v1/channels/ops-e29/messages",
		} {
			if !seenPaths[wantPath] {
				t.Fatalf("real sorage wire recorder missed %s; saw %v", wantPath, seenPaths)
			}
		}
	}

	// 9. Stop the real Sorage daemon -> Gul transitions to unavailable; restart -> Gul recovers cleanly!
	unlockStateToken()
	stopDaemon()
	platformRow(t, f.desktop.list(t, string(domain.ToolSorage), ""), domain.ToolSorage, domain.ToolUnavailable)
	f.remote.invokeNoPace(t, router.Request{Tool: domain.ToolSorage, Operation: "project.list"}, http.StatusBadGateway)

	runIsolatedSorage(t, binCopy, workRoot, sorageEnv, "daemon", "start", "--json")
	lockStateToken()
	platformRow(t, f.desktop.list(t, string(domain.ToolSorage), ""), domain.ToolSorage, domain.ToolCompatible)
	recoveredRaw := f.remote.invokeNoPace(t, router.Request{Tool: domain.ToolSorage, Operation: "project.list"}, http.StatusOK)
	if !strings.Contains(string(recoveredRaw), `"alpha"`) {
		t.Fatalf("post-restart project.list=%s", recoveredRaw)
	}
}

func TestSorageV016RealFailClosed(t *testing.T) {
	workRoot, binCopy, sorageHome, _, _, sorageEnv, _ := prepareIsolatedSorageBinary(
		t, sorageV016RealBinEnv, sorageV016BinarySHA, "e29v16-*",
	)
	port := freeLoopbackPort(t)
	runIsolatedSorage(t, binCopy, workRoot, sorageEnv, "init", "--non-interactive", "--port", strconv.Itoa(port), "--json")
	runIsolatedSorage(t, binCopy, workRoot, sorageEnv, "daemon", "start", "--json")

	// Confirm pre-EPIC-026 sorage v0.1.6 wrote daemon.json without socketPath and has no daemon.sock.
	rawRec, err := os.ReadFile(serviceclient.SorageDaemonRecordPath(sorageHome))
	if err != nil {
		t.Fatalf("read v0.1.6 daemon.json: %v", err)
	}
	var rec serviceclient.SorageDaemonRecord
	if err := json.Unmarshal(rawRec, &rec); err != nil || rec.SocketPath != "" {
		t.Fatalf("expected v0.1.6 daemon.json without socketPath, got %s (err=%v)", rawRec, err)
	}
	if _, err := os.Stat(filepath.Join(sorageHome, "run", "daemon.sock")); !os.IsNotExist(err) {
		t.Fatalf("expected no daemon.sock for v0.1.6, stat err=%v", err)
	}

	// Boot Gul Host registered against the running v0.1.6 Sorage root:
	// MUST fail closed (unavailable, Invoke 502) with zero loopback or CLI fallback!
	f := platformConfigured(t, config(t), platformSockets(t), "", func(c *Config) {
		c.CockpitServices = nil
	})
	f.desktop.save(t, sorageRegistrationPB(sorageHome))
	platformRow(t, f.desktop.list(t, string(domain.ToolSorage), ""), domain.ToolSorage, domain.ToolUnavailable)
	f.remote.invokeNoPace(t, router.Request{Tool: domain.ToolSorage, Operation: "project.list"}, http.StatusBadGateway)
	f.desktop.invokeNoPace(t, router.Request{Tool: domain.ToolSorage, Operation: "runtime.identity"}, http.StatusBadGateway)
}
