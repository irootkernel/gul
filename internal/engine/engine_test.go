package engine

import (
	"context"
	"errors"
	"io"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	session "github.com/rootkernel/gul/internal/controller/model"
	"github.com/rootkernel/gul/internal/provider"
)

type testRepo struct {
	mu           sync.Mutex
	states       map[string]Summary
	fail         bool
	commits      int
	maxBatch     int
	eventCursors []string
}

func (r *testRepo) MarkRead(context.Context, string, string) (bool, error) { return false, nil }
func (r *testRepo) Bindings(context.Context) ([]session.Binding, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []session.Binding
	for _, s := range r.states {
		out = append(out, session.Binding{SubjectID: s.SubjectID, ID: s.ID, RunID: s.ID})
	}
	return out, nil
}
func (r *testRepo) Binding(_ context.Context, subject, id string) (session.Binding, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s, ok := r.states[id]
	if !ok || s.SubjectID != subject {
		return session.Binding{}, ErrNotFound
	}
	return session.Binding{SubjectID: subject, ID: id, RunID: id}, nil
}
func (r *testRepo) List(_ context.Context, subject string) ([]Summary, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []Summary{}
	for _, s := range r.states {
		if s.SubjectID == subject {
			out = append(out, s)
		}
	}
	return out, nil
}
func (r *testRepo) Get(_ context.Context, subject, id string) (Summary, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s, ok := r.states[id]
	if !ok || s.SubjectID != subject {
		return s, ErrNotFound
	}
	return s, nil
}
func (r *testRepo) Commit(_ context.Context, subject, id string, b Batch) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.fail {
		return errors.New("commit failed")
	}
	s := r.states[id]
	if b.HistoryOnly {
		s.TimelineCursor = b.TimelineCursor
		s.TimelineHead = b.TimelineHead
		s.HistoryStatus = b.HistoryStatus
		if s.Snapshot.Closed && s.HistoryStatus == "ready" {
			s.HistoryStatus = "pending"
		}
	} else {
		s.Snapshot = b.Snapshot
		s.Health = b.Health
		s.EventCursor = b.EventCursor
		if b.HistoryStatus != "" {
			s.HistoryStatus = b.HistoryStatus
		}
	}
	r.states[id] = s
	r.commits++
	r.maxBatch = max(r.maxBatch, len(b.Items))
	if !b.HistoryOnly {
		r.eventCursors = append(r.eventCursors, b.EventCursor)
	}
	return nil
}
func (r *testRepo) Conversation(context.Context, string, string, string, string, int) (Page, error) {
	return Page{}, nil
}
func (r *testRepo) Prune(context.Context, time.Time, time.Duration) error { return nil }

type testAuthority struct{}

func (testAuthority) Resolve(_ context.Context, b session.Binding) (provider.Bound, error) {
	return provider.Bound{Binding: b}, nil
}

type testProvider struct {
	mu                  sync.Mutex
	trace               map[string][]string
	calls               map[string]int
	broken              string
	active              bool
	streams, maxStreams int
}

func (p *testProvider) record(b provider.Bound, kind string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.trace == nil {
		p.trace = map[string][]string{}
		p.calls = map[string]int{}
	}
	p.trace[b.Binding.ID] = append(p.trace[b.Binding.ID], kind)
	if kind == "run" {
		p.calls[b.Binding.ID]++
	}
}
func (p *testProvider) Snapshot(ctx context.Context, b provider.Bound) (provider.Snapshot, error) {
	p.record(b, "run")
	if b.Binding.ID == p.broken {
		<-ctx.Done()
		return provider.Snapshot{}, ctx.Err()
	}
	return provider.Snapshot{Head: "1", Revision: 1, Mode: "read_only", Lifecycle: "RUN_LIFECYCLE_IDLE", Active: p.active, At: time.Now().UTC()}, nil
}
func (p *testProvider) Timeline(_ context.Context, b provider.Bound, after string) (provider.Timeline, error) {
	p.record(b, "timeline:"+after)
	return provider.Timeline{Head: "1"}, nil
}
func (p *testProvider) Cards(_ context.Context, b provider.Bound) ([]provider.Card, error) {
	p.record(b, "cards")
	return nil, nil
}
func (p *testProvider) Aggregate(_ context.Context, b provider.Bound) (bool, uint32, error) {
	p.record(b, "aggregate")
	return false, 0, nil
}
func (p *testProvider) ReadOriginal(context.Context, provider.Bound, provider.Artifact) ([]byte, error) {
	return nil, ErrInvalid
}
func (p *testProvider) Watch(ctx context.Context, b provider.Bound, after string) (provider.Stream, error) {
	p.record(b, "watch:"+after)
	p.mu.Lock()
	p.streams++
	p.maxStreams = max(p.maxStreams, p.streams)
	p.mu.Unlock()
	return &blockedStream{ctx: ctx, done: make(chan struct{}), provider: p}, nil
}

