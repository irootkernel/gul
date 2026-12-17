package contracts

import (
	"encoding/json"
	"fmt"
	"math/big"
	"mime"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/rootkernel/gul/internal/domain"
)

type Manifest struct {
	Schema     string        `json:"schema"`
	Tool       domain.ToolID `json:"tool"`
	API        string        `json:"api"`
	Operations []Operation   `json:"operations"`
	Errors     []ErrorEntry  `json:"errors"`
}

type Operation struct {
	ID              string         `json:"id"`
	Operation       string         `json:"operation,omitempty"`
	Method          string         `json:"method,omitempty"`
	Path            string         `json:"path,omitempty"`
	Class           string         `json:"class"`
	Remote          *bool          `json:"remote"`
	Actor           string         `json:"actor,omitempty"`
	Shape           *RequestShape  `json:"shape,omitempty"`
	Effects         []string       `json:"effects,omitempty"`
	Blocking        bool           `json:"blocking,omitempty"`
	Requires        string         `json:"requires,omitempty"`
	Cost            string         `json:"cost,omitempty"`
	Idempotency     string         `json:"idempotency,omitempty"`
	OutcomeLookup   string         `json:"outcome_lookup,omitempty"`
	Preconditions   []Precondition `json:"preconditions,omitempty"`
	Confirm         *Confirmation  `json:"confirm,omitempty"`
	Body            string         `json:"body,omitempty"`
	Response        string         `json:"response,omitempty"`
	RequestHeaders  []string       `json:"request_headers,omitempty"`
	ResponseHeaders []string       `json:"response_headers,omitempty"`
	PrincipalBound  bool           `json:"principal_bound,omitempty"`
	PrincipalEnd    bool           `json:"principal_end,omitempty"`
}

type RequestShape struct {
	ContentType string `json:"content_type"`
	Variant     string `json:"variant,omitempty"`
}

type Precondition struct {
	In   string `json:"in"`
	Name string `json:"name"`
}

type Confirmation struct {
	Plan        string `json:"plan"`
	ImpactField string `json:"impact_field"`
}

// ManifestContract is the caller's operation index from the verified contract.
// Media and variant names must come from that exact operation's request body.
// External schema references are resolved by the contract reader before
// indexing. Document optionally supplies the root for local JSON references.
type ManifestContract struct {
	Tool       domain.ToolID
	Base       string
	Kind       string
	Operations []ContractOperation
	Document   json.RawMessage
}

type ContractOperation struct {
	Method         string
	Path           string
	OperationID    string
	Requests       map[string]RequestMedia
	Response       string          `json:",omitempty"`
	ResponseSchema json.RawMessage `json:",omitempty"`
}

type RequestMedia struct {
	Schema   json.RawMessage
	Variants map[string]json.RawMessage
}

var (
	shapeFields        = fields("content_type variant")
	preconditionFields = fields("in name")
	confirmFields      = fields("plan impact_field")
	operationFields    = func() policyFields {
		p := fields("id operation method path class remote actor effects blocking requires cost idempotency outcome_lookup body response request_headers response_headers principal_bound principal_end")
		p["shape"], p["preconditions"], p["confirm"] = &shapeFields, &preconditionFields, &confirmFields
		return p
	}()
	manifestFields = policyFields{
		"schema": nil, "tool": nil, "api": nil, "operations": &operationFields, "errors": &httpErrFields,
	}
)

func ReadManifest(raw []byte, contract ManifestContract) (Manifest, error) {
	doc, err := policyDocument(raw, manifestFields, false)
	if err != nil {
		return Manifest{}, err
	}
	var manifest Manifest
	if err := decodeDocument(doc, &manifest); err != nil {
		return Manifest{}, err
	}
	if manifest.Schema != manifestSchema || !slices.Contains(domain.ToolIDs(), contract.Tool) ||
		manifest.Tool != contract.Tool || manifest.API != contract.Base || !validRoute(manifest.API) ||
		contract.Kind == "" || manifest.Operations == nil {
		return Manifest{}, fmt.Errorf("%w: manifest identity", ErrIncompatible)
	}
	for _, value := range doc["operations"].([]any) {
		entry, _ := value.(object)
		for _, key := range []string{"actor", "idempotency", "body", "response", "cost"} {
			if value, exists := entry[key]; exists && (value == nil || value == "") {
				return Manifest{}, fmt.Errorf("%w: empty operation vocabulary value", ErrIncompatible)
			}
		}
		for _, key := range []string{"shape", "confirm"} {
			if value, exists := entry[key]; exists && value == nil {
				return Manifest{}, fmt.Errorf("%w: null operation policy", ErrIncompatible)
			}
		}
	}
	if err := validateErrors(manifest.Errors, true, false); err != nil {
		return Manifest{}, err
	}
	if err := bindOperations(manifest.Operations, contract); err != nil {
		return Manifest{}, err
	}
	return manifest, nil
}

