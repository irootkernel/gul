package fanin

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	"github.com/rootkernel/gul/internal/domain"
)

func TestResourceOnlyPrincipalHandleIsFiltered(t *testing.T) {
	b := New(nil, nil)
	defer b.Close()
	for _, field := range []string{"render_session_id", "handle_id", "principal_handle", "registered_selector"} {
		source := fixtureSource(domain.ToolHaeryong, "renders", "sse")
		source.ResourceParams = map[string]string{field: "scope-handle"}
		source.PrincipalFields = []string{"registered_selector"}
		source.Owns = func(_ context.Context, viewer Viewer, handle string) bool {
			return viewer.PrincipalRef == "owner" && handle == "scope-handle"
		}
		item := entry{source: source, kind: "event", value: Observation{Native: []byte(`{"state":"ready"}`)}}
		owner := subscribe(t, b, localViewer, Hidden, "")
		other := subscribe(t, b, Viewer{Origin: Desktop, PrincipalRef: "other"}, Hidden, "")
		if frame, ok := owner.project(item); !ok || frame.Data["state"] != "ready" {
			t.Fatalf("%s: owner lost access: %+v", field, frame)
		}
		if frame, ok := other.project(item); ok {
			t.Fatalf("%s: cross-principal frame: %+v", field, frame)
		}
		item.kind = "resync"
		if _, ok := other.project(item); ok {
			t.Fatalf("%s: cross-principal resync", field)
		}
	}
}

func TestWrappedHaepariReasonNeverReachesBrowser(t *testing.T) {
	b := New(nil, nil)
	defer b.Close()
	source := fixtureSource(domain.ToolHaepari, "jobs", "ndjson")
	source.Remote = true
	raw := []byte(`{"schema":"haepari.observer/v1","type":"page","reason":"at </Users/example/private>","events":{
		"events":[{"kind":"interrupted","payload":{"from":"running","reason":"(/Users/a/b)"}}]}}`)
	read, err := contracts.DecodeRead(contracts.ReadRegistration{Tool: source.Tool, ID: "events", Profile: contracts.ProfileHaepari,
		Remote: true, Schemas: []string{"haepari.observer/v1"}}, contracts.ReadInput{Body: raw, HTTPStatus: 200})
	if err != nil {
		t.Fatal(err)
	}
	item := entry{source: source, kind: "event", value: Observation{Read: &read, Native: raw}}
	for _, origin := range []Origin{Local, Desktop, Remote} {
		sub := subscribe(t, b, Viewer{Origin: origin, PrincipalRef: "owner"}, Hidden, "")
		frame, ok := sub.project(item)
		data, err := json.Marshal(frame)
		if !ok || err != nil || strings.Contains(string(data), "/Users/") || !strings.Contains(string(data), "running") {
			t.Fatalf("%s: %s, %v", origin, data, err)
		}
	}
}

func TestHiddenSubscriberSeesResyncBeforeRefocusSnapshot(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		reset := make(chan struct{}, 1)
		source := fixtureSource(domain.ToolHaeryong, "observe", "sse")
		source.Open = func(ctx context.Context, _ string, opened func() error, _ func(Observation)) (string, error) {
			if err := opened(); err != nil {
				return "", err
			}
			select {
			case <-reset:
				return "", ErrResync
			case <-ctx.Done():
				return "", ctx.Err()
			}
		}
		b := fixtureBroker(source)
		defer b.Close()
		healthy := subscribe(t, b, localViewer, Visible, "")
		hidden := subscribe(t, b, localViewer, Hidden, "")
		nextFrame(t, healthy, "snapshot")
		reset <- struct{}{}
		nextFrame(t, healthy, "resync")
		nextFrame(t, healthy, "snapshot")
		if !b.Focus(hidden.ID, localViewer, Visible) {
			t.Fatal("focus rejected")
		}
		nextFrame(t, hidden, "resync")
		nextFrame(t, hidden, "snapshot")
	})
}

