package host

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/clirunner"
	"github.com/rootkernel/gul/internal/cockpit/fanin"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/domain"
	"github.com/rootkernel/gul/test/acceptance/reviews"
)

type mulgaeHarness struct {
	f       *platformFixture
	binary  string
	project string
	id      string
	config  reviews.Config
}

func newMulgaeHarness(t *testing.T) *mulgaeHarness {
	t.Helper()
	f := newPlatform(t)
	project, err := filepath.EvalSymlinks(filepath.Join(f.root, "Workspace"))
	if err != nil {
		t.Fatal(err)
	}
	h := &mulgaeHarness{f: f, project: project, id: f.register(t, ".")}
	h.binary = reviews.Build(t, platformSockets(t))
	h.config = reviews.Config{Handshake: reviews.Handshake(), Projects: map[string]reviews.Project{project: reviews.Scenario(project)}}
	reviews.Write(t, h.binary, h.config)
	return h
}

func (h *mulgaeHarness) respond(t *testing.T, id string, params clirunner.ReadParams, response reviews.Response) {
	t.Helper()
	h.config.Projects[h.project].Responses[reviews.Key(id, params)] = response
	reviews.Write(t, h.binary, h.config)
}

func (h *mulgaeHarness) reads(t *testing.T) int { return len(reviews.Reads(t, h.binary)) }

// mulgaeInvoke paces like platformBrowser.request and also returns headers.
func mulgaeInvoke(t *testing.T, b platformBrowser, in router.Request, status int) (map[string]any, http.Header, []byte) {
	t.Helper()
	if delay := time.Until(*b.mutationAfter); delay > 0 {
		time.Sleep(delay)
	}
	defer func() { *b.mutationAfter = time.Now().Add(600 * time.Millisecond) }()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	resp, err := b.post(ctx, t, platformInvoke, in, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != status {
		t.Fatalf("Invoke %s %s: HTTP %d want %d: %s", in.Tool, in.Operation, resp.StatusCode, status, raw)
	}
	var body map[string]any
	if len(raw) != 0 {
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Fatal(err)
		}
	}
	return body, resp.Header, raw
}

func mulgaeClean(t *testing.T, raw []byte, extra ...string) {
	t.Helper()
	for _, canary := range append(slices.Clone(reviews.Canaries), extra...) {
		if bytes.Contains(raw, []byte(canary)) {
			t.Fatalf("browser data carries %q: %s", canary, raw)
		}
	}
}

func mulgaeRequest(h *mulgaeHarness, id string, params *clirunner.ReadParams) router.Request {
	return router.Request{Tool: domain.ToolMulgae, Operation: id, Workspace: h.id, CLI: params}
}

// mulgaeFrames reads until every source has a matching frame. Sources are
// separate workers, so their frames interleave in any order.
func mulgaeFrames(t *testing.T, stream *platformStream, want map[string]func(fanin.Frame) bool) map[string]fanin.Frame {
	t.Helper()
	got := map[string]fanin.Frame{}
	for len(got) < len(want) {
		frame := stream.next(t)
		if match, ok := want[frame.Source]; ok && match(frame) {
			if _, seen := got[frame.Source]; !seen {
				got[frame.Source] = frame
			}
		}
	}
	return got
}

func anyFrame(fanin.Frame) bool { return true }

func mulgaeErrorCode(body map[string]any) string {
	code, _ := body["code"].(string)
	return code
}

