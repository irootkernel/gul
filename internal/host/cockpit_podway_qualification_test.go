//go:build unix

package host

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	pb "github.com/rootkernel/gul/api/generated/go/gul/v2"
	rpc "github.com/rootkernel/gul/api/generated/go/gul/v2/gulv2connect"
	"github.com/rootkernel/gul/internal/cockpit/anchors"
	"github.com/rootkernel/gul/internal/cockpit/clirunner"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/fanin"
	"github.com/rootkernel/gul/internal/cockpit/router"
	configstore "github.com/rootkernel/gul/internal/config"
	"github.com/rootkernel/gul/internal/delivery/api"
	"github.com/rootkernel/gul/internal/domain"
	"github.com/rootkernel/gul/internal/testutil"
	fixturerenderer "github.com/rootkernel/gul/test/acceptance/library/fixture-renderer"
	"github.com/rootkernel/gul/test/acceptance/podwayfixture"
	_ "modernc.org/sqlite"
)

const listPodwayWorktrees = "/gul.v2.Cockpit/ListWorktrees"
const writerMismatch = "WORKSPACE_CONTRACT_MISMATCH"

func TestDeployInt_CockpitPodwayD50(t *testing.T) {
	testutil.RequireDeploy(t)
	type failureMode struct {
		name   string
		health domain.ToolHealth
	}
	for _, group := range []struct {
		name  string
		modes []failureMode
	}{
		{"absent", []failureMode{{"unregistered", domain.ToolUnregistered}, {"missing_binary", domain.ToolAbsent}}},
		{"incompatible", []failureMode{{"digest_mismatch", domain.ToolIncompatible}, {"worktree_writer_mismatch", domain.ToolTargetIncompatible}}},
	} {
		t.Run(group.name, func(t *testing.T) {
			for _, mode := range group.modes {
				t.Run(mode.name, func(t *testing.T) {
					f := podwayD50LibraryHost(t)
					repo := filepath.Join(f.root, "Workspace")
					podwayfixture.NewRepository(t, repo, f.root)
					id := f.register(t, ".")
					binary := filepath.Join(f.root, "podway")
					if mode.health != domain.ToolUnregistered {
						switch mode.health {
						case domain.ToolIncompatible:
							podwayScript(t, binary, "sha256:"+strings.Repeat("0", 64), false)
						case domain.ToolTargetIncompatible:
							podwayScript(t, binary, contracts.PodwayV0219Digest, true)
						}
						savePlatformCLIRegistration(t, f, podwayRegistration(binary), id)
					}
					if mode.health == domain.ToolTargetIncompatible {
						request := podwayRequest(id, podwayInventory(t, f.local, id, true).CurrentWorktreeRef)
						checkPodwayWriterMismatch(t, f.local, request)
					}
					platformRow(t, f.desktop.list(t, "podway", id), domain.ToolPodway, mode.health)

					platformDolgoraeLifecycle(t, f, id)
					body := f.desktop.request(t, api.LibraryPrefix+"ReadBootstrap", router.ReaderRequest{
						Workspace: id, Document: fixturerenderer.DocumentID, Version: fixturerenderer.VersionID, Page: "index.html",
					}, http.StatusOK, nil)
					bootstrap := podwayJSON[router.ReaderBootstrap](t, body)
					if bootstrap.Page != "index.html" || bootstrap.State != "ready" || bootstrap.Policy == "" {
						t.Fatalf("Library ReadBootstrap: %s", body)
					}
					workspaces := new(pb.ListWorkspacesResponse)
					f.local.rpc(t, rpc.WorkspaceServiceListProcedure, &pb.WorkspaceServiceListRequest{}, workspaces)
					if !slices.ContainsFunc(workspaces.GetWorkspaces(), func(row *pb.WorkspaceDetails) bool {
						return row.GetWorkspaceId() == id
					}) {
						t.Fatalf("Workspace %q missing from List: %v", id, workspaces)
					}
				})
			}
		})
	}

	for _, enabled := range []bool{false, true} {
		t.Run(podwayDolgoraeMode(enabled), func(t *testing.T) {
			f := podwayHostWithoutDolgorae(t, config(t), enabled)
			repo := filepath.Join(f.root, "Workspace")
			podwayfixture.NewRepository(t, repo, f.root)
			id := f.register(t, ".")
			binary := filepath.Join(f.root, "podway")
			podwayScript(t, binary, contracts.PodwayV0219Digest, false)
			savePlatformCLIRegistration(t, f, podwayRegistration(binary), id)
			inventory := podwayInventory(t, f.remote, id, false, repo)
			if len(inventory.Worktrees) != 1 {
				t.Fatalf("expected one fixture worktree: %+v", inventory)
			}
			request := podwayRequest(id, inventory.CurrentWorktreeRef)
			f.remote.invoke(t, request, http.StatusOK)
			stream := watchPodway(t, f.remote, request, nil, repo)
			start := podwayFrame(t, stream, inventory.CurrentWorktreeRef, "current")
			live := advancePodwayWatch(t, f, stream, start, func() {
				writePodwayFixture(t, binary+".next", "", 0600)
			})
			for _, observation := range []struct {
				frame fanin.Frame
				node  string
			}{{start, "work"}, {live, "verify"}} {
				assertPodwayJoinedFrame(t, observation.frame, "fixture-session", "fixture-group", "sha256:fixture", observation.node, "verify")
			}
		})
	}
}

