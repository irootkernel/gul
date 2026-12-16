package contracts

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/rootkernel/gul/internal/domain"
)

func readFixture(t *testing.T, reg ReadRegistration, body string, exit *int) ReadResult {
	t.Helper()
	got, err := DecodeRead(reg, ReadInput{Body: []byte(body), ExitCode: exit})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestDecodeAquariumAndMulgae(t *testing.T) {
	reg := ReadRegistration{Tool: domain.ToolSorage, ID: "list", Profile: ProfileAquarium, Schemas: []string{"sorage.list/v1"}}
	result := readFixture(t, reg, `{"schema":"sorage.list/v1","data":{"future":{"anything":[1,2]}},"revision":"r1","next_cursor":null,"request_id":"req","new_top_level":true}`, nil)
	meta := result.Metadata()
	if meta.Revision != "r1" || meta.RequestID != "req" || string(meta.NextCursor) != "null" ||
		string(result.LocalData()) != `{"future":{"anything":[1,2]}}` {
		t.Fatalf("service metadata=%+v data=%s", meta, result.LocalData())
	}
	reg = ReadRegistration{Tool: domain.ToolMulgae, ID: "status", Profile: ProfileAquarium,
		ToolVersion: "0.4.0", Schemas: []string{"mulgae.run-status/v1"},
		Errors: []ErrorEntry{exitEntry("BUSY", 4, ActionRetry)}}
	const success = `{"schema":"mulgae.run-status/v1","tool_version":"v0.4.0","source":{"revision":"receipt","sequence":9007199254740993,"observed_at":"time","stale":false},"page":{"next_cursor":"opaque"},"generated_at":"now","data":{"kind":"diagnostic_status_read","run_id":"r_0190f000-0000-7000-8000-00000000000a","run_state":"running","omitted_count":2,"future":true}}`
	result = readFixture(t, reg, success, new(0))
	meta = result.Metadata()
	if meta.ToolVersion != "v0.4.0" || meta.Revision != "receipt" || meta.Sequence == nil || *meta.Sequence != 9007199254740993 ||
		meta.ObservedAt != "time" || meta.GeneratedAt != "now" || meta.Stale == nil || *meta.Stale ||
		string(meta.NextCursor) != `"opaque"` || !strings.Contains(string(result.LocalData()), `"omitted_count":2`) {
		t.Fatalf("Mulgae metadata=%+v data=%s", meta, result.LocalData())
	}
	failure := readFixture(t, reg, `{"schema":"mulgae.error/v1","tool_version":"v0.4.0","error":{"code":"BUSY","retryable":true}}`, new(4))
	if got, ok := failure.Failure(); !ok || !got.Retryable || failure.LocalData() != nil {
		t.Fatalf("Mulgae failure=%+v", got)
	}
	if _, err := DecodeRead(reg, ReadInput{Body: []byte(success)}); !errors.Is(err, ErrIncompatible) {
		t.Fatalf("accepted CLI response without exit status: %v", err)
	}
	for _, raw := range []string{
		strings.Replace(success, `"tool_version":"v0.4.0",`, "", 1),
		strings.Replace(success, `"revision":"receipt",`, "", 1),
		strings.Replace(success, "v0.4.0", "vv0.4.0", 1),
		`{"schema":"mulgae.error/v1","error":{"code":"BUSY","retryable":true}}`,
		`{"schema":"mulgae-command-result.v27","result":{}}`,
		`{"schema_version":"mulgae-command-result.v27","result":{}}`,
		strings.Replace(success, `"run_state":"running",`, "", 1),
		strings.Replace(success, `"next_cursor":"opaque"`, `"next_cursor":"/Users/canary"`, 1),
	} {
		if got, err := DecodeRead(reg, ReadInput{Body: []byte(raw), ExitCode: new(0)}); !errors.Is(err, ErrIncompatible) || got.LocalData() != nil {
			t.Fatalf("accepted unregistered/invalid Mulgae output: %q %v", got.LocalData(), err)
		}
	}
}

func TestAquariumCLIRejectsErrorEnvelopeOnExitZero(t *testing.T) {
	for _, tc := range []struct {
		tool    domain.ToolID
		profile EnvelopeProfile
	}{
		{domain.ToolGaori, ProfileGaori},
		{domain.ToolMulgae, ProfileAquarium},
	} {
		t.Run(string(tc.tool), func(t *testing.T) {
			reg := ReadRegistration{Tool: tc.tool, ID: "runs list", Profile: tc.profile, ToolVersion: "0.2.0",
				Errors: []ErrorEntry{exitEntry("BUSY", 4, ActionRetry)}}
			const suffix = `","tool_version":"v0.2.0","error":{"code":"BUSY","retryable":true},"data":{"partial":true}}`
			body := `{"schema":"` + string(tc.tool) + ".error/v1" + suffix
			control := readFixture(t, reg, body, new(4))
			if failure, ok := control.Failure(); !ok || !failure.Retryable {
				t.Fatalf("nonzero exit control: %+v", failure)
			}
			for _, raw := range []string{body, `{"schema":"aquarium.error/v1` + suffix} {
				got, err := DecodeRead(reg, ReadInput{Body: []byte(raw), ExitCode: new(0)})
				failure, classified := got.Failure()
				if !errors.Is(err, ErrIncompatible) || classified || failure.Retryable || got.LocalData() != nil {
					t.Fatalf("exit 0: %+v, protocol error %v, data %s", failure, err, got.LocalData())
				}
			}
		})
	}
}

func TestDecodeNativeServices(t *testing.T) {
	sorage := ReadRegistration{Tool: domain.ToolSorage, ID: "handoff.list", Profile: ProfileSorage,
		Schemas: []string{sorageSchema}, Errors: []ErrorEntry{{Code: "NOT_FOUND", ActionClass: ActionTargetMissing, Retryable: new(false)}}}
	got := readFixture(t, sorage, `{"ok":true,"data":{"handoffs":[],"nextCursor":"opaque-cursor","future":true},"meta":{"requestId":"s1"}}`, nil)
	if meta := got.Metadata(); meta.RequestID != "s1" || string(meta.NextCursor) != `"opaque-cursor"` ||
		!strings.Contains(string(got.LocalData()), `"future":true`) {
		t.Fatalf("Sorage metadata=%+v data=%s", meta, got.LocalData())
	}
	got = readFixture(t, sorage, `{"ok":true,"data":{"items":[],"nextCursor":null},"meta":{"requestId":"s1b"}}`, nil)
	if meta := got.Metadata(); meta.RequestID != "s1b" || string(meta.NextCursor) != "null" {
		t.Fatalf("Sorage null nextCursor metadata=%+v", meta)
	}
	got = readFixture(t, sorage, `{"ok":true,"data":{"items":[],"next_cursor":"next","future":true},"meta":{"requestId":"s1c"}}`, nil)
	if meta := got.Metadata(); meta.RequestID != "s1c" || string(meta.NextCursor) != `"next"` {
		t.Fatalf("Sorage snake fallback metadata=%+v", meta)
	}
	got = readFixture(t, sorage, `{"ok":false,"error":{"code":"NOT_FOUND","message":"Mac only"},"meta":{"requestId":"s2"}}`, nil)
	if failure, ok := got.Failure(); !ok || failure.Class != ActionTargetMissing || got.Metadata().RequestID != "s2" {
		t.Fatalf("Sorage error=%+v meta=%+v", failure, got.Metadata())
	}
	haeryong := ReadRegistration{Tool: domain.ToolHaeryong, ID: "documents.list", Profile: ProfileHaeryong, Schemas: []string{"haeryong.v1"}}
	got = readFixture(t, haeryong, `{"data":{"items":[{"revision":"r8","etag":"e8","extra":true}],"next_cursor":null,"revision":"r9","etag":"e9"},"request_id":"h1"}`, nil)
	if meta := got.Metadata(); meta.RequestID != "h1" || meta.Revision != "r9" || meta.ETag != "e9" ||
		string(meta.NextCursor) != "null" || !strings.Contains(string(got.LocalData()), `{"etag":"e8","extra":true,"revision":"r8"}`) {
		t.Fatalf("Haeryong metadata=%+v data=%s", meta, got.LocalData())
	}
	haepari := ReadRegistration{Tool: domain.ToolHaepari, ID: "events", Profile: ProfileHaepari, Schemas: []string{haepariSchema, observerSchema}}
	got = readFixture(t, haepari, `{"schema":"haepari.envelope/v1","operation":"events","ok":true,"data":{"events":[],"more":true,"next_cursor":12}}`, nil)
	if meta := got.Metadata(); meta.Operation != "events" || meta.More == nil || !*meta.More || string(meta.NextCursor) != "12" {
		t.Fatalf("Haepari page metadata=%+v", meta)
	}
	got = readFixture(t, haepari, `{"schema":"haepari.observer/v1","type":"page","job_id":"j1","events":{"events":[],"more":false,"next_cursor":13}}`, nil)
	if meta := got.Metadata(); meta.Schema != observerSchema || meta.More == nil || *meta.More || string(meta.NextCursor) != "13" {
		t.Fatalf("Haepari observer metadata=%+v", meta)
	}
}

func TestHaepariMatchesRegisteredOperation(t *testing.T) {
	reg := ReadRegistration{Tool: domain.ToolHaepari, ID: "resources", Profile: ProfileHaepari,
		Operation: "resource-list", Schemas: []string{haepariSchema, observerSchema},
		Errors: []ErrorEntry{exitEntry("BUSY", 4, ActionRetry)}}
	const success = `{"schema":"haepari.envelope/v1","operation":"resource-list","ok":true,"data":{"resources":[]}}`
	const failure = `{"schema":"haepari.envelope/v1","operation":"resource-list","ok":false,"error":{"code":"BUSY","retry":"retry_same_key"}}`
	got := readFixture(t, reg, success, nil)
	if got.Metadata().Operation != reg.Operation || string(got.LocalData()) != `{"resources":[]}` {
		t.Fatalf("matching operation: %+v %s", got.Metadata(), got.LocalData())
	}
	if failure, ok := readFixture(t, reg, failure, nil).Failure(); !ok || !failure.Retryable {
		t.Fatalf("matching operation error: %+v", failure)
	}
	for _, tc := range []struct{ operation, body string }{
		{"", success},
		{"resource-list", strings.Replace(success, `"operation":"resource-list",`, "", 1)},
		{"resource-list", strings.Replace(success, "resource-list", "jobs", 1)},
		{"resource-list", strings.Replace(failure, "resource-list", "jobs", 1)},
		{"resource-list", `{"schema":"haepari.observer/v1","type":"heartbeat"}`},
	} {
		reg.Operation = tc.operation
		got, err := DecodeRead(reg, ReadInput{Body: []byte(tc.body)})
		if _, classified := got.Failure(); !errors.Is(err, ErrIncompatible) || got.LocalData() != nil || classified {
			t.Fatalf("accepted %q for %q: %+v %v", tc.body, reg.Operation, got, err)
		}
	}
}

const podwayResponse = `{"schema":"podway.output/v4","request_id":"p","generated_at":"2026-12-02T00:00:00Z",
 "workspace":{"uuid":"workspace","latest_workspace_sequence":9007199254740993,"root":"/private/workspace"},
 "result":{"schema":"podway.observation-result/v8","next_page_token":"page","retained_group_count":3,"lifecycle":"running",
 "cursor":{"session":"session","session_revision":12,"future":"PRIVATE"},
 "recovery":{"argv":["--worktree","/private/workspace"]},"extra":true}}`

func podwayRead() ReadRegistration {
	return ReadRegistration{Tool: domain.ToolPodway, ID: PodwayObserveID, Profile: ProfilePodway, Remote: true, Schemas: []string{podwayObserveV8}, Errors: podwayErrors()}
}

func TestDecodePodwayAndIncompatibilityScope(t *testing.T) {
	reg := podwayRead()
	got := readFixture(t, reg, podwayResponse, new(0))
	meta := got.Metadata()
	if meta.Schema != podwayObserveV8 || meta.Sequence == nil || *meta.Sequence != 9007199254740993 ||
		meta.Revision != "workspace:9007199254740993" || meta.GeneratedAt != "2026-12-02T00:00:00Z" ||
		meta.RequestID != "p" || string(meta.NextCursor) != `"page"` || !strings.Contains(string(got.LocalData()), `"extra":true`) {
		t.Fatalf("Podway metadata=%+v data=%s", meta, got.LocalData())
	}
	target := readFixture(t, reg, `{"schema":"podway.error/v2","code":"WORKSPACE_SCHEMA_UNSUPPORTED","exit_code":5,"retryable":true,"result":{"partial":true}}`, new(5))
	if failure, ok := target.Failure(); !ok || failure.Class != ActionTargetIncompatible || failure.Retryable || target.LocalData() != nil {
		t.Fatalf("target failure=%+v data=%s", failure, target.LocalData())
	}
	for _, incompatible := range []string{
		strings.Replace(podwayResponse, "podway.output/v4", "podway.output/v5", 1),
		strings.Replace(podwayResponse, podwayObserveV8, "podway.observation-result/v99", 1),
		strings.Replace(podwayResponse, podwayObserveV8, "podway.other-result/v6", 1),
	} {
		got, err := DecodeRead(reg, ReadInput{Body: []byte(incompatible), ExitCode: new(0)})
		if !errors.Is(err, ErrIncompatible) || got.LocalData() != nil || got.Metadata().Schema != "" {
			t.Fatalf("expected whole-tool incompatibility without partial rendering: %+v %v", got, err)
		}
	}
	// The next response on another target still decodes under the same pin.
	readFixture(t, reg, podwayResponse, new(0))
}

func TestGaoriBranchesByRegisteredSchemaValue(t *testing.T) {
	for _, tc := range []struct{ read, flat string }{
		{"runs stats", "gaori-command-stats.v1"},
		{"runs estimate", "gaori-command-estimate.v1"},
	} {
		t.Run(tc.read, func(t *testing.T) {
			_, schema := GaoriReadBinding(tc.read)
			reg := ReadRegistration{Tool: domain.ToolGaori, ID: tc.read, Profile: ProfileGaori,
				ToolVersion: "v0.2.0", Schemas: []string{schema},
				Errors: []ErrorEntry{exitEntry("config_not_found", 2, ActionEmpty)}}
			envelope := fmt.Sprintf(`{"schema":%q,"tool_version":"v0.2.0","source":{"revision":"r"},"data":{"schema":%q}}`, schema, tc.flat)
			got := readFixture(t, reg, envelope, new(0))
			if string(got.LocalData()) != fmt.Sprintf(`{"schema":%q}`, tc.flat) {
				t.Fatalf("unexpected data %s", got.LocalData())
			}
			for _, raw := range []string{
				strings.Replace(envelope, schema, tc.flat, 1),
				fmt.Sprintf(`{"schema":%q}`, tc.flat),
				strings.Replace(envelope, schema, schema+"0", 1),
				`{"new":true}`,
			} {
				if got, err := DecodeRead(reg, ReadInput{Body: []byte(raw), ExitCode: new(0)}); !errors.Is(err, ErrIncompatible) || got.LocalData() != nil {
					t.Fatalf("accepted unregistered Gaori shape %q: %v", raw, err)
				}
			}
			got = readFixture(t, reg, `{"schema":"gaori.error/v1","tool_version":"v0.2.0","error":{"code":"config_not_found","retryable":false}}`, new(2))
			if failure, ok := got.Failure(); !ok || failure.Class != ActionEmpty {
				t.Fatalf("Gaori failure=%+v", failure)
			}
		})
	}
}

func TestSanhoExitZeroErrorAndStableStatusMarker(t *testing.T) {
	reg := ReadRegistration{Tool: domain.ToolSanho, ID: "status", Profile: ProfileSanho, Schemas: []string{sanhoStatusSchema}}
	got := readFixture(t, reg, `{"error":{"code":"v1_workspace","message":"Mac only"},"canonical":{"head":"hidden"}}`, new(0))
	if failure, ok := got.Failure(); !ok || failure.Class != ActionTargetIncompatible || got.LocalData() != nil {
		t.Fatalf("exit 0 error=%+v %s", failure, got.LocalData())
	}
	for _, value := range []string{`null`, `"a string"`, `[]`, `0`, `true`} {
		raw := `{"canonical":{},"error":` + value + `}`
		if _, err := DecodeRead(reg, ReadInput{Body: []byte(raw), ExitCode: new(0)}); !errors.Is(err, ErrIncompatible) {
			t.Fatalf("error %s accepted: %v", value, err)
		}
	}
	for _, native := range []string{`{}`, `{"code":1}`, `{"code":"future_error"}`} {
		got := readFixture(t, reg, `{"error":`+native+`}`, new(1))
		if failure, ok := got.Failure(); !ok || failure != unknownToolError() {
			t.Fatalf("native error %s: %+v", native, failure)
		}
	}
	first := readFixture(t, reg, `{"canonical":{"head":"first","data_age_seconds":10},"future":[]}`, new(0))
	second := readFixture(t, reg, `{ "future":[], "canonical":{"data_age_seconds":90,"head":"first"} }`, new(1))
	third := readFixture(t, reg, `{"canonical":{"head":"second","data_age_seconds":90},"future":[]}`, new(0))
	if first.Metadata().Revision == "" || first.Metadata().Revision != second.Metadata().Revision ||
		second.Metadata().Revision == third.Metadata().Revision || !strings.Contains(string(second.LocalData()), `"data_age_seconds":90`) {
		t.Fatalf("markers or data: %s %s %s %s", first.Metadata().Revision, second.Metadata().Revision, third.Metadata().Revision, second.LocalData())
	}
}

func TestSanhoMinimumObservationShapes(t *testing.T) {
	for _, tc := range []struct {
		id, valid string
		invalid   []string
	}{
		{"status", `{"canonical":{},"future":1}`, []string{`{}`, `{"canonical":[]}`, `{"schema":"sanho.status","canonical":{}}`}},
		{"log", `{"entries":[]}`, []string{`{}`, `{"entries":null}`}},
		{"preview", `{"blocked":true,"verdict":"blocked"}`, []string{`{"verdict":"blocked"}`, `{"blocked":true,"verdict":false}`}},
		{"sync --inspect", `{"state":"changed","checks":[]}`, []string{`{"state":"changed"}`, `{"state":null,"checks":[]}`}},
		{"state --all", `{"projects":[],"workspaces":[]}`, []string{`{"workspaces":[]}`, `{"projects":[],"workspaces":{}}`}},
	} {
		t.Run(tc.id, func(t *testing.T) {
			reg := ReadRegistration{Tool: domain.ToolSanho, ID: tc.id, Profile: ProfileSanho, Schemas: []string{SanhoReadSchema(tc.id)}}
			if got := readFixture(t, reg, tc.valid, new(0)); !got.HasData() {
				t.Fatal("minimum observation was discarded")
			}
			for _, raw := range tc.invalid {
				if _, err := DecodeRead(reg, ReadInput{Body: []byte(raw), ExitCode: new(0)}); !errors.Is(err, ErrIncompatible) {
					t.Fatalf("incompatible observation %s: %v", raw, err)
				}
			}
		})
	}
}

func TestGaebokchiSnapshotFirstAndD36(t *testing.T) {
	reg := ReadRegistration{Tool: domain.ToolGaebokchi, ID: "", Profile: ProfileGaebokchi, Schemas: []string{usageSchema}}
	const raw = `{"results":[
		{"target_id":"g","provider":"grok","status":"ok","used_percent":0,"period":"weekly","reset_at":null},
		{"target_id":"r","provider":"codex","status":"ok","used_percent":12,"reset_at":"2026-09-26T08:36:14Z"},
		{"target_id":"a","provider":"claude","status":"ok","used_percent":0,"period":"weekly","reset_at":"tomorrow"},
		{"target_id":"c","provider":"claude","status":"cancelled","reset_at":"/private/path"},
		{"target_id":"u","provider":"claude","status":"future","used_percent":99}],"additive":true}`
	const want = `{"additive":true,"results":[{"period":"weekly","provider":"grok","status":"not_measured","target_id":"g"},{"provider":"codex","reset_at":"2026-09-26T08:36:14Z","status":"ok","target_id":"r","used_percent":12},{"period":"weekly","provider":"claude","reset_at":"tomorrow","status":"ok","target_id":"a","used_percent":0},{"provider":"claude","status":"cancelled","target_id":"c"},{"provider":"claude","status":"unknown_status","target_id":"u"}]}`
	for _, exit := range []int{0, 1, 130, 143} {
		got := readFixture(t, reg, raw, &exit)
		if string(got.LocalData()) != want || got.KeepSnapshot() {
			t.Fatalf("snapshot exit %d: %s keep=%v", exit, got.LocalData(), got.KeepSnapshot())
		}
	}
	for _, exit := range []int{1, 2, 130, 143} {
		got := readFixture(t, reg, "", &exit)
		if _, ok := got.Failure(); !ok || got.KeepSnapshot() != (exit == 130 || exit == 143) || got.LocalData() != nil {
			t.Fatalf("no snapshot exit %d: %+v", exit, got)
		}
	}
	if _, err := DecodeRead(reg, ReadInput{Body: []byte(`{"schema":"gaebokchi.usage-snapshot/v2","results":[]}`), ExitCode: new(130)}); !errors.Is(err, ErrIncompatible) {
		t.Fatalf("unknown snapshot schema: %v", err)
	}
}

func TestGaebokchiPublishedExitErrorsAndCancellation(t *testing.T) {
	handshake, err := ReadHandshake([]byte(gaebokchiHandshakeFixture), gaebokchiRegistration())
	if err != nil {
		t.Fatal(err)
	}
	reg := ReadRegistration{Tool: domain.ToolGaebokchi, Profile: ProfileGaebokchi, Schemas: []string{usageSchema}, Errors: handshake.Errors}
	for _, tc := range []struct {
		exit      int
		class     ActionClass
		cancelled bool
	}{
		{1, ActionRefresh, false},
		{2, ActionOperatorRepair, false},
		{130, ActionUnavailable, true},
		{143, ActionEmpty, true},
	} {
		got := readFixture(t, reg, "", &tc.exit)
		failure, ok := got.Failure()
		if !ok || failure.Class != tc.class || failure.Code == "" || failure.Retryable ||
			got.Cancelled != tc.cancelled || got.KeepSnapshot() != tc.cancelled || got.LocalData() != nil {
			t.Fatalf("exit %d: %+v cancelled=%v keep=%v", tc.exit, failure, got.Cancelled, got.KeepSnapshot())
		}
		got = readFixture(t, reg, `{"results":[]}`, &tc.exit)
		_, failed := got.Failure()
		if failed != (tc.exit == 2) || got.Cancelled || got.KeepSnapshot() || (got.LocalData() == nil) != (tc.exit == 2) {
			t.Fatalf("exit %d with snapshot: %+v", tc.exit, got)
		}
	}
}

func TestGaoriListPreservesCursorAndIdentity(t *testing.T) {
	_, schema := GaoriReadBinding("runs list")
	reg := ReadRegistration{Tool: domain.ToolGaori, ID: "runs list", Profile: ProfileGaori, Remote: true, Schemas: []string{schema}}
	valid, oversize := strings.Repeat("a", 187), strings.Repeat("b", 188)
	oid := strings.Repeat("c", 40)
	wire := fmt.Sprintf(`{"schema":%q,"tool_version":"v1","source":{"revision":%q},"data":{"runs":[{"native_id":%q,"git_revision":%q,"git_dirty":false},{"native_id":%q,"git_revision":"invalid"}],"skipped_runs":0},"page":{"next_cursor":"next-2"}}`,
		schema, oid, valid, oid, oversize)
	got := readFixture(t, reg, wire, new(0))
	data, err := ProjectRemote(got)
	if err != nil || string(got.Metadata().NextCursor) != `"next-2"` ||
		string(data) != fmt.Sprintf(`{"runs":[{"git_dirty":false,"git_revision":%q,"native_id":%q,"run_ref":%q},{"native_id":%q}],"skipped_runs":0}`, oid, valid, "aq:gaori:run:"+valid, oversize) {
		t.Fatalf("list cursor or identity: %s, %+v, %v", data, got.Metadata(), err)
	}
	nullPage := strings.Replace(wire, `"next-2"`, "null", 1)
	if got := readFixture(t, reg, nullPage, new(0)); string(got.Metadata().NextCursor) != "null" {
		t.Fatal("explicit null cursor lost")
	}
	badPage := strings.Replace(wire, `"next-2"`, `"/private/tmp/secret"`, 1)
	if got, err := DecodeRead(reg, ReadInput{Body: []byte(badPage), ExitCode: new(0)}); !errors.Is(err, ErrIncompatible) || got.HasData() {
		t.Fatalf("unsafe cursor did not fail closed: %v", err)
	}
}

func TestGaoriGitRevisionOmitsNullOID(t *testing.T) {
	for _, length := range []int{40, 64} {
		if out := projectGaoriRun(object{"git_revision": strings.Repeat("0", length), "git_dirty": false}, ""); out["git_revision"] != nil {
			t.Fatalf("projected %d-character null OID: %v", length, out)
		}
	}
}

func TestPodwayArchiveV2RequiresArchiveListCommand(t *testing.T) {
	const raw = `{"schema":"podway.output/v4","command":"session.archive_list","generated_at":"now","workspace":{"uuid":"w","latest_workspace_sequence":7},"result":{"schema":"podway.session-archive-list-result/v2","count":0,"truncated":false,"oldest":null,"sessions":[]}}`
	reg := ReadRegistration{Tool: domain.ToolPodway, ID: "archive list", Profile: ProfilePodway, Schemas: []string{podwayArchiveListV2}}
	if got := readFixture(t, reg, raw, new(0)); !got.HasData() {
		t.Fatal("valid v2 archive list returned no data")
	}
	input := ReadInput{Body: []byte(strings.Replace(raw, "session.archive_list", "session.archive_show", 1)), ExitCode: new(0)}
	if got, err := DecodeRead(reg, input); !errors.Is(err, ErrIncompatible) || got.HasData() {
		t.Fatalf("accepted v2 archive list with the wrong command: %v", err)
	}
}

func TestPodwayArchiveV3FramingAndProjection(t *testing.T) {
	const valid = `{"schema":"podway.output/v4","command":"session.archive_list","generated_at":"now","workspace":{"uuid":"w","latest_workspace_sequence":7},"result":{"schema":"podway.session-archive-list-result/v3","total":300,"truncated":true,"next_page_token":"native-token","sessions":[{"session_id":"s","root":"/private/row"}]}}`
	reg := ReadRegistration{Tool: domain.ToolPodway, ID: "archive list", Profile: ProfilePodway, Remote: true, Schemas: []string{PodwayArchiveListV3}}
	for _, raw := range []string{valid, strings.Replace(valid, `true,"next_page_token":"native-token"`, `false,"next_page_token":null`, 1)} {
		read, err := DecodeRead(reg, ReadInput{Body: []byte(raw), ExitCode: new(0), PodwayArchiveLimit: 1})
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(read.LocalData()), "native-token") {
			t.Fatal("native token leaked into the data document")
		}
		for _, remote := range []bool{false, true} {
			projected, err := ProjectCLIRead(read, remote)
			if err != nil || strings.Contains(string(projected), "native-token") || strings.Contains(string(projected), "/private/row") ||
				!strings.Contains(string(projected), `"total":300`) {
				t.Fatalf("remote=%t projected=%s err=%v", remote, projected, err)
			}
		}
	}
	for _, raw := range []string{
		strings.Replace(valid, "session.archive_list", "session.archive_show", 1),
		strings.Replace(valid, `"total":300,`, "", 1),
		strings.Replace(valid, `"next_page_token":"native-token",`, "", 1),
		strings.Replace(valid, `"native-token"`, "null", 1),
		strings.Replace(valid, `"native-token"`, `"--unsafe/argument"`, 1),
		strings.Replace(valid, `"truncated":true`, `"truncated":false`, 1),
		strings.Replace(valid, `"sessions":[{`, `"sessions":[{}, {`, 1),
	} {
		if _, err := DecodeRead(reg, ReadInput{Body: []byte(raw), ExitCode: new(0), PodwayArchiveLimit: 1}); !errors.Is(err, ErrIncompatible) {
			t.Fatalf("accepted malformed archive page: %s (%v)", raw, err)
		}
	}
}
