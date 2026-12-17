package serviceclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/domain"
)

const (
	manifestPath = "/aquarium/v1/operations"
	apiBase      = "/api/v1"
	validToken   = "fixture-issued-client"
)

type serviceFixture struct {
	reg      Registration
	describe contracts.Describe
	manifest []byte
	observe  func(http.ResponseWriter, *http.Request)
	requests atomic.Int32
}

func fixture(t *testing.T, tool domain.ToolID, operations []contracts.Operation, events ...contracts.EventSource) *serviceFixture {
	t.Helper()
	if operations == nil {
		operations = []contracts.Operation{}
	}
	paths := map[string]map[string]any{}
	var index []contracts.ContractOperation
	for _, op := range operations {
		if paths[op.Path] == nil {
			paths[op.Path] = map[string]any{}
		}
		paths[op.Path][strings.ToLower(op.Method)] = map[string]any{"operationId": op.ID}
		index = append(index, contracts.ContractOperation{Method: op.Method, Path: op.Path, OperationID: op.ID})
	}
	contract := jsonBytes(t, map[string]any{"openapi": "3.1.0", "paths": paths})
	manifest := jsonBytes(t, contracts.Manifest{
		Schema: "aquarium.operation-manifest/v1", Tool: tool, API: apiBase, Operations: operations,
	})
	pin := contracts.APIPin{
		Tool: tool, Base: apiBase, ContractKind: "openapi-3.1", Envelope: "native",
		ContractDigest: contracts.RawDigest(contract), ManifestDigest: contracts.RawDigest(manifest),
	}
	f := &serviceFixture{
		reg: Registration{
			Tool: domain.ToolRegistration{
				ID: tool, Enabled: true, Locator: domain.ToolLocator{Kind: domain.LocatorRoot, Path: t.TempDir()},
				Pin: domain.ToolPin{Kind: domain.PinDigest, Value: pin.ContractDigest},
			},
			APIPin: pin,
			ContractFiles: contracts.ContractFiles{
				Format: contracts.ContractSingle, Entrypoint: "api.json",
				Files: []contracts.ContractFile{{Path: "api.json", Bytes: contract}},
			},
			ManifestContract: contracts.ManifestContract{Tool: tool, Base: apiBase, Kind: pin.ContractKind, Operations: index},
		},
		describe: contracts.Describe{
			Schema: "aquarium.describe/v1", Tool: tool, ToolVersion: "v1.0.0",
			PeerCheck: "path-permissions", Manifest: manifestPath, Events: events,
			API: []contracts.API{{Base: apiBase, Contract: pin.ContractKind, Digest: pin.ContractDigest, Envelope: pin.Envelope}},
		},
		manifest: manifest,
	}
	indexPin, err := ManifestContractDigest(pin.ContractDigest, f.reg.ManifestContract)
	if err != nil {
		t.Fatal(err)
	}
	f.reg.ManifestContractPin = indexPin
	if tool == domain.ToolHaeryong {
		f.reg.Tool.Locator.Profile = "library"
	}
	if tool == domain.ToolHaepari {
		f.reg.Tool.Pin = domain.ToolPin{Kind: domain.PinProtocolRange, Min: "2", Max: "10", InstallationID: "install-a"}
		f.describe.InstanceID = "install-a"
		f.reg.ObserveProtocol = func(_ []byte, h http.Header) string { return h.Get("X-Fixture-Protocol-Version") }
	}
	return f
}

func jsonBytes(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func operation(id, method, route, class string) contracts.Operation {
	remote := false
	op := contracts.Operation{ID: id, Method: method, Path: route, Class: class, Remote: &remote}
	if class != "read" {
		op.Idempotency = "none"
	}
	if class == "read_with_effect" {
		op.Effects = []string{"read-receipt"}
	}
	return op
}

func (f *serviceFixture) handler(other http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		f.requests.Add(1)
		if f.observe != nil {
			f.observe(w, r)
		}
		switch r.URL.Path {
		case describePath:
			_ = json.NewEncoder(w).Encode(f.describe)
		case manifestPath:
			_, _ = w.Write(f.manifest)
		default:
			if other == nil {
				http.NotFound(w, r)
			} else {
				other(w, r)
			}
		}
	}
}

