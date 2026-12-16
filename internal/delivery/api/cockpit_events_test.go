package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/auth"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/fanin"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	"github.com/rootkernel/gul/internal/domain"
	"github.com/rootkernel/gul/internal/storage"
	"github.com/rootkernel/gul/internal/workspace"
)

type watchRecorder struct {
	*httptest.ResponseRecorder
	ready chan fanin.Frame
}

func (w *watchRecorder) Flush() {
	w.ResponseRecorder.Flush()
	var frame fanin.Frame
	if json.Unmarshal(w.Body.Bytes(), &frame) == nil {
		w.ready <- frame
	}
}

func TestCockpitWatchFocusProtectBudgetsAndRevocation(t *testing.T) {
	f := newAuthFixture(t, true)
	now := time.Now()
	f.boundary.now = func() time.Time { return now }
	b := fanin.New(nil, nil)
	defer b.Close()
	handler, err := NewAuthenticatedRoutes(f.boundary, FeatureHandlers{CockpitEvents: b})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	var sessions []auth.Credentials
	for range 5 {
		session, err := f.boundary.Sessions.Issue(ctx, "owner")
		if err != nil {
			t.Fatal(err)
		}
		sessions = append(sessions, session)
	}
	serve := func(session auth.Credentials, path, input string, change func(*http.Request)) int {
		r := authenticatedPost(ctx, f.server.URL, path, input, session)
		if change != nil {
			change(r)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, r)
		return rec.Code
	}
	for _, path := range []string{cockpitWatchPath, cockpitFocusPath} {
		if status := serve(sessions[0], path, "{}", func(r *http.Request) { r.Header.Del(CSRFHeader) }); status != http.StatusForbidden {
			t.Fatalf("unprotected %s: %d", path, status)
		}
	}

	done := make(chan struct{}, 13)
	open := func(session auth.Credentials) string {
		w := &watchRecorder{ResponseRecorder: httptest.NewRecorder(), ready: make(chan fanin.Frame, 1)}
		r := authenticatedPost(ctx, f.server.URL, cockpitWatchPath, "{}", session)
		go func() {
			handler.ServeHTTP(w, r)
			done <- struct{}{}
		}()
		select {
		case ready := <-w.ready:
			if ready.Type != "ready" || ready.Subscription == "" {
				t.Fatalf("bad Watch ready: %+v", ready)
			}
			return ready.Subscription
		case <-ctx.Done():
			t.Fatal("Watch did not open")
			return ""
		}
	}
	id := open(sessions[0])
	focus := fmt.Sprintf(`{"subscription":%q,"visible":false}`, id)
	if status := serve(sessions[1], cockpitFocusPath, focus, nil); status != http.StatusNotFound {
		t.Fatalf("another principal changed Focus: %d", status)
	}
	if status := serve(sessions[0], cockpitFocusPath, focus, func(r *http.Request) {
		r.Header.Set(DesktopHeader, f.boundary.GrantNativeDesktop())
	}); status != http.StatusNotFound {
		t.Fatalf("different ingress changed Focus: %d", status)
	}
	open(sessions[0])
	open(sessions[0])
	if status := serve(sessions[0], cockpitWatchPath, "{}", nil); status != http.StatusTooManyRequests {
		t.Fatalf("session stream cap: %d", status)
	}
	for _, session := range sessions[1:4] {
		for range 3 {
			open(session)
		}
	}
	if status := serve(sessions[4], cockpitWatchPath, "{}", nil); status != http.StatusTooManyRequests {
		t.Fatalf("host stream cap: %d", status)
	}

	// Four Watch admissions and the desktop attempt have consumed this
	// session's read budget. The Focus requests must use the rest of it.
	for range 85 {
		if status := serve(sessions[0], cockpitFocusPath, focus, nil); status != http.StatusNoContent {
			t.Fatalf("Focus did not use the read budget: %d", status)
		}
	}
	if status := serve(sessions[0], cockpitFocusPath, focus, nil); status != http.StatusTooManyRequests {
		t.Fatalf("Focus bypassed the read budget: %d", status)
	}

	otherSessions := auth.NewSessions(f.store.Auth())
	if err := otherSessions.Revoke(ctx, sessions[0].Token); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		select {
		case <-done:
		case <-ctx.Done():
			t.Fatal("Watch survived durable revocation")
		}
	}
	open(sessions[4]) // The host reservation was recovered.
	cancel()
	for range 10 {
		<-done
	}
}

