package correlation

import (
	"context"
	"slices"
	"strings"
	"sync"

	"github.com/rootkernel/gul/internal/cockpit/anchors"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/domain"
)

// Selection-time reverse lookup bounds (Interface Set Rev 1.7.0, §6.8, §7.7, D56).
// Process concurrency (Podway 4 / Sanho 2 / per-worktree 1) and Mulgae 10s/30s
// cadence floors are owned by clirunner.Runner and host.mulgaeReads; this
// coordinator enforces only per-selection budgets, immutable Podway caching,
// waiter-safe singleflight, and resync epoch fencing.
const (
	MaxNonPodwayReadsPerTool         = 1
	MaxPodwayContextShowPerSelection = 4
	defaultMaxPodwayCache            = 512
)

// CoordinatorOptions configures bounded in-memory caching for Coordinator.
type CoordinatorOptions struct {
	MaxPodwayCache int
}

// PodwaySessionKey uniquely keys an immutable Podway session context_refs entry
// by (workspace.uuid, session_id) (§6.8).
type PodwaySessionKey struct {
	WorkspaceUUID string
	SessionID     string
}

// PodwayCandidate describes one active or first-page archived Podway session
// eligible for selection-time context show lookup.
type PodwayCandidate struct {
	WorktreeRef   anchors.Ref
	WorkspaceUUID string
	SessionID     string
	Archived      bool
	Title         string
}

// SelectionRequest describes one user selection of a primary record or §7.2
// anchor badge. An anchor click counts as one selection under identical bounds.
type SelectionRequest struct {
	SubjectScope ScopeKey
	RecordID     string
	TargetRef    anchors.Ref
	WorkspaceID  string
	RepoRef      anchors.Ref
	WorktreeRef  anchors.Ref
	WorktreeRefs []anchors.Ref
	ActiveTool   domain.ToolID
	IsAnchor     bool
}

// ToolReadOutcome carries fetched records and single-authority cadence/cache
// telemetry reported by E30-T2 fetchers (e.g., host.mulgaeReads cache hits or
// clirunner.CadenceError mapped to CadenceSkipped: true).
type ToolReadOutcome struct {
	Records        []Record
	CacheHit       bool
	CadenceSkipped bool
	Unavailable    bool
}

// ToolReverseFetcher performs at most one scoped reverse lookup for a
// non-Podway participating tool during a selection.
type ToolReverseFetcher func(ctx context.Context, req SelectionRequest) (ToolReadOutcome, error)

// PodwayReverseFetcher supplies cached or §6.8-admitted active + first-page
// archived Podway session candidates and runs `podway context show` through the
// shared clirunner.Runner.
type PodwayReverseFetcher interface {
	Candidates(ctx context.Context, req SelectionRequest) ([]PodwayCandidate, error)
	ContextShow(ctx context.Context, req SelectionRequest, cand PodwayCandidate) (Record, error)
}

// SelectionAudit reports per-selection read, cache, and cadence counts for
// verification and acceptance telemetry.
type SelectionAudit struct {
	ToolReads             map[domain.ToolID]int
	ToolCacheHits         map[domain.ToolID]int
	CadenceSkips          map[domain.ToolID]int
	PodwayUncachedShows   int
	PodwayCacheHits       int
	PodwayBudgetTruncated bool
}

type podwayCacheEntry struct {
	key        PodwaySessionKey
	rec        Record
	prev, next *podwayCacheEntry
}

type podwayFlight struct {
	key       PodwaySessionKey
	toolEpoch uint64
	wsEpoch   uint64
	waiters   int
	cancel    context.CancelFunc
	done      chan struct{}
	rec       Record
	err       error
}

