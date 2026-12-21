package host

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/anchors"
	"github.com/rootkernel/gul/internal/cockpit/clirunner"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/correlation"
	"github.com/rootkernel/gul/internal/cockpit/fanin"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	settingsconfig "github.com/rootkernel/gul/internal/config"
	"github.com/rootkernel/gul/internal/delivery/api"
	"github.com/rootkernel/gul/internal/dolgoraev2"
	"github.com/rootkernel/gul/internal/domain"
	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/workspace"
)

const (
	correlationFirstPageTTL    = 5 * time.Second
	podwayStatusCadenceFocused = 2 * time.Second
	podwayStatusCadenceOther   = 10 * time.Second
	correlationKindRun         = "run"
)

type correlationCallerKey struct{}

type correlationCaller struct {
	access          router.Access
	identity        router.Identity
	remote          bool
	ownedWorkspaces map[string]bool
	record          settingsconfig.Record
}

type ttlRecordCache struct {
	fetchedAt time.Time
	toolEpoch uint64
	records   []correlation.Record
}

type podwayWorktreeCache struct {
	workspaceID string
	uuid        string
	active      *correlation.PodwayCandidate
	archived    []correlation.PodwayCandidate
	statusAt    time.Time
	archiveAt   time.Time
}

type sanhoWorktreeCache struct {
	workspaceID    string
	toolEpoch      uint64
	workspaceEpoch uint64
	records        []correlation.Record
	fetchedAt      time.Time
}

type cockpitCorrelation struct {
	registry *cockpitRegistry
	graph    *correlation.Graph
	coord    *correlation.Coordinator
	now      func() time.Time

	mu               sync.Mutex
	dolgoraeEngine   *engine.Engine
	dolgoraeManager  *dolgoraev2.Manager
	podwayCandidates map[anchors.Ref]*podwayWorktreeCache
	haepariLocks     *ttlRecordCache
	haepariJobs      *ttlRecordCache
	sorageHandoffs   *ttlRecordCache
	sorageMemos      *ttlRecordCache
	sanhoLogs        map[anchors.Ref]*sanhoWorktreeCache
	lastAudit        correlation.SelectionAudit
}

func newCockpitCorrelation(registry *cockpitRegistry, now func() time.Time) *cockpitCorrelation {
	if now == nil {
		now = time.Now
	}
	g := correlation.NewGraph(correlation.GraphOptions{})
	c := correlation.NewCoordinator(g, correlation.CoordinatorOptions{})
	cc := &cockpitCorrelation{
		registry:         registry,
		graph:            g,
		coord:            c,
		now:              now,
		podwayCandidates: make(map[anchors.Ref]*podwayWorktreeCache),
		sanhoLogs:        make(map[anchors.Ref]*sanhoWorktreeCache),
	}
	cc.registerFetchers()
	return cc
}

func (cc *cockpitCorrelation) attachDolgorae(eng *engine.Engine, mgr *dolgoraev2.Manager) {
	if cc == nil {
		return
	}
	cc.mu.Lock()
	cc.dolgoraeEngine = eng
	cc.dolgoraeManager = mgr
	cc.mu.Unlock()
	if eng != nil {
		eng.SetSessionObserver(cc.beginDolgoraeRead, cc.observeDolgoraeSessions)
	}
}

func (cc *cockpitCorrelation) registerFetchers() {
	cc.coord.RegisterTool(domain.ToolDolgorae, cc.fetchDolgorae)
	cc.coord.RegisterTool(domain.ToolHaeryong, cc.fetchHaeryongDocuments)
	cc.coord.RegisterTool(domain.ToolMulgae, cc.fetchMulgae)
	cc.coord.RegisterTool(domain.ToolHaepari, cc.fetchHaepari)
	cc.coord.RegisterTool(domain.ToolGaori, cc.fetchGaori)
	cc.coord.RegisterTool(domain.ToolSorage, cc.fetchSorage)
	cc.coord.RegisterTool(domain.ToolSanho, cc.fetchSanho)
	cc.coord.RegisterPodway(podwayHostFetcher{cc: cc})
}

func (cc *cockpitCorrelation) beginRouterRead(tool domain.ToolID, workspaceID string) router.ReadFence {
	if cc == nil {
		return router.ReadFence{}
	}
	f := cc.coord.BeginRead(tool, workspaceID)
	return router.ReadFence{
		ToolEpoch:        f.ToolEpoch,
		WorkspaceEpoch:   f.WorkspaceEpoch,
		PodwayResetEpoch: f.PodwayResetEpoch,
	}
}

func (cc *cockpitCorrelation) beginDolgoraeRead(workspaceID string) [2]uint64 {
	if cc == nil {
		return [2]uint64{}
	}
	f := cc.coord.BeginRead(domain.ToolDolgorae, workspaceID)
	return [2]uint64{f.ToolEpoch, f.WorkspaceEpoch}
}

func (cc *cockpitCorrelation) clearTool(tool domain.ToolID) {
	if cc == nil {
		return
	}
	cc.coord.ClearTool(tool)
	cc.clearToolCaches(tool, true)
}

func (cc *cockpitCorrelation) onWatchResync(tool domain.ToolID) {
	if cc == nil {
		return
	}
	if tool == domain.ToolPodway {
		// General Watch resync clears Graph records while preserving Podway's
		// immutable (workspace.uuid, session) context_refs cache.
		cc.coord.ClearToolGraph(domain.ToolPodway)
		cc.clearToolCaches(domain.ToolPodway, false)
		return
	}
	cc.coord.ClearTool(tool)
	cc.clearToolCaches(tool, true)
}

func (cc *cockpitCorrelation) clearToolCaches(tool domain.ToolID, dropPodwayCandidates bool) {
	cc.mu.Lock()
	defer cc.mu.Unlock()
	switch tool {
	case domain.ToolPodway:
		if dropPodwayCandidates {
			clear(cc.podwayCandidates)
		} else {
			for _, entry := range cc.podwayCandidates {
				entry.statusAt = time.Time{}
				entry.archiveAt = time.Time{}
			}
		}
	case domain.ToolHaepari:
		cc.haepariLocks = nil
		cc.haepariJobs = nil
	case domain.ToolSorage:
		cc.sorageHandoffs = nil
		cc.sorageMemos = nil
	case domain.ToolSanho:
		clear(cc.sanhoLogs)
	}
}

func (cc *cockpitCorrelation) clearWorkspace(workspaceID string) {
	if cc == nil || workspaceID == "" {
		return
	}
	cc.coord.ClearWorkspace(workspaceID)
	cc.mu.Lock()
	for wt, entry := range cc.podwayCandidates {
		if entry.workspaceID == workspaceID {
			delete(cc.podwayCandidates, wt)
		}
	}
	for wt, entry := range cc.sanhoLogs {
		if entry.workspaceID == workspaceID {
			delete(cc.sanhoLogs, wt)
		}
	}
	cc.mu.Unlock()
}

// observeDolgoraeSessions indexes passively observed, workspace-authorized
// Dolgorae session summaries under their pre-read per-workspace epoch fence.
func (cc *cockpitCorrelation) observeDolgoraeSessions(fence [2]uint64, workspaceID string, summaries []engine.Summary) {
	if cc == nil || workspaceID == "" || len(summaries) == 0 {
		return
	}
	records := cc.extractDolgoraeRecords(workspaceID, "", summaries)
	if len(records) == 0 {
		return
	}
	cc.coord.UpsertPassive(correlation.ReadFence{
		Tool:           domain.ToolDolgorae,
		WorkspaceID:    workspaceID,
		ToolEpoch:      fence[0],
		WorkspaceEpoch: fence[1],
	}, records)
}

// observeRouterRead handles passive active-view observations from Router
// (Invoke CLI/Service and Library Console) under the pre-read epoch fence.
func (cc *cockpitCorrelation) observeRouterRead(obs router.ReadObservation) {
	if cc == nil || len(obs.NativeData) == 0 {
		return
	}
	fence := correlation.ReadFence{
		Tool:             obs.Tool,
		WorkspaceID:      obs.WorkspaceID,
		ToolEpoch:        obs.Fence.ToolEpoch,
		WorkspaceEpoch:   obs.Fence.WorkspaceEpoch,
		PodwayResetEpoch: obs.Fence.PodwayResetEpoch,
	}
	repoRef := cc.cachedRepoRef(obs.WorkspaceID)
	wtRef := obs.WorktreeRef
	if wtRef == "" && obs.WorkspaceID != "" {
		wtRef = cc.cachedDefaultWorktreeRef(obs.WorkspaceID)
	}

	switch obs.Tool {
	case domain.ToolPodway:
		// status --compact, observe, and archive list carry NO context_refs
		// and NEVER Graph.Upsert session records; they only refresh Podway's
		// candidate cache and detect workspace.uuid resets.
		if obs.Operation == contracts.PodwayContextShowID {
			if rec, ok := cc.extractPodwayContextRecord(obs.WorkspaceID, repoRef, wtRef, obs.Workspace, obs.NativeData); ok {
				cc.coord.UpsertPassive(fence, []correlation.Record{rec})
			}
		} else {
			cc.observePodwayCandidateRead(obs.WorkspaceID, wtRef, obs.Operation, obs.Workspace, obs.NativeData)
		}
	case domain.ToolHaeryong:
		scopeID := cc.serviceScopeID(domain.ToolHaeryong)
		if recs := cc.extractHaeryongRecords(scopeID, obs.Operation, obs.NativeData); len(recs) > 0 {
			cc.coord.UpsertPassive(fence, recs)
		}
	case domain.ToolHaepari:
		scopeID := cc.haepariScopeID()
		if recs := cc.extractHaepariRecords(scopeID, obs.Operation, obs.NativeData); len(recs) > 0 {
			cc.coord.UpsertPassive(fence, recs)
		}
	case domain.ToolMulgae:
		if repoRef != "" {
			if recs := cc.extractMulgaeRecords(obs.WorkspaceID, repoRef, obs.Operation, obs.NativeData); len(recs) > 0 {
				cc.coord.UpsertPassive(fence, recs)
			}
		}
	case domain.ToolGaori:
		if wtRef != "" {
			if recs := cc.extractGaoriRecords(obs.WorkspaceID, repoRef, wtRef, obs.Operation, obs.NativeData); len(recs) > 0 {
				cc.coord.UpsertPassive(fence, recs)
			}
		}
	case domain.ToolSorage:
		scopeID := cc.serviceScopeID(domain.ToolSorage)
		if recs := cc.extractSorageRecords(scopeID, obs.Operation, obs.NativeData); len(recs) > 0 {
			cc.coord.UpsertPassive(fence, recs)
		}
	case domain.ToolSanho:
		if obs.Operation == "log" && wtRef != "" {
			if recs := cc.extractSanhoLogRecords(obs.WorkspaceID, repoRef, wtRef, obs.NativeData); len(recs) > 0 {
				cc.coord.UpsertPassive(fence, recs)
			}
		}
	}
}

