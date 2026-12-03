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
	if err != nil || len(manifest.Operations) != 202 || len(index.Operations) != 202 || len(manifest.Errors) != 40 {
		t.Fatalf("K2 index %d, operations %d, errors %d: %v", len(index.Operations), len(manifest.Operations), len(manifest.Errors), err)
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
