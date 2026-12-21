package correlation

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/rootkernel/gul/internal/cockpit/anchors"
	"github.com/rootkernel/gul/internal/domain"
)

type fakePodwayFetcher struct {
	mu             sync.Mutex
	candidatesFn   func(ctx context.Context, req SelectionRequest) ([]PodwayCandidate, error)
	contextShowFn  func(ctx context.Context, req SelectionRequest, cand PodwayCandidate) (Record, error)
	candidateCalls atomic.Int32
	showCalls      atomic.Int32
}

func (f *fakePodwayFetcher) Candidates(ctx context.Context, req SelectionRequest) ([]PodwayCandidate, error) {
	f.candidateCalls.Add(1)
	if f.candidatesFn != nil {
		return f.candidatesFn(ctx, req)
	}
	return nil, nil
}

func (f *fakePodwayFetcher) ContextShow(ctx context.Context, req SelectionRequest, cand PodwayCandidate) (Record, error) {
	f.showCalls.Add(1)
	if f.contextShowFn != nil {
		return f.contextShowFn(ctx, req, cand)
	}
	return Record{}, errors.New("not implemented")
}

func TestCoordinatorSelectionBudgetsAndAnchorClick(t *testing.T) {
	g := NewGraph(GraphOptions{})
	c := NewCoordinator(g, CoordinatorOptions{})

	repoA := anchors.Ref("aq:git:repo:" + strings.Repeat("a", 64))
	wt1 := anchors.Ref("aq:git:worktree:" + strings.Repeat("1", 64))
	wt2 := anchors.Ref("aq:git:worktree:" + strings.Repeat("2", 64))
	sessRef := anchors.Ref("aq:dolgorae:session:sess-01930000-0000-7000-8000-000000000001")
	taskRef := anchors.Ref("aq:aquarium:task:E30-T1")

	g.Upsert(Record{
		Tool: domain.ToolDolgorae, Kind: "session",
		Scope: ScopeKey{Kind: ScopeDolgoraeInstance, ID: "default"}, RecordID: "sess-1",
		SelfRef: sessRef, WorkspaceID: "ws-1", RepoRef: repoA, WorktreeRef: wt1,
		ContextRefs: []anchors.Ref{taskRef},
	})

	// Gaebokchi registration must be ignored.
	var gaebokchiCalls atomic.Int32
	c.RegisterTool(domain.ToolGaebokchi, func(context.Context, SelectionRequest) (ToolReadOutcome, error) {
		gaebokchiCalls.Add(1)
		return ToolReadOutcome{}, nil
	})

	var dolgoraeCalls, haeryongCalls, mulgaeCalls, gaoriCalls atomic.Int32
	var seenWorktrees []anchors.Ref
	c.RegisterTool(domain.ToolDolgorae, func(context.Context, SelectionRequest) (ToolReadOutcome, error) {
		dolgoraeCalls.Add(1)
		return ToolReadOutcome{}, nil
	})
	c.RegisterTool(domain.ToolHaeryong, func(context.Context, SelectionRequest) (ToolReadOutcome, error) {
		haeryongCalls.Add(1)
		return ToolReadOutcome{
			Records: []Record{{
				Tool: domain.ToolHaeryong, Kind: "document",
				Scope: ScopeKey{Kind: ScopeHaeryongProfile, ID: "lib-1"}, RecordID: "doc-1",
				SelfRef:     "aq:haeryong:document:11111111-1111-4111-8111-111111111111",
				ContextRefs: []anchors.Ref{sessRef, taskRef},
			}},
		}, nil
	})
	c.RegisterTool(domain.ToolMulgae, func(context.Context, SelectionRequest) (ToolReadOutcome, error) {
		mulgaeCalls.Add(1)
		return ToolReadOutcome{CadenceSkipped: true}, nil
	})
	c.RegisterTool(domain.ToolGaori, func(_ context.Context, req SelectionRequest) (ToolReadOutcome, error) {
		gaoriCalls.Add(1)
		seenWorktrees = req.WorktreeRefs
		return ToolReadOutcome{CacheHit: true}, nil
	})

	// 6 Podway candidates -> capped at 4 uncached `context show` calls per selection.
	pw := &fakePodwayFetcher{
		candidatesFn: func(context.Context, SelectionRequest) ([]PodwayCandidate, error) {
			out := make([]PodwayCandidate, 6)
			for i := range out {
				out[i] = PodwayCandidate{
					WorktreeRef:   wt1,
					WorkspaceUUID: "pw-uuid-1",
					SessionID:     fmt.Sprintf("pw-s-%d", i),
					Archived:      i > 0,
				}
			}
			return out, nil
		},
		contextShowFn: func(_ context.Context, _ SelectionRequest, cand PodwayCandidate) (Record, error) {
			return Record{
				Tool: domain.ToolPodway, Kind: "podway_session",
				Scope: ScopeKey{Kind: ScopePodwayWorkspace, ID: cand.WorkspaceUUID}, RecordID: cand.SessionID,
				SelfRef:     anchors.Ref("aq:podway:session:00000000-0000-7000-8000-00000000000" + cand.SessionID[len(cand.SessionID)-1:]),
				WorkspaceID: "ws-1", RepoRef: repoA, WorktreeRef: cand.WorktreeRef,
				ContextRefs: []anchors.Ref{sessRef, taskRef},
			}, nil
		},
	}
	c.RegisterPodway(pw)

	// Empty TargetRef must incur 0 reverse lookups.
	_, emptyAudit := c.ResolveSelection(t.Context(), SelectionRequest{
		SubjectScope: ScopeKey{Kind: ScopeDolgoraeInstance, ID: "default"},
		RecordID:     "sess-1",
		TargetRef:    "",
	})
	if len(emptyAudit.ToolReads) != 0 || pw.candidateCalls.Load() != 0 || pw.showCalls.Load() != 0 {
		t.Fatalf("empty TargetRef triggered reverse lookups: %+v", emptyAudit)
	}

	// Selection from active Sessions area: Dolgorae skipped, non-Podway <= 1, Podway <= 4 uncached.
	links, audit := c.ResolveSelection(t.Context(), SelectionRequest{
		SubjectScope: ScopeKey{Kind: ScopeDolgoraeInstance, ID: "default"},
		RecordID:     "sess-1",
		TargetRef:    sessRef,
		WorkspaceID:  "ws-1",
		RepoRef:      repoA,
		WorktreeRef:  wt1,
		WorktreeRefs: []anchors.Ref{"", wt2, wt1}, // empty worktree stripped, wt1 deduped
		ActiveTool:   domain.ToolDolgorae,
	})
	if gaebokchiCalls.Load() != 0 || dolgoraeCalls.Load() != 0 {
		t.Fatalf("unexpected calls: gaebokchi=%d dolgorae=%d", gaebokchiCalls.Load(), dolgoraeCalls.Load())
	}
	if haeryongCalls.Load() != 1 || mulgaeCalls.Load() != 1 || gaoriCalls.Load() != 1 {
		t.Fatalf("non-Podway calls = haeryong:%d mulgae:%d gaori:%d, want 1 each", haeryongCalls.Load(), mulgaeCalls.Load(), gaoriCalls.Load())
	}
	if len(seenWorktrees) != 2 || seenWorktrees[0] != wt1 || seenWorktrees[1] != wt2 {
		t.Fatalf("normalized WorktreeRefs = %v, want [%s %s]", seenWorktrees, wt1, wt2)
	}
	if audit.ToolReads[domain.ToolHaeryong] != 1 || audit.CadenceSkips[domain.ToolMulgae] != 1 || audit.ToolCacheHits[domain.ToolGaori] != 1 {
		t.Fatalf("unexpected tool audit counters: %+v", audit)
	}
	if audit.PodwayUncachedShows != 4 || audit.PodwayCacheHits != 0 || !audit.PodwayBudgetTruncated || !links.Truncated {
		t.Fatalf("unexpected Podway budget audit: %+v links.Truncated=%t", audit, links.Truncated)
	}
	if pw.showCalls.Load() != 4 {
		t.Fatalf("Podway ContextShow calls = %d, want 4", pw.showCalls.Load())
	}

	// Evict Podway records from Graph, then select a §7.2 anchor badge (counts as 1 selection):
	// First 4 sessions hit immutable cache (0 spawns, re-Upserted into Graph); remaining 2 fetch (2 spawns).
	g.ClearTool(domain.ToolPodway)
	anchorLinks, anchorAudit := c.ResolveSelection(t.Context(), SelectionRequest{
		TargetRef:  taskRef,
		RepoRef:    repoA,
		ActiveTool: domain.ToolPodway, // ActiveTool==ToolPodway MUST still allow Podway lookup!
		IsAnchor:   true,
	})
	if anchorAudit.PodwayCacheHits != 4 || anchorAudit.PodwayUncachedShows != 2 || anchorAudit.PodwayBudgetTruncated {
		t.Fatalf("anchor selection Podway audit = %+v, want 4 cache hits + 2 uncached", anchorAudit)
	}
	if pw.showCalls.Load() != 6 {
		t.Fatalf("total Podway ContextShow calls = %d, want 6", pw.showCalls.Load())
	}
	// Cached sessions must have been re-Upserted into Graph so anchorLinks includes all 6 Podway sessions!
	podwayResolved := 0
	for _, l := range anchorLinks.Links {
		if l.Tool == domain.ToolPodway && l.Status == StatusResolved {
			podwayResolved++
		}
	}
	if podwayResolved != 6 {
		t.Fatalf("re-Upserted Podway anchor links = %d, want 6 (%+v)", podwayResolved, anchorLinks.Links)
	}
}

