package fanin

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/anchors"
	"github.com/rootkernel/gul/internal/cockpit/clirunner"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/domain"
)

const maxPodwaySnapshotBytes = 32 << 20
const retainedPodwayRows = 64

type PodwaySource struct {
	Ref               anchors.Ref
	Target            clirunner.Target
	AttachmentCurrent func(context.Context) bool
	Read              func(context.Context, string, clirunner.ReadParams, func(context.Context) bool) (contracts.ReadResult, error)
}

func (s *PodwaySource) live(ctx context.Context) bool {
	return s.Target.WorktreeValid() && (s.AttachmentCurrent == nil || s.AttachmentCurrent(ctx))
}

func validWorktreeSelection(viewer Viewer) bool {
	if viewer.WorktreeRef == "" && len(viewer.WorktreeRefs) == 0 {
		return true
	}
	if (viewer.Tool != domain.ToolPodway && viewer.Tool != domain.ToolGaori && viewer.Tool != domain.ToolSanho) || viewer.Workspace == "" || viewer.Review != "" || len(viewer.WorktreeRefs) > sourceLimit {
		return false
	}
	seen := make(map[anchors.Ref]bool)
	for _, ref := range viewer.WorktreeRefs {
		if _, err := anchors.ParseWorktreeRef(string(ref)); err != nil || seen[ref] {
			return false
		}
		seen[ref] = true
	}
	if viewer.WorktreeRef == "" {
		return true
	}
	_, err := anchors.ParseWorktreeRef(string(viewer.WorktreeRef))
	return err == nil && (len(seen) == 0 || seen[viewer.WorktreeRef])
}

type podwayMarker struct {
	UUID     string
	Sequence uint64
}

type podwaySession struct {
	Workspace string  `json:"workspace"`
	Sequence  *uint64 `json:"workspace_sequence"`
	Base      struct {
		Digest string `json:"digest"`
	} `json:"base"`
	Cursor struct {
		Session  string  `json:"session"`
		Revision *uint64 `json:"session_revision"`
		Group    *string `json:"selected_group"`
	} `json:"cursor"`
	Selection *struct {
		Execution  string `json:"execution"`
		Definition string `json:"definition_digest"`
	} `json:"selection"`
}

type podwaySnapshot struct {
	marker     podwayMarker
	lineage    uint64
	state      string
	observedAt time.Time
	failure    *contracts.RemoteError
	data       json.RawMessage
	observe    json.RawMessage
	dag        json.RawMessage
}

func (s *podwaySnapshot) size() int { return len(s.data) + len(s.observe) + len(s.dag) }

func podwayIdentity(read contracts.ReadResult) podwayMarker {
	var workspace struct {
		UUID     string  `json:"uuid"`
		Sequence *uint64 `json:"latest_workspace_sequence"`
	}
	if json.Unmarshal(read.LocalWorkspace(), &workspace) != nil || workspace.Sequence == nil {
		return podwayMarker{}
	}
	return podwayMarker{workspace.UUID, *workspace.Sequence}
}

func podwaySessionIdentity(read contracts.ReadResult, marker podwayMarker) (podwaySession, bool) {
	var view podwaySession
	ok := json.Unmarshal(read.LocalData(), &view) == nil && view.Workspace == marker.UUID &&
		view.Sequence != nil && *view.Sequence == marker.Sequence && view.Cursor.Session != "" && view.Cursor.Revision != nil
	return view, ok
}