func loopbackFixture(t *testing.T, f *serviceFixture, other http.HandlerFunc) *CredentialBinding {
	t.Helper()
	server := httptest.NewServer(f.handler(other))
	t.Cleanup(server.Close)
	path := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(path, []byte(validToken+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	binding := &CredentialBinding{
		Tool: f.reg.Tool.ID, Origin: server.URL, Kind: DedicatedClient, Path: path,
		DescribePath: describePath, AllowedManifestPaths: []string{manifestPath},
		VerifyToken: func(token []byte) bool { return string(token) == validToken },
	}
	f.reg.Endpoint = Endpoint{Transport: LoopbackCredential, Origin: server.URL, Credential: binding}
	return binding
}

func testContext(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func connectFixture(t *testing.T, f *serviceFixture) *Client {
	t.Helper()
	c, err := Connect(testContext(t), f.reg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.CloseIdleConnections)
	return c
}

func TestLoopbackDiscoveryHeadersAndRedirect(t *testing.T) {
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:1")
	t.Setenv("NO_PROXY", "")
	op := operation("download", "GET", "/content/{id}", "read")
	op.RequestHeaders = []string{"range", "X-Nominated", "X-Tool-*", "Authorization"}
	op.ResponseHeaders = []string{"ETag", "X-Nominated", "Content-Type"}
	f := fixture(t, domain.ToolSorage, []contracts.Operation{op})
	f.describe.RequiredHeaders = []string{"x-tool-protocol"}
	f.reg.BootstrapHeaders = http.Header{"x-tool-bootstrap": {"bootstrap-secret"}}
	f.reg.ProtocolHeaders = http.Header{"x-tool-protocol": {"protocol-v1"}}
	f.observe = func(_ http.ResponseWriter, r *http.Request) {
		if r.Proto != "HTTP/1.1" || r.Header.Get("Authorization") != "Bearer "+validToken ||
			r.Header.Get("Accept-Encoding") != "" {
			t.Errorf("invalid protocol, credential or compression on %s", r.URL.Path)
		}
		if r.URL.Path == describePath {
			if r.Header.Get("X-Tool-Bootstrap") != "bootstrap-secret" {
				t.Error("missing bootstrap header")
			}
		} else if r.Header.Get("X-Tool-Protocol") != "protocol-v1" || r.Header.Get("X-Tool-Bootstrap") != "" {
			t.Errorf("wrong required headers on %s", r.URL.Path)
		}
	}
	b := loopbackFixture(t, f, func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Host, "127.0.0.1:") ||
			r.URL.EscapedPath() != "/api/v1/content/a%2Fb%3F%23%25" {
			t.Errorf("request target = %s %s", r.Host, r.URL.EscapedPath())
		}
		if r.Header.Get("Range") != "bytes=0-4" || r.Header.Get("X-Tool-Item") != "1" ||
			r.Header.Get("X-Trusted") != "trusted" || r.Header.Get("X-Ignored") != "" ||
			r.Header.Get("X-Nominated") != "" {
			t.Errorf("incorrect request allowlist on %s", r.URL.Path)
		}
		if r.URL.Query().Has("redirect") {
			w.Header().Set("Location", "/somewhere-else")
			w.WriteHeader(http.StatusTemporaryRedirect)
			return
		}
		w.Header().Set("ETag", "revision")
		w.Header().Set("Connection", "x-nominated")
		w.Header().Set("X-Nominated", "hidden")
		w.Header().Set("X-Ignored", "hidden")
		_, _ = io.WriteString(w, "hello")
	})
	b.AllowedOperationIDs = []string{op.ID}
	b.AllowedOperationClasses = []string{op.Class}
	health, err := CheckHealth(testContext(t), f.reg)
	if err != nil || health != domain.ToolCompatible || f.requests.Load() != 2 {
		t.Fatalf("health=%s requests=%d err=%v", health, f.requests.Load(), err)
	}
	c := connectFixture(t, f)
	input := Request{
		Params: map[string]string{"id": "a/b?#%"},
		Header: http.Header{
			"rAnGe": {"bytes=0-4"}, "x-TOOL-item": {"1"}, "x-ignored": {"hidden"},
			"x-nominated": {"hidden"}, "cOnNeCtIoN": {"X-Nominated, X-Trusted"},
			"authorization": {"invalid"}, "host": {"elsewhere"},
		},
		TrustedHeader: http.Header{
			"X-Trusted": {"trusted"}, "X-Tool-Protocol": {"wrong"}, "aUtHoRiZaTiOn": {"invalid"},
		},
	}
	res, err := c.Do(testContext(t), op.ID, input)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := io.ReadAll(res.Body)
	res.Body.Close()
	if err != nil || !bytes.Equal(raw, []byte("hello")) || res.Header.Get("ETag") != "revision" ||
		res.Header.Get("X-Nominated") != "" || res.Header.Get("X-Ignored") != "" {
		t.Fatalf("body=%q headers=%v err=%v", raw, res.Header, err)
	}
	input.Query = url.Values{"redirect": {"1"}}
	res, err = c.Do(testContext(t), op.ID, input)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusTemporaryRedirect || f.requests.Load() != 6 {
		t.Fatalf("redirect status=%d requests=%d", res.StatusCode, f.requests.Load())
	}
}

func TestPartialResponseKeepsOnlyUnnominatedAllowedHeadersOnClose(t *testing.T) {
	op := operation("download", http.MethodGet, "/content", "read")
	op.Response = "stream"
	op.Idempotency = "none"
	op.ResponseHeaders = []string{"Content-Range", "Etag", "Via", "Strict-Transport-Security", "Content-Security-Policy", "Connection"}
	f := fixture(t, domain.ToolSorage, []contracts.Operation{op})
	b := loopbackFixture(t, f, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Connection", r.URL.Query().Get("connection"))
		w.Header().Set("Content-Range", "bytes 0-3/8")
		w.Header().Set("Etag", `"revision"`)
		w.Header().Set("Via", "upstream")
		w.Header().Set("Strict-Transport-Security", "max-age=0")
		w.Header().Set("Content-Security-Policy", "default-src *")
		w.WriteHeader(http.StatusPartialContent)
		_, _ = io.WriteString(w, "data")
	})
	b.AllowedOperationIDs, b.AllowedOperationClasses = []string{op.ID}, []string{op.Class}
	c := connectFixture(t, f)
	for _, tc := range []struct{ connection, etag, contentRange string }{
		{"close", `"revision"`, "bytes 0-3/8"},
		{"close, keep-alive, eTAG", "", "bytes 0-3/8"},
		{"close, Content-Range", `"revision"`, ""},
	} {
		t.Run(tc.connection, func(t *testing.T) {
			res, err := c.Do(testContext(t), op.ID, Request{Query: url.Values{"connection": {tc.connection}}})
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			if res.StatusCode != http.StatusPartialContent || res.Header.Get("Content-Range") != tc.contentRange ||
				res.Header.Get("ETag") != tc.etag || res.Header.Get("Via") != "" || res.Header.Get("Strict-Transport-Security") != "" ||
				res.Header.Get("Content-Security-Policy") != "" || res.Header.Get("Connection") != "" {
				t.Fatalf("partial response status=%d headers=%v", res.StatusCode, res.Header)
			}
		})
	}
}

