package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/correlation"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/domain"
)

func TestCockpitGetCorrelationLinksRouteSecurityAndWireValidShortSHA(t *testing.T) {
	f := newAuthFixture(t, true)
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	f.boundary.now = func() time.Time { return now }

	pubRef := "aq:git:repo:" + strings.Repeat("a", 64)
	var calls atomic.Int32
	var lastReq CorrelationRequest
	var lastIngress router.Ingress

	resolver := CorrelationResolver(func(_ context.Context, access router.Access, req CorrelationRequest) (correlation.BrowserLinkSet, *router.Failure) {
		calls.Add(1)
		lastReq = req
		lastIngress = access.Ingress
		return correlation.BrowserLinkSet{
			SubjectRef: pubRef,
			Links: []correlation.BrowserLink{
				{
					Ref:       pubRef,
					Direction: correlation.DirectionOutgoing,
					Status:    correlation.StatusResolved,
					Tool:      domain.ToolPodway,
					Kind:      "session",
					RecordID:  "11111111-1111-4111-8111-111111111111",
					Title:     "Active Session",
				},
				{
					Ref:       "aq:gaori:run:run-1",
					Direction: correlation.DirectionIncoming,
					Status:    correlation.StatusResolved,
					Tool:      domain.ToolGaori,
					Kind:      "run",
					RecordID:  "run-1",
					Title:     "unit",
				},
			},
		}, nil
	})

	handler, err := NewAuthenticatedRoutes(f.boundary, FeatureHandlers{Correlation: resolver})
	if err != nil {
		t.Fatal(err)
	}
	session, err := f.boundary.Sessions.Issue(t.Context(), "owner")
	if err != nil {
		t.Fatal(err)
	}
	serve := func(r *http.Request) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, WithVerifiedServe(r))
		return w
	}

	// 1. Auth, CSRF, and method enforcement.
	for name, tc := range map[string]struct {
		req  func() *http.Request
		code int
	}{
		"GET": {func() *http.Request {
			r := authenticatedPost(t.Context(), cockpitTestRemote, cockpitGetCorrelationLinksPath, `{"target_ref":"`+pubRef+`"}`, session)
			r.Method = http.MethodGet
			return r
		}, http.StatusForbidden},
		"no session": {func() *http.Request {
			r := authenticatedPost(t.Context(), cockpitTestRemote, cockpitGetCorrelationLinksPath, `{"target_ref":"`+pubRef+`"}`, session)
			r.Header.Del("Cookie")
			return r
		}, http.StatusUnauthorized},
		"no CSRF": {func() *http.Request {
			r := authenticatedPost(t.Context(), cockpitTestRemote, cockpitGetCorrelationLinksPath, `{"target_ref":"`+pubRef+`"}`, session)
			r.Header.Del(CSRFHeader)
			return r
		}, http.StatusForbidden},
	} {
		if w := serve(tc.req()); w.Code != tc.code {
			t.Errorf("%s: HTTP %d want %d: %s", name, w.Code, tc.code, w.Body)
		}
	}

	// 2. Mac-only scope_id / installation_id / private / malformed inputs MUST return HTTP 400 with 0 resolver calls.
	for _, bad := range []string{
		`{"tool":"podway","record_id":"s1","scope_id":"uuid-1"}`,
		`{"tool":"haepari","record_id":"l1","installation_id":"inst-1"}`,
		`{"target_ref":"aq:haepari:lock-request:req-secret-1"}`,
		`{"target_ref":"aq:haepari:grant-id:g-1"}`,
		`{"target_ref":"/Users/alice/repo"}`,
		`{"target_ref":"not-an-aq-ref"}`,
		`{}`,
	} {
		before := calls.Load()
		w := serve(authenticatedPost(t.Context(), cockpitTestRemote, cockpitGetCorrelationLinksPath, bad, session))
		if w.Code != http.StatusBadRequest {
			t.Fatalf("bad body %s: HTTP %d want 400: %s", bad, w.Code, w.Body)
		}
		if calls.Load() != before {
			t.Fatalf("bad body %s reached resolver", bad)
		}
	}

	// 3. Wire-valid non-strict ref (e.g. short commit SHA emitted by Dolgorae) returns HTTP 200 unresolved, NOT 400!
	before := calls.Load()
	w := serve(authenticatedPost(t.Context(), cockpitTestRemote, cockpitGetCorrelationLinksPath, `{"target_ref":"aq:git:commit:abc1234"}`, session))
	if w.Code != http.StatusOK {
		t.Fatalf("wire-valid short SHA: HTTP %d want 200: %s", w.Code, w.Body)
	}
	if calls.Load() != before {
		t.Fatalf("wire-valid short SHA should not invoke resolver")
	}
	var shortResp CorrelationLinksResponse
	if err := json.Unmarshal(w.Body.Bytes(), &shortResp); err != nil {
		t.Fatal(err)
	}
	if shortResp.SubjectRef != "aq:git:commit:abc1234" || len(shortResp.Links) != 1 ||
		shortResp.Links[0].Status != correlation.StatusUnresolved || shortResp.Links[0].Reason != correlation.ReasonNotIndexed {
		t.Fatalf("unexpected short SHA response: %+v", shortResp)
	}

	// 4. Valid public-key request returns closed §11 DTO with zero forbidden tokens.
	w = serve(authenticatedPost(t.Context(), cockpitTestRemote, cockpitGetCorrelationLinksPath, `{"target_ref":"`+pubRef+`","workspace_id":"ws-1","is_anchor":true}`, session))
	if w.Code != http.StatusOK {
		t.Fatalf("valid request: HTTP %d: %s", w.Code, w.Body)
	}
	if lastReq.TargetRef != pubRef || lastReq.WorkspaceID != "ws-1" || !lastReq.IsAnchor || lastIngress != router.Remote {
		t.Fatalf("unexpected resolver args: req=%+v ingress=%q", lastReq, lastIngress)
	}
	raw := w.Body.Bytes()
	for _, forbidden := range []string{"scope_id", "installation_id", "library_id", "lock-request", "grant-id"} {
		if bytes.Contains(bytes.ToLower(raw), []byte(forbidden)) {
			t.Fatalf("response contained forbidden token %q: %s", forbidden, raw)
		}
	}
	var resp CorrelationLinksResponse
	if err := json.Unmarshal(raw, &resp); err != nil {
		t.Fatal(err)
	}
	if resp.SubjectRef != pubRef || len(resp.Links) != 2 || !resp.ObservedAt.Equal(now) {
		t.Fatalf("unexpected response: %+v", resp)
	}

	// 5. Route is registered in knownStaticRoutes so request_id metrics track it cleanly.
	if _, ok := knownStaticRoutes[cockpitGetCorrelationLinksPath]; !ok {
		t.Fatalf("%s missing from knownStaticRoutes", cockpitGetCorrelationLinksPath)
	}
}
