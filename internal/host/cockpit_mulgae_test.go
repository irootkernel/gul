package host

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/clirunner"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/domain"
	"github.com/rootkernel/gul/internal/workspace"
)

const (
	storeMulgaeRun = "r_0190f000-0000-7000-8000-000000000011"
	storeMulgaeAlt = "r_0190f000-0000-7000-8000-000000000012"
)

var storeMulgaeReceipt = "sha256:" + strings.Repeat("b", 64)

type storeClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *storeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *storeClock) advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
}

func storeMulgaeResult(t *testing.T, id, revision, data string) clirunner.Result {
	t.Helper()
	schema := contracts.MulgaeReadBinding(id)
	body := fmt.Sprintf(`{"schema":%q,"tool_version":"v0.2.0","source":{"revision":%q},"data":%s}`, schema, revision, data)
	read, err := contracts.DecodeRead(contracts.ReadRegistration{Tool: domain.ToolMulgae, ID: id, Profile: contracts.ProfileAquarium,
		ToolVersion: "v0.2.0", Schemas: []string{schema}, Remote: true}, contracts.ReadInput{Body: []byte(body), ExitCode: new(0)})
	if err != nil {
		t.Fatal(err)
	}
	return clirunner.Result{Read: read, Snapshot: clirunner.Snapshot{Data: read.LocalData()}}
}

func storeStatus(t *testing.T, state string) clirunner.Result {
	return storeMulgaeResult(t, "status", "rev", fmt.Sprintf(`{"kind":"diagnostic_status_read","run_id":%q,"run_state":%q}`, storeMulgaeRun, state))
}

// storeRunner counts spawns the way the runner does: it calls Authorize
// immediately before the child would start.
type storeRunner struct {
	spawns  atomic.Int32
	calls   atomic.Int32
	block   chan struct{}
	result  func(clirunner.Request) (clirunner.Result, error)
	entered chan struct{}
}

func (r *storeRunner) run(ctx context.Context, req clirunner.Request) (clirunner.Result, error) {
	r.calls.Add(1)
	if r.entered != nil {
		r.entered <- struct{}{}
	}
	if r.block != nil {
		select {
		case <-r.block:
		case <-ctx.Done():
			return clirunner.Result{}, ctx.Err()
		}
	}
	if req.Authorize != nil && !req.Authorize(ctx) {
		return clirunner.Result{}, clirunner.ErrDemand
	}
	r.spawns.Add(1)
	return r.result(req)
}

func allow(context.Context) bool { return true }

func storeRequest(id string, params clirunner.ReadParams, authorize func(context.Context) bool) clirunner.Request {
	return clirunner.Request{ReadID: id, Params: params, Purpose: clirunner.PurposePoll, Authorize: authorize,
		Target: clirunner.Target{WorkspaceID: "ws", Root: "/tmp/ws"}}
}

func storeScope() mulgaeScope {
	return newMulgaeScope(workspace.Attachment{ID: "ws", CanonicalRoot: "/tmp/ws", FileDevice: "1", FileInode: "2"}, 1, 1)
}