func TestClosingResponseCaptureIgnoresInterimHeadersAndBody(t *testing.T) {
	var capture responseHeaderCapture
	raw := "HTTP/1.1 103 Early Hints\r\nConnection: Via\r\n\r\n" +
		"HTTP/1.1 206 Partial Content\r\nConnection: close, eTAG\r\n\r\nConnection: Content-Range\r\n"
	for len(raw) > 0 {
		n := min(len(raw), 5)
		if capture.read([]byte(raw[:n])) {
			break
		}
		raw = raw[n:]
	}
	nominated := connectionHeaders(http.Header{"Connection": capture.connection})
	if !capture.complete || len(nominated) != 1 || !nominated["Etag"] {
		t.Fatalf("captured nominations: %v", nominated)
	}
}

func TestDiscoveryRejectsInvalidPinOrBinding(t *testing.T) {
	for _, tc := range []struct {
		name  string
		alter func(*serviceFixture)
		calls int32
	}{
		{"raw manifest bytes", func(f *serviceFixture) { f.manifest = append(f.manifest, '\n') }, 2},
		{"announced digest", func(f *serviceFixture) { f.describe.API[0].Digest = contracts.RawDigest(nil) }, 1},
		{"pinned local bytes", func(f *serviceFixture) { f.reg.ContractFiles.Files[0].Bytes = []byte("{}") }, 2},
		{"unknown operation", func(f *serviceFixture) {
			f.manifest = bytes.Replace(f.manifest, []byte(`"id":"item"`), []byte(`"id":"unknown"`), 1)
			f.reg.APIPin.ManifestDigest = contracts.RawDigest(f.manifest)
		}, 2},
		{"absolute manifest URL", func(f *serviceFixture) { f.describe.Manifest = "http://127.0.0.1:1/manifest" }, 1},
		{"encoded traversal", func(f *serviceFixture) { f.describe.Manifest = "/a/%2e%2e/manifest" }, 1},
		{"manifest template", func(f *serviceFixture) { f.describe.Manifest = "/a/{manifest}" }, 1},
		{"missing required header", func(f *serviceFixture) { f.describe.RequiredHeaders = []string{"X-Not-Registered"} }, 1},
		{"authorization cannot be a protocol header", func(f *serviceFixture) {
			f.describe.RequiredHeaders = []string{"authorization"}
			f.reg.ProtocolHeaders = http.Header{"Authorization": {"rogue"}}
		}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := fixture(t, domain.ToolSorage, []contracts.Operation{operation("item", "GET", "/item", "read")})
			tc.alter(f)
			loopbackFixture(t, f, nil)
			health, err := CheckHealth(testContext(t), f.reg)
			if health != domain.ToolIncompatible || !errors.Is(err, contracts.ErrIncompatible) || f.requests.Load() != tc.calls {
				t.Fatalf("health=%s requests=%d err=%v", health, f.requests.Load(), err)
			}
		})
	}
}

