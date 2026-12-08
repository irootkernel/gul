package fanin

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/clirunner"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	"github.com/rootkernel/gul/internal/domain"
)

var localViewer = Viewer{Origin: Local, PrincipalRef: "owner"}

func TestSanhoExcludedFromEventSourcesAndFrames(t *testing.T) {
	for _, mode := range []string{"poll", "sse", "ndjson", "wait"} {
		source := Source{Key: Key{Tool: domain.ToolSanho, Stream: "status"}, Mode: mode, DataKey: "sanho.status", Remote: true}
		source.Read = func(context.Context, string) (Observation, error) {
			t.Fatal("Sanho event source read")
			return Observation{}, nil
		}
		source.Open = func(context.Context, string, func() error, func(Observation)) (string, error) {
			t.Fatal("Sanho event source opened")
			return "", nil
		}
		source.Baseline = func(context.Context) (serviceclient.ChangeMarker, error) { return serviceclient.ChangeMarker{}, nil }
		source.Wait = func(context.Context, serviceclient.ChangeMarker) (serviceclient.ChangeMarker, error) {
			return serviceclient.ChangeMarker{}, nil
		}
		if source.valid() {
			t.Fatalf("accepted Sanho source in mode %s", mode)
		}
		for _, origin := range []Origin{Local, Remote} {
			sub := Subscription{ctx: t.Context(), viewer: Viewer{Origin: origin}}
			if frame, ok := sub.project(entry{kind: "resync", source: source}); ok {
				t.Fatalf("Sanho frame reached %s: %+v", origin, frame)
			}
		}
	}
}

func subscribe(t *testing.T, b *Broker, viewer Viewer, focus Focus, after string) *Subscription {
	t.Helper()
	sub, err := b.Subscribe(t.Context(), viewer, focus, after)
	if err != nil {
		t.Fatal(err)
	}
	return sub
}

func nextFrame(t *testing.T, s *Subscription, want string) Frame {
	t.Helper()
	frame, err := s.Next()
	if err != nil || frame.Type != want {
		t.Fatalf("Next = %+v, %v, want %s", frame, err, want)
	}
	return frame
}

func fixtureBroker(sources ...Source) *Broker {
	return New(func(_ context.Context, _ Viewer, tool domain.ToolID) ([]Source, error) {
		var selected []Source
		for _, source := range sources {
			if tool == "" || source.Tool == tool {
				selected = append(selected, source)
			}
		}
		return selected, nil
	}, nil)
}

func fixtureSource(tool domain.ToolID, stream, mode string) Source {
	return Source{Key: Key{Tool: tool, Stream: stream}, DataKey: string(tool) + ".state", Mode: mode,
		Read: func(context.Context, string) (Observation, error) {
			return Observation{Native: []byte(`{"state":"ready"}`)}, nil
		}}
}

func idleStream(ctx context.Context, _ string, opened func() error, _ func(Observation)) (string, error) {
	if err := opened(); err != nil {
		return "", err
	}
	<-ctx.Done()
	return "", ctx.Err()
}

func pending(s *Subscription) []string {
	s.broker.mu.Lock()
	defer s.broker.mu.Unlock()
	var kinds []string
	for _, item := range s.queue {
		kinds = append(kinds, item.kind)
	}
	return kinds
}