func TestCockpitPodwayV0219Qualification(t *testing.T) {
	fixture := podwayfixture.Open(t)
	c := config(t)
	c.DataDirectory = filepath.Join(fixture.Root, "Gul")
	c.ProviderHome = filepath.Join(fixture.Root, "provider-home")
	f := podwayHostWithoutDolgorae(t, c, false)
	repo := filepath.Join(f.root, "Workspace", "repo")
	empty, incompatible := filepath.Join(f.root, "Workspace", "empty checkout"), filepath.Join(f.root, "Workspace", "foreign writer")
	fixture.NewRepository(t, repo)
	fixture.LinkedWorktree(t, repo, empty, "empty-checkout")
	fixture.LinkedWorktree(t, repo, incompatible, "foreign-writer")
	for _, root := range []string{repo, empty, incompatible} {
		fixture.Init(t, root)
	}
	session := fixture.Seed(t, repo)
	fixture.Pod(t, repo, nil, "set", "result", podwayfixture.ItemCanary, "--idempotency-key", "result")
	rewritePodwayFixtureWriter(t, incompatible)

	id := f.register(t, "repo")
	savePlatformCLIRegistration(t, f, fixture.Registration(), id)
	private := []string{fixture.Root, podwayfixture.ItemCanary}
	local := podwayInventory(t, f.desktop, id, true)
	remote := podwayInventory(t, f.remote, id, false, private...)
	if len(local.Worktrees) != 3 || len(remote.Worktrees) != 3 || local.CurrentWorktreeRef != remote.CurrentWorktreeRef {
		t.Fatalf("expected matching inventories with three worktrees: local=%+v remote=%+v", local, remote)
	}
	refs := make(map[string]anchors.Ref)
	for _, row := range remote.Worktrees {
		if row.Branch == nil || !strings.HasPrefix(string(row.WorktreeRef), "aq:git:worktree:") {
			t.Fatalf("expected a branch and opaque worktree ref: %+v", row)
		}
		refs[*row.Branch] = row.WorktreeRef
	}
	active, vacant, foreign := refs["main"], refs["empty-checkout"], refs["foreign-writer"]
	if active != remote.CurrentWorktreeRef || vacant == "" || foreign == "" || active == vacant || active == foreign || vacant == foreign {
		t.Fatalf("incorrect worktree selection: %v", refs)
	}
	healthyRequest, foreignRequest := podwayRequest(id, active), podwayRequest(id, foreign)
	assertPodwayPrivacy(t, checkPodwayWriterMismatch(t, f.remote, foreignRequest), private...)
	assertPodwayPrivacy(t, f.remote.invoke(t, healthyRequest, http.StatusOK), private...)
	// Inspect the stored per-target rejection before another read can recreate it.
	assertPodwayTargetHealth(t, f, id, foreign, domain.ToolTargetIncompatible)
	assertPodwayTargetHealth(t, f, id, active, domain.ToolCompatible)
	assertPodwayPrivacy(t, checkPodwayWriterMismatch(t, f.remote, foreignRequest), private...)

	stream := watchPodway(t, f.remote, healthyRequest, []anchors.Ref{active, vacant, foreign}, private...)
	want := map[anchors.Ref]string{active: "current", vacant: "empty", foreign: "target_incompatible"}
	var first fanin.Frame
	for len(want) != 0 {
		frame := stream.next(t)
		if wanted, ok := want[frame.WorktreeRef]; ok && frame.State == wanted {
			delete(want, frame.WorktreeRef)
			switch frame.WorktreeRef {
			case active:
				first = frame
			case foreign:
				if frame.Error == nil || frame.Error.Code != writerMismatch {
					t.Fatalf("Watch lost the writer mismatch: %+v", frame)
				}
			}
		}
	}
	live := advancePodwayWatch(t, f, stream, first, func() {
		fixture.Pod(t, repo, nil, "complete", "--idempotency-key", "complete-work")
	})
	// Completing the terminal group node returns the cursor to assess in the
	// base procedure. The completed group stays selected for the joined DAG.
	assertPodwayJoinedFrame(t, first, session.ID, session.GroupID, session.GroupDigest, "work", "")
	assertPodwayJoinedFrame(t, live, session.ID, session.GroupID, session.GroupDigest, "assess", "")
	stream.close()

	baseRequest := healthyRequest
	baseRequest.Operation = "history dag"
	baseRequest.CLI = &clirunner.ReadParams{SessionID: session.ID, DefinitionDigest: session.BaseDigest}
	baseBody := f.remote.invoke(t, baseRequest, http.StatusOK)
	assertPodwayPrivacy(t, baseBody, private...)
	baseDAG := podwayResult[struct {
		Graph struct {
			DefinitionDigest string                      `json:"definition_digest"`
			Nodes            []json.RawMessage           `json:"nodes"`
			Edges            []struct{ From, To string } `json:"edges"`
		} `json:"graph"`
	}](t, baseBody)
	if baseDAG.Graph.DefinitionDigest != session.BaseDigest || len(baseDAG.Graph.Nodes) == 0 ||
		!slices.ContainsFunc(baseDAG.Graph.Edges, func(edge struct{ From, To string }) bool {
			return edge.From == "plan" && edge.To == "assess"
		}) {
		t.Fatalf("base DAG missing nodes or the plan-to-assess edge: %s", baseBody)
	}

	qualifyPodwayHistory(t, f, healthyRequest, session, private)
	fixture.Archive(t, repo)
	healthyRequest.Operation = "archive list"
	body := f.remote.invoke(t, healthyRequest, http.StatusOK)
	assertPodwayPrivacy(t, body, private...)
	list := podwayResult[struct {
		Sessions []struct {
			ID string `json:"session_id"`
		} `json:"sessions"`
	}](t, body)
	if len(list.Sessions) != 1 || list.Sessions[0].ID != session.ID {
		t.Fatalf("archive list missing retained session: %s", body)
	}
	healthyRequest.Operation = "archive show"
	healthyRequest.CLI = &clirunner.ReadParams{SessionID: session.ID}
	body = f.remote.invoke(t, healthyRequest, http.StatusOK)
	assertPodwayPrivacy(t, body, private...)
	archive := podwayResult[struct {
		Archive     map[string]any `json:"archive"`
		Disposition map[string]any `json:"disposition"`
	}](t, body)
	if archive.Archive["session_id"] != session.ID || archive.Archive["lifecycle"] != "cancelled" ||
		archive.Disposition["kind"] != "not_required" {
		t.Fatalf("archive show missing retained session or disposition: %s", body)
	}
}

