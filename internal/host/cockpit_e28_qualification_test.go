package host

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	pb "github.com/rootkernel/gul/api/generated/go/gul/v2"
	rpc "github.com/rootkernel/gul/api/generated/go/gul/v2/gulv2connect"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/fanin"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/delivery/api"
	"github.com/rootkernel/gul/internal/domain"
	"github.com/rootkernel/gul/test/acceptance/handoffs"
	fixturerenderer "github.com/rootkernel/gul/test/acceptance/library/fixture-renderer"
	"github.com/rootkernel/gul/test/acceptance/resources"
)

const e28AlphaProjectID = "11111111-1111-4111-8111-111111111111"

func sorageDomainReg(root string) domain.ToolRegistration {
	return domain.ToolRegistration{
		ID:      domain.ToolSorage,
		Enabled: true,
		Remote:  true,
		Locator: domain.ToolLocator{Kind: domain.LocatorRoot, Path: root},
		Pin:     domain.ToolPin{Kind: domain.PinDigest, Value: contracts.SorageV016ContractPin},
	}
}

func e28SetTool(t *testing.T, f *platformFixture, id domain.ToolID, reg *domain.ToolRegistration) {
	t.Helper()
	e24SetTool(t, f, id, reg)
	f.host.InvalidateCockpitRegistration(id)
}

func e28SorageCurrent(frame fanin.Frame) bool {
	return frame.Tool == domain.ToolSorage &&
		frame.Source == SorageHandoffsDataKey &&
		frame.Type == "snapshot" &&
		(frame.State == "" || frame.State == "current") &&
		len(frame.Data) > 0
}

func e28WaitSorageWatch(t *testing.T, f *platformFixture, b platformBrowser) {
	t.Helper()
	stream := b.openCockpitWatch(t, map[string]any{"tool": "sorage", "focus": "focused"}, 15*time.Second)
	defer stream.close()
	frames := make(chan fanin.Frame, 16)
	go func() {
		defer close(frames)
		for {
			var raw json.RawMessage
			if err := stream.decode.Decode(&raw); err != nil {
				return
			}
			sorageClean(t, raw)
			var fr fanin.Frame
			if json.Unmarshal(raw, &fr) == nil {
				frames <- fr
			}
		}
	}()
	deadline := time.NewTimer(10 * time.Second)
	defer deadline.Stop()
	tick := time.NewTicker(25 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case fr, ok := <-frames:
			if !ok {
				t.Fatal("Sorage Watch closed before initial snapshot")
			}
			if e28SorageCurrent(fr) {
				return
			}
		case <-tick.C:
			f.clock.advance(time.Second)
		case <-deadline.C:
			t.Fatal("timed out waiting for Sorage Watch snapshot")
		}
	}
}

