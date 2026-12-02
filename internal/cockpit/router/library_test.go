package router

import (
	"io"
	"strings"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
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
