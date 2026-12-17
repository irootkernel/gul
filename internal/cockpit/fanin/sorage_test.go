package fanin

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	"github.com/rootkernel/gul/internal/domain"
	"github.com/rootkernel/gul/test/acceptance/handoffs"
)

func TestSorageWatchPreservesAPIPathAndRedactsHostPaths(t *testing.T) {
	reg := contracts.ReadRegistration{
		Tool:    domain.ToolSorage,
		ID:      "handoff.list",
		Profile: contracts.ProfileSorage,
		Schemas: []string{string(contracts.ProfileSorage)},
		Remote:  true,
	}
	payload := `{"ok":true,"data":{"handoffs":[` +
		`{"id":"h-api","title":"Fix /api/v1/memos","reviewState":"awaiting_recipient","rowVersion":1,"revision":1},` +
		`{"id":"h-leak","title":"Leak /Users/canary/secret/doc.md","reviewState":"awaiting_recipient","rowVersion":1,"revision":1},` +
		`{"id":"h-mixed","title":"Fix /api/v1/memos at file:///private/tmp/canary/doc.md","reviewState":"awaiting_recipient","rowVersion":1,"revision":1},` +
		`{"id":"h-quoted","title":"Fix \"/api/v1/memos at /Users/canary/secret.md\"","reviewState":"awaiting_recipient","rowVersion":1,"revision":1},` +
		`{"id":"h-query","title":"Fix /api/v1/memos?path=/Users/canary/secret.md","reviewState":"awaiting_recipient","rowVersion":1,"revision":1},` +
		`{"id":"h-md-file","title":"Fix /api/v1/memos at **file://localhost/Users/canary/secret.md**","reviewState":"awaiting_recipient","rowVersion":1,"revision":1},` +
		`{"id":"h-md-italic","title":"_file:///Users/canary/secret.md_ and ~~/Users/canary/secret.md~~","reviewState":"awaiting_recipient","rowVersion":1,"revision":1},` +
		`{"id":"h-md-safe","title":"Fix **/api/v1/memos** and https://example.com/api/v1/memos","reviewState":"awaiting_recipient","rowVersion":1,"revision":1}` +
		`],"nextCursor":null},"meta":{"requestId":"watch-r203"}}`
	read, err := contracts.DecodeRead(reg, contracts.ReadInput{HTTPStatus: 200, Body: []byte(payload)})
	if err != nil {
		t.Fatalf("DecodeRead: %v", err)
	}

	source := Source{
		Key:     Key{Tool: domain.ToolSorage, Stream: "handoffs"},
		DataKey: "sorage.handoffs",
		Mode:    "poll",
		Remote:  true,
	}
	b := New(nil, nil)
	defer b.Close()

	for _, origin := range []Origin{Local, Remote} {
		sub := &Subscription{
			broker: b,
			ctx:    t.Context(),
			viewer: Viewer{Origin: origin, PrincipalRef: "viewer-1"},
		}
		frame, ok := sub.project(entry{
			source: source,
			kind:   "snapshot",
			value:  Observation{Read: &read, Native: read.LocalData()},
		})
		if !ok {
			t.Fatalf("origin=%v: project returned ok=false", origin)
		}
		raw, err := json.Marshal(frame.Data)
		if err != nil {
			t.Fatalf("origin=%v: marshal frame.Data: %v", origin, err)
		}
		text := string(raw)
		if !strings.Contains(text, `"title":"Fix /api/v1/memos"`) {
			t.Errorf("origin=%v: Watch dropped API-path title: %s", origin, text)
		}
		if !strings.Contains(text, `"title":"Leak [path redacted]"`) {
			t.Errorf("origin=%v: Watch did not redact host path title consistently with Invoke: %s", origin, text)
		}
		if !strings.Contains(text, `"title":"Fix /api/v1/memos at [path redacted]"`) {
			t.Errorf("origin=%v: Watch mixed title mismatch: %s", origin, text)
		}
		if !strings.Contains(text, `"title":"Fix \"/api/v1/memos at [path redacted]\""`) {
			t.Errorf("origin=%v: Watch quoted mixed title mismatch: %s", origin, text)
		}
		if !strings.Contains(text, `"title":"Fix /api/v1/memos?path=[path redacted]"`) {
			t.Errorf("origin=%v: Watch query mixed title mismatch: %s", origin, text)
		}
		if !strings.Contains(text, `"title":"Fix /api/v1/memos at **[path redacted]**"`) {
			t.Errorf("origin=%v: Watch markdown file URI title mismatch: %s", origin, text)
		}
		if !strings.Contains(text, `"title":"_[path redacted]_ and ~~[path redacted]~~"`) {
			t.Errorf("origin=%v: Watch markdown italic/strikethrough title mismatch: %s", origin, text)
		}
		if !strings.Contains(text, `"title":"Fix **/api/v1/memos** and https://example.com/api/v1/memos"`) {
			t.Errorf("origin=%v: Watch markdown safe API/URL title mismatch: %s", origin, text)
		}
		for _, leaked := range []string{"/Users/", "/private/tmp/", "file://", "localhost", "canary", "secret"} {
			if strings.Contains(text, leaked) {
				t.Errorf("origin=%v: Watch leaked %q in %s", origin, leaked, text)
			}
		}
	}

	// Verify eventFilter.clean directly (e.g. for local raw native events) also
	// enforces the exact same rule on Sorage prose fields while stripping
	// absolute paths from non-prose fields.
	f := resourceFilter(source)
	cleaned := f.clean(map[string]any{
		"title":       "Fix **/api/v1/memos**",
		"description": `Fix "/api/v1/memos at **file://localhost/Users/canary/secret.md**"`,
		"body":        "Fix /api/v1/memos?path=/Users/canary/secret.md and _file:///Users/canary/secret.md_ and ~~/Users/canary/secret.md~~",
		"nonProse":    "/api/v1/memos",
	}).(map[string]any)
	if cleaned["title"] != "Fix **/api/v1/memos**" {
		t.Fatalf("clean(title) = %#v, want %q", cleaned["title"], "Fix **/api/v1/memos**")
	}
	if cleaned["description"] != `Fix "/api/v1/memos at **[path redacted]**"` {
		t.Fatalf("clean(description) = %#v, want %q", cleaned["description"], `Fix "/api/v1/memos at **[path redacted]**"`)
	}
	if cleaned["body"] != "Fix /api/v1/memos?path=[path redacted] and _[path redacted]_ and ~~[path redacted]~~" {
		t.Fatalf("clean(body) = %#v, want %q", cleaned["body"], "Fix /api/v1/memos?path=[path redacted] and _[path redacted]_ and ~~[path redacted]~~")
	}
	if _, present := cleaned["nonProse"]; present {
		t.Fatalf("non-prose slash field should still be dropped by eventFilter.safe: %#v", cleaned)
	}
}

