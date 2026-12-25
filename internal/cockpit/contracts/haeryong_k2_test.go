package contracts

import (
	"encoding/json"
	"fmt"
	"testing"
)

func TestHaeryongK2ContractAndErrors(t *testing.T) {
	index, err := HaeryongContract()
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := ReadManifest(HaeryongManifestBytes(), index)
	if err != nil || len(manifest.Operations) != 223 || len(manifest.Operations) != len(index.Operations) || len(manifest.Errors) != 40 {
		t.Fatalf("K8 index %d, operations %d, errors %d: %v", len(index.Operations), len(manifest.Operations), len(manifest.Errors), err)
	}
	managerCount := 0
	for _, op := range manifest.Operations {
		if op.ID == "post-local-v1-manager-mcp-tool" {
			if op.Class != "local_only" || op.Remote == nil || *op.Remote {
				t.Fatalf("mcp-tool op must stay local_only and non-remote: %+v", op)
			}
			managerCount++
		} else if len(op.Path) >= len("/api/v1/manager/") && op.Path[:len("/api/v1/manager/")] == "/api/v1/manager/" {
			if op.Remote == nil || *op.Remote {
				t.Fatalf("EPIC-012 manager op %s must have remote=false: %+v", op.ID, op)
			}
			managerCount++
		}
	}
	if managerCount != 20 {
		t.Fatalf("expected 20 EPIC-012 manager ops in Gate K8 manifest, got %d", managerCount)
	}
	if got := RawDigest(HaeryongSensitivityBytes()); got != HaeryongSensitivityPin {
		t.Fatalf("sensitivity digest %s, want %s", got, HaeryongSensitivityPin)
	}
	operations := make(map[string]ContractOperation, len(index.Operations))
	for _, row := range index.Operations {
		operations[row.OperationID] = row
	}
	if row := operations["library-projects"]; row.Response != "json" ||
		string(row.ResponseSchema) != `{"$ref":"#/$defs/query_project_list"}` {
		t.Fatalf("projects response binding: %+v", row)
	}
	for _, pair := range []struct{ id, media string }{
		{"context-create", "application/json"},
		{"upload-entry-put", "application/octet-stream"},
	} {
		if len(operations[pair.id].Requests[pair.media].Schema) == 0 {
			t.Fatalf("missing K2 request media %s for %s", pair.media, pair.id)
		}
	}
	for _, entry := range manifest.Errors {
		t.Run(entry.Code, func(t *testing.T) {
			wire, _ := json.Marshal(map[string]any{"code": entry.Code, "retryable": entry.Retryable,
				"message": "/Volumes/PRIVATE_K2", "details": map[string]string{"path": "/Users/PRIVATE_K2"}})
			for _, data := range []string{"", `,"data":null`} {
				raw := []byte(fmt.Sprintf(`{"request_id":"k2","error":%s%s}`, wire, data))
				got, ok := ClassifyServiceError(ProfileHaeryong, manifest.Errors, *entry.HTTPStatus, raw)
				want := RemoteError{Code: entry.Code, Class: entry.ActionClass, Retryable: *entry.Retryable}
				if !ok || got != want {
					t.Fatalf("HTTP %d: got %+v, want %+v", *entry.HTTPStatus, got, want)
				}
			}
			bad := []byte(fmt.Sprintf(`{"request_id":"k2","error":%s,"data":{}}`, wire))
			if got, ok := ClassifyServiceError(ProfileHaeryong, manifest.Errors, *entry.HTTPStatus, bad); ok {
				t.Fatalf("accepted mixed envelope: %+v", got)
			}
		})
	}
}

