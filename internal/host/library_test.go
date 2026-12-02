package host

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/auth"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/router"
	settingsconfig "github.com/rootkernel/gul/internal/config"
	"github.com/rootkernel/gul/internal/delivery/api"
	"github.com/rootkernel/gul/internal/domain"
	fixturerenderer "github.com/rootkernel/gul/test/acceptance/library/fixture-renderer"
)

const renderer = "http://127.0.0.1:28426"
const alternateRenderer = "http://127.0.0.1:28427"

func TestLibraryLogicalRedirect(t *testing.T) {
	for _, tc := range []struct{ target, location string }{
		{"/doc-1/ver-2?page=dir%2Fmain.html&page_query=a%3D%2520&page_fragment=%E3%85%8E",
			"/cockpit/library/view?document_id=doc-1&page=dir%2Fmain.html&page_fragment=%E3%85%8E&page_query=a%3D%2520&version_id=ver-2"},
		{"/doc-1/ver-2?page=..%2Fsecret", ""},
		{"/doc-1/ver-2?page=main.html&page=duplicate.html", ""},
		{"/doc-1/ver-2?page=main.html&version_id=other", ""},
	} {
		w := httptest.NewRecorder()
		libraryLogicalRedirect(w, httptest.NewRequest(http.MethodGet, "https://test"+strings.TrimSuffix(contracts.LibraryLogicalPrefix, "/")+tc.target, nil))
		want := http.StatusSeeOther
		if tc.location == "" {
			want = http.StatusNotFound
		}
		if w.Code != want || w.Header().Get("Location") != tc.location {
			t.Errorf("%s: %d %q", tc.target, w.Code, w.Header().Get("Location"))
		}
	}
}

type libraryHostFixture struct {
	host     *Host
	producer *fixturerenderer.Fixture
	session  auth.Credentials
	grant    string
	http     *http.Client
}

func startLibraryFixture(t *testing.T, bulk bool, beforeReply func(context.Context) bool) libraryHostFixture {
	t.Helper()
	scratch, err := os.MkdirTemp("/tmp", "gul-library-host-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(scratch) })
	root, err := filepath.EvalSymlinks(scratch)
	if err != nil {
		t.Fatal(err)
	}
	f, registration, err := fixturerenderer.StartProducer(root, bulk)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	f.BeforeOpenReply = beforeReply
	config := config(t)
	config.LibraryPort = -1
	record := settingsconfig.Record{Schema: settingsconfig.Schema, Revision: 1, Port: config.Port,
		DolgoraeEnabled: new(false), DolgoraeAutoStart: new(false),
		Tools: map[domain.ToolID]domain.ToolRegistration{domain.ToolHaeryong: registration.Tool}}
	config.SettingsInitial, config.SettingsEffective = &record, record
	config.CockpitServices = map[domain.ToolID]CockpitService{domain.ToolHaeryong: {PrincipalService: PrincipalService{
		Registration: registration, CloseOperation: "render-close", CloseHandleParam: "session_id", LostOpenLease: fixturerenderer.Lease,
	}}}
	h := started(t, config)
	f.Wire(h.LibraryOrigin(), "", [2]string{renderer, ""}, [2]string{alternateRenderer, ""})
	ap := h.Boundary.Accounts
	setup, err := ap.GrantLocalSetup(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	subject, err := ap.FirstRunSetup(t.Context(), setup, []byte("fixture library password"))
	if err != nil {
		t.Fatal(err)
	}
	session, err := h.Boundary.Sessions.Issue(t.Context(), subject)
	if err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, h.Origin()+api.LibraryPrefix+"Grant", strings.NewReader("{}"))
	req.Header.Set("Origin", h.Origin())
	req.Header.Set(api.BrowserHeader, "1")
	browserFetchMetadata(req.Header)
	req.Header.Set(api.DesktopHeader, h.Boundary.GrantNativeDesktop())
	req.Header.Set(api.CSRFHeader, session.CSRF)
	req.AddCookie(&http.Cookie{Name: api.SessionCookie, Value: session.Token})
	resp, err := client(t, h).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var issue struct{ Grant string }
	if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&issue) != nil || !auth.ValidSecret(issue.Grant) {
		t.Fatalf("grant response %d", resp.StatusCode)
	}
	transport := &http.Transport{}
	t.Cleanup(transport.CloseIdleConnections)
	return libraryHostFixture{h, f, session, issue.Grant, &http.Client{Transport: transport, Timeout: 6 * time.Second}}
}

func (f libraryHostFixture) request(ctx context.Context, method, path, body string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, f.host.LibraryOrigin()+path, strings.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set(api.LibraryGrantHeader, f.grant)
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", f.host.LibraryOrigin())
	}
	return f.http.Do(req)
}

func renderOpenPayload(origin string) string {
	raw, _ := json.Marshal(router.RenderRequest{Version: fixturerenderer.VersionID, Origins: contracts.LibraryOriginsKey([]string{origin})})
	return string(raw)
}

