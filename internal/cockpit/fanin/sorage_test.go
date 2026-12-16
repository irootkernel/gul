package fanin

import (
	"context"
	"encoding/json"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	"github.com/rootkernel/gul/internal/domain"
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

func sorageSnapshotObservation(t *testing.T, id string) Observation {
	t.Helper()
	reg := contracts.ReadRegistration{
		Tool:    domain.ToolSorage,
		ID:      "handoff.list",
		Profile: contracts.ProfileSorage,
		Schemas: []string{string(contracts.ProfileSorage)},
		Remote:  true,
	}
	payload := `{"ok":true,"data":{"handoffs":[{"id":"` + id + `","title":"Title ` + id + `","reviewState":"awaiting_recipient","rowVersion":1,"revision":1}],"nextCursor":null},"meta":{"requestId":"req-` + id + `"}}`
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
		obs := sorageSnapshotObservation(t, "h-1")
		b := New(func(_ context.Context, _ Viewer, tool domain.ToolID) ([]Source, error) {
			if tool != "" && tool != domain.ToolSorage {
				return nil, nil
			}
			if failResolve.Load() {
				return nil, serviceclient.ErrUnavailable
			}
			return []Source{{
				Key:          Key{Tool: domain.ToolSorage, Stream: "handoffs"},
				DataKey:      "sorage.handoffs",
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
		if first.Tool != domain.ToolSorage || first.Source != "sorage.handoffs" || first.State != "" || first.Error != nil {
			t.Fatalf("unexpected initial live snapshot: %+v", first)
		}
		_ = nextFrame(t, wildcard, "snapshot")

		failResolve.Store(true)
		b.Refresh(domain.ToolSorage)

		lost := nextFrame(t, sub, "snapshot")
		if lost.Tool != domain.ToolSorage || lost.Source != "sorage.handoffs" ||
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
		var phase atomic.Int32 // 0 = live, 1 = unavailable, 2 = recovered (same digest)
		obs := sorageSnapshotObservation(t, "h-live")
		b := New(func(_ context.Context, _ Viewer, tool domain.ToolID) ([]Source, error) {
			if tool != "" && tool != domain.ToolSorage {
				return nil, nil
			}
			return []Source{{
				Key:          Key{Tool: domain.ToolSorage, Stream: "handoffs"},
				DataKey:      "sorage.handoffs",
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
		if first.Tool != domain.ToolSorage || first.Source != "sorage.handoffs" || first.Error != nil {
			t.Fatalf("initial frame = %+v, want live snapshot", first)
		}

		// Daemon stops while binding stays in place -> next poll fails with ErrUnavailable
		// and immediately emits a binding_lost unavailable snapshot.
		phase.Store(1)
		lost := nextFrame(t, sub, "snapshot")
		if lost.Tool != domain.ToolSorage || lost.Source != "sorage.handoffs" ||
			lost.State != string(contracts.ActionUnavailable) ||
			lost.Error == nil || lost.Error.Code != BindingLost || lost.Error.Class != contracts.ActionUnavailable {
			t.Fatalf("poll loss frame = %+v, want binding_lost unavailable snapshot", lost)
		}

		// Daemon recovers with the exact same snapshot payload/digest -> must re-emit live snapshot.
		phase.Store(2)
		recovered := nextFrame(t, sub, "snapshot")
		if recovered.Tool != domain.ToolSorage || recovered.Source != "sorage.handoffs" ||
			recovered.State != "" || recovered.Error != nil || len(recovered.Data) == 0 {
			t.Fatalf("recovered frame = %+v, want live data snapshot", recovered)
		}
	})
}