func TestCockpitPodwayPanelArchive(t *testing.T) {
	fixture := podwayfixture.OpenPanel(t)
	c := config(t)
	c.DataDirectory = filepath.Join(fixture.Root, "Gul")
	c.ProviderHome = filepath.Join(fixture.Root, "provider-home")
	f := podwayHostWithoutDolgorae(t, c, false)
	repo, sibling := filepath.Join(f.root, "Workspace", "repo"), filepath.Join(f.root, "Workspace", "sibling")
	fixture.NewRepository(t, repo)
	fixture.LinkedWorktree(t, repo, sibling, "sibling")
	fixture.Init(t, repo)
	fixture.Init(t, sibling)
	sessions := fixture.SeedArchives(t, repo, 2)
	current := fixture.Seed(t, sibling)
	id := f.register(t, "repo")
	reg := fixture.Registration()
	reg.Pin.Value = contracts.PodwayV0219Digest
	savePlatformCLIRegistration(t, f, reg, id)

	list := f.desktop.list(t, "podway", id)
	row := platformRow(t, list, domain.ToolPodway, domain.ToolIncompatible)
	if row.ObservedContractManifestDigest != podwayfixture.PanelManifest {
		t.Fatalf("PANEL was not offered for explicit adoption: %v", row)
	}
	for _, browser := range []platformBrowser{f.local, f.remote} {
		hidden := platformRow(t, browser.list(t, "podway", id), domain.ToolPodway, domain.ToolIncompatible)
		if hidden.ObservedContractManifestDigest != "" || hidden.Registration != nil {
			t.Fatalf("browser received desktop registration metadata: %v", hidden)
		}
	}
	adopted := proto.CloneOf(row.Registration)
	adopted.Pin.Value = row.ObservedContractManifestDigest
	saved := new(pb.ListToolsResponse)
	f.desktop.rpc(t, rpc.SettingsServiceSaveToolProcedure,
		&pb.SaveToolRequest{ExpectedRevision: list.Revision, Registration: adopted}, saved)
	after := platformRow(t, saved, domain.ToolPodway, domain.ToolCompatible)
	if !proto.Equal(after.Registration, adopted) || after.ObservedContractManifestDigest != "" ||
		saved.Revision != list.Revision+1 {
		t.Fatalf("adoption did not update just the pin and reverify: %v", after)
	}

	inventory := podwayInventory(t, f.remote, id, false, fixture.Root)
	other := slices.IndexFunc(inventory.Worktrees, func(row router.WorktreeRow) bool { return row.Branch != nil && *row.Branch == "sibling" })
	if other < 0 {
		t.Fatal("sibling worktree missing")
	}
	request := podwayRequest(id, inventory.Worktrees[other].WorktreeRef)
	if body := f.remote.invoke(t, request, http.StatusOK); !bytes.Contains(body, []byte(current.ID)) {
		t.Fatalf("PANEL observe response: %s", body)
	}
	request.WorktreeRef = string(inventory.CurrentWorktreeRef)
	request.Operation = "archive list"
	request.CLI = &clirunner.ReadParams{Limit: 1}
	native := fixture.Pod(t, repo, nil, "archive", "list", "--limit", "1")["next_page_token"].(string)
	type archivePage struct {
		Schema    string `json:"schema"`
		Total     int    `json:"total"`
		Truncated bool   `json:"truncated"`
		Sessions  []struct {
			ID string `json:"session_id"`
		} `json:"sessions"`
	}
	first := f.remote.invoke(t, request, http.StatusOK)
	assertPodwayPrivacy(t, first, fixture.Root, native, "next_page_token")
	result := podwayJSON[router.Result](t, first)
	page := podwayResult[archivePage](t, first)
	if result.Page == nil || result.ObservedAt != nil || page.Schema != contracts.PodwayArchiveListV3 ||
		page.Total != 2 || !page.Truncated || len(page.Sessions) != 1 {
		t.Fatalf("first archive page: %s", first)
	}
	cursor := podwayJSON[string](t, result.Page.NextCursor)
	foreign := request
	foreign.WorktreeRef = string(inventory.Worktrees[other].WorktreeRef)
	foreign.CLI = &clirunner.ReadParams{Limit: 1, Cursor: cursor}
	f.remote.invoke(t, foreign, http.StatusBadRequest)
	request.CLI = &clirunner.ReadParams{Limit: 1, Cursor: native}
	f.remote.invoke(t, request, http.StatusBadRequest)
	request.CLI = &clirunner.ReadParams{Limit: 1, Cursor: cursor}
	f.local.invoke(t, request, http.StatusBadRequest)
	last := f.remote.invoke(t, request, http.StatusOK)
	assertPodwayPrivacy(t, last, fixture.Root, native, "next_page_token")
	end := podwayResult[archivePage](t, last)
	if podwayJSON[router.Result](t, last).Page != nil || end.Schema != page.Schema || end.Total != 2 ||
		end.Truncated || len(end.Sessions) != 1 || end.Sessions[0].ID == page.Sessions[0].ID {
		t.Fatalf("last archive page: %s", last)
	}
	for _, session := range sessions {
		if session.ID != page.Sessions[0].ID && session.ID != end.Sessions[0].ID {
			t.Fatalf("archived session %s missing from both pages", session.ID)
		}
	}
	request.CLI = &clirunner.ReadParams{Limit: 2, Cursor: cursor}
	f.remote.invoke(t, request, http.StatusOK)
}

