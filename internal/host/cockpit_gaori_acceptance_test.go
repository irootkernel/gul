package host

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	pb "github.com/rootkernel/gul/api/generated/go/gul/v2"
	rpc "github.com/rootkernel/gul/api/generated/go/gul/v2/gulv2connect"
	"github.com/rootkernel/gul/internal/cockpit/anchors"
	"github.com/rootkernel/gul/internal/cockpit/clirunner"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/fanin"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/delivery/api"
	"github.com/rootkernel/gul/internal/domain"
	"github.com/rootkernel/gul/test/acceptance/checks"
	fixturerenderer "github.com/rootkernel/gul/test/acceptance/library/fixture-renderer"
)

const gaoriRun = "scoped.run.unit"
const gaoriAttempt = "attempt-a"
const gaoriContent = "<b>failure</b>\n/private/tmp/gaori-host-canary.log"
const gaoriRevision = "0123456789abcdef0123456789abcdef01234567"

func TestCockpitGaoriChecks(t *testing.T) {
	f := newPlatform(t)
	repo, linked := filepath.Join(f.root, "Workspace"), filepath.Join(f.root, "Workspace", "linked tree")
	platformFixtureGit(t, repo, f.root, "commit", "-q", "--allow-empty", "-m", "Gaori worktree")
	platformFixtureGit(t, repo, f.root, "worktree", "add", "-q", "--detach", linked)
	id := f.register(t, ".")
	binary := checks.Build(t, platformSockets(t))
	reg := checks.Registration(binary, f.root)
	state := checks.Config{Handshake: checks.Handshake(nil), Targets: map[string]checks.Checkout{
		repo:   gaoriCheckout("revision-1", "running", gaoriAttempt),
		linked: {Empty: true},
	}}
	// The remote consumer calls either logical ID while Gul dispatches the
	// native spelling advertised by the producer.
	for i := range state.Handshake.ReadSchemas {
		entry := &state.Handshake.ReadSchemas[i]
		switch entry.Command {
		case "runs stats":
			entry.Command = "stats"
		case "runs estimate":
			entry.Command, entry.Target = "estimate", new("none")
		case "runs list":
			entry.Target = new("repo")
		}
	}
	state.Targets[""] = checks.Checkout{Revision: "estimate", Responses: map[string]json.RawMessage{
		"estimate": json.RawMessage(`{"schema":"gaori-command-estimate.v1","command_id":"unit","elapsed_ms":150,"availability":"available"}`),
	}}
	checks.Write(t, binary, state)
	savePlatformCLIRegistration(t, f, reg, id)
	platformRow(t, f.remote.list(t, "gaori", id), domain.ToolGaori, domain.ToolCompatible)

	dto := podwayJSON[router.Worktrees](t, f.remote.request(t, "/gul.v2.Cockpit/ListWorktrees",
		map[string]string{"tool": "gaori", "workspace": id}, 200, nil))
	if len(dto.Worktrees) != 2 || dto.RepoRef == "" {
		t.Fatalf("Gaori worktree inventory: %+v", dto)
	}
	first := dto.CurrentWorktreeRef
	var second anchors.Ref
	for _, row := range dto.Worktrees {
		if row.WorktreeRef != first {
			second = row.WorktreeRef
		}
	}
	if second == "" || first == "" {
		t.Fatalf("missing checkout identity: %+v", dto)
	}

	gaoriWatchContract(t, f, binary, &state, id, repo, linked, first, second)
	gaoriInvokeContract(t, f, binary, &state, id, repo, linked, first, second)
}

