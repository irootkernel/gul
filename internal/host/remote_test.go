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
	"strings"
	"sync"
	"testing"

	"connectrpc.com/connect"
	gulv2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
	gulv2connect "github.com/rootkernel/gul/api/generated/go/gul/v2/gulv2connect"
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
			loggedIn, err := remoteAuth.Login(t.Context(), login)
			if err != nil || !loggedIn.Msg.Session.Authenticated {
				t.Fatalf("tailnet login: %v", err)
			}
			cookie := strings.Split(loggedIn.Header().Get("Set-Cookie"), ";")[0]
			withSession := func(request connect.AnyRequest) {
				request.Header().Set("Origin", origin)
				request.Header().Set(api.BrowserHeader, "1")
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
			navigation.Header().Set("Tailscale-Funnel-Request", "?1")
			if _, err := workspaceClient.List(t.Context(), navigation); connect.CodeOf(err) != connect.CodePermissionDenied {
				t.Fatalf("Funnel allowed authenticated feature: %v", err)
			}
		})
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
		if !proxyMarked(header) {
			t.Fatalf("empty marker %s accepted", name)
		}
	}
	if proxyMarked(http.Header{"Origin": {"https://127.0.0.1:17423"}}) {
		t.Fatal("ordinary browser mistaken for proxy")
	}
}
