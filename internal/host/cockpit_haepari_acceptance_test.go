package host

import (
	"bytes"
	"encoding/json"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	pb "github.com/rootkernel/gul/api/generated/go/gul/v2"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/fanin"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/domain"
	"github.com/rootkernel/gul/test/acceptance/resources"
)

func haepariRegistration(root, installation string) *pb.ToolRegistration {
	return &pb.ToolRegistration{ToolId: string(domain.ToolHaepari), Enabled: true, Remote: true,
		Locator: &pb.ToolLocator{Kind: string(domain.LocatorRoot), Path: root},
		Pin:     &pb.ToolIdentityPin{Kind: string(domain.PinProtocolRange), Min: "1", InstallationId: installation}}
}

func newHaepariPlatform(t *testing.T, opts resources.Options) (*platformFixture, *resources.Fixture) {
	t.Helper()
	f := newPlatform(t)
	fx := resources.Start(t, opts)
	f.desktop.save(t, haepariRegistration(fx.Root, resources.DefaultInstallation))
	return f, fx
}

// haepariForbidden lists bytes that must never reach a browser: fixture
// handles, the installation, and the native list cursor prefix.
func haepariForbidden(extra ...string) []string {
	return append(slices.Concat(resources.Canaries, []string{resources.DefaultInstallation, "Zml4dHVyZX", resources.ForbiddenCanary}), extra...)
}

func haepariClean(t *testing.T, raw []byte, forbidden []string) {
	t.Helper()
	for _, canary := range forbidden {
		if canary != "" && bytes.Contains(raw, []byte(canary)) {
			t.Fatalf("browser bytes carry %q: %s", canary, raw)
		}
	}
}

type haepariFrame struct {
	frame fanin.Frame
	raw   []byte
}

type haepariFeed struct {
	close     func()
	frames    chan haepariFrame
	forbidden []string
	clock     *platformClock // Advanced while waiting, when set.
}

func haepariWatch(t *testing.T, b platformBrowser, input map[string]any) *haepariFeed {
	t.Helper()
	input["focus"] = "focused"
	stream := b.openCockpitWatch(t, input, 90*time.Second)
	feed := &haepariFeed{close: stream.close, frames: make(chan haepariFrame, 1024), forbidden: haepariForbidden()}
	go func() {
		defer close(feed.frames)
		for {
			var raw json.RawMessage
			if err := stream.decode.Decode(&raw); err != nil {
				return
			}
			var frame fanin.Frame
			if json.Unmarshal(raw, &frame) != nil {
				return
			}
			feed.frames <- haepariFrame{frame, raw}
		}
	}()
	return feed
}

func (h *haepariFeed) until(t *testing.T, what string, match func(fanin.Frame) bool) fanin.Frame {
	t.Helper()
	deadline := time.NewTimer(15 * time.Second)
	defer deadline.Stop()
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case item, ok := <-h.frames:
			if !ok {
				t.Fatalf("Watch closed before %s", what)
			}
			haepariClean(t, item.raw, h.forbidden)
			if match(item.frame) {
				return item.frame
			}
		case <-tick.C:
			if h.clock != nil {
				h.clock.advance(time.Second)
			}
		case <-deadline.C:
			t.Fatalf("no %s frame", what)
		}
	}
}

// quiet fails when a matching frame arrives within the window. It advances
// the feed's clock, when set, so a pending broker retry cannot hide.
func (h *haepariFeed) quiet(t *testing.T, what string, window time.Duration, match func(fanin.Frame) bool) {
	t.Helper()
	timer := time.NewTimer(window)
	defer timer.Stop()
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case item, ok := <-h.frames:
			if !ok {
				t.Fatalf("Watch closed while checking %s", what)
			}
			haepariClean(t, item.raw, h.forbidden)
			if match(item.frame) {
				t.Fatalf("unexpected %s frame: %s", what, item.raw)
			}
		case <-tick.C:
			if h.clock != nil {
				h.clock.advance(time.Second)
			}
		case <-timer.C:
			return
		}
	}
}

