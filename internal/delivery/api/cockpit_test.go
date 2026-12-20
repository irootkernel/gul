package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/auth"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	"github.com/rootkernel/gul/internal/domain"
	"github.com/rootkernel/gul/internal/storage"
)

const cockpitTestRemote = "https://gul.example.ts.net"

type blockedReadDeadlineWriter struct {
	http.ResponseWriter
	readStarted      chan struct{}
	releaseRead      <-chan struct{}
	handlerReturned  <-chan struct{}
	writeAfterReturn chan bool
}

func (w *blockedReadDeadlineWriter) SetReadDeadline(time.Time) error {
	close(w.readStarted)
	<-w.releaseRead
	return nil
}

func (w *blockedReadDeadlineWriter) SetWriteDeadline(time.Time) error {
	select {
	case <-w.handlerReturned:
		w.writeAfterReturn <- true
	default:
		w.writeAfterReturn <- false
	}
	return nil
}

func TestResponseCancellationWaitsForDeadlineAtHandlerReturn(t *testing.T) {
	timeout, stop := context.WithTimeout(t.Context(), 5*time.Second)
	defer stop()
	ctx, cancel := context.WithCancel(timeout)
	defer cancel()
	releaseRead := make(chan struct{})
	unblock := sync.OnceFunc(func() { close(releaseRead) })
	defer unblock()
	returned := make(chan struct{})
	writer := &blockedReadDeadlineWriter{
		ResponseWriter:   httptest.NewRecorder(),
		readStarted:      make(chan struct{}),
		releaseRead:      releaseRead,
		handlerReturned:  returned,
		writeAfterReturn: make(chan bool, 1),
	}
	returning := make(chan struct{})
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer interruptResponseOnCancel(r.Context(), http.NewResponseController(w), true)()
		cancel()
		select {
		case <-writer.readStarted:
			close(returning)
		case <-timeout.Done():
		}
	})
	request := httptest.NewRequestWithContext(ctx, http.MethodPost, cockpitWatchPath, nil)
	go func() {
		handler.ServeHTTP(writer, request)
		close(returned)
	}()
	select {
	case <-returning:
	case <-timeout.Done():
		t.Fatal("cancellation did not enter SetReadDeadline")
	}
	// Leave the callback between deadlines while the handler runs its defers.
	select {
	case <-returned:
		t.Error("handler returned with a deadline callback in flight")
	case <-time.After(50 * time.Millisecond):
	}
	unblock()
	select {
	case late := <-writer.writeAfterReturn:
		if late {
			t.Error("SetWriteDeadline ran after the handler returned")
		}
	case <-timeout.Done():
		t.Fatal("deadline callback did not finish")
	}
	select {
	case <-returned:
	case <-timeout.Done():
		t.Fatal("handler did not return after the deadline callback")
	}
}

type uploadAbortDeadlineWriter struct {
	http.ResponseWriter
	cancelTransport context.CancelFunc
	writeDeadline   chan struct{}
}

func (w *uploadAbortDeadlineWriter) SetReadDeadline(time.Time) error {
	w.cancelTransport()
	return nil
}

func (w *uploadAbortDeadlineWriter) SetWriteDeadline(time.Time) error {
	close(w.writeDeadline)
	return nil
}

func TestCockpitUploadAbortAndSessionRevocation(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "gul-upload-abort-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	store, err := storage.Open(t.Context(), filepath.Join(dir, "gul.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	accounts, subject := cockpitFixtureAccount(t, store)
	const origin = "https://127.0.0.1:17423"
	boundary, err := NewBrowserBoundary(accounts, auth.NewSessions(store.Auth()), origin)
	if err != nil {
		t.Fatal(err)
	}
	for _, proto := range []int{1, 2} {
		t.Run(fmt.Sprintf("HTTP%d", proto), func(t *testing.T) {
			ctx, stop := context.WithTimeout(t.Context(), 3*time.Second)
			defer stop()
			creds, err := boundary.Sessions.Issue(ctx, subject)
			if err != nil {
				t.Fatal(err)
			}
			transport, cancel := context.WithCancel(ctx)
			defer cancel()
			req := authenticatedPost(transport, origin, cockpitInvokePath, "stream", creds)
			req.ProtoMajor = proto
			req.Header.Set(cockpitStreamHeader, haeryongChunkMeta)
			recorder := httptest.NewRecorder()
			writer := &uploadAbortDeadlineWriter{ResponseWriter: recorder,
				cancelTransport: cancel, writeDeadline: make(chan struct{})}
			entered := false
			boundary.Protect(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				entered = true
				state := r.Context().Value(authRequestKey{}).(*authRequest)
				abort, _, cleanup := watchCockpitStream(r.Context(), http.NewResponseController(w), true, state.uploadSession)
				defer cleanup()
				abort()
				select {
				case <-r.Context().Done():
				case <-ctx.Done():
					t.Fatal("read abort did not cancel the request context")
				}
				if proto == 1 {
					if state.uploadSession == nil || state.uploadSession.Err() != nil {
						t.Fatal("HTTP/1 read abort canceled the session binding")
					}
					select {
					case <-writer.writeDeadline:
						t.Fatal("HTTP/1 read abort interrupted the response")
					case <-time.After(50 * time.Millisecond):
					}
					// Revoke via a second Sessions instance to exercise durable observation.
					if err := auth.NewSessions(store.Auth()).Revoke(ctx, creds.Token); err != nil {
						t.Fatal(err)
					}
				}
				select {
				case <-writer.writeDeadline:
				case <-ctx.Done():
					t.Fatal("response writes did not get a deadline on cancellation")
				}
			})).ServeHTTP(writer, req)
			if !entered {
				t.Fatalf("upload failed authentication: status=%d body=%s", recorder.Code, recorder.Body)
			}
		})
	}
}

