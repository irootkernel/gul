// Package fanin merges verified cockpit observations into a single browser stream.
package fanin

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/anchors"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	"github.com/rootkernel/gul/internal/domain"
)

type Origin string

const (
	Local   Origin = "local"
	Desktop Origin = "desktop"
	Remote  Origin = "remote"
)

type Focus string

const (
	Focused Focus = "focused"
	Visible Focus = "visible"
	Hidden  Focus = "hidden"
)

type Viewer struct {
	Tool         domain.ToolID
	Origin       Origin
	PrincipalRef string
	Workspace    string
	Review       string
	WorktreeRef  anchors.Ref
	WorktreeRefs []anchors.Ref
	Job          string // Haepari job selector, validated by the host.
}

// Key identifies a declared stream and its normalized, host-resolved resource.
// Resource is internal and is never copied into browser frames.
type Key struct {
	Tool      domain.ToolID
	Stream    string
	Resource  string
	worktree  anchors.WorktreeBinding // Separates replaced Git bindings with the same ref.
	workspace string                  // Gaori authorization is bound to the attached Workspace.
}

type Observation struct {
	Native               []byte
	Read                 *contracts.ReadResult
	Podway               *podwaySnapshot
	gaoriState           string
	sanhoState           string
	sanhoFailure         *contracts.RemoteError
	mulgaeState          string // Watch state of a Mulgae source.
	mulgaeFailure        *contracts.RemoteError
	dataKey              string // A terminal Mulgae read sent on its own logical source.
	serviceState         string // Data-free Watch state of a service source.
	serviceFailure       *contracts.RemoteError
	observedAt           time.Time
	Marker               string
	Pair                 *serviceclient.ChangeMarker
	LibraryPolicyChanged bool
	Resume               string // Resource stream cursor taken from a snapshot or resync record.
	Replace              bool   // A per-source replacement snapshot from the stream.
}

type Source struct {
	InvalidationOnly bool
	Key
	DataKey    string
	Generation uint64 // Verified host binding generation.
	ScopeKey   string // Distinguishes different authorized read arguments for one wait key.
	Mode       string
	Read       func(context.Context, string) (Observation, error)
	// Open may return a verified replacement cursor with ErrResync.
	Open     func(context.Context, string, func() error, func(Observation)) (string, error)
	Baseline func(context.Context) (serviceclient.ChangeMarker, error)
	Wait     func(context.Context, serviceclient.ChangeMarker) (serviceclient.ChangeMarker, error)
	// WaitRecovery is an optional short-timeout wait used for the first
	// post-fault wait while an outage is reported (E26-FB-001 / G-17).
	WaitRecovery func(context.Context, serviceclient.ChangeMarker) (serviceclient.ChangeMarker, error)

	CLIRead      string
	SnapshotPoll bool // Full-snapshot poll source; never sends a delta marker query.
	Podway       *PodwaySource
	Gaori        *GaoriSource
	Sanho        *SanhoSource
	Mulgae       *MulgaeSource

	// ResourceStream selects the per-resource stream lifecycle: bounded
	// slots, snapshot resume, per-source replacement and terminal stop.
	ResourceStream bool

	Remote          bool // Includes verified event/read policy and an exact DTO.
	Allowed         func(context.Context, Viewer) bool
	PrincipalFields []string          // Additional native fields containing principal handles.
	ResourceParams  map[string]string // Verified resource selectors, never serialized.
	Owns            func(context.Context, Viewer, string) bool
}

type snapshotKey struct {
	Key
	scope string
}

func (s Source) snapshotKey() snapshotKey { return snapshotKey{s.Key, s.ScopeKey} }

type Resolver func(context.Context, Viewer, domain.ToolID) ([]Source, error)

type Timer interface {
	Done() <-chan time.Time
	Stop() bool
}
type Clock interface {
	Now() time.Time
	NewTimer(time.Duration) Timer
}
type wallClock struct{}
type wallTimer struct{ *time.Timer }