func haepariChanges(state string) func(fanin.Frame) bool {
	return func(frame fanin.Frame) bool {
		return frame.Tool == domain.ToolHaepari && frame.Source == fanin.HaepariChangesDataKey && frame.Type == "snapshot" &&
			frame.State == state && frame.Data == nil
	}
}

func haepariResync(frame fanin.Frame) bool {
	return frame.Tool == domain.ToolHaepari && frame.Type == "resync"
}

func haepariJob(kind string) func(fanin.Frame) bool {
	return func(frame fanin.Frame) bool {
		return frame.Tool == domain.ToolHaepari && frame.Source == fanin.HaepariJobEventsDataKey && frame.Type == kind
	}
}

// haepariJobState matches a data-free job-stream state frame.
func haepariJobState(state string) func(fanin.Frame) bool {
	return func(frame fanin.Frame) bool {
		return haepariJob("snapshot")(frame) && frame.State == state && frame.Data == nil
	}
}

// haepariFollowOpens counts the follow=1 opens of one job's event stream.
func haepariFollowOpens(fx *resources.Fixture, job string) int {
	opens := 0
	for _, call := range fx.Calls() {
		if call.Path == "/v1/jobs/"+job+"/events" && call.Query.Has("follow") {
			opens++
		}
	}
	return opens
}

func haepariFinishManual(fx *resources.Fixture) {
	fx.Update(func(s *resources.State) {
		receipt := s.Jobs[1]["receipt"].(map[string]any)
		receipt["job_state"], receipt["verdict"] = "finished", "passed"
		s.Events["job-manual"] = append(s.Events["job-manual"], map[string]any{"cursor": 8, "job_id": "job-manual", "kind": "finished",
			"payload": map[string]any{"verdict": "passed", "cleanup_outcome": "clean", "reason": "done", "grant_id": "canary-grant-id"}})
	})
}

type haepariResult struct {
	Data       map[string]any   `json:"data"`
	Page       *router.ReadPage `json:"page"`
	ObservedAt *time.Time       `json:"observed_at"`
}

func haepariInvoke(t *testing.T, b platformBrowser, op string, args router.Arguments, status int) []byte {
	t.Helper()
	raw := b.invoke(t, router.Request{Tool: domain.ToolHaepari, Operation: op, Arguments: args}, status)
	haepariClean(t, raw, haepariForbidden())
	return raw
}

func haepariRead(t *testing.T, b platformBrowser, op string, args router.Arguments) haepariResult {
	t.Helper()
	var result haepariResult
	if err := json.Unmarshal(haepariInvoke(t, b, op, args, 200), &result); err != nil || result.Data == nil || result.ObservedAt == nil {
		t.Fatalf("%s result: %+v %v", op, result, err)
	}
	return result
}

func haepariError(t *testing.T, raw []byte) contracts.RemoteError {
	t.Helper()
	var failure contracts.RemoteError
	if err := json.Unmarshal(raw, &failure); err != nil {
		t.Fatalf("error body %s: %v", raw, err)
	}
	return failure
}

func keysOf(value any) []string {
	doc, _ := value.(map[string]any)
	return slices.Sorted(func(yield func(string) bool) {
		for key := range doc {
			if !yield(key) {
				return
			}
		}
	})
}

func TestCockpitHaepariObserver(t *testing.T) {
	f, fx := newHaepariPlatform(t, resources.Options{})
	platformRow(t, f.remote.list(t, "haepari", ""), domain.ToolHaepari, domain.ToolCompatible)
	haepariInvokeContract(t, f, fx)
	haepariWaitContract(t, f, fx)
	haepariJobStreamContract(t, f, fx)
	for _, op := range []string{"logs", "artifacts", "wait", "lock.wait", "doctor", "operator.projection", "submit", "cancel"} {
		if fx.RequestCount(op) != 0 {
			t.Fatalf("Gul called the excluded %s route", op)
		}
	}
}

