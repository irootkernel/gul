package engine

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	session "github.com/rootkernel/gul/internal/controller/model"
	"github.com/rootkernel/gul/internal/provider"
	"github.com/rootkernel/gul/internal/provider/observation"
)

type failedHistory struct {
	testProvider
	entered chan struct{}
}

func (p *failedHistory) Timeline(ctx context.Context, b provider.Bound, after string) (provider.Timeline, error) {
	select {
	case p.entered <- struct{}{}:
	default:
	}
	<-ctx.Done()
	return provider.Timeline{}, ctx.Err()
}
func TestBlockedHistoryDoesNotDelayFreshAuthority(t *testing.T) {
	r := repo("one")
	p := &failedHistory{entered: make(chan struct{}, 1)}
	e := New(r, p, testAuthority{}, nil)
	if err := e.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer stopEngine(t, e)
	select {
	case <-p.entered:
	case <-time.After(time.Second):
		t.Fatal("history did not start")
	}
	e.mu.Lock()
	a := e.actors[key("owner", "one")]
	e.mu.Unlock()
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	s, _, err := e.resyncScope(ctx, a, nil, "", observation.Run|observation.Interaction)
	if err != nil || s.Health != "READY" {
		t.Fatal("history blocked authority", s, err)
	}
}

type rejectedPage struct{ testProvider }

func (*rejectedPage) Timeline(context.Context, provider.Bound, string) (provider.Timeline, error) {
	return provider.Timeline{}, errors.New("history failure")
}
func TestHistoryFailureHasIndependentStatusAndCheckpoint(t *testing.T) {
	r := repo("one")
	e := New(r, &rejectedPage{}, testAuthority{}, nil)
	a := &actor{binding: session.Binding{SubjectID: "owner", ID: "one"}}
	_, b, err := e.resync(t.Context(), a, nil, "4")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = e.historyPages(t.Context(), a, b); err == nil {
		t.Fatal("history failure disappeared")
	}
	s, _ := r.Get(t.Context(), "owner", "one")
	if s.Health != "READY" || s.HistoryStatus != "degraded" || s.EventCursor != "4" || s.TimelineCursor != "0" {
		t.Fatal(s)
	}
}
func TestUsageOnlyCommitDoesNotReadRunCardsOrTimeline(t *testing.T) {
	r := repo("one")
	p := &testProvider{}
	e := New(r, p, testAuthority{}, nil)
	a := &actor{binding: session.Binding{SubjectID: "owner", ID: "one"}}
	if _, _, err := e.resync(t.Context(), a, nil, ""); err != nil {
		t.Fatal(err)
	}
	p.mu.Lock()
	p.trace = map[string][]string{}
	p.mu.Unlock()
	if _, _, err := e.resyncScope(t.Context(), a, []provider.Activity{{Cursor: "4", Kind: "UsageReported", At: time.Now()}}, "4", 0); err != nil {
		t.Fatal(err)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.trace["one"]) != 0 {
		t.Fatal("usage caused provider resync", p.trace)
	}
}
func TestForegroundPreemptsFullPoolBeforeReplacementAndKeepsCap(t *testing.T) {
	ids := []string{"a", "b", "c", "d", "e", "f", "g"}
	r := repo(ids...)
	p := &testProvider{active: true}
	e := New(r, p, testAuthority{}, nil)
	if err := e.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer stopEngine(t, e)
	eventually(t, 2*time.Second, func() bool { p.mu.Lock(); defer p.mu.Unlock(); return p.streams == 6 })
	e.mu.Lock()
	waiting := ""
	for _, id := range ids {
		if e.leases[key("owner", id)] == nil {
			waiting = id
		}
	}
	e.mu.Unlock()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	if err := e.Focus(ctx, "owner", "browser", []string{waiting}, true); err != nil {
		t.Fatal(err)
	}
	eventually(t, 2*time.Second, func() bool { e.mu.Lock(); defer e.mu.Unlock(); return e.leases[key("owner", waiting)] != nil })
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.maxStreams > 6 {
		t.Fatal("transient stream overflow", p.maxStreams)
	}
}
func TestAllocationPriorityFairnessAndForegroundLeases(t *testing.T) {
	e := New(repo(), nil, nil, nil)
	now := time.Now()
	for n := 0; n < 8; n++ {
		id := fmt.Sprintf("s%d", n)
		s := Summary{SubjectID: "owner", ID: id, Snapshot: provider.Snapshot{Active: true}}
		e.candidates[key("owner", id)] = candidate{s, now.Add(time.Duration(n) * time.Second)}
	}
	e.mu.Lock()
	e.rebalance(now)
	if !e.desired[key("owner", "s0")] || e.desired[key("owner", "s7")] {
		t.Fatal("unstable ordering")
	}
	e.mu.Unlock()
	a := &actor{binding: session.Binding{SubjectID: "owner", ID: "s0"}}
	_, release, ok := e.acquire(t.Context(), a)
	if !ok {
		t.Fatal("missing lease")
	}
	defer release()
	e.mu.Lock()
	l := e.leases[key("owner", "s0")]
	l.since = now.Add(-9 * time.Second)
	c := e.candidates[key("owner", "s0")]
	c.observed = now.Add(-time.Minute)
	e.candidates[key("owner", "s0")] = c
	e.rebalance(now)
	if e.desired[key("owner", "s0")] {
		t.Fatal("background lease did not rotate")
	}
	e.focus["browser"] = focus{subject: "owner", ids: map[string]bool{"s0": true}, expires: now.Add(time.Minute)}
	e.rebalance(now)
	if !e.desired[key("owner", "s0")] {
		t.Fatal("foreground did not preempt")
	}
	e.rebalance(now.Add(30 * time.Second))
	if !e.desired[key("owner", "s0")] {
		t.Fatal("valid fitting foreground lease was displaced")
	}
	e.mu.Unlock()
}

