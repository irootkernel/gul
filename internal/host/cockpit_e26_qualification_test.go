package host

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/encoding/protojson"

	pb "github.com/rootkernel/gul/api/generated/go/gul/v2"
	rpc "github.com/rootkernel/gul/api/generated/go/gul/v2/gulv2connect"
	"github.com/rootkernel/gul/internal/cockpit/clirunner"
	"github.com/rootkernel/gul/internal/cockpit/fanin"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/delivery/api"
	"github.com/rootkernel/gul/internal/domain"
	"github.com/rootkernel/gul/internal/testutil"
	fixturerenderer "github.com/rootkernel/gul/test/acceptance/library/fixture-renderer"
	"github.com/rootkernel/gul/test/acceptance/resources"
	"github.com/rootkernel/gul/test/acceptance/reviews"
)

// e26Host is one host with Workspace A attached, the Haepari fixture in
// T3's scenario state and the T2 Mulgae fixture built. Saving the
// registrations is the caller's: some modes start from a never-verified
// Mulgae path.
type e26Host struct {
	f       *platformFixture
	fx      *resources.Fixture
	id      string // Workspace A
	binary  string // Mulgae fixture executable
	config  reviews.Config
	haepari domain.ToolRegistration
	mulgae  domain.ToolRegistration
}

func newE26Host(t *testing.T, f *platformFixture) *e26Host {
	t.Helper()
	root := filepath.Join(f.root, "Workspace")
	other := filepath.Join(root, "Other")
	unattached := filepath.Join(f.root, "unattached")
	platformMkdir(t, unattached)
	platformFixtureGit(t, unattached, f.root, "init", "-q")
	for _, repo := range []string{root, other, unattached} {
		platformFixtureGit(t, repo, f.root, "commit", "-q", "--allow-empty", "-m", "fixture")
	}
	project, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	e := &e26Host{f: f, id: f.register(t, ".")}
	e.fx = resources.Start(t, resources.Options{})
	e.fx.Set(resources.ScenarioState(resources.DefaultState(t),
		resources.ScenarioRefs{A: discoverRepo(t, root), B: discoverRepo(t, other), C: discoverRepo(t, unattached)}, reviews.LockWaitingHolder()))
	e.haepari = e.fx.Registration(resources.DefaultInstallation)
	e.binary = reviews.Build(t, platformSockets(t))
	e.config = reviews.Config{Handshake: reviews.Handshake(), Projects: map[string]reviews.Project{project: reviews.Scenario(project)}}
	reviews.Write(t, e.binary, e.config)
	// Every declared variable has an explicit value; HAEPARI_HOME names the
	// isolated fixture root, never a system installation.
	e.mulgae = reviews.Registration(e.binary, map[string]string{"HAEPARI_HOME": e.fx.Root})
	e.mulgae.WorkspaceIDs = []string{e.id}
	return e
}

// set writes a registration (nil removes it) and invalidates the tool the
// way Settings.ToolChanged does, so a live Watch refreshes at once.
func (e *e26Host) set(t *testing.T, id domain.ToolID, reg *domain.ToolRegistration) {
	t.Helper()
	e24SetTool(t, e.f, id, reg)
	e.f.host.InvalidateCockpitRegistration(id)
}

// haepariReads counts the Haepari list and inspect requests the fixture saw.
func (e *e26Host) haepariReads() int {
	n := 0
	for _, op := range []string{"resources.list", "jobs.list", "locks.list", "resource.inspect", "inspect"} {
		n += e.fx.RequestCount(op)
	}
	return n
}

func (e *e26Host) reads(t *testing.T, tool domain.ToolID) int {
	t.Helper()
	if tool == domain.ToolHaepari {
		return e.haepariReads()
	}
	return len(reviews.Reads(t, e.binary))
}

func (e *e26Host) request(tool domain.ToolID) router.Request {
	if tool == domain.ToolHaepari {
		return router.Request{Tool: domain.ToolHaepari, Operation: "resources.list", Arguments: router.Arguments{}}
	}
	return router.Request{Tool: domain.ToolMulgae, Operation: "runs list", Workspace: e.id, CLI: &clirunner.ReadParams{Limit: 20}}
}