func haepariInvokeContract(t *testing.T, f *platformFixture, fx *resources.Fixture) {
	t.Helper()
	id := func(value string) router.Arguments { return router.Arguments{Params: map[string]string{"id": value}} }
	reads := []struct {
		op   string
		args router.Arguments
	}{
		{"resources.list", router.Arguments{}}, {"resource.inspect", id("e26-local")}, {"jobs.list", router.Arguments{}},
		{"inspect", id("job-auto")}, {"events", id("job-auto")}, {"locks.list", router.Arguments{}},
	}
	for _, read := range reads {
		result := haepariRead(t, f.remote, read.op, read.args)
		for name, browser := range map[string]platformBrowser{"local": f.local, "desktop": f.desktop} {
			if other := haepariRead(t, browser, read.op, read.args); !bytes.Equal(must(json.Marshal(other.Data)), must(json.Marshal(result.Data))) {
				t.Fatalf("%s differs between remote and %s", read.op, name)
			}
		}
		switch read.op {
		case "jobs.list":
			jobs := result.Data["jobs"].([]any)
			auto, bulk := jobs[0].(map[string]any), jobs[1].(map[string]any)
			if !slices.Equal(keysOf(auto), []string{"context_refs", "receipt", "suite"}) || len(auto["context_refs"].([]any)) != 2 ||
				len(bulk["context_refs"].([]any)) != 16 || jobs[2].(map[string]any)["suite"] != "queued-suite" {
				t.Fatalf("job DTOs: %v", jobs)
			}
		case "locks.list":
			rows := result.Data["requests"].([]any)
			if !slices.Equal(keysOf(result.Data), []string{"more", "now", "requests"}) || rows[1].(map[string]any)["holder"] != "<b>x</b>" ||
				len(rows[1].(map[string]any)["context_refs"].([]any)) != 2 || rows[0].(map[string]any)["holder"] != "mulgae:s1:r1" {
				t.Fatalf("lock DTOs: %v", result.Data)
			}
		case "events":
			for _, value := range result.Data["events"].([]any) {
				event := value.(map[string]any)
				if payload, has := event["payload"]; has != (event["kind"] == "finished") ||
					has && !slices.Equal(keysOf(payload), []string{"cleanup_outcome", "reason", "verdict"}) {
					t.Fatalf("event allowlist: %v", event)
				}
			}
		}
	}

	// Gul page tokens bind principal, ingress, installation, operation and query.
	page := router.Arguments{Query: map[string]string{"limit": "1"}}
	first := haepariRead(t, f.remote, "resources.list", page)
	var token string
	if first.Page == nil || json.Unmarshal(first.Page.NextCursor, &token) != nil || token == "" || first.Data["more"] != true {
		t.Fatalf("first page: %+v", first)
	}
	next := haepariRead(t, f.remote, "resources.list", router.Arguments{Query: map[string]string{"limit": "1", "cursor": token}})
	if rows := next.Data["resources"].([]any); len(rows) != 1 || rows[0].(map[string]any)["resource_id"] != "e26-lock" || next.Page != nil {
		t.Fatalf("second page: %+v", next)
	}
	for _, misuse := range []struct {
		browser platformBrowser
		op      string
		query   map[string]string
	}{
		{f.local, "resources.list", map[string]string{"limit": "1", "cursor": token}},
		{f.remote, "jobs.list", map[string]string{"limit": "1", "cursor": token}},
		{f.remote, "resources.list", map[string]string{"limit": "2", "cursor": token}},
	} {
		if failure := haepariError(t, haepariInvoke(t, misuse.browser, misuse.op, router.Arguments{Query: misuse.query}, 400)); failure.Class != contracts.ActionRefresh {
			t.Fatalf("token misuse: %+v", failure)
		}
	}
	// The wait and excluded operations are refused before dispatch.
	calls := len(fx.Calls())
	for _, op := range []string{"changes.wait", "logs"} {
		haepariInvoke(t, f.remote, op, id("job-auto"), 403)
	}
	f.remote.invoke(t, router.Request{Tool: domain.ToolHaepari, Operation: "resources.list", Workspace: "w"}, 400)
	if len(fx.Calls()) != calls {
		t.Fatal("a refused Invoke reached Haepari")
	}
	fx.Fail("resources.list", "STORAGE_UNAVAILABLE")
	if failure := haepariError(t, haepariInvoke(t, f.remote, "resources.list", router.Arguments{}, 503)); failure.Class != contracts.ActionUnavailable ||
		failure.Retryable || failure.Code != "STORAGE_UNAVAILABLE" {
		t.Fatalf("R1-40 Invoke: %+v", failure)
	}
	fx.Fail("resources.list", "")
}

