package anchors

import (
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"
)

const (
	maxRefs         = 16
	maxCarrierBytes = 4096
)

type Diagnostic string

const (
	AmbientIgnored  Diagnostic = "ambient_ignored"
	AmbientDropped  Diagnostic = "ambient_dropped"
	ExportTruncated Diagnostic = "export_truncated"
)

var (
	errTooManyRefs     = errors.New("too many context refs")
	errInvalidHeader   = errors.New("invalid context header")
	errCarrierTooLarge = errors.New("context carrier exceeds byte limit")
)

func ParseExplicit(values []string) ([]Ref, error) {
	if len(values) > maxRefs {
		return nil, errTooManyRefs
	}
	refs := make([]Ref, 0, len(values))
	for _, value := range values {
		ref, err := ParseRef(value)
		if err != nil {
			return nil, err
		}
		refs = append(refs, ref)
	}
	return uniqueRefs(refs), nil
}

func EncodeExplicit(refs []Ref) ([]string, error) {
	valid, err := validateExplicit(refs)
	if err != nil {
		return nil, err
	}
	values := make([]string, 0, len(valid))
	for _, ref := range valid {
		values = append(values, string(ref))
	}
	return values, nil
}

func validateExplicit(refs []Ref) ([]Ref, error) {
	if len(refs) > maxRefs {
		return nil, errTooManyRefs
	}
	for _, ref := range refs {
		if _, err := ParseRef(string(ref)); err != nil {
			return nil, err
		}
	}
	return uniqueRefs(refs), nil
}

func uniqueRefs(refs []Ref) []Ref {
	unique := make([]Ref, 0, len(refs))
	seen := make(map[Ref]bool, len(refs))
	for _, ref := range refs {
		if !seen[ref] {
			seen[ref] = true
			unique = append(unique, ref)
		}
	}
	return unique
}

func ParseHeader(values []string) ([]Ref, error) {
	if len(values) == 0 {
		return nil, nil
	}
	if len(values) != 1 {
		return nil, errInvalidHeader
	}
	if len(values[0]) > maxCarrierBytes {
		return nil, errCarrierTooLarge
	}
	parts := strings.Split(values[0], ",")
	for i := 1; i < len(parts); i++ {
		parts[i] = strings.TrimPrefix(parts[i], " ")
	}
	return ParseExplicit(parts)
}

func ParseAmbient(raw *string) ([]Ref, Diagnostic) {
	if raw == nil {
		return nil, ""
	}
	if len(*raw) > maxCarrierBytes || !utf8.ValidString(*raw) {
		return nil, AmbientIgnored
	}
	var object map[string]json.RawMessage
	if json.Unmarshal([]byte(*raw), &object) != nil || string(object["v"]) != "1" {
		return nil, AmbientIgnored
	}
	array := object["refs"]
	if len(array) == 0 || array[0] != '[' {
		return nil, AmbientIgnored
	}
	var values []json.RawMessage
	if json.Unmarshal(array, &values) != nil {
		return nil, AmbientIgnored
	}
	refs := make([]Ref, 0, len(values))
	var diagnostic Diagnostic
	for _, value := range values {
		var text string
		if json.Unmarshal(value, &text) != nil {
			diagnostic = AmbientDropped
			continue
		}
		ref, err := ParseRef(text)
		if err != nil {
			diagnostic = AmbientDropped
			continue
		}
		refs = append(refs, ref)
	}
	return refs, diagnostic
}

func Merge(explicit []Ref, rawAmbient *string) ([]Ref, Diagnostic, error) {
	refs, err := validateExplicit(explicit)
	if err != nil {
		return nil, "", err
	}
	seen := make(map[Ref]bool, maxRefs)
	for _, ref := range refs {
		seen[ref] = true
	}
	ambient, diagnostic := ParseAmbient(rawAmbient)
	for _, ref := range ambient {
		if seen[ref] {
			continue
		}
		if len(refs) == maxRefs {
			diagnostic = AmbientDropped
			break
		}
		refs = append(refs, ref)
		seen[ref] = true
	}
	return refs, diagnostic, nil
}

func EncodeHeader(refs []Ref) (string, error) {
	value, _, err := encodeCarrier(refs, formatHeader, false)
	return value, err
}

func EncodeAmbient(refs []Ref) (string, error) {
	value, _, err := encodeCarrier(refs, formatAmbient, false)
	return value, err
}

func ExportHeader(refs []Ref) (string, Diagnostic, error) {
	return encodeCarrier(refs, formatHeader, true)
}

func ExportAmbient(refs []Ref) (string, Diagnostic, error) {
	return encodeCarrier(refs, formatAmbient, true)
}

func formatHeader(values []string) string {
	return strings.Join(values, ",")
}

func formatAmbient(values []string) string {
	const prefix = "{\"v\":1,\"refs\":["
	if len(values) == 0 {
		return prefix + "]}"
	}
	// The ref grammar excludes characters requiring JSON string escaping.
	return prefix + "\"" + strings.Join(values, "\",\"") + "\"]}"
}

func encodeCarrier(refs []Ref, format func([]string) string, truncate bool) (string, Diagnostic, error) {
	values, err := EncodeExplicit(refs)
	if err != nil {
		return "", "", err
	}
	value := format(values)
	if len(value) <= maxCarrierBytes {
		return value, "", nil
	}
	if !truncate {
		return "", "", errCarrierTooLarge
	}
	for len(value) > maxCarrierBytes {
		values = values[:len(values)-1]
		value = format(values)
	}
	return value, ExportTruncated, nil
}