func TestCoordinatorWaiterSafeSingleflightAndErrorsNotCached(t *testing.T) {
	g := NewGraph(GraphOptions{})
	c := NewCoordinator(g, CoordinatorOptions{})

	wt1 := anchors.Ref("aq:git:worktree:" + strings.Repeat("1", 64))
	repoA := anchors.Ref("aq:git:repo:" + strings.Repeat("a", 64))
	pwRef := anchors.Ref("aq:podway:session:11111111-1111-7111-8111-111111111111")

	started := make(chan struct{})
	release := make(chan struct{})
	var failFirst atomic.Bool
	failFirst.Store(true)

	pw := &fakePodwayFetcher{
		candidatesFn: func(context.Context, SelectionRequest) ([]PodwayCandidate, error) {
			return []PodwayCandidate{{WorktreeRef: wt1, WorkspaceUUID: "pw-sf", SessionID: "s1"}}, nil
		},
		contextShowFn: func(ctx context.Context, _ SelectionRequest, cand PodwayCandidate) (Record, error) {
			if failFirst.Swap(false) {
				return Record{}, errors.New("transient failure")
			}
			select {
			case <-started:
			default:
				close(started)
			}
			select {
			case <-release:
			case <-ctx.Done():
				return Record{}, ctx.Err()
			}
			return Record{
				Tool: domain.ToolPodway, Kind: "podway_session",
				Scope: ScopeKey{Kind: ScopePodwayWorkspace, ID: cand.WorkspaceUUID}, RecordID: cand.SessionID,
				SelfRef: pwRef, RepoRef: repoA, WorktreeRef: wt1,
			}, nil
		},
	}
	c.RegisterPodway(pw)

	// First call errors -> must NOT cache error.
	_, audit1 := c.ResolveSelection(t.Context(), SelectionRequest{TargetRef: pwRef, RepoRef: repoA, WorktreeRef: wt1})
	if audit1.PodwayUncachedShows != 1 || audit1.PodwayCacheHits != 0 {
		t.Fatalf("first error audit = %+v", audit1)
	}

	// Launch two concurrent waiters for the same uncached Podway session; cancel waiter 1 only
	// after waiter 2 has deterministically joined the shared singleflight.
	ctx1, cancel1 := context.WithCancel(t.Context())
	defer cancel1()
	var wg sync.WaitGroup
	wg.Add(2)
	var links2 BrowserLinkSet
	go func() {
		defer wg.Done()
		c.ResolveSelection(ctx1, SelectionRequest{TargetRef: pwRef, RepoRef: repoA, WorktreeRef: wt1})
	}()
	<-started
	go func() {
		defer wg.Done()
		links2, _ = c.ResolveSelection(t.Context(), SelectionRequest{TargetRef: pwRef, RepoRef: repoA, WorktreeRef: wt1})
	}()
	key := PodwaySessionKey{WorkspaceUUID: "pw-sf", SessionID: "s1"}
	for {
		c.mu.Lock()
		f := c.podwayFlights[key]
		waiters := 0
		if f != nil {
			waiters = f.waiters
		}
		c.mu.Unlock()
		if waiters == 2 {
			break
		}
		runtime.Gosched()
	}
	// Cancel waiter 1; shared flight must continue for waiter 2!
	cancel1()
	close(release)
	wg.Wait()

	// Total show calls: 1 (failed) + 1 (shared singleflight) = 2.
	if pw.showCalls.Load() != 2 {
		t.Fatalf("showCalls = %d, want 2 (1 error + 1 shared flight)", pw.showCalls.Load())
	}
	if len(links2.Links) != 1 || links2.Links[0].RecordID != "s1" {
		t.Fatalf("waiter 2 did not receive shared flight result: %+v", links2)
	}

	// Next selection must be a cache hit (0 additional spawns).
	_, audit3 := c.ResolveSelection(t.Context(), SelectionRequest{TargetRef: pwRef, RepoRef: repoA, WorktreeRef: wt1})
	if audit3.PodwayCacheHits != 1 || audit3.PodwayUncachedShows != 0 || pw.showCalls.Load() != 2 {
		t.Fatalf("expected cache hit after singleflight: audit=%+v shows=%d", audit3, pw.showCalls.Load())
	}
}