// observeMulgaeWatch forwards a Mulgae Watch read under its pre-read fence.
func (cc *cockpitCorrelation) observeMulgaeWatch(fence router.ReadFence, workspaceID, readID string, nativeData json.RawMessage) {
	if cc == nil || len(nativeData) == 0 {
		return
	}
	repoRef := cc.cachedRepoRef(workspaceID)
	if repoRef == "" {
		return
	}
	if recs := cc.extractMulgaeRecords(workspaceID, repoRef, readID, nativeData); len(recs) > 0 {
		cc.coord.UpsertPassive(correlation.ReadFence{
			Tool:           domain.ToolMulgae,
			WorkspaceID:    workspaceID,
			ToolEpoch:      fence.ToolEpoch,
			WorkspaceEpoch: fence.WorkspaceEpoch,
		}, recs)
	}
}

// observeFanin handles Watch snapshot/event notifications strictly outside
// fanin.Broker.mu. Passive CLI observations are already fenced pre-read at the
// source Read closures (podwaySource, gaoriSource, mulgaeSources).
func (cc *cockpitCorrelation) observeFanin(source fanin.Source, _ fanin.Observation) {
	if cc == nil {
		return
	}
	switch source.Tool {
	case domain.ToolHaepari:
		// Invalidate short-TTL first-page cache whenever Haepari signals changes.
		cc.clearToolCaches(domain.ToolHaepari, false)
	case domain.ToolSorage:
		cc.clearToolCaches(domain.ToolSorage, false)
	case domain.ToolSanho:
		if source.Sanho != nil {
			cc.mu.Lock()
			delete(cc.sanhoLogs, source.Sanho.Ref)
			cc.mu.Unlock()
		}
	}
}

// ResolveCorrelation implements api.CorrelationResolver: verifies caller
// workspace/worktree ownership, derives SubjectScope strictly server-side,
// runs bounded selection-time reverse resolution, and applies post-query
// caller ingress/workspace/D50 exposure filtering before returning links.
func (cc *cockpitCorrelation) ResolveCorrelation(ctx context.Context, access router.Access, req api.CorrelationRequest) (correlation.BrowserLinkSet, *router.Failure) {
	if cc == nil || cc.registry == nil {
		return correlation.BrowserLinkSet{}, &router.Failure{Status: http.StatusServiceUnavailable, Error: contracts.RemoteError{Code: "unavailable", Class: contracts.ActionUnavailable}}
	}
	if access.Ingress != router.Local && access.Ingress != router.Desktop && access.Ingress != router.Remote {
		return correlation.BrowserLinkSet{}, &router.Failure{Status: http.StatusForbidden, Error: contracts.RemoteError{Code: "denied", Class: contracts.ActionDenied}}
	}
	if access.Current == nil {
		return correlation.BrowserLinkSet{}, &router.Failure{Status: http.StatusForbidden, Error: contracts.RemoteError{Code: "denied", Class: contracts.ActionDenied}}
	}
	identity, err := access.Current(ctx)
	if err != nil || identity.SubjectID == "" || identity.PrincipalRef == "" {
		return correlation.BrowserLinkSet{}, &router.Failure{Status: http.StatusForbidden, Error: contracts.RemoteError{Code: "denied", Class: contracts.ActionDenied}}
	}
	remote := access.Ingress == router.Remote
	var record settingsconfig.Record
	if cc.registry.store != nil {
		if rec, recErr := cc.registry.store.Get(); recErr == nil {
			record = rec
		}
	}

	// Collect caller's owned workspaces.
	ownedWorkspaces := make(map[string]bool)
	if cc.registry.workspaces != nil {
		if list, listErr := cc.registry.workspaces.List(ctx, identity.SubjectID); listErr == nil {
			for _, ws := range list {
				ownedWorkspaces[ws.ID] = true
			}
		}
	}

	// Verify caller-supplied workspace_id ownership and resolve RepoRef + WorktreeRefs server-side.
	var attachment workspace.Attachment
	var repoRef anchors.Ref
	var verifiedWT anchors.Ref
	var worktreeRefs []anchors.Ref
	if req.WorkspaceID != "" {
		if cc.registry.workspaces == nil {
			return correlation.BrowserLinkSet{}, &router.Failure{Status: http.StatusForbidden, Error: contracts.RemoteError{Code: "denied", Class: contracts.ActionDenied}}
		}
		att, verErr := cc.registry.workspaces.VerifyLocalIdentity(ctx, identity.SubjectID, req.WorkspaceID)
		if verErr != nil {
			return correlation.BrowserLinkSet{}, &router.Failure{Status: http.StatusForbidden, Error: contracts.RemoteError{Code: "denied", Class: contracts.ActionDenied}}
		}
		attachment = att
		ownedWorkspaces[att.ID] = true
		inv, invErr := cc.registry.worktreeInventory(ctx, att)
		if invErr == nil {
			repoRef = inv.Repo
			for _, row := range inv.Rows {
				if row.Ref != "" {
					worktreeRefs = append(worktreeRefs, row.Ref)
				}
			}
			if req.WorktreeRef != "" {
				want := anchors.Ref(req.WorktreeRef)
				if !slices.Contains(worktreeRefs, want) {
					return correlation.BrowserLinkSet{}, &router.Failure{Status: http.StatusForbidden, Error: contracts.RemoteError{Code: "denied", Class: contracts.ActionDenied}}
				}
				verifiedWT = want
			} else if inv.Worktree != "" {
				verifiedWT = inv.Worktree
			}
		} else {
			if req.WorktreeRef != "" {
				return correlation.BrowserLinkSet{}, &router.Failure{Status: http.StatusForbidden, Error: contracts.RemoteError{Code: "denied", Class: contracts.ActionDenied}}
			}
			if disc, discErr := cc.registry.workspaces.DiscoverAnchors(ctx, identity.SubjectID, att.ID); discErr == nil {
				repoRef = disc.Repo
				if disc.Worktree != "" {
					verifiedWT = disc.Worktree
					worktreeRefs = []anchors.Ref{disc.Worktree}
				}
			}
		}
	}

	// Enforce subject tool exposure before querying shared Graph.
	if req.Tool != "" {
		if !cc.isToolExposed(record, req.Tool, req.WorkspaceID, remote) {
			return correlation.BrowserLinkSet{}, &router.Failure{Status: http.StatusForbidden, Error: contracts.RemoteError{Code: "denied", Class: contracts.ActionDenied}}
		}
	}

	// Derive SubjectScope strictly server-side from verified workspace/worktree
	// and active tool registrations (never trusting a client scope_id).
	subjectScope := cc.deriveSubjectScope(req.Tool, repoRef, verifiedWT)

	caller := correlationCaller{
		access:          access,
		identity:        identity,
		remote:          remote,
		ownedWorkspaces: ownedWorkspaces,
		record:          record,
	}
	callerCtx := context.WithValue(ctx, correlationCallerKey{}, caller)

	targetRef := anchors.Ref(req.TargetRef)
	if targetRef == "" && req.RecordID != "" && req.Tool != "" {
		targetRef = defaultSubjectRef(req.Tool, req.Kind, req.RecordID)
	}
	selReq := correlation.SelectionRequest{
		SubjectScope: subjectScope,
		RecordID:     req.RecordID,
		TargetRef:    targetRef,
		WorkspaceID:  attachment.ID,
		RepoRef:      repoRef,
		WorktreeRef:  verifiedWT,
		WorktreeRefs: worktreeRefs,
		ActiveTool:   req.ActiveTool,
		IsAnchor:     req.IsAnchor,
	}

	links, audit := cc.coord.ResolveSelection(callerCtx, selReq)
	cc.mu.Lock()
	cc.lastAudit = audit
	cc.mu.Unlock()
	return cc.filterLinkSetForCaller(links, caller, attachment.ID), nil
}

func (cc *cockpitCorrelation) isToolExposed(record settingsconfig.Record, tool domain.ToolID, workspaceID string, remote bool) bool {
	if tool == "" || tool == domain.ToolGaebokchi {
		return false
	}
	if tool == domain.ToolDolgorae {
		cc.mu.Lock()
		mgr := cc.dolgoraeManager
		eng := cc.dolgoraeEngine
		cc.mu.Unlock()
		if record.DolgoraeEnabled != nil && !*record.DolgoraeEnabled {
			return false
		}
		if mgr != nil {
			enabled, _ := mgr.Mode()
			if !enabled {
				return false
			}
		}
		return eng != nil || mgr != nil || record.DolgoraeEnabled == nil
	}
	reg, ok := record.Tools[tool]
	if !ok || !reg.Enabled {
		return false
	}
	if remote && !reg.Remote {
		return false
	}
	if len(reg.WorkspaceIDs) > 0 && (workspaceID == "" || !slices.Contains(reg.WorkspaceIDs, workspaceID)) {
		return false
	}
	return true
}

