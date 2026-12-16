package contracts

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/rootkernel/gul/internal/domain"
)

const (
	mulgaeRunA    = "r_0190f000-0000-7000-8000-00000000000a"
	mulgaeRunB    = "r_0190f000-0000-7000-8000-00000000000b"
	mulgaeSession = "s_0190f000-0000-7000-9000-000000000001"
)

var (
	mulgaeReceiptA = "sha256:" + strings.Repeat("a1", 32)
	mulgaeDigestB  = "sha256:" + strings.Repeat("b2", 32)
)

func mulgaeRegistration(id string, remote bool) ReadRegistration {
	return ReadRegistration{Tool: domain.ToolMulgae, ID: id, Profile: ProfileAquarium, ToolVersion: "v0.1.29",
		Schemas: []string{MulgaeReadBinding(id)}, Remote: remote,
		Errors: []ErrorEntry{
			exitEntry("configuration_rejected", 2, ActionFixRequest),
			exitEntry("artifact_unavailable", 7, ActionUnavailable),
			exitEntry("security_rejected", 8, ActionOperatorRepair),
		}}
}

func mulgaeEnvelope(id, revision string, data any, page any) string {
	doc := map[string]any{"schema": MulgaeReadBinding(id), "tool_version": "v0.1.29", "source": map[string]any{"revision": revision}, "data": data}
	if page != nil {
		doc["page"] = page
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		panic(err)
	}
	return string(raw)
}

func mulgaeDecode(t *testing.T, id, revision string, data any, page any) ReadResult {
	t.Helper()
	got, err := DecodeRead(mulgaeRegistration(id, true), ReadInput{Body: []byte(mulgaeEnvelope(id, revision, data, page)), ExitCode: new(0)})
	if err != nil {
		t.Fatalf("%s: %v", id, err)
	}
	return got
}

func mulgaeJSON(t *testing.T, raw json.RawMessage) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestMulgaeCommandResultRejected(t *testing.T) {
	if strings.Contains(ErrMulgaeCommandResult.Error(), "mulgae-command-"+"result") || !errors.Is(ErrMulgaeCommandResult, ErrIncompatible) {
		t.Fatal("sentinel must wrap ErrIncompatible without naming the native schema")
	}
	v27 := `{"schema_version":"mulgae-command-result.v27","exit":{"kind":"artifact"},"reasons":[{"category":"artifact","code":"artifact_unavailable","message":"m","retryable":false,"artifact_uri":null}],"result":{"kind":"status_failed"}}`
	for _, tc := range []struct {
		body string
		exit int
	}{
		{v27, 0}, {v27, 7}, {v27, 8},
		{`{"schema":"mulgae-command-result.v28","data":{"run_id":"` + mulgaeRunA + `","run_state":"running"}}`, 0},
		// A Mulgae error envelope never carries schema_version, so it is not classified.
		{`{"schema":"mulgae.error/v1","schema_version":"x","tool_version":"v0.1.29","error":{"code":"configuration_rejected","retryable":false}}`, 2},
	} {
		got, err := DecodeRead(mulgaeRegistration("status", true), ReadInput{Body: []byte(tc.body), ExitCode: &tc.exit})
		if !errors.Is(err, ErrMulgaeCommandResult) || got.LocalData() != nil {
			t.Fatalf("exit %d %s: %v", tc.exit, tc.body, err)
		}
		if _, classified := got.Failure(); classified {
			t.Fatal("command result was classified")
		}
	}
	for _, body := range []string{"", "   \n"} {
		if _, err := DecodeRead(mulgaeRegistration("status", true), ReadInput{Body: []byte(body), ExitCode: new(2)}); !errors.Is(err, ErrIncompatible) {
			t.Fatalf("empty stdout at exit 2: %v", err)
		}
	}
	// The table-classified error path still works.
	got, err := DecodeRead(mulgaeRegistration("status", true), ReadInput{Body: []byte(`{"schema":"mulgae.error/v1","tool_version":"v0.1.29","error":{"code":"configuration_rejected","retryable":false}}`), ExitCode: new(2)})
	if failure, ok := got.Failure(); err != nil || !ok || failure.Class != ActionFixRequest || failure.Code != "configuration_rejected" {
		t.Fatalf("classified error: %+v %v", failure, err)
	}
	got, err = DecodeRead(mulgaeRegistration("status", true), ReadInput{Body: []byte(`{"schema":"mulgae.error/v1","tool_version":"v0.1.29","error":{"code":"novel","retryable":false}}`), ExitCode: new(9)})
	if failure, ok := got.Failure(); err != nil || !ok || failure.Code != "UNKNOWN_TOOL_ERROR" {
		t.Fatalf("unknown error code: %+v %v", failure, err)
	}
}

