//go:build unix

package host

import (
	"bytes"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	"github.com/rootkernel/gul/internal/domain"
	"github.com/rootkernel/gul/test/acceptance/handoffs"
)

const (
	e36SorageBinEnv          = "GUL_E36_SORAGE_BIN"
	e36SorageV020BinarySHA   = "613ec442042baae5345d7363f4306e643be551b2d021f1cfd8f93446e4b7059a"
	e36SorageV020OpenAPI     = "sha256:ffa79fec279c332984ed80ca3f408ecabccfe9f0bee5067725ec970b1c4a5a6a"
	e36SorageV020Manifest    = "sha256:38292a68da635cafb1afef1d2f94f41726ad598b9e4962012638ac7abc59dae4"
	e36SorageEPIC028OpenAPI  = "sha256:5db6253e93072bdc52ac40e9aabd0b8311b8a02a40d36a52bb792a1670ef940c"
	e36SorageEPIC028Manifest = "sha256:81cd77c5fb7f7ee951e402bdc811617f009991447720c54148b55df979e84922"
	e36SorageEPIC027OpenAPI  = e33SorageEPIC027OpenAPIDigest
	e36SorageEPIC027Manifest = e33SorageEPIC027ManifestDigest
)

func startE36SorageDiscoveryStub(t *testing.T, openAPIDigest string, manifestBytes []byte) string {
	t.Helper()
	root, err := os.MkdirTemp("/tmp", "e36-fx-*")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(root, 0o700); err != nil {
		_ = os.RemoveAll(root)
		t.Fatal(err)
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		_ = os.RemoveAll(root)
		t.Fatal(err)
	}
	runDir := filepath.Join(root, "run")
	stateDir := filepath.Join(root, "state")
	if err := os.MkdirAll(runDir, 0o700); err != nil {
		_ = os.RemoveAll(root)
		t.Fatal(err)
	}
	if err := os.Chmod(runDir, 0o700); err != nil {
		_ = os.RemoveAll(root)
		t.Fatal(err)
	}
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		_ = os.RemoveAll(root)
		t.Fatal(err)
	}
	tokPath := filepath.Join(stateDir, "api-token")
	if err := os.WriteFile(tokPath, []byte("e36-canary-token\n"), 0o000); err != nil {
		_ = os.RemoveAll(root)
		t.Fatal(err)
	}
	sockPath := filepath.Join(runDir, "daemon.sock")
	if len(sockPath) > 103 {
		_ = os.Chmod(tokPath, 0o600)
		_ = os.RemoveAll(root)
		t.Fatalf("stub socket path too long (%d): %s", len(sockPath), sockPath)
	}
	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		_ = os.Chmod(tokPath, 0o600)
		_ = os.RemoveAll(root)
		t.Fatal(err)
	}
	if err := os.Chmod(sockPath, 0o600); err != nil {
		_ = ln.Close()
		_ = os.Chmod(tokPath, 0o600)
		_ = os.RemoveAll(root)
		t.Fatal(err)
	}
	const instID = "1a2b3c4d-0000-4000-8000-000000000200"
	mux := http.NewServeMux()
	mux.HandleFunc("/aquarium/v1/describe", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"schema":       "aquarium.describe/v1",
			"tool":         string(domain.ToolSorage),
			"tool_version": "0.2.0",
			"instance_id":  instID,
			"peer_check":   "path-permissions",
			"api": []map[string]any{{
				"base":     contracts.SorageBase,
				"contract": contracts.SorageKind,
				"digest":   openAPIDigest,
				"envelope": string(contracts.ProfileSorage),
			}},
			"manifest": contracts.SorageManifestPath,
			"events": []map[string]any{{
				"mode":      contracts.SorageChangesPollEvent.Mode,
				"scope":     contracts.SorageChangesPollEvent.Scope,
				"operation": contracts.SorageChangesPollEvent.Operation,
				"marker":    contracts.SorageChangesPollEvent.Marker,
			}},
			"required_headers": []string{},
			"capabilities":     []string{"handoffs", "memos", "channels.read", "context_refs"},
			"content_origins":  []string{},
		})
	})
	mux.HandleFunc(contracts.SorageManifestPath, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(manifestBytes)
	})
	mux.HandleFunc("/api/v1/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":   true,
			"data": map[string]any{"status": "ok", "installationId": instID},
			"meta": map[string]any{"requestId": "e36-health"},
		})
	})
	mux.HandleFunc("/api/v1/projects", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":   true,
			"data": []any{},
			"meta": map[string]any{"requestId": "e36-projects"},
		})
	})
	srv := &http.Server{Handler: mux}
	go func() { _ = srv.Serve(ln) }()
	daemonRec, _ := json.Marshal(map[string]any{
		"pid":            os.Getpid(),
		"socketPath":     sockPath,
		"startedAt":      time.Now().UTC().Format(time.RFC3339Nano),
		"version":        "0.2.0",
		"installationId": instID,
	})
	if err := os.WriteFile(filepath.Join(runDir, "daemon.json"), daemonRec, 0o600); err != nil {
		_ = srv.Close()
		_ = ln.Close()
		_ = os.Chmod(tokPath, 0o600)
		_ = os.RemoveAll(root)
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = srv.Close()
		_ = ln.Close()
		_ = os.Chmod(tokPath, 0o600)
		_ = os.RemoveAll(root)
	})
	return root
}

