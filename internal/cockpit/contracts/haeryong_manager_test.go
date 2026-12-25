package contracts

import (
	"strings"
	"testing"
)

func TestProjectHaeryongManagerProviders(t *testing.T) {
	doc, err := RequestObject([]byte(`{
		"ai_enabled": false,
		"config_revision": 1,
		"dolgorae_configured": false,
		"dolgorae_ready": false,
		"defaults": {"judgment": "codex", "manager": "codex", "workspace_writing": "agy"},
		"items": [
			{
				"provider_id": "claude",
				"driver_id": "claude-code",
				"transport_id": "dolgorae",
				"minimum_version": "2.0.0",
				"version": "2.1.356 (Claude Code)",
				"enabled": true,
				"state": "ai_disabled",
				"reason": "ai_disabled",
				"authentication_mode": "unknown",
				"approvals": ["read_scope", "web_search_present"],
				"standing_agy_applied": true,
				"web_search_present": true,
				"workspace_file_deletion": false,
				"binary_path": "/Users/alice/secret/claude"
			}
		]
	}`))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := ProjectHaeryongManagerProviders(doc)
	if err != nil {
		t.Fatalf("ProjectHaeryongManagerProviders failed: %v", err)
	}
	text := string(raw)
	if strings.Contains(text, "/Users/alice") || strings.Contains(text, "binary_path") {
		t.Fatalf("leaked host binary_path in provider projection: %s", text)
	}
	if !strings.Contains(text, `"state":"ai_disabled"`) || !strings.Contains(text, `"version":"2.1.356 (Claude Code)"`) || !strings.Contains(text, `"standing_agy_applied":true`) {
		t.Fatalf("missing expected K8 provider fields: %s", text)
	}
}

