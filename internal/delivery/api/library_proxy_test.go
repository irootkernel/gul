package api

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

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	"github.com/rootkernel/gul/internal/domain"
	"github.com/rootkernel/gul/internal/logging"
)

func TestLibraryRenderProxySecurityHeadersDeflectionAndScrubbing(t *testing.T) {
	const verID = "10000000-0000-0000-0000-000000000002"
	const draftID = "10000000-0000-0000-0000-000000000003"
	const sessID = "20000000-0000-0000-0000-000000000001"
	const docID = "10000000-0000-0000-0000-000000000001"
	tokVer := strings.Repeat("aa", 32)
	tokDraft := strings.Repeat("bb", 32)

	var seenHeaders http.Header
	var upstreamMode string
	contentSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenHeaders = r.Header.Clone()
		switch upstreamMode {
		case "redirect":
			w.Header().Set("Location", "https://evil.example/phish")
			w.WriteHeader(http.StatusFound)
			return
		case "not-modified":
			w.Header().Set("ETag", `"v1"`)
			w.WriteHeader(http.StatusNotModified)
			return
		case "evil-headers":
			w.Header().Set("Set-Cookie", "evil=1")
			w.Header().Set("Location", "https://evil.example/")
			w.Header().Set("Refresh", "0; url=https://evil.example/")
			w.Header().Set("Clear-Site-Data", `"cookies"`)
			w.Header().Set("Link", `<https://evil.example/>; rel="preload"`)
			w.Header().Set("Alt-Svc", `h3=":443"`)
			w.Header().Set("Access-Control-Allow-Origin", "https://evil.example")
			w.Header().Set("Access-Control-Allow-Credentials", "true")
			w.Header().Set("Content-Security-Policy-Report-Only", "default-src *")
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("ETag", `"v1"`)
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, "<html>safe</html>")
		default:
			w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, "/* loader */")
		}
	}))
	defer contentSrv.Close()

	root, err := os.MkdirTemp("/tmp", "gul-proxy-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	reg := domain.ToolRegistration{
		ID: domain.ToolHaeryong, Enabled: true, Remote: true,
		Locator: domain.ToolLocator{Kind: domain.LocatorRoot, Path: root, Profile: "fixture"},
		Pin:     domain.ToolPin{Kind: domain.PinDigest, Value: contracts.HaeryongSchemaPin},
	}
	binding, err := serviceclient.HaeryongK2Registration(reg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(binding.Endpoint.SocketPath), 0700); err != nil {
		t.Fatal(err)
	}
	udsListener, err := net.Listen("unix", binding.Endpoint.SocketPath)
	if err != nil {
		t.Fatal(err)
	}
	defer udsListener.Close()
	udsSrv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pin := binding.APIPin
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/aquarium/v1/describe":
			_ = json.NewEncoder(w).Encode(contracts.Describe{
				Schema: "aquarium.describe/v1", Tool: reg.ID, ToolVersion: "1", InstanceID: "proxy-fixture",
				Manifest: contracts.HaeryongManifestPath, Events: []contracts.EventSource{serviceclient.HaeryongLibraryEvents},
				Capabilities:   []string{"features.renderer", "features.drafts"},
				ContentOrigins: []string{contentSrv.URL},
				OriginBindings: json.RawMessage(`{"local":[` + `"` + contentSrv.URL + `"` + `],"upstream":[],"remote":[]}`),
				API:            []contracts.API{{Base: pin.Base, Contract: pin.ContractKind, Envelope: pin.Envelope, Digest: pin.ContractDigest}},
			})
		case contracts.HaeryongManifestPath:
			_, _ = w.Write(contracts.HaeryongManifestBytes())
		case "/api/v1/versions/" + verID:
			_, _ = io.WriteString(w, `{"request_id":"k10","data":{"version_id":"`+verID+`","document_id":"`+docID+`","version_number":1,"origin":"local"}}`)
		case "/api/v1/versions/" + verID + "/render-bootstrap":
			_, _ = io.WriteString(w, `{"request_id":"k10","data":{"version_id":"`+verID+`","selected_page":"index.html"}}`)
		case "/api/v1/versions/" + verID + "/render-sessions":
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"request_id":"k10","data":{"version_id":"`+verID+`","session_id":"`+sessID+`","delivery":"single_port_opaque_sandbox","state":"active","expires_at":"`+time.Now().Add(10*time.Minute).UTC().Format(time.RFC3339Nano)+`","content_base_url":"/r/`+tokVer+`/","entry_url":"/r/`+tokVer+`/index.html"}}`)
		case "/api/v1/drafts/" + draftID + "/render-sessions":
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"request_id":"k10","data":{"draft_id":"`+draftID+`","session_id":"`+sessID+`","delivery":"single_port_opaque_sandbox","state":"active","expires_at":"`+time.Now().Add(10*time.Minute).UTC().Format(time.RFC3339Nano)+`","content_base_url":"/rd/`+tokDraft+`/","entry_url":"/rd/`+tokDraft+`/index.html"}}`)
		default:
			http.NotFound(w, r)
		}
	})}
	go func() { _ = udsSrv.Serve(udsListener) }()
	defer udsSrv.Close()

	client, err := serviceclient.Connect(t.Context(), binding)
	if err != nil {
		t.Fatal(err)
	}
	defer client.CloseIdleConnections()

	f := newAuthFixture(t, true)
	const desktopLibrary = "http://127.0.0.1:17425"
	f.boundary.libraryOrigin = desktopLibrary
	creds, err := f.boundary.Sessions.Issue(t.Context(), "owner")
	if err != nil {
		t.Fatal(err)
	}
	routes := router.New(func(context.Context, domain.ToolID, string, bool) (router.Target, error) {
		return router.Target{
			Registration:   reg,
			Service:        client,
			Policies:       router.HaeryongLibraryPolicies(),
			OwnsPrincipal:  func(context.Context, string) (bool, error) { return true, nil },
			ClosePrincipal: func(context.Context, string, string) error { return nil },
			OpenPrincipal: func(ctx context.Context, op string, in serviceclient.Request, confirm func(*serviceclient.Response) (string, error), publish func(string) error) error {
				resp, err := client.Do(ctx, op, in)
				if err != nil {
					return err
				}
				defer resp.Body.Close()
				h, err := confirm(resp)
				if err != nil {
					return err
				}
				return publish(h)
			},
		}, nil
	})
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	logDir := filepath.Join(base, "logs")
	logger, err := logging.Open(logDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = logger.Close() })
	proxy := ObserveHTTP(logger, f.boundary.LibraryRenderProxy(routes))

	openWith := func(access router.Access, req router.RenderRequest, path string) {
		t.Helper()
		policy, err := client.LibraryPolicy(access.ShellOrigin, f.boundary.LibraryReservedOrigins())
		if err != nil {
			t.Fatal(err)
		}
		req.Origins = policy.Key
		if _, failure := routes.Render(t.Context(), access, req, path, f.boundary.LibraryReservedOrigins()); failure != nil {
			t.Fatalf("open %s: %+v", path, failure)
		}
	}
	remoteAccess := router.Access{Ingress: router.Remote, ShellOrigin: cockpitTestRemote,
		Current: func(context.Context) (router.Identity, error) {
			return router.Identity{PrincipalRef: creds.Session.PrincipalRef, SubjectID: creds.Session.SubjectID}, nil
		}}
	localAccess := router.Access{Ingress: router.DesktopLibrary, ShellOrigin: desktopLibrary, LibraryOrigin: desktopLibrary,
		Current: remoteAccess.Current}

	openWith(remoteAccess, router.RenderRequest{Version: verID, Document: docID, Page: "index.html"}, serviceclient.RenderOpenPath)
	openWith(localAccess, router.RenderRequest{Draft: draftID, IfMatch: `"draft-1"`, Page: "index.html"}, serviceclient.DraftRenderOpenPath)

	// 1. Remote /r/{token}/... strips inbound cookies/grants/Aquarium-*/X-Forwarded-*,
	// injects trusted Aquarium-Shell-Origin + single Aquarium-Origin, and blocks dangerous response headers.
	upstreamMode = "evil-headers"
	req := httptest.NewRequest(http.MethodGet, cockpitTestRemote+"/r/"+tokVer+"/index.html?secret=raw", nil)
	req.Host = strings.TrimPrefix(cockpitTestRemote, "https://")
	req.RemoteAddr = "127.0.0.1:41000"
	req.Header.Set("Cookie", SessionCookie+"=leaked")
	req.Header.Set("Authorization", "Bearer leaked")
	req.Header.Set(LibraryGrantHeader, "leaked-grant")
	req.Header.Set("Aquarium-Origin", "forged")
	req.Header.Set("Aquarium-Shell-Origin", "https://evil.example")
	req.Header.Set("X-Forwarded-Host", "evil.example")
	req.Header.Set("Sec-Fetch-Dest", "iframe")
	req.Header.Set("Origin", "null")
	w := httptest.NewRecorder()
	proxy.ServeHTTP(w, WithVerifiedServe(req))
	if w.Code != http.StatusOK {
		t.Fatalf("remote proxy status=%d body=%s", w.Code, w.Body.String())
	}
	for _, stripped := range []string{"Cookie", "Authorization", LibraryGrantHeader, "X-Forwarded-Host"} {
		if len(seenHeaders.Values(stripped)) != 0 {
			t.Fatalf("upstream received stripped inbound header %s=%v", stripped, seenHeaders.Values(stripped))
		}
	}
	if seenHeaders.Get("Aquarium-Shell-Origin") != cockpitTestRemote ||
		len(seenHeaders.Values("Aquarium-Origin")) != 1 || seenHeaders.Get("Aquarium-Origin") != "remote" {
		t.Fatalf("upstream aquarium headers wrong: %v", seenHeaders)
	}
	for _, blocked := range []string{"Set-Cookie", "Location", "Refresh", "Clear-Site-Data", "Link", "Alt-Svc", "Access-Control-Allow-Credentials", "Content-Security-Policy-Report-Only"} {
		if w.Header().Get(blocked) != "" {
			t.Fatalf("blocked upstream response header leaked: %s=%q", blocked, w.Header().Get(blocked))
		}
	}
	if acao := w.Header().Get("Access-Control-Allow-Origin"); acao != "*" {
		t.Fatalf("opaque Origin: null missing gul-owned Access-Control-Allow-Origin=*, got %q", acao)
	}
	if csp := w.Header().Get("Content-Security-Policy"); csp != sandboxRenderCSP ||
		w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("unexpected proxy security headers: %v", w.Header())
	}

	// 2. Desktop Library /rd/{token}/... injects local origin and omits Origin:null CORS unless Origin:null.
	req = httptest.NewRequest(http.MethodGet, desktopLibrary+"/rd/"+tokDraft+"/index.html", nil)
	req.Host = strings.TrimPrefix(desktopLibrary, "http://")
	req.RemoteAddr = "127.0.0.1:41001"
	req.TLS = nil
	req.Header.Set("Sec-Fetch-Dest", "iframe")
	w = httptest.NewRecorder()
	proxy.ServeHTTP(w, req)
	if w.Code != http.StatusOK || seenHeaders.Get("Aquarium-Origin") != "local" || seenHeaders.Get("Aquarium-Shell-Origin") != desktopLibrary ||
		w.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("desktop draft proxy failed: status=%d headers=%v upstream=%v", w.Code, w.Header(), seenHeaders)
	}

	// 3. Upstream 3xx redirect is never followed or forwarded.
	upstreamMode = "redirect"
	req = httptest.NewRequest(http.MethodGet, cockpitTestRemote+"/r/"+tokVer+"/index.html", nil)
	req.Host = strings.TrimPrefix(cockpitTestRemote, "https://")
	req.RemoteAddr = "127.0.0.1:41002"
	w = httptest.NewRecorder()
	proxy.ServeHTTP(w, WithVerifiedServe(req))
	if w.Code != http.StatusBadGateway || w.Header().Get("Location") != "" {
		t.Fatalf("redirect not blocked cleanly: status=%d headers=%v", w.Code, w.Header())
	}

	// 4. Top-level document navigation is deflected and telemetry scrubs raw capability token & query.
	req = httptest.NewRequest(http.MethodGet, cockpitTestRemote+"/r/"+tokVer+"/index.html?token=leaked", nil)
	req.Host = strings.TrimPrefix(cockpitTestRemote, "https://")
	req.RemoteAddr = "127.0.0.1:41003"
	req.Header.Set("Sec-Fetch-Dest", "document")
	w = httptest.NewRecorder()
	proxy.ServeHTTP(w, WithVerifiedServe(req))
	if w.Code != http.StatusForbidden || w.Header().Get(RequestIDHeader) == "" {
		t.Fatalf("top-level navigation not deflected with RequestID: status=%d headers=%v", w.Code, w.Header())
	}

	// 5. /__haeryong/loader.js works on both remote and desktop Library without cookies or grants.
	upstreamMode = "loader"
	for _, tc := range []struct {
		url, host string
		remote    bool
	}{
		{cockpitTestRemote + "/__haeryong/loader.js?__haeryong_loader=1", strings.TrimPrefix(cockpitTestRemote, "https://"), true},
		{desktopLibrary + "/__haeryong/loader.js?__haeryong_loader=1", strings.TrimPrefix(desktopLibrary, "http://"), false},
	} {
		req = httptest.NewRequest(http.MethodGet, tc.url, nil)
		req.Host = tc.host
		req.RemoteAddr = "127.0.0.1:41004"
		if !tc.remote {
			req.TLS = nil
		}
		w = httptest.NewRecorder()
		if tc.remote {
			proxy.ServeHTTP(w, WithVerifiedServe(req))
		} else {
			proxy.ServeHTTP(w, req)
		}
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "loader") {
			t.Fatalf("loader failed (%v): status=%d", tc.remote, w.Code)
		}
	}

	// 6. Percent-encoded UTF-8 / space render paths pass while traversal %2f/%2e%2e fail closed,
	// 304 Not Modified preserves Access-Control-Allow-Origin: *, and HEAD denials omit body.
	upstreamMode = "evil-headers"
	req = httptest.NewRequest(http.MethodGet, cockpitTestRemote+"/r/"+tokVer+"/nested/caf%C3%A9%20page.html", nil)
	req.Host = strings.TrimPrefix(cockpitTestRemote, "https://")
	req.RemoteAddr = "127.0.0.1:41005"
	req.Header.Set("Sec-Fetch-Dest", "iframe")
	w = httptest.NewRecorder()
	proxy.ServeHTTP(w, WithVerifiedServe(req))
	if w.Code != http.StatusOK {
		t.Fatalf("encoded UTF-8/space render path rejected: status=%d body=%s", w.Code, w.Body.String())
	}

	upstreamMode = "not-modified"
	req = httptest.NewRequest(http.MethodGet, cockpitTestRemote+"/r/"+tokVer+"/index.html", nil)
	req.Host = strings.TrimPrefix(cockpitTestRemote, "https://")
	req.RemoteAddr = "127.0.0.1:41006"
	req.Header.Set("Origin", "null")
	req.Header.Set("If-None-Match", `"v1"`)
	w = httptest.NewRecorder()
	proxy.ServeHTTP(w, WithVerifiedServe(req))
	if w.Code != http.StatusNotModified || w.Header().Get("Access-Control-Allow-Origin") != "*" || w.Body.Len() != 0 {
		t.Fatalf("304 Origin:null headers wrong: status=%d headers=%v len=%d", w.Code, w.Header(), w.Body.Len())
	}

	req = httptest.NewRequest(http.MethodHead, cockpitTestRemote+"/r/"+tokVer+"/%2e%2e/secret.html", nil)
	req.Host = strings.TrimPrefix(cockpitTestRemote, "https://")
	req.RemoteAddr = "127.0.0.1:41007"
	w = httptest.NewRecorder()
	proxy.ServeHTTP(w, WithVerifiedServe(req))
	if w.Code != http.StatusNotFound || w.Body.Len() != 0 {
		t.Fatalf("HEAD denial should omit body: status=%d body=%q", w.Code, w.Body.String())
	}

	// Telemetry logs scrubbed all capability tokens, hostnames, and raw queries.
	_ = logger.Close()
	rawLogs, err := os.ReadFile(filepath.Join(logDir, "gul.log"))
	if err != nil {
		t.Fatal(err)
	}
	logText := string(rawLogs)
	for _, secret := range []string{tokVer, tokDraft, "leaked", "secret=raw", cockpitTestRemote} {
		if strings.Contains(logText, secret) {
			t.Fatalf("telemetry log leaked %q: %s", secret, logText)
		}
	}
	if !strings.Contains(logText, `"route_pattern":"/r/*"`) {
		t.Fatalf("telemetry missing scrubbed /r/* pattern: %s", logText)
	}
}