// Coordinator orchestrates demand-driven, bounded selection-time reverse
// resolution with zero background timers or duplicate §6.8 floor tables.
type Coordinator struct {
	graph *Graph

	mu                    sync.Mutex
	maxPodwayCache        int
	tools                 map[domain.ToolID]ToolReverseFetcher
	podway                PodwayReverseFetcher
	toolEpochs            map[domain.ToolID]uint64
	podwayWorkspaceEpochs map[string]uint64
	podwayWorktreeUUID    map[anchors.Ref]string
	podwayCache           map[PodwaySessionKey]*podwayCacheEntry
	cacheHead, cacheTail  *podwayCacheEntry
	podwayFlights         map[PodwaySessionKey]*podwayFlight

	// Deterministic test-only hooks for atomic epoch-fencing verification.
	onBeforeToolUpsert   func(domain.ToolID)
	onBeforePodwayCommit func(PodwaySessionKey)
}

// NewCoordinator constructs a demand-driven Coordinator backed by graph.
func NewCoordinator(graph *Graph, opts CoordinatorOptions) *Coordinator {
	if graph == nil {
		graph = NewGraph(GraphOptions{})
	}
	cacheLimit := opts.MaxPodwayCache
	if cacheLimit <= 0 {
		cacheLimit = defaultMaxPodwayCache
	}
	return &Coordinator{
		graph:                 graph,
		maxPodwayCache:        cacheLimit,
		tools:                 make(map[domain.ToolID]ToolReverseFetcher),
		toolEpochs:            make(map[domain.ToolID]uint64),
		podwayWorkspaceEpochs: make(map[string]uint64),
		podwayWorktreeUUID:    make(map[anchors.Ref]string),
		podwayCache:           make(map[PodwaySessionKey]*podwayCacheEntry),
		podwayFlights:         make(map[PodwaySessionKey]*podwayFlight),
	}
}

// RegisterTool registers a reverse fetcher for one participating non-Podway tool.
// Gaebokchi and Podway registrations via RegisterTool are ignored.
func (c *Coordinator) RegisterTool(tool domain.ToolID, fetcher ToolReverseFetcher) {
	if tool == domain.ToolGaebokchi || tool == domain.ToolPodway {
		return
	}
	if _, participating := ToolScopeKind(tool); !participating {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if fetcher == nil {
		delete(c.tools, tool)
		return
	}
	c.tools[tool] = fetcher
}

// RegisterPodway registers the Podway session.context reverse fetcher.
func (c *Coordinator) RegisterPodway(fetcher PodwayReverseFetcher) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.podway = fetcher
}

// ClearTool bumps the tool's epoch fence (preventing stale in-flight results
// from resurrecting state), clears its Graph records, and evicts Podway's
// immutable session cache when tool == ToolPodway. Lock order: c.mu -> g.mu.
func (c *Coordinator) ClearTool(tool domain.ToolID) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.toolEpochs[tool]++
	if tool == domain.ToolPodway {
		c.clearAllPodwayCacheLocked()
		clear(c.podwayWorktreeUUID)
		for uuid := range c.podwayWorkspaceEpochs {
			c.podwayWorkspaceEpochs[uuid]++
		}
	}
	c.graph.ClearTool(tool)
}

// ClearPodwayWorkspace bumps the workspace.uuid epoch fence and evicts all
// Graph records and cached (workspaceUUID, *) session entries for that UUID.
// Lock order: c.mu -> g.mu.
func (c *Coordinator) ClearPodwayWorkspace(workspaceUUID string) {
	if workspaceUUID == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.clearPodwayWorkspaceLocked(workspaceUUID)
	c.graph.ClearScope(ScopeKey{Kind: ScopePodwayWorkspace, ID: workspaceUUID})
}