func TestProjectHaeryongManagerAttemptAuditStripsHostPathsAndAcceptsRealShapes(t *testing.T) {
	const jobID = "10000000-0000-0000-0000-000000000001"
	const sha = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	doc, err := RequestObject([]byte(`{
		"attempt_id": "att-1",
		"job_id": "` + jobID + `",
		"provider_id": "codex",
		"persona_id": "editor_1",
		"web_search": true,
		"state": "completed",
		"reason": "failed reading /Users/alice/private/doc.md with Bearer topsecret123",
		"active_approvals": ["read_scope"],
		"attempt_facts": {"attempt_id": "att-1", "web_search_recorded": true, "has_final_output": true},
		"dolgorae": {
			"transport_id": "dolgorae",
			"driver_id": "codex-app",
			"session_kind": "manager",
			"caller_ref": "aq:haeryong:attempt:att-1",
			"daemon_binary": {"path": "/Users/alice/bin/dolgorae", "sha256": "` + sha + `", "version": "dolgorae v0.2.0", "qualified": true},
			"driver_binary": {"path": "/Volumes/Secret/codex", "sha256": "` + sha + `", "version": "2.1.356 (Claude Code)", "qualified": true},
			"gates_passed": true,
			"gates": [{"gate": "read_scope", "outcome": "approved_unverified", "evidence": "unverified", "reason": "ok /Users/alice/work"}],
			"effective_settings": {"sandbox": {"value": "read_only", "evidence": "enforced"}},
			"web_search_activity": {"used": true, "queries": ["gul wiki"], "urls": ["https://user:pw@example.com/page?api_key=leak99&q=1"]},
			"changed_paths": ["index.html"],
			"exit_proof": {"leader_exit": true, "pgid": 99999, "pgid_empty": "empty", "workspace_capture_allowed": true},
			"purge": {"attempted": true, "confirmed": true, "purged_at": "2026-12-25T10:00:00Z"}
		}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := ProjectHaeryongManagerAttemptAudit(doc, "att-1")
	if err != nil {
		t.Fatalf("ProjectHaeryongManagerAttemptAudit failed: %v", err)
	}
	text := string(raw)
	for _, forbidden := range []string{"/Users/alice", "/Volumes/Secret", "topsecret123", `"pgid":99999`, `"path"`, "user:pw", "leak99"} {
		if strings.Contains(text, forbidden) {
			t.Fatalf("leaked forbidden substring %q in audit projection: %s", forbidden, text)
		}
	}
	for _, required := range []string{`[redacted-path]`, `[redacted]`, `"gates_passed":true`, `"caller_ref":"aq:haeryong:attempt:att-1"`, `"version":"dolgorae v0.2.0"`, `"version":"2.1.356 (Claude Code)"`} {
		if !strings.Contains(text, required) {
			t.Fatalf("missing expected audit field %q in: %s", required, text)
		}
	}
	if _, err := ProjectHaeryongManagerAttemptAudit(doc, "att-other"); err == nil {
		t.Fatal("expected attempt_id mismatch to fail")
	}
}

func TestProjectHaeryongManagerNoteKoreanKindAndProposalSanitization(t *testing.T) {
	const id = "10000000-0000-0000-0000-000000000002"
	const proj = "10000000-0000-0000-0000-000000000003"
	const job = "10000000-0000-0000-0000-000000000004"
	noteDoc, err := RequestObject([]byte(`{
		"note_id": "` + id + `",
		"scope_kind": "project",
		"scope_targets": ["` + proj + `"],
		"kind": "위키 핸드오프 메모: 다음 확인 필요!",
		"body": "Line 1: docs/guide.md\nLine 2: do not leak /Users/bob/key.pem or api_key=abc123",
		"origin_attempt_id": "att-2",
		"created_at": "2026-12-25T10:00:00Z",
		"expires_at": null
	}`))
	if err != nil {
		t.Fatal(err)
	}
	rawNote, err := ProjectHaeryongManagerNote(noteDoc, id)
	if err != nil {
		t.Fatalf("ProjectHaeryongManagerNote failed: %v", err)
	}
	if !strings.Contains(string(rawNote), "위키 핸드오프 메모: 다음 확인 필요!") || !strings.Contains(string(rawNote), "docs/guide.md") || strings.Contains(string(rawNote), "/Users/bob") || strings.Contains(string(rawNote), "abc123") {
		t.Fatalf("unexpected note sanitization: %s", rawNote)
	}

	notesListDoc, err := RequestObject([]byte(`{
		"items": [{
			"note_id": "` + id + `",
			"scope_kind": "project",
			"scope_targets": ["` + proj + `"],
			"kind": "다음 세션 인수인계 (Korean + spaces)",
			"body_bytes": 64,
			"origin_attempt_id": "att-2",
			"created_at": "2026-12-25T10:00:00Z",
			"expires_at": null,
			"expired": false
		}],
		"next_cursor": null
	}`))
	if err != nil {
		t.Fatal(err)
	}
	rawList, err := ProjectHaeryongManagerNotes(notesListDoc)
	if err != nil || !strings.Contains(string(rawList), "다음 세션 인수인계 (Korean + spaces)") {
		t.Fatalf("ProjectHaeryongManagerNotes failed for spaced Korean kind: %v %s", err, rawList)
	}

	propDoc, err := RequestObject([]byte(`{
		"finding_id": "` + id + `",
		"job_id": "` + job + `",
		"kind": "lifecycle_proposal",
		"status": "blocked",
		"reason": "attempt_no_final_output",
		"approval_required": true,
		"rationale": "Superseded by newer spec",
		"project_id": "` + proj + `",
		"document_id": "` + id + `",
		"version_id": "` + id + `",
		"revision": 3,
		"etag": "\"finding-3\"",
		"created_at": "2026-12-25T10:00:00Z",
		"updated_at": "2026-12-25T10:00:00Z",
		"lifecycle": {
			"operation": "archive",
			"reason_class": "replaced",
			"current_lifecycle": "active",
			"expected_revision": 5,
			"impact_digest": "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
			"impact": {"documents": 1},
			"affected_references": 2
		}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	rawProp, err := ProjectHaeryongManagerProposal(propDoc, id)
	if err != nil {
		t.Fatalf("ProjectHaeryongManagerProposal failed: %v", err)
	}
	if !strings.Contains(string(rawProp), `"expected_revision":5`) || !strings.Contains(string(rawProp), `"etag":"\"finding-3\""`) || !strings.Contains(string(rawProp), `"status":"blocked"`) {
		t.Fatalf("unexpected proposal projection: %s", rawProp)
	}
}

func TestSanitizeManagerTextTruncationAndCredentialRedaction(t *testing.T) {
	// Oversized multi-byte UTF-8 string truncates cleanly at a UTF-8 rune boundary with "…".
	longKorean := strings.Repeat("가나다라마", 100)
	truncated, ok := SanitizeManagerText(longKorean, 32)
	if !ok || len(truncated) > 32 || !strings.HasSuffix(truncated, "…") {
		t.Fatalf("expected valid UTF-8 truncation <= 32 bytes ending with …, got ok=%t len=%d %q", ok, len(truncated), truncated)
	}

	// Credential patterns including quoted/unquoted Authorization Bearer/Basic, Cookie,
	// escaped JSON tokens, spaced password, client_secret, and macOS paths with spaces are redacted completely.
	secretInput := `hdr Authorization: Bearer topsecret123 and Authorization: Basic dXNlcjpwYXNz` + "\n" +
		`curl -H "Authorization: Bearer quotedabc123" https://x` + "\n" +
		`{"headers":["Authorization: Basic cXVvdGVkOnBhc3M="]}` + "\n" +
		`curl -H "Cookie: sid=ckabc123; csrf_tok=zzz999"` + "\n" +
		`Cookie: a=b; session=xyz999` + "\n" +
		`json {\"token\":\"escabc123\"} and {"token":"abc123"} and password: hunter2 and client_secret=topsecret999` + "\n" +
		`path /Users/alice/Library/Application Support/Haeryong/wiki ok`
	redacted, ok := SanitizeManagerText(secretInput, 2048)
	if !ok {
		t.Fatal("SanitizeManagerText unexpectedly failed")
	}
	for _, leak := range []string{
		"topsecret123", "dXNlcjpwYXNz", "quotedabc123", "cXVvdGVkOnBhc3M=",
		"ckabc123", "zzz999", "session=xyz999", "escabc123", "abc123",
		"hunter2", "topsecret999", "/Users/alice", "Support/Haeryong/wiki",
	} {
		if strings.Contains(redacted, leak) {
			t.Fatalf("secret or path fragment %q leaked in sanitized text: %q", leak, redacted)
		}
	}
	if !strings.Contains(redacted, " ok") {
		t.Fatalf("trailing non-path prose should be preserved: %q", redacted)
	}

	// Audit native_error_code with spaces passes projection cleanly.
	const jobID = "10000000-0000-0000-0000-000000000001"
	doc, err := RequestObject([]byte(`{
		"attempt_id": "att-err",
		"job_id": "` + jobID + `",
		"state": "failed",
		"active_approvals": [],
		"dolgorae": {
			"transport_id": "dolgorae",
			"driver_id": "agy-acp",
			"session_kind": "manager",
			"gates_passed": false,
			"native_error_code": "agy driver error: stream closed unexpectedly"
		}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := ProjectHaeryongManagerAttemptAudit(doc, "att-err")
	if err != nil || !strings.Contains(string(raw), `"native_error_code":"agy driver error: stream closed unexpectedly"`) {
		t.Fatalf("audit native_error_code with spaces rejected: err=%v raw=%s", err, raw)
	}
}