func must[T any](value T, err error) T {
	if err != nil {
		panic(err)
	}
	return value
}

func haepariWaitContract(t *testing.T, f *platformFixture, fx *resources.Fixture) {
	t.Helper()
	feeds := []*haepariFeed{
		haepariWatch(t, f.local, map[string]any{"tool": "haepari"}),
		haepariWatch(t, f.desktop, map[string]any{"tool": "haepari"}),
		haepariWatch(t, f.remote, map[string]any{"tool": "haepari"}),
	}
	for _, feed := range feeds {
		feed.until(t, "initial invalidation", haepariChanges("current"))
	}
	platformEventually(t, func() bool { return fx.Waiting() == 1 })
	fx.ResetMaxWaits()
	waits := fx.RequestCount("changes.wait")
	for _, edit := range []func(*resources.State){
		func(s *resources.State) { s.Resources[0]["occupancy"] = 2 },
		func(s *resources.State) { s.Jobs[2]["queue_position"] = 2 },
		func(s *resources.State) { s.Locks[1]["state"] = "granted" },
	} {
		fx.Update(edit)
		for _, feed := range feeds {
			feed.until(t, "invalidation", haepariChanges("current"))
		}
	}
	platformEventually(t, func() bool { return fx.Waiting() == 1 })
	if fx.MaxWaits() != 1 || fx.RequestCount("changes.wait") < waits+3 {
		t.Fatalf("one wait must feed three ingresses: max=%d waits=%d", fx.MaxWaits(), fx.RequestCount("changes.wait")-waits)
	}

	// R4-14: audited re-reads never advance the marker, so they cause no storm.
	remote := feeds[2]
	for _, op := range []string{"resources.list", "jobs.list", "locks.list"} {
		haepariRead(t, f.remote, op, router.Arguments{})
	}
	remote.quiet(t, "storm invalidation", time.Second, haepariChanges("current"))
	// Negative control: an advancing audited read is caught by the same check.
	fx.SetAuditAdvances(true)
	haepariRead(t, f.remote, "locks.list", router.Arguments{})
	fx.SetAuditAdvances(false)
	remote.until(t, "audited invalidation", haepariChanges("current"))

	fx.RotateEpoch()
	for _, feed := range feeds {
		feed.until(t, "epoch resync", haepariResync)
		feed.until(t, "post-resync invalidation", haepariChanges("current"))
	}
	if resyncs := fx.RequestCount("changes.wait"); resyncs == 0 {
		t.Fatal("no wait observed")
	}
	// Release the stream slots (three per session) for the job-stream contract.
	for _, feed := range feeds {
		feed.close()
		for range feed.frames {
		}
	}
}

