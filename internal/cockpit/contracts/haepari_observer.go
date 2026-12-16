package contracts

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"sync"

	"github.com/rootkernel/gul/internal/domain"
)

// The Haepari observer contract pins the released Haepari v0.1.2 (EPIC-011)
// observer schema and operation manifest bytes.
const (
	HaepariObserverContractPin  = "sha256:7be9c08bb512b46105698c5b6161510f1b951e8fb6f268ffc45d21f9453dd32e"
	HaepariObserverManifestPin  = "sha256:de59765f090eae3696db8a2a52d0a987f41eedf80040c460502e1a131a87caa4"
	HaepariObserverManifestPath = "/aquarium/v1/operations"
	HaepariObserverProtocol     = "managed-execution/v1"
)

var (
	//go:embed haepariobserver/contract.json
	haepariObserverContract string
	//go:embed haepariobserver/operation-manifest.json
	haepariObserverManifest string
)

// HaepariObserverReads are the only Haepari operations Gul admits for
// Invoke, Watch snapshots and page tokens. Every one is a non-blocking read.
var HaepariObserverReads = []string{"resources.list", "resource.inspect", "jobs.list", "inspect", "events", "locks.list"}

var (
	// HaepariChangesEvent is the single in-flight controller-wide wait.
	HaepariChangesEvent = EventSource{Mode: "wait", Scope: "tool", Operation: "changes.wait"}
	// HaepariJobEventsEvent is the per-Job NDJSON stream. The snapshot and the
	// stream share this route; only the stream sends follow=1.
	HaepariJobEventsEvent = EventSource{Mode: "ndjson", Scope: "resource", Path: "/v1/jobs/{id}/events"}
)

func HaepariObserverAPIPin() APIPin {
	return APIPin{Tool: domain.ToolHaepari, Base: "/v1", ContractKind: "json-schema-2020-12",
		Envelope: string(ProfileHaepari), ContractDigest: HaepariObserverContractPin, ManifestDigest: HaepariObserverManifestPin}
}

func HaepariObserverFiles() ContractFiles {
	return ContractFiles{Format: ContractSingle, Entrypoint: "contract.json",
		Files: []ContractFile{{Path: "contract.json", Bytes: []byte(haepariObserverContract)}}}
}

func HaepariObserverManifestBytes() []byte { return []byte(haepariObserverManifest) }

var readHaepariObserverArtifact = sync.OnceValues(func() (Manifest, error) {
	if RawDigest([]byte(haepariObserverManifest)) != HaepariObserverManifestPin {
		return Manifest{}, ErrIncompatible
	}
	var manifest Manifest
	err := json.Unmarshal([]byte(haepariObserverManifest), &manifest)
	return manifest, err
})

// ClassifyHaepariDiscoveryError uses the embedded static table even when
// discovery could not fetch the served manifest.
func ClassifyHaepariDiscoveryError(status int, raw []byte) (RemoteError, bool) {
	manifest, err := readHaepariObserverArtifact()
	if err != nil {
		return RemoteError{}, false
	}
	return ClassifyServiceError(ProfileHaepari, manifest.Errors, status, raw)
}

func haepariResponseSchema(op Operation) json.RawMessage {
	if op.ID == HaepariChangesEvent.Operation {
		return json.RawMessage(`{"$ref":"#/$defs/changes_wait_response"}`)
	}
	return json.RawMessage(`{"$ref":"#/$defs/envelope"}`)
}

var loadHaepariObserverContract = sync.OnceValues(func() (ManifestContract, error) {
	pin := HaepariObserverAPIPin()
	digest, err := ContractDigest(HaepariObserverFiles())
	if err != nil || digest != pin.ContractDigest {
		return ManifestContract{}, fmt.Errorf("%w: embedded Haepari observer pin", ErrIncompatible)
	}
	manifest, err := readHaepariObserverArtifact()
	if err != nil {
		return ManifestContract{}, err
	}
	index := ManifestContract{Tool: pin.Tool, Base: pin.Base, Kind: pin.ContractKind, Document: json.RawMessage(haepariObserverContract)}
	for _, op := range manifest.Operations {
		if op.Method == "" {
			continue
		}
		index.Operations = append(index.Operations, ContractOperation{Method: op.Method, Path: op.Path,
			OperationID: op.ID, Response: op.Response, ResponseSchema: haepariResponseSchema(op)})
	}
	if _, err := ReadManifest([]byte(haepariObserverManifest), index); err != nil {
		return ManifestContract{}, err
	}
	return index, nil
})

// HaepariObserverContract returns an independent copy of the verified Haepari
// v0.1.2 observer route index.
func HaepariObserverContract() (ManifestContract, error) {
	index, err := loadHaepariObserverContract()
	if err != nil {
		return ManifestContract{}, err
	}
	index.Document = json.RawMessage(haepariObserverContract)
	original := index.Operations
	index.Operations = make([]ContractOperation, len(original))
	for i, op := range original {
		op.ResponseSchema = append(json.RawMessage(nil), op.ResponseSchema...)
		index.Operations[i] = op
	}
	return index, nil
}

// HaepariObserverManifest returns the verified embedded Haepari v0.1.2 manifest.
func HaepariObserverManifest() (Manifest, error) {
	if _, err := loadHaepariObserverContract(); err != nil {
		return Manifest{}, err
	}
	var manifest Manifest
	err := json.Unmarshal([]byte(haepariObserverManifest), &manifest)
	return manifest, err
}