func gaoriCheckout(marker, liveness, attempt string) checks.Checkout {
	return checks.Checkout{
		Revision: marker, Cursor: "page-2",
		Responses: map[string]json.RawMessage{
			"runs list": json.RawMessage(fmt.Sprintf(`{"runs":[{"native_id":%q,"command_id":"unit","attempt_id":%q,"status":null,"liveness":%q,"started_at":"2000-01-01T00:00:00Z","redaction_configured":false,"git_revision":%q,"raw_log_path":"/private/tmp/gaori-host-canary.log"}]}`, gaoriRun, attempt, liveness, gaoriRevision)),
			"runs show": gaoriShow(gaoriRun, attempt, strings.TrimPrefix(contracts.RawDigest([]byte(gaoriContent)), "sha256:")),
			"excerpt":   json.RawMessage(fmt.Sprintf(`{"attempt_id":%q,"failure_id":"failure-1","content":%q,"excerpt_path":"/private/tmp/gaori-host-canary.log"}`, attempt, gaoriContent)),
			"stats":     json.RawMessage(`{"schema":"gaori-command-stats.v1","command_id":"unit","observed_terminal_count":2,"recurring_failures":[{"signature":"boom","latest_summary_path":"/private/tmp/gaori-host-canary.log"}]}`),
		},
		NextPage: json.RawMessage(fmt.Sprintf(`{"runs":[{"native_id":%q,"command_id":"page-two","git_revision":"bad-oid"}]}`, strings.Repeat("a", 188))),
	}
}

func gaoriShow(run, attempt, digest string) json.RawMessage {
	failure := map[string]any{"id": "failure-1", "kind": "assertion", "file": "/private/tmp/gaori-host-canary.log", "line": 17}
	if digest != "" {
		failure["excerpt_sha256"] = digest
	}
	raw, err := json.Marshal(map[string]any{"native_id": run, "attempt_id": attempt, "redaction_configured": false,
		"failures": []any{failure}})
	if err != nil {
		panic(err)
	}
	return raw
}

func gaoriWatchContract(t *testing.T, f *platformFixture, binary string, state *checks.Config, id, repo, linked string, first, second anchors.Ref) {
	t.Helper()
	want := func(stream *platformStream, ref anchors.Ref, state string) fanin.Frame {
		t.Helper()
		return stream.until(t, func(frame fanin.Frame) bool {
			return frame.Tool == domain.ToolGaori && frame.WorktreeRef == ref && frame.State == state
		})
	}
	input := map[string]any{"tool": "gaori", "workspace": id, "worktree_refs": []anchors.Ref{first, second}, "focus": "hidden"}
	stream := f.remote.openCockpitWatch(t, input, 20*time.Second)
	stream.forbid = []string{repo, linked, "gaori-host-canary"}
	if calls := gaoriReads(checks.Calls(t, binary)); len(calls) != 0 {
		t.Fatalf("hidden Watch started producer reads: %v", calls)
	}
	f.remote.focus(t, stream, fanin.Focused)
	seen := map[anchors.Ref]fanin.Frame{}
	for len(seen) < 2 {
		frame := stream.next(t)
		if frame.Type == "snapshot" {
			seen[frame.WorktreeRef] = frame
		}
	}
	running, empty := seen[first], seen[second]
	if running.ObservedAt == nil || gaoriFirstRun(t, running.Data)["liveness"] != "running" ||
		empty.State != "empty" || empty.Data != nil || empty.ObservedAt == nil {
		t.Fatalf("initial Watch frames: %+v %+v", running, empty)
	}
	waitTimers := func() {
		platformEventually(t, func() bool {
			f.clock.mu.Lock()
			defer f.clock.mu.Unlock()
			return len(f.clock.timers) == 2
		})
	}
	waitTimers()
	initial := gaoriReads(checks.Calls(t, binary))
	if len(initial) != 3 {
		t.Fatalf("first observation has %d reads, want two probes and one snapshot", len(initial))
	}
	f.clock.advance(10 * time.Second)
	platformEventually(t, func() bool { return len(gaoriReads(checks.Calls(t, binary))) == 5 })
	waitTimers()
	for _, call := range gaoriReads(checks.Calls(t, binary)) {
		root := gaoriFlag(call.Argv, "--repo")
		if (root != repo && root != linked) || !slices.Contains(call.Argv, "--include-running") {
			t.Fatalf("Watch escaped checkout or running selector: %v", call.Argv)
		}
	}
	baseline := f.remote.openCockpitWatch(t, map[string]any{"tool": "gaori", "workspace": id, "worktree_ref": first}, 8*time.Second)
	cached := want(baseline, first, "current")
	baseline.close()
	if cached.ObservedAt == nil || !cached.ObservedAt.Equal(*running.ObservedAt) {
		t.Fatalf("duplicate marker changed observed_at: %+v then %+v", running, cached)
	}

	// A newer producer observation revises liveness despite the same start time.
	state.Targets[repo] = gaoriCheckout("revision-2", "abandoned", gaoriAttempt)
	state.Targets[linked] = gaoriCheckout("linked-revision", "unknown", "linked-attempt")
	checks.Write(t, binary, *state)
	f.clock.advance(10 * time.Second)
	seen = map[anchors.Ref]fanin.Frame{}
	for len(seen) < 2 {
		frame := stream.next(t)
		if frame.State == "current" {
			seen[frame.WorktreeRef] = frame
		}
	}
	abandoned := seen[first]
	if abandoned.ObservedAt == nil || !abandoned.ObservedAt.After(*running.ObservedAt) ||
		gaoriFirstRun(t, abandoned.Data)["liveness"] != "abandoned" ||
		gaoriFirstRun(t, seen[second].Data)["attempt_id"] != "linked-attempt" {
		t.Fatalf("changed Watch frames: %+v", seen)
	}
	waitTimers()
	state.Targets[repo] = checks.Checkout{Revision: "race", ProbeOnly: true}
	state.Targets[linked] = checks.Checkout{Empty: true}
	checks.Write(t, binary, *state)
	f.clock.advance(10 * time.Second)
	seen = map[anchors.Ref]fanin.Frame{}
	for len(seen) < 2 {
		frame := stream.next(t)
		if frame.State == "empty" {
			seen[frame.WorktreeRef] = frame
		}
	}
	if seen[first].ObservedAt == nil || seen[second].ObservedAt == nil || seen[first].Data != nil || seen[second].Data != nil {
		t.Fatalf("configuration removal retained a prior snapshot: %+v", seen)
	}
	stream.close()
}

