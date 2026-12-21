package correlation

import (
	"slices"
	"strings"
	"sync"

	"github.com/rootkernel/gul/internal/cockpit/anchors"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/domain"
)

const defaultMaxRecords = 4096

// GraphOptions bounds in-memory graph retention.
type GraphOptions struct {
	MaxRecords int
}

type recordKey struct {
	scope    ScopeKey
	recordID string
}

type graphEntry struct {
	key             recordKey
	rec             Record
	edgeRefs        []anchors.Ref // deduplicated union of ContextRefs + JoinRefs for outgoing/reverse indexing
	coreHandleJoins []anchors.Ref // aq:haepari:lock-request:* declared in JoinRefs on Haepari records
	prev, next      *graphEntry
}

// Graph is Gul's concurrency-safe, memory-only 1-hop bidirectional correlation
// graph keyed by §7.8 tool scopes and §7.2 repo-scoped anchors.
type Graph struct {
	mu                 sync.Mutex
	maxRecords         int
	records            map[recordKey]*graphEntry
	head, tail         *graphEntry
	bySelfRef          map[anchors.Ref]map[recordKey]struct{}
	byCoreHandle       map[anchors.Ref]map[recordKey]struct{}
	byTargetRef        map[anchors.Ref]map[recordKey]struct{}
	byScope            map[ScopeKey]map[recordKey]struct{}
	byTool             map[domain.ToolID]map[recordKey]struct{}
	byWorkspace        map[string]map[recordKey]struct{}
	podwayWorktreeUUID map[anchors.Ref]string
}

// NewGraph allocates an empty bounded in-memory correlation graph.
func NewGraph(opts GraphOptions) *Graph {
	limit := opts.MaxRecords
	if limit <= 0 {
		limit = defaultMaxRecords
	}
	return &Graph{
		maxRecords:         limit,
		records:            make(map[recordKey]*graphEntry),
		bySelfRef:          make(map[anchors.Ref]map[recordKey]struct{}),
		byCoreHandle:       make(map[anchors.Ref]map[recordKey]struct{}),
		byTargetRef:        make(map[anchors.Ref]map[recordKey]struct{}),
		byScope:            make(map[ScopeKey]map[recordKey]struct{}),
		byTool:             make(map[domain.ToolID]map[recordKey]struct{}),
		byWorkspace:        make(map[string]map[recordKey]struct{}),
		podwayWorktreeUUID: make(map[anchors.Ref]string),
	}
}

// Upsert validates and indexes one record in memory, replacing any prior entry
// for the same (Scope, RecordID) and removing stale edges. Returns false when
// the record is excluded (e.g., Gaebokchi) or fails safety/scope invariants.
func (g *Graph) Upsert(rec Record) bool {
	normalized, edgeRefs, coreHandleJoins, ok := normalizeRecord(rec)
	if !ok {
		return false
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	if normalized.Tool == domain.ToolPodway && normalized.WorktreeRef != "" && normalized.Scope.Kind == ScopePodwayWorkspace {
		if prevUUID, exists := g.podwayWorktreeUUID[normalized.WorktreeRef]; exists && prevUUID != normalized.Scope.ID {
			g.clearScopeLocked(ScopeKey{Kind: ScopePodwayWorkspace, ID: prevUUID})
		}
		g.podwayWorktreeUUID[normalized.WorktreeRef] = normalized.Scope.ID
	}

	key := recordKey{scope: normalized.Scope, recordID: normalized.RecordID}
	if existing, exists := g.records[key]; exists {
		g.removeEntryLocked(existing)
	}

	entry := &graphEntry{
		key:             key,
		rec:             normalized,
		edgeRefs:        edgeRefs,
		coreHandleJoins: coreHandleJoins,
	}
	g.insertEntryLocked(entry)
	for len(g.records) > g.maxRecords && g.tail != nil {
		g.removeEntryLocked(g.tail)
	}
	return true
}

// UpsertBatch indexes a slice of records in order.
func (g *Graph) UpsertBatch(records []Record) {
	for _, rec := range records {
		g.Upsert(rec)
	}
}

// EvictRecord removes one record and every associated forward/reverse index entry.
func (g *Graph) EvictRecord(scope ScopeKey, recordID string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if entry, ok := g.records[recordKey{scope: scope, recordID: recordID}]; ok {
		g.removeEntryLocked(entry)
	}
}

// ClearScope removes all indexed records belonging to scope.
func (g *Graph) ClearScope(scope ScopeKey) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.clearScopeLocked(scope)
}