func sorageChangesObservation(t *testing.T, epoch, marker, handoffs string) Observation {
	t.Helper()
	reg := contracts.ReadRegistration{
		Tool:    domain.ToolSorage,
		ID:      "runtime.changes",
		Profile: contracts.ProfileSorage,
		Schemas: []string{string(contracts.ProfileSorage)},
		Remote:  true,
	}
	payload := `{"ok":true,"data":{"epoch":"` + epoch + `","marker":"` + marker + `","domains":{"handoffs":"` + handoffs + `","memos":"m-1","channels":"c-1"}},"meta":{"requestId":"req-changes"}}`
	read, err := contracts.DecodeRead(reg, contracts.ReadInput{HTTPStatus: 200, Body: []byte(payload)})
	if err != nil {
		t.Fatalf("DecodeRead: %v", err)
	}
	obs, err := FromRead(read)
	if err != nil {
		t.Fatalf("FromRead: %v", err)
	}
	return obs
}

func TestSorageWatchRefreshFailureEmitsBindingLost(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var failResolve atomic.Bool
		obs := sorageChangesObservation(t, "ep-1", "mk-1", "h-1")
		b := New(func(_ context.Context, _ Viewer, tool domain.ToolID) ([]Source, error) {
			if tool != "" && tool != domain.ToolSorage {
				return nil, nil
			}
			if failResolve.Load() {
				return nil, serviceclient.ErrUnavailable
			}
			return []Source{{
				Key:          Key{Tool: domain.ToolSorage, Stream: "changes"},
				DataKey:      SorageChangesDataKey,
				Mode:         "poll",
				SnapshotPoll: true,
				Remote:       true,
				Read: func(context.Context, string) (Observation, error) {
					return obs, nil
				},
			}}, nil
		}, nil)
		defer b.Close()

		sub := subscribe(t, b, Viewer{Tool: domain.ToolSorage, Origin: Local, PrincipalRef: "owner"}, Focused, "")
		wildcard := subscribe(t, b, Viewer{Origin: Remote, PrincipalRef: "stranger"}, Focused, "")
		first := nextFrame(t, sub, "snapshot")
		if first.Tool != domain.ToolSorage || first.Source != SorageChangesDataKey || first.State != "" || first.Error != nil {
			t.Fatalf("unexpected initial live snapshot: %+v", first)
		}
		_ = nextFrame(t, wildcard, "snapshot")

		failResolve.Store(true)
		b.Refresh(domain.ToolSorage)

		lost := nextFrame(t, sub, "snapshot")
		if lost.Tool != domain.ToolSorage || lost.Source != SorageChangesDataKey ||
			lost.State != string(contracts.ActionUnavailable) ||
			lost.Error == nil || lost.Error.Code != BindingLost || lost.Error.Class != contracts.ActionUnavailable {
			t.Fatalf("refresh loss frame = %+v, want binding_lost unavailable snapshot", lost)
		}
		// A wildcard Watch must remain quiet when Sorage loses access or exposure.
		synctest.Wait()
		if got := pending(wildcard); len(got) != 0 || wildcard.sorageLost != 0 {
			t.Fatalf("wildcard Watch received unexpected Sorage loss state: pending=%v sorageLost=%d", got, wildcard.sorageLost)
		}
	})
}

