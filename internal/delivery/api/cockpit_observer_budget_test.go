package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/auth"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/domain"
)

// budgetResolver counts requests that passed the browser budget. It blocks
// while block is open so concurrent admission can be observed.
type budgetResolver struct {
	t       *testing.T
	mu      sync.Mutex
	calls   map[domain.ToolID]int
	active  int
	block   chan struct{}
	entered chan domain.ToolID
	// deadlines records each call's remaining context deadline; -1 is none.
	deadlines []time.Duration
}

func newBudgetResolver(t *testing.T) *budgetResolver {
	return &budgetResolver{t: t, calls: map[domain.ToolID]int{}, entered: make(chan domain.ToolID, 64)}
}

func (r *budgetResolver) resolve(ctx context.Context, tool domain.ToolID, _ string, _ bool) (router.Target, error) {
	r.mu.Lock()
	r.calls[tool]++
	r.active++
	block := r.block
	defer func() { r.mu.Lock(); r.active--; r.mu.Unlock() }()
	if deadline, ok := ctx.Deadline(); ok {
		r.deadlines = append(r.deadlines, time.Until(deadline))
	} else {
		r.deadlines = append(r.deadlines, -1)
	}
	r.mu.Unlock()
	r.entered <- tool
	if block != nil {
		select {
		case <-block:
		case <-ctx.Done():
		}
	}
	return router.Target{}, errors.New("budget fixture resolver")
}

// wait returns the tool of the next call to reach the resolver, failing the
// test instead of hanging when the call was refused.
func (r *budgetResolver) wait() domain.ToolID {
	r.t.Helper()
	select {
	case tool := <-r.entered:
		return tool
	case <-time.After(5 * time.Second):
		r.t.Fatal("no call reached the resolver")
		return ""
	}
}

func (r *budgetResolver) lastDeadline() time.Duration {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.deadlines[len(r.deadlines)-1]
}

func (r *budgetResolver) count(tool domain.ToolID) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.calls[tool]
}

type budgetHarness struct {
	t        *testing.T
	f        *authFixture
	resolver *budgetResolver
	routes   http.Handler
	now      time.Time
	mu       sync.Mutex
}

func newBudgetHarness(t *testing.T) *budgetHarness {
	t.Helper()
	h := &budgetHarness{t: t, f: newAuthFixture(t, true), resolver: newBudgetResolver(t), now: time.Now()}
	h.f.boundary.now = func() time.Time {
		h.mu.Lock()
		defer h.mu.Unlock()
		return h.now
	}
	routes, err := NewAuthenticatedRoutes(h.f.boundary, FeatureHandlers{Cockpit: router.New(h.resolver.resolve)})
	if err != nil {
		t.Fatal(err)
	}
	h.routes = routes
	return h
}

// block makes resolver calls wait until the returned function runs. Cleanup
// runs it too, so a failed test never leaves handlers blocked.
func (h *budgetHarness) block() func() {
	ch := make(chan struct{})
	h.resolver.mu.Lock()
	h.resolver.block = ch
	h.resolver.mu.Unlock()
	release := sync.OnceFunc(func() { close(ch) })
	h.t.Cleanup(release)
	return release
}

// recv bounds a wait for a handler's response.
func (h *budgetHarness) recv(ch <-chan *httptest.ResponseRecorder) *httptest.ResponseRecorder {
	h.t.Helper()
	select {
	case out := <-ch:
		return out
	case <-time.After(5 * time.Second):
		h.t.Fatal("no response")
		return nil
	}
}

func (h *budgetHarness) advance(d time.Duration) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.now = h.now.Add(d)
}

func (h *budgetHarness) session() auth.Credentials {
	h.t.Helper()
	creds, err := h.f.boundary.Sessions.Issue(h.t.Context(), "owner")
	if err != nil {
		h.t.Fatal(err)
	}
	return creds
}

