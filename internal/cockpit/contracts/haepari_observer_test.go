package contracts

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/rootkernel/gul/internal/domain"
)

func TestHaepariObserverDraftPinsAndOperations(t *testing.T) {
	index, err := HaepariObserverContract()
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := ReadManifest(HaepariObserverManifestBytes(), index)
	if err != nil {
		t.Fatal(err)
	}
	if digest, err := ContractDigest(HaepariObserverFiles()); err != nil || digest != HaepariObserverContractPin ||
		RawDigest(HaepariObserverManifestBytes()) != HaepariObserverManifestPin {
		t.Fatalf("pins: %s %v", digest, err)
	}
	type want struct {
		class, method string
		remote, block bool
		effects       []string
	}
	expected := map[string]want{
		"resources.list": {"read", "GET", true, false, nil}, "resource.inspect": {"read", "GET", true, false, nil},
		"jobs.list": {"read", "GET", true, false, nil}, "inspect": {"read", "GET", true, false, nil},
		"events": {"read", "GET", true, false, nil}, "locks.list": {"read", "GET", true, false, nil},
		"changes.wait": {"read", "GET", true, true, nil}, "wait": {"read", "GET", false, true, nil},
		"lock.wait": {"local_only", "GET", false, true, nil}, "resource.doctor": {"local_only", "GET", false, false, []string{"active-probe"}},
		"logs": {"local_only", "GET", false, false, nil}, "artifacts": {"local_only", "GET", false, false, nil},
		"operator.projection": {"local_only", "GET", false, false, nil},
		"submit":              {"local_only", "POST", false, false, nil}, "cancel": {"local_only", "POST", false, false, nil},
	}
	if len(manifest.Operations) != len(expected) {
		t.Fatalf("operations: %d", len(manifest.Operations))
	}
	for _, op := range manifest.Operations {
		w, ok := expected[op.ID]
		if !ok || op.Class != w.class || op.Method != w.method || *op.Remote != w.remote || op.Blocking != w.block ||
			!slices.Equal(op.Effects, w.effects) {
			t.Errorf("operation %+v", op)
		}
	}
	for _, id := range HaepariObserverReads {
		if expected[id].class != "read" || expected[id].block {
			t.Errorf("observer read %s is not a non-blocking read", id)
		}
	}
	codes := map[string]ActionClass{}
	for _, entry := range manifest.Errors {
		if *entry.Retryable {
			t.Errorf("%s retryable", entry.Code)
		}
		codes[fmt.Sprintf("%s %d", entry.Code, *entry.HTTPStatus)] = entry.ActionClass
	}
	if !maps.Equal(codes, map[string]ActionClass{"INVALID_REQUEST 400": ActionFixRequest, "PROTOCOL_UNSUPPORTED 400": ActionIncompatible,
		"NOT_FOUND 404": ActionTargetMissing, "RESULT_UNAVAILABLE 400": ActionEmpty, "STORAGE_UNAVAILABLE 503": ActionUnavailable}) {
		t.Fatalf("error table: %v", codes)
	}
}

func haepariErrorBody(code, retry string) []byte {
	return []byte(`{"schema":"haepari.envelope/v1","operation":"events","ok":false,"error":{"code":"` + code +
		`","message":"Observer could not read retained evidence.","retry":"` + retry + `"}}`)
}