func TestSorageWatchPollFailureEmitsUnavailableAndRecovers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var phase atomic.Int32 // 0 = live, 1 = unavailable, 2 = recovered (same marker)
		obs := sorageChangesObservation(t, "ep-1", "mk-live", "h-live")
		b := New(func(_ context.Context, _ Viewer, tool domain.ToolID) ([]Source, error) {
			if tool != "" && tool != domain.ToolSorage {
				return nil, nil
			}
			return []Source{{
				Key:          Key{Tool: domain.ToolSorage, Stream: "changes"},
				DataKey:      SorageChangesDataKey,
				Mode:         "poll",
				SnapshotPoll: true,
				Remote:       true,
				Read: func(context.Context, string) (Observation, error) {
					switch phase.Load() {
					case 1:
						return Observation{}, serviceclient.ErrUnavailable
					default:
						return obs, nil
					}
				},
			}}, nil
		}, nil)
		defer b.Close()

		sub := subscribe(t, b, Viewer{Tool: domain.ToolSorage, Origin: Local, PrincipalRef: "owner"}, Focused, "")
		first := nextFrame(t, sub, "snapshot")
		if first.Tool != domain.ToolSorage || first.Source != SorageChangesDataKey || first.Error != nil {
			t.Fatalf("initial frame = %+v, want live snapshot", first)
		}

		// Daemon stops while binding stays in place -> next poll fails with ErrUnavailable
		// and immediately emits a binding_lost unavailable snapshot.
		phase.Store(1)
		lost := nextFrame(t, sub, "snapshot")
		if lost.Tool != domain.ToolSorage || lost.Source != SorageChangesDataKey ||
			lost.State != string(contracts.ActionUnavailable) ||
			lost.Error == nil || lost.Error.Code != BindingLost || lost.Error.Class != contracts.ActionUnavailable {
			t.Fatalf("poll loss frame = %+v, want binding_lost unavailable snapshot", lost)
		}

		// Daemon recovers with the exact same snapshot payload/marker -> must re-emit live snapshot.
		phase.Store(2)
		recovered := nextFrame(t, sub, "snapshot")
		if recovered.Tool != domain.ToolSorage || recovered.Source != SorageChangesDataKey ||
			recovered.State != "" || recovered.Error != nil || len(recovered.Data) == 0 {
			t.Fatalf("recovered frame = %+v, want live data snapshot", recovered)
		}
	})
}