func haepariJobStreamContract(t *testing.T, f *platformFixture, fx *resources.Fixture) {
	t.Helper()
	before := len(fx.Calls())
	feed := haepariWatch(t, f.remote, map[string]any{"tool": "haepari", "job": "job-manual"})
	snapshot := feed.until(t, "job snapshot", haepariJob("snapshot"))
	if snapshot.Data == nil || snapshot.Data["next_cursor"] != float64(6) || len(snapshot.Data["events"].([]any)) != 2 {
		t.Fatalf("job snapshot: %+v", snapshot)
	}
	// The stream resumes from the snapshot cursor. Its first page repeats that
	// cursor, so the marker deduplicates it.
	var reads, opens []url.Values
	platformEventually(t, func() bool {
		reads, opens = nil, nil
		for _, call := range fx.Calls()[before:] {
			if call.Path == "/v1/jobs/job-manual/events" {
				if call.Query.Has("follow") {
					opens = append(opens, call.Query)
				} else {
					reads = append(reads, call.Query)
				}
			}
		}
		return len(opens) != 0
	})
	if len(reads) != 1 || len(reads[0]) != 0 || len(opens) != 1 || opens[0].Encode() != "after=6&follow=1" {
		t.Fatalf("snapshot reads %v, stream opens %v", reads, opens)
	}
	// Local and desktop viewers of the same job receive the same closed frames.
	feeds := []*haepariFeed{feed,
		haepariWatch(t, f.local, map[string]any{"tool": "haepari", "job": "job-manual"}),
		haepariWatch(t, f.desktop, map[string]any{"tool": "haepari", "job": "job-manual"})}
	for _, other := range feeds[1:] {
		if got := other.until(t, "job snapshot", haepariJob("snapshot")); got.Data == nil || got.Data["next_cursor"] != float64(6) {
			t.Fatalf("job snapshot: %+v", got)
		}
	}
	haepariFinishManual(fx)
	for _, feed := range feeds {
		finished := feed.until(t, "finished page", func(frame fanin.Frame) bool {
			return haepariJob("event")(frame) && frame.Data["cursor"] == float64(8) && frame.Data["type"] == "page"
		})
		events := finished.Data["events"].(map[string]any)["events"].([]any)
		if len(events) != 1 || !slices.Equal(keysOf(events[0].(map[string]any)["payload"]), []string{"cleanup_outcome", "reason", "verdict"}) {
			t.Fatalf("finished page: %+v", finished)
		}
		feed.until(t, "end", func(frame fanin.Frame) bool { return haepariJob("event")(frame) && frame.Data["type"] == "end" })
	}
	opened := fx.RequestCount("events")
	feed.quiet(t, "job reopen", 500*time.Millisecond, haepariJob("event"))
	if fx.RequestCount("events") != opened {
		t.Fatal("an ended job stream reopened")
	}
}

