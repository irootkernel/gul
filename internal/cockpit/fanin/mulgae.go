package fanin

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/clirunner"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/domain"
)

// MulgaeSource polls one Mulgae read through the host store, which owns the
// cadence floors, shared flights and the publication-receipt cache.
// Terminal is set only on the status source. It returns the inspect and
// findings results of a verified receipt, keyed by read ID; with fetch unset
// it is a cache lookup.
type MulgaeSource struct {
	Target   clirunner.Target
	Read     func(context.Context, func(context.Context) bool) (clirunner.Result, error)
	Peek     func(context.Context, func(context.Context) bool) (clirunner.Result, bool)
	Terminal func(ctx context.Context, receipt string, fetch bool, authorize func(context.Context) bool) map[string]clirunner.Result
}

// errMulgaeRepair asks runPoll for the capped back-off of an operator fault.
var errMulgaeRepair = errors.New("mulgae operator repair")

func mulgaeTerminalState(state string) bool {
	switch state {
	case "completed", "degraded", "failed", "cancelled":
		return true
	}
	return false
}

// mulgaeCurrent builds a data frame. The marker covers the projected local
// data, so an unchanged poll is deduplicated and any change is published.
func mulgaeCurrent(result clirunner.Result, now time.Time) (Observation, error) {
	read := result.Read
	data := read.LocalData()
	if data == nil {
		return Observation{}, contracts.ErrIncompatible
	}
	if _, err := contracts.EventReadData(read, false); err != nil {
		return Observation{}, err
	}
	sum := sha256.Sum256(data)
	at := result.Snapshot.FetchedAt.UTC()
	if result.Snapshot.FetchedAt.IsZero() {
		at = now.UTC()
	}
	return Observation{Read: &read, mulgaeState: "current", observedAt: at,
		Marker: "current:" + read.Metadata().Revision + ":" + hex.EncodeToString(sum[:8])}, nil
}

// mulgaeStateValue is a data-free state entry, or a data-carrying stale entry
// when an earlier success exists. Each outage is reported once. A
// tool-declared code equal to BindingLost becomes the state, so only a
// live-loss frame carries it.
func (b *Broker) mulgaeStateValue(source Source, state string, failure contracts.RemoteError, keep bool) Observation {
	failure = contracts.RemoteError{Code: failure.Code, Class: failure.Class, Retryable: failure.Retryable}
	if failure.Code == BindingLost {
		failure.Code = state
	}
	if keep {
		b.mu.Lock()
		previous := b.tool(source.Tool).snapshots[source.snapshotKey()].value
		b.mu.Unlock()
		if previous.Read != nil {
			return Observation{Read: previous.Read, mulgaeState: "stale", mulgaeFailure: &failure,
				Marker: "mulgae-state:stale:" + failure.Code, observedAt: previous.observedAt}
		}
	}
	return Observation{mulgaeState: state, mulgaeFailure: &failure, Marker: "mulgae-state:" + state + ":" + failure.Code,
		observedAt: b.clock.Now().UTC()}
}

func (b *Broker) mulgaeAuthorize(source Source) func(context.Context) bool {
	return func(ctx context.Context) bool {
		visible, _, _ := b.authorizedDemand(source, false)
		return visible && ctx.Err() == nil
	}
}

// pollMulgae applies the outcome table of architecture §15.2.4. The status
// source stops on a per-run outcome; nothing here invalidates the tool except
// a contract mismatch.
func (b *Broker) pollMulgae(ctx context.Context, node *worker) (bool, error) {
	source := node.source
	status := source.CLIRead == "status"
	authorize := b.mulgaeAuthorize(source)
	result, err := source.Mulgae.Read(ctx, authorize)
	var cadence *clirunner.CadenceError
	switch {
	case ctx.Err() != nil && err == nil:
		// Every viewer left while the read completed. The host store floored
		// it, so runPoll records it too; nothing is emitted.
		return false, nil
	case ctx.Err() != nil:
		return false, ctx.Err()
	case errors.Is(err, clirunner.ErrDemand), errors.As(err, &cadence), errors.Is(err, contracts.ErrIncompatible),
		errors.Is(err, clirunner.ErrScopeChanged):
		return false, err
	case errors.Is(err, clirunner.ErrTarget):
		// The Workspace root moved or vanished; the next poll rechecks it.
		b.emit(ctx, node, "snapshot", b.mulgaeStateValue(source, "target_missing",
			contracts.RemoteError{Code: "target_missing", Class: contracts.ActionTargetMissing}, false), false)
		return false, err
	case err != nil:
		b.emit(ctx, node, "snapshot", b.mulgaeStateValue(source, "unavailable",
			contracts.RemoteError{Code: "unavailable", Class: contracts.ActionUnavailable, Retryable: true}, true), false)
		return false, err
	}
	if failure, failed := result.Read.Failure(); failed {
		var state string
		stop := false
		var outcome error = pollFailure(failure.Code)
		switch failure.Class {
		case contracts.ActionIncompatible:
			return false, contracts.ErrIncompatible
		case contracts.ActionEmpty:
			b.emit(ctx, node, "snapshot", b.mulgaeStateValue(source, "empty", failure, false), false)
			return false, nil
		case contracts.ActionTargetMissing, contracts.ActionTargetIncompatible:
			state, stop = string(failure.Class), status
		case contracts.ActionRefresh, contracts.ActionFixRequest, contracts.ActionDenied:
			state, stop = "unavailable", status
		case contracts.ActionOperatorRepair:
			state, outcome = "unavailable", errMulgaeRepair
		default: // unavailable, retry
			b.emit(ctx, node, "snapshot", b.mulgaeStateValue(source, "unavailable", failure, true), false)
			return false, outcome
		}
		b.emit(ctx, node, "snapshot", b.mulgaeStateValue(source, state, failure, false), false)
		if stop {
			// Re-polling the same argv cannot change a per-run outcome.
			return true, nil
		}
		return false, outcome
	}
	value, err := mulgaeCurrent(result, b.clock.Now())
	if err != nil {
		return false, err
	}
	b.emit(ctx, node, "snapshot", value, false)
	if !status {
		return false, nil
	}
	data, _ := contracts.EventReadData(result.Read, false)
	state, _ := data["run_state"].(string)
	switch {
	case state == "pending" || state == "running":
		node.reviewActive = true
	case mulgaeTerminalState(state):
		receipt := contracts.MulgaeTerminalReceipt(result.Read)
		if receipt != "" {
			b.mulgaeTerminal(ctx, node, receipt, node.reviewActive && authorize(ctx), authorize)
		}
		return true, nil
	}
	return false, nil
}