func TestCockpitE36SorageV020ContractAdmissionAndPreV020FailClosed(t *testing.T) {
	if contracts.SorageContractPin != e36SorageV020OpenAPI {
		t.Fatalf("SorageContractPin=%s want %s", contracts.SorageContractPin, e36SorageV020OpenAPI)
	}
	if contracts.SorageManifestPin != e36SorageV020Manifest {
		t.Fatalf("SorageManifestPin=%s want %s", contracts.SorageManifestPin, e36SorageV020Manifest)
	}
	if e36SorageEPIC028Manifest == contracts.SorageManifestPin || e36SorageEPIC027Manifest == contracts.SorageManifestPin {
		t.Fatal("historical EPIC-028/EPIC-027 manifest digests must differ from sorage v0.2.0 pin")
	}

	// Positive path: sorage v0.2.0 fixture (71 ops / 74 errors) -> ToolCompatible (HTTP 200).
	fx := handoffs.Start(t, handoffs.Options{Version: "0.2.0", EnableEPIC028: true})
	fx.ForbidStateTokenRead(t)
	f := platformConfigured(t, config(t), platformSockets(t), "", func(c *Config) {
		c.CockpitServices = nil
	})
	f.desktop.save(t, sorageRegistrationPB(fx.Root))
	platformRow(t, f.desktop.list(t, string(domain.ToolSorage), ""), domain.ToolSorage, domain.ToolCompatible)
	f.remote.invokeNoPace(t, router.Request{Tool: domain.ToolSorage, Operation: "project.list"}, http.StatusOK)

	manifest, err := contracts.SorageManifest()
	if err != nil {
		t.Fatalf("SorageManifest: %v", err)
	}
	if len(manifest.Operations) != 71 || len(manifest.Errors) != 74 {
		t.Fatalf("manifest ops=%d errors=%d want 71/74", len(manifest.Operations), len(manifest.Errors))
	}

	// Positive control on the exact same discovery stub verifies that only the
	// mutated OpenAPI digest / manifest bytes cause the fail-closed cases below.
	t.Run("stub_positive_control_v020", func(t *testing.T) {
		stubRoot := startE36SorageDiscoveryStub(t, e36SorageV020OpenAPI, contracts.SorageManifestBytes())
		fc := platformConfigured(t, config(t), platformSockets(t), "", func(c *Config) {
			c.CockpitServices = nil
		})
		fc.desktop.save(t, sorageRegistrationPB(stubRoot))
		platformRow(t, fc.desktop.list(t, string(domain.ToolSorage), ""), domain.ToolSorage, domain.ToolCompatible)
		fc.remote.invokeNoPace(t, router.Request{Tool: domain.ToolSorage, Operation: "project.list"}, http.StatusOK)
	})

	// Construct a valid JSON manifest whose raw digest differs from v0.2.0
	// (reintroducing the two retired v0.2.0 size-cap error entries for 76 errors).
	var preV020Doc map[string]any
	if err := json.Unmarshal(contracts.SorageManifestBytes(), &preV020Doc); err != nil {
		t.Fatalf("unmarshal manifest: %v", err)
	}
	errs, _ := preV020Doc["errors"].([]any)
	errs = append(errs,
		map[string]any{"code": "ARTIFACT_TOO_LARGE", "http_status": 413, "retryable": false, "action_class": "fix_request"},
		map[string]any{"code": "CHN_TOO_LARGE", "http_status": 413, "retryable": false, "action_class": "fix_request"},
	)
	preV020Doc["errors"] = errs
	preV020ManifestBytes, err := json.Marshal(preV020Doc)
	if err != nil {
		t.Fatalf("marshal pre-v0.2.0 manifest: %v", err)
	}
	if contracts.RawDigest(preV020ManifestBytes) == contracts.SorageManifestPin {
		t.Fatal("mutated pre-v0.2.0 manifest unexpectedly matched v0.2.0 digest")
	}

	cases := []struct {
		name          string
		openAPIDigest string
		manifestBytes []byte
	}{
		{name: "gate_k7_epic028", openAPIDigest: e36SorageEPIC028OpenAPI, manifestBytes: preV020ManifestBytes},
		{name: "gate_k9_epic027", openAPIDigest: e36SorageEPIC027OpenAPI, manifestBytes: preV020ManifestBytes},
		{name: "openapi_only_mismatch", openAPIDigest: e36SorageEPIC027OpenAPI, manifestBytes: contracts.SorageManifestBytes()},
		{name: "manifest_only_mismatch", openAPIDigest: e36SorageV020OpenAPI, manifestBytes: preV020ManifestBytes},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stubRoot := startE36SorageDiscoveryStub(t, tc.openAPIDigest, tc.manifestBytes)
			fc := platformConfigured(t, config(t), platformSockets(t), "", func(c *Config) {
				c.CockpitServices = nil
			})
			fc.desktop.save(t, sorageRegistrationPB(stubRoot))
			platformRow(t, fc.desktop.list(t, string(domain.ToolSorage), ""), domain.ToolSorage, domain.ToolIncompatible)
			fc.remote.invokeNoPace(t, router.Request{Tool: domain.ToolSorage, Operation: "project.list"}, http.StatusConflict)
		})
	}
}

