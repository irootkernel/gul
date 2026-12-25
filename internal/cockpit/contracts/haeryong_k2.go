package contracts

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/rootkernel/gul/internal/domain"
)

const (
	HaeryongSchemaPin      = "sha256:7ed7e3a166e51951c48f0f2fc1baad0cf1d136a6343cb3525cfdf14df13cd573"
	HaeryongManifestPin    = "sha256:5d165efd4e0d42688557bfbacdb6a25afd4443282b87c16e44978f2ff91c9c90"
	HaeryongSensitivityPin = "sha256:0925edb704cc6ae680b008ddf93ba22c900173c50bfd1976194215d173abe288"
	HaeryongManifestPath   = "/aquarium/v1/operations"
)

var (
	//go:embed haeryongk2/schema.json
	haeryongSchema string
	//go:embed haeryongk2/operation-manifest.json
	haeryongManifest string
	//go:embed haeryongk2/response-sensitivity.json
	haeryongSensitivity string
)

// HaeryongSensitivityBytes returns the pinned Gate K10 sensitivity policy JSON.
func HaeryongSensitivityBytes() []byte { return []byte(haeryongSensitivity) }

func HaeryongAPIPin() APIPin {
	return APIPin{Tool: domain.ToolHaeryong, Base: "/api/v1", ContractKind: "json-schema-2020-12",
		Envelope: string(ProfileHaeryong), ContractDigest: HaeryongSchemaPin, ManifestDigest: HaeryongManifestPin}
}

func HaeryongFiles() ContractFiles {
	return ContractFiles{Format: ContractSingle, Entrypoint: "schema.json",
		Files: []ContractFile{{Path: "schema.json", Bytes: []byte(haeryongSchema)}}}
}

func HaeryongManifestBytes() []byte { return []byte(haeryongManifest) }

var readHaeryongArtifact = sync.OnceValues(func() (Manifest, error) {
	if RawDigest([]byte(haeryongManifest)) != HaeryongManifestPin {
		return Manifest{}, ErrIncompatible
	}
	var manifest Manifest
	err := json.Unmarshal([]byte(haeryongManifest), &manifest)
	return manifest, err
})

// ClassifyHaeryongDiscoveryError uses the immutable static table even if
// discovery could not fetch an upstream manifest.
func ClassifyHaeryongDiscoveryError(status int, raw []byte) (RemoteError, bool) {
	manifest, err := readHaeryongArtifact()
	if err != nil {
		return RemoteError{}, false
	}
	return ClassifyServiceError(ProfileHaeryong, manifest.Errors, status, raw)
}

// The K2 schema publishes selected definitions. Bind the definitions Gul's
// adapter consumes and use the manifest's body/response kinds for all routes.
var haeryongDefinitions = map[string]struct{ request, response string }{
	"library-projects":             {response: "query_project_list"},
	"library-documents":            {response: "query_document_list"},
	"library-document":             {response: "query_document"},
	"library-versions":             {response: "query_version_list"},
	"library-version":              {response: "query_version"},
	"library-files":                {response: "query_file_list"},
	"library-file":                 {response: "query_file"}, // JSON directory or symlink metadata.
	"library-search":               {response: "search_response"},
	"library-annotations":          {response: "annotation_page"},
	"library-review":               {response: "review_view"},
	"library-revisit":              {response: "revisit_view"},
	"get-configuration":            {response: "configuration_view"},
	"post-uploads":                 {request: "upload_create", response: "upload_detail"},
	"get-uploads-id":               {response: "upload_detail"},
	"post-imports":                 {request: "import_request"},
	"get-trash":                    {response: "trash_page"},
	"lifecycle-plan-create":        {request: "lifecycle_plan_request", response: "lifecycle_plan_page"},
	"get-lifecycle-plans-id":       {response: "lifecycle_plan_page"},
	"lifecycle-plan-commit":        {request: "lifecycle_commit_request", response: "lifecycle_result"},
	"get-annotations-id":           {response: "annotation_view"},
	"post-versions-id-annotations": {response: "annotation_view"},
	"patch-annotations-id":         {response: "annotation_view"},
	"delete-annotations-id":        {response: "annotation_view"},
}