func TestLateSubscribeRetriesResolutionAcrossRefresh(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		resolving := make(chan struct{})
		release := make(chan struct{})
		var generation atomic.Uint64
		generation.Store(1)
		b := New(func(ctx context.Context, _ Viewer, _ domain.ToolID) ([]Source, error) {
			n := generation.Load()
			if n == 1 {
				close(resolving)
				select {
				case <-ctx.Done():
					return nil, ctx.Err()
				case <-release:
				}
			}
			source := fixtureSource(domain.ToolHaeryong, "observe", "ndjson")
			source.Generation, source.Open = n, idleStream
			source.Read = func(context.Context, string) (Observation, error) {
				data, _ := json.Marshal(map[string]uint64{"generation": n})
				return Observation{Native: data}, nil
			}
			return []Source{source}, nil
		}, nil)
		defer b.Close()
		result := make(chan *Subscription, 1)
		fail := make(chan error, 1)
		go func() {
			sub, err := b.Subscribe(t.Context(), localViewer, Visible, "")
			if err != nil {
				fail <- err
			} else {
				result <- sub
			}
		}()
		<-resolving
		generation.Store(2)
		b.Refresh(domain.ToolHaeryong)
		close(release)
		select {
		case err := <-fail:
			t.Fatal(err)
		case sub := <-result:
			nextFrame(t, sub, "resync")
			if got := nextFrame(t, sub, "snapshot").Data["generation"]; got != json.Number("2") {
				t.Fatalf("stale registration delivered: %v", got)
			}
		}
	})
}

func TestPollCooldownSurvivesImmediateReconnect(t *testing.T) {
	for _, maintenance := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			var calls atomic.Int32
			source := fixtureSource(domain.ToolPodway, "status --compact", "poll")
			source.CLIRead = "status --compact"
			source.Read = func(context.Context, string) (Observation, error) {
				calls.Add(1)
				if maintenance {
					return Observation{}, pollFailure("WORKSPACE_MAINTENANCE")
				}
				return Observation{Native: []byte(`{"state":"ready"}`)}, nil
			}
			b := fixtureBroker(source)
			defer b.Close()
			first := subscribe(t, b, localViewer, Visible, "")
			synctest.Wait()
			first.Close()
			synctest.Wait()
			subscribe(t, b, localViewer, Focused, "")
			synctest.Wait()
			delay := 10 * time.Second
			if maintenance {
				delay = 30 * time.Second
			}
			time.Sleep(delay - time.Millisecond)
			synctest.Wait()
			if got := calls.Load(); got != 1 {
				t.Fatalf("reconnected poll bypassed %s cooldown: %d calls", delay, got)
			}
			time.Sleep(time.Millisecond)
			synctest.Wait()
			if got := calls.Load(); got != 2 {
				t.Fatalf("poll did not resume at %s: %d calls", delay, got)
			}
			if maintenance {
				time.Sleep(59 * time.Second)
				synctest.Wait()
				if got := calls.Load(); got != 2 {
					t.Fatalf("maintenance backoff reset on reconnect: %d calls", got)
				}
				time.Sleep(time.Second)
				synctest.Wait()
				if got := calls.Load(); got != 3 {
					t.Fatalf("poll did not resume after 60s maintenance: %d calls", got)
				}
			}
		})
	}
}

func TestPollDeltaLeavesFullSnapshotForJoiningView(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		source := fixtureSource(domain.ToolSorage, "changed", "poll")
		source.Read = func(_ context.Context, marker string) (Observation, error) {
			if marker == "" {
				return Observation{Native: []byte(`{"items":["first","second"]}`), Marker: "one"}, nil
			}
			return Observation{Native: []byte(`{"changed":"second"}`), Marker: "two"}, nil
		}
		b := fixtureBroker(source)
		defer b.Close()
		first := subscribe(t, b, localViewer, Visible, "")
		nextFrame(t, first, "snapshot")
		time.Sleep(10 * time.Second)
		if frame := nextFrame(t, first, "event"); frame.Data["changed"] != "second" {
			t.Fatal(frame)
		}
		joining := subscribe(t, b, localViewer, Visible, "")
		if frame := nextFrame(t, joining, "snapshot"); len(frame.Data["items"].([]any)) != 2 {
			t.Fatal(frame)
		}
		if frame := nextFrame(t, joining, "event"); frame.Data["changed"] != "second" {
			t.Fatal(frame)
		}
	})
}