func cockpitFixtureAccount(t *testing.T, store *storage.Store) (*auth.Service, string) {
	t.Helper()
	accounts := auth.NewService(store.Auth())
	grant, err := accounts.GrantLocalSetup(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	subject, err := accounts.FirstRunSetup(t.Context(), grant, []byte("cockpit fixture password"))
	if err != nil {
		t.Fatal(err)
	}
	return accounts, subject
}

func authenticatedPost(ctx context.Context, origin, path string, body string, session auth.Credentials) *http.Request {
	r := httptest.NewRequest(http.MethodPost, origin+path, strings.NewReader(body)).WithContext(ctx)
	r.RemoteAddr = "127.0.0.1:30100"
	r.Header.Set("Origin", origin)
	r.Header.Set(BrowserHeader, "1")
	browserFetchMetadata(r.Header)
	r.Header.Set(CSRFHeader, session.CSRF)
	r.Header.Set("Content-Type", "application/json")
	r.AddCookie(&http.Cookie{Name: SessionCookie, Value: session.Token})
	return r
}

func TestLibraryOpenMarksOnlyPreDispatchRejections(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("verified Unix peer credentials require Darwin")
	}
	root, err := os.MkdirTemp("/tmp", "gul-e21-open-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	tool := domain.ToolRegistration{ID: domain.ToolHaeryong, Enabled: true, Remote: true,
		Locator: domain.ToolLocator{Kind: domain.LocatorRoot, Path: root, Profile: "fixture"},
		Pin:     domain.ToolPin{Kind: domain.PinDigest, Value: contracts.HaeryongSchemaPin}}
	reg, err := serviceclient.HaeryongK2Registration(tool)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Dir(reg.Endpoint.SocketPath), 0700); err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("unix", reg.Endpoint.SocketPath)
	if err != nil {
		t.Fatal(err)
	}
	const (
		document       = "10000000-0000-0000-0000-000000000001"
		version        = "10000000-0000-0000-0000-000000000002"
		versionPath    = "/api/v1/versions/" + version
		localRenderer  = "http://127.0.0.1:28561"
		remoteRenderer = cockpitTestRemote + ":24443"
	)
	pin := reg.APIPin
	describe := contracts.Describe{
		Schema: "aquarium.describe/v1", Tool: tool.ID, ToolVersion: "1", InstanceID: "library-open-fixture",
		Manifest: contracts.HaeryongManifestPath, Events: []contracts.EventSource{serviceclient.HaeryongLibraryEvents},
		Capabilities: []string{"features.renderer"}, ContentOrigins: []string{localRenderer, remoteRenderer},
		OriginBindings: json.RawMessage(fmt.Sprintf(`{"local":[%q],"upstream":[{"version_id":%q,"origin":%q}],"remote":[{"version_id":%q,"origin":%q}]}`,
			localRenderer, version, localRenderer, version, remoteRenderer)),
		API: []contracts.API{{Base: pin.Base, Digest: pin.ContractDigest, Contract: pin.ContractKind, Envelope: pin.Envelope}},
	}
	var calls, opens atomic.Int32
	upstream := &httptest.Server{Listener: listener, Config: &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/aquarium/v1/describe":
			_ = json.NewEncoder(w).Encode(describe)
		case contracts.HaeryongManifestPath:
			_, _ = w.Write(contracts.HaeryongManifestBytes())
		case versionPath:
			fmt.Fprintf(w, `{"request_id":"fixture","data":{"version_id":%q,"document_id":%q}}`, version, document)
		case versionPath + "/render-bootstrap":
			fmt.Fprintf(w, `{"request_id":"fixture","data":{"version_id":%q,"selected_page":"index.html"}}`, version)
		case versionPath + "/render-sessions":
			if r.Method != http.MethodPost {
				t.Errorf("unexpected Open method: %s", r.Method)
			}
			opens.Add(1)
			// K2 received Open, but Gul did not receive a usable result.
			w.WriteHeader(http.StatusOK)
		default:
			t.Errorf("unexpected K2 request: %s %s", r.Method, r.URL)
			http.NotFound(w, r)
		}
	})}}
	upstream.Start()
	t.Cleanup(upstream.Close)
	client, err := serviceclient.Connect(t.Context(), reg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(client.CloseIdleConnections)

	f := newAuthFixture(t, true)
	now := time.Now()
	f.boundary.now = func() time.Time { return now }
	creds, err := f.boundary.Sessions.Issue(t.Context(), "owner")
	if err != nil {
		t.Fatal(err)
	}
	policy, err := client.LibraryPolicy(cockpitTestRemote, f.boundary.LibraryReservedOrigins())
	if err != nil || policy.Key == "" || policy.Upstream == "" {
		t.Fatalf("fixture renderer policy: %+v (%v)", policy, err)
	}
	routes := router.New(func(context.Context, domain.ToolID, string, bool) (router.Target, error) {
		return router.Target{Registration: reg.Tool, Service: client,
			OpenPrincipal: func(ctx context.Context, op string, in serviceclient.Request, decode func(*serviceclient.Response) (string, error), _ func(string) error) error {
				result, err := client.Do(ctx, op, in)
				if err != nil {
					return err
				}
				defer result.Body.Close()
				_, err = decode(result)
				return err
			}}, nil
	})
	handler := f.boundary.Protect(f.boundary.LibraryRoutes(routes))
	post := func(body string, status int, dispatchedHeader string, wantOpens int32) {
		t.Helper()
		req := authenticatedPost(t.Context(), cockpitTestRemote, libraryOpenPath, body, creds)
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, WithVerifiedServe(req))
		if recorder.Code != status || recorder.Header().Get(libraryOpenDispatchedHeader) != dispatchedHeader || opens.Load() != wantOpens {
			t.Fatalf("Open status=%d headers=%v producer Opens=%d body=%q",
				recorder.Code, recorder.Header(), opens.Load(), recorder.Body)
		}
	}
	input := fmt.Sprintf(`{"document_id":%q,"version_id":%q,"page":"index.html","content_origins_key":%q}`,
		document, version, policy.Key)
	t.Run("Tailnet auth rejects before any K2 call", func(t *testing.T) {
		for _, tc := range []struct{ path, header, value, want string }{
			{libraryOpenPath, CSRFHeader, "mismatch", "false"},
			{libraryOpenPath, "Origin", "https://wrong.example", "false"},
			{LibraryPrefix + "Renew", CSRFHeader, "mismatch", ""},
		} {
			req := authenticatedPost(t.Context(), cockpitTestRemote, tc.path, input, creds)
			req.Header.Set(tc.header, tc.value)
			before := calls.Load()
			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, WithVerifiedServe(req))
			if recorder.Code != http.StatusForbidden || recorder.Header().Get(libraryOpenDispatchedHeader) != tc.want || calls.Load() != before {
				t.Fatalf("%s with bad %s: status=%d headers=%v K2 calls=%d",
					tc.path, tc.header, recorder.Code, recorder.Header(), calls.Load()-before)
			}
		}
	})
	post("[", http.StatusBadRequest, "false", 0)
	post(strings.Replace(input, policy.Key, "stale", 1), http.StatusConflict, "false", 0)
	post(input, http.StatusTooManyRequests, "false", 0)
	now = now.Add(time.Second)
	post(input, http.StatusBadGateway, "", 1)
}

