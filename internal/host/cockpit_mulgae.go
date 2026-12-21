package host

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/clirunner"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/fanin"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/domain"
	"github.com/rootkernel/gul/internal/workspace"
)

// Bounds of the host-owned Mulgae store (architecture §15.2.4).
const (
	mulgaeRecentKeys    = 64
	mulgaeReceiptDocs   = 64
	mulgaeReceiptBytes  = 16 << 20
	mulgaeFailedMissKey = "status" // Failed receipt misses use the status floor.
)

// mulgaeScope is the Workspace attachment and registration a read belongs to.
// A re-attached root, a re-save and a re-verification each change it.
type mulgaeScope struct {
	workspace, root, device, inode string
	epoch, generation              uint64
}

func newMulgaeScope(attachment workspace.Attachment, epoch, generation uint64) mulgaeScope {
	return mulgaeScope{workspace: attachment.ID, root: attachment.CanonicalRoot, device: attachment.FileDevice,
		inode: attachment.FileInode, epoch: epoch, generation: generation}
}

// mulgaeKey carries no ingress and no principal: every caller must pass its
// own Authorize, and each ingress projects the shared result itself.
type mulgaeKey struct {
	mulgaeScope
	read, args string
}

type mulgaeRecent struct {
	attempted time.Time
	success   *clirunner.Result
}

type mulgaeReceipt struct {
	result clirunner.Result
	size   int
	order  uint64
}

type mulgaeWaiter struct {
	ctx       context.Context
	authorize func(context.Context) bool
}

type mulgaeFlight struct {
	p0      uint64
	waiters []*mulgaeWaiter
	spawned bool
	// abandoned is set when the last waiter leaves and the flight context is
	// cancelled. A caller that joins afterwards did not cause that cancel.
	abandoned bool
	cancel    context.CancelFunc
	done      chan struct{}
	result    clirunner.Result
	err       error
}

// mulgaeRun executes one Mulgae read. Production binds it to the verified
// clirunner tool of the scope.
type mulgaeRun func(context.Context, clirunner.Request) (clirunner.Result, error)

func mulgaeRunner(cli *clirunner.Tool) mulgaeRun {
	return func(ctx context.Context, req clirunner.Request) (clirunner.Result, error) {
		return cli.Read(ctx, req, clirunner.Snapshot{})
	}
}

// mulgaeReads holds the cadence store, the publication-receipt cache and the
// shared flights. mu is a leaf lock: Authorize and every registry check run
// outside it.
type mulgaeReads struct {
	mu       sync.Mutex
	now      func() time.Time
	purges   uint64
	order    uint64
	bytes    int
	recent   map[mulgaeKey]*mulgaeRecent
	receipts map[mulgaeKey]*mulgaeReceipt
	flights  map[mulgaeKey]*mulgaeFlight
}

func newMulgaeReads(now func() time.Time) *mulgaeReads {
	if now == nil {
		now = time.Now
	}
	return &mulgaeReads{now: now, recent: make(map[mulgaeKey]*mulgaeRecent),
		receipts: make(map[mulgaeKey]*mulgaeReceipt), flights: make(map[mulgaeKey]*mulgaeFlight)}
}

// purge drops every stored result. A flight that started before it can no
// longer store its result or spawn, and its waiters get ErrScopeChanged.
// Scope keys already keep stale results unreachable; this reclaims memory.
func (s *mulgaeReads) purge() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.purges++
	s.bytes = 0
	clear(s.recent)
	clear(s.receipts)
	clear(s.flights)
}

func cloneMulgaeResult(result clirunner.Result) clirunner.Result {
	result.Snapshot.Data = slices.Clone(result.Snapshot.Data)
	return result
}

func (s *mulgaeReads) key(scope mulgaeScope, req clirunner.Request) (mulgaeKey, error) {
	args, err := clirunner.MulgaeKeyArgs(req.ReadID, req.Params)
	if err != nil {
		return mulgaeKey{}, err
	}
	return mulgaeKey{mulgaeScope: scope, read: req.ReadID, args: args}, nil
}