func e28ExerciseSorageFlow(t *testing.T, b platformBrowser, memoKey string) {
	t.Helper()

	hListRaw := b.invokeNoPace(t, router.Request{
		Tool:      domain.ToolSorage,
		Operation: "handoff.list",
		Arguments: router.Arguments{Query: map[string]string{"limit": "10"}},
	}, http.StatusOK)
	sorageClean(t, hListRaw)
	if !strings.Contains(string(hListRaw), `"h-001"`) {
		t.Fatalf("handoff.list missing seeded handoff: %s", hListRaw)
	}

	mListRaw := b.invokeNoPace(t, router.Request{
		Tool:      domain.ToolSorage,
		Operation: "memo.list",
		Arguments: router.Arguments{Query: map[string]string{"projectId": e28AlphaProjectID, "state": "open"}},
	}, http.StatusOK)
	sorageClean(t, mListRaw)

	addBody := json.RawMessage(`{"projectId":"` + e28AlphaProjectID + `","title":"E28 Isolation Memo","body":"Verified without Dolgorae."}`)
	addRaw := b.invoke(t, router.Request{
		Tool:      domain.ToolSorage,
		Operation: "memo.add",
		Key:       memoKey,
		Arguments: router.Arguments{Body: addBody},
	}, http.StatusOK)
	sorageClean(t, addRaw)
	if !strings.Contains(string(addRaw), `"E28 Isolation Memo"`) {
		t.Fatalf("memo.add response mismatch: %s", addRaw)
	}

	// Replay-only recovery for the same key succeeds cleanly without re-executing.
	replayRaw := b.invoke(t, router.Request{
		Tool:      domain.ToolSorage,
		Operation: "memo.add",
		Key:       memoKey,
		Recover:   true,
		Arguments: router.Arguments{Body: addBody},
	}, http.StatusOK)
	sorageClean(t, replayRaw)
	if !strings.Contains(string(replayRaw), `"replayed":true`) {
		t.Fatalf("memo.add replay-only missing replayed=true: %s", replayRaw)
	}

	// Explicit read_with_effect artifact download via Cockpit/Download.
	resp, dlBody := b.downloadResp(t, router.Request{
		Tool:      domain.ToolSorage,
		Operation: "handoff.content",
		Arguments: router.Arguments{Params: map[string]string{"id": "h-001"}},
	}, http.StatusOK)
	if !strings.Contains(string(dlBody), "Handoff 1 Artifact") || !strings.HasPrefix(resp.Header.Get("Content-Disposition"), "attachment;") {
		t.Fatalf("handoff.content download mismatch: cd=%q body=%q", resp.Header.Get("Content-Disposition"), dlBody)
	}
}

func e28DolgoraeTotalCalls(f *platformFixture) int {
	_, stats := f.dolgorae.Stats()
	total := 0
	for _, n := range stats {
		total += n
	}
	return total
}

func e28WaitDolgoraeHealth(t *testing.T, f *platformFixture, want pb.SettingsHealthCode) *pb.SettingsSnapshot {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		snap := new(pb.SettingsSnapshot)
		f.desktop.rpc(t, rpc.SettingsServiceGetProcedure, &pb.SettingsServiceGetRequest{}, snap)
		if snap.GetHealth().GetCode() == want {
			return snap
		}
		if time.Now().After(deadline) {
			t.Fatalf("Dolgorae health=%v, want %v (snapshot=%v)", snap.GetHealth().GetCode(), want, snap)
		}
		time.Sleep(25 * time.Millisecond)
	}
}