func TestCockpitRoutesUseProtectAndProductBudget(t *testing.T) {
	f := newAuthFixture(t, true)
	now := time.Now()
	f.boundary.now = func() time.Time { return now }
	creds, err := f.boundary.Sessions.Issue(t.Context(), "owner")
	if err != nil {
		t.Fatal(err)
	}
	var calls int
	routes, err := NewAuthenticatedRoutes(f.boundary, FeatureHandlers{Cockpit: router.New(
		func(ctx context.Context, tool domain.ToolID, workspace string, remote bool) (router.Target, error) {
			calls++
			state := ctx.Value(authRequestKey{}).(*authRequest)
			if !remote || state.origin != cockpitTestRemote || state.ingress != remoteIngress || tool != domain.ToolSorage {
				t.Errorf("incorrect authority at router: %v %q %+v", tool, workspace, state)
			}
			return router.Target{}, errors.New("fixture stopped before tool dispatch")
		})})
	if err != nil {
		t.Fatal(err)
	}
	const input = `{"tool":"sorage","operation":"handoff.pin"}`
	for _, tc := range []struct {
		path  string
		alter func(*http.Request)
		want  int
	}{
		{cockpitInvokePath, func(r *http.Request) { r.TLS = nil }, http.StatusForbidden},
		{cockpitDownloadPath, func(r *http.Request) { r.Host = "another.test" }, http.StatusForbidden},
		{cockpitInvokePath, func(r *http.Request) { r.Header.Del("Cookie") }, http.StatusUnauthorized},
		{cockpitDownloadPath, func(r *http.Request) { r.Header.Del(CSRFHeader) }, http.StatusForbidden},
	} {
		req := authenticatedPost(t.Context(), cockpitTestRemote, tc.path, input, creds)
		tc.alter(req)
		recorder := httptest.NewRecorder()
		routes.ServeHTTP(recorder, WithVerifiedServe(req))
		if recorder.Code != tc.want || calls != 0 {
			t.Fatalf("%s got %d calls=%d", tc.path, recorder.Code, calls)
		}
	}
	req := authenticatedPost(t.Context(), cockpitTestRemote, cockpitInvokePath, input, creds)
	recorder := httptest.NewRecorder()
	routes.ServeHTTP(recorder, req)
	if recorder.Code != http.StatusForbidden || calls != 0 {
		t.Fatal("loopback source accepted as remote without verified Serve ingress")
	}
	req = authenticatedPost(t.Context(), cockpitTestRemote, cockpitInvokePath, strings.Repeat(" ", cockpitControlLimit+1), creds)
	recorder = httptest.NewRecorder()
	routes.ServeHTTP(recorder, WithVerifiedServe(req))
	if recorder.Code != http.StatusRequestEntityTooLarge || calls != 0 {
		t.Fatalf("oversized request status=%d calls=%d", recorder.Code, calls)
	}
	for _, want := range []int{http.StatusBadGateway, http.StatusTooManyRequests} {
		req = authenticatedPost(t.Context(), cockpitTestRemote, cockpitInvokePath, input, creds)
		req.Header.Set("Aquarium-Origin", "local")
		req.Header.Set(DesktopHeader, f.boundary.GrantNativeDesktop())
		recorder = httptest.NewRecorder()
		routes.ServeHTTP(recorder, WithVerifiedServe(req))
		if recorder.Code != want {
			t.Fatalf("Invoke status=%d want=%d (%s)", recorder.Code, want, recorder.Body)
		}
	}
	if calls != 1 {
		t.Fatalf("Invoke resolver calls=%d", calls)
	}
}

func TestCockpitDownloadConcurrencyAndExternalRevocation(t *testing.T) {
	f := newAuthFixture(t, true)
	creds, err := f.boundary.Sessions.Issue(t.Context(), "owner")
	if err != nil {
		t.Fatal(err)
	}
	entered := make(chan struct{}, 4)
	var calls atomic.Int32
	routes, err := NewAuthenticatedRoutes(f.boundary, FeatureHandlers{Cockpit: router.New(
		func(ctx context.Context, _ domain.ToolID, _ string, _ bool) (router.Target, error) {
			calls.Add(1)
			entered <- struct{}{}
			<-ctx.Done()
			return router.Target{}, ctx.Err()
		})})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	get := func() *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		req := authenticatedPost(ctx, f.server.URL, cockpitDownloadPath, `{"tool":"sorage","operation":"handoff.content"}`, creds)
		routes.ServeHTTP(recorder, req)
		return recorder
	}
	done := make(chan struct{}, 3)
	for range 3 {
		go func() { get(); done <- struct{}{} }()
	}
	for range 3 {
		select {
		case <-entered:
		case <-ctx.Done():
			t.Fatal("downloads did not start")
		}
	}
	if limited := get(); limited.Code != http.StatusTooManyRequests || !bytes.Contains(limited.Body.Bytes(), []byte("resource_exhausted")) {
		t.Fatalf("download concurrency status=%d body=%s", limited.Code, limited.Body)
	}
	if err := auth.NewSessions(f.store.Auth()).Revoke(t.Context(), creds.Token); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		select {
		case <-done:
		case <-ctx.Done():
			t.Fatal("download survived externally revoked session")
		}
	}
	if calls.Load() != 3 {
		t.Fatalf("unexpected download resolver calls: %d", calls.Load())
	}
}

const (
	haeryongChunkMeta   = `{"tool":"haeryong","operation":"chunk","arguments":{"params":{"id":"u1"},"query":{"kind":"file","path":"dir/a.txt"}}}`
	haeryongContextMeta = `{"tool":"haeryong","operation":"context","arguments":{"params":{"id":"c1"}}}`
)

func TestCockpitStreamInputFraming(t *testing.T) {
	for _, length := range []int64{-1, 0, 16 << 20} {
		req := httptest.NewRequest(http.MethodPost, cockpitInvokePath, strings.NewReader("stream"))
		req.Header.Set(cockpitStreamHeader, haeryongChunkMeta)
		req.ContentLength = length
		in, status := cockpitInput(httptest.NewRecorder(), req, false)
		if status != 0 || in.Stream != req.Body || (in.ContentLength == nil) != (length < 0) ||
			in.ContentLength != nil && *in.ContentLength != length {
			t.Fatalf("parsed length=%d status=%d input=%+v", length, status, in)
		}
	}
}

type haeryongProxyFixture struct {
	server   *httptest.Server
	boundary *BrowserBoundary
	creds    auth.Credentials
	calls    atomic.Int32
}

