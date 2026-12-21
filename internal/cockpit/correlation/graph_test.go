package correlation

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/rootkernel/gul/internal/cockpit/anchors"
	"github.com/rootkernel/gul/internal/domain"
)

func TestGraphNineAreasAndToolScopes(t *testing.T) {
	g := NewGraph(GraphOptions{})
	repoA := anchors.Ref("aq:git:repo:" + strings.Repeat("a", 64))
	wt1 := anchors.Ref("aq:git:worktree:" + strings.Repeat("1", 64))
	wt2 := anchors.Ref("aq:git:worktree:" + strings.Repeat("2", 64))
	commit := anchors.Ref("aq:git:commit:" + strings.Repeat("c", 40))
	taskRef := anchors.Ref("aq:aquarium:task:E30-T1")

	sessRef := anchors.Ref("aq:dolgorae:session:sess-01930000-0000-7000-8000-000000000001")
	rootSessRef := anchors.Ref("aq:dolgorae:root-session:sess-01930000-0000-7000-8000-000000000001")
	pwRef := anchors.Ref("aq:podway:session:11111111-1111-7111-8111-111111111111")
	gaoriRef := anchors.Ref("aq:gaori:run:20261221T010203-001")
	mulgaeRef := anchors.Ref("aq:mulgae:run:r_01930000-0000-7000-8000-000000000002")
	docRef := anchors.Ref("aq:haeryong:document:22222222-2222-4222-8222-222222222222")
	jobRef := anchors.Ref("aq:haeryong:job:33333333-3333-4333-8333-333333333333")
	draftRef := anchors.Ref("aq:haeryong:draft:44444444-4444-4444-8444-444444444444")
	handoffRef := anchors.Ref("aq:sorage:handoff:55555555-5555-4555-8555-555555555555")
	chanRef := anchors.Ref("aq:sorage:channel:66666666-6666-4666-8666-666666666666")
	exchRef := anchors.Ref("aq:sorage:exchange:77777777-7777-4777-8777-777777777777")
	haepariJobRef := anchors.Ref("aq:haepari:job:job-42")

	// Gaebokchi must be excluded (§7.8).
	if g.Upsert(Record{
		Tool:     domain.ToolGaebokchi,
		Kind:     "usage",
		Scope:    ScopeKey{Kind: ScopeAnchorRepo, ID: string(repoA)},
		RecordID: "u1",
	}) {
		t.Fatal("Gaebokchi must be rejected by Graph.Upsert")
	}

	// Upsert records across all participating areas.
	if !g.Upsert(Record{
		Tool: domain.ToolDolgorae, Kind: "session",
		Scope: ScopeKey{Kind: ScopeDolgoraeInstance, ID: "default"}, RecordID: "sess-1",
		SelfRef: sessRef, WorkspaceID: "ws-1", RepoRef: repoA, WorktreeRef: wt1,
		Title: "Session 1", ContextRefs: []anchors.Ref{taskRef, commit},
	}) {
		t.Fatal("dolgorae upsert failed")
	}
	if !g.Upsert(Record{
		Tool: domain.ToolPodway, Kind: "podway_session",
		Scope: ScopeKey{Kind: ScopePodwayWorkspace, ID: "pw-uuid-1"}, RecordID: "pw-1",
		SelfRef: pwRef, WorkspaceID: "ws-1", RepoRef: repoA, WorktreeRef: wt1,
		Title: "Podway E30", ContextRefs: []anchors.Ref{rootSessRef, taskRef, commit},
	}) {
		t.Fatal("podway upsert failed")
	}
	if !g.Upsert(Record{
		Tool: domain.ToolGaori, Kind: "run",
		Scope: ScopeKey{Kind: ScopeGaoriWorktree, ID: string(wt1)}, RecordID: "20261221T010203-001",
		SelfRef: gaoriRef, WorkspaceID: "ws-1", RepoRef: repoA, WorktreeRef: wt1,
		Title: "Go test", ContextRefs: []anchors.Ref{pwRef, sessRef},
	}) {
		t.Fatal("gaori wt1 upsert failed")
	}
	// Sibling worktree wt2 with identical native Gaori run ID must remain isolated.
	if !g.Upsert(Record{
		Tool: domain.ToolGaori, Kind: "run",
		Scope: ScopeKey{Kind: ScopeGaoriWorktree, ID: string(wt2)}, RecordID: "20261221T010203-001",
		SelfRef: gaoriRef, WorkspaceID: "ws-1", RepoRef: repoA, WorktreeRef: wt2,
		Title: "Sibling wt2 test", ContextRefs: []anchors.Ref{commit},
	}) {
		t.Fatal("gaori wt2 upsert failed")
	}
	if !g.Upsert(Record{
		Tool: domain.ToolMulgae, Kind: "run",
		Scope: ScopeKey{Kind: ScopeMulgaeProject, ID: string(repoA)}, RecordID: "r_1",
		SelfRef: mulgaeRef, WorkspaceID: "ws-1", RepoRef: repoA,
		Title: "Review 1", ContextRefs: []anchors.Ref{pwRef, gaoriRef, wt1, sessRef},
	}) {
		t.Fatal("mulgae upsert failed")
	}
	if !g.Upsert(Record{
		Tool: domain.ToolHaeryong, Kind: "document",
		Scope: ScopeKey{Kind: ScopeHaeryongProfile, ID: "lib-1"}, RecordID: "doc-1",
		SelfRef: docRef, Title: "Spec doc", ContextRefs: []anchors.Ref{sessRef},
	}) {
		t.Fatal("haeryong doc upsert failed")
	}
	if !g.Upsert(Record{
		Tool: domain.ToolHaeryong, Kind: "job",
		Scope: ScopeKey{Kind: ScopeHaeryongProfile, ID: "lib-1"}, RecordID: "job-1",
		SelfRef: jobRef, Title: "Import job", ContextRefs: []anchors.Ref{sessRef},
	}) {
		t.Fatal("haeryong job upsert failed")
	}
	// Haeryong Draft has zero ContextRefs on Draft read DTOs; joins via JoinRefs to originating job.
	if !g.Upsert(Record{
		Tool: domain.ToolHaeryong, Kind: "draft",
		Scope: ScopeKey{Kind: ScopeHaeryongProfile, ID: "lib-1"}, RecordID: "draft-1",
		SelfRef: draftRef, Title: "Draft 1", JoinRefs: []anchors.Ref{jobRef}, TargetOnly: true,
	}) {
		t.Fatal("haeryong draft upsert failed")
	}
	if !g.Upsert(Record{
		Tool: domain.ToolSorage, Kind: "channel",
		Scope: ScopeKey{Kind: ScopeSorageHome, ID: "sorage-1"}, RecordID: "ch-1",
		SelfRef: chanRef, Title: "Squad channel", TargetOnly: true,
	}) {
		t.Fatal("sorage channel upsert failed")
	}
	if !g.Upsert(Record{
		Tool: domain.ToolSorage, Kind: "handoff",
		Scope: ScopeKey{Kind: ScopeSorageHome, ID: "sorage-1"}, RecordID: "hnd-1",
		SelfRef: handoffRef, Title: "Handoff 1", ContextRefs: []anchors.Ref{sessRef, chanRef, exchRef},
	}) {
		t.Fatal("sorage handoff upsert failed")
	}
	if !g.Upsert(Record{
		Tool: domain.ToolHaepari, Kind: "job",
		Scope: ScopeKey{Kind: ScopeHaepariInstall, ID: "hp-1"}, RecordID: "job-42",
		SelfRef: haepariJobRef, Title: "VM job", ContextRefs: []anchors.Ref{repoA, mulgaeRef},
	}) {
		t.Fatal("haepari job upsert failed")
	}
	// Sanho records no ContextRefs; joins aq:git:commit via JoinRefs (entries[].source.application_commit).
	if !g.Upsert(Record{
		Tool: domain.ToolSanho, Kind: "sanho_log_entry",
		Scope: ScopeKey{Kind: ScopeSanhoWorktree, ID: string(wt1)}, RecordID: "sanho-commit-1",
		WorkspaceID: "ws-1", RepoRef: repoA, WorktreeRef: wt1,
		Title: "Docs sync entry", ContextRefs: []anchors.Ref{sessRef}, // must be ignored for Sanho
		JoinRefs: []anchors.Ref{commit},
	}) {
		t.Fatal("sanho upsert failed")
	}

	// Verify Dolgorae session sees reciprocal incoming link from Podway (which referenced root-session!),
	// plus Gaori, Mulgae, Haeryong doc/job, Sorage handoff, and anchors task+commit.
	sessLinks := g.LinksForRecord(ScopeKey{Kind: ScopeDolgoraeInstance, ID: "default"}, "sess-1")
	if sessLinks.SubjectRef != string(sessRef) {
		t.Fatalf("SubjectRef = %q, want %q", sessLinks.SubjectRef, sessRef)
	}
	hasLink := func(links []BrowserLink, tool domain.ToolID, recordID string, dir LinkDirection) bool {
		for _, l := range links {
			if l.Tool == tool && l.RecordID == recordID && l.Direction == dir && l.Status == StatusResolved {
				return true
			}
		}
		return false
	}
	if !hasLink(sessLinks.Links, domain.ToolPodway, "pw-1", DirectionIncoming) {
		t.Fatalf("Dolgorae session missed reciprocal incoming link from Podway root-session ref: %+v", sessLinks.Links)
	}
	if !hasLink(sessLinks.Links, domain.ToolGaori, "20261221T010203-001", DirectionIncoming) ||
		!hasLink(sessLinks.Links, domain.ToolMulgae, "r_1", DirectionIncoming) ||
		!hasLink(sessLinks.Links, domain.ToolHaeryong, "doc-1", DirectionIncoming) ||
		!hasLink(sessLinks.Links, domain.ToolSorage, "hnd-1", DirectionIncoming) {
		t.Fatalf("missing expected incoming links on Dolgorae session: %+v", sessLinks.Links)
	}

	// Verify reciprocal Dolgorae lookup via LinksForRef(rootSessRef) also finds session & Podway.
	rootLinks := g.LinksForRef(rootSessRef, ScopeKey{Kind: ScopeAnchorRepo, ID: string(repoA)})
	if !hasLink(rootLinks.Links, domain.ToolDolgorae, "sess-1", DirectionOutgoing) ||
		!hasLink(rootLinks.Links, domain.ToolPodway, "pw-1", DirectionIncoming) {
		t.Fatalf("LinksForRef(rootSessRef) failed reciprocal match: %+v", rootLinks.Links)
	}

	// Verify Mulgae (carrying wt1 in ContextRefs) resolves Gaori in wt1 ONLY, not sibling wt2.
	mulgaeLinks := g.LinksForRecord(ScopeKey{Kind: ScopeMulgaeProject, ID: string(repoA)}, "r_1")
	gaoriHits := 0
	for _, l := range mulgaeLinks.Links {
		if l.Tool == domain.ToolGaori && l.Direction == DirectionOutgoing && l.Status == StatusResolved {
			gaoriHits++
			if l.WorktreeRef != string(wt1) {
				t.Fatalf("Mulgae resolved wrong Gaori worktree: %+v", l)
			}
		}
	}
	if gaoriHits != 1 {
		t.Fatalf("Mulgae Gaori outgoing hits = %d, want 1 (%+v)", gaoriHits, mulgaeLinks.Links)
	}

	// Verify Sorage handoff resolves Channel as TargetOnly and Exchange as ReasonUnsupportedSurface.
	hndLinks := g.LinksForRecord(ScopeKey{Kind: ScopeSorageHome, ID: "sorage-1"}, "hnd-1")
	var foundChan, foundExch bool
	for _, l := range hndLinks.Links {
		if l.Ref == string(chanRef) && l.Status == StatusResolved && l.TargetOnly && l.Tool == domain.ToolSorage {
			foundChan = true
		}
		if l.Ref == string(exchRef) && l.Status == StatusUnresolved && l.Reason == ReasonUnsupportedSurface {
			foundExch = true
		}
	}
	if !foundChan || !foundExch {
		t.Fatalf("Sorage handoff channel/exchange links = %+v", hndLinks.Links)
	}

	// Verify Haeryong Draft joins its originating job via JoinRefs.
	draftLinks := g.LinksForRecord(ScopeKey{Kind: ScopeHaeryongProfile, ID: "lib-1"}, "draft-1")
	if !hasLink(draftLinks.Links, domain.ToolHaeryong, "job-1", DirectionOutgoing) {
		t.Fatalf("Haeryong draft missed originating job join: %+v", draftLinks.Links)
	}

	// Verify commit anchor click joins Sanho log entry alongside Dolgorae & Podway.
	commitLinks := g.LinksForRef(commit, ScopeKey{Kind: ScopeAnchorRepo, ID: string(repoA)})
	if !hasLink(commitLinks.Links, domain.ToolSanho, "sanho-commit-1", DirectionIncoming) ||
		!hasLink(commitLinks.Links, domain.ToolDolgorae, "sess-1", DirectionIncoming) {
		t.Fatalf("Commit anchor links missing Sanho/Dolgorae: %+v", commitLinks.Links)
	}
}

