package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/auth"
	"github.com/rootkernel/gul/internal/cockpit/fanin"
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