func (cc *cockpitCorrelation) filterLinkSetForCaller(set correlation.BrowserLinkSet, caller correlationCaller, reqWorkspaceID string) correlation.BrowserLinkSet {
	filtered := make([]correlation.BrowserLink, 0, len(set.Links))
	for _, link := range set.Links {
		if link.Direction == correlation.DirectionAnchor {
			if link.WorkspaceID != "" && !caller.ownedWorkspaces[link.WorkspaceID] {
				link.WorkspaceID = ""
				link.WorktreeRef = ""
			}
			filtered = append(filtered, link)
			continue
		}
		if link.Status == correlation.StatusResolved {
			var wsAllowed bool
			if link.Tool == domain.ToolDolgorae {
				// Dolgorae sessions are strictly workspace-attached; fail closed if empty.
				wsAllowed = link.WorkspaceID != "" && caller.ownedWorkspaces[link.WorkspaceID]
			} else {
				wsAllowed = link.WorkspaceID == "" || caller.ownedWorkspaces[link.WorkspaceID]
			}
			effectiveWS := link.WorkspaceID
			if effectiveWS == "" {
				effectiveWS = reqWorkspaceID
			}
			toolAllowed := cc.isToolExposed(caller.record, link.Tool, effectiveWS, caller.remote)
			if !wsAllowed || !toolAllowed {
				if link.Direction == correlation.DirectionIncoming {
					continue
				}
				// Downgrade unexposed outgoing target to unresolved without leaking metadata.
				if link.Ref == "" {
					continue
				}
				filtered = append(filtered, correlation.BrowserLink{
					Ref:       link.Ref,
					Direction: correlation.DirectionOutgoing,
					Status:    correlation.StatusUnresolved,
					Reason:    correlation.ReasonToolUnavailable,
				})
				continue
			}
		}
		filtered = append(filtered, link)
	}
	set.Links = filtered
	return set
}

func (cc *cockpitCorrelation) deriveSubjectScope(tool domain.ToolID, repoRef, wtRef anchors.Ref) correlation.ScopeKey {
	switch tool {
	case domain.ToolDolgorae:
		return correlation.ScopeKey{Kind: correlation.ScopeDolgoraeInstance, ID: "default"}
	case domain.ToolPodway:
		if uuid := cc.coord.PodwayUUIDForWorktree(wtRef); uuid != "" {
			return correlation.ScopeKey{Kind: correlation.ScopePodwayWorkspace, ID: uuid}
		}
	case domain.ToolGaori:
		if wtRef != "" {
			return correlation.ScopeKey{Kind: correlation.ScopeGaoriWorktree, ID: string(wtRef)}
		}
	case domain.ToolMulgae:
		if repoRef != "" {
			return correlation.ScopeKey{Kind: correlation.ScopeMulgaeProject, ID: string(repoRef)}
		}
	case domain.ToolHaeryong:
		if id := cc.serviceScopeID(domain.ToolHaeryong); id != "" {
			return correlation.ScopeKey{Kind: correlation.ScopeHaeryongProfile, ID: id}
		}
	case domain.ToolHaepari:
		if id := cc.haepariScopeID(); id != "" {
			return correlation.ScopeKey{Kind: correlation.ScopeHaepariInstall, ID: id}
		}
	case domain.ToolSorage:
		if id := cc.serviceScopeID(domain.ToolSorage); id != "" {
			return correlation.ScopeKey{Kind: correlation.ScopeSorageHome, ID: id}
		}
	case domain.ToolSanho:
		if wtRef != "" {
			return correlation.ScopeKey{Kind: correlation.ScopeSanhoWorktree, ID: string(wtRef)}
		}
	}
	return correlation.ScopeKey{}
}

func defaultSubjectRef(tool domain.ToolID, kind, recordID string) anchors.Ref {
	var raw string
	switch tool {
	case domain.ToolDolgorae:
		raw = "aq:dolgorae:session:" + recordID
	case domain.ToolPodway:
		raw = "aq:podway:session:" + recordID
	case domain.ToolGaori:
		raw = "aq:gaori:run:" + recordID
	case domain.ToolMulgae:
		raw = "aq:mulgae:run:" + recordID
	case domain.ToolHaeryong:
		if kind == "" {
			kind = "document"
		}
		raw = "aq:haeryong:" + kind + ":" + recordID
	case domain.ToolHaepari:
		if kind == "job" {
			raw = "aq:haepari:job:" + recordID
		}
	case domain.ToolSorage:
		if kind == "" {
			kind = "handoff"
		}
		raw = "aq:sorage:" + kind + ":" + recordID
	}
	if raw == "" {
		return ""
	}
	if ref, err := anchors.ParseRef(raw); err == nil && contracts.ValidPublicContextRef(string(ref)) {
		return ref
	}
	return ""
}

// --- Selection-time Reverse Fetchers ---

func callerFromContext(ctx context.Context) (correlationCaller, bool) {
	c, ok := ctx.Value(correlationCallerKey{}).(correlationCaller)
	return c, ok
}

func (cc *cockpitCorrelation) fetchDolgorae(ctx context.Context, req correlation.SelectionRequest) (correlation.ToolReadOutcome, error) {
	caller, ok := callerFromContext(ctx)
	if !ok || !cc.isToolExposed(caller.record, domain.ToolDolgorae, req.WorkspaceID, caller.remote) {
		return correlation.ToolReadOutcome{Unavailable: true}, nil
	}
	cc.mu.Lock()
	eng := cc.dolgoraeEngine
	cc.mu.Unlock()
	if eng == nil || !eng.ContextRefsSupported() {
		return correlation.ToolReadOutcome{Unavailable: true}, nil
	}
	rows, err := eng.List(ctx, caller.identity.SubjectID, engine.ListParams{
		WorkspaceID: req.WorkspaceID,
		ContextRef:  string(req.TargetRef),
	})
	if err != nil {
		return correlation.ToolReadOutcome{Unavailable: true}, nil
	}
	var records []correlation.Record
	for _, s := range rows {
		wsID := s.WorkspaceID
		if wsID == "" {
			wsID = req.WorkspaceID
		}
		if wsID == "" {
			continue
		}
		repoRef := req.RepoRef
		if repoRef == "" {
			repoRef = cc.cachedRepoRef(wsID)
		}
		if repoRef == "" {
			repoRef = firstValidRepoRef(s.ContextRefs)
		}
		records = append(records, correlation.Record{
			Tool:        domain.ToolDolgorae,
			Kind:        "session",
			Scope:       correlation.ScopeKey{Kind: correlation.ScopeDolgoraeInstance, ID: "default"},
			RecordID:    s.ID,
			SelfRef:     parseOptionalRef("aq:dolgorae:session:" + s.ID),
			WorkspaceID: wsID,
			RepoRef:     repoRef,
			WorktreeRef: firstValidWorktreeRef(s.ContextRefs),
			Title:       safeCorrelationTitle(s.Name),
			ContextRefs: parseCoreRefs(s.ContextRefs),
			ObservedAt:  cc.now().UTC(),
		})
	}
	return correlation.ToolReadOutcome{Records: records}, nil
}

func (cc *cockpitCorrelation) fetchHaeryongDocuments(ctx context.Context, req correlation.SelectionRequest) (correlation.ToolReadOutcome, error) {
	caller, ok := callerFromContext(ctx)
	if !ok || !cc.isToolExposed(caller.record, domain.ToolHaeryong, req.WorkspaceID, caller.remote) {
		return correlation.ToolReadOutcome{Unavailable: true}, nil
	}
	target, err := cc.registry.resolve(ctx, domain.ToolHaeryong, req.WorkspaceID, caller.remote)
	if err != nil || target.Service == nil {
		return correlation.ToolReadOutcome{Unavailable: true}, nil
	}
	// Use cached capabilities from handshake/describe — zero extra /capabilities calls.
	if !target.Service.HasCapability("features.context_refs") {
		return correlation.ToolReadOutcome{Skipped: true}, nil
	}
	q := url.Values{"context_ref": {string(req.TargetRef)}}
	resp, err := target.Service.Do(ctx, "library-documents", serviceclient.Request{
		Query:         q,
		TrustedHeader: cc.trustedReadHeaders(caller),
	})
	if err != nil {
		return correlation.ToolReadOutcome{Unavailable: true}, nil
	}
	defer resp.Body.Close()
	raw, readErr := io.ReadAll(io.LimitReader(resp.Body, serviceclient.MaxControlBytes))
	if readErr != nil || resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return correlation.ToolReadOutcome{Unavailable: true}, nil
	}
	readReg := target.Service.ReadRegistration("library-documents", "", []string{contracts.HaeryongLibrarySchema}, nil, caller.remote)
	decoded, decErr := contracts.DecodeRead(readReg, contracts.ReadInput{HTTPStatus: resp.StatusCode, Body: raw})
	if decErr != nil || !decoded.HasData() {
		return correlation.ToolReadOutcome{Unavailable: true}, nil
	}
	scopeID := haeryongClientScopeID(target.Service)
	return correlation.ToolReadOutcome{
		Records: cc.extractHaeryongRecords(scopeID, "library-documents", decoded.LocalData()),
	}, nil
}