// ResolveSelection runs bounded on-demand reverse resolution for one selected
// record or §7.2 anchor badge and returns the sanitized 1-hop BrowserLinkSet.
func (c *Coordinator) ResolveSelection(ctx context.Context, req SelectionRequest) (BrowserLinkSet, SelectionAudit) {
	audit := SelectionAudit{
		ToolReads:     make(map[domain.ToolID]int),
		ToolCacheHits: make(map[domain.ToolID]int),
		CadenceSkips:  make(map[domain.ToolID]int),
	}

	normalized := normalizeSelectionRequest(req)
	if normalized.TargetRef == "" {
		if !normalized.IsAnchor && normalized.RecordID != "" && normalized.SubjectScope.Valid() {
			return c.graph.LinksForRecord(normalized.SubjectScope, normalized.RecordID), audit
		}
		return BrowserLinkSet{Links: []BrowserLink{}}, audit
	}

	// Snapshot registered non-Podway tools in deterministic order.
	type toolJob struct {
		tool    domain.ToolID
		epoch   uint64
		fetcher ToolReverseFetcher
	}
	c.mu.Lock()
	var jobs []toolJob
	for tool, fetcher := range c.tools {
		if tool == domain.ToolGaebokchi || tool == domain.ToolPodway || tool == normalized.ActiveTool {
			continue
		}
		jobs = append(jobs, toolJob{tool: tool, epoch: c.toolEpochs[tool], fetcher: fetcher})
	}
	podwayFetcher := c.podway
	podwayToolEpoch := c.toolEpochs[domain.ToolPodway]
	c.mu.Unlock()

	slices.SortFunc(jobs, func(a, b toolJob) int {
		return strings.Compare(string(a.tool), string(b.tool))
	})

	// 1. Non-Podway inactive participating tools: strictly <= 1 read per tool.
	unavailableTools := make(map[domain.ToolID]bool)
	for _, job := range jobs {
		if ctx.Err() != nil {
			break
		}
		if audit.ToolReads[job.tool] >= MaxNonPodwayReadsPerTool {
			continue
		}
		outcome, err := job.fetcher(ctx, normalized)
		switch {
		case outcome.CacheHit:
			audit.ToolCacheHits[job.tool]++
		case outcome.CadenceSkipped:
			audit.CadenceSkips[job.tool]++
		default:
			audit.ToolReads[job.tool]++
		}
		if outcome.Unavailable {
			unavailableTools[job.tool] = true
		}
		if err != nil || outcome.Unavailable || len(outcome.Records) == 0 {
			continue
		}
		if hook := c.onBeforeToolUpsert; hook != nil {
			hook(job.tool)
		}
		c.mu.Lock()
		if c.toolEpochs[job.tool] == job.epoch {
			c.graph.UpsertBatch(outcome.Records)
		}
		c.mu.Unlock()
	}

	// 2. Podway: runs even when ActiveTool == ToolPodway (so Workflows can fetch
	// the selected Podway session's own context_refs) under the exact same
	// <= 4 uncached `context show` budget + immutable (workspace.uuid, session) cache.
	if podwayFetcher != nil && ctx.Err() == nil {
		c.resolvePodway(ctx, normalized, podwayFetcher, podwayToolEpoch, &audit)
	}

	// 3. Assemble sanitized 1-hop link projection from Graph.
	var links BrowserLinkSet
	if normalized.IsAnchor || normalized.RecordID == "" || !normalized.SubjectScope.Valid() {
		links = c.graph.LinksForRef(normalized.TargetRef, c.anchorScopeFor(normalized))
	} else {
		links = c.graph.LinksForRecord(normalized.SubjectScope, normalized.RecordID)
	}
	if len(unavailableTools) > 0 {
		for i := range links.Links {
			l := &links.Links[i]
			if l.Status == StatusUnresolved && l.Direction == DirectionOutgoing && l.Reason == ReasonNotIndexed {
				if toolName, _, _, ok := ParseRefParts(anchors.Ref(l.Ref)); ok && unavailableTools[domain.ToolID(toolName)] {
					l.Reason = ReasonToolUnavailable
				}
			}
		}
	}
	links.Truncated = audit.PodwayBudgetTruncated
	return links, audit
}

