package fanin

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	"github.com/rootkernel/gul/internal/domain"
)

type worker struct {
	source  Source
	running bool
	cancel  context.CancelFunc
	era     uint64
	marker  string
	stopped bool
	pollCooldown
	reconnectAt       time.Time
	detached          bool
	waitRetry         time.Duration
	waitScopes        []string
	reviewActive      bool
	terminalReceipt   string // A verified Mulgae publication receipt; guarded by the broker lock.
	peeked            bool   // The reconnect store lookup ran once.
	resumeCursor      string
	snapshotCompleted bool
	busyNotified      bool   // A resource stream over the slot limit, or a gated review, reported busy.
	resumeCleared     bool   // A stale resource stream cursor was dropped once.
	waitReported      bool   // The current wait outage was reported.
	waitEpoch         string // Last healthy wait epoch, preserved across an in-place outage.
}

// reconcile runs under the broker lock. A canceled slot stays occupied until
// the worker returns, including when the verified binding has been replaced.
func (b *Broker) reconcile() {
	close(b.changed)
	b.changed = make(chan struct{})
	if b.ctx.Err() != nil {
		return
	}
	current := make(map[Key]Source)
	snapshotKeys := make(map[snapshotKey]bool)
	streamed := make(map[string]bool)
	for _, sub := range b.subs {
		for key, source := range sub.sources {
			if source.Generation != b.tool(source.Tool).generation {
				continue
			}
			snapshotKeys[source.snapshotKey()] = true
			if found, exists := current[key]; !exists || source.ScopeKey < found.ScopeKey {
				current[key] = source
			}
			if source.Mode != "poll" {
				streamed[source.DataKey] = true
			}
		}
	}
	for key, node := range b.nodes {
		source, wanted := current[key]
		era := b.tool(key.Tool).resyncEpoch
		if !wanted || !node.sameBinding(source) || node.era != era {
			if node.running {
				node.detached = node.detached || !wanted
				node.cancel()
				continue
			}
			if wanted && node.sameBinding(source) && source.Mode == "wait" {
				// Transport retry state belongs to the slot, across a tool resync.
				b.nodes[key] = &worker{source: source, era: era, waitRetry: node.waitRetry}
			} else if wanted && node.sameBinding(source) && source.Mode == "sse" {
				// A new subscriber's source must resume the same verified stream.
				// The new broker epoch still requires a replacement snapshot.
				b.nodes[key] = &worker{source: source, era: era, resumeCursor: node.resumeCursor}
			} else {
				if node.source.Mode == "poll" {
					b.saveCooldown(key, node.pollCooldown)
				}
				delete(b.nodes, key)
			}
		}
	}
	for _, state := range b.tools {
		for key := range state.snapshots {
			if !snapshotKeys[key] && state.snapshots[key].value.Podway == nil {
				delete(state.snapshots, key)
			}
		}
	}
	if state := b.tools[domain.ToolPodway]; state != nil {
		b.trimPodwaySnapshots(state)
	}
	for key, source := range current {
		node := b.nodes[key]
		if node == nil {
			node = &worker{source: source, era: b.tool(key.Tool).resyncEpoch}
			if source.Mode == "poll" {
				node.pollCooldown = b.takeCooldown(key)
				node.reconnectAt = node.nextAllowedAt
			}
			b.nodes[key] = node
		}
		if node.era != b.tool(key.Tool).resyncEpoch || !node.sameBinding(source) {
			continue
		}
		var scopes []string
		var demand bool
		if source.Mode == "wait" {
			scopes = b.visibleWaitScopes(source)
			demand = len(scopes) != 0
		} else {
			demand = b.hasView(source)
		}
		if source.Mode == "poll" && streamed[source.DataKey] {
			demand = false
		}
		review := source.Tool == domain.ToolMulgae && source.CLIRead == "status"
		if review && b.mulgae != nil && b.mulgae != node {
			// One review is polled at a time. Viewers of the others see busy
			// until the gate admits them.
			if demand && !node.running && !node.stopped && !node.busyNotified {
				node.busyNotified = true
				b.publish(entry{source: source, kind: "snapshot", era: node.era,
					value: Observation{mulgaeState: "busy", Marker: "mulgae-state:busy:"}})
			}
			demand = false
		}
		generation, quarantined := b.tool(key.Tool).incompatible[key]
		if source.ResourceStream {
			if demand && !node.stopped && !slices.Contains(b.streamQueue[key.Tool], key) {
				b.streamQueue[key.Tool] = append(b.streamQueue[key.Tool], key)
			}
			if node.running && !demand {
				node.cancel()
			}
			continue
		}
		switch {
		case node.running && (!demand || !slices.Equal(scopes, node.waitScopes)):
			node.cancel()
		case demand && !node.running && !node.stopped && (!quarantined || generation != source.Generation):
			if review {
				b.mulgae = node
				node.busyNotified = false
			}
			b.start(node, scopes)
		}
	}
	b.admitStreams(current)
}

