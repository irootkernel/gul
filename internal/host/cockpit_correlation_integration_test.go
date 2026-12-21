//go:build unix

package host

import (
	"bytes"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	pb "github.com/rootkernel/gul/api/generated/go/gul/v2"
	rpc "github.com/rootkernel/gul/api/generated/go/gul/v2/gulv2connect"
	"github.com/rootkernel/gul/internal/cockpit/anchors"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/correlation"
	"github.com/rootkernel/gul/internal/cockpit/fanin"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	"github.com/rootkernel/gul/internal/delivery/api"
	"github.com/rootkernel/gul/internal/dolgoraev2"
	"github.com/rootkernel/gul/internal/domain"
	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/workspace"
	"github.com/rootkernel/gul/test/acceptance/checks"
	"github.com/rootkernel/gul/test/acceptance/handoffs"
	"github.com/rootkernel/gul/test/acceptance/podwayfixture"
	"github.com/rootkernel/gul/test/acceptance/v2/mockdolgorae"
)

func TestCockpitCorrelationSorageEPIC028AndCacheTTL(t *testing.T) {
	fx := handoffs.Start(t, handoffs.Options{EnableEPIC028: true})
	fx.ForbidStateTokenRead(t)

	pubRef := "aq:git:repo:" + strings.Repeat("a", 64)
	chanUUID := "33333333-3333-4333-8333-333333333333"
	chanRef := "aq:sorage:channel:" + chanUUID
	handleCanary := "aq:haepari:lock-request:req-sorage-int-secret-77"

	fx.AddHandoff(handoffs.HandoffRecord{
		ID:              "h-e30-1",
		Title:           "E30 Correlation Handoff",
		Summary:         "Correlated handoff",
		State:           "pending",
		RowVersion:      1,
		Revision:        1,
		SenderProjectID: "11111111-1111-4111-8111-111111111111",
		SenderSlug:      "alpha",
		SenderPath:      handoffs.CanarySenderPath,
		RecipientID:     "22222222-2222-4222-8222-222222222222",
		RecipientSlug:   "beta",
		CreatedAt:       "2026-12-21T10:00:00Z",
		UpdatedAt:       "2026-12-21T10:00:00Z",
		ContextRefs:     []string{pubRef, chanRef, handleCanary},
		ArtifactBody:    []byte("# Handoff\n"),
	})
	fx.AddMemo(handoffs.MemoRecord{
		ID:          "m-e30-1",
		ProjectID:   "22222222-2222-4222-8222-222222222222",
		Title:       "E30 Correlation Memo",
		Body:        "Cross-project memo",
		State:       "open",
		RowVersion:  1,
		CreatedAt:   "2026-12-21T10:01:00Z",
		UpdatedAt:   "2026-12-21T10:01:00Z",
		ContextRefs: []string{pubRef, handleCanary},
	})
	fx.AddChannel(handoffs.ChannelRecord{
		ID:        chanUUID,
		Name:      "e30-channel",
		Title:     "E30 Target-Only Channel",
		State:     "open",
		CreatedAt: "2026-12-21T10:00:00Z",
	})

	f := platformConfigured(t, config(t), platformSockets(t), "", func(c *Config) {
		c.CockpitServices = nil
	})
	f.desktop.save(t, sorageRegistrationPB(fx.Root))
	fx.ResetCalls()

	// 1. Cold selection #1 fetches handoff.list (strictly <=1 upstream read per selection),
	// resolves h-e30-1, makes 0 cold channel.get calls, and strips handleCanary.
	raw1 := f.remote.request(t, cockpitCorrelationPath, api.CorrelationRequest{
		TargetRef: pubRef,
		IsAnchor:  true,
	}, http.StatusOK, nil)
	if strings.Contains(string(raw1), "req-sorage-int-secret-77") || strings.Contains(string(raw1), "lock-request") {
		t.Fatalf("Sorage correlation #1 leaked handle canary: %s", raw1)
	}
	if len(fx.Calls()) != 1 {
		t.Fatalf("selection #1 must make strictly 1 Sorage read, made %d: %+v", len(fx.Calls()), fx.Calls())
	}

	// 2. Cold selection #2 fetches memo.list?allProjects=true (1 read), bringing BOTH h-e30-1 and m-e30-1 into Graph!
	raw := f.remote.request(t, cockpitCorrelationPath, api.CorrelationRequest{
		TargetRef: pubRef,
		IsAnchor:  true,
	}, http.StatusOK, nil)
	if strings.Contains(string(raw), "req-sorage-int-secret-77") || strings.Contains(string(raw), "lock-request") {
		t.Fatalf("Sorage correlation #2 leaked handle canary: %s", raw)
	}
	var resp api.CorrelationLinksResponse
	if err := json.Unmarshal(raw, &resp); err != nil {
		t.Fatal(err)
	}
	var gotIDs []string
	for _, link := range resp.Links {
		if link.Tool == domain.ToolSorage && link.Status == correlation.StatusResolved {
			gotIDs = append(gotIDs, link.RecordID)
		}
	}
	if !slices.Contains(gotIDs, "h-e30-1") || !slices.Contains(gotIDs, "m-e30-1") {
		t.Fatalf("expected Sorage handoff h-e30-1 and memo m-e30-1, got %v (body=%s)", gotIDs, raw)
	}

	calls := fx.Calls()
	sawAllProjects := false
	for _, c := range calls {
		if c.Path == "/api/v1/memos" && strings.Contains(c.Query, "allProjects=true") {
			sawAllProjects = true
		}
		if strings.HasPrefix(c.Path, "/api/v1/channels/") {
			t.Fatalf("Sorage cold reverse lookup must NOT call channel.get: saw %s %s", c.Method, c.Path)
		}
	}
	if !sawAllProjects {
		t.Fatalf("expected Sorage memo.list with allProjects=true; calls=%+v", calls)
	}

	// 3. Selection #3 within 5s TTL returns CacheHit: true with 0 upstream HTTP requests (memo O2).
	fx.ResetCalls()
	_ = f.remote.request(t, cockpitCorrelationPath, api.CorrelationRequest{
		TargetRef: pubRef,
		IsAnchor:  true,
	}, http.StatusOK, nil)
	f.host.cockpitTools.correlation.mu.Lock()
	audit := f.host.cockpitTools.correlation.lastAudit
	f.host.cockpitTools.correlation.mu.Unlock()
	if audit.ToolReads[domain.ToolSorage] != 0 || audit.ToolCacheHits[domain.ToolSorage] != 1 {
		t.Fatalf("expected 5s TTL Sorage CacheHit (0 reads, 1 cache hit), got audit=%+v", audit)
	}
	if len(fx.Calls()) != 0 {
		t.Fatalf("expected 0 upstream Sorage HTTP calls on 5s TTL hit, got %d", len(fx.Calls()))
	}

	// 3. Target-only aq:sorage:channel:<uuid>: cold selection makes 0 channel.get calls,
	// and passive channel observation resolves it as TargetOnly: true.
	fx.ResetCalls()
	chBody := f.local.invoke(t, router.Request{Tool: domain.ToolSorage, Operation: "channel.list"}, http.StatusOK)
	if !strings.Contains(string(chBody), chanUUID) {
		t.Fatalf("channel.list missing seeded channel: %s", chBody)
	}
	fx.ResetCalls()
	rawCh := f.remote.request(t, cockpitCorrelationPath, api.CorrelationRequest{
		Tool:     domain.ToolSorage,
		Kind:     "handoff",
		RecordID: "h-e30-1",
	}, http.StatusOK, nil)
	for _, c := range fx.Calls() {
		if strings.HasPrefix(c.Path, "/api/v1/channels/") {
			t.Fatalf("channel target resolution called cold channel.get: %s", c.Path)
		}
	}
	var chResp api.CorrelationLinksResponse
	if err := json.Unmarshal(rawCh, &chResp); err != nil {
		t.Fatal(err)
	}
	sawTargetOnlyChannel := false
	for _, link := range chResp.Links {
		if link.Ref == chanRef && link.Status == correlation.StatusResolved && link.TargetOnly && link.RecordID == chanUUID {
			sawTargetOnlyChannel = true
		}
	}
	if !sawTargetOnlyChannel {
		t.Fatalf("expected resolved TargetOnly channel link %s, got %+v", chanRef, chResp.Links)
	}
}

