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

// The Sorage contract pins the embedded OpenAPI 3.1 contract and operation
// manifest (re-pinned in Gate K9 / E33-T1 to Sorage EPIC-027 commit 62c7f270,
// retiring session.exchange, handoff.upload, and handoff.revise.upload under
// Sorage ADR-0043 Path A; 71 operations, 39 remote:true, 76 errors).
const (
	SorageContractPin  = "sha256:1ff2e45ea03e3cd4fd45b25ff4851ca971905fad74c7dc6d1bd56f8a7ff88b3a"
	SorageManifestPin  = "sha256:5644910baa010837319ebb32a2a210182fa54da79a061eba766bc9e99dbe7d27"
	SorageBase         = "/api/v1"
	SorageKind         = "openapi-3.1"
	SorageManifestPath = "/aquarium/v1/operations"
)

var (
	//go:embed sorage/openapi-v1.json
	sorageOpenAPI string
	//go:embed sorage/aquarium-operations.json
	sorageManifest string
)

// SorageReadIDs lists the fourteen admitted read-only Sorage /api/v1 operations
// eligible for the browser read budget (excludes read_with_effect handoff.content
// and all mutations).
var SorageReadIDs = []string{
	"runtime.identity",
	"runtime.changes",
	"project.list",
	"project.get",
	"handoff.list",
	"handoff.get",
	"handoff.artifact",
	"handoff.review_note.get",
	"handoff.events",
	"memo.list",
	"memo.get",
	"channel.list",
	"channel.get",
	"channel.messages",
}

// SorageChangesPollEvent is the visibility-gated Watch poll source for Sorage
// per-domain change markers (Gate K6 / E29-T1).
var SorageChangesPollEvent = EventSource{
	Mode:      "poll",
	Scope:     "tool",
	Operation: "runtime.changes",
	Marker:    "data.marker",
}

func SorageAPIPin() APIPin {
	return APIPin{
		Tool:           domain.ToolSorage,
		Base:           SorageBase,
		ContractKind:   SorageKind,
		Envelope:       string(ProfileSorage),
		ContractDigest: SorageContractPin,
		ManifestDigest: SorageManifestPin,
	}
}

func SorageFiles() ContractFiles {
	return ContractFiles{
		Format:     ContractSingle,
		Entrypoint: "openapi-v1.json",
		Files:      []ContractFile{{Path: "openapi-v1.json", Bytes: []byte(sorageOpenAPI)}},
	}
}

func SorageManifestBytes() []byte { return []byte(sorageManifest) }

var readSorageManifest = sync.OnceValues(func() (Manifest, error) {
	if RawDigest([]byte(sorageManifest)) != SorageManifestPin {
		return Manifest{}, ErrIncompatible
	}
	var manifest Manifest
	err := json.Unmarshal([]byte(sorageManifest), &manifest)
	return manifest, err
})

// ClassifySorageError classifies a Sorage /api/v1 error body against the pinned
// static error table. Native message, details and recovery never cross the
// remote boundary.
func ClassifySorageError(status int, raw []byte) (RemoteError, bool) {
	manifest, err := readSorageManifest()
	if err != nil {
		return RemoteError{}, false
	}
	return ClassifyServiceError(ProfileSorage, manifest.Errors, status, raw)
}

type openAPIDocument struct {
	Paths map[string]map[string]json.RawMessage `json:"paths"`
}

type openAPIOperation struct {
	OperationID string              `json:"operationId"`
	RequestBody *openAPIRequestBody `json:"requestBody"`
	Responses   map[string]struct {
		Content map[string]json.RawMessage `json:"content"`
	} `json:"responses"`
}

type openAPIRequestBody struct {
	Content map[string]struct {
		Schema json.RawMessage `json:"schema"`
	} `json:"content"`
}

func schemaVariantName(raw json.RawMessage) string {
	var refDoc struct {
		Ref string `json:"$ref"`
	}
	if json.Unmarshal(raw, &refDoc) != nil {
		return ""
	}
	name, ok := strings.CutPrefix(refDoc.Ref, "#/components/schemas/")
	if !ok || name == "" || strings.Contains(name, "/") {
		return ""
	}
	return name
}