func (b *Broker) start(node *worker, scopes []string) {
	ctx, cancel := context.WithCancel(b.ctx)
	node.running, node.cancel, node.waitScopes = true, cancel, scopes
	b.workers.Go(func() { b.run(ctx, node) })
}

// admitStreams starts pending resource streams in order of first demand.
// Running streams, including canceled ones that have not returned, keep
// their slots. A stream over the limit reports busy once.
func (b *Broker) admitStreams(current map[Key]Source) {
	for tool, queue := range b.streamQueue {
		state := b.tool(tool)
		queue = slices.DeleteFunc(queue, func(key Key) bool {
			source, wanted := current[key]
			node := b.nodes[key]
			return !wanted || node == nil || node.stopped || !b.hasView(source)
		})
		b.streamQueue[tool] = queue
		if len(queue) == 0 {
			delete(b.streamQueue, tool)
			continue
		}
		running := 0
		for key, node := range b.nodes {
			if key.Tool == tool && node.running && node.source.ResourceStream {
				running++
			}
		}
		for _, key := range queue {
			source, node := current[key], b.nodes[key]
			generation, quarantined := state.incompatible[key]
			if node.running || node.era != state.resyncEpoch || !node.sameBinding(source) ||
				quarantined && generation == source.Generation {
				continue
			}
			if running < resourceStreamLimit {
				node.busyNotified = false
				if cached, ok := state.snapshots[source.snapshotKey()]; ok && cached.value.serviceState == "busy" {
					delete(state.snapshots, source.snapshotKey())
				}
				b.start(node, nil)
				running++
			} else if !node.busyNotified {
				node.busyNotified = true
				b.publish(entry{source: source, kind: "snapshot", era: node.era,
					value: Observation{serviceState: "busy", Marker: "state:busy"}})
			}
		}
	}
}

func (n *worker) sameBinding(source Source) bool {
	return n.source.Generation == source.Generation && (source.Mode == "wait" || n.source.ScopeKey == source.ScopeKey)
}

// visibleWaitScopes inspects only registered selections under the broker lock.
func (b *Broker) visibleWaitScopes(source Source) []string {
	var scopes []string
	for _, sub := range b.subs {
		current, exists := sub.sources[source.Key]
		if exists && sub.focus != Hidden && sub.ctx.Err() == nil && current.Generation == source.Generation && sub.matches(current) &&
			!slices.Contains(scopes, current.ScopeKey) {
			scopes = append(scopes, current.ScopeKey)
		}
	}
	slices.Sort(scopes)
	return scopes
}

// Each scope reads its own snapshot. Only the marker observation is shared.
func (b *Broker) waitBindings(ctx context.Context, slot Source) []Source {
	type candidate struct {
		source Source
		ctx    context.Context
		viewer Viewer
	}
	for ctx.Err() == nil {
		b.mu.Lock()
		changed := b.changed
		var candidates []candidate
		for _, sub := range b.subs {
			source, exists := sub.sources[slot.Key]
			if exists && sub.focus != Hidden && source.Generation == slot.Generation && sub.matches(source) {
				candidates = append(candidates, candidate{source, sub.visible, sub.viewer})
			}
		}
		b.mu.Unlock()
		var authorized []Source
		for _, view := range candidates {
			if view.source.permits(view.ctx, view.viewer) && resourceFilter(view.source).owned(view.ctx, view.viewer) &&
				!slices.ContainsFunc(authorized, func(s Source) bool {
					return s.ScopeKey == view.source.ScopeKey
				}) {
				authorized = append(authorized, view.source)
			}
		}
		if len(authorized) != 0 && ctx.Err() == nil {
			return authorized
		}
		select {
		case <-ctx.Done():
		case <-changed:
		}
	}
	return nil
}