func TestLibraryHostRenderLifecycle(t *testing.T) {
	for _, bulk := range []bool{true, false} {
		name := "tuple fallback"
		if bulk {
			name = "principal end"
		}
		t.Run(name, func(t *testing.T) {
			f := startLibraryFixture(t, bulk, nil)
			if !strings.HasPrefix(f.host.LibraryOrigin(), "http://127.0.0.1:") {
				t.Fatal("Library listener is not IPv4 loopback")
			}
			call := func(method, path, payload string, want int) ([]byte, http.Header) {
				t.Helper()
				res, err := f.request(t.Context(), method, path, payload)
				if err != nil {
					t.Fatal(err)
				}
				defer res.Body.Close()
				raw, err := io.ReadAll(res.Body)
				if err != nil || res.StatusCode != want {
					t.Fatalf("%s %s status=%d err=%v", method, path, res.StatusCode, err)
				}
				return raw, res.Header
			}
			_, headers := call("GET", contracts.LibraryViewPath, "", 200)
			if !strings.Contains(headers.Get("Content-Security-Policy"), renderer) || f.producer.Counts().Opens != 0 {
				t.Fatal("document policy or passive Open")
			}
			f.producer.RotateOrigins()
			call("POST", api.LibraryPrefix+"Open", renderOpenPayload(renderer), 409)
			_, headers = call("GET", contracts.LibraryViewPath, "", 200)
			if csp := headers.Get("Content-Security-Policy"); !strings.Contains(csp, alternateRenderer) || strings.Contains(csp, renderer) || f.producer.Counts().Opens != 0 {
				t.Fatal("document survived with stale renderer CSP or preopened a session")
			}
			raw, headers := call("POST", api.LibraryPrefix+"Open", renderOpenPayload(alternateRenderer), 201)
			var opened router.RenderSession
			if json.Unmarshal(raw, &opened) != nil || opened.Session == "" || opened.Handoff.Secret == "" ||
				headers.Get("Cache-Control") != "no-store" || strings.Contains(string(raw), "producer_only") {
				t.Fatal("Open did not emit the typed no-store DTO")
			}
			tuple, _ := json.Marshal(router.RenderRequest{Version: opened.Version, Session: opened.Session})
			renewal, _ := call("POST", api.LibraryPrefix+"Renew", string(tuple), 200)
			var renewed struct {
				Session string `json:"session_id"`
				State   string `json:"state"`
			}
			if json.Unmarshal(renewal, &renewed) != nil || renewed.Session != opened.Session || renewed.State != "active" ||
				strings.Contains(string(renewal), "lease_expires_at") {
				t.Fatal("Renew rejected the native expiry-less receipt")
			}
			call("POST", api.LibraryPrefix+"Renew", `{"version_id":"other","session_id":"`+opened.Session+`"}`, 403)
			call("GET", "/settings", "", 404)
			call("GET", "/assets/../index.html", "", 404)
			if err := f.host.Boundary.Sessions.Revoke(t.Context(), f.session.Token); err != nil {
				t.Fatal(err)
			}
			call("GET", contracts.LibraryViewPath, "", 401)
			call("POST", api.LibraryPrefix+"Renew", string(tuple), 401)
			if err := f.host.principalTools.sessions.ProcessCleanup(t.Context(), f.host.store.Auth(), f.host.principalTools); err != nil {
				t.Fatal(err)
			}
			got := f.producer.Counts()
			if got.Active != 0 || bulk && got.Ends == 0 || !bulk && got.Closes != 1 {
				t.Fatalf("principal cleanup failed: %+v", got)
			}
		})
	}
}

func TestLibraryHostOpenRacingPrincipalEnd(t *testing.T) {
	for _, lost := range []bool{false, true} {
		name := "confirmed late"
		if lost {
			name = "lost response"
		}
		t.Run(name, func(t *testing.T) {
			entered, release := make(chan struct{}), make(chan struct{})
			f := startLibraryFixture(t, false, func(ctx context.Context) bool {
				close(entered)
				select {
				case <-release:
				case <-ctx.Done():
				}
				return !lost
			})
			completed := make(chan error, 1)
			go func() {
				res, err := f.request(t.Context(), http.MethodPost, api.LibraryPrefix+"Open", renderOpenPayload(renderer))
				if err == nil {
					defer res.Body.Close()
					raw, _ := io.ReadAll(res.Body)
					if res.StatusCode == http.StatusCreated || strings.Contains(string(raw), "handoff") {
						err = auth.ErrUnavailable
					}
				}
				completed <- err
			}()
			select {
			case <-entered:
			case <-time.After(4 * time.Second):
				t.Fatal("producer never saw Open")
			}
			err := f.host.Boundary.Sessions.Revoke(t.Context(), f.session.Token)
			close(release)
			if err != nil {
				t.Fatal(err)
			}
			if err := <-completed; err != nil {
				t.Fatalf("late handoff escaped: %v", err)
			}
			repository := f.host.store.Auth()
			if err := f.host.principalTools.sessions.ProcessCleanup(t.Context(), repository, f.host.principalTools); err != nil {
				t.Fatal(err)
			}
			if !lost {
				if f.producer.Counts().Closes != 1 {
					t.Fatal("late confirmed tuple did not reach fallback cleanup")
				}
				return
			}
			due, err := repository.DuePrincipalCleanup(t.Context(), time.Now().Add(fixturerenderer.Lease+5*time.Second), 10)
			if err != nil || len(due) != 1 || due[0].Mode != auth.CleanupLease || due[0].HandleID != "" || f.producer.Counts().Closes != 0 {
				t.Fatalf("unconfirmed open did not defer to the lease: %+v %v", due, err)
			}
		})
	}
}

func TestOccupiedLibraryPortKeepsHTTPSAvailable(t *testing.T) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	cfg := config(t)
	cfg.LibraryPort = listener.Addr().(*net.TCPAddr).Port
	h := started(t, cfg)
	attachment, err := Attach(t.Context(), cfg.DataDirectory)
	if err != nil || attachment.Origin != h.Origin() || attachment.LibraryOrigin != "" || h.LibraryOrigin() != "" {
		t.Fatalf("HTTPS attachment did not survive an occupied Library port: %v", err)
	}
	res, err := client(t, h).Get(h.Origin())
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("HTTPS host status %d", res.StatusCode)
	}
}
