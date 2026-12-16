package host

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/fanin"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	"github.com/rootkernel/gul/internal/domain"
	"github.com/rootkernel/gul/test/acceptance/resources"
)

// These tests run only with GUL_E26_HAEPARI_BIN (TESTING.md#e26-t1-haepari-observer-contract).

func TestHaepariV011Unavailable(t *testing.T) {
	h := resources.StartIsolated(t)
	// R1-30 evidence: v0.1.1 checks protocol headers before routing and has
	// no Describe.
	status, _, body := h.Get(t, "/aquarium/v1/describe", "", nil)
	if status != http.StatusBadRequest || !bytes.Contains(body, []byte("PROTOCOL_UNSUPPORTED")) {
		t.Fatalf("describe without headers: HTTP %d %s", status, body)
	}
	status, contentType, _ := h.Get(t, "/aquarium/v1/describe", "", map[string]string{
		"X-Haepari-Protocol-Min": "1", "X-Haepari-Protocol-Max": "1", "X-Haepari-Protocol": contracts.HaepariObserverProtocol})
	if status != http.StatusNotFound || !strings.HasPrefix(contentType, "text/plain") {
		t.Fatalf("describe with headers: HTTP %d %s", status, contentType)
	}

	f := newPlatform(t)
	f.desktop.save(t, haepariRegistration(h.RootLink(), h.Installation))
	row := platformRow(t, f.desktop.list(t, "haepari", ""), domain.ToolHaepari, domain.ToolUnavailable)
	if row.Registration.GetLocator().GetPath() != h.Root {
		t.Fatalf("saved root %q, want the physical %q", row.Registration.GetLocator().GetPath(), h.Root)
	}
	reg, err := serviceclient.HaepariObserverRegistration(domain.ToolRegistration{ID: domain.ToolHaepari, Enabled: true,
		Locator: domain.ToolLocator{Kind: domain.LocatorRoot, Path: h.Root},
		Pin:     domain.ToolPin{Kind: domain.PinProtocolRange, Min: "1", InstallationID: h.Installation}})
	if err != nil {
		t.Fatal(err)
	}
	if health, err := serviceclient.CheckHealth(t.Context(), reg); health != domain.ToolUnavailable || !errors.Is(err, serviceclient.ErrUnavailable) {
		t.Fatalf("CheckHealth = %s, %v", health, err)
	}
	raw := f.remote.invoke(t, router.Request{Tool: domain.ToolHaepari, Operation: "resources.list"}, http.StatusBadGateway)
	if failure := haepariError(t, raw); failure.Class != contracts.ActionUnavailable {
		t.Fatalf("Invoke: %s", raw)
	}
	f.remote.request(t, platformWatch, map[string]any{"tool": "haepari", "focus": "focused"}, http.StatusServiceUnavailable, nil)
	haepariClean(t, raw, []string{h.Root, h.Home, h.Installation})
}

// haepariAllowed is the §1.9 closed allowlist per object.
var haepariAllowed = map[string][]string{
	"resource": strings.Fields("resource_id kind availability reason capacity occupancy config_revision availability_revision lease_generation advisory_grants advisory_queued idle_since"),
	"job":      strings.Fields("receipt queue_position suite context_refs"),
	"receipt":  strings.Fields("job_id job_revision job_state result_status resource_id slot verdict resource_availability event_cursor admission"),
	"lock":     strings.Fields("lock_id holder state sequence generation slot queued_at queue_deadline granted_at liveness_deadline max_hold_deadline liveness_seconds max_hold_seconds ended_at reason forced context_refs"),
	"batch":    strings.Fields("current_cursor next_cursor more snapshot resync events"),
	"event":    strings.Fields("cursor job_id kind payload"),
	"record":   strings.Fields("schema type job_id cursor reason events"),
}

func haepariSubset(t *testing.T, kind string, value any) map[string]any {
	t.Helper()
	doc, ok := value.(map[string]any)
	if !ok {
		t.Fatalf("%s is not an object: %v", kind, value)
	}
	for key := range doc {
		if !slices.Contains(haepariAllowed[kind], key) {
			t.Fatalf("%s DTO carries %q: %v", kind, key, doc)
		}
	}
	return doc
}

func haepariReceipt(t *testing.T, value any) {
	t.Helper()
	receipt := haepariSubset(t, "receipt", value)
	if receipt["job_id"] == nil {
		t.Fatalf("receipt without job_id: %v", receipt)
	}
	if admission, ok := receipt["admission"].(map[string]any); ok {
		for key := range admission {
			if key != "sequence" && key != "admitted_at" {
				t.Fatalf("admission carries %q", key)
			}
		}
	}
}

