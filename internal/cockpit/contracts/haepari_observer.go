package contracts

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"sync"

	"github.com/rootkernel/gul/internal/domain"
)

// The Haepari observer contract is Gul's non-normative EPIC-011 draft.
// E27-T1 replaces both files and pins with the delivered EPIC-011 bytes.
const (
	HaepariObserverContractPin  = "sha256:c79e8c95c7234aca70c3afdbbde1f0af4037491dd4e512fa74b240317d145bea"
	HaepariObserverManifestPin  = "sha256:e1686d9ba3ec4bbfc6e4139105650610c0e9660b999b245917446c10e2fc2338"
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
		return json.RawMessage(`{"$ref":"#/$defs/change_marker"}`)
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

// HaepariObserverContract returns an independent copy of the verified draft
// route index.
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

// HaepariObserverManifest returns the verified embedded draft manifest.
func HaepariObserverManifest() (Manifest, error) {
	if _, err := loadHaepariObserverContract(); err != nil {
		return Manifest{}, err
	}
	var manifest Manifest
	err := json.Unmarshal([]byte(haepariObserverManifest), &manifest)
	return manifest, err
}
