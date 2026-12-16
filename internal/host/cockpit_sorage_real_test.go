package host

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	"github.com/rootkernel/gul/internal/domain"
)

const (
	sorageRealBinEnv    = "GUL_E28_SORAGE_BIN"
	sorageV016BinarySHA = "31e2a3ec197b03ce4c3f99779cd271c7482d78e1e0da3169d3ffc074b595b228"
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

func TestSorageV016RealWireAdapter(t *testing.T) {
	srcBin := os.Getenv(sorageRealBinEnv)
	if srcBin == "" {
		t.Skipf("set %s to run isolated real sorage v0.1.6 wire tests", sorageRealBinEnv)
	}
	// Fail closed on relative path, missing file, or SHA-256 mismatch.
	if !filepath.IsAbs(srcBin) {
		t.Fatalf("%s must be an absolute path, got %q", sorageRealBinEnv, srcBin)
	}
	info, err := os.Stat(srcBin)
	if err != nil || !info.Mode().IsRegular() {
		t.Fatalf("%s stat failed or not regular file: %v", srcBin, err)
	}
	gotHash, err := sha256File(srcBin)
	if err != nil {
		t.Fatalf("hash %s: %v", srcBin, err)
	}
	if gotHash != sorageV016BinarySHA {
		t.Fatalf("%s SHA-256=%s want=%s", srcBin, gotHash, sorageV016BinarySHA)
	}

	// Copy & re-hash the binary into an isolated 0700 directory under /tmp/gul-e28-*.
	workRoot, err := os.MkdirTemp("/tmp", "gul-e28-real-*")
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
	rawBin, err := os.ReadFile(srcBin)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(binCopy, rawBin, 0o700); err != nil {
		t.Fatal(err)
	}
	rehash, err := sha256File(binCopy)
	if err != nil || rehash != sorageV016BinarySHA {
		t.Fatalf("copied binary SHA-256=%s err=%v want=%s", rehash, err, sorageV016BinarySHA)
	}

	homeDir := filepath.Join(workRoot, "home")
	sorageHome := filepath.Join(workRoot, "sorage-home")
	tmpDir := filepath.Join(workRoot, "tmp")
	senderDir := filepath.Join(workRoot, "ws", "alpha-workspace")
	recipientDir := filepath.Join(workRoot, "ws", "beta-workspace")
	credDir := filepath.Join(workRoot, "gul-cred")
	for _, dir := range []string{homeDir, tmpDir, senderDir, recipientDir, credDir} {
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

	// Always stop the isolated daemon on cleanup and confirm 0 leftover process
	// without ever sending SIGKILL to a recycled PID (F-06).
	var daemonStopped atomic.Bool
	stopDaemon := func() {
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
				// Confirmed PID exit — return immediately; never SIGKILL after exit.
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		// Still alive after graceful stop timeout: verify process command matches
		// our exact isolated binary copy before any fallback SIGKILL, and fail test.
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
			t.Errorf("owned sorage daemon pid %d (%q) failed to stop cleanly (stopErr=%v out=%s) and required fallback SIGKILL", pid, cmdline, stopErr, stopOut)
			return
		}
		if err := syscall.Kill(pid, 0); err == nil {
			t.Errorf("sorage daemon pid %d remained alive after stop with unexpected command %q (psErr=%v)", pid, cmdline, psErr)
		}
	}
	t.Cleanup(stopDaemon)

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

	// Send two Handoffs from alpha -> beta.
	sendOut1 := runIsolatedSorage(t, binCopy, senderDir, sorageEnv, "send", "--to", "beta", "--title", "Wire Handoff 1", "--body", "# Hello from Sorage v0.1.6\n\nArtifact body bytes.\n", "--json")
	var sendResp1 struct {
		OK   bool `json:"ok"`
		Data struct {
			Handoffs []struct {
				ID         string `json:"id"`
				Revision   int    `json:"revision"`
				RowVersion int    `json:"rowVersion"`
			} `json:"handoffs"`
			Handoff *struct {
				ID         string `json:"id"`
				Revision   int    `json:"revision"`
				RowVersion int    `json:"rowVersion"`
			} `json:"handoff"`
		} `json:"data"`
	}
	if err := json.Unmarshal(sendOut1, &sendResp1); err != nil || !sendResp1.OK {
		t.Fatalf("send 1: %s err=%v", sendOut1, err)
	}
	runIsolatedSorage(t, binCopy, senderDir, sorageEnv, "send", "--to", "beta", "--title", "Wire Handoff 2", "--body", "Second artifact body.\n", "--json")

	// Start daemon via `sorage web --json` (browser suppressed) and exchange
	// `#s=<secret>` at `POST /api/v1/session` for a session token.
	webOut := runIsolatedSorage(t, binCopy, workRoot, sorageEnv, "web", "--json")
	var webResp struct {
		OK   bool `json:"ok"`
		Data struct {
			URL string `json:"url"`
		} `json:"data"`
	}
	if err := json.Unmarshal(webOut, &webResp); err != nil || !webResp.OK || webResp.Data.URL == "" {
		t.Fatalf("sorage web --json: %s err=%v", webOut, err)
	}
	parsedURL, err := url.Parse(webResp.Data.URL)
	if err != nil {
		t.Fatalf("parse web url %q: %v", webResp.Data.URL, err)
	}
	secret, ok := strings.CutPrefix(parsedURL.Fragment, "s=")
	if !ok || secret == "" {
		t.Fatalf("missing #s= fragment in %q", webResp.Data.URL)
	}
	sessionReqBody, _ := json.Marshal(map[string]string{"secret": secret})
	sessResp, err := http.Post(fmt.Sprintf("http://127.0.0.1:%d/api/v1/session", port), "application/json", bytes.NewReader(sessionReqBody))
	if err != nil {
		t.Fatalf("POST /api/v1/session: %v", err)
	}
	sessRaw, _ := io.ReadAll(sessResp.Body)
	_ = sessResp.Body.Close()
	if sessResp.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/v1/session status=%d body=%s", sessResp.StatusCode, sessRaw)
	}
	var sessionData struct {
		OK   bool `json:"ok"`
		Data struct {
			Token     string `json:"token"`
			TokenType string `json:"tokenType"`
		} `json:"data"`
	}
	if err := json.Unmarshal(sessRaw, &sessionData); err != nil || !sessionData.OK || sessionData.Data.Token == "" {
		t.Fatalf("session response: %s err=%v", sessRaw, err)
	}

	// Write the session token to a Gul-owned mode 0600 file OUTSIDE <SORAGE_HOME>/state/.
	credPath := filepath.Join(credDir, "sorage-client.token")
	if err := os.WriteFile(credPath, []byte(sessionData.Data.Token+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Boot authenticated Gul Host wired to the real isolated Sorage daemon.
	f := platformConfigured(t, config(t), platformSockets(t), "", func(c *Config) {
		c.CockpitServices = nil
		c.SorageCredentialPath = credPath
	})
	f.desktop.save(t, sorageRegistrationPB(sorageHome))
	platformRow(t, f.desktop.list(t, string(domain.ToolSorage), ""), domain.ToolSorage, domain.ToolCompatible)

	// 1. Verify runtime.identity, project.list, and project.get (stripping host paths!).
	idRaw := f.remote.invokeNoPace(t, router.Request{Tool: domain.ToolSorage, Operation: "runtime.identity"}, http.StatusOK)
	if !strings.Contains(string(idRaw), `"0.1.6"`) || bytes.Contains(idRaw, []byte(sorageHome)) {
		t.Fatalf("runtime.identity=%s", idRaw)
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

	// 2. Verify handoff.list pagination (limit=1 -> nextCursor string -> page 2 null).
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

	// 3. Verify handoff.get, handoff.artifact, handoff.review_note.get (null), handoff.events.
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

	// 4. Verify handoff.content via Cockpit/Download (full, Range 206, unsatisfiable Range 416).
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

	// 5. Verify Handoff mutations (empty-body pin/unpin + accept with fresh rowVersion).
	f.remote.invoke(t, router.Request{
		Tool: domain.ToolSorage, Operation: "handoff.pin",
		Arguments: router.Arguments{Params: map[string]string{"id": handoffID}},
	}, http.StatusOK)
	f.remote.invoke(t, router.Request{
		Tool: domain.ToolSorage, Operation: "handoff.unpin",
		Arguments: router.Arguments{Params: map[string]string{"id": handoffID}},
	}, http.StatusOK)

	// Re-read current revision & rowVersion (since first-fetch + pin + unpin incremented rowVersion).
	freshRaw := f.remote.invokeNoPace(t, router.Request{
		Tool: domain.ToolSorage, Operation: "handoff.get",
		Arguments: router.Arguments{Params: map[string]string{"id": handoffID}},
	}, http.StatusOK)
	var fresh struct {
		Data struct {
			Revision   int `json:"revision"`
			RowVersion int `json:"rowVersion"`
		} `json:"data"`
	}
	if err := json.Unmarshal(freshRaw, &fresh); err != nil || fresh.Data.RowVersion == 0 {
		t.Fatalf("fresh handoff.get: %s err=%v", freshRaw, err)
	}
	acceptBody, _ := json.Marshal(map[string]any{
		"expectedRevision":   fresh.Data.Revision,
		"expectedRowVersion": fresh.Data.RowVersion,
	})
	acceptRaw := f.remote.invoke(t, router.Request{
		Tool: domain.ToolSorage, Operation: "handoff.accept",
		Arguments: router.Arguments{Params: map[string]string{"id": handoffID}, Body: acceptBody},
	}, http.StatusOK)
	if !strings.Contains(string(acceptRaw), `"accepted"`) {
		t.Fatalf("handoff.accept=%s", acceptRaw)
	}

	// 6. Verify all 5 Memo mutations + Idempotency-Mode: replay-only against real Sorage v0.1.6.
	memoKey := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	memoAddBody, _ := json.Marshal(map[string]any{
		"projectId": alphaID,
		"title":     "Real Wire Memo",
		"body":      "Created through Gul Cockpit against real sorage v0.1.6",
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

	// Replay with Recover=true -> emits Idempotency-Mode: replay-only and returns same memo!
	replayRaw := f.remote.invoke(t, router.Request{
		Tool: domain.ToolSorage, Operation: "memo.add",
		Key:       memoKey,
		Recover:   true,
		Arguments: router.Arguments{Body: memoAddBody},
	}, http.StatusOK)
	if !strings.Contains(string(replayRaw), memoID) {
		t.Fatalf("memo.add replay=%s want id %s", replayRaw, memoID)
	}

	// Add a second Memo to exercise multi-page memo.list continuation (F-07).
	memo2Body, _ := json.Marshal(map[string]any{
		"projectId": alphaID,
		"title":     "Real Wire Memo /api/v1/memos",
		"body":      "Second memo for real sorage v0.1.6 pagination verification",
	})
	memo2Raw := f.remote.invoke(t, router.Request{
		Tool: domain.ToolSorage, Operation: "memo.add",
		Key:       "dddddddd-dddd-4ddd-8ddd-dddddddddddd",
		Arguments: router.Arguments{Body: memo2Body},
	}, http.StatusOK)
	if !strings.Contains(string(memo2Raw), `"Real Wire Memo /api/v1/memos"`) {
		t.Fatalf("EE-03 real memo.add title mangled: %s", memo2Raw)
	}

	// memo.list multi-page continuation (limit=1 -> string nextCursor -> page 2 null) & memo.get
	mPage1Raw := f.remote.invokeNoPace(t, router.Request{
		Tool: domain.ToolSorage, Operation: "memo.list",
		Arguments: router.Arguments{Query: map[string]string{"allProjects": "true", "limit": "1"}},
	}, http.StatusOK)
	mPage1 := decodeInvokeResult(t, mPage1Raw)
	if mPage1.Page == nil || len(mPage1.Page.NextCursor) == 0 || string(mPage1.Page.NextCursor) == "null" {
		t.Fatalf("F-07 real memo.list page 1 missing nextCursor: page=%+v raw=%s", mPage1.Page, mPage1Raw)
	}
	var memoCur string
	if err := json.Unmarshal(mPage1.Page.NextCursor, &memoCur); err != nil || memoCur == "" {
		t.Fatalf("F-07 decode real memo.list nextCursor: %v (%s)", err, mPage1.Page.NextCursor)
	}
	var mItems1 struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	if err := json.Unmarshal(mPage1.Data, &mItems1); err != nil || len(mItems1.Items) != 1 {
		t.Fatalf("F-07 real memo.list page 1 items: %v raw=%s", err, mPage1.Data)
	}

	mPage2Raw := f.remote.invokeNoPace(t, router.Request{
		Tool: domain.ToolSorage, Operation: "memo.list",
		Arguments: router.Arguments{Query: map[string]string{"allProjects": "true", "limit": "1", "cursor": memoCur}},
	}, http.StatusOK)
	mPage2 := decodeInvokeResult(t, mPage2Raw)
	if mPage2.Page == nil || string(mPage2.Page.NextCursor) != "null" {
		t.Fatalf("F-07 real memo.list page 2 expected null nextCursor: page=%+v raw=%s", mPage2.Page, mPage2Raw)
	}
	var mItems2 struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	if err := json.Unmarshal(mPage2.Data, &mItems2); err != nil || len(mItems2.Items) != 1 || mItems2.Items[0].ID == mItems1.Items[0].ID {
		t.Fatalf("F-07 real memo.list page 2 items: %v raw=%s (page1 id=%s)", err, mPage2.Data, mItems1.Items[0].ID)
	}

	f.remote.invokeNoPace(t, router.Request{
		Tool: domain.ToolSorage, Operation: "memo.get",
		Arguments: router.Arguments{Params: map[string]string{"id": memoID}},
	}, http.StatusOK)

	// memo.update, memo.done, memo.reopen, memo.dismiss
	rv := memoResp.Data.Memo.RowVersion
	updBody, _ := json.Marshal(map[string]any{
		"expectedRowVersion": rv,
		"projectId":          alphaID,
		"title":              "Updated Real Wire Memo",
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
	rv = memoResp.Data.Memo.RowVersion

	for i, step := range []struct {
		op  string
		key string
	}{
		{"memo.done", "cccccccc-cccc-4ccc-8ccc-ccccccccccc1"},
		{"memo.reopen", "cccccccc-cccc-4ccc-8ccc-ccccccccccc2"},
		{"memo.dismiss", "cccccccc-cccc-4ccc-8ccc-ccccccccccc3"},
	} {
		_ = i
		stateBody, _ := json.Marshal(map[string]any{
			"expectedRowVersion": rv,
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
		rv = memoResp.Data.Memo.RowVersion
	}

	// 7. Explicit R2-12 / R2-04 / R2-05 guard against real
	// <SORAGE_HOME>/state/api-token: verify direct path, symlink, parent-symlink
	// + "..", and APFS case-alias while state/api-token has Nlink == 1 BEFORE
	// creating any hard link, then verify hard-link separately — with zero
	// domain mutations and zero wire HTTP calls on the counting probe for all
	// rejected credential paths.
	stateToken := filepath.Join(sorageHome, "state", "api-token")
	stateTokenInfo, err := os.Lstat(stateToken)
	if err != nil {
		t.Fatalf("expected real state/api-token at %s: %v", stateToken, err)
	}
	if st, ok := stateTokenInfo.Sys().(*syscall.Stat_t); !ok || st.Nlink != 1 {
		t.Fatalf("expected real state/api-token to start with Nlink == 1 before alias tests")
	}
	stateSub := filepath.Join(sorageHome, "state", "sub-alias-check")
	if err := os.MkdirAll(stateSub, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(stateSub) })
	symlinkToStateToken := filepath.Join(credDir, "symlink-to-state-api-token")
	if err := os.Symlink(stateToken, symlinkToStateToken); err != nil {
		t.Fatal(err)
	}
	symlinkToStateSub := filepath.Join(credDir, "symlink-to-state-sub")
	if err := os.Symlink(stateSub, symlinkToStateSub); err != nil {
		t.Fatal(err)
	}

	// Capture handoff state before rejected attempts to verify zero domain mutations.
	beforeRaw := f.remote.invokeNoPace(t, router.Request{
		Tool: domain.ToolSorage, Operation: "handoff.get",
		Arguments: router.Arguments{Params: map[string]string{"id": handoffID}},
	}, http.StatusOK)
	var beforeHandoff struct {
		Data struct {
			RowVersion int  `json:"rowVersion"`
			Pinned     bool `json:"pinned"`
		} `json:"data"`
	}
	if err := json.Unmarshal(beforeRaw, &beforeHandoff); err != nil {
		t.Fatalf("decode before handoff.get: %v", err)
	}

	rejectRealCred := func(name, badCred string) {
		t.Helper()
		fBad := platformConfigured(t, config(t), platformSockets(t), "", func(c *Config) {
			c.CockpitServices = nil
			c.SorageCredentialPath = badCred
		})
		fBad.desktop.save(t, sorageRegistrationPB(sorageHome))
		fBad.desktop.invokeNoPace(t, router.Request{Tool: domain.ToolSorage, Operation: "project.list"}, http.StatusForbidden)
		fBad.desktop.invokeNoPace(t, router.Request{
			Tool: domain.ToolSorage, Operation: "handoff.pin",
			Arguments: router.Arguments{Params: map[string]string{"id": handoffID}},
		}, http.StatusForbidden)
		_ = name
	}

	// R2-04: Run all Nlink == 1 path-alias checks FIRST before any os.Link call.
	nlink1RealCases := []struct{ name, path string }{
		{"direct state/api-token", stateToken},
		{"symlink state/api-token", symlinkToStateToken},
		{"parent-symlink + .. traversal", symlinkToStateSub + string(filepath.Separator) + ".." + string(filepath.Separator) + "api-token"},
	}
	if runtime.GOOS == "darwin" {
		nlink1RealCases = append(nlink1RealCases, struct{ name, path string }{
			"APFS case-alias STATE/api-token", filepath.Join(sorageHome, "STATE", "api-token"),
		})
	}
	for _, tc := range nlink1RealCases {
		rejectRealCred(tc.name, tc.path)
	}

	// Separate final hard-link check against real state/api-token.
	hardlinkToStateToken := filepath.Join(credDir, "hardlink-to-state-api-token")
	if err := os.Link(stateToken, hardlinkToStateToken); err != nil {
		t.Fatal(err)
	}
	rejectRealCred("hardlink state/api-token", hardlinkToStateToken)
	_ = os.Remove(hardlinkToStateToken)

	afterRaw := f.remote.invokeNoPace(t, router.Request{
		Tool: domain.ToolSorage, Operation: "handoff.get",
		Arguments: router.Arguments{Params: map[string]string{"id": handoffID}},
	}, http.StatusOK)
	var afterHandoff struct {
		Data struct {
			RowVersion int  `json:"rowVersion"`
			Pinned     bool `json:"pinned"`
		} `json:"data"`
	}
	if err := json.Unmarshal(afterRaw, &afterHandoff); err != nil {
		t.Fatalf("decode after handoff.get: %v", err)
	}
	if afterHandoff.Data.RowVersion != beforeHandoff.Data.RowVersion || afterHandoff.Data.Pinned != beforeHandoff.Data.Pinned {
		t.Fatalf("rejected credentials mutated real Sorage handoff: before=%+v after=%+v", beforeHandoff.Data, afterHandoff.Data)
	}

	// R2-04 & R2-05: Prove 0 wire HTTP requests hit the counting loopback proxy
	// for ALL rejected credential paths: direct state/api-token, symlink,
	// parent-symlink + "..", APFS case-alias (all while Nlink == 1), AND hard
	// link (created separately after Nlink == 1 checks).
	var probeHits atomic.Int32
	probeSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		probeHits.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer probeSrv.Close()
	probeURL, _ := url.Parse(probeSrv.URL)
	probePort, _ := strconv.Atoi(probeURL.Port())
	probeHome := filepath.Join(workRoot, "probe-sorage-home")
	probeStateSub := filepath.Join(probeHome, "state", "sub")
	for _, dir := range []string{filepath.Join(probeHome, "run"), probeStateSub} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	probeStateToken := filepath.Join(probeHome, "state", "api-token")
	if err := os.WriteFile(probeStateToken, []byte("probe-state-secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Lstat(probeStateToken); err != nil {
		t.Fatal(err)
	} else if st, ok := fi.Sys().(*syscall.Stat_t); !ok || st.Nlink != 1 {
		t.Fatalf("probeStateToken Nlink != 1 before alias checks")
	}
	probeSymlink := filepath.Join(credDir, "probe-symlink-api-token")
	if err := os.Symlink(probeStateToken, probeSymlink); err != nil {
		t.Fatal(err)
	}
	probeSubSymlink := filepath.Join(credDir, "probe-symlink-state-sub")
	if err := os.Symlink(probeStateSub, probeSubSymlink); err != nil {
		t.Fatal(err)
	}
	probeDaemon, _ := json.Marshal(serviceclient.SorageDaemonRecord{
		PID: os.Getpid(), Host: "127.0.0.1", Port: probePort, Version: "0.1.6", InstallationID: "probe-inst",
	})
	if err := os.WriteFile(serviceclient.SorageDaemonRecordPath(probeHome), probeDaemon, 0o600); err != nil {
		t.Fatal(err)
	}
	probeReject := func(badCred string) {
		t.Helper()
		fProbe := platformConfigured(t, config(t), platformSockets(t), "", func(c *Config) {
			c.CockpitServices = nil
			c.SorageCredentialPath = badCred
		})
		fProbe.desktop.save(t, sorageRegistrationPB(probeHome))
		fProbe.desktop.invokeNoPace(t, router.Request{Tool: domain.ToolSorage, Operation: "project.list"}, http.StatusForbidden)
	}
	probeNlink1 := []string{
		probeStateToken,
		probeSymlink,
		probeSubSymlink + string(filepath.Separator) + ".." + string(filepath.Separator) + "api-token",
	}
	if runtime.GOOS == "darwin" {
		probeNlink1 = append(probeNlink1, filepath.Join(probeHome, "STATE", "api-token"))
	}
	for _, badCred := range probeNlink1 {
		probeReject(badCred)
	}
	probeHardlink := filepath.Join(credDir, "probe-hardlink-api-token")
	if err := os.Link(probeStateToken, probeHardlink); err != nil {
		t.Fatal(err)
	}
	probeReject(probeHardlink)
	_ = os.Remove(probeHardlink)
	if probeHits.Load() != 0 {
		t.Fatalf("rejected state/api-token credentials (direct/symlink/parent-traversal/case-alias/hardlink) sent %d HTTP requests, want 0", probeHits.Load())
	}

	// 8. R2-01 & R2-05: In-place same-inode token swap against real sorage
	// v0.1.6 must fail closed and STAY refused across health()/reconnect (zero
	// auto-retrust!), while atomic rename rotation to a fresh session token on a
	// new inode recovers cleanly.
	credBeforeInfo, err := os.Lstat(credPath)
	if err != nil {
		t.Fatal(err)
	}
	origToken := sessionData.Data.Token
	swappedToken := origToken[:len(origToken)-1] + "A"
	if swappedToken == origToken {
		swappedToken = origToken[:len(origToken)-1] + "B"
	}
	if err := os.WriteFile(credPath, []byte(swappedToken+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(credPath, credBeforeInfo.ModTime(), credBeforeInfo.ModTime()); err != nil {
		t.Fatal(err)
	}
	credAfterSwapInfo, err := os.Lstat(credPath)
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(credBeforeInfo, credAfterSwapInfo) {
		t.Fatal("real-binary test setup error: in-place token swap changed inode")
	}
	f.remote.invokeNoPace(t, router.Request{Tool: domain.ToolSorage, Operation: "project.list"}, http.StatusForbidden)
	platformRow(t, f.desktop.list(t, string(domain.ToolSorage), ""), domain.ToolSorage, domain.ToolUnavailable)
	f.remote.invokeNoPace(t, router.Request{Tool: domain.ToolSorage, Operation: "project.list"}, http.StatusForbidden)
	f.host.InvalidateCockpitRegistration(domain.ToolSorage)
	platformRow(t, f.desktop.list(t, string(domain.ToolSorage), ""), domain.ToolSorage, domain.ToolUnavailable)
	f.remote.invokeNoPace(t, router.Request{Tool: domain.ToolSorage, Operation: "project.list"}, http.StatusForbidden)

	// Mint a second real session token from sorage v0.1.6 and atomically rotate
	// credPath onto a new inode -> Gul reconnects and serves 200 OK cleanly.
	webOut2 := runIsolatedSorage(t, binCopy, workRoot, sorageEnv, "web", "--json")
	var webResp2 struct {
		OK   bool `json:"ok"`
		Data struct {
			URL string `json:"url"`
		} `json:"data"`
	}
	if err := json.Unmarshal(webOut2, &webResp2); err != nil || !webResp2.OK || webResp2.Data.URL == "" {
		t.Fatalf("second sorage web --json: %s err=%v", webOut2, err)
	}
	parsedURL2, err := url.Parse(webResp2.Data.URL)
	if err != nil {
		t.Fatalf("parse second web url %q: %v", webResp2.Data.URL, err)
	}
	secret2, ok := strings.CutPrefix(parsedURL2.Fragment, "s=")
	if !ok || secret2 == "" {
		t.Fatalf("missing second #s= fragment in %q", webResp2.Data.URL)
	}
	sessReq2, _ := json.Marshal(map[string]string{"secret": secret2})
	sessResp2, err := http.Post(fmt.Sprintf("http://127.0.0.1:%d/api/v1/session", port), "application/json", bytes.NewReader(sessReq2))
	if err != nil {
		t.Fatalf("second POST /api/v1/session: %v", err)
	}
	sessRaw2, _ := io.ReadAll(sessResp2.Body)
	_ = sessResp2.Body.Close()
	var sessionData2 struct {
		OK   bool `json:"ok"`
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	if sessResp2.StatusCode != http.StatusOK || json.Unmarshal(sessRaw2, &sessionData2) != nil || !sessionData2.OK || sessionData2.Data.Token == "" {
		t.Fatalf("second POST /api/v1/session status=%d body=%s", sessResp2.StatusCode, sessRaw2)
	}
	rotPath := credPath + ".rot"
	if err := os.WriteFile(rotPath, []byte(sessionData2.Data.Token+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(rotPath, credPath); err != nil {
		t.Fatal(err)
	}
	credRotatedInfo, err := os.Lstat(credPath)
	if err != nil {
		t.Fatal(err)
	}
	if os.SameFile(credBeforeInfo, credRotatedInfo) {
		t.Fatal("atomic rename rotation did not produce a new inode")
	}
	platformRow(t, f.desktop.list(t, string(domain.ToolSorage), ""), domain.ToolSorage, domain.ToolCompatible)
	f.remote.invokeNoPace(t, router.Request{Tool: domain.ToolSorage, Operation: "project.list"}, http.StatusOK)

	// 9. Stop the real daemon -> Gul invalidates cached client and reports unavailable.
	stopDaemon()
	platformRow(t, f.desktop.list(t, string(domain.ToolSorage), ""), domain.ToolSorage, domain.ToolUnavailable)
	f.remote.invokeNoPace(t, router.Request{Tool: domain.ToolSorage, Operation: "project.list"}, http.StatusBadGateway)
}