func TestMulgaeStoreFloorServesCachedSuccess(t *testing.T) {
	clock := &storeClock{now: time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)}
	store := newMulgaeReads(clock.Now)
	runner := &storeRunner{result: func(clirunner.Request) (clirunner.Result, error) { return storeStatus(t, "running"), nil }}
	req := storeRequest("status", clirunner.ReadParams{RunID: storeMulgaeRun}, allow)
	first, err := store.Read(t.Context(), storeScope(), req, runner.run)
	if err != nil || !first.Snapshot.FetchedAt.Equal(clock.Now()) {
		t.Fatalf("first read %v at %s", err, first.Snapshot.FetchedAt)
	}
	clock.advance(9 * time.Second)
	cached, err := store.Read(t.Context(), storeScope(), req, runner.run)
	if err != nil || runner.spawns.Load() != 1 || !cached.Snapshot.FetchedAt.Equal(first.Snapshot.FetchedAt) {
		t.Fatalf("inside the floor: spawns=%d err=%v at %s", runner.spawns.Load(), err, cached.Snapshot.FetchedAt)
	}
	// A clone: mutating it cannot change the stored success.
	cached.Snapshot.Data[0] = 'X'
	if again, _ := store.Read(t.Context(), storeScope(), req, runner.run); again.Snapshot.Data[0] == 'X' {
		t.Fatal("store returned shared bytes")
	}
	if peeked, ok := store.Peek(t.Context(), storeScope(), req); !ok || !peeked.Snapshot.FetchedAt.Equal(first.Snapshot.FetchedAt) {
		t.Fatal("Peek missed the stored success")
	}
	// Another scope is a different key: a re-attached root reads again.
	other := storeScope()
	other.inode = "3"
	if _, err := store.Read(t.Context(), other, req, runner.run); err != nil || runner.spawns.Load() != 2 {
		t.Fatalf("scope change shared a result: %d %v", runner.spawns.Load(), err)
	}
	clock.advance(time.Second)
	if _, err := store.Read(t.Context(), storeScope(), req, runner.run); err != nil || runner.spawns.Load() != 3 {
		t.Fatalf("after the floor: spawns=%d err=%v", runner.spawns.Load(), err)
	}
	// Authorize gates every hit.
	denied := storeRequest("status", clirunner.ReadParams{RunID: storeMulgaeRun}, func(context.Context) bool { return false })
	if _, err := store.Read(t.Context(), storeScope(), denied, runner.run); !errors.Is(err, clirunner.ErrDemand) {
		t.Fatalf("unauthorized hit: %v", err)
	}
	if _, ok := store.Peek(t.Context(), storeScope(), denied); ok {
		t.Fatal("unauthorized Peek hit")
	}
	denied.Authorize = nil
	if _, err := store.Read(t.Context(), storeScope(), denied, runner.run); !errors.Is(err, clirunner.ErrDemand) {
		t.Fatalf("nil Authorize: %v", err)
	}
	if runner.calls.Load() != 3 {
		t.Fatalf("refused reads reached the runner: %d", runner.calls.Load())
	}
}

func TestMulgaeStoreFailureFloorReturnsCadence(t *testing.T) {
	clock := &storeClock{now: time.Unix(1_800_000_000, 0)}
	store := newMulgaeReads(clock.Now)
	failed := true
	runner := &storeRunner{result: func(clirunner.Request) (clirunner.Result, error) {
		if failed {
			return clirunner.Result{}, serviceUnavailable
		}
		return storeMulgaeResult(t, "runs list", "rev", `{"runs":[],"omitted_count":0}`), nil
	}}
	req := storeRequest("runs list", clirunner.ReadParams{}, allow)
	if _, err := store.Read(t.Context(), storeScope(), req, runner.run); !errors.Is(err, serviceUnavailable) {
		t.Fatalf("failure: %v", err)
	}
	clock.advance(12 * time.Second)
	_, err := store.Read(t.Context(), storeScope(), req, runner.run)
	var cadence *clirunner.CadenceError
	if !errors.As(err, &cadence) || cadence.RetryAfter != 18*time.Second || runner.spawns.Load() != 1 {
		t.Fatalf("inside the floor without a success: %v spawns=%d", err, runner.spawns.Load())
	}
	// Invoke defaults the limit; the poll sends it. Both are one argv.
	limited := storeRequest("runs list", clirunner.ReadParams{Limit: 20}, allow)
	if _, err := store.Read(t.Context(), storeScope(), limited, runner.run); !errors.As(err, &cadence) {
		t.Fatalf("explicit default limit is a different key: %v", err)
	}
	clock.advance(18 * time.Second)
	failed = false
	if _, err := store.Read(t.Context(), storeScope(), req, runner.run); err != nil || runner.spawns.Load() != 2 {
		t.Fatalf("after the floor: %v", err)
	}
	// A request the runner refuses before spawning records no attempt.
	notSpawned := &storeRunner{result: func(clirunner.Request) (clirunner.Result, error) { return clirunner.Result{}, clirunner.ErrTarget }}
	target := storeRequest("status", clirunner.ReadParams{RunID: storeMulgaeAlt}, allow)
	for range 2 {
		if _, err := store.Read(t.Context(), storeScope(), target, notSpawned.run); !errors.Is(err, clirunner.ErrTarget) {
			t.Fatalf("target failure: %v", err)
		}
	}
	if notSpawned.calls.Load() != 2 {
		t.Fatalf("ErrTarget recorded an attempt: %d", notSpawned.calls.Load())
	}
}

