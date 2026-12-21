package correlation_test

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/rootkernel/gul/internal/cockpit/anchors"
	"github.com/rootkernel/gul/internal/cockpit/correlation"
	"github.com/rootkernel/gul/internal/domain"
)

func TestCoordinatorPreReadThreeAxisEpochFencing(t *testing.T) {
	g := correlation.NewGraph(correlation.GraphOptions{})
	c := correlation.NewCoordinator(g, correlation.CoordinatorOptions{})

	repoRef := anchors.Ref("aq:git:repo:" + strings.Repeat("a", 64))
	wtRef := anchors.Ref("aq:git:worktree:" + strings.Repeat("b", 64))

	// 1. Stale ToolEpoch is dropped by UpsertPassive.
	fence1 := c.BeginRead(domain.ToolGaori, "ws-1")
	c.ClearTool(domain.ToolGaori)
	if ok := c.UpsertPassive(fence1, []correlation.Record{{
		Tool:        domain.ToolGaori,
		Kind:        "run",
		Scope:       correlation.ScopeKey{Kind: correlation.ScopeGaoriWorktree, ID: string(wtRef)},
		RecordID:    "run-stale-tool",
		WorkspaceID: "ws-1",
		RepoRef:     repoRef,
		WorktreeRef: wtRef,
		ContextRefs: []anchors.Ref{repoRef},
	}}); ok {
		t.Fatal("UpsertPassive committed record despite stale ToolEpoch")
	}
	if len(g.LinksForRef(repoRef, correlation.ScopeKey{}).Links) != 0 {
		t.Fatal("stale ToolEpoch record resurrected in Graph")
	}

	// 2. Stale WorkspaceEpoch is dropped by UpsertPassive.
	fence2 := c.BeginRead(domain.ToolGaori, "ws-1")
	c.ClearWorkspace("ws-1")
	if ok := c.UpsertPassive(fence2, []correlation.Record{{
		Tool:        domain.ToolGaori,
		Kind:        "run",
		Scope:       correlation.ScopeKey{Kind: correlation.ScopeGaoriWorktree, ID: string(wtRef)},
		RecordID:    "run-stale-ws",
		WorkspaceID: "ws-1",
		RepoRef:     repoRef,
		WorktreeRef: wtRef,
		ContextRefs: []anchors.Ref{repoRef},
	}}); ok {
		t.Fatal("UpsertPassive committed record despite stale WorkspaceEpoch")
	}

	// 3. Stale PodwayWorkspaceEpoch is dropped by UpsertPassive.
	c.ObservePodwayWorktreeUUID(wtRef, "uuid-1")
	fence3 := c.BeginRead(domain.ToolPodway, "ws-1")
	// Reset worktree UUID -> bumps PodwayWorkspaceEpoch for uuid-1.
	c.ObservePodwayWorktreeUUID(wtRef, "uuid-2")
	if ok := c.UpsertPassive(fence3, []correlation.Record{{
		Tool:        domain.ToolPodway,
		Kind:        "session",
		Scope:       correlation.ScopeKey{Kind: correlation.ScopePodwayWorkspace, ID: "uuid-1"},
		RecordID:    "sess-stale-uuid",
		WorkspaceID: "ws-1",
		RepoRef:     repoRef,
		WorktreeRef: wtRef,
		ContextRefs: []anchors.Ref{repoRef},
	}}); ok {
		t.Fatal("UpsertPassive committed record despite stale PodwayWorkspaceEpoch")
	}

	// 4. Current 3-axis fence commits cleanly.
	fenceOK := c.BeginRead(domain.ToolPodway, "ws-1")
	if ok := c.UpsertPassive(fenceOK, []correlation.Record{{
		Tool:        domain.ToolPodway,
		Kind:        "session",
		Scope:       correlation.ScopeKey{Kind: correlation.ScopePodwayWorkspace, ID: "uuid-2"},
		RecordID:    "sess-fresh",
		WorkspaceID: "ws-1",
		RepoRef:     repoRef,
		WorktreeRef: wtRef,
		ContextRefs: []anchors.Ref{repoRef},
	}}); !ok {
		t.Fatal("UpsertPassive rejected fresh 3-axis fence")
	}
	if got := len(g.LinksForRef(repoRef, correlation.ScopeKey{}).Links); got != 1 {
		t.Fatalf("expected 1 link after fresh UpsertPassive, got %d", got)
	}
}