func TestHaepariReadReconcileIsUnavailable(t *testing.T) {
	manifest, err := HaepariObserverManifest()
	if err != nil {
		t.Fatal(err)
	}
	for _, read := range []bool{true, false} {
		got, ok := ClassifyOperationError(ProfileHaepari, manifest.Errors, read, 503, haepariErrorBody("STORAGE_UNAVAILABLE", "reconcile"))
		want := RemoteError{Code: "STORAGE_UNAVAILABLE", Class: ActionUnavailable}
		if !read {
			want = unknownToolError()
		}
		if !ok || got != want {
			t.Fatalf("read=%v: %+v", read, got)
		}
	}
	// ClassifyServiceError keeps the non-read rule.
	if got, _ := ClassifyServiceError(ProfileHaepari, manifest.Errors, 503, haepariErrorBody("STORAGE_UNAVAILABLE", "reconcile")); got != unknownToolError() {
		t.Fatalf("service rule: %+v", got)
	}
	// A retry class with reconcile stays unknown even on a read.
	retry := []ErrorEntry{{Code: "BUSY", HTTPStatus: new(503), ActionClass: ActionRetry, Retryable: new(true)}}
	if got, _ := ClassifyOperationError(ProfileHaepari, retry, true, 503, haepariErrorBody("BUSY", "reconcile")); got != unknownToolError() {
		t.Fatalf("retry with reconcile: %+v", got)
	}
	for code, class := range map[string]ActionClass{"INVALID_REQUEST": ActionFixRequest, "NOT_FOUND": ActionTargetMissing,
		"RESULT_UNAVAILABLE": ActionEmpty, "PROTOCOL_UNSUPPORTED": ActionIncompatible} {
		status := 400
		if code == "NOT_FOUND" {
			status = 404
		}
		got, ok := ClassifyOperationError(ProfileHaepari, manifest.Errors, true, status, haepariErrorBody(code, "none"))
		if !ok || got.Class != class || got.Retryable {
			t.Errorf("%s: %+v", code, got)
		}
	}
	// The observer error record carries the same rule through DecodeRead.
	reg := ReadRegistration{Tool: domain.ToolHaepari, ID: "events", Profile: ProfileHaepari, Schemas: []string{observerSchema},
		Errors: manifest.Errors, Class: "read", Remote: true}
	record := `{"schema":"haepari.observer/v1","type":"error","job_id":"j","cursor":3,"offset":0,"error":{"code":"STORAGE_UNAVAILABLE","message":"x","retry":"reconcile"}}`
	got := readFixture(t, reg, record, nil)
	if failure, failed := got.Failure(); !failed || failure.Class != ActionUnavailable || failure.Retryable {
		t.Fatalf("record failure: %+v", failure)
	}
	reg.Class = ""
	got = readFixture(t, reg, record, nil)
	if failure, _ := got.Failure(); failure != unknownToolError() {
		t.Fatalf("unclassified operation: %+v", failure)
	}
}

func TestHaepariDiscoveryErrors(t *testing.T) {
	got, ok := ClassifyHaepariDiscoveryError(400, []byte(`{"schema":"haepari.envelope/v1","operation":"handshake","ok":false,"error":{"code":"PROTOCOL_UNSUPPORTED","message":"protocol version mismatch","retry":"none"}}`))
	if !ok || got.Class != ActionIncompatible {
		t.Fatalf("protocol: %+v %v", got, ok)
	}
	if _, ok := ClassifyHaepariDiscoveryError(404, []byte("404 page not found\n")); ok {
		t.Fatal("plain-text 404 classified")
	}
}

const haepariCanaryRefs = `["aq:git:repo:` + "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" + `",
	"aq:haepari:lock-request:canary","aq%3Ahaepari%3Agrant%3Acanary","aq:haepari:mutation-key:canary",
	"aq:git:repo:/tmp/canary/abs","aq:git:repo:` + "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" + `",
	"not a ref",7,"aq:git:repo:ABC"]`

func haepariRead(t *testing.T, id, data string) ReadResult {
	t.Helper()
	reg := ReadRegistration{Tool: domain.ToolHaepari, ID: id, Operation: id, Profile: ProfileHaepari,
		Schemas: []string{haepariSchema}, Remote: true, Class: "read"}
	return readFixture(t, reg, `{"schema":"haepari.envelope/v1","operation":"`+id+`","ok":true,"data":`+data+`}`, nil)
}

func projectBoth(t *testing.T, read ReadResult) map[string]any {
	t.Helper()
	local, err := ProjectLocal(read)
	if err != nil {
		t.Fatal(err)
	}
	remote, err := ProjectRemote(read)
	if err != nil || string(remote) != string(local) {
		t.Fatalf("local=%s remote=%s err=%v", local, remote, err)
	}
	for _, canary := range []string{"canary", "PRIVATE", "/tmp/", "install-secret", "native-cursor", "digest", "request_key", "<b>"} {
		if strings.Contains(string(local), canary) {
			t.Errorf("leaked %q: %s", canary, local)
		}
	}
	var doc map[string]any
	if err := json.Unmarshal(local, &doc); err != nil {
		t.Fatal(err)
	}
	return doc
}

func keys(value any) []string {
	doc, _ := value.(map[string]any)
	out := slices.Collect(maps.Keys(doc))
	slices.Sort(out)
	return out
}