func TestGraphPodwayUUIDResetAutoEvictsOldScope(t *testing.T) {
	g := NewGraph(GraphOptions{})
	wt1 := anchors.Ref("aq:git:worktree:" + strings.Repeat("1", 64))
	repoA := anchors.Ref("aq:git:repo:" + strings.Repeat("a", 64))
	oldRef := anchors.Ref("aq:podway:session:11111111-1111-7111-8111-111111111111")
	newRef := anchors.Ref("aq:podway:session:22222222-2222-7222-8222-222222222222")

	g.Upsert(Record{
		Tool: domain.ToolPodway, Kind: "podway_session",
		Scope: ScopeKey{Kind: ScopePodwayWorkspace, ID: "uuid-old"}, RecordID: "s-old",
		SelfRef: oldRef, RepoRef: repoA, WorktreeRef: wt1, Title: "Old session",
	})
	// Observing a new workspace.uuid for the same worktree must evict uuid-old automatically.
	g.Upsert(Record{
		Tool: domain.ToolPodway, Kind: "podway_session",
		Scope: ScopeKey{Kind: ScopePodwayWorkspace, ID: "uuid-new"}, RecordID: "s-new",
		SelfRef: newRef, RepoRef: repoA, WorktreeRef: wt1, Title: "New session",
	})

	oldLinks := g.LinksForRecord(ScopeKey{Kind: ScopePodwayWorkspace, ID: "uuid-old"}, "s-old")
	if len(oldLinks.Links) != 0 || oldLinks.SubjectRef != "" {
		t.Fatalf("old Podway workspace.uuid was not evicted: %+v", oldLinks)
	}
	byOldRef := g.LinksForRef(oldRef, ScopeKey{Kind: ScopeAnchorRepo, ID: string(repoA)})
	if len(byOldRef.Links) != 0 {
		t.Fatalf("stale Podway ref still resolvable after reset: %+v", byOldRef)
	}
}