func TestCoordinatorEpochFencingAndWorkspaceUUIDReset(t *testing.T) {
	g := NewGraph(GraphOptions{})
	c := NewCoordinator(g, CoordinatorOptions{})

	wt1 := anchors.Ref("aq:git:worktree:" + strings.Repeat("1", 64))
	repoA := anchors.Ref("aq:git:repo:" + strings.Repeat("a", 64))
	pwRef := anchors.Ref("aq:podway:session:11111111-1111-7111-8111-111111111111")
	docRef := anchors.Ref("aq:haeryong:document:22222222-2222-4222-8222-222222222222")

	inFlight := make(chan struct{})
	finish := make(chan struct{})
	c.RegisterTool(domain.ToolHaeryong, func(context.Context, SelectionRequest) (ToolReadOutcome, error) {
		close(inFlight)
		<-finish
		return ToolReadOutcome{
			Records: []Record{{
				Tool: domain.ToolHaeryong, Kind: "document",
				Scope: ScopeKey{Kind: ScopeHaeryongProfile, ID: "lib-1"}, RecordID: "stale-doc",
				SelfRef: docRef, ContextRefs: []anchors.Ref{pwRef},
			}},
		}, nil
	})

	done := make(chan struct{})
	go func() {
		defer close(done)
		c.ResolveSelection(t.Context(), SelectionRequest{TargetRef: pwRef, RepoRef: repoA})
	}()
	<-inFlight
	// Resync clears Haeryong while fetch is in flight -> stale record must NOT enter Graph.
	c.ClearTool(domain.ToolHaeryong)
	close(finish)
	<-done

	if res := g.LinksForRef(docRef, ScopeKey{}); len(res.Links) != 0 {
		t.Fatalf("stale Haeryong record resurrected after ClearTool: %+v", res.Links)
	}

	// Podway workspace.uuid reset via Candidates must evict old UUID from both Graph and Coordinator cache.
	currentUUID := "uuid-v1"
	pw := &fakePodwayFetcher{
		candidatesFn: func(context.Context, SelectionRequest) ([]PodwayCandidate, error) {
			return []PodwayCandidate{{WorktreeRef: wt1, WorkspaceUUID: currentUUID, SessionID: "s1"}}, nil
		},
		contextShowFn: func(_ context.Context, _ SelectionRequest, cand PodwayCandidate) (Record, error) {
			return Record{
				Tool: domain.ToolPodway, Kind: "podway_session",
				Scope: ScopeKey{Kind: ScopePodwayWorkspace, ID: cand.WorkspaceUUID}, RecordID: cand.SessionID,
				SelfRef: pwRef, RepoRef: repoA, WorktreeRef: wt1,
			}, nil
		},
	}
	c.RegisterPodway(pw)
	c.RegisterTool(domain.ToolHaeryong, nil)

	_, a1 := c.ResolveSelection(t.Context(), SelectionRequest{TargetRef: pwRef, RepoRef: repoA, WorktreeRef: wt1})
	if a1.PodwayUncachedShows != 1 {
		t.Fatalf("initial uuid-v1 fetch audit = %+v", a1)
	}
	currentUUID = "uuid-v2"
	_, a2 := c.ResolveSelection(t.Context(), SelectionRequest{TargetRef: pwRef, RepoRef: repoA, WorktreeRef: wt1})
	if a2.PodwayUncachedShows != 1 || a2.PodwayCacheHits != 0 {
		t.Fatalf("uuid-v2 reset should miss old cache: %+v", a2)
	}
	if old := g.LinksForRecord(ScopeKey{Kind: ScopePodwayWorkspace, ID: "uuid-v1"}, "s1"); old.SubjectRef != "" || len(old.Links) != 0 {
		t.Fatalf("uuid-v1 remained in Graph after reset: %+v", old)
	}
}