func newHaeryongProxyFixture(t *testing.T, operation http.HandlerFunc) *haeryongProxyFixture {
	t.Helper()
	if runtime.GOOS != "darwin" {
		t.Skip("verified Unix peer credentials require Darwin")
	}
	f := new(haeryongProxyFixture)
	ready := make(chan struct{})
	temp, err := os.MkdirTemp("/tmp", "gul-e20-t1-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(temp) })
	dir, err := filepath.EvalSymlinks(temp)
	if err != nil {
		t.Fatal(err)
	}
	path, err := serviceclient.HaeryongSocketPath(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	tool := domain.ToolHaeryong
	const base, kind, envelope = "/api/v1", "json-schema-2020-12", string(contracts.ProfileHaeryong)
	const manifestPath = "/aquarium/v1/operations"
	contract := []byte(`{"$schema":"https://json-schema.org/draft/2020-12/schema"}`)
	index := contracts.ManifestContract{Tool: tool, Base: base, Kind: kind}
	policies := map[string]router.Policy{
		"chunk":        {RemoteClass: "action", QueryFields: []string{"kind", "path"}, ResponseSchemas: []string{envelope}},
		"library-file": {RemoteClass: "read", QueryFields: []string{"path"}, DownloadName: "library-file", ResponseSchemas: []string{contracts.HaeryongLibrarySchema}},
		"context":      {RemoteClass: "read", DownloadName: "context.txt"},
	}
	responseHeaders := []string{"ETag", "Content-Range", "Accept-Ranges", "Last-Modified", "Repr-Digest", "Content-Digest", "Haeryong-Requested-Path", "Haeryong-Resolved-Path", "X-Other", "Authorization", "Set-Cookie", "X-Gul-*"}
	operations := []contracts.Operation{
		{ID: "chunk", Method: http.MethodPut, Path: base + "/uploads/{id}/entries", Remote: new(true), Class: "action", Body: "stream", Response: "json", Idempotency: "none",
			Shape:          &contracts.RequestShape{ContentType: "application/octet-stream"},
			RequestHeaders: []string{"Haeryong-Upload-*", "X-Other", "Authorization", "Sec-*", "X-Gul-*"}},
		{ID: "library-file", Method: http.MethodGet, Path: base + "/versions/{id}/file", Remote: new(true), Class: "read", Body: "none", Response: "stream",
			RequestHeaders: []string{"Range", "If-Range", "If-Match", "If-None-Match", "ETag", "X-Other"}},
		{ID: "events", Method: "GET", Path: serviceclient.HaeryongLibraryEvents.Path, Class: "read", Remote: new(true), Body: "none", Response: "stream", Blocking: true},
		{ID: "context", Method: http.MethodGet, Path: base + "/contexts/{id}", Remote: new(true), Class: "read", Response: "stream",
			RequestHeaders: []string{"Haeryong-Context-Binding", "If-None-Match"}},
	}
	for i := range operations {
		op := &operations[i]
		op.ResponseHeaders = responseHeaders
		binding := contracts.ContractOperation{Method: op.Method, Path: op.Path, OperationID: op.ID}
		if op.Shape != nil {
			op.Operation = op.ID
			binding.Requests = map[string]contracts.RequestMedia{op.Shape.ContentType: {Schema: json.RawMessage(`{"type":"string"}`)}}
		}
		index.Operations = append(index.Operations, binding)
	}
	precondition := http.StatusPreconditionFailed
	raw, err := json.Marshal(contracts.Manifest{Schema: "aquarium.operation-manifest/v1", Tool: tool, API: base, Operations: operations,
		Errors: []contracts.ErrorEntry{{Code: "PRECONDITION_FAILED", HTTPStatus: &precondition, Retryable: new(bool), ActionClass: contracts.ActionRefresh}}})
	if err != nil {
		t.Fatal(err)
	}
	pin := contracts.APIPin{Tool: tool, Base: base, ContractKind: kind, Envelope: envelope,
		ContractDigest: contracts.RawDigest(contract), ManifestDigest: contracts.RawDigest(raw)}
	desc := contracts.Describe{Schema: "aquarium.describe/v1", Tool: tool, ToolVersion: "1.0.0", Manifest: manifestPath, InstanceID: "fixture", Events: []contracts.EventSource{serviceclient.HaeryongLibraryEvents},
		API: []contracts.API{{Base: pin.Base, Digest: pin.ContractDigest, Contract: pin.ContractKind, Envelope: pin.Envelope}}}
	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	upstream := &httptest.Server{Listener: listener, Config: &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/aquarium/v1/describe":
			_ = json.NewEncoder(w).Encode(desc)
		case manifestPath:
			_, _ = w.Write(raw)
		default:
			select {
			case <-ready:
			case <-r.Context().Done():
				return
			}
			f.calls.Add(1)
			for _, name := range []string{"Authorization", "Cookie", "Origin", "Sec-Fetch-Site", "X-Other",
				"X-Gul-Request", "X-Gul-Csrf", "Haeryong-Upload-Unknown", cockpitStreamHeader} {
				if r.Header.Get(name) != "" {
					t.Errorf("browser header reached upstream: %s", name)
				}
			}
			if r.Header.Get("Aquarium-Principal-Ref") != f.creds.Session.PrincipalRef ||
				r.Header.Get("Aquarium-Actor") != "user" || r.Header.Get("Aquarium-Request-Id") == "" {
				t.Error("missing trusted I2 context")
			}
			origin, scope := f.server.URL, "local"
			if r.Header.Get("Aquarium-Origin") == "remote" {
				origin, scope = cockpitTestRemote, "remote"
			}
			if r.Header.Get("Aquarium-Origin") != scope || r.Header.Get("Aquarium-Shell-Origin") != origin {
				t.Error("invalid I2 ingress")
			}
			operation(w, r)
		}
	})}}
	upstream.Start()
	t.Cleanup(upstream.Close)
	indexPin, err := serviceclient.ManifestContractDigest(pin.ContractDigest, index)
	if err != nil {
		t.Fatal(err)
	}
	reg := domain.ToolRegistration{ID: tool, Enabled: true, Remote: true,
		Locator: domain.ToolLocator{Kind: domain.LocatorRoot, Path: dir, Profile: "test-profile"},
		Pin:     domain.ToolPin{Kind: domain.PinDigest, Value: pin.ContractDigest}}
	connectCtx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	client, err := serviceclient.Connect(connectCtx, serviceclient.Registration{Tool: reg,
		Endpoint: serviceclient.Endpoint{Transport: serviceclient.UDS, SocketPath: path}, APIPin: pin,
		ContractFiles: contracts.ContractFiles{Format: contracts.ContractSingle, Entrypoint: "api.json",
			Files: []contracts.ContractFile{{Path: "api.json", Bytes: contract}}},
		ManifestContract: index, ManifestContractPin: indexPin})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(client.CloseIdleConnections)
	store, err := storage.Open(t.Context(), filepath.Join(dir, "gul.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	accounts, subject := cockpitFixtureAccount(t, store)
	f.server = httptest.NewUnstartedServer(nil)
	origin := "https://" + f.server.Listener.Addr().String()
	f.boundary, err = NewBrowserBoundary(accounts, auth.NewSessions(store.Auth()), origin, cockpitTestRemote)
	if err != nil {
		t.Fatal(err)
	}
	// Give serial fixture operations separate rate-limit windows.
	var ticks atomic.Int64
	start := time.Now()
	f.boundary.now = func() time.Time { return start.Add(time.Duration(ticks.Add(1)) * time.Second) }
	f.creds, err = f.boundary.Sessions.Issue(t.Context(), subject)
	if err != nil {
		t.Fatal(err)
	}
	target := router.Target{Registration: reg, Service: client, Policies: policies}
	routes, err := NewAuthenticatedRoutes(f.boundary, FeatureHandlers{Cockpit: router.New(
		func(context.Context, domain.ToolID, string, bool) (router.Target, error) { return target, nil })})
	if err != nil {
		t.Fatal(err)
	}
	f.server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Gul-Fixture-Ingress") == "verified" {
			r = WithVerifiedServe(r)
		}
		routes.ServeHTTP(w, r)
	})
	f.server.StartTLS()
	t.Cleanup(f.server.Close)
	close(ready)
	return f
}

