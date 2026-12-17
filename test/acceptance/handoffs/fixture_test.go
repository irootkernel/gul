package handoffs_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	"github.com/rootkernel/gul/internal/domain"
	"github.com/rootkernel/gul/test/acceptance/handoffs"
)

func udsHTTPClient(sock string) *http.Client {
	return &http.Client{
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(ctx, "unix", sock)
			},
		},
	}
}

func TestFixtureLifecycleControlsAndCanaries(t *testing.T) {
	fx := handoffs.Start(t, handoffs.Options{})

	// run/ directory is 0700, daemon.sock is 0600, and state/api-token canary is preserved.
	runInfo, err := os.Stat(filepath.Join(fx.Root, "run"))
	if err != nil || runInfo.Mode().Perm() != 0o700 {
		t.Fatalf("run dir stat=%v err=%v", runInfo, err)
	}
	sockInfo, err := os.Stat(fx.SocketPath)
	if err != nil || sockInfo.Mode().Perm() != 0o600 {
		t.Fatalf("socket stat=%v err=%v", sockInfo, err)
	}
	if _, err := os.Stat(fx.StateTokenPath); err != nil {
		t.Fatalf("state/api-token canary missing: %v", err)
	}
	if got, err := serviceclient.SorageSocketPath(fx.Root); err != nil || got != fx.SocketPath {
		t.Fatalf("SorageSocketPath=%q err=%v, want %q", got, err, fx.SocketPath)
	}

	// daemon.json carries socketPath matching <Root>/run/daemon.sock.
	raw, err := os.ReadFile(filepath.Join(fx.Root, "run", "daemon.json"))
	if err != nil {
		t.Fatal(err)
	}
	var rec serviceclient.SorageDaemonRecord
	if err := json.Unmarshal(raw, &rec); err != nil || rec.SocketPath != fx.SocketPath || rec.PID <= 0 || rec.InstallationID == "" {
		t.Fatalf("daemon.json=%s err=%v", raw, err)
	}

	client := udsHTTPClient(fx.SocketPath)
	base := "http://localhost"

	// Health response includes meta.requestId and vault canary without Authorization header.
	resp, err := client.Get(base + "/api/v1/health")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("health resp=%v err=%v", resp, err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if !bytes.Contains(body, []byte(handoffs.CanaryVaultPath)) || !strings.Contains(string(body), `"requestId"`) {
		t.Fatalf("health missing vault canary or meta.requestId: %s", body)
	}

	// Disallowed Host header returns HTTP 421 HOST_NOT_ALLOWED with meta.requestId.
	badHostReq, _ := http.NewRequest(http.MethodGet, base+"/api/v1/health", nil)
	badHostReq.Host = "evil.example.test:8080"
	resp, err = client.Do(badHostReq)
	if err != nil || resp.StatusCode != http.StatusMisdirectedRequest {
		t.Fatalf("disallowed host status=%v err=%v, want 421", resp, err)
	}
	body, _ = io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if !strings.Contains(string(body), `"HOST_NOT_ALLOWED"`) || !strings.Contains(string(body), `"requestId"`) {
		t.Fatalf("disallowed host body=%s", body)
	}

	// project.get embeds binding directory & installation canaries over bearer-free UDS.
	req, _ := http.NewRequest(http.MethodGet, base+"/api/v1/projects/alpha", nil)
	resp, err = client.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("project.get resp=%v err=%v", resp, err)
	}
	body, _ = io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	for _, canary := range []string{handoffs.CanaryBindingDir, handoffs.CanaryBindingInst} {
		if !bytes.Contains(body, []byte(canary)) {
			t.Fatalf("project.get missing canary %q: %s", canary, body)
		}
	}

	// Forbidden routes return ForbiddenCanary.
	req, _ = http.NewRequest(http.MethodGet, base+"/api/v1/diagnostics", nil)
	resp, err = client.Do(req)
	if err != nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("diagnostics resp=%v err=%v", resp, err)
	}
	body, _ = io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if !bytes.Contains(body, []byte(handoffs.ForbiddenCanary)) {
		t.Fatalf("forbidden route missing canary: %s", body)
	}

	// Live Gate K6 Describe conforms to aquarium.describe/v1 and parses cleanly
	// via contracts.ReadDescribe; manifest matches pinned K6 digest.
	resp, err = client.Get(base + "/aquarium/v1/describe")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("describe resp=%v err=%v", resp, err)
	}
	body, _ = io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	desc, err := contracts.ReadDescribe(body, domain.ToolSorage)
	if err != nil {
		t.Fatalf("contracts.ReadDescribe failed: %v\nbody=%s", err, body)
	}
	if desc.Schema != "aquarium.describe/v1" || desc.Tool != domain.ToolSorage ||
		desc.Manifest != "/aquarium/v1/operations" || len(desc.API) != 1 ||
		desc.API[0].Base != contracts.SorageBase || desc.API[0].Digest != contracts.SorageContractPin {
		t.Fatalf("unexpected parsed Describe: %+v", desc)
	}
	resp, err = client.Get(base + desc.Manifest)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("operations manifest resp=%v err=%v", resp, err)
	}
	manifestRaw, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err := contracts.VerifyAPIPin(contracts.SorageAPIPin(), desc, contracts.SorageFiles(), manifestRaw); err != nil {
		t.Fatalf("VerifyAPIPin failed: %v", err)
	}

	// GET /api/v1/changes returns epoch, marker, and per-domain markers.
	changesReq, _ := http.NewRequest(http.MethodGet, base+"/api/v1/changes", nil)
	changesReq.Header.Set("Aquarium-Passive-Read", "1")
	resp, err = client.Do(changesReq)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("changes resp=%v err=%v", resp, err)
	}
	body, _ = io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if !strings.Contains(string(body), `"domains"`) || !strings.Contains(string(body), `"handoffs"`) {
		t.Fatalf("unexpected /api/v1/changes body=%s", body)
	}

	// Stop removes daemon.json and daemon.sock; Restart rebinds the UDS listener.
	if err := fx.Stop(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(fx.Root, "run", "daemon.json")); !os.IsNotExist(err) {
		t.Fatalf("daemon.json still present after Stop: %v", err)
	}
	if _, err := os.Stat(fx.SocketPath); !os.IsNotExist(err) {
		t.Fatalf("daemon.sock still present after Stop: %v", err)
	}
	if err := fx.Restart(); err != nil {
		t.Fatal(err)
	}
	if len(fx.Calls()) == 0 {
		t.Fatal("expected recorded calls")
	}
}