func TestHaeryongK2MalformedErrorIsNeverRetryable(t *testing.T) {
	index, err := HaeryongContract()
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := ReadManifest(HaeryongManifestBytes(), index)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		status int
		native string
		want   RemoteError
	}{
		{"manager 3-field NOT_FOUND", 404, `{"code":"NOT_FOUND","message":"record not found","retryable":false}`,
			RemoteError{Code: "NOT_FOUND", Class: ActionTargetMissing, Retryable: false}},
		{"manager 3-field FEATURE_NOT_READY", 503, `{"code":"FEATURE_NOT_READY","message":"feature not ready","retryable":false}`,
			RemoteError{Code: "FEATURE_NOT_READY", Class: ActionUnavailable, Retryable: false}},
		{"manager 3-field RATE_LIMITED", 429, `{"code":"RATE_LIMITED","message":"limit","retryable":true}`,
			RemoteError{Code: "RATE_LIMITED", Class: ActionRetry, Retryable: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := []byte(`{"request_id":"k8","error":` + tc.native + `}`)
			got, ok := ClassifyServiceError(ProfileHaeryong, manifest.Errors, tc.status, raw)
			if !ok || got != tc.want {
				t.Fatalf("3-field error: got %+v (%t), want %+v", got, ok, tc.want)
			}
		})
	}
	for _, tc := range []struct{ name, native string }{
		{"missing message", `{"code":"RATE_LIMITED","retryable":true,"details":{}}`},
		{"null details", `{"code":"RATE_LIMITED","message":"limit","retryable":true,"details":null}`},
		{"missing retryable", `{"code":"RATE_LIMITED","message":"limit","details":{}}`},
		{"wrong code type", `{"code":7,"message":"limit","retryable":true,"details":{}}`},
		{"wrong message type", `{"code":"RATE_LIMITED","message":null,"retryable":true,"details":{}}`},
		{"wrong retryable type", `{"code":"RATE_LIMITED","message":"limit","retryable":"true","details":{}}`},
		{"wrong details type", `{"code":"RATE_LIMITED","message":"limit","retryable":true,"details":[]}`},
		{"undeclared field with details", `{"code":"RATE_LIMITED","message":"limit","retryable":true,"details":{},"extra":1}`},
		{"undeclared field without details", `{"code":"RATE_LIMITED","message":"limit","retryable":true,"extra":1}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := []byte(`{"request_id":"k2","data":null,"error":` + tc.native + `}`)
			if got, ok := ClassifyServiceError(ProfileHaeryong, manifest.Errors, 429, raw); !ok || got != unknownToolError() {
				t.Fatalf("malformed error gained producer authority: %+v (%t)", got, ok)
			}
		})
	}
}

func TestHaeryongPanelClosedDefinitions(t *testing.T) {
	const id = "10000000-0000-0000-0000-000000000001"
	known := []struct{ name, raw string }{
		{"import_accepted", fmt.Sprintf(`{"operation_id":%q,"job_id":%q,"context_refs":[]}`, id, id)},
		{"import_deduplicated", fmt.Sprintf(`{"document_id":%q,"version_id":%q,"context_refs":[]}`, id, id)},
		{"checkpoint", fmt.Sprintf(`{"generation":1,"inventory_sha256":%q,"accepted_bytes":"0","complete_input":true}`,
			"0000000000000000000000000000000000000000000000000000000000000000")},
	}
	for _, pair := range known {
		doc, err := RequestObject([]byte(pair.raw))
		if err != nil || !ValidateHaeryongDefinition(pair.name, doc) {
			t.Fatalf("%s rejected its pinned shape", pair.name)
		}
		if pair.name == "checkpoint" && !ValidateHaeryongPanelRequest("post-uploads-id-complete", object{"checkpoint": doc}) {
			t.Fatal("complete request did not bind checkpoint")
		}
		doc["extra"] = true
		if ValidateHaeryongDefinition(pair.name, doc) ||
			pair.name == "checkpoint" && ValidateHaeryongPanelRequest("post-uploads-id-complete", object{"checkpoint": doc}) {
			t.Fatalf("%s accepted extra field", pair.name)
		}
	}
	for _, kind := range []string{"annotation_value", "annotation_revision", "unknown"} {
		doc, _ := RequestObject(fmt.Appendf(nil, `{"kind":%q,"id":"annotation","version_id":null,"page_path":null,"region_id":null,"revision":0,"source_document_id":null,"resolution":null}`, kind))
		if ValidateHaeryongDefinition("lifecycle_impact_item", doc) != (kind != "unknown") {
			t.Fatalf("unexpected impact kind decision for %s", kind)
		}
		doc["extra"] = true
		if ValidateHaeryongDefinition("lifecycle_impact_item", doc) {
			t.Fatal("impact kind exception changed closed object validation")
		}
	}
	index, err := HaeryongContract()
	if err != nil {
		t.Fatal(err)
	}
	if RawDigest(index.Document) != HaeryongSchemaPin || RawDigest(HaeryongManifestBytes()) != HaeryongManifestPin ||
		RawDigest(HaeryongSensitivityBytes()) != HaeryongSensitivityPin {
		t.Fatal("runtime validation replaced an embedded pin")
	}
	const digest64 = "0000000000000000000000000000000000000000000000000000000000000000"
	draft, err := RequestObject([]byte(fmt.Sprintf(`{"draft_id":%q,"project_id":%q,"document_id":%q,"base_version_id":null,"job_id":%q,"state":"ready","intent":"draft","revision":1,"created_at":"2026-12-01T00:00:00Z","updated_at":"2026-12-01T00:00:00Z","payload_sha256":%q,"metadata_sha256":%q,"published_version_id":null,"failure_reason":null,"etag":"\"draft-1\"","title":"Draft title","default_page":"index.html"}`,
		id, id, id, id, digest64, digest64)))
	if err != nil || !ValidateHaeryongDefinition("draft_view", draft) {
		t.Fatalf("K10 draft_view with title and default_page rejected: %v", err)
	}
	bootstrap, err := RequestObject([]byte(fmt.Sprintf(`{"version_id":%q,"viewer_profile":"html_js_v1","default_page":"index.html","selected_page":"index.html","requested_page":null,"navigation_path":"index.html","files_url":"/api/v1/versions/%s/files","selected_file_url":null,"delivery":"single_port_opaque_sandbox","renderer_available":true}`,
		id, id)))
	if err != nil || !ValidateHaeryongDefinition("render_bootstrap", bootstrap) {
		t.Fatalf("K10 render_bootstrap with single_port_opaque_sandbox rejected: %v", err)
	}
}