type fakePodwayFetcher struct {
	cands   []correlation.PodwayCandidate
	fetches atomic.Int32
	repoRef anchors.Ref
}

func (f *fakePodwayFetcher) Candidates(_ context.Context, _ correlation.SelectionRequest) ([]correlation.PodwayCandidate, error) {
	return f.cands, nil
}

func (f *fakePodwayFetcher) ContextShow(_ context.Context, req correlation.SelectionRequest, cand correlation.PodwayCandidate) (correlation.Record, error) {
	f.fetches.Add(1)
	return correlation.Record{
		Tool:        domain.ToolPodway,
		Kind:        "session",
		Scope:       correlation.ScopeKey{Kind: correlation.ScopePodwayWorkspace, ID: cand.WorkspaceUUID},
		RecordID:    cand.SessionID,
		SelfRef:     anchors.Ref("aq:podway:session:" + cand.SessionID),
		WorkspaceID: req.WorkspaceID,
		RepoRef:     f.repoRef,
		WorktreeRef: cand.WorktreeRef,
		ContextRefs: []anchors.Ref{f.repoRef},
	}, nil
}

func TestCoordinatorClearToolGraphPreservesPodwayCacheWhileClearWorkspaceEvicts(t *testing.T) {
	g := correlation.NewGraph(correlation.GraphOptions{})
	c := correlation.NewCoordinator(g, correlation.CoordinatorOptions{})

	repoRef := anchors.Ref("aq:git:repo:" + strings.Repeat("c", 64))
	wt1 := anchors.Ref("aq:git:worktree:" + strings.Repeat("d", 64))
	wt2 := anchors.Ref("aq:git:worktree:" + strings.Repeat("e", 64))
	sess1 := "11111111-1111-4111-8111-111111111111"
	sess2 := "22222222-2222-4222-8222-222222222222"

	pf := &fakePodwayFetcher{
		repoRef: repoRef,
		cands: []correlation.PodwayCandidate{{
			WorkspaceUUID: "pw-uuid-1",
			SessionID:     sess1,
			WorktreeRef:   wt1,
		}},
	}
	c.RegisterPodway(pf)
	c.ObservePodwayWorktreeUUID(wt1, "pw-uuid-1")

	// Cold resolve populates immutable cache + Graph (1 fetch).
	req1 := correlation.SelectionRequest{TargetRef: repoRef, IsAnchor: true, WorkspaceID: "ws-1", RepoRef: repoRef, WorktreeRef: wt1}
	res, audit := c.ResolveSelection(t.Context(), req1)
	if len(res.Links) != 1 || pf.fetches.Load() != 1 || audit.PodwayUncachedShows != 1 {
		t.Fatalf("cold resolve: links=%d fetches=%d audit=%+v", len(res.Links), pf.fetches.Load(), audit)
	}

	// ClearToolGraph (Watch resync) wipes Graph but keeps immutable (uuid, session) cache -> re-resolve does 0 spawns!
	c.ClearToolGraph(domain.ToolPodway)
	if len(g.LinksForRef(repoRef, correlation.ScopeKey{}).Links) != 0 {
		t.Fatal("ClearToolGraph did not clear Graph")
	}
	res, audit = c.ResolveSelection(t.Context(), req1)
	if len(res.Links) != 1 || pf.fetches.Load() != 1 || audit.PodwayUncachedShows != 0 || audit.PodwayCacheHits != 1 {
		t.Fatalf("post-ClearToolGraph resolve should hit immutable cache (0 spawns): links=%d fetches=%d audit=%+v", len(res.Links), pf.fetches.Load(), audit)
	}

	// Seed a second workspace ws-2 and detach ws-1 -> ws-1 cache/UUID evicted, ws-2 intact!
	c.ObservePodwayWorktreeUUID(wt2, "pw-uuid-2")
	pf.cands = []correlation.PodwayCandidate{{WorkspaceUUID: "pw-uuid-2", SessionID: sess2, WorktreeRef: wt2}}
	req2 := correlation.SelectionRequest{TargetRef: repoRef, IsAnchor: true, WorkspaceID: "ws-2", RepoRef: repoRef, WorktreeRef: wt2}
	_, _ = c.ResolveSelection(t.Context(), req2)
	if pf.fetches.Load() != 2 {
		t.Fatalf("expected 2 fetches after ws-2 cold resolve, got %d", pf.fetches.Load())
	}

	c.ClearWorkspace("ws-1")
	if got := c.PodwayUUIDForWorktree(wt1); got != "" {
		t.Fatalf("ClearWorkspace left stale podwayWorktreeUUID for wt1: %q", got)
	}
	if got := c.PodwayUUIDForWorktree(wt2); got != "pw-uuid-2" {
		t.Fatalf("ClearWorkspace cleared unrelated ws-2 worktree UUID: %q", got)
	}
	// Re-resolving ws-1 MUST re-fetch (cache evicted by ClearWorkspace).
	pf.cands = []correlation.PodwayCandidate{{WorkspaceUUID: "pw-uuid-1", SessionID: sess1, WorktreeRef: wt1}}
	_, audit = c.ResolveSelection(t.Context(), req1)
	if pf.fetches.Load() != 3 || audit.PodwayUncachedShows != 1 {
		t.Fatalf("expected ws-1 re-fetch after ClearWorkspace, fetches=%d audit=%+v", pf.fetches.Load(), audit)
	}
}