// TestCockpitE28D50 is the assembled E28 bidirectional Dolgorae D50 isolation test:
//  1. Handoffs & Memos (handoff.list, memo.list, memo.add + replay-only, handoff.content
//     download, Sorage Watch) work when Dolgorae is disabled or offline (zero Dolgorae I/O),
//     and live-disabling then re-enabling Dolgorae restores Dolgorae cleanly without breaking Sorage.
//  2. Stopping, disabling, unregistering, or pinning an incompatible Sorage leaves Dolgorae,
//     Library, Workspaces, and wildcard Watch working cleanly.
func TestCockpitE28D50(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		t.Run(podwayDolgoraeMode(enabled), func(t *testing.T) {
			fx := handoffs.Start(t, handoffs.Options{})
			sockets := platformSockets(t)
			socket := filepath.Join(sockets, "e28-offline.sock")
			f := platformConfigured(t, config(t), sockets, socket, func(c *Config) {
				c.CockpitServices = nil
				c.SorageCredentialPath = fx.CredPath
				c.SettingsEffective.DolgoraeEnabled = &enabled
				c.SettingsEffective.DolgoraeAutoStart = new(false)
			})
			reg := sorageDomainReg(fx.Root)
			e28SetTool(t, f, domain.ToolSorage, &reg)

			for idx, ingress := range []struct {
				name    string
				browser platformBrowser
			}{{"remote", f.remote}, {"local", f.local}} {
				b := ingress.browser
				platformRow(t, b.list(t, string(domain.ToolSorage), ""), domain.ToolSorage, domain.ToolCompatible)
				key := "a0000000-0000-4000-8000-00000000000" + string(rune('1'+idx))
				e28ExerciseSorageFlow(t, b, key)
				e28WaitSorageWatch(t, f, b)
			}

			settings := new(pb.SettingsSnapshot)
			f.desktop.rpc(t, rpc.SettingsServiceGetProcedure, &pb.SettingsServiceGetRequest{}, settings)
			want := pb.SettingsHealthCode_SETTINGS_HEALTH_CODE_DISABLED
			if enabled {
				want = pb.SettingsHealthCode_SETTINGS_HEALTH_CODE_OFFLINE
			}
			host := settings.GetEffectiveHost()
			if settings.GetHealth().GetCode() != want || host.GetDolgoraeEnabled() != enabled || host.GetDolgoraeAutoStart() {
				t.Fatalf("unexpected Settings after Sorage flow: %v", settings)
			}
			if _, err := os.Lstat(socket); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("Dolgorae socket appeared during Sorage flow: %v", err)
			}
		})
	}

	t.Run("live_disable_and_reenable_dolgorae", func(t *testing.T) {
		fx := handoffs.Start(t, handoffs.Options{})
		f := platformConfigured(t, config(t), platformSockets(t), "", func(c *Config) {
			c.CockpitServices = nil
			c.SorageCredentialPath = fx.CredPath
		})
		wsID := f.register(t, ".")
		reg := sorageDomainReg(fx.Root)
		e28SetTool(t, f, domain.ToolSorage, &reg)

		// Disable Dolgorae live via SettingsService.Update.
		initial := new(pb.SettingsSnapshot)
		f.desktop.rpc(t, rpc.SettingsServiceGetProcedure, &pb.SettingsServiceGetRequest{}, initial)
		disabled := false
		updated := new(pb.SettingsSnapshot)
		f.desktop.rpc(t, rpc.SettingsServiceUpdateProcedure, &pb.SettingsServiceUpdateRequest{
			ExpectedRevision: initial.GetRevision(),
			DolgoraeEnabled:  &disabled,
		}, updated)
		disabledSnap := e28WaitDolgoraeHealth(t, f, pb.SettingsHealthCode_SETTINGS_HEALTH_CODE_DISABLED)
		if disabledSnap.GetEffectiveHost().GetDolgoraeEnabled() {
			t.Fatalf("Dolgorae still enabled after live disable: %v", disabledSnap)
		}

		// Record Dolgorae stats baseline and run full Sorage Handoffs + Memos flow.
		beforeDolgorae := e28DolgoraeTotalCalls(f)
		e28ExerciseSorageFlow(t, f.remote, "b0000000-0000-4000-8000-000000000001")
		e28ExerciseSorageFlow(t, f.local, "b0000000-0000-4000-8000-000000000002")
		if afterDolgorae := e28DolgoraeTotalCalls(f); afterDolgorae != beforeDolgorae {
			t.Fatalf("Dolgorae received %d calls while disabled during Sorage flow", afterDolgorae-beforeDolgorae)
		}

		// Re-enable Dolgorae live and verify Dolgorae lifecycle restores cleanly while Sorage still works.
		// Respect the shared local+desktop 2/s mutation rate limiter after local Sorage mutations.
		if delay := time.Until(*f.desktop.mutationAfter); delay > 0 {
			time.Sleep(delay)
		}
		reenabled := true
		f.desktop.rpc(t, rpc.SettingsServiceUpdateProcedure, &pb.SettingsServiceUpdateRequest{
			ExpectedRevision: disabledSnap.GetRevision(),
			DolgoraeEnabled:  &reenabled,
		}, updated)
		*f.desktop.mutationAfter = time.Now().Add(600 * time.Millisecond)
		e28WaitDolgoraeHealth(t, f, pb.SettingsHealthCode_SETTINGS_HEALTH_CODE_READY)
		platformDolgoraeLifecycle(t, f, wsID)

		// Sorage continues working seamlessly after Dolgorae re-enable.
		platformRow(t, f.remote.list(t, string(domain.ToolSorage), ""), domain.ToolSorage, domain.ToolCompatible)
		e28ExerciseSorageFlow(t, f.remote, "b0000000-0000-4000-8000-000000000003")
	})

	t.Run("sorage_stopped_disabled_unregistered_incompatible", func(t *testing.T) {
		modes := []struct {
			name            string
			apply           func(t *testing.T, f *platformFixture, fx *handoffs.Fixture)
			wantHealth      domain.ToolHealth
			registrationOff bool
		}{
			{"stopped", func(t *testing.T, f *platformFixture, fx *handoffs.Fixture) {
				reg := sorageDomainReg(fx.Root)
				e28SetTool(t, f, domain.ToolSorage, &reg)
				if err := fx.Stop(); err != nil {
					t.Fatal(err)
				}
			}, domain.ToolUnavailable, false},
			{"disabled", func(t *testing.T, f *platformFixture, fx *handoffs.Fixture) {
				e28SetTool(t, f, domain.ToolSorage, e24Disabled(sorageDomainReg(fx.Root)))
			}, domain.ToolUnavailable, true},
			{"unregistered", func(t *testing.T, f *platformFixture, fx *handoffs.Fixture) {
				reg := sorageDomainReg(fx.Root)
				e28SetTool(t, f, domain.ToolSorage, &reg)
				platformRow(t, f.desktop.list(t, string(domain.ToolSorage), ""), domain.ToolSorage, domain.ToolCompatible)
				e28SetTool(t, f, domain.ToolSorage, nil)
			}, domain.ToolUnregistered, false},
			{"incompatible", func(t *testing.T, f *platformFixture, fx *handoffs.Fixture) {
				bad := sorageDomainReg(fx.Root)
				bad.Pin.Value = "sha256:" + strings.Repeat("0", 64)
				e28SetTool(t, f, domain.ToolSorage, &bad)
			}, domain.ToolIncompatible, false},
		}

		for _, mode := range modes {
			t.Run(mode.name, func(t *testing.T) {
				fx := handoffs.Start(t, handoffs.Options{})
				sockets := platformSockets(t)
				profile := filepath.Join(sockets, "h")
				platformMkdir(t, profile)
				producer, libReg, err := fixturerenderer.StartProducer(profile, false)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = producer.Close() })
				f := platformConfigured(t, config(t), sockets, "", func(c *Config) {
					c.LibraryPort = -1
					c.SorageCredentialPath = fx.CredPath
					c.SettingsEffective.Tools = map[domain.ToolID]domain.ToolRegistration{domain.ToolHaeryong: libReg.Tool}
					c.CockpitServices = map[domain.ToolID]CockpitService{domain.ToolHaeryong: platformLibraryBinding(libReg)}
				})
				producer.Wire(f.host.LibraryOrigin(), "", [2]string{renderer, ""}, [2]string{alternateRenderer, ""})
				wsID := f.register(t, ".")

				mode.apply(t, f, fx)
				row := platformRow(t, f.desktop.list(t, string(domain.ToolSorage), ""), domain.ToolSorage, mode.wantHealth)
				if mode.registrationOff && row.GetRegistration().GetEnabled() {
					t.Fatalf("disabled Sorage kept enabled registration: %v", row)
				}

				platformDolgoraeLifecycle(t, f, wsID)
				body := f.desktop.request(t, api.LibraryPrefix+"ReadBootstrap", router.ReaderRequest{
					Workspace: wsID, Document: fixturerenderer.DocumentID, Version: fixturerenderer.VersionID, Page: "index.html",
				}, http.StatusOK, nil)
				if bootstrap := podwayJSON[router.ReaderBootstrap](t, body); bootstrap.Page != "index.html" || bootstrap.State != "ready" {
					t.Fatalf("Library ReadBootstrap: %s", body)
				}
				workspaces := new(pb.ListWorkspacesResponse)
				f.local.rpc(t, rpc.WorkspaceServiceListProcedure, &pb.WorkspaceServiceListRequest{}, workspaces)
				if !slices.ContainsFunc(workspaces.GetWorkspaces(), func(w *pb.WorkspaceDetails) bool { return w.GetWorkspaceId() == wsID }) {
					t.Fatalf("Workspace %q missing from List", wsID)
				}
				wildcard := f.local.watch(t, wsID, "", 10*time.Second)
				if wildcard.id == "" {
					t.Fatal("wildcard Watch did not subscribe")
				}
				wildcard.close()
				platformRow(t, f.local.list(t, string(domain.ToolSorage), ""), domain.ToolSorage, mode.wantHealth)
			})
		}
	})
}