func TestCockpitPodwayDigestAdoptionReprobesAfterSave(t *testing.T) {
	f := podwayHostWithoutDolgorae(t, config(t), false)
	repo := filepath.Join(f.root, "Workspace")
	podwayfixture.NewRepository(t, repo, f.root)
	id := f.register(t, ".")
	binary := filepath.Join(f.root, "podway")
	podwayScript(t, binary, contracts.PodwayV0219Digest, false)
	reg := podwayRegistration(binary)
	reg.Pin.Value = strings.Repeat("a", 64)
	savePlatformCLIRegistration(t, f, reg, id)
	list := f.desktop.list(t, "podway", id)
	row := platformRow(t, list, domain.ToolPodway, domain.ToolIncompatible)
	if row.ObservedContractManifestDigest != contracts.PodwayV0219Digest {
		t.Fatalf("legacy identity must be adoptable after a pin typo: %v", row)
	}
	adopted := proto.CloneOf(row.Registration)
	adopted.Pin.Value = row.ObservedContractManifestDigest
	podwayScript(t, binary, "sha256:"+strings.Repeat("0", 64), false)
	saved := new(pb.ListToolsResponse)
	f.desktop.rpc(t, rpc.SettingsServiceSaveToolProcedure,
		&pb.SaveToolRequest{ExpectedRevision: list.Revision, Registration: adopted}, saved)
	after := platformRow(t, saved, domain.ToolPodway, domain.ToolIncompatible)
	if !proto.Equal(after.Registration, adopted) || after.ObservedContractManifestDigest != "" {
		t.Fatalf("changed executable was admitted or exposed a malformed profile: %v", after)
	}
}