// TestCockpitHaepariJobStreamFaults drives the stream record glue through the
// fixture: per-job resync, error records and reconnect failures.
func TestCockpitHaepariJobStreamFaults(t *testing.T) {
	follow := func(t *testing.T) (*platformFixture, *resources.Fixture, *haepariFeed) {
		t.Helper()
		f, fx := newHaepariPlatform(t, resources.Options{})
		feed := haepariWatch(t, f.remote, map[string]any{"tool": "haepari", "job": "job-manual"})
		feed.until(t, "job snapshot", haepariJob("snapshot"))
		platformEventually(t, func() bool { return haepariFollowOpens(fx, "job-manual") == 1 })
		return f, fx, feed
	}
	// A purge through the cursor the follower holds gives exactly one
	// replacement snapshot for this job: no tool resync and no reopen.
	purge := func(t *testing.T, advance bool) {
		_, fx, feed := follow(t)
		floor := int64(6)
		if advance {
			fx.Update(func(s *resources.State) {
				s.Events["job-manual"] = append(s.Events["job-manual"], map[string]any{"cursor": 8, "job_id": "job-manual", "kind": "run_intent"})
			})
			feed.until(t, "page 8", func(frame fanin.Frame) bool { return haepariJob("event")(frame) && frame.Data["cursor"] == float64(8) })
			floor = 8
		}
		fx.Purge("job-manual", floor)
		replacement := feed.until(t, "replacement snapshot", func(frame fanin.Frame) bool {
			return haepariJob("snapshot")(frame) && frame.Data != nil && frame.Data["type"] == "resync"
		})
		if replacement.Data["cursor"] != float64(floor) {
			t.Fatalf("replacement: %+v", replacement)
		}
		feed.quiet(t, "second replacement or tool resync", time.Second, func(frame fanin.Frame) bool {
			return haepariResync(frame) || haepariJob("snapshot")(frame) && frame.Data != nil
		})
		if opens := haepariFollowOpens(fx, "job-manual"); opens != 1 {
			t.Fatalf("purge reopened the stream: %d opens", opens)
		}
	}
	t.Run("PurgeAtFollowerCursor", func(t *testing.T) { purge(t, false) })
	t.Run("PurgeAfterAdvance", func(t *testing.T) { purge(t, true) })

	t.Run("ErrorRecord", func(t *testing.T) {
		f, fx, feed := follow(t)
		fx.Fail("events", "RESULT_UNAVAILABLE")
		if state := feed.until(t, "empty", haepariJobState("empty")); state.Error == nil || state.Error.Code != "RESULT_UNAVAILABLE" {
			t.Fatalf("error record state: %+v", state)
		}
		fx.Fail("events", "")
		before := fx.RequestCount("events")
		feed.clock = f.clock
		feed.quiet(t, "restart", time.Second, haepariJob("snapshot"))
		if fx.RequestCount("events") != before {
			t.Fatal("a stopped job stream reopened")
		}
	})

	for _, tc := range []struct{ code, state string }{{"NOT_FOUND", "target_missing"}, {"RESULT_UNAVAILABLE", "empty"}} {
		t.Run("ReconnectFailOpen/"+tc.code, func(t *testing.T) {
			f, fx, feed := follow(t)
			feed.clock = f.clock
			fx.FailOpen("job-manual", tc.code)
			fx.DropStream("job-manual")
			feed.until(t, "outage", haepariJobState("unavailable"))
			if state := feed.until(t, tc.state, haepariJobState(tc.state)); state.Error == nil || state.Error.Code != tc.code {
				t.Fatalf("reconnect state: %+v", state)
			}
			feed.quiet(t, "restart", time.Second, haepariJob("snapshot"))
			if opens := haepariFollowOpens(fx, "job-manual"); opens != 2 {
				t.Fatalf("%d opens, want the first and the failed reconnect", opens)
			}
		})
	}

	t.Run("ReconnectFailOpen/INVALID_REQUEST", func(t *testing.T) {
		f, fx, feed := follow(t)
		feed.clock = f.clock
		fx.FailOpen("job-manual", "INVALID_REQUEST")
		fx.DropStream("job-manual")
		feed.until(t, "outage", haepariJobState("unavailable"))
		// The stale cursor is dropped once. The unchanged re-snapshot is
		// deduplicated, so recovery shows as the reopened stream's first page.
		feed.until(t, "recovered page", func(frame fanin.Frame) bool { return haepariJob("event")(frame) && frame.Data["type"] == "page" })
		platformEventually(t, func() bool { return haepariFollowOpens(fx, "job-manual") == 3 })
		haepariFinishManual(fx)
		feed.until(t, "end", func(frame fanin.Frame) bool { return haepariJob("event")(frame) && frame.Data["type"] == "end" })
	})
}

func TestCockpitHaepariRestart(t *testing.T) {
	f, fx := newHaepariPlatform(t, resources.Options{})
	feed := haepariWatch(t, f.remote, map[string]any{"tool": "haepari"})
	feed.clock = f.clock
	feed.until(t, "initial invalidation", haepariChanges("current"))

	// Fast restart: the registry reconnects to the new socket inode and the
	// existing subscription resyncs without a settings change.
	if err := fx.Restart(); err != nil {
		t.Fatal(err)
	}
	feed.until(t, "restart resync", haepariResync)
	feed.until(t, "post-restart invalidation", haepariChanges("current"))
	fx.Advance()
	feed.until(t, "invalidation after restart", haepariChanges("current"))

	// Late availability: the subscription reports one live loss and keeps no
	// Haepari source; a new Subscribe recovers once the controller is back.
	if err := fx.Stop(); err != nil {
		t.Fatal(err)
	}
	loss := feed.until(t, "live loss", haepariChanges("unavailable"))
	if loss.Error == nil || loss.Error.Class != contracts.ActionUnavailable || loss.Error.Code != fanin.BindingLost || loss.Cursor != "" {
		t.Fatalf("live loss: %+v", loss)
	}
	if err := fx.Serve(); err != nil {
		t.Fatal(err)
	}
	// The lost subscription holds no Haepari source: nothing waits on the
	// controller again until a new Subscribe, even as retry timers expire.
	waits := fx.RequestCount("changes.wait")
	feed.quiet(t, "invalidation after live loss", 2*time.Second, haepariChanges("current"))
	if got := fx.RequestCount("changes.wait"); got != waits {
		t.Fatalf("%d changes.wait requests after live loss without a new Subscribe", got-waits)
	}
	again := haepariWatch(t, f.remote, map[string]any{"tool": "haepari"})
	again.until(t, "recovered invalidation", haepariChanges("current"))
	fx.Advance()
	again.until(t, "invalidation after recovery", haepariChanges("current"))
}