func TestCoordinatorZeroReadAuditOnSkippedAndUnavailable(t *testing.T) {
	g := correlation.NewGraph(correlation.GraphOptions{})
	c := correlation.NewCoordinator(g, correlation.CoordinatorOptions{})

	c.RegisterTool(domain.ToolGaori, func(context.Context, correlation.SelectionRequest) (correlation.ToolReadOutcome, error) {
		return correlation.ToolReadOutcome{Skipped: true}, nil
	})
	c.RegisterTool(domain.ToolHaeryong, func(context.Context, correlation.SelectionRequest) (correlation.ToolReadOutcome, error) {
		return correlation.ToolReadOutcome{Unavailable: true}, nil
	})
	c.RegisterTool(domain.ToolHaepari, func(context.Context, correlation.SelectionRequest) (correlation.ToolReadOutcome, error) {
		return correlation.ToolReadOutcome{CacheHit: true}, nil
	})
	c.RegisterTool(domain.ToolSorage, func(context.Context, correlation.SelectionRequest) (correlation.ToolReadOutcome, error) {
		return correlation.ToolReadOutcome{}, nil // 1 real read
	})

	repoRef := anchors.Ref("aq:git:repo:" + strings.Repeat("f", 64))
	_, audit := c.ResolveSelection(t.Context(), correlation.SelectionRequest{TargetRef: repoRef, IsAnchor: true})
	if audit.ToolReads[domain.ToolGaori] != 0 {
		t.Fatalf("Skipped Gaori incremented ToolReads: %d", audit.ToolReads[domain.ToolGaori])
	}
	if audit.ToolReads[domain.ToolHaeryong] != 0 {
		t.Fatalf("Unavailable Haeryong incremented ToolReads: %d", audit.ToolReads[domain.ToolHaeryong])
	}
	if audit.ToolReads[domain.ToolHaepari] != 0 {
		t.Fatalf("CacheHit Haepari incremented ToolReads: %d", audit.ToolReads[domain.ToolHaepari])
	}
	if audit.ToolCacheHits[domain.ToolHaepari] != 1 {
		t.Fatalf("CacheHit Haepari expected ToolCacheHits=1, got %d", audit.ToolCacheHits[domain.ToolHaepari])
	}
	if audit.ToolReads[domain.ToolSorage] != 1 {
		t.Fatalf("Actual Sorage read expected ToolReads=1, got %d", audit.ToolReads[domain.ToolSorage])
	}
}