// holdStreams fills the session's three stream slots, as the shell Events
// stream and two Watches would. The returned function releases them.
func (h *budgetHarness) holdStreams(creds auth.Credentials) func() {
	h.t.Helper()
	ctx := budgetContext(h.t, h.f, creds.Token)
	var releases []func()
	for range 3 {
		release, err := h.f.boundary.reserveStream(ctx)
		if err != nil {
			h.t.Fatal(err)
		}
		releases = append(releases, release)
	}
	release := func() {
		for _, release := range releases {
			release()
		}
	}
	h.t.Cleanup(release)
	return release
}

// drainMutations spends the session's two mutation tokens. The harness clock
// is frozen, so the bucket stays empty.
func (h *budgetHarness) drainMutations(creds auth.Credentials) {
	h.t.Helper()
	for range 3 {
		h.post(h.t.Context(), creds, cockpitInvokePath, haepariWait, nil)
	}
	if out := h.post(h.t.Context(), creds, cockpitInvokePath, haepariWait, nil); !exhausted(out) || strings.Contains(out.Body.String(), "stream limit") {
		h.t.Fatalf("mutation bucket not drained: %d %s", out.Code, out.Body)
	}
}

func (h *budgetHarness) post(ctx context.Context, creds auth.Credentials, path, body string, header http.Header) *httptest.ResponseRecorder {
	req := authenticatedPost(ctx, cockpitTestRemote, path, body, creds)
	for name, values := range header {
		req.Header[name] = values
	}
	out := httptest.NewRecorder()
	h.routes.ServeHTTP(out, WithVerifiedServe(req))
	return out
}

func (h *budgetHarness) invoke(creds auth.Credentials, body string) int {
	return h.post(h.t.Context(), creds, cockpitInvokePath, body, nil).Code
}

// exhausted reports Gul's own budget refusal: 429 with a Connect body.
func exhausted(out *httptest.ResponseRecorder) bool {
	var body struct{ Code string }
	return out.Code == http.StatusTooManyRequests && json.Unmarshal(out.Body.Bytes(), &body) == nil && body.Code == "resource_exhausted"
}

func (h *budgetHarness) window(creds auth.Credentials) *sessionBudget {
	h.t.Helper()
	key, err := h.f.boundary.productKey(budgetContext(h.t, h.f, creds.Token))
	if err != nil {
		h.t.Fatal(err)
	}
	h.f.boundary.mu.Lock()
	defer h.f.boundary.mu.Unlock()
	return h.f.boundary.productWindows[key]
}

func (h *budgetHarness) observerCounts(creds auth.Credentials, tool domain.ToolID) (session, process int) {
	h.t.Helper()
	window := h.window(creds)
	h.f.boundary.mu.Lock()
	defer h.f.boundary.mu.Unlock()
	if window != nil {
		session = window.observerReads
	}
	return session, h.f.boundary.observerReads[tool]
}

const (
	haepariRead   = `{"tool":"haepari","operation":"jobs.list","arguments":{"query":{"limit":"100"}}}`
	haepariWait   = `{"tool":"haepari","operation":"changes.wait"}`
	mulgaeRunList = `{"tool":"mulgae","workspace":"ws","operation":"runs list","cli":{"Limit":20}}`
)