func TestWaitMarkerFirstDedupAndSingleFlightAcrossReconnect(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		type marker = serviceclient.ChangeMarker
		var calls []string
		active := 0
		release := make(chan struct{})
		waiting := make(chan struct{}, 4)
		source := fixtureSource(domain.ToolHaepari, "/wait", "wait")
		source.Baseline = func(context.Context) (marker, error) {
			calls = append(calls, "baseline")
			return marker{Epoch: "one", Generation: 1}, nil
		}
		source.Read = func(context.Context, string) (Observation, error) {
			calls = append(calls, "snapshot")
			return Observation{Native: []byte(`{"job_id":"j","events":[]}`), Marker: "rev-2", Pair: &marker{Epoch: "one", Generation: 2}}, nil
		}
		source.Wait = func(ctx context.Context, after marker) (marker, error) {
			calls = append(calls, fmt.Sprintf("wait:%d", after.Generation))
			active++
			defer func() { active-- }()
			if active != 1 {
				t.Errorf("in-flight wait count %d", active)
			}
			if after.Generation == 1 {
				return marker{Epoch: "one", Generation: 2}, nil
			}
			if len(calls) == 5 {
				return after, nil // Normal timeout with an unchanged pair.
			}
			waiting <- struct{}{}
			<-ctx.Done()
			<-release // Model an upstream call that has not returned yet.
			return marker{}, ctx.Err()
		}
		b := fixtureBroker(source)
		defer b.Close()
		defer close(release)
		a := subscribe(t, b, localViewer, Visible, "")
		<-waiting
		synctest.Wait()
		if got := pending(a); !slices.Equal(got, []string{"snapshot"}) {
			t.Fatalf("duplicate revision or timeout resync: %v", got)
		}
		if want := []string{"baseline", "snapshot", "wait:1", "snapshot", "wait:2", "wait:2"}; !slices.Equal(calls, want) {
			t.Fatalf("startup order %v, want %v", calls, want)
		}
		other := subscribe(t, b, Viewer{Origin: Desktop, PrincipalRef: "other"}, Visible, "")
		a.Close()
		other.Close()
		third := subscribe(t, b, localViewer, Visible, "")
		synctest.Wait()
		if active != 1 || len(calls) != 6 {
			t.Fatalf("reconnect started a second wait: %v, active %d", calls, active)
		}
		release <- struct{}{}
		<-waiting
		third.Close()
		release <- struct{}{}
	})
}

func TestWaitResyncOnEpochChangeAndQuarantineOnRegression(t *testing.T) {
	for _, trigger := range []string{"wait epoch", "snapshot epoch", "regression", "malformed"} {
		t.Run(trigger, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				type marker = serviceclient.ChangeMarker
				probes, reads, waits := 0, 0, 0
				unblock := make(chan struct{})
				source := fixtureSource(domain.ToolHaepari, "jobs", "wait")
				source.Baseline = func(context.Context) (marker, error) {
					probes++
					if probes == 1 {
						return marker{Epoch: "old", Generation: 1}, nil
					}
					return marker{Epoch: "new"}, nil
				}
				source.Read = func(context.Context, string) (Observation, error) {
					reads++
					pair := marker{Epoch: "old", Generation: 1}
					if reads > 1 {
						pair = marker{Epoch: "new"}
					}
					return Observation{Native: []byte(fmt.Sprintf(`{"current_cursor":%d}`, reads)), Pair: &pair}, nil
				}
				source.Wait = func(ctx context.Context, after marker) (marker, error) {
					waits++
					if waits > 1 {
						<-ctx.Done()
						return marker{}, ctx.Err()
					}
					<-unblock
					switch trigger {
					case "wait epoch":
						return marker{Epoch: "new"}, nil
					case "snapshot epoch":
						return marker{Epoch: "old", Generation: 2}, nil
					case "regression":
						return marker{Epoch: "old"}, nil
					default:
						return serviceclient.DecodeChangeMarker([]byte(`{"epoch":"old","generation":-1}`))
					}
				}
				b := fixtureBroker(source)
				defer b.Close()
				sub := subscribe(t, b, localViewer, Visible, "")
				nextFrame(t, sub, "snapshot")
				close(unblock)
				nextFrame(t, sub, "resync")
				if trigger == "regression" || trigger == "malformed" {
					nextFrame(t, sub, "incompatible")
					synctest.Wait()
					if waits != 1 || probes != 1 {
						t.Fatalf("incompatible binding restarted: waits=%d probes=%d", waits, probes)
					}
				} else {
					frame := nextFrame(t, sub, "snapshot")
					synctest.Wait()
					if probes != 2 || frame.Data["current_cursor"] != json.Number(fmt.Sprint(reads)) {
						t.Fatalf("new epoch snapshot %v, probes %d, reads %d", frame.Data, probes, reads)
					}
				}
			})
		})
	}
}

