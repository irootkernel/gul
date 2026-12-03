// Package contracts validates pinned cockpit documents and normalizes responses
// already read by a caller.
package contracts

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/rootkernel/gul/internal/domain"
)

const (
	describeSchema = "aquarium.describe/v1"
	manifestSchema = "aquarium.operation-manifest/v1"
)

var ErrIncompatible = errors.New("incompatible tool contract")

type UnknownPolicyKey struct {
	Key  string
	Path string
}

type PolicyError struct {
	UnknownPolicyKeys []UnknownPolicyKey
}

func (e *PolicyError) Error() string { return "incompatible tool contract: unknown policy keys" }
func (e *PolicyError) Unwrap() error { return ErrIncompatible }

type Describe struct {
	Schema          string          `json:"schema"`
	Tool            domain.ToolID   `json:"tool"`
	ToolVersion     string          `json:"tool_version"`
	InstanceID      string          `json:"instance_id,omitempty"`
	PeerCheck       string          `json:"peer_check,omitempty"`
	API             []API           `json:"api"`
	Manifest        string          `json:"manifest"`
	Events          []EventSource   `json:"events"`
	RequiredHeaders []string        `json:"required_headers"`
	Capabilities    []string        `json:"capabilities"`
	ContentOrigins  []string        `json:"content_origins"`
	OriginBindings  json.RawMessage `json:"content_origin_bindings,omitempty"`
	Errors          []ErrorEntry    `json:"errors,omitempty"`
}

type API struct {
	Base     string `json:"base"`
	Contract string `json:"contract"`
	Digest   string `json:"digest"`
	Envelope string `json:"envelope"`
}

type EventSource struct {
	Mode        string `json:"mode"`
	Scope       string `json:"scope"`
	Path        string `json:"path,omitempty"`
	Operation   string `json:"operation,omitempty"`
	Marker      string `json:"marker,omitempty"`
	ResyncEvent string `json:"resync_event,omitempty"`
}

type Handshake struct {
	Name                   domain.ToolID `json:"name"`
	Version                string        `json:"version"`
	ContractManifestDigest string        `json:"contract_manifest_digest,omitempty"`
	ReadSchemas            []CLIRead     `json:"read_schemas"`
	Errors                 []ErrorEntry  `json:"errors"`
}

type CLIRead struct {
	Command      string   `json:"command"`
	Schema       string   `json:"schema,omitempty"`
	Schemas      []string `json:"schemas,omitempty"`
	Remote       *bool    `json:"remote"`
	LocalFlags   []string `json:"local_flags,omitempty"`
	NetworkFlags []string `json:"network_flags,omitempty"`
	LocalEffects []string `json:"local_effects,omitempty"`
	Class        string   `json:"class,omitempty"`
	Effects      []string `json:"effects,omitempty"`
	Selector     string   `json:"selector,omitempty"`
}

type object = map[string]any

// parseJSON checks exact keys before encoding/json can merge duplicate keys or
// match a struct field case-insensitively. Numbers retain their original precision.
func parseJSON(raw []byte) (any, error) {
	if !utf8.Valid(raw) || !json.Valid(raw) {
		return nil, fmt.Errorf("%w: expected one UTF-8 JSON value", ErrIncompatible)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	value, err := readJSONValue(dec)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrIncompatible, err)
	}
	return value, nil
}

func readJSONValue(dec *json.Decoder) (any, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	switch tok {
	case json.Delim('{'):
		result := object{}
		for dec.More() {
			key, err := dec.Token()
			if err != nil {
				return nil, err
			}
			name := key.(string)
			if _, exists := result[name]; exists {
				return nil, errors.New("duplicate JSON key")
			}
			result[name], err = readJSONValue(dec)
			if err != nil {
				return nil, err
			}
		}
		_, err := dec.Token()
		return result, err
	case json.Delim('['):
		result := []any{}
		for dec.More() {
			item, err := readJSONValue(dec)
			if err != nil {
				return nil, err
			}
			result = append(result, item)
		}
		_, err := dec.Token()
		return result, err
	default:
		return tok, nil
	}
}

