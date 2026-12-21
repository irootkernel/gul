// Package contracts validates pinned cockpit documents and normalizes responses
// already read by a caller.
package contracts

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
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
	Name                     domain.ToolID `json:"name"`
	Version                  string        `json:"version"`
	ContractManifestDigest   string        `json:"contract_manifest_digest,omitempty"`
	ObservationReadsHardened bool          `json:"observation_reads_hardened,omitempty"`
	Capabilities             []string      `json:"capabilities,omitempty"`
	ReadSchemas              []CLIRead     `json:"read_schemas"`
	Errors                   []ErrorEntry  `json:"errors"`
}

type CLIRead struct {
	Command      string           `json:"command"`
	Schema       string           `json:"schema,omitempty"`
	Schemas      []string         `json:"schemas,omitempty"`
	Remote       *bool            `json:"remote"`
	LocalFlags   []string         `json:"local_flags,omitempty"`
	NetworkFlags []string         `json:"network_flags,omitempty"`
	LocalEffects []string         `json:"local_effects,omitempty"`
	Class        string           `json:"class,omitempty"`
	Effects      []string         `json:"effects,omitempty"`
	Selector     string           `json:"selector,omitempty"`
	Target       *string          `json:"target,omitempty"`
	Route        *string          `json:"route,omitempty"`
	Variants     []CLIReadVariant `json:"variants,omitempty"`
}

type CLIReadVariant struct {
	Schema        string          `json:"schema"`
	SelectorValue json.RawMessage `json:"selector_value"`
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
	variantFields  = fields("schema selector_value")
	readFields     = cliReadFields()
	describeFields = policyFields{
		"schema": nil, "tool": nil, "tool_version": nil, "instance_id": nil,
		"peer_check": nil, "api": &apiFields, "manifest": nil, "events": &eventFields,
		"required_headers": nil, "capabilities": nil, "content_origins": nil, "content_origin_bindings": nil, "errors": &httpErrFields,
	}
	handshakeFields = policyFields{
		"name": nil, "version": nil, "contract_manifest_digest": nil,
		"observation_reads_hardened": nil, "capabilities": nil,
		"read_schemas": &readFields, "errors": &cliErrFields,
	}
)

func cliReadFields() policyFields {
	out := fields("command schema schemas remote local_flags network_flags local_effects class effects selector target route")
	out["variants"] = &variantFields
	return out
}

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
	if reg.ID == domain.ToolSanho {
		doc, err := jsonObject(raw)
		if err != nil {
			return Handshake{}, err
		}
		_, hasReads := doc["read_schemas"]
		_, hasErrors := doc["errors"]
		_, hasHardened := doc["observation_reads_hardened"]
		if !hasReads && !hasErrors && !hasHardened {
			return ReadSanhoFallbackHandshake(raw, reg)
		}
		return ReadSanhoContractHandshake(raw, reg)
	}
	return readPublishedHandshake(raw, reg)
}

// ReadSanhoContractHandshake validates `sanho version --contract --json` strictly
// without falling back to the v0.2.10 interim read set.
func ReadSanhoContractHandshake(raw []byte, reg domain.ToolRegistration) (Handshake, error) {
	if reg.ID != domain.ToolSanho {
		return Handshake{}, fmt.Errorf("%w: expected Sanho registration", ErrIncompatible)
	}
	handshake, err := readPublishedHandshake(raw, reg)
	if err != nil {
		return Handshake{}, err
	}
	if len(handshake.ReadSchemas) == 0 || len(handshake.Errors) == 0 {
		return Handshake{}, fmt.Errorf("%w: incomplete Sanho contract handshake", ErrIncompatible)
	}
	for _, entry := range handshake.Errors {
		if !entry.ActionClass.valid() {
			return Handshake{}, fmt.Errorf("%w: invalid Sanho static error action_class", ErrIncompatible)
		}
	}
	return handshake, nil
}

// IsSanhoUnsupportedContractProbe reports whether a non-zero
// `sanho version --contract --json` stdout matches v0.2.10's invalid_arguments
// error envelope for the unknown `--contract` flag.
func IsSanhoUnsupportedContractProbe(raw []byte) bool {
	doc, err := jsonObject(raw)
	if err != nil {
		return false
	}
	errObj, ok := doc["error"].(object)
	return ok && textField(errObj, "code") == "invalid_arguments"
}