type operationRoute struct{ method, path string }

func bindOperations(entries []Operation, contract ManifestContract) error {
	groups := map[operationRoute][]Operation{}
	ids := map[string]bool{}
	for _, entry := range entries {
		if ids[entry.ID] || !validOperation(entry) {
			return fmt.Errorf("%w: invalid or duplicate operation policy", ErrIncompatible)
		}
		ids[entry.ID] = true
		if entry.Method != "" {
			key := operationRoute{entry.Method, entry.Path}
			groups[key] = append(groups[key], entry)
		}
	}
	index := map[operationRoute]ContractOperation{}
	for _, operation := range contract.Operations {
		key := operationRoute{operation.Method, operation.Path}
		if _, duplicate := index[key]; duplicate {
			return fmt.Errorf("%w: duplicate contract operation route", ErrIncompatible)
		}
		index[key] = operation
	}
	var root any
	if len(contract.Document) != 0 {
		var err error
		root, err = jsonObject(contract.Document)
		if err != nil {
			return err
		}
	}
	for route, group := range groups {
		operation, ok := index[route]
		if !ok || !checkRequestShapes(group, operation, contract.Kind, root) {
			return fmt.Errorf("%w: operation or request shape does not bind to its contract", ErrIncompatible)
		}
	}
	return nil
}

func validOperation(entry Operation) bool {
	if entry.ID == "" || entry.Remote == nil ||
		!oneOf(entry.Class, "read", "read_with_effect", "action", "destructive", "admin_config", "local_only") ||
		!oneOf(entry.Actor, "", "user", "project", "either") || !validEffects(entry.Effects) ||
		!oneOf(entry.Idempotency, "", "none", "natural", "key-optional", "key-required", "key-replay-only") ||
		!oneOf(entry.Body, "", "json", "stream", "none") || !oneOf(entry.Response, "", "json", "stream", "none") ||
		!oneOf(entry.Cost, "", "provider") {
		return false
	}
	if entry.Class == "local_only" && *entry.Remote ||
		entry.Class == "read_with_effect" && len(entry.Effects) == 0 ||
		!oneOf(entry.Class, "read", "local_only") && entry.Idempotency == "" {
		return false
	}
	for _, p := range entry.Preconditions {
		if p.Name == "" || !oneOf(p.In, "body", "header", "query") {
			return false
		}
	}
	if entry.Confirm != nil && (entry.Confirm.Plan == "" || entry.Confirm.ImpactField == "") {
		return false
	}
	if entry.Method == "" && entry.Path == "" {
		return entry.Class == "local_only" && entry.Operation == "" && entry.Shape == nil
	}
	return oneOf(entry.Method, "GET", "PUT", "POST", "DELETE", "OPTIONS", "HEAD", "PATCH", "TRACE") && validRoute(entry.Path)
}

func normalizedMedia(value string) string {
	media, _, err := mime.ParseMediaType(value)
	if err != nil || !strings.Contains(media, "/") || strings.Contains(media, "*") {
		return ""
	}
	return media
}

// MatchRequestShape checks the pinned media type and variant discriminators.
// Registered argument bindings check the operation-specific payload fields.
func MatchRequestShape(contract ManifestContract, op Operation, contentType string, body []byte) bool {
	if op.Body == "stream" {
		media := normalizedMedia(contentType)
		return media != "" && (op.Shape == nil || media == normalizedMedia(op.Shape.ContentType))
	}
	if op.Shape == nil {
		return true
	}
	media := normalizedMedia(contentType)
	if media == "" || media != normalizedMedia(op.Shape.ContentType) {
		return false
	}
	doc, err := jsonObject(body)
	if err != nil {
		return false
	}
	var root any
	if len(contract.Document) != 0 {
		root, err = jsonObject(contract.Document)
		if err != nil {
			return false
		}
	}
	for _, operation := range contract.Operations {
		if operation.Method != op.Method || operation.Path != op.Path {
			continue
		}
		for name, request := range operation.Requests {
			if normalizedMedia(name) != media {
				continue
			}
			schema := request.Schema
			if op.Shape.Variant != "" {
				schema = request.Variants[op.Shape.Variant]
			}
			shape, ok := requestVariant(schema, root)
			if !ok {
				return false
			}
			for _, field := range shape.required {
				if _, present := doc[field]; !present {
					return false
				}
			}
			for field, values := range shape.constraints {
				value, present := doc[field]
				key, scalar := scalarKey(value)
				if !present || !scalar || !slices.Contains(values, key) {
					return false
				}
			}
			for _, forbidden := range shape.forbidden {
				if allFieldsPresent(doc, forbidden) {
					return false
				}
			}
			return true
		}
	}
	return false
}

