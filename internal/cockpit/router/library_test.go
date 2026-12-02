package router

import (
	"context"
	"io"
	"net/http"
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