// haepariEventAllowed mirrors the 54-kind sensitivity table in Haepari
// docs/contracts/observer.md#sensitivity-classification-and-event-allowlist.
var haepariEventAllowed = map[string][]string{
	"admitted":                   strings.Fields("resource_id submitted_digest"),
	"reserved":                   strings.Fields("slot lease_generation reserved_at"),
	"ready":                      strings.Fields("from"),
	"collecting":                 strings.Fields("from"),
	"cleaning":                   strings.Fields("from"),
	"settling":                   strings.Fields("from"),
	"runner_receipt":             strings.Fields("kind"),
	"workload_observed":          strings.Fields("started workload_outcome native_exit_code native_signal"),
	"execution_deadline":         strings.Fields("termination"),
	"cancel_requested":           strings.Fields("from to deferred"),
	"preparation_stopped":        strings.Fields("reason no_owned_effect outcome"),
	"termination_proven":         strings.Fields("NoOwnedEffect"),
	"finished":                   strings.Fields("verdict cleanup_outcome reason"),
	"interrupted":                strings.Fields("reason from resource"),
	"queue_blocked":              strings.Fields("reason details"),
	"resource_availability":      strings.Fields("availability cause"),
	"awaiting_manual":            strings.Fields("lease_generation required_scenarios manual_deadline"),
	"manual_completed":           strings.Fields("scenarios"),
	"manual_aborted":             strings.Fields("reason"),
	"manual_abandonment_intent":  strings.Fields("reason"),
	"manual_preparation_stopped": strings.Fields("outcome"),
	"diagnostic":                 strings.Fields("schema cause"),
	"reconciliation_required":    strings.Fields("reason"),
	"clock_discontinuity":        strings.Fields("observed_at"),
	"live_reconciliation":        strings.Fields("reason from quarantine_revision"),
	"live_availability_restored": strings.Fields("resource_id quarantine_revision"),
	"phase_intent":               strings.Fields("phase budget_seconds started_at deadline observed_at completed outcome evidence_completeness"),
	"phase_observed":             strings.Fields("phase budget_seconds started_at deadline observed_at completed outcome evidence_completeness"),
	"recovery_intent":            strings.Fields("action next_state automatic no_owned_effect"),
	"no_effect_classified":       strings.Fields("failure_kind vm_unavailable availability_revision"),
	"power_effect_intent":        strings.Fields("effect"),
	"power_command_returned":     strings.Fields("effect success"),
	"power_observed":             strings.Fields("state stage no_command"),
	"power_cessation":            strings.Fields("expected_stage target_power victim_power"),
	"purge_intent":               strings.Fields("expected_revision"),
	"purge_completed":            strings.Fields("expected_revision"),
	"evidence_recovery_intent":   strings.Fields("action"),
	"evidence_recovery_observed": strings.Fields("stage complete"),
	"vm_retire_intent":           strings.Fields("deadline"),
	"vm_ssh_exchange_start":      strings.Fields("operation complete duration_ms exit_code transport_failed archive_bytes runner_bytes stdout_bytes stderr_bytes"),
	"vm_ssh_exchange_complete":   strings.Fields("operation complete duration_ms exit_code transport_failed archive_bytes runner_bytes stdout_bytes stderr_bytes"),
	"vm_ssh_measurement_gap":     strings.Fields("reason"),
	"resync_checkpoint":          strings.Fields("purged_through"),
}

func haepariBatch(t *testing.T, value any) {
	t.Helper()
	batch := haepariSubset(t, "batch", value)
	for _, key := range []string{"snapshot", "resync"} {
		if receipt, ok := batch[key]; ok {
			haepariReceipt(t, receipt)
		}
	}
	events, _ := batch["events"].([]any)
	for _, value := range events {
		event := haepariSubset(t, "event", value)
		payload, has := event["payload"].(map[string]any)
		kind, _ := event["kind"].(string)
		allowed := haepariEventAllowed[kind]
		if has && allowed == nil {
			t.Fatalf("%v event carries a payload: %v", event["kind"], payload)
		}
		for key := range payload {
			if !slices.Contains(allowed, key) {
				t.Fatalf("%v payload carries %q", event["kind"], key)
			}
		}
	}
}

// haepariDTO checks one projected read against the §1.9 and §1.11 tables.
func haepariDTO(t *testing.T, op string, data map[string]any) {
	t.Helper()
	switch op {
	case "resources.list":
		for _, row := range data["resources"].([]any) {
			haepariSubset(t, "resource", row)
		}
	case "resource.inspect":
		haepariSubset(t, "resource", data)
	case "jobs.list", "inspect":
		rows := []any{data}
		if op == "jobs.list" {
			rows = data["jobs"].([]any)
		}
		for _, row := range rows {
			haepariReceipt(t, haepariSubset(t, "job", row)["receipt"])
		}
	case "locks.list":
		for _, row := range data["requests"].([]any) {
			haepariSubset(t, "lock", row)
		}
	case "events":
		if record, ok := data["type"]; ok {
			_ = record
			if batch, has := haepariSubset(t, "record", data)["events"]; has {
				haepariBatch(t, batch)
			}
			return
		}
		haepariBatch(t, data)
	default:
		t.Fatalf("unexpected operation %s", op)
	}
}