func TestCoordinatorSingleflightLastWaiterCancelDetachesImmediately(t *testing.T) {
	g := NewGraph(GraphOptions{})
	c := NewCoordinator(g, CoordinatorOptions{})

	wt1 := anchors.Ref("aq:git:worktree:" + strings.Repeat("1", 64))
	repoA := anchors.Ref("aq:git:repo:" + strings.Repeat("a", 64))
	pwRef := anchors.Ref("aq:podway:session:11111111-1111-7111-8111-111111111111")

	flight1Started := make(chan struct{})
	flight1Hold := make(chan struct{})
	var calls atomic.Int32
	pw := &fakePodwayFetcher{
		candidatesFn: func(context.Context, SelectionRequest) ([]PodwayCandidate, error) {
			return []PodwayCandidate{{WorktreeRef: wt1, WorkspaceUUID: "pw-detach", SessionID: "s1"}}, nil
		},
		contextShowFn: func(ctx context.Context, _ SelectionRequest, cand PodwayCandidate) (Record, error) {
			n := calls.Add(1)
			if n == 1 {
				close(flight1Started)
				// Deliberately linger even after ctx cancel until flight1Hold closes.
				<-flight1Hold
				return Record{}, ctx.Err()
			}
			return Record{
				Tool: domain.ToolPodway, Kind: "podway_session",
				Scope: ScopeKey{Kind: ScopePodwayWorkspace, ID: cand.WorkspaceUUID}, RecordID: cand.SessionID,
				SelfRef: pwRef, RepoRef: repoA, WorktreeRef: wt1, Title: "Fresh flight 2",
			}, nil
		},
	}
	c.RegisterPodway(pw)

	ctx1, cancel1 := context.WithCancel(t.Context())
	done1 := make(chan struct{})
	go func() {
		defer close(done1)
		c.ResolveSelection(ctx1, SelectionRequest{TargetRef: pwRef, RepoRef: repoA, WorktreeRef: wt1})
	}()
	<-flight1Started
	cancel1()
	<-done1

	// Flight 1 is still blocked on flight1Hold, yet a new healthy caller must NOT join it.
	links2, audit2 := c.ResolveSelection(t.Context(), SelectionRequest{TargetRef: pwRef, RepoRef: repoA, WorktreeRef: wt1})
	close(flight1Hold)

	if calls.Load() != 2 {
		t.Fatalf("expected fresh flight 2 after last-waiter detach: calls=%d, want 2", calls.Load())
	}
	if audit2.PodwayUncachedShows != 1 || len(links2.Links) != 1 || links2.Links[0].Title != "Fresh flight 2" {
		t.Fatalf("healthy caller failed after cancelled flight detach: audit=%+v links=%+v", audit2, links2)
	}
}

