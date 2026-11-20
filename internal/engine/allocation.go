package engine

import (
	"context"
	"sort"
	"time"
)

type candidate struct {
	summary  Summary
	observed time.Time
}
type watchLease struct {
	cancel context.CancelFunc
	done   chan struct{}
	since  time.Time
}

func (e *Engine) viewedLocked(subject, id string, now time.Time) bool {
	for _, f := range e.focus {
		if f.subject == subject && now.Before(f.expires) && f.ids[id] {
			return true
		}
	}
	return false
}
func (e *Engine) priority(s Summary, now time.Time) int {
	if s.Snapshot.Closed || s.Snapshot.Closing && s.Snapshot.Attention {
		return 0
	}
	if e.viewedLocked(s.SubjectID, s.ID, now) {
		return 4
	}
	if s.Snapshot.Pending > 0 {
		return 3
	}
	if s.Snapshot.Active {
		return 2
	}
	if s.ManualResolution {
		return 1
	}
	return 0
}

// rebalance runs under e.mu. Revoked leases retain their semaphore slots until
// watch has cancelled, closed and joined its receive goroutine.
func (e *Engine) rebalance(now time.Time) []chan struct{} {
	keys := []string{}
	foreground := 0
	for k, c := range e.candidates {
		p := e.priority(c.summary, now)
		if p > 0 {
			keys = append(keys, k)
		}
		if p == 4 {
			foreground++
		}
	}
	sort.Slice(keys, func(i, j int) bool {
		a, b := e.candidates[keys[i]], e.candidates[keys[j]]
		pa, pb := e.priority(a.summary, now), e.priority(b.summary, now)
		if pa != pb {
			return pa > pb
		}
		pinned := func(k string, p int) bool {
			l := e.leases[k]
			if l != nil {
				return p == 4 && foreground <= 6 || now.Sub(l.since) < 9*time.Second
			}
			// A selected actor refreshes state before acquiring its slot. Keep
			// that bounded reservation stable while its observation timestamp
			// changes; otherwise every ready actor can push itself out of line.
			since, selected := e.pendingSince[k]
			return selected && now.Sub(since) < 9*time.Second
		}
		ia, ib := pinned(keys[i], pa), pinned(keys[j], pb)
		if ia != ib {
			return ia
		}
		// Expired equal-priority leases yield to waiting peers even when a
		// quiet stream has delivered no durable event since admission.
		la, lb := e.leases[keys[i]], e.leases[keys[j]]
		if (la == nil) != (lb == nil) {
			return la == nil
		}
		if !a.observed.Equal(b.observed) {
			return a.observed.Before(b.observed)
		}
		return keys[i] < keys[j]
	})
	e.desired = map[string]bool{}
	for i, k := range keys {
		if i < 6 {
			e.desired[k] = true
		}
	}
	if e.pendingSince == nil {
		e.pendingSince = map[string]time.Time{}
	}
	for k := range e.pendingSince {
		if !e.desired[k] || e.leases[k] != nil {
			delete(e.pendingSince, k)
		}
	}
	for k := range e.desired {
		if e.leases[k] == nil {
			if _, ok := e.pendingSince[k]; !ok {
				e.pendingSince[k] = now
			}
		}
	}
	wait := []chan struct{}{}
	for k, l := range e.leases {
		if !e.desired[k] {
			l.cancel()
			wait = append(wait, l.done)
		}
	}
	for k := range e.desired {
		if e.leases[k] == nil {
			if a := e.actors[k]; a != nil {
				select {
				case a.wake <- struct{}{}:
				default:
				}
			}
		}
	}
	return wait
}
func (e *Engine) observeCandidate(a *actor, s Summary) {
	e.mu.Lock()
	defer e.mu.Unlock()
	now := e.now()
	e.candidates[key(a.binding.SubjectID, a.binding.ID)] = candidate{s, now}
	e.rebalance(now)
}
func (e *Engine) acquire(ctx context.Context, a *actor) (context.Context, func(), bool) {
	k := key(a.binding.SubjectID, a.binding.ID)
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.desired[k] || e.leases[k] != nil {
		return nil, nil, false
	}
	select {
	case e.streams <- struct{}{}:
	default:
		return nil, nil, false
	}
	leaseCtx, cancel := context.WithCancel(ctx)
	l := &watchLease{cancel: cancel, done: make(chan struct{}), since: e.now()}
	e.leases[k] = l
	delete(e.pendingSince, k)
	return leaseCtx, func() {
		cancel()
		e.mu.Lock()
		delete(e.leases, k)
		<-e.streams
		close(l.done)
		e.rebalance(e.now())
		e.mu.Unlock()
	}, true
}

func (e *Engine) freshness(subject, id string, summary Summary) string {
	if summary.Snapshot.Closed {
		return "polling"
	}
	if summary.Snapshot.Closing && summary.Snapshot.Attention {
		return "stale"
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	k := key(subject, id)
	if e.paused[k] {
		return "stale"
	}
	if e.leases[k] != nil && e.desired[k] {
		return "streaming"
	}
	if e.viewedLocked(subject, id, e.now()) {
		return "capacity_degraded"
	}
	return "polling"
}
