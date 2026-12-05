package fanin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/anchors"
	"github.com/rootkernel/gul/internal/cockpit/clirunner"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/domain"
)

const largeSequence = uint64(9007199254740993)

func podwayTestSource(t *testing.T) Source {
	t.Helper()
	dir, err := os.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	path, err := anchors.DirectoryPath(dir)
	if err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("/usr/bin/git", "-C", path, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("init fixture: %v: %s", err, out)
	}
	row, err := anchors.CurrentWorktree(t.Context(), dir)
	if err != nil || row.Ref == "" {
		t.Fatalf("worktree fixture: %+v, %v", row, err)
	}
	return Source{Key: Key{Tool: domain.ToolPodway, Stream: "status --compact", Resource: string(row.Ref)},
		Generation: 1, Mode: "poll", CLIRead: "status --compact", DataKey: "podway.status", Remote: true,
		Podway: &PodwaySource{Ref: row.Ref, Target: clirunner.Target{WorkspaceID: "fixture", Root: path, Git: row.Binding, Anchor: row.Binding}}}
}

func testPodwayRead(t *testing.T, id, uuid string, seq uint64, code string) contracts.ReadResult {
	t.Helper()
	var schema, result string
	switch id {
	case "status --compact", contracts.PodwayObserveID:
		schema = "podway.scoped-compact-status-result/v1"
		if id == contracts.PodwayObserveID {
			schema = "podway.observation-result/v8"
		}
		result = fmt.Sprintf(`"workspace":%q,"workspace_sequence":%d,"lifecycle":"completed","cursor":{"session":"session","session_revision":0,"selected_group":"group"}, "base":{"digest":"sha256:base"},"selection":{"execution":"group","definition_digest":"sha256:group"},"counters":[{"scope":"group","node":"n","attempt_count":0}],"guidance":{"available_operations":["private"]},"title":"fixture %%2Fprivate%%2Ftmp%%2Fpath-canary","native_path":"/private/tmp/path-canary"`, uuid, seq)
	case "history dag":
		schema = "podway.successor-history-dag-result/v1"
		result = fmt.Sprintf(`"workspace":%q,"session":"session","session_location":"current","session_revision":0,"detail":{"definition_digest":"sha256:group","scope":{"kind":"group","group_execution_id":"group","definition_digest":"sha256:group"}},"graph":{"definition_digest":"sha256:group","nodes":[],"edges":[],"private":"/private/tmp/path-canary"}`, uuid)
	default:
		t.Fatalf("unexpected read %q", id)
	}
	body := fmt.Sprintf(`{"schema":"podway.output/v4","workspace":{"uuid":%q,"latest_workspace_sequence":%d,"root":"/private/tmp/path-canary"},"generated_at":"now","result":{"schema":%q,%s}}`, uuid, seq, schema, result)
	exit := 0
	var errorTable []contracts.ErrorEntry
	switch code {
	case "WORKSPACE_BUSY", "WORKSPACE_MAINTENANCE":
		exit = 4
	case "WORKSPACE_NOT_INITIALIZED":
		exit = 5
	case "SESSION_NOT_FOUND":
		exit = 1
	}
	if code != "" {
		pin := contracts.PodwayV0219Digest
		hs, err := contracts.ReadHandshake(fmt.Appendf(nil, `{"name":"podway","version":"0.2.19","contract_manifest_digest":%q}`, pin),
			domain.ToolRegistration{ID: domain.ToolPodway, Enabled: true, Pin: domain.ToolPin{Kind: domain.PinDigest, Value: pin}})
		if err != nil {
			t.Fatal(err)
		}
		errorTable = hs.Errors
		body = fmt.Sprintf(`{"schema":"podway.error/v2","code":%q,"diagnostics":"/private/tmp/path-canary"}`, code)
	}
	read, err := contracts.DecodeRead(contracts.ReadRegistration{Tool: domain.ToolPodway, ID: id, Profile: contracts.ProfilePodway,
		Schemas: []string{schema}, Errors: errorTable}, contracts.ReadInput{Body: []byte(body), ExitCode: &exit})
	if err != nil {
		t.Fatalf("%s fixture read: %v", id, err)
	}
	return read
}