func TestCoordinatorAtomicEpochFencingBoundaryHooks(t *testing.T) {
	g := NewGraph(GraphOptions{})
	c := NewCoordinator(g, CoordinatorOptions{})

	wt1 := anchors.Ref("aq:git:worktree:" + strings.Repeat("1", 64))
	repoA := anchors.Ref("aq:git:repo:" + strings.Repeat("a", 64))
	pwRef := anchors.Ref("aq:podway:session:11111111-1111-7111-8111-111111111111")
	docRef := anchors.Ref("aq:haeryong:document:22222222-2222-4222-8222-222222222222")

	// 1. Non-Podway tool paused right at the pre-Upsert boundary while ClearTool runs.
	atToolHook := make(chan struct{})
	releaseToolHook := make(chan struct{})
	c.onBeforeToolUpsert = func(tool domain.ToolID) {
		if tool == domain.ToolHaeryong {
			close(atToolHook)
			<-releaseToolHook
		}
	}
	c.RegisterTool(domain.ToolHaeryong, func(context.Context, SelectionRequest) (ToolReadOutcome, error) {
		return ToolReadOutcome{
			Records: []Record{{
				Tool: domain.ToolHaeryong, Kind: "document",
				Scope: ScopeKey{Kind: ScopeHaeryongProfile, ID: "lib-1"}, RecordID: "stale-doc",
				SelfRef: docRef, ContextRefs: []anchors.Ref{pwRef},
			}},
		}, nil
	})
	toolDone := make(chan struct{})
	go func() {
		defer close(toolDone)
		c.ResolveSelection(t.Context(), SelectionRequest{TargetRef: pwRef, RepoRef: repoA})
	}()
	<-atToolHook
	c.ClearTool(domain.ToolHaeryong)
	close(releaseToolHook)
	<-toolDone
	c.onBeforeToolUpsert = nil
	c.RegisterTool(domain.ToolHaeryong, nil)

	if res := g.LinksForRef(docRef, ScopeKey{}); len(res.Links) != 0 {
		t.Fatalf("stale Haeryong record resurrected across ClearTool boundary: %+v", res.Links)
	}

	// 2. Podway flight paused right at the pre-commit boundary while ClearPodwayWorkspace + new UUID upsert run.
	atPodwayHook := make(chan struct{})
	releasePodwayHook := make(chan struct{})
	c.onBeforePodwayCommit = func(key PodwaySessionKey) {
		if key.WorkspaceUUID == "uuid-old" {
			close(atPodwayHook)
			<-releasePodwayHook
		}
	}
	c.RegisterPodway(&fakePodwayFetcher{
		candidatesFn: func(context.Context, SelectionRequest) ([]PodwayCandidate, error) {
			return []PodwayCandidate{{WorktreeRef: wt1, WorkspaceUUID: "uuid-old", SessionID: "s-old"}}, nil
		},
		contextShowFn: func(_ context.Context, _ SelectionRequest, cand PodwayCandidate) (Record, error) {
			return Record{
				Tool: domain.ToolPodway, Kind: "podway_session",
				Scope: ScopeKey{Kind: ScopePodwayWorkspace, ID: cand.WorkspaceUUID}, RecordID: cand.SessionID,
				SelfRef: pwRef, RepoRef: repoA, WorktreeRef: wt1, Title: "Stale old UUID",
			}, nil
		},
	})
	pwDone := make(chan struct{})
	go func() {
		defer close(pwDone)
		c.ResolveSelection(t.Context(), SelectionRequest{TargetRef: pwRef, RepoRef: repoA, WorktreeRef: wt1})
	}()
	<-atPodwayHook
	c.ClearPodwayWorkspace("uuid-old")
	g.Upsert(Record{
		Tool: domain.ToolPodway, Kind: "podway_session",
		Scope: ScopeKey{Kind: ScopePodwayWorkspace, ID: "uuid-new"}, RecordID: "s-new",
		SelfRef: pwRef, RepoRef: repoA, WorktreeRef: wt1, Title: "Fresh new UUID",
	})
	close(releasePodwayHook)
	<-pwDone
	c.onBeforePodwayCommit = nil

	if old := g.LinksForRecord(ScopeKey{Kind: ScopePodwayWorkspace, ID: "uuid-old"}, "s-old"); old.SubjectRef != "" || len(old.Links) != 0 {
		t.Fatalf("stale uuid-old resurrected after ClearPodwayWorkspace: %+v", old)
	}
	if cur := g.LinksForRecord(ScopeKey{Kind: ScopePodwayWorkspace, ID: "uuid-new"}, "s-new"); cur.SubjectRef != string(pwRef) {
		t.Fatalf("new uuid-new was overwritten by stale flight: %+v", cur)
	}
}