func TestGraphEmptyRepoRefAndAmbiguousGaoriWorktreeGuards(t *testing.T) {
	g := NewGraph(GraphOptions{})
	repoA := anchors.Ref("aq:git:repo:" + strings.Repeat("a", 64))
	wt1 := anchors.Ref("aq:git:worktree:" + strings.Repeat("1", 64))
	taskRef := anchors.Ref("aq:aquarium:task:E30-T1")
	gaoriRef := anchors.Ref("aq:gaori:run:20261221T010203-001")

	g.Upsert(Record{
		Tool: domain.ToolGaori, Kind: "run",
		Scope: ScopeKey{Kind: ScopeGaoriWorktree, ID: string(wt1)}, RecordID: "20261221T010203-001",
		SelfRef: gaoriRef, RepoRef: repoA, WorktreeRef: wt1,
	})
	// Mulgae record has RepoRef=repoA but NO WorktreeRef -> must NOT match Gaori by RepoRef alone.
	g.Upsert(Record{
		Tool: domain.ToolMulgae, Kind: "run",
		Scope: ScopeKey{Kind: ScopeMulgaeProject, ID: string(repoA)}, RecordID: "r_no_wt",
		RepoRef: repoA, ContextRefs: []anchors.Ref{gaoriRef},
	})
	mLinks := g.LinksForRecord(ScopeKey{Kind: ScopeMulgaeProject, ID: string(repoA)}, "r_no_wt")
	if len(mLinks.Links) != 1 || mLinks.Links[0].Status != StatusUnresolved || mLinks.Links[0].Reason != ReasonAmbiguousWorktree {
		t.Fatalf("Gaori without established worktree = %+v, want ReasonAmbiguousWorktree", mLinks.Links)
	}

	// Global Sorage record referencing aq:aquarium:task without RepoRef must NOT bind to ScopeAnchorRepo("").
	g.Upsert(Record{
		Tool: domain.ToolSorage, Kind: "memo",
		Scope: ScopeKey{Kind: ScopeSorageHome, ID: "s1"}, RecordID: "m1",
		ContextRefs: []anchors.Ref{taskRef},
	})
	sLinks := g.LinksForRecord(ScopeKey{Kind: ScopeSorageHome, ID: "s1"}, "m1")
	if len(sLinks.Links) != 1 || sLinks.Links[0].Status != StatusUnresolved || sLinks.Links[0].Reason != ReasonForeignScope {
		t.Fatalf("task anchor without RepoRef = %+v, want ReasonForeignScope", sLinks.Links)
	}

	// LinksForRef(taskRef, empty ScopeKey) must also stay unresolved.
	aLinks := g.LinksForRef(taskRef, ScopeKey{})
	if len(aLinks.Links) != 1 || aLinks.Links[0].Status != StatusUnresolved || aLinks.Links[0].Reason != ReasonForeignScope {
		t.Fatalf("LinksForRef(task, empty) = %+v, want ReasonForeignScope", aLinks.Links)
	}
}