func podwayD50LibraryHost(t *testing.T) *platformFixture {
	t.Helper()
	sockets := platformSockets(t)
	profile := filepath.Join(sockets, "h")
	platformMkdir(t, profile)
	producer, reg, err := fixturerenderer.StartProducer(profile, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = producer.Close() })
	f := platformConfigured(t, config(t), sockets, "", func(c *Config) {
		c.LibraryPort = -1
		c.SettingsEffective.Tools = map[domain.ToolID]domain.ToolRegistration{domain.ToolHaeryong: reg.Tool}
		c.CockpitServices[domain.ToolHaeryong] = platformLibraryBinding(reg)
	})
	producer.Wire(f.host.LibraryOrigin(), "", [2]string{renderer, ""}, [2]string{alternateRenderer, ""})
	return f
}

func podwayDolgoraeMode(enabled bool) string {
	if enabled {
		return "dolgorae_offline"
	}
	return "dolgorae_disabled"
}

func podwayHostWithoutDolgorae(t *testing.T, c Config, enabled bool) *platformFixture {
	t.Helper()
	sockets := platformSockets(t)
	socket := filepath.Join(sockets, "offline.sock")
	f := platformConfigured(t, c, sockets, socket, func(c *Config) {
		c.SettingsEffective.DolgoraeEnabled, c.SettingsEffective.DolgoraeAutoStart = &enabled, new(false)
	})
	if _, err := os.Lstat(socket); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Dolgorae fixture socket must be absent: %v", err)
	}
	settings := new(pb.SettingsSnapshot)
	f.desktop.rpc(t, rpc.SettingsServiceGetProcedure, &pb.SettingsServiceGetRequest{}, settings)
	want := pb.SettingsHealthCode_SETTINGS_HEALTH_CODE_DISABLED
	if enabled {
		want = pb.SettingsHealthCode_SETTINGS_HEALTH_CODE_OFFLINE
	}
	if settings.GetHealth().GetCode() != want || settings.GetEffectiveHost().GetDolgoraeEnabled() != enabled ||
		settings.GetEffectiveHost().GetDolgoraeAutoStart() {
		t.Fatalf("unexpected Settings for %s: %v", podwayDolgoraeMode(enabled), settings)
	}
	return f
}

func podwayRegistration(binary string) domain.ToolRegistration {
	return domain.ToolRegistration{
		ID: domain.ToolPodway, Enabled: true, Remote: true,
		Locator: domain.ToolLocator{Kind: domain.LocatorBinary, Path: binary},
		Pin:     domain.ToolPin{Kind: domain.PinDigest, Value: contracts.PodwayV0219Digest},
		CLI: &domain.ToolCLI{TargetMode: domain.TargetFlag, TargetFlag: "--worktree",
			HandshakeArgv: []string{"version", "--json", "--identity"}},
	}
}

func savePlatformCLIRegistration(t *testing.T, f *platformFixture, reg domain.ToolRegistration, workspace string) {
	t.Helper()
	reg.WorkspaceIDs = []string{workspace}
	store := f.host.cockpitTools.store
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
}

func rewritePodwayFixtureWriter(t *testing.T, worktree string) {
	t.Helper()
	path := filepath.Join(worktree, ".podway", "runtime", "state.sqlite3")
	location := url.URL{Scheme: "file", Path: path, RawQuery: "mode=rw"}
	db, err := sql.Open("sqlite", location.String())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	foreign := "sha256:" + strings.Repeat("0", 64)
	result, err := db.ExecContext(t.Context(), `UPDATE writer_contract SET contract_manifest_digest = ?
		WHERE singleton = 1 AND contract_manifest_digest = ?`, foreign, contracts.PodwayV0219Digest)
	if err != nil {
		t.Fatal(err)
	}
	if rows, err := result.RowsAffected(); err != nil || rows != 1 {
		t.Fatalf("expected one changed fixture writer: rows=%d err=%v", rows, err)
	}
}

func assertPodwayTargetHealth(t *testing.T, f *platformFixture, id string, ref anchors.Ref, want domain.ToolHealth) {
	t.Helper()
	registry := f.host.cockpitTools
	attachment, err := registry.workspaces.VerifyLocalIdentity(t.Context(), f.subject, id)
	if err != nil {
		t.Fatal(err)
	}
	target, err := registry.worktreeTarget(t.Context(), attachment, ref)
	if err != nil {
		t.Fatal(err)
	}
	entry := registry.registered[domain.ToolPodway]
	entry.mu.Lock()
	cli := entry.cli
	entry.mu.Unlock()
	if cli == nil {
		t.Fatal("Podway CLI binding was lost")
	}
	if health := cli.Health(target); health != want {
		t.Fatalf("worktree %s health=%s want=%s", ref, health, want)
	}
}