type blockedStream struct {
	ctx      context.Context
	done     chan struct{}
	once     sync.Once
	provider *testProvider
}

func (s *blockedStream) Receive() (provider.Event, error) {
	select {
	case <-s.ctx.Done():
		return provider.Event{}, s.ctx.Err()
	case <-s.done:
		return provider.Event{}, context.Canceled
	}
}
func (s *blockedStream) Close() error {
	s.once.Do(func() { close(s.done); s.provider.mu.Lock(); s.provider.streams--; s.provider.mu.Unlock() })
	return nil
}
func repo(ids ...string) *testRepo {
	r := &testRepo{states: map[string]Summary{}}
	for _, id := range ids {
		r.states[id] = Summary{SubjectID: "owner", ID: id, TimelineCursor: "0", EventCursor: "0", Health: "OFFLINE"}
	}
	return r
}
func eventually(t *testing.T, d time.Duration, check func() bool) {
	t.Helper()
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if check() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("condition did not become true")
}
func stopEngine(t *testing.T, e *Engine) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := e.Stop(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestBrokenSessionDoesNotGateSiblingAndResyncOrder(t *testing.T) {
	r := repo("good", "broken")
	p := &testProvider{broken: "broken"}
	e := New(r, p, testAuthority{}, nil)
	if err := e.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer stopEngine(t, e)
	eventually(t, time.Second, func() bool {
		s, _ := r.Get(t.Context(), "owner", "good")
		return s.Health == "READY" && s.HistoryStatus == "ready"
	})
	p.mu.Lock()
	trace := append([]string(nil), p.trace["good"]...)
	p.mu.Unlock()
	want := []string{"run", "cards", "aggregate", "timeline:0"}
	if len(trace) < len(want) {
		t.Fatal(trace)
	}
	for i := range want {
		if trace[i] != want[i] {
			t.Fatal("resync order", trace)
		}
	}
	s, _ := r.Get(t.Context(), "owner", "broken")
	if s.Health == "READY" {
		t.Fatal("broken sibling was admitted")
	}
}
func TestCommitFailurePublishesNoDeltaAndSameStampStillCommits(t *testing.T) {
	r := repo("one")
	p := &testProvider{}
	e := New(r, p, testAuthority{}, nil)
	a := &actor{binding: session.Binding{SubjectID: "owner", ID: "one"}}
	r.fail = true
	if _, _, err := e.resync(t.Context(), a, nil, ""); err == nil {
		t.Fatal("failed commit accepted")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if _, err := e.Hub.Read(ctx, "owner", 0); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("uncommitted delta published", err)
	}
	r.fail = false
	for range 2 {
		if _, _, err := e.resync(t.Context(), a, nil, ""); err != nil {
			t.Fatal(err)
		}
	}
	if r.commits != 2 {
		t.Fatal("stamp equality suppressed commit", r.commits)
	}
}
func TestClosedSessionsNeverCallProviderEvenWhenFocused(t *testing.T) {
	r := repo("closed")
	s := r.states["closed"]
	s.Snapshot.Closed = true
	r.states["closed"] = s
	p := &testProvider{}
	e := New(r, p, testAuthority{}, nil)
	if err := e.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer stopEngine(t, e)
	if err := e.Focus(t.Context(), "owner", "browser", []string{"closed"}, true); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.calls) != 0 {
		t.Fatal("closed session polled", p.calls)
	}
}
func TestStreamCapAndTenSecondOverflowPolling(t *testing.T) {
	r := repo("a", "b", "c", "d", "e", "f", "g")
	p := &testProvider{active: true}
	e := New(r, p, testAuthority{}, nil)
	if err := e.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer stopEngine(t, e)
	eventually(t, time.Second, func() bool { p.mu.Lock(); defer p.mu.Unlock(); return p.streams == 6 })
	eventually(t, 12*time.Second, func() bool {
		p.mu.Lock()
		defer p.mu.Unlock()
		for _, n := range p.calls {
			if n >= 2 {
				return true
			}
		}
		return false
	})
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.maxStreams > 6 {
		t.Fatal("provider stream cap exceeded", p.maxStreams)
	}
}
func TestHubResumeOverflowAndSubjectIsolation(t *testing.T) {
	h := NewHub()
	for range RingSize + 1 {
		h.Publish("owner", "one", "state")
	}
	batch, err := h.Read(t.Context(), "owner", 0)
	if err != nil || len(batch) != 1 || batch[0].Kind != "resync" || batch[0].Sequence != RingSize+1 {
		t.Fatal(batch, err)
	}
	batch, err = h.Read(t.Context(), "owner", RingSize)
	if err != nil || len(batch) != 1 || batch[0].Sequence != RingSize+1 {
		t.Fatal(batch, err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if _, err = h.Read(ctx, "foreign", 0); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("cross-subject events", err)
	}
	batch, err = h.Read(t.Context(), "owner", RingSize+2)
	if err != nil || batch[0].Kind != "resync" {
		t.Fatal("restart/future sequence", batch, err)
	}
}

type pagedProvider struct{ testProvider }

func (p *pagedProvider) Snapshot(ctx context.Context, b provider.Bound) (provider.Snapshot, error) {
	s, err := p.testProvider.Snapshot(ctx, b)
	s.Head = "1200"
	s.Revision = 1200
	return s, err
}
func (p *pagedProvider) Timeline(_ context.Context, _ provider.Bound, after string) (provider.Timeline, error) {
	start, _ := strconv.Atoi(after)
	page := provider.Timeline{Head: "1200"}
	for i := start + 1; i <= min(start+100, 1200); i++ {
		page.Items = append(page.Items, provider.Item{Cursor: strconv.Itoa(i), Kind: "assistant", Text: "accepted fixture output"})
	}
	if start+100 < 1200 {
		page.Next = strconv.Itoa(start + 100)
	}
	return page, nil
}
func TestLargeTimelineCommitsBoundedProgressWithoutAdvancingEventCheckpoint(t *testing.T) {
	r := repo("one")
	state := r.states["one"]
	state.EventCursor = "7"
	r.states["one"] = state
	p := &pagedProvider{}
	e := New(r, p, testAuthority{}, nil)
	a := &actor{binding: session.Binding{SubjectID: "owner", ID: "one"}}
	_, b, err := e.resync(t.Context(), a, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if _, err = e.historyPages(t.Context(), a, b); err != nil {
			t.Fatal(err)
		}
	}
	fresh, _ := r.Get(t.Context(), "owner", "one")
	if r.commits != 13 || r.maxBatch > 100 || fresh.TimelineCursor != "1200" || fresh.EventCursor != "7" {
		t.Fatal("unbounded history or lost checkpoint", r.commits, r.maxBatch, fresh)
	}
	for _, cursor := range r.eventCursors {
		if cursor != "7" {
			t.Fatal("advanced event cursor before replay", cursor)
		}
	}
}

type heartbeatProvider struct{ testProvider }
type heartbeatStream struct{ sent bool }

func (s *heartbeatStream) Receive() (provider.Event, error) {
	if s.sent {
		return provider.Event{}, io.EOF
	}
	s.sent = true
	return provider.Event{Heartbeat: true, Head: "2"}, nil
}
func (*heartbeatStream) Close() error { return nil }
func (*heartbeatProvider) Watch(context.Context, provider.Bound, string) (provider.Stream, error) {
	return &heartbeatStream{}, nil
}
func TestHeartbeatAheadOfCheckpointIsAdvisoryAndDoesNotReconnect(t *testing.T) {
	r := repo("one")
	state := r.states["one"]
	state.EventCursor = "1"
	state.Snapshot.Active = true
	r.states["one"] = state
	p := &heartbeatProvider{testProvider: testProvider{active: true}}
	e := New(r, p, testAuthority{}, nil)
	a := &actor{binding: session.Binding{SubjectID: "owner", ID: "one"}}
	err := e.watch(t.Context(), a, provider.Bound{Binding: a.binding}, state)
	if !errors.Is(err, io.EOF) {
		t.Fatal("heartbeat changed stream completion", err)
	}
	fresh, _ := r.Get(t.Context(), "owner", "one")
	if fresh.EventCursor != "1" || r.commits != 0 {
		t.Fatal("heartbeat skipped unobserved activity", fresh, r.commits)
	}
}

func TestFocusedIdleStreamReleasesWhenViewIsRemovedOrExpires(t *testing.T) {
	for _, expired := range []bool{false, true} {
		t.Run(strconv.FormatBool(expired), func(t *testing.T) {
			r := repo("one")
			p := &testProvider{}
			e := New(r, p, testAuthority{}, nil)
			if err := e.Start(t.Context()); err != nil {
				t.Fatal(err)
			}
			defer stopEngine(t, e)
			if err := e.Focus(t.Context(), "owner", "browser", []string{"one"}, true); err != nil {
				t.Fatal(err)
			}
			eventually(t, time.Second, func() bool { p.mu.Lock(); defer p.mu.Unlock(); return p.streams == 1 })
			if expired {
				e.mu.Lock()
				f := e.focus[key("owner", "browser")]
				f.expires = time.Now().Add(-time.Second)
				e.focus[key("owner", "browser")] = f
				e.mu.Unlock()
			} else if err := e.Focus(t.Context(), "owner", "browser", nil, false); err != nil {
				t.Fatal(err)
			}
			eventually(t, time.Second, func() bool { p.mu.Lock(); defer p.mu.Unlock(); return p.streams == 0 })
		})
	}
}

type delayedProvider struct {
	testProvider
	startsMu sync.Mutex
	starts   []time.Time
	fail     bool
}

func (p *delayedProvider) Snapshot(ctx context.Context, b provider.Bound) (provider.Snapshot, error) {
	p.startsMu.Lock()
	p.starts = append(p.starts, time.Now())
	p.startsMu.Unlock()
	timer := time.NewTimer(time.Second)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return provider.Snapshot{}, ctx.Err()
	case <-timer.C:
	}
	if p.fail {
		return provider.Snapshot{}, errors.New("delayed snapshot failure")
	}
	return p.testProvider.Snapshot(ctx, b)
}
func TestOverflowPollStartsWithinTenSecondsIncludingReadTime(t *testing.T) {
	r := repo("one")
	p := &delayedProvider{testProvider: testProvider{active: true}}
	e := New(r, p, testAuthority{}, nil)
	for range cap(e.streams) {
		e.streams <- struct{}{}
	}
	if err := e.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer stopEngine(t, e)
	eventually(t, 10500*time.Millisecond, func() bool { p.startsMu.Lock(); defer p.startsMu.Unlock(); return len(p.starts) >= 2 })
	p.startsMu.Lock()
	defer p.startsMu.Unlock()
	if gap := p.starts[1].Sub(p.starts[0]); gap > 10250*time.Millisecond {
		t.Fatal("poll adds read duration to deadline", gap)
	}
}