func selectedPodwayBroker(sources ...Source) *Broker {
	return New(func(_ context.Context, viewer Viewer, _ domain.ToolID) ([]Source, error) {
		var selected []Source
		for _, source := range sources {
			if len(viewer.WorktreeRefs) != 0 && !slices.Contains(viewer.WorktreeRefs, source.Podway.Ref) {
				continue
			}
			source.Podway = new(*source.Podway)
			source.Podway.Target.WorkspaceID = viewer.Workspace
			selected = append(selected, source)
		}
		return selected, nil
	}, nil)
}

func podwayViewer(refs ...anchors.Ref) Viewer {
	return Viewer{Origin: Local, PrincipalRef: "owner", Tool: domain.ToolPodway, Workspace: "test", WorktreeRefs: refs}
}

func TestPodwayPerRowFocusAndCompletionCadence(t *testing.T) {
	a, b := podwayTestSource(t), podwayTestSource(t)
	synctest.Test(t, func(t *testing.T) {
		var starts [2][]time.Time
		var mu sync.Mutex
		started := func() [2][]time.Time {
			mu.Lock()
			defer mu.Unlock()
			return [2][]time.Time{slices.Clone(starts[0]), slices.Clone(starts[1])}
		}
		start := time.Now()
		for i, source := range []Source{a, b} {
			source.Podway.Read = func(ctx context.Context, id string, _ clirunner.ReadParams, allowed func(context.Context) bool) (contracts.ReadResult, error) {
				if !allowed(ctx) {
					return contracts.ReadResult{}, clirunner.ErrDemand
				}
				if id == "status --compact" {
					mu.Lock()
					starts[i] = append(starts[i], time.Now())
					mu.Unlock()
					if i == 0 {
						time.Sleep(time.Second)
					}
				}
				return testPodwayRead(t, id, "w", largeSequence, ""), nil
			}
		}
		broker := selectedPodwayBroker(a, b)
		defer broker.Close()
		viewer := podwayViewer(a.Podway.Ref, b.Podway.Ref)
		viewer.WorktreeRef = a.Podway.Ref
		first := subscribe(t, broker, viewer, Focused, "")
		other := viewer
		other.Workspace, other.PrincipalRef = "another-workspace", "another-viewer"
		second := subscribe(t, broker, other, Visible, "")
		time.Sleep(2999 * time.Millisecond)
		synctest.Wait()
		if starts := started(); len(starts[0]) != 1 || len(starts[1]) != 1 {
			t.Fatalf("a row shared by two workspaces polled early: %v", starts)
		}
		time.Sleep(time.Millisecond)
		synctest.Wait()
		if starts := started(); len(starts[0]) != 2 || starts[0][1].Sub(start) != 3*time.Second || len(starts[1]) != 1 {
			t.Fatalf("focused cadence from completion: %v", starts)
		}
		time.Sleep(7 * time.Second)
		synctest.Wait()
		if starts := started(); len(starts[1]) != 2 || starts[1][1].Sub(start) != 10*time.Second {
			t.Fatalf("background row cadence: %v", starts[1])
		}
		if !broker.Focus(first.ID, viewer, Hidden) || !broker.Focus(second.ID, other, Hidden) {
			t.Fatal("could not hide Watch")
		}
		time.Sleep(time.Minute)
		synctest.Wait()
		if starts := started(); len(starts[1]) != 2 {
			t.Fatalf("hidden row still polling: %v", starts[1])
		}
	})
}