// hasView checks only in-memory state. Host permission callbacks can perform
// I/O and must run outside the lock shared by unrelated subscribers and tools.
func (b *Broker) hasView(source Source) bool {
	for _, sub := range b.subs {
		if sub.focus != Hidden && sub.ctx.Err() == nil && sub.matches(source) {
			return true
		}
	}
	return false
}

func (b *Broker) authorizedDemand(source Source, localOnly bool) (visible, focused bool, changed <-chan struct{}) {
	type view struct {
		context.Context
		Viewer
		Focus
	}
	var views []view
	b.mu.Lock()
	changed = b.changed
	for _, sub := range b.subs {
		if sub.focus != Hidden && sub.matches(source) && (!localOnly || sub.viewer.Origin != Remote) {
			views = append(views, view{sub.visible, sub.viewer, sub.focus})
		}
	}
	b.mu.Unlock()
	for _, v := range views {
		if source.permits(v.Context, v.Viewer) {
			visible = true
			if v.Focus == Focused {
				return true, true, changed
			}
		}
	}
	return visible, false, changed
}

func (b *Broker) waitForView(ctx context.Context, source Source) bool {
	for ctx.Err() == nil {
		if visible, _, changed := b.authorizedDemand(source, false); visible {
			return true
		} else {
			select {
			case <-ctx.Done():
			case <-changed:
			}
		}
	}
	return false
}

func (b *Broker) run(ctx context.Context, node *worker) {
	var err error
	switch node.source.Mode {
	case "wait":
		err = b.runWait(ctx, node)
	case "sse", "ndjson":
		if node.source.ResourceStream {
			err = b.runResourceStream(ctx, node)
		} else {
			err = b.runStream(ctx, node)
		}
	case "poll":
		err = b.runPoll(ctx, node)
	}
	var resyncTool domain.ToolID
	var onResync func(domain.ToolID)
	b.mu.Lock()
	active := ctx.Err() == nil && !errors.Is(err, context.Canceled)
	node.cancel()
	node.running = false
	if node.detached {
		node.reconnectAt, node.detached = node.nextAllowedAt, false
	}
	if b.mulgae == node {
		b.mulgae = nil
	}
	state := b.tool(node.source.Tool)
	if active && node.era == state.resyncEpoch {
		cause := &node.source
		if node.source.Mode == "wait" {
			cause = nil // The slot serves all authorized scopes of the resource.
		}
		switch {
		case errors.Is(err, ErrResync):
			b.invalidate(node.source.Tool, cause, true)
			resyncTool, onResync = node.source.Tool, b.onResync
		case errors.Is(err, contracts.ErrIncompatible):
			b.invalidate(node.source.Tool, cause, true)
			resyncTool, onResync = node.source.Tool, b.onResync
			state.incompatible[node.source.Key] = node.source.Generation
			for _, sub := range b.subs {
				if source, exists := sub.sources[node.source.Key]; exists && node.sameBinding(source) {
					sub.enqueue(entry{source: source, kind: "incompatible", era: state.resyncEpoch})
				}
			}
		case err == nil:
			node.stopped = true
		}
	}
	b.reconcile()
	b.mu.Unlock()
	if onResync != nil && resyncTool != "" {
		onResync(resyncTool)
	}
}

func (b *Broker) invalidate(tool domain.ToolID, cause *Source, notify bool) {
	state := b.tool(tool)
	state.resyncEpoch++
	state.floor, state.replay, state.bytes = b.sequence+1, nil, 0
	clear(state.snapshots)
	for key, node := range b.nodes {
		if key.Tool == tool && node.running {
			node.cancel()
		}
	}
	for _, sub := range b.subs {
		sub.drop(tool)
		if notify {
			sub.enqueueResync(tool, cause)
		}
	}
}