// ClearTool removes all indexed records belonging to tool (e.g. on Watch resync
// or registration change).
func (g *Graph) ClearTool(tool domain.ToolID) {
	g.mu.Lock()
	defer g.mu.Unlock()
	keys := g.byTool[tool]
	if len(keys) == 0 {
		if tool == domain.ToolPodway {
			clear(g.podwayWorktreeUUID)
		}
		return
	}
	toRemove := make([]recordKey, 0, len(keys))
	for k := range keys {
		toRemove = append(toRemove, k)
	}
	for _, k := range toRemove {
		if entry := g.records[k]; entry != nil {
			if entry.rec.Tool == domain.ToolPodway && entry.rec.WorktreeRef != "" &&
				g.podwayWorktreeUUID[entry.rec.WorktreeRef] == entry.rec.Scope.ID {
				delete(g.podwayWorktreeUUID, entry.rec.WorktreeRef)
			}
			g.removeEntryLocked(entry)
		}
	}
	if tool == domain.ToolPodway {
		clear(g.podwayWorktreeUUID)
	}
}

// ClearWorkspace removes all indexed records associated with workspaceID.
func (g *Graph) ClearWorkspace(workspaceID string) {
	if workspaceID == "" {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	keys := g.byWorkspace[workspaceID]
	if len(keys) == 0 {
		return
	}
	toRemove := make([]recordKey, 0, len(keys))
	for k := range keys {
		toRemove = append(toRemove, k)
	}
	for _, k := range toRemove {
		if entry := g.records[k]; entry != nil {
			if entry.rec.Tool == domain.ToolPodway && entry.rec.WorktreeRef != "" &&
				g.podwayWorktreeUUID[entry.rec.WorktreeRef] == entry.rec.Scope.ID {
				delete(g.podwayWorktreeUUID, entry.rec.WorktreeRef)
			}
			g.removeEntryLocked(entry)
		}
	}
}

// LinksForRecord returns direct 1-hop outgoing, anchor, and incoming browser-safe
// links for the indexed record identified by (scope, recordID).
func (g *Graph) LinksForRecord(scope ScopeKey, recordID string) BrowserLinkSet {
	g.mu.Lock()
	defer g.mu.Unlock()

	entry := g.records[recordKey{scope: scope, recordID: recordID}]
	if entry == nil {
		return BrowserLinkSet{Links: []BrowserLink{}}
	}
	g.touchLocked(entry)

	out := BrowserLinkSet{
		SubjectRef: safePublicRef(entry.rec.SelfRef),
		Links:      []BrowserLink{},
	}
	seenLinks := make(map[browserLinkDedupKey]bool)
	addLink := func(link BrowserLink) {
		clean, ok := sanitizeBrowserLink(link)
		if !ok {
			return
		}
		dk := dedupKeyFor(clean)
		if seenLinks[dk] {
			return
		}
		seenLinks[dk] = true
		out.Links = append(out.Links, clean)
	}

	// 1. Outgoing edges (stored ContextRefs + Go-core structural JoinRefs).
	for _, targetRef := range entry.edgeRefs {
		if IsCoreOnlyHandleRef(targetRef) {
			// Core-only handle join: emit safe public target without leaking ref/handle;
			// drop completely if unresolved.
			for _, target := range g.resolveCoreHandleLocked(targetRef, entry.key) {
				addLink(BrowserLink{
					Ref:         "",
					Direction:   DirectionOutgoing,
					Status:      StatusResolved,
					Tool:        target.rec.Tool,
					Kind:        target.rec.Kind,
					RecordID:    target.rec.RecordID,
					WorkspaceID: target.rec.WorkspaceID,
					WorktreeRef: safePublicRef(target.rec.WorktreeRef),
					Title:       target.rec.Title,
					TargetOnly:  target.rec.TargetOnly,
				})
			}
			continue
		}
		if IsUnsupportedSurfaceRef(targetRef) {
			addLink(BrowserLink{
				Ref:       string(targetRef),
				Direction: DirectionOutgoing,
				Status:    StatusUnresolved,
				Reason:    ReasonUnsupportedSurface,
			})
			continue
		}
		if IsAnchorRef(targetRef) {
			if IsRepoScopedRoadmapAnchor(targetRef) && entry.rec.RepoRef == "" {
				addLink(BrowserLink{
					Ref:       string(targetRef),
					Direction: DirectionAnchor,
					Status:    StatusUnresolved,
					Reason:    ReasonForeignScope,
				})
				continue
			}
			addLink(BrowserLink{
				Ref:         string(targetRef),
				Direction:   DirectionAnchor,
				Status:      StatusResolved,
				WorkspaceID: entry.rec.WorkspaceID,
				WorktreeRef: safePublicRef(entry.rec.WorktreeRef),
			})
			continue
		}

		targets, reason := g.resolvePrimaryTargetLocked(targetRef, entry.rec)
		if len(targets) == 0 {
			addLink(BrowserLink{
				Ref:       string(targetRef),
				Direction: DirectionOutgoing,
				Status:    StatusUnresolved,
				Reason:    reason,
			})
			continue
		}
		for _, target := range targets {
			if target.key == entry.key {
				continue
			}
			addLink(BrowserLink{
				Ref:         string(targetRef),
				Direction:   DirectionOutgoing,
				Status:      StatusResolved,
				Tool:        target.rec.Tool,
				Kind:        target.rec.Kind,
				RecordID:    target.rec.RecordID,
				WorkspaceID: target.rec.WorkspaceID,
				WorktreeRef: safePublicRef(target.rec.WorktreeRef),
				Title:       target.rec.Title,
				TargetOnly:  target.rec.TargetOnly,
			})
		}
	}

	// 2. Incoming reverse edges pointing at this record's SelfRef (including
	// Dolgorae root-session <-> session reciprocal matches) or its core-only
	// handle join refs.
	var reverseKeys []anchors.Ref
	if entry.rec.SelfRef != "" {
		reverseKeys = append(reverseKeys, entry.rec.SelfRef)
		if other, ok := dolgoraeCounterpartRef(entry.rec.SelfRef); ok {
			reverseKeys = append(reverseKeys, other)
		}
	}
	reverseKeys = append(reverseKeys, entry.coreHandleJoins...)

	for _, rk := range reverseKeys {
		for _, src := range g.entriesForMapLocked(g.byTargetRef[rk]) {
			if src.key == entry.key {
				continue
			}
			if !g.incomingScopeCompatibleLocked(src.rec, entry.rec) {
				continue
			}
			addLink(BrowserLink{
				Ref:         safePublicRef(src.rec.SelfRef),
				Direction:   DirectionIncoming,
				Status:      StatusResolved,
				Tool:        src.rec.Tool,
				Kind:        src.rec.Kind,
				RecordID:    src.rec.RecordID,
				WorkspaceID: src.rec.WorkspaceID,
				WorktreeRef: safePublicRef(src.rec.WorktreeRef),
				Title:       src.rec.Title,
				TargetOnly:  src.rec.TargetOnly,
			})
		}
	}

	out.Links = slices.Clone(out.Links)
	return out
}

// LinksForRef returns direct 1-hop browser-safe links for a §7.2 anchor badge
// click or primary-record ref lookup.
func (g *Graph) LinksForRef(ref anchors.Ref, anchorScope ScopeKey) BrowserLinkSet {
	if IsCoreOnlyHandleRef(ref) || !contracts.ValidPublicContextRef(string(ref)) {
		return BrowserLinkSet{Links: []BrowserLink{}}
	}
	if IsUnsupportedSurfaceRef(ref) {
		return BrowserLinkSet{
			SubjectRef: string(ref),
			Links: []BrowserLink{{
				Ref:       string(ref),
				Direction: DirectionOutgoing,
				Status:    StatusUnresolved,
				Reason:    ReasonUnsupportedSurface,
			}},
		}
	}
	refTool, _, _, _ := ParseRefParts(ref)
	if domain.ToolID(refTool) == domain.ToolGaori {
		if anchorScope.Kind != ScopeGaoriWorktree || !isValidWorktreeRef(anchors.Ref(anchorScope.ID)) {
			return BrowserLinkSet{
				SubjectRef: string(ref),
				Links: []BrowserLink{{
					Ref:       string(ref),
					Direction: DirectionOutgoing,
					Status:    StatusUnresolved,
					Reason:    ReasonAmbiguousWorktree,
				}},
			}
		}
	}
	if domain.ToolID(refTool) == domain.ToolPodway && anchorScope.Kind == ScopePodwayWorkspace && anchorScope.ID == "" {
		return BrowserLinkSet{
			SubjectRef: string(ref),
			Links: []BrowserLink{{
				Ref:       string(ref),
				Direction: DirectionOutgoing,
				Status:    StatusUnresolved,
				Reason:    ReasonForeignScope,
			}},
		}
	}
	if IsRepoScopedRoadmapAnchor(ref) && (anchorScope.Kind != ScopeAnchorRepo || anchorScope.ID == "" || !isValidRepoRef(anchors.Ref(anchorScope.ID))) {
		return BrowserLinkSet{
			SubjectRef: string(ref),
			Links: []BrowserLink{{
				Ref:       string(ref),
				Direction: DirectionAnchor,
				Status:    StatusUnresolved,
				Reason:    ReasonForeignScope,
			}},
		}
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	out := BrowserLinkSet{
		SubjectRef: string(ref),
		Links:      []BrowserLink{},
	}
	seenLinks := make(map[browserLinkDedupKey]bool)
	addLink := func(link BrowserLink) {
		clean, ok := sanitizeBrowserLink(link)
		if !ok {
			return
		}
		dk := dedupKeyFor(clean)
		if seenLinks[dk] {
			return
		}
		seenLinks[dk] = true
		out.Links = append(out.Links, clean)
	}

	lookupRefs := []anchors.Ref{ref}
	if other, ok := dolgoraeCounterpartRef(ref); ok {
		lookupRefs = append(lookupRefs, other)
	}

	var repoFilter anchors.Ref
	if (anchorScope.Kind == ScopeAnchorRepo || anchorScope.Kind == ScopeMulgaeProject) && isValidRepoRef(anchors.Ref(anchorScope.ID)) {
		repoFilter = anchors.Ref(anchorScope.ID)
	}
	var worktreeFilter anchors.Ref
	if (anchorScope.Kind == ScopeGaoriWorktree || anchorScope.Kind == ScopeSanhoWorktree) && isValidWorktreeRef(anchors.Ref(anchorScope.ID)) {
		worktreeFilter = anchors.Ref(anchorScope.ID)
	}

	for _, r := range lookupRefs {
		for _, entry := range g.entriesForMapLocked(g.byTargetRef[r]) {
			if !g.matchesRefScopeFilterLocked(entry.rec, anchorScope, repoFilter, worktreeFilter, IsRepoScopedRoadmapAnchor(ref), false) {
				continue
			}
			g.touchLocked(entry)
			addLink(BrowserLink{
				Ref:         safePublicRef(entry.rec.SelfRef),
				Direction:   DirectionIncoming,
				Status:      StatusResolved,
				Tool:        entry.rec.Tool,
				Kind:        entry.rec.Kind,
				RecordID:    entry.rec.RecordID,
				WorkspaceID: entry.rec.WorkspaceID,
				WorktreeRef: safePublicRef(entry.rec.WorktreeRef),
				Title:       entry.rec.Title,
				TargetOnly:  entry.rec.TargetOnly,
			})
		}
		for _, entry := range g.entriesForMapLocked(g.bySelfRef[r]) {
			if !g.matchesRefScopeFilterLocked(entry.rec, anchorScope, repoFilter, worktreeFilter, false, true) {
				continue
			}
			g.touchLocked(entry)
			addLink(BrowserLink{
				Ref:         safePublicRef(entry.rec.SelfRef),
				Direction:   DirectionOutgoing,
				Status:      StatusResolved,
				Tool:        entry.rec.Tool,
				Kind:        entry.rec.Kind,
				RecordID:    entry.rec.RecordID,
				WorkspaceID: entry.rec.WorkspaceID,
				WorktreeRef: safePublicRef(entry.rec.WorktreeRef),
				Title:       entry.rec.Title,
				TargetOnly:  entry.rec.TargetOnly,
			})
		}
	}

	out.Links = slices.Clone(out.Links)
	return out
}

func (g *Graph) podwayUUIDForWorktree(wt anchors.Ref) string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.podwayWorktreeUUID[wt]
}

func (g *Graph) resolveCoreHandleLocked(handle anchors.Ref, exclude recordKey) []*graphEntry {
	var out []*graphEntry
	for _, entry := range g.entriesForMapLocked(g.byCoreHandle[handle]) {
		if entry.key == exclude {
			continue
		}
		g.touchLocked(entry)
		out = append(out, entry)
	}
	return out
}

func (g *Graph) resolvePrimaryTargetLocked(targetRef anchors.Ref, src Record) ([]*graphEntry, UnresolvedReason) {
	toolName, _, _, ok := ParseRefParts(targetRef)
	if !ok {
		return nil, ReasonNotIndexed
	}

	// Collect candidate records matching targetRef (plus Dolgorae counterpart).
	lookupRefs := []anchors.Ref{targetRef}
	if other, hasOther := dolgoraeCounterpartRef(targetRef); hasOther {
		lookupRefs = append(lookupRefs, other)
	}
	var raw []*graphEntry
	seen := make(map[recordKey]bool)
	for _, r := range lookupRefs {
		for _, e := range g.entriesForMapLocked(g.bySelfRef[r]) {
			if !seen[e.key] {
				seen[e.key] = true
				raw = append(raw, e)
			}
		}
	}

	switch domain.ToolID(toolName) {
	case domain.ToolGaori:
		wt := establishedWorktreeRef(src)
		if wt == "" {
			return nil, ReasonAmbiguousWorktree
		}
		wantScope := ScopeKey{Kind: ScopeGaoriWorktree, ID: string(wt)}
		var matched []*graphEntry
		for _, e := range raw {
			if e.rec.Scope == wantScope {
				g.touchLocked(e)
				matched = append(matched, e)
			}
		}
		if len(matched) == 0 {
			return nil, ReasonNotIndexed
		}
		return matched, ""

	case domain.ToolPodway:
		if len(raw) == 0 {
			return nil, ReasonNotIndexed
		}
		if wt := establishedWorktreeRef(src); wt != "" {
			currentUUID := g.podwayWorktreeUUID[wt]
			if currentUUID == "" {
				return nil, ReasonForeignScope
			}
			wantScope := ScopeKey{Kind: ScopePodwayWorkspace, ID: currentUUID}
			var matched []*graphEntry
			for _, e := range raw {
				if e.rec.Scope == wantScope {
					g.touchLocked(e)
					matched = append(matched, e)
				}
			}
			if len(matched) == 0 {
				return nil, ReasonForeignScope
			}
			return matched, ""
		}
		if src.RepoRef != "" {
			var matched []*graphEntry
			for _, e := range raw {
				if e.rec.RepoRef == src.RepoRef || e.rec.RepoRef == "" {
					g.touchLocked(e)
					matched = append(matched, e)
				}
			}
			if len(matched) == 1 {
				return matched, ""
			}
			if len(matched) > 1 {
				return nil, ReasonAmbiguousWorktree
			}
			return nil, ReasonForeignScope
		}
		if len(raw) == 1 {
			g.touchLocked(raw[0])
			return raw, ""
		}
		return nil, ReasonAmbiguousWorktree

	case domain.ToolMulgae:
		if len(raw) == 0 {
			return nil, ReasonNotIndexed
		}
		if src.RepoRef != "" {
			var matched []*graphEntry
			for _, e := range raw {
				if e.rec.RepoRef == src.RepoRef || e.rec.Scope.ID == string(src.RepoRef) {
					g.touchLocked(e)
					matched = append(matched, e)
				}
			}
			if len(matched) == 0 {
				return nil, ReasonForeignScope
			}
			return matched, ""
		}
		if len(raw) == 1 {
			g.touchLocked(raw[0])
			return raw, ""
		}
		return nil, ReasonForeignScope

	case domain.ToolDolgorae, domain.ToolHaeryong, domain.ToolHaepari, domain.ToolSorage:
		if len(raw) == 0 {
			return nil, ReasonNotIndexed
		}
		for _, e := range raw {
			g.touchLocked(e)
		}
		return raw, ""

	default:
		return nil, ReasonNotIndexed
	}
}

func (g *Graph) incomingScopeCompatibleLocked(src, target Record) bool {
	switch target.Tool {
	case domain.ToolGaori:
		// Gaori is strictly worktree-scoped; never match by RepoRef alone.
		wt := establishedWorktreeRef(src)
		return wt != "" && target.Scope == ScopeKey{Kind: ScopeGaoriWorktree, ID: string(wt)}
	case domain.ToolPodway:
		if wt := establishedWorktreeRef(src); wt != "" {
			currentUUID := g.podwayWorktreeUUID[wt]
			if currentUUID == "" {
				return false
			}
			return target.Scope.ID == currentUUID
		}
		if src.RepoRef != "" && target.RepoRef != "" {
			return src.RepoRef == target.RepoRef
		}
		return true
	case domain.ToolMulgae:
		if src.RepoRef != "" && target.RepoRef != "" {
			return src.RepoRef == target.RepoRef
		}
		return true
	default:
		return true
	}
}

func establishedWorktreeRef(rec Record) anchors.Ref {
	if isValidWorktreeRef(rec.WorktreeRef) {
		return rec.WorktreeRef
	}
	for _, ref := range rec.ContextRefs {
		if isValidWorktreeRef(ref) {
			return ref
		}
	}
	return ""
}

func (g *Graph) matchesRefScopeFilterLocked(rec Record, anchorScope ScopeKey, repoFilter, worktreeFilter anchors.Ref, requireRepo, isSelf bool) bool {
	switch anchorScope.Kind {
	case ScopePodwayWorkspace:
		if anchorScope.ID == "" {
			return false
		}
		if isSelf {
			return rec.Scope == anchorScope
		}
		if rec.Tool == domain.ToolPodway && rec.Scope != anchorScope {
			return false
		}
		if wt := establishedWorktreeRef(rec); wt != "" {
			return g.podwayWorktreeUUID[wt] == anchorScope.ID
		}
		return true
	case ScopeMulgaeProject:
		if anchorScope.ID == "" {
			return false
		}
		if isSelf {
			return rec.Scope == anchorScope
		}
		if rec.Tool == domain.ToolMulgae && rec.Scope != anchorScope {
			return false
		}
		if repoFilter != "" && rec.RepoRef != "" {
			return rec.RepoRef == repoFilter
		}
		return true
	case ScopeGaoriWorktree:
		if worktreeFilter == "" {
			return false
		}
		if isSelf {
			return rec.Scope == anchorScope
		}
		return establishedWorktreeRef(rec) == worktreeFilter
	}
	return matchesAnchorFilter(rec, repoFilter, worktreeFilter, requireRepo)
}

func matchesAnchorFilter(rec Record, repoFilter, worktreeFilter anchors.Ref, requireRepo bool) bool {
	if requireRepo {
		if repoFilter == "" || !isValidRepoRef(repoFilter) {
			return false
		}
		if rec.RepoRef != "" {
			return rec.RepoRef == repoFilter
		}
		return slices.Contains(rec.ContextRefs, repoFilter)
	}
	if worktreeFilter != "" {
		return establishedWorktreeRef(rec) == worktreeFilter
	}
	if repoFilter != "" {
		if rec.RepoRef != "" {
			return rec.RepoRef == repoFilter
		}
		// Global tools (Haeryong, Sorage, Haepari) may reference a repo anchor
		// directly via ContextRefs without setting RepoRef.
		return slices.Contains(rec.ContextRefs, repoFilter) ||
			rec.Tool == domain.ToolHaeryong || rec.Tool == domain.ToolSorage || rec.Tool == domain.ToolHaepari
	}
	return true
}

func (g *Graph) clearScopeLocked(scope ScopeKey) {
	if scope.Kind == ScopePodwayWorkspace {
		for wt, uuid := range g.podwayWorktreeUUID {
			if uuid == scope.ID {
				delete(g.podwayWorktreeUUID, wt)
			}
		}
	}
	keys := g.byScope[scope]
	if len(keys) == 0 {
		return
	}
	toRemove := make([]recordKey, 0, len(keys))
	for k := range keys {
		toRemove = append(toRemove, k)
	}
	for _, k := range toRemove {
		if entry := g.records[k]; entry != nil {
			if entry.rec.Tool == domain.ToolPodway && entry.rec.WorktreeRef != "" &&
				g.podwayWorktreeUUID[entry.rec.WorktreeRef] == entry.rec.Scope.ID {
				delete(g.podwayWorktreeUUID, entry.rec.WorktreeRef)
			}
			g.removeEntryLocked(entry)
		}
	}
}

func (g *Graph) insertEntryLocked(entry *graphEntry) {
	g.records[entry.key] = entry
	g.pushFrontLocked(entry)
	addIndex(g.byScope, entry.rec.Scope, entry.key)
	addIndex(g.byTool, entry.rec.Tool, entry.key)
	if entry.rec.WorkspaceID != "" {
		addIndex(g.byWorkspace, entry.rec.WorkspaceID, entry.key)
	}
	if entry.rec.SelfRef != "" {
		addIndex(g.bySelfRef, entry.rec.SelfRef, entry.key)
	}
	for _, h := range entry.coreHandleJoins {
		addIndex(g.byCoreHandle, h, entry.key)
	}
	for _, ref := range entry.edgeRefs {
		addIndex(g.byTargetRef, ref, entry.key)
	}
}

func (g *Graph) removeEntryLocked(entry *graphEntry) {
	delete(g.records, entry.key)
	g.unlinkLocked(entry)
	removeIndex(g.byScope, entry.rec.Scope, entry.key)
	removeIndex(g.byTool, entry.rec.Tool, entry.key)
	if entry.rec.WorkspaceID != "" {
		removeIndex(g.byWorkspace, entry.rec.WorkspaceID, entry.key)
	}
	if entry.rec.SelfRef != "" {
		removeIndex(g.bySelfRef, entry.rec.SelfRef, entry.key)
	}
	for _, h := range entry.coreHandleJoins {
		removeIndex(g.byCoreHandle, h, entry.key)
	}
	for _, ref := range entry.edgeRefs {
		removeIndex(g.byTargetRef, ref, entry.key)
	}
}

func (g *Graph) touchLocked(entry *graphEntry) {
	if g.head == entry {
		return
	}
	g.unlinkLocked(entry)
	g.pushFrontLocked(entry)
}

func (g *Graph) pushFrontLocked(entry *graphEntry) {
	entry.prev = nil
	entry.next = g.head
	if g.head != nil {
		g.head.prev = entry
	} else {
		g.tail = entry
	}
	g.head = entry
}

func (g *Graph) unlinkLocked(entry *graphEntry) {
	if entry.prev != nil {
		entry.prev.next = entry.next
	} else if g.head == entry {
		g.head = entry.next
	}
	if entry.next != nil {
		entry.next.prev = entry.prev
	} else if g.tail == entry {
		g.tail = entry.prev
	}
	entry.prev, entry.next = nil, nil
}

func (g *Graph) entriesForMapLocked(keys map[recordKey]struct{}) []*graphEntry {
	if len(keys) == 0 {
		return nil
	}
	sorted := make([]recordKey, 0, len(keys))
	for k := range keys {
		sorted = append(sorted, k)
	}
	slices.SortFunc(sorted, func(a, b recordKey) int {
		if a.scope.Kind != b.scope.Kind {
			return strings.Compare(string(a.scope.Kind), string(b.scope.Kind))
		}
		if a.scope.ID != b.scope.ID {
			return strings.Compare(a.scope.ID, b.scope.ID)
		}
		return strings.Compare(a.recordID, b.recordID)
	})
	out := make([]*graphEntry, 0, len(sorted))
	for _, k := range sorted {
		if entry := g.records[k]; entry != nil {
			out = append(out, entry)
		}
	}
	return out
}

func normalizeRecord(rec Record) (Record, []anchors.Ref, []anchors.Ref, bool) {
	expectedKind, participating := ToolScopeKind(rec.Tool)
	if !participating || !rec.Scope.Valid() || rec.Scope.Kind != expectedKind {
		return Record{}, nil, nil, false
	}
	if isDisallowedBrowserKind(rec.Kind) {
		return Record{}, nil, nil, false
	}
	if rec.RecordID == "" || isUnsafeScalar(rec.RecordID) {
		return Record{}, nil, nil, false
	}
	if rec.WorkspaceID != "" && isUnsafeScalar(rec.WorkspaceID) {
		return Record{}, nil, nil, false
	}
	if rec.SelfRef != "" && !contracts.ValidPublicContextRef(string(rec.SelfRef)) {
		return Record{}, nil, nil, false
	}
	if rec.RepoRef != "" && !isValidRepoRef(rec.RepoRef) {
		return Record{}, nil, nil, false
	}
	if rec.WorktreeRef != "" && !isValidWorktreeRef(rec.WorktreeRef) {
		return Record{}, nil, nil, false
	}
	if rec.Tool == domain.ToolGaori {
		if rec.WorktreeRef == "" && isValidWorktreeRef(anchors.Ref(rec.Scope.ID)) {
			rec.WorktreeRef = anchors.Ref(rec.Scope.ID)
		}
		if !isValidWorktreeRef(rec.WorktreeRef) || rec.Scope.ID != string(rec.WorktreeRef) {
			return Record{}, nil, nil, false
		}
	}
	if rec.Tool == domain.ToolSanho && len(rec.ContextRefs) > 0 {
		// Sanho records no context_refs; commits join via JoinRefs (§7.8).
		rec.ContextRefs = nil
	}
	if isUnsafeScalar(rec.Title) {
		rec.Title = ""
	}

	// Sanitize stored ContextRefs: reject all non-lock-request private refs and
	// host paths at indexing time; keep order, deduplicate, cap at MaxRefs.
	cleanCtx := make([]anchors.Ref, 0, min(len(rec.ContextRefs), anchors.MaxRefs))
	seenEdge := make(map[anchors.Ref]bool, len(rec.ContextRefs)+len(rec.JoinRefs))
	edgeRefs := make([]anchors.Ref, 0, len(rec.ContextRefs)+len(rec.JoinRefs))
	for _, ref := range rec.ContextRefs {
		if len(cleanCtx) == anchors.MaxRefs {
			break
		}
		if !isAllowedCoreRef(ref) || seenEdge[ref] {
			continue
		}
		seenEdge[ref] = true
		cleanCtx = append(cleanCtx, ref)
		edgeRefs = append(edgeRefs, ref)
	}
	rec.ContextRefs = cleanCtx

	// Sanitize Go-core structural JoinRefs separately from ContextRefs.
	cleanJoin := make([]anchors.Ref, 0, len(rec.JoinRefs))
	var coreHandleJoins []anchors.Ref
	seenJoin := make(map[anchors.Ref]bool, len(rec.JoinRefs))
	for _, ref := range rec.JoinRefs {
		if !isAllowedCoreRef(ref) || seenJoin[ref] {
			continue
		}
		seenJoin[ref] = true
		cleanJoin = append(cleanJoin, ref)
		if IsCoreOnlyHandleRef(ref) {
			if rec.Tool == domain.ToolHaepari {
				coreHandleJoins = append(coreHandleJoins, ref)
			}
			continue
		}
		if !seenEdge[ref] {
			seenEdge[ref] = true
			edgeRefs = append(edgeRefs, ref)
		}
	}
	rec.JoinRefs = cleanJoin

	return rec, edgeRefs, coreHandleJoins, true
}

func safePublicRef(ref anchors.Ref) string {
	raw := string(ref)
	if raw == "" || !contracts.ValidPublicContextRef(raw) {
		return ""
	}
	return raw
}

func sanitizeBrowserLink(link BrowserLink) (BrowserLink, bool) {
	if link.Ref != "" {
		if !contracts.ValidPublicContextRef(link.Ref) {
			if link.Status == StatusUnresolved {
				return BrowserLink{}, false
			}
			link.Ref = ""
		}
	}
	if link.WorktreeRef != "" && !contracts.ValidPublicContextRef(link.WorktreeRef) {
		link.WorktreeRef = ""
	}
	if link.Status == StatusResolved && link.Direction != DirectionAnchor {
		if isDisallowedBrowserKind(link.Kind) || link.RecordID == "" || isUnsafeScalar(link.RecordID) {
			return BrowserLink{}, false
		}
	}
	if link.WorkspaceID != "" && isUnsafeScalar(link.WorkspaceID) {
		link.WorkspaceID = ""
	}
	if link.Title != "" && isUnsafeScalar(link.Title) {
		link.Title = ""
	}
	return link, true
}

type browserLinkDedupKey struct {
	ref       string
	direction LinkDirection
	status    LinkStatus
	tool      domain.ToolID
	kind      string
	recordID  string
}

func dedupKeyFor(link BrowserLink) browserLinkDedupKey {
	return browserLinkDedupKey{
		ref:       link.Ref,
		direction: link.Direction,
		status:    link.Status,
		tool:      link.Tool,
		kind:      link.Kind,
		recordID:  link.RecordID,
	}
}

func addIndex[K comparable](m map[K]map[recordKey]struct{}, key K, rk recordKey) {
	set := m[key]
	if set == nil {
		set = make(map[recordKey]struct{})
		m[key] = set
	}
	set[rk] = struct{}{}
}

func removeIndex[K comparable](m map[K]map[recordKey]struct{}, key K, rk recordKey) {
	set := m[key]
	if set == nil {
		return
	}
	delete(set, rk)
	if len(set) == 0 {
		delete(m, key)
	}
}