func TestPodwaySameMarkerRecoveryAndSessionReset(t *testing.T) {
	source := podwayTestSource(t)
	synctest.Test(t, func(t *testing.T) {
		var observeCalls, dagCalls int
		var reinit, busy, forget, drift atomic.Bool
		source.Podway.Read = func(ctx context.Context, id string, params clirunner.ReadParams, allowed func(context.Context) bool) (contracts.ReadResult, error) {
			if !allowed(ctx) {
				return contracts.ReadResult{}, clirunner.ErrDemand
			}
			code, seq, uuid := "", largeSequence, "w"
			if reinit.Load() {
				uuid = "reinitialized"
			}
			switch id {
			case contracts.PodwayObserveID:
				observeCalls++
				if drift.Load() {
					seq++
				}
			case "history dag":
				dagCalls++
				if params.ExecutionID != "group" || params.SessionID != "session" || params.DefinitionDigest != "sha256:group" {
					t.Fatalf("wrong selected group scope: %+v", params)
				}
			default:
				if busy.Load() {
					code = "WORKSPACE_BUSY"
				} else if forget.Load() {
					code = "WORKSPACE_NOT_INITIALIZED"
				}
			}
			return testPodwayRead(t, id, uuid, seq, code), nil
		}
		broker := selectedPodwayBroker(source)
		defer broker.Close()
		viewer := podwayViewer()
		viewer.Origin = Remote
		sub := subscribe(t, broker, viewer, Focused, "")
		synctest.Wait()
		current := nextFrame(t, sub, "snapshot")
		if current.State != "current" || current.ObservedAt == nil || current.WorktreeRef != source.Podway.Ref ||
			current.Data["workspace_sequence"] != json.Number("9007199254740993") || current.Data["lifecycle"] != "completed" {
			t.Fatalf("unexpected observed frame: %+v", current)
		}
		raw, _ := json.Marshal(current)
		if !bytes.Contains(raw, []byte(`"attempt_count":0`)) ||
			strings.Contains(string(raw), "path-canary") || strings.Contains(string(raw), "available_operations") {
			t.Fatalf("projected browser frame: %s", raw)
		}

		busy.Store(true)
		time.Sleep(2 * time.Second)
		stale := nextFrame(t, sub, "snapshot")
		if stale.State != "stale" || stale.Error == nil || stale.Error.Code != "WORKSPACE_BUSY" ||
			stale.ObservedAt == nil || !stale.ObservedAt.Equal(*current.ObservedAt) {
			t.Fatalf("unexpected stale frame: %+v, error=%+v", stale, stale.Error)
		}
		busy.Store(false)
		time.Sleep(4 * time.Second)
		recovered := nextFrame(t, sub, "snapshot")
		if recovered.State != "current" || recovered.Error != nil || recovered.ObservedAt == nil ||
			!recovered.ObservedAt.Equal(*current.ObservedAt) || observeCalls != 1 || dagCalls != 1 {
			t.Fatalf("same-marker recovery refetched or changed the observation: %+v %d %d", recovered, observeCalls, dagCalls)
		}

		sub.Close()
		synctest.Wait()
		sub = subscribe(t, broker, viewer, Focused, recovered.Cursor)
		baseline := nextFrame(t, sub, "snapshot")
		if baseline.State != "current" || !baseline.ObservedAt.Equal(*current.ObservedAt) {
			t.Fatalf("reconnect lost the completed observation: %+v", baseline)
		}

		reinit.Store(true)
		drift.Store(true)
		time.Sleep(2 * time.Second)
		unknown := nextFrame(t, sub, "snapshot")
		if unknown.State != "unknown" || unknown.ObservedAt != nil || unknown.Data != nil || dagCalls != 1 {
			t.Fatalf("UUID change replayed old state or read an inconsistent DAG: %+v", unknown)
		}
		drift.Store(false)
		forget.Store(true)
		time.Sleep(2 * time.Second)
		empty := nextFrame(t, sub, "snapshot")
		if empty.State != "empty" || empty.ObservedAt != nil || empty.Error == nil || empty.Error.Code != "WORKSPACE_NOT_INITIALIZED" {
			t.Fatalf("not initialized: %+v", empty)
		}
		forget.Store(false)
		time.Sleep(2 * time.Second)
		reinitialized := nextFrame(t, sub, "snapshot")
		if reinitialized.State != "current" || reinitialized.ObservedAt == nil || !reinitialized.ObservedAt.After(*current.ObservedAt) {
			t.Fatalf("normal cadence or complete observation lost after empty: %+v", reinitialized)
		}
	})
}

