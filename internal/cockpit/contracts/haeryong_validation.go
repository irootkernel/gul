package contracts

import (
	"encoding/json"
	"math/big"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// DecodeHaeryongPanelData validates the K2 envelope before extracting the
// original data tokens. Keeping the original bytes matters for plan impact.
func DecodeHaeryongPanelData(status int, raw []byte) (map[string]any, json.RawMessage, error) {
	data, err := HaeryongConsoleData(status, raw)
	if err != nil {
		return nil, nil, err
	}
	var envelope struct{ Data json.RawMessage }
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return nil, nil, err
	}
	return data, envelope.Data, nil
}

var haeryongSchemaDefinitions = sync.OnceValue(func() object {
	root, err := jsonObject([]byte(haeryongSchema))
	if err != nil {
		return nil
	}
	definitions, _ := root["$defs"].(object)
	// CO-K2-Q2 extends only the validator's private copy of this enum.
	item := definitions["lifecycle_impact_item"].(object)
	kind := item["properties"].(object)["kind"].(object)
	kind["enum"] = append(kind["enum"].([]any), "annotation_value", "annotation_revision")
	return definitions
})

func ValidateHaeryongDefinition(name string, value any) bool {
	defs := haeryongSchemaDefinitions()
	schema, _ := defs[name].(object)
	return schema != nil && matchHaeryongSchema(defs, schema, value, 0)
}

func ValidateHaeryongPanelRequest(operation string, value object) bool {
	switch operation {
	case "post-uploads-id-complete":
		return len(value) == 1 && ValidateHaeryongDefinition("checkpoint", value["checkpoint"])
	default:
		name := haeryongDefinitions[operation].request
		return name != "" && ValidateHaeryongDefinition(name, value)
	}
}

func ValidateHaeryongPanelResponse(operation string, value object) bool {
	if operation == "post-imports" {
		return ValidateHaeryongDefinition("import_accepted", value) || ValidateHaeryongDefinition("import_deduplicated", value)
	}
	return ValidateHaeryongDefinition(haeryongDefinitions[operation].response, value)
}

var pinnedSchemaPatterns sync.Map

func matchesHaeryongPattern(pattern, value string) bool {
	cached, ok := pinnedSchemaPatterns.Load(pattern)
	if !ok {
		re, err := regexp.Compile(pattern)
		if err != nil {
			return false
		}
		cached, _ = pinnedSchemaPatterns.LoadOrStore(pattern, re)
	}
	return cached.(*regexp.Regexp).MatchString(value)
}

func matchHaeryongSchema(defs, schema object, value any, depth int) bool {
	if depth > 64 {
		return false
	}
	match := func(child object, v any) bool { return matchHaeryongSchema(defs, child, v, depth+1) }
	if ref, ok := schema["$ref"].(string); ok {
		target, ok := defs[strings.TrimPrefix(ref, "#/$defs/")].(object)
		return ok && match(target, value)
	}
	for _, keyword := range []string{"anyOf", "oneOf"} {
		if choices, ok := schema[keyword].([]any); ok {
			count := 0
			for _, choice := range choices {
				if match(choice.(object), value) {
					count++
				}
			}
			if count == 0 || keyword == "oneOf" && count != 1 {
				return false
			}
		}
	}
	if values, ok := schema["enum"].([]any); ok {
		key, scalar := scalarKey(value)
		if !scalar || !slices.ContainsFunc(values, func(candidate any) bool {
			other, ok := scalarKey(candidate)
			return ok && key == other
		}) {
			return false
		}
	}
	switch schema["type"] {
	case "null":
		return value == nil
	case "boolean":
		_, ok := value.(bool)
		return ok
	case "integer", "number":
		num, ok := value.(json.Number)
		if !ok {
			return false
		}
		if _, ok := scalarKey(num); !ok {
			return false
		}
		n, ok := new(big.Rat).SetString(num.String())
		if !ok || schema["type"] == "integer" && !n.IsInt() {
			return false
		}
		for _, bound := range []string{"minimum", "maximum"} {
			if limit, ok := schema[bound].(json.Number); ok {
				edge, _ := new(big.Rat).SetString(limit.String())
				cmp := n.Cmp(edge)
				if bound == "minimum" && cmp < 0 || bound == "maximum" && cmp > 0 {
					return false
				}
			}
		}
	case "string":
		s, ok := value.(string)
		if !ok || !haeryongSchemaSize(schema, utf8.RuneCountInString(s), "minLength", "maxLength") {
			return false
		}
		if pattern, ok := schema["pattern"].(string); ok && !matchesHaeryongPattern(pattern, s) {
			return false
		}
		switch schema["format"] {
		case "uuid":
			return ConsoleUUID(s)
		case "relative-path":
			return LibraryPage(s)
		case "utc-time":
			_, err := time.Parse(time.RFC3339Nano, s)
			return err == nil && strings.HasSuffix(s, "Z")
		}
	case "array":
		list, ok := value.([]any)
		if !ok || !haeryongSchemaSize(schema, len(list), "minItems", "maxItems") {
			return false
		}
		if item, ok := schema["items"].(object); ok {
			for _, v := range list {
				if !match(item, v) {
					return false
				}
			}
		}
	case "object":
		doc, ok := value.(object)
		if !ok {
			return false
		}
		required, _ := schema["required"].([]any)
		for _, field := range required {
			if _, ok := doc[field.(string)]; !ok {
				return false
			}
		}
		props, _ := schema["properties"].(object)
		for field, v := range doc {
			rule := props[field]
			if rule == nil {
				rule = schema["additionalProperties"]
			}
			switch r := rule.(type) {
			case bool:
				if !r {
					return false
				}
			case object:
				if !match(r, v) {
					return false
				}
			}
		}
	}
	return true
}

func haeryongSchemaSize(schema object, size int, minimum, maximum string) bool {
	if min, ok := schema[minimum].(json.Number); ok {
		n, _ := min.Int64()
		if int64(size) < n {
			return false
		}
	}
	if max, ok := schema[maximum].(json.Number); ok {
		n, _ := max.Int64()
		return int64(size) <= n
	}
	return true
}