func (e *e26Host) watchInput(tool domain.ToolID) map[string]any {
	if tool == domain.ToolHaepari {
		return map[string]any{"tool": "haepari", "focus": "focused"}
	}
	return map[string]any{"tool": "mulgae", "workspace": e.id, "focus": "focused"}
}

// current matches the tool's first data source in the current state.
func e26Current(tool domain.ToolID) func(fanin.Frame) bool {
	return func(frame fanin.Frame) bool {
		if tool == domain.ToolHaepari {
			return haepariChanges("current")(frame)
		}
		return frame.Tool == domain.ToolMulgae && frame.Source == "mulgae.runs" && frame.Type == "snapshot" && frame.State == "current"
	}
}

// e26Lost matches the tool's live-loss frame.
func e26Lost(tool domain.ToolID, state string) func(fanin.Frame) bool {
	return func(frame fanin.Frame) bool {
		source := "mulgae.runs"
		if tool == domain.ToolHaepari {
			source = fanin.HaepariChangesDataKey
		}
		return frame.Tool == tool && frame.Source == source && frame.Type == "snapshot" && frame.State == state && frame.Data == nil &&
			frame.Cursor == "" && frame.Error != nil && frame.Error.Code == fanin.BindingLost && string(frame.Error.Class) == state
	}
}

func e26Forbidden(local bool) []string {
	return append(reviewsForbid(local), haepariForbidden()...)
}

// e26Row returns the tool's row in a listing, or nil.
func e26Row(list *pb.ListToolsResponse, id domain.ToolID) *pb.ToolRow {
	for _, row := range list.Tools {
		if row.ToolId == string(id) {
			return row
		}
	}
	return nil
}

func e26Other(tool domain.ToolID) domain.ToolID {
	if tool == domain.ToolHaepari {
		return domain.ToolMulgae
	}
	return domain.ToolHaepari
}

// e26Projection is a remote read's data and page: the whole result but its
// observed_at.
func e26Projection(t *testing.T, e *e26Host, tool domain.ToolID) map[string]any {
	t.Helper()
	body, raw := reviewsInvoke(t, e.f.remote, e.request(tool), http.StatusOK)
	haepariClean(t, raw, e26Forbidden(false))
	if body["observed_at"] == nil || body["data"] == nil {
		t.Fatalf("%s projection: %s", tool, raw)
	}
	delete(body, "observed_at")
	return body
}

// e26Status posts an Invoke on the remote ingress and checks its status
// and the absence of every fixture canary.
func e26Status(t *testing.T, e *e26Host, b platformBrowser, tool domain.ToolID, status int) {
	t.Helper()
	_, raw := reviewsInvoke(t, b, e.request(tool), status)
	haepariClean(t, raw, e26Forbidden(false))
}

// e26EventsStream opens the shell Events stream (EventsService.Watch) with
// Connect streaming framing and reads its first heartbeat.
func e26EventsStream(t *testing.T, b platformBrowser) func() {
	t.Helper()
	message, err := protojson.Marshal(&pb.WatchRequest{})
	if err != nil {
		t.Fatal(err)
	}
	var prefix [5]byte
	binary.BigEndian.PutUint32(prefix[1:], uint32(len(message)))
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.base+rpc.EventsServiceWatchProcedure,
		bytes.NewReader(append(prefix[:], message...)))
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	req.Host = strings.TrimPrefix(b.origin, "https://")
	req.Header.Set("Origin", b.origin)
	req.Header.Set("Content-Type", "application/connect+json")
	req.Header.Set("Connect-Protocol-Version", "1")
	req.Header.Set(api.BrowserHeader, "1")
	browserFetchMetadata(req.Header)
	req.Header.Set(api.CSRFHeader, b.session.CSRF)
	req.AddCookie(&http.Cookie{Name: api.SessionCookie, Value: b.session.Token})
	if b.desktop != "" {
		req.Header.Set(api.DesktopHeader, b.desktop)
	}
	client := *b.client
	client.Timeout = 0
	resp, err := client.Do(req)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	closer := func() { cancel(); _ = resp.Body.Close() }
	t.Cleanup(closer)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("Events stream: HTTP %d", resp.StatusCode)
	}
	// An end-stream envelope (flag 2) first would be a refusal.
	var envelope [5]byte
	if _, err := io.ReadFull(resp.Body, envelope[:]); err != nil {
		t.Fatal(err)
	}
	body := make([]byte, binary.BigEndian.Uint32(envelope[1:]))
	if _, err := io.ReadFull(resp.Body, body); err != nil || envelope[0]&2 != 0 {
		t.Fatalf("Events stream first envelope %x: %s %v", envelope[0], body, err)
	}
	return closer
}