// TestCockpitMulgaeReviews drives the fixture through the full host path:
// Settings, Invoke and Watch on the Mac-local, desktop and remote ingress.
func TestCockpitMulgaeReviews(t *testing.T) {
	h := newMulgaeHarness(t)
	f := h.f
	ingresses := []struct {
		name    string
		browser platformBrowser
		local   bool
	}{{"local", f.local, true}, {"desktop", f.desktop, true}, {"remote", f.remote, false}}

	// Before registration an explicit Watch is unavailable, and the selector
	// rules refuse malformed Watches.
	f.remote.request(t, platformWatch, map[string]any{"tool": "mulgae", "workspace": h.id}, http.StatusServiceUnavailable, nil)
	for _, input := range []map[string]any{
		{"tool": "mulgae"},
		{"tool": "mulgae", "workspace": h.id, "review": "run-1"},
		{"workspace": h.id, "review": reviews.RunA},
		{"tool": "gaori", "workspace": h.id, "review": reviews.RunA},
		{"tool": "mulgae", "workspace": h.id, "worktree_ref": "aq:git:worktree:" + strings.Repeat("a", 64)},
	} {
		f.local.request(t, platformWatch, input, http.StatusBadRequest, nil)
	}

	reg := reviews.Registration(h.binary, map[string]string{"HAEPARI_HOME": filepath.Join(f.root, "haepari")})
	savePlatformCLIRegistration(t, f, reg, h.id)
	platformRow(t, f.remote.list(t, "mulgae", h.id), domain.ToolMulgae, domain.ToolCompatible)

	t.Run("InvokeCanarySweep", func(t *testing.T) { mulgaeInvokeSweep(t, h, ingresses) })
	t.Run("InvokeFaults", func(t *testing.T) { mulgaeInvokeFaults(t, h) })
	t.Run("WatchSweepAndTerminal", func(t *testing.T) { mulgaeWatchSweep(t, h, ingresses) })

	// Every read carries the isolated project root, PATH and HAEPARI_HOME,
	// never a carrier, and nothing was written into the project.
	for _, call := range reviews.Reads(t, h.binary) {
		if n := len(call.Argv); n < 4 || !slices.Equal(call.Argv[n-4:], []string{"--output", "aquarium-json", "--project-root", h.project}) ||
			!slices.Contains(call.Env, "PATH") || !slices.Contains(call.Env, "HAEPARI_HOME") ||
			slices.Contains(call.Env, "HAEPARI_PARENT_CONTEXT") || slices.Contains(call.Env, "HAEPARI_LOCK_GRANT") {
			t.Fatalf("read call %+v", call)
		}
	}
	if _, err := os.Stat(filepath.Join(h.project, ".mulgae")); !os.IsNotExist(err) {
		t.Fatalf("project gained .mulgae: %v", err)
	}
}