func TestPodwayCursorReplayThenAllMissingBaselines(t *testing.T) {
	a, b := podwayTestSource(t), podwayTestSource(t)
	synctest.Test(t, func(t *testing.T) {
		var sequences [2]atomic.Uint64
		sequences[0].Store(largeSequence)
		sequences[1].Store(largeSequence)
		for i, source := range []Source{a, b} {
			source.Podway.Read = func(_ context.Context, id string, _ clirunner.ReadParams, _ func(context.Context) bool) (contracts.ReadResult, error) {
				return testPodwayRead(t, id, "w", sequences[i].Load(), ""), nil
			}
		}
		broker := selectedPodwayBroker(a, b)
		defer broker.Close()
		viewer := podwayViewer(a.Podway.Ref, b.Podway.Ref)
		viewer.WorktreeRef = a.Podway.Ref
		first := subscribe(t, broker, viewer, Focused, "")
		synctest.Wait()
		initial := map[anchors.Ref]Frame{}
		var cursor string
		for range 2 {
			frame := nextFrame(t, first, "snapshot")
			initial[frame.WorktreeRef], cursor = frame, frame.Cursor
		}
		sequences[0].Add(1)
		time.Sleep(2 * time.Second)
		synctest.Wait()
		first.Close()
		synctest.Wait()

		reconnected := subscribe(t, broker, viewer, Focused, cursor)
		replay := nextFrame(t, reconnected, "snapshot")
		baseline := nextFrame(t, reconnected, "snapshot")
		if replay.WorktreeRef != a.Podway.Ref || replay.Cursor == "" || replay.Data["workspace_sequence"] != json.Number("9007199254740994") ||
			baseline.WorktreeRef != b.Podway.Ref || baseline.Cursor != "" || !initial[b.Podway.Ref].ObservedAt.Equal(*baseline.ObservedAt) {
			t.Fatalf("replay/baseline out of order or lost: %+v %+v", replay, baseline)
		}
	})
}

func TestPodwaySelectionRequiresFocusedRowInList(t *testing.T) {
	ref := anchors.Ref("aq:git:worktree:" + strings.Repeat("a", 64))
	viewer := podwayViewer(ref)
	viewer.WorktreeRef = anchors.Ref("aq:git:worktree:" + strings.Repeat("b", 64))
	b := New(nil, nil)
	defer b.Close()
	if _, err := b.Subscribe(t.Context(), viewer, Focused, ""); !errors.Is(err, ErrSelection) {
		t.Fatalf("focused row outside selection: %v", err)
	}
}

func TestPodwayReplacementRefDoesNotReuseOldSnapshot(t *testing.T) {
	original, replacement := podwayTestSource(t), podwayTestSource(t)
	replacement.Resource, replacement.Podway.Ref = original.Resource, original.Podway.Ref
	synctest.Test(t, func(t *testing.T) {
		var replaced atomic.Bool
		original.Podway.Read = func(_ context.Context, id string, _ clirunner.ReadParams, _ func(context.Context) bool) (contracts.ReadResult, error) {
			return testPodwayRead(t, id, "original", largeSequence, ""), nil
		}
		replacement.Podway.Read = func(_ context.Context, _ string, _ clirunner.ReadParams, _ func(context.Context) bool) (contracts.ReadResult, error) {
			return contracts.ReadResult{}, clirunner.ErrTarget
		}
		broker := New(func(context.Context, Viewer, domain.ToolID) ([]Source, error) {
			if replaced.Load() {
				return []Source{replacement}, nil
			}
			return []Source{original}, nil
		}, nil)
		defer broker.Close()
		viewer := podwayViewer(original.Podway.Ref)
		first := subscribe(t, broker, viewer, Visible, "")
		synctest.Wait()
		current := nextFrame(t, first, "snapshot")
		if current.State != "current" || current.Cursor == "" {
			t.Fatalf("missing original snapshot: %+v", current)
		}
		first.Close()
		synctest.Wait()

		replaced.Store(true)
		second := subscribe(t, broker, viewer, Visible, current.Cursor)
		synctest.Wait()
		frame := nextFrame(t, second, "snapshot")
		if frame.State == "current" || frame.ObservedAt != nil || frame.Data != nil {
			t.Fatalf("replacement received the old observation: %+v", frame)
		}
	})
}

