package contracts

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/rootkernel/gul/internal/domain"
)

type PodwayIdentity struct {
	Product, Version, ManifestSchema, ManifestDigest string
}

// PodwayPinMismatch is emitted only after the observed read contract is usable.
type PodwayPinMismatch struct{ ObservedDigest string }

func (*PodwayPinMismatch) Error() string { return "incompatible tool contract: Podway manifest pin" }
func (*PodwayPinMismatch) Unwrap() error { return ErrIncompatible }

func (id PodwayIdentity) InterimHandshake() (Handshake, bool) {
	if id.Version != "v0.2.19" || id.ManifestDigest != PodwayV0219Digest {
		return Handshake{}, false
	}
	return Handshake{Name: domain.ToolPodway, Version: id.Version, ContractManifestDigest: id.ManifestDigest,
		ReadSchemas: podwayReads(), Errors: podwayErrors()}, true
}

func (id PodwayIdentity) CheckPin(pin string) error {
	if id.ManifestDigest != pin {
		return &PodwayPinMismatch{ObservedDigest: id.ManifestDigest}
	}
	return nil
}

func podwayProbe(raw []byte, schema string) (object, PodwayIdentity, error) {
	doc, err := jsonObject(raw)
	if err != nil {
		return nil, PodwayIdentity{}, err
	}
	result, _ := doc["result"].(object)
	warnings, warningsOK := doc["warnings"].([]any)
	_, hasWorkspace := doc["workspace"]
	_, hasSession := doc["session"]
	_, timestampErr := time.Parse(time.RFC3339Nano, textField(doc, "generated_at"))
	if textField(doc, "schema") != podwaySchema || textField(doc, "command") != "version" ||
		textField(result, "schema") != schema || !ConsoleUUID(textField(doc, "request_id")) ||
		timestampErr != nil || !warningsOK || hasWorkspace || hasSession {
		return nil, PodwayIdentity{}, fmt.Errorf("%w: Podway version envelope", ErrIncompatible)
	}
	for _, value := range warnings {
		warning, ok := value.(object)
		if !ok || textField(warning, "code") == "" || textField(warning, "path") == "" || textField(warning, "message") == "" {
			return nil, PodwayIdentity{}, fmt.Errorf("%w: Podway version warning", ErrIncompatible)
		}
	}
	id := PodwayIdentity{
		Product: textField(result, "product"), Version: textField(result, "version"),
		ManifestSchema: textField(result, "contract_manifest_schema"), ManifestDigest: textField(result, "contract_manifest_digest"),
	}
	if id.Product != string(domain.ToolPodway) || strings.TrimSpace(id.Version) == "" || len(id.Version) > 64 ||
		id.ManifestSchema != "podway.contract-manifest/v2" || !validDigest(id.ManifestDigest) {
		return nil, PodwayIdentity{}, fmt.Errorf("%w: Podway manifest identity", ErrIncompatible)
	}
	return result, id, nil
}

func ReadPodwayIdentity(raw []byte) (PodwayIdentity, error) {
	result, id, err := podwayProbe(raw, "podway.version-result/v2")
	if err != nil {
		return PodwayIdentity{}, err
	}
	target := textField(result, "target")
	source, hasSource := result["source_commit"]
	commit, isString := source.(string)
	if target == "" || len(target) > 128 || !validDigest(textField(result, "build_identity")) ||
		!hasSource || source != nil && (!isString || commit == "" || len(commit) > 64) {
		return PodwayIdentity{}, fmt.Errorf("%w: Podway build identity", ErrIncompatible)
	}
	return id, nil
}