// lookupLocked returns a stored result: a cached receipt-addressed read, or a
// polled success inside its floor. It also reports the remaining floor of
// the last attempt.
func (s *mulgaeReads) lookupLocked(key mulgaeKey) (*clirunner.Result, time.Duration) {
	if clirunner.MulgaeReceiptRead(key.read) {
		if hit := s.receipts[key]; hit != nil {
			return &hit.result, 0
		}
	}
	recent := s.recent[key]
	if recent == nil {
		return nil, 0
	}
	floor := clirunner.MulgaeFloor(key.read)
	if clirunner.MulgaeReceiptRead(key.read) {
		floor = clirunner.MulgaeFloor(mulgaeFailedMissKey)
	}
	wait := floor - s.now().Sub(recent.attempted)
	if wait <= 0 {
		return nil, 0
	}
	return recent.success, wait
}

// Peek is a store-only lookup that never spawns.
func (s *mulgaeReads) Peek(ctx context.Context, scope mulgaeScope, req clirunner.Request) (clirunner.Result, bool) {
	if req.Authorize == nil || !req.Authorize(ctx) {
		return clirunner.Result{}, false
	}
	key, err := s.key(scope, req)
	if err != nil {
		return clirunner.Result{}, false
	}
	s.mu.Lock()
	hit, _ := s.lookupLocked(key)
	var out clirunner.Result
	if hit != nil {
		out = cloneMulgaeResult(*hit)
	}
	s.mu.Unlock()
	if hit == nil || !req.Authorize(ctx) {
		return clirunner.Result{}, false
	}
	return out, true
}

// Read serves one Mulgae read: a stored result, a shared flight, or a new
// flight. Every caller is authorized before a hit and again after a flight.
func (s *mulgaeReads) Read(ctx context.Context, scope mulgaeScope, req clirunner.Request, run mulgaeRun) (clirunner.Result, error) {
	if req.Authorize == nil || !req.Authorize(ctx) {
		return clirunner.Result{}, clirunner.ErrDemand
	}
	key, err := s.key(scope, req)
	if err != nil {
		return clirunner.Result{}, err
	}
	var flight *mulgaeFlight
	for {
		waiter := &mulgaeWaiter{ctx: ctx, authorize: req.Authorize}
		s.mu.Lock()
		flight = s.flights[key]
		if flight == nil {
			hit, wait := s.lookupLocked(key)
			if hit != nil {
				out := cloneMulgaeResult(*hit)
				s.mu.Unlock()
				return out, nil
			}
			if wait > 0 {
				s.mu.Unlock()
				return clirunner.Result{}, &clirunner.CadenceError{RetryAfter: wait}
			}
			flight = s.start(key, req, run)
		}
		flight.waiters = append(flight.waiters, waiter)
		s.mu.Unlock()

		select {
		case <-flight.done:
		case <-ctx.Done():
			s.leave(flight, waiter)
			return clirunner.Result{}, ctx.Err()
		}
		s.mu.Lock()
		abandoned := flight.abandoned
		s.mu.Unlock()
		// A live caller never inherits the cancellation, or the missing
		// demand, of a flight that was abandoned before it joined. Joining
		// kept a second child from starting; the lookup now serves the floor
		// the attempt recorded, or starts a flight if no child had started.
		if !abandoned || ctx.Err() != nil ||
			!errors.Is(flight.err, context.Canceled) && !errors.Is(flight.err, clirunner.ErrDemand) {
			break
		}
	}
	if errors.Is(flight.err, clirunner.ErrScopeChanged) {
		return clirunner.Result{}, flight.err
	}
	if !req.Authorize(ctx) {
		return clirunner.Result{}, clirunner.ErrDemand
	}
	return cloneMulgaeResult(flight.result), flight.err
}

