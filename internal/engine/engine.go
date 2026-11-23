package engine

import (
	"context"
	"errors"
	"io"
	"sync"
	"time"

	session "github.com/rootkernel/gul/internal/controller/model"
	"github.com/rootkernel/gul/internal/provider"
	"github.com/rootkernel/gul/internal/provider/observation"
	"github.com/rootkernel/gul/internal/push"
)

type actor struct {
	binding        session.Binding
	wake           chan struct{}
	mu             sync.Mutex
	cards          []provider.Card
	historyWake    chan provider.Bound
	cancel         context.CancelFunc
	stopped        chan struct{}
	remaining      int
	aggregateAt    time.Time
	observedAt     time.Time
	aggregate      provider.AggregateState
	activitySource string
}
type focus struct {
	subject string
	ids     map[string]bool
	expires time.Time
}

var errIdle = errors.New("session no longer needs a stream")
var errNotReady = errors.New("read provider unavailable")

type Engine struct {
	Repo               Repository
	Provider           provider.Reader
	Authority          Authority
	Ready              func(context.Context) error
	Hub                *Hub
	V2Port             provider.PublicV2Port
	V2Store            V2WriteStore
	Provisioning       ProvisioningSelector
	ProvisioningFile   string
	Workspaces         WorkspaceRevalidator
	Controllers        V2ControllerStore
	mu                 sync.Mutex
	portsMu            sync.RWMutex
	attemptMu          sync.Mutex
	attemptLocks       map[string]*sync.Mutex
	actors             map[string]*actor
	paused             map[string]bool
	focus              map[string]focus
	cancel             context.CancelFunc
	ctx                context.Context
	wg                 sync.WaitGroup
	streams            chan struct{}
	candidates         map[string]candidate
	leases             map[string]*watchLease
	desired            map[string]bool
	pendingSince       map[string]time.Time
	originals          originalCache
	interactionMu      sync.Mutex
	interactionAnswers map[string]retainedInteractionAnswer
	Now                func() time.Time

	onPushSignal          func()
	conversationRetention time.Duration
}

func (e *Engine) SetOnPushSignal(fn func()) {
	e.portsMu.Lock()
	e.onPushSignal = fn
	e.portsMu.Unlock()
}

func (e *Engine) notifyPush() {
	e.portsMu.RLock()
	fn := e.onPushSignal
	e.portsMu.RUnlock()
	if fn != nil {
		fn()
	}
}

// Attach publishes qualified ports without replacing the already mounted read
// engine or any browser stream. Existing actors retry from durable cursors.
func (e *Engine) Attach(p provider.Reader, a Authority) {
	e.portsMu.Lock()
	e.Provider = p
	e.Authority = a
	e.portsMu.Unlock()
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, actor := range e.actors {
		select {
		case actor.wake <- struct{}{}:
		default:
		}
	}
}

func (e *Engine) AttachV2(port provider.PublicV2Port, store V2WriteStore, ws WorkspaceRevalidator, ctrl V2ControllerStore, prov ProvisioningSelector, provFile string) {
	e.portsMu.Lock()
	e.V2Port = port
	e.V2Store = store
	e.Workspaces = ws
	e.Controllers = ctrl
	if prov != nil {
		e.Provisioning = prov
	}
	if provFile != "" {
		e.ProvisioningFile = provFile
	}
	e.portsMu.Unlock()
}
func (e *Engine) ports() (provider.Reader, Authority) {
	e.portsMu.RLock()
	defer e.portsMu.RUnlock()
	return e.Provider, e.Authority
}

// Wake schedules observation after a retained v1 mutation without retrying it.
func (e *Engine) Wake(subject, id string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if a := e.actors[key(subject, id)]; a != nil {
		select {
		case a.wake <- struct{}{}:
		default:
		}
	}
}

func New(repo Repository, p provider.Reader, a Authority, ready func(context.Context) error) *Engine {
	return &Engine{Repo: repo, Provider: p, Authority: a, Ready: ready, Hub: NewHub(), actors: map[string]*actor{}, focus: map[string]focus{}, streams: make(chan struct{}, 6), candidates: map[string]candidate{}, leases: map[string]*watchLease{}, desired: map[string]bool{}, conversationRetention: 30 * 24 * time.Hour}
}