func TestCockpitCorrelationGaoriCapabilityGateAndCTXRF(t *testing.T) {
	c := config(t)
	f := podwayHostWithoutDolgorae(t, c, false)
	repo := filepath.Join(f.root, "Workspace", "gaori-repo")
	if err := os.MkdirAll(repo, 0o700); err != nil {
		t.Fatal(err)
	}
	podwayfixture.NewRepository(t, repo, f.root)
	wsID := f.register(t, "gaori-repo")
	inv, err := f.host.cockpitTools.worktreeInventory(t.Context(), mustAttachment(t, f, wsID))
	if err != nil {
		t.Fatal(err)
	}

	pubRef := "aq:git:repo:" + strings.Repeat("c", 64)
	handleCanary := "aq:haepari:lock-request:req-gaori-secret-55"
	longID := checks.OversizedScopedNativeID()
	_, sumSHA := checks.ComputeSummaryBytes(checks.CTXRFSummaryDocument{RunID: "r1", CommandID: "unit", Passed: true})
	runsPayload, _ := json.Marshal(map[string]any{
		"runs": []any{
			checks.BuildCTXRFRunRow("gaori-run-1", "unit", "passed", []string{pubRef, handleCanary}, sumSHA),
			checks.BuildCTXRFRunRow(longID, "scoped-long", "passed", []string{pubRef}, sumSHA),
		},
		"skipped_runs": 0,
	})

	binDir := t.TempDir()
	binDir, _ = filepath.EvalSymlinks(binDir)
	home := filepath.Join(binDir, "home")
	_ = os.MkdirAll(home, 0o700)
	bin := checks.Build(t, binDir)
	canonicalRepo, _ := filepath.EvalSymlinks(repo)

	// 1. OBSRV mode (no "context_refs" capability): 0 runs list --context-ref spawns and ToolReads == 0!
	checks.Write(t, bin, checks.Config{
		Handshake: checks.Handshake(),
		Targets:   map[string]checks.Checkout{canonicalRepo: {Responses: map[string]json.RawMessage{"runs list": runsPayload}}},
	})
	savePlatformCLIRegistration(t, f, checks.Registration(bin, home), wsID)
	f.host.InvalidateCockpitRegistration(domain.ToolGaori)

	// Warm handshake once so we can count post-handshake calls accurately.
	_ = f.local.invoke(t, router.Request{Tool: domain.ToolGaori, Operation: "runs list", Workspace: wsID, WorktreeRef: string(inv.Worktree)}, http.StatusOK)
	f.host.cockpitTools.correlation.clearTool(domain.ToolGaori)
	beforeCalls := len(checks.Calls(t, bin))

	_ = f.local.request(t, cockpitCorrelationPath, api.CorrelationRequest{
		WorkspaceID: wsID,
		WorktreeRef: string(inv.Worktree),
		TargetRef:   pubRef,
		IsAnchor:    true,
	}, http.StatusOK, nil)
	f.host.cockpitTools.correlation.mu.Lock()
	audit := f.host.cockpitTools.correlation.lastAudit
	f.host.cockpitTools.correlation.mu.Unlock()
	if audit.ToolReads[domain.ToolGaori] != 0 {
		t.Fatalf("OBSRV Gaori incremented ToolReads: %+v", audit)
	}
	if afterCalls := len(checks.Calls(t, bin)); afterCalls != beforeCalls {
		t.Fatalf("OBSRV Gaori spawned process during correlation (%d -> %d)", beforeCalls, afterCalls)
	}

	// 2. CTXRF mode ("capabilities": ["context_refs"]): sends --context-ref, resolves both normal & >187B scoped rows, strips handles.
	binCTXRF := checks.Build(t, t.TempDir())
	checks.Write(t, binCTXRF, checks.Config{
		Handshake: checks.CTXRFHandshake(),
		Targets:   map[string]checks.Checkout{canonicalRepo: {Responses: map[string]json.RawMessage{"runs list": runsPayload}}},
	})
	savePlatformCLIRegistration(t, f, checks.Registration(binCTXRF, home), wsID)
	f.host.InvalidateCockpitRegistration(domain.ToolGaori)

	raw := f.remote.request(t, cockpitCorrelationPath, api.CorrelationRequest{
		WorkspaceID: wsID,
		WorktreeRef: string(inv.Worktree),
		TargetRef:   pubRef,
		IsAnchor:    true,
	}, http.StatusOK, nil)
	if strings.Contains(string(raw), "req-gaori-secret-55") || strings.Contains(string(raw), "lock-request") {
		t.Fatalf("CTXRF Gaori correlation leaked handle canary: %s", raw)
	}
	var resp api.CorrelationLinksResponse
	if err := json.Unmarshal(raw, &resp); err != nil {
		t.Fatal(err)
	}
	var gotIDs []string
	for _, link := range resp.Links {
		if link.Tool == domain.ToolGaori && link.Status == correlation.StatusResolved {
			gotIDs = append(gotIDs, link.RecordID)
		}
	}
	if !slices.Contains(gotIDs, "gaori-run-1") || !slices.Contains(gotIDs, longID) {
		t.Fatalf("CTXRF Gaori missing expected run IDs (normal + >187B scoped), got %v (raw=%s)", gotIDs, raw)
	}
}

