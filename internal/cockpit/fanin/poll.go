package fanin

import (
	"context"
	"errors"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/clirunner"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/domain"
)

func validCLIPoll(source Source) bool {
	return clirunner.PollAllowed(source.Tool, source.CLIRead)
}

func cadence(source Source, focused bool) (interval, cap time.Duration) {
	switch source.Tool {
	case domain.ToolPodway:
		if focused {
			return 2 * time.Second, 30 * time.Second
		}
		return 10 * time.Second, 30 * time.Second
	case domain.ToolMulgae:
		if source.CLIRead == "status" {
			return 10 * time.Second, time.Minute
		}
		return 30 * time.Second, time.Minute
	case domain.ToolSanho:
		if focused {
			return 15 * time.Second, 5 * time.Minute
		}
		return 60 * time.Second, 5 * time.Minute
	default:
		return 10 * time.Second, time.Minute
	}
}

type pollFailure string

func (e pollFailure) Error() string { return string(e) }

type pollCooldown struct {
	lastCompleted time.Time
	nextAllowedAt time.Time
	backoff       time.Duration
	reason        pollFailure
}

func (saved pollCooldown) retainedUntil(key Key) time.Time {
	if (key.Tool == domain.ToolPodway || key.Tool == domain.ToolSanho) && !saved.lastCompleted.IsZero() {
		interval, _ := cadence(Source{Key: key}, false)
		if unfocused := saved.lastCompleted.Add(interval); unfocused.After(saved.nextAllowedAt) {
			return unfocused
		}
	}
	return saved.nextAllowedAt
}

func (n *worker) pollDue(focused bool) time.Time {
	if !n.lastCompleted.IsZero() {
		interval, _ := cadence(n.source, focused)
		due := n.lastCompleted.Add(max(interval, n.backoff))
		if n.source.Tool == domain.ToolSanho || due.After(n.reconnectAt) {
			return due
		}
	}
	return n.reconnectAt
}

// Cooldowns retain only timing state. Expired entries are pruned and the
// oldest deadline is evicted if the retained set reaches its bound.
func (b *Broker) saveCooldown(key Key, cooldown pollCooldown) {
	now := b.clock.Now()
	if !cooldown.retainedUntil(key).After(now) {
		return
	}
	var earliest Key
	for candidate, saved := range b.cooldowns {
		if !saved.retainedUntil(candidate).After(now) {
			delete(b.cooldowns, candidate)
		} else if earliest.Tool == "" || saved.retainedUntil(candidate).Before(b.cooldowns[earliest].retainedUntil(earliest)) {
			earliest = candidate
		}
	}
	if len(b.cooldowns) == cooldownLimit {
		delete(b.cooldowns, earliest)
	}
	b.cooldowns[key] = cooldown
}

func (b *Broker) takeCooldown(key Key) pollCooldown {
	saved := b.cooldowns[key]
	delete(b.cooldowns, key)
	if saved.retainedUntil(key).After(b.clock.Now()) {
		return saved
	}
	return pollCooldown{}
}

func (b *Broker) runPoll(ctx context.Context, node *worker) error {
	source := node.source
	for ctx.Err() == nil {
		var binding Source
		var visible, focused bool
		var changed <-chan struct{}
		if source.Podway != nil {
			binding, focused, changed = b.pollDemand(ctx, source, nil)
			visible = binding.Podway != nil
		} else if source.Sanho != nil {
			visible, focused, changed = b.sanhoDemand(source)
		} else {
			visible, focused, changed = b.authorizedDemand(source, false)
		}
		if !visible {
			select {
			case <-ctx.Done():
			case <-changed:
			}
			continue
		}
		interval, cap := cadence(source, focused)
		delay := node.pollDue(focused).Sub(b.clock.Now())
		if source.Mulgae != nil && !node.peeked && node.backoff == 0 && !node.reconnectAt.IsZero() && delay > 0 {
			// A reconnect inside the floor shows the stored result once.
			node.peeked = true
			if b.peekMulgae(ctx, node) {
				return nil
			}
		}
		if delay > 0 {
			timer := b.clock.NewTimer(delay)
			select {
			case <-ctx.Done():
			case <-changed:
			case <-timer.Done():
			}
			timer.Stop()
			continue
		}

		var done bool
		var err error
		if source.Podway != nil {
			err = b.pollPodway(ctx, node, binding)
			if errors.Is(err, clirunner.ErrDemand) {
				continue // The compact subprocess never started.
			}
		} else if source.Gaori != nil {
			err = b.pollGaori(ctx, node)
			if errors.Is(err, clirunner.ErrDemand) {
				continue
			}
		} else if source.Sanho != nil {
			err = b.pollSanho(ctx, node)
			if errors.Is(err, clirunner.ErrDemand) {
				continue
			}
		} else if source.Mulgae != nil {
			done, err = b.pollMulgae(ctx, node)
			if errors.Is(err, clirunner.ErrDemand) {
				// Nothing was spawned. Wait for the demand to change.
				select {
				case <-ctx.Done():
				case <-changed:
				}
				continue
			}
		} else {
			done, err = b.poll(ctx, node)
		}
		// A Mulgae read that returned before the cancellation completed, and
		// the host store floored it. Record it so the saved cooldown keeps
		// the floor and a reconnect peeks the store (architecture §15.2.4).
		completed := source.Mulgae != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded)
		if ctx.Err() != nil && !completed {
			return ctx.Err()
		}
		node.lastCompleted, node.reconnectAt = b.clock.Now(), time.Time{}
		if errors.Is(err, ErrResync) {
			node.backoff = 0
			node.reason = ""
			node.nextAllowedAt = time.Time{}
			return err
		}
		var failure pollFailure
		_ = errors.As(err, &failure)
		var floor *clirunner.CadenceError
		switch {
		case errors.As(err, &floor):
			// The host store refused inside its floor; retry when it ends.
			node.backoff = max(floor.RetryAfter, interval)
		case errors.Is(err, clirunner.ErrScopeChanged):
			// The registration or Workspace changed under a shared read; the
			// refreshed source keeps its cadence instead of backing off.
		case errors.Is(err, errMulgaeRepair):
			node.backoff = cap
		case failure == "WORKSPACE_MAINTENANCE":
			if node.reason == failure {
				node.backoff = time.Minute
			} else {
				node.backoff = 30 * time.Second
			}
		case failure == "WORKSPACE_BUSY" && source.Tool == domain.ToolPodway:
			if node.reason != failure {
				node.backoff = 0
			}
			node.backoff = min(cap, 2*max(interval, node.backoff))
		case err == nil || source.Podway != nil:
			node.backoff = 0
		default:
			node.backoff = min(cap, 2*max(interval, node.backoff))
		}
		node.reason = failure
		node.nextAllowedAt = node.lastCompleted.Add(max(interval, node.backoff))
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if done || errors.Is(err, contracts.ErrIncompatible) || errors.Is(err, ErrResync) {
			return err
		}
	}
	return ctx.Err()
}