// ReadSanhoFallbackHandshake validates bare `sanho version --json` for v0.2.10
// fallback registrations (explicit-only reads, cwd target mode).
func ReadSanhoFallbackHandshake(raw []byte, reg domain.ToolRegistration) (Handshake, error) {
	if reg.ID != domain.ToolSanho {
		return Handshake{}, fmt.Errorf("%w: expected Sanho registration", ErrIncompatible)
	}
	doc, err := policyDocument(raw, handshakeFields, true)
	if err != nil {
		return Handshake{}, err
	}
	if _, reads := doc["read_schemas"]; reads {
		return Handshake{}, fmt.Errorf("%w: unexpected read_schemas in Sanho fallback", ErrIncompatible)
	}
	if _, errs := doc["errors"]; errs {
		return Handshake{}, fmt.Errorf("%w: unexpected errors in Sanho fallback", ErrIncompatible)
	}
	if _, hardened := doc["observation_reads_hardened"]; hardened {
		return Handshake{}, fmt.Errorf("%w: unexpected observation_reads_hardened in Sanho fallback", ErrIncompatible)
	}
	var handshake Handshake
	if err := decodeDocument(doc, &handshake); err != nil {
		return Handshake{}, err
	}
	if handshake.Name != domain.ToolSanho || handshake.Version == "" {
		return Handshake{}, fmt.Errorf("%w: handshake identity", ErrIncompatible)
	}
	if err := checkCLIIdentity(reg, handshake); err != nil {
		return Handshake{}, err
	}
	handshake.ObservationReadsHardened = false
	handshake.ReadSchemas, handshake.Errors, err = interimHandshake(domain.ToolSanho)
	return handshake, err
}

func readPublishedHandshake(raw []byte, reg domain.ToolRegistration) (Handshake, error) {
	doc, err := policyDocument(raw, handshakeFields, true)
	if err != nil {
		return Handshake{}, err
	}
	if hardened, present := doc["observation_reads_hardened"]; present {
		if _, ok := hardened.(bool); !ok {
			return Handshake{}, fmt.Errorf("%w: observation_reads_hardened must be boolean", ErrIncompatible)
		}
	}
	if caps, present := doc["capabilities"]; present {
		items, ok := caps.([]any)
		if !ok || len(items) > 64 {
			return Handshake{}, fmt.Errorf("%w: handshake capabilities must be a bounded string array", ErrIncompatible)
		}
		for _, item := range items {
			capName, ok := item.(string)
			if !ok || !cliRoute.MatchString(capName) {
				return Handshake{}, fmt.Errorf("%w: invalid handshake capability token", ErrIncompatible)
			}
		}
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
		return Handshake{}, fmt.Errorf("%w: incomplete published handshake", ErrIncompatible)
	}
	readEntries, _ := doc["read_schemas"].([]any)
	seen := map[[2]string]bool{}
	for i := range handshake.ReadSchemas {
		read := &handshake.ReadSchemas[i]
		entry, _ := readEntries[i].(object)
		if err := read.validate(entry, reg.CLITargetKind()); err != nil {
			return Handshake{}, err
		}
		key := read.Binding()
		if seen[key] {
			return Handshake{}, fmt.Errorf("%w: duplicate CLI route and command", ErrIncompatible)
		}
		seen[key] = true
	}
	if err := validateErrors(handshake.Errors, false, reg.ID == domain.ToolGaebokchi); err != nil {
		return Handshake{}, err
	}
	if reg.ID == domain.ToolGaebokchi {
		if err := validateGaebokchiErrorExits(handshake.Errors); err != nil {
			return Handshake{}, err
		}
	}
	return handshake, nil
}

func validateGaebokchiErrorExits(entries []ErrorEntry) error {
	present := make(map[int]bool, len(entries))
	for _, entry := range entries {
		if !entry.ActionClass.valid() {
			return fmt.Errorf("%w: invalid Gaebokchi error action_class", ErrIncompatible)
		}
		if entry.ExitCode != nil {
			present[*entry.ExitCode] = true
		}
	}
	for _, code := range []int{1, 2, 130, 143} {
		if !present[code] {
			return fmt.Errorf("%w: missing required Gaebokchi error exit %d", ErrIncompatible, code)
		}
	}
	return nil
}