func (cc *cockpitCorrelation) fetchMulgae(ctx context.Context, req correlation.SelectionRequest) (correlation.ToolReadOutcome, error) {
	caller, ok := callerFromContext(ctx)
	if !ok || req.WorkspaceID == "" || !cc.isToolExposed(caller.record, domain.ToolMulgae, req.WorkspaceID, caller.remote) {
		return correlation.ToolReadOutcome{Unavailable: true}, nil
	}
	target, err := cc.registry.resolve(ctx, domain.ToolMulgae, req.WorkspaceID, caller.remote)
	if err != nil || target.CLI == nil || target.MulgaeRead == nil {
		return correlation.ToolReadOutcome{Unavailable: true}, nil
	}
	authorize := cc.authorizeFunc(caller, target)
	cliReq := clirunner.Request{
		ReadID:    "runs list",
		Params:    clirunner.ReadParams{Limit: 20},
		Target:    target.Workspace,
		Remote:    caller.remote,
		Purpose:   clirunner.PurposeUserRequest,
		Authorize: authorize,
	}
	// Check Peek first to report CacheHit accurately without spawning.
	if cached, hit := cc.peekMulgae(ctx, target, cliReq); hit {
		repoRef := req.RepoRef
		if repoRef == "" {
			repoRef = cc.cachedRepoRef(req.WorkspaceID)
		}
		return correlation.ToolReadOutcome{
			Records:  cc.extractMulgaeRecords(req.WorkspaceID, repoRef, "runs list", cached.Read.LocalData()),
			CacheHit: true,
		}, nil
	}
	res, err := target.MulgaeRead(ctx, cliReq)
	var cadence *clirunner.CadenceError
	if errors.As(err, &cadence) {
		return correlation.ToolReadOutcome{CadenceSkipped: true}, nil
	}
	if err != nil || !res.Read.HasData() {
		return correlation.ToolReadOutcome{Unavailable: true}, nil
	}
	repoRef := req.RepoRef
	if repoRef == "" {
		repoRef = cc.cachedRepoRef(req.WorkspaceID)
	}
	return correlation.ToolReadOutcome{
		Records: cc.extractMulgaeRecords(req.WorkspaceID, repoRef, "runs list", res.Read.LocalData()),
	}, nil
}

func (cc *cockpitCorrelation) peekMulgae(ctx context.Context, target router.Target, req clirunner.Request) (clirunner.Result, bool) {
	if cc.registry == nil || cc.registry.mulgae == nil || cc.registry.workspaces == nil {
		return clirunner.Result{}, false
	}
	caller, ok := callerFromContext(ctx)
	if !ok {
		return clirunner.Result{}, false
	}
	att, err := cc.registry.workspaces.VerifyLocalIdentity(ctx, caller.identity.SubjectID, target.Workspace.WorkspaceID)
	if err != nil {
		return clirunner.Result{}, false
	}
	entry := cc.registry.registered[domain.ToolMulgae]
	if entry == nil {
		return clirunner.Result{}, false
	}
	entry.mu.Lock()
	gen := entry.generation
	epoch := entry.registrationEpoch.Load()
	entry.mu.Unlock()
	scope := newMulgaeScope(att, epoch, gen)
	return cc.registry.mulgae.Peek(ctx, scope, req)
}

func (cc *cockpitCorrelation) fetchHaepari(ctx context.Context, req correlation.SelectionRequest) (correlation.ToolReadOutcome, error) {
	caller, ok := callerFromContext(ctx)
	if !ok || !cc.isToolExposed(caller.record, domain.ToolHaepari, "", caller.remote) {
		return correlation.ToolReadOutcome{Unavailable: true}, nil
	}
	target, err := cc.registry.resolve(ctx, domain.ToolHaepari, "", caller.remote)
	if err != nil || target.Service == nil {
		return correlation.ToolReadOutcome{Unavailable: true}, nil
	}
	now := cc.now()
	wantJobs := strings.HasPrefix(string(req.TargetRef), "aq:haepari:job:")
	fence := cc.coord.BeginRead(domain.ToolHaepari, "")

	cc.mu.Lock()
	locksFresh := cc.haepariLocks != nil && cc.haepariLocks.toolEpoch == fence.ToolEpoch && now.Sub(cc.haepariLocks.fetchedAt) < correlationFirstPageTTL
	jobsFresh := cc.haepariJobs != nil && cc.haepariJobs.toolEpoch == fence.ToolEpoch && now.Sub(cc.haepariJobs.fetchedAt) < correlationFirstPageTTL
	var cachedRecords []correlation.Record
	if locksFresh {
		cachedRecords = append(cachedRecords, cc.haepariLocks.records...)
	}
	if jobsFresh {
		cachedRecords = append(cachedRecords, cc.haepariJobs.records...)
	}
	cc.mu.Unlock()

	// Determine at most 1 upstream read per selection; fresh cache hits return
	// CacheHit: true with 0 upstream reads.
	var op string
	switch {
	case wantJobs && jobsFresh:
		return correlation.ToolReadOutcome{Records: cachedRecords, CacheHit: true}, nil
	case wantJobs:
		op = "jobs.list"
	case !locksFresh:
		op = "locks.list"
	case !jobsFresh:
		op = "jobs.list"
	default:
		return correlation.ToolReadOutcome{Records: cachedRecords, CacheHit: true}, nil
	}

	q := url.Values{"limit": {"100"}}
	if target.Service.HasCapability("observer-reads/v1") {
		q.Set("attribution", "1")
	}
	resp, err := target.Service.Do(ctx, op, serviceclient.Request{
		Query:         q,
		TrustedHeader: cc.trustedReadHeaders(caller),
	})
	if err != nil {
		return correlation.ToolReadOutcome{Unavailable: true}, nil
	}
	defer resp.Body.Close()
	raw, readErr := io.ReadAll(io.LimitReader(resp.Body, serviceclient.MaxControlBytes))
	if readErr != nil || resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return correlation.ToolReadOutcome{Unavailable: true}, nil
	}
	readReg := target.Service.ReadRegistration(op, op, []string{"haepari.envelope/v1"}, nil, caller.remote)
	decoded, decErr := contracts.DecodeRead(readReg, contracts.ReadInput{HTTPStatus: resp.StatusCode, Body: raw})
	if decErr != nil || !decoded.HasData() {
		return correlation.ToolReadOutcome{Unavailable: true}, nil
	}
	scopeID := haepariClientScopeID(target.Registration, target.Service)
	recs := cc.extractHaepariRecords(scopeID, op, decoded.LocalData())
	if cc.coord.BeginRead(domain.ToolHaepari, "").ToolEpoch == fence.ToolEpoch {
		cc.mu.Lock()
		if op == "locks.list" {
			cc.haepariLocks = &ttlRecordCache{fetchedAt: cc.now(), toolEpoch: fence.ToolEpoch, records: recs}
		} else {
			cc.haepariJobs = &ttlRecordCache{fetchedAt: cc.now(), toolEpoch: fence.ToolEpoch, records: recs}
		}
		cc.mu.Unlock()
	}
	return correlation.ToolReadOutcome{Records: append(cachedRecords, recs...)}, nil
}

func (cc *cockpitCorrelation) fetchGaori(ctx context.Context, req correlation.SelectionRequest) (correlation.ToolReadOutcome, error) {
	caller, ok := callerFromContext(ctx)
	if !ok || req.WorkspaceID == "" || req.WorktreeRef == "" {
		return correlation.ToolReadOutcome{Skipped: true}, nil
	}
	if !cc.isToolExposed(caller.record, domain.ToolGaori, req.WorkspaceID, caller.remote) {
		return correlation.ToolReadOutcome{Unavailable: true}, nil
	}
	target, err := cc.registry.resolveWorktree(ctx, domain.ToolGaori, req.WorkspaceID, req.WorktreeRef, caller.remote)
	if err != nil || target.CLI == nil {
		return correlation.ToolReadOutcome{Unavailable: true}, nil
	}
	// Capability gate: pre-CTXRF live Gaori (OBSRV) does not support --context-ref;
	// issuing it would cause exit 2 -> ErrIncompatible and isolate Checks.
	if !target.CLI.SupportsContextRefFilter() {
		return correlation.ToolReadOutcome{Skipped: true}, nil
	}
	out, err := target.CLI.Read(ctx, clirunner.Request{
		ReadID: "runs list",
		Params: clirunner.ReadParams{
			Scope:          "all",
			IncludeRunning: true,
			Limit:          50,
			ContextRef:     string(req.TargetRef),
		},
		Target:    target.Workspace,
		Remote:    caller.remote,
		Purpose:   clirunner.PurposeUserRequest,
		Authorize: cc.authorizeFunc(caller, target),
	}, clirunner.Snapshot{})
	if err != nil || !out.Read.HasData() {
		return correlation.ToolReadOutcome{Unavailable: true}, nil
	}
	repoRef := req.RepoRef
	if repoRef == "" {
		repoRef = cc.cachedRepoRef(req.WorkspaceID)
	}
	return correlation.ToolReadOutcome{
		Records: cc.extractGaoriRecords(req.WorkspaceID, repoRef, req.WorktreeRef, "runs list", out.Read.LocalData()),
	}, nil
}