func TestQueueOverflowAndUpstreamResyncStayPerTool(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		records := make(chan int)
		a := fixtureSource(domain.ToolSorage, "watch", "sse")
		reads := 0
		a.Read = func(context.Context, string) (Observation, error) {
			reads++
			return Observation{Native: []byte(fmt.Sprintf(`{"snapshot":%d}`, reads))}, nil
		}
		a.Open = func(ctx context.Context, _ string, opened func() error, emit func(Observation)) (string, error) {
			if err := opened(); err != nil {
				return "", err
			}
			for {
				select {
				case <-ctx.Done():
					return "", ctx.Err()
				case n := <-records:
					if n == -1 {
						return "", ErrResync
					}
					emit(Observation{Native: []byte(fmt.Sprintf(`{"event":%d}`, n))})
				}
			}
		}
		other := fixtureSource(domain.ToolHaeryong, "changes", "ndjson")
		other.Open = idleStream
		b := fixtureBroker(a, other)
		defer b.Close()
		healthy := subscribe(t, b, localViewer, Visible, "")
		nextFrame(t, healthy, "snapshot")
		nextFrame(t, healthy, "snapshot")
		slow := subscribe(t, b, localViewer, Visible, "")
		for n := range queueLimit + 2 {
			records <- n
			if frame := nextFrame(t, healthy, "event"); frame.Tool != a.Tool {
				t.Fatal(frame)
			}
		}
		if frame := nextFrame(t, slow, "snapshot"); frame.Tool != other.Tool {
			t.Fatalf("overflow discarded the other tool's snapshot: %+v", frame)
		}
		if frame := nextFrame(t, slow, "resync"); frame.Tool != a.Tool {
			t.Fatal(frame)
		}
		frame := nextFrame(t, slow, "snapshot")
		if frame.Data["snapshot"] != json.Number("2") {
			t.Fatalf("slow subscriber did not re-read: %+v", frame)
		}
		b.mu.Lock()
		retained := b.tool(a.Tool).snapshots[a.snapshotKey()]
		healthyReplay := len(b.tool(a.Tool).replay)
		otherBefore := b.tool(other.Tool).snapshots[other.snapshotKey()]
		b.mu.Unlock()
		if !strings.Contains(string(retained.value.Native), `"snapshot":1`) || healthyReplay != queueLimit+3 {
			t.Fatalf("local overflow affected shared state: %+v replay=%d", retained, healthyReplay)
		}
		records <- -1
		nextFrame(t, healthy, "resync")
		nextFrame(t, healthy, "snapshot")
		b.mu.Lock()
		otherAfter := b.tool(other.Tool).snapshots[other.snapshotKey()]
		b.mu.Unlock()
		if otherBefore.seq == 0 || otherBefore.seq != otherAfter.seq {
			t.Fatal("upstream resync discarded unrelated tool")
		}
	})
}

func TestPollVisibilityDataKeyAndCadence(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		status := fixtureSource(domain.ToolPodway, "status-cli", "poll")
		status.CLIRead = "status --compact"
		var calls atomic.Int32
		status.Read = func(context.Context, string) (Observation, error) {
			if calls.Add(1) >= 3 {
				return Observation{}, pollFailure("WORKSPACE_MAINTENANCE")
			}
			return Observation{}, nil
		}
		suppressed := status
		suppressed.Stream, suppressed.DataKey = "other-cli", "covered"
		suppressed.Read = func(context.Context, string) (Observation, error) {
			t.Error("polled an expressly covered DataKey")
			return Observation{}, nil
		}
		stream := fixtureSource(domain.ToolHaepari, "/different", "sse")
		stream.DataKey, stream.Open = "covered", idleStream
		b := fixtureBroker(status, suppressed, stream)
		defer b.Close()
		s := subscribe(t, b, localViewer, Hidden, "")
		synctest.Wait()
		if calls.Load() != 0 {
			t.Fatal("polled hidden subscriber")
		}
		advance := func(delay time.Duration, want int) {
			time.Sleep(delay)
			synctest.Wait()
			if count := int(calls.Load()); count != want {
				t.Fatalf("poll calls=%d, want %d", count, want)
			}
		}
		if b.Focus(s.ID, Viewer{Origin: Desktop, PrincipalRef: "owner"}, Focused) || !b.Focus(s.ID, localViewer, Focused) {
			t.Fatal("Focus did not bind both principal and ingress")
		}
		advance(0, 1)
		advance(time.Second, 1)
		advance(time.Second, 2)
		b.Focus(s.ID, localViewer, Visible)
		advance(9*time.Second, 2)
		advance(time.Second, 3)
		advance(29*time.Second, 3)
		advance(time.Second, 4)
		advance(59*time.Second, 4)
		advance(time.Second, 5)
		b.Focus(s.ID, localViewer, Hidden)
		advance(5*time.Minute, 5)
	})
}

