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
	if err != nil || len(manifest.Operations) == 0 || len(manifest.Operations) != len(index.Operations) || len(manifest.Errors) == 0 {
		t.Fatalf("K10 index %d, operations %d, errors %d: %v", len(index.Operations), len(manifest.Operations), len(manifest.Errors), err)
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
	for _, tc := range []struct{ name, native string }{
		{"missing message", `{"code":"RATE_LIMITED","retryable":true,"details":{}}`},
		{"missing details", `{"code":"RATE_LIMITED","message":"limit","retryable":true}`},
		{"missing retryable", `{"code":"RATE_LIMITED","message":"limit","details":{}}`},
		{"wrong code type", `{"code":7,"message":"limit","retryable":true,"details":{}}`},
		{"wrong message type", `{"code":"RATE_LIMITED","message":null,"retryable":true,"details":{}}`},
		{"wrong retryable type", `{"code":"RATE_LIMITED","message":"limit","retryable":"true","details":{}}`},
		{"wrong details type", `{"code":"RATE_LIMITED","message":"limit","retryable":true,"details":[]}`},
		{"undeclared field", `{"code":"RATE_LIMITED","message":"limit","retryable":true,"details":{},"extra":1}`},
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