var (
	podwayEnvelopeFields = fields("success error")
	podwayReadFields     = policyFields{
		"command": nil, "route": nil, "target": nil, "remote": nil,
		"local_effects": nil, "selector": nil, "variants": &variantFields,
	}
	podwayProfileFields = policyFields{
		"schema": nil, "product": nil, "version": nil, "contract_manifest_schema": nil, "contract_manifest_digest": nil,
		"default_contract_generation": nil, "envelopes": &podwayEnvelopeFields, "read_schemas": &podwayReadFields, "errors": &cliErrFields,
	}
	podwayResultSchema = regexp.MustCompile(`^podway\.[a-z][a-z0-9-]*/v[1-9][0-9]*$`)
	podwayErrorCode    = regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,127}$`)
)

func ReadPodwayProfile(raw []byte, identity PodwayIdentity) (Handshake, error) {
	result, observed, err := podwayProbe(raw, "podway.read-profile-result/v1")
	if err != nil {
		return Handshake{}, err
	}
	envelopes, _ := result["envelopes"].(object)
	generation := uintField(result, "default_contract_generation")
	if observed != identity || generation == nil || *generation == 0 ||
		textField(envelopes, "success") != podwaySchema || textField(envelopes, "error") != podwayErrorSchema {
		return Handshake{}, fmt.Errorf("%w: Podway profile identity or envelopes", ErrIncompatible)
	}
	result, err = validatedPolicy(result, podwayProfileFields, "/result", false)
	if err != nil {
		return Handshake{}, err
	}
	var handshake Handshake
	if err := decodeDocument(result, &handshake); err != nil {
		return Handshake{}, err
	}
	handshake.Name = domain.ToolPodway
	if len(handshake.ReadSchemas) == 0 || len(handshake.ReadSchemas) > 128 ||
		len(handshake.Errors) == 0 || len(handshake.Errors) > 256 {
		return Handshake{}, fmt.Errorf("%w: incomplete Podway profile", ErrIncompatible)
	}
	readEntries, _ := result["read_schemas"].([]any)
	seen := map[[2]string]bool{}
	for i := range handshake.ReadSchemas {
		read := &handshake.ReadSchemas[i]
		entry, _ := readEntries[i].(object)
		effects, effectsOK := entry["local_effects"].([]any)
		if read.Route == nil || read.Target == nil || strings.TrimSpace(read.Command) == "" || len(read.Command) > 128 ||
			read.Selector != "contract_generation" || len(read.Variants) == 0 ||
			!effectsOK || len(effects) > 1 || !allOf(read.LocalEffects, "lock") {
			return Handshake{}, fmt.Errorf("%w: incomplete Podway read policy", ErrIncompatible)
		}
		if err := read.validate(entry, (domain.ToolRegistration{ID: domain.ToolPodway}).CLITargetKind()); err != nil {
			return Handshake{}, err
		}
		variants, _ := entry["variants"].([]any)
		selectors := map[selectorValue]bool{}
		for i, variant := range read.Variants {
			raw, _ := variants[i].(object)
			_, numeric := raw["selector_value"].(json.Number)
			value, wildcard, _ := variant.selector()
			if len(variant.Schema) > 128 || !podwayResultSchema.MatchString(variant.Schema) ||
				wildcard && len(read.Variants) != 1 || selectors[value] ||
				!wildcard && (!numeric || value.digits == "0" || strings.HasPrefix(value.digits, "-")) {
				return Handshake{}, fmt.Errorf("%w: Podway contract generation variant", ErrIncompatible)
			}
			selectors[value] = true
		}
		key := read.Binding()
		if seen[key] {
			return Handshake{}, fmt.Errorf("%w: duplicate Podway route and command", ErrIncompatible)
		}
		seen[key] = true
	}
	if err := validatePodwayErrors(handshake.Errors); err != nil {
		return Handshake{}, err
	}
	return handshake, nil
}

func validatePodwayErrors(entries []ErrorEntry) error {
	if err := validateErrors(entries, false, false); err != nil {
		return err
	}
	for _, entry := range entries {
		if !podwayErrorCode.MatchString(entry.Code) || strings.TrimSpace(string(entry.ActionClass)) == "" ||
			!slices.Contains([]int{1, 2, 4, 5, 6}, *entry.ExitCode) ||
			entry.ActionClass.valid() && *entry.Retryable != (entry.ActionClass == ActionRetry) {
			return fmt.Errorf("%w: invalid Podway static error row", ErrIncompatible)
		}
	}
	return nil
}