func TestHaepariV011CaptureProjection(t *testing.T) {
	h := resources.StartIsolated(t)
	seeded := h.Seed(t)
	h.Stop()
	if seeded.PurgeRefusal != "" {
		t.Logf("S3: purge refused the finished job; the real RESULT_UNAVAILABLE captures were skipped: %s", seeded.PurgeRefusal)
	}
	forbidden := slices.Concat(seeded.Canaries, []string{h.Root, h.Home, h.RootLink(), h.Installation})
	manifest, err := contracts.HaepariObserverManifest()
	if err != nil {
		t.Fatal(err)
	}

	// Each real capture decodes with the embedded draft registration and
	// projects to the closed DTO on both ingresses.
	for _, capture := range slices.Concat(seeded.Live, seeded.Purged) {
		op := resources.Operation(capture.Method, capture.Path)
		reg := contracts.ReadRegistration{Tool: domain.ToolHaepari, ID: op, Operation: op, Profile: contracts.ProfileHaepari,
			Schemas: []string{string(contracts.ProfileHaepari)}, Remote: true, Errors: manifest.Errors, Class: "read"}
		bodies := [][]byte{capture.Body}
		if capture.ContentType == "application/x-ndjson" {
			reg.Schemas = []string{"haepari.observer/v1"}
			bodies = bytes.SplitAfter(bytes.TrimSpace(capture.Body), []byte("\n"))
		}
		for _, body := range bodies {
			read, err := contracts.DecodeRead(reg, contracts.ReadInput{Body: body, HTTPStatus: capture.Status})
			if err != nil {
				t.Fatalf("%s %s: %v", capture.Path, capture.RawQuery, err)
			}
			if failure, failed := read.Failure(); failed {
				if capture.Status != http.StatusBadRequest || failure.Class != contracts.ActionEmpty || failure.Retryable {
					t.Fatalf("%s %s failure: %+v", capture.Path, capture.RawQuery, failure)
				}
				continue
			}
			local, err := contracts.ProjectLocal(read)
			if err != nil {
				t.Fatalf("%s: %v", capture.Path, err)
			}
			remote, err := contracts.ProjectRemote(read)
			if err != nil || !bytes.Equal(local, remote) {
				t.Fatalf("%s: remote projection differs: %v", capture.Path, err)
			}
			haepariClean(t, local, forbidden)
			var data map[string]any
			if err := json.Unmarshal(local, &data); err != nil {
				t.Fatal(err)
			}
			haepariDTO(t, op, data)
		}
	}
	haepariReplayHostPath(t, h, seeded, forbidden)
}