func checkPodwayWriterMismatch(t *testing.T, browser platformBrowser, request router.Request) []byte {
	t.Helper()
	body := browser.invoke(t, request, http.StatusBadGateway)
	platformStaticError(t, body, writerMismatch, contracts.ActionTargetIncompatible)
	return body
}

func podwayInventory(t *testing.T, browser platformBrowser, workspace string, local bool, private ...string) router.Worktrees {
	t.Helper()
	body := browser.request(t, listPodwayWorktrees, map[string]string{"tool": "podway", "workspace": workspace}, http.StatusOK, nil)
	if !local {
		assertPodwayPrivacy(t, body, private...)
	}
	inventory := podwayJSON[struct {
		router.Worktrees
		LocalIngress *bool `json:"local_ingress"`
	}](t, body)
	if inventory.Workspace != workspace || inventory.CurrentWorktreeRef == "" ||
		inventory.LocalIngress == nil || *inventory.LocalIngress != local {
		t.Fatalf("unexpected Workflows inventory: %s", body)
	}
	return inventory.Worktrees
}

func podwayRequest(id string, ref anchors.Ref) router.Request {
	return router.Request{Tool: domain.ToolPodway, Workspace: id, WorktreeRef: string(ref), Operation: "status --compact"}
}

func watchPodway(t *testing.T, browser platformBrowser, request router.Request, refs []anchors.Ref, private ...string) *platformStream {
	t.Helper()
	if len(refs) == 0 {
		refs = []anchors.Ref{anchors.Ref(request.WorktreeRef)}
	}
	stream := browser.openCockpitWatch(t, map[string]any{
		"tool": request.Tool, "workspace": request.Workspace, "worktree_ref": request.WorktreeRef,
		"worktree_refs": refs, "focus": fanin.Focused,
	}, 20*time.Second)
	stream.forbid = podwayPrivateFields(private)
	return stream
}

func podwayFrame(t *testing.T, stream *platformStream, ref anchors.Ref, state string) fanin.Frame {
	t.Helper()
	return stream.until(t, func(frame fanin.Frame) bool {
		return frame.Tool == domain.ToolPodway && frame.WorktreeRef == ref && frame.State == state
	})
}

func advancePodwayWatch(t *testing.T, f *platformFixture, stream *platformStream, first fanin.Frame, advance func()) fanin.Frame {
	t.Helper()
	if first.ObservedAt == nil || first.Cursor == "" {
		t.Fatalf("initial Podway observation missing time or cursor: %+v", first)
	}
	const focusedPoll = 2 * time.Second
	// Wait for completion of the first focused read. Sibling timers use a
	// longer cadence and cannot drive this worktree's next poll.
	platformEventually(t, func() bool {
		f.clock.mu.Lock()
		defer f.clock.mu.Unlock()
		for _, deadline := range f.clock.timers {
			if deadline.Equal(f.clock.now.Add(focusedPoll)) {
				return true
			}
		}
		return false
	})
	f.remote.focus(t, stream, fanin.Hidden)
	advance()
	f.remote.focus(t, stream, fanin.Focused)
	f.clock.advance(focusedPoll)
	live := stream.until(t, func(frame fanin.Frame) bool {
		return frame.WorktreeRef == first.WorktreeRef && frame.State == "current" &&
			frame.Cursor != "" && frame.Cursor != first.Cursor
	})
	firstSeq, firstOK := first.Data["workspace_sequence"].(float64)
	liveSeq, liveOK := live.Data["workspace_sequence"].(float64)
	if live.ObservedAt == nil || !live.ObservedAt.After(*first.ObservedAt) ||
		!firstOK || !liveOK || liveSeq <= firstSeq {
		t.Fatalf("Podway marker did not move: first=%+v live=%+v", first, live)
	}
	return live
}