// SetConversationRetention configures this engine before its first Start.
func (e *Engine) SetConversationRetention(retention time.Duration) error {
	if retention <= 0 {
		return ErrInvalid
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.ctx != nil {
		return ErrConflict
	}
	e.conversationRetention = retention
	return nil
}

// PruneConversation applies the same configured policy used by maintenance.
// The repository owns the closed-content cutoff; no replay or draft is removed.
func (e *Engine) PruneConversation(ctx context.Context, now time.Time) error {
	e.mu.Lock()
	retention := e.conversationRetention
	e.mu.Unlock()
	if retention <= 0 {
		return ErrInvalid
	}
	return e.Repo.Prune(ctx, now, retention)
}

const idleDraftRetention = 30 * 24 * time.Hour

type maintenanceRepository interface {
	PruneMaintenance(context.Context, time.Time, time.Duration) ([]string, error)
}

// PruneMaintenance expires idle editable drafts untouched for 30 days and
// purges expired legacy replay rows without disturbing active attempts.
func (e *Engine) PruneMaintenance(ctx context.Context, now time.Time) error {
	repo, ok := e.Repo.(maintenanceRepository)
	if !ok {
		return nil
	}
	tombstoned, err := repo.PruneMaintenance(ctx, now, idleDraftRetention)
	if err != nil {
		return err
	}
	e.portsMu.RLock()
	store := e.V2Store
	e.portsMu.RUnlock()
	store.RemoveAttachments(tombstoned)
	return nil
}

func key(subject, id string) string { return subject + "\x00" + id }

// RecoverV2Material reclaims only files excluded by the durable ownership map.
// The production host also calls it before attaching v2 to its running read engine.
func (e *Engine) RecoverV2Material(ctx context.Context) error {
	repo, ok := e.Repo.(interface {
		ListTombstonedAttachments(context.Context) ([]string, error)
		ListRetainedV2WriteRelpaths(context.Context) (map[string]bool, error)
	})
	e.portsMu.RLock()
	store := e.V2Store
	e.portsMu.RUnlock()
	if !ok || store.Root == "" {
		return nil
	}
	tomb, err := repo.ListTombstonedAttachments(ctx)
	if err != nil {
		return err
	}
	retained, err := repo.ListRetainedV2WriteRelpaths(ctx)
	if err != nil {
		return err
	}
	store.RemoveAttachments(tomb)
	store.SweepOrphans(retained)
	return nil
}

func (e *Engine) Start(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.cancel != nil {
		return nil
	}
	if recovery, ok := e.Repo.(interface{ RecoverV2Releases(context.Context) error }); ok {
		if err := recovery.RecoverV2Releases(ctx); err != nil {
			return err
		}
	}
	bindings, err := e.Repo.Bindings(ctx)
	if err != nil {
		return err
	}
	if err := e.RecoverV2Material(ctx); err != nil {
		return err
	}
	e.ctx, e.cancel = context.WithCancel(context.Background())
	for _, b := range bindings {
		e.add(b)
	}
	e.wg.Add(1)
	go e.maintain(e.ctx)
	return nil
}
func (e *Engine) add(b session.Binding) {
	k := key(b.SubjectID, b.ID)
	if e.actors[k] != nil || e.paused[k] {
		return
	}
	ctx, cancel := context.WithCancel(e.ctx)
	a := &actor{binding: b, wake: make(chan struct{}, 1), historyWake: make(chan provider.Bound, 1), cancel: cancel, stopped: make(chan struct{}), remaining: 2}
	e.actors[k] = a
	e.wg.Add(1)
	go func() { defer e.wg.Done(); defer a.finished(); e.run(ctx, a) }()
	e.wg.Add(1)
	go func() { defer e.wg.Done(); defer a.finished(); e.historyLoop(ctx, a) }()
}
func (e *Engine) maintain(ctx context.Context) {
	defer e.wg.Done()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	nextPrune := e.now()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		// Binding discovery performs no provider calls and never gates existing actors.
		bindings, err := e.Repo.Bindings(ctx)
		if err == nil {
			e.mu.Lock()
			for _, b := range bindings {
				e.add(b)
			}
			e.mu.Unlock()
		}
		e.mu.Lock()
		now := e.now()
		e.rebalance(now)
		e.mu.Unlock()
		if now.After(nextPrune) {
			_ = e.PruneConversation(ctx, now.UTC())
			_ = e.PruneMaintenance(ctx, now.UTC())
			nextPrune = now.Add(time.Hour)
		}
	}
}
func (e *Engine) Stop(ctx context.Context) error {
	defer e.ClearInteractionMemory()
	e.mu.Lock()
	cancel := e.cancel
	e.mu.Unlock()
	if cancel == nil {
		return nil
	}
	cancel()
	done := make(chan struct{})
	go func() { e.wg.Wait(); close(done) }()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-done:
	}
	e.mu.Lock()
	e.cancel = nil
	e.actors = map[string]*actor{}
	e.paused = map[string]bool{}
	e.focus = map[string]focus{}
	e.candidates = map[string]candidate{}
	e.leases = map[string]*watchLease{}
	e.desired = map[string]bool{}
	e.pendingSince = nil
	e.originals.clear()
	e.mu.Unlock()
	return nil
}
func (e *Engine) Focus(ctx context.Context, subject, owner string, ids []string, visible bool) error {
	if owner == "" || len(owner) > 256 || len(ids) > 32 {
		return ErrInvalid
	}
	selected := map[string]bool{}
	for _, id := range ids {
		if _, err := e.Repo.Binding(ctx, subject, id); err != nil {
			return ErrNotFound
		}
		selected[id] = true
	}
	e.mu.Lock()

	now := e.now()
	for k, f := range e.focus {
		if now.After(f.expires) {
			delete(e.focus, k)
		}
	}
	if !visible {
		delete(e.focus, key(subject, owner))
	} else {
		if len(e.focus) >= 256 {
			if _, ok := e.focus[key(subject, owner)]; !ok {
				e.mu.Unlock()
				return ErrInvalid
			}
		}
		e.focus[key(subject, owner)] = focus{subject: subject, ids: selected, expires: now.Add(time.Minute)}
	}
	for id := range selected {
		if a := e.actors[key(subject, id)]; a != nil && e.leases[key(subject, id)] == nil {
			select {
			case a.wake <- struct{}{}:
			default:
			}
		}
	}
	wait := e.rebalance(now)
	e.mu.Unlock()
	for _, done := range wait {
		select {
		case <-done:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return nil
}
func (e *Engine) viewed(subject, id string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.viewedLocked(subject, id, e.now())
}

func (e *Engine) List(ctx context.Context, subject string) ([]Summary, error) {
	rows, err := e.Repo.List(ctx, subject)
	for i := range rows {
		rows[i].Freshness = e.freshness(subject, rows[i].ID, rows[i])
	}
	return rows, err
}
func (e *Engine) Get(ctx context.Context, subject, id string) (Summary, error) {
	s, err := e.Repo.Get(ctx, subject, id)
	if err != nil {
		return s, err
	}
	changed, err := e.Repo.MarkRead(ctx, subject, id)
	if err != nil {
		return s, err
	}
	s.Unread = false
	s.Freshness = e.freshness(subject, id, s)
	if changed {
		e.Hub.Publish(subject, id, "summary")
	}
	e.mu.Lock()
	a := e.actors[key(subject, id)]
	e.mu.Unlock()
	if a != nil {
		a.mu.Lock()
		s.Snapshot.Cards = append([]provider.Card(nil), a.cards...)
		a.mu.Unlock()
	}
	return s, nil
}

type conversationQueryRepository interface {
	ConversationQuery(context.Context, string, string, ConversationQuery) (Page, error)
}

func (e *Engine) Conversation(ctx context.Context, subject, id, before, after string, limit int) (Page, error) {
	return e.ConversationQuery(ctx, subject, id, ConversationQuery{Before: before, After: after, Limit: limit})
}

func (e *Engine) ConversationQuery(ctx context.Context, subject, id string, q ConversationQuery) (Page, error) {
	var page Page
	var err error
	if qr, ok := e.Repo.(conversationQueryRepository); ok {
		page, err = qr.ConversationQuery(ctx, subject, id, q)
	} else {
		if q.Around != "" || q.Kind != "" {
			return Page{}, ErrInvalid
		}
		page, err = e.Repo.Conversation(ctx, subject, id, q.Before, q.After, q.Limit)
	}
	if err != nil {
		return page, err
	}
	s, err := e.Repo.Get(ctx, subject, id)
	if err != nil || !s.Snapshot.Closed {
		return page, err
	}
	if s.HistoryStatus != "ready" {
		refreshed, err := e.closedConversation(ctx, subject, id, q)
		// The local page is already bound to the authenticated session. Retain
		// it when a checked provider timeline temporarily cannot be refreshed.
		var failure *provider.ReadFailure
		if len(page.Items) > 0 && ctx.Err() == nil && errors.As(err, &failure) &&
			(failure.Stage == provider.ReadReadiness || failure.Stage == provider.ReadRun || failure.Stage == provider.ReadTimeline) {
			switch failure.Disposition().Code {
			case "TRANSPORT_UNAVAILABLE", "DEADLINE_EXCEEDED":
				page.RetainedWhileUnavailable = true
				return page, nil
			}
		}
		return refreshed, err
	}
	if len(page.Items) > 0 {
		return page, nil
	}
	// An empty older/filtered page is not a cache miss when retained content exists.
	if q.Before != "" || q.After != "" || q.Around != "" || q.Kind != "" {
		newest, err := e.Repo.Conversation(ctx, subject, id, "", "", 1)
		if err != nil || len(newest.Items) > 0 {
			return page, err
		}
	}
	return e.closedConversation(ctx, subject, id, q)
}

func (e *Engine) resync(ctx context.Context, a *actor, activities []provider.Activity, cursor string) (Summary, provider.Bound, error) {
	return e.resyncScope(ctx, a, activities, cursor, observation.AllAggregates|observation.Session|observation.Profile)
}
func (e *Engine) resyncScope(ctx context.Context, a *actor, activities []provider.Activity, cursor string, mask observation.Refresh, signals ...push.Signal) (Summary, provider.Bound, error) {
	parent := ctx
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	defer func() {
		if parent.Err() == nil {
			a.mu.Lock()
			a.observedAt = e.now()
			a.mu.Unlock()
		}
	}()
	old, err := e.Repo.Get(ctx, a.binding.SubjectID, a.binding.ID)
	if err != nil {
		return old, provider.Bound{}, err
	}
	if old.Snapshot.Closed {
		return old, provider.Bound{}, nil
	}
	if e.Ready != nil {
		if err = e.Ready(ctx); err != nil {
			return old, provider.Bound{}, errors.Join(errNotReady, err)
		}
	}
	p, authority := e.ports()
	if p == nil || authority == nil {
		return old, provider.Bound{}, errNotReady
	}
	b, err := authority.Resolve(ctx, a.binding)
	if err != nil {
		return old, b, err
	}
	snapshot := old.Snapshot
	if mask&(observation.Run|observation.Writer|observation.Profile) != 0 || snapshot.At.IsZero() {
		snapshot, err = p.Snapshot(ctx, b)
		if err != nil {
			return old, b, err
		}
	}
	a.mu.Lock()
	cards := append([]provider.Card(nil), a.cards...)
	aggregateDue := e.now().Sub(a.aggregateAt) >= 10*time.Second
	aggregate := a.aggregate
	a.mu.Unlock()
	if mask&observation.Interaction != 0 {
		cards, err = p.Cards(ctx, b)
		if err != nil {
			return old, b, err
		}
	}
	if mask&observation.Session != 0 || aggregateDue {
		var active bool
		var pending uint32
		var readErr error
		if extended, ok := p.(interface {
			AggregateState(context.Context, provider.Bound) (provider.AggregateState, error)
		}); ok {
			aggregate, readErr = extended.AggregateState(ctx, b)
		} else {
			active, pending, readErr = p.Aggregate(ctx, b)
			aggregate = provider.AggregateState{Active: active, Pending: pending}
		}
		if readErr != nil {
			return old, b, readErr
		}
		a.mu.Lock()
		a.aggregateAt = e.now()
		a.aggregate = aggregate
		a.mu.Unlock()
	}
	snapshot.Active = snapshot.Active || aggregate.Active
	snapshot.Pending = max(snapshot.Pending, aggregate.Pending)
	snapshot.Attention = snapshot.Attention || aggregate.Attention
	if snapshot.Closed {
		if checked, ok := p.(interface {
			ConfirmedClosure(context.Context, provider.Bound) (bool, error)
		}); ok {
			snapshot.Closed, err = checked.ConfirmedClosure(ctx, b)
			if err != nil {
				return old, b, err
			}
		}
	}
	if repo, ok := e.Repo.(operatorRepository); ok {
		pending, readErr := repo.PendingCloses(ctx, a.binding.SubjectID, a.binding.ID)
		if readErr != nil {
			return old, b, readErr
		}
		if len(pending) > 0 {
			adapter, ok := p.(*provider.V2Adapter)
			if !ok {
				// Composition may wrap the Reader to retain images/latest pages.
				// Operator observations use the separately attached checked v2 port.
				e.portsMu.RLock()
				port := e.V2Port
				e.portsMu.RUnlock()
				if port != nil {
					adapter, _ = provider.NewV2(port, nil)
					ok = true
				}
			}
			if ok {
				for _, attempt := range pending {
					if _, err := e.observeClose(ctx, repo, adapter, b, attempt); err != nil {
						return old, b, err
					}
				}
			}
		}
	}
	snapshot.Closing = aggregate.Closing && !snapshot.Closed
	snapshot.CloseProgressSignature = aggregate.ProgressSignature
	snapshot.Cards = cards
	snapshot.At = e.now().UTC()
	// Only a freshly checked pending list qualifies approvals. Event metadata
	// alone cannot manufacture a current card; polling uses the same source ID.
	qualified := make([]push.Signal, 0, len(signals)+len(cards))
	for _, signal := range signals {
		if signal.Source == "turn" {
			qualified = append(qualified, signal)
		}
	}
	if mask&observation.Interaction != 0 {
		for _, card := range cards {
			if provider.PushInteractionKind(card.Kind) {
				qualified = append(qualified, push.Signal{Source: "interaction", ID: card.ID, Kind: "approval"})
			}
		}
	}
	batch := Batch{BindingID: a.binding.ControllerBindingID, Snapshot: snapshot, Health: "READY", TimelineCursor: old.TimelineCursor, EventCursor: old.EventCursor, Activities: activities, PushSignals: qualified}
	if mask&observation.Timeline != 0 || snapshot.Closed && !old.Snapshot.Closed {
		batch.HistoryStatus = "pending"
	}
	if batch.EventCursor == "" {
		batch.EventCursor = "0"
	}
	if cursor != "" {
		batch.EventCursor = cursor
	}
	if err = e.Repo.Commit(ctx, a.binding.SubjectID, a.binding.ID, batch); err != nil {
		return old, b, err
	}
	if len(batch.PushSignals) > 0 {
		e.notifyPush()
	}
	a.mu.Lock()
	a.cards = cards
	a.mu.Unlock()
	e.Hub.Publish(a.binding.SubjectID, a.binding.ID, "state")
	if len(activities) > 0 {
		e.Hub.Publish(a.binding.SubjectID, a.binding.ID, "activity")
	}
	if mask&observation.Timeline != 0 {
		e.scheduleHistory(a, b)
	}
	fresh, err := e.Repo.Get(ctx, a.binding.SubjectID, a.binding.ID)
	if err == nil {
		e.observeCandidate(a, fresh)
	}
	return fresh, b, err
}
func (e *Engine) failure(ctx context.Context, a *actor, cause error) {
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	s, err := e.Repo.Get(ctx, a.binding.SubjectID, a.binding.ID)
	if err != nil || s.Snapshot.Closed {
		return
	}
	health := "UNAVAILABLE"
	if errors.Is(cause, errNotReady) {
		health = "OFFLINE"
	}
	if s.Snapshot.At.IsZero() {
		s.Snapshot.At = e.now().UTC()
	}
	if err = e.Repo.Commit(ctx, a.binding.SubjectID, a.binding.ID, Batch{BindingID: a.binding.ControllerBindingID, Snapshot: s.Snapshot, Health: health, TimelineCursor: s.TimelineCursor, EventCursor: s.EventCursor}); err == nil {
		e.Hub.Publish(a.binding.SubjectID, a.binding.ID, "health")
	}
}
func (e *Engine) run(ctx context.Context, a *actor) {
	for {
		if ctx.Err() != nil {
			return
		}
		s, b, err := e.resync(ctx, a, nil, "")
		if err != nil {
			e.failure(ctx, a, err)
			e.wait(ctx, a, e.pollDelay(a))
			continue
		}
		if s.Snapshot.Closed {
			e.observeCandidate(a, s)
			e.wait(ctx, a, 10*time.Minute)
			continue
		}
		e.observeCandidate(a, s)
		active := s.Snapshot.Attention || e.viewed(a.binding.SubjectID, a.binding.ID) || s.Snapshot.Active || s.Snapshot.Pending > 0 || s.ManualResolution
		if active {
			if leaseCtx, release, ok := e.acquire(ctx, a); ok {
				// Consume allocation wakeups before opening the watch.
				select {
				case <-a.wake:
				default:
				}
				err = e.watch(leaseCtx, a, b, s)
				release()
			}

			if errors.Is(err, observation.ErrRefresh) {
				continue
			}
			if errors.Is(err, errIdle) {
				e.wait(ctx, a, e.pollDelay(a))
				continue
			}
			if err != nil && ctx.Err() == nil && !errors.Is(err, context.Canceled) {
				e.failure(ctx, a, err)
			}
			e.wait(ctx, a, e.pollDelay(a))
		} else {
			e.wait(ctx, a, 10*time.Minute)
		}
	}
}

// Reserve the complete five-second observation budget before the ten-second
// completion deadline, including when an existing stream was just revoked.
func (e *Engine) pollDelay(a *actor) time.Duration {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.observedAt.Add(5 * time.Second).Sub(e.now())
}
func (e *Engine) wait(ctx context.Context, a *actor, d time.Duration) {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-a.wake:
	case <-timer.C:
	}
}
func (e *Engine) watch(ctx context.Context, a *actor, b provider.Bound, current Summary) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	p, _ := e.ports()
	if p == nil {
		return ErrInvalid
	}
	needed := func() bool {
		if current.Snapshot.Closing && current.Snapshot.Attention {
			return false
		}
		return e.viewed(a.binding.SubjectID, a.binding.ID) || current.Snapshot.Active || current.Snapshot.Pending > 0 || current.ManualResolution
	}
	noStream := func() error {
		if current.Snapshot.Attention && !current.Snapshot.Closing {
			return observation.ErrRefresh // Keep settlement on bounded polling.
		}
		return errIdle
	}
	// Opening a stream shares the five seconds reserved before the next bounded
	// observation: four seconds for setup and one for failure bookkeeping.
	opening := time.AfterFunc(4*time.Second, cancel)
	stream, err := p.Watch(ctx, b, current.EventCursor)
	if !opening.Stop() {
		cancel()
		if stream != nil {
			_ = stream.Close()
		}
		return context.DeadlineExceeded
	}
	if err != nil {
		return err
	}
	defer stream.Close()
	type received struct {
		event provider.Event
		err   error
	}
	incoming := make(chan received, 100)
	readerDone := make(chan struct{})
	go func() {
		defer close(readerDone)
		for {
			v, err := stream.Receive()
			select {
			case incoming <- received{v, err}:
			case <-ctx.Done():
				return
			}
			if err != nil {
				return
			}
		}
	}()
	defer func() { cancel(); _ = stream.Close(); <-readerDone }()
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	watchdog := time.NewTimer(45 * time.Second)
	defer watchdog.Stop()
	cursor := current.EventCursor
	var activities []provider.Activity
	var signals []push.Signal
	dirty := false
	var mask observation.Refresh
	flush := func() error {
		if !dirty {
			return nil
		}
		s, _, err := e.resyncScope(ctx, a, activities, cursor, mask, signals...)
		if err != nil {
			return err
		}
		activities = nil
		signals = nil
		dirty = false
		mask = 0
		current = s
		if s.Snapshot.Closed {
			return io.EOF
		}
		if !needed() {
			return noStream()
		}
		return nil
	}
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-watchdog.C:
			return errors.New("provider heartbeat expired")
		case <-ticker.C:
			a.mu.Lock()
			aggregateDue := e.now().Sub(a.aggregateAt) >= 5*time.Second
			a.mu.Unlock()
			if aggregateDue {
				mask |= observation.Run | observation.Session | observation.Interaction
				dirty = true
			}
			if err = flush(); err != nil {
				return err
			}
			if !needed() {
				return noStream()
			}
		case <-a.wake:
			// A mutation may have changed provider state since this snapshot.
			return observation.ErrRefresh
		case r := <-incoming:
			if r.err != nil {
				if err = flush(); err != nil {
					return err
				}
				return r.err
			}
			if !watchdog.Stop() {
				select {
				case <-watchdog.C:
				default:
				}
			}
			watchdog.Reset(45 * time.Second)
			v := r.event
			if v.ActivitySource == "operational" || v.ActivitySource == "minimal" {
				a.mu.Lock()
				changed := a.activitySource != v.ActivitySource
				a.activitySource = v.ActivitySource
				a.mu.Unlock()
				if changed {
					e.Hub.Publish(a.binding.SubjectID, a.binding.ID, "activity")
				}
			}
			if v.Heartbeat {
				// A filtered durable head is advisory. Only delivered events advance
				// the checkpoint; liveness was already refreshed above.
				continue
			}

			if v.End != "" {
				mask |= observation.AllAggregates | observation.Session
				dirty = true
				if err = flush(); err != nil {
					return err
				}
				return io.EOF
			}
			if !observation.Cursor(v.Cursor).Valid() {
				return provider.ErrInvalid
			}
			if observation.Cursor(v.Cursor).Compare(observation.Cursor(cursor)) <= 0 {
				continue
			}
			cursor = v.Cursor
			mask |= v.Refresh
			dirty = true
			if v.Activity != nil {
				activities = append(activities, *v.Activity)
			}
			if v.PushSignal != nil {
				signals = append(signals, *v.PushSignal)
			}
			if len(activities) >= 100 || len(signals) >= 100 {
				if err = flush(); err != nil {
					return err
				}
			}
		}
	}
}