func gaoriInvokeContract(t *testing.T, f *platformFixture, binary string, state *checks.Config, id, repo, linked string, first, second anchors.Ref) {
	t.Helper()
	request := router.Request{Tool: domain.ToolGaori, Workspace: id, WorktreeRef: string(first), Operation: "runs list", CLI: &clirunner.ReadParams{IncludeRunning: true}}
	empty := podwayJSON[router.Result](t, f.remote.invoke(t, request, 200))
	if empty.State != "empty" || empty.Data != nil {
		t.Fatalf("unconfigured Invoke: %+v", empty)
	}
	work := gaoriCheckout("for-invoke", "abandoned", gaoriAttempt)
	state.Targets[repo], state.Targets[linked] = work, gaoriCheckout("linked-invoke", "unknown", "linked-attempt")
	checks.Write(t, binary, *state)
	request.CLI = &clirunner.ReadParams{Scope: "all", RunID: "run", IncludeRunning: true}
	invoke := func() (router.Result, []byte) {
		t.Helper()
		raw := f.remote.invoke(t, request, http.StatusOK)
		if bytes.Contains(raw, []byte("gaori-host-canary")) || bytes.Contains(raw, []byte(repo)) {
			t.Fatalf("remote payload exposed a host path: %s", raw)
		}
		return podwayJSON[router.Result](t, raw), raw
	}
	firstPage, _ := invoke()
	row := gaoriFirstRun(t, podwayJSON[map[string]any](t, firstPage.Data))
	if firstPage.Page == nil || string(firstPage.Page.NextCursor) != `"page-2"` || firstPage.ObservedAt == nil ||
		row["run_ref"] != "aq:gaori:run:"+gaoriRun || row["git_revision"] != gaoriRevision || row["redaction_configured"] != false {
		t.Fatalf("first page lost data: %+v %+v", firstPage, row)
	}
	request.CLI.Cursor = podwayJSON[string](t, firstPage.Page.NextCursor)
	pageTwo, _ := invoke()
	row = gaoriFirstRun(t, podwayJSON[map[string]any](t, pageTwo.Data))
	long := strings.Repeat("a", 188)
	if pageTwo.Page == nil || string(pageTwo.Page.NextCursor) != "null" ||
		row["native_id"] != long || row["run_ref"] != nil || row["git_revision"] != nil {
		t.Fatalf("invalid ref or Git revision on page two: %+v %+v", pageTwo, row)
	}
	calls := gaoriReads(checks.Calls(t, binary))
	last := calls[len(calls)-1]
	if gaoriFlag(last.Argv, "--cursor") != "page-2" || gaoriFlag(last.Argv, "--scope") != "all" ||
		gaoriFlag(last.Argv, "--run-id") != "run" || gaoriFlag(last.Argv, "--repo") != repo {
		t.Fatalf("list selectors failed to round-trip: %v", last.Argv)
	}
	work.Responses["runs show"] = gaoriShow(long, gaoriAttempt, "")
	checks.Write(t, binary, *state)
	request.Operation, request.CLI = "runs show", &clirunner.ReadParams{RunID: long, AttemptID: gaoriAttempt}
	detail, _ := invoke()
	decoded := podwayJSON[map[string]any](t, detail.Data)
	if decoded["native_id"] != long || decoded["run_ref"] != nil || decoded["git_revision"] != nil {
		t.Fatalf("native lookup minted an invalid ref or revision: %s", detail.Data)
	}
	failure := decoded["failures"].([]any)[0].(map[string]any)
	if failure["file"] != nil || failure["line"] != float64(17) {
		t.Fatalf("failure DTO: %+v", failure)
	}
	work.Responses["runs show"] = gaoriShow(gaoriRun, gaoriAttempt, strings.TrimPrefix(contracts.RawDigest([]byte(gaoriContent)), "sha256:"))
	checks.Write(t, binary, *state)
	request.Operation, request.CLI = "excerpt", &clirunner.ReadParams{RunID: gaoriRun, FindingID: "failure-1", AttemptID: gaoriAttempt}
	excerpt, raw := invoke()
	data := podwayJSON[map[string]any](t, excerpt.Data)
	if data["digest_status"] != "verified" || data["attempt_id"] != gaoriAttempt || data["redaction_configured"] != false ||
		data["content"] != "<b>failure</b>\n[path redacted]" || !bytes.Contains(raw, []byte(`\u003cb\u003e`)) {
		t.Fatalf("verified excerpt: %s", raw)
	}
	calls = gaoriReads(checks.Calls(t, binary))
	if !slices.Equal(calls[len(calls)-2].Argv, []string{"runs", "show", gaoriRun, "--json", "--repo", repo}) ||
		!slices.Equal(calls[len(calls)-1].Argv, []string{"excerpt", gaoriRun, "failure-1", "--json", "--repo", repo}) {
		t.Fatalf("show and excerpt were not bound to the same target: %v", calls[len(calls)-2:])
	}

	before := len(calls)
	request.WorktreeRef = string(second)
	staleDetail := request
	staleDetail.Operation = "runs show"
	staleDetail.CLI = &clirunner.ReadParams{RunID: gaoriRun, AttemptID: gaoriAttempt}
	platformStaticError(t, f.remote.invoke(t, staleDetail, http.StatusConflict), "excerpt_evidence_changed", contracts.ActionRefresh)
	before++
	body := f.remote.invoke(t, request, http.StatusConflict)
	platformStaticError(t, body, "excerpt_evidence_changed", contracts.ActionRefresh)
	calls = gaoriReads(checks.Calls(t, binary))
	if len(calls) != before+1 || gaoriFlag(calls[before].Argv, "--repo") != linked {
		t.Fatalf("attempt mismatch did not stop at the linked worktree show: %v", calls[before:])
	}
	request.WorktreeRef = string(first)
	work.Responses["runs show"] = gaoriShow(gaoriRun, gaoriAttempt, strings.Repeat("0", 64))
	checks.Write(t, binary, *state)
	platformStaticError(t, f.remote.invoke(t, request, http.StatusConflict), "excerpt_evidence_changed", contracts.ActionRefresh)
	platformRow(t, f.remote.list(t, "gaori", id), domain.ToolGaori, domain.ToolCompatible)

	work.Responses["runs show"] = gaoriShow(gaoriRun, gaoriAttempt, "")
	checks.Write(t, binary, *state)
	before = len(gaoriReads(checks.Calls(t, binary)))
	legacy, _ := invoke()
	data = podwayJSON[map[string]any](t, legacy.Data)
	if data["digest_status"] != "legacy_unverified" || data["content"] != nil ||
		len(gaoriReads(checks.Calls(t, binary))) != before+1 {
		t.Fatalf("legacy response disclosed or fetched content: %s", legacy.Data)
	}
	f.remote.request(t, platformInvoke, map[string]any{"tool": "gaori", "workspace": id, "worktree_ref": first,
		"operation": "excerpt", "cli": map[string]string{"RunID": gaoriRun, "AttemptID": gaoriAttempt, "FindingID": "failure-1", "excerpt_sha256": "client-digest"}}, 400, nil)

	request.Operation, request.CLI = "runs stats", &clirunner.ReadParams{CommandID: "unit"}
	stats, _ := invoke()
	if podwayJSON[map[string]any](t, stats.Data)["schema"] != "gaori-command-stats.v1" {
		t.Fatalf("stats lost the inner schema: %s", stats.Data)
	}
	request.Operation, request.WorktreeRef = "estimate", ""
	request.CLI.ElapsedMillis = 150
	estimate, _ := invoke()
	calls = gaoriReads(checks.Calls(t, binary))
	last = calls[len(calls)-1]
	if podwayJSON[map[string]any](t, estimate.Data)["elapsed_ms"] != float64(150) || last.Dir != "/" ||
		!slices.Equal(last.Argv, []string{"estimate", "unit", "--elapsed-ms", "150", "--json"}) {
		t.Fatalf("target-less explicit estimate: %s, %+v", estimate.Data, last)
	}
}