func TestSorageWatchDottedMarkerAndEpochRotationResync(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		reg := contracts.ReadRegistration{
			Tool:    domain.ToolSorage,
			ID:      "runtime.changes",
			Profile: contracts.ProfileSorage,
			Schemas: []string{string(contracts.ProfileSorage)},
			Remote:  true,
		}
		raw1 := []byte(`{"ok":true,"data":{"epoch":"ep-1","marker":"mk-1","domains":{"handoffs":"h-1","memos":"m-1","channels":"c-1"}},"meta":{"requestId":"r1"}}`)
		obs1, err := observe(raw1, reg, 200, "data.marker", false)
		if err != nil || obs1.Marker != "mk-1" {
			t.Fatalf("dotted marker observe = %+v err=%v, want marker mk-1", obs1, err)
		}
		raw2 := []byte(`{"ok":true,"data":{"epoch":"ep-2","marker":"mk-2","domains":{"handoffs":"h-2","memos":"m-1","channels":"c-1"}},"meta":{"requestId":"r2"}}`)
		obs2, err := observe(raw2, reg, 200, "data.marker", false)
		if err != nil || obs2.Marker != "mk-2" {
			t.Fatalf("dotted marker observe2 = %+v err=%v", obs2, err)
		}
		var rotated atomic.Bool
		var emittedResync atomic.Bool
		b := New(func(_ context.Context, _ Viewer, tool domain.ToolID) ([]Source, error) {
			if tool != "" && tool != domain.ToolSorage {
				return nil, nil
			}
			return []Source{{
				Key:          Key{Tool: domain.ToolSorage, Stream: "changes"},
				DataKey:      SorageChangesDataKey,
				Mode:         "poll",
				SnapshotPoll: true,
				Remote:       true,
				Read: func(context.Context, string) (Observation, error) {
					if rotated.Load() {
						if emittedResync.CompareAndSwap(false, true) {
							return Observation{}, ErrResync
						}
						return obs2, nil
					}
					return obs1, nil
				},
			}}, nil
		}, nil)
		defer b.Close()

		sub := subscribe(t, b, Viewer{Tool: domain.ToolSorage, Origin: Remote, PrincipalRef: "owner"}, Focused, "")
		first := nextFrame(t, sub, "snapshot")
		if first.Source != SorageChangesDataKey || first.Data["epoch"] != "ep-1" || first.Data["marker"] != "mk-1" {
			t.Fatalf("initial changes frame = %+v", first)
		}
		rotated.Store(true)
		resync := nextFrame(t, sub, "resync")
		if resync.Tool != domain.ToolSorage || resync.Source != SorageChangesDataKey {
			t.Fatalf("resync frame = %+v, want sorage.changes resync", resync)
		}
		after := nextFrame(t, sub, "snapshot")
		if after.Source != SorageChangesDataKey || after.Data["epoch"] != "ep-2" || after.Data["marker"] != "mk-2" {
			t.Fatalf("post-resync frame = %+v, want ep-2/mk-2", after)
		}
	})
}

func TestSorageBindServiceSendsActorAndPassiveReadHeaders(t *testing.T) {
	fx := handoffs.Start(t, handoffs.Options{})
	fx.ForbidStateTokenRead(t)
	reg, err := serviceclient.SorageRegistration(fx.Registration())
	if err != nil {
		t.Fatalf("SorageRegistration: %v", err)
	}
	client, err := serviceclient.Connect(t.Context(), reg)
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	t.Cleanup(client.CloseIdleConnections)

	src, err := BindService(
		Source{Key: Key{Tool: domain.ToolSorage, Stream: "changes"}, DataKey: SorageChangesDataKey, Remote: true},
		client,
		0,
		serviceclient.Request{},
		ServiceBinding{
			Event: client.ReadRegistration("runtime.changes", "runtime.changes", []string{string(contracts.ProfileSorage)}, nil, true),
		},
	)
	if err != nil {
		t.Fatalf("BindService: %v", err)
	}
	obs, err := src.Read(t.Context(), "ignored-marker")
	if err != nil || obs.Marker == "" {
		t.Fatalf("src.Read = %+v err=%v", obs, err)
	}

	var sawDescribe, sawOperations, sawChanges bool
	for _, call := range fx.Calls() {
		if call.Headers.Get("Authorization") != "" {
			t.Errorf("unexpected Authorization header on %s %s", call.Method, call.Path)
		}
		if call.Headers.Get("Aquarium-Actor") != "user" {
			t.Errorf("missing Aquarium-Actor: user on %s %s: %+v", call.Method, call.Path, call.Headers)
		}
		if call.Headers.Get("Aquarium-Actor-Via") != "gul" {
			t.Errorf("missing Aquarium-Actor-Via: gul on %s %s: %+v", call.Method, call.Path, call.Headers)
		}
		if call.Headers.Get("Aquarium-Client") == "" {
			t.Errorf("missing Aquarium-Client on %s %s: %+v", call.Method, call.Path, call.Headers)
		}
		switch call.Path {
		case "/aquarium/v1/describe":
			sawDescribe = true
		case contracts.SorageManifestPath:
			sawOperations = true
		case "/api/v1/changes":
			sawChanges = true
			if call.Method != http.MethodGet || call.Query != "" || call.Headers.Get("Aquarium-Passive-Read") != "1" {
				t.Errorf("unexpected /api/v1/changes poll call: %+v", call)
			}
		}
	}
	if !sawDescribe || !sawOperations || !sawChanges {
		t.Fatalf("expected describe=%t operations=%t changes=%t", sawDescribe, sawOperations, sawChanges)
	}
}