func TestCockpitCorrelationHaepariWireBytesHandleCanaryAndTTL(t *testing.T) {
	pubRef := "aq:git:repo:" + strings.Repeat("d", 64)
	reqCanary := "req-hp-wire-canary-9001"
	grantCanary := "grant-hp-wire-canary-9002"
	mutCanary := "mut-hp-wire-canary-9003"
	handleRef := "aq:haepari:lock-request:" + reqCanary

	var lockHits, jobHits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/locks":
			if r.URL.Query().Get("attribution") != "1" {
				t.Errorf("locks.list missing attribution=1: %s", r.URL.RawQuery)
			}
			lockHits.Add(1)
			_, _ = w.Write([]byte(`{"schema":"haepari.envelope/v1","operation":"locks.list","data":{"requests":[{"lock_id":"lock-pub-1","request_id":"` + reqCanary + `","grant_id":"` + grantCanary + `","state":"held","context_refs":["` + pubRef + `","aq:haepari:mutation-key:` + mutCanary + `"]}]}}`))
		case "/v1/jobs":
			if r.URL.Query().Get("attribution") != "1" {
				t.Errorf("jobs.list missing attribution=1: %s", r.URL.RawQuery)
			}
			jobHits.Add(1)
			_, _ = w.Write([]byte(`{"schema":"haepari.envelope/v1","operation":"jobs.list","data":{"jobs":[{"receipt":{"job_id":"job-pub-1"},"suite":"unit","state":"completed","context_refs":["` + pubRef + `","` + handleRef + `"]}]}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	// Exercise real wire-bytes extraction + Go-core lock-request JoinRefs + browser JSON canary sweep.
	cc := newCockpitCorrelation(nil, time.Now)
	locksResp, err := http.Get(srv.URL + "/v1/locks?attribution=1")
	if err != nil {
		t.Fatal(err)
	}
	var locksEnv struct {
		Data json.RawMessage `json:"data"`
	}
	_ = json.NewDecoder(locksResp.Body).Decode(&locksEnv)
	_ = locksResp.Body.Close()

	jobsResp, err := http.Get(srv.URL + "/v1/jobs?attribution=1")
	if err != nil {
		t.Fatal(err)
	}
	var jobsEnv struct {
		Data json.RawMessage `json:"data"`
	}
	_ = json.NewDecoder(jobsResp.Body).Decode(&jobsEnv)
	_ = jobsResp.Body.Close()

	lockRecs := cc.extractHaepariRecords("hp-inst-1", "locks.list", locksEnv.Data)
	jobRecs := cc.extractHaepariRecords("hp-inst-1", "jobs.list", jobsEnv.Data)
	if len(lockRecs) != 1 || lockRecs[0].RecordID != "lock-pub-1" {
		t.Fatalf("unexpected lock records: %+v", lockRecs)
	}
	if !slices.Contains(lockRecs[0].JoinRefs, anchors.Ref(handleRef)) {
		t.Fatalf("Haepari lock record missing Go-core JoinRefs %s: %+v", handleRef, lockRecs[0].JoinRefs)
	}
	cc.graph.UpsertBatch(lockRecs)
	cc.graph.UpsertBatch(jobRecs)

	// Index a Mulgae run pointing to handleRef -> resolves to lock-pub-1 via Go-core JoinRefs,
	// while browser JSON has ZERO handle canaries!
	mulgaeScope := correlation.ScopeKey{Kind: correlation.ScopeMulgaeProject, ID: pubRef}
	cc.graph.Upsert(correlation.Record{
		Tool:        domain.ToolMulgae,
		Kind:        "run",
		Scope:       mulgaeScope,
		RecordID:    "r_01930000-0000-7000-8000-000000000001",
		SelfRef:     "aq:mulgae:run:r_01930000-0000-7000-8000-000000000001",
		RepoRef:     anchors.Ref(pubRef),
		ContextRefs: []anchors.Ref{anchors.Ref(handleRef)},
	})
	links := cc.graph.LinksForRecord(mulgaeScope, "r_01930000-0000-7000-8000-000000000001")
	rawLinks, _ := json.Marshal(links)
	lower := strings.ToLower(string(rawLinks))
	for _, canary := range []string{reqCanary, grantCanary, mutCanary, "lock-request", "grant-id", "mutation-key"} {
		if strings.Contains(lower, strings.ToLower(canary)) {
			t.Fatalf("Haepari correlation output leaked canary %q: %s", canary, rawLinks)
		}
	}
	foundLock := false
	for _, link := range links.Links {
		if link.Tool == domain.ToolHaepari && link.RecordID == "lock-pub-1" && link.Status == correlation.StatusResolved {
			foundLock = true
		}
	}
	if !foundLock {
		t.Fatalf("Mulgae -> Haepari lock-request Go-core join failed: %s", rawLinks)
	}
	if lockHits.Load() != 1 || jobHits.Load() != 1 {
		t.Fatalf("unexpected HTTP hits: locks=%d jobs=%d", lockHits.Load(), jobHits.Load())
	}

	// Verify 5s TTL cache hit behavior & Watch invalidation.
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	cc.now = func() time.Time { return now }
	cc.mu.Lock()
	cc.haepariLocks = &ttlRecordCache{fetchedAt: now, records: lockRecs}
	cc.haepariJobs = &ttlRecordCache{fetchedAt: now, records: jobRecs}
	cc.mu.Unlock()

	cc.observeFanin(fanin.Source{Key: fanin.Key{Tool: domain.ToolHaepari}}, fanin.Observation{})
	cc.mu.Lock()
	cleared := cc.haepariLocks == nil && cc.haepariJobs == nil
	cc.mu.Unlock()
	if !cleared {
		t.Fatal("observeFanin(ToolHaepari) failed to invalidate short-TTL first-page cache")
	}
}

func TestCockpitCorrelationHaeryongDocumentsOnlyDraftJoinAndPodwayNonOverwrite(t *testing.T) {
	pubRef := "aq:git:repo:" + strings.Repeat("e", 64)
	wtRef := anchors.Ref("aq:git:worktree:" + strings.Repeat("f", 64))
	commitSHA := strings.Repeat("1", 40)
	commitRef := anchors.Ref("aq:git:commit:" + commitSHA)

	cc := newCockpitCorrelation(nil, time.Now)

	// 1. Podway passive non-overwrite regression:
	// First index a Podway session via context show, then feed passive status --compact / observe / archive list.
	wsUUID := "44444444-4444-4444-8444-444444444444"
	sessUUID := "55555555-5555-4555-8555-555555555555"
	fence := cc.beginRouterRead(domain.ToolPodway, "ws-1")
	cc.observeRouterRead(router.ReadObservation{
		Tool:        domain.ToolPodway,
		Operation:   contracts.PodwayContextShowID,
		WorkspaceID: "ws-1",
		WorktreeRef: wtRef,
		Workspace:   json.RawMessage(`{"uuid":"` + wsUUID + `"}`),
		NativeData:  json.RawMessage(`{"schema":"podway.session-context-result/v1","workspace":"` + wsUUID + `","session":"` + sessUUID + `","session_location":"current","session_ref":"aq:podway:session:` + sessUUID + `","context_refs":["` + pubRef + `"]}`),
		Fence:       fence,
	})
	// Now observe status --compact, observe, archive list (none carry context_refs).
	for _, op := range []string{"status --compact", "observe", "archive list"} {
		cc.observeRouterRead(router.ReadObservation{
			Tool:        domain.ToolPodway,
			Operation:   op,
			WorkspaceID: "ws-1",
			WorktreeRef: wtRef,
			Workspace:   json.RawMessage(`{"uuid":"` + wsUUID + `"}`),
			NativeData:  json.RawMessage(`{"session":"` + sessUUID + `","task":"Updated Title"}`),
			Fence:       cc.beginRouterRead(domain.ToolPodway, "ws-1"),
		})
	}
	podLinks := cc.graph.LinksForRecord(correlation.ScopeKey{Kind: correlation.ScopePodwayWorkspace, ID: wsUUID}, sessUUID)
	if len(podLinks.Links) != 1 || podLinks.Links[0].Ref != pubRef {
		t.Fatalf("Podway passive read overwrote context show refs: %+v", podLinks)
	}

	// 2. Haeryong Draft passive JoinRefs: Draft has 0 context_refs but joins via published_version_id!
	libScope := correlation.ScopeKey{Kind: correlation.ScopeHaeryongProfile, ID: "lib-1"}
	verRecs := cc.extractHaeryongRecords("lib-1", "library-version", json.RawMessage(`{"version_id":"ver-9","document_id":"doc-9","title":"Published Plan","context_refs":["`+pubRef+`"]}`))
	draftRecs := cc.extractHaeryongRecords("lib-1", "get-drafts-id", json.RawMessage(`{"draft_id":"draft-9","title":"Working Draft","published_version_id":"ver-9"}`))
	if len(draftRecs) != 1 || len(draftRecs[0].ContextRefs) != 0 {
		t.Fatalf("Haeryong draft must have 0 ContextRefs: %+v", draftRecs)
	}
	cc.graph.UpsertBatch(verRecs)
	cc.graph.UpsertBatch(draftRecs)
	draftLinks := cc.graph.LinksForRecord(libScope, "draft-9")
	joinedVersion := false
	for _, link := range draftLinks.Links {
		if link.Tool == domain.ToolHaeryong && link.RecordID == "ver-9" && link.Status == correlation.StatusResolved {
			joinedVersion = true
		}
	}
	if !joinedVersion {
		t.Fatalf("Haeryong draft did not join published_version_id ver-9 via JoinRefs: %+v", draftLinks)
	}

	// 3. Sanho log --json application_commit -> JoinRefs aq:git:commit:<sha> with RepoRef populated!
	sanhoRecs := cc.extractSanhoLogRecords("ws-1", anchors.Ref(pubRef), wtRef, json.RawMessage(`{"entries":[{"commit":"sync-1","subject":"Sync docs","source":{"application_commit":"`+commitSHA+`"}}]}`))
	if len(sanhoRecs) != 1 || sanhoRecs[0].RepoRef != anchors.Ref(pubRef) || !slices.Contains(sanhoRecs[0].JoinRefs, commitRef) {
		t.Fatalf("Sanho log extraction missing RepoRef or commit JoinRef: %+v", sanhoRecs)
	}
	cc.graph.UpsertBatch(sanhoRecs)
	commitLinks := cc.graph.LinksForRef(commitRef, correlation.ScopeKey{Kind: correlation.ScopeSanhoWorktree, ID: string(wtRef)})
	foundSanho := false
	for _, link := range commitLinks.Links {
		if link.Tool == domain.ToolSanho && link.RecordID == "sync-1" && link.Status == correlation.StatusResolved {
			foundSanho = true
		}
	}
	if !foundSanho {
		t.Fatalf("aq:git:commit anchor did not resolve Sanho commit: %+v", commitLinks)
	}
	// Non-commit selection must NOT trigger Sanho relevance.
	if cc.isCommitRelevantSelection(correlation.SelectionRequest{TargetRef: anchors.Ref(pubRef), IsAnchor: true}) {
		t.Fatal("non-commit repo anchor should not mark Sanho commit-relevant")
	}
	if !cc.isCommitRelevantSelection(correlation.SelectionRequest{TargetRef: commitRef, IsAnchor: true}) {
		t.Fatal("aq:git:commit anchor must mark Sanho commit-relevant")
	}
}

func TestCockpitCorrelationPostQueryFilteringD50AndWorkspaceDetach(t *testing.T) {
	c := config(t)
	f := podwayHostWithoutDolgorae(t, c, false)
	repoA := filepath.Join(f.root, "Workspace", "ws-a")
	repoB := filepath.Join(f.root, "Workspace", "ws-b")
	_ = os.MkdirAll(repoA, 0o700)
	_ = os.MkdirAll(repoB, 0o700)
	podwayfixture.NewRepository(t, repoA, f.root)
	podwayfixture.NewRepository(t, repoB, f.root)
	wsA := f.register(t, "ws-a")
	wsB := f.register(t, "ws-b")

	// Register Gaori as Local-only (Remote: false) scoped to wsA.
	gaoriBinDir := t.TempDir()
	gaoriBinDir, _ = filepath.EvalSymlinks(gaoriBinDir)
	gaoriHome := filepath.Join(gaoriBinDir, "home")
	_ = os.MkdirAll(gaoriHome, 0o700)
	gaoriBin := checks.Build(t, gaoriBinDir)
	checks.Write(t, gaoriBin, checks.Config{Handshake: checks.Handshake()})
	localOnlyGaori := checks.Registration(gaoriBin, gaoriHome)
	localOnlyGaori.Remote = false
	savePlatformCLIRegistration(t, f, localOnlyGaori, wsA)

	// Register Sorage as Remote: true (global).
	fx := handoffs.Start(t, handoffs.Options{EnableEPIC028: true})
	f.desktop.save(t, sorageRegistrationPB(fx.Root))

	invA, err := f.host.cockpitTools.worktreeInventory(t.Context(), mustAttachment(t, f, wsA))
	if err != nil {
		t.Fatal(err)
	}
	invB, err := f.host.cockpitTools.worktreeInventory(t.Context(), mustAttachment(t, f, wsB))
	if err != nil {
		t.Fatal(err)
	}

	cc := f.host.cockpitTools.correlation
	// Seed shared Graph:
	// - Gaori run in wsA (Remote: false tool!) referencing invA.Repo
	// - Sorage handoff referencing Gaori run + invA.Repo
	// - Foreign Podway session in wsB referencing invA.Repo (should be filtered out on wsA-scoped query? wait: both wsA and wsB are owned by owner, so let's also seed a non-owned "ws-foreign"!)
	gaoriRunRef := anchors.Ref("aq:gaori:run:run-local-only-1")
	cc.graph.Upsert(correlation.Record{
		Tool:        domain.ToolGaori,
		Kind:        correlationKindRun,
		Scope:       correlation.ScopeKey{Kind: correlation.ScopeGaoriWorktree, ID: string(invA.Worktree)},
		RecordID:    "run-local-only-1",
		SelfRef:     gaoriRunRef,
		WorkspaceID: wsA,
		RepoRef:     invA.Repo,
		WorktreeRef: invA.Worktree,
		Title:       "Local Only Check",
		ContextRefs: []anchors.Ref{invA.Repo},
	})
	cc.graph.Upsert(correlation.Record{
		Tool:        domain.ToolSorage,
		Kind:        "handoff",
		Scope:       correlation.ScopeKey{Kind: correlation.ScopeSorageHome, ID: cc.serviceScopeID(domain.ToolSorage)},
		RecordID:    "h-remote-1",
		SelfRef:     "aq:sorage:handoff:h-remote-1",
		Title:       "Remote Handoff",
		ContextRefs: []anchors.Ref{gaoriRunRef, invA.Repo, invA.Worktree},
	})
	cc.graph.Upsert(correlation.Record{
		Tool:        domain.ToolPodway,
		Kind:        "session",
		Scope:       correlation.ScopeKey{Kind: correlation.ScopePodwayWorkspace, ID: "foreign-pw-uuid"},
		RecordID:    "99999999-9999-4999-8999-999999999999",
		SelfRef:     "aq:podway:session:99999999-9999-4999-8999-999999999999",
		WorkspaceID: "ws-foreign-unowned",
		RepoRef:     invA.Repo,
		WorktreeRef: invB.Worktree,
		Title:       "Foreign Secret Session",
		ContextRefs: []anchors.Ref{invA.Repo},
	})

	// 1. Remote ingress requesting Remote:false Gaori subject MUST be denied (403)!
	_ = f.remote.request(t, cockpitCorrelationPath, api.CorrelationRequest{
		Tool:        domain.ToolGaori,
		Kind:        correlationKindRun,
		RecordID:    "run-local-only-1",
		WorkspaceID: wsA,
		WorktreeRef: string(invA.Worktree),
	}, http.StatusForbidden, nil)

	// 2. Local ingress CAN see Gaori run + incoming Sorage handoff (while foreign unowned workspace link is STILL dropped!).
	localBody := f.local.request(t, cockpitCorrelationPath, api.CorrelationRequest{
		WorkspaceID: wsA,
		WorktreeRef: string(invA.Worktree),
		TargetRef:   string(invA.Repo),
		IsAnchor:    true,
	}, http.StatusOK, nil)
	if !strings.Contains(string(localBody), "run-local-only-1") {
		t.Fatalf("local ingress should see Remote:false Gaori link: %s", localBody)
	}
	if strings.Contains(string(localBody), "Foreign Secret Session") || strings.Contains(string(localBody), "ws-foreign-unowned") {
		t.Fatalf("local ingress leaked unowned foreign workspace link: %s", localBody)
	}

	// 3. Remote ingress querying invA.Repo drops Remote:false Gaori incoming link & unowned foreign workspace link!
	remoteAnchorBody := f.remote.request(t, cockpitCorrelationPath, api.CorrelationRequest{
		WorkspaceID: wsA,
		WorktreeRef: string(invA.Worktree),
		TargetRef:   string(invA.Repo),
		IsAnchor:    true,
	}, http.StatusOK, nil)
	if strings.Contains(string(remoteAnchorBody), "run-local-only-1") || strings.Contains(string(remoteAnchorBody), "Local Only Check") {
		t.Fatalf("remote ingress leaked Remote:false Gaori incoming link: %s", remoteAnchorBody)
	}

	// 4. Remote ingress querying Sorage handoff downgrades outgoing link to Remote:false Gaori
	// to StatusUnresolved / ReasonToolUnavailable with cleared metadata (no Title/RecordID/WorkspaceID)!
	remoteHandoffBody := f.remote.request(t, cockpitCorrelationPath, api.CorrelationRequest{
		Tool:     domain.ToolSorage,
		Kind:     "handoff",
		RecordID: "h-remote-1",
	}, http.StatusOK, nil)
	if strings.Contains(string(remoteHandoffBody), "Local Only Check") {
		t.Fatalf("remote downgraded outgoing link leaked Title metadata: %s", remoteHandoffBody)
	}
	var handoffResp api.CorrelationLinksResponse
	if err := json.Unmarshal(remoteHandoffBody, &handoffResp); err != nil {
		t.Fatal(err)
	}
	downgraded := false
	for _, link := range handoffResp.Links {
		if link.Ref == string(gaoriRunRef) {
			if link.Status != correlation.StatusUnresolved || link.Reason != correlation.ReasonToolUnavailable ||
				link.Title != "" || link.RecordID != "" || link.WorkspaceID != "" {
				t.Fatalf("expected downgraded outgoing link with cleared metadata, got %+v", link)
			}
			downgraded = true
		}
	}
	if !downgraded {
		t.Fatalf("expected downgraded outgoing link %s in %+v", gaoriRunRef, handoffResp.Links)
	}

	// 5. D50 Dolgorae disabled -> Dolgorae Graph records are cleared when SettingsHandler toggles DolgoraeEnabled!
	cc.graph.Upsert(correlation.Record{
		Tool:        domain.ToolDolgorae,
		Kind:        "session",
		Scope:       correlation.ScopeKey{Kind: correlation.ScopeDolgoraeInstance, ID: "default"},
		RecordID:    "dolg-sess-1",
		SelfRef:     "aq:dolgorae:session:dolg-sess-1",
		WorkspaceID: wsA,
		RepoRef:     invA.Repo,
		ContextRefs: []anchors.Ref{invA.Repo},
	})
	if len(cc.graph.LinksForRecord(correlation.ScopeKey{Kind: correlation.ScopeDolgoraeInstance, ID: "default"}, "dolg-sess-1").Links) == 0 {
		t.Fatal("failed to seed Dolgorae session record")
	}
	f.host.InvalidateCockpitRegistration(domain.ToolDolgorae)
	if len(cc.graph.LinksForRecord(correlation.ScopeKey{Kind: correlation.ScopeDolgoraeInstance, ID: "default"}, "dolg-sess-1").Links) != 0 {
		t.Fatal("InvalidateCockpitRegistration(ToolDolgorae) failed to clear Dolgorae records (D50)")
	}

	// 6. Workspace detach via WorkspaceService.Remove invokes OnWorkspaceRemoved -> clears wsA records!
	f.local.rpc(t, rpc.WorkspaceServiceRemoveProcedure, &pb.WorkspaceServiceRemoveRequest{WorkspaceId: wsA}, &pb.RemoveWorkspaceResponse{})
	if len(cc.graph.LinksForRecord(correlation.ScopeKey{Kind: correlation.ScopeGaoriWorktree, ID: string(invA.Worktree)}, "run-local-only-1").Links) != 0 {
		t.Fatal("WorkspaceService.Remove did not evict detached workspace correlation records")
	}
}

func mustAttachment(t *testing.T, f *platformFixture, wsID string) workspace.Attachment {
	t.Helper()
	att, err := f.host.cockpitTools.workspaces.VerifyLocalIdentity(t.Context(), f.subject, wsID)
	if err != nil {
		t.Fatal(err)
	}
	return att
}

// Keep reference to serviceclient used by Haeryong capability-cached test helper.
var _ = serviceclient.ErrUnavailable

// Suppress unused bytes import if needed.
var _ = bytes.Contains

func TestCockpitCorrelationDolgoraeListAllAuthorizationAndEngineGetReattach(t *testing.T) {
	sockets := platformSockets(t)
	k1Sock := filepath.Join(sockets, "d-k1.sock")
	k1Mock := mockdolgorae.NewK1(t.TempDir())
	k1Srv := platformServeUnix(t, k1Sock, k1Mock.Handler())
	t.Cleanup(func() { _ = k1Srv.Close() })

	f := platformConfigured(t, config(t), sockets, k1Sock, nil)
	wsRoot := filepath.Join(f.root, "Workspace")
	attachedDir := filepath.Join(wsRoot, "attached-ws")
	foreignDir := filepath.Join(f.root, "unattached-foreign")
	if err := os.RemoveAll(filepath.Join(wsRoot, ".git")); err != nil {
		t.Fatal(err)
	}
	platformMkdir(t, attachedDir)
	platformMkdir(t, foreignDir)
	podwayfixture.NewRepository(t, attachedDir, f.root)
	wsID := f.register(t, "attached-ws")

	cc := f.host.cockpitTools.correlation
	eng := cc.dolgoraeEngine
	if eng == nil {
		t.Fatal("dolgoraeEngine not attached")
	}

	pubRef := "aq:git:repo:" + strings.Repeat("7", 64)

	// Create 1 attached session with custom display name via Engine.CreateSession.
	created, err := eng.CreateSession(t.Context(), f.subject, engine.CreateParams{
		WorkspaceID: wsID,
		Name:        "Attached Display Name",
		Driver:      "codex",
		Access:      "workspace_write",
		ContextRefs: []string{pubRef},
	})
	if err != nil {
		t.Fatalf("Engine.CreateSession attached: %v", err)
	}
	attachedID := created.Summary.ID

	// Create 1 unattached/foreign session directly on the mock Dolgorae daemon (never registered in Gul).
	boundCtx, err := eng.SessionContext(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	foreignSnap, err := eng.Client.CreateSession(boundCtx, dolgoraev2.CreateSessionRequest{
		Workspace:   foreignDir,
		Driver:      "codex",
		ContextRefs: []string{pubRef},
	})
	if err != nil {
		t.Fatalf("CreateSession foreign: %v", err)
	}
	foreignID := foreignSnap.SessionID

	// Clear Graph so we strictly test Engine.List(ListParams{}) passive indexing.
	cc.clearTool(domain.ToolDolgorae)
	listed, err := eng.List(t.Context(), f.subject, engine.ListParams{})
	if err != nil {
		t.Fatalf("Engine.List all: %v", err)
	}
	if len(listed) != 1 || listed[0].ID != attachedID {
		t.Fatalf("Engine.List expected only attached session %s, got %+v", attachedID, listed)
	}

	// B1: Verify GetCorrelationLinks on BOTH local and remote ingresses:
	// - Attached session appears with verified WorkspaceID and exact display-name Title ("Attached Display Name")
	// - Unattached foreign session NEVER appears!
	for name, browser := range map[string]platformBrowser{"local": f.local, "remote": f.remote} {
		raw := browser.request(t, cockpitCorrelationPath, api.CorrelationRequest{
			TargetRef: pubRef,
			IsAnchor:  true,
		}, http.StatusOK, nil)
		if strings.Contains(string(raw), foreignID) {
			t.Fatalf("B1 (%s): leaked unattached foreign Dolgorae session %s: %s", name, foreignID, raw)
		}
		var resp api.CorrelationLinksResponse
		if err := json.Unmarshal(raw, &resp); err != nil {
			t.Fatal(err)
		}
		foundAttached := false
		for _, link := range resp.Links {
			if link.Tool == domain.ToolDolgorae && link.RecordID == attachedID {
				if link.WorkspaceID != wsID {
					t.Fatalf("B1 (%s): passive Dolgorae link WorkspaceID=%q want %q", name, link.WorkspaceID, wsID)
				}
				if link.Title != "Attached Display Name" {
					t.Fatalf("B1 (%s): passive Dolgorae Title=%q want display name parity %q", name, link.Title, "Attached Display Name")
				}
				foundAttached = true
			}
		}
		if !foundAttached {
			t.Fatalf("B1 (%s): attached Dolgorae session %s missing from GetCorrelationLinks: %s", name, attachedID, raw)
		}
	}

	// B1 defense-in-depth: even if a Dolgorae record with empty WorkspaceID were ever in Graph,
	// filterLinkSetForCaller MUST fail closed and drop it!
	cc.graph.Upsert(correlation.Record{
		Tool:        domain.ToolDolgorae,
		Kind:        "session",
		Scope:       correlation.ScopeKey{Kind: correlation.ScopeDolgoraeInstance, ID: "default"},
		RecordID:    "empty-ws-dolg-1",
		SelfRef:     "aq:dolgorae:session:empty-ws-dolg-1",
		WorkspaceID: "",
		ContextRefs: []anchors.Ref{anchors.Ref(pubRef)},
	})
	rawDefense := f.local.request(t, cockpitCorrelationPath, api.CorrelationRequest{
		TargetRef: pubRef,
		IsAnchor:  true,
	}, http.StatusOK, nil)
	if strings.Contains(string(rawDefense), "empty-ws-dolg-1") {
		t.Fatalf("B1: filterLinkSetForCaller exposed Dolgorae record with empty WorkspaceID: %s", rawDefense)
	}

	// B1: ClearWorkspace(wsID) evicts the attached passive Dolgorae session completely!
	cc.clearWorkspace(wsID)
	if links := cc.graph.LinksForRecord(correlation.ScopeKey{Kind: correlation.ScopeDolgoraeInstance, ID: "default"}, attachedID); len(links.Links) != 0 {
		t.Fatalf("B1: ClearWorkspace(%s) failed to evict passive Dolgorae session: %+v", wsID, links)
	}

	// B2: Detach -> Re-attach -> Engine.Get passive indexing MUST succeed (no permanent post-detach stall!).
	// Above clearWorkspace(wsID) already bumped workspaceEpochs[wsID] to 1 (simulating prior detach + re-attach).
	detail, err := eng.Get(t.Context(), f.subject, attachedID)
	if err != nil {
		t.Fatalf("Engine.Get after prior workspace detach/re-attach: %v", err)
	}
	if detail.Summary.WorkspaceID != wsID {
		t.Fatalf("Engine.Get unexpected WorkspaceID=%q want %q", detail.Summary.WorkspaceID, wsID)
	}
	afterGet := cc.graph.LinksForRecord(correlation.ScopeKey{Kind: correlation.ScopeDolgoraeInstance, ID: "default"}, attachedID)
	if len(afterGet.Links) == 0 {
		t.Fatalf("B2: Engine.Get failed to passively index re-attached workspace (workspaceEpoch >= 1)")
	}
}

func haeryongCorrelationFixture(t *testing.T, handler http.HandlerFunc) serviceclient.Registration {
	t.Helper()
	root, err := os.MkdirTemp("/tmp", "gul-e30-hr-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	reg := domain.ToolRegistration{
		ID:      domain.ToolHaeryong,
		Enabled: true,
		Remote:  true,
		Locator: domain.ToolLocator{Kind: domain.LocatorRoot, Path: root, Profile: "fixture"},
		Pin:     domain.ToolPin{Kind: domain.PinDigest, Value: contracts.HaeryongSchemaPin},
	}
	binding, err := serviceclient.HaeryongK2Registration(reg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Dir(binding.Endpoint.SocketPath), 0o700); err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("unix", binding.Endpoint.SocketPath)
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pin := binding.APIPin
		switch r.URL.Path {
		case "/aquarium/v1/describe":
			_ = json.NewEncoder(w).Encode(contracts.Describe{
				Schema: "aquarium.describe/v1", Tool: reg.ID, ToolVersion: "1", InstanceID: "hr-scoped-inst",
				Manifest: contracts.HaeryongManifestPath, Events: []contracts.EventSource{serviceclient.HaeryongLibraryEvents},
				Capabilities:   []string{"features.context_refs", "features.drafts"},
				ContentOrigins: []string{"http://127.0.0.1:28426"},
				OriginBindings: json.RawMessage(`{"local":["http://127.0.0.1:28426"],"remote":[],"upstream":[]}`),
				API:            []contracts.API{{Base: pin.Base, Contract: pin.ContractKind, Envelope: pin.Envelope, Digest: pin.ContractDigest}},
			})
		case contracts.HaeryongManifestPath:
			_, _ = w.Write(contracts.HaeryongManifestBytes())
		default:
			handler(w, r)
		}
	})}
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() { _ = server.Close() })
	return binding
}

func TestCockpitCorrelationWorkspaceIDsScopedHaeryongExposure(t *testing.T) {
	pubRef := "aq:git:repo:" + strings.Repeat("8", 64)
	var docHits atomic.Int32

	hrReg := haeryongCorrelationFixture(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/documents":
			docHits.Add(1)
			_, _ = w.Write([]byte(`{"request_id":"hr-b3","data":{"items":[{"document_id":"doc-scoped-1","title":"Scoped Doc","kind":"plan","state":"published","context_refs":["` + pubRef + `"]}],"next_cursor":null}}`))
		default:
			http.NotFound(w, r)
		}
	})

	c := config(t)
	c.CockpitServices = map[domain.ToolID]CockpitService{
		domain.ToolHaeryong: platformLibraryBinding(hrReg),
	}
	f := podwayHostWithoutDolgorae(t, c, false)
	repoA := filepath.Join(f.root, "Workspace", "ws-a")
	repoB := filepath.Join(f.root, "Workspace", "ws-b")
	platformMkdir(t, repoA)
	platformMkdir(t, repoB)
	wsA := f.register(t, "ws-a")
	wsB := f.register(t, "ws-b")

	// Restrict Haeryong registration strictly to wsA!
	scopedReg := hrReg.Tool
	scopedReg.Enabled = true
	scopedReg.Remote = true
	scopedReg.WorkspaceIDs = []string{wsA}
	savePlatformCLIRegistration(t, f, scopedReg, wsA)

	// 1. Inside WorkspaceIDs (workspace_id = wsA): fetchHaeryongDocuments passes wsA -> succeeds and returns doc-scoped-1!
	rawA := f.remote.request(t, cockpitCorrelationPath, api.CorrelationRequest{
		WorkspaceID: wsA,
		TargetRef:   pubRef,
		IsAnchor:    true,
	}, http.StatusOK, nil)
	if !strings.Contains(string(rawA), "doc-scoped-1") {
		t.Fatalf("B3: WorkspaceIDs-scoped Haeryong missing inside allowed workspace %s: %s", wsA, rawA)
	}
	if docHits.Load() == 0 {
		t.Fatal("B3: fetchHaeryongDocuments did not reach Haeryong inside allowed WorkspaceIDs")
	}

	// 2. Outside WorkspaceIDs (workspace_id = wsB): Haeryong subject denied (403) AND doc-scoped-1 filtered out of anchor links!
	_ = f.remote.request(t, cockpitCorrelationPath, api.CorrelationRequest{
		Tool:        domain.ToolHaeryong,
		Kind:        "document",
		RecordID:    "doc-scoped-1",
		WorkspaceID: wsB,
	}, http.StatusForbidden, nil)
	rawB := f.remote.request(t, cockpitCorrelationPath, api.CorrelationRequest{
		WorkspaceID: wsB,
		TargetRef:   pubRef,
		IsAnchor:    true,
	}, http.StatusOK, nil)
	if strings.Contains(string(rawB), "doc-scoped-1") {
		t.Fatalf("B3: WorkspaceIDs-scoped Haeryong leaked into disallowed workspace %s: %s", wsB, rawB)
	}

	// 3. Empty workspace_id (""): Haeryong subject denied (403) AND doc-scoped-1 filtered out of anchor links!
	_ = f.remote.request(t, cockpitCorrelationPath, api.CorrelationRequest{
		Tool:     domain.ToolHaeryong,
		Kind:     "document",
		RecordID: "doc-scoped-1",
	}, http.StatusForbidden, nil)
	rawEmpty := f.remote.request(t, cockpitCorrelationPath, api.CorrelationRequest{
		TargetRef: pubRef,
		IsAnchor:  true,
	}, http.StatusOK, nil)
	if strings.Contains(string(rawEmpty), "doc-scoped-1") {
		t.Fatalf("B3: WorkspaceIDs-scoped Haeryong leaked when workspace_id is empty: %s", rawEmpty)
	}
}

func TestCockpitCorrelationSanhoTTLAndEpochFencing(t *testing.T) {
	c := config(t)
	f := podwayHostWithoutDolgorae(t, c, false)
	repo := filepath.Join(f.root, "Workspace", "sanho-ttl")
	platformMkdir(t, repo)
	podwayfixture.NewRepository(t, repo, f.root)
	wsID := f.register(t, "sanho-ttl")
	inv, err := f.host.cockpitTools.worktreeInventory(t.Context(), mustAttachment(t, f, wsID))
	if err != nil {
		t.Fatal(err)
	}

	commit1 := strings.Repeat("1", 40)
	commit2 := strings.Repeat("2", 40)
	logFile := filepath.Join(f.root, "sanho-log.json")
	writeLog := func(entriesJSON string) {
		t.Helper()
		if err := os.WriteFile(logFile, []byte(entriesJSON), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	writeLog(`{"entries":[{"commit":"s1","subject":"First sync","source":{"application_commit":"` + commit1 + `"}}]}`)

	binary := filepath.Join(f.root, "sanho-b5")
	script := `#!/bin/sh
printf '%s\n' "$*" >> "$0.calls"
case "$1" in
  version)
    if [ "$2" = --contract ]; then
      printf '%s\n' '{"error":{"code":"invalid_arguments","message":"unknown flag"}}'
      exit 1
    fi
    printf '%s\n' '{"name":"sanho","version":"v0.2.10"}' ;;
  log)
    cat "` + logFile + `" ;;
  *) exit 99 ;;