func jsonObject(raw []byte) (object, error) {
	value, err := parseJSON(raw)
	if err != nil {
		return nil, err
	}
	doc, ok := value.(object)
	if !ok {
		return nil, fmt.Errorf("%w: expected JSON object", ErrIncompatible)
	}
	return doc, nil
}

func pointerToken(key string) string {
	return strings.ReplaceAll(strings.ReplaceAll(key, "~", "~0"), "/", "~1")
}

type policyFields map[string]*policyFields

func fields(names string) policyFields {
	result := policyFields{}
	for _, name := range strings.Fields(names) {
		result[name] = nil
	}
	return result
}

// Nested policies are object fields or arrays of objects. A nil schema accepts
// the field here and leaves its value to the document-specific decoder.
func checkPolicy(value any, allowed policyFields, path string, open bool, unknown *[]UnknownPolicyKey) {
	switch value := value.(type) {
	case []any:
		for i, item := range value {
			checkPolicy(item, allowed, path+"/"+strconv.Itoa(i), false, unknown)
		}
	case object:
		for key, child := range value {
			childPolicy, known := allowed[key]
			childPath := path + "/" + pointerToken(key)
			if !known && !open {
				*unknown = append(*unknown, UnknownPolicyKey{Key: key, Path: childPath})
			}
			if childPolicy != nil {
				checkPolicy(child, *childPolicy, childPath, false, unknown)
			}
		}
	}
}

func policyDocument(raw []byte, allowed policyFields, open bool) (object, error) {
	doc, err := jsonObject(raw)
	if err != nil {
		return nil, err
	}
	return validatedPolicy(doc, allowed, "", open)
}

func validatedPolicy(doc object, allowed policyFields, path string, open bool) (object, error) {
	var unknown []UnknownPolicyKey
	checkPolicy(doc, allowed, path, open, &unknown)
	if len(unknown) != 0 {
		slices.SortFunc(unknown, func(a, b UnknownPolicyKey) int { return strings.Compare(a.Path, b.Path) })
		return nil, &PolicyError{UnknownPolicyKeys: unknown}
	}
	// Only canonical root keys reach the typed decoder.
	for key := range doc {
		if _, known := allowed[key]; !known {
			delete(doc, key)
		}
	}
	return doc, nil
}

func decodeDocument(doc object, dest any) error {
	data, err := json.Marshal(doc)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrIncompatible, err)
	}
	if err := json.Unmarshal(data, dest); err != nil {
		return fmt.Errorf("%w: %v", ErrIncompatible, err)
	}
	return nil
}

var (
	apiFields      = fields("base contract digest envelope")
	eventFields    = fields("mode scope path operation marker resync_event")
	httpErrFields  = fields("code http_status action_class retryable")
	cliErrFields   = fields("code exit_code action_class retryable")
	readFields     = fields("command schema schemas remote local_flags network_flags local_effects class effects selector")
	describeFields = policyFields{
		"schema": nil, "tool": nil, "tool_version": nil, "instance_id": nil,
		"peer_check": nil, "api": &apiFields, "manifest": nil, "events": &eventFields,
		"required_headers": nil, "capabilities": nil, "content_origins": nil, "content_origin_bindings": nil, "errors": &httpErrFields,
	}
	handshakeFields = policyFields{
		"name": nil, "version": nil, "contract_manifest_digest": nil,
		"read_schemas": &readFields, "errors": &cliErrFields,
	}
)