func TestFixtureDeletionLifecycleAndPinnedConfirmation(t *testing.T) {
	fx := handoffs.Start(t, handoffs.Options{})
	client := udsHTTPClient(fx.SocketPath)
	base := "http://localhost"
	post := func(path, payload string) (int, string) {
		t.Helper()
		req, err := http.NewRequest(http.MethodPost, base+path, strings.NewReader(payload))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		return resp.StatusCode, string(b)
	}

	// E28-FB-001: h-001 starts in pending (non-terminal) -> deletion-approve MUST fail closed.
	if status, body := post("/api/v1/handoffs/h-001/deletion-approve", `{"asUser":true,"expectedRowVersion":1,"confirm":true}`); status != http.StatusConflict || !strings.Contains(body, `"HANDOFF_NOT_TERMINAL"`) {
		t.Fatalf("non-terminal deletion-approve status=%d body=%s, want 409 HANDOFF_NOT_TERMINAL", status, body)
	}

	// K6 mandatory expectedRowVersion on pin/unpin/deletion-request/deletion-reject.
	if status, _ := post("/api/v1/handoffs/h-002/deletion-request", `{"asUser":true}`); status != http.StatusUnprocessableEntity {
		t.Fatalf("missing expectedRowVersion on deletion-request status=%d, want 422", status)
	}

	// Request deletion on terminal h-002 (rowVersion 2 -> 3), setting pendingDeletionRequest=true.
	if status, body := post("/api/v1/handoffs/h-002/deletion-request", `{"asUser":true,"expectedRowVersion":2,"reason":"cleanup"}`); status != http.StatusOK || !strings.Contains(body, `"pendingDeletionRequest":true`) {
		t.Fatalf("deletion-request h-002 status=%d body=%s", status, body)
	}

	// h-002 is pinned at rowVersion=3; test omitted, boolean, wrong ID, and matching ID.
	for _, bad := range []string{
		`{"asUser":true,"expectedRowVersion":3,"confirm":true}`,
		`{"asUser":true,"expectedRowVersion":3,"confirm":true,"confirmPinned":true}`,
		`{"asUser":true,"expectedRowVersion":3,"confirm":true,"confirmPinned":"h-other"}`,
	} {
		status, body := post("/api/v1/handoffs/h-002/deletion-approve", bad)
		if status != http.StatusUnprocessableEntity || !strings.Contains(body, `"PINNED_DELETE_CONFIRMATION"`) {
			t.Fatalf("bad pinned approve (%s): status=%d body=%s", bad, status, body)
		}
	}
	if status, body := post("/api/v1/handoffs/h-002/deletion-approve", `{"asUser":true,"expectedRowVersion":3,"confirm":true,"confirmPinned":"h-002"}`); status != http.StatusOK {
		t.Fatalf("matching pinned approve status=%d body=%s", status, body)
	}

	// Unpinned h-001: accept (rowVersion 1 -> 2), then deletion-approve succeeds with confirmPinned omitted.
	if status, body := post("/api/v1/handoffs/h-001/accept", `{"asUser":true,"expectedRevision":1,"expectedRowVersion":1}`); status != http.StatusOK {
		t.Fatalf("accept h-001 status=%d body=%s", status, body)
	}
	if status, body := post("/api/v1/handoffs/h-001/deletion-approve", `{"asUser":true,"expectedRowVersion":2,"confirm":true}`); status != http.StatusOK {
		t.Fatalf("unpinned approve status=%d body=%s", status, body)
	}
}

