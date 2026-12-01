package host

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
	"testing/synctest"
	"time"
)

func testRemoteGate(inspector ServeInspector) *remoteGate {
	return &remoteGate{hostPort: "gul.tail123.ts.net:443", port: 18443, inspector: inspector}
}

func TestServeRefreshAndTransientProofLifetime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := &fixtureServe{status: serveSnapshot(18443, false), source: true}
		g := testRemoteGate(f)
		if err := g.admission(); err == nil {
			t.Fatal("missing initial proof admitted")
		}
		if err := g.verify(t.Context()); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		done := g.start(ctx)
		synctest.Wait()
		f.mu.Lock()
		f.err = errors.New("temporary CLI failure")
		f.mu.Unlock()
		for tick := 1; tick <= 4; tick++ {
			time.Sleep(serveRefreshInterval)
			synctest.Wait()
			f.mu.Lock()
			calls := f.calls
			f.mu.Unlock()
			if calls != tick+1 {
				t.Fatalf("refresh cadence: got %d calls at tick %d", calls, tick)
			}
			if got := g.admission(); (got != nil) != (tick == 4) {
				t.Fatalf("last-good lifetime at tick %d: %v", tick, got)
			}
		}
		cancel()
		<-done
	})
}

func TestUnsafeServeInvalidatesProofUntilFreshSuccess(t *testing.T) {
	for _, unsafe := range []string{"Funnel", "source", "version", "node"} {
		t.Run(unsafe, func(t *testing.T) {
			f := &fixtureServe{status: serveSnapshot(18443, false), source: true}
			g := testRemoteGate(f)
			if err := g.verify(t.Context()); err != nil {
				t.Fatal(err)
			}
			switch unsafe {
			case "Funnel":
				f.status = serveSnapshot(18443, true)
			case "source":
				f.source = false
			default:
				f.err = errors.Join(errUnsafeServe, errors.New(unsafe))
			}
			if err := g.verify(t.Context()); err == nil || g.admission() == nil {
				t.Fatal("known unsafe proof remained admitted")
			}
			f.err = errors.New("transient failure after unsafe proof")
			if err := g.verify(t.Context()); err == nil || g.admission() == nil {
				t.Fatal("transient failure resurrected invalid proof")
			}
			f.err, f.source, f.status = nil, true, serveSnapshot(18443, false)
			if err := g.verify(t.Context()); err != nil || g.admission() != nil {
				t.Fatal("fresh safe proof did not restore admission")
			}
		})
	}
}

type inspectorFunc func(context.Context) ([]byte, bool, error)

func (f inspectorFunc) Inspect(ctx context.Context) (ServeEvidence, error) {
	status, complete, err := f(ctx)
	return ServeEvidence{Status: status, Complete: complete, NodeAddresses: []netip.Addr{netip.MustParseAddr("100.64.0.1")}}, err
}

func TestSlowRefreshNeverBlocksRequestsAndJoinsOnCancel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := testRemoteGate(&fixtureServe{status: serveSnapshot(18443, false), source: true})
		if err := g.verify(t.Context()); err != nil {
			t.Fatal(err)
		}
		entered := make(chan struct{})
		g.inspector = inspectorFunc(func(ctx context.Context) ([]byte, bool, error) {
			close(entered)
			<-ctx.Done()
			return nil, false, ctx.Err()
		})
		ctx, cancel := context.WithCancel(t.Context())
		done := g.start(ctx)
		synctest.Wait()
		time.Sleep(serveRefreshInterval)
		<-entered
		handler := protectIngress("127.0.0.1:18443", "https://gul.tail123.ts.net", g, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		}))
		for range 20 {
			req := httptest.NewRequest(http.MethodGet, "https://gul.tail123.ts.net/", nil)
			req.Host = "gul.tail123.ts.net"
			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, req)
			if recorder.Code != http.StatusNoContent {
				t.Fatalf("cached request blocked by refresh: %d", recorder.Code)
			}
		}
		cancel()
		<-done
		synctest.Wait()
	})
}

func TestFunnelHeaderPresenceAlwaysForbiddenWithoutInspection(t *testing.T) {
	for _, goodProof := range []bool{false, true} {
		f := &fixtureServe{status: serveSnapshot(18443, false), source: true}
		g := testRemoteGate(f)
		if goodProof {
			if err := g.verify(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
		handler := protectIngress("127.0.0.1:18443", "https://gul.tail123.ts.net", g, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			t.Fatal("Funnel reached protected handler")
		}))
		for _, value := range []string{"?1", "", "false", "anything"} {
			for _, name := range []string{"Tailscale-Funnel-Request", "tailscale-funnel-request"} {
				req := httptest.NewRequest(http.MethodGet, "https://gul.tail123.ts.net/", nil)
				req.Header[name] = []string{value}
				recorder := httptest.NewRecorder()
				handler.ServeHTTP(recorder, req)
				if recorder.Code != http.StatusForbidden || recorder.Header().Get("Cache-Control") != "no-store" {
					t.Fatalf("header %q=%q: %d %v", name, value, recorder.Code, recorder.Header())
				}
			}
		}
		expected := 0
		if goodProof {
			expected = 1
		}
		if f.calls != expected {
			t.Fatalf("request invoked inspector: %d", f.calls)
		}
	}
}

func TestHostStopJoinsOwnedServeWorker(t *testing.T) {
	c := config(t)
	c.TailnetHost = "gul.tail123.ts.net:443"
	f := &fixtureServe{status: serveSnapshot(c.Port, false), source: true}
	c.ServeInspector = f
	h := started(t, c)
	done := h.remoteDone
	if done == nil {
		t.Fatal("host did not start Serve worker")
	}
	if err := h.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	default:
		t.Fatal("host returned before Serve worker exited")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.calls != 1 {
		t.Fatalf("unexpected inspection count: %d", f.calls)
	}
}