// haepariReplayHostPath serves the real bytes through serviceclient, router
// and fanin on every ingress.
func haepariReplayHostPath(t *testing.T, h *resources.Isolated, seeded resources.Seeded, forbidden []string) {
	t.Helper()
	fx := resources.Replay(t, h.Installation, seeded.Live)
	f := newPlatform(t)
	f.desktop.save(t, haepariRegistration(fx.Root, h.Installation))
	platformRow(t, f.remote.list(t, "haepari", ""), domain.ToolHaepari, domain.ToolCompatible)
	clean := func(raw []byte) []byte {
		haepariClean(t, raw, slices.Concat(forbidden, haepariForbidden()))
		return raw
	}
	read := func(b platformBrowser, op string, args router.Arguments) haepariResult {
		t.Helper()
		var result haepariResult
		raw := clean(b.invoke(t, router.Request{Tool: domain.ToolHaepari, Operation: op, Arguments: args}, http.StatusOK))
		if err := json.Unmarshal(raw, &result); err != nil || result.Data == nil || result.ObservedAt == nil {
			t.Fatalf("%s: %s", op, raw)
		}
		haepariDTO(t, op, result.Data)
		return result
	}
	id := func(value string) router.Arguments { return router.Arguments{Params: map[string]string{"id": value}} }
	limit := router.Arguments{Query: map[string]string{"limit": "1"}}
	for _, b := range []platformBrowser{f.remote, f.local} {
		for _, call := range []struct {
			op   string
			args router.Arguments
		}{
			{"resources.list", router.Arguments{}}, {"resource.inspect", id("e26-local")}, {"jobs.list", router.Arguments{}},
			{"inspect", id(seeded.AutoJob)}, {"inspect", id(seeded.ManualJob)}, {"events", id(seeded.AutoJob)},
			{"events", id(seeded.ManualJob)}, {"locks.list", router.Arguments{}},
		} {
			read(b, call.op, call.args)
		}
	}
	for _, op := range []string{"resources.list", "jobs.list", "locks.list"} {
		if page := read(f.remote, op, limit); page.Page == nil || page.Data["more"] != true {
			t.Fatalf("%s limit=1 did not issue a Gul page token: %+v", op, page)
		}
	}
	read(f.desktop, "locks.list", router.Arguments{})

	// Watch: the finished job resumes from its snapshot cursor and ends.
	feed := haepariWatch(t, f.remote, map[string]any{"tool": "haepari", "job": seeded.AutoJob})
	feed.forbidden = slices.Concat(forbidden, feed.forbidden)
	snapshot := feed.until(t, "finished job snapshot", haepariJob("snapshot"))
	haepariDTO(t, "events", snapshot.Data)
	end := feed.until(t, "end", func(frame fanin.Frame) bool { return haepariJob("event")(frame) && frame.Data["type"] == "end" })
	haepariDTO(t, "events", end.Data)
	feed.close()
	manual := haepariWatch(t, f.local, map[string]any{"tool": "haepari", "job": seeded.ManualJob})
	manual.forbidden = feed.forbidden
	haepariDTO(t, "events", manual.until(t, "manual job snapshot", haepariJob("snapshot")).Data)
	platformEventually(t, func() bool {
		for _, call := range fx.Calls() {
			if call.Path == "/v1/jobs/"+seeded.ManualJob+"/events" && call.Query.Get("follow") == "1" {
				return true
			}
		}
		return false
	})
	if len(seeded.Purged) == 0 {
		return
	}

	// The purged job's real error bytes: Invoke gives native 400 empty; the
	// Watch snapshot path and the follow open both stop on empty.
	purged := map[string]resources.Capture{}
	for _, capture := range seeded.Purged {
		purged[capture.Path+"?"+capture.RawQuery] = capture
	}
	replace := func(keys ...string) {
		captures := slices.Clone(seeded.Live)
		for i, capture := range captures {
			if slices.Contains(keys, capture.Path+"?"+capture.RawQuery) {
				captures[i] = purged[capture.Path+"?"+capture.RawQuery]
			}
		}
		fx.SetCaptures(captures)
	}
	events := "/v1/jobs/" + seeded.AutoJob + "/events"
	follow := events + "?" + fmt.Sprintf("after=%d&follow=1", seeded.AutoCursor())
	replace("/v1/jobs/"+seeded.AutoJob+"?", events+"?")
	raw := clean(f.remote.invoke(t, router.Request{Tool: domain.ToolHaepari, Operation: "events", Arguments: id(seeded.AutoJob)}, http.StatusBadRequest))
	if failure := haepariError(t, raw); failure.Class != contracts.ActionEmpty || failure.Retryable {
		t.Fatalf("purged events: %s", raw)
	}
	tombstone := read(f.remote, "inspect", id(seeded.AutoJob))
	if tombstone.Data["receipt"].(map[string]any)["result_status"] != "unavailable" {
		t.Fatalf("tombstone: %+v", tombstone.Data)
	}
	for _, keys := range [][]string{{events + "?"}, {follow}} {
		replace(keys...)
		// A closed Watch releases its job node asynchronously; retry until a
		// fresh node reads the replaced bytes.
		var watch *haepariFeed
		var state fanin.Frame
		for attempt := 0; watch == nil; attempt++ {
			since := len(fx.Calls())
			candidate := haepariWatch(t, f.remote, map[string]any{"tool": "haepari", "job": seeded.AutoJob})
			candidate.forbidden = feed.forbidden
			state = candidate.until(t, "purged job snapshot", haepariJob("snapshot"))
			for _, call := range fx.Calls()[since:] {
				if call.Path == events && !call.Query.Has("follow") {
					watch = candidate
				}
			}
			if watch == nil {
				candidate.close()
				if attempt == 40 {
					t.Fatal("the job node was never released")
				}
				time.Sleep(50 * time.Millisecond)
			}
		}
		if state.State == "" {
			state = watch.until(t, "purged job state", func(frame fanin.Frame) bool {
				return haepariJob("snapshot")(frame) && frame.State != ""
			})
		}
		if state.State != string(contracts.ActionEmpty) || state.Data != nil {
			t.Fatalf("purged job (%v): %+v", keys, state)
		}
		opens := fx.RequestCount("events")
		watch.quiet(t, "purged job restart", 500*time.Millisecond, haepariJob("snapshot"))
		if fx.RequestCount("events") != opens {
			t.Fatal("the purged job's node did not stop")
		}
		watch.close()
	}
}