func TestCoordinatorAnchorScopeWorktreePrecedenceAndUnavailableReason(t *testing.T) {
	g := NewGraph(GraphOptions{})
	c := NewCoordinator(g, CoordinatorOptions{})

	repoA := anchors.Ref("aq:git:repo:" + strings.Repeat("a", 64))
	wt1 := anchors.Ref("aq:git:worktree:" + strings.Repeat("1", 64))
	wt2 := anchors.Ref("aq:git:worktree:" + strings.Repeat("2", 64))
	gaoriRef := anchors.Ref("aq:gaori:run:20261221T010203-001")
	pwRef := anchors.Ref("aq:podway:session:11111111-1111-7111-8111-111111111111")
	sessRef := anchors.Ref("aq:dolgorae:session:sess-01930000-0000-7000-8000-000000000001")
	sorageRef := anchors.Ref("aq:sorage:handoff:55555555-5555-4555-8555-555555555555")

	g.Upsert(Record{
		Tool: domain.ToolGaori, Kind: "run",
		Scope: ScopeKey{Kind: ScopeGaoriWorktree, ID: string(wt1)}, RecordID: "g-wt1",
		SelfRef: gaoriRef, RepoRef: repoA, WorktreeRef: wt1,
	})
	g.Upsert(Record{
		Tool: domain.ToolGaori, Kind: "run",
		Scope: ScopeKey{Kind: ScopeGaoriWorktree, ID: string(wt2)}, RecordID: "g-wt2",
		SelfRef: gaoriRef, RepoRef: repoA, WorktreeRef: wt2,
	})
	g.Upsert(Record{
		Tool: domain.ToolPodway, Kind: "podway_session",
		Scope: ScopeKey{Kind: ScopePodwayWorkspace, ID: "uuid-wt1"}, RecordID: "pw-1",
		SelfRef: pwRef, RepoRef: repoA, WorktreeRef: wt1,
	})

	// 1. Gaori TargetRef with WorktreeRef=wt1 prefers WorktreeRef over RepoRef.
	gWT1, _ := c.ResolveSelection(t.Context(), SelectionRequest{
		TargetRef: gaoriRef, RepoRef: repoA, WorktreeRef: wt1, IsAnchor: true,
	})
	if len(gWT1.Links) != 1 || gWT1.Links[0].RecordID != "g-wt1" {
		t.Fatalf("ResolveSelection(gaori, wt1) = %+v, want only g-wt1", gWT1.Links)
	}
	// Without WorktreeRef, Gaori TargetRef must stay unresolved (ReasonAmbiguousWorktree).
	gNoWT, _ := c.ResolveSelection(t.Context(), SelectionRequest{
		TargetRef: gaoriRef, RepoRef: repoA, IsAnchor: true,
	})
	if len(gNoWT.Links) != 1 || gNoWT.Links[0].Status != StatusUnresolved || gNoWT.Links[0].Reason != ReasonAmbiguousWorktree {
		t.Fatalf("ResolveSelection(gaori, no wt) = %+v, want ReasonAmbiguousWorktree", gNoWT.Links)
	}

	// 2. Podway TargetRef with unregistered sibling wt2 must NOT bleed wt1's Podway session.
	pWT2, _ := c.ResolveSelection(t.Context(), SelectionRequest{
		TargetRef: pwRef, RepoRef: repoA, WorktreeRef: wt2, IsAnchor: true,
	})
	if len(pWT2.Links) != 1 || pWT2.Links[0].Status != StatusUnresolved || pWT2.Links[0].Reason != ReasonForeignScope {
		t.Fatalf("ResolveSelection(podway, unregistered wt2) = %+v, want ReasonForeignScope", pWT2.Links)
	}

	// 3. ToolReadOutcome{Unavailable: true} maps unresolved outgoing links for that tool to ReasonToolUnavailable.
	g.Upsert(Record{
		Tool: domain.ToolDolgorae, Kind: "session",
		Scope: ScopeKey{Kind: ScopeDolgoraeInstance, ID: "default"}, RecordID: "sess-1",
		SelfRef: sessRef, RepoRef: repoA, WorktreeRef: wt1,
		ContextRefs: []anchors.Ref{sorageRef},
	})
	c.RegisterTool(domain.ToolSorage, func(context.Context, SelectionRequest) (ToolReadOutcome, error) {
		return ToolReadOutcome{Unavailable: true}, nil
	})
	sLinks, _ := c.ResolveSelection(t.Context(), SelectionRequest{
		SubjectScope: ScopeKey{Kind: ScopeDolgoraeInstance, ID: "default"},
		RecordID:     "sess-1",
		TargetRef:    sessRef,
		RepoRef:      repoA,
		WorktreeRef:  wt1,
		ActiveTool:   domain.ToolDolgorae,
	})
	if len(sLinks.Links) != 1 || sLinks.Links[0].Status != StatusUnresolved || sLinks.Links[0].Reason != ReasonToolUnavailable {
		t.Fatalf("unavailable Sorage link = %+v, want ReasonToolUnavailable", sLinks.Links)
	}
}