var serviceUnavailable = errors.New("unavailable fixture")

func TestMulgaeStoreSharedFlight(t *testing.T) {
	clock := &storeClock{now: time.Unix(1_800_000_000, 0)}
	store := newMulgaeReads(clock.Now)
	runner := &storeRunner{block: make(chan struct{}), entered: make(chan struct{}, 4),
		result: func(clirunner.Request) (clirunner.Result, error) { return storeStatus(t, "running"), nil }}
	type ctxKey struct{}
	// Each waiter authorizes with its own request context only.
	own := func(name string) func(context.Context) bool {
		return func(ctx context.Context) bool { return ctx.Value(ctxKey{}) == name }
	}
	var allowB atomic.Bool
	allowB.Store(true)
	reqA := storeRequest("status", clirunner.ReadParams{RunID: storeMulgaeRun}, func(ctx context.Context) bool { return false })
	reqB := storeRequest("status", clirunner.ReadParams{RunID: storeMulgaeRun}, func(ctx context.Context) bool {
		return own("b")(ctx) && allowB.Load()
	})
	type outcome struct {
		result clirunner.Result
		err    error
	}
	results := make(chan outcome, 2)
	go func() {
		result, err := store.Read(context.WithValue(t.Context(), ctxKey{}, "a"), storeScope(), reqA, runner.run)
		results <- outcome{result, err}
	}()
	// A is refused before the store, so it never joins.
	if got := <-results; !errors.Is(got.err, clirunner.ErrDemand) {
		t.Fatalf("unauthorized waiter: %v", got.err)
	}
	reqA.Authorize = own("a")
	go func() {
		result, err := store.Read(context.WithValue(t.Context(), ctxKey{}, "a"), storeScope(), reqA, runner.run)
		results <- outcome{result, err}
	}()
	<-runner.entered
	go func() {
		result, err := store.Read(context.WithValue(t.Context(), ctxKey{}, "b"), storeScope(), reqB, runner.run)
		results <- outcome{result, err}
	}()
	waitFor(t, func() bool {
		store.mu.Lock()
		defer store.mu.Unlock()
		for _, flight := range store.flights {
			return len(flight.waiters) == 2
		}
		return false
	})
	allowB.Store(false) // B loses access while the flight runs.
	close(runner.block)
	var demand, served int
	for range 2 {
		got := <-results
		switch {
		case errors.Is(got.err, clirunner.ErrDemand):
			demand++
		case got.err == nil && got.result.Read.HasData():
			served++
		default:
			t.Fatalf("waiter outcome %v", got.err)
		}
	}
	if demand != 1 || served != 1 || runner.calls.Load() != 1 || runner.spawns.Load() != 1 {
		t.Fatalf("demand=%d served=%d calls=%d spawns=%d", demand, served, runner.calls.Load(), runner.spawns.Load())
	}
}