type closedPagedProvider struct{ pagedProvider }

func (p *closedPagedProvider) Timeline(ctx context.Context, bound provider.Bound, after string) (provider.Timeline, error) {
	if after != "0" {
		next, ok := strings.CutPrefix(after, "page/")
		if !ok {
			return provider.Timeline{}, provider.ErrInvalid
		}
		after = next
	}
	page, err := p.pagedProvider.Timeline(ctx, bound, after)
	for i := range page.Items {
		if cursor, _ := strconv.Atoi(page.Items[i].Cursor); cursor%3 == 0 {
			page.Items[i].Kind = "user"
		}
	}
	if page.Next != "" {
		page.Next = "page/" + page.Next
	}
	return page, err
}

func (p *closedPagedProvider) Snapshot(ctx context.Context, b provider.Bound) (provider.Snapshot, error) {
	s, err := p.pagedProvider.Snapshot(ctx, b)
	s.Closed = true
	s.Lifecycle = "RUN_LIFECYCLE_CLOSED"
	return s, err
}
func TestPrunedClosedConversationReloadsOnlyForExplicitRead(t *testing.T) {
	r := repo("closed")
	state := r.states["closed"]
	state.Snapshot.Closed = true
	state.TimelineCursor = "1200"
	r.states["closed"] = state
	p := &closedPagedProvider{}
	e := New(r, p, testAuthority{}, nil)
	if err := e.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer stopEngine(t, e)
	time.Sleep(100 * time.Millisecond)
	p.mu.Lock()
	calls := len(p.calls)
	p.mu.Unlock()
	if calls != 0 {
		t.Fatal("closed background read", calls)
	}
	page, err := e.Conversation(t.Context(), "owner", "closed", "", "", 3)
	if err != nil || len(page.Items) != 3 || page.Items[0].Cursor != "1200" || page.Items[0].PromptOrdinal != 400 ||
		page.Items[1].PromptOrdinal != 0 || page.Before != "1198" {
		t.Fatal("pruned conversation not reloaded", page, err)
	}
	older, err := e.Conversation(t.Context(), "owner", "closed", page.Before, "", 3)
	if err != nil || len(older.Items) != 3 || older.Items[0].Cursor != "1197" || older.Items[0].PromptOrdinal != 399 {
		t.Fatal("reloaded paging", older, err)
	}
	text, err := e.Original(t.Context(), "owner", "closed", "317")
	if err != nil || string(text) != "accepted fixture output" {
		t.Fatal("reloaded original", string(text), err)
	}
	if _, err = e.Conversation(t.Context(), "foreign", "closed", "", "", 3); err == nil {
		t.Fatal("foreign explicit source read")
	}
	if r.commits != 0 {
		t.Fatal("expired content persisted again", r.commits)
	}
}