// Read under one currently authorized subscription's workspace binding. A
// sibling subscriber can take over on the next poll if that binding loses demand.
func (b *Broker) pollPodway(ctx context.Context, node *worker, source Source) error {
	read := func(id string, params clirunner.ReadParams) (contracts.ReadResult, *contracts.RemoteError, error) {
		if !source.Podway.live(ctx) {
			return contracts.ReadResult{}, nil, clirunner.ErrTarget
		}
		authorize := func(ctx context.Context) bool {
			current, focused, _ := b.pollDemand(ctx, node.source, source.Podway)
			return current.Podway != nil &&
				(source.Podway.AttachmentCurrent == nil || source.Podway.AttachmentCurrent(ctx)) &&
				(id != "status --compact" || !node.pollDue(focused).After(b.clock.Now()))
		}
		value, err := source.Podway.Read(ctx, id, params, authorize)
		if errors.Is(err, clirunner.ErrDemand) && ctx.Err() == nil && !source.Podway.live(ctx) {
			err = clirunner.ErrTarget
		}
		if failure, failed := value.Failure(); failed {
			return value, &failure, err
		}
		return value, nil, err
	}
	previous := b.podwayCached(node)
	next := previous
	next.failure = nil
	reset := false
	publish := func() {
		if visible, _, _ := b.pollDemand(ctx, node.source, nil); visible.Podway == nil || ctx.Err() != nil {
			return
		}
		b.publishPodway(ctx, node, next, reset)
	}
	fail := func(failure *contracts.RemoteError, err error) error {
		if errors.Is(err, clirunner.ErrDemand) || ctx.Err() != nil {
			return ctx.Err()
		}
		if failure == nil {
			failure = &contracts.RemoteError{Code: "unavailable", Class: contracts.ActionUnavailable}
			switch {
			case errors.Is(err, clirunner.ErrTarget):
				failure.Code, failure.Class = "target_missing", contracts.ActionTargetMissing
			case errors.Is(err, contracts.ErrIncompatible):
				failure.Code, failure.Class = "incompatible", contracts.ActionIncompatible
			}
		}
		switch failure.Code {
		case "SESSION_NOT_FOUND", "WORKSPACE_NOT_INITIALIZED":
			reset = true
		}
		reset = reset || failure.Class == contracts.ActionTargetMissing
		if reset {
			next = podwaySnapshot{}
		}
		next.state = "unknown"
		switch {
		case failure.Class == contracts.ActionTargetMissing:
			next.state = "target_missing"
		case failure.Class == contracts.ActionTargetIncompatible:
			next.state = "target_incompatible"
		case failure.Class == contracts.ActionEmpty:
			next.state = "empty"
		case next.data != nil:
			next.state = "stale"
		}
		next.failure = failure
		publish()
		return pollFailure(failure.Code)
	}
	invalid := func() error {
		return fail(&contracts.RemoteError{Code: "observation_changed", Class: contracts.ActionUnavailable}, nil)
	}
	checkUUID := func(marker podwayMarker) {
		if previous.marker.UUID != "" && marker.UUID != "" && previous.marker.UUID != marker.UUID {
			b.clearPodwaySnapshot(node)
			previous, next = podwaySnapshot{}, podwaySnapshot{}
		}
	}

	compact, failure, err := read("status --compact", clirunner.ReadParams{})
	if errors.Is(err, clirunner.ErrDemand) {
		return err
	}
	if failure != nil || err != nil {
		return fail(failure, err)
	}
	marker := podwayIdentity(compact)
	checkUUID(marker)
	status, ok := podwaySessionIdentity(compact, marker)
	if marker.UUID == "" || !ok {
		return invalid()
	}
	if marker == previous.marker && previous.data != nil {
		next.state = "current"
		publish()
		return nil
	}

	observe, failure, err := read(contracts.PodwayObserveID, clirunner.ReadParams{})
	if failure != nil || err != nil {
		return fail(failure, err)
	}
	observedMarker := podwayIdentity(observe)
	checkUUID(observedMarker)
	view, ok := podwaySessionIdentity(observe, marker)
	if !ok || marker != observedMarker || status.Cursor.Session != view.Cursor.Session ||
		*status.Cursor.Revision != *view.Cursor.Revision || status.Base.Digest != view.Base.Digest ||
		!sameGroup(status.Cursor.Group, view.Cursor.Group) {
		return invalid()
	}
	params := clirunner.ReadParams{SessionID: view.Cursor.Session, DefinitionDigest: view.Base.Digest}
	if view.Cursor.Group != nil {
		if view.Selection == nil || view.Selection.Execution != *view.Cursor.Group || view.Selection.Definition == "" {
			return invalid()
		}
		params.ExecutionID, params.DefinitionDigest = view.Selection.Execution, view.Selection.Definition
	}
	dag, failure, err := read("history dag", params)
	if failure != nil || err != nil {
		return fail(failure, err)
	}
	dagMarker := podwayIdentity(dag)
	checkUUID(dagMarker)
	var graph struct {
		Workspace string  `json:"workspace"`
		Session   string  `json:"session"`
		Revision  *uint64 `json:"session_revision"`
	}
	// The runner already checked definition, scope and digest on every page.
	if dagMarker.UUID != marker.UUID || json.Unmarshal(dag.LocalData(), &graph) != nil ||
		graph.Workspace != marker.UUID || graph.Session != params.SessionID ||
		graph.Revision == nil || *graph.Revision != *view.Cursor.Revision {
		return invalid()
	}
	next = podwaySnapshot{marker: marker, state: "current", observedAt: b.clock.Now()}
	for _, part := range []struct {
		read contracts.ReadResult
		dest *json.RawMessage
	}{{compact, &next.data}, {observe, &next.observe}, {dag, &next.dag}} {
		projection, err := contracts.ProjectPodwayWatch(part.read)
		if err != nil {
			next = previous
			return fail(nil, err)
		}
		*part.dest = projection
	}
	if next.size() > maxPodwaySnapshotBytes {
		next = previous
		return fail(nil, &clirunner.OutputOverflow{Limit: maxPodwaySnapshotBytes})
	}
	publish()
	return nil
}