var haeryongImportReceipt = json.RawMessage(`{"oneOf":[{"$ref":"#/$defs/import_accepted"},{"$ref":"#/$defs/import_deduplicated"}]}`)
var haeryongCompleteUpload = json.RawMessage(`{"type":"object","required":["checkpoint"],"properties":{"checkpoint":{"$ref":"#/$defs/checkpoint"}},"additionalProperties":false}`)

func haeryongDefinition(name string) json.RawMessage {
	if name == "" {
		return nil
	}
	return json.RawMessage(`{"$ref":"#/$defs/` + name + `"}`)
}

var loadHaeryongContract = sync.OnceValues(func() (ManifestContract, error) {
	pin := HaeryongAPIPin()
	digest, err := ContractDigest(HaeryongFiles())
	if err != nil || digest != pin.ContractDigest {
		return ManifestContract{}, fmt.Errorf("%w: embedded Haeryong K2 pin", ErrIncompatible)
	}
	// K2 publishes a definitions-only schema. The independently pinned
	// manifest supplies the routes and stream media types.
	manifest, err := readHaeryongArtifact()
	if err != nil {
		return ManifestContract{}, err
	}
	if len(manifest.Operations) == 0 || len(manifest.Errors) == 0 {
		return ManifestContract{}, ErrIncompatible
	}
	if err := verifyHaeryongSensitivity([]byte(haeryongSensitivity)); err != nil {
		return ManifestContract{}, err
	}
	index := ManifestContract{Tool: pin.Tool, Base: pin.Base, Kind: pin.ContractKind, Document: json.RawMessage(haeryongSchema)}
	for _, op := range manifest.Operations {
		if op.Method == "" {
			continue
		}
		defs := haeryongDefinitions[op.ID]
		binding := ContractOperation{Method: op.Method, Path: op.Path, OperationID: op.ID,
			Response: op.Response, ResponseSchema: haeryongDefinition(defs.response)}
		if defs.request != "" {
			binding.Requests = map[string]RequestMedia{"application/json": {Schema: haeryongDefinition(defs.request)}}
		}
		switch op.ID {
		case "post-imports":
			binding.ResponseSchema = haeryongImportReceipt
		case "post-uploads-id-complete":
			binding.Requests = map[string]RequestMedia{"application/json": {Schema: haeryongCompleteUpload}}
		}
		if op.Shape != nil {
			shape := json.RawMessage(`{"type":"object"}`)
			if op.Shape.ContentType == "application/octet-stream" {
				shape = json.RawMessage(`{"type":"string","contentEncoding":"binary"}`)
			}
			binding.Requests = map[string]RequestMedia{op.Shape.ContentType: {Schema: shape}}
		}
		index.Operations = append(index.Operations, binding)
	}
	if _, err := ReadManifest([]byte(haeryongManifest), index); err != nil {
		return ManifestContract{}, err
	}
	return index, nil
})

type haeryongSensitivityDoc struct {
	Schema            string   `json:"schema"`
	Unlisted          string   `json:"unlisted"`
	RemoteErrorFields []string `json:"remote_error_fields"`
}

var readHaeryongSensitivity = sync.OnceValues(func() (haeryongSensitivityDoc, error) {
	raw := []byte(haeryongSensitivity)
	if RawDigest(raw) != HaeryongSensitivityPin {
		return haeryongSensitivityDoc{}, ErrIncompatible
	}
	var doc haeryongSensitivityDoc
	if err := json.Unmarshal(raw, &doc); err != nil {
		return haeryongSensitivityDoc{}, ErrIncompatible
	}
	if doc.Schema != "haeryong.response-sensitivity/v1" || doc.Unlisted != "deny" ||
		!slices.Equal(doc.RemoteErrorFields, []string{"code", "class", "retryable"}) {
		return haeryongSensitivityDoc{}, ErrIncompatible
	}
	return doc, nil
})