func TestUnitControlBoundAndSafePath(t *testing.T) {
	for _, path := range []string{"//remote/manifest", "/a/../b", "/a/%2F", "/a/{broken", "/a?b", "/a\\b"} {
		if err := validateRouteTemplate(path); !errors.Is(err, contracts.ErrIncompatible) {
			t.Errorf("%q accepted: %v", path, err)
		}
	}
	for _, id := range []string{"", ".", "../admin", "a/../../admin", "a\\b", "a\x00b"} {
		if _, err := routePath("/a/{id}", map[string]string{"id": id}); !errors.Is(err, ErrOperation) {
			t.Errorf("parameter %q accepted: %v", id, err)
		}
	}
	path, err := routePath("/a/{project}/b/{id}", map[string]string{"project": "foo/bar", "id": "마커 ?#%"})
	if err != nil || path != "/a/foo%2Fbar/b/%EB%A7%88%EC%BB%A4%20%3F%23%25" {
		t.Errorf("path=%q err=%v", path, err)
	}

	repeat := strings.Repeat(" ", MaxControlBytes+1)
	if raw, err := readControl(strings.NewReader(repeat[:MaxControlBytes])); err != nil || len(raw) != MaxControlBytes {
		t.Fatalf("exact control bound len=%d err=%v", len(raw), err)
	}
	if _, err := readControl(strings.NewReader(repeat)); !errors.Is(err, ErrPayloadTooLarge) {
		t.Fatalf("over control bound = %v", err)
	}
}

type zeroBytes struct{}

func (zeroBytes) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}

func TestLoopbackStreamingBackpressureAndUnlimitedContent(t *testing.T) {
	const size = MaxControlBytes + 1
	op := operation("stream", "POST", "/content", "action")
	op.Body, op.Response = "stream", "stream"
	f := fixture(t, domain.ToolSorage, []contracts.Operation{op})
	firstUpload := make(chan struct{})
	continueResponse := make(chan struct{})
	b := loopbackFixture(t, f, func(w http.ResponseWriter, r *http.Request) {
		if _, err := io.ReadFull(r.Body, make([]byte, 1)); err != nil {
			t.Errorf("first upload byte: %v", err)
			return
		}
		close(firstUpload)
		n, err := io.Copy(io.Discard, r.Body)
		if err != nil || n+1 != size {
			t.Errorf("upload size=%d err=%v", n+1, err)
			return
		}
		_, _ = io.WriteString(w, "a")
		w.(http.Flusher).Flush()
		select {
		case <-continueResponse:
		case <-r.Context().Done():
			return
		}
		_, _ = io.CopyN(w, zeroBytes{}, size-1)
	})
	b.AllowedOperationIDs = []string{op.ID}
	b.AllowedOperationClasses = []string{op.Class}
	c := connectFixture(t, f)
	ctx := testContext(t)
	reader, writer := io.Pipe()
	defer writer.Close()
	defer reader.Close()
	uploadDone := make(chan error, 1)
	go func() {
		_, err := io.WriteString(writer, "b")
		if err == nil {
			select {
			case <-firstUpload:
				_, err = io.CopyN(writer, zeroBytes{}, size-1)
			case <-ctx.Done():
				err = ctx.Err()
			}
		}
		_ = writer.CloseWithError(err)
		uploadDone <- err
	}()
	res, err := c.Do(ctx, op.ID, Request{Body: reader})
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatal(res.StatusCode)
	}
	var first [1]byte
	if _, err := io.ReadFull(res.Body, first[:]); err != nil || first[0] != 'a' {
		t.Fatalf("response prefix=%q err=%v", first, err)
	}
	close(continueResponse)
	n, err := io.Copy(io.Discard, res.Body)
	if err != nil || n+1 != size {
		t.Fatalf("download size=%d err=%v", n+1, err)
	}
	if err := <-uploadDone; err != nil {
		t.Fatal(err)
	}
}