func TestMulgaeStoreCancelledFlightCountsAgainstFloor(t *testing.T) {
	clock := &storeClock{now: time.Unix(1_800_000_000, 0)}
	store := newMulgaeReads(clock.Now)
	started := make(chan struct{})
	var retries atomic.Int32
	retry := func(context.Context, clirunner.Request) (clirunner.Result, error) {
		retries.Add(1)
		return clirunner.Result{}, nil
	}
	cancelled := func(ctx context.Context, req clirunner.Request) (clirunner.Result, error) {
		if !req.Authorize(ctx) {
			return clirunner.Result{}, clirunner.ErrDemand
		}
		close(started)
		<-ctx.Done() // the child is killed when the last waiter leaves
		return clirunner.Result{}, ctx.Err()
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	req := storeRequest("status", clirunner.ReadParams{RunID: storeMulgaeRun}, allow)
	go func() {
		_, err := store.Read(ctx, storeScope(), req, cancelled)
		done <- err
	}()
	<-started
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("leaving waiter: %v", err)
	}
	waitFor(t, func() bool {
		store.mu.Lock()
		defer store.mu.Unlock()
		return len(store.flights) == 0
	})
	var cadence *clirunner.CadenceError
	if _, err := store.Read(t.Context(), storeScope(), req, retry); !errors.As(err, &cadence) || retries.Load() != 0 {
		t.Fatalf("cancel-and-retry spawned again inside the floor: %v calls=%d", err, retries.Load())
	}
}

// A live caller that joins a flight after its last waiter left never receives
// that flight's cancellation or missing demand.
func TestMulgaeStoreAbandonedFlightJoin(t *testing.T) {
	for _, spawned := range []bool{true, false} {
		t.Run(fmt.Sprint("spawned=", spawned), func(t *testing.T) {
			store := newMulgaeReads(nil)
			entered, decided, release := make(chan struct{}), make(chan struct{}), make(chan struct{})
			var calls atomic.Int32
			run := func(ctx context.Context, req clirunner.Request) (clirunner.Result, error) {
				if calls.Add(1) > 1 {
					if !req.Authorize(ctx) {
						return clirunner.Result{}, clirunner.ErrDemand
					}
					return storeStatus(t, "running"), nil
				}
				if spawned {
					ok := req.Authorize(ctx)
					close(entered)
					<-ctx.Done() // the last waiter left: the child is signalled
					<-release    // process-group teardown
					if !ok {
						return clirunner.Result{}, clirunner.ErrDemand
					}
					return clirunner.Result{}, &clirunner.Cancelled{}
				}
				close(entered)
				<-ctx.Done()
				ok := req.Authorize(ctx) // no waiter is left
				close(decided)
				<-release
				if !ok {
					return clirunner.Result{}, clirunner.ErrDemand
				}
				return storeStatus(t, "running"), nil
			}
			req := storeRequest("status", clirunner.ReadParams{RunID: storeMulgaeRun}, allow)
			ctxA, cancelA := context.WithCancel(t.Context())
			doneA := make(chan error, 1)
			go func() { _, err := store.Read(ctxA, storeScope(), req, run); doneA <- err }()
			<-entered
			cancelA()
			if err := <-doneA; !errors.Is(err, context.Canceled) {
				t.Fatalf("leaving waiter: %v", err)
			}
			if !spawned {
				<-decided
			}
			type outcome struct {
				result clirunner.Result
				err    error
			}
			doneB := make(chan outcome, 1)
			go func() { result, err := store.Read(t.Context(), storeScope(), req, run); doneB <- outcome{result, err} }()
			waitFor(t, func() bool {
				store.mu.Lock()
				defer store.mu.Unlock()
				for _, f := range store.flights {
					return f.abandoned && len(f.waiters) == 1
				}
				return false
			})
			close(release)
			got := <-doneB
			var cadence *clirunner.CadenceError
			if spawned {
				// The started child holds the floor: no second child, a 429.
				if !errors.As(got.err, &cadence) || calls.Load() != 1 {
					t.Fatalf("joiner of a started flight: %v calls=%d", got.err, calls.Load())
				}
				return
			}
			// Nothing started, so the joiner runs its own flight.
			if got.err != nil || !got.result.Read.HasData() || calls.Load() != 2 {
				t.Fatalf("joiner of an unstarted flight: %v calls=%d", got.err, calls.Load())
			}
		})
	}
}