func assertPodwayJoinedFrame(t *testing.T, frame fanin.Frame, session, group, digest, node, groupNext string) {
	t.Helper()
	type edge struct {
		From string `json:"from"`
		To   string `json:"to"`
	}
	observe := podwayJSON[struct {
		Sequence float64 `json:"workspace_sequence"`
		Cursor   struct {
			Session  string         `json:"session"`
			Revision *uint64        `json:"session_revision"`
			Group    string         `json:"selected_group"`
			Attempt  map[string]any `json:"attempt"`
		} `json:"cursor"`
		Selection map[string]any `json:"selection"`
	}](t, frame.Observe)
	dag := podwayJSON[struct {
		Session  string  `json:"session"`
		Revision *uint64 `json:"session_revision"`
		Detail   struct {
			Digest string            `json:"definition_digest"`
			Scope  map[string]string `json:"scope"`
		} `json:"detail"`
		Graph struct {
			Digest string `json:"definition_digest"`
			Nodes  []struct {
				ID string `json:"id"`
			} `json:"nodes"`
			Edges []edge `json:"edges"`
		} `json:"graph"`
	}](t, frame.DAG)
	status, _ := frame.Data["cursor"].(map[string]any)
	if observe.Cursor.Session != session || observe.Cursor.Revision == nil || observe.Cursor.Group != group ||
		observe.Cursor.Attempt["node"] != node || observe.Selection["execution"] != group || observe.Selection["definition_digest"] != digest ||
		status["session"] != session || status["session_revision"] != float64(*observe.Cursor.Revision) ||
		status["selected_group"] != group || frame.Data["workspace_sequence"] != observe.Sequence ||
		dag.Session != session || dag.Revision == nil || *dag.Revision != *observe.Cursor.Revision ||
		dag.Detail.Scope["kind"] != "group" || dag.Detail.Scope["group_execution_id"] != group ||
		dag.Detail.Digest != digest || dag.Graph.Digest != digest {
		t.Fatalf("status, observe and DAG did not join at %s: status=%v observe=%s dag=%s", node, frame.Data, frame.Observe, frame.DAG)
	}
	var nodes []string
	for _, row := range dag.Graph.Nodes {
		nodes = append(nodes, row.ID)
	}
	wantNodes := []string{"work"}
	var wantEdges []edge
	if groupNext != "" {
		wantNodes = append(wantNodes, groupNext)
		wantEdges = []edge{{From: "work", To: groupNext}}
	}
	slices.Sort(nodes)
	slices.Sort(wantNodes)
	if !slices.Equal(nodes, wantNodes) || !slices.Equal(dag.Graph.Edges, wantEdges) {
		t.Fatalf("joined DAG does not match fixture nodes %v and edges %v: %s", wantNodes, wantEdges, frame.DAG)
	}
}

func qualifyPodwayHistory(t *testing.T, f *platformFixture, request router.Request, s podwayfixture.Session, private []string) {
	t.Helper()
	attempt := &clirunner.PodwayAttempt{BaseDigest: s.BaseDigest, Node: s.Node, AttemptID: s.AttemptID,
		GroupExecutionID: s.GroupID, GroupDigest: s.GroupDigest}
	for _, read := range []struct {
		id       string
		params   clirunner.ReadParams
		identity string
		rows     int
	}{
		{"history attempts", clirunner.ReadParams{SessionID: s.ID, ExecutionID: s.GroupID, DefinitionDigest: s.GroupDigest}, s.AttemptID, 1},
		{"history blockers", clirunner.ReadParams{SessionID: s.ID, Attempt: attempt}, s.AttemptID, 0},
		{"history goal-revisions", clirunner.ReadParams{SessionID: s.ID}, s.ID, 0},
		{"group list", clirunner.ReadParams{SessionID: s.ID}, s.GroupID, 1},
		{"group show", clirunner.ReadParams{SessionID: s.ID, ExecutionID: s.GroupID}, s.GroupID, 1},
		{"group prior-work", clirunner.ReadParams{SessionID: s.ID, ExecutionID: s.GroupID, DefinitionDigest: s.GroupDigest}, s.GroupID, 0},
	} {
		request.Operation, request.CLI = read.id, &read.params
		body := f.remote.invoke(t, request, http.StatusOK)
		assertPodwayPrivacy(t, body, private...)
		data := podwayResult[struct {
			Session string `json:"session"`
			Rows    []struct {
				Attempt struct {
					Node string `json:"node"`
				} `json:"attempt"`
			} `json:"rows"`
		}](t, body)
		if data.Session != s.ID || data.Rows == nil || len(data.Rows) != read.rows || !bytes.Contains(body, []byte(fmt.Sprintf("%q", read.identity))) {
			t.Fatalf("%s did not return the fixture history: %s", read.id, body)
		}
		if read.id == "group show" && data.Rows[0].Attempt.Node != "assess" {
			t.Fatalf("group show missing the base assessment entry: %s", body)
		}
	}
	request.Operation, request.CLI = "history item", &clirunner.ReadParams{SessionID: s.ID, Attempt: attempt, ItemID: "result"}
	local := f.desktop.invoke(t, request, http.StatusOK)
	if !bytes.Contains(local, []byte(podwayfixture.ItemCanary)) || !bytes.Contains(local, []byte(s.ID)) {
		t.Fatalf("Mac-local history item missing its session or value: %s", local)
	}
	remote := f.remote.invoke(t, request, http.StatusForbidden)
	platformStaticError(t, remote, "denied", contracts.ActionDenied)
	assertPodwayPrivacy(t, remote, private...)
}