type blockedUpload struct {
	started, closed, exited chan struct{}
}

func (b *blockedUpload) Read([]byte) (int, error) {
	close(b.started)
	<-b.closed
	close(b.exited)
	return 0, io.ErrClosedPipe
}

func (b *blockedUpload) Close() error {
	close(b.closed)
	return nil
}

func TestLoopbackCancelUnblocksUploadRead(t *testing.T) {
	op := operation("upload", "POST", "/upload", "action")
	op.Body = "stream"
	f := fixture(t, domain.ToolSorage, []contracts.Operation{op})
	b := loopbackFixture(t, f, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.WriteHeader(http.StatusNoContent)
	})
	b.AllowedOperationIDs = []string{op.ID}
	b.AllowedOperationClasses = []string{op.Class}
	c := connectFixture(t, f)
	deadline := testContext(t)
	ctx, cancel := context.WithCancel(deadline)
	defer cancel()
	body := &blockedUpload{make(chan struct{}), make(chan struct{}), make(chan struct{})}
	called := make(chan error, 1)
	go func() {
		res, err := c.Do(ctx, op.ID, Request{Body: body})
		if res != nil {
			res.Body.Close()
		}
		called <- err
	}()
	for _, step := range []struct {
		name string
		done <-chan struct{}
	}{
		{"upload read started", body.started},
		{"upload read exited", body.exited},
	} {
		select {
		case <-step.done:
		case <-deadline.Done():
			t.Fatal(step.name, deadline.Err())
		}
		cancel()
	}
	select {
	case err := <-called:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("call returned %v", err)
		}
	case <-deadline.Done():
		t.Fatal("canceled call did not return")
	}
}

func TestUnitUnavailableWithoutSocket(t *testing.T) {
	ep := Endpoint{Transport: UDS, SocketPath: filepath.Join(t.TempDir(), "absent.sock")}
	c, err := clientForEndpoint(domain.ToolGaori, ep)
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = c.control(testContext(t), describePath, nil)
	if !errors.Is(err, ErrUnavailable) || !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing socket: %v", err)
	}
	shortDir, err := os.MkdirTemp("/tmp", "gul-absent-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(shortDir) })
	shortDir, err = filepath.EvalSymlinks(shortDir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := clientForEndpoint(domain.ToolSorage, Endpoint{Transport: UDS, SocketPath: filepath.Join(shortDir, "absent.sock")}); !errors.Is(err, ErrUnavailable) || !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("bound Sorage missing socket: %v", err)
	}
	ep.Origin = "http://127.0.0.1:3001"
	if _, err := clientForEndpoint(domain.ToolSorage, ep); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("accepted two endpoint transports: %v", err)
	}
}

func TestUnitHeadersWithoutAllowlists(t *testing.T) {
	request := http.Header{"Accept": {"anything"}, "Connection": {"X-Trusted"}}
	trusted := http.Header{"X-Trusted": {"one"}, "authorization": {"no"}, "x-Other": {"two"}, "Connection": {"x-other"}}
	h := operationHeaders(request, trusted, nil)
	if len(h) != 1 || h.Get("X-Trusted") != "one" {
		t.Fatalf("header filter = %v", h)
	}
	if h := responseHeaders(request, nil); len(h) != 0 {
		t.Fatalf("empty response allowlist = %v", h)
	}
}

func requestURI(r *http.Request) string {
	return fmt.Sprintf("%s %s", r.Method, r.URL.RequestURI())
}

type fixtureTransport struct {
	handler http.HandlerFunc
}

func (f fixtureTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	w := httptest.NewRecorder()
	f.handler(w, r)
	return w.Result(), nil
}

