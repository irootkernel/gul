package fanin

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/clirunner"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/domain"
)

func validCLIPoll(source Source) bool {
	return clirunner.PollAllowed(source.Tool, source.CLIRead) &&
		(source.Tool != domain.ToolGaori || source.Change != nil)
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
	default:
		return 10 * time.Second, time.Minute
	}
}

type pollFailure string

func (e pollFailure) Error() string { return string(e) }

type pollCooldown struct {
	polledAt      time.Time
	nextAllowedAt time.Time
	backoff       time.Duration
}

// Cooldowns retain only timing state. Expired entries are pruned and the
// oldest deadline is evicted if the retained set reaches its bound.
func (b *Broker) saveCooldown(key Key, cooldown pollCooldown) {
	now := b.clock.Now()
	if !cooldown.nextAllowedAt.After(now) {
		return
	}
	var earliest Key
	for candidate, saved := range b.cooldowns {
		if !saved.nextAllowedAt.After(now) {
			delete(b.cooldowns, candidate)
		} else if earliest.Tool == "" || saved.nextAllowedAt.Before(b.cooldowns[earliest].nextAllowedAt) {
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
	if saved.nextAllowedAt.After(b.clock.Now()) {
		return saved
	}
	return pollCooldown{}
}

func (b *Broker) runPoll(ctx context.Context, node *worker) error {
	source := node.source
	for ctx.Err() == nil {
		visible, focused, changed := b.authorizedDemand(source, false)
		if !visible {
			select {
			case <-ctx.Done():
			case <-changed:
			}
			continue
		}
		interval, cap := cadence(source, focused)
		due := node.reconnectAt
		if !node.nextAllowedAt.IsZero() {
			computed := node.polledAt.Add(max(interval, node.backoff))
			if computed.After(due) {
				due = computed
			}
		}
		delay := due.Sub(b.clock.Now())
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

		node.polledAt, node.reconnectAt = b.clock.Now(), time.Time{}
		node.nextAllowedAt = node.polledAt.Add(max(interval, node.backoff))
		done, err := b.poll(ctx, node)
		if done || errors.Is(err, contracts.ErrIncompatible) || errors.Is(err, ErrResync) {
			return err
		}
		var failure pollFailure
		switch {
		case errors.As(err, &failure) && failure == "WORKSPACE_MAINTENANCE":
			node.backoff = min(time.Minute, max(30*time.Second, 2*node.backoff))
		case ctx.Err() != nil:
			return ctx.Err()
		case err == nil:
			node.backoff = 0
		default:
			node.backoff = min(cap, 2*max(interval, node.backoff))
		}
		node.nextAllowedAt = node.polledAt.Add(max(interval, node.backoff))
	}
	return ctx.Err()
}

func (b *Broker) poll(ctx context.Context, node *worker) (bool, error) {
	source := node.source
	var change string
	if source.Change != nil {
		var err error
		change, err = source.Change(ctx)
		if err != nil || change == "" {
			return false, err
		}
		if change == node.change {
			b.emit(ctx, node, "snapshot", Observation{}, false)
			return false, nil
		}
	}
	marker := b.pollMarker(node)
	value, err := source.Read(ctx, marker)
	if err != nil {
		return false, err
	}
	node.change = change
	kind := "snapshot"
	if marker != "" {
		kind = "event"
	}
	b.emit(ctx, node, kind, value, false)

	if source.Tool != domain.ToolMulgae || source.CLIRead != "status" || value.Read == nil {
		return false, nil
	}
	data, _ := contracts.EventReadData(*value.Read, false)
	state, _ := data["run_state"].(string)
	switch strings.ToLower(state) {
	case "queued", "pending", "starting", "running", "in_progress":
		node.reviewActive = true
	case "completed", "degraded", "failed", "cancelled":
		receipt, _ := data["publication_receipt"].(string)
		publication, _ := data["publication_status"].(string)
		if source.Terminal != nil && (receipt != "" || publication == "committed") {
			b.terminal(ctx, node, receipt, node.reviewActive)
		}
		return true, nil
	}
	return false, nil
}

func (b *Broker) pollMarker(node *worker) string {
	source := node.source
	if source.CLIRead != "" || node.marker == "" {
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