func TestCockpitListWorktreesReturnsVerifiedLocalIngress(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	db, err := storage.Open(ctx, filepath.Join(root, "gul.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	accounts, subject := cockpitFixtureAccount(t, db)
	const local = "https://127.0.0.1:17423"
	boundary, err := NewBrowserBoundary(accounts, auth.NewSessions(db.Auth()), local, cockpitTestRemote)
	if err != nil {
		t.Fatal(err)
	}
	session, err := boundary.Sessions.Issue(ctx, subject)
	if err != nil {
		t.Fatal(err)
	}
	cockpit := router.NewWithWorktrees(nil, nil, func(_ context.Context, tool domain.ToolID, workspace string, remote bool) (router.Worktrees, error) {
		if tool != domain.ToolPodway || workspace != "example" {
			t.Fatalf("unexpected request: %q %q", tool, workspace)
		}
		return router.Worktrees{Workspace: workspace, Worktrees: []router.WorktreeRow{}}, nil
	})
	handler, err := NewAuthenticatedRoutes(boundary, FeatureHandlers{Cockpit: cockpit})
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name, origin string
		desktop      bool
		wantLocal    bool
	}{
		{"local browser", local, false, true},
		{"desktop", local, true, true},
		{"remote browser", cockpitTestRemote, false, false},
		{"remote with desktop header", cockpitTestRemote, true, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			r := authenticatedPost(ctx, test.origin, cockpitListWorktreesPath, `{"tool":"podway","workspace":"example"}`, session)
			if test.desktop {
				r.Header.Set(DesktopHeader, boundary.GrantNativeDesktop())
			}
			if test.origin == cockpitTestRemote {
				r = WithVerifiedServe(r)
			}
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			var envelope struct {
				router.Worktrees
				LocalIngress *bool `json:"local_ingress"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &envelope); err != nil || w.Code != http.StatusOK ||
				envelope.Workspace != "example" || envelope.LocalIngress == nil || *envelope.LocalIngress != test.wantLocal {
				t.Fatalf("ListWorktrees: HTTP %d: %s, %v", w.Code, w.Body, err)
			}
		})
	}
}

func TestCockpitWatchHaepariJobSelector(t *testing.T) {
	f := newAuthFixture(t, true)
	now := time.Now()
	f.boundary.now = func() time.Time { return now }
	var viewers []fanin.Viewer
	b := fanin.New(func(_ context.Context, viewer fanin.Viewer, _ domain.ToolID) ([]fanin.Source, error) {
		viewers = append(viewers, viewer)
		return nil, serviceclient.ErrUnavailable
	}, nil)
	defer b.Close()
	handler, err := NewAuthenticatedRoutes(f.boundary, FeatureHandlers{CockpitEvents: b})
	if err != nil {
		t.Fatal(err)
	}
	session, err := f.boundary.Sessions.Issue(t.Context(), "owner")
	if err != nil {
		t.Fatal(err)
	}
	ref := `"aq:git:worktree:` + strings.Repeat("a", 64) + `"`
	for _, tc := range []struct {
		body   string
		status int
	}{
		{`{"tool":"haepari","job":"job-1"}`, http.StatusServiceUnavailable},
		{`{"tool":"haepari"}`, http.StatusServiceUnavailable},
		{`{"job":"job-1"}`, http.StatusBadRequest},
		{`{"tool":"haeryong","job":"job-1"}`, http.StatusBadRequest},
		{`{"tool":"haepari","job":"-job"}`, http.StatusBadRequest},
		{`{"tool":"haepari","job":"a/b"}`, http.StatusBadRequest},
		{`{"tool":"haepari","job":"` + strings.Repeat("j", 129) + `"}`, http.StatusBadRequest},
		{`{"tool":"haepari","workspace":"w"}`, http.StatusBadRequest},
		{`{"tool":"haepari","review":"r"}`, http.StatusBadRequest},
		{`{"tool":"haepari","worktree_ref":` + ref + `}`, http.StatusBadRequest},
		{`{"tool":"haepari","worktree_refs":[` + ref + `]}`, http.StatusBadRequest},
	} {
		now = now.Add(time.Minute) // Stay within the product budget.
		before := len(viewers)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, authenticatedPost(t.Context(), f.server.URL, cockpitWatchPath, tc.body, session))
		if rec.Code != tc.status {
			t.Fatalf("%s: status %d, want %d", tc.body, rec.Code, tc.status)
		}
		if tc.status == http.StatusBadRequest && len(viewers) != before {
			t.Fatalf("%s reached the resolver", tc.body)
		}
	}
	if viewers[0].Job != "job-1" || viewers[0].Tool != domain.ToolHaepari || viewers[1].Job != "" {
		t.Fatalf("viewers %+v", viewers)
	}
}

func TestCockpitWatchMulgaeReviewSelector(t *testing.T) {
	f := newAuthFixture(t, true)
	now := time.Now()
	f.boundary.now = func() time.Time { return now }
	var viewers []fanin.Viewer
	b := fanin.New(func(_ context.Context, viewer fanin.Viewer, _ domain.ToolID) ([]fanin.Source, error) {
		viewers = append(viewers, viewer)
		return nil, serviceclient.ErrUnavailable
	}, nil)
	defer b.Close()
	handler, err := NewAuthenticatedRoutes(f.boundary, FeatureHandlers{CockpitEvents: b})
	if err != nil {
		t.Fatal(err)
	}
	session, err := f.boundary.Sessions.Issue(t.Context(), "owner")
	if err != nil {
		t.Fatal(err)
	}
	const run = "r_0190f000-0000-7000-8000-00000000000a"
	ref := `"aq:git:worktree:` + strings.Repeat("a", 64) + `"`
	for _, tc := range []struct {
		body   string
		status int
	}{
		{`{"tool":"mulgae","workspace":"w","review":"` + run + `"}`, http.StatusServiceUnavailable},
		{`{"tool":"mulgae","workspace":"w"}`, http.StatusServiceUnavailable},
		{`{"tool":"mulgae"}`, http.StatusBadRequest},
		{`{"tool":"mulgae","review":"` + run + `"}`, http.StatusBadRequest},
		{`{"workspace":"w","review":"` + run + `"}`, http.StatusBadRequest},
		{`{"tool":"gaori","workspace":"w","review":"` + run + `"}`, http.StatusBadRequest},
		{`{"tool":"mulgae","workspace":"w","review":"run-1"}`, http.StatusBadRequest},
		{`{"tool":"mulgae","workspace":"w","review":"R_0190F000-0000-7000-8000-00000000000A"}`, http.StatusBadRequest},
		{`{"tool":"mulgae","workspace":"w","worktree_ref":` + ref + `}`, http.StatusBadRequest},
		{`{"tool":"mulgae","workspace":"w","worktree_refs":[` + ref + `]}`, http.StatusBadRequest},
	} {
		now = now.Add(time.Minute) // Stay within the product budget.
		before := len(viewers)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, authenticatedPost(t.Context(), f.server.URL, cockpitWatchPath, tc.body, session))
		if rec.Code != tc.status {
			t.Fatalf("%s: status %d, want %d", tc.body, rec.Code, tc.status)
		}
		if tc.status == http.StatusBadRequest && len(viewers) != before {
			t.Fatalf("%s reached the resolver", tc.body)
		}
	}
	if viewers[0].Review != run || viewers[0].Tool != domain.ToolMulgae || viewers[1].Review != "" {
		t.Fatalf("viewers %+v", viewers)
	}
}

// E26-FB-008: Watch open 409 carries a structured JSON error distinguishing
// Workspace reattach_required from Mulgae contract incompatibility.
func TestCockpitWatchConflictDistinguishesReattachFromIncompatible(t *testing.T) {
	for _, tc := range []struct {
		name      string
		err       error
		wantCode  string
		wantClass contracts.ActionClass
	}{
		{"reattach_required", workspace.ErrReattachRequired, "reattach_required", contracts.ActionTargetMissing},
		{"incompatible", contracts.ErrIncompatible, string(domain.ToolIncompatible), contracts.ActionIncompatible},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newAuthFixture(t, true)
			b := fanin.New(func(context.Context, fanin.Viewer, domain.ToolID) ([]fanin.Source, error) {
				return nil, tc.err
			}, nil)
			defer b.Close()
			handler, err := NewAuthenticatedRoutes(f.boundary, FeatureHandlers{CockpitEvents: b})
			if err != nil {
				t.Fatal(err)
			}
			session, err := f.boundary.Sessions.Issue(t.Context(), "owner")
			if err != nil {
				t.Fatal(err)
			}
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, authenticatedPost(t.Context(), f.server.URL, cockpitWatchPath, `{"tool":"mulgae","workspace":"w"}`, session))
			if rec.Code != http.StatusConflict {
				t.Fatalf("status %d, want 409: %s", rec.Code, rec.Body)
			}
			if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
				t.Fatalf("Content-Type %q, want application/json", ct)
			}
			var got contracts.RemoteError
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatalf("unmarshal 409 body %q: %v", rec.Body, err)
			}
			if got.Code != tc.wantCode || got.Class != tc.wantClass || got.Retryable {
				t.Fatalf("409 body = %+v, want code=%q class=%q retryable=false", got, tc.wantCode, tc.wantClass)
			}
		})
	}
}