func TestGraphPodwayExplicitWorktreeNoRepoFallback(t *testing.T) {
	g := NewGraph(GraphOptions{})
	repoA := anchors.Ref("aq:git:repo:" + strings.Repeat("a", 64))
	wt1 := anchors.Ref("aq:git:worktree:" + strings.Repeat("1", 64))
	wt2 := anchors.Ref("aq:git:worktree:" + strings.Repeat("2", 64))
	pwRef := anchors.Ref("aq:podway:session:11111111-1111-7111-8111-111111111111")
	sessWT2 := anchors.Ref("aq:dolgorae:session:sess-01930000-0000-7000-8000-000000000022")

	// wt1 has a registered Podway workspace; sibling wt2 in the same repoA has none.
	g.Upsert(Record{
		Tool: domain.ToolPodway, Kind: "podway_session",
		Scope: ScopeKey{Kind: ScopePodwayWorkspace, ID: "uuid-wt1"}, RecordID: "pw-1",
		SelfRef: pwRef, RepoRef: repoA, WorktreeRef: wt1, Title: "WT1 workflow",
	})
	g.Upsert(Record{
		Tool: domain.ToolDolgorae, Kind: "session",
		Scope: ScopeKey{Kind: ScopeDolgoraeInstance, ID: "default"}, RecordID: "sess-wt2",
		SelfRef: sessWT2, RepoRef: repoA, WorktreeRef: wt2, ContextRefs: []anchors.Ref{pwRef},
	})

	// Outgoing from wt2 must NOT fall back to repoA and join wt1's Podway session.
	outLinks := g.LinksForRecord(ScopeKey{Kind: ScopeDolgoraeInstance, ID: "default"}, "sess-wt2")
	if len(outLinks.Links) != 1 || outLinks.Links[0].Status != StatusUnresolved || outLinks.Links[0].Reason != ReasonForeignScope {
		t.Fatalf("wt2 outgoing Podway link = %+v, want ReasonForeignScope", outLinks.Links)
	}

	// Incoming on wt1's Podway session must NOT include sibling wt2's Dolgorae session.
	inLinks := g.LinksForRecord(ScopeKey{Kind: ScopePodwayWorkspace, ID: "uuid-wt1"}, "pw-1")
	for _, l := range inLinks.Links {
		if l.RecordID == "sess-wt2" {
			t.Fatalf("wt1 Podway session erroneously accepted incoming link from sibling wt2: %+v", inLinks.Links)
		}
	}
}