func TestReplayRechecksExposureAndPrincipal(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		source := fixtureSource(domain.ToolHaeryong, "renders", "sse")
		exposed := true
		source.Remote = true
		source.Allowed = func(_ context.Context, v Viewer) bool { return v.Origin != Remote || exposed }
		source.Owns = func(_ context.Context, v Viewer, id string) bool {
			return id == "render-private" && v.PrincipalRef == "owner"
		}
		source.Open = idleStream
		reg := contracts.ReadRegistration{Tool: source.Tool, ID: "renders", Profile: contracts.ProfileHaeryong,
			Schemas: []string{"fixture/v1"}, Remote: true, RemoteFields: []string{"render_session_id state path alias"}}
		makeRead := func() Observation {
			raw := []byte(`{"request_id":"fixture","data":{"render_session_id":"render-private","state":"ok","path":"at /Volumes/private","request_key":"mac-key","alias":"aq:haeryong:render:mac-key"}}`)
			read, err := contracts.DecodeRead(reg, contracts.ReadInput{Body: raw, HTTPStatus: 200})
			if err != nil {
				t.Fatal(err)
			}
			return Observation{Read: &read, Native: raw}
		}
		source.Read = func(context.Context, string) (Observation, error) { return makeRead(), nil }
		b := fixtureBroker(source)
		defer b.Close()
		a := subscribe(t, b, localViewer, Visible, "")
		base := nextFrame(t, a, "snapshot")
		synctest.Wait()
		b.mu.Lock()
		b.publish(entry{source: source, kind: "event", value: makeRead()})
		b.mu.Unlock()
		checkBytes := func(frame Frame) {
			raw, err := json.Marshal(frame)
			if err != nil || !strings.Contains(string(raw), "render-private") ||
				strings.Contains(string(raw), "mac-key") || strings.Contains(string(raw), "/Volumes/private") {
				t.Fatalf("browser bytes %s, %v", raw, err)
			}
		}
		checkBytes(base)
		checkBytes(nextFrame(t, a, "event"))
		for _, origin := range []Origin{Desktop, Remote} {
			s := subscribe(t, b, Viewer{Origin: origin, PrincipalRef: "owner"}, Visible, base.Cursor)
			checkBytes(nextFrame(t, s, "event"))
		}
		remote := Viewer{Origin: Remote, PrincipalRef: "owner"}
		replay := subscribe(t, b, remote, Visible, base.Cursor)
		wrong := subscribe(t, b, Viewer{Origin: Local, PrincipalRef: "wrong"}, Visible, base.Cursor)
		exposed = false
		for _, sub := range []*Subscription{replay, wrong} {
			b.mu.Lock()
			item := sub.queue[0]
			b.mu.Unlock()
			if frame, ok := sub.project(item); ok {
				t.Fatalf("forbidden replay serialized: %+v", frame)
			}
		}
	})
}

func TestPathWithoutRemoteDTOAndLocalHaepariProjection(t *testing.T) {
	b := New(nil, nil)
	defer b.Close()
	source := fixtureSource(domain.ToolHaepari, "/path-only", "ndjson")
	source.Remote = true // A toggle alone cannot grant a DTO.
	item := entry{source: source, kind: "event", value: Observation{Native: []byte(`{"kind":"recovery_intent","job_id":"j",
		"payload":{"mutation_key":"change","grant_id":"lock","request_id":"lock-req","page_token":"page"},
		"cursor":4,"ref":"aq:haepari:lock-request:lock-req"}`)}}
	for _, origin := range []Origin{Local, Desktop, Remote} {
		s := subscribe(t, b, Viewer{Origin: origin, PrincipalRef: "owner"}, Hidden, "")
		frame, ok := s.project(item)
		if origin == Remote {
			if ok {
				t.Fatal("path-only source without DTO became remote")
			}
			continue
		}
		data, _ := json.Marshal(frame.Data)
		if !ok || string(data) != `{"cursor":4,"job_id":"j","kind":"recovery_intent"}` {
			t.Fatalf("Haepari %s: %s", origin, data)
		}
	}
}

