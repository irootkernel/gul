package serviceclient

import (
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/domain"
	"golang.org/x/sys/unix"
)

func TestUnitStrictLoopbackOrigin(t *testing.T) {
	for _, origin := range []string{"http://127.0.0.1:1", "http://127.0.0.1:65535"} {
		if _, err := loopbackAddress(origin); err != nil {
			t.Errorf("origin %q rejected: %v", origin, err)
		}
	}
	for _, origin := range []string{
		"http://127.0.0.1", "https://127.0.0.1:8", "http://localhost:8", "http://127.0.0.2:8",
		"http://[::1]:8", "http://127.1:8", "http://user@127.0.0.1:8", "http://127.0.0.1:8/",
		"http://127.0.0.1:8?", "http://127.0.0.1:8#x", "http://127.0.0.1:0", "http://127.0.0.1:65536",
		"http://127.0.0.1:+8", "http://127.0.0.1:08", "http://127.0.0.1:8\n",
	} {
		if got, err := loopbackAddress(origin); err == nil {
			t.Errorf("origin %q accepted as %q", origin, got)
		}
	}
}

func TestUnitCredentialFDIdentity(t *testing.T) {
	valid := unix.Stat_t{Mode: unix.S_IFREG | 0o600, Uid: uint32(os.Getuid())}
	if !validCredentialStat(&valid) {
		t.Fatal("exact 0600 same-UID regular file rejected")
	}
	wrongOwner := valid
	wrongOwner.Uid ^= 1
	if validCredentialStat(&wrongOwner) {
		t.Fatal("another owner's file accepted")
	}
	for _, stat := range []unix.Stat_t{
		{Mode: unix.S_IFLNK | 0o600}, {Mode: unix.S_IFREG | 0o640},
		{Mode: unix.S_IFREG | 0o604}, {Mode: unix.S_IFREG | 0o4600},
	} {
		stat.Uid = valid.Uid
		if validCredentialStat(&stat) {
			t.Errorf("mode %o accepted", stat.Mode)
		}
	}
}

func TestLoopbackCredentialRejectedBeforeDiscovery(t *testing.T) {
	for _, tc := range []struct {
		name  string
		alter func(*testing.T, *serviceFixture, *CredentialBinding)
	}{
		{"missing binding", func(_ *testing.T, f *serviceFixture, _ *CredentialBinding) { f.reg.Endpoint.Credential = nil }},
		{"missing verifier", func(_ *testing.T, _ *serviceFixture, b *CredentialBinding) { b.VerifyToken = nil }},
		{"wrong tool", func(_ *testing.T, _ *serviceFixture, b *CredentialBinding) { b.Tool = domain.ToolHaeryong }},
		{"wrong origin", func(_ *testing.T, _ *serviceFixture, b *CredentialBinding) { b.Origin += "/" }},
		{"owner pairing on Sorage", func(_ *testing.T, _ *serviceFixture, b *CredentialBinding) { b.Kind = OwnerPairing }},
		{"missing describe path", func(_ *testing.T, _ *serviceFixture, b *CredentialBinding) { b.DescribePath = "" }},
		{"missing manifest paths", func(_ *testing.T, _ *serviceFixture, b *CredentialBinding) { b.AllowedManifestPaths = nil }},
		{"manifest template", func(_ *testing.T, _ *serviceFixture, b *CredentialBinding) {
			b.AllowedManifestPaths = []string{"/operations/{scope}"}
		}},
		{"group access", func(t *testing.T, _ *serviceFixture, b *CredentialBinding) {
			if err := os.Chmod(b.Path, 0o640); err != nil {
				t.Fatal(err)
			}
		}},
		{"symlink to valid token", func(t *testing.T, _ *serviceFixture, b *CredentialBinding) {
			link := filepath.Join(filepath.Dir(b.Path), "link")
			if err := os.Symlink(b.Path, link); err != nil {
				t.Fatal(err)
			}
			b.Path = link
		}},
		{"directory", func(t *testing.T, _ *serviceFixture, b *CredentialBinding) { b.Path = t.TempDir() }},
		{"fifo", func(t *testing.T, _ *serviceFixture, b *CredentialBinding) {
			b.Path = filepath.Join(t.TempDir(), "credential-fifo")
			if err := unix.Mkfifo(b.Path, 0o600); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := fixture(t, domain.ToolSorage, nil)
			b := loopbackFixture(t, f, nil)
			tc.alter(t, f, b)
			health, err := CheckHealth(testContext(t), f.reg)
			if health != domain.ToolUnavailable || !errors.Is(err, ErrCredential) || f.requests.Load() != 0 {
				t.Fatalf("health=%s requests=%d err=%v", health, f.requests.Load(), err)
			}
		})
	}
}