func (cc *cockpitCorrelation) fetchSorage(ctx context.Context, req correlation.SelectionRequest) (correlation.ToolReadOutcome, error) {
	caller, ok := callerFromContext(ctx)
	if !ok || !cc.isToolExposed(caller.record, domain.ToolSorage, req.WorkspaceID, caller.remote) {
		return correlation.ToolReadOutcome{Unavailable: true}, nil
	}
	// Channels resolve target-only via passive indexing; never issue cold channel.get.
	if strings.HasPrefix(string(req.TargetRef), "aq:sorage:channel:") {
		return correlation.ToolReadOutcome{Skipped: true}, nil
	}
	target, err := cc.registry.resolve(ctx, domain.ToolSorage, req.WorkspaceID, caller.remote)
	if err != nil || target.Service == nil {
		return correlation.ToolReadOutcome{Unavailable: true}, nil
	}
	now := cc.now()
	wantMemo := strings.HasPrefix(string(req.TargetRef), "aq:sorage:memo:")
	fence := cc.coord.BeginRead(domain.ToolSorage, "")

	cc.mu.Lock()
	handoffsFresh := cc.sorageHandoffs != nil && cc.sorageHandoffs.toolEpoch == fence.ToolEpoch && now.Sub(cc.sorageHandoffs.fetchedAt) < correlationFirstPageTTL
	memosFresh := cc.sorageMemos != nil && cc.sorageMemos.toolEpoch == fence.ToolEpoch && now.Sub(cc.sorageMemos.fetchedAt) < correlationFirstPageTTL
	var cachedRecords []correlation.Record
	if handoffsFresh {
		cachedRecords = append(cachedRecords, cc.sorageHandoffs.records...)
	}
	if memosFresh {
		cachedRecords = append(cachedRecords, cc.sorageMemos.records...)
	}
	cc.mu.Unlock()

	// At most 1 upstream read per selection; zero extra runtime.changes calls.
	var op string
	var q url.Values
	switch {
	case wantMemo && memosFresh:
		return correlation.ToolReadOutcome{Records: cachedRecords, CacheHit: true}, nil
	case wantMemo:
		op = "memo.list"
		q = url.Values{"allProjects": {"true"}, "limit": {"50"}}
	case !handoffsFresh:
		op = "handoff.list"
		q = url.Values{"asUser": {"true"}, "limit": {"50"}}
	case !memosFresh:
		op = "memo.list"
		q = url.Values{"allProjects": {"true"}, "limit": {"50"}}
	default:
		return correlation.ToolReadOutcome{Records: cachedRecords, CacheHit: true}, nil
	}

	resp, err := target.Service.Do(ctx, op, serviceclient.Request{
		Query:         q,
		TrustedHeader: cc.trustedReadHeaders(caller),
	})
	if err != nil {
		return correlation.ToolReadOutcome{Unavailable: true}, nil
	}
	defer resp.Body.Close()
	raw, readErr := io.ReadAll(io.LimitReader(resp.Body, serviceclient.MaxControlBytes))
	if readErr != nil || resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return correlation.ToolReadOutcome{Unavailable: true}, nil
	}
	readReg := target.Service.ReadRegistration(op, "", []string{string(contracts.ProfileSorage)}, nil, caller.remote)
	decoded, decErr := contracts.DecodeRead(readReg, contracts.ReadInput{HTTPStatus: resp.StatusCode, Body: raw})
	if decErr != nil || !decoded.HasData() {
		return correlation.ToolReadOutcome{Unavailable: true}, nil
	}
	scopeID := sorageClientScopeID(target.Service)
	recs := cc.extractSorageRecords(scopeID, op, decoded.LocalData())
	if cc.coord.BeginRead(domain.ToolSorage, "").ToolEpoch == fence.ToolEpoch {
		cc.mu.Lock()
		if op == "handoff.list" {
			cc.sorageHandoffs = &ttlRecordCache{fetchedAt: cc.now(), toolEpoch: fence.ToolEpoch, records: recs}
		} else {
			cc.sorageMemos = &ttlRecordCache{fetchedAt: cc.now(), toolEpoch: fence.ToolEpoch, records: recs}
		}
		cc.mu.Unlock()
	}
	return correlation.ToolReadOutcome{Records: append(cachedRecords, recs...)}, nil
}

func (cc *cockpitCorrelation) fetchSanho(ctx context.Context, req correlation.SelectionRequest) (correlation.ToolReadOutcome, error) {
	caller, ok := callerFromContext(ctx)
	if !ok || req.WorkspaceID == "" || req.WorktreeRef == "" {
		return correlation.ToolReadOutcome{Skipped: true}, nil
	}
	if !cc.isCommitRelevantSelection(req) {
		return correlation.ToolReadOutcome{Skipped: true}, nil
	}
	if !cc.isToolExposed(caller.record, domain.ToolSanho, req.WorkspaceID, caller.remote) {
		return correlation.ToolReadOutcome{Unavailable: true}, nil
	}
	now := cc.now()
	fence := cc.coord.BeginRead(domain.ToolSanho, req.WorkspaceID)
	cc.mu.Lock()
	cached := cc.sanhoLogs[req.WorktreeRef]
	cc.mu.Unlock()
	if cached != nil &&
		cached.workspaceID == req.WorkspaceID &&
		cached.toolEpoch == fence.ToolEpoch &&
		cached.workspaceEpoch == fence.WorkspaceEpoch &&
		now.Sub(cached.fetchedAt) < correlationFirstPageTTL {
		return correlation.ToolReadOutcome{Records: cached.records, CacheHit: true}, nil
	}
	target, err := cc.registry.resolveWorktree(ctx, domain.ToolSanho, req.WorkspaceID, req.WorktreeRef, caller.remote)
	if err != nil || target.CLI == nil {
		return correlation.ToolReadOutcome{Unavailable: true}, nil
	}
	out, err := target.CLI.Read(ctx, clirunner.Request{
		ReadID:    "log",
		Params:    clirunner.ReadParams{Limit: 50},
		Target:    target.Workspace,
		Remote:    caller.remote,
		Purpose:   clirunner.PurposeUserRequest,
		Authorize: cc.authorizeFunc(caller, target),
	}, clirunner.Snapshot{})
	if err != nil || !out.Read.HasData() {
		return correlation.ToolReadOutcome{Unavailable: true}, nil
	}
	repoRef := req.RepoRef
	if repoRef == "" {
		repoRef = cc.cachedRepoRef(req.WorkspaceID)
	}
	recs := cc.extractSanhoLogRecords(req.WorkspaceID, repoRef, req.WorktreeRef, out.Read.LocalData())
	cur := cc.coord.BeginRead(domain.ToolSanho, req.WorkspaceID)
	if cur.ToolEpoch == fence.ToolEpoch && cur.WorkspaceEpoch == fence.WorkspaceEpoch {
		cc.mu.Lock()
		cc.sanhoLogs[req.WorktreeRef] = &sanhoWorktreeCache{
			workspaceID:    req.WorkspaceID,
			toolEpoch:      fence.ToolEpoch,
			workspaceEpoch: fence.WorkspaceEpoch,
			records:        recs,
			fetchedAt:      cc.now(),
		}
		cc.mu.Unlock()
	}
	return correlation.ToolReadOutcome{Records: recs}, nil
}

func (cc *cockpitCorrelation) isCommitRelevantSelection(req correlation.SelectionRequest) bool {
	if strings.HasPrefix(string(req.TargetRef), "aq:git:commit:") {
		return true
	}
	if !req.IsAnchor && req.SubjectScope.Valid() && req.RecordID != "" {
		links := cc.graph.LinksForRecord(req.SubjectScope, req.RecordID)
		for _, l := range links.Links {
			if strings.HasPrefix(l.Ref, "aq:git:commit:") {
				return true
			}
		}
	}
	return false
}

// --- Podway Reverse Fetcher & Passive Candidate Cache ---

type podwayHostFetcher struct {
	cc *cockpitCorrelation
}

func (p podwayHostFetcher) Candidates(ctx context.Context, req correlation.SelectionRequest) ([]correlation.PodwayCandidate, error) {
	cc := p.cc
	caller, ok := callerFromContext(ctx)
	if !ok || req.WorkspaceID == "" || len(req.WorktreeRefs) == 0 {
		return nil, nil
	}
	if !cc.isToolExposed(caller.record, domain.ToolPodway, req.WorkspaceID, caller.remote) {
		return nil, nil
	}
	// Resolve worktree targets and build newest-first candidate list obeying
	// §6.8 2s/10s status cadence and continuing archive-only on SESSION_NOT_FOUND.
	worktrees := req.WorktreeRefs
	if req.WorktreeRef != "" {
		worktrees = []anchors.Ref{req.WorktreeRef}
	}
	var out []correlation.PodwayCandidate
	now := cc.now()
	for i, wtRef := range worktrees {
		target, err := cc.registry.resolveWorktree(ctx, domain.ToolPodway, req.WorkspaceID, wtRef, caller.remote)
		if err != nil || target.CLI == nil || !target.CLI.SupportsRead(contracts.PodwayContextShowID) {
			continue
		}
		cadence := podwayStatusCadenceOther
		if i == 0 && req.ActiveTool == domain.ToolPodway {
			cadence = podwayStatusCadenceFocused
		}
		cc.mu.Lock()
		entry := cc.podwayCandidates[wtRef]
		needStatus := entry == nil || entry.statusAt.IsZero() || now.Sub(entry.statusAt) >= cadence
		needArchive := entry == nil || entry.archiveAt.IsZero() || now.Sub(entry.archiveAt) >= cadence
		cc.mu.Unlock()

		authorize := cc.authorizeFunc(caller, target)
		if needStatus {
			res, rerr := target.CLI.Read(ctx, clirunner.Request{
				ReadID:    "status --compact",
				Target:    target.Workspace,
				Remote:    caller.remote,
				Purpose:   clirunner.PurposeUserRequest,
				Authorize: authorize,
			}, clirunner.Snapshot{})
			if rerr == nil {
				if res.Read.HasData() {
					cc.observePodwayCandidateRead(req.WorkspaceID, wtRef, "status --compact", res.Read.LocalWorkspace(), res.Read.LocalData())
				} else if failure, failed := res.Read.Failure(); failed && failure.Code == "SESSION_NOT_FOUND" {
					cc.markPodwayNoActiveSession(req.WorkspaceID, wtRef, res.Read.LocalWorkspace())
				}
			}
		}
		if needArchive {
			res, rerr := target.CLI.Read(ctx, clirunner.Request{
				ReadID:    "archive list",
				Params:    clirunner.ReadParams{Limit: contracts.PodwayArchiveDefaultLimit},
				Target:    target.Workspace,
				Remote:    caller.remote,
				Purpose:   clirunner.PurposeUserRequest,
				Authorize: authorize,
			}, clirunner.Snapshot{})
			if rerr == nil && res.Read.HasData() {
				cc.observePodwayCandidateRead(req.WorkspaceID, wtRef, "archive list", res.Read.LocalWorkspace(), res.Read.LocalData())
			}
		}

		cc.mu.Lock()
		entry = cc.podwayCandidates[wtRef]
		if entry != nil && entry.uuid != "" {
			if entry.active != nil {
				out = append(out, *entry.active)
			}
			out = append(out, entry.archived...)
		}
		cc.mu.Unlock()
	}
	return out, nil
}

