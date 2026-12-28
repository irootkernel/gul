package contracts

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/domain"
)

func TestSorageK6ContractAndManifestPins(t *testing.T) {
	pin := SorageAPIPin()
	digest, err := ContractDigest(SorageFiles())
	if err != nil || digest != SorageContractPin || pin.ContractDigest != SorageContractPin {
		t.Fatalf("contract digest=%q err=%v want %q", digest, err, SorageContractPin)
	}
	if pin.ContractKind != SorageKind || pin.Base != SorageBase || pin.Envelope != string(ProfileSorage) {
		t.Fatalf("unexpected pin = %+v", pin)
	}
	manifestDigest := RawDigest(SorageManifestBytes())
	if manifestDigest != SorageManifestPin || pin.ManifestDigest != SorageManifestPin {
		t.Fatalf("manifest digest=%q want %q", manifestDigest, SorageManifestPin)
	}
	contract, err := SorageContract()
	if err != nil {
		t.Fatalf("SorageContract: %v", err)
	}
	manifest, err := SorageManifest()
	if err != nil {
		t.Fatalf("SorageManifest: %v", err)
	}
	if len(manifest.Operations) != 71 || len(manifest.Errors) != 74 {
		t.Fatalf("operations=%d errors=%d, want 71 and 74", len(manifest.Operations), len(manifest.Errors))
	}
	// Verify sorage v0.2.0 retired size-cap error codes are absent from manifest.Errors.
	for _, entry := range manifest.Errors {
		if entry.Code == "ARTIFACT_TOO_LARGE" || entry.Code == "CHN_TOO_LARGE" {
			t.Fatalf("retired sorage v0.2.0 error code %q unexpectedly present in manifest.Errors", entry.Code)
		}
	}
	if _, err := ReadManifest(SorageManifestBytes(), contract); err != nil {
		t.Fatalf("ReadManifest: %v", err)
	}
	ops := map[string]Operation{}
	remoteCount := 0
	for _, op := range manifest.Operations {
		ops[op.ID] = op
		if op.Remote != nil && *op.Remote {
			remoteCount++
		}
	}
	if remoteCount != 39 {
		t.Fatalf("remote operations = %d, want 39", remoteCount)
	}
	// Verify EPIC-027 Sorage ADR-0043 Path A retired operations are absent from the 71-op manifest.
	for _, retired := range []string{"session.exchange", "handoff.upload", "handoff.revise.upload"} {
		if op, exists := ops[retired]; exists {
			t.Fatalf("retired EPIC-027 operation %q unexpectedly present in manifest: %+v", retired, op)
		}
	}
	// Verify per-shape matching on POST /handoffs/{id}/revise (remaining 2 EPIC-027 shapes).
	revisePath, ok := ops["handoff.revise.path"]
	if !ok || revisePath.Class != "local_only" || *revisePath.Remote {
		t.Fatalf("handoff.revise.path = %+v", revisePath)
	}
	if !MatchRequestShape(contract, revisePath, "application/json", []byte(`{"path":"/tmp/x"}`)) ||
		MatchRequestShape(contract, revisePath, "multipart/form-data; boundary=abc", nil) ||
		MatchRequestShape(contract, revisePath, "application/json", []byte(`{"noChange":true,"reason":"ok"}`)) ||
		MatchRequestShape(contract, revisePath, "application/json", []byte(`{"path":"/tmp/x","noChange":true}`)) ||
		MatchRequestShape(contract, revisePath, "application/json", []byte(`{"path":"/tmp/x","reason":"conflict"}`)) {
		t.Fatal("handoff.revise.path shape match mismatch")
	}
	reviseNoChange, ok := ops["handoff.revise.no_change"]
	if !ok || reviseNoChange.Class != "action" || *reviseNoChange.Remote {
		t.Fatalf("handoff.revise.no_change = %+v", reviseNoChange)
	}
	if !MatchRequestShape(contract, reviseNoChange, "application/json", []byte(`{"noChange":true,"reason":"already current"}`)) ||
		MatchRequestShape(contract, reviseNoChange, "multipart/form-data; boundary=abc", nil) ||
		MatchRequestShape(contract, reviseNoChange, "application/json", []byte(`{"noChange":false,"reason":"bad"}`)) ||
		MatchRequestShape(contract, reviseNoChange, "application/json", []byte(`{"noChange":true,"reason":"bad","path":"/tmp/x"}`)) ||
		MatchRequestShape(contract, reviseNoChange, "application/json", []byte(`{"noChange":true,"reason":"bad","allowExternalSource":true}`)) {
		t.Fatal("handoff.revise.no_change shape match mismatch")
	}
	// Verify EPIC-027 OpenAPI schemas explicitly declare context_refs (L1):
	// required on response DTOs (HandoffView, MemoSummary, MemoDetail) and optional on
	// creation requests (HandoffImportPathRequest, MemoAddJson), while retired
	// HandoffUploadRequest is absent.
	var oaDoc struct {
		Components struct {
			Schemas map[string]struct {
				Required   []string       `json:"required"`
				Properties map[string]any `json:"properties"`
			} `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal(contract.Document, &oaDoc); err != nil {
		t.Fatalf("unmarshal Sorage OpenAPI document: %v", err)
	}
	if _, exists := oaDoc.Components.Schemas["HandoffUploadRequest"]; exists {
		t.Fatal("retired OpenAPI schema HandoffUploadRequest must be absent in EPIC-027")
	}
	for _, name := range []string{"HandoffView", "MemoSummary", "MemoDetail"} {
		s, ok := oaDoc.Components.Schemas[name]
		if !ok || s.Properties["context_refs"] == nil || !slices.Contains(s.Required, "context_refs") {
			t.Fatalf("OpenAPI schema %s must require context_refs", name)
		}
	}
	for _, name := range []string{"HandoffImportPathRequest", "MemoAddJson"} {
		s, ok := oaDoc.Components.Schemas[name]
		if !ok || s.Properties["context_refs"] == nil {
			t.Fatalf("OpenAPI schema %s must declare optional context_refs", name)
		}
	}
	// Verify memo.add JSON/multipart shapes (with and without optional context_refs)
	// and memo.update JSON/multipart shapes bind cleanly.
	for _, id := range []string{"memo.add", "memo.update"} {
		op := ops[id]
		if !MatchRequestShape(contract, op, "application/json", []byte(`{"projectId":"11111111-1111-4111-8111-111111111111","title":"t","expectedRowVersion":1}`)) ||
			MatchRequestShape(contract, op, "multipart/form-data; boundary=abc", nil) {
			t.Fatalf("%s JSON shape mismatch", id)
		}
		mp := ops[id+".multipart"]
		if !MatchRequestShape(contract, mp, "multipart/form-data; boundary=abc", nil) ||
			MatchRequestShape(contract, mp, "application/json", []byte(`{}`)) {
			t.Fatalf("%s multipart shape mismatch", id)
		}
	}
	if !MatchRequestShape(contract, ops["memo.add"], "application/json", []byte(`{"projectId":"11111111-1111-4111-8111-111111111111","title":"t","context_refs":["aq:podway:session:11111111-1111-4111-8111-111111111111"]}`)) {
		t.Fatal("memo.add JSON with context_refs shape mismatch")
	}
	// Every Gul-projected remote JSON operation must be remote:true in the manifest;
	// local_only and admin_config operations must remain remote:false.
	for id := range sorageRemoteProjections {
		op, exists := ops[id]
		if !exists || op.Remote == nil || !*op.Remote || op.Response != "json" {
			t.Errorf("remote projection %q does not match remote JSON manifest op: %+v", id, op)
		}
		reg := ReadRegistration{Tool: domain.ToolSorage, ID: id, Profile: ProfileSorage, Schemas: []string{sorageSchema}, Remote: true}
		if !HasRemoteProjection(reg) {
			t.Errorf("remote JSON operation %q lacks closed projection", id)
		}
	}
	for _, op := range manifest.Operations {
		if op.Class == "local_only" && (op.Remote == nil || *op.Remote) {
			t.Errorf("local_only operation %q must have remote:false", op.ID)
		}
		if op.Class == "admin_config" && (op.Remote == nil || *op.Remote) {
			t.Errorf("admin_config operation %q must have remote:false", op.ID)
		}
	}
	if op := ops["diagnostics.get"]; op.Class != "local_only" || *op.Remote {
		t.Fatalf("diagnostics.get must be local_only remote:false, got %+v", op)
	}
	if op := ops["runtime.changes"]; op.Class != "read" || op.Path != "/changes" || !*op.Remote || op.Response != "json" {
		t.Fatalf("runtime.changes = %+v", op)
	}
	if op := ops["handoff.content"]; op.Class != "read_with_effect" || op.Response != "stream" || op.Idempotency != "none" || !*op.Remote {
		t.Fatalf("handoff.content = %+v", op)
	}
}

func TestSorageErrorClassificationStripsNativeText(t *testing.T) {
	cases := []struct {
		code      string
		status    int
		class     ActionClass
		retryable bool
	}{
		{"UNAUTHENTICATED", http.StatusUnauthorized, ActionDenied, false},
		{"TOKEN_INVALID", http.StatusUnauthorized, ActionDenied, false},
		{"HOST_NOT_ALLOWED", 421, ActionDenied, false},
		{"FORBIDDEN_ACTOR", http.StatusForbidden, ActionDenied, false},
		{"USER_CONTEXT_REQUIRED", http.StatusForbidden, ActionDenied, false},
		{"NOT_FOUND", http.StatusNotFound, ActionTargetMissing, false},
		{"PROJECT_NOT_FOUND", http.StatusNotFound, ActionTargetMissing, false},
		{"HANDOFF_NOT_FOUND", http.StatusNotFound, ActionTargetMissing, false},
		{"MEMO_NOT_FOUND", http.StatusNotFound, ActionTargetMissing, false},
		{"PROJECT_ARCHIVED", http.StatusConflict, ActionRefresh, false},
		{"AMBIGUOUS_PROJECT", http.StatusConflict, ActionFixRequest, false},
		{"ROW_VERSION_CONFLICT", http.StatusConflict, ActionRefresh, false},
		{"REVISION_CONFLICT", http.StatusConflict, ActionRefresh, false},
		{"IDEMPOTENCY_CONFLICT", http.StatusConflict, ActionFixRequest, false},
		{"CONFIG_CONFLICT", http.StatusConflict, ActionRefresh, false},
		{"MEMO_NOT_OPEN", http.StatusConflict, ActionRefresh, false},
		{"MEMO_REPLAY_UNAVAILABLE", http.StatusConflict, ActionReconcile, false},
		{"ARTIFACT_MATERIALIZING", http.StatusConflict, ActionRetry, true},
		{"CONTENT_MATERIALIZING", http.StatusConflict, ActionReconcile, false},
		{"CONTENT_CORRUPTED", http.StatusConflict, ActionOperatorRepair, false},
		{"PINNED_DELETE_CONFIRMATION", http.StatusUnprocessableEntity, ActionFixRequest, false},
		{"CURSOR_INVALID", http.StatusUnprocessableEntity, ActionRefresh, false},
		{"CONFIG_INVALID", http.StatusUnprocessableEntity, ActionFixRequest, false},
		{"HANDOFF_INVALID_INPUT", http.StatusUnprocessableEntity, ActionFixRequest, false},
		{"MEMO_INVALID_INPUT", http.StatusUnprocessableEntity, ActionFixRequest, false},
		{"MEMO_TOO_LARGE", http.StatusRequestEntityTooLarge, ActionFixRequest, false},
		{"SERVICE_PAUSED", http.StatusLocked, ActionRetry, true},
		{"STORAGE_INSPECTION_UNAVAILABLE", http.StatusServiceUnavailable, ActionRetry, true},
		{"DAEMON_UNAVAILABLE", http.StatusServiceUnavailable, ActionUnavailable, false},
	}
	for _, tc := range cases {
		body := []byte(`{"ok":false,"error":{"code":"` + tc.code + `","message":"/Users/secret/path canary","details":{"path":"/Users/secret/details"},"recovery":{"suggestedCommand":"sorage /Users/secret/cmd"}},"meta":{"requestId":"r1"}}`)
		got, ok := ClassifySorageError(tc.status, body)
		if !ok || got.Code != tc.code || got.Class != tc.class || got.Retryable != tc.retryable {
			t.Errorf("%s (%d): got %+v ok=%t, want class=%s retry=%t", tc.code, tc.status, got, ok, tc.class, tc.retryable)
		}
		raw, _ := json.Marshal(got)
		if bytes.Contains(raw, []byte("secret")) || bytes.Contains(raw, []byte("details")) || bytes.Contains(raw, []byte("recovery")) {
			t.Errorf("%s leaked native error fields: %s", tc.code, raw)
		}
	}
	// Wrong status, unknown code, or retired sorage v0.2.0 size-cap codes fail closed to operator_repair.
	if got, ok := ClassifySorageError(http.StatusInternalServerError, []byte(`{"ok":false,"error":{"code":"ROW_VERSION_CONFLICT","message":"bad"}}`)); !ok || got.Class != ActionOperatorRepair || got.Code != "UNKNOWN_TOOL_ERROR" {
		t.Fatalf("status mismatch = %+v ok=%t", got, ok)
	}
	for _, retired := range []string{"ARTIFACT_TOO_LARGE", "CHN_TOO_LARGE"} {
		body := []byte(`{"ok":false,"error":{"code":"` + retired + `","message":"/Users/secret/path canary"}}`)
		if got, ok := ClassifySorageError(http.StatusRequestEntityTooLarge, body); !ok || got.Class != ActionOperatorRepair || got.Code != "UNKNOWN_TOOL_ERROR" {
			t.Fatalf("retired code %s = %+v ok=%t, want UNKNOWN_TOOL_ERROR/%s", retired, got, ok, ActionOperatorRepair)
		}
	}
}

func TestSorageProjectionsStripCanariesAndForbidRemoteFieldsFallback(t *testing.T) {
	// Unregistered Sorage operation with RemoteFields must fail closed.
	unreg := ReadRegistration{Tool: domain.ToolSorage, ID: "diagnostics.get", Profile: ProfileSorage,
		Schemas: []string{sorageSchema}, Remote: true, RemoteFields: []string{"vaultPath", "status"}}
	if HasRemoteProjection(unreg) {
		t.Fatal("HasRemoteProjection admitted flat RemoteFields fallback for ToolSorage")
	}
	read := readFixture(t, unreg, `{"ok":true,"data":{"status":"ok","vaultPath":"/Users/alice/.sorage/vault"},"meta":{"requestId":"d1"}}`, nil)
	if raw, err := ProjectRemote(read); !errors.Is(err, ErrRemoteProjection) || raw != nil {
		t.Fatalf("ProjectRemote admitted fallback: %s %v", raw, err)
	}
	if raw, err := ProjectLocal(read); !errors.Is(err, ErrRemoteProjection) || raw != nil {
		t.Fatalf("ProjectLocal admitted fallback: %s %v", raw, err)
	}

	cases := []struct {
		id     string
		data   string
		want   []string
		forbid []string
		local  bool
	}{
		{
			id:     "runtime.identity",
			data:   `{"installationId":"inst-1","version":"0.1.6","vaultPath":"/Users/CANARY/vault"}`,
			want:   []string{`"installationId":"inst-1"`, `"version":"0.1.6"`},
			forbid: []string{"CANARY", "vaultPath"},
		},
		{
			id:     "runtime.changes",
			data:   `{"epoch":"1a2b3c4d-0000-4000-8000-000000000179","marker":"aaaa","domains":{"handoffs":"1111","memos":"2222","channels":"3333","extra":"/Users/CANARY"},"vaultPath":"/Users/CANARY"}`,
			want:   []string{`"epoch":"1a2b3c4d-0000-4000-8000-000000000179"`, `"marker":"aaaa"`, `"handoffs":"1111"`, `"memos":"2222"`, `"channels":"3333"`},
			forbid: []string{"CANARY", "vaultPath", "extra"},
		},
		{
			id:     "project.list",
			data:   `[{"project":{"id":"p1","slug":"alpha","displayName":"Alpha","description":null,"status":"active","createdAt":"2026-01-01T00:00:00.000Z","updatedAt":"2026-01-01T00:00:00.000Z","vaultPath":"/Users/CANARY"},"bindingCount":1,"unbound":false,"bindings":[{"directory":"/Users/CANARY/repo"}]}]`,
			want:   []string{`"slug":"alpha"`, `"bindingCount":1`, `"unbound":false`},
			forbid: []string{"CANARY", "directory", "vaultPath"},
		},
		{
			id:     "project.get",
			data:   `{"project":{"id":"p1","slug":"alpha","displayName":"Alpha","description":"desc","status":"active","createdAt":"2026-01-01T00:00:00.000Z","updatedAt":"2026-01-01T00:00:00.000Z"},"bindings":[{"id":"b1","projectId":"p1","installationId":"CANARY-INST","directory":"/Users/CANARY/repo","physicalPath":"/private/CANARY/repo","bindingKind":"git_repository","createdAt":"2026-01-01T00:00:00.000Z","updatedAt":"2026-01-01T00:00:00.000Z"}]}`,
			want:   []string{`"slug":"alpha"`, `"bindingKind":"git_repository"`, `"bindingCount":1`},
			forbid: []string{"CANARY", "directory", "physicalPath", "installationId"},
		},
		{
			id:     "handoff.list",
			data:   `{"handoffs":[{"id":"h1","title":"Design Doc","senderKind":"unregistered_workspace","senderProjectId":null,"senderProjectSlug":null,"senderWorkspaceKey":"ws:CANARY","senderPathSnapshot":"/Users/CANARY/work","senderPath":"/Users/CANARY/work2","sender":{"workspacePath":"/Users/CANARY/work3"},"recipientProjectId":"p2","recipientProjectSlug":"beta","revision":1,"rowVersion":2,"reviewState":"awaiting_recipient","nextActors":{"reviewNextActor":"recipient","administrativeNextActor":null},"read":{"revision":1,"status":"unconfirmed","readAt":null},"processing":{"revision":1,"status":"not_started","startedAt":null,"completedAt":null},"comment":null,"firstFetchedAt":null,"reviewEngagedAt":null,"pinned":false,"archivedAt":null,"deletedAt":null,"currentArtifact":{"id":"a1","storageKey":"blobs/CANARY","localPath":"/Users/CANARY/blob","originalName":"spec.md","mimeType":"text/markdown","sizeBytes":42,"sha256":"abc","materialized":true},"createdAt":"2026-01-01T00:00:00.000Z","updatedAt":"2026-01-02T00:00:00.000Z","pendingDeletionRequest":false,"hasReviewNote":false,"consecutiveNoChangeResolutions":0}],"nextCursor":"cur-1"}`,
			want:   []string{`"id":"h1"`, `"title":"Design Doc"`, `"originalName":"spec.md"`, `"nextCursor":"cur-1"`},
			forbid: []string{"CANARY", "senderPathSnapshot", "senderWorkspaceKey", "storageKey", "localPath", "workspacePath"},
		},
		{
			id:     "handoff.review_note.get",
			data:   `null`,
			want:   []string{`null`},
			forbid: []string{"CANARY"},
		},
		{
			id:     "handoff.events",
			data:   `[{"id":"e1","eventType":"HANDOFF_CREATED","actorKind":"unregistered_workspace","actorId":"/Users/CANARY/ws","rowVersion":1,"createdAt":"2026-01-01T00:00:00.000Z","metadata":{"path":"/Users/CANARY/meta"}}]`,
			want:   []string{`"eventType":"HANDOFF_CREATED"`, `"actorKind":"unregistered_workspace"`},
			forbid: []string{"CANARY", "metadata"},
		},
		{
			id:     "memo.list",
			data:   `{"items":[{"id":"m1","projectId":"p1","title":"Check","state":"open","rowVersion":1,"createdAt":"2026-01-01T00:00:00.000Z","updatedAt":"2026-01-01T00:00:00.000Z","closedAt":null,"projectSlug":"alpha","projectDisplayName":"Alpha","projectStatus":"active","bodyPreview":"hi","bodyPreviewTruncated":false,"vaultPath":"/Users/CANARY"}],"nextCursor":null}`,
			want:   []string{`"id":"m1"`, `"projectSlug":"alpha"`, `"nextCursor":null`},
			forbid: []string{"CANARY", "vaultPath"},
		},
		{
			id:     "memo.add",
			data:   `{"memo":{"id":"m1","projectId":"p1","title":"Check","body":"full body","state":"open","rowVersion":1,"createdAt":"2026-01-01T00:00:00.000Z","updatedAt":"2026-01-01T00:00:00.000Z","createdBy":{"kind":"user","id":null},"updatedBy":{"kind":"user","id":null},"closedAt":null,"closedBy":null,"bodyRef":{"recordId":"CANARY"}},"changed":true,"replayed":false}`,
			want:   []string{`"changed":true`, `"replayed":false`, `"body":"full body"`},
			forbid: []string{"CANARY", "bodyRef"},
		},
		{
			id:     "handoff.review_note.remove",
			data:   `{"handoff":{"id":"h1","reviewState":"awaiting_recipient","rowVersion":3,"revision":1,"senderPathSnapshot":"/Users/CANARY"}}`,
			want:   []string{`"id":"h1"`, `"rowVersion":3`},
			forbid: []string{"CANARY", "senderPathSnapshot"},
		},
		{
			id:     "channel.list",
			data:   `{"items":[{"id":"c-1","name":"ops /Users/CANARY/ch","title":"Ops /api/v1/channels at /Users/CANARY/doc","state":"open","main":"lead@/Users/CANARY","createdAt":"2026-12-16T10:00:00Z","closedAt":null,"vaultPath":"/Users/CANARY/vault"}],"nextCursor":"ccur-1"}`,
			want:   []string{`"id":"c-1"`, `"name":"ops [path redacted]"`, `"title":"Ops /api/v1/channels at [path redacted]"`, `"main":"lead@[path redacted]"`, `"state":"open"`, `"nextCursor":"ccur-1"`},
			forbid: []string{"CANARY", "vaultPath"},
		},
		{
			id:     "channel.get",
			data:   `{"channel":{"id":"c-1","name":"ops","title":"Ops Channel","state":"open","main":"lead","participantCount":2,"messageCount":3,"unhandledCount":1,"participants":[{"handle":"lead","role":"main","addedAt":"2026-12-16T10:00:00Z","removedAt":null,"workspacePath":"/Users/CANARY/ws"},{"handle":"worker@/Users/CANARY/dir","role":"worker","addedAt":"2026-12-16T10:01:00Z","removedAt":null}],"createdAt":"2026-12-16T10:00:00Z","closedAt":null,"vaultPath":"/Users/CANARY/vault"}}`,
			want:   []string{`"id":"c-1"`, `"participantCount":2`, `"messageCount":3`, `"unhandledCount":1`, `"handle":"worker@[path redacted]"`, `"role":"worker"`},
			forbid: []string{"CANARY", "vaultPath", "workspacePath"},
		},
		{
			id:     "channel.messages",
			data:   `{"items":[{"seq":1,"kind":"report","from":"worker@/Users/CANARY/a","to":"lead@/Users/CANARY/b","ref":"ref:/Users/CANARY/c","body":"Report /api/v1/channels from /Users/CANARY/src/a.go","bodyPath":"/Users/CANARY/.sorage/vault/channels/1.md","bodyPending":false,"handled":true,"handledAt":"2026-12-16T10:05:00Z","handleNote":"Checked /Users/CANARY/note","createdAt":"2026-12-16T10:02:00Z"},{"seq":2,"kind":"question","from":"worker","to":null,"ref":null,"body":null,"bodyPath":"/Users/CANARY/.sorage/vault/channels/2.md","bodyPending":true,"handled":false,"handledAt":null,"handleNote":null,"createdAt":"2026-12-16T10:06:00Z"}]}`,
			want:   []string{`"seq":1`, `"kind":"report"`, `"from":"worker@[path redacted]"`, `"to":"lead@[path redacted]"`, `"ref":"ref:[path redacted]"`, `"body":"Report /api/v1/channels from [path redacted]"`, `"handleNote":"Checked [path redacted]"`, `"seq":2`, `"body":null`, `"bodyPending":true`, `"handled":false`},
			forbid: []string{"CANARY", "bodyPath"},
		},
		{
			id:     "config.update",
			data:   `{"key":"ui.pageSize","value":50,"configRevision":2,"etag":"sha256:abc","configFile":"/Users/CANARY/config.yaml"}`,
			want:   []string{`"key":"ui.pageSize"`, `"configRevision":2`},
			forbid: []string{"CANARY", "configFile"},
			local:  true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.id, func(t *testing.T) {
			reg := ReadRegistration{Tool: domain.ToolSorage, ID: tc.id, Profile: ProfileSorage, Schemas: []string{sorageSchema}, Remote: !tc.local}
			got := readFixture(t, reg, `{"ok":true,"data":`+tc.data+`,"meta":{"requestId":"req-1"}}`, nil)
			var raw []byte
			var err error
			if tc.local {
				if HasRemoteProjection(reg) {
					t.Fatalf("local-only op %s must not have remote projection", tc.id)
				}
				raw, err = ProjectLocal(got)
			} else {
				// Verify BOTH local and remote projections strip canaries (e.g. bodyPath on local ingress too).
				localRaw, localErr := ProjectLocal(got)
				if localErr != nil {
					t.Fatalf("project local %s: %v", tc.id, localErr)
				}
				for _, f := range tc.forbid {
					if strings.Contains(string(localRaw), f) {
						t.Errorf("%s local projection leaked %q in %s", tc.id, f, localRaw)
					}
				}
				raw, err = ProjectRemote(got)
			}
			if err != nil {
				t.Fatalf("project %s: %v", tc.id, err)
			}
			for _, w := range tc.want {
				if !strings.Contains(string(raw), w) {
					t.Errorf("%s missing %q in %s", tc.id, w, raw)
				}
			}
			for _, f := range tc.forbid {
				if strings.Contains(string(raw), f) {
					t.Errorf("%s leaked %q in %s", tc.id, f, raw)
				}
			}
		})
	}
}

func TestSorageAdmittedOperationAllowlist(t *testing.T) {
	for _, allowed := range []string{"runtime.identity", "runtime.changes", "project.list", "handoff.list", "handoff.content", "memo.add", "runtime.reload", "channel.list", "channel.get", "channel.messages"} {
		if !SorageAdmittedOperation(allowed) {
			t.Errorf("SorageAdmittedOperation(%q) = false, want true", allowed)
		}
	}
	for _, denied := range []string{
		"", "unknown.op", "diagnostics.get", "session.exchange", "handoff.upload", "handoff.import_path",
		"handoff.revise.upload", "handoff.revise.path", "handoff.revise.no_change",
		"handoff.artifact.reveal", "vault.move", "token.rotate", "project.create", "project.bind",
		"channel.create", "channel.add", "channel.remove", "channel.post", "channel.ack", "channel.close",
	} {
		if SorageAdmittedOperation(denied) {
			t.Errorf("SorageAdmittedOperation(%q) = true, want false", denied)
		}
	}
}

func TestSorageProjectionPreservesUserTextAndNullsUnsafeCursor(t *testing.T) {
	// EE-03: User-authored titles, displayName, description, and review-note body
	// preserve slash-containing text like "/api/v1/memos" while dropping
	// IsPrivateRef values and stripping structured host-path fields.
	for _, tc := range []struct {
		id     string
		data   string
		want   []string
		forbid []string
	}{
		{
			id:     "project.get",
			data:   `{"project":{"id":"p1","slug":"alpha","displayName":"Service /api/v1","description":"Handles /api/v1/memos","status":"active","archived":false},"bindings":[{"id":"b1","directory":"/Users/CANARY/repo"}]}`,
			want:   []string{`"displayName":"Service /api/v1"`, `"description":"Handles /api/v1/memos"`, `"archived":false`},
			forbid: []string{"CANARY", "directory"},
		},
		{
			id:     "handoff.get",
			data:   `{"id":"h1","title":"Fix /api/v1/memos","senderPathSnapshot":"/Users/CANARY/work"}`,
			want:   []string{`"title":"Fix /api/v1/memos"`},
			forbid: []string{"CANARY", "senderPathSnapshot"},
		},
		{
			id:     "handoff.review_note.get",
			data:   `{"id":"rn-1","handoffId":"h1","authorKind":"project","authorProjectId":"p2","targetRevision":1,"body":"Check /api/v1/memos/123","updatedAt":"2026-01-01T00:00:00Z","vaultPath":"/Users/CANARY"}`,
			want:   []string{`"id":"rn-1"`, `"body":"Check /api/v1/memos/123"`, `"targetRevision":1`},
			forbid: []string{"CANARY", "vaultPath"},
		},
		{
			id:     "memo.get",
			data:   `{"id":"m1","projectId":"p1","title":"Fix /api/v1/memos","body":"Details on /api/v1/memos","state":"open","rowVersion":1}`,
			want:   []string{`"title":"Fix /api/v1/memos"`, `"body":"Details on /api/v1/memos"`},
			forbid: []string{"CANARY"},
		},
		{
			id:     "memo.list",
			data:   `{"items":[{"id":"m1","projectId":"p1","title":"Fix /api/v1/memos","projectDisplayName":"Service /api/v1","bodyPreview":"See /api/v1/memos","state":"open","rowVersion":1},{"id":"m2","projectId":"p1","title":"aq:sorage:token:CANARY","state":"open","rowVersion":1}],"nextCursor":"/Users/CANARY/cursor"}`,
			want:   []string{`"title":"Fix /api/v1/memos"`, `"projectDisplayName":"Service /api/v1"`, `"nextCursor":null`},
			forbid: []string{"CANARY", "aq:sorage:token:"},
		},
		{
			id:     "handoff.list",
			data:   `{"handoffs":[],"nextCursor":"aq:sorage:credential:CANARY"}`,
			want:   []string{`"nextCursor":null`},
			forbid: []string{"CANARY", "aq:sorage:credential:"},
		},
		{
			id:     "channel.list",
			data:   `{"items":[{"id":"c1","name":"ops","title":"Ops /api/v1/channels","state":"open","main":"lead","createdAt":"2026-12-16T10:00:00Z","closedAt":null}],"nextCursor":"/Users/CANARY/cursor"}`,
			want:   []string{`"title":"Ops /api/v1/channels"`, `"nextCursor":null`},
			forbid: []string{"CANARY"},
		},
	} {
		t.Run(tc.id, func(t *testing.T) {
			reg := ReadRegistration{Tool: domain.ToolSorage, ID: tc.id, Profile: ProfileSorage, Schemas: []string{sorageSchema}, Remote: true}
			got := readFixture(t, reg, `{"ok":true,"data":`+tc.data+`,"meta":{"requestId":"req-ee03"}}`, nil)
			raw, err := ProjectRemote(got)
			if err != nil {
				t.Fatalf("ProjectRemote: %v", err)
			}
			for _, w := range tc.want {
				if !strings.Contains(string(raw), w) {
					t.Errorf("missing %q in %s", w, raw)
				}
			}
			for _, f := range tc.forbid {
				if strings.Contains(string(raw), f) {
					t.Errorf("leaked %q in %s", f, raw)
				}
			}
		})
	}
}

func TestSorageHostPathRedactionVsAPIPathPreservation(t *testing.T) {
	// R2-03: Preserve ordinary non-host slash strings like "Fix /api/v1/memos"
	// while redacting real OS host paths across all Sorage user prose fields.
	cases := []struct {
		name   string
		input  string
		want   string
		forbid []string
	}{
		{
			name:  "preserve api route",
			input: "Fix /api/v1/memos",
			want:  "Fix /api/v1/memos",
		},
		{
			name:   "redact macOS Users path",
			input:  "Leak /Users/canary/secret/doc.md",
			want:   "Leak [path redacted]",
			forbid: []string{"/Users/", "canary", "secret"},
		},
		{
			name:   "preserve api route and redact host path in same string",
			input:  "Fix /api/v1/memos at /Users/canary/secret/doc.md",
			want:   "Fix /api/v1/memos at [path redacted]",
			forbid: []string{"/Users/", "canary"},
		},
		{
			name:   "redact Volumes private tmp var etc home opt Library System Applications root",
			input:  "/Volumes/Disk/a /private/tmp/b /tmp/c /var/log/d /etc/hosts /home/alice/e /opt/bin/f /Library/App /System/Lib /Applications/Gul.app /root/.ssh",
			forbid: []string{"Disk", "hosts", "alice", "Gul.app", ".ssh", "/Volumes/", "/private/", "/tmp/", "/var/", "/etc/", "/home/", "/opt/", "/Library/", "/System/", "/Applications/", "/root/"},
		},
		{
			name:   "redact Windows drive path",
			input:  `See C:\Users\canary\secret.md`,
			want:   "See [path redacted]",
			forbid: []string{`C:\`, "canary"},
		},
		{
			name:   "redact UNC path",
			input:  `See \\fileserver\share\canary.md`,
			want:   "See [path redacted]",
			forbid: []string{`\\fileserver`, "canary"},
		},
		{
			name:   "redact file URI",
			input:  "Open file:///Users/canary/secret/doc.md",
			want:   "Open [path redacted]",
			forbid: []string{"file://", "/Users/", "canary"},
		},
		{
			name:   "redact quoted file URI with spaces",
			input:  `Open "file:///Users/canary/My Secret/doc.md"`,
			want:   `Open "[path redacted]"`,
			forbid: []string{"file://", "canary", "My Secret"},
		},
		{
			name:   "redact home tilde path",
			input:  "Check ~/.sorage/state/api-token",
			want:   "Check [path redacted]",
			forbid: []string{"~/.sorage", "api-token"},
		},
		{
			name:   "redact percent-encoded host path while keeping api route",
			input:  "Fix /api/v1/memos and %2FUsers%2Fcanary%2Fsecret",
			want:   "Fix /api/v1/memos and [path redacted]",
			forbid: []string{"canary", "%2FUsers"},
		},
		{
			name:   "R3-03 redact host path embedded in quoted string with api route",
			input:  `Fix "/api/v1/memos at /Users/canary/secret.md"`,
			want:   `Fix "/api/v1/memos at [path redacted]"`,
			forbid: []string{"/Users/", "canary", "secret.md"},
		},
		{
			name:   "R3-03 redact host path embedded in query param after api route",
			input:  "Fix /api/v1/memos?path=/Users/canary/secret.md",
			want:   "Fix /api/v1/memos?path=[path redacted]",
			forbid: []string{"/Users/", "canary", "secret.md"},
		},
		{
			name:   "R3-03 redact percent-encoded host path in query param after api route",
			input:  "Fix /api/v1/memos?path=%2FUsers%2Fcanary%2Fsecret.md",
			want:   "Fix /api/v1/memos?path=[path redacted]",
			forbid: []string{"/Users/", "%2FUsers", "canary", "secret.md"},
		},
		{
			name:   "R3-03 redact host path embedded in quoted query string",
			input:  `Fix "/api/v1/memos?path=/Users/canary/secret.md"`,
			want:   `Fix "/api/v1/memos?path=[path redacted]"`,
			forbid: []string{"/Users/", "canary", "secret.md"},
		},
		{
			name:   "R4-01 redact bold markdown file localhost URI while keeping api route",
			input:  "Fix /api/v1/memos at **file://localhost/Users/canary/secret.md**",
			want:   "Fix /api/v1/memos at **[path redacted]**",
			forbid: []string{"file://", "localhost", "/Users/", "canary", "secret.md"},
		},
		{
			name:   "R4-01 redact italic underscore file URI with internal underscores",
			input:  "_file:///Users/canary/my_secret_doc.md_",
			want:   "_[path redacted]_",
			forbid: []string{"file://", "/Users/", "canary", "my_secret_doc.md"},
		},
		{
			name:   "R4-01 redact italic underscore file localhost URI",
			input:  "_file://localhost/Users/canary/secret.md_",
			want:   "_[path redacted]_",
			forbid: []string{"file://", "localhost", "/Users/", "canary", "secret.md"},
		},
		{
			name:   "R4-01 redact strikethrough host path",
			input:  "~~/Users/canary/secret.md~~",
			want:   "~~[path redacted]~~",
			forbid: []string{"/Users/", "canary", "secret.md"},
		},
		{
			name:   "R4-01 redact strikethrough file localhost URI",
			input:  "~~file://localhost/Users/canary/secret.md~~",
			want:   "~~[path redacted]~~",
			forbid: []string{"file://", "localhost", "/Users/", "canary", "secret.md"},
		},
		{
			name:   "R4-01 redact bold host path and table pipe host path",
			input:  "|**/Users/canary/secret.md**|**/api/v1/memos**|",
			want:   "|**[path redacted]**|**/api/v1/memos**|",
			forbid: []string{"/Users/", "canary", "secret.md"},
		},
		{
			name:  "R4-01 preserve bold api route",
			input: "Fix **/api/v1/memos**",
			want:  "Fix **/api/v1/memos**",
		},
		{
			name:  "R4-01 preserve strikethrough api route",
			input: "Fix ~~/api/v1/memos~~",
			want:  "Fix ~~/api/v1/memos~~",
		},
		{
			name:  "R4-01 preserve web URL with api route",
			input: "See https://example.com/api/v1/memos and **https://example.com/api/v1/memos**",
			want:  "See https://example.com/api/v1/memos and **https://example.com/api/v1/memos**",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if len(tc.forbid) > 0 && !ContainsHostPath(tc.input) {
				t.Errorf("ContainsHostPath(%q) = false, want true", tc.input)
			}
			if len(tc.forbid) == 0 && ContainsHostPath(tc.input) {
				t.Errorf("ContainsHostPath(%q) = true, want false", tc.input)
			}
			got := RedactHostPaths(tc.input)
			if tc.want != "" && got != tc.want {
				t.Errorf("RedactHostPaths(%q) = %q, want %q", tc.input, got, tc.want)
			}
			for _, f := range tc.forbid {
				if strings.Contains(got, f) {
					t.Errorf("RedactHostPaths(%q) = %q leaked %q", tc.input, got, f)
				}
			}
			if ContainsHostPath(got) {
				t.Errorf("ContainsHostPath(%q) remained true after RedactHostPaths", got)
			}
		})
	}

	// Verify Sorage projections apply RedactHostPaths across title, displayName,
	// projectDisplayName, description, body, and bodyPreview.
	for _, tc := range []struct {
		id     string
		data   string
		want   []string
		forbid []string
	}{
		{
			id:     "handoff.get",
			data:   `{"id":"h1","title":"Leak /Users/canary/secret/doc.md and Fix /api/v1/memos"}`,
			want:   []string{`"title":"Leak [path redacted] and Fix /api/v1/memos"`},
			forbid: []string{"/Users/", "canary", "secret"},
		},
		{
			id:     "handoff.get",
			data:   `{"id":"h-r303-quoted","title":"Fix \"/api/v1/memos at /Users/canary/secret.md\""}`,
			want:   []string{`"title":"Fix \"/api/v1/memos at [path redacted]\""`},
			forbid: []string{"/Users/", "canary", "secret.md"},
		},
		{
			id:     "handoff.get",
			data:   `{"id":"h-r303-query","title":"Fix /api/v1/memos?path=/Users/canary/secret.md"}`,
			want:   []string{`"title":"Fix /api/v1/memos?path=[path redacted]"`},
			forbid: []string{"/Users/", "canary", "secret.md"},
		},
		{
			id:     "project.get",
			data:   `{"project":{"id":"p1","slug":"alpha","displayName":"Fix /api/v1/memos","description":"Leak /Users/canary/secret/doc.md","status":"active"},"bindings":[]}`,
			want:   []string{`"displayName":"Fix /api/v1/memos"`, `"description":"Leak [path redacted]"`},
			forbid: []string{"/Users/", "canary"},
		},
		{
			id:     "memo.get",
			data:   `{"id":"m1","projectId":"p1","title":"Fix /api/v1/memos","body":"Leak /Users/canary/secret/doc.md","state":"open","rowVersion":1}`,
			want:   []string{`"title":"Fix /api/v1/memos"`, `"body":"Leak [path redacted]"`},
			forbid: []string{"/Users/", "canary"},
		},
		{
			id:     "memo.list",
			data:   `{"items":[{"id":"m1","projectId":"p1","title":"Leak /Users/canary/secret/doc.md","projectDisplayName":"See /Volumes/Disk/canary","bodyPreview":"Fix /api/v1/memos and file:///tmp/canary","state":"open","rowVersion":1}],"nextCursor":null}`,
			want:   []string{`"title":"Leak [path redacted]"`, `"projectDisplayName":"See [path redacted]"`, `"bodyPreview":"Fix /api/v1/memos and [path redacted]"`},
			forbid: []string{"/Users/", "/Volumes/", "file://", "/tmp/", "canary"},
		},
		{
			id:     "handoff.review_note.get",
			data:   `{"id":"rn-1","handoffId":"h1","authorKind":"project","authorProjectId":"p2","targetRevision":1,"body":"Fix /api/v1/memos (not C:\\Users\\canary\\doc.md)"}`,
			want:   []string{`"body":"Fix /api/v1/memos (not [path redacted])"`},
			forbid: []string{"canary", `C:\\Users`},
		},
		{
			id:     "memo.get",
			data:   `{"id":"m-r401","projectId":"p1","title":"Fix **/api/v1/memos** at **file://localhost/Users/canary/secret.md**","body":"See _file:///Users/canary/secret.md_ and ~~/Users/canary/secret.md~~ and https://example.com/api/v1/memos","state":"open","rowVersion":1}`,
			want:   []string{`"title":"Fix **/api/v1/memos** at **[path redacted]**"`, `"body":"See _[path redacted]_ and ~~[path redacted]~~ and https://example.com/api/v1/memos"`},
			forbid: []string{"file://", "localhost", "/Users/", "canary", "secret.md"},
		},
	} {
		t.Run("projection/"+tc.id, func(t *testing.T) {
			reg := ReadRegistration{Tool: domain.ToolSorage, ID: tc.id, Profile: ProfileSorage, Schemas: []string{sorageSchema}, Remote: true}
			got := readFixture(t, reg, `{"ok":true,"data":`+tc.data+`,"meta":{"requestId":"req-r203"}}`, nil)
			for _, remote := range []bool{false, true} {
				var raw []byte
				var err error
				if remote {
					raw, err = ProjectRemote(got)
				} else {
					raw, err = ProjectLocal(got)
				}
				if err != nil {
					t.Fatalf("remote=%t project %s: %v", remote, tc.id, err)
				}
				for _, w := range tc.want {
					if !strings.Contains(string(raw), w) {
						t.Errorf("remote=%t missing %q in %s", remote, w, raw)
					}
				}
				for _, f := range tc.forbid {
					if strings.Contains(string(raw), f) {
						t.Errorf("remote=%t leaked %q in %s", remote, f, raw)
					}
				}
			}
		})
	}
}

func TestRedactHostPathsLinearTimeOnRepeatedNonHostSlashes(t *testing.T) {
	// R4-02: 500+ KiB non-host repeated "?/" payload must complete in linear
	// time without quadratic pathEnd scanning and leave the text untouched.
	input := strings.Repeat("?/", 250000)
	start := time.Now()
	got := RedactHostPaths(input)
	elapsed := time.Since(start)
	if got != input {
		t.Fatalf("RedactHostPaths mutated non-host input (len=%d vs %d)", len(got), len(input))
	}
	if ContainsHostPath(input) {
		t.Fatal("ContainsHostPath returned true for repeated non-host '?/' input")
	}
	t.Logf("RedactHostPaths completed on %d-byte input in %v", len(input), elapsed)
}
