package host

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	gulv2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
	gulv2connect "github.com/rootkernel/gul/api/generated/go/gul/v2/gulv2connect"
	"github.com/rootkernel/gul/internal/auth"
	settingsconfig "github.com/rootkernel/gul/internal/config"
	"github.com/rootkernel/gul/internal/delivery/api"
)

type fixtureServe struct {
	mu        sync.Mutex
	status    []byte
	addresses []netip.Addr
	source    bool
	calls     int
	err       error
}

func (f *fixtureServe) Inspect(context.Context) (ServeEvidence, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	addresses := f.addresses
	if addresses == nil {
		addresses = []netip.Addr{netip.MustParseAddr("100.64.0.1")}
	}
	return ServeEvidence{Status: append([]byte(nil), f.status...), Complete: f.source, NodeAddresses: append([]netip.Addr(nil), addresses...)}, f.err
}
func serveSnapshot(port int, funnel bool) []byte {
	return []byte(fmt.Sprintf(`{"TCP":{"443":{"HTTPS":true}},"Web":{"gul.tail123.ts.net:443":{"Handlers":{"/":{"Proxy":"https+insecure://127.0.0.1:%d"}}}},"AllowFunnel":{"gul.tail123.ts.net:443":%t}}`, port, funnel))
}
func TestRemoteAdmissionUsesCurrentServeAndExactHost(t *testing.T) {
	c := config(t)
	c.TailnetHost = "gul.tail123.ts.net:443"
	f := &fixtureServe{status: serveSnapshot(c.Port, false), source: true}
	c.ServeInspector = f
	h := started(t, c)
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, h.Origin()+"/", nil)
	req.Host = "gul.tail123.ts.net"
	response, e := client(t, h).Do(req)
	if e != nil {
		t.Fatal(e)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("verified remote %d", response.StatusCode)
	}
	// The background snapshot has not refreshed yet, but Funnel traffic is
	// forbidden immediately, even while the previous good snapshot is cached.
	req.Header.Set("Tailscale-Funnel-Request", "?1")
	response, e = client(t, h).Do(req)
	if e != nil {
		t.Fatal(e)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("Funnel accepted %d", response.StatusCode)
	}
	local, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, h.Origin()+"/", nil)
	response, e = client(t, h).Do(local)
	if e != nil {
		t.Fatal(e)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("remote blocker prevented local %d", response.StatusCode)
	}
	req.Header.Del("Tailscale-Funnel-Request")
	req.Host = "forged.example"
	response, e = client(t, h).Do(req)
	if e != nil {
		t.Fatal(e)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusForbidden {
		t.Fatal("foreign Host accepted")
	}
}
func TestUnverifiedServeSourceDoesNotAdmitRemote(t *testing.T) {
	c := config(t)
	c.TailnetHost = "gul.tail123.ts.net:443"
	c.ServeInspector = &fixtureServe{status: serveSnapshot(c.Port, false), source: false}
	h := started(t, c)
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, h.Origin()+"/", nil)
	req.Host = "gul.tail123.ts.net"
	r, e := client(t, h).Do(req)
	if e != nil {
		t.Fatal(e)
	}
	r.Body.Close()
	if r.StatusCode != http.StatusServiceUnavailable {
		t.Fatal("unverified config admitted")
	}
}

func TestRemoteAdmissionPreservesNonDefaultHTTPSPort(t *testing.T) {
	c := config(t)
	c.TailnetHost = "gul.tail123.ts.net:8443"
	c.ServeInspector = &fixtureServe{status: []byte(strings.ReplaceAll(strings.ReplaceAll(string(serveSnapshot(c.Port, false)), `"443"`, `"8443"`), ".ts.net:443", ".ts.net:8443")), source: true}
	h := started(t, c)
	r, _ := http.NewRequestWithContext(t.Context(), "GET", h.Origin()+"/", nil)
	r.Host = c.TailnetHost
	response, err := client(t, h).Do(r)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("non-default HTTPS port rejected: %d", response.StatusCode)
	}
	origin, err := remoteOrigin(c.TailnetHost)
	if err != nil || origin != "https://"+c.TailnetHost {
		t.Fatalf("non-default origin changed: %q %v", origin, err)
	}
}