// ActivitySource is the last validated projection seen by this process. It does
// not establish current connectivity, complete history or mutation authority.
func (e *Engine) ActivitySource(subject, id string) string {
	e.mu.Lock()
	a := e.actors[key(subject, id)]
	e.mu.Unlock()
	if a == nil {
		return "unknown"
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.activitySource == "" {
		return "unknown"
	}
	return a.activitySource
}

func (e *Engine) Activity(ctx context.Context, subject, id string) ([]provider.Activity, error) {
	if _, err := e.Repo.Binding(ctx, subject, id); err != nil {
		return nil, ErrNotFound
	}
	if repo, ok := e.Repo.(interface {
		Activity(context.Context, string, string) ([]provider.Activity, error)
	}); ok {
		return repo.Activity(ctx, subject, id)
	}
	return []provider.Activity{}, nil
}

func (e *Engine) GetDraft(ctx context.Context, subject, id string) (Draft, error) {
	if _, err := e.Repo.Binding(ctx, subject, id); err != nil {
		return Draft{}, ErrNotFound
	}
	if repo, ok := e.Repo.(interface {
		GetDraft(context.Context, string, string) (Draft, error)
	}); ok {
		return repo.GetDraft(ctx, subject, id)
	}
	return Draft{}, nil
}

func (e *Engine) SaveDraft(ctx context.Context, subject, id string, expected uint64, content string) (Draft, error) {
	if repo, ok := e.Repo.(interface {
		SaveDraft(context.Context, string, string, uint64, string) (Draft, error)
	}); ok {
		return repo.SaveDraft(ctx, subject, id, expected, content)
	}
	if _, err := e.Repo.Binding(ctx, subject, id); err != nil {
		return Draft{}, ErrNotFound
	}
	return Draft{}, ErrInvalid
}

func (e *Engine) UpdateSession(ctx context.Context, subject, id string, patch SessionPatch) (Summary, error) {
	if repo, ok := e.Repo.(interface {
		UpdateSession(context.Context, string, string, SessionPatch) (Summary, error)
	}); ok {
		s, err := repo.UpdateSession(ctx, subject, id, patch)
		if err == nil {
			s.Freshness = e.freshness(subject, id, s)
			e.Hub.Publish(subject, id, "summary")
		}
		return s, err
	}
	if _, err := e.Repo.Binding(ctx, subject, id); err != nil {
		return Summary{}, ErrNotFound
	}
	return Summary{}, ErrInvalid
}