type successfulHistory struct {
	testProvider
	read chan struct{}
}

func (p *successfulHistory) Timeline(context.Context, provider.Bound, string) (provider.Timeline, error) {
	p.read <- struct{}{}
	return provider.Timeline{Head: "1"}, nil
}

func TestSuccessfulHistoryInvalidationDoesNotUseRetryBackoff(t *testing.T) {
	r := repo("one")
	p := &successfulHistory{read: make(chan struct{}, 2)}
	e := New(r, p, testAuthority{}, nil)
	a := &actor{binding: session.Binding{SubjectID: "owner", ID: "one"}, historyWake: make(chan provider.Bound, 1)}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); e.historyLoop(ctx, a) }()
	defer func() { cancel(); <-done }()
	e.scheduleHistory(a, provider.Bound{Binding: a.binding})
	select {
	case <-p.read:
	case <-time.After(time.Second):
		t.Fatal("initial history did not start")
	}
	eventually(t, time.Second, func() bool { s, _ := r.Get(t.Context(), "owner", "one"); return s.HistoryStatus == "ready" })
	e.scheduleHistory(a, provider.Bound{Binding: a.binding})
	select {
	case <-p.read:
	case <-time.After(time.Second):
		t.Fatal("successful invalidation waited for failure backoff")
	}
}

type partiallyCachedRepo struct{ *testRepo }

func (r *partiallyCachedRepo) Conversation(context.Context, string, string, string, string, int) (Page, error) {
	return Page{Items: []provider.Item{{Cursor: "1", Text: "cached earlier answer"}}}, nil
}

func TestClosurePreservesExplicitRecoveryOfPartiallyCachedFinalResponse(t *testing.T) {
	r := &partiallyCachedRepo{repo("closed")}
	s := r.states["closed"]
	s.HistoryStatus, s.TimelineCursor = "ready", "1"
	r.states["closed"] = s
	p := &closedPagedProvider{}
	e := New(r, p, testAuthority{}, nil)
	a := &actor{binding: session.Binding{SubjectID: "owner", ID: "closed"}}
	_, b, err := e.resyncScope(t.Context(), a, nil, "", observation.Run|observation.Timeline)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = e.historyPages(t.Context(), a, b); err != nil {
		t.Fatal(err)
	}
	p.mu.Lock()
	for _, call := range p.trace["closed"] {
		if len(call) >= 9 && call[:9] == "timeline:" {
			t.Fatal("closure started background history", call)
		}
	}
	p.mu.Unlock()
	page, err := e.Conversation(t.Context(), "owner", "closed", "", "", 3)
	if err != nil || len(page.Items) != 3 || page.Items[0].Cursor != "1200" {
		t.Fatal("final answer hidden behind nonempty stale cache", page, err)
	}
	if r.commits != 1 {
		t.Fatal("explicit closed recovery rewrote retained cache", r.commits)
	}
}

func TestRevokedBackgroundKeepsItsObservationDeadline(t *testing.T) {
	ids := []string{"a", "b", "c", "d", "e", "f", "g"}
	p := &testProvider{active: true}
	e := New(repo(ids...), p, testAuthority{}, nil)
	if err := e.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer stopEngine(t, e)
	eventually(t, time.Second, func() bool { p.mu.Lock(); defer p.mu.Unlock(); return p.streams == 6 })
	e.mu.Lock()
	old := map[string]bool{}
	waiting := ""
	for _, id := range ids {
		old[id] = e.leases[key("owner", id)] != nil
		if !old[id] {
			waiting = id
		}
	}
	e.mu.Unlock()
	if err := e.Focus(t.Context(), "owner", "browser", []string{waiting}, true); err != nil {
		t.Fatal(err)
	}
	e.mu.Lock()
	revoked := ""
	for id, leased := range old {
		if leased && !e.desired[key("owner", id)] {
			revoked = id
		}
	}
	e.mu.Unlock()
	if revoked == "" {
		t.Fatal("no background lease revoked")
	}
	eventually(t, 6*time.Second, func() bool { p.mu.Lock(); defer p.mu.Unlock(); return p.calls[revoked] >= 2 })
}

