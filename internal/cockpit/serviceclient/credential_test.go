package serviceclient

import (
	"errors"
	"net/http"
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

func TestLoopbackHaeryongOwnerPairingReadAndEventCeiling(t *testing.T) {
	ops := []contracts.Operation{
		operation("library", "GET", "/library", "read"),
		operation("other", "GET", "/other", "read"),
		operation("effect", "GET", "/effect", "read_with_effect"),
		operation("mutate", "POST", "/mutate", "action"),
		operation("configure", "POST", "/configure", "admin_config"),
	}
	f := fixture(t, domain.ToolHaeryong, ops,
		contracts.EventSource{Mode: "sse", Scope: "resource", Path: "/library/{id}/events", ResyncEvent: "reset"},
		contracts.EventSource{Mode: "sse", Scope: "tool", Path: "/admin/events", ResyncEvent: "reset"},
	)
	const owner = "fixture-owner-pairing"
	f.observe = func(_ http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+owner {
			t.Error("wrong owner fixture identity")
		}
	}
	b := loopbackFixture(t, f, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.EscapedPath() {
		case "/library":
			w.WriteHeader(http.StatusNoContent)
		case "/library/id%2Frest/events":
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte("event: heartbeat\ndata: 1\n\n"))
		default:
			t.Errorf("out-of-scope request %s", r.URL.EscapedPath())
			w.WriteHeader(http.StatusForbidden)
		}
	})
	b.Kind = OwnerPairing
	b.VerifyToken = func(token []byte) bool { return string(token) == owner }
	b.AllowedEventPaths = []string{"/library/{id}/events"}
	// Even an overbroad registration cannot allow effects, actions or admin.
	b.AllowedOperationIDs = []string{"library", "effect", "mutate", "configure"}
	b.AllowedOperationClasses = []string{"read", "read_with_effect", "action", "admin_config"}
	if err := os.WriteFile(b.Path, []byte(owner), 0o600); err != nil {
		t.Fatal(err)
	}
	c := connectFixture(t, f)
	res, err := c.Do(testContext(t), "library", Request{})
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	for _, id := range []string{"other", "effect", "mutate", "configure"} {
		if _, err := c.Do(testContext(t), id, Request{}); !errors.Is(err, ErrCredential) {
			t.Errorf("%s credential ceiling: %v", id, err)
		}
	}
	if _, err := c.Do(testContext(t), "unknown", Request{}); !errors.Is(err, ErrOperation) {
		t.Errorf("unknown operation: %v", err)
	}
	in := Request{Params: map[string]string{"id": "id/rest"}}
	stream, err := c.OpenSSE(testContext(t), 0, in, "")
	if err != nil {
		t.Fatal(err)
	}
	stream.Close()
	if _, err := c.OpenSSE(testContext(t), 1, Request{}, ""); !errors.Is(err, ErrCredential) {
		t.Errorf("unauthorized event: %v", err)
	}
	if got := f.requests.Load(); got != 4 {
		t.Fatalf("requests=%d want 4 (discovery, manifest, read, stream)", got)
	}
}
