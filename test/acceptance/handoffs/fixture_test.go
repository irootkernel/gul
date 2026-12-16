package handoffs_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	"github.com/rootkernel/gul/internal/domain"
	"github.com/rootkernel/gul/test/acceptance/handoffs"
)

func TestFixtureLifecycleControlsAndCanaries(t *testing.T) {
	fx := handoffs.Start(t, handoffs.Options{Phase2Preview: true})

	// daemon.json and credentials are created with restricted permissions.
	info, err := os.Stat(fx.CredPath)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("cred stat=%v err=%v", info, err)
	}
	if err := serviceclient.ValidateSorageCredentialPath(fx.Root, fx.CredPath); err != nil {
		t.Fatalf("fixture cred rejected: %v", err)
	}
	if err := serviceclient.ValidateSorageCredentialPath(fx.Root, fx.StateTokenPath); err == nil {
		t.Fatal("state/api-token canary accepted")
	}

	// Health, project.get canary, and Phase 2 preview endpoints work.
	raw, err := os.ReadFile(filepath.Join(fx.Root, "run", "daemon.json"))
	if err != nil {
		t.Fatal(err)
	}
	var rec serviceclient.SorageDaemonRecord
	if err := json.Unmarshal(raw, &rec); err != nil || rec.Host != "127.0.0.1" || rec.Port == 0 {
		t.Fatalf("daemon.json=%s err=%v", raw, err)
	}
	base := "http://127.0.0.1:" + itoa(rec.Port)

	// Health response includes meta.requestId and vault canary.
	resp, err := http.Get(base + "/api/v1/health")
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
	resp, err = http.DefaultClient.Do(badHostReq)
	if err != nil || resp.StatusCode != http.StatusMisdirectedRequest {
		t.Fatalf("disallowed host status=%v err=%v, want 421", resp, err)
	}
	body, _ = io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if !strings.Contains(string(body), `"HOST_NOT_ALLOWED"`) || !strings.Contains(string(body), `"requestId"`) {
		t.Fatalf("disallowed host body=%s", body)
	}

	// Authenticated project.get embeds binding directory & installation canaries.
	req, _ := http.NewRequest(http.MethodGet, base+"/api/v1/projects/alpha", nil)
	req.Header.Set("Authorization", "Bearer "+fx.Token)
	resp, err = http.DefaultClient.Do(req)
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
	req.Header.Set("Authorization", "Bearer "+fx.Token)
	resp, err = http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("diagnostics resp=%v err=%v", resp, err)
	}
	body, _ = io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if !bytes.Contains(body, []byte(handoffs.ForbiddenCanary)) {
		t.Fatalf("forbidden route missing canary: %s", body)
	}

	// Phase 2 preview Describe conforms to aquarium.describe/v1 and parses cleanly
	// via contracts.ReadDescribe; manifest matches pinned digest.
	resp, err = http.Get(base + "/aquarium/v1/describe")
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
		desc.API[0].Base != contracts.SorageV016Base || desc.API[0].Digest != contracts.SorageV016ContractPin {
		t.Fatalf("unexpected parsed Describe: %+v", desc)
	}
	resp, err = http.Get(base + desc.Manifest)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("operations manifest resp=%v err=%v", resp, err)
	}
	manifestRaw, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err := contracts.VerifyAPIPin(contracts.SorageV016APIPin(), desc, contracts.SorageV016Files(), manifestRaw); err != nil {
		t.Fatalf("VerifyAPIPin on Phase2Preview failed: %v", err)
	}

	// Stop removes daemon.json; Restart binds a fresh loopback port.
	if err := fx.Stop(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(fx.Root, "run", "daemon.json")); !os.IsNotExist(err) {
		t.Fatalf("daemon.json still present after Stop: %v", err)
	}
	if err := fx.Restart(); err != nil {
		t.Fatal(err)
	}
	if len(fx.Calls()) == 0 {
		t.Fatal("expected recorded calls")
	}
}

func TestFixturePinnedDeleteConfirmation(t *testing.T) {
	fx := handoffs.Start(t, handoffs.Options{})
	raw, err := os.ReadFile(filepath.Join(fx.Root, "run", "daemon.json"))
	if err != nil {
		t.Fatal(err)
	}
	var rec serviceclient.SorageDaemonRecord
	if err := json.Unmarshal(raw, &rec); err != nil {
		t.Fatal(err)
	}
	base := "http://127.0.0.1:" + itoa(rec.Port)
	post := func(path, payload string) (int, string) {
		t.Helper()
		req, err := http.NewRequest(http.MethodPost, base+path, strings.NewReader(payload))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+fx.Token)
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		return resp.StatusCode, string(b)
	}

	// h-002 is seeded pinned at rowVersion=2; test omitted, boolean, wrong ID, and matching ID.
	for _, bad := range []string{
		`{"asUser":true,"expectedRowVersion":2,"confirm":true}`,
		`{"asUser":true,"expectedRowVersion":2,"confirm":true,"confirmPinned":true}`,
		`{"asUser":true,"expectedRowVersion":2,"confirm":true,"confirmPinned":"h-other"}`,
	} {
		status, body := post("/api/v1/handoffs/h-002/deletion-approve", bad)
		if status != http.StatusUnprocessableEntity || !strings.Contains(body, `"PINNED_DELETE_CONFIRMATION"`) {
			t.Fatalf("bad pinned approve (%s): status=%d body=%s", bad, status, body)
		}
	}
	if status, body := post("/api/v1/handoffs/h-002/deletion-approve", `{"asUser":true,"expectedRowVersion":2,"confirm":true,"confirmPinned":"h-002"}`); status != http.StatusOK {
		t.Fatalf("matching pinned approve status=%d body=%s", status, body)
	}

	// Unpinned h-001 succeeds with confirmPinned omitted.
	if status, body := post("/api/v1/handoffs/h-001/deletion-approve", `{"asUser":true,"expectedRowVersion":1,"confirm":true}`); status != http.StatusOK {
		t.Fatalf("unpinned approve status=%d body=%s", status, body)
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