func openAPIRequestMedia(rawSchema json.RawMessage) RequestMedia {
	rm := RequestMedia{Schema: append(json.RawMessage(nil), rawSchema...)}
	if name := schemaVariantName(rawSchema); name != "" {
		rm.Variants = map[string]json.RawMessage{
			name: append(json.RawMessage(nil), rawSchema...),
		}
		return rm
	}
	var union struct {
		OneOf []json.RawMessage `json:"oneOf"`
	}
	if json.Unmarshal(rawSchema, &union) == nil && len(union.OneOf) > 0 {
		variants := make(map[string]json.RawMessage, len(union.OneOf))
		for _, item := range union.OneOf {
			if name := schemaVariantName(item); name != "" {
				variants[name] = append(json.RawMessage(nil), item...)
			}
		}
		if len(variants) > 0 {
			rm.Variants = variants
		}
	}
	return rm
}

func openAPIResponseKind(op openAPIOperation) string {
	var hasJSON, hasStream bool
	for code, resp := range op.Responses {
		if !strings.HasPrefix(code, "2") {
			continue
		}
		for mediaType := range resp.Content {
			switch normalizedMedia(mediaType) {
			case "application/octet-stream":
				hasStream = true
			case "application/json":
				hasJSON = true
			}
		}
	}
	switch {
	case hasStream:
		return "stream"
	case hasJSON:
		return "json"
	default:
		return ""
	}
}

var openAPIHTTPMethods = []string{"get", "put", "post", "delete", "options", "head", "patch", "trace"}

var loadSorageContract = sync.OnceValues(func() (ManifestContract, error) {
	pin := SorageAPIPin()
	digest, err := ContractDigest(SorageFiles())
	if err != nil || digest != pin.ContractDigest {
		return ManifestContract{}, fmt.Errorf("%w: embedded Sorage OpenAPI contract pin", ErrIncompatible)
	}
	manifest, err := readSorageManifest()
	if err != nil {
		return ManifestContract{}, err
	}
	if len(manifest.Operations) != 71 || len(manifest.Errors) != 76 {
		return ManifestContract{}, fmt.Errorf("%w: unexpected Sorage manifest size", ErrIncompatible)
	}
	var doc openAPIDocument
	if err := json.Unmarshal([]byte(sorageOpenAPI), &doc); err != nil {
		return ManifestContract{}, fmt.Errorf("%w: parse Sorage OpenAPI document", ErrIncompatible)
	}
	index := ManifestContract{
		Tool:     pin.Tool,
		Base:     pin.Base,
		Kind:     pin.ContractKind,
		Document: json.RawMessage(sorageOpenAPI),
	}
	paths := make([]string, 0, len(doc.Paths))
	for p := range doc.Paths {
		paths = append(paths, p)
	}
	slices.Sort(paths)
	for _, p := range paths {
		item := doc.Paths[p]
		for _, m := range openAPIHTTPMethods {
			rawOp, exists := item[m]
			if !exists {
				continue
			}
			var oa openAPIOperation
			if err := json.Unmarshal(rawOp, &oa); err != nil || oa.OperationID == "" {
				return ManifestContract{}, fmt.Errorf("%w: invalid Sorage OpenAPI operation %s %s", ErrIncompatible, m, p)
			}
			op := ContractOperation{
				Method:      strings.ToUpper(m),
				Path:        p,
				OperationID: oa.OperationID,
				Response:    openAPIResponseKind(oa),
			}
			if oa.RequestBody != nil && len(oa.RequestBody.Content) > 0 {
				reqs := make(map[string]RequestMedia, len(oa.RequestBody.Content))
				for mediaType, mediaObj := range oa.RequestBody.Content {
					if len(mediaObj.Schema) == 0 {
						continue
					}
					reqs[mediaType] = openAPIRequestMedia(mediaObj.Schema)
				}
				if len(reqs) > 0 {
					op.Requests = reqs
				}
			}
			index.Operations = append(index.Operations, op)
		}
	}
	if _, err := ReadManifest([]byte(sorageManifest), index); err != nil {
		return ManifestContract{}, err
	}
	return index, nil
})

// SorageContract returns an independent copy of the verified Sorage K6
// OpenAPI 3.1 route index.
func SorageContract() (ManifestContract, error) {
	index, err := loadSorageContract()
	if err != nil {
		return ManifestContract{}, err
	}
	index.Document = json.RawMessage(sorageOpenAPI)
	original := index.Operations
	index.Operations = make([]ContractOperation, len(original))
	for i, op := range original {
		op.ResponseSchema = append(json.RawMessage(nil), op.ResponseSchema...)
		if op.Requests != nil {
			reqs := make(map[string]RequestMedia, len(op.Requests))
			for k, v := range op.Requests {
				cp := RequestMedia{Schema: append(json.RawMessage(nil), v.Schema...)}
				if v.Variants != nil {
					cp.Variants = make(map[string]json.RawMessage, len(v.Variants))
					for vk, vv := range v.Variants {
						cp.Variants[vk] = append(json.RawMessage(nil), vv...)
					}
				}
				reqs[k] = cp
			}
			op.Requests = reqs
		}
		index.Operations[i] = op
	}
	return index, nil
}

