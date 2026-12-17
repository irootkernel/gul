package serviceclient

import (
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/domain"
)

func TestSorageSocketPathBoundsAndCanonicalization(t *testing.T) {
	if _, err := SorageSocketPath("relative/sorage"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("relative root = %v, want ErrUnavailable", err)
	}
	base, err := os.MkdirTemp("/tmp", "e29s.")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(base) })
	physical, err := filepath.EvalSymlinks(base)
	if err != nil {
		t.Fatal(err)
	}
	dirFor := func(socketLen int) string {
		name := strings.Repeat("s", socketLen-len(physical)-len("/")-len("/run/daemon.sock"))
		dir := filepath.Join(physical, name)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	if _, err := SorageSocketPath(dirFor(104)); !errors.Is(err, ErrSorageSocketPathLength) {
		t.Fatalf("104-byte socket path = %v, want ErrSorageSocketPathLength", err)
	}
	okDir := dirFor(103)
	sock, err := SorageSocketPath(okDir)
	if err != nil || sock != filepath.Join(okDir, "run", "daemon.sock") || len(sock) != 103 {
		t.Fatalf("103-byte socket path = %q err=%v", sock, err)
	}
	link := filepath.Join(physical, "link-home")
	shortDir := dirFor(70)
	if err := os.Symlink(shortDir, link); err != nil {
		t.Fatal(err)
	}
	resolved, err := SorageSocketPath(link)
	if err != nil || resolved != filepath.Join(shortDir, "run", "daemon.sock") {
		t.Fatalf("symlinked root = %q err=%v, want %q", resolved, err, filepath.Join(shortDir, "run", "daemon.sock"))
	}
	if _, err := SorageSocketPath(filepath.Join(physical, "missing")); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("missing root = %v, want ErrUnavailable", err)
	}
}

type sorageUDSFixture struct {
	root           string
	runDir         string
	sockPath       string
	daemonPath     string
	installationID string
	toolVersion    string
	peerCheck      string
	describeCalls  atomic.Int32
	manifestCalls  atomic.Int32
	changesCalls   atomic.Int32
	lastChangesQ   atomic.Value
	server         *httptest.Server
}