func TestMulgaeStorePurgeFailsFlightWithScopeChange(t *testing.T) {
	store := newMulgaeReads(nil)
	release := make(chan struct{})
	entered := make(chan struct{})
	run := func(ctx context.Context, req clirunner.Request) (clirunner.Result, error) {
		close(entered)
		<-release
		if !req.Authorize(ctx) {
			return clirunner.Result{}, clirunner.ErrDemand
		}
		return storeStatus(t, "running"), nil
	}
	req := storeRequest("status", clirunner.ReadParams{RunID: storeMulgaeRun}, allow)
	done := make(chan error, 1)
	go func() {
		_, err := store.Read(t.Context(), storeScope(), req, run)
		done <- err
	}()
	<-entered
	store.purge()
	close(release)
	if err := <-done; !errors.Is(err, clirunner.ErrScopeChanged) {
		t.Fatalf("waiter after purge: %v", err)
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	if len(store.recent) != 0 || len(store.receipts) != 0 {
		t.Fatal("a pre-purge flight stored a result")
	}
}

// E26-FB-009: a spawned in-flight Mulgae read whose store is purged while its
// child runs must fail with ErrScopeChanged and return no decoded payload.
func TestMulgaeStorePurgeFailsSpawnedFlightWithScopeChange(t *testing.T) {
	store := newMulgaeReads(nil)
	spawned := make(chan struct{})
	release := make(chan struct{})
	run := func(ctx context.Context, req clirunner.Request) (clirunner.Result, error) {
		if !req.Authorize(ctx) {
			return clirunner.Result{}, clirunner.ErrDemand
		}
		close(spawned)
		<-release
		return storeStatus(t, "running"), nil
	}
	req := storeRequest("status", clirunner.ReadParams{RunID: storeMulgaeRun}, allow)
	type outcome struct {
		result clirunner.Result
		err    error
	}
	done := make(chan outcome, 1)
	go func() {
		result, err := store.Read(t.Context(), storeScope(), req, run)
		done <- outcome{result, err}
	}()
	<-spawned
	store.purge()
	close(release)
	got := <-done
	if !errors.Is(got.err, clirunner.ErrScopeChanged) {
		t.Fatalf("spawned waiter after purge: err=%v, want ErrScopeChanged", got.err)
	}
	if got.result.Read.HasData() || len(got.result.Snapshot.Data) != 0 {
		t.Fatalf("spawned waiter after purge returned payload: hasData=%t len=%d", got.result.Read.HasData(), len(got.result.Snapshot.Data))
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	if len(store.recent) != 0 || len(store.receipts) != 0 {
		t.Fatal("a purged spawned flight stored a result")
	}
}

func TestMulgaeStoreReceiptCache(t *testing.T) {
	clock := &storeClock{now: time.Unix(1_800_000_000, 0)}
	store := newMulgaeReads(clock.Now)
	revision := storeMulgaeReceipt
	runner := &storeRunner{result: func(req clirunner.Request) (clirunner.Result, error) {
		return storeMulgaeResult(t, req.ReadID, revision, `{"kind":"findings_listed","findings":[],"returned_count":0}`), nil
	}}
	params := clirunner.ReadParams{RunID: storeMulgaeRun, Severity: "low", Limit: 100, PublicationReceipt: storeMulgaeReceipt}
	req := storeRequest("findings", params, allow)
	req.Purpose = clirunner.PurposeUserRequest
	for range 3 {
		if _, err := store.Read(t.Context(), storeScope(), req, runner.run); err != nil {
			t.Fatal(err)
		}
		clock.advance(time.Hour) // a receipt hit needs no floor
	}
	if runner.spawns.Load() != 1 {
		t.Fatalf("receipt-addressed read fetched %d times", runner.spawns.Load())
	}
	terminal := req
	terminal.Purpose = clirunner.PurposeTerminal
	if _, ok := store.Peek(t.Context(), storeScope(), terminal); !ok {
		t.Fatal("terminal lookup missed the Invoke-cached receipt")
	}
	// A revision other than the expected receipt is never admitted, and the
	// failed miss is floored.
	revision = "sha256:" + strings.Repeat("c", 64)
	other := params
	other.PublicationReceipt = "sha256:" + strings.Repeat("d", 64)
	mismatch := storeRequest("findings", other, allow)
	if _, err := store.Read(t.Context(), storeScope(), mismatch, runner.run); err != nil {
		t.Fatal(err)
	}
	var cadence *clirunner.CadenceError
	if _, err := store.Read(t.Context(), storeScope(), mismatch, runner.run); !errors.As(err, &cadence) || runner.spawns.Load() != 2 {
		t.Fatalf("mismatched receipt was cached or unfloored: %v spawns=%d", err, runner.spawns.Load())
	}
	clock.advance(10 * time.Second)
	if _, err := store.Read(t.Context(), storeScope(), mismatch, runner.run); err != nil || runner.spawns.Load() != 3 {
		t.Fatalf("after the floor: %v", err)
	}
}

func TestMulgaeStoreBounds(t *testing.T) {
	clock := &storeClock{now: time.Unix(1_800_000_000, 0)}
	store := newMulgaeReads(clock.Now)
	run := func(ctx context.Context, req clirunner.Request) (clirunner.Result, error) {
		if !req.Authorize(ctx) {
			return clirunner.Result{}, clirunner.ErrDemand
		}
		return storeMulgaeResult(t, "findings", req.Params.PublicationReceipt, `{"kind":"findings_listed","findings":[],"returned_count":0}`), nil
	}
	for i := range mulgaeRecentKeys + 6 {
		id := fmt.Sprintf("r_0190f000-0000-7000-8000-%012x", i+1)
		if _, err := store.Read(t.Context(), storeScope(), storeRequest("status", clirunner.ReadParams{RunID: id}, allow), statusFor(id, t)); err != nil {
			t.Fatal(err)
		}
		clock.advance(time.Millisecond)
	}
	for i := range mulgaeReceiptDocs + 6 {
		receipt := fmt.Sprintf("sha256:%064x", i+1)
		req := storeRequest("findings", clirunner.ReadParams{RunID: storeMulgaeRun, Severity: "low", Limit: 100, PublicationReceipt: receipt}, allow)
		if _, err := store.Read(t.Context(), storeScope(), req, run); err != nil {
			t.Fatal(err)
		}
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	if len(store.recent) != mulgaeRecentKeys || len(store.receipts) != mulgaeReceiptDocs || store.bytes > mulgaeReceiptBytes {
		t.Fatalf("recent=%d receipts=%d bytes=%d", len(store.recent), len(store.receipts), store.bytes)
	}
	for key := range store.receipts {
		if key.args == "" || strings.Contains(key.args, fmt.Sprintf("%064x", 1)) {
			t.Fatal("the oldest receipt survived eviction")
		}
	}
}

// statusFor serves a status document for one run.
func statusFor(run string, t *testing.T) mulgaeRun {
	return func(ctx context.Context, req clirunner.Request) (clirunner.Result, error) {
		if !req.Authorize(ctx) {
			return clirunner.Result{}, clirunner.ErrDemand
		}
		return storeMulgaeResult(t, "status", "rev", fmt.Sprintf(`{"kind":"diagnostic_status_read","run_id":%q,"run_state":"running"}`, run)), nil
	}
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatal("condition not reached")
		}
		time.Sleep(time.Millisecond)
	}
}