func (b *Broker) publish(item entry) {
	if item.kind == "snapshot" || item.kind == "event" {
		state := b.tool(item.source.Tool)
		b.sequence++
		item.seq = b.sequence
		if item.kind == "snapshot" {
			state.snapshots[item.source.snapshotKey()] = item
		}
		state.replay = append(state.replay, item)
		state.bytes += observationBytes(item.value)
		for len(state.replay) > replayLimit || state.bytes > replayBytes {
			evicted := state.replay[0]
			state.floor = max(state.floor, evicted.seq)
			state.bytes -= observationBytes(evicted.value)
			state.replay[0] = entry{}
			state.replay = state.replay[1:]
		}
	}
	for _, sub := range b.subs {
		sub.enqueue(item)
	}
}

func observationBytes(value Observation) int {
	if value.Podway != nil {
		return value.Podway.size()
	}
	if len(value.Native) != 0 {
		return len(value.Native)
	}
	if value.Read != nil {
		return len(value.Read.LocalData())
	}
	return 0
}

func (b *Broker) emit(ctx context.Context, node *worker, kind string, value Observation, terminal bool) {
	b.emitFrom(ctx, node, node.source, kind, value, terminal)
}

func (b *Broker) emitFrom(ctx context.Context, node *worker, source Source, kind string, value Observation, terminal bool) {
	b.mu.Lock()
	state := b.tool(source.Tool)
	if ctx.Err() != nil || node.era != state.resyncEpoch {
		b.mu.Unlock()
		return
	}
	cached, hasSnapshot := state.snapshots[source.snapshotKey()]
	marker := node.marker
	if kind == "snapshot" {
		marker = cached.value.Marker
	}
	empty := value.Read == nil && len(value.Native) == 0 && value.gaoriState == "" && value.sanhoState == "" &&
		value.serviceState == "" && value.mulgaeState == ""
	unchanged := !terminal && value.Marker != "" && value.Marker == marker
	if !empty && !unchanged && !terminal && source.Mode != "wait" {
		node.marker = value.Marker
	}
	if source.Mode == "poll" && kind == "snapshot" {
		for _, sub := range b.subs {
			era, waiting := sub.waiting[source.Key]
			if !waiting || era != node.era || !sub.matches(source) || empty && !hasSnapshot {
				continue
			}
			delete(sub.waiting, source.Key)
			sub.dropBeforeSnapshot(source)
			if empty || unchanged {
				cached.seq = 0
				sub.enqueue(cached)
			}
		}
	}
	var onObserve func(Source, Observation)
	if !empty && !unchanged {
		if value.Replace && kind == "snapshot" {
			// A per-source replacement supersedes only this source's queued records.
			for _, sub := range b.subs {
				if sub.matches(source) {
					sub.dropBeforeSnapshot(source)
				}
			}
		}
		b.publish(entry{source: source, kind: kind, value: value, era: node.era, terminal: terminal})
		onObserve = b.onObserve
	}
	b.mu.Unlock()
	if onObserve != nil {
		onObserve(source, value)
	}
}

func (b *Broker) runWait(ctx context.Context, node *worker) error {
	if node.source.InvalidationOnly {
		return b.runInvalidationWait(ctx, node)
	}
	err := b.waitCycle(ctx, node)
	if err == nil || errors.Is(err, ErrResync) || errors.Is(err, contracts.ErrIncompatible) || ctx.Err() != nil {
		return err
	}
	delay := max(time.Second, node.waitRetry)
	if delay == time.Second {
		node.waitRetry = 2 * time.Second
	} else {
		node.waitRetry = 5 * time.Second
	}
	// A transport failure can break the observation sequence. Clear this
	// tool and recapture the marker after the retry delay.
	if b.pause(ctx, delay) {
		return ErrResync
	}
	return ctx.Err()
}