func TestUnitDiscoveryRejectsUnlinkedManifestContract(t *testing.T) {
	for _, tc := range []struct {
		name  string
		alter func(current, other *serviceFixture)
	}{
		{"different operation index", func(current, other *serviceFixture) {
			current.reg.ManifestContract = other.reg.ManifestContract
			current.manifest = other.manifest
			current.reg.APIPin.ManifestDigest = other.reg.APIPin.ManifestDigest
		}},
		{"different source contract", func(current, other *serviceFixture) {
			current.reg.ContractFiles = other.reg.ContractFiles
			current.reg.APIPin.ContractDigest = other.reg.APIPin.ContractDigest
			current.reg.Tool.Pin.Value = other.reg.APIPin.ContractDigest
			current.describe.API[0].Digest = other.reg.APIPin.ContractDigest
		}},
		{"missing linkage pin", func(current, _ *serviceFixture) {
			current.reg.ManifestContractPin = ""
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := fixture(t, domain.ToolSorage, []contracts.Operation{operation("current", "GET", "/current", "read")})
			other := fixture(t, domain.ToolSorage, []contracts.Operation{operation("other", "POST", "/other", "action")})
			tc.alter(f, other)
			if err := contracts.VerifyAPIPin(f.reg.APIPin, f.describe, f.reg.ContractFiles, f.manifest); err != nil {
				t.Fatalf("API pin must pass independently: %v", err)
			}
			if _, err := contracts.ReadManifest(f.manifest, f.reg.ManifestContract); err != nil {
				t.Fatalf("manifest and supplied index must agree independently: %v", err)
			}
			ep := Endpoint{Transport: UDS, SocketPath: filepath.Join(t.TempDir(), "tool.sock")}
			c, err := clientForEndpoint(domain.ToolGaori, ep)
			if err != nil {
				t.Fatal(err)
			}
			c.tool = f.reg.Tool.ID
			c.http.Transport = fixtureTransport{f.handler(nil)}
			err = c.discover(testContext(t), f.reg)
			if !errors.Is(err, contracts.ErrIncompatible) || f.requests.Load() != 2 {
				t.Fatalf("discovery error = %v, requests = %d", err, f.requests.Load())
			}
		})
	}
}

func TestUnitBoundDiscoveryAndDispatch(t *testing.T) {
	op := operation("record", "GET", "/records/{id}", "read")
	f := fixture(t, domain.ToolSorage, []contracts.Operation{op})
	path := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(path, []byte(validToken), 0o600); err != nil {
		t.Fatal(err)
	}
	origin := "http://127.0.0.1:3001"
	f.reg.Endpoint = Endpoint{Transport: LoopbackCredential, Origin: origin, Credential: &CredentialBinding{
		Tool: domain.ToolSorage, Origin: origin, Kind: DedicatedClient, Path: path,
		DescribePath: describePath, AllowedManifestPaths: []string{manifestPath},
		AllowedOperationIDs: []string{op.ID}, AllowedOperationClasses: []string{op.Class},
		VerifyToken: func(token []byte) bool { return string(token) == validToken },
	}}
	f.observe = func(_ http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+validToken || r.URL.Host != "127.0.0.1:3001" {
			t.Error("wrong origin or authorization")
		}
	}
	c, err := clientForEndpoint(domain.ToolSorage, f.reg.Endpoint)
	if err != nil {
		t.Fatal(err)
	}
	c.http.Transport = fixtureTransport{f.handler(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.EscapedPath() != "/api/v1/records/a%2Fb" {
			t.Errorf("wrong manifest operation: %s", requestURI(r))
		}
		w.WriteHeader(http.StatusNoContent)
	})}
	ctx := testContext(t)
	if err := c.discover(ctx, f.reg); err != nil {
		t.Fatal(err)
	}
	input := Request{Params: map[string]string{"id": "a/b"}}
	got, err := c.Do(ctx, op.ID, input)
	if err != nil {
		t.Fatal(err)
	}
	got.Body.Close()
	if got.StatusCode != http.StatusNoContent {
		t.Fatal(got.StatusCode)
	}
	if err := os.WriteFile(path, []byte("admin-token"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Do(ctx, op.ID, input); !errors.Is(err, ErrCredential) {
		t.Errorf("substituted file: %v", err)
	}
	if calls := f.requests.Load(); calls != 3 {
		t.Fatalf("requests=%d, want only Describe, Manifest and the admitted read", calls)
	}
}