func gaoriFirstRun(t *testing.T, data map[string]any) map[string]any {
	t.Helper()
	if rows, ok := data["runs"].([]any); ok && len(rows) != 0 {
		if row, ok := rows[0].(map[string]any); ok {
			return row
		}
	}
	t.Fatalf("missing runs: %+v", data)
	return nil
}

func gaoriReads(calls []checks.Call) []checks.Call {
	return slices.DeleteFunc(calls, func(call checks.Call) bool { return call.Argv[0] == "version" })
}

func gaoriFlag(argv []string, flag string) string {
	if i := slices.Index(argv, flag); i >= 0 && i+1 < len(argv) {
		return argv[i+1]
	}
	return ""
}

func TestCockpitGaoriHandshakePolicy(t *testing.T) {
	f := newPlatform(t)
	id := f.register(t, ".")
	dir := platformSockets(t)
	original := checks.Build(t, dir)
	for _, mode := range []string{"worktree-target", "missing-read", "non-remote-read", "unsupported-schema"} {
		t.Run(mode, func(t *testing.T) {
			binary := filepath.Join(dir, mode)
			if err := os.Link(original, binary); err != nil {
				t.Fatal(err)
			}
			h := checks.Handshake(nil)
			switch mode {
			case "worktree-target":
				h.ReadSchemas[0].Target = new("worktree")
			case "missing-read":
				h.ReadSchemas = h.ReadSchemas[:len(h.ReadSchemas)-1]
			case "non-remote-read":
				h.ReadSchemas[1].Remote = new(false)
			case "unsupported-schema":
				h.ReadSchemas[0].Schema = "gaori.runs-list/v2" // Pin accepts it, Gul has no DTO for it.
			}
			checks.Write(t, binary, checks.Config{Handshake: h})
			savePlatformCLIRegistration(t, f, checks.Registration(binary, f.root), id)
			platformRow(t, f.remote.list(t, "gaori", id), domain.ToolGaori, domain.ToolIncompatible)
			input := router.Request{Tool: domain.ToolGaori, Workspace: id, Operation: "runs list"}
			platformStaticError(t, f.remote.invoke(t, input, 409), "incompatible", contracts.ActionIncompatible)
			calls := checks.Calls(t, binary)
			if len(calls) == 0 || len(gaoriReads(calls)) != 0 {
				t.Fatalf("incompatible declaration got past handshake: %v", calls)
			}
		})
	}
}