// TestCockpitObserverReadBudget covers the read-bucket charge (EE F1(b)) and
// the observer-read reservation (rv1 N1, rv2 F1, EE D1).
func TestCockpitObserverReadBudget(t *testing.T) {
	t.Run("ReadsUseTheReadBucket", func(t *testing.T) {
		h := newBudgetHarness(t)
		creds := h.session()
		// 1: twenty sequential reads in one second. The mutation bucket
		// (burst 2) would refuse the third.
		for i := range 20 {
			if out := h.post(t.Context(), creds, cockpitInvokePath, haepariRead, nil); exhausted(out) {
				t.Fatalf("observer read %d refused: %s", i, out.Body)
			}
		}
		if got := h.resolver.count(domain.ToolHaepari); got != 20 {
			t.Fatalf("%d reads reached the router", got)
		}
		// 2: the mutation tokens were untouched.
		for i := range 2 {
			if out := h.post(t.Context(), creds, cockpitInvokePath, haepariWait, nil); exhausted(out) {
				t.Fatalf("non-admitted Invoke %d refused: %s", i, out.Body)
			}
		}
		if out := h.post(t.Context(), creds, cockpitInvokePath, haepariWait, nil); !exhausted(out) {
			t.Fatalf("third non-admitted Invoke in one second: %d %s", out.Code, out.Body)
		}
		// 8: ListWorkspaceRefs is a read (the List prefix): it passes with the
		// mutation bucket empty. The router has no hook, so it is denied.
		if out := h.post(t.Context(), creds, cockpitListWorkspaceRefsPath, `{}`, nil); out.Code != http.StatusForbidden {
			t.Fatalf("ListWorkspaceRefs with an empty mutation bucket: %d %s", out.Code, out.Body)
		}
	})

	t.Run("NoStreamSlot", func(t *testing.T) {
		h := newBudgetHarness(t)
		creds := h.session()
		h.holdStreams(creds)
		// 3 and 7: observer reads need no stream slot. A Haepari read carries
		// the 10 s boundary deadline; a Mulgae read keeps its runner deadline.
		if out := h.post(t.Context(), creds, cockpitInvokePath, haepariRead, nil); exhausted(out) {
			t.Fatalf("Haepari read with three streams open: %s", out.Body)
		}
		if got := h.resolver.lastDeadline(); got <= 9*time.Second || got > 10*time.Second {
			t.Fatalf("Haepari read deadline %s", got)
		}
		if out := h.post(t.Context(), creds, cockpitInvokePath, mulgaeRunList, nil); exhausted(out) {
			t.Fatalf("Mulgae read with three streams open: %s", out.Body)
		}
		if got := h.resolver.lastDeadline(); got != -1 && got <= 10*time.Second {
			t.Fatalf("Mulgae read got a boundary deadline: %s", got)
		}
		if out := h.post(t.Context(), creds, cockpitInvokePath, haepariWait, nil); !exhausted(out) ||
			!strings.Contains(out.Body.String(), "stream limit") {
			t.Fatalf("non-admitted Invoke with three streams open: %d %s", out.Code, out.Body)
		}
	})

	t.Run("NonAdmittedShapesKeepTheStreamSlot", func(t *testing.T) {
		// 4 and 6: each shape needs a stream slot, so it is refused while the
		// session's three are held, and it takes no observer reservation. A
		// fresh session per shape keeps the mutation bucket full.
		mulgae := func(extra string) string {
			return `{"tool":"mulgae","workspace":"ws","operation":"runs list","cli":{"Limit":20}` + extra + `}`
		}
		haepari := func(extra string) string {
			return `{"tool":"haepari","operation":"jobs.list"` + extra + `}`
		}
		worktree := `"worktree_ref":"aq:git:worktree:` + strings.Repeat("a", 64) + `"`
		upload := http.Header{cockpitStreamHeader: {haepari("")}}
		h := newBudgetHarness(t)
		for _, tc := range []struct {
			name, body string
			header     http.Header
		}{
			{"unknown operation", `{"tool":"haepari","operation":"submit"}`, nil},
			{"changes.wait", haepariWait, nil},
			{"Haepari workspace", haepari(`,"workspace":"ws"`), nil},
			{"Haepari worktree", haepari(`,` + worktree), nil},
			{"Haepari cli", haepari(`,"cli":{}`), nil},
			{"Haepari plan", haepari(`,"plan":{}`), nil},
			{"Haepari confirmed", haepari(`,"confirmed":true`), nil},
			{"Haepari confirmation", haepari(`,"confirmation":"c"`), nil},
			{"Haepari recover", haepari(`,"recover":true`), nil},
			{"Haepari key", haepari(`,"key":"00000000-0000-4000-8000-000000000000"`), nil},
			{"Haepari body", haepari(`,"arguments":{"body":{"x":1}}`), nil},
			{"Haepari headers", haepari(`,"arguments":{"headers":{"x":"y"}}`), nil},
			{"upload stream", "payload", upload},
			{"Mulgae unknown", `{"tool":"mulgae","workspace":"ws","operation":"review","cli":{}}`, nil},
			{"Mulgae no project", `{"tool":"mulgae","operation":"runs list","cli":{}}`, nil},
			{"Mulgae plan", mulgae(`,"plan":{}`), nil},
			{"Mulgae confirmed", mulgae(`,"confirmed":true`), nil},
			{"Mulgae key", mulgae(`,"key":"00000000-0000-4000-8000-000000000000"`), nil},
			{"Mulgae arguments", mulgae(`,"arguments":{"query":{"limit":"1"}}`), nil},
			{"Podway read", `{"tool":"podway","workspace":"ws","operation":"archive list",` + worktree + `}`, nil},
			{"Gaori read", `{"tool":"gaori","workspace":"ws","operation":"runs stats","cli":{"CommandID":"c"}}`, nil},
			{"Sanho read", `{"tool":"sanho","workspace":"ws","operation":"status",` + worktree + `}`, nil},
		} {
			creds := h.session()
			release := h.holdStreams(creds)
			if out := h.post(t.Context(), creds, cockpitInvokePath, tc.body, tc.header); !exhausted(out) ||
				!strings.Contains(out.Body.String(), "stream limit") {
				t.Errorf("%s passed without a stream slot: %d %s", tc.name, out.Code, out.Body)
			}
			for _, tool := range []domain.ToolID{domain.ToolHaepari, domain.ToolMulgae} {
				if session, process := h.observerCounts(creds, tool); session != 0 || process != 0 {
					t.Errorf("%s took a %s observer reservation", tc.name, tool)
				}
			}
			release()
		}
		if calls := h.resolver.count(domain.ToolHaepari) + h.resolver.count(domain.ToolMulgae); calls != 0 {
			t.Fatalf("%d refused requests reached the router", calls)
		}
	})

	t.Run("EveryMulgaeReadIsObserved", func(t *testing.T) {
		// 5: every admitted Mulgae read is charged to the read bucket (the
		// mutation bucket is empty) and takes an observer reservation while
		// it runs.
		h := newBudgetHarness(t)
		creds := h.session()
		h.holdStreams(creds)
		h.drainMutations(creds)
		for _, id := range contracts.MulgaeReadIDs() {
			body := `{"tool":"mulgae","workspace":"ws","operation":"` + id + `","cli":{}}`
			if id == "read-finding" || id == "read-report" {
				// Mac-only reads pass the budget and are then denied on this
				// remote ingress before resolution.
				if out := h.post(t.Context(), creds, cockpitInvokePath, body, nil); out.Code != http.StatusForbidden {
					t.Fatalf("%s: %d %s", id, out.Code, out.Body)
				}
				continue
			}
			release := h.block()
			done := make(chan *httptest.ResponseRecorder, 1)
			go func() { done <- h.post(t.Context(), creds, cockpitInvokePath, body, nil) }()
			h.resolver.wait()
			if session, process := h.observerCounts(creds, domain.ToolMulgae); session != 1 || process != 1 {
				t.Fatalf("%s reservation: session=%d tool=%d", id, session, process)
			}
			release()
			if out := h.recv(done); exhausted(out) {
				t.Fatalf("%s refused: %s", id, out.Body)
			}
		}
		if session, process := h.observerCounts(creds, domain.ToolMulgae); session != 0 || process != 0 {
			t.Fatalf("reservations leaked: session=%d tool=%d", session, process)
		}
	})

	t.Run("PerSessionBound", func(t *testing.T) {
		// 9: three Watch streams open; five concurrent blocked reads.
		h := newBudgetHarness(t)
		creds := h.session()
		h.holdStreams(creds)
		release := h.block()
		results := make(chan *httptest.ResponseRecorder, 5)
		for range 5 {
			go func() { results <- h.post(t.Context(), creds, cockpitInvokePath, haepariRead, nil) }()
		}
		for range 3 {
			if out := h.recv(results); !exhausted(out) || !strings.Contains(out.Body.String(), "observer read limit") {
				t.Fatalf("over the per-session bound: %d %s", out.Code, out.Body)
			}
		}
		for range 2 {
			h.resolver.wait()
		}
		if session, process := h.observerCounts(creds, domain.ToolHaepari); session != 2 || process != 2 {
			t.Fatalf("in flight: session=%d tool=%d", session, process)
		}
		release()
		for range 2 {
			if out := h.recv(results); exhausted(out) {
				t.Fatalf("admitted read refused: %s", out.Body)
			}
		}
		if got := h.resolver.count(domain.ToolHaepari); got != 2 {
			t.Fatalf("%d reads reached the router", got)
		}
	})

	t.Run("PerToolBound", func(t *testing.T) {
		// 10: three sessions with two blocked reads each; four reach the
		// router across the process. The bound is per tool.
		h := newBudgetHarness(t)
		release := h.block()
		sessions := []auth.Credentials{h.session(), h.session(), h.session()}
		results := make(chan *httptest.ResponseRecorder, 6)
		for i, creds := range sessions {
			for range 2 {
				go func() { results <- h.post(t.Context(), creds, cockpitInvokePath, haepariRead, nil) }()
			}
			if i < 2 {
				for range 2 {
					h.resolver.wait()
				}
			}
		}
		for range 2 {
			if out := h.recv(results); !exhausted(out) {
				t.Fatalf("over the per-tool bound: %d %s", out.Code, out.Body)
			}
		}
		if _, process := h.observerCounts(sessions[0], domain.ToolHaepari); process != 4 {
			t.Fatalf("Haepari reads in flight: %d", process)
		}
		mulgae := make(chan *httptest.ResponseRecorder, 1)
		go func() { mulgae <- h.post(t.Context(), h.session(), cockpitInvokePath, mulgaeRunList, nil) }()
		if tool := h.resolver.wait(); tool != domain.ToolMulgae {
			t.Fatalf("entered %s", tool)
		}
		release()
		for range 4 {
			if out := h.recv(results); exhausted(out) {
				t.Fatalf("admitted read refused: %s", out.Body)
			}
		}
		if out := h.recv(mulgae); exhausted(out) {
			t.Fatalf("Mulgae read refused by the Haepari bound: %s", out.Body)
		}
		if got := h.resolver.count(domain.ToolHaepari); got != 4 {
			t.Fatalf("%d Haepari reads reached the router", got)
		}
	})

	t.Run("ReleaseCancelAndSweep", func(t *testing.T) {
		// 11: a returned or cancelled read releases its reservation, and a
		// window holding one survives the idle sweep.
		h := newBudgetHarness(t)
		creds := h.session()
		release := h.block()
		first := make(chan *httptest.ResponseRecorder, 1)
		go func() { first <- h.post(t.Context(), creds, cockpitInvokePath, haepariRead, nil) }()
		h.resolver.wait()
		cancelled, cancel := context.WithCancel(t.Context())
		second := make(chan *httptest.ResponseRecorder, 1)
		go func() { second <- h.post(cancelled, creds, cockpitInvokePath, haepariRead, nil) }()
		h.resolver.wait()
		if out := h.post(t.Context(), creds, cockpitInvokePath, haepariRead, nil); !exhausted(out) {
			t.Fatalf("third read in one session: %d", out.Code)
		}
		// The idle sweep runs on another session's request two minutes later.
		h.advance(2 * time.Minute)
		if out := h.post(t.Context(), h.session(), cockpitListWorkspaceRefsPath, `{}`, nil); out.Code != http.StatusForbidden {
			t.Fatalf("sweep trigger: %d", out.Code)
		}
		if h.window(creds) == nil {
			t.Fatal("the idle sweep dropped a window holding observer reads")
		}
		cancel()
		h.recv(second)
		h.resolver.mu.Lock()
		h.resolver.block = nil
		h.resolver.mu.Unlock()
		if out := h.post(t.Context(), creds, cockpitInvokePath, haepariRead, nil); exhausted(out) {
			t.Fatalf("a cancelled read kept its reservation: %s", out.Body)
		}
		h.resolver.wait()
		if session, process := h.observerCounts(creds, domain.ToolHaepari); session != 1 || process != 1 {
			t.Fatalf("one blocked read: session=%d tool=%d", session, process)
		}
		release()
		if out := h.recv(first); exhausted(out) {
			t.Fatalf("first read: %s", out.Body)
		}
		if session, process := h.observerCounts(creds, domain.ToolHaepari); session != 0 || process != 0 {
			t.Fatalf("reservations did not balance: session=%d tool=%d", session, process)
		}
	})
}