// start registers a flight under s.mu. Its context is cancelled only when
// the last waiter leaves.
func (s *mulgaeReads) start(key mulgaeKey, req clirunner.Request, run mulgaeRun) *mulgaeFlight {
	ctx, cancel := context.WithCancel(context.Background())
	flight := &mulgaeFlight{p0: s.purges, cancel: cancel, done: make(chan struct{})}
	s.flights[key] = flight
	req.Authorize = func(context.Context) bool {
		s.mu.Lock()
		current := s.purges == flight.p0
		waiters := slices.Clone(flight.waiters)
		s.mu.Unlock()
		if !current {
			return false
		}
		for _, w := range waiters {
			// Each waiter decides with its own request context.
			if w.ctx.Err() == nil && w.authorize(w.ctx) {
				s.mu.Lock()
				flight.spawned = true
				s.mu.Unlock()
				return true
			}
		}
		return false
	}
	go func() {
		defer cancel()
		result, err := run(ctx, req)
		s.finish(key, req, flight, result, err)
	}()
	return flight
}

func (s *mulgaeReads) leave(flight *mulgaeFlight, waiter *mulgaeWaiter) {
	s.mu.Lock()
	defer s.mu.Unlock()
	flight.waiters = slices.DeleteFunc(flight.waiters, func(w *mulgaeWaiter) bool { return w == waiter })
	if len(flight.waiters) == 0 {
		flight.abandoned = true
		flight.cancel()
	}
}

func (s *mulgaeReads) finish(key mulgaeKey, req clirunner.Request, flight *mulgaeFlight, result clirunner.Result, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	defer close(flight.done)
	if s.flights[key] == flight {
		delete(s.flights, key)
	}
	current := s.purges == flight.p0
	if !current {
		// E26-FB-009: any flight started before a store purge returns
		// ErrScopeChanged with an empty result, even if its child already
		// spawned and succeeded.
		flight.result, flight.err = clirunner.Result{}, clirunner.ErrScopeChanged
		return
	}
	flight.result, flight.err = result, err
	_, failed := result.Read.Failure()
	success := err == nil && !failed && result.Read.HasData()
	now := s.now()
	if success {
		result = cloneMulgaeResult(result)
		result.Snapshot.FetchedAt = now.UTC()
		flight.result = result
	}
	receipt := clirunner.MulgaeReceiptRead(key.read)
	admitted := success && receipt && result.Read.Metadata().Revision == req.Params.PublicationReceipt
	if admitted {
		s.admitLocked(key, result)
	}
	// A spawned child counts against the floor, even if it was cancelled.
	// ErrTarget is the check that runs before the child starts.
	if !flight.spawned || errors.Is(err, clirunner.ErrTarget) || admitted {
		return
	}
	recent := s.recent[key]
	if recent == nil {
		if len(s.recent) >= mulgaeRecentKeys {
			s.evictRecentLocked()
		}
		recent = new(mulgaeRecent)
		s.recent[key] = recent
	}
	recent.attempted = now
	if success && !receipt {
		stored := cloneMulgaeResult(result)
		recent.success = &stored
	}
}

func (s *mulgaeReads) evictRecentLocked() {
	var oldest mulgaeKey
	var at time.Time
	first := true
	for key, recent := range s.recent {
		if first || recent.attempted.Before(at) {
			oldest, at, first = key, recent.attempted, false
		}
	}
	delete(s.recent, oldest)
}

func (s *mulgaeReads) admitLocked(key mulgaeKey, result clirunner.Result) {
	size := len(result.Snapshot.Data)
	if size > mulgaeReceiptBytes {
		return
	}
	if old := s.receipts[key]; old != nil {
		s.bytes -= old.size
		delete(s.receipts, key)
	}
	for len(s.receipts) >= mulgaeReceiptDocs || s.bytes+size > mulgaeReceiptBytes {
		var oldest mulgaeKey
		var order uint64
		first := true
		for key, entry := range s.receipts {
			if first || entry.order < order {
				oldest, order, first = key, entry.order, false
			}
		}
		s.bytes -= s.receipts[oldest].size
		delete(s.receipts, oldest)
	}
	s.order++
	s.receipts[key] = &mulgaeReceipt{result: cloneMulgaeResult(result), size: size, order: s.order}
	s.bytes += size
}

