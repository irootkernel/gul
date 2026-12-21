package host

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/anchors"
	"github.com/rootkernel/gul/internal/cockpit/clirunner"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/correlation"
	"github.com/rootkernel/gul/internal/domain"
)

func TestCockpitCorrelationMulgaeFloorSharedWithActivePoll(t *testing.T) {
	clock := &storeClock{now: time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)}
	store := newMulgaeReads(clock.Now)
	scope := storeScope()
	repoRef := anchors.Ref("aq:git:repo:" + strings.Repeat("a", 64))
	sessRef := anchors.Ref("aq:dolgorae:session:sess-01930000-0000-7000-8000-000000000001")
	runRef := anchors.Ref("aq:mulgae:run:" + storeMulgaeRun)

	runsBody := fmt.Sprintf(`{"omitted_count":0,"runs":[{"run_id":%q,"kind":"status_read","run_state":"completed","context_refs":[%q,%q]}]}`,
		storeMulgaeRun, repoRef, sessRef)
	runner := &storeRunner{
		result: func(clirunner.Request) (clirunner.Result, error) {
			return storeMulgaeResult(t, "runs list", "rev-1", runsBody), nil
		},
	}

	req := storeRequest("runs list", clirunner.ReadParams{Limit: 20}, allow)
	// 1. Active Watch/view poll fetches Mulgae runs list once -> spawns = 1.
	if _, err := store.Read(t.Context(), scope, req, runner.run); err != nil {
		t.Fatalf("active poll mulgae runs list: %v", err)
	}
	if runner.spawns.Load() != 1 {
		t.Fatalf("initial spawns = %d, want 1", runner.spawns.Load())
	}

	// 2. Wire correlation.Coordinator to the SAME host.mulgaeReads single authority.
	graph := correlation.NewGraph(correlation.GraphOptions{})
	graph.Upsert(correlation.Record{
		Tool:        domain.ToolDolgorae,
		Kind:        "session",
		Scope:       correlation.ScopeKey{Kind: correlation.ScopeDolgoraeInstance, ID: "default"},
		RecordID:    "sess-1",
		SelfRef:     sessRef,
		WorkspaceID: "ws",
		RepoRef:     repoRef,
	})
	coord := correlation.NewCoordinator(graph, correlation.CoordinatorOptions{})
	coord.RegisterTool(domain.ToolMulgae, func(ctx context.Context, _ correlation.SelectionRequest) (correlation.ToolReadOutcome, error) {
		before := runner.spawns.Load()
		_, err := store.Read(ctx, scope, req, runner.run)
		if err != nil {
			var cadenceErr *clirunner.CadenceError
			if errors.As(err, &cadenceErr) {
				return correlation.ToolReadOutcome{CadenceSkipped: true}, nil
			}
			return correlation.ToolReadOutcome{Unavailable: true}, err
		}
		rec := correlation.Record{
			Tool:        domain.ToolMulgae,
			Kind:        "run",
			Scope:       correlation.ScopeKey{Kind: correlation.ScopeMulgaeProject, ID: string(repoRef)},
			RecordID:    storeMulgaeRun,
			SelfRef:     runRef,
			WorkspaceID: "ws",
			RepoRef:     repoRef,
			ContextRefs: []anchors.Ref{repoRef, sessRef},
		}
		return correlation.ToolReadOutcome{
			Records:  []correlation.Record{rec},
			CacheHit: runner.spawns.Load() == before,
		}, nil
	})

	// 3. Selection 5s after active poll (inside 30s §6.8 runs list floor): 0 spawns, CacheHit = 1.
	clock.advance(5 * time.Second)
	links, audit := coord.ResolveSelection(t.Context(), correlation.SelectionRequest{
		SubjectScope: correlation.ScopeKey{Kind: correlation.ScopeDolgoraeInstance, ID: "default"},
		RecordID:     "sess-1",
		TargetRef:    sessRef,
		WorkspaceID:  "ws",
		RepoRef:      repoRef,
		ActiveTool:   domain.ToolDolgorae,
	})
	if runner.spawns.Load() != 1 {
		t.Fatalf("selection inside 30s Mulgae floor spawned child: spawns=%d, want 1", runner.spawns.Load())
	}
	if audit.ToolCacheHits[domain.ToolMulgae] != 1 || audit.ToolReads[domain.ToolMulgae] != 0 {
		t.Fatalf("unexpected Mulgae audit inside floor: %+v", audit)
	}
	var linkedMulgae bool
	for _, l := range links.Links {
		if l.Tool == domain.ToolMulgae && l.RecordID == storeMulgaeRun && l.Status == correlation.StatusResolved {
			linkedMulgae = true
		}
	}
	if !linkedMulgae {
		t.Fatalf("cached Mulgae run did not link into Dolgorae session: %+v", links.Links)
	}

	// 4. Failed attempt inside floor (no cached success) -> CadenceError maps to CadenceSkipped = 1, 0 spawns.
	failScope := storeScope()
	failScope.generation = 2
	failRunner := &storeRunner{
		result: func(clirunner.Request) (clirunner.Result, error) {
			return clirunner.Result{}, errors.New("boom")
		},
	}
	_, _ = store.Read(t.Context(), failScope, req, failRunner.run)
	if failRunner.spawns.Load() != 1 {
		t.Fatalf("failRunner initial spawns = %d, want 1", failRunner.spawns.Load())
	}
	coord.RegisterTool(domain.ToolMulgae, func(ctx context.Context, _ correlation.SelectionRequest) (correlation.ToolReadOutcome, error) {
		_, err := store.Read(ctx, failScope, req, failRunner.run)
		var cadenceErr *clirunner.CadenceError
		if errors.As(err, &cadenceErr) {
			return correlation.ToolReadOutcome{CadenceSkipped: true}, nil
		}
		return correlation.ToolReadOutcome{Unavailable: true}, err
	})
	clock.advance(5 * time.Second)
	_, skipAudit := coord.ResolveSelection(t.Context(), correlation.SelectionRequest{
		SubjectScope: correlation.ScopeKey{Kind: correlation.ScopeDolgoraeInstance, ID: "default"},
		RecordID:     "sess-1",
		TargetRef:    sessRef,
		WorkspaceID:  "ws",
		RepoRef:      repoRef,
		ActiveTool:   domain.ToolDolgorae,
	})
	if failRunner.spawns.Load() != 1 || skipAudit.CadenceSkips[domain.ToolMulgae] != 1 {
		t.Fatalf("expected CadenceSkipped=1 and 0 extra spawns: spawns=%d audit=%+v", failRunner.spawns.Load(), skipAudit)
	}

	// 5. After 30s floor expires, next selection refreshes once.
	coord.RegisterTool(domain.ToolMulgae, func(ctx context.Context, _ correlation.SelectionRequest) (correlation.ToolReadOutcome, error) {
		before := runner.spawns.Load()
		_, err := store.Read(ctx, scope, req, runner.run)
		if err != nil {
			return correlation.ToolReadOutcome{Unavailable: true}, err
		}
		return correlation.ToolReadOutcome{CacheHit: runner.spawns.Load() == before}, nil
	})
	clock.advance(31 * time.Second)
	_, refreshAudit := coord.ResolveSelection(t.Context(), correlation.SelectionRequest{
		SubjectScope: correlation.ScopeKey{Kind: correlation.ScopeDolgoraeInstance, ID: "default"},
		RecordID:     "sess-1",
		TargetRef:    sessRef,
		WorkspaceID:  "ws",
		RepoRef:      repoRef,
		ActiveTool:   domain.ToolDolgorae,
	})
	if runner.spawns.Load() != 2 || refreshAudit.ToolReads[domain.ToolMulgae] != 1 {
		t.Fatalf("expected refresh after 30s floor: spawns=%d audit=%+v", runner.spawns.Load(), refreshAudit)
	}
}