func (wallClock) Now() time.Time                     { return time.Now() }
func (wallClock) NewTimer(delay time.Duration) Timer { return wallTimer{time.NewTimer(delay)} }
func (t wallTimer) Done() <-chan time.Time           { return t.C }

const (
	queueLimit    = 32 // Per tool, per subscriber.
	replayLimit   = 64 // Per tool.
	replayBytes   = 4 * 1024 * 1024
	sourceLimit   = 128 // Per subscriber.
	cooldownLimit = 256

	resourceStreamLimit = 4 // Running resource streams per tool.
)

var (
	ErrSelection = errors.New("invalid cockpit watch selection")
	ErrResync    = errors.New("tool stream requires resync")
)

type Broker struct {
	mu      sync.Mutex
	ctx     context.Context
	cancel  context.CancelFunc
	workers sync.WaitGroup
	clock   Clock
	resolve Resolver
	changed chan struct{}

	id       string
	sequence uint64
	subs     map[string]*Subscription
	nodes    map[Key]*worker
	tools    map[domain.ToolID]*toolState
	mulgae   *worker

	registrationEpoch uint64
	cooldowns         map[Key]pollCooldown
	streamQueue       map[domain.ToolID][]Key // Resource streams in order of first demand.
	onResync          func(domain.ToolID)
	onObserve         func(source Source, value Observation)
}

type toolState struct {
	resyncEpoch  uint64
	generation   uint64
	refreshing   uint64
	floor        uint64
	replay       []entry
	bytes        int
	snapshots    map[snapshotKey]entry
	incompatible map[Key]uint64
}

type entry struct {
	source   Source
	kind     string
	seq      uint64
	era      uint64
	value    Observation
	terminal bool // A Mulgae terminal read: it never updates the poll marker.
}

type Subscription struct {
	ID                 string
	broker             *Broker
	viewer             Viewer
	ctx                context.Context
	cancel             context.CancelFunc
	focus              Focus
	visible            context.Context
	hide               context.CancelFunc
	sources            map[Key]Source
	wake               chan struct{}
	queue              []entry
	recover            map[domain.ToolID]bool
	fresh              []entry
	baselines          []entry
	waiting            map[Key]uint64
	repair             map[Key]bool
	seenResyncEpoch    map[domain.ToolID]uint64
	podwayResync       uint64 // Reset signal for a selection that no longer resolves.
	sanhoResync        uint64 // Reset signal when Sanho loses poll-safe sources during Watch.
	sanhoIncompatible  uint64 // Terminal incompatibility signal when Sanho becomes incompatible during Watch.
	sanhoNoticePending bool   // Tracks undelivered Sanho loss across consecutive or overlapping refreshes.
	haepariLost        uint64 // Live-loss signal when Haepari sources cannot be resolved during Watch.
	haepariLostState   contracts.ActionClass
	haepariPending     bool   // Tracks undelivered Haepari loss across overlapping refreshes.
	mulgaeLost         uint64 // Live-loss signal when Mulgae sources cannot be resolved during Watch.
	mulgaeLostState    contracts.ActionClass
	mulgaePending      bool   // Tracks undelivered Mulgae loss across overlapping refreshes.
	sorageLost         uint64 // Live-loss signal when Sorage sources cannot be resolved during Watch.
	sorageLostState    contracts.ActionClass
	soragePending      bool // Tracks undelivered Sorage loss across overlapping refreshes.
}

