package router

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	"github.com/rootkernel/gul/internal/domain"
)

func TestLibraryRenderRenewalRequiresNativeEnvelopeAndActiveTuple(t *testing.T) {
	now := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name, body string
		want       bool
	}{
		{"actual renewal", "{\"data\":{\"session_id\":\"session-one\",\"state\":\"active\"},\"request_id\":\"one\"}", true},
		{"optional expiry", "{\"data\":{\"session_id\":\"session-one\",\"state\":\"active\",\"lease_expires_at\":\"2026-12-03T00:00:20Z\"},\"request_id\":\"one\"}", true},
		{"elapsed expiry", "{\"data\":{\"session_id\":\"session-one\",\"state\":\"active\",\"lease_expires_at\":\"2026-12-03T00:00:00Z\"},\"request_id\":\"one\"}", false},
		{"bare", "{\"session_id\":\"session-one\",\"state\":\"active\",\"request_id\":\"one\"}", false},
		{"other session", "{\"data\":{\"session_id\":\"other\",\"state\":\"active\"},\"request_id\":\"one\"}", false},
		{"closed", "{\"data\":{\"session_id\":\"session-one\",\"state\":\"closed\"},\"request_id\":\"one\"}", false},
		{"no request id", "{\"data\":{\"session_id\":\"session-one\",\"state\":\"active\"}}", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp := &serviceclient.Response{Body: io.NopCloser(strings.NewReader(tc.body)), ContentType: []string{"application/json"}}
			if _, ok := decodeRenderRenewal(resp, "session-one", now); ok != tc.want {
				t.Fatalf("renewal accepted=%t, want %t", ok, tc.want)
			}
		})
	}
}

func TestHaeryongOwnerPairingRefusesBeforeResolution(t *testing.T) {
	resolved := 0
	r := NewWithHaeryongOwnerPairing(func(context.Context, domain.ToolID, string, bool) (Target, error) {
		resolved++
		return Target{}, serviceclient.ErrUnavailable
	}, true)
	access := Access{Ingress: Remote, ShellOrigin: "https://gul.test", Current: func(context.Context) (Identity, error) {
		return Identity{PrincipalRef: "gul:abcdefghijklmnop"}, nil
	}}
	for _, req := range []Request{
		{Operation: "project-create"},
		{Operation: "admin-config-read"},
		{Operation: "render-open"},
		{Operation: "unregistered"},
		{Operation: "library-version", Arguments: Arguments{Params: map[string]string{"id": "../private"}}},
		{Operation: "library-projects", Arguments: Arguments{Query: map[string]string{"mutate": "true"}}},
		{Operation: "library-projects", Arguments: Arguments{Body: []byte(`{"name":"new"}`)}},
		{Operation: "library-file", Arguments: Arguments{Params: map[string]string{"id": "v"}, Query: map[string]string{"path": "index.html"}}},
	} {
		req.Tool = domain.ToolHaeryong
		if _, failure := r.Invoke(t.Context(), access, Input{Request: req}); failure == nil || failure.Status != http.StatusForbidden {
			t.Errorf("expected pre-resolve refusal for %s: %v", req.Operation, failure)
		}
	}
	if _, failure := r.Render(t.Context(), access, RenderRequest{Version: "v"}, serviceclient.RenderOpenPath, nil); failure == nil || failure.Status != http.StatusForbidden {
		t.Errorf("expected pre-resolve render refusal: %v", failure)
	}
	if resolved != 0 {
		t.Fatalf("blocked requests resolved %d upstreams", resolved)
	}
}

func TestHaeryongLibraryCredentialRejectionIsUnavailable(t *testing.T) {
	for _, id := range []string{"library-projects", "library-file"} {
		t.Run(id, func(t *testing.T) {
			read, _ := serviceclient.HaeryongLibraryReadByID(id)
			call := invocation{target: Target{Registration: domain.ToolRegistration{ID: domain.ToolHaeryong}, Service: new(serviceclient.Client)}}
			if read.File {
				call.purpose = download
			}
			resp := &serviceclient.Response{StatusCode: http.StatusUnauthorized,
				Header: http.Header{"Www-Authenticate": {"Bearer"}}, Body: io.NopCloser(strings.NewReader(`{"error":{"code":"UNAUTHORIZED"}}`))}
			_, native, failure := call.consume(resp, read.Operation(), HaeryongLibraryPolicies()[id], contracts.ReadRegistration{}, serviceclient.Request{})
			if failure == nil || failure.Status != http.StatusServiceUnavailable || failure.Error.Code != "unavailable" ||
				failure.Error.Class != contracts.ActionUnavailable || len(failure.Header) != 0 || native != nil {
				t.Fatalf("upstream credential rejection escaped the Library boundary: %+v", failure)
			}
		})
	}
}