func TestFixtureDispositionAndConfigPreconditions(t *testing.T) {
	fx := handoffs.Start(t, handoffs.Options{})
	client := udsHTTPClient(fx.SocketPath)
	base := "http://localhost"

	// ?disposition=attachment sets Content-Disposition: attachment; inline is rejected with 422.
	resp, err := client.Get(base + "/api/v1/handoffs/h-001/artifact/content?disposition=attachment")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("content attachment resp=%v err=%v", resp, err)
	}
	if !strings.HasPrefix(resp.Header.Get("Content-Disposition"), "attachment;") {
		t.Fatalf("Content-Disposition=%q, want attachment", resp.Header.Get("Content-Disposition"))
	}
	_ = resp.Body.Close()

	resp, err = client.Get(base + "/api/v1/handoffs/h-001/artifact/content?disposition=inline")
	if err != nil || resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("content inline resp=%v err=%v, want 422", resp, err)
	}
	_ = resp.Body.Close()

	// config.update requires both If-Match and expectedRevision.
	putConfig := func(ifMatch, payload string) int {
		t.Helper()
		req, err := http.NewRequest(http.MethodPut, base+"/api/v1/config", strings.NewReader(payload))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		if ifMatch != "" {
			req.Header.Set("If-Match", ifMatch)
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		return resp.StatusCode
	}
	if got := putConfig("", `{"key":"ui.theme","value":"dark","expectedRevision":3}`); got != http.StatusUnprocessableEntity {
		t.Fatalf("missing If-Match status=%d, want 422", got)
	}
	if got := putConfig(fx.ConfigETag(), `{"key":"ui.theme","value":"dark"}`); got != http.StatusUnprocessableEntity {
		t.Fatalf("missing expectedRevision status=%d, want 422", got)
	}
	if got := putConfig(fx.ConfigETag(), `{"key":"ui.theme","value":"dark","expectedRevision":3}`); got != http.StatusOK {
		t.Fatalf("valid config.update status=%d, want 200", got)
	}
}