func TestGaoriListRequiresChangeAndPodwayBusyBacksOff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var committed atomic.Bool
		var listCalls, busyCalls atomic.Int32
		gaori := fixtureSource(domain.ToolGaori, "runs list", "poll")
		gaori.CLIRead = "runs list"
		gaori.Resource = "aq:git:worktree:" + strings.Repeat("a", 64)
		gaori.Gaori = &GaoriSource{Read: func(_ context.Context, params clirunner.ReadParams, _ func(context.Context) bool) (contracts.ReadResult, error) {
			revision := "initial"
			if committed.Load() {
				revision = "committed"
			}
			if params.Limit == 50 && params.Scope == "all" && params.IncludeRunning {
				listCalls.Add(1)
			}
			_, schema := contracts.GaoriReadBinding("runs list")
			reg := contracts.ReadRegistration{Tool: domain.ToolGaori, ID: "runs list", Profile: contracts.ProfileGaori, Schemas: []string{schema}}
			body := fmt.Appendf(nil, `{"schema":%q,"tool_version":"v1","source":{"revision":%q},"data":{"runs":[],"skipped_runs":0},"page":{"next_cursor":null}}`, schema, revision)
			return contracts.DecodeRead(reg, contracts.ReadInput{Body: body, ExitCode: new(0)})
		}}
		podway := fixtureSource(domain.ToolPodway, "status --compact", "poll")
		podway.CLIRead = "status --compact"
		podway.Read = func(context.Context, string) (Observation, error) {
			busyCalls.Add(1)
			return Observation{}, pollFailure("WORKSPACE_BUSY")
		}
		b := fixtureBroker(gaori, podway)
		defer b.Close()
		subscribe(t, b, localViewer, Focused, "")
		synctest.Wait()
		start := time.Now()
		for i, delay := range []time.Duration{4, 8, 16, 30, 30} {
			time.Sleep(delay*time.Second - time.Millisecond)
			synctest.Wait()
			if busy, list := int(busyCalls.Load()), listCalls.Load(); busy != i+1 || list != int32(time.Now().Sub(start)/(10*time.Second))+1 {
				t.Fatalf("early poll: busy=%d list=%d", busy, list)
			}
			time.Sleep(time.Millisecond)
			synctest.Wait()
		}
		committed.Store(true)
		time.Sleep(10 * time.Second)
		synctest.Wait()
		if busy, list := busyCalls.Load(), listCalls.Load(); busy != 6 || list != int32(time.Now().Sub(start)/(10*time.Second))+1 {
			t.Fatalf("poll cadence: busy=%d list=%d", busy, list)
		}
	})
}

func TestMulgaeSingleStatusPollAndOneShotPublication(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var first, second, terminal atomic.Int32
		status := fixtureSource(domain.ToolMulgae, "status", "poll")
		status.CLIRead = "status"
		status.Resource = "review-1"
		status.Read = func(context.Context, string) (Observation, error) {
			state := "running"
			if first.Add(1) > 1 {
				state = "completed"
			}
			raw := fmt.Appendf(nil, `{"schema":"mulgae.run-status/v1","tool_version":"v1","source":{"revision":"%s"},"data":{"run_state":"%s","publication_status":"committed"}}`, state, state)
			zero := 0
			read, err := contracts.DecodeRead(contracts.ReadRegistration{Tool: domain.ToolMulgae, ID: "status",
				Profile: contracts.ProfileAquarium, ToolVersion: "v1", Schemas: []string{"mulgae.run-status/v1"}},
				contracts.ReadInput{Body: raw, ExitCode: &zero})
			if err != nil {
				t.Fatal(err)
			}
			return FromRead(read)
		}
		status.Terminal = func(context.Context, string) (string, []Observation) {
			terminal.Add(1)
			return "receipt-one", []Observation{{Native: []byte(`{"result":"published"}`)}}
		}
		another := status
		another.Resource = "review-2"
		another.Read = func(ctx context.Context, _ string) (Observation, error) {
			second.Add(1)
			<-ctx.Done()
			return Observation{}, ctx.Err()
		}
		b := New(func(_ context.Context, v Viewer, _ domain.ToolID) ([]Source, error) {
			if v.Review == "review-1" {
				return []Source{status}, nil
			}
			return []Source{another}, nil
		}, nil)
		defer b.Close()
		one := subscribe(t, b, Viewer{Origin: Local, PrincipalRef: "owner", Review: "review-1"}, Visible, "")
		nextFrame(t, one, "snapshot")
		subscribe(t, b, Viewer{Origin: Local, PrincipalRef: "owner", Review: "review-2"}, Visible, "")
		time.Sleep(9 * time.Second)
		synctest.Wait()
		if firstCalls, secondCalls, published := first.Load(), second.Load(), terminal.Load(); firstCalls != 1 || secondCalls != 0 || published != 0 {
			t.Fatalf("status polled too soon or in parallel: %d/%d/%d", firstCalls, secondCalls, published)
		}
		time.Sleep(time.Second)
		nextFrame(t, one, "snapshot")
		nextFrame(t, one, "event")
		synctest.Wait()
		b.mu.Lock()
		_, cached := b.tool(status.Tool).terminal["receipt-one"]
		b.mu.Unlock()
		if firstCalls, secondCalls, published := first.Load(), second.Load(), terminal.Load(); firstCalls != 2 || secondCalls != 1 || published != 1 || !cached {
			t.Fatalf("terminal transition: %d/%d/%d cache %v", firstCalls, secondCalls, published, cached)
		}
	})
}