func TestCoordinatorDirectClearPodwayWorkspaceFencingAndInvalidPodwayNonCaching(t *testing.T) {
	g := correlation.NewGraph(correlation.GraphOptions{})
	c := correlation.NewCoordinator(g, correlation.CoordinatorOptions{})

	repoRef := anchors.Ref("aq:git:repo:" + strings.Repeat("a", 64))
	wtRef := anchors.Ref("aq:git:worktree:" + strings.Repeat("b", 64))
	sessID := "11111111-1111-4111-8111-111111111111"

	// 1. B2: Direct ClearPodwayWorkspace (without observing a new UUID yet) must fence
	// in-flight passive context show via PodwayResetEpoch so oldUUID cannot resurrect.
	c.ObservePodwayWorktreeUUID(wtRef, "uuid-1")
	fence := c.BeginRead(domain.ToolPodway, "ws-1")
	c.ClearPodwayWorkspace("uuid-1")
	if got := c.PodwayUUIDForWorktree(wtRef); got != "" {
		t.Fatalf("ClearPodwayWorkspace left worktree UUID: %q", got)
	}
	if committed := c.UpsertPassive(fence, []correlation.Record{{
		Tool:        domain.ToolPodway,
		Kind:        "podway_session",
		Scope:       correlation.ScopeKey{Kind: correlation.ScopePodwayWorkspace, ID: "uuid-1"},
		RecordID:    sessID,
		SelfRef:     anchors.Ref("aq:podway:session:" + sessID),
		WorkspaceID: "ws-1",
		RepoRef:     repoRef,
		WorktreeRef: wtRef,
		ContextRefs: []anchors.Ref{repoRef},
	}}); committed {
		t.Fatal("UpsertPassive resurrected record after direct ClearPodwayWorkspace")
	}
	if got := c.PodwayUUIDForWorktree(wtRef); got != "" {
		t.Fatalf("UpsertPassive resurrected podwayWorktreeUUID after ClearPodwayWorkspace: %q", got)
	}
	if len(g.LinksForRef(repoRef, correlation.ScopeKey{}).Links) != 0 {
		t.Fatal("UpsertPassive resurrected Graph record after ClearPodwayWorkspace")
	}

	// 2. B2: Invalid Podway record (e.g. disallowed Kind or unsafe RecordID) must NOT
	// populate podwayCache or podwayWorktreeUUID.
	freshFence := c.BeginRead(domain.ToolPodway, "ws-1")
	if committed := c.UpsertPassive(freshFence, []correlation.Record{{
		Tool:        domain.ToolPodway,
		Kind:        "lock_request", // disallowed browser kind -> rejected by normalizeRecord
		Scope:       correlation.ScopeKey{Kind: correlation.ScopePodwayWorkspace, ID: "uuid-invalid"},
		RecordID:    sessID,
		WorkspaceID: "ws-1",
		RepoRef:     repoRef,
		WorktreeRef: wtRef,
		ContextRefs: []anchors.Ref{repoRef},
	}}); committed {
		t.Fatal("UpsertPassive committed invalid Podway record")
	}
	if got := c.PodwayUUIDForWorktree(wtRef); got != "" {
		t.Fatalf("invalid Podway record polluted podwayWorktreeUUID: %q", got)
	}
	// Verify podwayCache was not polluted: ResolveSelection must still fetch (not cache-hit).
	pf := &fakePodwayFetcher{
		repoRef: repoRef,
		cands: []correlation.PodwayCandidate{{
			WorkspaceUUID: "uuid-invalid",
			SessionID:     sessID,
			WorktreeRef:   wtRef,
		}},
	}
	c.RegisterPodway(pf)
	_, audit := c.ResolveSelection(t.Context(), correlation.SelectionRequest{
		TargetRef:   repoRef,
		IsAnchor:    true,
		WorkspaceID: "ws-1",
		RepoRef:     repoRef,
		WorktreeRef: wtRef,
	})
	if audit.PodwayCacheHits != 0 || audit.PodwayUncachedShows != 1 {
		t.Fatalf("invalid Podway record polluted podwayCache: audit=%+v", audit)
	}
}