func New(resolve Resolver, clock Clock) *Broker {
	if clock == nil {
		clock = wallClock{}
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &Broker{
		ctx: ctx, cancel: cancel, resolve: resolve, clock: clock, id: rand.Text(),
		changed: make(chan struct{}), subs: make(map[string]*Subscription),
		nodes: make(map[Key]*worker), tools: make(map[domain.ToolID]*toolState),
		cooldowns: make(map[Key]pollCooldown), streamQueue: make(map[domain.ToolID][]Key),
	}
}

func (b *Broker) Close() {
	b.mu.Lock()
	b.cancel()
	for _, sub := range b.subs {
		sub.cancel()
	}
	b.mu.Unlock()
	b.workers.Wait()
}

func (b *Broker) tool(id domain.ToolID) *toolState {
	state := b.tools[id]
	if state == nil {
		state = &toolState{snapshots: make(map[snapshotKey]entry), incompatible: make(map[Key]uint64)}
		b.tools[id] = state
	}
	return state
}

func validFocus(focus Focus) bool {
	return focus == Focused || focus == Visible || focus == Hidden
}

func (b *Broker) Subscribe(ctx context.Context, viewer Viewer, focus Focus, after string) (*Subscription, error) {
	if b == nil || viewer.PrincipalRef == "" ||
		viewer.Origin != Local && viewer.Origin != Desktop && viewer.Origin != Remote || !validFocus(focus) || !validWorktreeSelection(viewer) {
		return nil, ErrSelection
	}
	viewer.WorktreeRefs = slices.Clone(viewer.WorktreeRefs)
	var sources []Source
	b.mu.Lock()
	defer b.mu.Unlock()
	for b.resolve != nil && b.ctx.Err() == nil && ctx.Err() == nil {
		epoch := b.registrationEpoch
		b.mu.Unlock()
		resolved, err := b.resolve(ctx, viewer, "")
		b.mu.Lock()
		if b.registrationEpoch != epoch {
			continue
		}
		if err != nil {
			return nil, err
		}
		sources = resolved
		break
	}
	if b.ctx.Err() != nil || ctx.Err() != nil {
		return nil, context.Canceled
	}
	ctx, cancel := context.WithCancel(ctx)
	sub := &Subscription{
		ID: rand.Text(), broker: b, viewer: viewer, ctx: ctx, cancel: cancel,
		focus: focus, sources: make(map[Key]Source), wake: make(chan struct{}, 1),
		recover: make(map[domain.ToolID]bool), waiting: make(map[Key]uint64),
		repair: make(map[Key]bool), seenResyncEpoch: make(map[domain.ToolID]uint64),
	}
	if focus != Hidden {
		sub.visible, sub.hide = context.WithCancel(ctx)
	}
	b.install(sub, sources)
	b.subs[sub.ID] = sub
	b.seed(sub, after)
	b.reconcile()
	b.lateTerminal(sub)
	context.AfterFunc(ctx, sub.Close)
	return sub, nil
}

func (b *Broker) install(sub *Subscription, sources []Source) {
	for _, source := range sources {
		if len(sub.sources) >= sourceLimit || !source.valid() {
			continue
		}
		if source.Podway != nil {
			source.Key.worktree = source.Podway.Target.Git
		} else if source.Gaori != nil {
			source.Key.worktree = source.Gaori.Target.Git
			source.Key.workspace = source.Gaori.Target.WorkspaceID
		} else if source.Sanho != nil {
			source.Key.worktree = source.Sanho.Target.Git
			source.Key.workspace = source.Sanho.Target.WorkspaceID
		}
		state := b.tool(source.Tool)
		if state.generation > source.Generation {
			continue
		}
		if state.generation < source.Generation {
			if b.hasOlderSource(source) {
				b.refresh(source.Tool)
			} else if state.generation != 0 && (len(state.replay) != 0 || len(state.snapshots) != 0) {
				b.invalidate(source.Tool, nil, false)
			}
			clear(state.incompatible)
			state.generation = source.Generation
		}
		if source.Podway != nil {
			for key := range state.snapshots {
				if key.Tool == source.Tool && key.Resource == source.Resource && key.Key != source.Key {
					delete(state.snapshots, key)
					b.dropPodwayRow(state, key.Key)
				}
			}
		}
		sub.sources[source.Key] = source
	}
}

func (b *Broker) hasOlderSource(source Source) bool {
	for _, viewer := range b.subs {
		for _, old := range viewer.sources {
			if old.Tool == source.Tool && old.Generation < source.Generation {
				return true
			}
		}
	}
	return false
}

func (s Source) valid() bool {
	if !slices.Contains(domain.ToolIDs(), s.Tool) || s.Tool == domain.ToolDolgorae || s.Stream == "" ||
		!safeLabel(s.DataKey) || s.Read == nil && s.Podway == nil && s.Gaori == nil && s.Sanho == nil && s.Mulgae == nil {
		return false
	}
	if s.Tool == domain.ToolMulgae || s.Mulgae != nil {
		return s.Tool == domain.ToolMulgae && s.Mulgae != nil && s.Mulgae.Read != nil && s.Read == nil &&
			s.Mode == "poll" && validCLIPoll(s) && (s.Mulgae.Terminal == nil || s.CLIRead == "status")
	}
	if s.Podway != nil {
		ref, err := anchors.ParseWorktreeRef(string(s.Podway.Ref))
		return err == nil && string(ref) == s.Resource && s.Tool == domain.ToolPodway &&
			s.Mode == "poll" && s.CLIRead == "status --compact" && s.Podway.Read != nil
	}
	if s.Tool == domain.ToolGaori {
		_, err := anchors.ParseWorktreeRef(s.Resource)
		return err == nil && s.Gaori != nil && s.Gaori.Read != nil && s.Mode == "poll" && validCLIPoll(s)
	}
	if s.Tool == domain.ToolSanho {
		ref, err := anchors.ParseWorktreeRef(s.Resource)
		return err == nil && s.Sanho != nil && s.Sanho.Ref == ref && s.Sanho.Read != nil &&
			s.Mode == "poll" && s.CLIRead == "status" && validCLIPoll(s)
	}
	switch s.Mode {
	case "sse", "ndjson":
		return s.Open != nil
	case "wait":
		return s.Baseline != nil && s.Wait != nil
	case "poll":
		return s.Tool != domain.ToolGaebokchi &&
			(s.CLIRead == "" || validCLIPoll(s))
	default:
		return false
	}
}

func safeLabel(text string) bool {
	return text != "" && len(text) <= 96 && strings.IndexFunc(text, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '-' || r == '_')
	}) == -1
}