func TestRegistrationReplacementResyncFencesOldWorker(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		oldReturned := make(chan struct{})
		entered := make(chan uint64, 2)
		declare := func(generation uint64) Source {
			source := fixtureSource(domain.ToolHaepari, "changes", "wait")
			source.Generation = generation
			source.Baseline = func(context.Context) (serviceclient.ChangeMarker, error) {
				return serviceclient.ChangeMarker{Epoch: "fixture"}, nil
			}
			source.Wait = func(ctx context.Context, _ serviceclient.ChangeMarker) (serviceclient.ChangeMarker, error) {
				entered <- generation
				<-ctx.Done()
				if generation == 1 {
					<-oldReturned
				}
				return serviceclient.ChangeMarker{}, ctx.Err()
			}
			return source
		}
		binding := declare(1)
		other := fixtureSource(domain.ToolSorage, "/else", "ndjson")
		other.Open = idleStream
		b := New(func(_ context.Context, _ Viewer, tool domain.ToolID) ([]Source, error) {
			if tool == "" {
				return []Source{binding, other}, nil
			}
			return []Source{binding}, nil
		}, nil)
		defer b.Close()
		defer func() {
			select {
			case <-oldReturned:
			default:
				close(oldReturned)
			}
		}()
		s := subscribe(t, b, localViewer, Visible, "")
		if got := <-entered; got != 1 {
			t.Fatal(got)
		}
		nextFrame(t, s, "snapshot")
		nextFrame(t, s, "snapshot")
		synctest.Wait()
		binding = declare(2)
		b.Refresh(binding.Tool)
		frame := nextFrame(t, s, "resync")
		if frame.Tool != binding.Tool {
			t.Fatalf("resync for unrelated tool: %+v", frame)
		}
		synctest.Wait()
		if len(entered) != 0 {
			t.Fatal("replacement started before old wait returned")
		}
		close(oldReturned)
		nextFrame(t, s, "snapshot")
		if got := <-entered; got != 2 {
			t.Fatal(got)
		}
		synctest.Wait()
		if kinds := pending(s); len(kinds) != 0 {
			t.Fatalf("unexpected resync delivery: %v", kinds)
		}
	})
}

func TestSSESharedResyncCursorSurvivesSubscriberDeparture(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const head = "epoch:15"
		resyncRead, finishResync := make(chan struct{}), make(chan struct{})
		resumed := make(chan string, 1)
		first := fixtureSource(domain.ToolHaeryong, "/events", "sse")
		second := first
		first.Open = func(ctx context.Context, resume string, opened func() error, _ func(Observation)) (string, error) {
			if err := opened(); err != nil {
				return resume, err
			}
			close(resyncRead)
			select {
			case <-ctx.Done():
				return resume, ctx.Err()
			case <-finishResync:
				return head, ErrResync
			}
		}
		second.Open = func(ctx context.Context, resume string, opened func() error, emit func(Observation)) (string, error) {
			resumed <- resume
			return idleStream(ctx, resume, opened, emit)
		}
		b := New(func(_ context.Context, view Viewer, _ domain.ToolID) ([]Source, error) {
			if view.PrincipalRef == localViewer.PrincipalRef {
				return []Source{first}, nil
			}
			return []Source{second}, nil
		}, nil)
		defer b.Close()
		initial := subscribe(t, b, localViewer, Visible, "")
		frame := nextFrame(t, initial, "snapshot")
		remaining := subscribe(t, b, Viewer{Origin: Local, PrincipalRef: "second"}, Visible, frame.Cursor)
		defer remaining.Close()
		<-resyncRead
		// The first stream has read the resync. Remove its subscriber
		// before the broker creates the replacement from the other source.
		initial.Close()
		close(finishResync)
		nextFrame(t, remaining, "resync")
		if cursor := <-resumed; cursor != head {
			t.Fatalf("replacement stream Last-Event-ID = %q, want %q", cursor, head)
		}
		nextFrame(t, remaining, "snapshot")
	})
}

