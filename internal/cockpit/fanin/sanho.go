package fanin

import (
	"context"
	"errors"

	"github.com/rootkernel/gul/internal/cockpit/anchors"
	"github.com/rootkernel/gul/internal/cockpit/clirunner"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/domain"
)

// SanhoSource polls `sanho -C <worktree-root> status --json` on a verified
// worktree when Sanho advertises observation_reads_hardened: true (TASK-015 / D34).
type SanhoSource struct {
	Ref    anchors.Ref
	Target clirunner.Target
	Read   func(context.Context, func(context.Context) bool) (contracts.ReadResult, error)
}

// ResetSanhoMarker clears a Sanho poller's cached deduplication marker when an
// explicit status Invoke observes a different state or revision, so the next
// steady background poll converges back to authoritative state instead of being
// suppressed as unchanged.
func (b *Broker) ResetSanhoMarker(workspace string, worktree anchors.WorktreeBinding, observedMarker string) {
	if b == nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for key, node := range b.nodes {
		if key.Tool == domain.ToolSanho && key.workspace == workspace && key.worktree == worktree &&
			node.marker != "" && node.marker != observedMarker {
			node.marker = ""
		}
	}
	if state := b.tools[domain.ToolSanho]; state != nil {
		for sk, cached := range state.snapshots {
			if sk.Key.Tool == domain.ToolSanho && sk.Key.workspace == workspace && sk.Key.worktree == worktree &&
				cached.value.Marker != "" && cached.value.Marker != observedMarker {
				cached.value.Marker = ""
				state.snapshots[sk] = cached
			}
		}
	}
}

// sanhoDemand evaluates per-worktree visibility and focus so only the focused
// worktree polls at 15s while other listed worktrees poll at 60s.
func (b *Broker) sanhoDemand(source Source) (visible, focused bool, changed <-chan struct{}) {
	type view struct {
		context.Context
		Viewer
		Focus
	}
	var views []view
	b.mu.Lock()
	changed = b.changed
	for _, sub := range b.subs {
		if sub.focus != Hidden && sub.matches(source) {
			views = append(views, view{sub.visible, sub.viewer, sub.focus})
		}
	}
	b.mu.Unlock()
	for _, v := range views {
		if source.permits(v.Context, v.Viewer) {
			visible = true
			if v.Focus == Focused && (len(v.Viewer.WorktreeRefs) == 0 || v.Viewer.WorktreeRef == source.Sanho.Ref) {
				return true, true, changed
			}
		}
	}
	return visible, false, changed
}

func (b *Broker) pollSanho(ctx context.Context, node *worker) error {
	source := node.source
	authorize := func(ctx context.Context) bool {
		visible, focused, _ := b.sanhoDemand(source)
		return visible && ctx.Err() == nil && !node.pollDue(focused).After(b.clock.Now())
	}
	failureObservation := func(err error, state string, failure *contracts.RemoteError) (Observation, error) {
		if ctx.Err() != nil || errors.Is(err, clirunner.ErrDemand) || errors.Is(err, contracts.ErrIncompatible) {
			return Observation{}, err
		}
		if errors.Is(err, clirunner.ErrTarget) {
			state = "target_missing"
			failure = &contracts.RemoteError{Code: "target_missing", Class: contracts.ActionTargetMissing}
		}
		observed := b.clock.Now().UTC()
		if state != "" {
			marker := state
			if failure != nil && failure.Code != "" {
				marker += ":" + failure.Code
			}
			return Observation{sanhoState: state, sanhoFailure: failure, Marker: marker, observedAt: observed}, err
		}
		if failure == nil {
			failure = &contracts.RemoteError{Code: "unavailable", Class: contracts.ActionUnavailable}
		}
		b.mu.Lock()
		previous := b.tool(source.Tool).snapshots[source.snapshotKey()].value
		b.mu.Unlock()
		if previous.Read == nil {
			return Observation{sanhoState: "unavailable", sanhoFailure: failure, Marker: "unavailable:" + failure.Code, observedAt: observed}, err
		}
		return Observation{
			Read: previous.Read, sanhoState: "stale", sanhoFailure: failure,
			Marker:     "stale:" + previous.Read.Metadata().Revision + ":" + failure.Code,
			observedAt: previous.observedAt,
		}, err
	}
	read := func() (Observation, error) {
		result, err := source.Sanho.Read(ctx, authorize)
		if err != nil {
			return failureObservation(err, "", nil)
		}
		observed := b.clock.Now().UTC()
		if failure, failed := result.Failure(); failed {
			switch {
			case failure.Class == contracts.ActionEmpty && failure.Code == "not_in_workspace":
				return Observation{sanhoState: "empty", Marker: "empty", observedAt: observed}, nil
			case failure.Class == contracts.ActionTargetIncompatible:
				return failureObservation(pollFailure(failure.Code), "target_incompatible", &failure)
			default:
				return failureObservation(pollFailure(failure.Code), "", &failure)
			}
		}
		value, err := FromRead(result)
		if err != nil {
			return failureObservation(err, "", nil)
		}
		value.Marker = "current:" + value.Marker
		value.sanhoState, value.observedAt = "current", observed
		if reason, degraded := result.SanhoSiblingsDegraded(); degraded {
			return value, pollFailure("siblings_degraded:" + reason)
		}
		return value, nil
	}
	value, err := read()
	if err == nil || value.sanhoState != "" {
		b.emit(ctx, node, "snapshot", value, false)
	}
	return err
}