func startSorageUDSFixture(t *testing.T, installationID, toolVersion string, extra http.HandlerFunc) *sorageUDSFixture {
	t.Helper()
	root, err := os.MkdirTemp("/tmp", "e29u-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	runDir := filepath.Join(root, "run")
	if err := os.MkdirAll(runDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(runDir, 0o700); err != nil {
		t.Fatal(err)
	}
	sockPath := filepath.Join(runDir, "daemon.sock")
	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(sockPath, 0o600); err != nil {
		_ = ln.Close()
		t.Fatal(err)
	}
	fx := &sorageUDSFixture{
		root:           root,
		runDir:         runDir,
		sockPath:       sockPath,
		daemonPath:     SorageDaemonRecordPath(root),
		installationID: installationID,
		toolVersion:    toolVersion,
		peerCheck:      "path-permissions",
	}
	fx.lastChangesQ.Store("")
	fx.writeDaemonJSON(t, SorageDaemonRecord{
		PID:            os.Getpid(),
		SocketPath:     sockPath,
		StartedAt:      "2026-12-17T00:00:00Z",
		Version:        toolVersion,
		InstallationID: installationID,
	})
	srv := &httptest.Server{
		Listener: ln,
		Config: &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Host != "localhost" {
				http.Error(w, "bad host", http.StatusMisdirectedRequest)
				return
			}
			if r.Header.Get("Authorization") != "" {
				t.Errorf("unexpected Authorization header on Sorage UDS %s", r.URL.Path)
			}
			if r.Header.Get("Aquarium-Actor") != "user" {
				t.Errorf("missing Aquarium-Actor: user on Sorage UDS %s %s: got %q", r.Method, r.URL.Path, r.Header.Get("Aquarium-Actor"))
			}
			if r.Header.Get("Aquarium-Actor-Via") != "gul" {
				t.Errorf("missing Aquarium-Actor-Via: gul on Sorage UDS %s %s: got %q", r.Method, r.URL.Path, r.Header.Get("Aquarium-Actor-Via"))
			}
			if r.Header.Get("Aquarium-Client") == "" {
				t.Errorf("missing Aquarium-Client on Sorage UDS %s %s", r.Method, r.URL.Path)
			}
			switch r.URL.Path {
			case describePath:
				fx.describeCalls.Add(1)
				_ = json.NewEncoder(w).Encode(contracts.Describe{
					Schema:      "aquarium.describe/v1",
					Tool:        domain.ToolSorage,
					ToolVersion: fx.toolVersion,
					InstanceID:  fx.installationID,
					PeerCheck:   fx.peerCheck,
					Manifest:    contracts.SorageManifestPath,
					API: []contracts.API{{
						Base:     contracts.SorageBase,
						Contract: contracts.SorageKind,
						Digest:   contracts.SorageContractPin,
						Envelope: string(contracts.ProfileSorage),
					}},
					Events:          []contracts.EventSource{contracts.SorageChangesPollEvent},
					RequiredHeaders: []string{},
					Capabilities:    []string{"handoffs", "memos", "channels.read"},
					ContentOrigins:  []string{},
				})
			case contracts.SorageManifestPath:
				fx.manifestCalls.Add(1)
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write(contracts.SorageManifestBytes())
			case "/api/v1/changes":
				fx.changesCalls.Add(1)
				fx.lastChangesQ.Store(r.URL.RawQuery)
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"ok":true,"data":{"epoch":"`+fx.installationID+`","marker":"`+strings.Repeat("a", 64)+`","domains":{"handoffs":"`+strings.Repeat("1", 64)+`","memos":"`+strings.Repeat("2", 64)+`","channels":"`+strings.Repeat("3", 64)+`"}},"meta":{"requestId":"r1"}}`)
			default:
				if extra != nil {
					extra(w, r)
					return
				}
				http.NotFound(w, r)
			}
		})},
	}
	srv.Start()
	t.Cleanup(srv.Close)
	fx.server = srv
	return fx
}

func (f *sorageUDSFixture) writeDaemonJSON(t *testing.T, rec SorageDaemonRecord) {
	t.Helper()
	raw, err := json.Marshal(rec)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f.daemonPath, raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

func (f *sorageUDSFixture) toolReg() domain.ToolRegistration {
	return domain.ToolRegistration{
		ID:      domain.ToolSorage,
		Enabled: true,
		Remote:  true,
		Locator: domain.ToolLocator{Kind: domain.LocatorRoot, Path: f.root},
		Pin:     domain.ToolPin{Kind: domain.PinDigest, Value: contracts.SorageContractPin},
	}
}

func TestSorageK6UDSConnectPollAndGuards(t *testing.T) {
	// Runtime tool_version "0.1.6" (not hardcoded "0.1.7") must succeed when K6 digests match.
	var gotHandoffPath string
	fx := startSorageUDSFixture(t, "1a2b3c4d-0000-4000-8000-000000000179", "0.1.6", func(w http.ResponseWriter, r *http.Request) {
		gotHandoffPath = r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"ok":true,"data":{"handoffs":[],"nextCursor":null},"meta":{"requestId":"r2"}}`)
	})

	reg, err := SorageRegistration(fx.toolReg())
	if err != nil {
		t.Fatalf("SorageRegistration: %v", err)
	}
	client, err := Connect(testContext(t), reg)
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	t.Cleanup(client.CloseIdleConnections)

	if fx.describeCalls.Load() != 1 || fx.manifestCalls.Load() != 1 {
		t.Fatalf("discovery calls describe=%d manifest=%d, want 1 and 1", fx.describeCalls.Load(), fx.manifestCalls.Load())
	}

	// API-base resolution: manifest path "/handoffs" resolves to "/api/v1/handoffs".
	resp, err := client.Do(testContext(t), "handoff.list", Request{})
	if err != nil {
		t.Fatalf("Do handoff.list: %v", err)
	}
	_ = resp.Body.Close()
	if gotHandoffPath != "/api/v1/handoffs" {
		t.Fatalf("handoff.list hit %q, want /api/v1/handoffs", gotHandoffPath)
	}

	// Poll runtime.changes must resolve "/changes" -> "/api/v1/changes" with ZERO query params (never ?data.marker=).
	pollResp, err := client.Poll(testContext(t), 0, Request{}, "ignored-marker")
	if err != nil {
		t.Fatalf("Poll runtime.changes: %v", err)
	}
	_ = pollResp.Body.Close()
	if fx.changesCalls.Load() != 1 || fx.lastChangesQ.Load().(string) != "" {
		t.Fatalf("changes poll calls=%d query=%q, want 1 and empty query", fx.changesCalls.Load(), fx.lastChangesQ.Load())
	}

	// Request guard permits the 3 read-only Channel GET routes while rejecting
	// local_only, retired Item 14 revise, and all Channel write/ack methods.
	for _, allowed := range []struct{ method, path string }{
		{http.MethodGet, "/api/v1/channels"},
		{http.MethodGet, "/api/v1/channels/general"},
		{http.MethodGet, "/api/v1/channels/general/messages"},
	} {
		if err := sorageRequestGuard(allowed.method, allowed.path); err != nil {
			t.Errorf("sorageRequestGuard(%s %s) = %v, want nil", allowed.method, allowed.path, err)
		}
	}
	for _, blocked := range []struct{ method, path string }{
		{http.MethodGet, "/api/v1/diagnostics"},
		{http.MethodPost, "/api/v1/handoffs/upload"},
		{http.MethodPost, "/api/v1/handoffs/import-path"},
		{http.MethodPost, "/api/v1/handoffs/h-1/revise"},
		{http.MethodPost, "/api/v1/handoffs/h-1/artifact/reveal"},
		{http.MethodPost, "/api/v1/vault/move"},
		{http.MethodPost, "/api/v1/token/rotate"},
		{http.MethodPost, "/api/v1/channels"},
		{http.MethodPost, "/api/v1/channels/general/participants"},
		{http.MethodDelete, "/api/v1/channels/general/participants/worker"},
		{http.MethodPost, "/api/v1/channels/general/messages"},
		{http.MethodPost, "/api/v1/channels/general/messages/1/ack"},
		{http.MethodPost, "/api/v1/channels/general/close"},
	} {
		if err := sorageRequestGuard(blocked.method, blocked.path); !errors.Is(err, ErrOperation) {
			t.Errorf("sorageRequestGuard(%s %s) = %v, want ErrOperation", blocked.method, blocked.path, err)
		}
	}
	for _, blockedOp := range []struct {
		id     string
		params map[string]string
	}{
		{"handoff.revise.no_change", map[string]string{"id": "h-1"}},
		{"channel.create", nil},
		{"channel.post", map[string]string{"channel": "general"}},
		{"channel.ack", map[string]string{"channel": "general"}},
	} {
		if resp, err := client.Do(testContext(t), blockedOp.id, Request{Params: blockedOp.params}); !errors.Is(err, ErrOperation) {
			if resp != nil {
				_ = resp.Body.Close()
			}
			t.Errorf("direct client.Do(%q) = %v, want ErrOperation", blockedOp.id, err)
		}
	}

	// Removing daemon.json invalidates VerifyBinding immediately.
	if err := os.Remove(fx.daemonPath); err != nil {
		t.Fatal(err)
	}
	if err := client.VerifyBinding(); !errors.Is(err, ErrUnavailable) || !errors.Is(err, ErrInstanceChanged) {
		t.Fatalf("VerifyBinding after daemon.json removal = %v, want ErrUnavailable+ErrInstanceChanged", err)
	}
}