func TestSSEResyncSnapshotRetriesAfterFailedReconnect(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const head = "epoch:19"
		resync := make(chan struct{})
		cursors := make(chan string, 3)
		source := fixtureSource(domain.ToolHaeryong, "/events", "sse")
		var reads atomic.Int32
		source.Read = func(context.Context, string) (Observation, error) {
			return Observation{Native: []byte(fmt.Sprintf(`{"snapshot":%d}`, reads.Add(1)))}, nil
		}
		attempts := 0
		source.Open = func(ctx context.Context, resume string, opened func() error, emit func(Observation)) (string, error) {
			attempts++
			cursors <- resume
			switch attempts {
			case 1:
				if err := opened(); err != nil {
					return resume, err
				}
				<-resync
				return head, ErrResync
			case 2:
				return resume, serviceclient.ErrUnavailable
			default:
				before := reads.Load()
				if err := opened(); err != nil {
					return resume, err
				}
				if reads.Load() <= before {
					t.Error("verified reconnect skipped its replacement snapshot")
				}
				emit(Observation{Native: []byte(`{"live":true}`)})
				<-ctx.Done()
				return resume, ctx.Err()
			}
		}
		b := fixtureBroker(source)
		defer b.Close()
		s := subscribe(t, b, localViewer, Visible, "")
		nextFrame(t, s, "snapshot")
		close(resync)
		nextFrame(t, s, "resync")
		for i, want := range []string{"", head, head} {
			if cursor := <-cursors; cursor != want {
				t.Fatalf("attempt %d Last-Event-ID = %q, want %q", i+1, cursor, want)
			}
		}
		nextFrame(t, s, "snapshot")
		nextFrame(t, s, "event")
	})
}

func TestPodwaySSEUsesTheBrowserProjection(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		source := fixtureSource(domain.ToolPodway, contracts.PodwayObserveID, "sse")
		source.Remote, source.Open = true, idleStream
		source.Read = func(context.Context, string) (Observation, error) {
			read, err := contracts.DecodeRead(contracts.ReadRegistration{Tool: source.Tool, ID: source.Stream, Profile: contracts.ProfilePodway,
				Schemas: []string{"podway.observation-result/v8"}, Remote: true}, contracts.ReadInput{ExitCode: new(0), Body: []byte(
				`{"schema":"podway.output/v4","generated_at":"now","workspace":{"uuid":"w","latest_workspace_sequence":1,"root":"/secret"},
				"result":{"schema":"podway.observation-result/v8","title":"See /Volumes/secret/file and %2FUsers%2Fprivate%20file then https://example.invalid/docs%2Fread",
				"cursor":{"session":"aq%3Apodway%3Arequest-key%3APRIVATE","aq:podway:mutation-key:PRIVATE":"hidden"},
				"guidance":{"ready":true,"available_operations":["SECRET"]},"allowed_actions":["SECRET"],
				"lifecycle_guidance":{"activity":"current","current_terminal_disposition":true,
					"operations":[{"command":"session.reset","requires_explicit_authorization":true}]},
				"mutation_templates":["SECRET"],"recovery":["SECRET"]}}`)})
			if err != nil {
				return Observation{}, err
			}
			return FromRead(read)
		}
		b := fixtureBroker(source)
		defer b.Close()
		for _, origin := range []Origin{Local, Remote} {
			s := subscribe(t, b, Viewer{Origin: origin, PrincipalRef: "owner"}, Visible, "")
			frame := nextFrame(t, s, "snapshot")
			raw, err := json.Marshal(frame)
			if err != nil || strings.Contains(string(raw), "SECRET") || strings.Contains(string(raw), "PRIVATE") ||
				strings.Contains(string(raw), "Volumes/secret") || strings.Contains(string(raw), "session.reset") ||
				!strings.Contains(string(raw), `"ready":true`) {
				t.Fatalf("origin=%v frame=%s err=%v", origin, raw, err)
			}
			if !strings.Contains(string(raw), "See [path redacted] and [path redacted] then https://example.invalid/docs%2Fread") {
				t.Fatalf("origin=%v redacted text: %s", origin, raw)
			}
			if origin == Local && !strings.Contains(string(raw), `"activity":"current"`) {
				t.Fatalf("local lifecycle metadata: %s", raw)
			}
		}
	})
}