func TestLoopbackUnregisteredManifestPathSendsZeroRequests(t *testing.T) {
	for _, path := range []string{"/admin/export", "/other/operations", manifestPath + "-extra"} {
		t.Run(path, func(t *testing.T) {
			f := fixture(t, domain.ToolSorage, nil)
			f.describe.Manifest = path
			f.observe = func(_ http.ResponseWriter, r *http.Request) {
				if r.URL.Path != describePath {
					t.Errorf("sent request to unregistered path %q", r.URL.Path)
				}
				if r.Header.Get("Authorization") != "Bearer "+validToken {
					t.Error("missing credential on the allowed Describe request")
				}
			}
			loopbackFixture(t, f, nil)
			if c, err := Connect(testContext(t), f.reg); c != nil || !errors.Is(err, ErrCredential) {
				t.Fatalf("unexpected result for unregistered manifest path: %v", err)
			}
			if calls := f.requests.Load(); calls != 1 {
				t.Fatalf("sent %d requests, want exactly one Describe request", calls)
			}
		})
	}
}

func TestLoopbackSorageTokenSwapSendsZeroRequests(t *testing.T) {
	op := operation("list", "GET", "/list", "read")
	f := fixture(t, domain.ToolSorage, []contracts.Operation{op})
	b := loopbackFixture(t, f, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+validToken {
			t.Error("unexpected credential sent")
		}
		w.WriteHeader(http.StatusNoContent)
	})
	b.AllowedOperationIDs = []string{op.ID}
	b.AllowedOperationClasses = []string{op.Class}
	c := connectFixture(t, f)
	res, err := c.Do(testContext(t), op.ID, Request{})
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	before := f.requests.Load()
	for _, token := range []string{"fixture-cli-token", "fixture-admin-token", "unknown", "bad\nheader"} {
		// Truncating the same file preserves its 0600 mode and its owner.
		if err := os.WriteFile(b.Path, []byte(token), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := c.Do(testContext(t), op.ID, Request{}); !errors.Is(err, ErrCredential) {
			t.Errorf("swapped identity escaped binding: %v", err)
		}
		if _, err := Connect(testContext(t), f.reg); !errors.Is(err, ErrCredential) {
			t.Errorf("swapped identity passed discovery: %v", err)
		}
	}
	if got := f.requests.Load() - before; got != 0 {
		t.Fatalf("sent %d requests with a substituted credential", got)
	}
}

func TestHaeryongOwnerPairingDiscoveryUnauthorized(t *testing.T) {
	for _, status := range []int{http.StatusUnauthorized, http.StatusInternalServerError} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			f := fixture(t, domain.ToolHaeryong, nil)
			credential := loopbackFixture(t, f, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != "/api/v1/capabilities" ||
					r.Header.Get("Haeryong-Passive-Read") != "1" || r.Header.Get("Authorization") != "Bearer "+validToken {
					t.Error("unexpected owner-pairing discovery request")
				}
				w.WriteHeader(status)
			})
			binding := HaeryongOwnerBinding{Profile: f.reg.Tool.Locator.Profile, LibraryID: "fixture-library",
				Origin: credential.Origin, CredentialFile: credential.Path, TokenFingerprint: contracts.RawDigest([]byte(validToken))}
			client, err := binding.Connect(testContext(t), f.reg.Tool)
			if client != nil {
				t.Cleanup(client.CloseIdleConnections)
			}
			if client != nil || !errors.Is(err, ErrUnavailable) ||
				errors.Is(err, ErrUpstreamUnauthorized) != (status == http.StatusUnauthorized) || f.requests.Load() != 1 {
				t.Fatalf("discovery HTTP %d: client=%t requests=%d err=%v", status, client != nil, f.requests.Load(), err)
			}
		})
	}
}