func (p podwayHostFetcher) ContextShow(ctx context.Context, req correlation.SelectionRequest, cand correlation.PodwayCandidate) (correlation.Record, error) {
	cc := p.cc
	caller, ok := callerFromContext(ctx)
	if !ok || req.WorkspaceID == "" || cand.WorktreeRef == "" {
		return correlation.Record{}, errors.New("missing Podway worktree scope")
	}
	target, err := cc.registry.resolveWorktree(ctx, domain.ToolPodway, req.WorkspaceID, cand.WorktreeRef, caller.remote)
	if err != nil || target.CLI == nil || !target.CLI.SupportsRead(contracts.PodwayContextShowID) {
		return correlation.Record{}, serviceclient.ErrUnavailable
	}
	params := clirunner.ReadParams{SessionID: cand.SessionID, Archived: cand.Archived}
	out, err := target.CLI.Read(ctx, clirunner.Request{
		ReadID:    contracts.PodwayContextShowID,
		Params:    params,
		Target:    target.Workspace,
		Remote:    caller.remote,
		Purpose:   clirunner.PurposeUserRequest,
		Authorize: cc.authorizeFunc(caller, target),
	}, clirunner.Snapshot{})
	if err != nil || !out.Read.HasData() {
		if err != nil {
			return correlation.Record{}, err
		}
		return correlation.Record{}, serviceclient.ErrUnavailable
	}
	repoRef := req.RepoRef
	if repoRef == "" {
		repoRef = cc.cachedRepoRef(req.WorkspaceID)
	}
	rec, ok := cc.extractPodwayContextRecord(req.WorkspaceID, repoRef, cand.WorktreeRef, out.Read.LocalWorkspace(), out.Read.LocalData())
	if !ok {
		return correlation.Record{}, contracts.ErrIncompatible
	}
	if rec.Title == "" && cand.Title != "" {
		rec.Title = safeCorrelationTitle(cand.Title)
	}
	return rec, nil
}

func (cc *cockpitCorrelation) markPodwayNoActiveSession(workspaceID string, wtRef anchors.Ref, workspaceJSON json.RawMessage) {
	if wtRef == "" {
		return
	}
	uuid := parsePodwayWorkspaceUUID(workspaceJSON)
	if uuid != "" {
		cc.coord.ObservePodwayWorktreeUUID(wtRef, uuid)
	}
	cc.mu.Lock()
	defer cc.mu.Unlock()
	entry := cc.podwayCandidates[wtRef]
	if entry == nil {
		entry = &podwayWorktreeCache{workspaceID: workspaceID}
		cc.podwayCandidates[wtRef] = entry
	}
	if uuid != "" {
		if entry.uuid != "" && entry.uuid != uuid {
			entry.archived = nil
		}
		entry.uuid = uuid
	}
	entry.active = nil
	entry.statusAt = cc.now()
}

// observePodwayCandidateRead updates ONLY the host candidate cache and detects
// workspace.uuid resets — it NEVER calls Graph.Upsert on Podway sessions.
func (cc *cockpitCorrelation) observePodwayCandidateRead(workspaceID string, wtRef anchors.Ref, op string, workspaceJSON, nativeData json.RawMessage) {
	if wtRef == "" || len(nativeData) == 0 {
		return
	}
	uuid := parsePodwayWorkspaceUUID(workspaceJSON)
	var doc map[string]any
	if err := json.Unmarshal(nativeData, &doc); err != nil {
		return
	}
	if uuid == "" {
		uuid, _ = doc["workspace"].(string)
	}
	if uuid == "" {
		return
	}
	cc.coord.ObservePodwayWorktreeUUID(wtRef, uuid)

	cc.mu.Lock()
	defer cc.mu.Unlock()
	entry := cc.podwayCandidates[wtRef]
	if entry == nil {
		entry = &podwayWorktreeCache{workspaceID: workspaceID}
		cc.podwayCandidates[wtRef] = entry
	}
	if entry.uuid != "" && entry.uuid != uuid {
		entry.active = nil
		entry.archived = nil
	}
	entry.uuid = uuid
	if workspaceID != "" {
		entry.workspaceID = workspaceID
	}
	now := cc.now()
	switch op {
	case "status --compact", contracts.PodwayObserveID:
		entry.statusAt = now
		cursor, _ := doc["cursor"].(map[string]any)
		sessID, _ := cursor["session"].(string)
		title, _ := doc["title"].(string)
		if sessID != "" {
			entry.active = &correlation.PodwayCandidate{
				WorktreeRef:   wtRef,
				WorkspaceUUID: uuid,
				SessionID:     sessID,
				Archived:      false,
				Title:         safeCorrelationTitle(title),
			}
		} else {
			entry.active = nil
		}
	case "archive list":
		entry.archiveAt = now
		rows, _ := doc["sessions"].([]any)
		type archivedItem struct {
			cand       correlation.PodwayCandidate
			archivedAt int64
			slot       int64
		}
		items := make([]archivedItem, 0, len(rows))
		for _, item := range rows {
			row, ok := item.(map[string]any)
			if !ok {
				continue
			}
			sessID, _ := row["session_id"].(string)
			if sessID == "" {
				continue
			}
			title, _ := row["task_title"].(string)
			items = append(items, archivedItem{
				cand: correlation.PodwayCandidate{
					WorktreeRef:   wtRef,
					WorkspaceUUID: uuid,
					SessionID:     sessID,
					Archived:      true,
					Title:         safeCorrelationTitle(title),
				},
				archivedAt: jsonInt64(row["archived_at_ms"]),
				slot:       jsonInt64(row["archive_slot"]),
			})
		}
		slices.SortStableFunc(items, func(a, b archivedItem) int {
			if a.archivedAt != b.archivedAt {
				if a.archivedAt > b.archivedAt {
					return -1
				}
				return 1
			}
			if a.slot != b.slot {
				if a.slot > b.slot {
					return -1
				}
				return 1
			}
			return 0
		})
		entry.archived = make([]correlation.PodwayCandidate, len(items))
		for i, it := range items {
			entry.archived[i] = it.cand
		}
	}
}

// --- Record Extractors ---

func (cc *cockpitCorrelation) extractDolgoraeRecords(workspaceID string, repoRef anchors.Ref, summaries []engine.Summary) []correlation.Record {
	if workspaceID == "" {
		return nil
	}
	if repoRef == "" {
		repoRef = cc.cachedRepoRef(workspaceID)
	}
	now := cc.now().UTC()
	out := make([]correlation.Record, 0, len(summaries))
	for _, s := range summaries {
		if s.ID == "" {
			continue
		}
		wsID := s.WorkspaceID
		if wsID == "" {
			wsID = workspaceID
		}
		if wsID == "" || wsID != workspaceID {
			continue
		}
		rRef := repoRef
		if rRef == "" {
			rRef = firstValidRepoRef(s.ContextRefs)
		}
		out = append(out, correlation.Record{
			Tool:        domain.ToolDolgorae,
			Kind:        "session",
			Scope:       correlation.ScopeKey{Kind: correlation.ScopeDolgoraeInstance, ID: "default"},
			RecordID:    s.ID,
			SelfRef:     parseOptionalRef("aq:dolgorae:session:" + s.ID),
			WorkspaceID: wsID,
			RepoRef:     rRef,
			WorktreeRef: firstValidWorktreeRef(s.ContextRefs),
			Title:       safeCorrelationTitle(s.Name),
			ContextRefs: parseCoreRefs(s.ContextRefs),
			ObservedAt:  now,
		})
	}
	return out
}

func (cc *cockpitCorrelation) extractPodwayContextRecord(workspaceID string, repoRef, wtRef anchors.Ref, workspaceJSON, nativeData json.RawMessage) (correlation.Record, bool) {
	var doc struct {
		Schema          string   `json:"schema"`
		Workspace       string   `json:"workspace"`
		Session         string   `json:"session"`
		SessionLocation string   `json:"session_location"`
		SessionRef      string   `json:"session_ref"`
		ContextRefs     []string `json:"context_refs"`
	}
	if err := json.Unmarshal(nativeData, &doc); err != nil {
		return correlation.Record{}, false
	}
	if doc.Schema != contracts.PodwaySessionContextV1 || doc.Workspace == "" || doc.Session == "" {
		return correlation.Record{}, false
	}
	if wsUUID := parsePodwayWorkspaceUUID(workspaceJSON); wsUUID != "" && wsUUID != doc.Workspace {
		return correlation.Record{}, false
	}
	selfRef := parseOptionalRef(doc.SessionRef)
	if selfRef == "" {
		selfRef = parseOptionalRef("aq:podway:session:" + doc.Session)
	}
	return correlation.Record{
		Tool:        domain.ToolPodway,
		Kind:        "podway_session",
		Scope:       correlation.ScopeKey{Kind: correlation.ScopePodwayWorkspace, ID: doc.Workspace},
		RecordID:    doc.Session,
		SelfRef:     selfRef,
		WorkspaceID: workspaceID,
		RepoRef:     repoRef,
		WorktreeRef: wtRef,
		ContextRefs: parseCoreRefs(doc.ContextRefs),
		ObservedAt:  cc.now().UTC(),
	}, true
}