func TestAuthenticatedRPCThroughAdmittedTailnetOrigin(t *testing.T) {
	for _, port := range []string{"443", "8443"} {
		t.Run(port, func(t *testing.T) {
			c := config(t)
			c.TailnetHost = "gul.tail123.ts.net:" + port
			c.SettingsInitial = &settingsconfig.Record{Port: c.Port, TailnetHost: c.TailnetHost}
			c.DolgoraeExecutable = ""
			c.DolgoraeSocket = filepath.Join(c.ProviderHome, "run", "dolgorae.sock")
			snapshot := func(funnel bool) []byte {
				return []byte(strings.ReplaceAll(strings.ReplaceAll(string(serveSnapshot(c.Port, funnel)), `"443"`, `"`+port+`"`), ".ts.net:443", ".ts.net:"+port))
			}
			f := &fixtureServe{status: snapshot(false), source: true}
			c.ServeInspector = f
			h := started(t, c)
			httpClient := client(t, h)
			localAuth := gulv2connect.NewAuthServiceClient(httpClient, h.Origin())
			attachment, err := Attach(t.Context(), c.DataDirectory)
			if err != nil {
				t.Fatal(err)
			}
			password := []byte("tailnet fixture password")
			setup := connect.NewRequest(&gulv2.FirstRunSetupRequest{Password: password})
			setup.Header().Set("Origin", h.Origin())
			setup.Header().Set(api.BrowserHeader, "1")
			browserFetchMetadata(setup.Header())
			setup.Header().Set(api.SetupHeader, attachment.SetupCredential)
			if _, err := localAuth.FirstRunSetup(t.Context(), setup); err != nil {
				t.Fatal(err)
			}
			// Route the tailnet fixture to the pinned local listener without DNS.
			transport := httpClient.Transport.(*http.Transport)
			transport.TLSClientConfig.ServerName = "127.0.0.1"
			transport.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, network, strings.TrimPrefix(h.Origin(), "https://"))
			}
			origin, err := remoteOrigin(c.TailnetHost)
			if err != nil {
				t.Fatal(err)
			}
			remoteAuth := gulv2connect.NewAuthServiceClient(httpClient, origin)
			login := connect.NewRequest(&gulv2.LoginRequest{Password: password})
			login.Header().Set("Origin", origin)
			login.Header().Set(api.BrowserHeader, "1")
			browserFetchMetadata(login.Header())
			loggedIn, err := remoteAuth.Login(t.Context(), login)
			if err != nil || !loggedIn.Msg.Session.Authenticated {
				t.Fatalf("tailnet login: %v", err)
			}
			cookie := strings.Split(loggedIn.Header().Get("Set-Cookie"), ";")[0]
			withSession := func(request connect.AnyRequest) {
				request.Header().Set("Origin", origin)
				request.Header().Set(api.BrowserHeader, "1")
				browserFetchMetadata(request.Header())
				request.Header().Set(api.CSRFHeader, loggedIn.Msg.Session.CsrfToken)
				request.Header().Set("Cookie", cookie)
			}
			state := connect.NewRequest(&gulv2.AuthServiceGetSessionRequest{})
			withSession(state)
			if result, err := remoteAuth.GetSession(t.Context(), state); err != nil || !result.Msg.Session.Authenticated {
				t.Fatalf("tailnet session: %v", err)
			}
			workspaceClient := gulv2connect.NewWorkspaceServiceClient(httpClient, origin)
			navigation := connect.NewRequest(&gulv2.WorkspaceServiceListRequest{})
			withSession(navigation)
			if _, err := workspaceClient.List(t.Context(), navigation); err != nil {
				t.Fatalf("tailnet feature: %v", err)
			}
			remoteSettings := gulv2connect.NewSettingsServiceClient(httpClient, origin)
			localSettings := gulv2connect.NewSettingsServiceClient(httpClient, h.Origin())
			read := connect.NewRequest(&gulv2.ListToolsRequest{})
			withSession(read)
			read.Header().Set("Origin", h.Origin())
			read.Header().Set(api.DesktopHeader, attachment.DesktopCredential)
			registry, err := localSettings.ListTools(t.Context(), read)
			if err != nil {
				t.Fatal("direct desktop", err)
			}
			builtIn := registry.Msg.Tools[0]
			if !builtIn.BuiltIn || builtIn.Health != "stopped" || builtIn.Registration.Locator.Path != c.DolgoraeSocket {
				t.Fatal("built-in row did not use Manager state", builtIn)
			}
			sorageRoot, err := os.MkdirTemp("/tmp", "gul-sorage-*")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.RemoveAll(sorageRoot) })
			sorageRoot, err = filepath.EvalSymlinks(sorageRoot)
			if err != nil {
				t.Fatal(err)
			}
			registration := &gulv2.ToolRegistration{ToolId: "sorage", Enabled: true, Remote: true,
				Locator: &gulv2.ToolLocator{Kind: "root", Path: sorageRoot},
				Pin:     &gulv2.ToolIdentityPin{Kind: "digest", Value: strings.Repeat("a", 64)}}
			for _, tc := range []struct {
				name, origin, forwarded string
				client                  gulv2connect.SettingsServiceClient
				want                    connect.Code
			}{
				{"remote", origin, "100.64.0.9", remoteSettings, connect.CodePermissionDenied},
				{"forwarded local", h.Origin(), "100.64.0.9", localSettings, connect.CodePermissionDenied},
				{"empty proxy marker", h.Origin(), "", localSettings, connect.CodePermissionDenied},
			} {
				write := connect.NewRequest(&gulv2.SaveToolRequest{ExpectedRevision: registry.Msg.Revision, Registration: registration})
				withSession(write)
				write.Header().Set("Origin", tc.origin)
				write.Header().Set("X-Forwarded-For", tc.forwarded)
				write.Header().Set(api.DesktopHeader, attachment.DesktopCredential)
				if _, err := tc.client.SaveTool(t.Context(), write); connect.CodeOf(err) != tc.want {
					t.Fatalf("%s desktop registry save: %v", tc.name, err)
				}
			}
			write := connect.NewRequest(&gulv2.SaveToolRequest{ExpectedRevision: registry.Msg.Revision, Registration: registration})
			withSession(write)
			write.Header().Set("Origin", h.Origin())
			write.Header().Set(api.DesktopHeader, attachment.DesktopCredential)
			if _, err := localSettings.SaveTool(t.Context(), write); err != nil {
				t.Fatal("direct desktop save", err)
			}
			for _, endpoint := range []string{origin, h.Origin()} {
				native, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, endpoint+"/_gul/native-bootstrap",
					strings.NewReader(`{"challenge":"`+auth.NewSecret()+`"}`))
				native.Header.Set(api.DesktopHeader, attachment.DesktopCredential)
				native.Header.Set(NativeHeader, h.record.Capability)
				native.Header.Set("X-Forwarded-For", "")
				resp, err := httpClient.Do(native)
				if err != nil {
					t.Fatal(err)
				}
				resp.Body.Close()
				if resp.StatusCode != http.StatusForbidden {
					t.Fatalf("proxy marker reached native bootstrap on %s: %d", endpoint, resp.StatusCode)
				}
			}
			navigation.Header().Set("Tailscale-Funnel-Request", "?1")
			if _, err := workspaceClient.List(t.Context(), navigation); connect.CodeOf(err) != connect.CodePermissionDenied {
				t.Fatalf("Funnel allowed authenticated feature: %v", err)
			}
		})
	}
}