func TestHaeryongOwnerPairingFinalSendBoundary(t *testing.T) {
	const owner = "fixture-owner-pairing"
	const origin = "http://127.0.0.1:31921"
	path := filepath.Join(t.TempDir(), "credential")
	if err := os.WriteFile(path, []byte(owner), 0o600); err != nil {
		t.Fatal(err)
	}
	binding := &CredentialBinding{
		Tool: domain.ToolHaeryong, Origin: origin, Kind: OwnerPairing, Path: path,
		DescribePath: "/api/v1/capabilities", VerifyToken: func(token []byte) bool { return string(token) == owner },
	}
	client, err := clientForEndpoint(domain.ToolHaeryong, Endpoint{Transport: LoopbackCredential, Origin: origin, Credential: binding})
	if err != nil {
		t.Fatal(err)
	}
	sent := 0
	client.http.Transport = fixtureTransport{http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		sent++
		if req.Header.Get("Haeryong-Passive-Read") != "1" || len(req.Header.Values("Haeryong-Passive-Read")) != 1 ||
			req.Header.Get("Authorization") != "Bearer "+owner || req.Body != nil {
			t.Error("invalid owner pairing wire policy")
		}
		_, _ = w.Write([]byte("{}"))
	})}
	read, _ := HaeryongLibraryReadByID("library-projects")
	head, _ := HaeryongLibraryReadByID("library-projects-head")
	file, _ := HaeryongLibraryReadByID("library-file")
	header := http.Header{"Haeryong-Passive-Read": {"0", "0"}}
	for _, request := range []struct {
		op           contracts.Operation
		method, path string
		h            http.Header
	}{
		{read.Operation(), "GET", read.Path, header},
		{head.Operation(), "HEAD", head.Path, nil},
		{contracts.Operation{}, "GET", binding.DescribePath, http.Header{"Accept": {"application/json"}}},
		{contracts.Operation{}, "GET", haeryongEventsPath, http.Header{"Accept": {"text/event-stream"}}},
	} {
		response, err := client.send(t.Context(), request.method, request.path, nil, request.h, nil, false, request.op, nil)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
	}

	charged := read.Operation()
	charged.Cost = "provider"
	effect := read.Operation()
	effect.Effects = []string{"provider-network"}
	unregistered := read.Operation()
	unregistered.ID = "unregistered"
	admin := read.Operation()
	admin.Class = "admin_config"
	for _, request := range []struct {
		op           contracts.Operation
		method, path string
		params       map[string]string
		query        url.Values
		upload       *uploadBody
	}{
		{op: read.Operation(), method: "POST", path: read.Path},
		{op: read.Operation(), method: "GET", path: "/api/v1/sessions"},
		{op: charged, method: "GET", path: read.Path},
		{op: effect, method: "GET", path: read.Path},
		{op: unregistered, method: "GET", path: read.Path},
		{op: admin, method: "GET", path: read.Path},
		{op: read.Operation(), method: "GET", path: read.Path, upload: &uploadBody{}},
		{op: read.Operation(), method: "GET", path: read.Path, query: url.Values{"unexpected": {"value"}}},
		{op: file.Operation(), method: "GET", path: "/api/v1/versions/v/file", params: map[string]string{"id": "v"}, query: url.Values{"path": {"../private"}}},
		{method: "GET", path: "/api/v1/events/private"},
		{method: "GET", path: haeryongEventsPath, query: url.Values{"transport": {"poll"}}},
	} {
		if _, err := client.send(t.Context(), request.method, request.path, request.query,
			http.Header{"Accept": {"text/event-stream"}}, request.upload, false, request.op, request.params); !errors.Is(err, ErrCredential) {
			t.Errorf("send escaped the D18 gate: %s %s: %v", request.method, request.path, err)
		}
	}
	if err := os.WriteFile(path, []byte("swapped-token"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := client.send(t.Context(), "GET", read.Path, nil, nil, nil, false, read.Operation(), nil); !errors.Is(err, ErrCredential) {
		t.Fatalf("swapped owner bearer was accepted: %v", err)
	}
	if sent != 4 {
		t.Fatalf("observed %d sends, want four approved reads", sent)
	}
}