func TestCockpitCorrelationPodwaySharedRunnerConcurrencyCap(t *testing.T) {
	tmp := t.TempDir()
	// Create 5 real isolated Git repos so clirunner Target.WorktreeValid() succeeds
	// and per-worktree / overall=4 limits are exercised on real subprocesses.
	targets := make([]clirunner.Target, 5)
	wtRefs := make([]anchors.Ref, 5)
	var repoRef anchors.Ref
	for i := range targets {
		dir := filepath.Join(tmp, fmt.Sprintf("wt-%d", i))
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		initCmd := exec.Command("git", "init", "-q", dir)
		if out, err := initCmd.CombinedOutput(); err != nil {
			t.Fatalf("git init %s: %v (%s)", dir, err, out)
		}
		dirFile, err := os.Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		inv, err := anchors.ListWorktrees(t.Context(), dirFile)
		_ = dirFile.Close()
		if err != nil {
			t.Fatalf("ListWorktrees %s: %v", dir, err)
		}
		targets[i] = clirunner.Target{
			WorkspaceID: fmt.Sprintf("ws-%d", i),
			Root:        inv.Current.Binding.Root,
			Git:         inv.Current.Binding,
			Anchor:      inv.Current.Binding,
		}
		wtRefs[i] = inv.Current.Ref
		if i == 0 {
			repoRef = inv.Repo
		}
	}

	// Write a fake Podway executable matching interim v0.2.19 identity that records
	// concurrent active subprocess count (overall & per-worktree) atomically.
	stateDir := filepath.Join(tmp, "conc")
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		t.Fatal(err)
	}
	scriptPath := filepath.Join(tmp, "fake-podway.sh")
	script := fmt.Sprintf(`#!/bin/sh
set -eu
STATE=%q
if [ "${1:-}" = "version" ]; then
  printf '{"schema":"podway.output/v4","command":"version","request_id":"11111111-1111-4111-8111-111111111111","generated_at":"2026-12-21T00:00:00Z","warnings":[],"result":{"schema":"podway.version-result/v2","product":"podway","version":"v0.2.19","target":"aarch64-apple-darwin","build_identity":"sha256:0000000000000000000000000000000000000000000000000000000000000000","source_commit":"669c6f86","contract_manifest_schema":"podway.contract-manifest/v2","contract_manifest_digest":%q}}\n'
  exit 0
fi
WT="none"
PREV=""
for arg in "$@"; do
  if [ "$PREV" = "--worktree" ]; then
    WT="$arg"
    break
  fi
  PREV="$arg"
done
KEY=$(printf '%%s' "$WT" | shasum -a 256 | cut -c1-16)
MARKER="$STATE/active.$$"
WTMARKER="$STATE/wt-$KEY.$$"
: > "$MARKER"
: > "$WTMARKER"
OVERALL=$(ls "$STATE"/active.* 2>/dev/null | wc -l | tr -d ' ')
PERWT=$(ls "$STATE"/wt-"$KEY".* 2>/dev/null | wc -l | tr -d ' ')
printf '%%s %%s\n' "$OVERALL" "$PERWT" >> "$STATE/observations.log"
sleep 0.05
rm -f "$MARKER" "$WTMARKER"
printf '{"schema":"podway.output/v4","command":"status","request_id":"22222222-2222-4222-8222-222222222222","generated_at":"2026-12-21T00:00:00Z","workspace":{"uuid":"pw-u-1","latest_workspace_sequence":1},"warnings":[],"result":{"schema":"podway.scoped-compact-status-result/v1","workspace":"pw-u-1","workspace_sequence":1,"lifecycle":"active","retained_group_count":0,"trace_length":1,"items":[]}}\n'
`, stateDir, contracts.PodwayV0219Digest)
	if err := os.WriteFile(scriptPath, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	runner := clirunner.New()
	tool, err := runner.Register(t.Context(), domain.ToolRegistration{
		ID:      domain.ToolPodway,
		Enabled: true,
		Locator: domain.ToolLocator{Kind: domain.LocatorBinary, Path: scriptPath},
		Pin:     domain.ToolPin{Kind: domain.PinDigest, Value: contracts.PodwayV0219Digest},
		CLI: &domain.ToolCLI{
			TargetMode:    domain.TargetFlag,
			TargetFlag:    "--worktree",
			HandshakeArgv: []string{"version", "--json", "--identity"},
		},
	})
	if err != nil {
		t.Fatalf("Register fake podway: %v", err)
	}

	// Share this single clirunner.Tool between fanin-style polls AND Coordinator Podway lookups.
	graph := correlation.NewGraph(correlation.GraphOptions{})
	coord := correlation.NewCoordinator(graph, correlation.CoordinatorOptions{})
	var showCount atomic.Int32
	coord.RegisterPodway(&sharedRunnerPodwayFetcher{
		tool:    tool,
		targets: targets,
		wtRefs:  wtRefs,
		repoRef: repoRef,
		shows:   &showCount,
	})

	sessRef := anchors.Ref("aq:dolgorae:session:sess-01930000-0000-7000-8000-000000000001")
	var wg sync.WaitGroup
	// Concurrent fanin-style Podway status polls across all 5 worktrees.
	for i := range targets {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			_, err := tool.Read(t.Context(), clirunner.Request{
				ReadID:    "status --compact",
				Target:    targets[idx],
				Purpose:   clirunner.PurposePoll,
				Authorize: allow,
			}, clirunner.Snapshot{})
			if err != nil {
				t.Errorf("fanin poll wt-%d failed: %v", idx, err)
			}
		}(i)
	}
	// Concurrent Coordinator selection firing Podway reads through the SAME clirunner.Runner.
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, audit := coord.ResolveSelection(t.Context(), correlation.SelectionRequest{
			TargetRef:    sessRef,
			RepoRef:      repoRef,
			WorktreeRefs: wtRefs,
			ActiveTool:   domain.ToolPodway, // ActiveTool==ToolPodway still allowed under <=4 budget
		})
		if audit.PodwayUncachedShows != 4 || !audit.PodwayBudgetTruncated {
			t.Errorf("unexpected Podway selection budget: %+v", audit)
		}
	}()
	wg.Wait()

	if showCount.Load() != 4 {
		t.Fatalf("Podway ContextShow calls = %d, want 4", showCount.Load())
	}

	raw, err := os.ReadFile(filepath.Join(stateDir, "observations.log"))
	if err != nil {
		t.Fatalf("read concurrency observations: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) < 9 {
		t.Fatalf("expected >= 9 observed Podway subprocesses (5 polls + 4 coordinator reads), got %d", len(lines))
	}
	var maxOverall, maxPerWT int
	for _, line := range lines {
		var overall, perWT int
		if _, err := fmt.Sscanf(line, "%d %d", &overall, &perWT); err != nil {
			t.Fatalf("parse observation %q: %v", line, err)
		}
		if overall > maxOverall {
			maxOverall = overall
		}
		if perWT > maxPerWT {
			maxPerWT = perWT
		}
	}
	if maxOverall > 4 || maxPerWT > 1 {
		t.Fatalf("shared clirunner.Runner exceeded §6.8 Podway caps: maxOverall=%d (<=4), maxPerWT=%d (<=1)", maxOverall, maxPerWT)
	}
}