// RequestObject rejects duplicate JSON field names and preserves number values.
func RequestObject(raw []byte) (map[string]any, error) { return jsonObject(raw) }

func checkRequestShapes(group []Operation, operation ContractOperation, kind string, root any) bool {
	if len(group) > 1 || strings.HasPrefix(kind, "openapi-") {
		if operation.OperationID == "" {
			return false
		}
		if len(group) == 1 && group[0].ID != operation.OperationID {
			return false
		}
	}
	if operation.ResponseSchema != nil {
		if len(group) != 1 || group[0].Response != "json" && group[0].Response != "stream" {
			return false
		}
		if _, ok := requestVariant(operation.ResponseSchema, root); !ok {
			return false
		}
	}
	for _, entry := range group {
		if operation.Response != "" && entry.Response != operation.Response {
			return false
		}
	}
	// Normalize contract media keys once. Aliases cannot identify two different
	// schemas for one media type.
	media := map[string]RequestMedia{}
	for name, request := range operation.Requests {
		key := normalizedMedia(name)
		if _, dup := media[key]; dup || key == "" {
			return false
		}
		media[key] = request
	}
	type boundVariant struct {
		name   string
		shape  variantShape
		stream bool
	}
	bound := map[string][]boundVariant{}
	for _, entry := range group {
		if (entry.Shape != nil || len(group) > 1) &&
			(entry.Shape == nil || entry.Operation == "" || entry.Operation != operation.OperationID) {
			return false
		}
		if entry.Operation != "" && entry.Operation != operation.OperationID {
			return false
		}
		if entry.Shape == nil {
			continue
		}
		mediaType := normalizedMedia(entry.Shape.ContentType)
		request, ok := media[mediaType]
		if !ok {
			return false
		}
		variant := entry.Shape.Variant
		schema := request.Schema
		if variant != "" {
			schema = request.Variants[variant]
			if len(schema) == 0 {
				return false
			}
		}
		shape, ok := requestVariant(schema, root)
		if !ok {
			return false
		}
		stream := entry.Body == "stream"
		for _, other := range bound[mediaType] {
			if stream || other.stream || variant == "" || other.name == "" || variant == other.name || !disjoint(shape, other.shape) {
				return false
			}
		}
		bound[mediaType] = append(bound[mediaType], boundVariant{variant, shape, stream})
	}
	return true
}

type variantShape struct {
	required    []string
	constraints map[string][]string
	forbidden   [][]string
}

func requestVariant(raw json.RawMessage, root any) (variantShape, bool) {
	schema, err := jsonObject(raw)
	if err != nil {
		return variantShape{}, false
	}
	schemaIsRoot := root == nil
	if schemaIsRoot {
		root = schema
	}
	// Resolve pointers in the pinned JSON document. Names alone prove neither
	// membership nor exclusivity, and external refs must already be resolved.
	resolve := func(ref string) (any, bool) {
		uri, err := url.Parse(ref)
		if err != nil || !strings.HasPrefix(ref, "#") || uri.Fragment == "" {
			return nil, false
		}
		return fragmentValue(root, uri.Fragment)
	}
	checked := map[string]bool{}
	var check func(string) error
	check = func(ref string) error {
		if checked[ref] {
			return nil
		}
		checked[ref] = true
		target, ok := resolve(ref)
		if !ok {
			return ErrIncompatible
		}
		// Fragment lookup has already checked the path or anchor's scope.
		return walkReferences(target, true, check)
	}
	if walkReferences(schema, schemaIsRoot, check) != nil {
		return variantShape{}, false
	}
	deref := func(node object) object {
		seen := map[string]bool{}
		for node["$ref"] != nil {
			ref, _ := node["$ref"].(string)
			if seen[ref] {
				return nil
			}
			seen[ref] = true
			target, _ := resolve(ref)
			node, _ = target.(object)
		}
		return node
	}
	schema = deref(schema)
	if schema == nil {
		return variantShape{}, false
	}
	shape := variantShape{constraints: make(map[string][]string)}
	// JSON Schema's required/properties checks apply to objects only.
	if schema["type"] != "object" {
		return shape, true
	}
	required, _ := schema["required"].([]any)
	properties, _ := schema["properties"].(object)
	for _, item := range required {
		name, ok := item.(string)
		if !ok {
			return variantShape{}, false
		}
		shape.required = append(shape.required, name)
		property, _ := properties[name].(object)
		property = deref(property)
		values, _ := property["enum"].([]any)
		if value, exists := property["const"]; exists {
			values = []any{value}
		}
		keys := make([]string, 0, len(values))
		for _, value := range values {
			key, ok := scalarKey(value)
			if !ok {
				keys = nil
				break
			}
			keys = append(keys, key)
		}
		if len(keys) != 0 {
			shape.constraints[name] = keys
		}
	}
	if notRaw, exists := schema["not"]; exists {
		notObj, ok := notRaw.(object)
		if !ok {
			return variantShape{}, false
		}
		notObj = deref(notObj)
		if notObj == nil {
			return variantShape{}, false
		}
		groups, ok := extractForbiddenRequired(notObj, deref)
		if !ok {
			return variantShape{}, false
		}
		shape.forbidden = groups
	}
	return shape, true
}