func TestCockpitE36SorageV020LiveUDS(t *testing.T) {
	workRoot, binCopy, sorageHome, _, _, sorageEnv, _ := prepareIsolatedSorageBinary(
		t, e36SorageBinEnv, e36SorageV020BinarySHA, "e36-*",
	)
	protected := captureE33Protected(t)
	defer func() {
		if ok, violations, _ := protected.verify(t); !ok {
			t.Fatalf("protected host tree violations: %v", violations)
		}
	}()

	senderDir := filepath.Join(workRoot, "ws", "alpha")
	recipDir := filepath.Join(workRoot, "ws", "beta")
	proxyRoot := filepath.Join(workRoot, "p")
	proxyRun := filepath.Join(proxyRoot, "run")
	proxySock := filepath.Join(proxyRun, "daemon.sock")
	for _, dir := range []string{senderDir, recipDir, proxyRun} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}

	port := freeLoopbackPort(t)
	runIsolatedSorage(t, binCopy, workRoot, sorageEnv, "init", "--non-interactive", "--port", strconv.Itoa(port), "--json")
	alphaOut := runIsolatedSorage(t, binCopy, workRoot, sorageEnv, "project", "add", "--name", "Alpha", "--slug", "alpha", "--dir", senderDir, "--json")
	var alphaResp struct {
		Data struct {
			Project struct {
				ID string `json:"id"`
			} `json:"project"`
		} `json:"data"`
	}
	if err := json.Unmarshal(alphaOut, &alphaResp); err != nil || alphaResp.Data.Project.ID == "" {
		t.Fatalf("sorage project add alpha: %s", alphaOut)
	}
	alphaID := alphaResp.Data.Project.ID
	runIsolatedSorage(t, binCopy, workRoot, sorageEnv, "project", "add", "--name", "Beta", "--slug", "beta", "--dir", recipDir, "--json")

	sendHandoff := func(title, body string) string {
		out := runIsolatedSorage(t, binCopy, senderDir, sorageEnv, "send", "--to", "beta", "--title", title, "--body", body, "--json")
		var resp struct {
			Data struct {
				Handoffs []struct {
					HandoffID string `json:"handoffId"`
				} `json:"handoffs"`
			} `json:"data"`
		}
		if err := json.Unmarshal(out, &resp); err != nil || len(resp.Data.Handoffs) != 1 {
			t.Fatalf("sorage send %q: %s", title, out)
		}
		return resp.Data.Handoffs[0].HandoffID
	}
	h1ID := sendHandoff("E36 Handoff One", "Handoff body one for sorage v0.2.0.")
	sendHandoff("E36 Handoff Two", "Handoff body two for pagination.")

	runIsolatedSorage(t, binCopy, workRoot, sorageEnv, "memo", "add", "--project", "alpha", "--title", "E36 Memo One", "--body", "Memo one.", "--json")
	runIsolatedSorage(t, binCopy, workRoot, sorageEnv, "memo", "add", "--project", "alpha", "--title", "E36 Memo Two", "--body", "Memo two.", "--json")

	const chName = "ops-e36"
	runIsolatedSorage(t, binCopy, workRoot, sorageEnv, "channel", "create", chName, "--title", "E36 Channel One", "--main", "lead", "--json")
	runIsolatedSorage(t, binCopy, workRoot, sorageEnv, "channel", "add", chName, "worker-1", "--role", "worker", "--json")
	runIsolatedSorage(t, binCopy, workRoot, sorageEnv, "channel", "post", chName, "--from", "worker-1", "--kind", "report", "--ref", "E36-T1", "--body", "Live v0.2.0 channel message.", "--json")
	runIsolatedSorage(t, binCopy, workRoot, sorageEnv, "channel", "create", "ops-e36-b", "--title", "E36 Channel Two", "--main", "lead", "--json")

	runIsolatedSorage(t, binCopy, workRoot, sorageEnv, "daemon", "start", "--json")
	realSock, err := serviceclient.SorageSocketPath(sorageHome)
	if err != nil || len(realSock) > 103 {
		t.Fatalf("sorage socket path invalid: %q (%v)", realSock, err)
	}

	// Probe live /aquarium/v1/describe and /aquarium/v1/operations against v0.2.0 pins.
	udsCli := e31NewUDSHTTPClient(realSock)
	descResp, err := udsCli.Get("http://localhost/aquarium/v1/describe")
	if err != nil {
		t.Fatalf("GET /aquarium/v1/describe: %v", err)
	}
	descRaw, _ := io.ReadAll(descResp.Body)
	_ = descResp.Body.Close()
	if descResp.StatusCode != http.StatusOK || !strings.Contains(string(descRaw), e36SorageV020OpenAPI) {
		t.Fatalf("describe status=%d missing %s: %s", descResp.StatusCode, e36SorageV020OpenAPI, descRaw)
	}
	opsResp, err := udsCli.Get("http://localhost" + contracts.SorageManifestPath)
	if err != nil {
		t.Fatalf("GET /aquarium/v1/operations: %v", err)
	}
	opsRaw, _ := io.ReadAll(opsResp.Body)
	_ = opsResp.Body.Close()
	if opsResp.StatusCode != http.StatusOK || contracts.RawDigest(opsRaw) != e36SorageV020Manifest {
		t.Fatalf("operations status=%d digest=%s want %s", opsResp.StatusCode, contracts.RawDigest(opsRaw), e36SorageV020Manifest)
	}

	// Lock state/api-token to 0000; LIFO cleanup restores 0600 before daemon stop & RemoveAll.
	tokPath := filepath.Join(sorageHome, "state", "api-token")
	if err := os.Chmod(tokPath, 0o000); err != nil {
		t.Fatalf("chmod 0000 %s: %v", tokPath, err)
	}
	t.Cleanup(func() { _ = os.Chmod(tokPath, 0o600) })

	proxy := startE32UDSAuditProxy(t, proxySock, realSock)
	e33WriteProxyDaemonRecord(t, sorageHome, proxyRun, proxySock)

	f := platformConfigured(t, config(t), platformSockets(t), "", func(c *Config) {
		c.CockpitServices = nil
	})
	f.desktop.save(t, sorageRegistrationPB(proxyRoot))
	platformRow(t, f.desktop.list(t, string(domain.ToolSorage), ""), domain.ToolSorage, domain.ToolCompatible)

	var swept [][]byte
	invokeBoth := func(req router.Request) []byte {
		t.Helper()
		loc := f.desktop.invoke(t, req, http.StatusOK)
		rem := f.remote.invoke(t, req, http.StatusOK)
		swept = append(swept, loc, rem)
		return rem
	}

	f.remote.invoke(t, router.Request{Tool: domain.ToolSorage, Operation: "runtime.changes"}, http.StatusOK)

	verifyListPaging := func(op string, baseQuery map[string]string) {
		t.Helper()
		q1 := map[string]string{"limit": "1"}
		for k, v := range baseQuery {
			q1[k] = v
		}
		p1 := decodeInvokeResult(t, invokeBoth(router.Request{
			Tool: domain.ToolSorage, Operation: op, Arguments: router.Arguments{Query: q1},
		}))
		var cur string
		if p1.Page == nil || json.Unmarshal(p1.Page.NextCursor, &cur) != nil || cur == "" {
			t.Fatalf("%s page 1 missing nextCursor: %+v", op, p1.Page)
		}
		reachedNull := false
		for range 10 {
			qn := map[string]string{"limit": "1", "cursor": cur}
			for k, v := range baseQuery {
				qn[k] = v
			}
			p := decodeInvokeResult(t, f.remote.invoke(t, router.Request{
				Tool: domain.ToolSorage, Operation: op, Arguments: router.Arguments{Query: qn},
			}, http.StatusOK))
			if p.Page != nil && string(p.Page.NextCursor) == "null" {
				reachedNull = true
				break
			}
			if p.Page == nil || json.Unmarshal(p.Page.NextCursor, &cur) != nil || cur == "" {
				t.Fatalf("%s invalid nextCursor: %+v", op, p.Page)
			}
		}
		if !reachedNull {
			t.Fatalf("%s did not reach explicit null nextCursor", op)
		}
	}
	verifyListPaging("handoff.list", nil)
	verifyListPaging("memo.list", map[string]string{"allProjects": "true"})
	verifyListPaging("channel.list", nil)

	invokeBoth(router.Request{Tool: domain.ToolSorage, Operation: "handoff.get", Arguments: router.Arguments{Params: map[string]string{"id": h1ID}}})
	invokeBoth(router.Request{Tool: domain.ToolSorage, Operation: "handoff.events", Arguments: router.Arguments{Params: map[string]string{"id": h1ID}}})
	memoListRaw := invokeBoth(router.Request{Tool: domain.ToolSorage, Operation: "memo.list", Arguments: router.Arguments{Query: map[string]string{"allProjects": "true"}}})
	var memoListDoc struct {
		Data struct {
			Items []struct {
				ID string `json:"id"`
			} `json:"items"`
		} `json:"data"`
	}
	if err := json.Unmarshal(memoListRaw, &memoListDoc); err != nil || len(memoListDoc.Data.Items) == 0 {
		t.Fatalf("memo.list decode failed: %s", memoListRaw)
	}
	invokeBoth(router.Request{Tool: domain.ToolSorage, Operation: "memo.get", Arguments: router.Arguments{Params: map[string]string{"id": memoListDoc.Data.Items[0].ID}}})
	invokeBoth(router.Request{Tool: domain.ToolSorage, Operation: "channel.get", Arguments: router.Arguments{Params: map[string]string{"channel": chName}}})
	invokeBoth(router.Request{Tool: domain.ToolSorage, Operation: "channel.messages", Arguments: router.Arguments{Params: map[string]string{"channel": chName}}})

	// memo.add + Recover: true replay-only check.
	memoKey := uuid.NewString()
	addBody, _ := json.Marshal(map[string]any{"projectId": alphaID, "title": "E36 Replay Memo", "body": "Replay-only check"})
	addRaw := f.remote.invoke(t, router.Request{Tool: domain.ToolSorage, Operation: "memo.add", Key: memoKey, Arguments: router.Arguments{Body: addBody}}, http.StatusOK)
	var mAdd struct {
		Data struct {
			Memo struct {
				ID string `json:"id"`
			} `json:"memo"`
		} `json:"data"`
	}
	if err := json.Unmarshal(addRaw, &mAdd); err != nil || mAdd.Data.Memo.ID == "" {
		t.Fatalf("memo.add: %s", addRaw)
	}
	replayRaw := f.remote.invoke(t, router.Request{Tool: domain.ToolSorage, Operation: "memo.add", Key: memoKey, Recover: true, Arguments: router.Arguments{Body: addBody}}, http.StatusOK)
	if !strings.Contains(string(replayRaw), `"replayed":true`) || !strings.Contains(string(replayRaw), mAdd.Data.Memo.ID) {
		t.Fatalf("memo.add replay-only failed: %s", replayRaw)
	}

	// Audit UDS headers across all /api/v1/ calls (REQ-SORAGE-002).
	replayHeaderSeen := false
	actorChecked := 0
	for _, c := range proxy.snapshot() {
		if c.Header.Get("Authorization") != "" {
			t.Fatalf("Sorage UDS call sent Authorization header: %+v", c)
		}
		if strings.HasPrefix(c.Path, "/api/v1/") {
			if c.Header.Get("Aquarium-Actor") != "user" || c.Header.Get("Aquarium-Actor-Via") != "gul" {
				t.Fatalf("Sorage UDS %s %s missing Aquarium-Actor=user / Aquarium-Actor-Via=gul: %+v", c.Method, c.Path, c.Header)
			}
			actorChecked++
		}
		if c.Method == http.MethodPost && c.Path == "/api/v1/memos" &&
			c.Header.Get("Idempotency-Key") == memoKey && c.Header.Get("Idempotency-Mode") == "replay-only" {
			replayHeaderSeen = true
		}
	}
	if actorChecked == 0 || !replayHeaderSeen {
		t.Fatalf("audit incomplete: actorChecked=%d replayHeaderSeen=%t", actorChecked, replayHeaderSeen)
	}

	// Sweep local + remote DTOs for zero bodyPath and host-path leaks (REQ-SORAGE-008).
	for _, raw := range swept {
		for _, forbidden := range []string{"bodyPath", "/Users/", "/private/tmp/", workRoot} {
			if bytes.Contains(raw, []byte(forbidden)) {
				t.Fatalf("Sorage DTO leaked %q: %s", forbidden, raw)
			}
		}
	}
}