func mulgaeInvokeSweep(t *testing.T, h *mulgaeHarness, ingresses []struct {
	name    string
	browser platformBrowser
	local   bool
}) {
	statusA := &clirunner.ReadParams{RunID: reviews.RunA}
	inspectB := &clirunner.ReadParams{RunID: reviews.RunB, PublicationReceipt: reviews.ReceiptB}
	findingsB := &clirunner.ReadParams{RunID: reviews.RunB, PublicationReceipt: reviews.ReceiptB, Severity: "low"}
	before := h.reads(t)
	var observed any
	for i, ingress := range ingresses {
		extra := []string{}
		if !ingress.local {
			extra = append(extra, reviews.LocalOnlyCanary)
		}
		body, _, raw := mulgaeInvoke(t, ingress.browser, mulgaeRequest(h, "runs list", nil), http.StatusOK)
		mulgaeClean(t, raw, extra...)
		if ingress.local != bytes.Contains(raw, []byte(reviews.LocalOnlyCanary)) {
			t.Fatalf("%s runs list reasons: %s", ingress.name, raw)
		}
		data, _ := body["data"].(map[string]any)
		runs, _ := data["runs"].([]any)
		page, _ := body["page"].(map[string]any)
		if len(runs) != 3 || data["omitted_count"] != float64(2) || page["next_cursor"] != reviews.RunsCursor ||
			body["local_ingress"] != ingress.local || body["observed_at"] == nil {
			t.Fatalf("%s runs list: %s", ingress.name, raw)
		}
		if refs, _ := runs[1].(map[string]any)["context_refs"].([]any); len(refs) != 16 {
			t.Fatalf("%s context refs: %v", ingress.name, refs)
		}
		body, _, raw = mulgaeInvoke(t, ingress.browser, mulgaeRequest(h, "status", statusA), http.StatusOK)
		mulgaeClean(t, raw, extra...)
		if ingress.local != bytes.Contains(raw, []byte(reviews.LocalOnlyCanary)) || body["data"].(map[string]any)["publication_receipt"] != nil {
			t.Fatalf("%s status reasons: %s", ingress.name, raw)
		}
		// One floor across ingresses: the same observed_at, each its own DTO.
		if i == 0 {
			observed = body["observed_at"]
		} else if body["observed_at"] != observed {
			t.Fatalf("%s status was read again: %v vs %v", ingress.name, body["observed_at"], observed)
		}
		body, _, raw = mulgaeInvoke(t, ingress.browser, mulgaeRequest(h, "status", &clirunner.ReadParams{RunID: reviews.RunB}), http.StatusOK)
		if body["data"].(map[string]any)["publication_receipt"] != reviews.ReceiptB {
			t.Fatalf("%s status receipt: %s", ingress.name, raw)
		}
		mulgaeClean(t, raw, extra...)
		for _, read := range []struct {
			id     string
			params *clirunner.ReadParams
		}{{"inspect", inspectB}, {"findings", findingsB}} {
			body, _, raw = mulgaeInvoke(t, ingress.browser, mulgaeRequest(h, read.id, read.params), http.StatusOK)
			mulgaeClean(t, raw, extra...)
			findings, _ := body["data"].(map[string]any)["findings"].([]any)
			if len(findings) != 3 || findings[0].(map[string]any)["title"] != "<img src=x onerror=alert(1)>" ||
				findings[1].(map[string]any)["title"] != nil || findings[2].(map[string]any)["title"] != nil {
				t.Fatalf("%s %s findings: %s", ingress.name, read.id, raw)
			}
		}
	}
	// Five reads served three ingresses: floors and the receipt cache.
	if got := h.reads(t) - before; got != 5 {
		t.Fatalf("summary sweep made %d native reads, want 5", got)
	}
	// Content is redacted with its prose kept, and stays on the Mac.
	before = h.reads(t)
	f001 := &clirunner.ReadParams{RunID: reviews.RunB, FindingID: "F001", PublicationReceipt: reviews.ReceiptB}
	for _, b := range []platformBrowser{h.f.local, h.f.desktop} {
		body, _, raw := mulgaeInvoke(t, b, mulgaeRequest(h, "read-finding", f001), http.StatusOK)
		mulgaeClean(t, raw)
		content, _ := body["data"].(map[string]any)["content"].(string)
		if !strings.HasPrefix(content, "Check ") || !strings.Contains(content, "[redacted]") {
			t.Fatalf("content: %s", raw)
		}
	}
	report := &clirunner.ReadParams{RunID: reviews.RunB, Role: "security", PublicationReceipt: reviews.ReceiptB}
	body, _, raw := mulgaeInvoke(t, h.f.local, mulgaeRequest(h, "read-report", report), http.StatusOK)
	mulgaeClean(t, raw)
	if content, _ := body["data"].(map[string]any)["content"].(string); !strings.HasSuffix(content, "before release. Header token: [redacted] was logged.") {
		t.Fatalf("report content: %s", raw)
	}
	mulgaeInvoke(t, h.f.remote, mulgaeRequest(h, "read-finding", f001), http.StatusForbidden)
	if got := h.reads(t) - before; got != 2 {
		t.Fatalf("content reads made %d native reads, want 2", got)
	}
	// Selector refusals never reach the producer.
	before = h.reads(t)
	for _, in := range []router.Request{
		mulgaeRequest(h, "inspect", &clirunner.ReadParams{RunID: reviews.RunB}),
		mulgaeRequest(h, "read-finding", &clirunner.ReadParams{RunID: reviews.RunB, FindingID: "F001"}),
		mulgaeRequest(h, "runs list", &clirunner.ReadParams{ContextRef: "aq:haepari:grant:canary"}),
		mulgaeRequest(h, "findings", &clirunner.ReadParams{RunID: reviews.RunB, PublicationReceipt: reviews.ReceiptB}),
		mulgaeRequest(h, "runs list", &clirunner.ReadParams{Limit: 101}),
		{Tool: domain.ToolMulgae, Operation: "runs list"},
		{Tool: domain.ToolMulgae, Operation: "runs list", Workspace: h.id, WorktreeRef: "aq:git:worktree:" + strings.Repeat("a", 64)},
	} {
		mulgaeInvoke(t, h.f.local, in, http.StatusBadRequest)
	}
	if h.reads(t) != before {
		t.Fatal("a refused selector reached Mulgae")
	}
}