func TestGraphLinksForRefScopeIsolation(t *testing.T) {
	g := NewGraph(GraphOptions{})
	repoA := anchors.Ref("aq:git:repo:" + strings.Repeat("a", 64))
	repoB := anchors.Ref("aq:git:repo:" + strings.Repeat("b", 64))
	wt1 := anchors.Ref("aq:git:worktree:" + strings.Repeat("1", 64))
	wt2 := anchors.Ref("aq:git:worktree:" + strings.Repeat("2", 64))
	gaoriRef := anchors.Ref("aq:gaori:run:20261221T010203-001")
	pwRef := anchors.Ref("aq:podway:session:11111111-1111-7111-8111-111111111111")
	mulgaeRef := anchors.Ref("aq:mulgae:run:r_01930000-0000-7000-8000-000000000001")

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
		Scope: ScopeKey{Kind: ScopePodwayWorkspace, ID: "uuid-1"}, RecordID: "pw-1",
		SelfRef: pwRef, RepoRef: repoA, WorktreeRef: wt1,
	})
	g.Upsert(Record{
		Tool: domain.ToolPodway, Kind: "podway_session",
		Scope: ScopeKey{Kind: ScopePodwayWorkspace, ID: "uuid-2"}, RecordID: "pw-2",
		SelfRef: pwRef, RepoRef: repoA, WorktreeRef: wt2,
	})
	g.Upsert(Record{
		Tool: domain.ToolMulgae, Kind: "run",
		Scope: ScopeKey{Kind: ScopeMulgaeProject, ID: string(repoA)}, RecordID: "m-repoA",
		SelfRef: mulgaeRef, RepoRef: repoA,
	})
	g.Upsert(Record{
		Tool: domain.ToolMulgae, Kind: "run",
		Scope: ScopeKey{Kind: ScopeMulgaeProject, ID: string(repoB)}, RecordID: "m-repoB",
		SelfRef: mulgaeRef, RepoRef: repoB,
	})

	// 1. Gaori LinksForRef without ScopeGaoriWorktree must fail closed with ReasonAmbiguousWorktree.
	for _, badScope := range []ScopeKey{{}, {Kind: ScopeAnchorRepo, ID: string(repoA)}} {
		res := g.LinksForRef(gaoriRef, badScope)
		if len(res.Links) != 1 || res.Links[0].Status != StatusUnresolved || res.Links[0].Reason != ReasonAmbiguousWorktree {
			t.Fatalf("LinksForRef(gaori, %+v) = %+v, want ReasonAmbiguousWorktree", badScope, res.Links)
		}
	}
	gaoriWT1 := g.LinksForRef(gaoriRef, ScopeKey{Kind: ScopeGaoriWorktree, ID: string(wt1)})
	if len(gaoriWT1.Links) != 1 || gaoriWT1.Links[0].RecordID != "g-wt1" {
		t.Fatalf("LinksForRef(gaori, wt1) = %+v, want only g-wt1", gaoriWT1.Links)
	}

	// 2. ScopePodwayWorkspace isolates uuid-1 from uuid-2.
	pw1 := g.LinksForRef(pwRef, ScopeKey{Kind: ScopePodwayWorkspace, ID: "uuid-1"})
	if len(pw1.Links) != 1 || pw1.Links[0].RecordID != "pw-1" {
		t.Fatalf("LinksForRef(podway, uuid-1) = %+v, want only pw-1", pw1.Links)
	}

	// 3. ScopeMulgaeProject isolates repoA from repoB.
	mA := g.LinksForRef(mulgaeRef, ScopeKey{Kind: ScopeMulgaeProject, ID: string(repoA)})
	if len(mA.Links) != 1 || mA.Links[0].RecordID != "m-repoA" {
		t.Fatalf("LinksForRef(mulgae, repoA) = %+v, want only m-repoA", mA.Links)
	}
}

