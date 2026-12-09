package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/anchors"
	"github.com/rootkernel/gul/internal/cockpit/router"
)

func TestCockpitListWorkspaceRefsRoute(t *testing.T) {
	f := newAuthFixture(t, true)
	now := time.Date(2026, 12, 10, 1, 2, 3, 0, time.UTC)
	f.boundary.now = func() time.Time { return now }
	ref := anchors.Ref("aq:git:repo:" + strings.Repeat("b", 64))
	var calls int
	cockpit := router.New(nil).WithWorkspaceRefs(func(context.Context) (router.WorkspaceRefs, error) {
		calls++
		return router.WorkspaceRefs{Workspaces: []router.WorkspaceRef{{Workspace: "ws-a", DisplayName: "A", RepoRef: ref}}, UnresolvedCount: 2}, nil
	})
	handler, err := NewAuthenticatedRoutes(f.boundary, FeatureHandlers{Cockpit: cockpit})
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

	w := serve(authenticatedPost(t.Context(), cockpitTestRemote, cockpitListWorkspaceRefsPath, `{}`, session))
	var body map[string]json.RawMessage
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || w.Code != http.StatusOK {
		t.Fatalf("HTTP %d: %s %v", w.Code, w.Body, err)
	}
	if len(body) != 3 || string(body["unresolved_count"]) != "2" || string(body["observed_at"]) != `"2026-12-10T01:02:03Z"` {
		t.Fatalf("response shape: %s", w.Body)
	}
	var rows []map[string]string
	if err := json.Unmarshal(body["workspaces"], &rows); err != nil || len(rows) != 1 || len(rows[0]) != 3 ||
		rows[0]["workspace"] != "ws-a" || rows[0]["display_name"] != "A" || rows[0]["repo_ref"] != string(ref) {
		t.Fatalf("rows: %s %v", body["workspaces"], err)
	}

	for name, tc := range map[string]struct {
		request func() *http.Request
		status  int
	}{
		"GET": {func() *http.Request {
			r := authenticatedPost(t.Context(), cockpitTestRemote, cockpitListWorkspaceRefsPath, `{}`, session)
			r.Method = http.MethodGet
			return r
		}, http.StatusForbidden}, // The browser boundary admits POST only.
		"no session": {func() *http.Request {
			r := authenticatedPost(t.Context(), cockpitTestRemote, cockpitListWorkspaceRefsPath, `{}`, session)
			r.Header.Del("Cookie")
			return r
		}, http.StatusUnauthorized},
		"no CSRF": {func() *http.Request {
			r := authenticatedPost(t.Context(), cockpitTestRemote, cockpitListWorkspaceRefsPath, `{}`, session)
			r.Header.Del(CSRFHeader)
			return r
		}, http.StatusForbidden},
		"field": {func() *http.Request {
			return authenticatedPost(t.Context(), cockpitTestRemote, cockpitListWorkspaceRefsPath, `{"workspace":"ws-a"}`, session)
		}, http.StatusBadRequest},
		"array": {func() *http.Request {
			return authenticatedPost(t.Context(), cockpitTestRemote, cockpitListWorkspaceRefsPath, `[]`, session)
		}, http.StatusBadRequest},
		"empty body": {func() *http.Request {
			return authenticatedPost(t.Context(), cockpitTestRemote, cockpitListWorkspaceRefsPath, ``, session)
		}, http.StatusBadRequest},
		"text body": {func() *http.Request {
			r := authenticatedPost(t.Context(), cockpitTestRemote, cockpitListWorkspaceRefsPath, `{}`, session)
			r.Header.Set("Content-Type", "text/plain")
			return r
		}, http.StatusBadRequest},
	} {
		if w := serve(tc.request()); w.Code != tc.status {
			t.Errorf("%s: HTTP %d, want %d: %s", name, w.Code, tc.status, w.Body)
		}
	}
	if calls != 1 {
		t.Fatalf("refused requests reached the hook: %d calls", calls)
	}
}