func mulgaeInvokeFaults(t *testing.T, h *mulgaeHarness) {
	f := h.f
	before := h.reads(t)
	body, _, _ := mulgaeInvoke(t, f.remote, mulgaeRequest(h, "status", &clirunner.ReadParams{RunID: reviews.RunConfig}), http.StatusBadGateway)
	if mulgaeErrorCode(body) != "configuration_rejected" || body["class"] != "fix_request" {
		t.Fatalf("configuration_rejected: %v", body)
	}
	body, _, _ = mulgaeInvoke(t, f.local, mulgaeRequest(h, "status", &clirunner.ReadParams{RunID: reviews.RunSecurity}), http.StatusBadGateway)
	if mulgaeErrorCode(body) != "security_rejected" || body["class"] != "operator_repair" {
		t.Fatalf("security_rejected: %v", body)
	}
	// A failed attempt is floored: 429 with Retry-After and zero calls.
	unavailable := mulgaeRequest(h, "status", &clirunner.ReadParams{RunID: reviews.RunUnavailable})
	mulgaeInvoke(t, f.local, unavailable, http.StatusBadGateway)
	body, header, _ := mulgaeInvoke(t, f.remote, unavailable, http.StatusTooManyRequests)
	if mulgaeErrorCode(body) != "mulgae_cadence" || header.Get("Retry-After") != "10" {
		t.Fatalf("cadence: %v %v", body, header)
	}
	// A receipt mismatch is never cached and its argv is floored.
	mismatch := mulgaeRequest(h, "inspect", &clirunner.ReadParams{RunID: reviews.RunB, PublicationReceipt: reviews.ReceiptA})
	body, _, _ = mulgaeInvoke(t, f.local, mismatch, http.StatusBadGateway)
	if mulgaeErrorCode(body) != "publication_receipt_mismatch" || body["class"] != "refresh" {
		t.Fatalf("receipt mismatch: %v", body)
	}
	mulgaeInvoke(t, f.local, mismatch, http.StatusTooManyRequests)
	binding := mulgaeRequest(h, "inspect", &clirunner.ReadParams{RunID: reviews.RunB, ProjectBinding: reviews.WrongBinding, PublicationReceipt: reviews.ReceiptB})
	body, _, _ = mulgaeInvoke(t, f.desktop, binding, http.StatusBadGateway)
	if mulgaeErrorCode(body) != "project_binding_mismatch" || body["class"] != "refresh" {
		t.Fatalf("binding mismatch: %v", body)
	}
	if got := h.reads(t) - before; got != 5 {
		t.Fatalf("fault sweep made %d native reads, want 5", got)
	}
	h.f.clock.advance(10 * time.Second)
	mulgaeInvoke(t, f.local, unavailable, http.StatusBadGateway)
	if got := h.reads(t) - before; got != 6 {
		t.Fatal("the floor did not end after 10 s")
	}
}