func podwayJSON[T any](t *testing.T, raw []byte) T {
	t.Helper()
	var out T
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode Podway data: %v: %s", err, raw)
	}
	return out
}

func podwayResult[T any](t *testing.T, raw []byte) T {
	t.Helper()
	return podwayJSON[T](t, podwayJSON[router.Result](t, raw).Data)
}

func podwayPrivateFields(values []string) []string {
	return append([]string{`"mutation_templates"`, `"allowed_actions"`, `"recovery"`,
		`"available_operations"`, `"lifecycle_guidance"`}, values...)
}

func assertPodwayPrivacy(t *testing.T, raw []byte, values ...string) {
	t.Helper()
	for _, private := range podwayPrivateFields(values) {
		if bytes.Contains(raw, []byte(private)) {
			t.Fatalf("remote Workflows response exposed %q: %s", private, raw)
		}
	}
}

func podwayScript(t *testing.T, binary, digest string, foreign bool) {
	t.Helper()
	header := fmt.Sprintf(`#!/bin/sh
if [ "$1 $2 $3" = "version --json --identity" ]; then
  printf '%%s\n' '{"command":"version","generated_at":"2026-12-07T13:31:02.190Z","request_id":"c4cbbad4-e135-40fa-93e1-9c8ec5bcb3c4","result":{"build_identity":"sha256:4faa324d9f48e4966c3d5974f258deb7157c27c54a4bdd7c4fbbfe4bf20e34b7","contract_manifest_digest":%q,"contract_manifest_schema":"podway.contract-manifest/v2","product":"podway","schema":"podway.version-result/v2","source_commit":null,"target":"aarch64-apple-darwin","version":"v0.2.19"},"schema":"podway.output/v4","warnings":[]}'
  exit 0
fi
`, digest)
	if foreign {
		writePodwayFixture(t, binary, header+`printf '%s\n' '{"schema":"podway.error/v2","code":"WORKSPACE_CONTRACT_MISMATCH","exit_code":5,"retryable":false}'
exit 5
`, 0700)
		return
	}
	const graph = `{"definition_digest":"sha256:fixture","nodes":[{"id":"work"},{"id":"verify"}],"edges":[{"from":"work","to":"verify"}]}`
	preamble := `revision=1
[ ! -f "$0.next" ] || revision=2
case "$revision $3 $4" in
`
	var script strings.Builder
	script.WriteString(header + preamble)
	for _, state := range []struct {
		revision int
		node     string
	}{{1, "work"}, {2, "verify"}} {
		base := fmt.Sprintf(`"workspace":"fixture","workspace_sequence":%d,"base":{"digest":"sha256:base"},"cursor":{"session":"fixture-session","session_revision":%d,"selected_group":"fixture-group","attempt":{"node":%q}}`, state.revision, state.revision, state.node)
		observe := base + `,"selection":{"execution":"fixture-group","definition_digest":"sha256:fixture"}`
		dag := fmt.Sprintf(`"workspace":"fixture","session":"fixture-session","session_revision":%d,"session_location":"current","detail":{"scope":{"kind":"group","group_execution_id":"fixture-group","definition_digest":"sha256:fixture"},"definition_digest":"sha256:fixture","projection_digest":%q,"encoding":"canonical_json"},"offset":0,"total":%d,"size":%d,"unit":"unicode_scalar","truncated":false,"next_page_token":null,"data":%q`,
			state.revision, contracts.RawDigest([]byte(graph)), len(graph), len(graph), graph)
		for _, read := range []struct{ pattern, schema, fields string }{
			{"status --compact", "podway.scoped-compact-status-result/v1", base},
			{"observe ", "podway.observation-result/v8", observe},
			{"history dag", "podway.successor-history-dag-result/v1", dag},
		} {
			pattern := fmt.Sprintf("%q", fmt.Sprintf("%d %s", state.revision, read.pattern))
			if read.pattern == "observe " {
				pattern += "*"
			}
			fmt.Fprintf(&script, "  %s) printf '%%s\\n' '{\"schema\":\"podway.output/v4\",\"workspace\":{\"uuid\":\"fixture\",\"latest_workspace_sequence\":%d},\"generated_at\":\"now\",\"result\":{\"schema\":%q,%s}}' ;;\n",
				pattern, state.revision, read.schema, read.fields)
		}
	}
	script.WriteString("  *) exit 90 ;;\nesac\n")
	writePodwayFixture(t, binary, script.String(), 0700)
}

func writePodwayFixture(t *testing.T, path, data string, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, []byte(data), mode); err != nil {
		t.Fatal(err)
	}
}
