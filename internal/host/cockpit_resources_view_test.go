package host

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/anchors"
	"github.com/rootkernel/gul/internal/cockpit/clirunner"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/fanin"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/domain"
	"github.com/rootkernel/gul/test/acceptance/resources"
	"github.com/rootkernel/gul/test/acceptance/reviews"
)

var updateResourcesFrames = flag.Bool("update-resources-frames", false,
	"rewrite test/acceptance/resources/testdata/watch-frames.json from the host path")

// resourcesFramesFile is the golden Watch record the Resources view tests
// replay (frontend/src/resources-watch.test.ts).
var resourcesFramesFile = filepath.Join("..", "..", "test", "acceptance", "resources", "testdata", "watch-frames.json")

type goldenStream struct {
	Name    string           `json:"name"`
	Changes []map[string]any `json:"changes"`
	Job     []map[string]any `json:"job,omitempty"`
}

type goldenCase struct {
	Name    string         `json:"name"`
	Streams []goldenStream `json:"streams"`
}

type goldenFrames struct {
	Schema string       `json:"schema"`
	Cases  []goldenCase `json:"cases"`
}

// goldenWatch records one subscription's frames per source in arrival order.
// Interleaving across the two sources is not recorded: broker workers run
// asynchronously.
type goldenWatch struct {
	name     string
	stream   *platformStream
	frames   chan haepariFrame
	changes  []map[string]any
	job      []map[string]any
	received []fanin.Frame
	clock    *platformClock
	deadline time.Time
}