func sameGroup(a, b *string) bool {
	return a == nil && b == nil || a != nil && b != nil && *a == *b
}

func (b *Broker) podwayCached(node *worker) podwaySnapshot {
	b.mu.Lock()
	defer b.mu.Unlock()
	if item, ok := b.tool(node.source.Tool).snapshots[node.source.snapshotKey()]; ok &&
		item.source.Generation == node.source.Generation {
		return *item.value.Podway
	}
	return podwaySnapshot{}
}

// A verified UUID change invalidates the cached session even if the
// subscriber leaves before the replacement observation can be read.
func (b *Broker) clearPodwaySnapshot(node *worker) {
	b.mu.Lock()
	defer b.mu.Unlock()
	state := b.tool(node.source.Tool)
	if state.resyncEpoch == node.era {
		delete(state.snapshots, node.source.snapshotKey())
		b.dropPodwayRow(state, node.source.Key)
	}
}

func (b *Broker) publishPodway(ctx context.Context, node *worker, next podwaySnapshot, reset bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	source := node.source
	state := b.tool(source.Tool)
	if ctx.Err() != nil || node.era != state.resyncEpoch || !b.hasView(source) {
		return
	}
	key := source.snapshotKey()
	if previous, ok := state.snapshots[key]; ok {
		old := previous.value.Podway
		next.lineage = old.lineage
		if (!reset || old.data == nil) && old.marker == next.marker && old.state == next.state && sameFailure(old.failure, next.failure) {
			return
		}
	}
	if reset || next.lineage == 0 {
		next.lineage = b.sequence + 1
	}
	if reset {
		b.dropPodwayRow(state, source.Key)
	}
	b.publish(entry{source: source, kind: "snapshot", value: Observation{Podway: &next}, era: node.era})
	b.trimPodwaySnapshots(state)
}

func sameFailure(a, b *contracts.RemoteError) bool {
	return a == nil && b == nil || a != nil && b != nil && a.Code == b.Code && a.Class == b.Class && a.Retryable == b.Retryable
}

func (b *Broker) dropPodwayRow(state *toolState, key Key) {
	state.replay = slices.DeleteFunc(state.replay, func(item entry) bool {
		if item.source.Key != key {
			return false
		}
		state.bytes -= observationBytes(item.value)
		return true
	})
	for _, sub := range b.subs {
		drop := func(item entry) bool { return item.source.Key == key && item.value.Podway != nil }
		sub.queue = slices.DeleteFunc(sub.queue, drop)
		sub.fresh = slices.DeleteFunc(sub.fresh, drop)
		sub.baselines = slices.DeleteFunc(sub.baselines, drop)
	}
}