func TestHaepariClosedDTOs(t *testing.T) {
	resource := `{"resource_id":"e26-local","kind":"local","configuration_digest":"digest-PRIVATE","config_revision":1,
		"availability_revision":2,"availability":"available","reason":"/tmp/canary/abs","capacity":1,"occupancy":0,
		"lease_generation":3,"advisory_grants":1,"advisory_queued":1,"idle_since":"2026-12-10T00:00:00Z",
		"mutation":{"mutation_key":"PRIVATE","applied_availability_revision":2}}`
	doc := projectBoth(t, haepariRead(t, "resources.list", `{"resources":[`+resource+`],"next_cursor":"native-cursor","more":true}`))
	rows := doc["resources"].([]any)
	if len(rows) != 1 || doc["more"] != true || doc["next_cursor"] != nil ||
		!slices.Equal(keys(rows[0]), strings.Fields("advisory_grants advisory_queued availability availability_revision capacity config_revision idle_since kind lease_generation occupancy resource_id")) {
		t.Fatalf("resources: %v", doc)
	}
	if got := projectBoth(t, haepariRead(t, "resource.inspect", resource)); len(keys(got)) != 11 {
		t.Fatalf("resource: %v", got)
	}
	if got := projectBoth(t, haepariRead(t, "resources.list", `{"resources":null,"more":false}`)); len(got["resources"].([]any)) != 0 {
		t.Fatalf("null rows: %v", got)
	}

	refs := make([]string, 20)
	for i := range refs {
		refs[i] = fmt.Sprintf(`"aq:git:repo:%064x"`, i)
	}
	job := `{"receipt":{"admission":{"sequence":4,"request_key":"PRIVATE","submitted_digest":"digest","input_digest":"digest",
		"object_id":"PRIVATE","resource_id":"e26-local","resource_config_revision":1,"environment_profile_id":"PRIVATE",
		"environment_profile_digest":"digest","admitted_at":"2026-12-10T00:00:00Z"},"result_status":"available","job_id":"j1",
		"job_revision":3,"job_state":"queued","resource_id":"e26-local","resource_config_revision":1,"resource_availability_revision":2,
		"resource_availability":"available","slot":0,"lease_generation":0,"resource_occupancy":0,"global_occupancy":0,"capacity_delta":0,
		"verdict":"passed","event_cursor":9},"queue_position":2,"result":{"stdout":"/tmp/canary/abs"},"suite":"e26","context_refs":` + haepariCanaryRefs + `}`
	doc = projectBoth(t, haepariRead(t, "jobs.list", `{"jobs":[`+job+`,{"receipt":{"job_id":"j2","job_state":"running"},"context_refs":[`+strings.Join(refs, ",")+`]}],"next_cursor":"native-cursor","more":false}`))
	rows = doc["jobs"].([]any)
	first := rows[0].(map[string]any)
	if !slices.Equal(keys(first), []string{"context_refs", "queue_position", "receipt", "suite"}) ||
		!slices.Equal(keys(first["receipt"]), strings.Fields("admission event_cursor job_id job_revision job_state resource_availability resource_id result_status slot verdict")) ||
		!slices.Equal(keys(first["receipt"].(map[string]any)["admission"]), []string{"admitted_at", "sequence"}) {
		t.Fatalf("job: %v", first)
	}
	if got := first["context_refs"].([]any); len(got) != 1 {
		t.Fatalf("filtered refs: %v", got)
	}
	if got := rows[1].(map[string]any)["context_refs"].([]any); len(got) != 16 || got[15] != fmt.Sprintf("aq:git:repo:%064x", 15) {
		t.Fatalf("bounded refs: %v", got)
	}
	inspect := projectBoth(t, haepariRead(t, "inspect", `{"receipt":{"job_id":"j1","job_state":"finished","suite":"inner","context_refs":["aq:haepari:lock-request:canary"]},"queue_blocker":{"grant_id":"PRIVATE"}}`))
	if !slices.Equal(keys(inspect), []string{"receipt", "suite"}) || inspect["suite"] != "inner" {
		t.Fatalf("inspect placement: %v", inspect)
	}

	lock := `{"installation_id":"install-secret","lock_id":"e26-lock","request_id":"PRIVATE","request_key":"PRIVATE","holder":"<b>x</b>",
		"state":"granted","sequence":1,"grant_id":"PRIVATE","generation":1,"slot":0,"queued_at":"2026-12-10T00:00:00Z",
		"granted_at":"2026-12-10T00:00:00Z","liveness_seconds":60,"max_hold_seconds":600,"reason":"/tmp/canary/abs","forced":false,
		"context_refs":` + haepariCanaryRefs + `}`
	read := haepariRead(t, "locks.list", `{"installation_id":"install-secret","now":"2026-12-10T00:00:00Z","requests":[`+lock+`,{"lock_id":"e26-lock","holder":"mulgae:s1:r1","state":"queued"}],"more":true,"next_cursor":"native-cursor"}`)
	local, _ := ProjectLocal(read)
	if !strings.Contains(string(local), `"holder":"\u003cb\u003ex\u003c/b\u003e"`) {
		t.Fatalf("holder must stay escaped text: %s", local)
	}
	read = haepariRead(t, "locks.list", `{"installation_id":"install-secret","now":"2026-12-10T00:00:00Z","requests":[`+strings.Replace(lock, "<b>x</b>", "plain", 1)+`,{"lock_id":"e26-lock","holder":"mulgae:s1:r1","state":"queued"}],"more":true,"next_cursor":"native-cursor"}`)
	doc = projectBoth(t, read)
	rows = doc["requests"].([]any)
	if !slices.Equal(keys(doc), []string{"more", "now", "requests"}) ||
		!slices.Equal(keys(rows[0]), strings.Fields("context_refs forced generation granted_at holder liveness_seconds lock_id max_hold_seconds queued_at sequence slot state")) ||
		!slices.Equal(keys(rows[1]), []string{"holder", "lock_id", "state"}) {
		t.Fatalf("locks: %v", doc)
	}

	// A v0.1.1 resync batch carries "events":null.
	observer := ReadRegistration{Tool: domain.ToolHaepari, ID: "events", Profile: ProfileHaepari, Schemas: []string{observerSchema}, Remote: true, Class: "read"}
	record := projectBoth(t, readFixture(t, observer, `{"schema":"haepari.observer/v1","type":"resync","job_id":"j1","cursor":9,"offset":0,
		"events":{"events":null,"resync":{"job_id":"j1","request_key":"PRIVATE"},"current_cursor":9,"next_cursor":9,"snapshot":{"job_id":"j1"},"more":false}}`, nil))
	if batch := record["events"].(map[string]any); len(batch["events"].([]any)) != 0 || batch["resync"] == nil {
		t.Fatalf("resync record: %v", record)
	}
	// Nested receipt subsets go through the same scalar filter as every DTO,
	// which also drops percent-encoded absolute paths (TE-N3).
	page := projectBoth(t, haepariRead(t, "events", `{"current_cursor":9,"next_cursor":9,"more":false,
		"events":[{"cursor":9,"job_id":"j1","kind":"finished","payload":{"verdict":"passed","reason":"%2FUsers%2Fsomeone%2Fx"}}],
		"snapshot":{"job_id":"j1","verdict":"/tmp/canary/abs","job_state":"aq:haepari:grant:canary"},
		"resync":{"job_id":"j1","verdict":"aq%3Ahaepari%3Agrant%3Acanary","job_state":"%252Fprivate%252Ftmp%252Fx"}}`))
	event := page["events"].([]any)[0].(map[string]any)
	if !slices.Equal(keys(page["snapshot"]), []string{"job_id"}) || !slices.Equal(keys(page["resync"]), []string{"job_id"}) ||
		!slices.Equal(keys(event["payload"]), []string{"verdict"}) {
		t.Fatalf("nested receipt subsets: %v", page)
	}
}