func mulgaeWatchSweep(t *testing.T, h *mulgaeHarness, ingresses []struct {
	name    string
	browser platformBrowser
	local   bool
}) {
	f := h.f
	// Leave the floors from the Invoke sweep behind.
	f.clock.advance(30 * time.Second)
	streams := make([]*platformStream, len(ingresses))
	for i, ingress := range ingresses {
		stream := ingress.browser.openCockpitWatch(t, map[string]any{"tool": "mulgae", "workspace": h.id, "review": reviews.RunA, "focus": "focused"}, 30*time.Second)
		stream.forbid = slices.Clone(reviews.Canaries)
		if !ingress.local {
			stream.forbid = append(stream.forbid, reviews.LocalOnlyCanary)
		}
		streams[i] = stream
	}
	// A second review waits behind the single-review gate.
	waiting := f.local.openCockpitWatch(t, map[string]any{"tool": "mulgae", "workspace": h.id, "review": reviews.RunB, "focus": "focused"}, 30*time.Second)
	waiting.forbid = reviews.Canaries
	for i, stream := range streams {
		frames := mulgaeFrames(t, stream, map[string]func(fanin.Frame) bool{"mulgae.runs": anyFrame, "mulgae.status": anyFrame})
		runs, status := frames["mulgae.runs"], frames["mulgae.status"]
		if runs.State != "current" || runs.ObservedAt == nil || status.State != "current" || status.Data["run_state"] != "running" ||
			status.ObservedAt == nil {
			t.Fatalf("%s initial frames %+v %+v", ingresses[i].name, runs, status)
		}
	}
	if busy := waiting.until(t, func(frame fanin.Frame) bool { return frame.Source == "mulgae.status" }); busy.State != "busy" || busy.Data != nil {
		t.Fatalf("gated review %+v", busy)
	}
	before := h.reads(t)
	// The run completes: one status read, then one fetch per terminal read.
	h.respond(t, "status", clirunner.ReadParams{RunID: reviews.RunA}, reviews.StatusA("completed"))
	f.clock.advance(10 * time.Second)
	terminalFrames := map[string]func(fanin.Frame) bool{
		"mulgae.status":   func(frame fanin.Frame) bool { return frame.Data["run_state"] == "completed" },
		"mulgae.inspect":  anyFrame,
		"mulgae.findings": anyFrame,
	}
	for i, stream := range streams {
		frames := mulgaeFrames(t, stream, terminalFrames)
		if status := frames["mulgae.status"]; status.Data["publication_receipt"] != reviews.ReceiptA {
			t.Fatalf("%s terminal status %+v", ingresses[i].name, status)
		}
		for _, source := range []string{"mulgae.inspect", "mulgae.findings"} {
			if frame := frames[source]; frame.Type != "event" || frame.Data == nil || frame.Data["run_id"] != reviews.RunA && source == "mulgae.inspect" {
				t.Fatalf("%s terminal frame %+v", ingresses[i].name, frame)
			}
		}
	}
	terminal := reviews.Reads(t, h.binary)[before:]
	var receipts int
	for _, call := range terminal {
		if slices.Contains(call.Argv, reviews.ReceiptA) {
			receipts++
		}
	}
	if len(terminal) < 3 || receipts != 2 {
		t.Fatalf("terminal reads %d with %d receipt reads", len(terminal), receipts)
	}
	// The gate frees: the waiting review starts and replaces busy.
	admitted := waiting.until(t, func(frame fanin.Frame) bool { return frame.Source == "mulgae.status" })
	if admitted.State != "current" || admitted.ObservedAt == nil {
		t.Fatalf("admitted review %+v", admitted)
	}
	// Its sole viewer leaves and reconnects inside the 10 s floor: the same
	// snapshot, and no native status read. Local and desktop share one
	// session budget of three streams.
	before = h.reads(t)
	waiting.close()
	again := f.local.openCockpitWatch(t, map[string]any{"tool": "mulgae", "workspace": h.id, "review": reviews.RunB, "focus": "focused"}, 30*time.Second)
	again.forbid = reviews.Canaries
	if frame := mulgaeFrames(t, again, map[string]func(fanin.Frame) bool{"mulgae.status": anyFrame})["mulgae.status"]; frame.State != "current" ||
		frame.ObservedAt == nil || !frame.ObservedAt.Equal(*admitted.ObservedAt) || frame.Data["run_id"] != reviews.RunB {
		t.Fatalf("reconnected review %+v, first %+v", frame, admitted)
	}
	for _, call := range reviews.Reads(t, h.binary)[before:] {
		if slices.Contains(call.Argv, reviews.RunB) {
			t.Fatalf("reconnect inside the floor read run B again: %v", call.Argv)
		}
	}
	again.close()
	// A late remote viewer gets the terminal reads from the cache.
	before = h.reads(t)
	late := f.remote.openCockpitWatch(t, map[string]any{"tool": "mulgae", "workspace": h.id, "review": reviews.RunA, "focus": "focused"}, 30*time.Second)
	late.forbid = append(slices.Clone(reviews.Canaries), reviews.LocalOnlyCanary)
	mulgaeFrames(t, late, terminalFrames)
	// The explicit Invoke with the prefetch parameters is a cache hit.
	mulgaeInvoke(t, f.remote, mulgaeRequest(h, "inspect", &clirunner.ReadParams{RunID: reviews.RunA, PublicationReceipt: reviews.ReceiptA}), http.StatusOK)
	for _, call := range reviews.Reads(t, h.binary)[before:] {
		if slices.Contains(call.Argv, reviews.ReceiptA) || slices.Contains(call.Argv, reviews.RunA) {
			t.Fatalf("late viewer or Invoke re-read run A: %v", call.Argv)
		}
	}
	late.close()

	// A persistent outage after data keeps the snapshot as stale.
	h.respond(t, "runs list", clirunner.ReadParams{}, reviews.ErrorResponse("artifact_unavailable"))
	f.clock.advance(30 * time.Second)
	for i, stream := range streams {
		stale := stream.until(t, func(frame fanin.Frame) bool { return frame.Source == "mulgae.runs" && frame.State != "current" })
		if stale.State != "stale" || stale.Data == nil || stale.Error == nil || stale.Error.Code != "artifact_unavailable" {
			t.Fatalf("%s stale frame %+v", ingresses[i].name, stale)
		}
	}
	// A per-run outcome stops only that status node.
	rejected := f.remote.openCockpitWatch(t, map[string]any{"tool": "mulgae", "workspace": h.id, "review": reviews.RunConfig, "focus": "focused"}, 30*time.Second)
	if frame := rejected.until(t, func(frame fanin.Frame) bool { return frame.Source == "mulgae.status" }); frame.State != "unavailable" ||
		frame.Error == nil || frame.Error.Code != "configuration_rejected" {
		t.Fatalf("rejected run frame %+v", frame)
	}
	rejected.close()
	platformRow(t, f.remote.list(t, "mulgae", h.id), domain.ToolMulgae, domain.ToolCompatible)

	// A contract mismatch quarantines the tool and marks it incompatible.
	h.respond(t, "runs list", clirunner.ReadParams{}, reviews.Negative("missing-omitted"))
	f.clock.advance(time.Minute)
	streams[2].until(t, func(frame fanin.Frame) bool { return frame.Type == "incompatible" && frame.Tool == domain.ToolMulgae })
	f.clock.advance(time.Minute)
	mulgaeInvoke(t, f.local, mulgaeRequest(h, "runs list", nil), http.StatusConflict)
	platformRow(t, f.remote.list(t, "mulgae", h.id), domain.ToolMulgae, domain.ToolIncompatible)
}