func TestFixtureServiceClientBearerFreeAndActorHeaders(t *testing.T) {
	fx := handoffs.Start(t, handoffs.Options{})
	fx.ForbidStateTokenRead(t)

	reg, err := serviceclient.SorageRegistration(fx.Registration())
	if err != nil {
		t.Fatalf("SorageRegistration: %v", err)
	}
	client, err := serviceclient.Connect(t.Context(), reg)
	if err != nil {
		t.Fatalf("Connect with state/api-token 0000: %v", err)
	}
	t.Cleanup(client.CloseIdleConnections)

	// Watch poll (/api/v1/changes), Invoke (/api/v1/handoffs), and Download (/api/v1/handoffs/h-001/artifact/content).
	pollResp, err := client.Poll(t.Context(), 0, serviceclient.Request{
		TrustedHeader: http.Header{"Aquarium-Passive-Read": {"1"}},
	}, "")
	if err != nil || pollResp.StatusCode != http.StatusOK {
		t.Fatalf("Poll runtime.changes resp=%v err=%v", pollResp, err)
	}
	_ = pollResp.Body.Close()

	listResp, err := client.Do(t.Context(), "handoff.list", serviceclient.Request{})
	if err != nil || listResp.StatusCode != http.StatusOK {
		t.Fatalf("Do handoff.list resp=%v err=%v", listResp, err)
	}
	_ = listResp.Body.Close()

	dlResp, err := client.Do(t.Context(), "handoff.content", serviceclient.Request{
		Params: map[string]string{"id": "h-001"},
		Query:  url.Values{"disposition": {"attachment"}},
	})
	if err != nil || dlResp.StatusCode != http.StatusOK {
		t.Fatalf("Do handoff.content resp=%v err=%v", dlResp, err)
	}
	_ = dlResp.Body.Close()

	seen := map[string]bool{}
	for _, call := range fx.Calls() {
		seen[call.Path] = true
		if auth := call.Headers.Get("Authorization"); auth != "" {
			t.Errorf("unexpected Authorization header on %s %s: %q", call.Method, call.Path, auth)
		}
		if got := call.Headers.Get("Aquarium-Actor"); got != "user" {
			t.Errorf("Aquarium-Actor on %s %s = %q, want user", call.Method, call.Path, got)
		}
		if got := call.Headers.Get("Aquarium-Actor-Via"); got != "gul" {
			t.Errorf("Aquarium-Actor-Via on %s %s = %q, want gul", call.Method, call.Path, got)
		}
		if got := call.Headers.Get("Aquarium-Client"); got == "" {
			t.Errorf("missing Aquarium-Client on %s %s", call.Method, call.Path)
		}
	}
	for _, wantPath := range []string{
		"/aquarium/v1/describe",
		contracts.SorageManifestPath,
		"/api/v1/changes",
		"/api/v1/handoffs",
		"/api/v1/handoffs/h-001/artifact/content",
	} {
		if !seen[wantPath] {
			t.Errorf("expected recorded upstream call for %s; saw %v", wantPath, seen)
		}
	}
}

func TestFixtureChannelsEndpointsAndCapabilityOverride(t *testing.T) {
	fx := handoffs.Start(t, handoffs.Options{})
	client := udsHTTPClient(fx.SocketPath)
	base := "http://localhost"

	// GET /api/v1/channels?limit=1 returns page 1 with nextCursor.
	resp, err := client.Get(base + "/api/v1/channels?limit=1")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("channels list resp=%v err=%v", resp, err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if !strings.Contains(string(body), `"ops-coord"`) || !strings.Contains(string(body), `"ccur-1"`) {
		t.Fatalf("unexpected channels list body=%s", body)
	}

	// GET /api/v1/channels/ops-coord/messages embeds CanaryBodyPath and defaults to unhandled only.
	resp, err = client.Get(base + "/api/v1/channels/ops-coord/messages")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("channels messages resp=%v err=%v", resp, err)
	}
	body, _ = io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if !bytes.Contains(body, []byte(handoffs.CanaryBodyPath)) || !strings.Contains(string(body), `"bodyPending":true`) || strings.Contains(string(body), `"seq":1`) {
		t.Fatalf("unexpected default channel messages body=%s", body)
	}

	// SetCapabilities removes channels.read from /aquarium/v1/describe.
	fx.SetCapabilities([]string{"handoffs", "memos"})
	resp, err = client.Get(base + "/aquarium/v1/describe")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("describe resp=%v err=%v", resp, err)
	}
	body, _ = io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if strings.Contains(string(body), "channels.read") {
		t.Fatalf("expected channels.read omitted from describe, got %s", body)
	}
}