func TestMulgaeDeliveredHandshake(t *testing.T) {
	raw := []byte(`{
		"name": "mulgae",
		"version": "v0.1.29-0.20261216012435-f7032f490c7c",
		"read_schemas": [
			{"command": "runs list", "schema": "mulgae.runs-list/v1", "class": "read", "target": "project", "remote": true, "local_effects": ["lock"]},
			{"command": "status", "schema": "mulgae.run-status/v1", "class": "read", "target": "project", "remote": true, "local_effects": ["lock"]},
			{"command": "inspect", "schema": "mulgae.review-inspection/v1", "class": "read", "target": "project", "remote": true, "local_effects": ["lock"]},
			{"command": "findings", "schema": "mulgae.review-findings/v1", "class": "read", "target": "project", "remote": true, "local_effects": ["lock"]},
			{"command": "read-finding", "schema": "mulgae.finding-content/v1", "class": "read", "target": "project", "remote": false, "local_effects": ["lock"]},
			{"command": "read-report", "schema": "mulgae.report-content/v1", "class": "read", "target": "project", "remote": false, "local_effects": ["lock"]},
			{"command": "context", "schema": "mulgae.project-context/v1", "class": "read", "target": "project", "remote": true}
		],
		"errors": [
			{"code": "invalid_command_usage", "exit_code": 2, "action_class": "fix_request", "retryable": false},
			{"code": "cursor_invalid", "exit_code": 2, "action_class": "fix_request", "retryable": false},
			{"code": "cursor_mismatch", "exit_code": 2, "action_class": "refresh", "retryable": false},
			{"code": "read_continuation_incomplete", "exit_code": 2, "action_class": "fix_request", "retryable": false},
			{"code": "publication_receipt_mismatch", "exit_code": 2, "action_class": "refresh", "retryable": false},
			{"code": "content_digest_mismatch", "exit_code": 2, "action_class": "refresh", "retryable": false},
			{"code": "project_binding_mismatch", "exit_code": 2, "action_class": "refresh", "retryable": false},
			{"code": "configuration_rejected", "exit_code": 2, "action_class": "fix_request", "retryable": false},
			{"code": "artifact_unavailable", "exit_code": 7, "action_class": "unavailable", "retryable": false},
			{"code": "retired_provider_artifact", "exit_code": 7, "action_class": "operator_repair", "retryable": false},
			{"code": "unsafe_source", "exit_code": 8, "action_class": "operator_repair", "retryable": false},
			{"code": "security_rejected", "exit_code": 8, "action_class": "operator_repair", "retryable": false},
			{"code": "request_cancelled", "exit_code": 9, "action_class": "retry", "retryable": true},
			{"code": "internal_failure", "exit_code": 10, "action_class": "operator_repair", "retryable": false}
		]
	}`)
	reg := domain.ToolRegistration{ID: domain.ToolMulgae, Enabled: true, Pin: domain.ToolPin{Kind: domain.PinSchemaRange, Min: "1", Max: "2"}}
	h, err := ReadHandshake(raw, reg)
	if err != nil {
		t.Fatalf("delivered handshake rejected: %v", err)
	}
	if len(h.ReadSchemas) != 7 || len(h.Errors) != 14 {
		t.Fatalf("read_schemas=%d errors=%d", len(h.ReadSchemas), len(h.Errors))
	}
	if MulgaeReadBinding("context") != "" {
		t.Fatal("context must remain outside Gul's Mulgae read binding table")
	}
}

func mulgaeEncodedCursor(payload any) string {
	raw, err := json.Marshal(payload)
	if err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(raw) + "." + strings.Repeat("ab", 32)
}

func TestMulgaeCursorSafe(t *testing.T) {
	safe := mulgaeEncodedCursor(map[string]any{"schema_version": 1, "scope": map[string]any{"run_id": mulgaeRunA, "minimum_severity": "low", "limit": 100}, "offset": 100})
	for _, cursor := range []string{"opaque", "v1.cGFnZS0y", safe, strings.Repeat("a", 4096)} {
		if !MulgaeCursorSafe(cursor) {
			t.Errorf("rejected %q", cursor)
		}
	}
	for _, cursor := range []string{"", "/Users/canary", "a/b", strings.Repeat("a", 4097), "-lead", "aq:haepari:lock-request:canary", "aq%3Ahaepari%3Agrant%3Acanary",
		mulgaeEncodedCursor(map[string]any{"scope": map[string]any{"project_binding": "aq:haepari:grant:canary"}}),
		mulgaeEncodedCursor(map[string]any{"scope": map[string]any{"root": "/Users/canary/project"}}),
		mulgaeEncodedCursor(map[string]any{"/Users/canary": 1}),
		// The encoded form fails closed: a payload that is not JSON, or not
		// strict base64url, is never passed on.
		base64.RawURLEncoding.EncodeToString([]byte("aq:haepari:grant:canary /Users/canary/x")) + ".ab",
		base64.RawURLEncoding.EncodeToString([]byte("page-2")) + ".ab",
		"abcde.ab", "AB.ab",
	} {
		if MulgaeCursorSafe(cursor) {
			t.Errorf("accepted %q", cursor)
		}
	}
}