func ReadDescribe(raw []byte, expected domain.ToolID) (Describe, error) {
	doc, err := policyDocument(raw, describeFields, true)
	if err != nil {
		return Describe{}, err
	}
	var describe Describe
	if err := decodeDocument(doc, &describe); err != nil {
		return Describe{}, err
	}
	if !slices.Contains(domain.ToolIDs(), expected) || describe.Tool != expected ||
		describe.Schema != describeSchema || describe.ToolVersion == "" || len(describe.API) == 0 ||
		!validRoute(describe.Manifest) {
		return Describe{}, fmt.Errorf("%w: describe identity", ErrIncompatible)
	}
	if _, present := doc["peer_check"]; present && !oneOf(describe.PeerCheck, "uid", "path-permissions") {
		return Describe{}, fmt.Errorf("%w: describe peer check", ErrIncompatible)
	}
	bases := map[string]bool{}
	for _, api := range describe.API {
		if !validRoute(api.Base) || api.Contract == "" || !validDigest(api.Digest) || api.Envelope == "" || bases[api.Base] {
			return Describe{}, fmt.Errorf("%w: describe API entry", ErrIncompatible)
		}
		bases[api.Base] = true
	}
	for _, event := range describe.Events {
		if !oneOf(event.Mode, "sse", "ndjson", "poll", "wait") || !oneOf(event.Scope, "tool", "resource") ||
			(event.Path == "") == (event.Operation == "") || event.Path != "" && !validRoute(event.Path) ||
			event.Mode == "sse" && strings.TrimSpace(event.ResyncEvent) == "" {
			return Describe{}, fmt.Errorf("%w: describe event entry", ErrIncompatible)
		}
	}
	if expected == domain.ToolHaeryong {
		for _, origin := range describe.ContentOrigins {
			if _, err := normalizeOrigin(origin); err != nil {
				return Describe{}, fmt.Errorf("%w: %v", ErrIncompatible, err)
			}
		}
	}
	if err := validateErrors(describe.Errors, true, false); err != nil {
		return Describe{}, err
	}
	return describe, nil
}

func ReadHandshake(raw []byte, reg domain.ToolRegistration) (Handshake, error) {
	doc, err := jsonObject(raw)
	if err != nil {
		return Handshake{}, err
	}
	policyPath := ""
	if reg.ID == domain.ToolPodway && strings.HasPrefix(textField(doc, "schema"), "podway.output/") {
		result, _ := doc["result"].(object)
		if textField(doc, "schema") != podwaySchema || textField(doc, "command") != "version" ||
			textField(result, "schema") != "podway.version-result/v2" || textField(result, "product") != string(reg.ID) {
			return Handshake{}, fmt.Errorf("%w: Podway identity envelope", ErrIncompatible)
		}
		doc = result
		doc["name"] = string(reg.ID)
		policyPath = "/result"
	}
	doc, err = validatedPolicy(doc, handshakeFields, policyPath, true)
	if err != nil {
		return Handshake{}, err
	}
	var handshake Handshake
	if err := decodeDocument(doc, &handshake); err != nil {
		return Handshake{}, err
	}
	if !slices.Contains(domain.ToolIDs(), reg.ID) || handshake.Name != reg.ID || handshake.Version == "" {
		return Handshake{}, fmt.Errorf("%w: handshake identity", ErrIncompatible)
	}
	if err := checkCLIIdentity(reg, handshake); err != nil {
		return Handshake{}, err
	}
	if handshake.ReadSchemas == nil || handshake.Errors == nil {
		if _, reads := doc["read_schemas"]; !reads {
			if _, errs := doc["errors"]; !errs {
				handshake.ReadSchemas, handshake.Errors, err = interimHandshake(reg.ID)
				return handshake, err
			}
		}
		return Handshake{}, fmt.Errorf("%w: incomplete published handshake", ErrIncompatible)
	}
	readEntries, _ := doc["read_schemas"].([]any)
	for i := range handshake.ReadSchemas {
		read := &handshake.ReadSchemas[i]
		entry, _ := readEntries[i].(object)
		if _, ok := entry["command"].(string); !ok {
			return Handshake{}, fmt.Errorf("%w: missing CLI command", ErrIncompatible)
		}
		if _, present := entry["class"]; !present {
			read.Class = "read"
		}
		if read.Remote == nil || (read.Schema == "") == (len(read.Schemas) == 0) ||
			!oneOf(read.Class, "read", "read_with_effect") || !validEffects(read.Effects) ||
			read.Class == "read_with_effect" && len(read.Effects) == 0 ||
			!allOf(read.LocalEffects, "cache", "lock") {
			return Handshake{}, fmt.Errorf("%w: CLI read policy", ErrIncompatible)
		}
		schemas := read.Schemas
		if read.Schema != "" {
			schemas = []string{read.Schema}
		}
		for _, schema := range schemas {
			if schema == "" || reg.Pin.Kind == domain.PinSchemaRange &&
				reg.ObservedHealth(domain.ToolObservation{Identity: schema}) != domain.ToolCompatible {
				return Handshake{}, fmt.Errorf("%w: CLI read schema", ErrIncompatible)
			}
		}
	}
	if err := validateErrors(handshake.Errors, false, reg.ID == domain.ToolGaebokchi); err != nil {
		return Handshake{}, err
	}
	return handshake, nil
}