var (
	cliRoute        = regexp.MustCompile(`^[a-z][a-z0-9._-]{0,127}$`)
	decimalSelector = regexp.MustCompile(`^-?[0-9]+$`)
)

// Binding identifies a distinct handshake entry before Gul assigns a read ID.
func (read CLIRead) Binding() [2]string {
	var route string
	if read.Route != nil {
		route = *read.Route
	}
	return [2]string{route, read.Command}
}

func (read CLIRead) ValidRoute() bool {
	return read.Route == nil || cliRoute.MatchString(*read.Route)
}

func (read *CLIRead) validate(entry object, targetKind string) error {
	if _, ok := entry["command"].(string); !ok {
		return fmt.Errorf("%w: missing CLI command", ErrIncompatible)
	}
	if _, present := entry["class"]; !present {
		read.Class = "read"
	}
	_, route := entry["route"]
	_, target := entry["target"]
	_, schema := entry["schema"]
	_, schemas := entry["schemas"]
	_, variants := entry["variants"]
	_, selector := entry["selector"]
	if read.Remote == nil || !oneOf(read.Class, "read", "read_with_effect") ||
		!validEffects(read.Effects) || read.Class == "read_with_effect" && len(read.Effects) == 0 ||
		!allOf(read.LocalEffects, "cache", "lock") || route && read.Route == nil || !read.ValidRoute() ||
		target && (read.Target == nil || *read.Target != domain.TargetNone && *read.Target != targetKind) {
		return fmt.Errorf("%w: CLI read policy", ErrIncompatible)
	}
	switch {
	case schema && !schemas && !variants && !selector && read.Schema != "":
		return nil
	case schemas && !schema && !variants && len(read.Schemas) != 0 && !slices.Contains(read.Schemas, ""):
		return nil
	case variants && !schema && !schemas && strings.TrimSpace(read.Selector) != "" && len(read.Variants) != 0:
		seen := map[struct {
			schema   string
			value    selectorValue
			wildcard bool
		}]bool{}
		for _, variant := range read.Variants {
			value, wildcard, ok := variant.selector()
			key := struct {
				schema   string
				value    selectorValue
				wildcard bool
			}{variant.Schema, value, wildcard}
			if variant.Schema == "" || !ok || seen[key] {
				return fmt.Errorf("%w: invalid or duplicate CLI read variant", ErrIncompatible)
			}
			seen[key] = true
		}
		return nil
	default:
		return fmt.Errorf("%w: CLI read schemas", ErrIncompatible)
	}
}

type selectorValue struct {
	literal string
	digits  string
	zeroes  int64
}

func selectorString(value string) selectorValue {
	if decimalSelector.MatchString(value) {
		integer, _ := selectorInteger(value)
		return integer
	}
	return selectorValue{literal: value}
}

// selectorInteger keeps the sign and significant digits separate from the
// trailing-zero count, so the exponent cannot expand the mantissa.
func selectorInteger(token string) (selectorValue, bool) {
	negative := strings.HasPrefix(token, "-")
	mantissa := strings.TrimPrefix(token, "-")
	var exponentText string
	if i := strings.IndexAny(mantissa, "eE"); i >= 0 {
		mantissa, exponentText = mantissa[:i], mantissa[i+1:]
	}
	whole, fraction, _ := strings.Cut(mantissa, ".")
	digits := strings.TrimLeft(whole+fraction, "0")
	if digits == "" {
		return selectorValue{digits: "0"}, true
	}
	significant := strings.TrimRight(digits, "0")
	offset := int64(len(digits) - len(significant) - len(fraction))
	var exponent int64
	if exponentText != "" {
		var err error
		exponent, err = strconv.ParseInt(exponentText, 10, 64)
		if err != nil {
			return selectorValue{}, false
		}
	}
	if exponent < -offset || offset > 0 && exponent > math.MaxInt64-offset {
		return selectorValue{}, false
	}
	if negative {
		significant = "-" + significant
	}
	return selectorValue{digits: significant, zeroes: offset + exponent}, true
}

