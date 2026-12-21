//go:build unix

package host

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	pb "github.com/rootkernel/gul/api/generated/go/gul/v2"
	rpc "github.com/rootkernel/gul/api/generated/go/gul/v2/gulv2connect"
	"github.com/rootkernel/gul/internal/cockpit/anchors"
	"github.com/rootkernel/gul/internal/cockpit/clirunner"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/correlation"
	"github.com/rootkernel/gul/internal/cockpit/router"
	configstore "github.com/rootkernel/gul/internal/config"
	"github.com/rootkernel/gul/internal/delivery/api"
	"github.com/rootkernel/gul/internal/dolgoraev2"
	"github.com/rootkernel/gul/internal/domain"
	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/test/acceptance/checks"
	"github.com/rootkernel/gul/test/acceptance/handoffs"
	"github.com/rootkernel/gul/test/acceptance/podwayfixture"
	"github.com/rootkernel/gul/test/acceptance/sanhofixture"
)

// TestCockpitE30LiveQualification is the assembled E30-T4 qualification suite
// against all 6 isolated producer packets (Dolgorae 2e5235a3, Podway v0.2.20,
// Sanho v0.2.11, Mulgae EPIC-022, Haepari v0.1.2, Haeryong K10) plus the 2
// reusable Phase 1 fixtures (Gaori CTXRF, Sorage EPIC-028) and real headless
// Chromium against the live assembled Gul HTTPS server on both Mac-local and
// simulated Tailnet remote ingresses (fixtureServe ServeInspector + loopback MAP).
//
// Opt-in via GUL_E30_LIVE_QUALIFICATION=1 (explicitly stripped in Makefile
// test-unit / test-serial). Skips cleanly when unset; fails closed if
// GUL_TEST_HEADED=1 or if any packet is missing or fails SHA-256 verification.
func TestCockpitE30LiveQualification(t *testing.T) {
	if os.Getenv(e30LiveEnv) != "1" {
		t.Skipf("set %s=1 to run assembled E30-T4 live qualification", e30LiveEnv)
	}
	if os.Getenv("GUL_TEST_HEADED") == "1" {
		t.Fatal("GUL_TEST_HEADED=1 is forbidden during headless E30-T4 live qualification")
	}

	// Capture recursive read-only Lstat-only protected-tree snapshot and sibling
	// repo cleanliness BEFORE creating any scratch or launching any child.
	beforeProtected := e30CaptureProtected(t)
	tracker := newE30CleanupTracker(t, beforeProtected)

	packets := e30ResolvePackets(t)

	// Allocate isolated top-level scratch root under /private/tmp/gul-e30-*.
	scratchTmp, err := os.MkdirTemp("/tmp", "gul-e30-")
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

	// Track t.TempDir() used for Mulgae provider bins (hc/grok under /private/var/folders).
	provTmpDir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	tracker.addTestingRoot(provTmpDir)

	// Shared telemetry collector: CLI spawn observer + UDS counting proxies.
	tel := &e30Telemetry{}

	// Evidence accumulator (written in first-registered t.Cleanup after 0/0/0 audit).
	evidence := map[string]any{
		"task":        "E30-T4",
		"headless":    true,
		"gaori_mode":  "phase1_ctxrf_fixture_pending_E31",
		"sorage_mode": "phase1_epic028_fixture_pending_E31",
	}
	evidenceOut := os.Getenv(e30EvidenceOutEnv)
	tracker.onFinalAudit = func(cleanup e30CleanupAudit, pDiff e30ProtectedDiff) {
		evidence["cleanup_audit"] = cleanup
		evidence["protected_trees"] = pDiff
		if evidenceOut == "" {
			return
		}
		if err := os.MkdirAll(evidenceOut, 0o755); err != nil {
			t.Errorf("mkdir evidence out: %v", err)
			return
		}
		raw, err := json.MarshalIndent(evidence, "", "  ")
		if err != nil {
			t.Errorf("marshal scenarios evidence: %v", err)
			return
		}
		if err := os.WriteFile(filepath.Join(evidenceOut, "scenarios.json"), append(raw, '\n'), 0o644); err != nil {
			t.Errorf("write scenarios.json: %v", err)
		}
	}

	// =========================================================================
	// PHASE A: Seed Workspace, Linked Worktree & 6 Live Producers + 2 Fixtures
	// Strict non-circular seeding order:
	//   1. Git repo (ws-main) + linked worktree (wt-linked) + Sanho v0.2.11 pre-push
	//   2. Podway v0.2.20 (5 archived + 1 active on ws-main; 1 active + 1 unref on wt-linked)
	//   3. Haepari v0.1.2 (real lock -> request_id + attributed job) & Mulgae EPIC-022 live review
	//   4. Dolgorae 2e5235a3 (live session carrying aq:podway:session:<pwAct> + real lock-request + Task/Epic/Commit + Scenario 5 unresolved refs; plus unreferenced session)
	//   5. Haeryong K10 431e5bab (doc/version/job with context_refs + Draft 0-ref join)
	//   6. Gaori CTXRF fixture & Sorage EPIC-028 fixture
	// =========================================================================

	wsRoot := filepath.Join(root, "ws")
	wsMain := filepath.Join(wsRoot, "app-main")
	wtLinked := filepath.Join(wsRoot, "app-linked")
	wsForeign := filepath.Join(wsRoot, "app-other")
	if err := os.MkdirAll(wsRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(wsForeign, 0o700); err != nil {
		t.Fatal(err)
	}
	// Secondary workspace for workspace-detach / non-owned tests.
	platformFixtureGit(t, wsForeign, root, "init", "-q")

	// 1. Sanho v0.2.11 real pre-push publication (produces real application_commit == appCommit).
	sanhoSetup := setupE30SanhoRepo(t, tracker, root, packets.Sanho, wsMain, wtLinked)
	sanhoHomeBeforeGul := sanhofixture.SnapshotHome(t, sanhoSetup.sanhoHome)
	t.Logf("Sanho v0.2.11 seeded real application_commit=%s canonical=%s", sanhoSetup.appCommit, sanhoSetup.canonicalID)

	// Discover canonical Git anchors for wsMain & wtLinked.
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
	var linkedWTRef string
	for _, row := range wtInv.Rows {
		if row.Ref != wtInv.Current.Ref {
			linkedWTRef = string(row.Ref)
			break
		}
	}
	if linkedWTRef == "" {
		t.Fatalf("expected linked worktree in inventory: %+v", wtInv.Rows)
	}
	commitRef := "aq:git:commit:" + sanhoSetup.appCommit
	taskRef := "aq:aquarium:task:E30-T4"
	epicRef := "aq:aquarium:epic:E30"

	// 2. Podway v0.2.20 (seed 5 archived + 1 active on wsMain for exact 6-session oracle,
	//    plus 1 active on wtLinked for >=2 worktree concurrency & unreferenced session).
	t.Setenv("GUL_E30_PODWAY_BIN", packets.Podway)
	podFx := podwayfixture.OpenV0220(t)
	tracker.addManualRoot(podFx.Root)
	podFx.Init(t, wsMain)
	podFx.Init(t, wtLinked)

	pwCanaryHandle := "aq:haepari:lock-request:canary-e30-pw-7711"
	var pwArchivedIDs []string
	for i := 1; i <= 5; i++ {
		prefix := fmt.Sprintf("e30-arch-%d-", i)
		s := podFx.SeedWithContextRefs(t, wsMain, prefix, repoRef, taskRef, epicRef, commitRef, pwCanaryHandle)
		pwArchivedIDs = append(pwArchivedIDs, s.ID)
		podFx.Pod(t, wsMain, nil, "cancel", "--reason", "Retain E30 archive", "--idempotency-key", prefix+"cancel")
		podFx.Pod(t, wsMain, nil, "disposition", "not-required", "--reason", "Fixture", "--idempotency-key", prefix+"disposition")
		podFx.Pod(t, wsMain, nil, "archive", "--idempotency-key", prefix+"archive")
	}
	pwActiveMain := podFx.SeedWithContextRefs(t, wsMain, "e30-act-main-", repoRef, taskRef, epicRef, commitRef, pwCanaryHandle)
	pwActiveRef := "aq:podway:session:" + pwActiveMain.ID
	// Seed an unreferenced Podway session (0 context_refs) on wtLinked for Scenario 4 live unreferenced check.
	pwUnrefLinked := podFx.SeedWithContextRefs(t, wtLinked, "e30-unref-linked-")
	t.Logf("Podway v0.2.20 seeded: active=%s archived=%d unref=%s", pwActiveMain.ID, len(pwArchivedIDs), pwUnrefLinked.ID)

	// 3. Haepari v0.1.2 (behind counting UDS proxy) + live Mulgae EPIC-022 review.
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

	// Seed attributed Haepari auto job (wait until terminal so idle window has 0 producer activity!).
	hpBundle := hp.writeJobBundle(t)
	hpJobKey := "e30-hp-job-key-01"
	hpJobID := hp.submitJob(t, hpBundle, "auto", hpJobKey, repoRef, taskRef, pwActiveRef)
	if _, err := hp.cliRaw("wait", hpJobID, "--timeout", "60s", "--json"); err != nil {
		t.Fatalf("wait haepari job %s: %v", hpJobID, err)
	}

	// Run real Mulgae EPIC-022 review on wsMain with HAEPARI_HOME pointing to isolated Haepari v0.1.2
	// and offline fake hc/grok bins placed inside provTmpDir (/private/var/folders/...).
	provBins := buildE27ProviderBins(t)
	mgEnv := newE27MulgaeEnv(t, packets.Mulgae, provBins)
	tracker.addManualRoot(mgEnv.rootTmp)
	tracker.addManualRoot(mgEnv.root)
	tracker.addTestingRoot(mgEnv.provDir)
	grokBin := mgEnv.installGrok(t, "grok-e30", e27GrokConfig{
		Mode:         "success",
		FindingTitle: "E30 Live Mulgae Finding",
		ReportNote:   "E30 correlated review completed cleanly.",
	})
	if out, stderr, code := mgEnv.runMulgae(t, hp, wsMain, "init", "--providers", "grok", "--roles", "logic",
		"--grok-executable", grokBin, "--output", "json"); code != 0 {
		t.Fatalf("mulgae init in wsMain: exit=%d out=%s stderr=%s", code, out, stderr)
	}
	gaoriCorrelatedRunID := "gaori-e30-corr-1"
	gaoriCorrelatedRef := "aq:gaori:run:" + gaoriCorrelatedRunID
	mulgaeRunID := e30RunMulgaeReview(t, mgEnv, hp, wsMain, repoRef, taskRef, epicRef, commitRef, pwActiveRef, gaoriCorrelatedRef)
	mulgaeRunRef := "aq:mulgae:run:" + mulgaeRunID
	t.Logf("Mulgae EPIC-022 completed live review run=%s", mulgaeRunID)

	// 4. Dolgorae 2e5235a3 (isolated daemon + self-contained fake Codex + counting UDS proxy).
	dolg := startE30Dolgorae(t, tracker, root, packets.Dolgorae, tel)

	// 5. Start live assembled Gul Host (single HTTPS gateway, LibraryPort=-1, simulated TailnetHost + fixtureServe ServeInspector).
	gulHost, subject, tailnetHost, _, desktop, local, remote := e30StartAssembledHost(t, root, wsRoot, dolg.proxySocket, dolg.dHome)
	gulHost.cockpitTools.cli.SetSpawnObserver(tel.recordSpawn)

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

	// Start Haeryong K10 (431e5bab) registering remote Tailnet shell origin for clean browser Console/Reader routes.
	hr := startE30HaeryongK10(t, tracker, root, packets.Haeryong, tel, []string{"https://" + tailnetHost})

	// Create live Dolgorae sessions via Gul Engine:
	// First verify Gul's browser session creation fails closed on private lock-request handles!
	if _, privErr := gulHost.cockpitTools.correlation.dolgoraeEngine.CreateSession(t.Context(), subject, engine.CreateParams{
		WorkspaceID: wsID,
		Name:        "E30 Private Ref Rejection Check",
		Driver:      "codex-app",
		Access:      "read_only",
		ContextRefs: []string{"aq:haepari:lock-request:private-ref-must-fail"},
	}); privErr == nil {
		t.Fatal("engine.CreateSession accepted private aq:haepari:lock-request:* ref; expected preflight rejection")
	}

	// (a) Correlated session carrying aq:podway:session:<pwActive>, Task/Epic/Commit anchors,
	//     AND Scenario 5 unresolved refs (all strictly within Dolgorae's 16-ref cap!).
	foreignDolgoraeRef := "aq:dolgorae:session:sess-01930000-0000-7000-8000-ffffffffffff"
	foreignPodwayRef := "aq:podway:session:99999999-9999-4999-8999-999999999999"
	foreignMulgaeRef := "aq:mulgae:run:r_01930000-0000-7000-8000-eeeeeeeeeeee"
	dolgSessionCreated, err := gulHost.cockpitTools.correlation.dolgoraeEngine.CreateSession(t.Context(), subject, engine.CreateParams{
		WorkspaceID:  wsID,
		Name:         "E30 Live Correlated Session",
		Driver:       "codex-app",
		Access:       "read_only",
		AnchorTaskID: "E30-T4",
		AnchorEpicID: "E30",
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

	// Acquire a real Haepari v0.1.2 lock carrying dolgSessRef + taskRef + mulgaeRunRef so
	// (1) cold selection #1 on dolgSessID resolves the live lock via locks.list, AND
	// (2) we get a real request_id + grant_id to verify non-vacuous Go-core JoinRefs resolution
	//     AND browser-wide handle stripping!
	hpLockKey := "e30-hp-lock-req-key-01"
	hpLockData := hp.cliEnvelope(t, "lock", "acquire", "mulgae-review",
		"--request-key", hpLockKey, "--holder", "mulgae:e30:"+mulgaeRunID,
		"--context-ref", repoRef, "--context-ref", taskRef, "--context-ref", mulgaeRunRef, "--context-ref", dolgSessRef, "--json")
	hpLockReqID := e27FindString(hpLockData, "request_id")
	hpLockGrantID := e27FindString(hpLockData, "grant_id")
	if hpLockReqID == "" || hpLockGrantID == "" {
		t.Fatalf("haepari lock acquire missing request_id/grant_id: %v", hpLockData)
	}
	realLockReqRef := "aq:haepari:lock-request:" + hpLockReqID
	t.Logf("Haepari v0.1.2 acquired live lock (installation=%s, job=%s)", hp.installation, hpJobID)

	// (b) Scenario 4 LIVE unreferenced Dolgorae session (0 explicit refs, created on wsForeign with no Git commits/anchors?
	//     Create directly on Dolgorae with ContextRefs: nil so stored context_refs is literally empty!).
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

	// Seed Haeryong K10 document/version/job carrying dolgSessRef + taskRef + commitRef + Draft (0-ref join).
	hr.seedCorrelatedDocAndDraft(t, root, []string{dolgSessRef, taskRef, epicRef, commitRef, repoRef})
	t.Logf("Haeryong K10 seeded: doc=%s ver=%s job=%s draft=%s", hr.docID, hr.verID, hr.jobID, hr.draftID)

	// 6. Fixtures: Gaori CTXRF + Sorage EPIC-028 (behind counting UDS proxy).
	gaoriUnrefID := "gaori-e30-unref-1"
	gaoriLongID := checks.OversizedScopedNativeID()
	_, sumSHA := checks.ComputeSummaryBytes(checks.CTXRFSummaryDocument{RunID: "e30-r1", CommandID: "unit", Passed: true})
	gaoriCorrRow := checks.BuildCTXRFRunRow(gaoriCorrelatedRunID, "unit", "passed", []string{repoRef, taskRef, epicRef, commitRef, dolgSessRef, pwActiveRef, realLockReqRef}, sumSHA)
	gaoriCorrRow["scope"] = "standalone"
	gaoriCorrRow["tags"] = []string{}
	gaoriCorrRow["exit_code"] = 0
	gaoriCorrRow["failure_count"] = 0
	gaoriCorrRow["liveness"] = nil
	gaoriCorrRow["duration_ms"] = 120
	gaoriCorrRow["redaction_configured"] = false
	gaoriCorrRow["failures"] = []any{}
	gaoriCorrRow["git_revision"] = sanhoSetup.appCommit
	gaoriCorrRow["git_dirty"] = false
	gaoriShowPayload, _ := json.Marshal(gaoriCorrRow)

	gaoriUnrefRow := checks.BuildCTXRFRunRow(gaoriUnrefID, "smoke-unref", "passed", []string{}, sumSHA)
	gaoriUnrefRow["scope"] = "standalone"
	gaoriUnrefRow["tags"] = []string{}
	gaoriUnrefRow["exit_code"] = 0
	gaoriUnrefRow["failure_count"] = 0

	gaoriLongRow := checks.BuildCTXRFRunRow(gaoriLongID, "scoped-oversized", "passed", []string{repoRef, taskRef, dolgSessRef}, sumSHA)
	gaoriLongRow["scope"] = "scoped"
	gaoriLongRow["tags"] = []string{}
	gaoriLongRow["exit_code"] = 0
	gaoriLongRow["failure_count"] = 0

	gaoriRunsPayload, _ := json.Marshal(map[string]any{
		"runs": []any{
			gaoriCorrRow,
			gaoriUnrefRow,
			gaoriLongRow,
		},
		"skipped_runs": 0,
	})
	gaoriDir := filepath.Join(root, "gaori-fx")
	gaoriHome := filepath.Join(gaoriDir, "home")
	if err := os.MkdirAll(gaoriHome, 0o700); err != nil {
		t.Fatal(err)
	}
	gaoriBin := checks.Build(t, gaoriDir)
	canonicalWSMain, _ := filepath.EvalSymlinks(wsMain)
	canonicalWTLinked, _ := filepath.EvalSymlinks(wtLinked)
	checks.Write(t, gaoriBin, checks.Config{
		Handshake: checks.CTXRFHandshake(),
		Targets: map[string]checks.Checkout{
			canonicalWSMain: {
				Responses: map[string]json.RawMessage{
					"runs list": gaoriRunsPayload,
					"runs show": gaoriShowPayload,
				},
			},
			canonicalWTLinked: {
				Responses: map[string]json.RawMessage{
					"runs list": json.RawMessage(`{"runs":[],"skipped_runs":0}`),
				},
			},
		},
	})

	sorageProxy := startE30SorageFixtureWithProxy(t, tracker, root, tel)
	sorageChanUUID := "33333333-3333-4333-8333-333333333333"
	sorageChanRef := "aq:sorage:channel:" + sorageChanUUID
	sorageHandoffID := "h-e30-live-1"
	sorageJoinRefOnlyID := "h-e30-joinref-only"
	sorageMemoID := "m-e30-live-1"
	sorageProxy.fixture.AddHandoff(handoffs.HandoffRecord{
		ID: sorageHandoffID, Title: "E30 Correlated Handoff", Summary: "Live E30 handoff",
		State: "pending", RowVersion: 1, Revision: 1,
		SenderProjectID: "11111111-1111-4111-8111-111111111111", SenderSlug: "alpha", SenderPath: handoffs.CanarySenderPath,
		RecipientID: "22222222-2222-4222-8222-222222222222", RecipientSlug: "beta",
		CreatedAt: "2026-12-21T10:00:00Z", UpdatedAt: "2026-12-21T10:00:00Z",
		ContextRefs:  []string{repoRef, taskRef, dolgSessRef, pwActiveRef, sorageChanRef, realLockReqRef},
		ArtifactBody: []byte("# E30 Handoff\n"),
	})
	// Dedicated non-vacuous Go-core JoinRefs record carrying ONLY realLockReqRef (no other refs!).
	sorageProxy.fixture.AddHandoff(handoffs.HandoffRecord{
		ID: sorageJoinRefOnlyID, Title: "E30 JoinRefs-Only Lock Link", Summary: "Solely references real Haepari lock-request handle",
		State: "pending", RowVersion: 1, Revision: 1,
		SenderProjectID: "11111111-1111-4111-8111-111111111111", SenderSlug: "alpha", SenderPath: handoffs.CanarySenderPath,
		RecipientID: "22222222-2222-4222-8222-222222222222", RecipientSlug: "beta",
		CreatedAt: "2026-12-21T10:00:30Z", UpdatedAt: "2026-12-21T10:00:30Z",
		ContextRefs:  []string{realLockReqRef},
		ArtifactBody: []byte("# JoinRefs Only\n"),
	})
	sorageProxy.fixture.AddMemo(handoffs.MemoRecord{
		ID: sorageMemoID, ProjectID: "22222222-2222-4222-8222-222222222222",
		Title: "E30 Correlated Memo", Body: "Live E30 memo", State: "open", RowVersion: 1,
		CreatedAt: "2026-12-21T10:01:00Z", UpdatedAt: "2026-12-21T10:01:00Z",
		ContextRefs: []string{repoRef, taskRef, dolgSessRef, realLockReqRef},
	})
	sorageProxy.fixture.AddChannel(handoffs.ChannelRecord{
		ID: sorageChanUUID, Name: "e30-target-channel", Title: "E30 Target-Only Channel",
		State: "open", CreatedAt: "2026-12-21T10:00:00Z",
	})

	// Register ALL 7 cockpit tools in Gul Settings (with explicit isolated HOME/XDG/TMPDIR for EVERY CLI tool!).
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

	// Podway v0.2.20 registration (isolated HOME/XDG/TMPDIR already in podFx.Registration()).
	saveReg(podFx.Registration(), wsID)

	// Sanho v0.2.11 registration (isolated HOME/XDG/TMPDIR/SANHO_HOME).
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

	// Mulgae EPIC-022 registration (D52 PATH + isolated HOME/XDG/TMPDIR, zero HAEPARI_HOME).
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

	// Gaori CTXRF fixture registration (isolated HOME/TMPDIR).
	gaoriReg := checks.Registration(gaoriBin, gaoriHome)
	gaoriReg.CLI.Environment["TMPDIR"] = gaoriHome
	gaoriReg.CLI.Environment["XDG_CONFIG_HOME"] = filepath.Join(gaoriHome, "xdg-cfg")
	saveReg(gaoriReg, wsID)

	// Service tools behind counting UDS proxies: Haeryong K10, Haepari v0.1.2, Sorage EPIC-028 fixture.
	saveReg(domain.ToolRegistration{
		ID: domain.ToolHaeryong, Enabled: true, Remote: true,
		Locator: domain.ToolLocator{Kind: domain.LocatorRoot, Path: hr.proxyRoot, Profile: "e30"},
		Pin:     domain.ToolPin{Kind: domain.PinDigest, Value: contracts.HaeryongSchemaPin},
	})
	saveReg(domain.ToolRegistration{
		ID: domain.ToolHaepari, Enabled: true, Remote: true,
		Locator: domain.ToolLocator{Kind: domain.LocatorRoot, Path: hpProxyRoot},
		Pin:     domain.ToolPin{Kind: domain.PinProtocolRange, Min: "1", Max: "2", InstallationID: hp.installation},
	})
	saveReg(domain.ToolRegistration{
		ID: domain.ToolSorage, Enabled: true, Remote: true,
		Locator: domain.ToolLocator{Kind: domain.LocatorRoot, Path: sorageProxy.proxyRoot},
		Pin:     domain.ToolPin{Kind: domain.PinDigest, Value: contracts.SorageContractPin},
	})

	// Warm Settings health once so handshakes/describe/operations are verified compatible before cold correlation!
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
		"canary-e30-pw-7711",
	}

	// =========================================================================
	// PHASE B: Cold Selection-Time Reverse Links (Local Cold -> Post-Visit -> Remote Warm & Remote Cold)
	// =========================================================================
	t.Run("ColdReverseLinksAndPostVisitAndAnchorClickThrough", func(t *testing.T) {
		// Clear correlation graph & caches to guarantee truly cold selection #1.
		for _, tool := range domain.ToolIDs() {
			gulHost.cockpitTools.correlation.clearTool(tool)
		}
		// Passively seed subject Dolgorae session via GetSession (matching real UI flow: detail loads first).
		sessGetRaw := local.request(t, rpc.SessionServiceGetSessionProcedure, &pb.GetSessionRequest{SessionId: dolgSessID}, http.StatusOK, nil)
		assertE30CleanPayload(t, "local.GetSession", sessGetRaw, false, concreteHandles)

		// --- Cold Selection #1 (Local): Dolgorae session before visiting ANY inactive area ---
		mark1 := tel.mark()
		rawCold1 := local.request(t, cockpitCorrelationPath, api.CorrelationRequest{
			Tool:        domain.ToolDolgorae,
			Kind:        "session",
			RecordID:    dolgSessID,
			WorkspaceID: wsID,
			WorktreeRef: mainWTRef,
			ActiveTool:  domain.ToolDolgorae,
		}, http.StatusOK, nil)
		assertE30CleanPayload(t, "local.cold1.GetCorrelationLinks", rawCold1, false, concreteHandles)
		reqs1, spawns1 := tel.diff(mark1)
		cls1 := e30ClassifyDiff(reqs1, spawns1)

		var resp1 api.CorrelationLinksResponse
		if err := json.Unmarshal(rawCold1, &resp1); err != nil {
			t.Fatal(err)
		}
		// Assert cold selection #1 resolves:
		// - Podway active session (<=4 uncached context shows)
		// - Haeryong Document (library-documents)
		// - Haepari Lock via live Go-core JoinRefs (realLockReqRef -> lock-pub!) with 0 leaked handles!
		// - Sorage Handoff (handoff.list)
		// - Gaori CTXRF correlated run (--context-ref)
		// - Scenario 5 outgoing unresolved badges (foreignDolgoraeRef -> not_indexed, foreignPodwayRef/foreignMulgaeRef -> not_indexed/foreign_scope)
		hasResolved := func(resp api.CorrelationLinksResponse, tool domain.ToolID, recordID string) bool {
			for _, l := range resp.Links {
				if l.Tool == tool && l.Status == correlation.StatusResolved && (recordID == "" || l.RecordID == recordID) {
					return true
				}
			}
			return false
		}
		if !hasResolved(resp1, domain.ToolPodway, pwActiveMain.ID) {
			t.Fatalf("cold #1 missing Podway active session %s: %s", pwActiveMain.ID, rawCold1)
		}
		if !hasResolved(resp1, domain.ToolHaeryong, hr.docID) {
			t.Fatalf("cold #1 missing Haeryong Document %s: %s", hr.docID, rawCold1)
		}
		if !hasResolved(resp1, domain.ToolHaepari, "") {
			t.Fatalf("cold #1 missing Haepari Lock resolved via live Go-core JoinRefs: %s", rawCold1)
		}
		if !hasResolved(resp1, domain.ToolSorage, sorageHandoffID) {
			t.Fatalf("cold #1 missing Sorage Handoff %s: %s", sorageHandoffID, rawCold1)
		}
		if !hasResolved(resp1, domain.ToolGaori, gaoriCorrelatedRunID) {
			t.Fatalf("cold #1 missing Gaori CTXRF run %s: %s", gaoriCorrelatedRunID, rawCold1)
		}
		// Verify per-selection <=1 domain read per non-Podway inactive tool!
		for _, inactiveTool := range []domain.ToolID{
			domain.ToolHaeryong, domain.ToolHaepari, domain.ToolSorage, domain.ToolMulgae, domain.ToolGaori, domain.ToolSanho,
		} {
			if got := cls1[string(inactiveTool)].DomainDataOrReverse; got > 1 {
				t.Fatalf("cold #1 violated <=1 read bound for %s: got %d", inactiveTool, got)
			}
		}

		// --- Exact Podway 6-Session Oracle (sel1=4+truncated, sel2=2+4hits, sel3=0) ---
		// Clear Podway specifically and query taskRef anchor on wsMain (which has 6 Podway sessions carrying taskRef!).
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
			WorkspaceID: wsID,
			WorktreeRef: mainWTRef,
			TargetRef:   taskRef,
			IsAnchor:    true,
		}
		mPW1 := tel.mark()
		rawPW1 := local.request(t, cockpitCorrelationPath, taskAnchorReq, http.StatusOK, nil)
		assertE30CleanPayload(t, "local.podway.sel1", rawPW1, false, concreteHandles)
		_, spPW1 := tel.diff(mPW1)
		shows1, st1, ar1 := pwShowsIn(spPW1)
		gulHost.cockpitTools.correlation.mu.Lock()
		auditPW1 := gulHost.cockpitTools.correlation.lastAudit
		gulHost.cockpitTools.correlation.mu.Unlock()
		if shows1 != 4 || auditPW1.PodwayUncachedShows != 4 || !auditPW1.PodwayBudgetTruncated {
			t.Fatalf("Podway 6-session oracle sel1: spawns=%d audit=%+v (want 4 uncached + truncated=true)", shows1, auditPW1)
		}
		if st1 > 1 || ar1 > 1 {
			t.Fatalf("Podway sel1 exceeded <=1 status/archive list per worktree: status=%d archive=%d", st1, ar1)
		}

		// sel2: remaining 2 archived sessions fetched (2 uncached + 4 cache hits; 0 status/archive inside 2s/10s cadence).
		mPW2 := tel.mark()
		_ = local.request(t, cockpitCorrelationPath, taskAnchorReq, http.StatusOK, nil)
		_, spPW2 := tel.diff(mPW2)
		shows2, st2, ar2 := pwShowsIn(spPW2)
		gulHost.cockpitTools.correlation.mu.Lock()
		auditPW2 := gulHost.cockpitTools.correlation.lastAudit
		gulHost.cockpitTools.correlation.mu.Unlock()
		if shows2 != 2 || auditPW2.PodwayUncachedShows != 2 || auditPW2.PodwayCacheHits != 4 {
			t.Fatalf("Podway 6-session oracle sel2: spawns=%d audit=%+v (want 2 uncached + 4 cache hits)", shows2, auditPW2)
		}
		if st2 != 0 || ar2 != 0 {
			t.Fatalf("Podway sel2 re-issued status/archive inside cadence window: status=%d archive=%d", st2, ar2)
		}

		// sel3: all 6 cached -> 0 context show spawns!
		mPW3 := tel.mark()
		_ = local.request(t, cockpitCorrelationPath, taskAnchorReq, http.StatusOK, nil)
		_, spPW3 := tel.diff(mPW3)
		shows3, st3, ar3 := pwShowsIn(spPW3)
		if shows3 != 0 || st3 != 0 || ar3 != 0 {
			t.Fatalf("Podway 6-session oracle sel3 expected 0/0/0, got shows=%d status=%d archive=%d", shows3, st3, ar3)
		}

		// Watch resync on Podway: preserves immutable context cache (0 context show) while re-issuing status --compact + archive list!
		gulHost.cockpitTools.correlation.onWatchResync(domain.ToolPodway)
		mPWResync := tel.mark()
		_ = local.request(t, cockpitCorrelationPath, taskAnchorReq, http.StatusOK, nil)
		_, spPWResync := tel.diff(mPWResync)
		showsR, stR, arR := pwShowsIn(spPWResync)
		if showsR != 0 || stR != 1 || arR != 1 {
			t.Fatalf("Podway Watch resync expected 0 context show + 1 status + 1 archive list, got shows=%d status=%d archive=%d", showsR, stR, arR)
		}

		// --- §7.2 Task / Epic / Commit Anchor Click-Through (incl. Live Sanho application_commit!) ---
		rawCommitAnchor := local.request(t, cockpitCorrelationPath, api.CorrelationRequest{
			WorkspaceID: wsID,
			WorktreeRef: mainWTRef,
			TargetRef:   commitRef,
			IsAnchor:    true,
		}, http.StatusOK, nil)
		assertE30CleanPayload(t, "local.commitAnchor", rawCommitAnchor, false, concreteHandles)
		var commitResp api.CorrelationLinksResponse
		if err := json.Unmarshal(rawCommitAnchor, &commitResp); err != nil {
			t.Fatal(err)
		}
		if !hasResolved(commitResp, domain.ToolSanho, sanhoSetup.canonicalID) {
			t.Fatalf("commit anchor %s did not resolve live Sanho v0.2.11 entry %s: %s", commitRef, sanhoSetup.canonicalID, rawCommitAnchor)
		}
		if !hasResolved(commitResp, domain.ToolDolgorae, dolgSessID) || !hasResolved(commitResp, domain.ToolMulgae, mulgaeRunID) {
			t.Fatalf("commit anchor missing Dolgorae/Mulgae links: %s", rawCommitAnchor)
		}
		// Verify SANHO_HOME remained byte-for-byte invariant during Gul observation!
		sanhofixture.AssertHomeUnchanged(t, sanhoHomeBeforeGul)

		// --- Post-Visit / Selection #2: Haeryong Version/Job/Draft (0-ref join), Haepari Job, Sorage Memo & target-only Channel ---
		// Passive Library Console reads populate Version, Job, and Draft (0-ref join).
		for _, consoleCall := range []struct {
			op   string
			path string
		}{
			{"library-version", "/api/v1/versions/" + hr.verID},
			{"get-jobs-id", "/api/v1/jobs/" + hr.jobID},
			{"get-drafts", "/api/v1/drafts"},
		} {
			raw := local.request(t, "/gul.v2.Library/Console", map[string]any{
				"method": "GET", "path": consoleCall.path,
			}, http.StatusOK, nil)
			assertE30CleanPayload(t, "local.Library.Console."+consoleCall.op, raw, true, concreteHandles)
			if consoleCall.op == "get-drafts" && strings.Contains(string(raw), `"context_refs"`) {
				t.Fatalf("Haeryong Draft read DTO must expose 0 context_refs: %s", raw)
			}
		}
		// Passive Sorage channel.list + selection #2 (fetches memo.list & jobs.list).
		chListRaw := local.invoke(t, router.Request{Tool: domain.ToolSorage, Operation: "channel.list"}, http.StatusOK)
		assertE30CleanPayload(t, "local.sorage.channel.list", chListRaw, false, concreteHandles)
		// Selection #2 on taskRef fetches Haepari jobs.list and Sorage memo.list (since locks/handoffs are TTL-cached).
		rawPost2 := local.request(t, cockpitCorrelationPath, api.CorrelationRequest{
			WorkspaceID: wsID,
			WorktreeRef: mainWTRef,
			TargetRef:   taskRef,
			IsAnchor:    true,
		}, http.StatusOK, nil)
		assertE30CleanPayload(t, "local.postVisit.taskRef", rawPost2, false, concreteHandles)
		var respPost2 api.CorrelationLinksResponse
		if err := json.Unmarshal(rawPost2, &respPost2); err != nil {
			t.Fatal(err)
		}
		if !hasResolved(respPost2, domain.ToolHaeryong, hr.verID) || !hasResolved(respPost2, domain.ToolHaeryong, hr.jobID) {
			t.Fatalf("post-visit task anchor missing Haeryong version/job: %s", rawPost2)
		}
		if !hasResolved(respPost2, domain.ToolHaepari, hpJobID) {
			t.Fatalf("post-visit task anchor missing Haepari job %s: %s", hpJobID, rawPost2)
		}
		if !hasResolved(respPost2, domain.ToolSorage, sorageMemoID) {
			t.Fatalf("post-visit task anchor missing Sorage memo %s: %s", sorageMemoID, rawPost2)
		}
		// Verify Sorage Handoff -> target-only Channel resolution.
		rawHoLinks := local.request(t, cockpitCorrelationPath, api.CorrelationRequest{
			Tool: domain.ToolSorage, Kind: "handoff", RecordID: sorageHandoffID,
		}, http.StatusOK, nil)
		assertE30CleanPayload(t, "local.handoff.links", rawHoLinks, false, concreteHandles)
		var hoResp api.CorrelationLinksResponse
		if err := json.Unmarshal(rawHoLinks, &hoResp); err != nil {
			t.Fatal(err)
		}
		sawTargetOnlyChan := false
		for _, l := range hoResp.Links {
			if l.Ref == sorageChanRef && l.Status == correlation.StatusResolved && l.TargetOnly && l.RecordID == sorageChanUUID {
				sawTargetOnlyChan = true
			}
		}
		if !sawTargetOnlyChan {
			t.Fatalf("Sorage handoff missing target-only channel %s: %s", sorageChanRef, rawHoLinks)
		}

		// Non-vacuous live Go-core JoinRefs proof: sorageJoinRefOnlyID carries ONLY realLockReqRef
		// (zero shared taskRef/repoRef/dolgSessRef!) and MUST resolve the live Haepari v0.1.2 lock
		// ("mulgae-review") while stripping ALL lock-request/request_id/grant_id handles from the wire!
		rawJoinOnly := remote.request(t, cockpitCorrelationPath, api.CorrelationRequest{
			Tool: domain.ToolSorage, Kind: "handoff", RecordID: sorageJoinRefOnlyID, ActiveTool: domain.ToolSorage,
		}, http.StatusOK, nil)
		assertE30CleanPayload(t, "remote.joinRefOnly.links", rawJoinOnly, false, concreteHandles)
		var joinOnlyResp api.CorrelationLinksResponse
		if err := json.Unmarshal(rawJoinOnly, &joinOnlyResp); err != nil {
			t.Fatal(err)
		}
		if !hasResolved(joinOnlyResp, domain.ToolHaepari, "mulgae-review") {
			t.Fatalf("non-vacuous Go-core JoinRefs proof failed: expected Haepari lock mulgae-review solely via realLockReqRef, got: %s", rawJoinOnly)
		}

		// --- Remote Ingress Warm Check (cache=0 uncached Podway shows) + Clean Remote Cold Check ---
		mRemWarm := tel.mark()
		rawRemWarm := remote.request(t, cockpitCorrelationPath, taskAnchorReq, http.StatusOK, nil)
		assertE30CleanPayload(t, "remote.warm.taskAnchor", rawRemWarm, false, concreteHandles)
		_, spRemWarm := tel.diff(mRemWarm)
		remWarmShows, _, _ := pwShowsIn(spRemWarm)
		if remWarmShows != 0 {
			t.Fatalf("remote warm query spawned %d uncached Podway context show calls, want 0", remWarmShows)
		}
		// Clear Graph + caches and run clean cold selection on simulated Tailnet remote ingress!
		for _, tool := range domain.ToolIDs() {
			gulHost.cockpitTools.correlation.clearTool(tool)
		}
		remSessGetRaw := remote.request(t, rpc.SessionServiceGetSessionProcedure, &pb.GetSessionRequest{SessionId: dolgSessID}, http.StatusOK, nil)
		assertE30CleanPayload(t, "remote.GetSession", remSessGetRaw, false, concreteHandles)
		rawRemCold := remote.request(t, cockpitCorrelationPath, api.CorrelationRequest{
			WorkspaceID: wsID,
			WorktreeRef: mainWTRef,
			TargetRef:   dolgSessRef,
			IsAnchor:    false,
			Tool:        domain.ToolDolgorae,
			Kind:        "session",
			RecordID:    dolgSessID,
			ActiveTool:  domain.ToolDolgorae,
		}, http.StatusOK, nil)
		assertE30CleanPayload(t, "remote.cold.session", rawRemCold, false, concreteHandles)
		var remColdResp api.CorrelationLinksResponse
		if err := json.Unmarshal(rawRemCold, &remColdResp); err != nil {
			t.Fatal(err)
		}
		if !hasResolved(remColdResp, domain.ToolPodway, pwActiveMain.ID) || !hasResolved(remColdResp, domain.ToolHaeryong, hr.docID) {
			t.Fatalf("remote cold session missing Podway/Haeryong resolved links: %s", rawRemCold)
		}

		evidence["scenario_1_to_3_cold_and_post_visit"] = map[string]any{
			"pass":                         true,
			"cold1_classification":         cls1,
			"podway_6session_oracle":       map[string]int{"sel1_shows": shows1, "sel2_shows": shows2, "sel3_shows": shows3, "resync_shows": showsR, "resync_status": stR, "resync_archive": arR},
			"remote_warm_podway_shows":     remWarmShows,
			"sanho_home_unchanged":         true,
			"haeryong_describe_ctx_refs":   true,
			"haeryong_draft_zero_dto_refs": true,
			"haepari_live_join_refs_ok":    true,
		}
	})

	// =========================================================================
	// PHASE C: Scenario 4 (Live Unreferenced Dolgorae/Podway + Gaori CTXRF Fixture >187B)
	// =========================================================================
	t.Run("Scenario4UnreferencedAndOversizedGaoriFixture", func(t *testing.T) {
		// 1. Live unreferenced Dolgorae session (0 context_refs -> clean empty links).
		_ = local.request(t, rpc.SessionServiceGetSessionProcedure, &pb.GetSessionRequest{SessionId: dolgUnrefID}, http.StatusOK, nil)
		rawUnrefDolg := remote.request(t, cockpitCorrelationPath, api.CorrelationRequest{
			Tool: domain.ToolDolgorae, Kind: "session", RecordID: dolgUnrefID, WorkspaceID: wsForeignID, ActiveTool: domain.ToolDolgorae,
		}, http.StatusOK, nil)
		assertE30CleanPayload(t, "s4.dolgorae.unref", rawUnrefDolg, false, concreteHandles)
		var uDolg api.CorrelationLinksResponse
		if err := json.Unmarshal(rawUnrefDolg, &uDolg); err != nil || len(uDolg.Links) != 0 {
			t.Fatalf("live unreferenced Dolgorae session expected 0 links, got err=%v links=%+v", err, uDolg.Links)
		}

		// 2. Live unreferenced Podway v0.2.20 session on wtLinked (0 context_refs -> clean empty links).
		rawUnrefPW := remote.request(t, cockpitCorrelationPath, api.CorrelationRequest{
			Tool: domain.ToolPodway, Kind: "podway_session", RecordID: pwUnrefLinked.ID,
			WorkspaceID: wsID, WorktreeRef: linkedWTRef, ActiveTool: domain.ToolPodway,
		}, http.StatusOK, nil)
		assertE30CleanPayload(t, "s4.podway.unref", rawUnrefPW, false, concreteHandles)
		var uPW api.CorrelationLinksResponse
		if err := json.Unmarshal(rawUnrefPW, &uPW); err != nil || len(uPW.Links) != 0 {
			t.Fatalf("live unreferenced Podway session expected 0 links, got err=%v links=%+v", err, uPW.Links)
		}

		// 3. Gaori CTXRF fixture (explicitly disclosed as Phase 1 fixture pending E31):
		//    Passively index via Invoke `runs list`, then verify unreferenced run (0 links)
		//    AND >187B R1-27 scoped run queried by record_id (up to 4096B, omitted from target_ref)!
		_ = local.invoke(t, router.Request{Tool: domain.ToolGaori, Operation: "runs list", Workspace: wsID, WorktreeRef: mainWTRef}, http.StatusOK)

		rawUnrefGaori := remote.request(t, cockpitCorrelationPath, api.CorrelationRequest{
			Tool: domain.ToolGaori, Kind: "run", RecordID: gaoriUnrefID,
			WorkspaceID: wsID, WorktreeRef: mainWTRef, ActiveTool: domain.ToolGaori,
		}, http.StatusOK, nil)
		var uGaori api.CorrelationLinksResponse
		if err := json.Unmarshal(rawUnrefGaori, &uGaori); err != nil || len(uGaori.Links) != 0 {
			t.Fatalf("Gaori CTXRF fixture unreferenced run expected 0 links, got err=%v links=%+v", err, uGaori.Links)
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
			t.Fatalf("R1-27 >187B Gaori run must omit self SubjectRef, got %q", longResp.SubjectRef)
		}
		if len(longResp.Links) == 0 {
			t.Fatalf("R1-27 >187B Gaori run lost caller context_refs links: %s", rawLongGaori)
		}

		evidence["scenario_4_unreferenced_and_r1_27"] = map[string]any{
			"pass":                       true,
			"live_dolgorae_unreferenced": true,
			"live_podway_unreferenced":   true,
			"gaori_unreferenced_fixture": true,
			"gaori_oversized_r1_27_len":  len(gaoriLongID),
			"disclosure":                 "Gaori unreferenced and >187B R1-27 scoped checks executed on Phase 1 Gaori CTXRF fixture pending E31-T1/E31-T2 live Gaori cutover; live unreferenced checks also verified on Dolgorae 2e5235a3 and Podway v0.2.20.",
		}
	})

	// =========================================================================
	// PHASE D: Scenario 5 (Foreign / Unknown / Unindexed / Short SHA / Fail-Closed 400 & 403)
	// =========================================================================
	t.Run("Scenario5GracefulDegradationAndFailClosed", func(t *testing.T) {
		// 1. Outgoing unresolved badges on indexed live Dolgorae session:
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
			t.Fatalf("Scenario 5 missing foreign Dolgorae not_indexed badge: %s", rawS5)
		}

		// 2. foreign_scope via repo-less Task anchor on a subject record without RepoRef
		//    (exercised cleanly through Graph on a global Sorage record or cross-scope ref).
		sorageForeignID := "h-e30-s5-foreign"
		sorageProxy.fixture.AddHandoff(handoffs.HandoffRecord{
			ID: sorageForeignID, Title: "S5 Foreign Scope", Summary: "Unscoped task anchor",
			State: "pending", RowVersion: 1, Revision: 1,
			SenderProjectID: "11111111-1111-4111-8111-111111111111", SenderSlug: "alpha", SenderPath: handoffs.CanarySenderPath,
			RecipientID: "22222222-2222-4222-8222-222222222222", RecipientSlug: "beta",
			CreatedAt: "2026-12-21T10:02:00Z", UpdatedAt: "2026-12-21T10:02:00Z",
			ContextRefs:  []string{"aq:aquarium:task:FOREIGN-T1"},
			ArtifactBody: []byte("# S5\n"),
		})
		_ = local.invoke(t, router.Request{Tool: domain.ToolSorage, Operation: "handoff.get", Arguments: router.Arguments{Params: map[string]string{"id": sorageForeignID}}}, http.StatusOK)
		rawForeignScope := remote.request(t, cockpitCorrelationPath, api.CorrelationRequest{
			Tool: domain.ToolSorage, Kind: "handoff", RecordID: sorageForeignID, ActiveTool: domain.ToolSorage,
		}, http.StatusOK, nil)
		if !strings.Contains(string(rawForeignScope), `"reason":"foreign_scope"`) {
			t.Fatalf("Scenario 5 missing foreign_scope reason on repo-less roadmap anchor: %s", rawForeignScope)
		}

		// 3. Short SHA: HTTP 200 (0 spawns) on GetCorrelationLinks vs HTTP 400 on Library Console!
		mShort := tel.mark()
		rawShortCorr := remote.request(t, cockpitCorrelationPath, api.CorrelationRequest{
			TargetRef: "aq:git:commit:abc1234", IsAnchor: true,
		}, http.StatusOK, nil)
		reqsS, spawnsS := tel.diff(mShort)
		if len(reqsS) != 0 || len(spawnsS) != 0 {
			t.Fatalf("short SHA GetCorrelationLinks triggered upstream calls: http=%d cli=%d", len(reqsS), len(spawnsS))
		}
		if !strings.Contains(string(rawShortCorr), `"links":[]`) && !strings.Contains(string(rawShortCorr), `"status":"unresolved"`) {
			t.Fatalf("unexpected short SHA GetCorrelationLinks body: %s", rawShortCorr)
		}

		mShortLib := tel.mark()
		_ = remote.request(t, "/gul.v2.Library/Console", map[string]any{
			"method": "GET", "path": "/api/v1/documents?context_ref=" + url.QueryEscape("aq:git:commit:abc1234"),
		}, http.StatusBadRequest, nil)
		reqsSL, spawnsSL := tel.diff(mShortLib)
		if len(reqsSL) != 0 || len(spawnsSL) != 0 {
			t.Fatalf("short SHA Library Console triggered upstream calls: http=%d cli=%d", len(reqsSL), len(spawnsSL))
		}

		// 4. Unregistered WorktreeRef with WorkspaceID -> HTTP 403 Denied!
		_ = remote.request(t, cockpitCorrelationPath, api.CorrelationRequest{
			WorkspaceID: wsID,
			WorktreeRef: "aq:git:worktree:" + strings.Repeat("9", 64),
			TargetRef:   taskRef,
			IsAnchor:    true,
		}, http.StatusForbidden, nil)

		// 5. Handle / internal scope injection fail-closed HTTP 400 with 0 upstream calls on BOTH local and remote!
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
				hBad, sBad := tel.diff(mBad)
				if len(hBad) != 0 || len(sBad) != 0 {
					t.Fatalf("%s fail-closed 400 payload %v triggered upstream calls: http=%d cli=%d", ingress.name, badPayload, len(hBad), len(sBad))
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
	// PHASE E: Scenario 6 (Live Filters, Interval Concurrency & Mulgae Floors, >=60s Idle Window, Per-Trigger Diffs)
	// =========================================================================
	t.Run("Scenario6FiltersCadenceConcurrencyAndIdleWindow", func(t *testing.T) {
		// 1. Live Dolgorae filter: Workspace + context_ref=aq:podway:session:<pwActive>
		rawDolgFilt := local.request(t, rpc.SessionServiceListSessionsProcedure, &pb.ListSessionsRequest{
			WorkspaceId: &wsID,
			ContextRef:  &pwActiveRef,
		}, http.StatusOK, nil)
		assertE30CleanPayload(t, "s6.dolgorae.filter", rawDolgFilt, false, concreteHandles)
		if !strings.Contains(string(rawDolgFilt), dolgSessID) || strings.Contains(string(rawDolgFilt), dolgUnrefID) {
			t.Fatalf("live Dolgorae Workspace+context_ref filter mismatch: %s", rawDolgFilt)
		}

		// 2. Live Haeryong K10 ?context_ref= filter on Documents AND Jobs!
		for _, item := range []struct {
			op     string
			path   string
			wantID string
		}{
			{"library-documents", "/api/v1/documents?context_ref=" + url.QueryEscape(taskRef), hr.docID},
			{"get-jobs", "/api/v1/jobs?context_ref=" + url.QueryEscape(taskRef), hr.jobID},
		} {
			rawHrFilt := remote.request(t, "/gul.v2.Library/Console", map[string]any{
				"method": "GET", "path": item.path,
			}, http.StatusOK, nil)
			assertE30CleanPayload(t, "s6.haeryong.filter."+item.op, rawHrFilt, true, concreteHandles)
			if !strings.Contains(string(rawHrFilt), item.wantID) {
				t.Fatalf("live Haeryong K10 %s ?context_ref=%s missing %s: %s", item.op, taskRef, item.wantID, rawHrFilt)
			}
		}

		// 3. Gaori CTXRF fixture --context-ref filter (explicitly disclosed fixture).
		rawGaoriFilt := remote.invoke(t, router.Request{
			Tool: domain.ToolGaori, Operation: "runs list", Workspace: wsID, WorktreeRef: mainWTRef,
			CLI: &clirunner.ReadParams{Scope: "all", IncludeRunning: true, Limit: 50, ContextRef: pwActiveRef},
		}, http.StatusOK)
		assertE30CleanPayload(t, "s6.gaori.filter", rawGaoriFilt, false, concreteHandles)
		if !strings.Contains(string(rawGaoriFilt), gaoriCorrelatedRunID) {
			t.Fatalf("Gaori CTXRF --context-ref filter missing %s: %s", gaoriCorrelatedRunID, rawGaoriFilt)
		}

		// 4. Concurrent local + remote selections across the 2 registered worktrees (wsMain & wtLinked):
		//    Runner.acquire enforces global per-root exclusivity, so live observed peak interval
		//    concurrency across 2 roots stays within Podway <=4/<=1 and Sanho <=2/<=1 (overall 4/2
		//    cap queuing under >4/>2 distinct roots is covered by hermetic internal/cockpit/clirunner tests).
		gulHost.cockpitTools.correlation.clearTool(domain.ToolPodway)
		gulHost.cockpitTools.correlation.clearTool(domain.ToolSanho)
		mConc := tel.mark()
		var wg sync.WaitGroup
		for i := 0; i < 6; i++ {
			b := local
			if i%2 == 1 {
				b = remote
			}
			wt := mainWTRef
			if i%3 == 0 {
				wt = linkedWTRef
			}
			wg.Add(1)
			go func(br platformBrowser, worktree string) {
				defer wg.Done()
				_ = br.request(t, cockpitCorrelationPath, api.CorrelationRequest{
					WorkspaceID: wsID, WorktreeRef: worktree, TargetRef: commitRef, IsAnchor: true,
				}, http.StatusOK, nil)
			}(b, wt)
		}
		wg.Wait()
		_, spConc := tel.diff(mConc)
		pwOver, pwPerWT := e30MaxIntervalConcurrency(spConc, domain.ToolPodway)
		shOver, shPerWT := e30MaxIntervalConcurrency(spConc, domain.ToolSanho)
		if pwOver == 0 || pwOver > 4 || pwPerWT > 1 {
			t.Fatalf("Podway interval concurrency violated §6.8: overall=%d (want 1..4) perWT=%d (want <=1)", pwOver, pwPerWT)
		}
		if shOver == 0 || shOver > 2 || shPerWT > 1 {
			t.Fatalf("Sanho interval concurrency violated §6.8: overall=%d (want 1..2) perWT=%d (want <=1)", shOver, shPerWT)
		}

		//    (b) Live Mulgae 10s (`status`) and 30s (`runs list`) cadence floors:
		//        2 reads inside each floor key must produce == 1 actual CLI spawn!
		gulHost.cockpitTools.mulgae.purge()
		mMg := tel.mark()
		for i := 0; i < 2; i++ {
			_ = local.invoke(t, router.Request{
				Tool: domain.ToolMulgae, Operation: "runs list", Workspace: wsID,
				CLI: &clirunner.ReadParams{Limit: 20},
			}, http.StatusOK)
		}
		for i := 0; i < 2; i++ {
			_ = local.invoke(t, router.Request{
				Tool: domain.ToolMulgae, Operation: "status", Workspace: wsID,
				CLI: &clirunner.ReadParams{RunID: mulgaeRunID},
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
			t.Fatalf("Mulgae §6.8 floor non-vacuity failed: runs_list_spawns=%d (want 1), status_spawns=%d (want 1)", mgListSpawns, mgStatusSpawns)
		}

		// 5. >= 60s Idle Window (2x 30s Mulgae floor) WITH positive control (active Podway Watch)!
		//    All seeded producer activity is already terminal. Open a single Podway Watch on wsMain
		//    as the active area positive control (>0 Podway polls), hold for 62 seconds, and verify
		//    ALL inactive tools have strictly 0 domain_data_or_reverse calls!
		watchStream := local.openCockpitWatch(t, map[string]any{
			"tool": "podway", "workspace": wsID, "worktree_ref": mainWTRef,
		}, 70*time.Second)
		time.Sleep(1 * time.Second) // Let initial Watch snapshot settle.
		mIdle := tel.mark()
		t.Log("Scenario 6: holding 62s idle window (2x 30s Mulgae floor) with active Podway Watch positive control...")
		time.Sleep(62 * time.Second)
		watchStream.close()
		hIdle, sIdle := tel.diff(mIdle)
		idleTable := e30ClassifyDiff(hIdle, sIdle)

		// Positive control: active tool (Podway) MUST have > 0 Watch reads in the 62s window!
		if idleTable[string(domain.ToolPodway)].DomainDataOrReverse == 0 {
			t.Fatalf("positive control failed: active Podway Watch recorded 0 reads in 62s idle window: %+v", idleTable)
		}
		// Inactive tools MUST have strictly 0 domain_data_or_reverse calls in the 62s window!
		for _, inactive := range []domain.ToolID{
			domain.ToolDolgorae, domain.ToolHaeryong, domain.ToolHaepari, domain.ToolSorage,
			domain.ToolMulgae, domain.ToolGaori, domain.ToolSanho,
		} {
			if got := idleTable[string(inactive)].DomainDataOrReverse; got != 0 {
				t.Fatalf("62s idle window violated 0 inactive domain polls for %s: got %d (full table: %+v)", inactive, got, idleTable)
			}
		}

		// 6. Per-trigger diffs: quiesce -> snapshot -> single action -> settle -> diff!
		measureTrigger := func(name string, fn func()) map[string]e30ToolBreakdown {
			time.Sleep(150 * time.Millisecond)
			m := tel.mark()
			fn()
			time.Sleep(150 * time.Millisecond)
			hr, sr := tel.diff(m)
			return e30ClassifyDiff(hr, sr)
		}
		triggerDiffs := map[string]any{
			"record_selection": measureTrigger("record_selection", func() {
				_ = local.request(t, cockpitCorrelationPath, api.CorrelationRequest{
					Tool: domain.ToolDolgorae, Kind: "session", RecordID: dolgSessID,
					WorkspaceID: wsID, WorktreeRef: mainWTRef, ActiveTool: domain.ToolDolgorae,
				}, http.StatusOK, nil)
			}),
			"anchor_click": measureTrigger("anchor_click", func() {
				_ = local.request(t, cockpitCorrelationPath, api.CorrelationRequest{
					WorkspaceID: wsID, WorktreeRef: mainWTRef, TargetRef: epicRef, IsAnchor: true,
				}, http.StatusOK, nil)
			}),
			"watch_resync_reviews": measureTrigger("watch_resync_reviews", func() {
				gulHost.cockpitTools.correlation.onWatchResync(domain.ToolMulgae)
			}),
			"watch_resync_checks": measureTrigger("watch_resync_checks", func() {
				gulHost.cockpitTools.correlation.onWatchResync(domain.ToolGaori)
			}),
		}

		evidence["scenario_6_filters_cadence_and_idle"] = map[string]any{
			"pass":                         true,
			"dolgorae_live_filter_ok":      true,
			"haeryong_docs_jobs_filter_ok": true,
			"gaori_fixture_filter_ok":      true,
			"podway_interval_concurrency":  map[string]int{"max_overall": pwOver, "max_per_worktree": pwPerWT},
			"sanho_interval_concurrency":   map[string]int{"max_overall": shOver, "max_per_worktree": shPerWT},
			"mulgae_floor_spawns":          map[string]int{"runs_list_30s": mgListSpawns, "status_10s": mgStatusSpawns},
			"idle_window_seconds":          62,
			"idle_classification_table":    idleTable,
			"trigger_diffs":                triggerDiffs,
		}
	})

	// =========================================================================
	// PHASE F: Headless Chromium Live-Server Verification (Mac-Local + Simulated Tailnet Remote)
	// =========================================================================
	t.Run("LiveAssembledBrowserLocalAndRemote", func(t *testing.T) {
		specPath := filepath.Join(root, "browser-spec.json")
		reportPath := filepath.Join(root, "browser-report.json")
		spec := map[string]any{
			"local_origin":        gulHost.Origin(),
			"tailnet_host":        tailnetHost,
			"password":            platformPassword,
			"workspace_id":        wsID,
			"worktree_ref":        mainWTRef,
			"dolgorae_session_id": dolgSessID,
			"task_ref":            taskRef,
			"mulgae_run_id":       mulgaeRunID,
			"haepari_job_id":      hpJobID,
			"gaori_run_id":        gaoriCorrelatedRunID,
			"sorage_handoff_id":   sorageHandoffID,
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
		script := filepath.Join(repoRoot, "frontend", "browser", "verify-e30-live.py")
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, "python3", "-B", script, "--spec", specPath, "--report-out", reportPath)
		cmd.Dir = repoRoot
		// Strip GUL_TEST_HEADED explicitly and isolate TMPDIR.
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
			t.Fatalf("verify-e30-live.py failed: %v\n%s", err, out)
		}
		repRaw, err := os.ReadFile(reportPath)
		if err != nil {
			t.Fatalf("read browser report: %v", err)
		}
		var rep map[string]any
		if err := json.Unmarshal(repRaw, &rep); err != nil {
			t.Fatalf("decode browser report: %v (%s)", err, repRaw)
		}
		evidence["live_browser_verification"] = rep
	})

	// =========================================================================
	// PHASE G: D50 (Dolgorae Disabled + D33 Survival) & R2-25 / Workspace Detach Isolation
	// =========================================================================
	t.Run("D50AndR225AndWorkspaceIsolation", func(t *testing.T) {
		// 1. D50: Disable Dolgorae live via SettingsService.Update -> 0 Dolgorae UDS requests while disabled,
		//    Dolgorae Graph records evicted, ListSessions fails closed, while other 8 areas
		//    and cross-links (Podway <-> Mulgae <-> Haeryong <-> Haepari <-> Sanho <-> Fixtures) keep working!
		initialSet := new(pb.SettingsSnapshot)
		desktop.rpc(t, rpc.SettingsServiceGetProcedure, &pb.SettingsServiceGetRequest{}, initialSet)
		disabled := false
		updatedSet := new(pb.SettingsSnapshot)
		desktop.rpc(t, rpc.SettingsServiceUpdateProcedure, &pb.SettingsServiceUpdateRequest{
			ExpectedRevision:  initialSet.GetRevision(),
			DolgoraeEnabled:   &disabled,
			DolgoraeAutoStart: &disabled,
		}, updatedSet)
		// Wait briefly for any in-flight health poll to settle.
		time.Sleep(250 * time.Millisecond)
		mD50 := tel.mark()

		// ListSessions must fail closed while disabled.
		_ = local.request(t, rpc.SessionServiceListSessionsProcedure, &pb.ListSessionsRequest{}, http.StatusBadRequest, nil)

		// Cross-links across other areas (Task anchor -> Podway, Mulgae, Haeryong, Haepari, Gaori, Sorage) MUST keep resolving!
		rawD50 := remote.request(t, cockpitCorrelationPath, api.CorrelationRequest{
			WorkspaceID: wsID, WorktreeRef: mainWTRef, TargetRef: taskRef, IsAnchor: true,
		}, http.StatusOK, nil)
		assertE30CleanPayload(t, "d50.taskAnchor", rawD50, false, concreteHandles)
		if !strings.Contains(string(rawD50), pwActiveMain.ID) || !strings.Contains(string(rawD50), hr.docID) {
			t.Fatalf("D50 disabled Dolgorae broke other areas' cross-links: %s", rawD50)
		}
		if strings.Contains(string(rawD50), dolgSessID) {
			t.Fatalf("D50 disabled Dolgorae still returned Dolgorae session link: %s", rawD50)
		}
		hD50, _ := tel.diff(mD50)
		for _, req := range hD50 {
			if req.Tool == domain.ToolDolgorae {
				t.Fatalf("D50 disabled Dolgorae still emitted UDS HTTP request: %+v", req)
			}
		}

		// Verify Scenario 5 tool_unavailable badge: querying Sorage handoff (which references dolgSessRef)
		// while Dolgorae is disabled downgrades the outgoing Dolgorae ref cleanly to tool_unavailable (HTTP 200)!
		rawD50Ho := remote.request(t, cockpitCorrelationPath, api.CorrelationRequest{
			Tool: domain.ToolSorage, Kind: "handoff", RecordID: sorageHandoffID, ActiveTool: domain.ToolSorage,
		}, http.StatusOK, nil)
		assertE30CleanPayload(t, "d50.handoff.toolUnavailable", rawD50Ho, false, concreteHandles)
		if !strings.Contains(string(rawD50Ho), `"reason":"tool_unavailable"`) {
			t.Fatalf("D50 disabled Dolgorae did not downgrade outgoing dolgSessRef to tool_unavailable: %s", rawD50Ho)
		}

		// 2. R2-25: Stop Haepari proxy -> Haepari degrades cleanly while Podway/Haeryong/Sorage/Mulgae cross-links keep working!
		stopHpProxy()
		gulHost.InvalidateCockpitRegistration(domain.ToolHaepari)
		rawR225 := remote.request(t, cockpitCorrelationPath, api.CorrelationRequest{
			WorkspaceID: wsID, WorktreeRef: mainWTRef, TargetRef: taskRef, IsAnchor: true,
		}, http.StatusOK, nil)
		assertE30CleanPayload(t, "r225.taskAnchor", rawR225, false, concreteHandles)
		if !strings.Contains(string(rawR225), pwActiveMain.ID) || !strings.Contains(string(rawR225), hr.docID) {
			t.Fatalf("R2-25 stopped Haepari broke remaining cross-links: %s", rawR225)
		}

		// 3. Workspace detach isolation: remove wsForeignID -> its Dolgorae/tool records drop cleanly.
		desktop.request(t, rpc.WorkspaceServiceRemoveProcedure, &pb.WorkspaceServiceRemoveRequest{
			WorkspaceId: wsForeignID,
		}, http.StatusOK, nil)
		_ = remote.request(t, cockpitCorrelationPath, api.CorrelationRequest{
			WorkspaceID: wsForeignID, TargetRef: taskRef, IsAnchor: true,
		}, http.StatusForbidden, nil)

		// 4. D32/D33: Stop Gul Host -> isolated dolgorae serve MUST survive!
		//    (First-registered tracker cleanup kills the isolated dolgorae PGID afterwards for 0/0/0.)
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

		evidence["d50_r225_workspace_and_d33"] = map[string]any{
			"pass":                          true,
			"d50_dolgorae_uds_reqs":         0,
			"d50_other_areas_working":       true,
			"d50_tool_unavailable_badge":    true,
			"r225_haepari_stopped_ok":       true,
			"workspace_detach_403_verified": true,
			"d33_dolgorae_survived_stop":    true,
		}
	})
}

func e30RunMulgaeReview(t *testing.T, mgEnv *e27MulgaeEnv, hp *e27Haepari, project string, contextRefs ...string) string {
	t.Helper()
	args := []string{"review", "--head", "--roles", "logic", "--output", "json"}
	for _, ref := range contextRefs {
		args = append(args, "--context-ref", ref)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, mgEnv.binary, args...)
	cmd.Dir = project
	cmd.Env = mgEnv.writeEnv(hp)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	mgEnv.trackCmd(cmd)
	err := cmd.Run()
	mgEnv.untrackCmd(cmd)
	if err != nil {
		t.Fatalf("e30-live-mulgae-review failed (%v): stdout=%s stderr=%s\ndiagnostics=%s",
			err, stdout.String(), stderr.String(), readE27Diagnostics(project, stdout.Bytes()))
	}
	var env struct {
		Result struct {
			SessionID string `json:"session_id"`
			RunID     string `json:"run_id"`
		} `json:"result"`
	}
	if decErr := json.Unmarshal(stdout.Bytes(), &env); decErr != nil || env.Result.RunID == "" {
		t.Fatalf("e30-live-mulgae-review decode envelope: err=%v stdout=%s stderr=%s", decErr, stdout.String(), stderr.String())
	}
	return env.Result.RunID
}

// Unused helper guard for slices.
var _ = slices.Contains[[]string, string]
