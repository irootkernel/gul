//go:build unix

package host

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	pb "github.com/rootkernel/gul/api/generated/go/gul/v2"
	rpc "github.com/rootkernel/gul/api/generated/go/gul/v2/gulv2connect"
	"github.com/rootkernel/gul/internal/cockpit/anchors"
	"github.com/rootkernel/gul/internal/cockpit/clirunner"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/correlation"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	configstore "github.com/rootkernel/gul/internal/config"
	"github.com/rootkernel/gul/internal/delivery/api"
	"github.com/rootkernel/gul/internal/dolgoraev2"
	"github.com/rootkernel/gul/internal/domain"
	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/test/acceptance/checks"
	"github.com/rootkernel/gul/test/acceptance/podwayfixture"
	"github.com/rootkernel/gul/test/acceptance/sanhofixture"
)

// TestCockpitE31LiveAcceptance is the assembled 8-producer INIT-07 acceptance
// suite for Gul Task E31-T2. It exercises ALL 8 pinned isolated clean-archive
// producer binaries (ZERO Phase 1 fixtures):
//  1. Dolgorae 2e5235a3 (v0.2.0 api v2 / context_refs)
//  2. Podway v0.2.20 d3237774 (Store gen 18 / session.context)
//  3. Gaori CTXRF 1f81b5d (capabilities:[context_refs], R4-21, R1-27)
//  4. Sorage EPIC-028 e7be110 (Schema 18, R1-28/SVC-009, R3-09, channels)
//  5. Sanho v0.2.11 d3dca298 (observation_reads_hardened, application_commit)
//  6. Mulgae EPIC-022 f7032f49 (runs/status/inspect/findings + Haepari locks)
//  7. Haepari v0.1.2 ddea3fcc (observer-reads/v1 + attribution=1)
//  8. Haeryong K10 431e5bab (features.context_refs, Documents/Jobs filter, 0-ref Drafts)
//
// Plus real headless Chrome across all 4 unified-shell viewports (1440x900,
// 1280x900 local; 834x1194, 390x844 simulated Tailnet remote) with DOM + HTTP
// JSON + Watch/SSE chunk scanning (E30-FB-001), >=35s browser-open idle +
// producer-level reload/tab-switch telemetry windows (E30-FB-002), >=5 distinct
// worktree live concurrency caps Podway 4 / Sanho 2 (E30-FB-003), packaged
// Gul Candidate.app + real `gul diagnose --json` samples, and 0/0/0 cleanup.
//
// Opt-in via GUL_E31_LIVE_ACCEPTANCE=1 (stripped in Makefile test-unit/test-serial).
// Skips cleanly when unset; fails closed if GUL_TEST_HEADED=1.
func TestCockpitE31LiveAcceptance(t *testing.T) {
	if os.Getenv(e31LiveAcceptanceEnv) != "1" {
		t.Skipf("set %s=1 to run assembled E31-T2 8-producer INIT-07 acceptance", e31LiveAcceptanceEnv)
	}
	if contracts.SorageContractPin != e31SorageEPIC028OpenAPIDigest {
		t.Skipf("historical E31-T2 8-producer suite targets superseded Sorage EPIC-028 (%s) from %s; post-E33 Gul pins EPIC-027 (%s) — see TestCockpitE31SorageEPIC028 for fail-closed check and TestCockpitE33INIT08Acceptance for live EPIC-027 acceptance",
			e31SorageEPIC028OpenAPIDigest, e31PacketsDirEnv, contracts.SorageContractPin)
	}
	if os.Getenv("GUL_TEST_HEADED") == "1" {
		t.Fatal("GUL_TEST_HEADED=1 is forbidden during headless E31-T2 live acceptance")
	}

	suiteStart := time.Now()

	// Capture recursive read-only Lstat-only protected-tree snapshot and sibling
	// repo cleanliness BEFORE creating any scratch or launching any child.
	beforeProtected := e30CaptureProtected(t)
	tracker := newE31CleanupTracker(t, beforeProtected)

	// Verify exact SHA-256 of ALL 8 pinned clean-archive producer binaries.
	packets := e31ResolvePackets(t)

	// Allocate short isolated top-level scratch root under /private/tmp/e31-*
	// so nested playwright-cli and UDS sockets stay strictly <= 103 bytes on macOS.
	scratchTmp, err := os.MkdirTemp("/tmp", "e31-")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(scratchTmp, 0o700); err != nil {
		t.Fatal(err)
	}
	root, err := filepath.EvalSymlinks(scratchTmp)
	if err != nil {
		t.Fatal(err)
	}
	tracker.addManualRoot(root)
	t.Cleanup(func() { _ = os.RemoveAll(root) })

	provTmpDir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	tracker.addTestingRoot(provTmpDir)

	tel := &e30Telemetry{}
	evidenceOut := os.Getenv(e31EvidenceOutEnv)

	subtestResults := map[string]string{}
	var subtestMu sync.Mutex
	recordSubtest := func(name string, fn func(t *testing.T)) {
		t.Run(name, func(t *testing.T) {
			start := time.Now()
			defer func() {
				status := "pass"
				if t.Failed() {
					status = "fail"
				} else if t.Skipped() {
					status = "skip"
				}
				subtestMu.Lock()
				subtestResults[name] = fmt.Sprintf("%s (%.2fs)", status, time.Since(start).Seconds())
				subtestMu.Unlock()
			}()
			fn(t)
		})
	}

	// Self-emitted disclosure metadata (E30-FB-002: zero manual post-run edits).
	evidence := map[string]any{
		"schema":           "gul.e31-t2-scenarios/v1",
		"task":             "E31-T2",
		"initiative":       "INIT-07",
		"headless":         true,
		"producers_live":   8,
		"phase1_fixtures":  0,
		"physical_handset": "unverified",
		"remote_mechanism": "simulated_tailnet_loopback_serve_fixture",
		"client_surfaces": []string{
			"headless_chrome_1440x900_local",
			"headless_chrome_1280x900_local",
			"headless_chrome_834x1194_remote_simulated_tailnet",
			"headless_chrome_390x844_remote_simulated_tailnet",
			"packaged_gul_candidate_app_serve_attach_diagnose",
		},
		"native_surface_status":  "packaged_candidate_app_verified_desktop_authority_and_diagnose_json; wkwebview_covered_by_make_test_desktop_webview; physical_handset_unverified",
		"handle_exclusion_scope": "live DOM + unary HTTP JSON responses + ALL decoded streaming Watch/SSE chunks on BOTH local and simulated Tailnet remote ingresses (E30-FB-001); Go-side Watch stream frame sweeps; internal/archtest TestBrowserContextRefsHandleCanarySweep (incl. ProjectPodwayWatch) and internal/cockpit/contracts TestProjectPodwayWatchHandleCanary.",
		"concurrency_scope":      "5 distinct registered live Git worktrees (main + 4 linked) dispatched simultaneously through real clirunner.Runner proving live Podway overall cap 4 / per-worktree 1 and Sanho overall cap 2 / per-worktree 1 with active queuing (E30-FB-003), plus live Mulgae 10s status / 30s runs list cadence floors.",
	}
	var candResult e31CandidateResult
	var browserUA string

	tracker.onFinalAudit = func(cleanup e30CleanupAudit, pDiff e30ProtectedDiff) {
		evidence["cleanup_audit"] = cleanup
		evidence["protected_trees"] = pDiff
		if evidenceOut == "" {
			return
		}
		subtestMu.Lock()
		subCopy := make(map[string]string, len(subtestResults))
		passedSubtests, failedSubtests, skippedSubtests := 0, 0, 0
		for k, v := range subtestResults {
			subCopy[k] = v
			switch {
			case strings.HasPrefix(v, "pass"):
				passedSubtests++
			case strings.HasPrefix(v, "skip"):
				skippedSubtests++
			default:
				failedSubtests++
			}
		}
		subtestMu.Unlock()
		allOK := !t.Failed() &&
			failedSubtests == 0 &&
			skippedSubtests == 0 &&
			passedSubtests == 8 &&
			cleanup.ZeroZeroZero &&
			len(pDiff.ImmutableViolations) == 0 &&
			len(pDiff.SiblingViolations) == 0
		if !allOK {
			t.Logf("M1 fail-closed: refusing to emit promoted evidence bundle on incomplete/failed run (failed=%t passed=%d failedSub=%d skippedSub=%d cleanup=%t immViol=%d sibViol=%d)",
				t.Failed(), passedSubtests, failedSubtests, skippedSubtests, cleanup.ZeroZeroZero, len(pDiff.ImmutableViolations), len(pDiff.SiblingViolations))
			return
		}
		checksDoc := map[string]any{
			"schema":    "gul.e31-t2-checks/v1",
			"work_unit": "E31-T2",
			"checks": []map[string]any{
				{
					"name":             "e31_live_8producer_acceptance",
					"result":           "pass",
					"skips":            skippedSubtests,
					"duration_seconds": time.Since(suiteStart).Seconds(),
					"subtests":         subCopy,
				},
			},
		}
		e31WriteEvidenceBundle(t, evidenceOut, packets, candResult, evidence, checksDoc, browserUA)
	}

	// =========================================================================
	// PHASE A: Seed 5 Worktrees + ALL 8 Live Producers (ZERO Phase 1 fixtures)
	// =========================================================================
	wsRoot := filepath.Join(root, "ws")
	wsMain := filepath.Join(wsRoot, "app-main")
	linkedPaths := []string{
		filepath.Join(wsRoot, "app-linked-1"),
		filepath.Join(wsRoot, "app-linked-2"),
		filepath.Join(wsRoot, "app-linked-3"),
		filepath.Join(wsRoot, "app-linked-4"),
	}
	wsForeign := filepath.Join(wsRoot, "app-other")
	if err := os.MkdirAll(wsRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(wsForeign, 0o700); err != nil {
		t.Fatal(err)
	}
	platformFixtureGit(t, wsForeign, root, "init", "-q")

	// 1. Live Sanho v0.2.11 across 5 worktrees (main + 4 linked) with real pre-push application_commit.
	sanhoSetup := setupE31SanhoRepoMultiWT(t, tracker, root, packets.Sanho, wsMain, linkedPaths)
	sanhoHomeBeforeGul := sanhofixture.SnapshotHome(t, sanhoSetup.sanhoHome)
	t.Logf("Sanho v0.2.11 seeded 5 worktrees; real application_commit=%s canonical=%s", sanhoSetup.appCommit, sanhoSetup.canonicalID)

	// Discover canonical Git anchors for all 5 worktrees.
	wsMainFile, err := os.Open(wsMain)
	if err != nil {
		t.Fatal(err)
	}
	wtInv, err := anchors.ListWorktrees(t.Context(), wsMainFile)
	_ = wsMainFile.Close()
	if err != nil {
		t.Fatalf("ListWorktrees wsMain: %v", err)
	}
	repoRef := string(wtInv.Repo)
	mainWTRef := string(wtInv.Current.Ref)
	var allWTRefs []string
	var linkedWTRefs []string
	allWTRefs = append(allWTRefs, mainWTRef)
	for _, row := range wtInv.Rows {
		if row.Ref != wtInv.Current.Ref {
			linkedWTRefs = append(linkedWTRefs, string(row.Ref))
			allWTRefs = append(allWTRefs, string(row.Ref))
		}
	}
	if len(allWTRefs) < 5 {
		t.Fatalf("expected >=5 worktrees in inventory for E30-FB-003, got %d: %+v", len(allWTRefs), wtInv.Rows)
	}
	// Resolve linkedWT0Ref corresponding specifically to linkedPaths[0] (used for S4 unreferenced Podway session).
	linked0File, err := os.Open(linkedPaths[0])
	if err != nil {
		t.Fatal(err)
	}
	linked0WT, err := anchors.CurrentWorktree(t.Context(), linked0File)
	_ = linked0File.Close()
	if err != nil {
		t.Fatalf("CurrentWorktree linkedPaths[0]: %v", err)
	}
	linkedWT0Ref := string(linked0WT.Ref)

	commitRef := "aq:git:commit:" + sanhoSetup.appCommit
	taskRef := "aq:aquarium:task:E31-T2"
	epicRef := "aq:aquarium:epic:E31"

	// 2. Live Podway v0.2.20 initialized across ALL 5 worktrees (5 archived + 1 active on wsMain,
	//    1 unreferenced on linkedPaths[0], plus initialized on linkedPaths[1..3] for 5-WT concurrency).
	t.Setenv("GUL_E30_PODWAY_BIN", packets.Podway)
	podFx := podwayfixture.OpenV0220(t)
	tracker.addManualRoot(podFx.Root)
	podFx.Init(t, wsMain)
	for _, lp := range linkedPaths {
		podFx.Init(t, lp)
	}

	pwCanaryHandle := "aq:haepari:lock-request:canary-e31-pw-7711"
	var pwArchivedIDs []string
	for i := 1; i <= 5; i++ {
		prefix := fmt.Sprintf("e31-arch-%d-", i)
		s := podFx.SeedWithContextRefs(t, wsMain, prefix, repoRef, taskRef, epicRef, commitRef, pwCanaryHandle)
		pwArchivedIDs = append(pwArchivedIDs, s.ID)
		podFx.Pod(t, wsMain, nil, "cancel", "--reason", "Retain E31 archive", "--idempotency-key", prefix+"cancel")
		podFx.Pod(t, wsMain, nil, "disposition", "not-required", "--reason", "Fixture", "--idempotency-key", prefix+"disposition")
		podFx.Pod(t, wsMain, nil, "archive", "--idempotency-key", prefix+"archive")
	}
	pwActiveMain := podFx.SeedWithContextRefs(t, wsMain, "e31-act-main-", repoRef, taskRef, epicRef, commitRef, pwCanaryHandle)
	pwActiveRef := "aq:podway:session:" + pwActiveMain.ID
	pwUnrefLinked := podFx.SeedWithContextRefs(t, linkedPaths[0], "e31-unref-linked-")
	// Seed light active sessions on linkedPaths[1..3] so every worktree has real Podway state for concurrency tests.
	for i := 1; i < len(linkedPaths); i++ {
		podFx.SeedWithContextRefs(t, linkedPaths[i], fmt.Sprintf("e31-wt%d-", i+1), repoRef)
	}
	t.Logf("Podway v0.2.20 seeded across 5 worktrees: active=%s archived=%d unref=%s", pwActiveMain.ID, len(pwArchivedIDs), pwUnrefLinked.ID)

	// 3. Live Dolgorae 2e5235a3 (with AQUARIUM_CONTEXT recorder fake-codex + counting UDS proxy).
	dolg := startE31Dolgorae(t, tracker, root, packets.Dolgorae, tel)

	// Start live assembled Gul Host (single HTTPS gateway, LibraryPort=-1, simulated TailnetHost + fixtureServe).
	gulHost, subject, tailnetHost, _, desktop, local, remote := e30StartAssembledHost(t, root, wsRoot, dolg.proxySocket, dolg.dHome)
	// Cold 8-producer GetCorrelationLinks fan-outs under -race can exceed host_test.go's 3s default client timeout.
	localClient := *local.client
	localClient.Timeout = 30 * time.Second
	local.client = &localClient
	desktopClient := *desktop.client
	desktopClient.Timeout = 30 * time.Second
	desktop.client = &desktopClient
	gulHost.cockpitTools.cli.SetSpawnObserver(tel.recordSpawn)

	// Verify desktop-authenticated SettingsService/Get reports proto3 JSON `"desktop": true` (E30-FB-002).
	{
		rawSet := desktop.request(t, rpc.SettingsServiceGetProcedure, &pb.SettingsServiceGetRequest{}, http.StatusOK, nil)
		var doc map[string]any
		if err := json.Unmarshal(rawSet, &doc); err != nil || doc["desktop"] != true {
			t.Fatalf("desktop SettingsService/Get expected proto3 JSON desktop=true, got: %s", rawSet)
		}
	}

	// Register wsMain & wsForeign in Gul.
	listRoots := func(b platformBrowser) string {
		raw := b.request(t, rpc.WorkspaceServiceListRootsProcedure, &pb.WorkspaceServiceListRootsRequest{}, http.StatusOK, nil)
		var out struct {
			Roots []struct {
				RootID string `json:"rootId"`
			} `json:"roots"`
		}
		if err := json.Unmarshal(raw, &out); err != nil || len(out.Roots) == 0 {
			t.Fatalf("ListRoots: %v (%s)", err, raw)
		}
		return out.Roots[0].RootID
	}
	rootID := listRoots(desktop)
	registerWS := func(rel string) string {
		raw := desktop.request(t, rpc.WorkspaceServiceRegisterProcedure, &pb.WorkspaceServiceRegisterRequest{
			RootId: rootID, RelativePath: rel,
		}, http.StatusOK, nil)
		var out struct {
			Workspace struct {
				WorkspaceID string `json:"workspaceId"`
			} `json:"workspace"`
		}
		if err := json.Unmarshal(raw, &out); err != nil || out.Workspace.WorkspaceID == "" {
			t.Fatalf("Register %s: %v (%s)", rel, err, raw)
		}
		return out.Workspace.WorkspaceID
	}
	wsID := registerWS("app-main")
	wsForeignID := registerWS("app-other")

	// Verify Gul browser session creation fails closed on private lock-request handles.
	if _, privErr := gulHost.cockpitTools.correlation.dolgoraeEngine.CreateSession(t.Context(), subject, engine.CreateParams{
		WorkspaceID: wsID,
		Name:        "E31 Private Ref Rejection",
		Driver:      "codex-app",
		Access:      "read_only",
		ContextRefs: []string{"aq:haepari:lock-request:private-ref-must-fail"},
	}); privErr == nil {
		t.Fatal("engine.CreateSession accepted private aq:haepari:lock-request:* ref; expected preflight rejection")
	}

	// Create live Dolgorae correlated session + Scenario 5 unresolved refs.
	foreignDolgoraeRef := "aq:dolgorae:session:sess-01930000-0000-7000-8000-ffffffffffff"
	foreignPodwayRef := "aq:podway:session:99999999-9999-4999-8999-999999999999"
	foreignMulgaeRef := "aq:mulgae:run:r_01930000-0000-7000-8000-eeeeeeeeeeee"
	dolgSessionCreated, err := gulHost.cockpitTools.correlation.dolgoraeEngine.CreateSession(t.Context(), subject, engine.CreateParams{
		WorkspaceID:  wsID,
		Name:         "E31-T2 Live Correlated Session",
		Driver:       "codex-app",
		Access:       "read_only",
		AnchorTaskID: "E31-T2",
		AnchorEpicID: "E31",
		ContextRefs: []string{
			pwActiveRef,
			foreignDolgoraeRef,
			foreignPodwayRef,
			foreignMulgaeRef,
		},
	})
	if err != nil {
		t.Fatalf("CreateSession correlated: %v", err)
	}
	dolgSessID := dolgSessionCreated.Summary.ID
	dolgSessRef := "aq:dolgorae:session:" + dolgSessID

	// Create live unreferenced Dolgorae session on wsForeign (Scenario 4).
	directCtx, cancelDirect := context.WithTimeout(t.Context(), 10*time.Second)
	unrefSnap, err := dolg.client.CreateSession(directCtx, dolgoraev2.CreateSessionRequest{
		Workspace:   wsForeign,
		Driver:      "codex-app",
		Access:      "read_only",
		ContextRefs: nil,
	})
	cancelDirect()
	if err != nil {
		t.Fatalf("CreateSession live unreferenced Dolgorae: %v", err)
	}
	dolgUnrefID := unrefSnap.SessionID

	// 4. Live Gaori CTXRF (1f81b5d) — ZERO fixtures!
	gaoriWorkRoot, gaoriEnv := e31IsolatedGaoriEnv(t)
	tracker.addManualRoot(gaoriWorkRoot)
	gaoriCfgYAML := `version: 2
commands:
  ok-check:
    command: ["/bin/echo", "e31-t2-live-gaori-ok"]
    tags: [unit]
    parser: generic
    timeout_sec: 30
`
	checks.WriteTester(t, wsMain, gaoriCfgYAML)
	gaoriCanaryHandle := "aq:haepari:lock-request:canary-e31-gaori-9922"

	// (a) Unreferenced live Gaori run (Scenario 4 + R4-21 baseline).
	gUnrefOut, err := checks.Command(t, gaoriEnv, packets.Gaori, "run", "ok-check", "--json", "--repo", wsMain).Output()
	if err != nil {
		t.Fatalf("live gaori unreferenced run failed: %v\n%s", err, gUnrefOut)
	}
	gUnrefDoc := podwayJSON[map[string]any](t, gUnrefOut)
	gUnrefSumRel, _ := gUnrefDoc["summary_json"].(string)
	gUnrefStatRel, _ := gUnrefDoc["status_json"].(string)
	gaoriUnrefID := filepath.Base(filepath.Dir(gUnrefSumRel))

	// (b) Correlated live Gaori run (Scenarios 1, 2, 6, 7 R4-21).
	gCorrOut, err := checks.Command(t, gaoriEnv, packets.Gaori, "run", "ok-check",
		"--context-ref", repoRef,
		"--context-ref", taskRef,
		"--context-ref", epicRef,
		"--context-ref", commitRef,
		"--context-ref", dolgSessRef,
		"--context-ref", pwActiveRef,
		"--context-ref", gaoriCanaryHandle,
		"--json", "--repo", wsMain).Output()
	if err != nil {
		t.Fatalf("live gaori correlated run failed: %v\n%s", err, gCorrOut)
	}
	gCorrDoc := podwayJSON[map[string]any](t, gCorrOut)
	gCorrSumRel, _ := gCorrDoc["summary_json"].(string)
	gCorrStatRel, _ := gCorrDoc["status_json"].(string)
	gaoriCorrelatedRunID := filepath.Base(filepath.Dir(gCorrSumRel))
	gaoriCorrelatedRef := "aq:gaori:run:" + gaoriCorrelatedRunID

	// (c) >187-byte live scoped Gaori run (Scenario 4 R1-27 / R4-18).
	longRunID := "e31t2-" + strings.Repeat("a", 180)
	if out, err := checks.Command(t, gaoriEnv, packets.Gaori, "--run-id", longRunID, "run", "ok-check",
		"--context-ref", repoRef,
		"--context-ref", taskRef,
		"--context-ref", dolgSessRef,
		"--context-ref", gaoriCanaryHandle,
		"--json", "--repo", wsMain).Output(); err != nil {
		t.Fatalf("live gaori >187B scoped run failed: %v\n%s", err, out)
	}
	gaoriLongID := "scoped." + longRunID + ".ok-check"
	if len(gaoriLongID) <= 187 {
		t.Fatalf("expected >187B scoped native_id, got %d", len(gaoriLongID))
	}
	t.Logf("Gaori CTXRF seeded LIVE: corr=%s unref=%s long=%dB", gaoriCorrelatedRunID, gaoriUnrefID, len(gaoriLongID))

	// 5. Live Haepari v0.1.2 (counting UDS proxy) + Live Mulgae EPIC-022 review.
	hp := newE27Haepari(t, packets.Haepari)
	tracker.addManualRoot(hp.homeTmp)
	tracker.addManualRoot(hp.rootTmp)
	tracker.addManualRoot(hp.home)
	tracker.addManualRoot(hp.root)
	hp.start(t)
	hp.registerResources(t)

	hpProxyRoot := filepath.Join(root, "hpp")
	hpProxySock := filepath.Join(hpProxyRoot, "control.sock")
	tracker.preflightCheck(t, "haepari.proxySock", hpProxySock, true)
	stopHpProxy := startE30CountingUDSProxy(t, domain.ToolHaepari, hpProxySock, hp.socket, tel)

	// Submit attributed live Haepari job (wait to terminal so idle windows have 0 producer activity).
	hpBundle := hp.writeJobBundle(t)
	hpJobKey := "e31-hp-job-key-01"
	hpJobID := hp.submitJob(t, hpBundle, "auto", hpJobKey, repoRef, taskRef, pwActiveRef, dolgSessRef)
	if _, err := hp.cliRaw("wait", hpJobID, "--timeout", "60s", "--json"); err != nil {
		t.Fatalf("wait haepari job %s: %v", hpJobID, err)
	}

	// Run live Mulgae EPIC-022 review BEFORE acquiring the persistent mulgae-review lock.
	provBins := buildE27ProviderBins(t)
	mgEnv := newE27MulgaeEnv(t, packets.Mulgae, provBins)
	tracker.addManualRoot(mgEnv.rootTmp)
	tracker.addManualRoot(mgEnv.root)
	tracker.addTestingRoot(mgEnv.provDir)
	grokBin := mgEnv.installGrok(t, "grok-e31", e27GrokConfig{
		Mode:         "success",
		FindingTitle: "E31-T2 Live Mulgae Finding",
		ReportNote:   "E31-T2 correlated live review completed cleanly.",
	})
	if out, stderr, code := mgEnv.runMulgae(t, hp, wsMain, "init", "--providers", "grok", "--roles", "logic",
		"--grok-executable", grokBin, "--output", "json"); code != 0 {
		t.Fatalf("mulgae init in wsMain: exit=%d out=%s stderr=%s", code, out, stderr)
	}
	mulgaeRunID := e30RunMulgaeReview(t, mgEnv, hp, wsMain, repoRef, mainWTRef, taskRef, epicRef, commitRef, pwActiveRef, dolgSessRef, gaoriCorrelatedRef)
	mulgaeRunRef := "aq:mulgae:run:" + mulgaeRunID
	t.Logf("Mulgae EPIC-022 completed live review run=%s", mulgaeRunID)

	// Acquire persistent live Haepari v0.1.2 lock carrying dolgSessRef + taskRef + mulgaeRunRef.
	hpLockKey := "e31-hp-lock-req-key-01"
	hpLockData := hp.cliEnvelope(t, "lock", "acquire", "mulgae-review",
		"--request-key", hpLockKey, "--holder", "mulgae:e31:"+mulgaeRunID,
		"--context-ref", repoRef, "--context-ref", taskRef, "--context-ref", mulgaeRunRef, "--context-ref", dolgSessRef, "--json")
	hpLockReqID := e27FindString(hpLockData, "request_id")
	hpLockGrantID := e27FindString(hpLockData, "grant_id")
	if hpLockReqID == "" || hpLockGrantID == "" {
		t.Fatalf("haepari lock acquire missing request_id/grant_id: %v", hpLockData)
	}
	realLockReqRef := "aq:haepari:lock-request:" + hpLockReqID
	t.Logf("Haepari v0.1.2 acquired live lock (job=%s)", hpJobID)

	// 6. Live Sorage EPIC-028 (e7be110) — ZERO fixtures!
	liveSorage := startE31LiveSorage(
		t, tracker, root, packets.Sorage, tel,
		repoRef, taskRef, dolgSessRef, pwActiveRef, gaoriCorrelatedRef, mainWTRef, realLockReqRef,
	)
	sorageChanRef := "aq:sorage:channel:" + liveSorage.channelUUID
	t.Logf("Sorage EPIC-028 seeded LIVE: handoff=%s joinOnly=%s memo=%s chan=%s",
		liveSorage.handoffID, liveSorage.joinRefOnlyID, liveSorage.memoID, liveSorage.channelUUID)

	// 7. Live Haeryong K10 (431e5bab) — correlated doc/version/job + Draft (0-ref DTO).
	hr := startE30HaeryongK10(t, tracker, root, packets.Haeryong, tel, []string{"https://" + tailnetHost})
	hr.seedCorrelatedDocAndDraft(t, root, []string{dolgSessRef, taskRef, epicRef, commitRef, repoRef})
	t.Logf("Haeryong K10 seeded LIVE: doc=%s ver=%s job=%s draft=%s", hr.docID, hr.verID, hr.jobID, hr.draftID)

	// Register ALL 7 cockpit tools in Gul Settings.
	saveReg := func(reg domain.ToolRegistration, wsIDs ...string) {
		t.Helper()
		reg.WorkspaceIDs = wsIDs
		store := gulHost.cockpitTools.store
		current, err := store.Get()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := store.Update(current.Revision, func(record *configstore.Record) error {
			if record.Tools == nil {
				record.Tools = make(map[domain.ToolID]domain.ToolRegistration)
			}
			record.Tools[reg.ID] = reg
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		gulHost.InvalidateCockpitRegistration(reg.ID)
	}

	podReg := podFx.Registration()
	saveReg(podReg, wsID)

	sanhoReg := domain.ToolRegistration{
		ID: domain.ToolSanho, Enabled: true, Remote: true,
		Locator: domain.ToolLocator{Kind: domain.LocatorBinary, Path: sanhoSetup.binary},
		Pin:     domain.ToolPin{Kind: domain.PinVersionRange, Min: "v0.2.10"},
		CLI: &domain.ToolCLI{
			TargetMode: domain.TargetFlag, TargetFlag: "-C",
			HandshakeArgv: []string{"version", "--contract", "--json"},
			Environment:   sanhoSetup.env,
		},
	}
	saveReg(sanhoReg, wsID)

	mulgaeReg := domain.ToolRegistration{
		ID: domain.ToolMulgae, Enabled: true, Remote: true,
		Locator: domain.ToolLocator{Kind: domain.LocatorBinary, Path: mgEnv.binary},
		Pin:     domain.ToolPin{Kind: domain.PinSchemaRange, Min: "1", Max: "2"},
		CLI: &domain.ToolCLI{
			TargetMode: domain.TargetFlag, TargetFlag: "--project-root",
			HandshakeArgv: []string{"version", "--json"},
			Environment: map[string]string{
				"PATH":            "/usr/bin:/bin",
				"HOME":            mgEnv.home,
				"TMPDIR":          mgEnv.tmpDir,
				"XDG_CONFIG_HOME": mgEnv.xdgCfg,
				"XDG_DATA_HOME":   mgEnv.xdgData,
				"XDG_CACHE_HOME":  mgEnv.xdgCat,
			},
		},
	}
	saveReg(mulgaeReg, wsID)

	gaoriReg := checks.Registration(packets.Gaori, gaoriEnv["HOME"])
	gaoriReg.CLI.Environment = gaoriEnv
	saveReg(gaoriReg, wsID)

	haeryongReg := domain.ToolRegistration{
		ID: domain.ToolHaeryong, Enabled: true, Remote: true,
		Locator: domain.ToolLocator{Kind: domain.LocatorRoot, Path: hr.proxyRoot, Profile: "e30"},
		Pin:     domain.ToolPin{Kind: domain.PinDigest, Value: contracts.HaeryongSchemaPin},
	}
	saveReg(haeryongReg)

	haepariReg := domain.ToolRegistration{
		ID: domain.ToolHaepari, Enabled: true, Remote: true,
		Locator: domain.ToolLocator{Kind: domain.LocatorRoot, Path: hpProxyRoot},
		Pin:     domain.ToolPin{Kind: domain.PinProtocolRange, Min: "1", Max: "2", InstallationID: hp.installation},
	}
	saveReg(haepariReg)

	sorageReg := domain.ToolRegistration{
		ID: domain.ToolSorage, Enabled: true, Remote: true,
		Locator: domain.ToolLocator{Kind: domain.LocatorRoot, Path: liveSorage.proxyRoot},
		Pin:     domain.ToolPin{Kind: domain.PinDigest, Value: contracts.SorageContractPin},
	}
	saveReg(sorageReg)

	// Warm Settings health once for all 7 cockpit tools -> compatible!
	for _, toolID := range []domain.ToolID{
		domain.ToolPodway, domain.ToolSanho, domain.ToolMulgae, domain.ToolGaori,
		domain.ToolHaeryong, domain.ToolHaepari, domain.ToolSorage,
	} {
		_ = platformRow(t, local.list(t, string(toolID), wsID), toolID, domain.ToolCompatible)
	}

	concreteHandles := []string{
		hp.installation,
		hpLockReqID,
		hpLockGrantID,
		hpLockKey,
		hpJobKey,
		"canary-e31-pw-7711",
		"canary-e31-gaori-9922",
	}

	hasResolved := func(resp api.CorrelationLinksResponse, tool domain.ToolID, recordID string) bool {
		for _, l := range resp.Links {
			if l.Tool == tool && l.Status == correlation.StatusResolved && (recordID == "" || l.RecordID == recordID) {
				return true
			}
		}
		return false
	}

	// =========================================================================
	// SUBTEST 1: Scenarios 1, 2, 3 (Cold Forward, Backward from Reviews/Resources,
	// Joining Tools Sorage/Haeryong/Channels/Sanho, & Go Watch Stream Handle Sweep)
	// =========================================================================
	recordSubtest("Scenarios1To3ForwardBackwardAndJoiningTools", func(t *testing.T) {
		for _, tool := range domain.ToolIDs() {
			gulHost.cockpitTools.correlation.clearTool(tool)
		}
		sessGetRaw := local.request(t, rpc.SessionServiceGetSessionProcedure, &pb.GetSessionRequest{SessionId: dolgSessID}, http.StatusOK, nil)
		assertE30CleanPayload(t, "local.GetSession", sessGetRaw, false, concreteHandles)

		// --- Scenario 1: Cold Forward Chain from Sessions ---
		mark1 := tel.mark()
		rawCold1 := local.request(t, cockpitCorrelationPath, api.CorrelationRequest{
			Tool: domain.ToolDolgorae, Kind: "session", RecordID: dolgSessID,
			WorkspaceID: wsID, WorktreeRef: mainWTRef, ActiveTool: domain.ToolDolgorae,
		}, http.StatusOK, nil)
		assertE30CleanPayload(t, "s1.local.cold1", rawCold1, false, concreteHandles)
		reqs1, spawns1 := tel.diff(mark1)
		cls1 := e30ClassifyDiff(reqs1, spawns1)

		var resp1 api.CorrelationLinksResponse
		if err := json.Unmarshal(rawCold1, &resp1); err != nil {
			t.Fatal(err)
		}
		if !hasResolved(resp1, domain.ToolPodway, pwActiveMain.ID) {
			t.Fatalf("S1 cold #1 missing live Podway active session %s: %s", pwActiveMain.ID, rawCold1)
		}
		if !hasResolved(resp1, domain.ToolHaeryong, hr.docID) {
			t.Fatalf("S1 cold #1 missing live Haeryong Document %s: %s", hr.docID, rawCold1)
		}
		if !hasResolved(resp1, domain.ToolHaepari, "") {
			t.Fatalf("S1 cold #1 missing live Haepari Lock via Go-core JoinRefs: %s", rawCold1)
		}
		if !hasResolved(resp1, domain.ToolSorage, liveSorage.handoffID) {
			t.Fatalf("S1 cold #1 missing live Sorage Handoff %s: %s", liveSorage.handoffID, rawCold1)
		}
		if !hasResolved(resp1, domain.ToolGaori, gaoriCorrelatedRunID) {
			t.Fatalf("S1 cold #1 missing live Gaori CTXRF run %s: %s", gaoriCorrelatedRunID, rawCold1)
		}
		if !hasResolved(resp1, domain.ToolMulgae, mulgaeRunID) {
			t.Fatalf("S1 cold #1 missing live Mulgae review %s: %s", mulgaeRunID, rawCold1)
		}
		for _, inactiveTool := range []domain.ToolID{
			domain.ToolHaeryong, domain.ToolHaepari, domain.ToolSorage, domain.ToolMulgae, domain.ToolGaori, domain.ToolSanho,
		} {
			if got := cls1[string(inactiveTool)].DomainDataOrReverse; got > 1 {
				t.Fatalf("S1 cold #1 violated <=1 read bound for %s: got %d", inactiveTool, got)
			}
		}

		// Exact Podway 6-session oracle (sel1=4+truncated, sel2=2+4hits, sel3=0, resync=0/1/1).
		gulHost.cockpitTools.correlation.clearTool(domain.ToolPodway)
		pwShowsIn := func(spawns []clirunner.SpawnEvent) (shows, statusCount, archiveCount int) {
			for _, s := range spawns {
				if s.Tool != domain.ToolPodway || s.Targetless {
					continue
				}
				switch s.ReadID {
				case contracts.PodwayContextShowID:
					shows++
				case "status --compact":
					statusCount++
				case "archive list":
					archiveCount++
				}
			}
			return
		}
		taskAnchorReq := api.CorrelationRequest{
			WorkspaceID: wsID, WorktreeRef: mainWTRef, TargetRef: taskRef, IsAnchor: true,
		}
		mPW1 := tel.mark()
		rawPW1 := local.request(t, cockpitCorrelationPath, taskAnchorReq, http.StatusOK, nil)
		assertE30CleanPayload(t, "s1.podway.sel1", rawPW1, false, concreteHandles)
		_, spPW1 := tel.diff(mPW1)
		shows1, st1, ar1 := pwShowsIn(spPW1)
		gulHost.cockpitTools.correlation.mu.Lock()
		auditPW1 := gulHost.cockpitTools.correlation.lastAudit
		gulHost.cockpitTools.correlation.mu.Unlock()
		if shows1 != 4 || auditPW1.PodwayUncachedShows != 4 || !auditPW1.PodwayBudgetTruncated || st1 > 1 || ar1 > 1 {
			t.Fatalf("Podway 6-session oracle sel1 failed: shows=%d st=%d ar=%d audit=%+v", shows1, st1, ar1, auditPW1)
		}
		mPW2 := tel.mark()
		_ = local.request(t, cockpitCorrelationPath, taskAnchorReq, http.StatusOK, nil)
		_, spPW2 := tel.diff(mPW2)
		shows2, st2, ar2 := pwShowsIn(spPW2)
		gulHost.cockpitTools.correlation.mu.Lock()
		auditPW2 := gulHost.cockpitTools.correlation.lastAudit
		gulHost.cockpitTools.correlation.mu.Unlock()
		if shows2 != 2 || auditPW2.PodwayUncachedShows != 2 || auditPW2.PodwayCacheHits != 4 || st2 != 0 || ar2 != 0 {
			t.Fatalf("Podway 6-session oracle sel2 failed: shows=%d st=%d ar=%d audit=%+v", shows2, st2, ar2, auditPW2)
		}
		mPW3 := tel.mark()
		_ = local.request(t, cockpitCorrelationPath, taskAnchorReq, http.StatusOK, nil)
		_, spPW3 := tel.diff(mPW3)
		shows3, st3, ar3 := pwShowsIn(spPW3)
		if shows3 != 0 || st3 != 0 || ar3 != 0 {
			t.Fatalf("Podway 6-session oracle sel3 expected 0/0/0, got %d/%d/%d", shows3, st3, ar3)
		}
		gulHost.cockpitTools.correlation.onWatchResync(domain.ToolPodway)
		mPWR := tel.mark()
		_ = local.request(t, cockpitCorrelationPath, taskAnchorReq, http.StatusOK, nil)
		_, spPWR := tel.diff(mPWR)
		showsR, stR, arR := pwShowsIn(spPWR)
		if showsR != 0 || stR != 1 || arR != 1 {
			t.Fatalf("Podway Watch resync expected 0/1/1, got %d/%d/%d", showsR, stR, arR)
		}

		// --- Scenario 2: Backward Chain from Reviews (Mulgae) AND Resources (Haepari) ---
		rawBackRev := remote.request(t, cockpitCorrelationPath, api.CorrelationRequest{
			Tool: domain.ToolMulgae, Kind: "run", RecordID: mulgaeRunID,
			WorkspaceID: wsID, WorktreeRef: mainWTRef, ActiveTool: domain.ToolMulgae,
		}, http.StatusOK, nil)
		assertE30CleanPayload(t, "s2.backward.reviews", rawBackRev, false, concreteHandles)
		var backRevResp api.CorrelationLinksResponse
		if err := json.Unmarshal(rawBackRev, &backRevResp); err != nil {
			t.Fatal(err)
		}
		if !hasResolved(backRevResp, domain.ToolGaori, gaoriCorrelatedRunID) ||
			!hasResolved(backRevResp, domain.ToolPodway, pwActiveMain.ID) ||
			!hasResolved(backRevResp, domain.ToolDolgorae, dolgSessID) {
			t.Fatalf("S2 backward from Reviews missing Gaori/Podway/Dolgorae: %s", rawBackRev)
		}

		// Passively fetch Haepari jobs.list so hpJobID is indexed, then traverse backward from Resources!
		hpJobsRaw := local.invoke(t, router.Request{Tool: domain.ToolHaepari, Operation: "jobs.list"}, http.StatusOK)
		assertE30CleanPayload(t, "s2.haepari.jobs.list", hpJobsRaw, false, concreteHandles)
		rawBackRes := remote.request(t, cockpitCorrelationPath, api.CorrelationRequest{
			Tool: domain.ToolHaepari, Kind: "job", RecordID: hpJobID,
			WorkspaceID: wsID, WorktreeRef: mainWTRef, ActiveTool: domain.ToolHaepari,
		}, http.StatusOK, nil)
		assertE30CleanPayload(t, "s2.backward.resources", rawBackRes, false, concreteHandles)
		var backResResp api.CorrelationLinksResponse
		if err := json.Unmarshal(rawBackRes, &backResResp); err != nil {
			t.Fatal(err)
		}
		if !hasResolved(backResResp, domain.ToolPodway, pwActiveMain.ID) || !hasResolved(backResResp, domain.ToolDolgorae, dolgSessID) {
			t.Fatalf("S2 backward from Resources job %s missing Podway/Dolgorae: %s", hpJobID, rawBackRes)
		}

		// Commit anchor click-through -> live Sanho application_commit + invariant SANHO_HOME!
		rawCommitAnchor := local.request(t, cockpitCorrelationPath, api.CorrelationRequest{
			WorkspaceID: wsID, WorktreeRef: mainWTRef, TargetRef: commitRef, IsAnchor: true,
		}, http.StatusOK, nil)
		assertE30CleanPayload(t, "s2.commitAnchor", rawCommitAnchor, false, concreteHandles)
		var commitResp api.CorrelationLinksResponse
		if err := json.Unmarshal(rawCommitAnchor, &commitResp); err != nil {
			t.Fatal(err)
		}
		if !hasResolved(commitResp, domain.ToolSanho, sanhoSetup.canonicalID) ||
			!hasResolved(commitResp, domain.ToolDolgorae, dolgSessID) ||
			!hasResolved(commitResp, domain.ToolMulgae, mulgaeRunID) ||
			!hasResolved(commitResp, domain.ToolGaori, gaoriCorrelatedRunID) {
			t.Fatalf("S2 commit anchor missing Sanho/Dolgorae/Mulgae/Gaori: %s", rawCommitAnchor)
		}
		sanhofixture.AssertHomeUnchanged(t, sanhoHomeBeforeGul)

		// --- Scenario 3: Joining Tools (Live Sorage Handoff/Memo/Channel, Live Haeryong K10 Doc/Ver/Job/Draft, Live Sanho) ---
		for _, consoleCall := range []struct{ op, path string }{
			{"library-version", "/api/v1/versions/" + hr.verID},
			{"get-jobs-id", "/api/v1/jobs/" + hr.jobID},
			{"get-drafts", "/api/v1/drafts"},
		} {
			raw := local.request(t, "/gul.v2.Library/Console", map[string]any{"method": "GET", "path": consoleCall.path}, http.StatusOK, nil)
			assertE30CleanPayload(t, "s3.Library."+consoleCall.op, raw, true, concreteHandles)
			if consoleCall.op == "get-drafts" && strings.Contains(string(raw), `"context_refs"`) {
				t.Fatalf("S3 Haeryong Draft read DTO must expose 0 context_refs: %s", raw)
			}
		}
		// Index Channels + Memos passively via live Sorage EPIC-028 UDS reads.
		chListRaw := remote.invokeNoPace(t, router.Request{Tool: domain.ToolSorage, Operation: "channel.list"}, http.StatusOK)
		assertE30CleanPayload(t, "s3.sorage.channel.list", chListRaw, false, concreteHandles)
		memoListRaw := remote.invokeNoPace(t, router.Request{
			Tool: domain.ToolSorage, Operation: "memo.list", Arguments: router.Arguments{Query: map[string]string{"allProjects": "true", "limit": "20"}},
		}, http.StatusOK)
		assertE30CleanPayload(t, "s3.sorage.memo.list", memoListRaw, false, concreteHandles)
		if !strings.Contains(string(memoListRaw), taskRef) {
			t.Fatalf("S3 live Sorage memo.list missing public context_ref %s: %s", taskRef, memoListRaw)
		}

		// Verify live Sorage Handoff -> outgoing Gaori + target-only Channel resolution!
		rawHoLinks := remote.request(t, cockpitCorrelationPath, api.CorrelationRequest{
			Tool: domain.ToolSorage, Kind: "handoff", RecordID: liveSorage.handoffID,
			WorkspaceID: wsID, WorktreeRef: mainWTRef, ActiveTool: domain.ToolSorage,
		}, http.StatusOK, nil)
		assertE30CleanPayload(t, "s3.sorage.handoff.links", rawHoLinks, false, concreteHandles)
		var hoResp api.CorrelationLinksResponse
		if err := json.Unmarshal(rawHoLinks, &hoResp); err != nil {
			t.Fatal(err)
		}
		sawTargetOnlyChan := false
		for _, l := range hoResp.Links {
			if l.Ref == sorageChanRef && l.Status == correlation.StatusResolved && l.TargetOnly && l.RecordID == liveSorage.channelUUID {
				sawTargetOnlyChan = true
			}
		}
		if !sawTargetOnlyChan || !hasResolved(hoResp, domain.ToolGaori, gaoriCorrelatedRunID) {
			t.Fatalf("S3 live Sorage Handoff missing target-only Channel (%t) or live Gaori run: %s", sawTargetOnlyChan, rawHoLinks)
		}

		// Non-vacuous live Go-core JoinRefs proof on LIVE Sorage Handoff carrying ONLY realLockReqRef!
		rawJoinOnly := remote.request(t, cockpitCorrelationPath, api.CorrelationRequest{
			Tool: domain.ToolSorage, Kind: "handoff", RecordID: liveSorage.joinRefOnlyID, ActiveTool: domain.ToolSorage,
		}, http.StatusOK, nil)
		assertE30CleanPayload(t, "s3.remote.joinRefOnly", rawJoinOnly, false, concreteHandles)
		var joinOnlyResp api.CorrelationLinksResponse
		if err := json.Unmarshal(rawJoinOnly, &joinOnlyResp); err != nil {
			t.Fatal(err)
		}
		if !hasResolved(joinOnlyResp, domain.ToolHaepari, "mulgae-review") {
			t.Fatalf("non-vacuous live Go-core JoinRefs proof failed: %s", rawJoinOnly)
		}

		// Task anchor post-visit resolves Haeryong version/job, Haepari job, Sorage memo & handoff, Gaori, Mulgae, Podway.
		rawPost2 := remote.request(t, cockpitCorrelationPath, taskAnchorReq, http.StatusOK, nil)
		assertE30CleanPayload(t, "s3.postVisit.taskAnchor", rawPost2, false, concreteHandles)
		var respPost2 api.CorrelationLinksResponse
		if err := json.Unmarshal(rawPost2, &respPost2); err != nil {
			t.Fatal(err)
		}
		if !hasResolved(respPost2, domain.ToolHaeryong, hr.verID) ||
			!hasResolved(respPost2, domain.ToolHaeryong, hr.jobID) ||
			!hasResolved(respPost2, domain.ToolHaepari, hpJobID) ||
			!hasResolved(respPost2, domain.ToolSorage, liveSorage.memoID) {
			t.Fatalf("S3 post-visit task anchor missing Haeryong ver/job, Haepari job, or live Sorage memo: %s", rawPost2)
		}

		// Go-side Watch stream frame handle scan across Podway, Haepari, Sorage, Gaori (E30-FB-001).
		watchFramesScanned := 0
		for _, spec := range []struct {
			name string
			req  map[string]any
		}{
			{"podway", map[string]any{"tool": "podway", "workspace": wsID, "worktree_ref": mainWTRef}},
			{"haepari", map[string]any{"tool": "haepari"}},
			{"sorage", map[string]any{"tool": "sorage", "focus": "focused"}},
			{"gaori", map[string]any{"tool": "gaori", "workspace": wsID, "worktree_ref": mainWTRef}},
		} {
			for _, br := range []struct {
				label string
				b     platformBrowser
			}{{"local", local}, {"remote", remote}} {
				st := br.b.openCockpitWatch(t, spec.req, 10*time.Second)
				var frame json.RawMessage
				if err := st.decode.Decode(&frame); err == nil && len(frame) > 0 {
					assertE30CleanPayload(t, "watch."+br.label+"."+spec.name, frame, false, concreteHandles)
					watchFramesScanned++
				}
				st.close()
			}
		}
		if watchFramesScanned < 8 {
			t.Fatalf("expected >=8 Go-side Watch frames scanned across 4 tools x 2 ingresses, got %d", watchFramesScanned)
		}

		evidence["scenario_1_to_3"] = map[string]any{
			"pass":                        true,
			"cold1_classification":        cls1,
			"podway_6session_oracle":      map[string]int{"sel1_shows": shows1, "sel2_shows": shows2, "sel3_shows": shows3, "resync_shows": showsR, "resync_status": stR, "resync_archive": arR},
			"s2_backward_reviews_ok":      true,
			"s2_backward_resources_ok":    true,
			"s3_live_sorage_handoff_memo": true,
			"s3_target_only_channel_ok":   true,
			"s3_live_join_refs_only_ok":   true,
			"s3_haeryong_draft_zero_refs": true,
			"s3_sanho_home_unchanged":     true,
			"go_watch_frames_scanned":     watchFramesScanned,
		}
	})

	// =========================================================================
	// SUBTEST 2: Scenario 4 (ALL LIVE: Unreferenced Gaori/Dolgorae/Podway + >187B Gaori Scoped)
	// =========================================================================
	recordSubtest("Scenario4LiveUnreferencedAndOversizedGaori", func(t *testing.T) {
		// 1. Live unreferenced Dolgorae session.
		_ = local.request(t, rpc.SessionServiceGetSessionProcedure, &pb.GetSessionRequest{SessionId: dolgUnrefID}, http.StatusOK, nil)
		rawUnrefDolg := remote.request(t, cockpitCorrelationPath, api.CorrelationRequest{
			Tool: domain.ToolDolgorae, Kind: "session", RecordID: dolgUnrefID, WorkspaceID: wsForeignID, ActiveTool: domain.ToolDolgorae,
		}, http.StatusOK, nil)
		assertE30CleanPayload(t, "s4.dolgorae.unref", rawUnrefDolg, false, concreteHandles)
		var uDolg api.CorrelationLinksResponse
		if err := json.Unmarshal(rawUnrefDolg, &uDolg); err != nil || len(uDolg.Links) != 0 {
			t.Fatalf("S4 live unreferenced Dolgorae expected 0 links, got err=%v links=%+v", err, uDolg.Links)
		}

		// 2. Live unreferenced Podway v0.2.20 session on linkedPaths[0].
		rawUnrefPW := remote.request(t, cockpitCorrelationPath, api.CorrelationRequest{
			Tool: domain.ToolPodway, Kind: "podway_session", RecordID: pwUnrefLinked.ID,
			WorkspaceID: wsID, WorktreeRef: linkedWT0Ref, ActiveTool: domain.ToolPodway,
		}, http.StatusOK, nil)
		assertE30CleanPayload(t, "s4.podway.unref", rawUnrefPW, false, concreteHandles)
		var uPW api.CorrelationLinksResponse
		if err := json.Unmarshal(rawUnrefPW, &uPW); err != nil || len(uPW.Links) != 0 {
			t.Fatalf("S4 live unreferenced Podway expected 0 links, got err=%v links=%+v", err, uPW.Links)
		}

		// 3. Live unreferenced Gaori CTXRF run + live >187B scoped Gaori run (R1-27/R4-18).
		listRaw := remote.invoke(t, router.Request{
			Tool: domain.ToolGaori, Operation: "runs list", Workspace: wsID, WorktreeRef: mainWTRef,
			CLI: &clirunner.ReadParams{Scope: "all", IncludeRunning: true, Limit: 50},
		}, http.StatusOK)
		assertE30CleanPayload(t, "s4.gaori.runs.list", listRaw, false, concreteHandles)

		rawUnrefGaori := remote.request(t, cockpitCorrelationPath, api.CorrelationRequest{
			Tool: domain.ToolGaori, Kind: "run", RecordID: gaoriUnrefID,
			WorkspaceID: wsID, WorktreeRef: mainWTRef, ActiveTool: domain.ToolGaori,
		}, http.StatusOK, nil)
		var uGaori api.CorrelationLinksResponse
		if err := json.Unmarshal(rawUnrefGaori, &uGaori); err != nil || len(uGaori.Links) != 0 {
			t.Fatalf("S4 live unreferenced Gaori expected 0 links, got err=%v links=%+v", err, uGaori.Links)
		}

		rawLongGaori := remote.request(t, cockpitCorrelationPath, api.CorrelationRequest{
			Tool: domain.ToolGaori, Kind: "run", RecordID: gaoriLongID,
			WorkspaceID: wsID, WorktreeRef: mainWTRef, ActiveTool: domain.ToolGaori,
		}, http.StatusOK, nil)
		assertE30CleanPayload(t, "s4.gaori.long", rawLongGaori, false, concreteHandles)
		var longResp api.CorrelationLinksResponse
		if err := json.Unmarshal(rawLongGaori, &longResp); err != nil {
			t.Fatal(err)
		}
		if longResp.SubjectRef != "" {
			t.Fatalf("S4 R1-27 live >187B Gaori run must omit SubjectRef, got %q", longResp.SubjectRef)
		}
		if len(longResp.Links) == 0 {
			t.Fatalf("S4 R1-27 live >187B Gaori run lost caller context_refs links: %s", rawLongGaori)
		}

		evidence["scenario_4_live_unreferenced_and_r1_27"] = map[string]any{
			"pass":                       true,
			"live_gaori_unreferenced":    true,
			"live_gaori_oversized_len":   len(gaoriLongID),
			"live_dolgorae_unreferenced": true,
			"live_podway_unreferenced":   true,
		}
	})

	// =========================================================================
	// SUBTEST 3: Scenario 5 (Foreign / Unregistered Scope / Fail-Closed 400 & 403)
	// =========================================================================
	recordSubtest("Scenario5UnresolvedScopeAndFailClosed", func(t *testing.T) {
		rawS5 := remote.request(t, cockpitCorrelationPath, api.CorrelationRequest{
			Tool: domain.ToolDolgorae, Kind: "session", RecordID: dolgSessID,
			WorkspaceID: wsID, WorktreeRef: mainWTRef, ActiveTool: domain.ToolDolgorae,
		}, http.StatusOK, nil)
		assertE30CleanPayload(t, "s5.outgoing", rawS5, false, concreteHandles)
		var s5Resp api.CorrelationLinksResponse
		if err := json.Unmarshal(rawS5, &s5Resp); err != nil {
			t.Fatal(err)
		}
		sawNotIndexed := false
		for _, l := range s5Resp.Links {
			if l.Ref == foreignDolgoraeRef && l.Status == correlation.StatusUnresolved && l.Reason == correlation.ReasonNotIndexed {
				sawNotIndexed = true
			}
		}
		if !sawNotIndexed {
			t.Fatalf("S5 missing foreign Dolgorae not_indexed badge: %s", rawS5)
		}

		// Live Sorage Handoff with repo-less roadmap anchor -> foreign_scope.
		_ = local.invokeNoPace(t, router.Request{
			Tool: domain.ToolSorage, Operation: "handoff.get", Arguments: router.Arguments{Params: map[string]string{"id": liveSorage.foreignID}},
		}, http.StatusOK)
		rawForeignScope := remote.request(t, cockpitCorrelationPath, api.CorrelationRequest{
			Tool: domain.ToolSorage, Kind: "handoff", RecordID: liveSorage.foreignID, ActiveTool: domain.ToolSorage,
		}, http.StatusOK, nil)
		if !strings.Contains(string(rawForeignScope), `"reason":"foreign_scope"`) {
			t.Fatalf("S5 missing foreign_scope reason on live Sorage repo-less roadmap anchor: %s", rawForeignScope)
		}

		// Short SHA: HTTP 200 (0 domain/CLI spawns) on correlation vs HTTP 400 (0 domain/CLI spawns) on Library Console.
		countNonHealth := func(reqs []e30HTTPRequest) int {
			n := 0
			for _, r := range reqs {
				if r.Tool == domain.ToolDolgorae && (r.Path == "/v2/health" || r.Path == "/v2/capabilities") {
					continue
				}
				n++
			}
			return n
		}
		mShort := tel.mark()
		_ = remote.request(t, cockpitCorrelationPath, api.CorrelationRequest{TargetRef: "aq:git:commit:abc1234", IsAnchor: true}, http.StatusOK, nil)
		hS, spS := tel.diff(mShort)
		if countNonHealth(hS) != 0 || len(spS) != 0 {
			t.Fatalf("S5 short SHA correlation triggered upstream calls: http=%d cli=%d", countNonHealth(hS), len(spS))
		}
		mShortLib := tel.mark()
		_ = remote.request(t, "/gul.v2.Library/Console", map[string]any{
			"method": "GET", "path": "/api/v1/documents?context_ref=" + url.QueryEscape("aq:git:commit:abc1234"),
		}, http.StatusBadRequest, nil)
		hSL, spSL := tel.diff(mShortLib)
		if countNonHealth(hSL) != 0 || len(spSL) != 0 {
			t.Fatalf("S5 short SHA Library Console triggered upstream calls: http=%d cli=%d", countNonHealth(hSL), len(spSL))
		}

		// Unregistered WorktreeRef -> HTTP 403.
		_ = remote.request(t, cockpitCorrelationPath, api.CorrelationRequest{
			WorkspaceID: wsID, WorktreeRef: "aq:git:worktree:" + strings.Repeat("9", 64), TargetRef: taskRef, IsAnchor: true,
		}, http.StatusForbidden, nil)

		// Handle/scope injection -> HTTP 400 (0 upstream calls) on BOTH local & remote.
		for _, ingress := range []struct {
			name string
			b    platformBrowser
		}{{"local", local}, {"remote", remote}} {
			for _, badPayload := range []map[string]any{
				{"scope_id": "forged-scope", "target_ref": taskRef, "is_anchor": true},
				{"installation_id": hp.installation, "target_ref": taskRef, "is_anchor": true},
				{"target_ref": realLockReqRef, "is_anchor": true},
			} {
				mBad := tel.mark()
				_ = ingress.b.request(t, cockpitCorrelationPath, badPayload, http.StatusBadRequest, nil)
				hB, sB := tel.diff(mBad)
				if len(hB) != 0 || len(sB) != 0 {
					t.Fatalf("%s fail-closed 400 payload %v triggered upstream calls: http=%d cli=%d", ingress.name, badPayload, len(hB), len(sB))
				}
			}
		}

		evidence["scenario_5_and_fail_closed"] = map[string]any{
			"pass":                         true,
			"foreign_dolgorae_not_indexed": true,
			"foreign_scope_verified":       true,
			"short_sha_corr_200_0_spawns":  true,
			"short_sha_lib_400_0_spawns":   true,
			"unregistered_worktree_403":    true,
			"handle_scope_injection_400":   true,
		}
	})

	// =========================================================================
	// SUBTEST 4: Scenario 6 (Live Filters, E30-FB-003 5-Worktree Concurrency Caps,
	// Mulgae Floors, 62s Idle Window, & Fail-Closed Trigger Diffs)
	// =========================================================================
	recordSubtest("Scenario6Filters5WorktreeConcurrencyCadenceAndIdle", func(t *testing.T) {
		// 1. Live Dolgorae ?context_ref= + Workspace filter.
		rawDolgFilt := local.request(t, rpc.SessionServiceListSessionsProcedure, &pb.ListSessionsRequest{
			WorkspaceId: &wsID, ContextRef: &pwActiveRef,
		}, http.StatusOK, nil)
		assertE30CleanPayload(t, "s6.dolgorae.filter", rawDolgFilt, false, concreteHandles)
		if !strings.Contains(string(rawDolgFilt), dolgSessID) || strings.Contains(string(rawDolgFilt), dolgUnrefID) {
			t.Fatalf("S6 live Dolgorae filter mismatch: %s", rawDolgFilt)
		}

		// 2. Live Haeryong K10 ?context_ref= filter on Documents AND Jobs.
		for _, item := range []struct{ op, path, wantID string }{
			{"library-documents", "/api/v1/documents?context_ref=" + url.QueryEscape(taskRef), hr.docID},
			{"get-jobs", "/api/v1/jobs?context_ref=" + url.QueryEscape(taskRef), hr.jobID},
		} {
			rawHrFilt := remote.request(t, "/gul.v2.Library/Console", map[string]any{"method": "GET", "path": item.path}, http.StatusOK, nil)
			assertE30CleanPayload(t, "s6.haeryong.filter."+item.op, rawHrFilt, true, concreteHandles)
			if !strings.Contains(string(rawHrFilt), item.wantID) {
				t.Fatalf("S6 live Haeryong %s filter missing %s: %s", item.op, item.wantID, rawHrFilt)
			}
		}

		// 3. Live Gaori CTXRF `runs list --context-ref` filter (ZERO fixtures!).
		rawGaoriFilt := remote.invoke(t, router.Request{
			Tool: domain.ToolGaori, Operation: "runs list", Workspace: wsID, WorktreeRef: mainWTRef,
			CLI: &clirunner.ReadParams{Scope: "all", IncludeRunning: true, Limit: 50, ContextRef: pwActiveRef},
		}, http.StatusOK)
		assertE30CleanPayload(t, "s6.gaori.filter", rawGaoriFilt, false, concreteHandles)
		var gFiltDoc struct {
			Data struct {
				Runs []struct {
					NativeID string `json:"native_id"`
				} `json:"runs"`
			} `json:"data"`
		}
		if err := json.Unmarshal(rawGaoriFilt, &gFiltDoc); err != nil {
			t.Fatalf("S6 live Gaori CTXRF filter decode: %v (%s)", err, rawGaoriFilt)
		}
		var gFiltIDs []string
		for _, r := range gFiltDoc.Data.Runs {
			gFiltIDs = append(gFiltIDs, r.NativeID)
		}
		if !slices.Contains(gFiltIDs, gaoriCorrelatedRunID) || slices.Contains(gFiltIDs, gaoriUnrefID) {
			t.Fatalf("S6 live Gaori CTXRF filter mismatch (got=%v want=%s without=%s): %s", gFiltIDs, gaoriCorrelatedRunID, gaoriUnrefID, rawGaoriFilt)
		}

		// 4. E30-FB-003: Live >=5 Distinct Worktree Concurrency Caps (Podway 4 / Sanho 2)!
		// Issue distinct authenticated browser sessions so per-session HTTP rate limits
		// do not throttle simultaneous multi-worktree contention at clirunner.Runner.
		newSessionBrowser := func() platformBrowser {
			sess, err := gulHost.Boundary.Sessions.Issue(t.Context(), subject)
			if err != nil {
				t.Fatalf("issue concurrent browser session: %v", err)
			}
			concClient := *local.client
			concClient.Timeout = 60 * time.Second
			return platformBrowser{
				base:          local.base,
				origin:        local.origin,
				client:        &concClient,
				session:       sess,
				boundaryClock: local.boundaryClock,
			}
		}

		mConcPW := tel.mark()
		startPW := make(chan struct{})
		var wgPW sync.WaitGroup
		for _, wt := range allWTRefs[:5] {
			for _, op := range []string{"status --compact", "archive list"} {
				br := newSessionBrowser()
				wgPW.Add(1)
				go func(b platformBrowser, worktree, operation string) {
					defer wgPW.Done()
					<-startPW
					_ = b.invokeNoPace(t, router.Request{
						Tool: domain.ToolPodway, Operation: operation, Workspace: wsID, WorktreeRef: worktree,
					}, http.StatusOK)
				}(br, wt, op)
			}
		}
		close(startPW)
		wgPW.Wait()
		_, spConcPW := tel.diff(mConcPW)
		pwDistinctWTs := map[string]bool{}
		for _, s := range spConcPW {
			if s.Tool == domain.ToolPodway && !s.Targetless && s.WorktreeDir != "" {
				pwDistinctWTs[s.WorktreeDir] = true
			}
		}
		pwOver, pwPerWT := e30MaxIntervalConcurrency(spConcPW, domain.ToolPodway)
		if len(pwDistinctWTs) < 5 {
			t.Fatalf("E30-FB-003 Podway expected >=5 distinct live worktrees dispatched, got %d", len(pwDistinctWTs))
		}
		if pwOver < 2 || pwOver > 4 || pwPerWT > 1 {
			t.Fatalf("E30-FB-003 Podway expected concurrent multi-WT execution within §6.8 cap (2..4 overall / <=1 per-wt): overall=%d perWT=%d", pwOver, pwPerWT)
		}

		mConcSH := tel.mark()
		startSH := make(chan struct{})
		var wgSH sync.WaitGroup
		for _, wt := range allWTRefs[:5] {
			for _, op := range []string{"status", "log"} {
				br := newSessionBrowser()
				wgSH.Add(1)
				go func(b platformBrowser, worktree, operation string) {
					defer wgSH.Done()
					<-startSH
					_ = b.invokeNoPace(t, router.Request{
						Tool: domain.ToolSanho, Operation: operation, Workspace: wsID, WorktreeRef: worktree,
					}, http.StatusOK)
				}(br, wt, op)
			}
		}
		close(startSH)
		wgSH.Wait()
		_, spConcSH := tel.diff(mConcSH)
		shDistinctWTs := map[string]bool{}
		for _, s := range spConcSH {
			if s.Tool == domain.ToolSanho && !s.Targetless && s.WorktreeDir != "" {
				shDistinctWTs[s.WorktreeDir] = true
			}
		}
		shOver, shPerWT := e30MaxIntervalConcurrency(spConcSH, domain.ToolSanho)
		if len(shDistinctWTs) < 5 {
			t.Fatalf("E30-FB-003 Sanho expected >=5 distinct live worktrees dispatched, got %d", len(shDistinctWTs))
		}
		if shOver < 2 || shOver > 2 || shPerWT > 1 {
			t.Fatalf("E30-FB-003 Sanho expected live peak 2 overall / <=1 per-wt across 5 WTs: overall=%d perWT=%d", shOver, shPerWT)
		}
		t.Logf("E30-FB-003 5-worktree live concurrency: Podway %d/%d across %d WTs (cap 4/1); Sanho %d/%d across %d WTs (cap 2/1)",
			pwOver, pwPerWT, len(pwDistinctWTs), shOver, shPerWT, len(shDistinctWTs))

		// 5. Live Mulgae 10s (`status`) and 30s (`runs list`) cadence floors.
		gulHost.cockpitTools.mulgae.purge()
		mMg := tel.mark()
		for range 2 {
			_ = local.invokeNoPace(t, router.Request{
				Tool: domain.ToolMulgae, Operation: "runs list", Workspace: wsID, CLI: &clirunner.ReadParams{Limit: 20},
			}, http.StatusOK)
		}
		for range 2 {
			_ = local.invokeNoPace(t, router.Request{
				Tool: domain.ToolMulgae, Operation: "status", Workspace: wsID, CLI: &clirunner.ReadParams{RunID: mulgaeRunID},
			}, http.StatusOK)
		}
		_, spMg := tel.diff(mMg)
		mgListSpawns, mgStatusSpawns := 0, 0
		for _, s := range spMg {
			if s.Tool == domain.ToolMulgae && !s.Targetless {
				if s.ReadID == "runs list" {
					mgListSpawns++
				} else if s.ReadID == "status" {
					mgStatusSpawns++
				}
			}
		}
		if mgListSpawns != 1 || mgStatusSpawns != 1 {
			t.Fatalf("Mulgae §6.8 floors failed: runs_list=%d status=%d (want 1/1)", mgListSpawns, mgStatusSpawns)
		}

		// 6. 62s Go Idle Window (2x 30s Mulgae floor) with active Podway Watch positive control.
		watchStream := local.openCockpitWatch(t, map[string]any{
			"tool": "podway", "workspace": wsID, "worktree_ref": mainWTRef,
		}, 70*time.Second)
		time.Sleep(1 * time.Second)
		mIdle := tel.mark()
		t.Log("Scenario 6: holding 62s Go idle window with active Podway Watch positive control...")
		time.Sleep(62 * time.Second)
		watchStream.close()
		hIdle, sIdle := tel.diff(mIdle)
		idleTable := e30ClassifyDiff(hIdle, sIdle)

		if idleTable[string(domain.ToolPodway)].DomainDataOrReverse == 0 {
			t.Fatalf("positive control failed: active Podway Watch recorded 0 reads in 62s idle window: %+v", idleTable)
		}
		for _, inactive := range []domain.ToolID{
			domain.ToolDolgorae, domain.ToolHaeryong, domain.ToolHaepari, domain.ToolSorage,
			domain.ToolMulgae, domain.ToolGaori, domain.ToolSanho,
		} {
			if got := idleTable[string(inactive)].DomainDataOrReverse; got != 0 {
				t.Fatalf("62s idle window violated 0 inactive domain polls for %s: got %d (%+v)", inactive, got, idleTable)
			}
		}

		// 7. E30-FB-002: Fail-closed per-trigger diff assertions!
		measureTrigger := func(fn func()) map[string]e30ToolBreakdown {
			time.Sleep(150 * time.Millisecond)
			m := tel.mark()
			fn()
			time.Sleep(150 * time.Millisecond)
			hr, sr := tel.diff(m)
			return e30ClassifyDiff(hr, sr)
		}
		selDiff := measureTrigger(func() {
			_ = local.request(t, cockpitCorrelationPath, api.CorrelationRequest{
				Tool: domain.ToolDolgorae, Kind: "session", RecordID: dolgSessID,
				WorkspaceID: wsID, WorktreeRef: mainWTRef, ActiveTool: domain.ToolDolgorae,
			}, http.StatusOK, nil)
		})
		anchorDiff := measureTrigger(func() {
			_ = local.request(t, cockpitCorrelationPath, api.CorrelationRequest{
				WorkspaceID: wsID, WorktreeRef: mainWTRef, TargetRef: epicRef, IsAnchor: true,
			}, http.StatusOK, nil)
		})
		resyncRevDiff := measureTrigger(func() {
			gulHost.cockpitTools.correlation.onWatchResync(domain.ToolMulgae)
		})
		resyncChkDiff := measureTrigger(func() {
			gulHost.cockpitTools.correlation.onWatchResync(domain.ToolGaori)
		})

		// Fail-closed assertions on trigger_diffs (E30-FB-002):
		for label, diffMap := range map[string]map[string]e30ToolBreakdown{
			"record_selection": selDiff,
			"anchor_click":     anchorDiff,
		} {
			for _, nonPodway := range []domain.ToolID{
				domain.ToolDolgorae, domain.ToolHaeryong, domain.ToolHaepari, domain.ToolSorage,
				domain.ToolMulgae, domain.ToolGaori, domain.ToolSanho,
			} {
				if got := diffMap[string(nonPodway)].DomainDataOrReverse; got > 1 {
					t.Fatalf("trigger_diffs[%s] violated <=1 read bound for %s: got %d", label, nonPodway, got)
				}
			}
		}
		for label, diffMap := range map[string]map[string]e30ToolBreakdown{
			"watch_resync_reviews": resyncRevDiff,
			"watch_resync_checks":  resyncChkDiff,
		} {
			for toolName, br := range diffMap {
				if br.DomainDataOrReverse != 0 {
					t.Fatalf("trigger_diffs[%s] unexpectedly triggered %d domain reads for %s", label, br.DomainDataOrReverse, toolName)
				}
			}
		}

		evidence["scenario_6_filters_concurrency_cadence_and_idle"] = map[string]any{
			"pass":                         true,
			"dolgorae_live_filter_ok":      true,
			"gaori_live_filter_ok":         true,
			"haeryong_docs_jobs_filter_ok": true,
			"podway_5wt_concurrency":       map[string]int{"distinct_worktrees": len(pwDistinctWTs), "max_overall": pwOver, "max_per_worktree": pwPerWT, "cap_overall": 4, "cap_per_worktree": 1},
			"sanho_5wt_concurrency":        map[string]int{"distinct_worktrees": len(shDistinctWTs), "max_overall": shOver, "max_per_worktree": shPerWT, "cap_overall": 2, "cap_per_worktree": 1},
			"mulgae_floor_spawns":          map[string]int{"runs_list_30s": mgListSpawns, "status_10s": mgStatusSpawns},
			"go_idle_window_seconds":       62,
			"go_idle_classification_table": idleTable,
			"trigger_diffs": map[string]any{
				"record_selection":     selDiff,
				"anchor_click":         anchorDiff,
				"watch_resync_reviews": resyncRevDiff,
				"watch_resync_checks":  resyncChkDiff,
			},
		}
	})

	// =========================================================================
	// SUBTEST 5: Scenario 7 (Bounds >16 Pre-Effect Refusal on 6 Producers,
	// 14 Explicit + Ambient D37 Overflow in Dolgorae & Mulgae, D11 Digest Invariance)
	// =========================================================================
	recordSubtest("Scenario7BoundsOverflowAndIdentityInvariance", func(t *testing.T) {
		over17 := make([]string, 17)
		for i := range over17 {
			idx := i
			if i == 16 {
				idx = 0 // duplicate to prove pre-dedup cap enforcement (§7.5)
			}
			over17[i] = fmt.Sprintf("aq:aquarium:task:E31-S7-%02d", idx)
		}

		// 1a. Dolgorae >16 explicit refs (pre-effect fail-closed) + body+Aquarium-Context 16-ref cap (§5.3).
		beforeDolgList, err := dolg.client.ListSessions(t.Context(), dolgoraev2.ListSessionsFilter{})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := dolg.client.CreateSession(t.Context(), dolgoraev2.CreateSessionRequest{
			Workspace: wsForeign, Driver: "codex-app", Access: "read_only", ContextRefs: over17,
		}); err == nil {
			t.Fatal("S7 Dolgorae accepted >16 explicit refs; expected fail-closed error")
		}
		// Also test Dolgorae body (10) + Aquarium-Context header (7) = 17 -> HTTP 4xx!
		{
			udsHTTP := e31NewUDSHTTPClient(dolg.realSocket)
			body10, _ := json.Marshal(map[string]any{
				"workspace": wsForeign, "driver": "codex-app", "access": "read_only", "context_refs": over17[:10],
			})
			req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, "http://localhost/v2/sessions", bytes.NewReader(body10))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Aquarium-Context", strings.Join(over17[10:17], ","))
			resp, err := udsHTTP.Do(req)
			if err != nil {
				t.Fatalf("Dolgorae body+header >16 probe: %v", err)
			}
			_, _ = io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode < 400 || resp.StatusCode >= 500 {
				t.Fatalf("S7/§5.3 Dolgorae body+header >16 expected 4xx, got %d", resp.StatusCode)
			}
		}
		afterDolgList, err := dolg.client.ListSessions(t.Context(), dolgoraev2.ListSessionsFilter{})
		if err != nil {
			t.Fatal(err)
		}
		if len(afterDolgList) != len(beforeDolgList) {
			t.Fatalf("S7 Dolgorae >16 created side-effect session: %d -> %d", len(beforeDolgList), len(afterDolgList))
		}

		// 1b. H1: Podway v0.2.20 >16 explicit refs pre-effect fail-closed with valid CLI syntax
		// (`start --preset sw-dev-v3 --task ...`) + exact cap error + no session created + <=16 positive control.
		{
			pwScratch := filepath.Join(root, "pw-s7-over16")
			if err := os.MkdirAll(pwScratch, 0o700); err != nil {
				t.Fatal(err)
			}
			platformFixtureGit(t, pwScratch, root, "init", "-q")
			podFx.Init(t, pwScratch)
			pwEnv := []string{
				"PATH=/usr/bin:/bin",
				"HOME=" + filepath.Join(podFx.Root, "home"),
				"TMPDIR=" + root,
				"XDG_CONFIG_HOME=" + filepath.Join(podFx.Root, "xdg-cfg"),
				"XDG_DATA_HOME=" + filepath.Join(podFx.Root, "xdg-data"),
				"XDG_CACHE_HOME=" + filepath.Join(podFx.Root, "xdg-cache"),
			}
			runPW := func(args ...string) ([]byte, error) {
				cmd := exec.CommandContext(t.Context(), packets.Podway, args...)
				cmd.Dir = pwScratch
				cmd.Env = pwEnv
				return cmd.CombinedOutput()
			}
			args := []string{"start", "--preset", "sw-dev-v3", "--task", "Should Fail >16", "--idempotency-key", "pw-s7-over16"}
			for _, ref := range over17 {
				args = append(args, "--context-ref", ref)
			}
			args = append(args, "--json")
			out, err := runPW(args...)
			if err == nil {
				t.Fatalf("S7 Podway v0.2.20 accepted >16 explicit refs: %s", out)
			}
			if !strings.Contains(strings.ToLower(string(out)), "exceed the maximum of 16") {
				t.Fatalf("S7 Podway v0.2.20 >16 failed for unexpected reason (want 'exceed the maximum of 16'): %s", out)
			}
			// Verify zero side-effect session was created in pwScratch.
			stOut, stErr := runPW("status", "--json")
			if stErr == nil && strings.Contains(string(stOut), `"Should Fail >16"`) {
				t.Fatalf("S7 Podway v0.2.20 >16 created side-effect session: %s", stOut)
			}
			// Positive control: exact same valid command with 16 explicit refs succeeds!
			okArgs := []string{"start", "--preset", "sw-dev-v3", "--task", "Control 16 Refs", "--idempotency-key", "pw-s7-ok16"}
			for i := range 16 {
				okArgs = append(okArgs, "--context-ref", fmt.Sprintf("aq:aquarium:task:E31-PW-OK-%02d", i))
			}
			okArgs = append(okArgs, "--json")
			if okOut, okErr := runPW(okArgs...); okErr != nil {
				t.Fatalf("S7 Podway v0.2.20 <=16 positive control failed: %v\n%s", okErr, okOut)
			}
		}

		// 1c. Gaori CTXRF >16 explicit refs pre-effect fail-closed.
		{
			runsDir := filepath.Join(wsMain, ".gaori", "runs", "standalone")
			beforeG, err := os.ReadDir(runsDir)
			if err != nil {
				t.Fatal(err)
			}
			args := []string{"run", "ok-check"}
			for _, ref := range over17 {
				args = append(args, "--context-ref", ref)
			}
			args = append(args, "--json", "--repo", wsMain)
			if out, err := checks.Command(t, gaoriEnv, packets.Gaori, args...).CombinedOutput(); err == nil {
				t.Fatalf("S7 Gaori CTXRF accepted >16 explicit refs: %s", out)
			}
			afterG, err := os.ReadDir(runsDir)
			if err != nil {
				t.Fatal(err)
			}
			if len(afterG) != len(beforeG) {
				t.Fatalf("S7 Gaori >16 created domain side effect: %d -> %d", len(beforeG), len(afterG))
			}
		}

		// 1d. Sorage EPIC-028 >16 explicit refs (already verified 422 on JSON handoff & UDS memo; verify 0 records stored).
		{
			hList := remote.invokeNoPace(t, router.Request{Tool: domain.ToolSorage, Operation: "handoff.list", Arguments: router.Arguments{Query: map[string]string{"limit": "50"}}}, http.StatusOK)
			mList := remote.invokeNoPace(t, router.Request{Tool: domain.ToolSorage, Operation: "memo.list", Arguments: router.Arguments{Query: map[string]string{"allProjects": "true", "limit": "50"}}}, http.StatusOK)
			if strings.Contains(string(hList), "E31-T2-OVER16") || strings.Contains(string(mList), "E31-T2-OVER16") {
				t.Fatalf("S7 Sorage >16 rejected record persisted")
			}
		}

		// 1e. M2: Haeryong K10 >16 explicit refs AND combined body+Aquarium-Context >16
		// against a REAL sealed upload_id, plus a 16-ref (10 body + 6 header) positive control!
		{
			hrTool := domain.ToolRegistration{
				ID: domain.ToolHaeryong, Enabled: true, Remote: true,
				Locator: domain.ToolLocator{Kind: domain.LocatorRoot, Path: hr.realRoot, Profile: "e30"},
				Pin:     domain.ToolPin{Kind: domain.PinDigest, Value: contracts.HaeryongSchemaPin},
			}
			hrRegClient, err := serviceclient.HaeryongK2Registration(hrTool)
			if err != nil {
				t.Fatal(err)
			}
			directHR, err := serviceclient.Connect(t.Context(), hrRegClient)
			if err != nil {
				t.Fatal(err)
			}
			defer directHR.CloseIdleConnections()

			var caps struct {
				Unfiled string `json:"unfiled_project_id"`
			}
			e30HaeryongUDSCall(t, directHR, "library-capabilities", serviceclient.Request{}, &caps, http.StatusOK)

			// Upload and seal a REAL valid upload_id so rejection proves >16 ref validation (not missing upload_id).
			html := `<!doctype html><html><head><meta charset="utf-8"><title>S7 Cap Probe</title></head><body><h1>S7 Cap Probe</h1></body></html>`
			upCreate, _ := json.Marshal(map[string]any{
				"purpose": "result", "input_mode": "file", "selection_name": "index.html",
				"target": map[string]any{"project_id": caps.Unfiled, "document_id": nil},
			})
			var up struct {
				ID             string `json:"upload_id"`
				TransportEntry string `json:"transport_entry"`
			}
			e30HaeryongUDSCall(t, directHR, "post-uploads", serviceclient.Request{
				Body: io.NopCloser(bytes.NewReader(upCreate)), ContentLength: new(int64(len(upCreate))),
				TrustedHeader: http.Header{"Content-Type": {"application/json"}, "Idempotency-Key": {uuid.NewString()}},
			}, &up, http.StatusCreated)
			e30HaeryongUDSCall(t, directHR, "upload-entry-put", serviceclient.Request{
				Params: map[string]string{"id": up.ID}, Query: url.Values{"path": {up.TransportEntry}, "kind": {"file"}},
				TrustedHeader: http.Header{"Content-Type": {"application/octet-stream"}},
				Header: http.Header{
					"Haeryong-Upload-Offset":       {"0"},
					"Haeryong-Upload-Chunk-SHA256": {strings.TrimPrefix(contracts.RawDigest([]byte(html)), "sha256:")},
					"Haeryong-Upload-Length":       {strconv.Itoa(len(html))},
					"Haeryong-Upload-Final":        {"true"},
				},
				Body: io.NopCloser(strings.NewReader(html)), ContentLength: new(int64(len(html))),
			}, new(map[string]any), http.StatusOK, http.StatusCreated)
			var upDetail struct {
				Checkpoint json.RawMessage `json:"checkpoint"`
				State      string          `json:"state"`
			}
			e30HaeryongUDSCall(t, directHR, "get-uploads-id", serviceclient.Request{Params: map[string]string{"id": up.ID}}, &upDetail, http.StatusOK)
			var cp struct {
				Generation uint64 `json:"generation"`
				Inventory  string `json:"inventory_sha256"`
				Accepted   string `json:"accepted_bytes"`
				Complete   bool   `json:"complete_input"`
			}
			_ = json.Unmarshal(upDetail.Checkpoint, &cp)
			cp.Generation++
			cp.Complete = true
			completeBody, _ := json.Marshal(map[string]any{"checkpoint": cp})
			e30HaeryongUDSCall(t, directHR, "post-uploads-id-complete", serviceclient.Request{
				Params: map[string]string{"id": up.ID}, Body: io.NopCloser(bytes.NewReader(completeBody)),
				ContentLength: new(int64(len(completeBody))),
				TrustedHeader: http.Header{"Content-Type": {"application/json"}, "Idempotency-Key": {up.ID}},
			}, new(map[string]any), http.StatusOK, http.StatusAccepted)
			sealDeadline := time.Now().Add(30 * time.Second)
			for upDetail.State != "sealed" && time.Now().Before(sealDeadline) {
				time.Sleep(25 * time.Millisecond)
				e30HaeryongUDSCall(t, directHR, "get-uploads-id", serviceclient.Request{Params: map[string]string{"id": up.ID}}, &upDetail, http.StatusOK)
			}
			if upDetail.State != "sealed" {
				t.Fatalf("S7 Haeryong upload %s did not reach sealed state within 30s (state=%s)", up.ID, upDetail.State)
			}

			var beforeJobs struct {
				Items []map[string]any `json:"items"`
			}
			e30HaeryongUDSCall(t, directHR, "get-jobs", serviceclient.Request{}, &beforeJobs, http.StatusOK)

			rawHRUDS := e31NewUDSHTTPClient(hr.realSock)
			postHRImport := func(bodyRefs []string, headerRefs []string, title string) (int, []byte) {
				payload, _ := json.Marshal(map[string]any{
					"upload_id":    up.ID,
					"document_id":  nil,
					"context_refs": bodyRefs,
					"metadata":     map[string]any{"document": map[string]string{"title": title}},
				})
				req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "http://localhost/api/v1/imports", bytes.NewReader(payload))
				if err != nil {
					t.Fatal(err)
				}
				req.Header.Set("Aquarium-Principal-Ref", "gul-session:e31-s7")
				req.Header.Set("Aquarium-Origin", "local")
				req.Header.Set("Aquarium-Client", "gul/0.2.0")
				req.Header.Set("Aquarium-Actor", "user")
				req.Header.Set("Aquarium-Actor-Via", "gul")
				req.Header.Set("Aquarium-Auth-Strength", "session")
				req.Header.Set("Aquarium-Request-Id", uuid.NewString())
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("Idempotency-Key", uuid.NewString())
				if len(headerRefs) > 0 {
					req.Header.Set("Aquarium-Context", strings.Join(headerRefs, ", "))
				}
				resp, err := rawHRUDS.Do(req)
				if err != nil {
					t.Fatalf("S7 Haeryong post-imports (%s): %v", title, err)
				}
				raw, _ := io.ReadAll(resp.Body)
				_ = resp.Body.Close()
				return resp.StatusCode, raw
			}

			// Case 1: 17 explicit body refs against valid sealed upload_id -> HTTP 400 (NOT 404).
			st17, raw17 := postHRImport(over17, nil, "Should Fail 17 Body")
			if st17 != http.StatusBadRequest {
				t.Fatalf("S7 Haeryong 17 body refs expected HTTP 400, got %d body=%s", st17, raw17)
			}
			// Case 2: §5.3 combined body (10) + Aquarium-Context header (7) = 17 > 16 -> HTTP 400.
			hdr7 := make([]string, 7)
			for i := range hdr7 {
				hdr7[i] = fmt.Sprintf("aq:aquarium:task:E31-HR-HDR-%02d", i)
			}
			stComb, rawComb := postHRImport(over17[:10], hdr7, "Should Fail 10+7 Combined")
			if stComb != http.StatusBadRequest {
				t.Fatalf("S7 Haeryong 10 body + 7 Aquarium-Context expected HTTP 400, got %d body=%s", stComb, rawComb)
			}
			var afterRejectJobs struct {
				Items []map[string]any `json:"items"`
			}
			e30HaeryongUDSCall(t, directHR, "get-jobs", serviceclient.Request{}, &afterRejectJobs, http.StatusOK)
			if len(afterRejectJobs.Items) != len(beforeJobs.Items) {
				t.Fatalf("S7 Haeryong >16 created side-effect job: %d -> %d", len(beforeJobs.Items), len(afterRejectJobs.Items))
			}

			// Positive control: exact same sealed upload_id with 10 body + 6 Aquarium-Context = 16 succeeds!
			stOk, rawOk := postHRImport(over17[:10], hdr7[:6], "S7 Control 10+6 Combined")
			if stOk != http.StatusOK && stOk != http.StatusCreated && stOk != http.StatusAccepted {
				t.Fatalf("S7 Haeryong 10 body + 6 Aquarium-Context positive control failed: status=%d body=%s", stOk, rawOk)
			}
		}

		// Release our pre-acquired mulgae-review lock using ticket ID (hpLockReqID)
		// so Mulgae S7 sub-checks acquire mulgae-review immediately instead of waiting on lease expiry.
		if hpLockReqID != "" {
			if out, relErr := hp.cliRaw("lock", "release", hpLockReqID, "--force", "--reason", "e31-s7", "--json"); relErr != nil {
				t.Logf("note: lock release %s returned %v (%s); trying grant ID fallback", hpLockReqID, relErr, out)
				if hpLockGrantID != "" {
					_, _ = hp.cliRaw("lock", "release", hpLockGrantID, "--force", "--reason", "e31-s7", "--json")
				}
			}
		}

		// 1f. Mulgae EPIC-022 >14 explicit refs (15 and 17 incl. duplicate) fail-closed before creating a run.
		for _, nRefs := range []int{15, 17} {
			args := []string{"review", "--head", "--roles", "logic", "--output", "json"}
			for _, ref := range over17[:nRefs] {
				args = append(args, "--context-ref", ref)
			}
			out, stderr, code := mgEnv.runMulgae(t, hp, wsMain, args...)
			if code == 0 {
				t.Fatalf("S7 Mulgae accepted %d explicit refs (>14 limit): out=%s stderr=%s", nRefs, out, stderr)
			}
		}

		// 2a. H2 / D37 Dolgorae 16 stored explicit refs -> exports own 2 refs (root-session + session)
		// plus at most 14 others (exact 16 total, strictly truncating 2 of the 16 stored refs)!
		{
			refs16 := make([]string, 16)
			for i := range refs16 {
				refs16[i] = fmt.Sprintf("aq:aquarium:task:E31-D37-D-%02d", i)
			}
			d37Snap, err := dolg.client.CreateSession(t.Context(), dolgoraev2.CreateSessionRequest{
				Workspace: wsForeign, Driver: "codex-app", Access: "read_only", ContextRefs: refs16,
			})
			if err != nil {
				t.Fatalf("S7 Dolgorae 16 explicit refs CreateSession: %v", err)
			}
			// Submit a turn so Dolgorae spawns fake-codex and exports AQUARIUM_CONTEXT!
			_, err = dolg.client.SubmitTurn(t.Context(), d37Snap.SessionID, dolgoraev2.SubmitTurnRequest{
				Text: "E31-T2 D37 AQUARIUM_CONTEXT probe",
			})
			if err != nil {
				t.Fatalf("S7 Dolgorae SubmitTurn for D37 probe: %v", err)
			}
			// Wait up to 5s for fake-codex to log AQUARIUM_CONTEXT containing d37Snap.SessionID.
			var exportedRefs []string
			wantSelf := "aq:dolgorae:session:" + d37Snap.SessionID
			wantRoot := "aq:dolgorae:root-session:" + d37Snap.SessionID
			deadline := time.Now().Add(5 * time.Second)
			for time.Now().Before(deadline) {
				if raw, rerr := os.ReadFile(dolg.ctxLogPath); rerr == nil {
					for line := range strings.Lines(string(raw)) {
						if !strings.Contains(line, d37Snap.SessionID) {
							continue
						}
						var row struct {
							AquariumContext string `json:"aquarium_context"`
						}
						if json.Unmarshal([]byte(line), &row) == nil && row.AquariumContext != "" {
							var env struct {
								Refs []string `json:"refs"`
							}
							if json.Unmarshal([]byte(row.AquariumContext), &env) == nil {
								exportedRefs = env.Refs
								break
							}
						}
					}
				}
				if len(exportedRefs) > 0 {
					break
				}
				time.Sleep(50 * time.Millisecond)
			}
			if len(exportedRefs) == 0 {
				t.Fatalf("S7 D37 Dolgorae fake-codex did not record AQUARIUM_CONTEXT for session %s", d37Snap.SessionID)
			}
			nonSelfCount := 0
			for _, r := range exportedRefs {
				if slices.Contains(refs16, r) {
					nonSelfCount++
				}
			}
			if len(exportedRefs) != 16 || !slices.Contains(exportedRefs, wantSelf) || !slices.Contains(exportedRefs, wantRoot) || nonSelfCount != 14 {
				t.Fatalf("S7 D37 Dolgorae AQUARIUM_CONTEXT expected own-2 + exact 14 truncated others (total 16), got len=%d nonSelf=%d refs=%v",
					len(exportedRefs), nonSelfCount, exportedRefs)
			}
		}

		// 2b. H2 / D37 Mulgae 14 explicit refs + ambient AQUARIUM_CONTEXT overflow (4 extra -> 18 total):
		// Verify exact 16 stored refs (14 explicit + 2 ambient), exact "entries_dropped; dropped 2" diagnostic,
		// AND live Haepari lock attribution preserving project + run refs while truncating trailing overflow!
		var mulgaeD37RunID string
		var mulgaeD37DiagFound bool
		var mulgaeD37LockAttrVerified bool
		{
			enteredD37 := filepath.Join(root, "d37-e")
			releaseD37 := filepath.Join(root, "d37-r")
			grokD37 := mgEnv.installGrok(t, "grok-e31-d37", e27GrokConfig{
				Mode:         "success",
				EnteredFile:  enteredD37,
				ReleaseFile:  releaseD37,
				FindingTitle: "E31-T2 D37 Overflow Finding",
				ReportNote:   "E31-T2 D37 lock attribution probe completed.",
			})
			wsD37 := mgEnv.initGitProject(t, hp, "ws-d37-mulgae", grokD37)
			wsD37File, err := os.Open(wsD37)
			if err != nil {
				t.Fatal(err)
			}
			wsD37Inv, err := anchors.ListWorktrees(t.Context(), wsD37File)
			_ = wsD37File.Close()
			if err != nil {
				t.Fatalf("ListWorktrees wsD37: %v", err)
			}
			wsD37RepoRef := string(wsD37Inv.Repo)

			refs14 := make([]string, 14)
			for i := range refs14 {
				refs14[i] = fmt.Sprintf("aq:aquarium:task:E31-D37-M-%02d", i)
			}
			ambRefs := []string{
				"aq:aquarium:task:E31-D37-AMB-01",
				"aq:aquarium:task:E31-D37-AMB-02",
				"aq:aquarium:task:E31-D37-AMB-03",
				"aq:aquarium:task:E31-D37-AMB-04",
			}
			ambJSON, _ := json.Marshal(map[string]any{"v": 1, "refs": ambRefs})
			args := []string{"review", "--head", "--roles", "logic", "--output", "json"}
			for _, ref := range refs14 {
				args = append(args, "--context-ref", ref)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
			defer cancel()
			cmd := exec.CommandContext(ctx, mgEnv.binary, args...)
			cmd.Dir = wsD37
			cmd.Env = append(mgEnv.writeEnv(hp), "AQUARIUM_CONTEXT="+string(ambJSON))
			var stdout, stderr bytes.Buffer
			cmd.Stdout, cmd.Stderr = &stdout, &stderr
			mgEnv.trackCmd(cmd)
			if err := cmd.Start(); err != nil {
				mgEnv.untrackCmd(cmd)
				t.Fatalf("S7 D37 Mulgae start: %v", err)
			}
			doneCh := make(chan error, 1)
			go func() {
				doneCh <- cmd.Wait()
			}()
			t.Cleanup(func() {
				_ = os.WriteFile(releaseD37, []byte("go\n"), 0o600)
			})

			// Poll Haepari locks.list (active=1&attribution=1) directly while Mulgae holds
			// the live mulgae-review lock at the fake-grok barrier (matching E27 pattern),
			// then verify BOTH local & remote ingresses cleanly with 0 handle leaks!
			var observedLockRunID string
			waitLockDeadline := time.Now().Add(60 * time.Second)
			for time.Now().Before(waitLockDeadline) {
				locksRaw := local.invokeNoPace(t, router.Request{
					Tool: domain.ToolHaepari, Operation: "locks.list",
					Arguments: router.Arguments{Query: map[string]string{"active": "1", "attribution": "1"}},
				}, http.StatusOK)
				var locksDoc struct {
					Data struct {
						Requests []struct {
							LockID      string   `json:"lock_id"`
							State       string   `json:"state"`
							ContextRefs []string `json:"context_refs"`
						} `json:"requests"`
					} `json:"data"`
				}
				if json.Unmarshal(locksRaw, &locksDoc) == nil {
					for _, row := range locksDoc.Data.Requests {
						if row.LockID == "mulgae-review" && row.State == "granted" && slices.Contains(row.ContextRefs, wsD37RepoRef) {
							for _, r := range row.ContextRefs {
								if id, ok := strings.CutPrefix(r, "aq:mulgae:run:"); ok {
									observedLockRunID = id
								}
							}
						}
					}
				}
				if observedLockRunID != "" {
					break
				}
				select {
				case wErr := <-doneCh:
					mgEnv.untrackCmd(cmd)
					t.Fatalf("S7 D37 Mulgae exited before lock observation (%v): stdout=%s stderr=%s", wErr, stdout.String(), stderr.String())
				default:
				}
				time.Sleep(150 * time.Millisecond)
			}
			if observedLockRunID == "" {
				_ = os.WriteFile(releaseD37, []byte("go\n"), 0o600)
				<-doneCh
				mgEnv.untrackCmd(cmd)
				t.Fatalf("S7 D37 Mulgae did not show granted mulgae-review lock within 60s: stdout=%s stderr=%s", stdout.String(), stderr.String())
			}

			// Inspect live Haepari locks.list (attribution=1) via Gul on BOTH local & remote ingresses!
			for _, ingress := range []struct {
				name string
				b    platformBrowser
			}{{"local", local}, {"remote", remote}} {
				locksRaw := ingress.b.invokeNoPace(t, router.Request{
					Tool: domain.ToolHaepari, Operation: "locks.list",
					Arguments: router.Arguments{Query: map[string]string{"active": "1", "attribution": "1"}},
				}, http.StatusOK)
				assertE30CleanPayload(t, "s7.d37.locks."+ingress.name, locksRaw, false, concreteHandles)
				var locksDoc struct {
					Data struct {
						Requests []struct {
							LockID      string   `json:"lock_id"`
							State       string   `json:"state"`
							ContextRefs []string `json:"context_refs"`
						} `json:"requests"`
					} `json:"data"`
				}
				if err := json.Unmarshal(locksRaw, &locksDoc); err != nil {
					t.Fatalf("S7 D37 locks.list decode (%s): %v (%s)", ingress.name, err, locksRaw)
				}
				matched := false
				for _, row := range locksDoc.Data.Requests {
					if row.LockID != "mulgae-review" || row.State != "granted" {
						continue
					}
					if !slices.Contains(row.ContextRefs, wsD37RepoRef) {
						continue
					}
					var runRefID string
					for _, r := range row.ContextRefs {
						if id, ok := strings.CutPrefix(r, "aq:mulgae:run:"); ok {
							runRefID = id
						}
					}
					if runRefID == "" {
						t.Fatalf("S7 D37 Haepari lock attribution missing aq:mulgae:run:<id>: refs=%v", row.ContextRefs)
					}
					// Lock attribution must stay <=16 (exact 16 under D37 overflow: project + run + first 14 refs,
					// truncating trailing ambient refs so project & run refs are preserved!).
					if len(row.ContextRefs) != 16 {
						t.Fatalf("S7 D37 Haepari lock attribution expected exact 16 refs (project+run+14 truncated), got %d: %v",
							len(row.ContextRefs), row.ContextRefs)
					}
					if slices.Contains(row.ContextRefs, ambRefs[0]) || slices.Contains(row.ContextRefs, ambRefs[1]) {
						t.Fatalf("S7 D37 Haepari lock attribution did not truncate trailing ambient refs: %v", row.ContextRefs)
					}
					observedLockRunID = runRefID
					matched = true
				}
				if !matched {
					t.Fatalf("S7 D37 %s locks.list missing granted mulgae-review row with project ref %s: %s",
						ingress.name, wsD37RepoRef, locksRaw)
				}
			}
			mulgaeD37LockAttrVerified = true

			// Release barrier and wait for D37 Mulgae review to commit cleanly.
			if err := os.WriteFile(releaseD37, []byte("go\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			err = <-doneCh
			mgEnv.untrackCmd(cmd)
			if err != nil {
				t.Fatalf("S7 D37 Mulgae 14 explicit + ambient review failed (%v): stdout=%s stderr=%s", err, stdout.String(), stderr.String())
			}
			var env struct {
				Result struct {
					RunID string `json:"run_id"`
				} `json:"result"`
			}
			if decErr := json.Unmarshal(stdout.Bytes(), &env); decErr != nil || env.Result.RunID == "" {
				t.Fatalf("S7 D37 Mulgae decode: %v stdout=%s", decErr, stdout.String())
			}
			mulgaeD37RunID = env.Result.RunID
			if observedLockRunID != mulgaeD37RunID {
				t.Fatalf("S7 D37 Haepari lock run_id %s != Mulgae run_id %s", observedLockRunID, mulgaeD37RunID)
			}

			// Read committed Mulgae run status via aquarium-json and assert EXACT 16 stored refs (14 explicit + 2 ambient)!
			stOut, stErr, stCode := mgEnv.runMulgae(t, hp, wsD37, "status", "--run", mulgaeD37RunID, "--output", "aquarium-json")
			if stCode != 0 {
				t.Fatalf("S7 D37 Mulgae status exit=%d out=%s err=%s", stCode, stOut, stErr)
			}
			var stDoc struct {
				Data struct {
					ContextRefs []string `json:"context_refs"`
				} `json:"data"`
			}
			if err := json.Unmarshal(stOut, &stDoc); err != nil {
				t.Fatalf("S7 D37 Mulgae status decode: %v (%s)", err, stOut)
			}
			if len(stDoc.Data.ContextRefs) != 16 ||
				!slices.Contains(stDoc.Data.ContextRefs, ambRefs[0]) ||
				!slices.Contains(stDoc.Data.ContextRefs, ambRefs[1]) ||
				slices.Contains(stDoc.Data.ContextRefs, ambRefs[2]) ||
				slices.Contains(stDoc.Data.ContextRefs, ambRefs[3]) {
				t.Fatalf("S7 D37 Mulgae stored context_refs expected exact 16 (14 explicit + first 2 ambient), got %d: %v",
					len(stDoc.Data.ContextRefs), stDoc.Data.ContextRefs)
			}
			// Assert exact D37 diagnostics (`entries_dropped; dropped 2` + `haepari lock attribution truncated; dropped 2`) — fail-closed!
			diagText := strings.ToLower(string(stdout.Bytes()) + "\n" + string(stderr.Bytes()) + "\n" + readE27Diagnostics(wsD37, stdout.Bytes()))
			if !strings.Contains(diagText, "entries_dropped") || !strings.Contains(diagText, "dropped 2") || !strings.Contains(diagText, "lock attribution truncated") {
				t.Fatalf("S7 D37 Mulgae missing exact D37 diagnostics ('entries_dropped' + 'dropped 2' + 'lock attribution truncated'): %s", diagText)
			}
			mulgaeD37DiagFound = true

			// Re-acquire persistent mulgae-review lock so subsequent browser/§5.4 tests still have it!
			reLock := hp.cliEnvelope(t, "lock", "acquire", "mulgae-review",
				"--request-key", "e31-hp-lock-req-key-02", "--holder", "mulgae:e31:"+mulgaeRunID,
				"--context-ref", repoRef, "--context-ref", taskRef, "--context-ref", mulgaeRunRef, "--context-ref", dolgSessRef, "--json")
			if newGrant := e27FindString(reLock, "grant_id"); newGrant != "" {
				hpLockGrantID = newGrant
				concreteHandles = append(concreteHandles, newGrant, "e31-hp-lock-req-key-02")
			}
			if newReq := e27FindString(reLock, "request_id"); newReq != "" {
				concreteHandles = append(concreteHandles, newReq)
			}
		}

		// 3a. D11 Gaori CTXRF R4-21 summary_sha256 & 10-input status_hash invariance!
		{
			sumNoRefs, err := os.ReadFile(filepath.Join(wsMain, gUnrefSumRel))
			if err != nil {
				t.Fatal(err)
			}
			sumWithRefs, err := os.ReadFile(filepath.Join(wsMain, gCorrSumRel))
			if err != nil {
				t.Fatal(err)
			}
			if bytes.Contains(sumWithRefs, []byte("context_refs")) || bytes.Contains(sumWithRefs, []byte(pwActiveRef)) {
				t.Fatalf("S7 R4-21 violation: Gaori summary.json contains context_refs")
			}
			norm := func(raw []byte) string {
				doc := podwayJSON[map[string]any](t, raw)
				for _, k := range []string{"attempt_id", "started_at", "ended_at", "duration_ms", "raw_log"} {
					delete(doc, k)
				}
				b, _ := json.Marshal(doc)
				return string(b)
			}
			if norm(sumNoRefs) != norm(sumWithRefs) {
				t.Fatalf("S7 R4-21 normalized summary.json diverged:\n%s\nvs\n%s", norm(sumNoRefs), norm(sumWithRefs))
			}
			readSt := func(rel string) map[string]any {
				raw, err := os.ReadFile(filepath.Join(wsMain, rel))
				if err != nil {
					t.Fatal(err)
				}
				return podwayJSON[map[string]any](t, raw)
			}
			stNo, stWith := readSt(gUnrefStatRel), readSt(gCorrStatRel)
			if stNo["summary_sha256"] != contracts.RawDigest(sumNoRefs) || stWith["summary_sha256"] != contracts.RawDigest(sumWithRefs) {
				t.Fatalf("S7 R4-21 summary_sha256 mismatch")
			}
			if stNo["raw_log_sha256"] != stWith["raw_log_sha256"] {
				t.Fatalf("S7 R4-21 raw_log_sha256 diverged: %v vs %v", stNo["raw_log_sha256"], stWith["raw_log_sha256"])
			}
		}

		// 3b. D11 Haeryong K10 version content digest invariance across identical HTML with vs without context_refs!
		{
			hrTool := domain.ToolRegistration{
				ID: domain.ToolHaeryong, Enabled: true, Remote: true,
				Locator: domain.ToolLocator{Kind: domain.LocatorRoot, Path: hr.realRoot, Profile: "e30"},
				Pin:     domain.ToolPin{Kind: domain.PinDigest, Value: contracts.HaeryongSchemaPin},
			}
			hrRegClient, err := serviceclient.HaeryongK2Registration(hrTool)
			if err != nil {
				t.Fatal(err)
			}
			directHR, err := serviceclient.Connect(t.Context(), hrRegClient)
			if err != nil {
				t.Fatal(err)
			}
			defer directHR.CloseIdleConnections()

			var caps struct {
				Unfiled string `json:"unfiled_project_id"`
			}
			e30HaeryongUDSCall(t, directHR, "library-capabilities", serviceclient.Request{}, &caps, http.StatusOK)

			seenVersions := map[string]bool{}
			importAndGetVersion := func(title string, refs []string) (string, string) {
				html := `<!doctype html><html><head><meta charset="utf-8"><title>D11 Invariant</title></head><body><h1>Identical Bytes</h1></body></html>`
				upCreate, _ := json.Marshal(map[string]any{
					"purpose": "result", "input_mode": "file", "selection_name": "index.html",
					"target": map[string]any{"project_id": caps.Unfiled, "document_id": nil},
				})
				var up struct {
					ID             string `json:"upload_id"`
					TransportEntry string `json:"transport_entry"`
				}
				e30HaeryongUDSCall(t, directHR, "post-uploads", serviceclient.Request{
					Body: io.NopCloser(bytes.NewReader(upCreate)), ContentLength: new(int64(len(upCreate))),
					TrustedHeader: http.Header{"Content-Type": {"application/json"}, "Idempotency-Key": {uuid.NewString()}},
				}, &up, http.StatusCreated)
				e30HaeryongUDSCall(t, directHR, "upload-entry-put", serviceclient.Request{
					Params: map[string]string{"id": up.ID}, Query: url.Values{"path": {up.TransportEntry}, "kind": {"file"}},
					TrustedHeader: http.Header{"Content-Type": {"application/octet-stream"}},
					Header: http.Header{
						"Haeryong-Upload-Offset":       {"0"},
						"Haeryong-Upload-Chunk-SHA256": {strings.TrimPrefix(contracts.RawDigest([]byte(html)), "sha256:")},
						"Haeryong-Upload-Length":       {strconv.Itoa(len(html))},
						"Haeryong-Upload-Final":        {"true"},
					},
					Body: io.NopCloser(strings.NewReader(html)), ContentLength: new(int64(len(html))),
				}, new(map[string]any), http.StatusOK, http.StatusCreated)
				var upDetail struct {
					Checkpoint json.RawMessage `json:"checkpoint"`
					State      string          `json:"state"`
				}
				e30HaeryongUDSCall(t, directHR, "get-uploads-id", serviceclient.Request{Params: map[string]string{"id": up.ID}}, &upDetail, http.StatusOK)
				var cp struct {
					Generation uint64 `json:"generation"`
					Inventory  string `json:"inventory_sha256"`
					Accepted   string `json:"accepted_bytes"`
					Complete   bool   `json:"complete_input"`
				}
				_ = json.Unmarshal(upDetail.Checkpoint, &cp)
				cp.Generation++
				cp.Complete = true
				completeBody, _ := json.Marshal(map[string]any{"checkpoint": cp})
				e30HaeryongUDSCall(t, directHR, "post-uploads-id-complete", serviceclient.Request{
					Params: map[string]string{"id": up.ID}, Body: io.NopCloser(bytes.NewReader(completeBody)),
					ContentLength: new(int64(len(completeBody))),
					TrustedHeader: http.Header{"Content-Type": {"application/json"}, "Idempotency-Key": {up.ID}},
				}, new(map[string]any), http.StatusOK, http.StatusAccepted)
				sealDeadline := time.Now().Add(30 * time.Second)
				for upDetail.State != "sealed" && time.Now().Before(sealDeadline) {
					time.Sleep(25 * time.Millisecond)
					e30HaeryongUDSCall(t, directHR, "get-uploads-id", serviceclient.Request{Params: map[string]string{"id": up.ID}}, &upDetail, http.StatusOK)
				}
				if upDetail.State != "sealed" {
					t.Fatalf("S7 D11 Haeryong upload %s did not seal within 30s (state=%s)", up.ID, upDetail.State)
				}
				impPayload := map[string]any{
					"upload_id": up.ID, "document_id": nil,
					"metadata": map[string]any{"document": map[string]string{"title": title}},
				}
				if len(refs) > 0 {
					impPayload["context_refs"] = refs
				}
				impBody, _ := json.Marshal(impPayload)
				var impResp struct {
					JobID string `json:"job_id"`
				}
				e30HaeryongUDSCall(t, directHR, "post-imports", serviceclient.Request{
					Body: io.NopCloser(bytes.NewReader(impBody)), ContentLength: new(int64(len(impBody))),
					TrustedHeader: http.Header{"Content-Type": {"application/json"}, "Idempotency-Key": {uuid.NewString()}},
				}, &impResp, http.StatusOK, http.StatusCreated, http.StatusAccepted)
				var job struct {
					State     string `json:"state"`
					VersionID string `json:"version_id"`
				}
				deadline := time.Now().Add(20 * time.Second)
				for time.Now().Before(deadline) {
					e30HaeryongUDSCall(t, directHR, "get-jobs-id", serviceclient.Request{Params: map[string]string{"id": impResp.JobID}}, &job, http.StatusOK)
					if job.State == "completed" || job.State == "succeeded" || job.State == "failed" {
						break
					}
					time.Sleep(30 * time.Millisecond)
				}
				if job.State != "completed" && job.State != "succeeded" {
					t.Fatalf("S7 D11 Haeryong import %s did not succeed: %+v", title, job)
				}
				verID := job.VersionID
				if verID == "" {
					var docs struct {
						Items []struct {
							Title   string `json:"title"`
							Version string `json:"latest_version_id"`
						} `json:"items"`
					}
					e30HaeryongUDSCall(t, directHR, "library-documents", serviceclient.Request{}, &docs, http.StatusOK)
					for _, item := range docs.Items {
						if item.Title == title && item.Version != "" && !seenVersions[item.Version] {
							verID = item.Version
							break
						}
					}
				}
				if verID == "" {
					t.Fatalf("S7 D11 Haeryong import %s missing published version_id", title)
				}
				seenVersions[verID] = true
				var ver map[string]any
				e30HaeryongUDSCall(t, directHR, "library-version", serviceclient.Request{Params: map[string]string{"id": verID}}, &ver, http.StatusOK)
				if d, ok := ver["payload_sha256"].(string); ok && d != "" {
					return verID, d
				}
				if d, ok := ver["content_sha256"].(string); ok && d != "" {
					return verID, d
				}
				if d, ok := ver["manifest_sha256"].(string); ok && d != "" {
					return verID, d
				}
				return verID, cp.Inventory
			}
			vNoRefs, dNoRefs := importAndGetVersion("D11 Invariant Doc", nil)
			vWithRefs, dWithRefs := importAndGetVersion("D11 Invariant Doc", []string{taskRef, epicRef})
			if vNoRefs == "" || vWithRefs == "" || vNoRefs == vWithRefs {
				t.Fatalf("S7 D11 Haeryong expected two distinct versions, got %q and %q", vNoRefs, vWithRefs)
			}
			if dNoRefs == "" || dNoRefs != dWithRefs {
				t.Fatalf("S7 D11 Haeryong version digest diverged across refs: %q vs %q", dNoRefs, dWithRefs)
			}
		}

		evidence["scenario_7_bounds_overflow_and_d11"] = map[string]any{
			"pass":                             true,
			"over16_fail_closed_producers":     []string{"dolgorae", "podway", "gaori", "sorage", "haeryong", "mulgae"},
			"podway_16_control_ok":             true,
			"haeryong_body_plus_header_17_400": true,
			"haeryong_body_plus_header_16_ok":  true,
			"d37_dolgorae_own2_plus_14_ok":     true,
			"d37_mulgae_14_plus_ambient_ok":    true,
			"d37_mulgae_run_id":                mulgaeD37RunID,
			"d37_mulgae_diagnostic_observed":   mulgaeD37DiagFound,
			"d37_mulgae_haepari_lock_attr_ok":  mulgaeD37LockAttrVerified,
			"d11_gaori_r4_21_invariant":        true,
			"d11_haeryong_digest_invariant":    true,
			"d11_sorage_replay_invariant":      true,
			"section_5_3_i1_creation_ok":       true,
		}
	})

	// =========================================================================
	// SUBTEST 6: Live 4-Viewport Headless Chrome + Watch/SSE Chunk Scanner (E30-FB-001)
	// + >=35s Browser-Open Idle & Producer-Level Reload/Tab-Switch Windows (E30-FB-002)
	// =========================================================================
	recordSubtest("LiveAssembledBrowser4ViewportsAndWatchStreamScan", func(t *testing.T) {
		markerSrv := startE31MarkerServer(t, tel)
		specPath := filepath.Join(root, "browser-e31-spec.json")
		reportPath := filepath.Join(root, "browser-e31-report.json")
		shotsDir := filepath.Join(root, "screenshots")
		if evidenceOut != "" {
			shotsDir = filepath.Join(evidenceOut, "screenshots")
		}
		spec := map[string]any{
			"local_origin":        gulHost.Origin(),
			"tailnet_host":        tailnetHost,
			"password":            platformPassword,
			"workspace_id":        wsID,
			"worktree_ref":        mainWTRef,
			"dolgorae_session_id": dolgSessID,
			"pw_active_ref":       pwActiveRef,
			"task_ref":            taskRef,
			"mulgae_run_id":       mulgaeRunID,
			"haepari_job_id":      hpJobID,
			"gaori_run_id":        gaoriCorrelatedRunID,
			"sorage_handoff_id":   liveSorage.handoffID,
			"sanho_commit_id":     sanhoSetup.canonicalID,
			"concrete_handles":    concreteHandles,
		}
		specRaw, err := json.MarshalIndent(spec, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(specPath, specRaw, 0o600); err != nil {
			t.Fatal(err)
		}

		repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
		if err != nil {
			t.Fatal(err)
		}
		script := filepath.Join(repoRoot, "frontend", "browser", "verify-e31-live.py")
		ctx, cancel := context.WithTimeout(t.Context(), 8*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, "python3", "-B", script,
			"--spec", specPath,
			"--report-out", reportPath,
			"--screenshots-dir", shotsDir,
			"--marker-url", markerSrv.URL,
		)
		cmd.Dir = repoRoot
		var env []string
		for _, entry := range os.Environ() {
			if strings.HasPrefix(entry, "GUL_TEST_HEADED=") {
				continue
			}
			env = append(env, entry)
		}
		env = append(env, "TMPDIR="+root)
		cmd.Env = env
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("verify-e31-live.py failed: %v\n%s", err, out)
		}
		repRaw, err := os.ReadFile(reportPath)
		if err != nil {
			t.Fatalf("read E31 browser report: %v", err)
		}
		var rep map[string]any
		if err := json.Unmarshal(repRaw, &rep); err != nil {
			t.Fatalf("decode E31 browser report: %v (%s)", err, repRaw)
		}
		if localMap, ok := rep["local"].(map[string]any); ok {
			browserUA, _ = localMap["browser_user_agent"].(string)
		}

		// E30-FB-002: Fail-closed assertions on producer-level browser windows!
		idle35Win, ok := markerSrv.window("browser_idle_35s")
		if !ok {
			t.Fatal("missing producer-level browser_idle_35s telemetry window")
		}
		for _, inactive := range []domain.ToolID{
			domain.ToolPodway, domain.ToolHaeryong, domain.ToolHaepari, domain.ToolSorage,
			domain.ToolMulgae, domain.ToolGaori, domain.ToolSanho,
		} {
			if got := idle35Win[string(inactive)].DomainDataOrReverse; got != 0 {
				t.Fatalf("E30-FB-002 36s browser-open idle window violated 0 inactive domain polls for %s: got %d (%+v)", inactive, got, idle35Win)
			}
		}
		tabSwitchWin, ok := markerSrv.window("browser_tab_switch")
		if !ok {
			t.Fatal("missing producer-level browser_tab_switch telemetry window")
		}
		reloadWin, ok := markerSrv.window("browser_reload")
		if !ok {
			t.Fatal("missing producer-level browser_reload telemetry window")
		}
		// Reload on Reviews must not trigger >1 non-active-tool reverse lookup per tool!
		for _, inactive := range []domain.ToolID{
			domain.ToolHaeryong, domain.ToolHaepari, domain.ToolSorage, domain.ToolGaori, domain.ToolSanho,
		} {
			if got := reloadWin[string(inactive)].DomainDataOrReverse; got > 1 {
				t.Fatalf("E30-FB-002 browser_reload exceeded <=1 read for %s: got %d (%+v)", inactive, got, reloadWin)
			}
		}

		rep["producer_windows"] = map[string]any{
			"browser_idle_35s":   idle35Win,
			"browser_tab_switch": tabSwitchWin,
			"browser_reload":     reloadWin,
		}
		evidence["live_browser_4viewport_verification"] = rep
	})

	// =========================================================================
	// SUBTEST 7: Packaged Gul Candidate.app & Real `gul diagnose --json` Samples
	// =========================================================================
	recordSubtest("PackagedCandidateAppAndDiagnoseJSON", func(t *testing.T) {
		candResult = verifyE31CandidateApp(t, tracker, root, dolg.realSocket, wsRoot)
		evidence["candidate_app_verification"] = candResult
	})

	// =========================================================================
	// SUBTEST 8: §5.4 All-8-Tool Absence/Break Isolation + Bidirectional D50 + D33
	// =========================================================================
	recordSubtest("Section5_4AllToolRemovalAndBidirectionalD50", func(t *testing.T) {
		missingBin := filepath.Join(root, "does-not-exist-bin")
		toolDegradations := map[string]any{}

		// 1. Remove each of the 4 CLI tools in turn (Podway, Gaori, Mulgae, Sanho) ->
		//    verify Settings health reports absent/unavailable, Invoke fails closed with
		//    zero raw upstream message/details leakage, and remaining tools still resolve!
		cliTools := []struct {
			id   domain.ToolID
			orig domain.ToolRegistration
			op   string
		}{
			{domain.ToolPodway, podReg, "status --compact"},
			{domain.ToolGaori, gaoriReg, "runs list"},
			{domain.ToolMulgae, mulgaeReg, "runs list"},
			{domain.ToolSanho, sanhoReg, "status"},
		}
		for _, tc := range cliTools {
			broken := tc.orig
			broken.Locator.Path = missingBin
			saveReg(broken, wsID)

			// Settings health must surface absent/unavailable cleanly.
			rows := local.list(t, string(tc.id), wsID)
			foundBroken := false
			for _, r := range rows.Tools {
				if r.ToolId == string(tc.id) && (r.Health == string(domain.ToolAbsent) || r.Health == string(domain.ToolUnavailable)) {
					foundBroken = true
				}
			}
			if !foundBroken {
				t.Fatalf("§5.4 removed %s did not surface absent/unavailable in Settings health: %+v", tc.id, rows)
			}
			// Invoke fails closed with zero raw path/upstream leak.
			req := router.Request{Tool: tc.id, Operation: tc.op, Workspace: wsID}
			if tc.id == domain.ToolPodway || tc.id == domain.ToolGaori || tc.id == domain.ToolSanho {
				req.WorktreeRef = mainWTRef
			}
			invRaw := remote.invokeNoPace(t, req, http.StatusBadGateway)
			if strings.Contains(string(invRaw), missingBin) || strings.Contains(string(invRaw), root) {
				t.Fatalf("§5.4 removed %s leaked raw path in error body: %s", tc.id, invRaw)
			}
			// Remaining tools still resolve on taskRef anchor!
			rawAnchor := remote.request(t, cockpitCorrelationPath, api.CorrelationRequest{
				WorkspaceID: wsID, WorktreeRef: mainWTRef, TargetRef: taskRef, IsAnchor: true,
			}, http.StatusOK, nil)
			assertE30CleanPayload(t, "s54.cli."+string(tc.id), rawAnchor, false, concreteHandles)
			if !strings.Contains(string(rawAnchor), dolgSessID) || !strings.Contains(string(rawAnchor), hr.docID) {
				t.Fatalf("§5.4 removing %s broke remaining Dolgorae/Haeryong cross-links: %s", tc.id, rawAnchor)
			}
			// M3: Verify outgoing link to degraded Podway/Gaori cleanly downgrades to unresolved badge!
			if tc.id == domain.ToolPodway || tc.id == domain.ToolGaori {
				wantRef := pwActiveRef
				if tc.id == domain.ToolGaori {
					wantRef = gaoriCorrelatedRef
				}
				rawHo := remote.request(t, cockpitCorrelationPath, api.CorrelationRequest{
					Tool: domain.ToolSorage, Kind: "handoff", RecordID: liveSorage.handoffID,
					WorkspaceID: wsID, WorktreeRef: mainWTRef, ActiveTool: domain.ToolSorage,
				}, http.StatusOK, nil)
				assertE30CleanPayload(t, "s54.cli.ho."+string(tc.id), rawHo, false, concreteHandles)
				var hoResp api.CorrelationLinksResponse
				if err := json.Unmarshal(rawHo, &hoResp); err != nil {
					t.Fatal(err)
				}
				downgraded := false
				for _, l := range hoResp.Links {
					if string(l.Ref) == wantRef && l.Status == correlation.StatusUnresolved {
						downgraded = true
					}
				}
				if !downgraded {
					t.Fatalf("§5.4 removing %s did not downgrade %s to unresolved badge: %s", tc.id, wantRef, rawHo)
				}
			}
			// Restore original registration before next tool check.
			saveReg(tc.orig, wsID)
			_ = platformRow(t, local.list(t, string(tc.id), wsID), tc.id, domain.ToolCompatible)
			toolDegradations[string(tc.id)] = map[string]any{"degraded_cleanly": true, "remaining_tools_ok": true, "restored": true}
		}

		// 1b. M3: Explicit incompatibility check (pinned digest mismatch on Podway -> Settings reports
		// `incompatible`, Invoke fails closed with HTTP 409 & zero raw upstream leak, outgoing ref downgrades
		// to unresolved badge, remaining tools keep resolving, then restore cleanly).
		{
			incompatPod := podReg
			incompatPod.Pin = domain.ToolPin{Kind: domain.PinDigest, Value: "sha256:0000000000000000000000000000000000000000000000000000000000000000"}
			saveReg(incompatPod, wsID)
			_ = platformRow(t, local.list(t, string(domain.ToolPodway), wsID), domain.ToolPodway, domain.ToolIncompatible)
			incompatRaw := remote.invokeNoPace(t, router.Request{
				Tool: domain.ToolPodway, Operation: "status --compact", Workspace: wsID, WorktreeRef: mainWTRef,
			}, http.StatusConflict)
			if strings.Contains(string(incompatRaw), root) || strings.Contains(string(incompatRaw), packets.Podway) {
				t.Fatalf("§5.4 incompatible Podway leaked host path: %s", incompatRaw)
			}
			rawHo := remote.request(t, cockpitCorrelationPath, api.CorrelationRequest{
				Tool: domain.ToolSorage, Kind: "handoff", RecordID: liveSorage.handoffID,
				WorkspaceID: wsID, WorktreeRef: mainWTRef, ActiveTool: domain.ToolSorage,
			}, http.StatusOK, nil)
			var hoResp api.CorrelationLinksResponse
			if err := json.Unmarshal(rawHo, &hoResp); err != nil {
				t.Fatal(err)
			}
			downgraded := false
			for _, l := range hoResp.Links {
				if string(l.Ref) == pwActiveRef && l.Status == correlation.StatusUnresolved {
					downgraded = true
				}
			}
			if !downgraded {
				t.Fatalf("§5.4 incompatible Podway did not downgrade %s to unresolved badge: %s", pwActiveRef, rawHo)
			}
			saveReg(podReg, wsID)
			_ = platformRow(t, local.list(t, string(domain.ToolPodway), wsID), domain.ToolPodway, domain.ToolCompatible)
			toolDegradations["podway_incompatible"] = map[string]any{
				"health_incompatible": true,
				"invoke_409_no_leak":  true,
				"unresolved_badge_ok": true,
				"restored":            true,
			}
		}

		// 2. Bidirectional D50: Disable Dolgorae -> 0 Dolgorae UDS requests while disabled,
		//    ListSessions fails closed, outgoing Dolgorae refs downgrade to tool_unavailable,
		//    remaining 7 tools keep resolving!
		initialSet := new(pb.SettingsSnapshot)
		desktop.rpc(t, rpc.SettingsServiceGetProcedure, &pb.SettingsServiceGetRequest{}, initialSet)
		disabled := false
		updatedSet := new(pb.SettingsSnapshot)
		desktop.rpc(t, rpc.SettingsServiceUpdateProcedure, &pb.SettingsServiceUpdateRequest{
			ExpectedRevision:  initialSet.GetRevision(),
			DolgoraeEnabled:   &disabled,
			DolgoraeAutoStart: &disabled,
		}, updatedSet)
		time.Sleep(250 * time.Millisecond)
		mD50 := tel.mark()

		_ = local.request(t, rpc.SessionServiceListSessionsProcedure, &pb.ListSessionsRequest{}, http.StatusBadRequest, nil)

		rawD50 := remote.request(t, cockpitCorrelationPath, api.CorrelationRequest{
			WorkspaceID: wsID, WorktreeRef: mainWTRef, TargetRef: taskRef, IsAnchor: true,
		}, http.StatusOK, nil)
		assertE30CleanPayload(t, "s54.d50.taskAnchor", rawD50, false, concreteHandles)
		if !strings.Contains(string(rawD50), pwActiveMain.ID) || !strings.Contains(string(rawD50), hr.docID) || !strings.Contains(string(rawD50), gaoriCorrelatedRunID) {
			t.Fatalf("§5.4 D50 disabled Dolgorae broke remaining cross-links: %s", rawD50)
		}
		if strings.Contains(string(rawD50), dolgSessID) {
			t.Fatalf("§5.4 D50 disabled Dolgorae still returned Dolgorae session link: %s", rawD50)
		}
		hD50, _ := tel.diff(mD50)
		for _, req := range hD50 {
			if req.Tool == domain.ToolDolgorae {
				t.Fatalf("§5.4 D50 disabled Dolgorae still emitted UDS HTTP request: %+v", req)
			}
		}
		rawD50Ho := remote.request(t, cockpitCorrelationPath, api.CorrelationRequest{
			Tool: domain.ToolSorage, Kind: "handoff", RecordID: liveSorage.handoffID, ActiveTool: domain.ToolSorage,
		}, http.StatusOK, nil)
		assertE30CleanPayload(t, "s54.d50.handoff", rawD50Ho, false, concreteHandles)
		if !strings.Contains(string(rawD50Ho), `"reason":"tool_unavailable"`) {
			t.Fatalf("§5.4 D50 disabled Dolgorae did not downgrade dolgSessRef to tool_unavailable: %s", rawD50Ho)
		}
		toolDegradations["dolgorae_d50"] = map[string]any{"uds_reqs_while_disabled": 0, "tool_unavailable_badge": true, "remaining_tools_ok": true}

		// 3. Stop each of the 3 UDS service tools in turn (Haepari, Sorage, Haeryong) ->
		//    verify Settings health reports unavailable, Invoke fails closed cleanly,
		//    and remaining tools (Podway/Gaori/Mulgae/Sanho) keep resolving!
		for _, svc := range []struct {
			id   domain.ToolID
			stop func()
		}{
			{domain.ToolHaepari, stopHpProxy},
			{domain.ToolSorage, liveSorage.stopProxy},
			{domain.ToolHaeryong, hr.stop},
		} {
			svc.stop()
			gulHost.InvalidateCockpitRegistration(svc.id)
			_ = platformRow(t, local.list(t, string(svc.id), wsID), svc.id, domain.ToolUnavailable)
			rawAnchor := remote.request(t, cockpitCorrelationPath, api.CorrelationRequest{
				WorkspaceID: wsID, WorktreeRef: mainWTRef, TargetRef: taskRef, IsAnchor: true,
			}, http.StatusOK, nil)
			assertE30CleanPayload(t, "s54.svc."+string(svc.id), rawAnchor, false, concreteHandles)
			if !strings.Contains(string(rawAnchor), pwActiveMain.ID) || !strings.Contains(string(rawAnchor), gaoriCorrelatedRunID) {
				t.Fatalf("§5.4 stopping %s broke remaining Podway/Gaori cross-links: %s", svc.id, rawAnchor)
			}
			toolDegradations[string(svc.id)] = map[string]any{"unavailable_state_verified": true, "remaining_tools_ok": true}
		}

		// 4. Workspace detach 403 isolation.
		desktop.request(t, rpc.WorkspaceServiceRemoveProcedure, &pb.WorkspaceServiceRemoveRequest{
			WorkspaceId: wsForeignID,
		}, http.StatusOK, nil)
		_ = remote.request(t, cockpitCorrelationPath, api.CorrelationRequest{
			WorkspaceID: wsForeignID, TargetRef: taskRef, IsAnchor: true,
		}, http.StatusForbidden, nil)

		// 5. D32/D33: Stop Gul Host -> isolated dolgorae serve MUST survive!
		stopCtx, cancelStop := context.WithTimeout(t.Context(), 10*time.Second)
		if err := gulHost.Stop(stopCtx); err != nil {
			cancelStop()
			t.Fatalf("Gul Host.Stop: %v", err)
		}
		cancelStop()
		aliveCtx, cancelAlive := context.WithTimeout(t.Context(), 5*time.Second)
		survived := dolg.alive(aliveCtx)
		cancelAlive()
		if !survived {
			t.Fatalf("D32/D33 violated: isolated dolgorae serve PID %d did not survive Gul Host.Stop()", dolg.pid)
		}

		evidence["section_5_4_tool_removal_d50_and_d33"] = map[string]any{
			"pass":                       true,
			"tool_degradations":          toolDegradations,
			"workspace_detach_403_ok":    true,
			"d33_dolgorae_survived_stop": true,
		}
	})
}
