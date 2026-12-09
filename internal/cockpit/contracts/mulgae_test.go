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
	return ReadRegistration{Tool: domain.ToolMulgae, ID: id, Profile: ProfileAquarium, ToolVersion: "v0.2.0",
		Schemas: []string{MulgaeReadBinding(id)}, Remote: remote,
		Errors: []ErrorEntry{exitEntry("run_not_found", 4, ActionTargetMissing), exitEntry("artifact_unavailable", 7, ActionUnavailable)}}
}

func mulgaeEnvelope(id, revision string, data any, page any) string {
	doc := map[string]any{"schema": MulgaeReadBinding(id), "tool_version": "v0.2.0", "source": map[string]any{"revision": revision}, "data": data}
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
		{`{"schema":"mulgae.error/v1","schema_version":"x","tool_version":"v0.2.0","error":{"code":"run_not_found","retryable":false}}`, 4},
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
	got, err := DecodeRead(mulgaeRegistration("status", true), ReadInput{Body: []byte(`{"schema":"mulgae.error/v1","tool_version":"v0.2.0","error":{"code":"run_not_found","retryable":false}}`), ExitCode: new(4)})
	if failure, ok := got.Failure(); err != nil || !ok || failure.Class != ActionTargetMissing || failure.Code != "run_not_found" {
		t.Fatalf("classified error: %+v %v", failure, err)
	}
	got, err = DecodeRead(mulgaeRegistration("status", true), ReadInput{Body: []byte(`{"schema":"mulgae.error/v1","tool_version":"v0.2.0","error":{"code":"novel","retryable":false}}`), ExitCode: new(9)})
	if failure, ok := got.Failure(); err != nil || !ok || failure.Code != "UNKNOWN_TOOL_ERROR" {
		t.Fatalf("unknown error code: %+v %v", failure, err)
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
	run := map[string]any{"run_id": mulgaeRunA, "run_state": "running"}
	content := map[string]any{"content": "x", "byte_length": 1, "content_sha256": mulgaeDigestB}
	valid := map[string]map[string]any{
		"runs list":    {"runs": []any{run}, "omitted_count": 0},
		"status":       run,
		"inspect":      {"run_id": mulgaeRunA, "run_state": "completed", "findings": []any{}},
		"findings":     {"findings": []any{}, "returned_count": 0},
		"read-finding": content,
		"read-report":  content,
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
	for name, tc := range map[string]struct {
		id   string
		data any
		page any
	}{
		"runs data not object":   {"runs list", []any{}, nil},
		"run row id":             {"runs list", map[string]any{"runs": []any{map[string]any{"run_id": "r1", "run_state": "running"}}, "omitted_count": 0}, nil},
		"run row not object":     {"runs list", map[string]any{"runs": []any{"r"}, "omitted_count": 0}, nil},
		"negative omitted_count": {"runs list", map[string]any{"runs": []any{}, "omitted_count": -1}, nil},
		"fractional count":       {"runs list", map[string]any{"runs": []any{}, "omitted_count": 1.5}, nil},
		"typed head_oid":         {"status", map[string]any{"run_id": mulgaeRunA, "run_state": "running", "head_oid": 7}, nil},
		"typed reasons":          {"status", map[string]any{"run_id": mulgaeRunA, "run_state": "running", "reasons": []any{"code"}}, nil},
		"typed nested reason":    {"status", map[string]any{"run_id": mulgaeRunA, "run_state": "running", "reasons": []any{map[string]any{"retryable": "no"}}}, nil},
		"typed requirements":     {"inspect", map[string]any{"run_id": mulgaeRunA, "run_state": "completed", "findings": []any{}, "requirements": []any{}}, nil},
		"typed finding title":    {"findings", map[string]any{"findings": []any{map[string]any{"title": 1}}, "returned_count": 0}, nil},
		"bad content digest":     {"read-finding", map[string]any{"content": "x", "byte_length": 1, "content_sha256": "sha256:" + strings.Repeat("0", 64)}, nil},
		"path cursor":            {"runs list", map[string]any{"runs": []any{}, "omitted_count": 0}, map[string]any{"next_cursor": "/Users/canary"}},
		"numeric cursor":         {"runs list", map[string]any{"runs": []any{}, "omitted_count": 0}, map[string]any{"next_cursor": 7}},
		"private encoded cursor": {"findings", map[string]any{"findings": []any{}, "returned_count": 0}, map[string]any{"next_cursor": mulgaeEncodedCursor(map[string]any{"ref": "aq:haepari:lock-request:canary"})}},
		"requirements cursor": {"inspect", map[string]any{"run_id": mulgaeRunA, "run_state": "completed", "findings": []any{},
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
		"run_id": mulgaeRunA, "session_id": mulgaeSession, "run_state": "completed", "diagnostic_only": false,
		"publication_status": "published", "ci_decision": "advisory", "head_oid": strings.Repeat("d", 40), "base_oid": "BAD",
		"selected_roles": []any{"logic", "wizard"}, "run_ref": "aq:mulgae:run:" + mulgaeRunA, "parent_run_ref": "aq:mulgae:run:r1",
		"context_refs": mulgaeTestRefs(), "publication_receipt": "sha256:" + strings.Repeat("9", 64),
		"final_artifact_uri": ".mulgae/runs/a/final.json", "role_report_uris": []any{".mulgae/runs/a/logic.md"},
		"provider": "aq:haepari:mutation-key:canary", "diagnostic_summary": "canary",
		"reasons": []any{
			map[string]any{"code": "provider_login", "category": "provider", "retryable": true, "message": "login canary"},
			map[string]any{"code": "provider_path", "category": "provider", "retryable": false, "message": "login canary /Users/canary/x"},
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
	if localDTO["publication_receipt"] != mulgaeReceiptA || remoteDTO["publication_receipt"] != mulgaeReceiptA {
		t.Fatalf("verified receipt missing: %v", remoteDTO)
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
	for name, change := range map[string]func(map[string]any){
		"running":       func(d map[string]any) { d["run_state"] = "running" },
		"diagnostic":    func(d map[string]any) { d["diagnostic_only"] = true },
		"unknown kind":  func(d map[string]any) { delete(d, "diagnostic_only") },
		"unpublished":   func(d map[string]any) { d["publication_status"] = nil },
		"opaque source": func(d map[string]any) {},
	} {
		changed := maps.Clone(data)
		change(changed)
		revision := mulgaeReceiptA
		if name == "opaque source" {
			revision = "digest-of-status"
		}
		result := mulgaeDecode(t, "status", revision, changed, nil)
		raw, err := ProjectCLIRead(result, true)
		if err != nil || MulgaeTerminalReceipt(result) != "" || mulgaeJSON(t, raw)["publication_receipt"] != nil {
			t.Fatalf("%s: receipt set: %s %v", name, raw, err)
		}
	}
}

func TestMulgaeSummaryProjection(t *testing.T) {
	finding := func(id, title string) map[string]any {
		return map[string]any{"id": id, "severity": "high", "role": "security", "title": title, "provider": "codex",
			"detail_uri": ".mulgae/runs/b/F001.md", "evidence": []any{map[string]any{"uri": ".mulgae/runs/b/e"}},
			"evidence_resource_uri": "mulgae://runs/b/evidence"}
	}
	inspection := map[string]any{
		"run_id": mulgaeRunB, "session_id": mulgaeSession, "run_state": "completed", "scope": "workspace",
		"head_oid": strings.Repeat("e", 64), "parent_run_id": mulgaeRunA, "parent_run_ref": "aq:mulgae:run:" + mulgaeRunA,
		"context_refs": mulgaeTestRefs(), "review_artifact_uri": ".mulgae/runs/b/review.json", "requirement_content_uris": []any{".mulgae/x"},
		"receipt": map[string]any{"publication_receipt": mulgaeReceiptA}, "source_identity_sha256": mulgaeDigestB,
		"findings": []any{finding("F001", "<img src=x onerror=alert(1)>"), finding("F002", "see mulgae://runs/r_x/report"),
			finding("F003", "(MULGAE://runs/x)"), finding("F004", "see %2Emulgae%2Fruns")},
		"role_reports": []any{map[string]any{"role": "logic", "byte_length": 10, "sha256": mulgaeDigestB, "uri": ".mulgae/runs/b/logic.md"}},
		"requirements": map[string]any{"availability": "available", "next_cursor": "opaque", "items": []any{map[string]any{
			"requirement_id": "REQ-1", "owner_role": "product", "verdict": "met", "reason": "covered",
			"content_path": "requirements/items/001.json", "content_sha256": mulgaeDigestB, "content_byte_length": 3}}},
		"artifact": "mulgae://runs/x/source-image?path=/Users/canary",
	}
	got := mulgaeDecode(t, "inspect", mulgaeReceiptA, inspection, nil)
	for _, remote := range []bool{false, true} {
		raw, err := ProjectCLIRead(got, remote)
		if err != nil {
			t.Fatal(err)
		}
		lower := strings.ToLower(string(raw))
		for _, canary := range []string{".mulgae", "mulgae://", "content_path", "/users/canary", "evidence", "detail_uri", "aq:haepari", "aq%3a",
			"receipt", "source_identity", "_uri", `"uri"`, "%2emulgae"} {
			if strings.Contains(lower, canary) {
				t.Fatalf("remote=%t leaked %q: %s", remote, canary, raw)
			}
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
			dto["head_oid"] != strings.Repeat("e", 64) || dto["parent_run_ref"] != "aq:mulgae:run:"+mulgaeRunA ||
			len(dto["context_refs"].([]any)) != 16 || dto["requirements"].(map[string]any)["next_cursor"] != "opaque" {
			t.Fatalf("remote=%t inspection DTO: %s", remote, raw)
		}
		item := dto["requirements"].(map[string]any)["items"].([]any)[0].(map[string]any)
		if len(item) != 6 || item["requirement_id"] != "REQ-1" {
			t.Fatalf("requirement item: %v", item)
		}
	}
	runs := map[string]any{"omitted_count": 2, "project_ref": "aq:git:repo:" + strings.Repeat("c", 64), "project_binding": mulgaeDigestB,
		"runs": []any{map[string]any{"run_id": mulgaeRunA, "run_state": "pending", "diagnostic_only": true, "publication_status": nil,
			"reasons": []any{map[string]any{"code": "haepari_lock_waiting", "message": "waiting /Users/canary"}}, "final_artifact_uri": ".mulgae/x"}}}
	got = mulgaeDecode(t, "runs list", "listing", runs, map[string]any{"next_cursor": "opaque"})
	raw, err := ProjectCLIRead(got, true)
	if err != nil || string(raw) != `{"omitted_count":2,"project_binding":"`+mulgaeDigestB+`","project_ref":"aq:git:repo:`+strings.Repeat("c", 64)+
		`","runs":[{"diagnostic_only":true,"reasons":[{"code":"haepari_lock_waiting"}],"run_id":"`+mulgaeRunA+`","run_state":"pending"}]}` {
		t.Fatalf("runs DTO: %s %v", raw, err)
	}
	if !HasRemoteProjection(mulgaeRegistration("runs list", true)) || HasRemoteProjection(mulgaeRegistration("read-report", true)) {
		t.Fatal("HasRemoteProjection must follow the remote column")
	}
	// The strict list: generic projection never serves Mulgae.
	if _, err := projectReadData(got); !errors.Is(err, ErrRemoteProjection) {
		t.Fatalf("generic projection: %v", err)
	}
	// Watch uses the same projection.
	for _, remote := range []bool{false, true} {
		event, err := EventReadData(got, remote)
		if err != nil || fmt.Sprint(event) != fmt.Sprint(mulgaeJSON(t, raw)) {
			t.Fatalf("event remote=%t: %v %v", remote, event, err)
		}
	}
}

func TestMulgaeContentRedaction(t *testing.T) {
	text := "Fix /Users/canary/src/x.go now; see .mulgae/runs/a and mulgae://x (mulgae://runs/x) <Mulgae://y> %2Emulgae%2Fz aq:haepari:grant:canary done. token: Bearer abcdef123456; BEARER\tzyx987."
	data := map[string]any{"content": text, "byte_length": len(text), "content_sha256": mulgaeDigestB, "finding_id": "F001", "run_id": mulgaeRunB,
		"publication_receipt": mulgaeReceiptA, "offset": 0, "next_offset": 10, "truncated": true, "detail_uri": ".mulgae/runs/b/F001.md", "path": "/Users/canary"}
	got := mulgaeDecode(t, "read-finding", mulgaeReceiptA, data, nil)
	raw, err := ProjectCLIRead(got, false)
	if err != nil {
		t.Fatal(err)
	}
	dto := mulgaeJSON(t, raw)
	want := "Fix [path redacted] now; see [redacted] and [redacted] [redacted] [redacted] [redacted] [redacted] done. token: [redacted] [redacted]"
	if dto["content"] != want || dto["finding_id"] != "F001" || dto["truncated"] != true || dto["detail_uri"] != nil || dto["path"] != nil {
		t.Fatalf("content DTO: %s", raw)
	}
	if _, err := ProjectCLIRead(got, true); !errors.Is(err, ErrRemoteProjection) {
		t.Fatalf("remote content: %v", err)
	}
	if _, err := EventReadData(got, true); !errors.Is(err, ErrRemoteProjection) {
		t.Fatalf("remote content event: %v", err)
	}
}