// TestCockpitE28R225 is the assembled E28 R2-25 isolation qualification:
// removing, disabling, stopping, or hiding Sorage leaves Haepari (and Dolgorae/Workspaces)
// unaffected with zero Sorage calls during Haepari reads; removing, disabling, stopping, or
// hiding Haepari leaves Sorage Handoffs & Memos reads, mutations, downloads, and Watch
// unaffected with zero Haepari calls during Sorage work.
func TestCockpitE28R225(t *testing.T) {
	sorageFx := handoffs.Start(t, handoffs.Options{})
	haepariFx := resources.Start(t, resources.Options{})
	haepariFx.Set(resources.DefaultState(t))
	haepariReg := haepariFx.Registration(resources.DefaultInstallation)
	sorageReg := sorageDomainReg(sorageFx.Root)

	f := platformConfigured(t, config(t), platformSockets(t), "", func(c *Config) {
		c.CockpitServices = nil
		c.SorageCredentialPath = sorageFx.CredPath
	})
	wsID := f.register(t, ".")
	e28SetTool(t, f, domain.ToolSorage, &sorageReg)
	e28SetTool(t, f, domain.ToolHaepari, &haepariReg)

	checkBothCompatible := func(t *testing.T) {
		t.Helper()
		platformRow(t, f.remote.list(t, string(domain.ToolSorage), ""), domain.ToolSorage, domain.ToolCompatible)
		platformRow(t, f.remote.list(t, string(domain.ToolHaepari), ""), domain.ToolHaepari, domain.ToolCompatible)
	}
	checkBothCompatible(t)

	haepariTotalCalls := func() int {
		return len(haepariFx.Calls())
	}

	sorageProjection := func(t *testing.T) map[string]any {
		t.Helper()
		raw := f.remote.invokeNoPace(t, router.Request{
			Tool:      domain.ToolSorage,
			Operation: "memo.list",
			Arguments: router.Arguments{Query: map[string]string{"projectId": e28AlphaProjectID, "state": "open"}},
		}, http.StatusOK)
		sorageClean(t, raw)
		var doc map[string]any
		if err := json.Unmarshal(raw, &doc); err != nil {
			t.Fatal(err)
		}
		delete(doc, "observed_at")
		return doc
	}

	haepariProjection := func(t *testing.T) map[string]any {
		t.Helper()
		body, raw := reviewsInvoke(t, f.remote, router.Request{
			Tool:      domain.ToolHaepari,
			Operation: "resources.list",
			Arguments: router.Arguments{},
		}, http.StatusOK)
		haepariClean(t, raw, haepariForbidden())
		delete(body, "observed_at")
		return body
	}

	baseSorage := sorageProjection(t)
	baseHaepari := haepariProjection(t)

	type mode struct {
		name    string
		target  domain.ToolID
		apply   func(t *testing.T)
		restore func(t *testing.T)
		invoke  int
	}

	modes := []mode{
		{
			name:   "sorage_stopped",
			target: domain.ToolSorage,
			apply: func(t *testing.T) {
				if err := sorageFx.Stop(); err != nil {
					t.Fatal(err)
				}
			},
			restore: func(t *testing.T) {
				if err := sorageFx.Restart(); err != nil {
					t.Fatal(err)
				}
				f.host.InvalidateCockpitRegistration(domain.ToolSorage)
			},
			invoke: http.StatusBadGateway,
		},
		{
			name:   "sorage_disabled",
			target: domain.ToolSorage,
			apply: func(t *testing.T) {
				e28SetTool(t, f, domain.ToolSorage, e24Disabled(sorageReg))
			},
			restore: func(t *testing.T) {
				r := sorageReg.Clone()
				e28SetTool(t, f, domain.ToolSorage, &r)
			},
			invoke: http.StatusForbidden,
		},
		{
			name:   "sorage_removed",
			target: domain.ToolSorage,
			apply: func(t *testing.T) {
				e28SetTool(t, f, domain.ToolSorage, nil)
			},
			restore: func(t *testing.T) {
				r := sorageReg.Clone()
				e28SetTool(t, f, domain.ToolSorage, &r)
			},
			invoke: http.StatusForbidden,
		},
		{
			name:   "sorage_remote_off",
			target: domain.ToolSorage,
			apply: func(t *testing.T) {
				r := sorageReg.Clone()
				r.Remote = false
				e28SetTool(t, f, domain.ToolSorage, &r)
			},
			restore: func(t *testing.T) {
				r := sorageReg.Clone()
				e28SetTool(t, f, domain.ToolSorage, &r)
			},
			invoke: http.StatusForbidden,
		},
		{
			name:   "haepari_stopped",
			target: domain.ToolHaepari,
			apply: func(t *testing.T) {
				if err := haepariFx.Stop(); err != nil {
					t.Fatal(err)
				}
			},
			restore: func(t *testing.T) {
				if err := haepariFx.Serve(); err != nil {
					t.Fatal(err)
				}
				f.host.InvalidateCockpitRegistration(domain.ToolHaepari)
			},
			invoke: http.StatusBadGateway,
		},
		{
			name:   "haepari_disabled",
			target: domain.ToolHaepari,
			apply: func(t *testing.T) {
				e28SetTool(t, f, domain.ToolHaepari, e24Disabled(haepariReg))
			},
			restore: func(t *testing.T) {
				r := haepariReg.Clone()
				e28SetTool(t, f, domain.ToolHaepari, &r)
			},
			invoke: http.StatusForbidden,
		},
		{
			name:   "haepari_removed",
			target: domain.ToolHaepari,
			apply: func(t *testing.T) {
				e28SetTool(t, f, domain.ToolHaepari, nil)
			},
			restore: func(t *testing.T) {
				r := haepariReg.Clone()
				e28SetTool(t, f, domain.ToolHaepari, &r)
			},
			invoke: http.StatusForbidden,
		},
		{
			name:   "haepari_remote_off",
			target: domain.ToolHaepari,
			apply: func(t *testing.T) {
				r := haepariReg.Clone()
				r.Remote = false
				e28SetTool(t, f, domain.ToolHaepari, &r)
			},
			restore: func(t *testing.T) {
				r := haepariReg.Clone()
				e28SetTool(t, f, domain.ToolHaepari, &r)
			},
			invoke: http.StatusForbidden,
		},
	}

	for _, m := range modes {
		t.Run(m.name, func(t *testing.T) {
			m.apply(t)
			defer func() {
				m.restore(t)
				checkBothCompatible(t)
			}()

			if m.target == domain.ToolSorage {
				// Sorage fails as expected on remote.
				f.remote.invokeNoPace(t, router.Request{
					Tool:      domain.ToolSorage,
					Operation: "memo.list",
					Arguments: router.Arguments{Query: map[string]string{"projectId": e28AlphaProjectID}},
				}, m.invoke)
				f.remote.request(t, platformWatch, map[string]any{"tool": "sorage", "focus": "focused"}, http.StatusServiceUnavailable, nil)

				// Haepari projection & Watch stay unchanged, and zero Sorage calls occur.
				sorageFx.ResetCalls()
				if got := haepariProjection(t); !reflect.DeepEqual(got, baseHaepari) {
					t.Fatalf("Haepari projection changed under %s:\ngot  %v\nwant %v", m.name, got, baseHaepari)
				}
				feed := haepariWatch(t, f.remote, map[string]any{"tool": "haepari"})
				feed.until(t, "Haepari current", haepariChanges("current"))
				feed.close()
				if len(sorageFx.Calls()) != 0 {
					t.Fatalf("unexpected Sorage calls during Haepari reads under %s: %v", m.name, sorageFx.Calls())
				}
				// Workspaces remain intact.
				ws := new(pb.ListWorkspacesResponse)
				f.remote.rpc(t, rpc.WorkspaceServiceListProcedure, &pb.WorkspaceServiceListRequest{}, ws)
				if !slices.ContainsFunc(ws.GetWorkspaces(), func(w *pb.WorkspaceDetails) bool { return w.GetWorkspaceId() == wsID }) {
					t.Fatalf("Workspace %q missing under %s", wsID, m.name)
				}
			} else {
				// Haepari fails as expected on remote.
				reviewsInvoke(t, f.remote, router.Request{
					Tool:      domain.ToolHaepari,
					Operation: "resources.list",
					Arguments: router.Arguments{},
				}, m.invoke)
				f.remote.request(t, platformWatch, map[string]any{"tool": "haepari", "focus": "focused"}, http.StatusServiceUnavailable, nil)

				// Sorage projection, handoff reads, Memo mutations, handoff download, and Watch
				// stay unaffected with zero Haepari calls.
				beforeHaepari := haepariTotalCalls()
				if got := sorageProjection(t); !reflect.DeepEqual(got, baseSorage) {
					t.Fatalf("Sorage projection changed under %s:\ngot  %v\nwant %v", m.name, got, baseSorage)
				}
				hRaw := f.remote.invokeNoPace(t, router.Request{
					Tool:      domain.ToolSorage,
					Operation: "handoff.list",
					Arguments: router.Arguments{Query: map[string]string{"limit": "10"}},
				}, http.StatusOK)
				sorageClean(t, hRaw)

				// Exercise a Sorage Memo add + done mutation (keeping open-list parity for
				// subsequent modes) and an explicit Handoff artifact download during Haepari loss.
				modeIdx := slices.IndexFunc(modes, func(item mode) bool { return item.name == m.name })
				addKey := "66666666-6666-4666-8666-00000000000" + string(rune('1'+modeIdx))
				doneKey := "77777777-7777-4777-8777-00000000000" + string(rune('1'+modeIdx))
				addRaw := f.remote.invoke(t, router.Request{
					Tool:      domain.ToolSorage,
					Operation: "memo.add",
					Key:       addKey,
					Arguments: router.Arguments{Body: json.RawMessage(`{"projectId":"` + e28AlphaProjectID + `","title":"R2-25 Memo ` + m.name + `","body":"Isolated from Haepari."}`)},
				}, http.StatusOK)
				sorageClean(t, addRaw)
				var addDoc struct {
					Data struct {
						Memo struct {
							ID         string `json:"id"`
							RowVersion int    `json:"rowVersion"`
						} `json:"memo"`
					} `json:"data"`
				}
				if err := json.Unmarshal(addRaw, &addDoc); err != nil || addDoc.Data.Memo.ID == "" {
					t.Fatalf("memo.add under %s invalid response: %s (err=%v)", m.name, addRaw, err)
				}
				doneRaw := f.remote.invoke(t, router.Request{
					Tool:      domain.ToolSorage,
					Operation: "memo.done",
					Key:       doneKey,
					Arguments: router.Arguments{
						Params: map[string]string{"id": addDoc.Data.Memo.ID},
						Body:   json.RawMessage(`{"expectedRowVersion":1}`),
					},
				}, http.StatusOK)
				sorageClean(t, doneRaw)

				dlResp, dlBody := f.remote.downloadResp(t, router.Request{
					Tool:      domain.ToolSorage,
					Operation: "handoff.content",
					Arguments: router.Arguments{Params: map[string]string{"id": "h-001"}},
				}, http.StatusOK)
				if !strings.Contains(string(dlBody), "Handoff 1 Artifact") || !strings.HasPrefix(dlResp.Header.Get("Content-Disposition"), "attachment;") {
					t.Fatalf("handoff.content download under %s mismatch: cd=%q body=%q", m.name, dlResp.Header.Get("Content-Disposition"), dlBody)
				}

				e28WaitSorageWatch(t, f, f.remote)
				if got := haepariTotalCalls(); got != beforeHaepari {
					t.Fatalf("Haepari received %d calls during Sorage work under %s", got-beforeHaepari, m.name)
				}
			}
		})
	}
}