// TestCockpitMulgaeLegacyRowsIncompatible proves that a stored PATH-less or
// --contract row loads but makes only Mulgae incompatible on every surface.
func TestCockpitMulgaeLegacyRowsIncompatible(t *testing.T) {
	h := newMulgaeHarness(t)
	f := h.f
	valid := reviews.Registration(h.binary, nil)
	sorage := f.sorage.registration(true)
	sorage.WorkspaceIds = []string{h.id}
	f.desktop.save(t, sorage)
	for name, change := range map[string]func(*domain.ToolRegistration){
		"PATH-less": func(r *domain.ToolRegistration) { r.CLI.Environment = nil },
		"contract":  func(r *domain.ToolRegistration) { r.CLI.HandshakeArgv = []string{"version", "--contract", "--json"} },
	} {
		t.Run(name, func(t *testing.T) {
			reg := valid.Clone()
			change(&reg)
			savePlatformCLIRegistration(t, f, reg, h.id)
			platformRow(t, f.remote.list(t, "mulgae", h.id), domain.ToolMulgae, domain.ToolIncompatible)
			mulgaeInvoke(t, f.local, mulgaeRequest(h, "runs list", nil), http.StatusConflict)
			f.remote.request(t, platformWatch, map[string]any{"tool": "mulgae", "workspace": h.id}, http.StatusConflict, nil)
			mulgaeWildcardHealthy(t, f, h.id)
			if h.reads(t) != 0 {
				t.Fatalf("a legacy row reached a read: %v", reviews.Reads(t, h.binary))
			}
		})
	}
	// Remote-off and excluded registrations are unavailable to an explicit Watch.
	off := valid.Clone()
	off.Remote = false
	savePlatformCLIRegistration(t, f, off, h.id)
	f.remote.request(t, platformWatch, map[string]any{"tool": "mulgae", "workspace": h.id}, http.StatusServiceUnavailable, nil)
}
