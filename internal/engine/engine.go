package engine

import (
	"context"
	"errors"
	"io"
	"sync"
	"time"

	"github.com/rootkernel/gul/internal/observation"
	"github.com/rootkernel/gul/internal/provider"
	"github.com/rootkernel/gul/internal/session"
)

type actor struct {
	binding session.Binding
	wake    chan struct{}
	mu      sync.Mutex
	cards   []provider.Card
}
type focus struct {
	subject string
	ids     map[string]bool
	expires time.Time
}

var errIdle = errors.New("session no longer needs a stream")

type Engine struct {
	Repo      Repository
	Provider  provider.Reader
	Authority Authority
	Ready     func(context.Context) error
	Hub       *Hub
	mu        sync.Mutex
	portsMu   sync.RWMutex
	actors    map[string]*actor
	focus     map[string]focus
	cancel    context.CancelFunc
	ctx       context.Context
	wg        sync.WaitGroup
	streams   chan struct{}
	originals originalCache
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
	return &Engine{Repo: repo, Provider: p, Authority: a, Ready: ready, Hub: NewHub(), actors: map[string]*actor{}, focus: map[string]focus{}, streams: make(chan struct{}, 6)}
}
func key(subject, id string) string { return subject + "\x00" + id }
func (e *Engine) Start(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.cancel != nil {
		return nil
	}
	bindings, err := e.Repo.Bindings(ctx)
	if err != nil {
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
	if e.actors[k] != nil {
		return
	}
	a := &actor{binding: b, wake: make(chan struct{}, 1)}
	e.actors[k] = a
	e.wg.Add(1)
	go func() { defer e.wg.Done(); e.run(e.ctx, a) }()
}
func (e *Engine) maintain(ctx context.Context) {
	defer e.wg.Done()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	nextPrune := time.Now()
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
		if time.Now().After(nextPrune) {
			_ = e.Repo.Prune(ctx, time.Now().UTC(), 30*24*time.Hour)
			nextPrune = time.Now().Add(time.Hour)
		}
	}
}
func (e *Engine) Stop(ctx context.Context) error {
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
	e.focus = map[string]focus{}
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
	defer e.mu.Unlock()
	now := time.Now()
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
				return ErrInvalid
			}
		}
		e.focus[key(subject, owner)] = focus{subject: subject, ids: selected, expires: now.Add(time.Minute)}
	}
	for id := range selected {
		if a := e.actors[key(subject, id)]; a != nil {
			select {
			case a.wake <- struct{}{}:
			default:
			}
		}
	}
	return nil
}
func (e *Engine) viewed(subject, id string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	now := time.Now()
	for _, f := range e.focus {
		if f.subject == subject && now.Before(f.expires) && f.ids[id] {
			return true
		}
	}
	return false
}
func (e *Engine) List(ctx context.Context, subject string) ([]Summary, error) {
	return e.Repo.List(ctx, subject)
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
func (e *Engine) Conversation(ctx context.Context, subject, id, before, after string, limit int) (Page, error) {
	page, err := e.Repo.Conversation(ctx, subject, id, before, after, limit)
	if err != nil || len(page.Items) > 0 {
		return page, err
	}
	s, err := e.Repo.Get(ctx, subject, id)
	if err != nil || !s.Snapshot.Closed {
		return page, err
	}
	// An empty older page is not a cache miss when retained content exists.
	if before != "" || after != "" {
		newest, err := e.Repo.Conversation(ctx, subject, id, "", "", 1)
		if err != nil || len(newest.Items) > 0 {
			return page, err
		}
	}
	return e.closedConversation(ctx, subject, id, before, after, limit)
}

func (e *Engine) resync(ctx context.Context, a *actor, activities []provider.Activity, cursor string) (Summary, provider.Bound, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	old, err := e.Repo.Get(ctx, a.binding.SubjectID, a.binding.ID)
	if err != nil {
		return old, provider.Bound{}, err
	}
	if e.Ready != nil {
		if err = e.Ready(ctx); err != nil {
			return old, provider.Bound{}, err
		}
	}
	p, authority := e.ports()
	if p == nil || authority == nil {
		return old, provider.Bound{}, errors.New("read provider unavailable")
	}
	b, err := authority.Resolve(ctx, a.binding)
	if err != nil {
		return old, b, err
	}
	snapshot, err := p.Snapshot(ctx, b)
	if err != nil {
		return old, b, err
	}
	batch := Batch{Snapshot: snapshot, Health: "READY", TimelineCursor: old.TimelineCursor, EventCursor: old.EventCursor, Activities: activities}
	if batch.TimelineCursor == "" {
		batch.TimelineCursor = "0"
	}
	if batch.EventCursor == "" {
		batch.EventCursor = "0"
	}
	if cursor != "" {
		batch.EventCursor = cursor
	}
	// A captured head may advance during paging. Progress is only a validated
	// provider cursor, and no DB transaction spans any of these reads.
	batchBytes := 0
	for {
		page, err := p.Timeline(ctx, b, batch.TimelineCursor)
		if err != nil {
			return old, b, err
		}
		batch.Items = append(batch.Items, page.Items...)
		for _, item := range page.Items {
			batchBytes += len(item.Text)
		}
		if !observation.Cursor(page.Head).Valid() || observation.Cursor(page.Head).Compare(observation.Cursor(batch.TimelineCursor)) < 0 {
			return old, b, ErrInvalid
		}
		if page.Next == "" {
			batch.TimelineCursor = page.Head
			break
		}
		if !observation.Cursor(page.Next).Valid() || observation.Cursor(page.Next).Compare(observation.Cursor(batch.TimelineCursor)) <= 0 {
			return old, b, ErrInvalid
		}
		batch.TimelineCursor = page.Next
		if len(batch.Items) >= 1000 || batchBytes >= 8<<20 {
			// Retain forward progress through large histories without accumulating
			// them in memory or advancing the event checkpoint before its activity.
			previous := old.Snapshot
			if previous.At.IsZero() {
				previous.At = time.Now().UTC()
			}
			if err = e.Repo.Commit(ctx, a.binding.SubjectID, a.binding.ID, Batch{Snapshot: previous, Health: old.Health, TimelineCursor: batch.TimelineCursor, EventCursor: old.EventCursor, Items: batch.Items}); err != nil {
				return old, b, err
			}
			e.Hub.Publish(a.binding.SubjectID, a.binding.ID, "conversation")
			batch.Items = nil
			batchBytes = 0
		}
	}
	cards, err := p.Cards(ctx, b)
	if err != nil {
		return old, b, err
	}
	active, pending, err := p.Aggregate(ctx, b)
	if err != nil {
		return old, b, err
	}
	batch.Snapshot.Active = batch.Snapshot.Active || active
	batch.Snapshot.Pending = max(batch.Snapshot.Pending, pending)
	if err = e.Repo.Commit(ctx, a.binding.SubjectID, a.binding.ID, batch); err != nil {
		return old, b, err
	}
	a.mu.Lock()
	a.cards = append([]provider.Card(nil), cards...)
	a.mu.Unlock()
	// The browser never observes new data until the durable batch committed.
	e.Hub.Publish(a.binding.SubjectID, a.binding.ID, "state")
	if len(batch.Items) > 0 {
		e.Hub.Publish(a.binding.SubjectID, a.binding.ID, "conversation")
	}
	if len(activities) > 0 {
		e.Hub.Publish(a.binding.SubjectID, a.binding.ID, "activity")
	}
	fresh, err := e.Repo.Get(ctx, a.binding.SubjectID, a.binding.ID)
	return fresh, b, err
}
func (e *Engine) failure(ctx context.Context, a *actor) {
	s, err := e.Repo.Get(ctx, a.binding.SubjectID, a.binding.ID)
	if err != nil {
		return
	}
	health := "UNAVAILABLE"
	if e.Ready != nil && e.Ready(ctx) != nil {
		health = "OFFLINE"
	}
	if s.Snapshot.At.IsZero() {
		s.Snapshot.At = time.Now().UTC()
	}
	if err = e.Repo.Commit(ctx, a.binding.SubjectID, a.binding.ID, Batch{Snapshot: s.Snapshot, Health: health, TimelineCursor: s.TimelineCursor, EventCursor: s.EventCursor}); err == nil {
		e.Hub.Publish(a.binding.SubjectID, a.binding.ID, "health")
	}
}
func (e *Engine) run(ctx context.Context, a *actor) {
	for {
		pollStarted := time.Now()
		if ctx.Err() != nil {
			return
		}
		old, err := e.Repo.Get(ctx, a.binding.SubjectID, a.binding.ID)
		if err == nil && old.Snapshot.Closed {
			e.wait(ctx, a, 10*time.Minute)
			continue
		}
		s, b, err := e.resync(ctx, a, nil, "")
		if err != nil {
			e.failure(ctx, a)
			e.wait(ctx, a, time.Until(pollStarted.Add(10*time.Second)))
			continue
		}
		if s.Snapshot.Closed {
			continue
		}
		active := e.viewed(a.binding.SubjectID, a.binding.ID) || s.Snapshot.Active || s.Snapshot.Pending > 0 || s.ManualResolution
		if active {
			streamed := false
			select {
			case e.streams <- struct{}{}:
				streamed = true
				err = e.watch(ctx, a, b, s.EventCursor)
				<-e.streams
			default:
			}
			if errors.Is(err, observation.ErrRefresh) {
				continue
			}
			if errors.Is(err, errIdle) {
				e.wait(ctx, a, 10*time.Minute)
				continue
			}
			if fresh, readErr := e.Repo.Get(ctx, a.binding.SubjectID, a.binding.ID); readErr == nil && fresh.Snapshot.Closed {
				continue
			}
			if err != nil && ctx.Err() == nil {
				e.failure(ctx, a)
			}
			if streamed {
				e.wait(ctx, a, 10*time.Second)
			} else {
				e.wait(ctx, a, time.Until(pollStarted.Add(10*time.Second)))
			}
		} else {
			e.wait(ctx, a, 10*time.Minute)
		}
	}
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
func (e *Engine) watch(ctx context.Context, a *actor, b provider.Bound, after string) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	p, _ := e.ports()
	if p == nil {
		return ErrInvalid
	}
	current, err := e.Repo.Get(ctx, a.binding.SubjectID, a.binding.ID)
	if err != nil {
		return err
	}
	needed := func() bool {
		return e.viewed(a.binding.SubjectID, a.binding.ID) || current.Snapshot.Active || current.Snapshot.Pending > 0 || current.ManualResolution
	}
	stream, err := p.Watch(ctx, b, after)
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
	cursor := after
	var activities []provider.Activity
	dirty := false
	flush := func() error {
		if !dirty {
			return nil
		}
		s, _, err := e.resync(ctx, a, activities, cursor)
		if err != nil {
			return err
		}
		activities = nil
		dirty = false
		current = s
		if s.Snapshot.Closed {
			return io.EOF
		}
		if !needed() {
			return errIdle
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
			if err = flush(); err != nil {
				return err
			}
			if !needed() {
				return errIdle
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
			if v.Heartbeat {
				if observation.Cursor(v.Head).Compare(observation.Cursor(cursor)) > 0 {
					dirty = true
					if err = flush(); err != nil {
						return err
					}
					return observation.ErrRefresh
				}
				continue
			}
			if v.End != "" {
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
			dirty = true
			if v.Activity != nil {
				activities = append(activities, *v.Activity)
			}
			if len(activities) >= 100 {
				if err = flush(); err != nil {
					return err
				}
			}
		}
	}
}