func openGoldenWatch(t *testing.T, b platformBrowser, name string, input map[string]any, deadline time.Time, clock *platformClock) *goldenWatch {
	t.Helper()
	input["focus"] = "focused"
	stream := b.openCockpitWatch(t, input, 60*time.Second)
	w := &goldenWatch{name: name, stream: stream, frames: make(chan haepariFrame, 1024), clock: clock, deadline: deadline}
	// openCockpitWatch consumed the ready frame. Record it as delivered.
	w.record(map[string]any{"type": "ready", "subscription": stream.id})
	go func() {
		defer close(w.frames)
		for {
			var raw json.RawMessage
			if err := stream.decode.Decode(&raw); err != nil {
				return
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

// normalizeGolden replaces the subscription id and timestamps. record drops
// broker cursors; a snapshot without one records cursor_present:false. The
// live-loss frame has none, and neither do rebuilt or replayed snapshots, so
// the absence is not a discriminator.
func normalizeGolden(value any) any {
	switch v := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for key, item := range v {
			switch key {
			case "subscription":
				out[key] = "<s>"
			case "observed_at":
				out[key] = "<t>"
			default:
				out[key] = normalizeGolden(item)
			}
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = normalizeGolden(item)
		}
		return out
	default:
		return v
	}
}

func (w *goldenWatch) record(frame map[string]any) {
	cursor, hasCursor := frame["cursor"]
	delete(frame, "cursor")
	if frame["type"] == "snapshot" && (!hasCursor || cursor == "") {
		frame["cursor_present"] = false
	}
	normalized := normalizeGolden(frame).(map[string]any)
	if normalized["type"] == "resync" {
		// The broker names whichever matching source it finds first, so a
		// resync's source is incidental. It belongs to the changes sequence.
		delete(normalized, "source")
	}
	target := &w.changes
	if normalized["source"] == fanin.HaepariJobEventsDataKey {
		target = &w.job
	}
	// The client coalesces identical consecutive frames; so does the record.
	if n := len(*target); n > 0 && reflect.DeepEqual((*target)[n-1], normalized) {
		return
	}
	*target = append(*target, normalized)
}

func (w *goldenWatch) until(t *testing.T, what string, match func(fanin.Frame) bool) fanin.Frame {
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
			haepariClean(t, item.raw, haepariForbidden())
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

// saw returns an already received matching frame, or waits for one. A job
// subscription's two sources race, so its record ends only after both.
func (w *goldenWatch) saw(t *testing.T, what string, match func(fanin.Frame) bool) {
	t.Helper()
	if slices.ContainsFunc(w.received, match) {
		return
	}
	w.until(t, what, match)
}

func (w *goldenWatch) result() goldenStream {
	w.stream.close()
	return goldenStream{Name: w.name, Changes: w.changes, Job: w.job}
}

// haepariLoss matches the live-loss frame: a data-free snapshot without a
// broker cursor.
func haepariLoss(state string) func(fanin.Frame) bool {
	return func(frame fanin.Frame) bool {
		return haepariChanges(state)(frame) && frame.Cursor == ""
	}
}

// haepariOutage matches the in-place outage frame, which keeps its cursor.
func haepariOutage(frame fanin.Frame) bool {
	return haepariChanges("unavailable")(frame) && frame.Cursor != ""
}

func haepariIncompatibleFrame(frame fanin.Frame) bool {
	return frame.Tool == domain.ToolHaepari && frame.Type == "incompatible"
}

// advanceWhenWaiting moves the change marker once the in-place retry is
// waiting again. A retry re-reads the baseline, so an earlier advance would
// be absorbed into it.
func advanceWhenWaiting(t *testing.T, w *goldenWatch, fx *resources.Fixture) {
	t.Helper()
	for fx.Waiting() == 0 {
		if time.Now().After(w.deadline) {
			t.Fatalf("%s: the in-place retry never waited again", w.name)
		}
		if w.clock != nil {
			w.clock.advance(time.Second)
		}
		time.Sleep(20 * time.Millisecond)
	}
	fx.Advance()
}

// TestCockpitResourcesWatchFrames records the Haepari Watch frames the
// Resources view consumes through the host, fan-in and the fixture. The
// frontend replays the record exactly. The fake CockpitClock drives the
// in-place retries; each case has a 5 s wall budget.
func TestCockpitResourcesWatchFrames(t *testing.T) {
	type step func(t *testing.T, f *platformFixture, fx *resources.Fixture, deadline time.Time) []goldenStream
	cases := []struct {
		name string
		run  step
	}{
		{"fresh-subscribe", func(t *testing.T, f *platformFixture, _ *resources.Fixture, deadline time.Time) []goldenStream {
			w := openGoldenWatch(t, f.remote, "fresh", map[string]any{"tool": "haepari"}, deadline, nil)
			w.until(t, "current", haepariChanges("current"))
			return []goldenStream{w.result()}
		}},
		{"fresh-after-restart", func(t *testing.T, f *platformFixture, fx *resources.Fixture, deadline time.Time) []goldenStream {
			driver := openGoldenWatch(t, f.remote, "driver", map[string]any{"tool": "haepari"}, deadline, nil)
			driver.until(t, "current", haepariChanges("current"))
			if err := fx.Restart(); err != nil {
				t.Fatal(err)
			}
			driver.until(t, "restart resync", haepariResync)
			driver.until(t, "post-restart current", haepariChanges("current"))
			driver.result()
			w := openGoldenWatch(t, f.remote, "fresh", map[string]any{"tool": "haepari"}, deadline, nil)
			w.until(t, "current", haepariChanges("current"))
			return []goldenStream{w.result()}
		}},
		{"established-rotate-epoch", func(t *testing.T, f *platformFixture, fx *resources.Fixture, deadline time.Time) []goldenStream {
			w := openGoldenWatch(t, f.remote, "established", map[string]any{"tool": "haepari"}, deadline, nil)
			w.until(t, "current", haepariChanges("current"))
			fx.RotateEpoch()
			w.until(t, "tool resync", haepariResync)
			w.until(t, "post-resync current", haepariChanges("current"))
			return []goldenStream{w.result()}
		}},
		{"in-place-outage", func(t *testing.T, f *platformFixture, fx *resources.Fixture, deadline time.Time) []goldenStream {
			w := openGoldenWatch(t, f.remote, "outage", map[string]any{"tool": "haepari"}, deadline, f.clock)
			w.until(t, "current", haepariChanges("current"))
			fx.Fail("changes.wait", "STORAGE_UNAVAILABLE")
			w.until(t, "in-place outage", haepariOutage)
			fx.Fail("changes.wait", "")
			advanceWhenWaiting(t, w, fx)
			w.until(t, "recovered current", haepariChanges("current"))
			return []goldenStream{w.result()}
		}},
		{"quarantine-after-current", func(t *testing.T, f *platformFixture, fx *resources.Fixture, deadline time.Time) []goldenStream {
			w := openGoldenWatch(t, f.remote, "quarantine", map[string]any{"tool": "haepari"}, deadline, nil)
			w.until(t, "current", haepariChanges("current"))
			fx.Advance()
			w.until(t, "advanced current", haepariChanges("current"))
			fx.Fail("changes.wait", "INVALID_REQUEST")
			w.until(t, "quarantine", haepariIncompatibleFrame)
			return []goldenStream{w.result()}
		}},
		{"live-loss-unavailable", func(t *testing.T, f *platformFixture, fx *resources.Fixture, deadline time.Time) []goldenStream {
			w := openGoldenWatch(t, f.remote, "loss", map[string]any{"tool": "haepari"}, deadline, f.clock)
			w.until(t, "current", haepariChanges("current"))
			if err := fx.Stop(); err != nil {
				t.Fatal(err)
			}
			w.until(t, "live loss", haepariLoss("unavailable"))
			return []goldenStream{w.result()}
		}},
		{"live-loss-incompatible", func(t *testing.T, f *platformFixture, fx *resources.Fixture, deadline time.Time) []goldenStream {
			// Runs after live-loss-unavailable: serve again, then subscribe anew.
			if err := fx.Serve(); err != nil {
				t.Fatal(err)
			}
			w := openGoldenWatch(t, f.remote, "loss", map[string]any{"tool": "haepari"}, deadline, f.clock)
			w.until(t, "current", haepariChanges("current"))
			fx.DescribeStatus(400, "PROTOCOL_UNSUPPORTED")
			if err := fx.Restart(); err != nil {
				t.Fatal(err)
			}
			w.until(t, "incompatible live loss", haepariLoss("incompatible"))
			return []goldenStream{w.result()}
		}},
		{"job-subscription", func(t *testing.T, f *platformFixture, fx *resources.Fixture, deadline time.Time) []goldenStream {
			opens := haepariFollowOpens(fx, "job-manual")
			w := openGoldenWatch(t, f.remote, "job", map[string]any{"tool": "haepari", "job": "job-manual"}, deadline, nil)
			w.until(t, "job snapshot", haepariJob("snapshot"))
			platformEventually(t, func() bool { return haepariFollowOpens(fx, "job-manual") == opens+1 })
			haepariFinishManual(fx)
			w.until(t, "finished page", func(frame fanin.Frame) bool {
				return haepariJob("event")(frame) && frame.Data["type"] == "page" && frame.Data["cursor"] == float64(8)
			})
			w.until(t, "end", func(frame fanin.Frame) bool { return haepariJob("event")(frame) && frame.Data["type"] == "end" })
			w.saw(t, "changes current", haepariChanges("current"))
			return []goldenStream{w.result()}
		}},
		{"job-purge-replacement", func(t *testing.T, f *platformFixture, fx *resources.Fixture, deadline time.Time) []goldenStream {
			// Runs after job-subscription finished job-manual: restore it.
			fx.Set(resources.DefaultState(t))
			opens := haepariFollowOpens(fx, "job-manual")
			w := openGoldenWatch(t, f.remote, "job", map[string]any{"tool": "haepari", "job": "job-manual"}, deadline, nil)
			w.until(t, "job snapshot", haepariJob("snapshot"))
			platformEventually(t, func() bool { return haepariFollowOpens(fx, "job-manual") == opens+1 })
			fx.Purge("job-manual", 6)
			w.until(t, "replacement snapshot", func(frame fanin.Frame) bool {
				return haepariJob("snapshot")(frame) && frame.Data != nil && frame.Data["type"] == "resync"
			})
			w.saw(t, "changes current", haepariChanges("current"))
			return []goldenStream{w.result()}
		}},
		{"hidden-then-visible", func(t *testing.T, f *platformFixture, fx *resources.Fixture, deadline time.Time) []goldenStream {
			w := openGoldenWatch(t, f.remote, "rebuild", map[string]any{"tool": "haepari"}, deadline, nil)
			w.until(t, "current", haepariChanges("current"))
			f.remote.focus(t, w.stream, fanin.Hidden)
			fx.Advance()
			f.remote.focus(t, w.stream, fanin.Visible)
			w.until(t, "rebuild current", haepariChanges("current"))
			return []goldenStream{w.result()}
		}},
		{"visible-during-wait-outage", func(t *testing.T, f *platformFixture, fx *resources.Fixture, deadline time.Time) []goldenStream {
			first := openGoldenWatch(t, f.remote, "open", map[string]any{"tool": "haepari"}, deadline, f.clock)
			first.until(t, "current", haepariChanges("current"))
			fx.Fail("changes.wait", "STORAGE_UNAVAILABLE")
			first.until(t, "in-place outage", haepariOutage)
			f.remote.focus(t, first.stream, fanin.Hidden)
			f.remote.focus(t, first.stream, fanin.Visible)
			// The rebuild re-reads locks.list, not the failing wait.
			first.until(t, "rebuild snapshot", haepariChanges("current"))
			fresh := openGoldenWatch(t, f.remote, "fresh-during-outage", map[string]any{"tool": "haepari"}, deadline, f.clock)
			// A fresh seed replays the cached outage snapshot.
			fresh.until(t, "replayed snapshot", func(frame fanin.Frame) bool {
				return frame.Tool == domain.ToolHaepari && frame.Source == fanin.HaepariChangesDataKey && frame.Type == "snapshot"
			})
			fx.Fail("changes.wait", "")
			advanceWhenWaiting(t, first, fx)
			first.until(t, "recovered current", haepariChanges("current"))
			recovered := openGoldenWatch(t, f.remote, "fresh-after-recovery", map[string]any{"tool": "haepari"}, deadline, nil)
			recovered.until(t, "current", haepariChanges("current"))
			return []goldenStream{first.result(), fresh.result(), recovered.result()}
		}},
	}

	// Platform setup dominates the runtime, so cases share two platforms in
	// a fixed order. Cases that leave a source quarantined or lost run last
	// on their platform.
	byName := make(map[string]step, len(cases))
	for _, tc := range cases {
		byName[tc.name] = tc.run
	}
	groups := [][]string{
		{"fresh-subscribe", "fresh-after-restart", "established-rotate-epoch", "in-place-outage", "hidden-then-visible",
			"visible-during-wait-outage", "job-subscription", "job-purge-replacement", "quarantine-after-current"},
		{"live-loss-unavailable", "live-loss-incompatible"},
	}
	started := time.Now()
	got := goldenFrames{Schema: "gul.e26-t3.resources-watch-frames/v1"}
	for _, group := range groups {
		f, fx := newHaepariPlatform(t, resources.Options{})
		for _, name := range group {
			var streams []goldenStream
			ok := t.Run(name, func(t *testing.T) {
				begin := time.Now()
				streams = byName[name](t, f, fx, begin.Add(5*time.Second))
				t.Logf("case %s: %s", name, time.Since(begin).Round(time.Millisecond))
			})
			if !ok {
				return
			}
			got.Cases = append(got.Cases, goldenCase{Name: name, Streams: streams})
		}
	}
	t.Logf("recorded %d cases in %s", len(got.Cases), time.Since(started).Round(time.Millisecond))

	encoded, err := json.MarshalIndent(got, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	encoded = append(encoded, '\n')
	if *updateResourcesFrames {
		if err := os.WriteFile(resourcesFramesFile, encoded, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(resourcesFramesFile)
	if err != nil {
		t.Fatal(err)
	}
	var wantFrames, gotFrames goldenFrames
	if json.Unmarshal(want, &wantFrames) != nil || json.Unmarshal(encoded, &gotFrames) != nil {
		t.Fatal("golden frames do not parse")
	}
	if !reflect.DeepEqual(wantFrames, gotFrames) {
		t.Fatalf("Watch frames changed; rerun with -update-resources-frames and review the diff.\nwant:\n%s\ngot:\n%s",
			bytes.TrimSpace(want), bytes.TrimSpace(encoded))
	}
}

// discoverRepo reads a repository ref the way the campaign host does: from
// anchors.Discover on the opened directory (D12).
func discoverRepo(t *testing.T, path string) string {
	t.Helper()
	dir, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	found, err := anchors.Discover(t.Context(), dir)
	if err != nil || found.Repo == "" {
		t.Fatalf("discover %s: %+v %v", path, found, err)
	}
	return string(found.Repo)
}

func collectRepoRefs(value any, into map[string]bool) {
	switch v := value.(type) {
	case map[string]any:
		for _, child := range v {
			collectRepoRefs(child, into)
		}
	case []any:
		for _, child := range v {
			collectRepoRefs(child, into)
		}
	case string:
		if strings.HasPrefix(v, "aq:git:repo:") {
			into[v] = true
		}
	}
}

// TestCockpitResourcesRefEquality pins R1-37 through the host: the repository
// refs Haepari reports for Workspaces A and B are byte-equal to the refs
// ListWorkspaceRefs returns for them, on every ingress. Ref C is a real
// repository that is not attached, so it stays unmapped.
func TestCockpitResourcesRefEquality(t *testing.T) {
	f := newPlatform(t)
	workspaceRoot := filepath.Join(f.root, "Workspace")
	if err := os.RemoveAll(filepath.Join(workspaceRoot, ".git")); err != nil {
		t.Fatal(err)
	}
	refs := map[string]string{}
	for _, name := range []string{"A", "B", "C"} {
		repo := filepath.Join(workspaceRoot, "Project-"+name)
		platformMkdir(t, repo)
		platformFixtureGit(t, repo, f.root, "init", "-q")
		platformFixtureGit(t, repo, f.root, "commit", "-q", "--allow-empty", "-m", "fixture")
		refs[name] = discoverRepo(t, repo)
	}
	ids := map[string]string{"A": f.register(t, "Project-A"), "B": f.register(t, "Project-B")}
	fx := resources.Start(t, resources.Options{})
	fx.Set(resources.ScenarioState(resources.DefaultState(t), resources.ScenarioRefs{A: refs["A"], B: refs["B"], C: refs["C"]},
		reviews.LockWaitingHolder()))
	f.desktop.save(t, haepariRegistration(fx.Root, resources.DefaultInstallation))
	want := map[string]bool{refs["A"]: true, refs["B"]: true, refs["C"]: true}
	for name, browser := range map[string]platformBrowser{"local": f.local, "desktop": f.desktop, "remote": f.remote} {
		var listed router.WorkspaceRefs
		if err := json.Unmarshal(browser.request(t, workspaceRefsPath, struct{}{}, http.StatusOK, nil), &listed); err != nil {
			t.Fatal(err)
		}
		mapped := map[string]string{}
		for _, row := range listed.Workspaces {
			mapped[row.Workspace] = string(row.RepoRef)
		}
		if len(mapped) != 2 || mapped[ids["A"]] != refs["A"] || mapped[ids["B"]] != refs["B"] || listed.UnresolvedCount != 0 {
			t.Fatalf("%s: ListWorkspaceRefs %+v, want A=%s B=%s", name, listed, refs["A"], refs["B"])
		}
		seen := map[string]bool{}
		for _, op := range []string{"jobs.list", "locks.list"} {
			collectRepoRefs(haepariRead(t, browser, op, router.Arguments{}).Data, seen)
		}
		if !maps.Equal(seen, want) {
			t.Fatalf("%s: Haepari repository refs %v, want A, B and the unattached C %v", name, seen, want)
		}
	}
}

// TestCockpitResourcesMulgaeSeam covers the Resources side of the Scenario 6
// join and the Mulgae live-loss frame through the host (T2 reviews fixture).
func TestCockpitResourcesMulgaeSeam(t *testing.T) {
	h := newMulgaeHarness(t)
	f := h.f
	reg := reviews.Registration(h.binary, map[string]string{"HAEPARI_HOME": filepath.Join(f.root, "haepari")})
	savePlatformCLIRegistration(t, f, reg, h.id)
	platformRow(t, f.remote.list(t, "mulgae", h.id), domain.ToolMulgae, domain.ToolCompatible)

	t.Run("HolderJoinOnTheReadBucket", func(t *testing.T) {
		// Four immediate remote reads: the mutation bucket would refuse the third.
		request := router.Request{Tool: domain.ToolMulgae, Operation: "runs list", Workspace: h.id, CLI: &clirunner.ReadParams{Limit: 20}}
		for i := range 4 {
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			resp, err := f.remote.post(ctx, t, platformInvoke, request, nil)
			if err != nil {
				cancel()
				t.Fatal(err)
			}
			raw, err := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			cancel()
			if err != nil || resp.StatusCode != http.StatusOK {
				t.Fatalf("read %d: HTTP %d: %s", i, resp.StatusCode, raw)
			}
			mulgaeClean(t, raw, reviews.LocalOnlyCanary)
			var body struct {
				Data struct {
					Runs []map[string]any `json:"runs"`
				} `json:"data"`
			}
			if err := json.Unmarshal(raw, &body); err != nil {
				t.Fatal(err)
			}
			var holders []string
			for _, run := range body.Data.Runs {
				session, _ := run["session_id"].(string)
				id, _ := run["run_id"].(string)
				holders = append(holders, "mulgae:"+session+":"+id)
			}
			if !slices.Contains(holders, reviews.LockWaitingHolder()) {
				t.Fatalf("no runs list row joins the waiting holder %s: %v", reviews.LockWaitingHolder(), holders)
			}
		}
	})

	t.Run("LiveLossCarriesBindingLost", func(t *testing.T) {
		stream := f.remote.openCockpitWatch(t, map[string]any{"tool": "mulgae", "workspace": h.id, "focus": "focused"}, 30*time.Second)
		stream.forbid = append(slices.Clone(reviews.Canaries), reviews.LocalOnlyCanary)
		runs := func(frame fanin.Frame) bool { return frame.Source == "mulgae.runs" && frame.Type == "snapshot" }
		if current := stream.until(t, runs); current.State != "current" || current.Error != nil {
			t.Fatalf("initial runs frame %+v", current)
		}
		for _, loss := range []struct {
			name   string
			change func(*domain.ToolRegistration)
			state  string
		}{
			{"disabled", func(r *domain.ToolRegistration) { r.Enabled = false }, "unavailable"},
			{"incompatible", func(r *domain.ToolRegistration) { r.CLI.Environment = nil }, "incompatible"},
		} {
			changed := reg.Clone()
			loss.change(&changed)
			savePlatformCLIRegistration(t, f, changed, h.id)
			// Settings.ToolChanged calls the same invalidation.
			f.host.InvalidateCockpitRegistration(domain.ToolMulgae)
			frame := stream.until(t, runs)
			if frame.State != loss.state || frame.Error == nil || frame.Error.Code != fanin.BindingLost ||
				frame.Error.Class != contracts.ActionClass(loss.state) || frame.Cursor != "" || frame.Data != nil {
				t.Fatalf("%s live loss %+v %+v", loss.name, frame, frame.Error)
			}
			savePlatformCLIRegistration(t, f, reg, h.id)
			f.host.InvalidateCockpitRegistration(domain.ToolMulgae)
			f.clock.advance(time.Minute)
			if again := stream.until(t, runs); again.State != "current" || again.Error != nil {
				t.Fatalf("%s: reinstalled runs frame %+v", loss.name, again)
			}
		}
	})
}