func TestHaeryongOwnerPairingDiscoveryStatus(t *testing.T) {
	for _, tc := range []struct {
		upstream, want int
	}{
		{http.StatusUnauthorized, http.StatusServiceUnavailable},
		{http.StatusInternalServerError, http.StatusBadGateway},
	} {
		t.Run(http.StatusText(tc.upstream), func(t *testing.T) {
			binding, reg := ownerPairingLibraryFixture(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != "/api/v1/capabilities" {
					t.Errorf("unexpected owner-pairing discovery request: %s %s", r.Method, r.URL.Path)
				}
				w.Header().Set("WWW-Authenticate", "Bearer")
				w.WriteHeader(tc.upstream)
			})
			r := NewWithHaeryongOwnerPairing(func(ctx context.Context, _ domain.ToolID, _ string, _ bool) (Target, error) {
				client, err := binding.Connect(ctx, reg)
				if client != nil {
					t.Cleanup(client.CloseIdleConnections)
				}
				return Target{Registration: reg, Service: client, Policies: HaeryongLibraryPolicies()}, err
			}, true)
			input := Input{Request: Request{Tool: domain.ToolHaeryong, Operation: "library-projects"}}
			_, failure := r.Invoke(t.Context(), access(Remote, time.Time{}), input)
			if failure == nil || failure.Status != tc.want || failure.Error.Code != "unavailable" ||
				failure.Error.Class != contracts.ActionUnavailable || len(failure.Header) != 0 {
				t.Fatalf("discovery HTTP %d: failure=%+v, want HTTP %d unavailable", tc.upstream, failure, tc.want)
			}
		})
	}
}

func TestHaeryongLibraryProjectionFailsClosed(t *testing.T) {
	for _, tc := range []struct {
		request    Request
		path, body string
		status     int
		code       string
		class      contracts.ActionClass
		observed   int
	}{
		{
			request: Request{Operation: "library-projects"}, path: "/api/v1/projects",
			body:   `{"data":{"items":[{"name":"missing project ID"}],"next_cursor":null},"request_id":"fixture-request"}`,
			status: http.StatusConflict, code: "incompatible", class: contracts.ActionIncompatible, observed: 1,
		},
		{
			request: Request{Operation: "library-file", Arguments: Arguments{
				Params: map[string]string{"id": "fixture-version"}, Query: map[string]string{"path": "notes"},
			}}, path: "/api/v1/versions/fixture-version/file",
			body:   `{"data":{"path":"../escape","kind":"directory"},"request_id":"fixture-request"}`,
			status: http.StatusBadGateway, code: "invalid_tool_response", class: contracts.ActionOperatorRepair,
		},
	} {
		t.Run(tc.request.Operation, func(t *testing.T) {
			binding, reg := ownerPairingLibraryFixture(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch r.URL.Path {
				case "/api/v1/capabilities":
					_, _ = io.WriteString(w, `{"data":{"api_version":"1.0","library_id":"fixture-library","features":{"streamed_files":true}}}`)
				case tc.path:
					_, _ = io.WriteString(w, tc.body)
				default:
					t.Errorf("unexpected Library request: %s", r.URL.Path)
					http.NotFound(w, r)
				}
			})
			client, err := binding.Connect(t.Context(), reg)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(client.CloseIdleConnections)
			observed := 0
			r := NewWithHaeryongOwnerPairing(func(context.Context, domain.ToolID, string, bool) (Target, error) {
				return Target{Registration: reg, Service: client, Policies: HaeryongLibraryPolicies(),
					ObserveIncompatible: func() { observed++ }}, nil
			}, true)
			input := Input{Request: tc.request}
			input.Tool = domain.ToolHaeryong
			call := r.Invoke
			if input.Operation == "library-file" {
				call = r.Download
			}
			result, failure := call(t.Context(), access(Remote, time.Time{}), input)
			if failure == nil || failure.Status != tc.status || failure.Error.Code != tc.code || failure.Error.Class != tc.class ||
				failure.contractMismatch != (tc.observed > 0) || observed != tc.observed || result.Data != nil || result.Download != nil {
				t.Fatalf("malformed Library DTO: result=%+v failure=%+v observed=%d", result, failure, observed)
			}
		})
	}
}

func ownerPairingLibraryFixture(t *testing.T, handler http.HandlerFunc) (serviceclient.HaeryongOwnerBinding, domain.ToolRegistration) {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	root := t.TempDir()
	credential := filepath.Join(root, "token")
	if err := os.WriteFile(credential, []byte(fixtureToken), 0600); err != nil {
		t.Fatal(err)
	}
	binding := serviceclient.HaeryongOwnerBinding{Profile: "fixture-profile", Origin: server.URL, LibraryID: "fixture-library",
		CredentialFile: credential, TokenFingerprint: contracts.RawDigest([]byte(fixtureToken))}
	reg := domain.ToolRegistration{ID: domain.ToolHaeryong, Enabled: true, Remote: true,
		Locator: domain.ToolLocator{Kind: domain.LocatorRoot, Path: root, Profile: binding.Profile},
		Pin:     domain.ToolPin{Kind: domain.PinDigest, Value: contracts.RawDigest([]byte(serviceclient.HaeryongOwnerPairingSource))}}
	return binding, reg
}