func (s Source) permits(ctx context.Context, viewer Viewer) bool {
	return ctx.Err() == nil && (viewer.Origin != Remote || s.Remote) &&
		(s.Allowed == nil || s.Allowed(ctx, viewer))
}

func (b *Broker) seed(sub *Subscription, after string) {
	if after == "" {
		for key, source := range sub.sources {
			if key.Tool == domain.ToolSanho && sub.matches(source) {
				sub.seenResyncEpoch[domain.ToolSanho] = b.tool(domain.ToolSanho).resyncEpoch
				break
			}
		}
	}
	if sub.focus == Hidden {
		return
	}
	prefix, serial, _ := strings.Cut(after, ".")
	seq, err := strconv.ParseUint(serial, 10, 64)
	valid := err == nil && prefix == b.id && seq <= b.sequence
	var pending, baselines []entry
	seen := make(map[domain.ToolID]bool)
	replayedGaori := make(map[snapshotKey]bool)
	for key, source := range sub.sources {
		if source.Podway != nil || !sub.matches(source) {
			continue
		}
		state := b.tool(key.Tool)
		if generation, blocked := state.incompatible[key]; blocked && generation == source.Generation {
			pending = append(pending, entry{source: source, kind: "incompatible", era: state.resyncEpoch})
			continue
		}
		snapshot, cached := state.snapshots[source.snapshotKey()]
		// A cursor from another tool may advance while this registration
		// is rebuilding. Require a baseline in the current epoch too.
		if valid && seq >= state.floor && (state.resyncEpoch == 0 || cached && snapshot.era == state.resyncEpoch) {
			sub.seenResyncEpoch[key.Tool] = state.resyncEpoch
			if !seen[key.Tool] {
				for _, item := range state.replay {
					if item.value.Podway == nil && item.seq > seq && sub.matches(item.source) {
						pending = append(pending, item)
						if item.source.Gaori != nil || item.source.Sanho != nil {
							replayedGaori[item.source.snapshotKey()] = true
						}
					}
				}
			}
			if (source.Gaori != nil || source.Sanho != nil) && cached && snapshot.seq <= seq && !replayedGaori[source.snapshotKey()] {
				snapshot.seq = 0
				baselines = append(baselines, snapshot)
			}
		} else if after != "" {
			sub.recover[key.Tool] = true
		} else {
			if !seen[key.Tool] {
				sub.enqueueResync(key.Tool, nil)
			}
			if cached {
				if source.Mode == "poll" && source.CLIRead == "" {
					if snapshot.seq < state.floor {
						sub.recover[key.Tool] = false // The cached full read needs replacing.
						continue
					}
					for _, delta := range state.replay {
						if delta.kind == "event" && delta.seq > snapshot.seq && delta.source.snapshotKey() == source.snapshotKey() {
							pending = append(pending, delta)
						}
					}
				}
				// An initial snapshot can precede a newer cursor from another source.
				snapshot.seq = 0
				pending = append(pending, snapshot)
			}
		}
		seen[key.Tool] = true
	}
	podwayReplay, podwayBaselines := sub.seedPodway(after, valid, seq)
	pending = append(pending, podwayReplay...)
	baselines = append(baselines, podwayBaselines...)
	slices.SortStableFunc(pending, func(a, c entry) int { return cmp.Compare(a.seq, c.seq) })
	for _, item := range pending {
		sub.enqueue(item)
	}
	for _, baseline := range baselines {
		if !sub.recover[baseline.source.Tool] {
			sub.baselines = append(sub.baselines, baseline)
		}
	}
	if len(sub.baselines) != 0 {
		sub.signal()
	}
}

