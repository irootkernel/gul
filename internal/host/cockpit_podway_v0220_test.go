//go:build unix

package host

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/rootkernel/gul/internal/cockpit/clirunner"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/correlation"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/delivery/api"
	"github.com/rootkernel/gul/internal/domain"
	"github.com/rootkernel/gul/test/acceptance/podwayfixture"
)

const cockpitCorrelationPath = "/gul.v2.Cockpit/GetCorrelationLinks"

func TestCockpitPodwayV0220RealBinary(t *testing.T) {
	fx := podwayfixture.OpenV0220(t)

	t.Run("ActiveAndArchivedContextShowImmutableCacheAndRemoteFalse", func(t *testing.T) {
		c := config(t)
		f := podwayHostWithoutDolgorae(t, c, false)
		repo := filepath.Join(f.root, "Workspace", "v0220-main")
		fx.NewRepository(t, repo)
		fx.Init(t, repo)

		pubRef := "aq:git:repo:" + strings.Repeat("a", 64)
		archCanary := "aq:haepari:lock-request:canary-podway-arch-99"
		activeCanary := "aq:haepari:lock-request:canary-podway-active-88"

		// Seed an archived session + an active session, each carrying pubRef and a handle canary.
		archivedSess := fx.SeedWithContextRefs(t, repo, "arch-", pubRef, archCanary)
		fx.Archive(t, repo)
		activeSess := fx.SeedWithContextRefs(t, repo, "act-", pubRef, activeCanary)

		wsID := f.register(t, "v0220-main")

		// 1. Verify Remote: false registration also succeeds without PodwayRequiresSessionContext false-positive.
		regLocalOnly := fx.Registration()
		regLocalOnly.Remote = false
		savePlatformCLIRegistration(t, f, regLocalOnly, wsID)
		inv := podwayInventory(t, f.local, wsID, true)
		localShowReq := router.Request{
			Tool:        domain.ToolPodway,
			Operation:   contracts.PodwayContextShowID,
			Workspace:   wsID,
			WorktreeRef: string(inv.CurrentWorktreeRef),
			CLI:         &clirunner.ReadParams{SessionID: activeSess.ID},
		}
		localShowBody := f.local.invoke(t, localShowReq, http.StatusOK)
		if strings.Contains(string(localShowBody), "canary-podway") || strings.Contains(string(localShowBody), "lock-request") {
			t.Fatalf("local context show leaked handle canary: %s", localShowBody)
		}
		if !strings.Contains(string(localShowBody), pubRef) {
			t.Fatalf("local context show missing public ref %s: %s", pubRef, localShowBody)
		}

		// 2. Switch to Remote: true and verify archived context show + correlation resolution on BOTH ingresses.
		regRemote := fx.Registration()
		savePlatformCLIRegistration(t, f, regRemote, wsID)
		f.host.InvalidateCockpitRegistration(domain.ToolPodway)

		archShowReq := router.Request{
			Tool:        domain.ToolPodway,
			Operation:   contracts.PodwayContextShowID,
			Workspace:   wsID,
			WorktreeRef: string(inv.CurrentWorktreeRef),
			CLI:         &clirunner.ReadParams{SessionID: archivedSess.ID, Archived: true},
		}
		archShowBody := f.remote.invoke(t, archShowReq, http.StatusOK)
		if strings.Contains(string(archShowBody), "canary-podway") || strings.Contains(string(archShowBody), "lock-request") {
			t.Fatalf("remote archived context show leaked handle canary: %s", archShowBody)
		}
		if !strings.Contains(string(archShowBody), pubRef) || !strings.Contains(string(archShowBody), `"session_location":"archived"`) {
			t.Fatalf("remote archived context show missing expected fields: %s", archShowBody)
		}

		// Reset tool state so cold selection-time correlation exercises Candidates + ContextShow from scratch.
		f.host.cockpitTools.correlation.clearTool(domain.ToolPodway)

		// B4: Cold Podway session selection (PodwayUUIDForWorktree == "") MUST return outgoing context_refs on the very first call!
		rawColdSess := f.remote.request(t, cockpitCorrelationPath, api.CorrelationRequest{
			Tool:        domain.ToolPodway,
			Kind:        "podway_session",
			RecordID:    activeSess.ID,
			WorkspaceID: wsID,
			WorktreeRef: string(inv.CurrentWorktreeRef),
			ActiveTool:  domain.ToolPodway,
		}, http.StatusOK, nil)
		if strings.Contains(string(rawColdSess), "canary-podway") || strings.Contains(string(rawColdSess), "lock-request") {
			t.Fatalf("cold Podway session correlation leaked handle canary: %s", rawColdSess)
		}
		var coldSessResp api.CorrelationLinksResponse
		if err := json.Unmarshal(rawColdSess, &coldSessResp); err != nil {
			t.Fatal(err)
		}
		foundOutgoingPub := false
		for _, link := range coldSessResp.Links {
			if link.Ref == pubRef && (link.Direction == correlation.DirectionAnchor || link.Direction == correlation.DirectionOutgoing) {
				foundOutgoingPub = true
			}
		}
		if !foundOutgoingPub {
			t.Fatalf("B4: cold Podway session selection omitted outgoing context_ref %s on first call: %s", pubRef, rawColdSess)
		}

		// Reset again so anchor-click cold lookup exercises Candidates + ContextShow from scratch.
		f.host.cockpitTools.correlation.clearTool(domain.ToolPodway)

		// Cold correlation lookup via HTTP on remote ingress resolves BOTH active and archived sessions.
		corrReq := api.CorrelationRequest{
			WorkspaceID: wsID,
			WorktreeRef: string(inv.CurrentWorktreeRef),
			TargetRef:   pubRef,
			IsAnchor:    true,
		}
		rawCorr := f.remote.request(t, cockpitCorrelationPath, corrReq, http.StatusOK, nil)
		if strings.Contains(string(rawCorr), "canary-podway") || strings.Contains(string(rawCorr), "lock-request") {
			t.Fatalf("GetCorrelationLinks leaked handle canary: %s", rawCorr)
		}
		var corrResp api.CorrelationLinksResponse
		if err := json.Unmarshal(rawCorr, &corrResp); err != nil {
			t.Fatal(err)
		}
		var gotIDs []string
		for _, link := range corrResp.Links {
			if link.Tool == domain.ToolPodway && link.Status == correlation.StatusResolved {
				gotIDs = append(gotIDs, link.RecordID)
			}
		}
		if !slices.Contains(gotIDs, activeSess.ID) || !slices.Contains(gotIDs, archivedSess.ID) {
			t.Fatalf("expected active=%s and archived=%s in correlation links, got %v (full: %s)", activeSess.ID, archivedSess.ID, gotIDs, rawCorr)
		}

		// 3. Watch resync clears Graph only (preserves immutable (workspace.uuid, session) cache) -> re-query spawns 0 context show!
		f.host.cockpitTools.correlation.onWatchResync(domain.ToolPodway)
		rawCorr2 := f.remote.request(t, cockpitCorrelationPath, corrReq, http.StatusOK, nil)
		f.host.cockpitTools.correlation.mu.Lock()
		audit := f.host.cockpitTools.correlation.lastAudit
		f.host.cockpitTools.correlation.mu.Unlock()
		if audit.PodwayUncachedShows != 0 || audit.PodwayCacheHits < 2 {
			t.Fatalf("expected 0 uncached context show spawns & >=2 immutable cache hits, got audit=%+v", audit)
		}
		var corrResp2 api.CorrelationLinksResponse
		if err := json.Unmarshal(rawCorr2, &corrResp2); err != nil {
			t.Fatal(err)
		}
		if len(corrResp2.Links) < 2 {
			t.Fatalf("expected cached links repopulated after Watch resync, got %+v", corrResp2.Links)
		}
	})

	t.Run("ArchiveOnlySessionNotFoundFallback", func(t *testing.T) {
		c := config(t)
		f := podwayHostWithoutDolgorae(t, c, false)
		repo := filepath.Join(f.root, "Workspace", "v0220-archive-only")
		fx.NewRepository(t, repo)
		fx.Init(t, repo)

		pubRef := "aq:git:repo:" + strings.Repeat("b", 64)
		archivedSess := fx.SeedWithContextRefs(t, repo, "only-arch-", pubRef)
		fx.Archive(t, repo)

		wsID := f.register(t, "v0220-archive-only")
		savePlatformCLIRegistration(t, f, fx.Registration(), wsID)
		inv := podwayInventory(t, f.local, wsID, true)

		// No active session exists -> status --compact returns SESSION_NOT_FOUND,
		// yet Candidates continues to archive list and resolves the archived session!
		rawCorr := f.local.request(t, cockpitCorrelationPath, api.CorrelationRequest{
			WorkspaceID: wsID,
			WorktreeRef: string(inv.CurrentWorktreeRef),
			TargetRef:   pubRef,
			IsAnchor:    true,
		}, http.StatusOK, nil)
		var corrResp api.CorrelationLinksResponse
		if err := json.Unmarshal(rawCorr, &corrResp); err != nil {
			t.Fatal(err)
		}
		found := false
		for _, link := range corrResp.Links {
			if link.Tool == domain.ToolPodway && link.RecordID == archivedSess.ID && link.Status == correlation.StatusResolved {
				found = true
			}
		}
		if !found {
			t.Fatalf("archive-only SESSION_NOT_FOUND fallback did not resolve %s: %s", archivedSess.ID, rawCorr)
		}
	})

	t.Run("LegacyStoreGen16RejectedCodeOnly", func(t *testing.T) {
		c := config(t)
		f := podwayHostWithoutDolgorae(t, c, false)
		repo := filepath.Join(f.root, "Workspace", "v0220-legacy16")
		fx.NewRepository(t, repo)
		fx.SeedLegacyStoreGen16(t, repo)

		wsID := f.register(t, "v0220-legacy16")
		savePlatformCLIRegistration(t, f, fx.Registration(), wsID)
		inv := podwayInventory(t, f.local, wsID, true)

		for _, op := range []string{"status --compact", contracts.PodwayContextShowID} {
			body := f.remote.invoke(t, router.Request{
				Tool:        domain.ToolPodway,
				Operation:   op,
				Workspace:   wsID,
				WorktreeRef: string(inv.CurrentWorktreeRef),
			}, http.StatusBadGateway)
			var errDoc contracts.RemoteError
			if err := json.Unmarshal(body, &errDoc); err != nil {
				t.Fatalf("%s decode error body %s: %v", op, body, err)
			}
			if errDoc.Code != "LEGACY_RUNTIME_STATE_UNSUPPORTED" || errDoc.Class != contracts.ActionTargetIncompatible {
				t.Fatalf("%s expected LEGACY_RUNTIME_STATE_UNSUPPORTED / target_incompatible, got %+v (body=%s)", op, errDoc, body)
			}
			// Code-only error mapping invariant: zero message/details/recovery/reset leaked.
			lower := strings.ToLower(string(body))
			for _, forbidden := range []string{"message", "details", "recovery", "reset_legacy_state", "store_schema_version", "older workspace state"} {
				if strings.Contains(lower, forbidden) {
					t.Fatalf("%s leaked native error field %q in %s", op, forbidden, body)
				}
			}
		}
	})
}