func (c *Coordinator) resolvePodway(ctx context.Context, req SelectionRequest, fetcher PodwayReverseFetcher, toolEpoch uint64, audit *SelectionAudit) {
	candidates, err := fetcher.Candidates(ctx, req)
	if err != nil || len(candidates) == 0 {
		return
	}

	// Detect Podway workspace.uuid reset on any observed worktree and atomically
	// evict stale records + cached (oldUUID, *) entries under c.mu -> g.mu.
	c.mu.Lock()
	if c.toolEpochs[domain.ToolPodway] != toolEpoch {
		c.mu.Unlock()
		return
	}
	for _, cand := range candidates {
		if !isValidWorktreeRef(cand.WorktreeRef) || cand.WorkspaceUUID == "" || isUnsafeScalar(cand.WorkspaceUUID) {
			continue
		}
		if oldUUID, exists := c.podwayWorktreeUUID[cand.WorktreeRef]; exists && oldUUID != cand.WorkspaceUUID {
			c.clearPodwayWorkspaceLocked(oldUUID)
			c.graph.ClearScope(ScopeKey{Kind: ScopePodwayWorkspace, ID: oldUUID})
		}
		c.podwayWorktreeUUID[cand.WorktreeRef] = cand.WorkspaceUUID
	}
	c.mu.Unlock()

	seenKeys := make(map[PodwaySessionKey]bool, len(candidates))
	for _, cand := range candidates {
		if ctx.Err() != nil {
			return
		}
		if cand.WorkspaceUUID == "" || cand.SessionID == "" || isUnsafeScalar(cand.WorkspaceUUID) || isUnsafeScalar(cand.SessionID) {
			continue
		}
		key := PodwaySessionKey{WorkspaceUUID: cand.WorkspaceUUID, SessionID: cand.SessionID}
		if seenKeys[key] {
			continue
		}
		seenKeys[key] = true

		if c.lookupAndUpsertPodwayCache(key, toolEpoch) {
			audit.PodwayCacheHits++
			continue
		}

		if audit.PodwayUncachedShows >= MaxPodwayContextShowPerSelection {
			audit.PodwayBudgetTruncated = true
			break
		}

		audit.PodwayUncachedShows++
		c.fetchPodwaySession(ctx, req, fetcher, cand, key, toolEpoch)
	}
}

func (c *Coordinator) lookupAndUpsertPodwayCache(key PodwaySessionKey, toolEpoch uint64) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.toolEpochs[domain.ToolPodway] != toolEpoch {
		return false
	}
	entry := c.podwayCache[key]
	if entry == nil {
		return false
	}
	if isValidWorktreeRef(entry.rec.WorktreeRef) {
		if curUUID, ok := c.podwayWorktreeUUID[entry.rec.WorktreeRef]; ok && curUUID != key.WorkspaceUUID {
			return false
		}
	}
	c.touchCacheLocked(entry)
	// Re-upsert atomically under c.mu -> g.mu so evicted graph nodes repopulate
	// with zero upstream `context show` spawns and cannot race ClearTool/ClearPodwayWorkspace.
	c.graph.Upsert(cloneRecord(entry.rec))
	return true
}

// fetchPodwaySession runs waiter-safe singleflight for one uncached Podway
// session. Cancelling one waiter leaves the shared flight running for remaining
// waiters; when the last waiter leaves, the flight is detached immediately from
// podwayFlights before cancellation so later healthy callers never join it.
func (c *Coordinator) fetchPodwaySession(ctx context.Context, req SelectionRequest, fetcher PodwayReverseFetcher, cand PodwayCandidate, key PodwaySessionKey, toolEpoch uint64) (Record, bool) {
	c.mu.Lock()
	if c.toolEpochs[domain.ToolPodway] != toolEpoch {
		c.mu.Unlock()
		return Record{}, false
	}
	wsEpoch := c.podwayWorkspaceEpochs[key.WorkspaceUUID]
	flight := c.podwayFlights[key]
	if flight != nil && (flight.toolEpoch != toolEpoch || flight.wsEpoch != wsEpoch) {
		flight = nil
	}
	if flight == nil {
		flightCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
		flight = &podwayFlight{
			key:       key,
			toolEpoch: toolEpoch,
			wsEpoch:   wsEpoch,
			waiters:   1,
			cancel:    cancel,
			done:      make(chan struct{}),
		}
		c.podwayFlights[key] = flight
		c.mu.Unlock()
		go c.runPodwayFlight(flightCtx, req, fetcher, cand, flight)
	} else {
		flight.waiters++
		c.mu.Unlock()
	}

	select {
	case <-flight.done:
		c.mu.Lock()
		stillValid := c.toolEpochs[domain.ToolPodway] == flight.toolEpoch &&
			c.podwayWorkspaceEpochs[key.WorkspaceUUID] == flight.wsEpoch
		c.mu.Unlock()
		if !stillValid || flight.err != nil {
			return Record{}, false
		}
		return cloneRecord(flight.rec), true
	case <-ctx.Done():
		c.mu.Lock()
		flight.waiters--
		if flight.waiters <= 0 {
			if c.podwayFlights[key] == flight {
				delete(c.podwayFlights, key)
			}
			flight.cancel()
		}
		c.mu.Unlock()
		return Record{}, false
	}
}