func (b *Broker) trimPodwaySnapshots(state *toolState) {
	var keys []snapshotKey
	bytes := 0
	for key, item := range state.snapshots {
		if item.value.Podway != nil && !b.hasPodwaySelection(item.source) {
			keys = append(keys, key)
			bytes += item.value.Podway.size()
		}
	}
	if len(keys) <= retainedPodwayRows && bytes <= maxPodwaySnapshotBytes {
		return
	}
	slices.SortFunc(keys, func(a, c snapshotKey) int {
		return cmp.Compare(state.snapshots[a].seq, state.snapshots[c].seq)
	})
	for i, key := range keys {
		if len(keys)-i <= retainedPodwayRows && bytes <= maxPodwaySnapshotBytes {
			break
		}
		bytes -= state.snapshots[key].value.Podway.size()
		delete(state.snapshots, key)
	}
}

func (b *Broker) podwayBaseline(source Source) entry {
	state := b.tool(source.Tool)
	if item, ok := state.snapshots[source.snapshotKey()]; ok && item.source.Generation == source.Generation &&
		item.era == state.resyncEpoch {
		item.seq = 0
		return item
	}
	return entry{source: source, kind: "snapshot", era: state.resyncEpoch, value: Observation{Podway: &podwaySnapshot{state: "unknown"}}}
}

func (s *Subscription) seedPodway(after string, valid bool, seq uint64) (replay, baselines []entry) {
	b := s.broker
	state := b.tool(domain.ToolPodway)
	var sources []Source
	for _, source := range s.sources {
		if source.Podway != nil && s.matches(source) {
			sources = append(sources, source)
		}
	}
	if len(sources) == 0 {
		return
	}
	slices.SortFunc(sources, func(a, c Source) int { return strings.Compare(a.Resource, c.Resource) })
	replayed := make(map[Key]uint64)
	if after != "" && valid && seq >= state.floor {
		s.seenResyncEpoch[domain.ToolPodway] = state.resyncEpoch
		for _, item := range state.replay {
			if item.value.Podway != nil && item.seq > seq && s.matches(item.source) {
				replay = append(replay, item)
				replayed[item.source.Key] = item.seq
			}
		}
	} else if after != "" {
		s.recover[domain.ToolPodway] = true
		s.signal()
		return
	} else {
		s.enqueueResync(domain.ToolPodway, nil)
	}
	// The cursor has no record of the previous selection. Supply the latest
	// baseline for each selected row that replay does not cover.
	for _, source := range sources {
		if latest := state.snapshots[source.snapshotKey()]; replayed[source.Key] != 0 && replayed[source.Key] == latest.seq {
			continue
		}
		baselines = append(baselines, b.podwayBaseline(source))
	}
	return replay, baselines
}

func (b *Broker) hasPodwaySelection(source Source) bool {
	for _, sub := range b.subs {
		if sub.matches(source) {
			return true
		}
	}
	return false
}

// pollDemand selects a currently authorized binding for this physical slot.
// During a subprocess admission it checks demand for that same workspace.
func (b *Broker) pollDemand(ctx context.Context, slot Source, target *PodwaySource) (chosen Source, focused bool, changed <-chan struct{}) {
	type candidate struct {
		sub     *Subscription
		visible context.Context
		source  Source
	}
	b.mu.Lock()
	changed = b.changed
	var candidates []candidate
	for _, sub := range b.subs {
		source, exists := sub.sources[slot.Key]
		if exists && source.Generation == slot.Generation && sub.focus != Hidden && sub.matches(source) {
			candidates = append(candidates, candidate{sub, sub.visible, source})
		}
	}
	b.mu.Unlock()
	for _, c := range candidates {
		if ctx.Err() != nil || !c.source.permits(c.visible, c.sub.viewer) {
			continue
		}
		b.mu.Lock()
		sub := c.sub
		current := b.subs[sub.ID] == sub && sub.visible == c.visible && c.visible.Err() == nil && sub.matches(c.source)
		preferred := sub.focus == Focused && (len(sub.viewer.WorktreeRefs) == 0 || sub.viewer.WorktreeRef == slot.Podway.Ref)
		b.mu.Unlock()
		if current {
			focused = focused || preferred
			if (target == nil || c.source.Podway.Target == target.Target) && (chosen.Podway == nil || preferred) {
				chosen = c.source
			}
			if focused && chosen.Podway != nil {
				return chosen, true, changed
			}
		}
	}
	return chosen, focused, changed
}