func TestSorageK6UDSFailClosedGuards(t *testing.T) {
	t.Run("pre-EPIC-026 daemon.json without socketPath fails closed", func(t *testing.T) {
		fx := startSorageUDSFixture(t, "inst-1", "0.1.6", nil)
		fx.writeDaemonJSON(t, SorageDaemonRecord{
			PID:            os.Getpid(),
			Host:           "127.0.0.1",
			Port:           17499,
			Version:        "0.1.6",
			InstallationID: "inst-1",
		})
		reg, err := SorageRegistration(fx.toolReg())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Connect(testContext(t), reg); !errors.Is(err, ErrUnavailable) {
			t.Fatalf("missing socketPath = %v, want ErrUnavailable", err)
		}
		if fx.describeCalls.Load() != 0 {
			t.Fatalf("pre-EPIC-026 failure sent %d describe requests, want 0", fx.describeCalls.Load())
		}
	})

	t.Run("daemon.json installationId mismatch fails closed", func(t *testing.T) {
		fx := startSorageUDSFixture(t, "inst-live", "0.1.6", nil)
		fx.writeDaemonJSON(t, SorageDaemonRecord{
			PID:            os.Getpid(),
			SocketPath:     fx.sockPath,
			Version:        "0.1.6",
			InstallationID: "inst-other",
		})
		reg, err := SorageRegistration(fx.toolReg())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Connect(testContext(t), reg); !errors.Is(err, ErrUnavailable) || !errors.Is(err, ErrInstanceChanged) {
			t.Fatalf("installationId mismatch = %v, want ErrUnavailable+ErrInstanceChanged", err)
		}
	})

	t.Run("unsafe run dir or socket permissions fail closed", func(t *testing.T) {
		fx := startSorageUDSFixture(t, "inst-perm", "0.1.6", nil)
		reg, err := SorageRegistration(fx.toolReg())
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(fx.sockPath, 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := Connect(testContext(t), reg); !errors.Is(err, ErrUnavailable) {
			t.Fatalf("0644 socket = %v, want ErrUnavailable", err)
		}
		if err := os.Chmod(fx.sockPath, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(fx.runDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if _, err := Connect(testContext(t), reg); !errors.Is(err, ErrUnavailable) {
			t.Fatalf("0755 run dir = %v, want ErrUnavailable", err)
		}
	})

	t.Run("symlink daemon.json fails closed via O_NOFOLLOW", func(t *testing.T) {
		fx := startSorageUDSFixture(t, "inst-sym", "0.1.6", nil)
		target := filepath.Join(fx.root, "real-daemon.json")
		raw, err := os.ReadFile(fx.daemonPath)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, raw, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(fx.daemonPath); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, fx.daemonPath); err != nil {
			t.Fatal(err)
		}
		reg, err := SorageRegistration(fx.toolReg())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Connect(testContext(t), reg); !errors.Is(err, ErrUnavailable) {
			t.Fatalf("symlink daemon.json = %v, want ErrUnavailable", err)
		}
	})

	t.Run("loopback transport injection rejected with ErrCredential", func(t *testing.T) {
		fx := startSorageUDSFixture(t, "inst-lb", "0.1.6", nil)
		reg, err := SorageRegistration(fx.toolReg())
		if err != nil {
			t.Fatal(err)
		}
		reg.Endpoint = Endpoint{Transport: LoopbackCredential, Origin: "http://127.0.0.1:17499"}
		if _, err := Connect(testContext(t), reg); !errors.Is(err, ErrCredential) {
			t.Fatalf("loopback on SorageRegistration = %v, want ErrCredential", err)
		}
	})

	t.Run("wrong contract pin fails with ErrIncompatible+ErrPinChanged", func(t *testing.T) {
		fx := startSorageUDSFixture(t, "inst-pin", "0.1.6", nil)
		tool := fx.toolReg()
		tool.Pin.Value = "sha256:" + strings.Repeat("0", 64)
		if _, err := SorageRegistration(tool); !errors.Is(err, contracts.ErrIncompatible) || !errors.Is(err, ErrPinChanged) {
			t.Fatalf("wrong pin = %v, want ErrIncompatible+ErrPinChanged", err)
		}
	})
}