func TestAdmittedServeProxyCannotUseDesktopAuthority(t *testing.T) {
	const tailnet = "https://gul.tail123.ts.net"
	const bootstrap = "/_gul/native-bootstrap"
	c := config(t)
	c.TailnetHost = "gul.tail123.ts.net:443"
	c.ServeInspector = &fixtureServe{status: serveSnapshot(c.Port, false), source: true}
	c.SettingsInitial = &settingsconfig.Record{Port: c.Port, TailnetHost: c.TailnetHost}
	c.DolgoraeExecutable = ""
	c.DolgoraeSocket = filepath.Join(c.ProviderHome, "run", "dolgorae.sock")
	h := started(t, c)
	ctx := t.Context()

	grant, err := h.Boundary.Accounts.GrantLocalSetup(ctx)
	if err != nil {
		t.Fatal(err)
	}
	password := []byte("Serve proxy fixture password")
	subject, err := h.Boundary.Accounts.FirstRunSetup(ctx, grant, password)
	clear(password)
	if err != nil {
		t.Fatal(err)
	}
	session, err := h.Boundary.Sessions.Issue(ctx, subject)
	if err != nil {
		t.Fatal(err)
	}
	attachment, err := Attach(ctx, c.DataDirectory)
	if err != nil {
		t.Fatal(err)
	}
	backend, err := url.Parse(h.Origin())
	if err != nil {
		t.Fatal(err)
	}
	direct := client(t, h)
	proxy := httptest.NewTLSServer(&httputil.ReverseProxy{
		Transport: direct.Transport,
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(backend)
			r.Out.Host = r.In.Host
			r.SetXForwarded()
		},
	})
	defer proxy.Close()
	proxyClient := proxy.Client()
	proxyClient.Timeout = direct.Timeout
	post := func(httpClient *http.Client, target, origin, path, body string) int {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, target+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Host = strings.TrimPrefix(origin, "https://")
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set(api.DesktopHeader, attachment.DesktopCredential)
		if path == bootstrap {
			req.Header.Set(NativeHeader, h.record.Capability)
		} else {
			req.Header.Set("Origin", origin)
			req.Header.Set("Connect-Protocol-Version", "1")
			req.Header.Set(api.BrowserHeader, "1")
			browserFetchMetadata(req.Header)
			req.Header.Set(api.CSRFHeader, session.CSRF)
			req.AddCookie(&http.Cookie{Name: api.SessionCookie, Value: session.Token})
		}
		resp, err := httpClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if status := post(proxyClient, proxy.URL, tailnet, gulv2connect.SettingsServiceListToolsProcedure, `{}`); status != http.StatusOK {
		t.Fatalf("verified Serve did not admit a tool list: %d", status)
	}
	sorageRoot, err := os.MkdirTemp("/tmp", "gul-sorage-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(sorageRoot) })
	sorageRoot, err = filepath.EvalSymlinks(sorageRoot)
	if err != nil {
		t.Fatal(err)
	}
	save := fmt.Sprintf(`{"expectedRevision":"1","registration":{"toolId":"sorage","enabled":true,"locator":{"kind":"root","path":%q},"pin":{"kind":"digest","value":%q}}}`,
		sorageRoot, strings.Repeat("a", 64))
	for _, origin := range []string{tailnet, h.Origin()} {
		if status := post(proxyClient, proxy.URL, origin, gulv2connect.SettingsServiceSaveToolProcedure, save); status != http.StatusForbidden {
			t.Fatalf("SaveTool through Serve at %s: %d", origin, status)
		}
		challenge := fmt.Sprintf(`{"challenge":%q}`, auth.NewSecret())
		if status := post(proxyClient, proxy.URL, origin, bootstrap, challenge); status != http.StatusForbidden {
			t.Fatalf("native bootstrap through Serve at %s: %d", origin, status)
		}
	}
	if status := post(direct, h.Origin(), h.Origin(), gulv2connect.SettingsServiceSaveToolProcedure, save); status != http.StatusOK {
		t.Fatalf("direct desktop could not save the same registration: %d", status)
	}
}

// This proxy uses the qualified Serve transport contract: preserve inbound
// Host and overwrite forwarding headers, including on a Funnel request.
func TestProxyCannotClaimLocalOnlyHost(t *testing.T) {
	for _, remoteSelected := range []bool{false, true} {
		t.Run(fmt.Sprint(remoteSelected), func(t *testing.T) {
			c := config(t)
			if remoteSelected {
				c.TailnetHost = "gul.tail123.ts.net:443"
				c.ServeInspector = &fixtureServe{status: serveSnapshot(c.Port, true), source: true}
			}
			h := started(t, c)
			backend, _ := url.Parse(h.Origin())
			proxy := httptest.NewTLSServer(&httputil.ReverseProxy{
				Transport: client(t, h).Transport,
				Rewrite: func(r *httputil.ProxyRequest) {
					r.SetURL(backend)
					r.Out.Host = r.In.Host
					r.Out.Header.Set("X-Forwarded-Host", r.In.Host)
					r.Out.Header.Set("X-Forwarded-Proto", "https")
					r.Out.Header.Set("X-Forwarded-For", "100.64.0.9")
					r.Out.Header.Set("Tailscale-Funnel-Request", "?1")
				},
			})
			defer proxy.Close()
			proxyClient := proxy.Client()
			proxyClient.Transport.(*http.Transport).TLSClientConfig.ServerName = "gul.tail123.ts.net"
			// Only this isolated proxy's front certificate is trusted here.
			proxyClient.Transport.(*http.Transport).TLSClientConfig.InsecureSkipVerify = true
			for _, path := range []string{"/", "/gul.v1.AuthService/GetSession", "/_gul/native-bootstrap"} {
				req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, proxy.URL+path, strings.NewReader(`{}`))
				req.Host = backend.Host
				req.Header.Set("Origin", h.Origin())
				req.Header.Set("X-Forwarded-Host", "") // Cannot erase the proxy's marker.
				response, err := proxyClient.Do(req)
				if err != nil {
					t.Fatal(err)
				}
				response.Body.Close()
				if response.StatusCode != http.StatusForbidden {
					t.Fatalf("forwarded local claim reached %s: %d", path, response.StatusCode)
				}
			}
			response, err := client(t, h).Get(h.Origin())
			if err != nil {
				t.Fatal(err)
			}
			response.Body.Close()
			if response.StatusCode != http.StatusOK {
				t.Fatal("deployment blocker prevented direct local delivery")
			}
		})
	}
}