func TestOverflowHoldsCursorAndDropsEventsSupersededByRecovery(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		source := fixtureSource(domain.ToolSorage, "observe", "sse")
		healthy := fixtureSource(domain.ToolHaeryong, "watch", "ndjson")
		source.Open, healthy.Open = idleStream, idleStream
		var reads atomic.Int32
		readStarted, finishRead := make(chan struct{}), make(chan struct{})
		source.Read = func(ctx context.Context, _ string) (Observation, error) {
			if reads.Add(1) == 2 {
				close(readStarted)
				select {
				case <-ctx.Done():
					return Observation{}, ctx.Err()
				case <-finishRead:
				}
			}
			return Observation{Native: []byte(`{"state":"fresh"}`)}, nil
		}
		b := fixtureBroker(source, healthy)
		defer b.Close()
		s := subscribe(t, b, localViewer, Visible, "")
		nextFrame(t, s, "snapshot")
		cursor := nextFrame(t, s, "snapshot").Cursor
		publish := func(source Source, state string) {
			b.mu.Lock()
			defer b.mu.Unlock()
			data, _ := json.Marshal(map[string]string{"state": state})
			b.publish(entry{source: source, kind: "event", value: Observation{Native: data}})
		}
		// Overflow one tool, then enqueue an event from a different tool.
		for range queueLimit + 1 {
			publish(source, "stale")
		}
		publish(healthy, "other")
		if frame := nextFrame(t, s, "event"); frame.Tool != healthy.Tool || frame.Cursor != "" || cursor == "" {
			t.Fatalf("healthy event skipped the overflow cursor: %+v", frame)
		}
		reconnect := subscribe(t, b, localViewer, Visible, cursor)
		nextFrame(t, reconnect, "event") // Healthy tool replay.
		if frame := nextFrame(t, reconnect, "resync"); frame.Tool != source.Tool {
			t.Fatalf("reconnect lost the overflow: %+v", frame)
		}
		reconnect.Close()
		nextFrame(t, s, "resync")
		recovered := make(chan Frame, 1)
		go func() {
			frame, _ := s.Next()
			recovered <- frame
		}()
		<-readStarted
		publish(source, "obsolete")
		close(finishRead)
		if frame := <-recovered; frame.Type != "snapshot" || frame.Data["state"] != "fresh" {
			t.Fatalf("recovery frame: %+v", frame)
		}
		publish(source, "after")
		if frame := nextFrame(t, s, "event"); frame.Data["state"] != "after" || frame.Cursor == "" {
			t.Fatalf("stale event or unreleased cursor: %+v", frame)
		}
	})
}