func TestOverflowFailureStartsWithinTenSecondsIncludingReadTime(t *testing.T) {
	r := repo("one")
	p := &delayedProvider{testProvider: testProvider{active: true}, fail: true}
	e := New(r, p, testAuthority{}, nil)
	for range cap(e.streams) {
		e.streams <- struct{}{}
	}
	if err := e.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer stopEngine(t, e)
	eventually(t, 10500*time.Millisecond, func() bool { p.startsMu.Lock(); defer p.startsMu.Unlock(); return len(p.starts) >= 2 })
	p.startsMu.Lock()
	defer p.startsMu.Unlock()
	if gap := p.starts[1].Sub(p.starts[0]); gap > 10250*time.Millisecond {
		t.Fatal("failed poll adds read duration to deadline", gap)
	}
}

// Hold the first Watch after its idle snapshot so a mutation wake is the only
// ready input when the last viewed lease disappears.
type wakeBoundaryProvider struct {
	testProvider
	activeNow atomic.Bool
	entered   chan struct{}
	release   chan struct{}
	once      sync.Once
}

func (p *wakeBoundaryProvider) Snapshot(ctx context.Context, b provider.Bound) (provider.Snapshot, error) {
	s, err := p.testProvider.Snapshot(ctx, b)
	s.Active = p.activeNow.Load()
	return s, err
}
func (p *wakeBoundaryProvider) Watch(ctx context.Context, b provider.Bound, after string) (provider.Stream, error) {
	p.once.Do(func() {
		close(p.entered)
		select {
		case <-p.release:
		case <-ctx.Done():
		}
	})
	return p.testProvider.Watch(ctx, b, after)
}
func TestMutationWakeResyncsWhenLastViewEndsDuringWatch(t *testing.T) {
	for _, expired := range []bool{false, true} {
		t.Run(strconv.FormatBool(expired), func(t *testing.T) {
			r := repo("one")
			p := &wakeBoundaryProvider{entered: make(chan struct{}), release: make(chan struct{})}
			e := New(r, p, testAuthority{}, nil)
			if err := e.Focus(t.Context(), "owner", "v1:fixture", []string{"one"}, true); err != nil {
				t.Fatal(err)
			}
			if err := e.Start(t.Context()); err != nil {
				t.Fatal(err)
			}
			defer stopEngine(t, e)
			select {
			case <-p.entered:
			case <-time.After(time.Second):
				t.Fatal("idle Watch did not open")
			}
			if expired {
				e.mu.Lock()
				f := e.focus[key("owner", "v1:fixture")]
				f.expires = time.Now().Add(-time.Second)
				e.focus[key("owner", "v1:fixture")] = f
				e.mu.Unlock()
			} else if err := e.Focus(t.Context(), "owner", "v1:fixture", nil, false); err != nil {
				t.Fatal(err)
			}
			p.activeNow.Store(true)
			e.Wake("owner", "one")
			close(p.release)
			eventually(t, time.Second, func() bool {
				s, _ := r.Get(t.Context(), "owner", "one")
				return s.Snapshot.Active
			})
		})
	}
}