func (b *Broker) poll(ctx context.Context, node *worker) (bool, error) {
	source := node.source
	marker := b.pollMarker(node)
	value, err := source.Read(ctx, marker)
	if err != nil {
		if source.SnapshotPoll && source.Tool == domain.ToolSorage && ctx.Err() == nil && !errors.Is(err, ErrResync) {
			class := contracts.ActionUnavailable
			if errors.Is(err, contracts.ErrIncompatible) {
				class = contracts.ActionIncompatible
			}
			b.emit(ctx, node, "snapshot", stateObservation(class, &contracts.RemoteError{Code: BindingLost, Class: class}), false)
		}
		return false, err
	}
	kind := "snapshot"
	if marker != "" {
		kind = "event"
	}
	b.emit(ctx, node, kind, value, false)
	return false, nil
}

func (b *Broker) pollMarker(node *worker) string {
	source := node.source
	if source.CLIRead != "" || source.SnapshotPoll || node.marker == "" {
		return ""
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, exists := b.tool(source.Tool).snapshots[source.snapshotKey()]; !exists {
		return ""
	}
	for _, sub := range b.subs {
		if era, waiting := sub.waiting[source.Key]; waiting && era == node.era {
			return ""
		}
	}
	return node.marker
}

// GaoriSource reads a bounded page from the selected worktree.
type GaoriSource struct {
	Target clirunner.Target
	Read   func(context.Context, clirunner.ReadParams, func(context.Context) bool) (contracts.ReadResult, error)
}

func (b *Broker) pollGaori(ctx context.Context, node *worker) error {
	source := node.source
	authorize := func(ctx context.Context) bool {
		visible, _, _ := b.authorizedDemand(source, false)
		return visible && ctx.Err() == nil
	}
	failureObservation := func(err error, state string) (Observation, error) {
		if errors.Is(err, clirunner.ErrDemand) || errors.Is(err, contracts.ErrIncompatible) {
			return Observation{}, err
		}
		if errors.Is(err, clirunner.ErrTarget) {
			state = "target_missing"
		}
		if state != "" {
			return Observation{gaoriState: state, observedAt: b.clock.Now().UTC()}, err
		}
		b.mu.Lock()
		previous := b.tool(source.Tool).snapshots[source.snapshotKey()].value
		b.mu.Unlock()
		if previous.Read == nil {
			return Observation{}, err
		}
		return Observation{Read: previous.Read, gaoriState: "stale", observedAt: previous.observedAt}, err
	}
	read := func() (Observation, error) {
		result, err := source.Gaori.Read(ctx, clirunner.ReadParams{Scope: "all", IncludeRunning: true, Limit: 50}, authorize)
		if err != nil {
			return failureObservation(err, "")
		}
		observed := b.clock.Now().UTC()
		if failure, failed := result.Failure(); failed {
			switch {
			case failure.Class == contracts.ActionEmpty && failure.Code == "config_not_found":
				return Observation{gaoriState: "empty", Marker: "empty", observedAt: observed}, nil
			case failure.Class == contracts.ActionTargetIncompatible:
				return failureObservation(pollFailure(failure.Code), "target_incompatible")
			}
		}
		value, err := FromRead(result)
		if err != nil {
			return failureObservation(err, "")
		}
		value.Marker = "revision:" + value.Marker
		value.gaoriState, value.observedAt = "current", observed
		return value, nil
	}
	value, err := read()
	if err == nil || value.gaoriState != "" {
		b.emit(ctx, node, "snapshot", value, false)
	}
	return err
}