func (s *Subscription) matches(source Source) bool {
	if s.viewer.Tool != "" && source.Tool != s.viewer.Tool {
		return false
	}
	current, ok := s.sources[source.Key]
	return ok && current.Generation == source.Generation && current.ScopeKey == source.ScopeKey &&
		(s.viewer.Origin != Remote || source.Remote)
}

func (b *Broker) Focus(id string, viewer Viewer, focus Focus) bool {
	if b == nil || !validFocus(focus) {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	sub := b.subs[id]
	if sub == nil || sub.ctx.Err() != nil || sub.viewer.Origin != viewer.Origin || sub.viewer.PrincipalRef != viewer.PrincipalRef {
		return false
	}
	previous := sub.focus
	sub.focus = focus
	switch {
	case focus == Hidden:
		if sub.hide != nil {
			sub.hide()
		}
		sub.queue, sub.fresh, sub.baselines = nil, nil, nil
		clear(sub.recover)
		clear(sub.waiting)
		clear(sub.repair)
	case previous == Hidden:
		sub.visible, sub.hide = context.WithCancel(sub.ctx)
		for key := range sub.sources {
			if source := sub.sources[key]; source.Podway != nil {
				sub.baselines = append(sub.baselines, b.podwayBaseline(source))
				continue
			}
			if _, known := sub.recover[key.Tool]; !known {
				sub.enqueueResync(key.Tool, nil)
				sub.recover[key.Tool] = false
			}
		}
		sub.signal()
		b.lateTerminal(sub)
	}
	b.reconcile()
	return true
}

func (s *Subscription) Close() {
	s.cancel()
	b := s.broker
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.subs[s.ID] == s {
		delete(b.subs, s.ID)
		b.reconcile()
	}
}

// SetOnResync registers a callback invoked strictly outside Broker.mu whenever
// a tool triggers a Watch resync or refresh.
func (b *Broker) SetOnResync(fn func(domain.ToolID)) {
	if b == nil {
		return
	}
	b.mu.Lock()
	b.onResync = fn
	b.mu.Unlock()
}

// SetOnObservation registers a callback invoked strictly outside Broker.mu
// after a new Watch snapshot or event observation is published.
func (b *Broker) SetOnObservation(fn func(source Source, value Observation)) {
	if b == nil {
		return
	}
	b.mu.Lock()
	b.onObserve = fn
	b.mu.Unlock()
}

// Refresh discards the old binding and re-resolves this tool for active views.
// Old workers retain their slots until all upstream calls have returned.
func (b *Broker) Refresh(tool domain.ToolID) {
	b.mu.Lock()
	b.refresh(tool)
	onResync := b.onResync
	b.mu.Unlock()
	if onResync != nil {
		onResync(tool)
	}
}

func (b *Broker) refresh(tool domain.ToolID) {
	if b.ctx.Err() != nil || b.resolve == nil {
		return
	}
	state := b.tool(tool)
	b.registrationEpoch++
	state.refreshing++
	refresh := state.refreshing
	b.invalidate(tool, nil, false)
	clear(state.incompatible)
	for _, sub := range b.subs {
		if sub.viewer.Tool != "" && sub.viewer.Tool != tool {
			continue
		}
		var hadPodwaySource, hadSanhoSource, hadHaepariSource, hadMulgaeSource, hadSorageSource bool
		for key, source := range sub.sources {
			if key.Tool == tool {
				hadPodwaySource = hadPodwaySource || source.Podway != nil && sub.matches(source)
				hadSanhoSource = hadSanhoSource || source.Sanho != nil && sub.matches(source)
				hadHaepariSource = hadHaepariSource || tool == domain.ToolHaepari && sub.matches(source)
				hadMulgaeSource = hadMulgaeSource || source.Mulgae != nil && sub.matches(source)
				hadSorageSource = hadSorageSource || tool == domain.ToolSorage && sub.viewer.Tool == domain.ToolSorage && sub.matches(source)
				delete(sub.sources, key)
			}
		}
		if hadSanhoSource {
			sub.sanhoNoticePending = true
		}
		if hadHaepariSource {
			sub.haepariPending = true
		}
		if hadMulgaeSource {
			sub.mulgaePending = true
		}
		if hadSorageSource {
			sub.soragePending = true
		}
		b.workers.Go(func() {
			sources, err := b.resolve(sub.ctx, sub.viewer, tool)
			b.mu.Lock()
			defer b.mu.Unlock()
			if b.ctx.Err() != nil || sub.ctx.Err() != nil || b.subs[sub.ID] != sub || b.tool(tool).refreshing != refresh {
				return
			}
			sanhoLost := hadSanhoSource || sub.sanhoNoticePending
			switch {
			case err == nil && len(sources) > 0:
				b.install(sub, sources)
				if tool == domain.ToolHaepari {
					sub.haepariLost, sub.haepariPending = 0, false
				}
				if tool == domain.ToolMulgae {
					sub.mulgaeLost, sub.mulgaePending = 0, false
				}
				if tool == domain.ToolSorage {
					sub.sorageLost, sub.soragePending = 0, false
				}
				if tool == domain.ToolSanho {
					sub.sanhoNoticePending = false
					sub.sanhoIncompatible = 0
					sub.sanhoResync = 0
				}
				sub.enqueueResync(tool, nil)
				b.reconcile()
				b.lateTerminal(sub)
			case tool == domain.ToolSanho && sanhoLost && errors.Is(err, contracts.ErrIncompatible):
				sub.sanhoIncompatible = b.tool(tool).resyncEpoch
				sub.sanhoResync = 0
				sub.signal()
			case tool == domain.ToolSanho && sanhoLost:
				sub.sanhoResync = b.tool(tool).resyncEpoch
				sub.sanhoIncompatible = 0
				sub.signal()
			case err == nil:
				b.install(sub, sources)
				sub.enqueueResync(tool, nil)
				b.reconcile()
			case tool == domain.ToolHaepari && (hadHaepariSource || sub.haepariPending) && err != nil:
				// The controller is gone: report it once. A later Subscribe or
				// Refresh resolves through the registry's reconnect path.
				sub.haepariLostState = contracts.ActionUnavailable
				if errors.Is(err, contracts.ErrIncompatible) {
					sub.haepariLostState = contracts.ActionIncompatible
				}
				sub.haepariLost = b.tool(tool).resyncEpoch
				sub.signal()
			case tool == domain.ToolMulgae && (hadMulgaeSource || sub.mulgaePending) && err != nil:
				// Report the loss once on the Workspace list source. A later
				// Subscribe or Refresh reinstalls the sources.
				sub.mulgaeLostState = contracts.ActionUnavailable
				if errors.Is(err, contracts.ErrIncompatible) {
					sub.mulgaeLostState = contracts.ActionIncompatible
				}
				sub.mulgaeLost = b.tool(tool).resyncEpoch
				sub.signal()
			case tool == domain.ToolSorage && sub.viewer.Tool == domain.ToolSorage && (hadSorageSource || sub.soragePending) && err != nil:
				// Report Sorage daemon loss once on the Handoffs list source so
				// an open Watch immediately leaves live state.
				sub.sorageLostState = contracts.ActionUnavailable
				if errors.Is(err, contracts.ErrIncompatible) {
					sub.sorageLostState = contracts.ActionIncompatible
				}
				sub.sorageLost = b.tool(tool).resyncEpoch
				sub.signal()
			case hadPodwaySource && errors.Is(err, ErrSelection):
				sub.podwayResync = b.tool(tool).resyncEpoch
				sub.signal()
			}
		})
	}
	b.reconcile()
}

// Caller holds the broker lock. Next records the epoch only after successful
// delivery, so hidden or unauthorized views do not lose the reset.
func (s *Subscription) enqueueResync(tool domain.ToolID, cause *Source) {
	epoch := s.broker.tool(tool).resyncEpoch
	if epoch <= s.seenResyncEpoch[tool] || cause != nil && !cause.Remote && s.viewer.Origin == Remote {
		return
	}
	for _, source := range s.sources {
		if source.Tool == tool && s.matches(source) {
			s.enqueue(entry{source: source, kind: "resync", era: epoch})
			return
		}
	}
}

func (s *Subscription) signal() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *Subscription) enqueue(item entry) {
	if s.focus == Hidden || !s.matches(item.source) || s.recover[item.source.Tool] {
		return
	}
	if item.value.Podway != nil || (item.source.Gaori != nil || item.source.Sanho != nil) && item.kind == "snapshot" {
		s.baselines = slices.DeleteFunc(s.baselines, func(old entry) bool { return old.source.Key == item.source.Key })
	}
	count := 0
	for _, queued := range s.queue {
		if queued.source.Tool == item.source.Tool {
			count++
		}
	}
	if count == queueLimit {
		s.drop(item.source.Tool)
		s.recover[item.source.Tool] = true
	} else {
		s.queue = append(s.queue, item)
	}
	s.signal()
}

func (s *Subscription) drop(tool domain.ToolID) {
	ofTool := func(item entry) bool { return item.source.Tool == tool }
	s.queue = slices.DeleteFunc(s.queue, ofTool)
	s.fresh = slices.DeleteFunc(s.fresh, ofTool)
	s.baselines = slices.DeleteFunc(s.baselines, ofTool)
	delete(s.recover, tool)
	for key := range s.waiting {
		if key.Tool == tool {
			delete(s.waiting, key)
		}
	}
	for key := range s.repair {
		if key.Tool == tool {
			delete(s.repair, key)
		}
	}
}