func TestPodwayReconnectMergesReplayBeforeBaselines(t *testing.T) {
	podway, baseline := podwayTestSource(t), podwayTestSource(t)
	synctest.Test(t, func(t *testing.T) {
		hold := func(ctx context.Context, _ string, _ clirunner.ReadParams, _ func(context.Context) bool) (contracts.ReadResult, error) {
			<-ctx.Done()
			return contracts.ReadResult{}, ctx.Err()
		}
		podway.Podway.Read, baseline.Podway.Read = hold, hold
		sorage := fixtureSource(domain.ToolSorage, "observe", "poll")
		sorage.Read = func(ctx context.Context, _ string) (Observation, error) {
			<-ctx.Done()
			return Observation{}, ctx.Err()
		}
		b := fixtureBroker(podway, sorage, baseline)
		defer b.Close()
		viewer := podwayViewer()
		viewer.Tool = ""
		first := subscribe(t, b, viewer, Hidden, "")

		b.mu.Lock()
		var podwayReplay Source
		for _, source := range first.sources {
			if source.Podway != nil && source.Podway.Ref == podway.Podway.Ref {
				podwayReplay = source
			}
		}
		b.publish(entry{source: podwayReplay, kind: "snapshot", value: Observation{Podway: &podwaySnapshot{state: "unknown"}}})
		b.publish(entry{source: sorage, kind: "snapshot", value: Observation{Native: []byte(`{"state":"ready"}`)}})
		b.mu.Unlock()

		reconnected := subscribe(t, b, viewer, Visible, b.id+".0")
		older := nextFrame(t, reconnected, "snapshot")
		newer := nextFrame(t, reconnected, "snapshot")
		seed := nextFrame(t, reconnected, "snapshot")
		if older.Tool != domain.ToolPodway || older.Cursor != b.id+".1" ||
			newer.Tool != domain.ToolSorage || newer.Cursor != b.id+".2" ||
			seed.WorktreeRef != baseline.Podway.Ref || seed.Cursor != "" {
			t.Fatalf("incorrect replay and baseline order: %+v %+v %+v", older, newer, seed)
		}
	})
}

func TestPodwayUUIDChangeClearsCacheBeforeDetailsReturn(t *testing.T) {
	source := podwayTestSource(t)
	synctest.Test(t, func(t *testing.T) {
		var reinitialized atomic.Bool
		readingDetails := make(chan struct{})
		source.Podway.Read = func(ctx context.Context, id string, _ clirunner.ReadParams, _ func(context.Context) bool) (contracts.ReadResult, error) {
			if !reinitialized.Load() {
				return testPodwayRead(t, id, "previous", largeSequence, ""), nil
			}
			if id == contracts.PodwayObserveID {
				close(readingDetails)
				<-ctx.Done()
				return contracts.ReadResult{}, ctx.Err()
			}
			return testPodwayRead(t, id, "replacement", largeSequence, ""), nil
		}
		b := selectedPodwayBroker(source)
		defer b.Close()
		viewer := podwayViewer()
		first := subscribe(t, b, viewer, Focused, "")
		synctest.Wait()
		previous := nextFrame(t, first, "snapshot")
		if previous.State != "current" || previous.Cursor == "" {
			t.Fatalf("missing fixture's previous observation: %+v", previous)
		}

		reinitialized.Store(true)
		time.Sleep(2 * time.Second)
		<-readingDetails
		first.Close()
		synctest.Wait()

		second := subscribe(t, b, viewer, Visible, previous.Cursor)
		frame := nextFrame(t, second, "snapshot")
		if frame.State != "unknown" || frame.ObservedAt != nil || frame.Data != nil || frame.DAG != nil {
			t.Fatalf("reconnect exposed session from before the UUID change: %+v", frame)
		}
	})
}

func TestPodwayReconnectAfterFocusedCooldownUsesVisibleFloor(t *testing.T) {
	source := podwayTestSource(t)
	synctest.Test(t, func(t *testing.T) {
		var polls atomic.Int32
		source.Podway.Read = func(_ context.Context, id string, _ clirunner.ReadParams, _ func(context.Context) bool) (contracts.ReadResult, error) {
			if id == "status --compact" {
				polls.Add(1)
			}
			return testPodwayRead(t, id, "w", largeSequence, ""), nil
		}
		b := selectedPodwayBroker(source)
		defer b.Close()
		viewer := podwayViewer()
		first := subscribe(t, b, viewer, Focused, "")
		synctest.Wait()
		first.Close()
		synctest.Wait()
		time.Sleep(3 * time.Second)
		subscribe(t, b, viewer, Visible, "")
		time.Sleep(7*time.Second - time.Millisecond)
		synctest.Wait()
		if got := polls.Load(); got != 1 {
			t.Fatalf("visible reconnect polled before its 10s floor: %d", got)
		}
		time.Sleep(time.Millisecond)
		synctest.Wait()
		if got := polls.Load(); got != 2 {
			t.Fatalf("visible reconnect did not poll at its 10s floor: %d", got)
		}
	})
}