func TestGraphR127OversizeGaoriScopedRun(t *testing.T) {
	g := NewGraph(GraphOptions{})
	repoA := anchors.Ref("aq:git:repo:" + strings.Repeat("a", 64))
	wt1 := anchors.Ref("aq:git:worktree:" + strings.Repeat("1", 64))
	pwRef := anchors.Ref("aq:podway:session:11111111-1111-7111-8111-111111111111")
	oversizeID := "scoped.20261221T010203-001." + strings.Repeat("x", 180) // >187B native id

	g.Upsert(Record{
		Tool: domain.ToolPodway, Kind: "podway_session",
		Scope: ScopeKey{Kind: ScopePodwayWorkspace, ID: "pw-1"}, RecordID: "pw-s1",
		SelfRef: pwRef, RepoRef: repoA, WorktreeRef: wt1,
	})
	// R1-27: SelfRef is omitted ("") when native id > 187 bytes, while RecordID & caller ContextRefs stay indexed.
	if !g.Upsert(Record{
		Tool: domain.ToolGaori, Kind: "run",
		Scope: ScopeKey{Kind: ScopeGaoriWorktree, ID: string(wt1)}, RecordID: oversizeID,
		SelfRef: "", RepoRef: repoA, WorktreeRef: wt1,
		Title: "Long scoped command", ContextRefs: []anchors.Ref{pwRef},
	}) {
		t.Fatal("oversize Gaori scoped run must remain indexable without SelfRef")
	}

	runLinks := g.LinksForRecord(ScopeKey{Kind: ScopeGaoriWorktree, ID: string(wt1)}, oversizeID)
	if runLinks.SubjectRef != "" {
		t.Fatalf("oversize Gaori run SubjectRef = %q, want empty", runLinks.SubjectRef)
	}
	if len(runLinks.Links) != 1 || runLinks.Links[0].Tool != domain.ToolPodway || runLinks.Links[0].Status != StatusResolved {
		t.Fatalf("oversize Gaori run outgoing links = %+v, want resolved Podway link", runLinks.Links)
	}

	pwLinks := g.LinksForRecord(ScopeKey{Kind: ScopePodwayWorkspace, ID: "pw-1"}, "pw-s1")
	if len(pwLinks.Links) != 1 || pwLinks.Links[0].Tool != domain.ToolGaori || pwLinks.Links[0].RecordID != oversizeID || pwLinks.Links[0].Ref != "" {
		t.Fatalf("Podway incoming link from oversize Gaori run = %+v", pwLinks.Links)
	}
}

func TestGraphHandleBlockingCoreJoinAndCanarySweep(t *testing.T) {
	g := NewGraph(GraphOptions{})
	repoA := anchors.Ref("aq:git:repo:" + strings.Repeat("a", 64))
	mulgaeRef := anchors.Ref("aq:mulgae:run:r_01930000-0000-7000-8000-000000000009")

	reqSentinel := "req-sentinel-secret-01"
	grantSentinel := "grant-sentinel-secret-02"
	mutSentinel := "mut-sentinel-secret-03"
	lockHandleRef := anchors.Ref("aq:haepari:lock-request:" + reqSentinel)
	encodedHandle := anchors.Ref("aq%253Ahaepari%253Alock-request%253A" + reqSentinel)
	grantRef := anchors.Ref("aq:haepari:grant-id:" + grantSentinel)
	mutRef := anchors.Ref("aq:haepari:mutation-key:" + mutSentinel)
	pathRef := anchors.Ref("/Users/alice/secret")

	// "lock_request" Kind must be rejected outright.
	if g.Upsert(Record{
		Tool: domain.ToolHaepari, Kind: "lock_request",
		Scope: ScopeKey{Kind: ScopeHaepariInstall, ID: "hp-1"}, RecordID: "lock-public-1",
	}) {
		t.Fatal("lock_request Kind must be rejected")
	}

	// Haepari lock uses public lock_id (never request_id), joining via JoinRefs with aq:haepari:lock-request:<id>.
	if !g.Upsert(Record{
		Tool: domain.ToolHaepari, Kind: "lock",
		Scope: ScopeKey{Kind: ScopeHaepariInstall, ID: "hp-1"}, RecordID: "lock-public-1",
		Title:       "Lock 1",
		ContextRefs: []anchors.Ref{repoA, mulgaeRef, grantRef, mutRef, pathRef},
		JoinRefs:    []anchors.Ref{lockHandleRef, grantRef, mutRef},
	}) {
		t.Fatal("haepari lock upsert failed")
	}
	// Mulgae run carries lockHandleRef (plus forbidden private refs & encoded handle) in ContextRefs.
	if !g.Upsert(Record{
		Tool: domain.ToolMulgae, Kind: "run",
		Scope: ScopeKey{Kind: ScopeMulgaeProject, ID: string(repoA)}, RecordID: "r_9",
		SelfRef: mulgaeRef, RepoRef: repoA,
		ContextRefs: []anchors.Ref{lockHandleRef, encodedHandle, grantRef, mutRef, pathRef, "aq:haepari:lock-request:unresolved-req-canary"},
	}) {
		t.Fatal("mulgae upsert failed")
	}

	mLinks := g.LinksForRecord(ScopeKey{Kind: ScopeMulgaeProject, ID: string(repoA)}, "r_9")
	lLinks := g.LinksForRecord(ScopeKey{Kind: ScopeHaepariInstall, ID: "hp-1"}, "lock-public-1")

	// Core join must resolve Mulgae -> Haepari public lock_id WITHOUT emitting Ref/handle.
	var resolvedLock bool
	for _, l := range mLinks.Links {
		if l.Tool == domain.ToolHaepari && l.Kind == "lock" && l.RecordID == "lock-public-1" && l.Status == StatusResolved {
			if l.Ref != "" {
				t.Fatalf("core-only handle join must omit Ref in browser link: %+v", l)
			}
			resolvedLock = true
		}
	}
	if !resolvedLock {
		t.Fatalf("expected Go-core lock-request join to resolve Haepari public lock: %+v", mLinks.Links)
	}

	// Serialize both BrowserLinkSets and verify ZERO canaries or private handles anywhere.
	for name, set := range map[string]BrowserLinkSet{"mulgae": mLinks, "haepari": lLinks} {
		raw, err := json.Marshal(set)
		if err != nil {
			t.Fatal(err)
		}
		text := strings.ToLower(string(raw))
		for _, canary := range []string{
			reqSentinel, grantSentinel, mutSentinel,
			"lock-request", "lock_request", "grant-id", "mutation-key",
			"unresolved-req-canary", "/users/alice",
		} {
			if strings.Contains(text, canary) {
				t.Fatalf("%s BrowserLinkSet leaked canary %q: %s", name, canary, raw)
			}
		}
	}
}