func (b *Broker) waitCycle(ctx context.Context, node *worker) error {
	sources := b.waitBindings(ctx, node.source)
	if len(sources) == 0 {
		return ctx.Err()
	}
	baseline, err := sources[0].Baseline(ctx)
	if err != nil {
		return err
	}
	// While an outage is reported, a successful baseline and read do not end
	// it: only a successful Wait does, so a wait-only fault cannot flap.
	if !node.waitReported {
		for _, source := range sources {
			if err := b.waitSnapshot(ctx, node, source, baseline, false); err != nil {
				return err
			}
		}
		node.waitEpoch = baseline.Epoch
	}
	for {
		sources = b.waitBindings(ctx, node.source)
		if len(sources) == 0 {
			return ctx.Err()
		}
		wait := sources[0].Wait
		if node.waitReported && sources[0].WaitRecovery != nil {
			wait = sources[0].WaitRecovery
		}
		next, err := wait(ctx, baseline)
		if err != nil {
			return err
		}
		if err := comparePair(baseline, next); err != nil {
			if errors.Is(err, ErrResync) {
				node.waitRetry = 0
				node.waitReported = false
				node.waitEpoch = ""
			}
			return err
		}
		// If the controller restarted onto a new epoch while an outage was
		// reported (A -> fault -> B -> B), emit a tool-wide resync rather than
		// a plain current frame.
		if node.waitEpoch != "" && next.Epoch != node.waitEpoch {
			node.waitRetry = 0
			node.waitReported = false
			node.waitEpoch = ""
			return ErrResync
		}
		recovered := node.waitReported
		if next != baseline || recovered {
			for _, source := range sources {
				if err := b.waitSnapshot(ctx, node, source, next, next != baseline); err != nil {
					return err
				}
			}
			baseline = next
		}
		node.waitEpoch = next.Epoch
		node.waitRetry = 0
		node.waitReported = false
	}
}

func comparePair(previous, observed serviceclient.ChangeMarker) error {
	if observed.Epoch == "" {
		return contracts.ErrIncompatible
	}
	if previous.Epoch != observed.Epoch {
		return ErrResync
	}
	if observed.Generation < previous.Generation {
		return contracts.ErrIncompatible
	}
	return nil
}

func (b *Broker) waitSnapshot(ctx context.Context, node *worker, source Source, baseline serviceclient.ChangeMarker, advanced bool) error {
	if baseline.Epoch == "" {
		return contracts.ErrIncompatible
	}
	value, err := source.Read(ctx, "")
	if err != nil {
		return err
	}
	if value.Pair == nil && advanced {
		observed, err := source.Baseline(ctx)
		if err != nil {
			return err
		}
		value.Pair = &observed
	}
	if value.Pair != nil {
		if err := comparePair(baseline, *value.Pair); err != nil {
			return err
		}
	}
	// Keep the pre-read marker for the next wait. The read may already
	// include a newer revision. emit deduplicates it on the next re-read.
	b.emitFrom(ctx, node, source, "snapshot", value, false)
	return nil
}

func (b *Broker) runStream(ctx context.Context, node *worker) error {
	source := node.source
	resume := node.resumeCursor
	backoff := 250 * time.Millisecond
	openedBefore := false
	capture := func() error {
		value, err := source.Read(ctx, "")
		if err == nil {
			b.emit(ctx, node, "snapshot", value, false)
		}
		return err
	}
	for b.waitForView(ctx, source) {
		if resume == "" && source.Mode != "sse" {
			if err := capture(); err != nil {
				if errors.Is(err, contracts.ErrIncompatible) {
					return err
				}
				b.pause(ctx, backoff)
				backoff = min(2*backoff, 5*time.Second)
				continue
			}
		}
		received := false
		next, err := source.Open(ctx, resume, func() error {
			if source.Mode == "sse" && !node.snapshotCompleted {
				if err := capture(); err != nil {
					return err
				}
				node.snapshotCompleted = true
			}
			if source.InvalidationOnly && openedBefore {
				b.emit(ctx, node, "event", Observation{Native: []byte("{}"), LibraryPolicyChanged: true}, false)
			}
			openedBefore = true
			return nil
		}, func(value Observation) {
			received = true
			b.emit(ctx, node, "event", value, false)
		})
		if ctx.Err() != nil {
			break
		}
		if errors.Is(err, ErrResync) {
			node.resumeCursor, node.snapshotCompleted = next, false
			return err
		}
		if err == nil || errors.Is(err, contracts.ErrIncompatible) {
			node.resumeCursor, node.snapshotCompleted = "", false
			return err
		}
		if received {
			backoff = 250 * time.Millisecond
		}
		if !b.pause(ctx, backoff) {
			break
		}
		if (received || resume != "") && next == "" {
			node.resumeCursor, node.snapshotCompleted = "", false
			return ErrResync
		}
		resume, node.resumeCursor = next, next
		backoff = min(2*backoff, 5*time.Second)
	}
	return ctx.Err()
}

func (b *Broker) pause(ctx context.Context, delay time.Duration) bool {
	timer := b.clock.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.Done():
		return true
	}
}