func (v CLIReadVariant) selector() (value selectorValue, wildcard, ok bool) {
	if len(v.SelectorValue) == 0 {
		return selectorValue{}, false, false
	}
	if bytes.Equal(v.SelectorValue, []byte("null")) {
		return selectorValue{}, true, true
	}
	if v.SelectorValue[0] == '"' {
		var literal string
		if json.Unmarshal(v.SelectorValue, &literal) != nil {
			return selectorValue{}, false, false
		}
		return selectorString(literal), false, true
	}
	first := v.SelectorValue[0]
	if first != '-' && (first < '0' || first > '9') {
		return selectorValue{}, false, false
	}
	value, ok = selectorInteger(string(v.SelectorValue))
	return value, false, ok
}

// DeclaredSchemas selects a consumer value or an explicitly shared variant.
func (read CLIRead) DeclaredSchemas(selector, value string) []string {
	if len(read.Variants) == 0 {
		if read.Schema != "" {
			return []string{read.Schema}
		}
		return read.Schemas
	}
	var schemas []string
	selected := selectorString(value)
	for _, variant := range read.Variants {
		normalized, wildcard, ok := variant.selector()
		if ok && (wildcard || selector != "" && read.Selector == selector && selected == normalized) && !slices.Contains(schemas, variant.Schema) {
			schemas = append(schemas, variant.Schema)
		}
	}
	return schemas
}

func checkCLIIdentity(reg domain.ToolRegistration, handshake Handshake) error {
	switch reg.ID {
	case domain.ToolSanho:
		if reg.Pin.Kind == domain.PinVersionRange && strings.TrimPrefix(reg.Pin.Min, "v") == "0.2.10" && reg.Pin.Max == "" &&
			reg.ObservedHealth(domain.ToolObservation{Identity: handshake.Version}) == domain.ToolCompatible {
			return nil
		}
	case domain.ToolGaebokchi:
		if reg.Enabled && reg.Pin.Kind == domain.PinSchemaRange {
			return nil
		}
		if reg.Pin.Kind == domain.PinExactVersion &&
			reg.ObservedHealth(domain.ToolObservation{Identity: handshake.Version}) == domain.ToolCompatible {
			return nil
		}
	case domain.ToolGaori, domain.ToolMulgae:
		if reg.Enabled && reg.Pin.Kind == domain.PinSchemaRange {
			return nil
		}
	}
	return fmt.Errorf("%w: CLI registration", ErrIncompatible)
}

// These Rev 1.5.0 identifiers bind Gul's read policies and DTOs. Sanho sends bare JSON.
const (
	sanhoStatusSchema  = "sanho.status/v1"
	sanhoLogSchema     = "sanho.log/v1"
	sanhoPreviewSchema = "sanho.preview/v1"
	sanhoInspectSchema = "sanho.sync-inspect/v1"
	sanhoStateSchema   = "sanho.state/v1"
	sanhoVersionSchema = "sanho.version/v1"
)

type sanhoReadContract struct {
	command, schema string
	remote          bool
}

var sanhoReadSet = [...]sanhoReadContract{
	{"status", sanhoStatusSchema, true},
	{"log", sanhoLogSchema, true},
	{"preview", sanhoPreviewSchema, true},
	{"sync --inspect", sanhoInspectSchema, true},
	{"state --all", sanhoStateSchema, false},
	{"version", sanhoVersionSchema, true},
}

func SanhoReadSchema(command string) string {
	for _, row := range sanhoReadSet {
		if row.command == command {
			return row.schema
		}
	}
	return ""
}

func interimHandshake(tool domain.ToolID) ([]CLIRead, []ErrorEntry, error) {
	read := func(command, schema string, remote bool) CLIRead {
		return CLIRead{Command: command, Schema: schema, Remote: &remote, Class: "read"}
	}
	switch tool {
	case domain.ToolSanho:
		var reads []CLIRead
		for _, row := range sanhoReadSet {
			targeted := row.command != "version" && row.command != "state --all"
			entry := read(row.command, row.schema, row.remote)
			if !targeted {
				entry = targetlessRead(entry)
			}
			reads = append(reads, entry)
		}
		return reads, sanhoErrors(), nil
	default:
		return nil, nil, fmt.Errorf("%w: no registered interim handshake", ErrIncompatible)
	}
}

func targetlessRead(read CLIRead) CLIRead {
	read.Target = new(domain.TargetNone)
	return read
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