func TestGraphUpsertReplacementEvictionAndConcurrency(t *testing.T) {
	g := NewGraph(GraphOptions{MaxRecords: 4})
	repoA := anchors.Ref("aq:git:repo:" + strings.Repeat("a", 64))
	refOld := anchors.Ref("aq:aquarium:task:OLD")
	refNew := anchors.Ref("aq:aquarium:task:NEW")
	scope := ScopeKey{Kind: ScopeDolgoraeInstance, ID: "default"}

	g.Upsert(Record{
		Tool: domain.ToolDolgorae, Kind: "session", Scope: scope, RecordID: "s1",
		RepoRef: repoA, ContextRefs: []anchors.Ref{refOld},
	})
	// Replace s1 with refNew -> refOld reverse edge must be completely removed.
	g.Upsert(Record{
		Tool: domain.ToolDolgorae, Kind: "session", Scope: scope, RecordID: "s1",
		RepoRef: repoA, ContextRefs: []anchors.Ref{refNew},
	})
	oldRes := g.LinksForRef(refOld, ScopeKey{Kind: ScopeAnchorRepo, ID: string(repoA)})
	if len(oldRes.Links) != 0 {
		t.Fatalf("stale edge survived replacement: %+v", oldRes.Links)
	}
	newRes := g.LinksForRef(refNew, ScopeKey{Kind: ScopeAnchorRepo, ID: string(repoA)})
	if len(newRes.Links) != 1 || newRes.Links[0].RecordID != "s1" {
		t.Fatalf("new edge missing after replacement: %+v", newRes.Links)
	}

	// Mutating returned Links slice must not affect Graph internal state.
	newRes.Links[0].Title = "mutated"
	again := g.LinksForRef(refNew, ScopeKey{Kind: ScopeAnchorRepo, ID: string(repoA)})
	if again.Links[0].Title == "mutated" {
		t.Fatal("Graph returned non-cloned slice")
	}

	// Concurrent Upsert/Query/Clear stress test under -race.
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for j := range 40 {
				recID := fmt.Sprintf("s-%d-%d", id, j%6)
				g.Upsert(Record{
					Tool: domain.ToolDolgorae, Kind: "session", Scope: scope, RecordID: recID,
					RepoRef: repoA, ContextRefs: []anchors.Ref{refNew},
				})
				_ = g.LinksForRecord(scope, recID)
				_ = g.LinksForRef(refNew, ScopeKey{Kind: ScopeAnchorRepo, ID: string(repoA)})
				if j%15 == 0 {
					g.EvictRecord(scope, recID)
				}
			}
		}(i)
	}
	wg.Wait()
}