func (c *Coordinator) runPodwayFlight(ctx context.Context, req SelectionRequest, fetcher PodwayReverseFetcher, cand PodwayCandidate, flight *podwayFlight) {
	defer flight.cancel()
	rec, err := fetcher.ContextShow(ctx, req, cand)
	var valid bool
	if err == nil && ctx.Err() == nil {
		rec, _, _, valid = normalizeRecord(rec)
		if !valid || rec.Tool != domain.ToolPodway || rec.Scope != (ScopeKey{Kind: ScopePodwayWorkspace, ID: flight.key.WorkspaceUUID}) {
			valid = false
		}
	}
	if hook := c.onBeforePodwayCommit; hook != nil {
		hook(flight.key)
	}

	c.mu.Lock()
	if c.podwayFlights[flight.key] == flight {
		delete(c.podwayFlights, flight.key)
	}
	stillValid := c.toolEpochs[domain.ToolPodway] == flight.toolEpoch &&
		c.podwayWorkspaceEpochs[flight.key.WorkspaceUUID] == flight.wsEpoch
	if stillValid && valid && isValidWorktreeRef(rec.WorktreeRef) {
		if curUUID, ok := c.podwayWorktreeUUID[rec.WorktreeRef]; ok && curUUID != flight.key.WorkspaceUUID {
			stillValid = false
		}
	}
	if err == nil && ctx.Err() == nil && valid && stillValid {
		flight.rec = cloneRecord(rec)
		c.putCacheLocked(flight.key, flight.rec)
		c.graph.Upsert(flight.rec)
	} else {
		if err != nil {
			flight.err = err
		} else {
			flight.err = context.Canceled
		}
	}
	close(flight.done)
	c.mu.Unlock()
}

func (c *Coordinator) clearPodwayWorkspaceLocked(workspaceUUID string) {
	c.podwayWorkspaceEpochs[workspaceUUID]++
	for key, entry := range c.podwayCache {
		if key.WorkspaceUUID == workspaceUUID {
			c.removeCacheEntryLocked(entry)
		}
	}
	for wt, uuid := range c.podwayWorktreeUUID {
		if uuid == workspaceUUID {
			delete(c.podwayWorktreeUUID, wt)
		}
	}
}

func (c *Coordinator) clearAllPodwayCacheLocked() {
	clear(c.podwayCache)
	c.cacheHead, c.cacheTail = nil, nil
}

func (c *Coordinator) putCacheLocked(key PodwaySessionKey, rec Record) {
	if existing := c.podwayCache[key]; existing != nil {
		existing.rec = cloneRecord(rec)
		c.touchCacheLocked(existing)
		return
	}
	entry := &podwayCacheEntry{key: key, rec: cloneRecord(rec)}
	c.podwayCache[key] = entry
	c.pushCacheFrontLocked(entry)
	for len(c.podwayCache) > c.maxPodwayCache && c.cacheTail != nil {
		c.removeCacheEntryLocked(c.cacheTail)
	}
}

func (c *Coordinator) touchCacheLocked(entry *podwayCacheEntry) {
	if c.cacheHead == entry {
		return
	}
	c.unlinkCacheLocked(entry)
	c.pushCacheFrontLocked(entry)
}