func (f *haeryongProxyFixture) request(t *testing.T, ctx context.Context, route, metadata string, body io.Reader) *http.Request {
	t.Helper()
	if route == cockpitDownloadPath {
		body = strings.NewReader(metadata)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, f.server.URL+route, body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Origin", f.server.URL)
	req.Header.Set(BrowserHeader, "1")
	browserFetchMetadata(req.Header)
	req.Header.Set(CSRFHeader, f.creds.CSRF)
	req.AddCookie(&http.Cookie{Name: SessionCookie, Value: f.creds.Token})
	req.Header.Set("Aquarium-Principal-Ref", "forged")
	req.Header.Set("Authorization", "browser-credential")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	req.Header.Set("X-Other", "unreviewed")
	if route == cockpitInvokePath {
		req.Header.Set(cockpitStreamHeader, metadata)
		req.Header.Set("Content-Type", "application/octet-stream")
	} else {
		req.Header.Set("Content-Type", "application/json")
	}
	return req
}

func haeryongFileMeta(path string) string {
	return fmt.Sprintf(`{"tool":"haeryong","operation":"library-file","arguments":{"params":{"id":%q},"query":{"path":%q}}}`, fileFixtureVersion, path)
}

const fileFixtureVersion = "10000000-0000-0000-0000-000000000001"

func admitFixtureTailnet(req *http.Request) {
	req.Host = strings.TrimPrefix(cockpitTestRemote, "https://")
	req.Header.Set("Origin", cockpitTestRemote)
	req.Header.Set("X-Gul-Fixture-Ingress", "verified")
}

func setHaeryongChunk(req *http.Request, digest [32]byte) {
	req.Header.Set("Haeryong-Upload-Offset", "0")
	req.Header.Set("Haeryong-Upload-Chunk-SHA256", fmt.Sprintf("%x", digest))
	req.Header.Set("Haeryong-Upload-Final", "true")
	req.Header.Set("Haeryong-Upload-Unknown", "unreviewed")
}

func TestHaeryongProxyStreamingBackpressure(t *testing.T) {
	payload := strings.Repeat("0123456789abcdef", 1<<20)
	digest := sha256.Sum256([]byte(payload))
	for _, tc := range []struct {
		name, route, metadata string
		fixed                 bool
	}{
		{"file chunk", cockpitInvokePath, haeryongChunkMeta, true},
		{"file download", cockpitDownloadPath, haeryongFileMeta("dir/a.txt"), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
			defer cancel()
			first := make(chan struct{})
			producer := make(chan error, 1)
			release := make(chan struct{})
			resume := sync.OnceFunc(func() { close(release) })
			defer resume()
			upload := tc.route == cockpitInvokePath
			f := newHaeryongProxyFixture(t, func(w http.ResponseWriter, r *http.Request) {
				if upload {
					wantLength := int64(-1)
					if tc.fixed {
						wantLength = int64(len(payload))
						if r.URL.Path != "/api/v1/uploads/u1/entries" || r.URL.Query().Get("path") != "dir/a.txt" ||
							r.URL.Query().Get("kind") != "file" || r.Header.Get("Haeryong-Upload-Length") != strconv.Itoa(len(payload)) ||
							r.Header.Get("Haeryong-Upload-Offset") != "0" || r.Header.Get("Haeryong-Upload-Final") != "true" ||
							r.Header.Get("Haeryong-Upload-Chunk-SHA256") != fmt.Sprintf("%x", digest) {
							t.Error("incorrect chunk arguments")
						}
					}
					if r.ContentLength != wantLength || slices.Contains(r.TransferEncoding, "chunked") == tc.fixed {
						t.Errorf("upload length=%d encoding=%v", r.ContentLength, r.TransferEncoding)
					}
					hash := sha256.New()
					if _, err := io.CopyN(hash, r.Body, 1); err != nil {
						t.Errorf("could not read first upstream byte: %v", err)
						return
					}
					close(first)
					select {
					case <-release:
					case <-ctx.Done():
						return
					}
					n, err := io.Copy(hash, r.Body)
					if err != nil || n+1 != int64(len(payload)) || !bytes.Equal(hash.Sum(nil), digest[:]) {
						t.Errorf("upload n=%d err=%v digest=%x", n+1, err, hash.Sum(nil))
					}
					_, _ = io.WriteString(w, `{"request_id":"fixture","data":{"done":true}}`)
					return
				}
				if tc.fixed && (r.URL.Path != "/api/v1/versions/"+fileFixtureVersion+"/file" || r.URL.Query().Get("path") != "dir/a.txt") ||
					!tc.fixed && r.URL.Path != "/api/v1/contexts/c1" {
					t.Error("incorrect download arguments")
				}
				w.Header().Set("Content-Type", "application/octet-stream")
				if tc.fixed {
					w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
				}
				_, err := io.WriteString(w, payload[:1])
				if err == nil {
					err = http.NewResponseController(w).Flush()
				}
				if err == nil {
					_, err = io.Copy(w, strings.NewReader(payload[1:]))
				}
				producer <- err
			})
			type reply struct {
				resp *http.Response
				err  error
			}
			replies := make(chan reply, 1)
			var body *io.PipeWriter
			var reader io.Reader
			if upload {
				pipe, writer := io.Pipe()
				reader, body = pipe, writer
				defer pipe.Close()
				defer body.Close()
			}
			req := f.request(t, ctx, tc.route, tc.metadata, reader)
			if !upload && tc.fixed {
				admitFixtureTailnet(req)
			}
			if upload && tc.fixed {
				req.ContentLength = int64(len(payload))
				setHaeryongChunk(req, digest)
				req.Header.Set("Haeryong-Upload-Length", strconv.Itoa(len(payload)))
			} else if upload {
				req.Header.Set("Content-Type", "text/plain")
			}
			go func() {
				response, err := f.server.Client().Do(req)
				replies <- reply{response, err}
			}()
			if upload {
				go func() {
					_, err := io.Copy(body, strings.NewReader(payload))
					_ = body.CloseWithError(err)
					producer <- err
				}()
				select {
				case <-first:
				case prematurely := <-replies:
					if prematurely.resp != nil {
						defer prematurely.resp.Body.Close()
					}
					t.Fatalf("response before upstream upload bytes: %+v", prematurely)
				case <-ctx.Done():
					t.Fatal("upstream did not receive first byte before upload EOF")
				}
				requireHaeryongProducerBlocked(t, producer)
				resume()
			}
			got := <-replies
			if got.err != nil {
				t.Fatal(got.err)
			}
			defer got.resp.Body.Close()
			if got.resp.StatusCode != http.StatusOK {
				raw, _ := io.ReadAll(got.resp.Body)
				t.Fatalf("status=%d body=%s", got.resp.StatusCode, raw)
			}
			if upload {
				if raw, err := io.ReadAll(got.resp.Body); err != nil || !bytes.Contains(raw, []byte(`"done":true`)) {
					t.Fatalf("upload receipt=%s err=%v", raw, err)
				}
			} else {
				firstByte := make([]byte, 1)
				if _, err := io.ReadFull(got.resp.Body, firstByte); err != nil || firstByte[0] != payload[0] {
					t.Fatalf("first download byte=%v err=%v", firstByte, err)
				}
				requireHaeryongProducerBlocked(t, producer)
				hash := sha256.New()
				_, _ = hash.Write(firstByte)
				n, err := io.Copy(hash, got.resp.Body)
				if err != nil || n+1 != int64(len(payload)) || !bytes.Equal(hash.Sum(nil), digest[:]) {
					t.Fatalf("download n=%d err=%v digest=%x", n+1, err, hash.Sum(nil))
				}
				if tc.fixed && got.resp.ContentLength != int64(len(payload)) || !tc.fixed && got.resp.ContentLength != -1 {
					t.Errorf("download length=%d", got.resp.ContentLength)
				}
			}
			select {
			case err := <-producer:
				if err != nil {
					t.Fatal(err)
				}
			case <-ctx.Done():
				t.Fatal("producer did not finish after receiver resumed")
			}
		})
	}
}

