package api

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/auth"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/domain"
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

func authenticatedPost(ctx context.Context, origin, path string, body string, session auth.Credentials) *http.Request {
	r := httptest.NewRequest(http.MethodPost, origin+path, strings.NewReader(body)).WithContext(ctx)
	r.RemoteAddr = "127.0.0.1:30100"
	r.Header.Set("Origin", origin)
	r.Header.Set(BrowserHeader, "1")
	r.Header.Set(CSRFHeader, session.CSRF)
	r.Header.Set("Content-Type", "application/json")
	r.AddCookie(&http.Cookie{Name: SessionCookie, Value: session.Token})
	return r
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
	const input = `{"tool":"sorage","operation":"fixture"}`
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
		req := authenticatedPost(ctx, f.server.URL, cockpitDownloadPath, `{"tool":"sorage","operation":"download"}`, creds)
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