func TestCockpitHaepariExplicitFailure(t *testing.T) {
	fx := resources.Start(t, resources.Options{})
	fx.DropDescribe()
	f := newPlatform(t)
	f.desktop.save(t, haepariRegistration(fx.Root, resources.DefaultInstallation))
	platformRow(t, f.remote.list(t, "haepari", ""), domain.ToolHaepari, domain.ToolUnavailable)
	workspace := f.register(t, ".")
	raw := f.remote.request(t, platformWatch, map[string]any{"tool": "haepari", "focus": "focused"}, 503, nil)
	haepariClean(t, raw, haepariForbidden())
	fx.DescribeStatus(400, "PROTOCOL_UNSUPPORTED")
	f.remote.request(t, platformWatch, map[string]any{"tool": "haepari", "focus": "focused"}, 409, nil)
	// A wildcard Watch never fails because of Haepari.
	wildcard := f.local.watch(t, workspace, "", 10*time.Second)
	if wildcard.id == "" {
		t.Fatal("wildcard Watch did not subscribe")
	}
	// The job selector is validated before any source resolves.
	for _, input := range []map[string]any{
		{"tool": "haepari", "job": "../x"}, {"tool": "gaori", "job": "job-auto"}, {"tool": "haepari", "job": "job-auto", "workspace": workspace},
	} {
		input["focus"] = "focused"
		f.remote.request(t, platformWatch, input, 400, nil)
	}
	if strings.Contains(string(raw), fx.Root) {
		t.Fatal("explicit failure leaked the root")
	}
}

func TestCockpitHaepariCapabilityGating(t *testing.T) {
	// Without observer-reads/v1, Gul strips active=1 and attribution=1 server-side
	// before page-token binding and upstream dispatch (G-02, G-03, G-26).
	f, fx := newHaepariPlatform(t, resources.Options{
		Capabilities: []string{
			"managed-execution/v1", "durable-observation/v1", "advisory-lock/v1", "managed-recovery/v1",
			"artifact-delivery/v1", "evidence-retention/v1", "job-evidence-recovery/v1", "persistent-guest-identity/v1",
			"attribution/v1", "controller-observation/v1", "observer-profile/v1",
		},
	})
	before := len(fx.Calls())
	jobs := haepariRead(t, f.remote, "jobs.list", router.Arguments{Query: map[string]string{"active": "1", "limit": "1"}})
	if jobs.Page == nil || jobs.Data["more"] != true {
		t.Fatalf("jobs page without observer-reads/v1: %+v", jobs)
	}
	firstJob := jobs.Data["jobs"].([]any)[0].(map[string]any)
	if _, has := firstJob["suite"]; has {
		t.Fatalf("attribution returned without observer-reads/v1: %v", firstJob)
	}
	var token string
	if err := json.Unmarshal(jobs.Page.NextCursor, &token); err != nil || token == "" {
		t.Fatalf("next cursor: %+v", jobs.Page)
	}
	// Follow-up page with the same browser args resolves the bound token cleanly.
	haepariRead(t, f.remote, "jobs.list", router.Arguments{Query: map[string]string{"active": "1", "limit": "1", "cursor": token}})
	haepariRead(t, f.remote, "locks.list", router.Arguments{Query: map[string]string{"active": "1"}})
	haepariRead(t, f.remote, "inspect", router.Arguments{Params: map[string]string{"id": "job-auto"}})
	for _, call := range fx.Calls()[before:] {
		if call.Query.Has("active") || call.Query.Has("attribution") {
			t.Fatalf("sent observer-reads/v1 query without capability: %s?%s", call.Path, call.Query.Encode())
		}
	}
}