func TestPodwayQueuedPollRechecksVisibleCadenceBeforeSpawn(t *testing.T) {
	source := podwayTestSource(t)
	synctest.Test(t, func(t *testing.T) {
		var attempts, spawned atomic.Int32
		queued, released := make(chan struct{}), make(chan struct{})
		source.Podway.Read = func(ctx context.Context, id string, _ clirunner.ReadParams, authorize func(context.Context) bool) (contracts.ReadResult, error) {
			if id == "status --compact" && attempts.Add(1) == 2 {
				close(queued)
				<-released
			}
			if !authorize(ctx) {
				return contracts.ReadResult{}, clirunner.ErrDemand
			}
			if id == "status --compact" {
				spawned.Add(1)
			}
			return testPodwayRead(t, id, "w", largeSequence, ""), nil
		}
		b := selectedPodwayBroker(source)
		defer b.Close()
		viewer := podwayViewer()
		sub := subscribe(t, b, viewer, Focused, "")
		synctest.Wait()
		time.Sleep(2 * time.Second)
		<-queued
		if !b.Focus(sub.ID, viewer, Visible) {
			t.Fatal("could not unfocus the queued watch")
		}
		close(released)
		time.Sleep(8*time.Second - time.Millisecond)
		synctest.Wait()
		if got := spawned.Load(); got != 1 {
			t.Fatalf("unfocused read started early after leaving the queue: %d", got)
		}
		time.Sleep(time.Millisecond)
		synctest.Wait()
		if got := spawned.Load(); got != 2 {
			t.Fatalf("skipped attempt changed last completion time: %d", got)
		}
	})
}

func TestPodwayWatchReportsMissingOwnedAttachment(t *testing.T) {
	source := podwayTestSource(t)
	synctest.Test(t, func(t *testing.T) {
		var available, allowed atomic.Bool
		available.Store(true)
		allowed.Store(true)
		source.Allowed = func(context.Context, Viewer) bool { return allowed.Load() }
		source.Podway.AttachmentCurrent = func(context.Context) bool { return available.Load() }
		var reads atomic.Int32
		source.Podway.Read = func(_ context.Context, id string, _ clirunner.ReadParams, _ func(context.Context) bool) (contracts.ReadResult, error) {
			reads.Add(1)
			return testPodwayRead(t, id, "w", largeSequence, ""), nil
		}
		b := selectedPodwayBroker(source)
		defer b.Close()
		viewer := podwayViewer()
		sub := subscribe(t, b, viewer, Focused, "")
		synctest.Wait()
		if frame := nextFrame(t, sub, "snapshot"); frame.State != "current" {
			t.Fatalf("missing initial observation: %+v", frame)
		}

		available.Store(false)
		allowed.Store(false)
		time.Sleep(2 * time.Second)
		synctest.Wait()
		if frames := pending(sub); len(frames) != 0 {
			t.Fatalf("unauthorized view received an update: %v", frames)
		}
		allowed.Store(true)
		if !b.Focus(sub.ID, viewer, Focused) {
			t.Fatal("could not signal renewed demand")
		}
		frame := nextFrame(t, sub, "snapshot")
		if frame.State != "target_missing" || frame.Data != nil || frame.ObservedAt != nil ||
			frame.Error == nil || frame.Error.Class != contracts.ActionTargetMissing || reads.Load() != 3 {
			t.Fatalf("lost attached directory: %+v; reads=%d", frame, reads.Load())
		}
	})
}

func TestPodwayRefreshReportsResyncWhenSelectionDisappears(t *testing.T) {
	source := podwayTestSource(t)
	synctest.Test(t, func(t *testing.T) {
		source.Podway.Read = func(_ context.Context, id string, _ clirunner.ReadParams, _ func(context.Context) bool) (contracts.ReadResult, error) {
			return testPodwayRead(t, id, "w", largeSequence, ""), nil
		}
		b := New(func(_ context.Context, _ Viewer, refresh domain.ToolID) ([]Source, error) {
			if refresh == domain.ToolPodway {
				return nil, ErrSelection
			}
			return []Source{source}, nil
		}, nil)
		defer b.Close()
		sub := subscribe(t, b, podwayViewer(), Focused, "")
		synctest.Wait()
		if frame := nextFrame(t, sub, "snapshot"); frame.State != "current" {
			t.Fatalf("missing initial observation: %+v", frame)
		}
		b.Refresh(domain.ToolPodway)
		frame := nextFrame(t, sub, "resync")
		if frame.Tool != domain.ToolPodway || frame.Cursor != "" || frame.Data != nil {
			t.Fatalf("selection loss did not produce a cursorless resync: %+v", frame)
		}
	})
}