func TestGraphRoadmapAnchorIncludesGlobalRecordsWithMatchingRepoContextRef(t *testing.T) {
	g := NewGraph(GraphOptions{})
	repoA := anchors.Ref("aq:git:repo:" + strings.Repeat("a", 64))
	repoB := anchors.Ref("aq:git:repo:" + strings.Repeat("b", 64))
	taskRef := anchors.Ref("aq:aquarium:task:E30-T4")

	// Global records (Haeryong, Haepari, Sorage) set RepoRef == "" and carry repo in ContextRefs.
	g.Upsert(Record{
		Tool: domain.ToolHaeryong, Kind: "document",
		Scope: ScopeKey{Kind: ScopeHaeryongProfile, ID: "lib-1"}, RecordID: "doc-repoA",
		SelfRef:     anchors.Ref("aq:haeryong:document:11111111-1111-4111-8111-111111111111"),
		ContextRefs: []anchors.Ref{repoA, taskRef},
	})
	g.Upsert(Record{
		Tool: domain.ToolHaeryong, Kind: "document",
		Scope: ScopeKey{Kind: ScopeHaeryongProfile, ID: "lib-1"}, RecordID: "doc-repoB",
		SelfRef:     anchors.Ref("aq:haeryong:document:22222222-2222-4222-8222-222222222222"),
		ContextRefs: []anchors.Ref{repoB, taskRef},
	})
	g.Upsert(Record{
		Tool: domain.ToolHaeryong, Kind: "document",
		Scope: ScopeKey{Kind: ScopeHaeryongProfile, ID: "lib-1"}, RecordID: "doc-multi",
		SelfRef:     anchors.Ref("aq:haeryong:document:33333333-3333-4333-8333-333333333333"),
		ContextRefs: []anchors.Ref{repoA, repoB, taskRef},
	})
	g.Upsert(Record{
		Tool: domain.ToolSorage, Kind: "handoff",
		Scope: ScopeKey{Kind: ScopeSorageHome, ID: "sr-1"}, RecordID: "ho-no-repo",
		SelfRef:     anchors.Ref("aq:sorage:handoff:ho-no-repo"),
		ContextRefs: []anchors.Ref{taskRef},
	})
	// Workspace-scoped record belonging to repoB MUST NOT spoof repoA via ContextRefs.
	g.Upsert(Record{
		Tool: domain.ToolPodway, Kind: "podway_session",
		Scope: ScopeKey{Kind: ScopePodwayWorkspace, ID: "pw-uuid-b"}, RecordID: "pw-spoof",
		SelfRef:     anchors.Ref("aq:podway:session:44444444-4444-4444-8444-444444444444"),
		RepoRef:     repoB,
		ContextRefs: []anchors.Ref{repoA, taskRef},
	})

	recordIDs := func(set BrowserLinkSet) []string {
		ids := make([]string, 0, len(set.Links))
		for _, l := range set.Links {
			ids = append(ids, l.RecordID)
		}
		return ids
	}

	// (a) Reverse LinksForRef(task, repoA) matches doc-repoA and doc-multi only;
	// excludes doc-repoB, ho-no-repo, and workspace-scoped pw-spoof (b).
	resA := g.LinksForRef(taskRef, ScopeKey{Kind: ScopeAnchorRepo, ID: string(repoA)})
	if got := recordIDs(resA); len(got) != 2 || got[0] != "doc-multi" || got[1] != "doc-repoA" {
		t.Fatalf("LinksForRef(task, repoA) = %v, want [doc-multi doc-repoA]", got)
	}
	resB := g.LinksForRef(taskRef, ScopeKey{Kind: ScopeAnchorRepo, ID: string(repoB)})
	if got := recordIDs(resB); len(got) != 3 || got[0] != "doc-multi" || got[1] != "doc-repoB" || got[2] != "pw-spoof" {
		t.Fatalf("LinksForRef(task, repoB) = %v, want [doc-multi doc-repoB pw-spoof]", got)
	}

	// (c) LinksForRecord on a repo-less global record MUST keep outgoing aq:aquarium:task:*
	// as StatusUnresolved (ReasonForeignScope) even when carrying aq:git:repo:* in ContextRefs,
	// preventing cross-repo task conflation when viewed from another workspace or with no workspace.
	for _, id := range []string{"doc-repoA", "doc-repoB", "doc-multi"} {
		docLinks := g.LinksForRecord(ScopeKey{Kind: ScopeHaeryongProfile, ID: "lib-1"}, id)
		var sawTaskForeign bool
		for _, l := range docLinks.Links {
			if l.Ref == string(taskRef) {
				if l.Status != StatusUnresolved || l.Reason != ReasonForeignScope {
					t.Fatalf("%s outgoing task anchor = %+v, want StatusUnresolved/ReasonForeignScope", id, l)
				}
				sawTaskForeign = true
			}
		}
		if !sawTaskForeign {
			t.Fatalf("%s missing outgoing task anchor link: %+v", id, docLinks.Links)
		}
	}
	hoLinks := g.LinksForRecord(ScopeKey{Kind: ScopeSorageHome, ID: "sr-1"}, "ho-no-repo")
	if len(hoLinks.Links) != 1 || hoLinks.Links[0].Status != StatusUnresolved || hoLinks.Links[0].Reason != ReasonForeignScope {
		t.Fatalf("ho-no-repo outgoing task anchor = %+v, want ReasonForeignScope", hoLinks.Links)
	}

	// No-workspace LinksForRef on a roadmap anchor fails closed as ReasonForeignScope.
	noWS := g.LinksForRef(taskRef, ScopeKey{})
	if len(noWS.Links) != 1 || noWS.Links[0].Status != StatusUnresolved || noWS.Links[0].Reason != ReasonForeignScope {
		t.Fatalf("LinksForRef(task, empty) = %+v, want ReasonForeignScope", noWS.Links)
	}
}
