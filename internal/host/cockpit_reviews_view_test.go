package host

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/clirunner"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/fanin"
	"github.com/rootkernel/gul/internal/domain"
	"github.com/rootkernel/gul/test/acceptance/reviews"
)

var updateReviewsFrames = flag.Bool("update-reviews-frames", false,
	"rewrite test/acceptance/reviews/testdata/watch-frames.json from the host path")

// reviewsFramesFile is the golden Watch record the Reviews view tests replay
// (frontend/src/reviews-watch.test.ts).
var reviewsFramesFile = filepath.Join("..", "..", "test", "acceptance", "reviews", "testdata", "watch-frames.json")

// reviewsViewRequestsFile holds every Invoke body the Reviews builders emit.
var reviewsViewRequestsFile = filepath.Join("..", "..", "test", "acceptance", "reviews", "testdata", "view-requests.json")

type reviewsGoldenStream struct {
	Name     string           `json:"name"`
	Runs     []map[string]any `json:"runs"`
	Status   []map[string]any `json:"status,omitempty"`
	Terminal []map[string]any `json:"terminal,omitempty"`
}

type reviewsGoldenCase struct {
	Name    string                `json:"name"`
	Streams []reviewsGoldenStream `json:"streams"`
}

type reviewsGoldenFrames struct {
	Schema string              `json:"schema"`
	Cases  []reviewsGoldenCase `json:"cases"`
}

// The project ref is discovered from a temporary repository, so the record
// names it by a fixed placeholder.
var reviewsProjectRef = regexp.MustCompile(`aq:git:repo:[0-9a-f]{64}`)

// reviewsWatch records one subscription's frames, one sequence per source:
// runs (with ready, resync and incompatible), status and terminal events.
type reviewsWatch struct {
	name     string
	stream   *platformStream
	frames   chan haepariFrame
	runs     []map[string]any
	status   []map[string]any
	terminal []map[string]any
	received []fanin.Frame
	clock    *platformClock
	deadline time.Time
}

func openReviewsWatch(t *testing.T, b platformBrowser, name string, input map[string]any, forbid []string, deadline time.Time,
	clock *platformClock) *reviewsWatch {
	t.Helper()
	input["focus"] = "focused"
	stream := b.openCockpitWatch(t, input, 60*time.Second)
	w := &reviewsWatch{name: name, stream: stream, frames: make(chan haepariFrame, 1024), clock: clock, deadline: deadline}
	w.record(map[string]any{"type": "ready", "subscription": stream.id})
	go func() {
		defer close(w.frames)
		for {
			var raw json.RawMessage
			if err := stream.decode.Decode(&raw); err != nil {
				return
			}
			for _, canary := range forbid {
				if bytes.Contains(raw, []byte(canary)) {
					// Reported by until; the raw frame carries the canary.
					w.frames <- haepariFrame{fanin.Frame{Type: "forbidden:" + canary}, raw}
					return
				}
			}
			var frame fanin.Frame
			if json.Unmarshal(raw, &frame) != nil {
				return
			}
			w.frames <- haepariFrame{frame, raw}
		}
	}()
	return w
}

func (w *reviewsWatch) record(frame map[string]any) {
	cursor, hasCursor := frame["cursor"]
	delete(frame, "cursor")
	// Only the live-loss frame records the missing cursor: a replayed or
	// rebuilt snapshot also has none, depending on when a subscriber joins.
	errorDoc, _ := frame["error"].(map[string]any)
	if frame["type"] == "snapshot" && (!hasCursor || cursor == "") && errorDoc != nil && errorDoc["code"] == fanin.BindingLost {
		frame["cursor_present"] = false
	}
	raw, _ := json.Marshal(normalizeGolden(frame))
	raw = reviewsProjectRef.ReplaceAll(raw, []byte("aq:git:repo:<project>"))
	var normalized map[string]any
	_ = json.Unmarshal(raw, &normalized)
	if normalized["type"] == "resync" {
		delete(normalized, "source")
	}
	target := &w.runs
	switch normalized["source"] {
	case "mulgae.status":
		target = &w.status
	case "mulgae.inspect", "mulgae.findings":
		target = &w.terminal
	}
	if n := len(*target); n > 0 && reflect.DeepEqual((*target)[n-1], normalized) {
		return
	}
	*target = append(*target, normalized)
}