func requireHaeryongProducerBlocked(t *testing.T, producer <-chan error) {
	t.Helper()
	select {
	case err := <-producer:
		t.Fatalf("producer returned before the receiver resumed: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
}

func TestHaeryongProxyEarlyUploadTermination(t *testing.T) {
	var received atomic.Int32
	f := newHaeryongProxyFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Body == http.NoBody {
			if r.ContentLength != 0 || len(r.TransferEncoding) != 0 || r.Header.Get("Haeryong-Upload-Final") != "true" {
				t.Error("incorrect framing or headers for an empty final chunk")
			}
			_, _ = io.WriteString(w, `{"request_id":"fixture","data":{"done":true}}`)
			return
		}
		if _, err := io.CopyN(io.Discard, r.Body, 1); err != nil {
			t.Errorf("upstream did not receive the first browser byte: %v", err)
			return
		}
		received.Add(1)
		switch r.URL.Query().Get("path") {
		case "disconnect":
			conn, _, err := http.NewResponseController(w).Hijack()
			if err != nil {
				t.Error(err)
				return
			}
			_ = conn.Close()
		case "empty redirect":
			w.Header().Set("Connection", "close")
			w.Header().Set("Content-Length", "0")
			w.Header().Set("Location", "/api/v1/redirect-sink")
			w.WriteHeader(http.StatusTemporaryRedirect)
		default:
			w.Header().Set("Connection", "close")
			_, _ = io.WriteString(w, `{"request_id":"fixture","data":{"done":true}}`)
		}
	})
	for _, tc := range []struct {
		path, receipt string
		status        int
	}{
		{"final response", `"done":true`, http.StatusOK},
		{"empty redirect", `"code":"tool_redirect"`, http.StatusBadGateway},
		{"disconnect", `"code":"unavailable"`, http.StatusBadGateway},
	} {
		t.Run(tc.path, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
			defer cancel()
			before := received.Load()
			reader, writer := io.Pipe()
			defer reader.Close()
			defer writer.Close()
			first := make(chan error, 1)
			go func() {
				_, err := io.WriteString(writer, "x")
				first <- err
				// The browser leaves the writer open until after the final reply.
			}()
			meta := strings.Replace(haeryongChunkMeta, "dir/a.txt", tc.path, 1)
			req := f.request(t, ctx, cockpitInvokePath, meta, reader)
			setHaeryongChunk(req, sha256.Sum256([]byte("x")))
			resp, err := f.server.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			body, err := io.ReadAll(resp.Body)
			if err != nil || resp.StatusCode != tc.status || !strings.Contains(string(body), tc.receipt) ||
				ctx.Err() != nil || received.Load() != before+1 || resp.Header.Get("Location") != "" {
				t.Fatalf("early response status=%d body=%s err=%v", resp.StatusCode, body, err)
			}
			if err := <-first; err != nil {
				t.Fatal(err)
			}
		})
	}
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	req := f.request(t, ctx, cockpitInvokePath, haeryongChunkMeta, http.NoBody)
	setHaeryongChunk(req, sha256.Sum256(nil))
	resp, err := f.server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if _, err := io.Copy(io.Discard, resp.Body); err != nil {
		t.Fatal(err)
	}
	f.boundary.mu.Lock()
	active := f.boundary.streamCount
	f.boundary.mu.Unlock()
	if active != 0 || resp.StatusCode != http.StatusOK || f.calls.Load() != 4 {
		t.Fatalf("remaining streams=%d, status=%d, operation calls=%d", active, resp.StatusCode, f.calls.Load())
	}
}