type sharedRunnerPodwayFetcher struct {
	tool    *clirunner.Tool
	targets []clirunner.Target
	wtRefs  []anchors.Ref
	repoRef anchors.Ref
	shows   *atomic.Int32
}

func (f *sharedRunnerPodwayFetcher) Candidates(_ context.Context, _ correlation.SelectionRequest) ([]correlation.PodwayCandidate, error) {
	out := make([]correlation.PodwayCandidate, len(f.targets))
	for i := range f.targets {
		out[i] = correlation.PodwayCandidate{
			WorktreeRef:   f.wtRefs[i],
			WorkspaceUUID: fmt.Sprintf("pw-u-%d", i),
			SessionID:     fmt.Sprintf("pw-s-%d", i),
		}
	}
	return out, nil
}

func (f *sharedRunnerPodwayFetcher) ContextShow(ctx context.Context, _ correlation.SelectionRequest, cand correlation.PodwayCandidate) (correlation.Record, error) {
	f.shows.Add(1)
	idx := 0
	for i, wt := range f.wtRefs {
		if wt == cand.WorktreeRef {
			idx = i
			break
		}
	}
	// Route through the shared clirunner.Tool so the single clirunner.Runner
	// semaphore enforces overall <= 4 and per-worktree <= 1 across polls + lookups.
	if _, err := f.tool.Read(ctx, clirunner.Request{
		ReadID:    "status --compact",
		Target:    f.targets[idx],
		Purpose:   clirunner.PurposeUserRequest,
		Authorize: allow,
	}, clirunner.Snapshot{}); err != nil {
		return correlation.Record{}, err
	}
	return correlation.Record{
		Tool:        domain.ToolPodway,
		Kind:        "podway_session",
		Scope:       correlation.ScopeKey{Kind: correlation.ScopePodwayWorkspace, ID: cand.WorkspaceUUID},
		RecordID:    cand.SessionID,
		SelfRef:     anchors.Ref(fmt.Sprintf("aq:podway:session:00000000-0000-7000-8000-00000000000%d", idx)),
		WorkspaceID: f.targets[idx].WorkspaceID,
		RepoRef:     f.repoRef,
		WorktreeRef: cand.WorktreeRef,
	}, nil
}