func TestCockpitGaoriV0120Incompatible(t *testing.T) {
	binary, set := os.LookupEnv("GUL_E22_GAORI_BIN")
	if !set {
		t.Skip("GUL_E22_GAORI_BIN is unset")
	}
	if !filepath.IsAbs(binary) {
		t.Fatal("GUL_E22_GAORI_BIN must be an absolute path")
	}
	file, err := os.Open(binary)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	hash := sha256.New()
	const expected = "67a25e38cae89e8558bc468904f8042734f78fc1981c66ae0d194067973df2b8"
	if _, err := io.Copy(hash, file); err != nil || hex.EncodeToString(hash.Sum(nil)) != expected {
		t.Fatalf("isolated Gaori v0.1.20 digest mismatch: %v", err)
	}

	f := podwayD50LibraryHost(t)
	platformFixtureGit(t, filepath.Join(f.root, "Workspace"), f.root, "commit", "-q", "--allow-empty", "-m", "Isolated Gaori fixture")
	id := f.register(t, ".")
	home := platformSockets(t)
	savePlatformCLIRegistration(t, f, checks.Registration(binary, home), id)
	platformRow(t, f.remote.list(t, "gaori", id), domain.ToolGaori, domain.ToolIncompatible)
	entry := f.host.cockpitTools.registered[domain.ToolGaori]
	entry.mu.Lock()
	active, registrationErr := entry.cli, entry.err
	entry.mu.Unlock()
	if active != nil || !errors.Is(registrationErr, contracts.ErrIncompatible) {
		t.Fatal("expected Gaori to fail at registration before any read could dispatch")
	}
	platformStaticError(t, f.remote.invoke(t, router.Request{Tool: domain.ToolGaori, Workspace: id, Operation: "runs list"}, 409),
		"incompatible", contracts.ActionIncompatible)

	podway := filepath.Join(f.root, "podway")
	podwayScript(t, podway, contracts.PodwayV0219Digest, false)
	savePlatformCLIRegistration(t, f, podwayRegistration(podway), id)
	inventory := podwayInventory(t, f.remote, id, false)
	status := f.remote.invoke(t, podwayRequest(id, inventory.CurrentWorktreeRef), http.StatusOK)
	if !bytes.Contains(status, []byte("fixture-session")) {
		t.Fatalf("Workflows read: %s", status)
	}
	body := f.desktop.request(t, api.LibraryPrefix+"ReadBootstrap", router.ReaderRequest{
		Workspace: id, Document: fixturerenderer.DocumentID, Version: fixturerenderer.VersionID, Page: "index.html",
	}, http.StatusOK, nil)
	if bootstrap := podwayJSON[router.ReaderBootstrap](t, body); bootstrap.Page != "index.html" || bootstrap.State != "ready" {
		t.Fatalf("Library ReadBootstrap: %s", body)
	}
	platformDolgoraeLifecycle(t, f, id)
	workspaces := new(pb.ListWorkspacesResponse)
	f.local.rpc(t, rpc.WorkspaceServiceListProcedure, &pb.WorkspaceServiceListRequest{}, workspaces)
	if !slices.ContainsFunc(workspaces.GetWorkspaces(), func(row *pb.WorkspaceDetails) bool { return row.GetWorkspaceId() == id }) {
		t.Fatalf("registered Workspace did not survive Gaori rejection: %v", workspaces)
	}
}