type variableObservation struct {
	testProvider
	muCalls sync.Mutex
	count   int
	fail    bool
	done    chan time.Time
}

func (p *variableObservation) Snapshot(ctx context.Context, b provider.Bound) (provider.Snapshot, error) {
	p.muCalls.Lock()
	p.count++
	n := p.count
	p.muCalls.Unlock()
	defer func() { p.done <- time.Now() }()
	if n > 1 {
		timer := time.NewTimer(4500 * time.Millisecond)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return provider.Snapshot{}, ctx.Err()
		case <-timer.C:
		}
		if p.fail {
			return provider.Snapshot{}, errors.New("slow failed observation")
		}
	}
	return p.testProvider.Snapshot(ctx, b)
}

func TestOverflowCompletesFastThenSlowAttemptsWithinTenSeconds(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(fmt.Sprint("failure=", fail), func(t *testing.T) {
			t.Parallel()
			p := &variableObservation{testProvider: testProvider{active: true}, fail: fail, done: make(chan time.Time, 8)}
			e := New(repo("one"), p, testAuthority{}, nil)
			for range cap(e.streams) {
				e.streams <- struct{}{}
			}
			if err := e.Start(t.Context()); err != nil {
				t.Fatal(err)
			}
			defer stopEngine(t, e)
			var first time.Time
			select {
			case first = <-p.done:
			case <-time.After(time.Second):
				t.Fatal("initial fast attempt absent")
			}
			select {
			case second := <-p.done:
				if gap := second.Sub(first); gap > 10250*time.Millisecond {
					t.Fatal("overflow completion missed deadline", gap)
				}
			case <-time.After(10500 * time.Millisecond):
				t.Fatal("slow attempt did not complete by deadline")
			}
		})
	}
}

func TestBlockingReadinessFailuresKeepObservationCompletionDeadline(t *testing.T) {
	t.Parallel()
	done := make(chan time.Time, 4)
	r := repo("one")
	e := New(r, &testProvider{}, testAuthority{}, func(ctx context.Context) error {
		<-ctx.Done()
		done <- time.Now()
		return ctx.Err()
	})
	if err := e.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer stopEngine(t, e)
	var first time.Time
	select {
	case first = <-done:
	case <-time.After(5250 * time.Millisecond):
		t.Fatal("initial readiness exceeded observation budget")
	}
	select {
	case second := <-done:
		if gap := second.Sub(first); gap > 10250*time.Millisecond {
			t.Fatal("failed observation completion missed deadline", gap)
		}
	case <-time.After(10500 * time.Millisecond):
		t.Fatal("failure handling blocked the next observation")
	}
	s, _ := r.Get(t.Context(), "owner", "one")
	if s.Health != "OFFLINE" {
		t.Fatal("readiness failure lost its health classification", s)
	}
}

type blockedFailureRead struct{ *testRepo }

func (*blockedFailureRead) Get(ctx context.Context, _, _ string) (Summary, error) {
	<-ctx.Done()
	return Summary{}, ctx.Err()
}

func TestFailureBookkeepingBoundsLocalReadsWithoutReadinessRetry(t *testing.T) {
	e := New(&blockedFailureRead{repo("one")}, nil, nil, func(context.Context) error {
		t.Fatal("failure handling retried readiness")
		return nil
	})
	a := &actor{binding: session.Binding{SubjectID: "owner", ID: "one"}}
	done := make(chan struct{})
	go func() { e.failure(t.Context(), a, errNotReady); close(done) }()
	select {
	case <-done:
	case <-time.After(1250 * time.Millisecond):
		t.Fatal("local failure read exceeded its budget")
	}
}

type settlingProvider struct{ testProvider }

func (*settlingProvider) AggregateState(context.Context, provider.Bound) (provider.AggregateState, error) {
	return provider.AggregateState{Attention: true}, nil
}

func TestSettlingWatchReturnsToBoundedPollingInsteadOfIdleWait(t *testing.T) {
	r := repo("one")
	p := &settlingProvider{}
	e := New(r, p, testAuthority{}, nil)
	a := &actor{binding: session.Binding{SubjectID: "owner", ID: "one"}}
	current := r.states["one"]
	current.Snapshot.Attention = true
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	if err := e.watch(ctx, a, provider.Bound{Binding: a.binding}, current); !errors.Is(err, observation.ErrRefresh) {
		t.Fatal("settlement fell into idle scheduling", err)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.streams != 0 {
		t.Fatal("settlement retained a stream", p.streams)
	}
}