func (w *reviewsWatch) until(t *testing.T, what string, match func(fanin.Frame) bool) fanin.Frame {
	t.Helper()
	deadline := time.NewTimer(time.Until(w.deadline))
	defer deadline.Stop()
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case item, ok := <-w.frames:
			if !ok {
				t.Fatalf("%s: Watch closed before %s", w.name, what)
			}
			if strings.HasPrefix(item.frame.Type, "forbidden:") {
				t.Fatalf("%s: frame carries %q: %s", w.name, strings.TrimPrefix(item.frame.Type, "forbidden:"), item.raw)
			}
			var frame map[string]any
			if err := json.Unmarshal(item.raw, &frame); err != nil {
				t.Fatal(err)
			}
			w.record(frame)
			w.received = append(w.received, item.frame)
			if match(item.frame) {
				return item.frame
			}
		case <-tick.C:
			if w.clock != nil {
				w.clock.advance(time.Second)
			}
		case <-deadline.C:
			t.Fatalf("%s: no %s frame within the case budget", w.name, what)
		}
	}
}

func (w *reviewsWatch) saw(t *testing.T, what string, match func(fanin.Frame) bool) fanin.Frame {
	t.Helper()
	if i := slices.IndexFunc(w.received, match); i >= 0 {
		return w.received[i]
	}
	return w.until(t, what, match)
}

func (w *reviewsWatch) result() reviewsGoldenStream {
	w.stream.close()
	return reviewsGoldenStream{Name: w.name, Runs: w.runs, Status: w.status, Terminal: w.terminal}
}

func reviewsSource(source, state string) func(fanin.Frame) bool {
	return func(frame fanin.Frame) bool {
		return frame.Tool == domain.ToolMulgae && frame.Source == source && frame.Type == "snapshot" && (state == "" || frame.State == state)
	}
}

func reviewsEvent(source string) func(fanin.Frame) bool {
	return func(frame fanin.Frame) bool {
		return frame.Tool == domain.ToolMulgae && frame.Source == source && frame.Type == "event" && frame.State == "current"
	}
}

func reviewsResync(frame fanin.Frame) bool {
	return frame.Type == "resync" && frame.Tool == domain.ToolMulgae
}

func reviewsQuarantine(frame fanin.Frame) bool {
	return frame.Type == "incompatible" && frame.Tool == domain.ToolMulgae
}

func reviewsLoss(state string) func(fanin.Frame) bool {
	return func(frame fanin.Frame) bool {
		return reviewsSource("mulgae.runs", state)(frame) && frame.Error != nil && frame.Error.Code == fanin.BindingLost
	}
}

// reviewsHost is one fresh host with Mulgae registered for the harness
// Workspace: no receipt cache, gate holder, stopped node or floor is shared.
func reviewsHost(t *testing.T) (*mulgaeHarness, domain.ToolRegistration) {
	t.Helper()
	h := newMulgaeHarness(t)
	reg := reviews.Registration(h.binary, map[string]string{"HAEPARI_HOME": filepath.Join(h.f.root, "haepari")})
	savePlatformCLIRegistration(t, h.f, reg, h.id)
	platformRow(t, h.f.remote.list(t, "mulgae", h.id), domain.ToolMulgae, domain.ToolCompatible)
	return h, reg
}

func reviewsForbid(local bool) []string {
	if local {
		return slices.Clone(reviews.Canaries)
	}
	return append(slices.Clone(reviews.Canaries), reviews.LocalOnlyCanary)
}

func reviewsCalls(t *testing.T, h *mulgaeHarness, args ...string) int {
	t.Helper()
	n := 0
	for _, call := range reviews.Reads(t, h.binary) {
		if !slices.ContainsFunc(args, func(arg string) bool { return !slices.Contains(call.Argv, arg) }) {
			n++
		}
	}
	return n
}