func checkCLIIdentity(reg domain.ToolRegistration, handshake Handshake) error {
	switch reg.ID {
	case domain.ToolPodway:
		if !reg.Enabled || reg.Pin.Kind != domain.PinDigest {
			return fmt.Errorf("%w: Podway registration", ErrIncompatible)
		}
		return VerifyPodwayPin(handshake.ContractManifestDigest, reg.Pin.Value)
	case domain.ToolSanho, domain.ToolGaebokchi:
		profile := reg.Pin.Kind == domain.PinExactVersion
		if reg.ID == domain.ToolSanho {
			profile = reg.Pin.Kind == domain.PinVersionRange && strings.TrimPrefix(reg.Pin.Min, "v") == "0.2.10" && reg.Pin.Max == ""
		}
		if profile && reg.ObservedHealth(domain.ToolObservation{Identity: handshake.Version}) == domain.ToolCompatible {
			return nil
		}
	case domain.ToolGaori, domain.ToolMulgae:
		if reg.Enabled && reg.Pin.Kind == domain.PinSchemaRange {
			return nil
		}
	}
	return fmt.Errorf("%w: CLI registration", ErrIncompatible)
}

func interimHandshake(tool domain.ToolID) ([]CLIRead, []ErrorEntry, error) {
	read := func(command, schema string, remote bool) CLIRead {
		return CLIRead{Command: command, Schema: schema, Remote: &remote, Class: "read"}
	}
	switch tool {
	case domain.ToolPodway:
		reads := []CLIRead{
			read("status --compact", "podway.compact-status-result/v5", true),
			read("--contract-generation 2 observe", podwayObserveV6, true),
			read("history dag", "podway.successor-history-dag-result/v1", true),
			read("history attempts", "podway.successor-history-attempts-result/v1", true),
			read("history blockers", "podway.successor-history-blockers-result/v1", true),
			read("history goal-revisions", "podway.successor-goal-revision-history-result/v1", true),
			read("group list", "podway.successor-group-list-result/v1", true),
			read("group show", "podway.successor-group-show-result/v1", true),
			read("group prior-work", "podway.successor-history-prior-work-result/v1", true),
			read("archive list", "podway.session-archive-list-result/v2", true),
			read("archive show", "podway.session-archive-show-result/v3", true),
			read("history item", "podway.successor-history-item-result/v1", false),
		}
		return reads, podwayErrors(), nil
	case domain.ToolSanho:
		return []CLIRead{
			read("status", sanhoStatusSchema, true), read("log", sanhoLogSchema, true),
			read("preview", "sanho.preview", true), read("sync --inspect", "sanho.sync-inspect", true),
			read("version", "sanho.version", false), read("state --all", sanhoStateSchema, false),
		}, sanhoErrors(), nil
	case domain.ToolGaebokchi:
		usage := read("", usageSchema, true)
		usage.Class, usage.Effects = "read_with_effect", []string{"provider-network"}
		return []CLIRead{usage, read("version", "gaebokchi.version", false)}, nil, nil
	default:
		return nil, nil, fmt.Errorf("%w: no registered interim handshake", ErrIncompatible)
	}
}

func validRoute(route string) bool {
	return strings.HasPrefix(route, "/") && !strings.HasPrefix(route, "//") &&
		!strings.ContainsAny(route, "?#\\\x00\r\n\t ")
}

func oneOf(value string, allowed ...string) bool { return slices.Contains(allowed, value) }

func allOf(values []string, allowed ...string) bool {
	for _, value := range values {
		if !oneOf(value, allowed...) {
			return false
		}
	}
	return true
}

func validEffects(effects []string) bool {
	return allOf(effects, "first-fetch", "read-receipt", "active-probe", "network", "provider-network")
}