func cloneManifest(m Manifest) Manifest {
	out := Manifest{
		Schema:     m.Schema,
		Tool:       m.Tool,
		API:        m.API,
		Operations: make([]Operation, len(m.Operations)),
		Errors:     make([]ErrorEntry, len(m.Errors)),
	}
	for i, op := range m.Operations {
		if op.Remote != nil {
			v := *op.Remote
			op.Remote = &v
		}
		if op.Shape != nil {
			s := *op.Shape
			op.Shape = &s
		}
		if op.Confirm != nil {
			c := *op.Confirm
			op.Confirm = &c
		}
		op.Effects = slices.Clone(op.Effects)
		op.Preconditions = slices.Clone(op.Preconditions)
		op.RequestHeaders = slices.Clone(op.RequestHeaders)
		op.ResponseHeaders = slices.Clone(op.ResponseHeaders)
		out.Operations[i] = op
	}
	for i, entry := range m.Errors {
		if entry.HTTPStatus != nil {
			v := *entry.HTTPStatus
			entry.HTTPStatus = &v
		}
		if entry.ExitCode != nil {
			v := *entry.ExitCode
			entry.ExitCode = &v
		}
		if entry.Retryable != nil {
			v := *entry.Retryable
			entry.Retryable = &v
		}
		out.Errors[i] = entry
	}
	return out
}

// SorageManifest returns an independent copy of the verified embedded Sorage K6 manifest.
func SorageManifest() (Manifest, error) {
	if _, err := loadSorageContract(); err != nil {
		return Manifest{}, err
	}
	manifest, err := readSorageManifest()
	if err != nil {
		return Manifest{}, err
	}
	return cloneManifest(manifest), nil
}

// SorageAdmittedOperationIDs lists the 37 Sorage Gate K6 operations admitted
// by Gul in E29 (excluding local_only operations, retired Item 14
// handoff.revise.* routes, Channel writes/wait/ack, and all other unbound routes).
var SorageAdmittedOperationIDs = []string{
	// Admitted reads (14)
	"runtime.identity",
	"runtime.changes",
	"project.list",
	"project.get",
	"handoff.list",
	"handoff.get",
	"handoff.artifact",
	"handoff.review_note.get",
	"handoff.events",
	"memo.list",
	"memo.get",
	"channel.list",
	"channel.get",
	"channel.messages",
	// read_with_effect download (1)
	"handoff.content",
	// Handoff actions (7)
	"handoff.accept",
	"handoff.decline",
	"handoff.pin",
	"handoff.unpin",
	"handoff.archive",
	"handoff.unarchive",
	"handoff.deletion_request",
	// Memo actions (5)
	"memo.add",
	"memo.update",
	"memo.done",
	"memo.dismiss",
	"memo.reopen",
	// Destructive Handoff mutations (3)
	"handoff.deletion_approve",
	"handoff.deletion_reject",
	"handoff.review_note.remove",
	// Admin config (7)
	"config.update",
	"runtime.reload",
	"runtime.restart",
	"backup.enable",
	"backup.disable",
	"backup.enable_push",
	"backup.disable_push",
}

var sorageAdmittedOps = sync.OnceValue(func() map[string]struct{} {
	manifest, err := SorageManifest()
	if err != nil {
		return nil
	}
	allow := make(map[string]struct{}, len(SorageAdmittedOperationIDs))
	for _, id := range SorageAdmittedOperationIDs {
		allow[id] = struct{}{}
	}
	ops := make(map[string]struct{}, len(SorageAdmittedOperationIDs))
	for _, op := range manifest.Operations {
		if _, ok := allow[op.ID]; ok && op.Class != "local_only" && op.Method != "" {
			ops[op.ID] = struct{}{}
		}
	}
	return ops
})

// SorageAdmittedOperation reports whether id is a statically admitted Sorage
// K6 operation (excluding local_only, retired Item 14 handoff.revise.*,
// Channel writes/wait/ack, and all other unbound operation IDs).
func SorageAdmittedOperation(id string) bool {
	_, ok := sorageAdmittedOps()[id]
	return ok
}