// e26Admitted opens a Watch, retrying while the stream budget refuses it:
// a closed stream releases its slot only when its handler returns.
func e26Admitted(t *testing.T, b platformBrowser, input map[string]any) *platformStream {
	t.Helper()
	streamClient := *b.client
	streamClient.Timeout = 0
	b.client = &streamClient
	deadline := time.Now().Add(5 * time.Second)
	for {
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		resp, err := b.post(ctx, t, platformWatch, input, nil)
		if err != nil {
			cancel()
			t.Fatal(err)
		}
		if resp.StatusCode == http.StatusOK {
			stream := &platformStream{ctx: ctx, decode: json.NewDecoder(resp.Body), close: func() { cancel(); _ = resp.Body.Close() }}
			t.Cleanup(stream.close)
			ready := stream.next(t)
			if ready.Type != "ready" || ready.Subscription == "" {
				t.Fatalf("Watch did not subscribe: %+v", ready)
			}
			stream.id = ready.Subscription
			return stream
		}
		status := resp.StatusCode
		_ = resp.Body.Close()
		cancel()
		if status != http.StatusTooManyRequests || time.Now().After(deadline) {
			t.Fatalf("Watch open: HTTP %d", status)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// TestCockpitE26D50 is the assembled D50 qualification (I5 §5.4(2)):
// Resources and Reviews work without Dolgorae, and Dolgorae, Library and
// Workspaces work with both tools stopped, disabled, unregistered or
// incompatible.
func TestDeployInt_CockpitE26D50(t *testing.T) {
	testutil.RequireDeploy(t)
	for _, enabled := range []bool{false, true} {
		t.Run(podwayDolgoraeMode(enabled), func(t *testing.T) {
			// The fixture has no Dolgorae executable, so the host cannot start
			// a serve child; the socket staying absent shows none appeared.
			f := podwayHostWithoutDolgorae(t, config(t), enabled)
			e := newE26Host(t, f)
			e.set(t, domain.ToolHaepari, &e.haepari)
			e.set(t, domain.ToolMulgae, &e.mulgae)
			for _, ingress := range []struct {
				name    string
				browser platformBrowser
				local   bool
			}{{"remote", f.remote, false}, {"local", f.local, true}} {
				b := ingress.browser
				platformRow(t, b.list(t, "haepari", ""), domain.ToolHaepari, domain.ToolCompatible)
				platformRow(t, b.list(t, "mulgae", e.id), domain.ToolMulgae, domain.ToolCompatible)
				for _, op := range []string{"resources.list", "jobs.list", "locks.list"} {
					haepariRead(t, b, op, router.Arguments{})
				}
				feed := haepariWatch(t, b, map[string]any{"tool": "haepari"})
				feed.until(t, "Haepari current", haepariChanges("current"))
				feed.close()
				for _, request := range []router.Request{e.request(domain.ToolMulgae),
					{Tool: domain.ToolMulgae, Operation: "status", Workspace: e.id, CLI: &clirunner.ReadParams{RunID: reviews.RunA}}} {
					_, raw := reviewsInvoke(t, b, request, http.StatusOK)
					haepariClean(t, raw, reviewsForbid(ingress.local))
				}
				stream := b.openCockpitWatch(t, e.watchInput(domain.ToolMulgae), 30*time.Second)
				stream.forbid = reviewsForbid(ingress.local)
				stream.until(t, e26Current(domain.ToolMulgae))
				stream.close()
				b.request(t, workspaceRefsPath, struct{}{}, http.StatusOK, nil)
			}
			settings := new(pb.SettingsSnapshot)
			f.desktop.rpc(t, rpc.SettingsServiceGetProcedure, &pb.SettingsServiceGetRequest{}, settings)
			want := pb.SettingsHealthCode_SETTINGS_HEALTH_CODE_DISABLED
			if enabled {
				want = pb.SettingsHealthCode_SETTINGS_HEALTH_CODE_OFFLINE
			}
			host := settings.GetEffectiveHost()
			if settings.GetHealth().GetCode() != want || host.GetDolgoraeEnabled() != enabled || host.GetDolgoraeAutoStart() {
				t.Fatalf("Settings after the Resources and Reviews reads: %v", settings)
			}
			if _, err := os.Lstat(host.GetDolgoraeSocket()); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("Dolgorae socket appeared: %v", err)
			}
		})
	}

	t.Run("tools_stopped", func(t *testing.T) {
		modes := []struct {
			name             string
			apply            func(t *testing.T, e *e26Host)
			haepari, mulgae  domain.ToolHealth
			registrationsOff bool
		}{
			{"stopped_absent", func(t *testing.T, e *e26Host) {
				e.set(t, domain.ToolHaepari, &e.haepari)
				// Saved from the start with a path that was never verified.
				missing := e.mulgae.Clone()
				missing.Locator.Path = filepath.Join(filepath.Dir(e.binary), "mulgae-missing")
				e.set(t, domain.ToolMulgae, &missing)
				if err := e.fx.Stop(); err != nil {
					t.Fatal(err)
				}
			}, domain.ToolUnavailable, domain.ToolAbsent, false},
			{"disabled", func(t *testing.T, e *e26Host) {
				e.set(t, domain.ToolHaepari, e24Disabled(e.haepari))
				e.set(t, domain.ToolMulgae, e24Disabled(e.mulgae))
			}, domain.ToolUnavailable, domain.ToolUnavailable, true},
			{"unregistered", func(t *testing.T, e *e26Host) {
				e.set(t, domain.ToolHaepari, &e.haepari)
				e.set(t, domain.ToolMulgae, &e.mulgae)
				platformRow(t, e.f.desktop.list(t, "mulgae", e.id), domain.ToolMulgae, domain.ToolCompatible)
				e.set(t, domain.ToolHaepari, nil)
				e.set(t, domain.ToolMulgae, nil)
			}, domain.ToolUnregistered, domain.ToolUnregistered, false},
			{"incompatible", func(t *testing.T, e *e26Host) {
				mismatch := e.fx.Registration("e26-other-installation")
				e.set(t, domain.ToolHaepari, &mismatch)
				legacy := reviews.Handshake()
				legacy.ReadSchemas = nil
				e.config.Handshake = legacy
				reviews.Write(t, e.binary, e.config)
				e.set(t, domain.ToolMulgae, &e.mulgae)
			}, domain.ToolUnavailable, domain.ToolIncompatible, false},
		}
		for _, mode := range modes {
			t.Run(mode.name, func(t *testing.T) {
				f := podwayD50LibraryHost(t)
				e := newE26Host(t, f)
				mode.apply(t, e)
				haepari := platformRow(t, f.desktop.list(t, "haepari", ""), domain.ToolHaepari, mode.haepari)
				mulgae := platformRow(t, f.desktop.list(t, "mulgae", e.id), domain.ToolMulgae, mode.mulgae)
				if mode.registrationsOff && (haepari.GetRegistration().GetEnabled() || mulgae.GetRegistration().GetEnabled()) {
					t.Fatalf("desktop rows keep enabled registrations: %v %v", haepari, mulgae)
				}

				platformDolgoraeLifecycle(t, f, e.id)
				body := f.desktop.request(t, api.LibraryPrefix+"ReadBootstrap", router.ReaderRequest{
					Workspace: e.id, Document: fixturerenderer.DocumentID, Version: fixturerenderer.VersionID, Page: "index.html",
				}, http.StatusOK, nil)
				if bootstrap := podwayJSON[router.ReaderBootstrap](t, body); bootstrap.Page != "index.html" || bootstrap.State != "ready" {
					t.Fatalf("Library ReadBootstrap: %s", body)
				}
				workspaces := new(pb.ListWorkspacesResponse)
				f.local.rpc(t, rpc.WorkspaceServiceListProcedure, &pb.WorkspaceServiceListRequest{}, workspaces)
				if !slices.ContainsFunc(workspaces.GetWorkspaces(), func(row *pb.WorkspaceDetails) bool { return row.GetWorkspaceId() == e.id }) {
					t.Fatalf("Workspace %q missing from List", e.id)
				}
				if _, err := f.host.cockpitTools.workspaces.Revalidate(t.Context(), f.subject, e.id); err != nil {
					t.Fatalf("Workspace revalidation: %v", err)
				}
				wildcard := f.local.watch(t, e.id, "", 10*time.Second)
				if wildcard.id == "" {
					t.Fatal("wildcard Watch did not subscribe")
				}
				wildcard.close()
				// The listed health is unchanged by the Dolgorae and Library work.
				platformRow(t, f.local.list(t, "haepari", ""), domain.ToolHaepari, mode.haepari)
				platformRow(t, f.local.list(t, "mulgae", e.id), domain.ToolMulgae, mode.mulgae)
			})
		}
	})
}

// TestDeployInt_CockpitE26R225 is the assembled R2-25 qualification (I5 §5.4(1)):
// removing or disabling Haepari or Mulgae in any mode leaves the other
// tool's remote reads and Watch unchanged.
func TestDeployInt_CockpitE26R225(t *testing.T) {
	testutil.RequireDeploy(t)
	f := newPlatform(t)
	e := newE26Host(t, f)
	// Workspace B lets out_of_scope save a scope that excludes A (TE-R2-N1).
	b := f.register(t, "Other")
	e.set(t, domain.ToolHaepari, &e.haepari)
	e.set(t, domain.ToolMulgae, &e.mulgae)
	compatible := func(t *testing.T) {
		t.Helper()
		platformRow(t, f.remote.list(t, "haepari", ""), domain.ToolHaepari, domain.ToolCompatible)
		platformRow(t, f.remote.list(t, "mulgae", e.id), domain.ToolMulgae, domain.ToolCompatible)
	}
	compatible(t)
	baseline := map[domain.ToolID]map[string]any{
		domain.ToolHaepari: e26Projection(t, e, domain.ToolHaepari),
		domain.ToolMulgae:  e26Projection(t, e, domain.ToolMulgae),
	}
	// The baseline reads reached both producers, so the counters the
	// measurement window compares are live.
	if e.reads(t, domain.ToolHaepari) == 0 || e.reads(t, domain.ToolMulgae) == 0 {
		t.Fatal("baseline reads did not reach the producers")
	}
	rename := e.binary + ".removed"

	type mode struct {
		name    string
		tool    domain.ToolID
		apply   func(t *testing.T)
		restore func(t *testing.T)
		listing func(t *testing.T)
		invoke  int
		remote  bool   // remote_off and out_of_scope: the removal is per remote viewer or Workspace
		loss    string // the wildcard live-loss state, when the mode is a live loss
	}
	reg := func(tool domain.ToolID) domain.ToolRegistration {
		if tool == domain.ToolHaepari {
			return e.haepari.Clone()
		}
		return e.mulgae.Clone()
	}
	restore := func(tool domain.ToolID) func(t *testing.T) {
		return func(t *testing.T) {
			saved := reg(tool)
			e.set(t, tool, &saved)
		}
	}
	change := func(tool domain.ToolID, edit func(*domain.ToolRegistration)) func(t *testing.T) {
		return func(t *testing.T) {
			changed := reg(tool)
			edit(&changed)
			e.set(t, tool, &changed)
		}
	}
	scoped := func(tool domain.ToolID) string {
		if tool == domain.ToolMulgae {
			return e.id
		}
		return ""
	}
	row := func(tool domain.ToolID, local, remote domain.ToolHealth, enabled bool) func(t *testing.T) {
		return func(t *testing.T) {
			t.Helper()
			name := string(tool)
			platformRow(t, f.local.list(t, name, scoped(tool)), tool, local)
			if remote == "" {
				if r := e26Row(f.remote.list(t, name, scoped(tool)), tool); r != nil {
					t.Fatalf("remote listing kept %s: %v", tool, r)
				}
			} else {
				platformRow(t, f.remote.list(t, name, scoped(tool)), tool, remote)
			}
			if desktop := platformRow(t, f.desktop.list(t, name, scoped(tool)), tool, local); desktop.GetRegistration().GetEnabled() != enabled {
				t.Fatalf("desktop %s registration enabled=%v", tool, desktop.GetRegistration().GetEnabled())
			}
		}
	}
	modes := []mode{
		{"haepari_stopped", domain.ToolHaepari, func(t *testing.T) {
			if err := e.fx.Stop(); err != nil {
				t.Fatal(err)
			}
		}, func(t *testing.T) {
			if err := e.fx.Serve(); err != nil {
				t.Fatal(err)
			}
		}, row(domain.ToolHaepari, domain.ToolUnavailable, domain.ToolUnavailable, true), http.StatusBadGateway, false, "unavailable"},
		{"haepari_disabled", domain.ToolHaepari, change(domain.ToolHaepari, func(r *domain.ToolRegistration) { r.Enabled = false }),
			restore(domain.ToolHaepari), row(domain.ToolHaepari, domain.ToolUnavailable, domain.ToolUnavailable, false),
			http.StatusForbidden, false, "unavailable"},
		{"haepari_removed", domain.ToolHaepari, func(t *testing.T) { e.set(t, domain.ToolHaepari, nil) }, restore(domain.ToolHaepari),
			func(t *testing.T) {
				platformRow(t, f.local.list(t, "haepari", ""), domain.ToolHaepari, domain.ToolUnregistered)
				if r := e26Row(f.remote.list(t, "haepari", ""), domain.ToolHaepari); r != nil {
					t.Fatalf("remote listing kept Haepari: %v", r)
				}
			}, http.StatusForbidden, false, "unavailable"},
		{"haepari_remote_off", domain.ToolHaepari, change(domain.ToolHaepari, func(r *domain.ToolRegistration) { r.Remote = false }),
			restore(domain.ToolHaepari), row(domain.ToolHaepari, domain.ToolCompatible, "", true), http.StatusForbidden, true, "unavailable"},
		{"mulgae_absent", domain.ToolMulgae, change(domain.ToolMulgae, func(r *domain.ToolRegistration) {
			r.Locator.Path = filepath.Join(filepath.Dir(e.binary), "mulgae-missing")
		}), restore(domain.ToolMulgae), row(domain.ToolMulgae, domain.ToolAbsent, domain.ToolAbsent, true),
			http.StatusBadGateway, false, "unavailable"},
		{"mulgae_binary_removed", domain.ToolMulgae, func(t *testing.T) {
			if err := os.Rename(e.binary, rename); err != nil {
				t.Fatal(err)
			}
		}, func(t *testing.T) {
			if err := os.Rename(rename, e.binary); err != nil {
				t.Fatal(err)
			}
			restore(domain.ToolMulgae)(t)
		}, row(domain.ToolMulgae, domain.ToolUnavailable, domain.ToolUnavailable, true), http.StatusBadGateway, false, ""},
		{"mulgae_disabled", domain.ToolMulgae, change(domain.ToolMulgae, func(r *domain.ToolRegistration) { r.Enabled = false }),
			restore(domain.ToolMulgae), row(domain.ToolMulgae, domain.ToolUnavailable, domain.ToolUnavailable, false),
			http.StatusForbidden, false, "unavailable"},
		{"mulgae_removed", domain.ToolMulgae, func(t *testing.T) { e.set(t, domain.ToolMulgae, nil) }, restore(domain.ToolMulgae),
			func(t *testing.T) {
				platformRow(t, f.local.list(t, "mulgae", e.id), domain.ToolMulgae, domain.ToolUnregistered)
				if r := e26Row(f.remote.list(t, "mulgae", e.id), domain.ToolMulgae); r != nil {
					t.Fatalf("remote listing kept Mulgae: %v", r)
				}
			}, http.StatusForbidden, false, "unavailable"},
		{"mulgae_remote_off", domain.ToolMulgae, change(domain.ToolMulgae, func(r *domain.ToolRegistration) { r.Remote = false }),
			restore(domain.ToolMulgae), row(domain.ToolMulgae, domain.ToolCompatible, "", true), http.StatusForbidden, true, "unavailable"},
		{"mulgae_out_of_scope", domain.ToolMulgae, change(domain.ToolMulgae, func(r *domain.ToolRegistration) { r.WorkspaceIDs = []string{b} }),
			restore(domain.ToolMulgae), func(t *testing.T) {
				for _, browser := range []platformBrowser{f.local, f.remote} {
					if r := e26Row(browser.list(t, "mulgae", e.id), domain.ToolMulgae); r != nil {
						t.Fatalf("scoped listing kept Mulgae: %v", r)
					}
					if e26Row(browser.list(t, "mulgae", ""), domain.ToolMulgae) == nil {
						t.Fatal("unscoped listing lost Mulgae")
					}
				}
			}, http.StatusForbidden, true, "unavailable"},
	}
	for _, m := range modes {
		t.Run(m.name, func(t *testing.T) {
			other := e26Other(m.tool)
			// A remote wildcard Watch opened before the change.
			wildcard := f.remote.openCockpitWatch(t, map[string]any{"workspace": e.id, "focus": "focused"}, 30*time.Second)
			wildcard.forbid = e26Forbidden(false)
			seen := map[domain.ToolID]bool{}
			wildcard.until(t, func(frame fanin.Frame) bool {
				for _, tool := range []domain.ToolID{domain.ToolHaepari, domain.ToolMulgae} {
					seen[tool] = seen[tool] || e26Current(tool)(frame)
				}
				return seen[domain.ToolHaepari] && seen[domain.ToolMulgae]
			})
			m.apply(t)
			if m.loss != "" {
				wildcard.until(t, func(frame fanin.Frame) bool {
					if frame.Tool == other && frame.Type == "snapshot" && frame.State != "current" {
						t.Fatalf("%s frame changed state on %s loss: %+v", other, m.tool, frame)
					}
					return e26Lost(m.tool, m.loss)(frame)
				})
			}
			wildcard.close()
			m.listing(t)

			// Measurement window: every Watch is closed.
			before := e.reads(t, m.tool)
			e26Status(t, e, f.remote, m.tool, m.invoke)
			f.remote.request(t, platformWatch, e.watchInput(m.tool), http.StatusServiceUnavailable, nil)
			if m.remote {
				if got := e.reads(t, m.tool); got != before {
					t.Fatalf("%d remote-originated %s reads reached the producer", got-before, m.tool)
				}
			}
			before = e.reads(t, m.tool)
			if got := e26Projection(t, e, other); !reflect.DeepEqual(got, baseline[other]) {
				t.Fatalf("%s projection changed:\n got %v\nwant %v", other, got, baseline[other])
			}
			stream := e26Admitted(t, f.remote, e.watchInput(other))
			stream.forbid = e26Forbidden(false)
			stream.until(t, e26Current(other))
			stream.close()
			if got := e.reads(t, m.tool); got != before {
				t.Fatalf("%d %s reads during the %s reads", got-before, m.tool, other)
			}

			m.restore(t)
			// A re-verified binding purges the Mulgae cache; the fake clock
			// passes the read floor so the next Watch reads afresh.
			f.clock.advance(time.Minute)
			compatible(t)
		})
	}

	t.Run("streams", func(t *testing.T) {
		// One remote auth session holds three streams: Events and the two
		// tool Watches. A fourth is refused until one closes.
		events := e26EventsStream(t, f.remote)
		defer events()
		haepari := e26Admitted(t, f.remote, e.watchInput(domain.ToolHaepari))
		haepari.until(t, e26Current(domain.ToolHaepari))
		mulgae := e26Admitted(t, f.remote, e.watchInput(domain.ToolMulgae))
		mulgae.until(t, e26Current(domain.ToolMulgae))
		f.remote.request(t, platformWatch, e.watchInput(domain.ToolMulgae), http.StatusTooManyRequests, nil)
		mulgae.close()
		again := e26Admitted(t, f.remote, e.watchInput(domain.ToolMulgae))
		again.until(t, e26Current(domain.ToolMulgae))
	})
}