// mulgaeSources builds the Workspace runs list source and, with a review,
// the status source of that run. Both read through the shared store.
func (r *cockpitRegistry) mulgaeSources(cli *clirunner.Tool, scope mulgaeScope, target clirunner.Target, base fanin.Source, review string) []fanin.Source {
	var sources []fanin.Source
	run := mulgaeRunner(cli)
	// Callers pass literal read IDs (archtest §1.11).
	add := func(request clirunner.Request, dataKey string) *fanin.Source {
		id := request.ReadID
		request.Target = target
		validation := request
		// Validation only: the runner requires a demand check for polls.
		validation.Authorize = func(context.Context) bool { return false }
		dto, err := cli.BackgroundRead(validation)
		if err != nil {
			return nil
		}
		source := base
		source.Resource = target.WorkspaceID
		source.Stream, source.Mode, source.CLIRead, source.DataKey = id, "poll", id, dataKey
		source.Remote = dto.Remote && contracts.HasRemoteProjection(dto)
		source.Mulgae = &fanin.MulgaeSource{Target: target,
			Read: func(ctx context.Context, authorize func(context.Context) bool) (clirunner.Result, error) {
				var fence router.ReadFence
				if r.correlation != nil {
					fence = r.correlation.beginRouterRead(domain.ToolMulgae, target.WorkspaceID)
				}
				req := request
				req.Authorize = authorize
				res, err := r.mulgae.Read(ctx, scope, req, run)
				if err == nil && r.correlation != nil && res.Read.HasData() {
					r.correlation.observeMulgaeWatch(fence, target.WorkspaceID, id, res.Read.LocalData())
				}
				return res, err
			},
			Peek: func(ctx context.Context, authorize func(context.Context) bool) (clirunner.Result, bool) {
				req := request
				req.Authorize = authorize
				return r.mulgae.Peek(ctx, scope, req)
			},
		}
		sources = append(sources, source)
		return &sources[len(sources)-1]
	}
	add(clirunner.Request{ReadID: "runs list", Purpose: clirunner.PurposePoll}, "mulgae.runs")
	if review == "" {
		return sources
	}
	status := add(clirunner.Request{ReadID: "status", Params: clirunner.ReadParams{RunID: review}, Purpose: clirunner.PurposePoll}, "mulgae.status")
	if status != nil {
		status.Resource += "\x00" + review
		status.Mulgae.Terminal = func(ctx context.Context, receipt string, fetch bool, authorize func(context.Context) bool) map[string]clirunner.Result {
			return r.mulgaeTerminal(ctx, scope, target, run, review, receipt, fetch, authorize)
		}
	}
	return sources
}

// mulgaeTerminal returns the inspect and findings results of a verified
// receipt. Without fetch it is a cache lookup. A result whose revision is not
// the receipt is discarded.
func (r *cockpitRegistry) mulgaeTerminal(ctx context.Context, scope mulgaeScope, target clirunner.Target, run mulgaeRun,
	review, receipt string, fetch bool, authorize func(context.Context) bool) map[string]clirunner.Result {
	out := make(map[string]clirunner.Result)
	// Terminal requests carry literal read IDs (archtest §1.11).
	for _, req := range []clirunner.Request{
		{ReadID: "inspect", Purpose: clirunner.PurposeTerminal},
		{ReadID: "findings", Purpose: clirunner.PurposeTerminal},
	} {
		req.Target, req.Authorize = target, authorize
		req.Params = clirunner.ReadParams{RunID: review, Severity: "low", Limit: 100, PublicationReceipt: receipt}
		result, ok := r.mulgae.Peek(ctx, scope, req)
		if !ok {
			if !fetch {
				continue
			}
			var err error
			if result, err = r.mulgae.Read(ctx, scope, req, run); err != nil {
				continue
			}
		}
		if _, failed := result.Read.Failure(); failed || !result.Read.HasData() || result.Read.Metadata().Revision != receipt {
			continue
		}
		out[req.ReadID] = result
	}
	return out
}