func isAnnotationKey(key string) bool {
	return key == "title" || key == "description" || key == "$comment"
}

func extractRequiredOnly(node object) ([]string, bool, bool) {
	reqRaw, hasReq := node["required"]
	if !hasReq {
		return nil, false, true
	}
	for k := range node {
		if k != "required" && !isAnnotationKey(k) {
			return nil, false, true
		}
	}
	items, ok := reqRaw.([]any)
	if !ok || len(items) == 0 {
		return nil, true, false
	}
	names := make([]string, 0, len(items))
	for _, item := range items {
		name, ok := item.(string)
		if !ok || name == "" {
			return nil, true, false
		}
		names = append(names, name)
	}
	return names, true, true
}

func extractForbiddenRequired(notObj object, deref func(object) object) ([][]string, bool) {
	if keys, matched, valid := extractRequiredOnly(notObj); matched {
		if !valid {
			return nil, false
		}
		return [][]string{keys}, true
	}
	anyRaw, hasAny := notObj["anyOf"]
	if !hasAny {
		return nil, true
	}
	for k := range notObj {
		if k != "anyOf" && !isAnnotationKey(k) {
			return nil, true
		}
	}
	branches, ok := anyRaw.([]any)
	if !ok {
		return nil, false
	}
	var groups [][]string
	for _, item := range branches {
		branch, ok := item.(object)
		if !ok {
			return nil, false
		}
		branch = deref(branch)
		if branch == nil {
			return nil, false
		}
		if keys, matched, valid := extractRequiredOnly(branch); matched {
			if !valid {
				return nil, false
			}
			groups = append(groups, keys)
		}
	}
	return groups, true
}

func allFieldsPresent(doc map[string]any, fields []string) bool {
	if len(fields) == 0 {
		return false
	}
	for _, field := range fields {
		if _, present := doc[field]; !present {
			return false
		}
	}
	return true
}

func allInSlice(haystack, needles []string) bool {
	if len(needles) == 0 {
		return false
	}
	for _, needle := range needles {
		if !slices.Contains(haystack, needle) {
			return false
		}
	}
	return true
}

func scalarKey(value any) (string, bool) {
	switch v := value.(type) {
	case nil:
		return "null", true
	case bool:
		return strconv.FormatBool(v), true
	case string:
		return "string:" + v, true
	case json.Number:
		text := v.String()
		if len(text) > 256 {
			return "", false
		}
		_, exponent, exp := strings.Cut(strings.ToLower(text), "e")
		if exp {
			n, err := strconv.Atoi(exponent)
			if err != nil || n < -1000 || n > 1000 {
				return "", false
			}
		}
		n, ok := new(big.Rat).SetString(text)
		if ok {
			return "number:" + n.RatString(), true
		}
	}
	return "", false
}

func disjoint(a, b variantShape) bool {
	for field, left := range a.constraints {
		right := b.constraints[field]
		if len(right) != 0 && !slices.ContainsFunc(left, func(value string) bool { return slices.Contains(right, value) }) {
			return true
		}
	}
	for _, group := range a.forbidden {
		if allInSlice(b.required, group) {
			return true
		}
	}
	for _, group := range b.forbidden {
		if allInSlice(a.required, group) {
			return true
		}
	}
	return false
}