// TestCockpitReviewsWatchFrames records the Mulgae Watch frames the Reviews
// view consumes through the host, fan-in and the fixture (PLAN §3.2 G). Each
// group runs on its own host in the listed order; the fake CockpitClock
// drives floors and backoff.
func TestCockpitReviewsWatchFrames(t *testing.T) {
	type step func(t *testing.T, h *mulgaeHarness, reg domain.ToolRegistration, deadline time.Time) []reviewsGoldenStream
	type namedStep struct {
		name string
		run  step
	}
	runsOnly := func(h *mulgaeHarness) map[string]any { return map[string]any{"tool": "mulgae", "workspace": h.id} }
	review := func(h *mulgaeHarness, run string) map[string]any {
		return map[string]any{"tool": "mulgae", "workspace": h.id, "review": run}
	}
	groups := [][]namedStep{
		// R (runs).
		{
			{"fresh-subscribe", func(t *testing.T, h *mulgaeHarness, _ domain.ToolRegistration, deadline time.Time) []reviewsGoldenStream {
				w := openReviewsWatch(t, h.f.remote, "fresh", runsOnly(h), reviewsForbid(false), deadline, nil)
				w.until(t, "runs current", reviewsSource("mulgae.runs", "current"))
				return []reviewsGoldenStream{w.result()}
			}},
			{"runs-outage-recovery", func(t *testing.T, h *mulgaeHarness, _ domain.ToolRegistration, deadline time.Time) []reviewsGoldenStream {
				w := openReviewsWatch(t, h.f.remote, "outage", runsOnly(h), reviewsForbid(false), deadline, h.f.clock)
				w.until(t, "runs current", reviewsSource("mulgae.runs", "current"))
				success := h.config.Projects[h.project].Responses[reviews.Key("runs list", clirunner.ReadParams{})]
				h.respond(t, "runs list", clirunner.ReadParams{}, reviews.ErrorResponse("artifact_unavailable"))
				stale := w.until(t, "runs stale", reviewsSource("mulgae.runs", "stale"))
				if stale.Data == nil || stale.Error == nil || stale.Error.Code != "artifact_unavailable" || stale.Error.Class != contracts.ActionUnavailable {
					t.Fatalf("stale frame %+v", stale)
				}
				h.respond(t, "runs list", clirunner.ReadParams{}, success)
				w.until(t, "recovered runs current", reviewsSource("mulgae.runs", "current"))
				return []reviewsGoldenStream{w.result()}
			}},
			{"runs-empty", func(t *testing.T, h *mulgaeHarness, _ domain.ToolRegistration, deadline time.Time) []reviewsGoldenStream {
				emptyRev := "sha256:" + strings.Repeat("3", 64)
				empty := reviews.Response{Stdout: reviews.Envelope("mulgae.runs-list/v1", emptyRev,
					map[string]any{"project_binding": reviews.ProjectBinding, "revision": emptyRev, "next_cursor": nil, "omitted_count": 0, "runs": []any{}, "reasons": []any{}}, nil)}
				h.respond(t, "runs list", clirunner.ReadParams{}, empty)
				h.f.clock.advance(30 * time.Second)
				w := openReviewsWatch(t, h.f.remote, "empty", runsOnly(h), reviewsForbid(false), deadline, h.f.clock)
				// An empty page is a current snapshot with no rows; state empty
				// comes only from a tool error of class empty.
				w.until(t, "empty runs page", func(frame fanin.Frame) bool {
					runs, ok := frame.Data["runs"].([]any)
					return reviewsSource("mulgae.runs", "current")(frame) && ok && len(runs) == 0
				})
				h.respond(t, "runs list", clirunner.ReadParams{}, reviews.Scenario(h.project).Responses[reviews.Key("runs list", clirunner.ReadParams{})])
				w.until(t, "runs current", func(frame fanin.Frame) bool {
					runs, _ := frame.Data["runs"].([]any)
					return reviewsSource("mulgae.runs", "current")(frame) && len(runs) == 3
				})
				return []reviewsGoldenStream{w.result()}
			}},
			{"runs-quarantine", func(t *testing.T, h *mulgaeHarness, _ domain.ToolRegistration, deadline time.Time) []reviewsGoldenStream {
				w := openReviewsWatch(t, h.f.remote, "quarantine", runsOnly(h), reviewsForbid(false), deadline, h.f.clock)
				w.until(t, "runs current", reviewsSource("mulgae.runs", "current"))
				h.respond(t, "runs list", clirunner.ReadParams{}, reviews.Negative("missing-omitted"))
				w.until(t, "quarantine", reviewsQuarantine)
				return []reviewsGoldenStream{w.result()}
			}},
		},
		// S1 (status and gate), with a remote subscriber alongside (rv1 N2a).
		{
			{"status-gate-terminal", func(t *testing.T, h *mulgaeHarness, _ domain.ToolRegistration, deadline time.Time) []reviewsGoldenStream {
				local := openReviewsWatch(t, h.f.local, "local", review(h, reviews.RunA), reviewsForbid(true), deadline, nil)
				remote := openReviewsWatch(t, h.f.remote, "remote", review(h, reviews.RunA), reviewsForbid(false), deadline, nil)
				for _, w := range []*reviewsWatch{local, remote} {
					if status := w.until(t, "running status", reviewsSource("mulgae.status", "current")); status.Data["run_state"] != "running" {
						t.Fatalf("%s status %+v", w.name, status)
					}
					w.saw(t, "runs current", reviewsSource("mulgae.runs", "current"))
				}
				reasonCodes := func(frame fanin.Frame) (codes []string, messages int) {
					items, _ := frame.Data["reasons"].([]any)
					for _, item := range items {
						reason, _ := item.(map[string]any)
						code, _ := reason["code"].(string)
						codes = append(codes, code)
						if _, ok := reason["message"]; ok {
							messages++
						}
					}
					return codes, messages
				}
				if codes, messages := reasonCodes(remote.saw(t, "remote status", reviewsSource("mulgae.status", "current"))); !slices.Contains(codes, "provider_login") || messages != 0 {
					t.Fatalf("remote status reasons %v with %d messages", codes, messages)
				}
				if codes, messages := reasonCodes(local.saw(t, "local status", reviewsSource("mulgae.status", "current"))); !slices.Contains(codes, "provider_login") || messages != 1 {
					t.Fatalf("local status reasons %v with %d messages", codes, messages)
				}
				// A second review waits behind RunA's gate before RunA completes.
				gated := openReviewsWatch(t, h.f.desktop, "gated", review(h, reviews.RunB), reviewsForbid(true), deadline, nil)
				if busy := gated.until(t, "gate busy", reviewsSource("mulgae.status", "")); busy.State != "busy" || busy.Data != nil || busy.Error != nil {
					t.Fatalf("gated status %+v", busy)
				}
				h.respond(t, "status", clirunner.ReadParams{RunID: reviews.RunA}, reviews.StatusA("completed"))
				h.f.clock.advance(10 * time.Second)
				for _, w := range []*reviewsWatch{local, remote} {
					terminal := w.until(t, "terminal status", func(frame fanin.Frame) bool {
						return reviewsSource("mulgae.status", "current")(frame) && frame.Data["run_state"] == "completed"
					})
					if terminal.Data["publication_receipt"] != reviews.ReceiptA {
						t.Fatalf("%s terminal status %+v", w.name, terminal)
					}
					w.saw(t, "inspect event", reviewsEvent("mulgae.inspect"))
					w.saw(t, "findings event", reviewsEvent("mulgae.findings"))
				}
				if admitted := gated.until(t, "admitted", reviewsSource("mulgae.status", "")); admitted.State != "current" || admitted.Data["run_id"] != reviews.RunB {
					t.Fatalf("admitted review %+v", admitted)
				}
				return []reviewsGoldenStream{local.result(), remote.result(), gated.result()}
			}},
			{"late-terminal", func(t *testing.T, h *mulgaeHarness, _ domain.ToolRegistration, deadline time.Time) []reviewsGoldenStream {
				inspects, findings := reviewsCalls(t, h, "inspect", reviews.ReceiptA), reviewsCalls(t, h, "findings", reviews.ReceiptA)
				w := openReviewsWatch(t, h.f.remote, "late", review(h, reviews.RunA), reviewsForbid(false), deadline, nil)
				w.until(t, "late inspect", reviewsEvent("mulgae.inspect"))
				w.saw(t, "late findings", reviewsEvent("mulgae.findings"))
				w.saw(t, "terminal status", reviewsSource("mulgae.status", "current"))
				w.saw(t, "runs current", reviewsSource("mulgae.runs", "current"))
				if reviewsCalls(t, h, "inspect", reviews.ReceiptA) != inspects || reviewsCalls(t, h, "findings", reviews.ReceiptA) != findings {
					t.Fatal("the late subscriber re-read the terminal reads")
				}
				return []reviewsGoldenStream{w.result()}
			}},
		},
		// S2 (visibility).
		{
			{"visibility-terminal", func(t *testing.T, h *mulgaeHarness, _ domain.ToolRegistration, deadline time.Time) []reviewsGoldenStream {
				w := openReviewsWatch(t, h.f.remote, "rebuild", review(h, reviews.RunA), reviewsForbid(false), deadline, nil)
				w.until(t, "running status", reviewsSource("mulgae.status", "current"))
				w.saw(t, "runs current", reviewsSource("mulgae.runs", "current"))
				h.f.remote.focus(t, w.stream, fanin.Hidden)
				h.respond(t, "status", clirunner.ReadParams{RunID: reviews.RunA}, reviews.StatusA("completed"))
				h.f.clock.advance(10 * time.Second)
				h.f.remote.focus(t, w.stream, fanin.Visible)
				w.until(t, "terminal status", func(frame fanin.Frame) bool {
					return reviewsSource("mulgae.status", "current")(frame) && frame.Data["run_state"] == "completed"
				})
				w.saw(t, "inspect event", reviewsEvent("mulgae.inspect"))
				w.saw(t, "findings event", reviewsEvent("mulgae.findings"))
				return []reviewsGoldenStream{w.result()}
			}},
		},
		// P (per-run outcomes): sequential subscriptions, each closed first.
		{
			{"per-run-outcomes", func(t *testing.T, h *mulgaeHarness, _ domain.ToolRegistration, deadline time.Time) []reviewsGoldenStream {
				var streams []reviewsGoldenStream
				rejected := openReviewsWatch(t, h.f.remote, "run-config", review(h, reviews.RunConfig), reviewsForbid(false), deadline, nil)
				if frame := rejected.until(t, "fix_request", reviewsSource("mulgae.status", "")); frame.State != "unavailable" ||
					frame.Error == nil || frame.Error.Code != "configuration_rejected" || frame.Error.Class != contracts.ActionFixRequest {
					t.Fatalf("rejected run %+v", frame)
				}
				rejected.saw(t, "runs current", reviewsSource("mulgae.runs", "current"))
				streams = append(streams, rejected.result())
				security := openReviewsWatch(t, h.f.remote, "run-security", review(h, reviews.RunSecurity), reviewsForbid(false), deadline, nil)
				if frame := security.until(t, "operator_repair", reviewsSource("mulgae.status", "")); frame.State != "unavailable" ||
					frame.Error == nil || frame.Error.Code != "security_rejected" || frame.Error.Class != contracts.ActionOperatorRepair {
					t.Fatalf("security run %+v", frame)
				}
				security.saw(t, "runs current", reviewsSource("mulgae.runs", "current"))
				streams = append(streams, security.result())
				before := reviewsCalls(t, h, "status", reviews.RunUnavailable)
				unavailable := openReviewsWatch(t, h.f.remote, "run-unavailable", review(h, reviews.RunUnavailable), reviewsForbid(false), deadline, h.f.clock)
				if frame := unavailable.until(t, "unavailable", reviewsSource("mulgae.status", "")); frame.State != "unavailable" ||
					frame.Error == nil || frame.Error.Code != "artifact_unavailable" || frame.Error.Class != contracts.ActionUnavailable {
					t.Fatalf("unavailable run %+v", frame)
				}
				// The node keeps polling with backoff.
				platformEventually(t, func() bool {
					h.f.clock.advance(time.Second)
					return reviewsCalls(t, h, "status", reviews.RunUnavailable) >= before+2
				})
				unavailable.saw(t, "runs current", reviewsSource("mulgae.runs", "current"))
				streams = append(streams, unavailable.result())
				return streams
			}},
		},
		// E (registration).
		{
			{"registration-resync", func(t *testing.T, h *mulgaeHarness, reg domain.ToolRegistration, deadline time.Time) []reviewsGoldenStream {
				w := openReviewsWatch(t, h.f.remote, "epoch", runsOnly(h), reviewsForbid(false), deadline, h.f.clock)
				w.until(t, "runs current", reviewsSource("mulgae.runs", "current"))
				savePlatformCLIRegistration(t, h.f, reg, h.id)
				h.f.host.InvalidateCockpitRegistration(domain.ToolMulgae)
				w.until(t, "resync", reviewsResync)
				w.until(t, "post-resync current", reviewsSource("mulgae.runs", "current"))
				return []reviewsGoldenStream{w.result()}
			}},
			{"live-loss-unavailable", func(t *testing.T, h *mulgaeHarness, reg domain.ToolRegistration, deadline time.Time) []reviewsGoldenStream {
				w := openReviewsWatch(t, h.f.remote, "loss", runsOnly(h), reviewsForbid(false), deadline, h.f.clock)
				w.until(t, "runs current", reviewsSource("mulgae.runs", "current"))
				disabled := reg.Clone()
				disabled.Enabled = false
				savePlatformCLIRegistration(t, h.f, disabled, h.id)
				h.f.host.InvalidateCockpitRegistration(domain.ToolMulgae)
				frame := w.until(t, "live loss", reviewsLoss("unavailable"))
				if frame.Error.Class != contracts.ActionUnavailable || frame.Data != nil || frame.Cursor != "" {
					t.Fatalf("live loss %+v %+v", frame, frame.Error)
				}
				streams := []reviewsGoldenStream{w.result()}
				savePlatformCLIRegistration(t, h.f, reg, h.id)
				h.f.host.InvalidateCockpitRegistration(domain.ToolMulgae)
				return streams
			}},
			{"live-loss-incompatible", func(t *testing.T, h *mulgaeHarness, reg domain.ToolRegistration, deadline time.Time) []reviewsGoldenStream {
				h.f.clock.advance(time.Minute)
				w := openReviewsWatch(t, h.f.remote, "loss", runsOnly(h), reviewsForbid(false), deadline, h.f.clock)
				w.until(t, "runs current", reviewsSource("mulgae.runs", "current"))
				// The legacy handshake: no read_schemas.
				legacy := reviews.Handshake()
				legacy.ReadSchemas = nil
				h.config.Handshake = legacy
				reviews.Write(t, h.binary, h.config)
				savePlatformCLIRegistration(t, h.f, reg, h.id)
				h.f.host.InvalidateCockpitRegistration(domain.ToolMulgae)
				frame := w.until(t, "incompatible live loss", reviewsLoss("incompatible"))
				if frame.Error.Class != contracts.ActionIncompatible || frame.Data != nil || frame.Cursor != "" {
					t.Fatalf("incompatible live loss %+v %+v", frame, frame.Error)
				}
				return []reviewsGoldenStream{w.result()}
			}},
		},
	}

	started := time.Now()
	got := reviewsGoldenFrames{Schema: "gul.e26-t4.reviews-watch-frames/v1"}
	for _, group := range groups {
		h, reg := reviewsHost(t)
		for _, step := range group {
			var streams []reviewsGoldenStream
			ok := t.Run(step.name, func(t *testing.T) {
				begin := time.Now()
				streams = step.run(t, h, reg, begin.Add(10*time.Second))
				t.Logf("case %s: %s", step.name, time.Since(begin).Round(time.Millisecond))
			})
			if !ok {
				return
			}
			got.Cases = append(got.Cases, reviewsGoldenCase{Name: step.name, Streams: streams})
		}
	}
	t.Logf("recorded %d cases in %s", len(got.Cases), time.Since(started).Round(time.Millisecond))

	encoded, err := json.MarshalIndent(got, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	encoded = append(encoded, '\n')
	if *updateReviewsFrames {
		if err := os.WriteFile(reviewsFramesFile, encoded, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(reviewsFramesFile)
	if err != nil {
		t.Fatal(err)
	}
	var wantFrames, gotFrames reviewsGoldenFrames
	if json.Unmarshal(want, &wantFrames) != nil || json.Unmarshal(encoded, &gotFrames) != nil {
		t.Fatal("golden frames do not parse")
	}
	if !reflect.DeepEqual(wantFrames, gotFrames) {
		t.Fatalf("Watch frames changed; rerun with -update-reviews-frames and review the diff.\nwant:\n%s\ngot:\n%s",
			bytes.TrimSpace(want), bytes.TrimSpace(encoded))
	}
}

// reviewsInvoke posts one Invoke body on the read budget, retrying Gul's own
// resource_exhausted refusal the way the browser queue does.
func reviewsInvoke(t *testing.T, b platformBrowser, body any, status int) (map[string]any, []byte) {
	t.Helper()
	for attempt := 0; ; attempt++ {
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		resp, err := b.post(ctx, t, platformInvoke, body, nil)
		if err != nil {
			cancel()
			t.Fatal(err)
		}
		raw, err := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		cancel()
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode == http.StatusTooManyRequests && bytes.Contains(raw, []byte("resource_exhausted")) && attempt < 20 {
			time.Sleep(250 * time.Millisecond)
			continue
		}
		if resp.StatusCode != status {
			t.Fatalf("Invoke %s: HTTP %d want %d: %s", raw, resp.StatusCode, status, raw)
		}
		var out map[string]any
		if len(raw) != 0 {
			if err := json.Unmarshal(raw, &out); err != nil {
				t.Fatal(err)
			}
		}
		return out, raw
	}
}

type reviewsViewRequest struct {
	Name string         `json:"name"`
	Body map[string]any `json:"body"`
}

// reviewsViewRequests reads view-requests.json with the Workspace filled in.
func reviewsViewRequests(t *testing.T, workspace string) []reviewsViewRequest {
	t.Helper()
	raw, err := os.ReadFile(reviewsViewRequestsFile)
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Requests []reviewsViewRequest `json:"requests"`
	}
	if err := json.Unmarshal(bytes.ReplaceAll(raw, []byte(`"<workspace>"`), []byte(strconv.Quote(workspace))), &file); err != nil {
		t.Fatal(err)
	}
	if len(file.Requests) != 13 || slices.ContainsFunc(file.Requests, func(r reviewsViewRequest) bool { return r.Body["workspace"] != workspace }) {
		t.Fatalf("view requests %+v", file.Requests)
	}
	return file.Requests
}

// reviewsRequirementReport is the read-report Requirement answer T4 installs
// with Key and Envelope, leaving fixture.go unchanged (TE-F6).
func reviewsRequirementReport() (clirunner.ReadParams, reviews.Response) {
	params := clirunner.ReadParams{RunID: reviews.RunB, Requirement: "REQ-1", PublicationReceipt: reviews.ReceiptB}
	data := map[string]any{"run_id": reviews.RunB, "publication_receipt": reviews.ReceiptB, "requirement_id": "REQ-1",
		"media_type": "application/json", "encoding": "utf8", "offset": 0, "total_bytes": len(reviews.ContentText),
		"returned_bytes": len(reviews.ContentText), "next_offset": nil, "content_sha256": reviews.ContentF001,
		"content": reviews.ContentText, "reasons": []any{}}
	return params, reviews.Response{Stdout: reviews.Envelope("mulgae.report-content/v1", reviews.ReceiptB, data)}
}

// reviewsCompleteRunA drives run (a) through completion on a Watch, so its
// terminal reads are prefetched and cached under ReceiptA.
func reviewsCompleteRunA(t *testing.T, h *mulgaeHarness) {
	t.Helper()
	stream := h.f.local.openCockpitWatch(t, map[string]any{"tool": "mulgae", "workspace": h.id, "review": reviews.RunA, "focus": "focused"}, 30*time.Second)
	stream.forbid = reviews.Canaries
	mulgaeFrames(t, stream, map[string]func(fanin.Frame) bool{"mulgae.runs": anyFrame, "mulgae.status": anyFrame})
	h.respond(t, "status", clirunner.ReadParams{RunID: reviews.RunA}, reviews.StatusA("completed"))
	h.f.clock.advance(10 * time.Second)
	mulgaeFrames(t, stream, map[string]func(fanin.Frame) bool{
		"mulgae.status":   func(frame fanin.Frame) bool { return frame.Data["run_state"] == "completed" },
		"mulgae.inspect":  anyFrame,
		"mulgae.findings": anyFrame,
	})
	stream.close()
}

// TestCockpitReviewsViewSeams replays every body the Reviews builders emit
// through the host on the Mac-local, desktop and remote ingress (PLAN §3.2).
func TestCockpitReviewsViewSeams(t *testing.T) {
	h, _ := reviewsHost(t)
	params, report := reviewsRequirementReport()
	h.respond(t, "read-report", params, report)
	reviewsCompleteRunA(t, h)
	requests := reviewsViewRequests(t, h.id)
	content := func(name string) bool { return strings.HasPrefix(name, "read-") }
	ingresses := []struct {
		name    string
		browser platformBrowser
		local   bool
	}{{"local", h.f.local, true}, {"desktop", h.f.desktop, true}, {"remote", h.f.remote, false}}
	// Native reads per body on the first replay. Floors and the receipt
	// cache serve every later ingress and replay. RunA's terminal reads were
	// prefetched, and runs page 1 shares the Watch's store key.
	first := map[string]int{
		"runs-page-1": 0, "runs-page-2": 1, "status-a": 0, "status-b": 1, "inspect-a": 0, "inspect-b": 1, "inspect-b-page-2": 1, "findings-b-page-2": 1,
		"read-finding-f001": 1, "read-finding-f001-continuation": 1, "read-finding-f002": 1, "read-report-role": 1, "read-report-requirement": 1,
	}
	for replay := range 2 {
		for _, ingress := range ingresses {
			for _, request := range requests {
				before := h.reads(t)
				status := http.StatusOK
				if content(request.Name) && !ingress.local {
					status = http.StatusForbidden
				}
				body, raw := reviewsInvoke(t, ingress.browser, request.Body, status)
				extra := []string{}
				if !ingress.local {
					extra = append(extra, reviews.LocalOnlyCanary)
				}
				mulgaeClean(t, raw, extra...)
				want := 0
				if replay == 0 && ingress.name == "local" {
					want = first[request.Name]
				}
				if got := h.reads(t) - before; got != want {
					t.Fatalf("replay %d %s %s: %d native reads, want %d", replay, ingress.name, request.Name, got, want)
				}
				if status != http.StatusOK {
					continue
				}
				if local, _ := body["local_ingress"].(bool); local != ingress.local {
					t.Fatalf("%s %s local_ingress %v", ingress.name, request.Name, body["local_ingress"])
				}
				if body["observed_at"] == nil || body["data"] == nil {
					t.Fatalf("%s %s: %s", ingress.name, request.Name, raw)
				}
				if request.Name == "read-report-requirement" {
					data := body["data"].(map[string]any)
					if data["requirement_id"] != "REQ-1" || data["content_sha256"] != reviews.ContentF001 ||
						!strings.Contains(data["content"].(string), "[redacted]") {
						t.Fatalf("requirement report: %s", raw)
					}
				}
			}
		}
	}
	// The shared cursors in view-requests.json are the fixture's own, and
	// cross-operation cursor reuse must fail with cursor_mismatch.
	for _, request := range requests {
		cli, _ := request.Body["cli"].(map[string]any)
		if cursor, ok := cli["Cursor"]; ok && cursor != reviews.RunsCursor && cursor != reviews.InspectCursor && cursor != reviews.FindingsCursor {
			t.Fatalf("%s cursor drifted from the fixture", request.Name)
		}
	}
	for _, mismatch := range []struct {
		name      string
		operation string
		cli       map[string]any
	}{
		{"inspect-with-findings-cursor", "inspect", map[string]any{"RunID": reviews.RunB, "PublicationReceipt": reviews.ReceiptB, "Cursor": reviews.FindingsCursor}},
		{"findings-with-inspect-cursor", "findings", map[string]any{"RunID": reviews.RunB, "PublicationReceipt": reviews.ReceiptB, "Severity": "low", "Cursor": reviews.InspectCursor}},
	} {
		body, _ := reviewsInvoke(t, h.f.local, map[string]any{"tool": "mulgae", "workspace": h.id, "operation": mismatch.operation, "cli": mismatch.cli}, http.StatusBadGateway)
		if body["code"] != "cursor_mismatch" || body["class"] != "refresh" {
			t.Fatalf("%s: got %+v", mismatch.name, body)
		}
	}
}