func TestWaitSharesSlotAcrossHiddenAndAuthorizedScopeKeys(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		advanced := make(chan struct{}, 1)
		var active atomic.Int32
		b := New(func(_ context.Context, view Viewer, _ domain.ToolID) ([]Source, error) {
			source := fixtureSource(domain.ToolHaeryong, "wait", "wait")
			source.ScopeKey = view.Workspace
			source.Allowed = func(_ context.Context, v Viewer) bool { return v.Workspace != "a-denied" }
			source.Baseline = func(context.Context) (serviceclient.ChangeMarker, error) {
				return serviceclient.ChangeMarker{Epoch: "one"}, nil
			}
			source.Wait = func(ctx context.Context, after serviceclient.ChangeMarker) (serviceclient.ChangeMarker, error) {
				if active.Add(1) != 1 {
					t.Error("duplicate wait for the resource")
				}
				defer active.Add(-1)
				select {
				case <-ctx.Done():
					return serviceclient.ChangeMarker{}, ctx.Err()
				case <-advanced:
					after.Generation++
					return after, nil
				}
			}
			source.Read = func(context.Context, string) (Observation, error) {
				data, _ := json.Marshal(map[string]string{"scope": view.Workspace})
				return Observation{Native: data, Pair: &serviceclient.ChangeMarker{Epoch: "one", Generation: 1}}, nil
			}
			return []Source{source}, nil
		}, nil)
		defer b.Close()
		subscribe(t, b, Viewer{Origin: Local, PrincipalRef: "owner", Workspace: "a-hidden"}, Hidden, "")
		subscribe(t, b, Viewer{Origin: Local, PrincipalRef: "owner", Workspace: "a-denied"}, Visible, "")
		primary := subscribe(t, b, Viewer{Origin: Local, PrincipalRef: "owner", Workspace: "b"}, Visible, "")
		if frame := nextFrame(t, primary, "snapshot"); frame.Data["scope"] != "b" {
			t.Fatal(frame)
		}
		other := subscribe(t, b, Viewer{Origin: Local, PrincipalRef: "owner", Workspace: "c"}, Visible, "")
		if frame := nextFrame(t, other, "snapshot"); frame.Data["scope"] != "c" {
			t.Fatal(frame)
		}
		nextFrame(t, primary, "snapshot")
		advanced <- struct{}{}
		for _, subscriber := range []*Subscription{primary, other} {
			frame := nextFrame(t, subscriber, "snapshot")
			if frame.Data["scope"] != subscriber.viewer.Workspace {
				t.Fatalf("wrong scope delivered: %+v", frame)
			}
		}
	})
}

func TestSSEOpensBeforeSnapshotAndDeliversBufferedChange(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var opened atomic.Bool
		source := fixtureSource(domain.ToolSorage, "stream", "sse")
		source.Read = func(context.Context, string) (Observation, error) {
			if !opened.Load() {
				t.Error("snapshot read before SSE connection")
			}
			return Observation{Native: []byte(`{"state":"initial"}`)}, nil
		}
		source.Open = func(ctx context.Context, _ string, onOpen func() error, emit func(Observation)) (string, error) {
			opened.Store(true)
			if err := onOpen(); err != nil {
				return "", err
			}
			emit(Observation{Native: []byte(`{"state":"changed"}`)})
			<-ctx.Done()
			return "", ctx.Err()
		}
		b := fixtureBroker(source)
		defer b.Close()
		s := subscribe(t, b, localViewer, Visible, "")
		nextFrame(t, s, "snapshot")
		if frame := nextFrame(t, s, "event"); frame.Data["state"] != "changed" {
			t.Fatal(frame)
		}
	})
}

func TestWaitTransportErrorsBackOffAndCap(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls atomic.Int32
		source := fixtureSource(domain.ToolHaeryong, "wait", "wait")
		source.Baseline = func(context.Context) (serviceclient.ChangeMarker, error) {
			return serviceclient.ChangeMarker{Epoch: "one"}, nil
		}
		source.Wait = func(context.Context, serviceclient.ChangeMarker) (serviceclient.ChangeMarker, error) {
			calls.Add(1)
			return serviceclient.ChangeMarker{}, errors.New("transport unavailable")
		}
		b := fixtureBroker(source)
		defer b.Close()
		subscribe(t, b, localViewer, Visible, "")
		synctest.Wait()
		for i, delay := range []time.Duration{time.Second, 2 * time.Second, 5 * time.Second, 5 * time.Second} {
			time.Sleep(delay - time.Millisecond)
			synctest.Wait()
			if got := calls.Load(); got != int32(i+1) {
				t.Fatalf("wait retried early at %s: %d calls", delay, got)
			}
			time.Sleep(time.Millisecond)
			synctest.Wait()
			if got := calls.Load(); got != int32(i+2) {
				t.Fatalf("wait missing at %s: %d calls", delay, got)
			}
		}
	})
}