func TestHaepariUnprojectedReadFailsClosed(t *testing.T) {
	reg := ReadRegistration{Tool: domain.ToolHaepari, ID: "logs", Operation: "logs", Profile: ProfileHaepari,
		Schemas: []string{haepariSchema}, Remote: true, RemoteFields: []string{"data"}}
	read := readFixture(t, reg, `{"schema":"haepari.envelope/v1","operation":"logs","ok":true,"data":{"data":"secret"}}`, nil)
	if _, err := ProjectLocal(read); !errors.Is(err, ErrRemoteProjection) {
		t.Fatalf("local fallback: %v", err)
	}
	if _, err := ProjectRemote(read); !errors.Is(err, ErrRemoteProjection) {
		t.Fatalf("remote fallback: %v", err)
	}
	if _, err := EventReadData(read, false); !errors.Is(err, ErrRemoteProjection) {
		t.Fatalf("event fallback: %v", err)
	}
}

func TestHaepariScalarsDropEncodedPrivateRefs(t *testing.T) {
	got := haepariScalars(object{"a": "aq%3Ahaepari%3Agrant%3Acanary", "b": "aq:haepari:plan-token:x", "c": "ok", "d": "/Users/x"}, "a b c d")
	if !slices.Equal(keys(map[string]any(got)), []string{"c"}) {
		t.Fatalf("scalars: %v", got)
	}
}