func TestMulgaeDocumentValidation(t *testing.T) {
	run := map[string]any{"kind": "status_read", "run_id": mulgaeRunA, "run_state": "running"}
	findingContent := map[string]any{
		"content": "x", "offset": 0, "total_bytes": 1, "returned_bytes": 1, "next_offset": nil,
		"media_type": "application/json", "encoding": "utf8", "content_sha256": mulgaeDigestB, "reasons": []any{},
	}
	reportContent := map[string]any{
		"content": "x", "offset": 0, "total_bytes": 1, "returned_bytes": 1, "next_offset": nil,
		"media_type": "text/markdown", "encoding": "utf8", "content_sha256": mulgaeDigestB, "reasons": []any{},
	}
	valid := map[string]map[string]any{
		"runs list":    {"runs": []any{run}, "omitted_count": 0},
		"status":       run,
		"inspect":      {"kind": "review_inspected", "run_id": mulgaeRunA, "run_state": "completed", "findings": []any{}},
		"findings":     {"kind": "findings_listed", "findings": []any{}, "returned_count": 0},
		"read-finding": findingContent,
		"read-report":  reportContent,
	}
	for id, data := range valid {
		mulgaeDecode(t, id, mulgaeReceiptA, data, nil)
		for key := range data {
			missing := maps.Clone(data)
			delete(missing, key)
			if _, err := DecodeRead(mulgaeRegistration(id, true), ReadInput{Body: []byte(mulgaeEnvelope(id, "r", missing, nil)), ExitCode: new(0)}); !errors.Is(err, ErrIncompatible) {
				t.Errorf("%s without %s: %v", id, key, err)
			}
		}
	}
	// Nullable run_state is admitted on runs list rows, status and inspect, and
	// status-shaped exit-0 inspect branches admit no findings[] array.
	for name, tc := range map[string]struct {
		id   string
		data map[string]any
	}{
		"runs list null run_state":         {"runs list", map[string]any{"runs": []any{map[string]any{"kind": "diagnostic_status_read", "run_id": mulgaeRunA, "run_state": nil}}, "omitted_count": 0}},
		"status null run_state":            {"status", map[string]any{"kind": "status_read", "run_id": mulgaeRunA, "run_state": nil, "publication_status": "not_published"}},
		"inspect status_read":              {"inspect", map[string]any{"kind": "status_read", "run_id": mulgaeRunA, "run_state": nil, "publication_status": "staged"}},
		"inspect diagnostic_status_read":   {"inspect", map[string]any{"kind": "diagnostic_status_read", "run_id": mulgaeRunA, "run_state": "running", "diagnostic_only": true}},
		"read-finding null next_offset":    {"read-finding", findingContent},
		"read-report positive next_offset": {"read-report", map[string]any{"content": "x", "offset": 0, "total_bytes": 4, "returned_bytes": 1, "next_offset": 1, "media_type": "text/markdown", "encoding": "utf8", "content_sha256": mulgaeDigestB, "reasons": []any{}}},
		"read-report requirement json":     {"read-report", map[string]any{"content": "{}", "requirement_id": "REQ-1", "offset": 0, "total_bytes": 2, "returned_bytes": 2, "next_offset": nil, "media_type": "application/json", "encoding": "utf8", "content_sha256": mulgaeDigestB, "reasons": []any{}}},
	} {
		mulgaeDecode(t, tc.id, mulgaeReceiptA, tc.data, nil)
		_ = name
	}
	for name, tc := range map[string]struct {
		id   string
		data any
		page any
	}{
		"runs data not object":            {"runs list", []any{}, nil},
		"run row id":                      {"runs list", map[string]any{"runs": []any{map[string]any{"kind": "status_read", "run_id": "r1", "run_state": "running"}}, "omitted_count": 0}, nil},
		"run row not object":              {"runs list", map[string]any{"runs": []any{"r"}, "omitted_count": 0}, nil},
		"run row missing run_state":       {"runs list", map[string]any{"runs": []any{map[string]any{"kind": "status_read", "run_id": mulgaeRunA}}, "omitted_count": 0}, nil},
		"run row numeric run_state":       {"runs list", map[string]any{"runs": []any{map[string]any{"kind": "status_read", "run_id": mulgaeRunA, "run_state": 3}}, "omitted_count": 0}, nil},
		"run row draft kind review":       {"runs list", map[string]any{"runs": []any{map[string]any{"kind": "review", "run_id": mulgaeRunA, "run_state": "running"}}, "omitted_count": 0}, nil},
		"run row missing kind":            {"runs list", map[string]any{"runs": []any{map[string]any{"run_id": mulgaeRunA, "run_state": "running"}}, "omitted_count": 0}, nil},
		"negative omitted_count":          {"runs list", map[string]any{"runs": []any{}, "omitted_count": -1}, nil},
		"fractional count":                {"runs list", map[string]any{"runs": []any{}, "omitted_count": 1.5}, nil},
		"status_failed on exit 0":         {"status", map[string]any{"kind": "status_failed", "run_id": mulgaeRunA, "run_state": nil}, nil},
		"status verified_read_failed":     {"status", map[string]any{"kind": "verified_read_failed", "run_id": mulgaeRunA, "run_state": nil}, nil},
		"status missing kind":             {"status", map[string]any{"run_id": mulgaeRunA, "run_state": "running"}, nil},
		"inspect verified_read_failed":    {"inspect", map[string]any{"kind": "verified_read_failed", "run_id": mulgaeRunA, "run_state": nil}, nil},
		"inspect status_failed":           {"inspect", map[string]any{"kind": "status_failed", "run_id": mulgaeRunA, "run_state": nil}, nil},
		"inspect status_read w/ findings": {"inspect", map[string]any{"kind": "status_read", "run_id": mulgaeRunA, "run_state": "running", "findings": []any{}}, nil},
		"inspect diag_status w/ findings": {"inspect", map[string]any{"kind": "diagnostic_status_read", "run_id": mulgaeRunA, "run_state": "failed", "findings": []any{}}, nil},
		"inspect unknown kind":            {"inspect", map[string]any{"kind": "other_kind", "run_id": mulgaeRunA, "run_state": "completed", "findings": []any{}}, nil},
		"inspect missing kind":            {"inspect", map[string]any{"run_id": mulgaeRunA, "run_state": "completed", "findings": []any{}}, nil},
		"findings_failed on exit 0":       {"findings", map[string]any{"kind": "findings_failed", "findings": []any{}, "returned_count": 0}, nil},
		"findings missing kind":           {"findings", map[string]any{"findings": []any{}, "returned_count": 0}, nil},
		"content kind on exit 0":          {"read-finding", map[string]any{"kind": "verified_read_failed", "content": "x", "offset": 0, "total_bytes": 1, "returned_bytes": 1, "next_offset": nil, "media_type": "application/json", "encoding": "utf8", "content_sha256": mulgaeDigestB, "reasons": []any{}}, nil},
		"content zero next_offset":        {"read-finding", map[string]any{"content": "x", "offset": 0, "total_bytes": 4, "returned_bytes": 1, "next_offset": 0, "media_type": "application/json", "encoding": "utf8", "content_sha256": mulgaeDigestB, "reasons": []any{}}, nil},
		"finding wrong media_type":        {"read-finding", map[string]any{"content": "x", "offset": 0, "total_bytes": 1, "returned_bytes": 1, "next_offset": nil, "media_type": "text/markdown", "encoding": "utf8", "content_sha256": mulgaeDigestB, "reasons": []any{}}, nil},
		"report json without req":         {"read-report", map[string]any{"content": "x", "offset": 0, "total_bytes": 1, "returned_bytes": 1, "next_offset": nil, "media_type": "application/json", "encoding": "utf8", "content_sha256": mulgaeDigestB, "reasons": []any{}}, nil},
		"report md with req":              {"read-report", map[string]any{"content": "x", "requirement_id": "REQ-1", "offset": 0, "total_bytes": 1, "returned_bytes": 1, "next_offset": nil, "media_type": "text/markdown", "encoding": "utf8", "content_sha256": mulgaeDigestB, "reasons": []any{}}, nil},
		"report req with role":            {"read-report", map[string]any{"content": "x", "requirement_id": "REQ-1", "role": "logic", "offset": 0, "total_bytes": 1, "returned_bytes": 1, "next_offset": nil, "media_type": "application/json", "encoding": "utf8", "content_sha256": mulgaeDigestB, "reasons": []any{}}, nil},
		"report null req":                 {"read-report", map[string]any{"content": "x", "requirement_id": nil, "offset": 0, "total_bytes": 1, "returned_bytes": 1, "next_offset": nil, "media_type": "application/json", "encoding": "utf8", "content_sha256": mulgaeDigestB, "reasons": []any{}}, nil},
		"content wrong encoding":          {"read-finding", map[string]any{"content": "x", "offset": 0, "total_bytes": 1, "returned_bytes": 1, "next_offset": nil, "media_type": "application/json", "encoding": "base64", "content_sha256": mulgaeDigestB, "reasons": []any{}}, nil},
		"draft byte_length only":          {"read-finding", map[string]any{"content": "x", "byte_length": 1, "content_sha256": mulgaeDigestB}, nil},
		"typed head_oid":                  {"status", map[string]any{"kind": "status_read", "run_id": mulgaeRunA, "run_state": "running", "head_oid": 7}, nil},
		"typed head_state":                {"status", map[string]any{"kind": "status_read", "run_id": mulgaeRunA, "run_state": "running", "head_state": 7}, nil},
		"typed reasons":                   {"status", map[string]any{"kind": "status_read", "run_id": mulgaeRunA, "run_state": "running", "reasons": []any{"code"}}, nil},
		"typed nested reason":             {"status", map[string]any{"kind": "status_read", "run_id": mulgaeRunA, "run_state": "running", "reasons": []any{map[string]any{"retryable": "no"}}}, nil},
		"typed requirements":              {"inspect", map[string]any{"kind": "review_inspected", "run_id": mulgaeRunA, "run_state": "completed", "findings": []any{}, "requirements": []any{}}, nil},
		"typed finding title":             {"findings", map[string]any{"kind": "findings_listed", "findings": []any{map[string]any{"title": 1}}, "returned_count": 0}, nil},
		"bad content digest":              {"read-finding", map[string]any{"content": "x", "offset": 0, "total_bytes": 1, "returned_bytes": 1, "next_offset": nil, "media_type": "application/json", "encoding": "utf8", "content_sha256": "sha256:" + strings.Repeat("0", 64), "reasons": []any{}}, nil},
		"path cursor":                     {"runs list", map[string]any{"runs": []any{}, "omitted_count": 0}, map[string]any{"next_cursor": "/Users/canary"}},
		"numeric cursor":                  {"runs list", map[string]any{"runs": []any{}, "omitted_count": 0}, map[string]any{"next_cursor": 7}},
		"private encoded cursor":          {"findings", map[string]any{"kind": "findings_listed", "findings": []any{}, "returned_count": 0}, map[string]any{"next_cursor": mulgaeEncodedCursor(map[string]any{"ref": "aq:haepari:lock-request:canary"})}},
		"requirements cursor": {"inspect", map[string]any{"kind": "review_inspected", "run_id": mulgaeRunA, "run_state": "completed", "findings": []any{},
			"requirements": map[string]any{"next_cursor": "a/b"}}, nil},
	} {
		if _, err := DecodeRead(mulgaeRegistration(tc.id, true), ReadInput{Body: []byte(mulgaeEnvelope(tc.id, "r", tc.data, tc.page)), ExitCode: new(0)}); !errors.Is(err, ErrIncompatible) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// Null and absent cursors both mean no further page.
	got := mulgaeDecode(t, "runs list", "r", valid["runs list"], map[string]any{"next_cursor": nil})
	if string(got.Metadata().NextCursor) != "null" {
		t.Fatalf("null cursor = %s", got.Metadata().NextCursor)
	}
	got = mulgaeDecode(t, "runs list", "r", valid["runs list"], map[string]any{"next_cursor": "opaque"})
	if string(got.Metadata().NextCursor) != `"opaque"` {
		t.Fatalf("cursor = %s", got.Metadata().NextCursor)
	}
}

func mulgaeTestRefs() []any {
	refs := []any{"aq:git:repo:" + strings.Repeat("c", 64), "aq:mulgae:run:" + mulgaeRunB}
	for i := range 14 {
		refs = append(refs, fmt.Sprintf("aq:sorage:handoff:public-%02d", i))
	}
	return append(refs, "aq:haepari:lock-request:canary", "aq%3Ahaepari%3Agrant%3Acanary")
}

func TestMulgaeStatusProjection(t *testing.T) {
	data := map[string]any{
		"kind": "status_read", "run_id": mulgaeRunA, "session_id": mulgaeSession, "run_state": "completed", "diagnostic_only": false,
		"publication_status": "committed", "ci_decision": "advisory", "head_oid": strings.Repeat("d", 40), "head_state": "resolved", "base_oid": "BAD",
		"selected_roles": []any{"logic", "wizard"}, "run_ref": "aq:mulgae:run:" + mulgaeRunA, "parent_run_ref": "aq:mulgae:run:r1",
		"context_refs": mulgaeTestRefs(), "publication_receipt": "sha256:" + strings.Repeat("9", 64),
		"final_artifact_uri": ".mulgae/runs/a/final.json", "role_report_uris": []any{".mulgae/runs/a/logic.md"},
		"provider": "aq:haepari:mutation-key:canary", "diagnostic_summary": "canary",
		"reasons": []any{
			map[string]any{"code": "provider_login", "category": "readiness", "retryable": true, "message": "login canary", "artifact_uri": ".mulgae/runs/a/status.json"},
			map[string]any{"code": "provider_path", "category": "readiness", "retryable": false, "message": "login canary /Users/canary/x", "artifact_uri": nil},
		},
		"composite_attempts": []any{map[string]any{"role": "logic", "session_id": mulgaeSession, "run_id": mulgaeRunB, "reused": true,
			"publication_receipt": mulgaeReceiptA, "artifact_uri": ".mulgae/runs/b"}},
	}
	got := mulgaeDecode(t, "status", mulgaeReceiptA, data, nil)
	local, err := ProjectCLIRead(got, false)
	if err != nil {
		t.Fatal(err)
	}
	remote, err := ProjectCLIRead(got, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, raw := range []json.RawMessage{local, remote} {
		for _, canary := range []string{".mulgae", "/Users/canary", "aq:haepari", "aq%3A", "final_artifact_uri", "role_report_uris",
			"diagnostic_summary", "mutation-key", strings.Repeat("9", 64), "wizard", "BAD", "artifact_uri", "parent_run_ref"} {
			if strings.Contains(string(raw), canary) {
				t.Fatalf("DTO leaked %q: %s", canary, raw)
			}
		}
	}
	localDTO, remoteDTO := mulgaeJSON(t, local), mulgaeJSON(t, remote)
	if localDTO["publication_receipt"] != mulgaeReceiptA || remoteDTO["publication_receipt"] != mulgaeReceiptA || remoteDTO["head_state"] != "resolved" {
		t.Fatalf("verified receipt or head_state missing: %v", remoteDTO)
	}
	if refs := remoteDTO["context_refs"].([]any); len(refs) != 16 {
		t.Fatalf("context_refs = %d, want 16", len(refs))
	}
	if !strings.Contains(string(local), `"message":"login canary"`) || strings.Contains(string(remote), "login canary") {
		t.Fatalf("message ingress: local=%s remote=%s", local, remote)
	}
	// The key sets differ exactly by reasons[].message.
	for _, reason := range localDTO["reasons"].([]any) {
		delete(reason.(map[string]any), "message")
	}
	if fmt.Sprint(localDTO) != fmt.Sprint(remoteDTO) {
		t.Fatalf("local and remote DTOs differ beyond messages:\n%v\n%v", localDTO, remoteDTO)
	}
	if MulgaeTerminalReceipt(got) != mulgaeReceiptA {
		t.Fatal("terminal receipt")
	}
	// Delivered committed status_read omits diagnostic_only and still yields a receipt.
	deliveredCommitted := maps.Clone(data)
	delete(deliveredCommitted, "diagnostic_only")
	deliveredGot := mulgaeDecode(t, "status", mulgaeReceiptA, deliveredCommitted, nil)
	if MulgaeTerminalReceipt(deliveredGot) != mulgaeReceiptA {
		t.Fatal("delivered committed status_read without diagnostic_only missed receipt")
	}
	for name, change := range map[string]func(map[string]any){
		"running":                func(d map[string]any) { d["run_state"] = "running" },
		"diagnostic true":        func(d map[string]any) { d["diagnostic_only"] = true },
		"diagnostic null":        func(d map[string]any) { d["diagnostic_only"] = nil },
		"diagnostic kind":        func(d map[string]any) { d["kind"] = "diagnostic_status_read"; delete(d, "diagnostic_only") },
		"not_published":          func(d map[string]any) { d["publication_status"] = "not_published" },
		"staged":                 func(d map[string]any) { d["publication_status"] = "staged" },
		"installed":              func(d map[string]any) { d["publication_status"] = "installed" },
		"empty publication":      func(d map[string]any) { d["publication_status"] = "" },
		"missing publication":    func(d map[string]any) { delete(d, "publication_status") },
		"nil publication":        func(d map[string]any) { d["publication_status"] = nil },
		"opaque source revision": func(d map[string]any) {},
	} {
		changed := maps.Clone(data)
		change(changed)
		revision := mulgaeReceiptA
		if name == "opaque source revision" {
			revision = "digest-of-status"
		}
		result := mulgaeDecode(t, "status", revision, changed, nil)
		raw, err := ProjectCLIRead(result, true)
		if err != nil || MulgaeTerminalReceipt(result) != "" || mulgaeJSON(t, raw)["publication_receipt"] != nil {
			t.Fatalf("%s: receipt set: %s %v", name, raw, err)
		}
	}
	// A committed status_read whose project binding was unavailable or unstable
	// carries a computed SHA-256 fallback in source.revision; Gul must never
	// expose that computed digest as a publication receipt. The expected digest
	// is fixed independently from Mulgae's appquery.ObservationRevision
	// (["mulgae.run-status/v1",{"run":run_id},data]) rather than self-computed.
	const producerFallbackDigest = "sha256:85d90673af3d72d75e46f363a299cdb227b78913286e92876367d232e31c0514"
	unstableCommitted := map[string]any{
		"kind": "status_read", "run_id": mulgaeRunB, "session_id": mulgaeSession,
		"run_state": "completed", "publication_status": "committed", "ci_decision": "pass",
		"reasons": []any{}, "context_refs": []any{"aq:git:repo:" + strings.Repeat("a", 64)},
	}
	unstableGot := mulgaeDecode(t, "status", producerFallbackDigest, unstableCommitted, nil)
	unstableRemote, err := ProjectCLIRead(unstableGot, true)
	if err != nil || MulgaeTerminalReceipt(unstableGot) != "" || mulgaeJSON(t, unstableRemote)["publication_receipt"] != nil {
		t.Fatalf("computed fallback revision promoted to receipt: %s %v", unstableRemote, err)
	}
	// If fallback canonicalization fails (e.g. an undeclared extension float in
	// status), mulgaeReceipt must fail closed rather than exposing revision.
	floatExt := maps.Clone(unstableCommitted)
	floatExt["extension_score"] = 0.5
	floatGot := mulgaeDecode(t, "status", mulgaeReceiptA, floatExt, nil)
	floatRemote, err := ProjectCLIRead(floatGot, true)
	if err != nil || MulgaeTerminalReceipt(floatGot) != "" || mulgaeJSON(t, floatRemote)["publication_receipt"] != nil {
		t.Fatalf("non-canonical extension field failed open to receipt: %s %v", floatRemote, err)
	}
}

func TestMulgaeSummaryProjection(t *testing.T) {
	finding := func(id, title string) map[string]any {
		return map[string]any{"id": id, "severity": "high", "role": "security", "title": title, "provider": "codex",
			"detail_uri": ".mulgae/runs/b/F001.md", "evidence": []any{map[string]any{"uri": ".mulgae/runs/b/e"}},
			"evidence_resource_uri": "mulgae://runs/b/evidence"}
	}
	inspection := map[string]any{
		"kind": "review_inspected", "run_id": mulgaeRunB, "session_id": mulgaeSession, "run_state": "completed", "scope": "stage",
		"head_oid": strings.Repeat("e", 64), "head_state": "resolved", "parent_run_id": mulgaeRunA, "parent_run_ref": "aq:mulgae:run:" + mulgaeRunA,
		"context_refs": mulgaeTestRefs(), "review_artifact_uri": ".mulgae/runs/b/review.json", "requirement_content_uris": map[string]any{"REQ-1": ".mulgae/x"},
		"receipt": map[string]any{"publication_receipt": mulgaeReceiptA}, "source_identity_sha256": mulgaeDigestB,
		"findings": []any{finding("F001", "<img src=x onerror=alert(1)>"), finding("F002", "see mulgae://runs/r_x/report"),
			finding("F003", "(MULGAE://runs/x)"), finding("F004", "see %2Emulgae%2Fruns")},
		"role_reports": []any{map[string]any{"role": "logic", "byte_length": 10, "sha256": mulgaeDigestB, "uri": ".mulgae/runs/b/logic.md"}},
		"requirements": map[string]any{"availability": "available", "next_cursor": "opaque", "items": []any{map[string]any{
			"requirement_id": "REQ-1", "owner_role": "product", "verdict": "met", "reason": "covered",
			"content_path": "requirements/items/001.json", "content_sha256": mulgaeDigestB, "content_byte_length": 3}}},
		"reasons": []any{map[string]any{"code": "evidence_truncated", "category": "evidence", "retryable": false,
			"message": "local inspect detail", "artifact_uri": ".mulgae/runs/b/evidence.json"}},
		"artifact": "mulgae://runs/x/source-image?path=/Users/canary",
	}
	got := mulgaeDecode(t, "inspect", mulgaeReceiptA, inspection, nil)
	for _, remote := range []bool{false, true} {
		raw, err := ProjectCLIRead(got, remote)
		if err != nil {
			t.Fatal(err)
		}
		lower := strings.ToLower(string(raw))
		for _, canary := range []string{".mulgae", "mulgae://", "content_path", "/users/canary", "detail_uri", "aq:haepari", "aq%3a",
			"receipt", "source_identity", "_uri", `"uri"`, "%2emulgae", "artifact_uri"} {
			if strings.Contains(lower, canary) {
				t.Fatalf("remote=%t leaked %q: %s", remote, canary, raw)
			}
		}
		if remote == strings.Contains(string(raw), "local inspect detail") {
			t.Fatalf("inspect reason message remote=%t: %s", remote, raw)
		}
		dto := mulgaeJSON(t, raw)
		findings := dto["findings"].([]any)
		titles := []string{}
		for _, row := range findings {
			if title, ok := row.(map[string]any)["title"].(string); ok {
				titles = append(titles, title)
			}
		}
		if !slices.Equal(titles, []string{"<img src=x onerror=alert(1)>"}) || len(findings) != 4 ||
			dto["head_oid"] != strings.Repeat("e", 64) || dto["head_state"] != "resolved" ||
			dto["parent_run_ref"] != "aq:mulgae:run:"+mulgaeRunA ||
			len(dto["context_refs"].([]any)) != 16 || dto["requirements"].(map[string]any)["next_cursor"] != "opaque" {
			t.Fatalf("remote=%t inspection DTO: %s", remote, raw)
		}
		item := dto["requirements"].(map[string]any)["items"].([]any)[0].(map[string]any)
		if len(item) != 6 || item["requirement_id"] != "REQ-1" {
			t.Fatalf("requirement item: %v", item)
		}
	}
	// Status-shaped exit-0 inspect preserves status fields without findings[].
	statusInspect := map[string]any{
		"kind": "status_read", "run_id": mulgaeRunA, "run_state": nil, "publication_status": "staged",
		"scope": "workspace", "head_oid": nil, "head_state": "not_applicable", "terminal_cause": "none",
		"reasons": []any{map[string]any{"code": "publication_staged", "category": "artifact", "retryable": false, "message": "staged locally", "artifact_uri": ".mulgae/staged"}},
	}
	gotStatusInspect := mulgaeDecode(t, "inspect", mulgaeReceiptA, statusInspect, nil)
	rawRemoteSI, err := ProjectCLIRead(gotStatusInspect, true)
	if err != nil {
		t.Fatal(err)
	}
	siDTO := mulgaeJSON(t, rawRemoteSI)
	if siDTO["kind"] != "status_read" || siDTO["publication_status"] != "staged" || siDTO["head_state"] != "not_applicable" ||
		siDTO["findings"] != nil || strings.Contains(string(rawRemoteSI), "staged locally") || strings.Contains(string(rawRemoteSI), ".mulgae") {
		t.Fatalf("status-shaped inspect DTO: %s", rawRemoteSI)
	}
	// runs list carries document-level reasons (message local-only) and omits row-level reasons.
	runs := map[string]any{
		"omitted_count": 2, "project_ref": "aq:git:repo:" + strings.Repeat("c", 64), "project_binding": mulgaeDigestB,
		"runs": []any{map[string]any{"kind": "diagnostic_status_read", "run_id": mulgaeRunA, "run_state": "pending", "diagnostic_only": true, "publication_status": nil,
			"scope": "workspace", "head_oid": nil, "head_state": "not_applicable",
			"reasons": []any{map[string]any{"code": "row_level_ignored"}}, "final_artifact_uri": ".mulgae/x"}},
		"reasons": []any{map[string]any{"code": "unreadable_run_omitted", "category": "artifact", "retryable": false,
			"message": "local list note", "artifact_uri": ".mulgae/runs/corrupt/status.json"}},
	}
	got = mulgaeDecode(t, "runs list", "listing", runs, map[string]any{"next_cursor": "opaque"})
	rawRemote, err := ProjectCLIRead(got, true)
	if err != nil || string(rawRemote) != `{"omitted_count":2,"project_binding":"`+mulgaeDigestB+`","project_ref":"aq:git:repo:`+strings.Repeat("c", 64)+
		`","reasons":[{"category":"artifact","code":"unreadable_run_omitted","retryable":false}],"runs":[{"diagnostic_only":true,"head_state":"not_applicable","kind":"diagnostic_status_read","run_id":"`+mulgaeRunA+`","run_state":"pending","scope":"workspace"}]}` {
		t.Fatalf("remote runs DTO: %s %v", rawRemote, err)
	}
	rawLocal, err := ProjectCLIRead(got, false)
	if err != nil || !strings.Contains(string(rawLocal), `"message":"local list note"`) ||
		strings.Contains(string(rawLocal), "artifact_uri") || strings.Contains(string(rawLocal), "row_level_ignored") {
		t.Fatalf("local runs DTO: %s %v", rawLocal, err)
	}
	// findings carries document-level reasons with message local-only and artifact_uri stripped.
	findingsDoc := map[string]any{
		"kind": "findings_listed", "findings": []any{}, "returned_count": 0,
		"reasons": []any{map[string]any{"code": "evidence_truncated", "category": "evidence", "retryable": false,
			"message": "local findings note", "artifact_uri": ".mulgae/runs/b/findings.json"}},
	}
	gotFindings := mulgaeDecode(t, "findings", mulgaeReceiptA, findingsDoc, nil)
	rawFindingsLocal, err := ProjectCLIRead(gotFindings, false)
	if err != nil || !strings.Contains(string(rawFindingsLocal), "local findings note") || strings.Contains(string(rawFindingsLocal), ".mulgae") {
		t.Fatalf("local findings DTO: %s %v", rawFindingsLocal, err)
	}
	rawFindingsRemote, err := ProjectCLIRead(gotFindings, true)
	if err != nil || strings.Contains(string(rawFindingsRemote), "local findings note") || !strings.Contains(string(rawFindingsRemote), "evidence_truncated") {
		t.Fatalf("remote findings DTO: %s %v", rawFindingsRemote, err)
	}
	if !HasRemoteProjection(mulgaeRegistration("runs list", true)) || HasRemoteProjection(mulgaeRegistration("read-report", true)) {
		t.Fatal("HasRemoteProjection must follow the remote column")
	}
	// The strict list: generic projection never serves Mulgae.
	if _, err := projectReadData(got); !errors.Is(err, ErrRemoteProjection) {
		t.Fatalf("generic projection: %v", err)
	}
	// Watch uses the same projection.
	for _, tc := range []struct {
		remote bool
		want   json.RawMessage
	}{{false, rawLocal}, {true, rawRemote}} {
		event, err := EventReadData(got, tc.remote)
		if err != nil || fmt.Sprint(event) != fmt.Sprint(mulgaeJSON(t, tc.want)) {
			t.Fatalf("event remote=%t: %v %v", tc.remote, event, err)
		}
	}
}

func TestMulgaeContentRedaction(t *testing.T) {
	text := "Fix /Users/canary/src/x.go now; see .mulgae/runs/a and mulgae://x (mulgae://runs/x) <Mulgae://y> %2Emulgae%2Fz aq:haepari:grant:canary done. token: Bearer abcdef123456; BEARER\tzyx987."
	data := map[string]any{
		"content": text, "total_bytes": len(text) + 10, "returned_bytes": len(text), "content_sha256": mulgaeDigestB,
		"finding_id": "F001", "requirement_id": "REQ-1", "media_type": "application/json", "encoding": "utf8",
		"run_id": mulgaeRunB, "publication_receipt": mulgaeReceiptA, "offset": 0, "next_offset": 10,
		"reasons":    []any{map[string]any{"code": "chunked_read", "category": "artifact", "retryable": false, "message": "chunk 1", "artifact_uri": ".mulgae/runs/b/F001.json"}},
		"detail_uri": ".mulgae/runs/b/F001.md", "path": "/Users/canary",
	}
	got := mulgaeDecode(t, "read-finding", mulgaeReceiptA, data, nil)
	raw, err := ProjectCLIRead(got, false)
	if err != nil {
		t.Fatal(err)
	}
	dto := mulgaeJSON(t, raw)
	want := "Fix [path redacted] now; see [redacted] and [redacted] [redacted] [redacted] [redacted] [redacted] done. token: [redacted] [redacted]"
	if dto["content"] != want || dto["finding_id"] != "F001" || dto["requirement_id"] != "REQ-1" ||
		dto["media_type"] != "application/json" || dto["encoding"] != "utf8" ||
		dto["total_bytes"] != float64(len(text)+10) || dto["returned_bytes"] != float64(len(text)) ||
		dto["next_offset"] != float64(10) || dto["truncated"] != nil || dto["byte_length"] != nil ||
		dto["detail_uri"] != nil || dto["path"] != nil || strings.Contains(string(raw), ".mulgae") || strings.Contains(string(raw), "artifact_uri") {
		t.Fatalf("content DTO: %s", raw)
	}
	if _, err := ProjectCLIRead(got, true); !errors.Is(err, ErrRemoteProjection) {
		t.Fatalf("remote content: %v", err)
	}
	if _, err := EventReadData(got, true); !errors.Is(err, ErrRemoteProjection) {
		t.Fatalf("remote content event: %v", err)
	}
}
