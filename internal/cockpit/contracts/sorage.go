package contracts

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"

	"github.com/rootkernel/gul/internal/domain"
)

// The Sorage v0.1.6 contract pins the embedded /api/v1 schema and operation
// manifest bytes for the interim E28 adapter (replaced by live Describe +
// manifest discovery in E29-T1 / Sorage EPIC-026).
const (
	SorageV016ContractPin = "sha256:f9c0b9549c417042f67b59ce7303466a38a4d71114d633e68a50d37a2219cfb4"
	SorageV016ManifestPin = "sha256:5c4cda7a3087e61b4f4544c9a85e6708c3abe6bffabbc69925d34c332ccbaa86"
	SorageV016Base        = "/api/v1"
	SorageV016Kind        = "json-schema-2020-12"
)

var (
	//go:embed sorage/contract.json
	sorageV016Contract string
	//go:embed sorage/operation-manifest.json
	sorageV016Manifest string
)

// SorageReadIDs lists the ten admitted read-only Sorage /api/v1 operations
// eligible for the browser read budget (excludes read_with_effect handoff.content
// and all mutations).
var SorageReadIDs = []string{
	"runtime.identity",
	"project.list",
	"project.get",
	"handoff.list",
	"handoff.get",
	"handoff.artifact",
	"handoff.review_note.get",
	"handoff.events",
	"memo.list",
	"memo.get",
}

// SorageHandoffsPollEvent is the visibility-gated Watch poll source for Sorage
// Handoffs (Aquarium Interface Set §4.2, E28-T1).
var SorageHandoffsPollEvent = EventSource{
	Mode:      "poll",
	Scope:     "tool",
	Operation: "handoff.list",
	Marker:    "updatedSince",
}

func SorageV016APIPin() APIPin {
	return APIPin{
		Tool:           domain.ToolSorage,
		Base:           SorageV016Base,
		ContractKind:   SorageV016Kind,
		Envelope:       string(ProfileSorage),
		ContractDigest: SorageV016ContractPin,
		ManifestDigest: SorageV016ManifestPin,
	}
}

func SorageV016Files() ContractFiles {
	return ContractFiles{
		Format:     ContractSingle,
		Entrypoint: "contract.json",
		Files:      []ContractFile{{Path: "contract.json", Bytes: []byte(sorageV016Contract)}},
	}
}

func SorageV016ManifestBytes() []byte { return []byte(sorageV016Manifest) }

var readSorageV016Manifest = sync.OnceValues(func() (Manifest, error) {
	if RawDigest([]byte(sorageV016Manifest)) != SorageV016ManifestPin {
		return Manifest{}, ErrIncompatible
	}
	var manifest Manifest
	err := json.Unmarshal([]byte(sorageV016Manifest), &manifest)
	return manifest, err
})

// ClassifySorageError classifies a Sorage /api/v1 error body against the pinned
// static error table. Native message, details and recovery never cross the
// remote boundary.
func ClassifySorageError(status int, raw []byte) (RemoteError, bool) {
	manifest, err := readSorageV016Manifest()
	if err != nil {
		return RemoteError{}, false
	}
	return ClassifyServiceError(ProfileSorage, manifest.Errors, status, raw)
}

var loadSorageV016Contract = sync.OnceValues(func() (ManifestContract, error) {
	pin := SorageV016APIPin()
	digest, err := ContractDigest(SorageV016Files())
	if err != nil || digest != pin.ContractDigest {
		return ManifestContract{}, fmt.Errorf("%w: embedded Sorage v0.1.6 contract pin", ErrIncompatible)
	}
	manifest, err := readSorageV016Manifest()
	if err != nil {
		return ManifestContract{}, err
	}
	index := ManifestContract{
		Tool:     pin.Tool,
		Base:     pin.Base,
		Kind:     pin.ContractKind,
		Document: json.RawMessage(sorageV016Contract),
	}
	seenRoute := map[string]bool{}
	for _, op := range manifest.Operations {
		if op.Method == "" {
			continue
		}
		key := op.Method + " " + op.Path
		if seenRoute[key] {
			continue
		}
		seenRoute[key] = true
		if op.Method == http.MethodPost && op.Path == "/api/v1/handoffs/{id}/revise" {
			index.Operations = append(index.Operations, ContractOperation{
				Method:      op.Method,
				Path:        op.Path,
				OperationID: "handoff.revise",
				Response:    "json",
				Requests: map[string]RequestMedia{
					"multipart/form-data": {
						Schema: json.RawMessage(`{"$ref":"#/$defs/revise_upload_request"}`),
					},
					"application/json": {
						Variants: map[string]json.RawMessage{
							"path": json.RawMessage(`{"$ref":"#/$defs/revise_path_request"}`),
						},
					},
				},
			})
			continue
		}
		var responseSchema json.RawMessage
		if op.Response == "json" {
			responseSchema = json.RawMessage(`{"$ref":"#/$defs/envelope"}`)
		}
		index.Operations = append(index.Operations, ContractOperation{
			Method:         op.Method,
			Path:           op.Path,
			OperationID:    op.ID,
			Response:       op.Response,
			ResponseSchema: responseSchema,
		})
	}
	if _, err := ReadManifest([]byte(sorageV016Manifest), index); err != nil {
		return ManifestContract{}, err
	}
	return index, nil
})

// SorageV016Contract returns an independent copy of the verified Sorage v0.1.6
// route index.
func SorageV016Contract() (ManifestContract, error) {
	index, err := loadSorageV016Contract()
	if err != nil {
		return ManifestContract{}, err
	}
	index.Document = json.RawMessage(sorageV016Contract)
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

// SorageV016Manifest returns the verified embedded Sorage v0.1.6 manifest.
func SorageV016Manifest() (Manifest, error) {
	if _, err := loadSorageV016Contract(); err != nil {
		return Manifest{}, err
	}
	var manifest Manifest
	err := json.Unmarshal([]byte(sorageV016Manifest), &manifest)
	return manifest, err
}

var sorageAdmittedOps = sync.OnceValue(func() map[string]struct{} {
	manifest, err := SorageV016Manifest()
	if err != nil {
		return nil
	}
	ops := make(map[string]struct{}, len(manifest.Operations))
	for _, op := range manifest.Operations {
		if op.Class != "local_only" && op.Method != "" {
			ops[op.ID] = struct{}{}
		}
	}
	return ops
})

// SorageAdmittedOperation reports whether id is a statically admitted Sorage
// v0.1.6 operation (excluding local_only and unregistered operation IDs).
func SorageAdmittedOperation(id string) bool {
	_, ok := sorageAdmittedOps()[id]
	return ok
}