func (cc *cockpitCorrelation) extractHaeryongRecords(scopeID, op string, nativeData json.RawMessage) []correlation.Record {
	if scopeID == "" {
		return nil
	}
	var doc map[string]any
	if err := json.Unmarshal(nativeData, &doc); err != nil {
		return nil
	}
	scope := correlation.ScopeKey{Kind: correlation.ScopeHaeryongProfile, ID: scopeID}
	now := cc.now().UTC()
	var records []correlation.Record
	addDoc := func(row map[string]any) {
		id, _ := row["document_id"].(string)
		if id == "" {
			return
		}
		title, _ := row["title"].(string)
		records = append(records, correlation.Record{
			Tool:        domain.ToolHaeryong,
			Kind:        "document",
			Scope:       scope,
			RecordID:    id,
			SelfRef:     parseOptionalRef("aq:haeryong:document:" + id),
			Title:       safeCorrelationTitle(title),
			ContextRefs: parseCoreRefsAny(row["context_refs"]),
			ObservedAt:  now,
		})
	}
	addVer := func(row map[string]any) {
		id, _ := row["version_id"].(string)
		if id == "" {
			return
		}
		title, _ := row["title_snapshot"].(string)
		records = append(records, correlation.Record{
			Tool:        domain.ToolHaeryong,
			Kind:        "version",
			Scope:       scope,
			RecordID:    id,
			SelfRef:     parseOptionalRef("aq:haeryong:version:" + id),
			Title:       safeCorrelationTitle(title),
			ContextRefs: parseCoreRefsAny(row["context_refs"]),
			ObservedAt:  now,
		})
	}
	addJob := func(row map[string]any) {
		id, _ := row["job_id"].(string)
		if id == "" {
			return
		}
		kind, _ := row["kind"].(string)
		state, _ := row["state"].(string)
		records = append(records, correlation.Record{
			Tool:        domain.ToolHaeryong,
			Kind:        "job",
			Scope:       scope,
			RecordID:    id,
			SelfRef:     parseOptionalRef("aq:haeryong:job:" + id),
			Title:       safeCorrelationTitle(strings.TrimSpace(kind + " " + state)),
			ContextRefs: parseCoreRefsAny(row["context_refs"]),
			ObservedAt:  now,
		})
	}
	addDraft := func(row map[string]any) {
		id, _ := row["draft_id"].(string)
		if id == "" {
			return
		}
		title, _ := row["title"].(string)
		var joins []anchors.Ref
		if jobID, _ := row["job_id"].(string); jobID != "" {
			if ref := parseOptionalRef("aq:haeryong:job:" + jobID); ref != "" {
				joins = append(joins, ref)
			}
		}
		if verID, _ := row["published_version_id"].(string); verID != "" {
			if ref := parseOptionalRef("aq:haeryong:version:" + verID); ref != "" {
				joins = append(joins, ref)
			}
		}
		// Draft read DTOs expose zero context_refs; Drafts join solely via
		// Go-core JoinRefs (originating job or published version) and resolve target-only.
		records = append(records, correlation.Record{
			Tool:       domain.ToolHaeryong,
			Kind:       "draft",
			Scope:      scope,
			RecordID:   id,
			SelfRef:    parseOptionalRef("aq:haeryong:draft:" + id),
			Title:      safeCorrelationTitle(title),
			JoinRefs:   joins,
			TargetOnly: true,
			ObservedAt: now,
		})
	}
	switch op {
	case "library-documents":
		forEachObject(doc["items"], addDoc)
	case "library-document":
		addDoc(doc)
	case "library-versions":
		forEachObject(doc["items"], addVer)
	case "library-version":
		addVer(doc)
	case "get-jobs":
		if _, has := doc["items"]; has {
			forEachObject(doc["items"], addJob)
		} else {
			forEachObject(doc["jobs"], addJob)
		}
	case "get-jobs-id":
		addJob(doc)
	case "get-drafts":
		forEachObject(doc["items"], addDraft)
	case "get-drafts-id":
		addDraft(doc)
	}
	return records
}

func (cc *cockpitCorrelation) extractHaepariRecords(scopeID, op string, nativeData json.RawMessage) []correlation.Record {
	if scopeID == "" {
		return nil
	}
	var doc map[string]any
	if err := json.Unmarshal(nativeData, &doc); err != nil {
		return nil
	}
	scope := correlation.ScopeKey{Kind: correlation.ScopeHaepariInstall, ID: scopeID}
	now := cc.now().UTC()
	var records []correlation.Record
	addJob := func(row map[string]any) {
		receipt, _ := row["receipt"].(map[string]any)
		jobID, _ := receipt["job_id"].(string)
		if jobID == "" {
			return
		}
		title, _ := row["suite"].(string)
		if title == "" {
			title, _ = receipt["resource_id"].(string)
		}
		records = append(records, correlation.Record{
			Tool:        domain.ToolHaepari,
			Kind:        "job",
			Scope:       scope,
			RecordID:    jobID,
			SelfRef:     parseOptionalRef("aq:haepari:job:" + jobID),
			Title:       safeCorrelationTitle(title),
			ContextRefs: parseCoreRefsAny(row["context_refs"]),
			ObservedAt:  now,
		})
	}
	addLock := func(row map[string]any) {
		lockID, _ := row["lock_id"].(string)
		if lockID == "" {
			return
		}
		// Keep request_id strictly inside Go-core JoinRefs (never RecordID or Kind).
		var joins []anchors.Ref
		if reqID, _ := row["request_id"].(string); reqID != "" {
			if ref, err := anchors.ParseRef("aq:haepari:lock-request:" + reqID); err == nil {
				joins = append(joins, ref)
			}
		}
		holder, _ := row["holder"].(string)
		records = append(records, correlation.Record{
			Tool:        domain.ToolHaepari,
			Kind:        "lock",
			Scope:       scope,
			RecordID:    lockID,
			Title:       safeCorrelationTitle(holder),
			ContextRefs: parseCoreRefsAny(row["context_refs"]),
			JoinRefs:    joins,
			ObservedAt:  now,
		})
	}
	switch op {
	case "jobs.list":
		forEachObject(doc["jobs"], addJob)
	case "inspect":
		addJob(doc)
	case "locks.list":
		forEachObject(doc["requests"], addLock)
	}
	return records
}

func (cc *cockpitCorrelation) extractMulgaeRecords(workspaceID string, repoRef anchors.Ref, op string, nativeData json.RawMessage) []correlation.Record {
	if repoRef == "" {
		return nil
	}
	var doc map[string]any
	if err := json.Unmarshal(nativeData, &doc); err != nil {
		return nil
	}
	scope := correlation.ScopeKey{Kind: correlation.ScopeMulgaeProject, ID: string(repoRef)}
	now := cc.now().UTC()
	var records []correlation.Record
	addRun := func(row map[string]any) {
		runID, _ := row["run_id"].(string)
		if runID == "" {
			return
		}
		title, _ := row["scope"].(string)
		if title == "" {
			title, _ = row["run_state"].(string)
		}
		records = append(records, correlation.Record{
			Tool:        domain.ToolMulgae,
			Kind:        "run",
			Scope:       scope,
			RecordID:    runID,
			SelfRef:     parseOptionalRef("aq:mulgae:run:" + runID),
			WorkspaceID: workspaceID,
			RepoRef:     repoRef,
			Title:       safeCorrelationTitle(title),
			ContextRefs: parseCoreRefsAny(row["context_refs"]),
			ObservedAt:  now,
		})
	}
	switch op {
	case "runs list":
		forEachObject(doc["runs"], addRun)
	case "status", "inspect":
		addRun(doc)
	}
	return records
}

func (cc *cockpitCorrelation) extractGaoriRecords(workspaceID string, repoRef, wtRef anchors.Ref, op string, nativeData json.RawMessage) []correlation.Record {
	if wtRef == "" {
		return nil
	}
	var doc map[string]any
	if err := json.Unmarshal(nativeData, &doc); err != nil {
		return nil
	}
	scope := correlation.ScopeKey{Kind: correlation.ScopeGaoriWorktree, ID: string(wtRef)}
	now := cc.now().UTC()
	var records []correlation.Record
	addRun := func(row map[string]any) {
		nativeID, _ := row["native_id"].(string)
		if nativeID == "" {
			return
		}
		// Under R1-27/R4-18, >187B scoped.<run-id>.<command-id> emits no SelfRef
		// while remaining indexed by RecordID with caller ContextRefs intact.
		selfRef := parseOptionalRef("aq:gaori:run:" + nativeID)
		title, _ := row["command_id"].(string)
		records = append(records, correlation.Record{
			Tool:        domain.ToolGaori,
			Kind:        correlationKindRun,
			Scope:       scope,
			RecordID:    nativeID,
			SelfRef:     selfRef,
			WorkspaceID: workspaceID,
			RepoRef:     repoRef,
			WorktreeRef: wtRef,
			Title:       safeCorrelationTitle(title),
			ContextRefs: parseCoreRefsAny(row["context_refs"]),
			ObservedAt:  now,
		})
	}
	switch op {
	case "runs list":
		forEachObject(doc["runs"], addRun)
	case "runs show":
		addRun(doc)
	}
	return records
}