func TestProxyMarkersOnlyDenyLocalRouting(t *testing.T) {
	for _, name := range []string{"X-Forwarded-Host", "X-Forwarded-Proto", "X-Forwarded-For", "Forwarded", "Tailscale-Funnel-Request"} {
		header := make(http.Header)
		header.Set(name, "")
		if !api.HasProxyMarkers(header) {
			t.Fatalf("empty marker %s accepted", name)
		}
	}
	if api.HasProxyMarkers(http.Header{"Origin": {"https://127.0.0.1:17423"}}) {
		t.Fatal("ordinary browser mistaken for proxy")
	}
}

func TestIngressRequiresExactTailnetEndpointAndFreshProof(t *testing.T) {
	const local = "https://127.0.0.1:17423"
	const remote = "https://gul.tail123.ts.net"
	gate := &remoteGate{lastGood: time.Now()}
	h := protectIngress(strings.TrimPrefix(local, "https://"), remote, gate, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	for _, tc := range []struct {
		name, endpoint, origin, proxy, peer string
		expired                             bool
		want                                int
	}{
		{"direct local", local, local, "", "127.0.0.1:32100", false, http.StatusNoContent},
		{"non-loopback local", local, local, "", "192.0.2.1:32100", false, http.StatusForbidden},
		{"verified Serve", remote, remote, "X-Forwarded-For", "127.0.0.1:32100", false, http.StatusNoContent},
		{"proxy-marked local", local, local, "X-Forwarded-For", "127.0.0.1:32100", false, http.StatusForbidden},
		{"local origin through Tailnet", remote, local, "X-Forwarded-For", "127.0.0.1:32100", false, http.StatusForbidden},
		{"Tailnet origin through local", local, remote, "X-Forwarded-For", "127.0.0.1:32100", false, http.StatusForbidden},
		{"Funnel", remote, remote, "Tailscale-Funnel-Request", "127.0.0.1:32100", false, http.StatusForbidden},
		{"expired Serve", remote, remote, "X-Forwarded-For", "127.0.0.1:32100", true, http.StatusServiceUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gate.lastGood = time.Now()
			if tc.expired {
				gate.lastGood = gate.lastGood.Add(-serveProofLifetime)
			}
			req := httptest.NewRequest(http.MethodPost, tc.endpoint+gulv2connect.SettingsServiceSaveToolProcedure, nil)
			req.Header.Set("Origin", tc.origin)
			req.RemoteAddr = tc.peer
			if tc.proxy != "" {
				req.Header.Set(tc.proxy, "")
			}
			response := httptest.NewRecorder()
			h.ServeHTTP(response, req)
			if response.Code != tc.want {
				t.Fatalf("%d, want %d", response.Code, tc.want)
			}
		})
	}
}

func TestNativeBootstrapRejectsProxiedIngressWithValidCredentials(t *testing.T) {
	const local = "https://127.0.0.1:17423"
	const remote = "https://gul.tail123.ts.net"
	const path = "/_gul/native-bootstrap"
	h := &Host{record: ownerRecord{Origin: local, Capability: auth.NewSecret()}}
	desktop := auth.NewSecret()
	router := protectIngress(strings.TrimPrefix(local, "https://"), remote,
		&remoteGate{lastGood: time.Now()}, http.HandlerFunc(h.nativeHandler))
	for _, endpoint := range []string{local, remote} {
		r := httptest.NewRequest(http.MethodPost, endpoint+path, strings.NewReader(`{"challenge":"`+auth.NewSecret()+`"}`))
		r.RemoteAddr = "127.0.0.1:32100"
		r.Header.Set(NativeHeader, h.record.Capability)
		r.Header.Set(api.DesktopHeader, desktop)
		r.Header.Set("X-Forwarded-For", "")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != http.StatusForbidden {
			t.Fatalf("proxy bootstrap on %s: %d", endpoint, w.Code)
		}
	}
}