func TestCoordinatorColdPodwaySelectionReturnsOutgoingContextRefs(t *testing.T) {
	g := correlation.NewGraph(correlation.GraphOptions{})
	c := correlation.NewCoordinator(g, correlation.CoordinatorOptions{})

	repoRef := anchors.Ref("aq:git:repo:" + strings.Repeat("a", 64))
	wtRef := anchors.Ref("aq:git:worktree:" + strings.Repeat("b", 64))
	taskRef := anchors.Ref("aq:aquarium:task:E30-T2")
	sessID := "33333333-3333-4333-8333-333333333333"
	sessRef := anchors.Ref("aq:podway:session:" + sessID)

	pf := &coldPodwayOutgoingFetcher{
		repoRef: repoRef,
		taskRef: taskRef,
		cand: correlation.PodwayCandidate{
			WorkspaceUUID: "cold-pw-uuid-1",
			SessionID:     sessID,
			WorktreeRef:   wtRef,
		},
	}
	c.RegisterPodway(pf)

	// Cold selection: SubjectScope is empty (workspace.uuid not yet known).
	links, audit := c.ResolveSelection(t.Context(), correlation.SelectionRequest{
		RecordID:    sessID,
		TargetRef:   sessRef,
		WorkspaceID: "ws-1",
		RepoRef:     repoRef,
		WorktreeRef: wtRef,
		ActiveTool:  domain.ToolPodway,
	})
	if audit.PodwayUncachedShows != 1 {
		t.Fatalf("expected 1 uncached cold Podway show, got audit=%+v", audit)
	}
	foundTask := false
	for _, l := range links.Links {
		if l.Ref == string(taskRef) && l.Direction == correlation.DirectionAnchor {
			foundTask = true
		}
	}
	if !foundTask {
		t.Fatalf("B4: cold Podway selection dropped outgoing context_refs (%s) on first call: %+v", taskRef, links)
	}
}

type coldPodwayOutgoingFetcher struct {
	repoRef anchors.Ref
	taskRef anchors.Ref
	cand    correlation.PodwayCandidate
}

func (f *coldPodwayOutgoingFetcher) Candidates(_ context.Context, _ correlation.SelectionRequest) ([]correlation.PodwayCandidate, error) {
	return []correlation.PodwayCandidate{f.cand}, nil
}

func (f *coldPodwayOutgoingFetcher) ContextShow(_ context.Context, req correlation.SelectionRequest, cand correlation.PodwayCandidate) (correlation.Record, error) {
	return correlation.Record{
		Tool:        domain.ToolPodway,
		Kind:        "podway_session",
		Scope:       correlation.ScopeKey{Kind: correlation.ScopePodwayWorkspace, ID: cand.WorkspaceUUID},
		RecordID:    cand.SessionID,
		SelfRef:     anchors.Ref("aq:podway:session:" + cand.SessionID),
		WorkspaceID: req.WorkspaceID,
		RepoRef:     f.repoRef,
		WorktreeRef: cand.WorktreeRef,
		ContextRefs: []anchors.Ref{f.repoRef, f.taskRef},
	}, nil
}