func verifyHaeryongSensitivity(raw []byte) error {
	if RawDigest(raw) != HaeryongSensitivityPin {
		return ErrIncompatible
	}
	var doc haeryongSensitivityDoc
	if err := json.Unmarshal(raw, &doc); err != nil {
		return ErrIncompatible
	}
	if doc.Schema != "haeryong.response-sensitivity/v1" || doc.Unlisted != "deny" ||
		!slices.Equal(doc.RemoteErrorFields, []string{"code", "class", "retryable"}) {
		return ErrIncompatible
	}
	return nil
}

// HaeryongRemoteErrorFields returns the pinned remote-safe error allowlist.
func HaeryongRemoteErrorFields() ([]string, error) {
	doc, err := readHaeryongSensitivity()
	if err != nil {
		return nil, err
	}
	return slices.Clone(doc.RemoteErrorFields), nil
}

// HaeryongContract returns an independent copy of the verified K2 route index.
func HaeryongContract() (ManifestContract, error) {
	index, err := loadHaeryongContract()
	if err != nil {
		return ManifestContract{}, err
	}
	index.Document = json.RawMessage(haeryongSchema)
	original := index.Operations
	index.Operations = make([]ContractOperation, len(original))
	for i, op := range original {
		if op.Requests != nil {
			requests := make(map[string]RequestMedia, len(op.Requests))
			for media, req := range op.Requests {
				requests[media] = RequestMedia{Schema: append(json.RawMessage(nil), req.Schema...)}
			}
			op.Requests = requests
		}
		op.ResponseSchema = append(json.RawMessage(nil), op.ResponseSchema...)
		index.Operations[i] = op
	}
	return index, nil
}

func haeryongEnvelope(doc object, status int) (data any, rejection object, ok bool) {
	if strings.TrimSpace(textField(doc, "request_id")) == "" {
		return nil, nil, false
	}
	data, hasData := doc["data"]
	if status == 0 {
		// DecodeRead is also used for already-read successful documents.
		status = 200
	}
	if native, present := doc["error"]; present {
		rejection, ok = native.(object)
		return nil, rejection, ok && data == nil && status >= 400
	}
	return data, nil, hasData && data != nil && status >= 200 && status < 300
}

// Matches the pinned Gate K8 $defs.error (4-field with object details) as well
// as EPIC-012 manager 3-field error envelopes ({code, message, retryable} without details).
func validHaeryongError(doc object) bool {
	code, codeOK := doc["code"].(string)
	_, messageOK := doc["message"].(string)
	_, retryOK := doc["retryable"].(bool)
	if !codeOK || code == "" || !messageOK || !retryOK {
		return false
	}
	if len(doc) == 3 {
		_, hasDetails := doc["details"]
		return !hasDetails
	}
	if len(doc) == 4 {
		_, detailsOK := doc["details"].(object)
		return detailsOK
	}
	return false
}

// DecodeHaeryongData decodes the successful JSON shape. Callers bypass this
// for HEAD, bodyless statuses and manifest-declared response streams.
func DecodeHaeryongData(status int, raw []byte, dest any) error {
	doc, err := jsonObject(raw)
	if err != nil {
		return err
	}
	data, rejection, ok := haeryongEnvelope(doc, status)
	if !ok || rejection != nil {
		return ErrIncompatible
	}
	return json.Unmarshal(rawJSON(data), dest)
}

// HaeryongConsoleData retains JSON numbers for typed projection and canonical hashing.
func HaeryongConsoleData(status int, raw []byte) (map[string]any, error) {
	doc, err := jsonObject(raw)
	if err != nil {
		return nil, err
	}
	val, rejection, ok := haeryongEnvelope(doc, status)
	data, objectOK := val.(object)
	if !ok || rejection != nil || !objectOK {
		return nil, ErrIncompatible
	}
	return data, nil
}