// peekMulgae serves the first poll after a reconnect from the store only. It
// reports whether the node may stop because its run is already terminal.
func (b *Broker) peekMulgae(ctx context.Context, node *worker) bool {
	source := node.source
	if source.Mulgae.Peek == nil {
		return false
	}
	authorize := b.mulgaeAuthorize(source)
	result, ok := source.Mulgae.Peek(ctx, authorize)
	if !ok {
		return false
	}
	value, err := mulgaeCurrent(result, b.clock.Now())
	if err != nil {
		return false
	}
	b.emit(ctx, node, "snapshot", value, false)
	if source.CLIRead != "status" {
		return false
	}
	data, _ := contracts.EventReadData(result.Read, false)
	state, _ := data["run_state"].(string)
	receipt := contracts.MulgaeTerminalReceipt(result.Read)
	if !mulgaeTerminalState(state) || receipt == "" {
		return false
	}
	b.mulgaeTerminal(ctx, node, receipt, false, authorize)
	return true
}

// mulgaeTerminal records the verified receipt for late viewers, then emits
// the cached or fetched terminal reads to every current viewer.
func (b *Broker) mulgaeTerminal(ctx context.Context, node *worker, receipt string, fetch bool, authorize func(context.Context) bool) {
	b.mu.Lock()
	node.terminalReceipt = receipt
	b.mu.Unlock()
	if node.source.Mulgae.Terminal == nil {
		return
	}
	for _, value := range mulgaeTerminalValues(node.source.Mulgae.Terminal(ctx, receipt, fetch, authorize)) {
		b.emit(ctx, node, "event", value, true)
	}
}

func mulgaeTerminalValues(reads map[string]clirunner.Result) []Observation {
	var out []Observation
	for _, id := range []string{"inspect", "findings"} {
		result, ok := reads[id]
		if !ok {
			continue
		}
		read := result.Read
		out = append(out, Observation{Read: &read, mulgaeState: "current", dataKey: "mulgae." + id,
			observedAt: result.Snapshot.FetchedAt.UTC()})
	}
	return out
}

// lateTerminal delivers a known terminal result to one subscription from the
// host cache, without a native call. The caller holds the broker lock.
func (b *Broker) lateTerminal(sub *Subscription) {
	if b.ctx.Err() != nil || sub.focus == Hidden || sub.visible == nil {
		return
	}
	for key, source := range sub.sources {
		node := b.nodes[key]
		if source.Mulgae == nil || source.Mulgae.Terminal == nil || node == nil || node.terminalReceipt == "" ||
			!node.sameBinding(source) || !sub.matches(source) {
			continue
		}
		receipt, era, visible, viewer := node.terminalReceipt, node.era, sub.visible, sub.viewer
		b.workers.Go(func() {
			authorize := func(ctx context.Context) bool { return ctx.Err() == nil && source.permits(visible, viewer) }
			values := mulgaeTerminalValues(source.Mulgae.Terminal(visible, receipt, false, authorize))
			b.mu.Lock()
			defer b.mu.Unlock()
			if visible.Err() != nil || sub.visible != visible || era != b.tool(domain.ToolMulgae).resyncEpoch {
				return
			}
			for _, value := range values {
				sub.enqueue(entry{source: source, kind: "event", era: era, value: value, terminal: true})
			}
		})
	}
}