func TestHaeryongProxyDownloadHeadersAndStatus(t *testing.T) {
	const (
		file = "whole file"
		tag  = `"sha256-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"`
	)
	f := newHaeryongProxyFixture(t, func(w http.ResponseWriter, r *http.Request) {
		for name, value := range map[string]string{
			"Authorization": "tool-credential", "Set-Cookie": "tool=secret", "X-Gul-Secret": "secret", "X-Other": "unreviewed",
			"ETag": tag, "Last-Modified": "Thu, 01 Jan 2026 00:00:00 GMT", "Accept-Ranges": "bytes",
			"Haeryong-Requested-Path": "/Volumes/PRIVATE_K2", "Haeryong-Resolved-Path": "/Users/PRIVATE_K2", "Content-Disposition": "inline", "Trailer": "X-Other-Trailer",
			"Repr-Digest": "sha-256=:dGVzdA==:", "Content-Digest": "sha-256=:dGVzdA==:",
		} {
			w.Header().Set(name, value)
		}
		defer w.Header().Set("X-Other-Trailer", "unreviewed")
		if r.URL.Path == "/api/v1/redirect-sink" {
			t.Error("redirect target was reached")
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		switch path := r.URL.Query().Get("path"); path {
		case "encoded validator", "arbitrary validator":
			bad := `"%2FUsers%2FPRIVATE_K2%2Ffile.txt"`
			if path == "arbitrary validator" {
				bad = `"rev1"`
			}
			w.Header().Set("ETag", bad)
			_, _ = io.WriteString(w, file)
		case "directory", "symlink":
			w.Header().Set("Content-Type", "Application/JSON; charset=utf-8")
			_, _ = fmt.Fprintf(w, `{"request_id":"fixture","data":{"kind":%q,"path":"dir/a.txt","link_target":"/Users/PRIVATE_K2","private":"secret"}}`, path)
		case "bad metadata":
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"schema":"wrong","data":{"name":"a.txt"}}`)
		case "large metadata":
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"data":{"name":"`+strings.Repeat("a", serviceclient.MaxControlBytes)+`"}}`)
		case "encoded":
			w.Header().Set("Content-Encoding", "gzip")
			_, _ = io.WriteString(w, file)
		case "redirect":
			w.Header().Set("Location", "/api/v1/redirect-sink")
			w.WriteHeader(http.StatusFound)
		case "malformed partial":
			w.Header().Set("Content-Range", "bytes 2-1/10")
			w.WriteHeader(http.StatusPartialContent)
		case "stale validator", "weak validator", "missing validator":
			switch path {
			case "stale validator":
				w.Header().Set("ETag", `"different"`)
			case "weak validator":
				w.Header().Set("ETag", "W/"+tag)
			case "missing validator":
				w.Header().Del("ETag")
			}
			w.Header().Set("Content-Range", "bytes 0-4/10")
			w.Header().Set("Content-Length", "5")
			w.WriteHeader(http.StatusPartialContent)
			_, _ = io.WriteString(w, file[:5])
		default:
			if r.Header.Get("ETag") != "" {
				t.Error("Connection-nominated ETag reached upstream")
			}
			if value := r.Header.Get("If-Match"); value != "" {
				if value != `"wrong-revision"` {
					t.Errorf("wrong If-Match forwarded: %q", value)
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusPreconditionFailed)
				_, _ = io.WriteString(w, `{"request_id":"fixture","error":{"code":"PRECONDITION_FAILED","retryable":false,"message":"PRIVATE_K2","details":{"path":"/Users/PRIVATE_K2"}}}`)
				return
			}
			if value := r.Header.Get("If-None-Match"); value != "" {
				if value != tag {
					t.Errorf("wrong If-None-Match forwarded: %q", value)
				}
				w.WriteHeader(http.StatusNotModified)
				return
			}
			switch r.Header.Get("Range") {
			case "bytes=0-4":
				if r.Header.Get("If-Range") == tag {
					w.Header().Set("Connection", "close, Last-Modified")
					w.Header().Set("Content-Range", "bytes 0-4/10")
					w.Header().Set("Content-Length", "5")
					w.WriteHeader(http.StatusPartialContent)
					_, _ = io.WriteString(w, file[:5])
					return
				}
				if r.Header.Get("If-Range") != "W/"+tag {
					t.Error("weak If-Range validator was not forwarded")
				}
			case "bytes=20-":
				w.Header().Set("Content-Range", "bytes */10")
				w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
				return
			}
			_, _ = io.WriteString(w, file)
		}
	})
	for _, tc := range []struct {
		name                     string
		meta                     string
		byteRange, ifRange       string
		ifMatch, ifNoneMatch     string
		attachment               bool
		status                   int
		body, contentRange, etag string
	}{
		{name: "strong range", meta: haeryongFileMeta("dir/a.txt"), byteRange: "bytes=0-4", ifRange: tag, attachment: true,
			status: 206, body: "whole", contentRange: "bytes 0-4/10", etag: tag},
		{name: "weak range", meta: haeryongFileMeta("dir/a.txt"), byteRange: "bytes=0-4", ifRange: "W/" + tag, attachment: true,
			status: 200, body: file, etag: tag},
		{name: "bodyless not modified", meta: haeryongFileMeta("dir/a.txt"), ifNoneMatch: tag, status: 304, etag: tag},
		{name: "sanitized precondition failure", meta: haeryongFileMeta("dir/a.txt"), ifMatch: `"wrong-revision"`, status: 412,
			body: `"code":"PRECONDITION_FAILED"`},
		{name: "percent-encoded path in ETag", meta: haeryongFileMeta("encoded validator"), status: 200, body: file, attachment: true},
		{name: "arbitrary ETag", meta: haeryongFileMeta("arbitrary validator"), status: 200, body: file, attachment: true},
		{name: "unsatisfied", meta: haeryongFileMeta("dir/a.txt"), byteRange: "bytes=20-", status: 416,
			body: `"code":"range_not_satisfiable"`, contentRange: "bytes */10"},
		{name: "directory JSON", meta: haeryongFileMeta("directory"), status: 200, body: `"kind":"directory"`, etag: tag},
		{name: "symlink JSON", meta: haeryongFileMeta("symlink"), status: 200, body: `"kind":"symlink"`, etag: tag},
		{name: "metadata wrong schema", meta: haeryongFileMeta("bad metadata"), status: 502, body: `"code":"invalid_tool_response"`},
		{name: "metadata too large", meta: haeryongFileMeta("large metadata"), status: 502, body: `"code":"invalid_tool_response"`},
		{name: "encoded stream", meta: haeryongFileMeta("encoded"), status: 502, body: `"code":"invalid_tool_response"`},
		{name: "invalid partial", meta: haeryongFileMeta("malformed partial"), status: 502, body: `"code":"invalid_tool_response"`},
		{name: "stale partial ETag", meta: haeryongFileMeta("stale validator"), byteRange: "bytes=0-4", ifRange: tag, status: 502, body: `"code":"invalid_tool_response"`},
		{name: "weak partial ETag", meta: haeryongFileMeta("weak validator"), byteRange: "bytes=0-4", ifRange: tag, status: 502, body: `"code":"invalid_tool_response"`},
		{name: "missing partial ETag", meta: haeryongFileMeta("missing validator"), byteRange: "bytes=0-4", ifRange: tag, status: 502, body: `"code":"invalid_tool_response"`},
		{name: "redirect", meta: haeryongFileMeta("redirect"), status: 502, body: `"code":"tool_redirect"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			req := f.request(t, ctx, cockpitDownloadPath, tc.meta, nil)
			req.Header.Set("Connection", "ETag")
			req.Header.Set("ETag", tag)
			if tc.byteRange != "" {
				req.Header.Set("Range", tc.byteRange)
			}
			if tc.ifRange != "" {
				req.Header.Set("If-Range", tc.ifRange)
			}
			if tc.ifMatch != "" {
				req.Header.Set("If-Match", tc.ifMatch)
			}
			if tc.ifNoneMatch != "" {
				req.Header.Set("If-None-Match", tc.ifNoneMatch)
			}
			admitFixtureTailnet(req)
			before := f.calls.Load()
			resp, err := f.server.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			raw, err := io.ReadAll(resp.Body)
			if err != nil || resp.StatusCode != tc.status || !bytes.Contains(raw, []byte(tc.body)) || f.calls.Load() != before+1 {
				t.Fatalf("status=%d body=%q err=%v calls=%d", resp.StatusCode, raw, err, f.calls.Load()-before)
			}
			if resp.Header.Get("ETag") != tc.etag || resp.Header.Get("Content-Range") != tc.contentRange {
				t.Errorf("validator or range headers=%v", resp.Header)
			}
			for _, name := range []string{"Authorization", "Set-Cookie", "X-Gul-Secret", "X-Other", "X-Other-Trailer", "Location", "Haeryong-Requested-Path", "Haeryong-Resolved-Path", "Repr-Digest", "Content-Digest"} {
				if resp.Header.Get(name) != "" || resp.Trailer.Get(name) != "" {
					t.Errorf("upstream field reached browser: %s", name)
				}
			}
			if tc.status == 206 && resp.Header.Get("Last-Modified") != "" {
				t.Error("Connection-nominated Last-Modified reached browser")
			}
			if tc.attachment {
				if string(raw) != tc.body || resp.Header.Get("Content-Type") != "application/octet-stream" ||
					!strings.HasPrefix(resp.Header.Get("Content-Disposition"), "attachment; filename=") ||
					strings.Contains(resp.Header.Get("Content-Disposition"), "../") ||
					resp.Header.Get("X-Content-Type-Options") != "nosniff" || resp.Header.Get("Cache-Control") != "no-store" ||
					resp.Header.Get("Content-Security-Policy") != "default-src 'none'; sandbox; frame-ancestors 'none'" {
					t.Errorf("attachment headers=%v body=%q", resp.Header, raw)
				}
			} else if tc.status == 304 {
				if len(raw) != 0 || resp.Header.Get("Content-Disposition") != "" {
					t.Errorf("304 carried attachment headers or body: %v %q", resp.Header, raw)
				}
			} else if resp.Header.Get("Content-Type") != "application/json" ||
				resp.Header.Get("Content-Disposition") != "" || bytes.Contains(raw, []byte("private")) || bytes.Contains(raw, []byte("secret")) || bytes.Contains(raw, []byte("PRIVATE_K2")) {
				t.Errorf("unsafe control response headers=%v body=%q", resp.Header, raw)
			}
		})
	}
	for _, tc := range []struct {
		name, meta string
		edit       func(*http.Request)
		status     int
	}{
		{"missing path", `{"tool":"haeryong","operation":"library-file","arguments":{"params":{"id":"v1"}}}`, admitFixtureTailnet, 400},
		{"local file", haeryongFileMeta("dir/a.txt"), func(*http.Request) {}, 403},
		{"generic context closed", haeryongContextMeta, func(*http.Request) {}, 403},
		{"bad CSRF", haeryongContextMeta, func(r *http.Request) { r.Header.Set(CSRFHeader, "invalid") }, 403},
		{"unverified remote", haeryongContextMeta, func(r *http.Request) {
			r.Host = strings.TrimPrefix(cockpitTestRemote, "https://")
			r.Header.Set("Origin", cockpitTestRemote)
		}, 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			req := f.request(t, ctx, cockpitDownloadPath, tc.meta, nil)
			tc.edit(req)
			before := f.calls.Load()
			resp, err := f.server.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != tc.status || f.calls.Load() != before {
				t.Fatalf("status=%d operation calls=%d", resp.StatusCode, f.calls.Load()-before)
			}
		})
	}
}

func TestLibraryDownloadUsesObserverReadBudget(t *testing.T) {
	started := make(chan struct{}, 4)
	releaseDownloads := make(chan struct{})
	finishDownloads := sync.OnceFunc(func() { close(releaseDownloads) })
	defer finishDownloads()
	f := newHaeryongProxyFixture(t, func(w http.ResponseWriter, r *http.Request) {
		started <- struct{}{}
		select {
		case <-releaseDownloads:
		case <-r.Context().Done():
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = io.WriteString(w, "ok")
	})

	boundCtx, unbind, err := f.boundary.Sessions.Bind(t.Context(), f.creds.Token, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(unbind)
	streamCtx := context.WithValue(boundCtx, authRequestKey{}, &authRequest{owner: f.boundary, token: f.creds.Token})
	for range 3 {
		release, err := f.boundary.reserveStream(streamCtx)
		if err != nil {
			t.Fatal(err)
		}
		defer release()
	}

	type result struct {
		status int
		body   string
		err    error
	}
	startDownload := func() <-chan result {
		ch := make(chan result, 1)
		go func() {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			req := f.request(t, ctx, cockpitDownloadPath, haeryongFileMeta("dir/a.txt"), nil)
			admitFixtureTailnet(req)
			resp, err := f.server.Client().Do(req)
			if err != nil {
				ch <- result{err: err}
				return
			}
			defer resp.Body.Close()
			raw, readErr := io.ReadAll(resp.Body)
			if readErr != nil {
				ch <- result{err: readErr}
				return
			}
			ch <- result{status: resp.StatusCode, body: string(raw)}
		}()
		return ch
	}

	first := startDownload()
	second := startDownload()
	for range 2 {
		select {
		case <-started:
		case <-time.After(5 * time.Second):
			t.Fatal("library download did not bypass saturated stream slots")
		}
	}

	third := <-startDownload()
	if third.err != nil || third.status != http.StatusTooManyRequests {
		t.Fatalf("expected 429 on 3rd concurrent library download, got %+v", third)
	}

	finishDownloads()
	for _, ch := range []<-chan result{first, second} {
		got := <-ch
		if got.err != nil || got.status != http.StatusOK || got.body != "ok" {
			t.Fatalf("in-flight library download failed: %+v", got)
		}
	}
	if got := <-startDownload(); got.err != nil || got.status != http.StatusOK || got.body != "ok" {
		t.Fatalf("subsequent library download after release failed: %+v", got)
	}
}