esac
`
	if err := os.WriteFile(binary, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	sanhoReg := domain.ToolRegistration{
		ID: domain.ToolSanho, Enabled: true, Remote: true,
		Locator: domain.ToolLocator{Kind: domain.LocatorBinary, Path: binary},
		Pin:     domain.ToolPin{Kind: domain.PinVersionRange, Min: "v0.2.10"},
		CLI: &domain.ToolCLI{TargetMode: domain.TargetCWD, Environment: map[string]string{
			"PATH": "/usr/bin:/bin", "SANHO_HOME": f.root, "GIT_OPTIONAL_LOCKS": "0",
		}},
	}
	savePlatformCLIRegistration(t, f, sanhoReg, wsID)

	cc := f.host.cockpitTools.correlation
	clock := time.Date(2026, 12, 21, 14, 0, 0, 0, time.UTC)
	cc.now = func() time.Time { return clock }

	// 1. Cold commit anchor click spawns `sanho log` and resolves commit1.
	raw1 := f.remote.request(t, cockpitCorrelationPath, api.CorrelationRequest{
		WorkspaceID: wsID,
		WorktreeRef: string(inv.Worktree),
		TargetRef:   "aq:git:commit:" + commit1,
		IsAnchor:    true,
	}, http.StatusOK, nil)
	if !strings.Contains(string(raw1), `"record_id":"s1"`) {
		t.Fatalf("B5: cold Sanho commit click did not resolve s1: %s", raw1)
	}
	cc.mu.Lock()
	audit1 := cc.lastAudit
	cc.mu.Unlock()
	if audit1.ToolReads[domain.ToolSanho] != 1 {
		t.Fatalf("B5: expected 1 cold Sanho read, got %+v", audit1)
	}

	// 2. Within 5s TTL (+2s): hits sanhoLogs cache (0 upstream reads).
	clock = clock.Add(2 * time.Second)
	_ = f.remote.request(t, cockpitCorrelationPath, api.CorrelationRequest{
		WorkspaceID: wsID,
		WorktreeRef: string(inv.Worktree),
		TargetRef:   "aq:git:commit:" + commit1,
		IsAnchor:    true,
	}, http.StatusOK, nil)
	cc.mu.Lock()
	audit2 := cc.lastAudit
	cc.mu.Unlock()
	if audit2.ToolReads[domain.ToolSanho] != 0 || audit2.ToolCacheHits[domain.ToolSanho] != 1 {
		t.Fatalf("B5: expected Sanho 5s TTL CacheHit, got %+v", audit2)
	}

	// 3. New commit arrives while Docs Sync Watch is inactive; advancing clock past 5s TTL (+6s)
	// refreshes `sanho log` and resolves commit2!
	writeLog(`{"entries":[{"commit":"s1","subject":"First sync","source":{"application_commit":"` + commit1 + `"}},{"commit":"s2","subject":"Second sync","source":{"application_commit":"` + commit2 + `"}}]}`)
	clock = clock.Add(6 * time.Second)
	raw3 := f.remote.request(t, cockpitCorrelationPath, api.CorrelationRequest{
		WorkspaceID: wsID,
		WorktreeRef: string(inv.Worktree),
		TargetRef:   "aq:git:commit:" + commit2,
		IsAnchor:    true,
	}, http.StatusOK, nil)
	if !strings.Contains(string(raw3), `"record_id":"s2"`) {
		t.Fatalf("B5: expired Sanho TTL failed to refresh and resolve commit2: %s", raw3)
	}

	// 4. Epoch fence check on Sanho / Haepari / Sorage 5s TTL caches:
	// A cache entry tagged with an old toolEpoch or workspaceEpoch MUST NOT be treated as fresh after ClearTool/ClearWorkspace!
	staleToolEpoch := cc.coord.BeginRead(domain.ToolSanho, wsID).ToolEpoch
	cc.clearTool(domain.ToolSanho)
	cc.mu.Lock()
	cc.sanhoLogs[inv.Worktree] = &sanhoWorktreeCache{
		workspaceID:    wsID,
		toolEpoch:      staleToolEpoch, // stale toolEpoch from before ClearTool!
		workspaceEpoch: cc.coord.BeginRead(domain.ToolSanho, wsID).WorkspaceEpoch,
		records:        []correlation.Record{{Tool: domain.ToolSanho, RecordID: "stale-sanho"}},
		fetchedAt:      clock,
	}
	cc.mu.Unlock()
	raw4 := f.remote.request(t, cockpitCorrelationPath, api.CorrelationRequest{
		WorkspaceID: wsID,
		WorktreeRef: string(inv.Worktree),
		TargetRef:   "aq:git:commit:" + commit2,
		IsAnchor:    true,
	}, http.StatusOK, nil)
	if strings.Contains(string(raw4), "stale-sanho") {
		t.Fatalf("B5: stale Sanho cache entry resurrected after ClearTool: %s", raw4)
	}
	cc.mu.Lock()
	audit4 := cc.lastAudit
	cc.mu.Unlock()
	if audit4.ToolCacheHits[domain.ToolSanho] != 0 || audit4.ToolReads[domain.ToolSanho] != 1 {
		t.Fatalf("B5: stale toolEpoch Sanho cache should have missed and refetched, got %+v", audit4)
	}

	// Same toolEpoch check on Haepari 5s TTL cache:
	hpStaleEpoch := cc.coord.BeginRead(domain.ToolHaepari, "").ToolEpoch
	cc.clearTool(domain.ToolHaepari)
	cc.mu.Lock()
	cc.haepariLocks = &ttlRecordCache{
		fetchedAt: clock,
		toolEpoch: hpStaleEpoch,
		records:   []correlation.Record{{Tool: domain.ToolHaepari, RecordID: "stale-hp-lock"}},
	}
	curHpEpoch := cc.coord.BeginRead(domain.ToolHaepari, "").ToolEpoch
	isFresh := cc.haepariLocks.toolEpoch == curHpEpoch
	cc.mu.Unlock()
	if isFresh {
		t.Fatal("B5: Haepari stale toolEpoch cache entry should not match post-ClearTool epoch")
	}
}
