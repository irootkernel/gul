//go:build darwin

package serviceclient

import (
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/domain"
)

func unixFixture(t *testing.T, handler http.Handler) (string, func()) {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "gul-i1-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	dir, err = filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "tool.sock")
	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	srv := &httptest.Server{
		Listener: listener,
		Config:   &http.Server{Handler: handler},
	}
	srv.Start()
	t.Cleanup(srv.Close)
	return path, srv.Close
}

// haepariUnixFixture serves on <physical root>/control.sock, as Haepari does.
func haepariUnixFixture(t *testing.T, handler http.Handler) (string, string, func()) {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "gul-hp-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	dir, err = filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "control.sock")
	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	srv := &httptest.Server{Listener: listener, Config: &http.Server{Handler: handler}}
	srv.Start()
	t.Cleanup(srv.Close)
	return dir, path, srv.Close
}

func TestDarwinUDSVerifiesPeerEvenWithPathPermissions(t *testing.T) {
	op := operation("read", "GET", "/read", "read")
	f := fixture(t, domain.ToolSorage, []contracts.Operation{op})
	f.observe = func(_ http.ResponseWriter, r *http.Request) {
		if r.Host != "localhost" || r.Proto != "HTTP/1.1" ||
			r.Header.Get("Authorization") != "" || r.Header.Get("Accept-Encoding") != "" {
			t.Errorf("unexpected UDS HTTP request %s host=%q", r.URL.Path, r.Host)
		}
	}
	path, _ := unixFixture(t, f.handler(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	ctx := testContext(t)
	conn, err := DialVerifiedUnix(ctx, &net.Dialer{}, path)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := VerifyPeerUID(conn); err != nil {
		t.Fatal(err)
	}
	if err := verifyPeerUID(conn, uint32(os.Getuid())^1); err == nil {
		t.Fatal("kernel peer credential matched a different expected UID")
	}
	if got := f.requests.Load(); got != 0 {
		t.Fatalf("sent requests during UID fixture, got %d", got)
	}
	f.reg.Endpoint = Endpoint{Transport: UDS, SocketPath: path}
	c := connectFixture(t, f)
	res, err := c.Do(ctx, "read", Request{})
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusNoContent || f.requests.Load() != 3 {
		t.Fatalf("status=%d requests=%d", res.StatusCode, f.requests.Load())
	}
}

func TestDarwinUDSOutageDoesNotDowngradeAnyOperation(t *testing.T) {
	ops := []contracts.Operation{
		operation("write", "POST", "/write", "action"),
		operation("receipt", "GET", "/receipt", "read_with_effect"),
		operation("read", "GET", "/read", "read"),
	}
	f := fixture(t, domain.ToolSorage, ops)
	tcp := fixture(t, domain.ToolSorage, ops)
	b := loopbackFixture(t, tcp, nil)
	path, closeUDS := unixFixture(t, f.handler(nil))
	f.reg.Endpoint = Endpoint{Transport: UDS, SocketPath: path, Origin: b.Origin, Credential: b}
	if _, err := Connect(testContext(t), f.reg); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("two transport registrations accepted: %v", err)
	}
	f.reg.Endpoint = Endpoint{Transport: UDS, SocketPath: path}
	c := connectFixture(t, f)
	closeUDS()
	c.CloseIdleConnections()
	for _, op := range ops {
		if _, err := c.Do(testContext(t), op.ID, Request{}); !errors.Is(err, ErrUnavailable) {
			t.Errorf("%s after outage: %v", op.ID, err)
		}
	}
	if tcp.requests.Load() != 0 || f.requests.Load() != 2 {
		t.Fatalf("UDS=%d TCP=%d, want 2 and 0", f.requests.Load(), tcp.requests.Load())
	}
}

func TestDarwinHaepariInstallationAndProtocolPins(t *testing.T) {
	for _, tc := range []struct {
		name, install, version string
		health                 domain.ToolHealth
		want                   error
		calls                  int32
	}{
		{"matching", "install-a", "9", domain.ToolCompatible, nil, 2},
		{"different instance", "install-b", "10", domain.ToolUnavailable, ErrUnavailable, 1},
		{"missing instance", "", "2", domain.ToolUnavailable, ErrUnavailable, 1},
		{"protocol below range", "install-a", "1", domain.ToolIncompatible, contracts.ErrIncompatible, 1},
		{"protocol upper bound", "install-a", "10", domain.ToolIncompatible, contracts.ErrIncompatible, 1},
		{"protocol missing", "install-a", "", domain.ToolIncompatible, contracts.ErrIncompatible, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := fixture(t, domain.ToolHaepari, nil)
			f.describe.InstanceID = tc.install
			f.describe.RequiredHeaders = []string{"X-Haepari-Protocol"}
			f.reg.BootstrapHeaders = http.Header{"X-Haepari-Protocol-Min": {"2"}, "X-Haepari-Protocol-Max": {"9"}}
			f.reg.ProtocolHeaders = http.Header{"X-Haepari-Protocol": {"fixture/v9"}}
			f.observe = func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case describePath:
					if r.Header.Get("X-Haepari-Protocol-Min") != "2" || r.Header.Get("X-Haepari-Protocol-Max") != "9" {
						t.Error("Haepari bootstrap headers missing")
					}
					w.Header().Set("X-Fixture-Protocol-Version", tc.version)
				case manifestPath:
					if r.Header.Get("X-Haepari-Protocol") != "fixture/v9" {
						t.Error("Haepari required header missing")
					}
				}
			}
			root, path, _ := haepariUnixFixture(t, f.handler(nil))
			f.reg.Tool.Locator.Path = root
			f.reg.Endpoint = Endpoint{Transport: UDS, SocketPath: path}
			health, err := CheckHealth(testContext(t), f.reg)
			if health != tc.health || !errors.Is(err, tc.want) || f.requests.Load() != tc.calls {
				t.Fatalf("health=%s err=%v requests=%d", health, err, f.requests.Load())
			}
		})
	}
}