func (cc *cockpitCorrelation) extractSorageRecords(scopeID, op string, nativeData json.RawMessage) []correlation.Record {
	if scopeID == "" {
		return nil
	}
	var doc map[string]any
	if err := json.Unmarshal(nativeData, &doc); err != nil {
		return nil
	}
	scope := correlation.ScopeKey{Kind: correlation.ScopeSorageHome, ID: scopeID}
	now := cc.now().UTC()
	var records []correlation.Record
	addHandoff := func(row map[string]any) {
		id, _ := row["id"].(string)
		if id == "" {
			return
		}
		title, _ := row["title"].(string)
		records = append(records, correlation.Record{
			Tool:        domain.ToolSorage,
			Kind:        "handoff",
			Scope:       scope,
			RecordID:    id,
			SelfRef:     parseOptionalRef("aq:sorage:handoff:" + id),
			Title:       safeCorrelationTitle(title),
			ContextRefs: parseCoreRefsAny(row["context_refs"]),
			ObservedAt:  now,
		})
	}
	addMemo := func(row map[string]any) {
		id, _ := row["id"].(string)
		if id == "" {
			return
		}
		title, _ := row["title"].(string)
		records = append(records, correlation.Record{
			Tool:        domain.ToolSorage,
			Kind:        "memo",
			Scope:       scope,
			RecordID:    id,
			SelfRef:     parseOptionalRef("aq:sorage:memo:" + id),
			Title:       safeCorrelationTitle(title),
			ContextRefs: parseCoreRefsAny(row["context_refs"]),
			ObservedAt:  now,
		})
	}
	addChannel := func(row map[string]any) {
		id, _ := row["id"].(string)
		if id == "" {
			return
		}
		title, _ := row["title"].(string)
		if title == "" {
			title, _ = row["name"].(string)
		}
		// Channels carry zero persistent context_refs and resolve target-only.
		records = append(records, correlation.Record{
			Tool:       domain.ToolSorage,
			Kind:       "channel",
			Scope:      scope,
			RecordID:   id,
			SelfRef:    parseOptionalRef("aq:sorage:channel:" + id),
			Title:      safeCorrelationTitle(title),
			TargetOnly: true,
			ObservedAt: now,
		})
	}
	switch op {
	case "handoff.list":
		forEachObject(doc["handoffs"], addHandoff)
	case "handoff.get":
		addHandoff(doc)
	case "memo.list":
		forEachObject(doc["items"], addMemo)
	case "memo.get":
		addMemo(doc)
	case "channel.list":
		forEachObject(doc["items"], addChannel)
	case "channel.get":
		if ch, ok := doc["channel"].(map[string]any); ok {
			addChannel(ch)
		} else {
			addChannel(doc)
		}
	}
	return records
}

func (cc *cockpitCorrelation) extractSanhoLogRecords(workspaceID string, repoRef, wtRef anchors.Ref, nativeData json.RawMessage) []correlation.Record {
	if wtRef == "" {
		return nil
	}
	var doc map[string]any
	if err := json.Unmarshal(nativeData, &doc); err != nil {
		return nil
	}
	scope := correlation.ScopeKey{Kind: correlation.ScopeSanhoWorktree, ID: string(wtRef)}
	now := cc.now().UTC()
	var records []correlation.Record
	forEachObject(doc["entries"], func(row map[string]any) {
		commit, _ := row["commit"].(string)
		source, _ := row["source"].(map[string]any)
		appCommit, _ := source["application_commit"].(string)
		if commit == "" || appCommit == "" {
			return
		}
		joinRef := parseOptionalRef("aq:git:commit:" + appCommit)
		if joinRef == "" {
			return
		}
		subject, _ := row["subject"].(string)
		records = append(records, correlation.Record{
			Tool:        domain.ToolSanho,
			Kind:        "sanho_log_entry",
			Scope:       scope,
			RecordID:    commit,
			WorkspaceID: workspaceID,
			RepoRef:     repoRef,
			WorktreeRef: wtRef,
			Title:       safeCorrelationTitle(subject),
			JoinRefs:    []anchors.Ref{joinRef},
			ObservedAt:  now,
		})
	})
	return records
}

// --- Helpers ---

func (cc *cockpitCorrelation) authorizeFunc(caller correlationCaller, target router.Target) func(context.Context) bool {
	return func(ctx context.Context) bool {
		if ctx.Err() != nil || caller.access.Current == nil {
			return false
		}
		current, err := caller.access.Current(ctx)
		if err != nil || current.SubjectID != caller.identity.SubjectID || current.PrincipalRef != caller.identity.PrincipalRef {
			return false
		}
		if target.CurrentRegistration != nil && !target.CurrentRegistration() {
			return false
		}
		if target.CurrentWorkspace != nil && !target.CurrentWorkspace(ctx, caller.identity.SubjectID) {
			return false
		}
		return true
	}
}

func (cc *cockpitCorrelation) trustedReadHeaders(caller correlationCaller) http.Header {
	origin := "local"
	if caller.remote {
		origin = "remote"
	}
	h := make(http.Header)
	h.Set("Aquarium-Origin", origin)
	if caller.access.ShellOrigin != "" {
		h.Set("Aquarium-Shell-Origin", caller.access.ShellOrigin)
	}
	h.Set("Aquarium-Principal-Ref", caller.identity.PrincipalRef)
	h.Set("Aquarium-Auth-Strength", "session")
	h.Set("Aquarium-Actor", "user")
	h.Set("Aquarium-Client", "gul/0.2.0")
	h.Set("Aquarium-Actor-Via", "gul")
	h.Set("Aquarium-Passive-Read", "1")
	return h
}

func (cc *cockpitCorrelation) cachedRepoRef(workspaceID string) anchors.Ref {
	if cc == nil || cc.registry == nil || workspaceID == "" {
		return ""
	}
	cc.registry.inventoryMu.Lock()
	for k, inv := range cc.registry.inventories {
		if k.workspace == workspaceID && inv.inventory.Repo != "" {
			repo := inv.inventory.Repo
			cc.registry.inventoryMu.Unlock()
			return repo
		}
	}
	cc.registry.inventoryMu.Unlock()
	if cc.registry.workspaceRefs != nil {
		x := cc.registry.workspaceRefs
		x.mu.Lock()
		for k, entry := range x.cache {
			if k.id == workspaceID && entry.outcome.repo != "" {
				repo := entry.outcome.repo
				x.mu.Unlock()
				return repo
			}
		}
		x.mu.Unlock()
	}
	return ""
}

func (cc *cockpitCorrelation) cachedDefaultWorktreeRef(workspaceID string) anchors.Ref {
	if cc == nil || cc.registry == nil || workspaceID == "" {
		return ""
	}
	cc.registry.inventoryMu.Lock()
	defer cc.registry.inventoryMu.Unlock()
	for k, inv := range cc.registry.inventories {
		if k.workspace == workspaceID && inv.inventory.Worktree != "" {
			return inv.inventory.Worktree
		}
	}
	return ""
}

func (cc *cockpitCorrelation) serviceScopeID(tool domain.ToolID) string {
	if cc == nil || cc.registry == nil {
		return ""
	}
	entry := cc.registry.registered[tool]
	if entry != nil {
		entry.mu.Lock()
		svc := entry.service
		entry.mu.Unlock()
		if svc != nil && svc.InstanceID() != "" {
			return svc.InstanceID()
		}
	}
	return "default"
}

func (cc *cockpitCorrelation) haepariScopeID() string {
	if cc == nil || cc.registry == nil {
		return ""
	}
	if cc.registry.store != nil {
		if rec, err := cc.registry.store.Get(); err == nil {
			if reg, ok := rec.Tools[domain.ToolHaepari]; ok && reg.Pin.InstallationID != "" {
				return reg.Pin.InstallationID
			}
		}
	}
	return cc.serviceScopeID(domain.ToolHaepari)
}

func haeryongClientScopeID(svc *serviceclient.Client) string {
	if svc != nil && svc.InstanceID() != "" {
		return svc.InstanceID()
	}
	return "default"
}

func haepariClientScopeID(reg domain.ToolRegistration, svc *serviceclient.Client) string {
	if reg.Pin.InstallationID != "" {
		return reg.Pin.InstallationID
	}
	if svc != nil && svc.InstanceID() != "" {
		return svc.InstanceID()
	}
	return "default"
}

func sorageClientScopeID(svc *serviceclient.Client) string {
	if svc != nil && svc.InstanceID() != "" {
		return svc.InstanceID()
	}
	return "default"
}

func parsePodwayWorkspaceUUID(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var ws struct {
		UUID string `json:"uuid"`
	}
	if json.Unmarshal(raw, &ws) != nil {
		return ""
	}
	return ws.UUID
}

func parseOptionalRef(raw string) anchors.Ref {
	if raw == "" {
		return ""
	}
	ref, err := anchors.ParseRef(raw)
	if err != nil {
		return ""
	}
	return ref
}

func parseCoreRefs(raw []string) []anchors.Ref {
	if len(raw) == 0 {
		return nil
	}
	out := make([]anchors.Ref, 0, min(len(raw), anchors.MaxRefs))
	for _, s := range raw {
		if len(out) == anchors.MaxRefs {
			break
		}
		if ref, err := anchors.ParseRef(s); err == nil {
			if correlation.IsCoreOnlyHandleRef(ref) || contracts.ValidPublicContextRef(string(ref)) {
				out = append(out, ref)
			}
		}
	}
	return out
}

func parseCoreRefsAny(val any) []anchors.Ref {
	switch items := val.(type) {
	case []string:
		return parseCoreRefs(items)
	case []any:
		raw := make([]string, 0, len(items))
		for _, item := range items {
			if s, ok := item.(string); ok {
				raw = append(raw, s)
			}
		}
		return parseCoreRefs(raw)
	default:
		return nil
	}
}

func firstValidRepoRef(refs []string) anchors.Ref {
	for _, s := range refs {
		if strings.HasPrefix(s, "aq:git:repo:") && contracts.ValidPublicContextRef(s) {
			return anchors.Ref(s)
		}
	}
	return ""
}

func firstValidWorktreeRef(refs []string) anchors.Ref {
	for _, s := range refs {
		if strings.HasPrefix(s, "aq:git:worktree:") && contracts.ValidPublicContextRef(s) {
			return anchors.Ref(s)
		}
	}
	return ""
}

func safeCorrelationTitle(value string) string {
	value = strings.TrimSpace(value)
	if value == "" || contracts.IsPrivateRef(value) {
		return ""
	}
	value = contracts.RedactHostPaths(value)
	if contracts.ContainsAbsolutePath(value) {
		return ""
	}
	if len(value) > 256 {
		value = value[:256]
	}
	return value
}

func forEachObject(value any, fn func(map[string]any)) {
	rows, ok := value.([]any)
	if !ok {
		return
	}
	for _, item := range rows {
		if row, ok := item.(map[string]any); ok {
			fn(row)
		}
	}
}

func jsonInt64(value any) int64 {
	switch v := value.(type) {
	case json.Number:
		n, _ := v.Int64()
		return n
	case float64:
		return int64(v)
	case int64:
		return v
	}
	return 0
}