func (c *Coordinator) pushCacheFrontLocked(entry *podwayCacheEntry) {
	entry.prev = nil
	entry.next = c.cacheHead
	if c.cacheHead != nil {
		c.cacheHead.prev = entry
	} else {
		c.cacheTail = entry
	}
	c.cacheHead = entry
}

func (c *Coordinator) unlinkCacheLocked(entry *podwayCacheEntry) {
	if entry.prev != nil {
		entry.prev.next = entry.next
	} else if c.cacheHead == entry {
		c.cacheHead = entry.next
	}
	if entry.next != nil {
		entry.next.prev = entry.prev
	} else if c.cacheTail == entry {
		c.cacheTail = entry.prev
	}
	entry.prev, entry.next = nil, nil
}

func (c *Coordinator) removeCacheEntryLocked(entry *podwayCacheEntry) {
	delete(c.podwayCache, entry.key)
	c.unlinkCacheLocked(entry)
}

func normalizeSelectionRequest(req SelectionRequest) SelectionRequest {
	if req.TargetRef != "" && !contracts.ValidPublicContextRef(string(req.TargetRef)) {
		req.TargetRef = ""
	}
	if req.RepoRef != "" && !isValidRepoRef(req.RepoRef) {
		req.RepoRef = ""
	}
	if req.WorktreeRef != "" && !isValidWorktreeRef(req.WorktreeRef) {
		req.WorktreeRef = ""
	}
	seen := make(map[anchors.Ref]bool, len(req.WorktreeRefs)+1)
	cleanWT := make([]anchors.Ref, 0, len(req.WorktreeRefs)+1)
	if req.WorktreeRef != "" {
		seen[req.WorktreeRef] = true
		cleanWT = append(cleanWT, req.WorktreeRef)
	}
	for _, wt := range req.WorktreeRefs {
		if !isValidWorktreeRef(wt) || seen[wt] {
			continue
		}
		seen[wt] = true
		cleanWT = append(cleanWT, wt)
	}
	req.WorktreeRefs = cleanWT
	return req
}

func (c *Coordinator) anchorScopeFor(req SelectionRequest) ScopeKey {
	toolName, _, _, ok := ParseRefParts(req.TargetRef)
	if ok {
		switch domain.ToolID(toolName) {
		case domain.ToolGaori:
			if req.WorktreeRef != "" {
				return ScopeKey{Kind: ScopeGaoriWorktree, ID: string(req.WorktreeRef)}
			}
			return ScopeKey{}
		case domain.ToolSanho:
			if req.WorktreeRef != "" {
				return ScopeKey{Kind: ScopeSanhoWorktree, ID: string(req.WorktreeRef)}
			}
			return ScopeKey{}
		case domain.ToolPodway:
			if req.SubjectScope.Kind == ScopePodwayWorkspace && req.SubjectScope.Valid() {
				return req.SubjectScope
			}
			if req.WorktreeRef != "" {
				c.mu.Lock()
				uuid := c.podwayWorktreeUUID[req.WorktreeRef]
				c.mu.Unlock()
				if uuid == "" {
					uuid = c.graph.podwayUUIDForWorktree(req.WorktreeRef)
				}
				return ScopeKey{Kind: ScopePodwayWorkspace, ID: uuid}
			}
		case domain.ToolMulgae:
			if req.SubjectScope.Kind == ScopeMulgaeProject && req.SubjectScope.Valid() {
				return req.SubjectScope
			}
			if req.RepoRef != "" {
				return ScopeKey{Kind: ScopeMulgaeProject, ID: string(req.RepoRef)}
			}
		}
	}
	if req.RepoRef != "" {
		return ScopeKey{Kind: ScopeAnchorRepo, ID: string(req.RepoRef)}
	}
	if req.WorktreeRef != "" {
		return ScopeKey{Kind: ScopeGaoriWorktree, ID: string(req.WorktreeRef)}
	}
	return ScopeKey{}
}

func cloneRecord(rec Record) Record {
	rec.ContextRefs = slices.Clone(rec.ContextRefs)
	rec.JoinRefs = slices.Clone(rec.JoinRefs)
	return rec
}
