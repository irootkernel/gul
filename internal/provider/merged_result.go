package provider

import (
	"encoding/hex"
	"encoding/json"
	"net/url"
	"strings"
	"unicode/utf8"
)

func closedResultObject(value any, fields ...string) (map[string]any, bool) {
	object, ok := value.(map[string]any)
	if !ok || len(object) != len(fields) {
		return nil, false
	}
	for _, field := range fields {
		if _, ok := object[field]; !ok {
			return nil, false
		}
	}
	return object, true
}
func resultString(value any, max int) (string, bool) {
	v, ok := value.(string)
	return v, ok && v != "" && utf8.ValidString(v) && len(v) <= max
}
func resultStringList(value any, min, max, length int, unique bool) bool {
	values, ok := value.([]any)
	if !ok || len(values) < min || len(values) > max {
		return false
	}
	seen := map[string]bool{}
	for _, item := range values {
		v, ok := resultString(item, length)
		if !ok || unique && seen[v] {
			return false
		}
		seen[v] = true
	}
	return true
}
func jsonBytesRef(value any) bool {
	m, ok := closedResultObject(value, "byte_length", "sha256")
	if !ok {
		return false
	}
	n, ok := m["byte_length"].(json.Number)
	if !ok {
		return false
	}
	length, err := n.Int64()
	if err != nil || length < 0 || length > MaximumOriginal {
		return false
	}
	digest, ok := m["sha256"].(string)
	return ok && ResultDigestValid(digest)
}
func mergedSourceJSON(value any) (map[string]any, bool) {
	m, ok := closedResultObject(value, "entry_key", "worker_ref", "task_ref", "role_snapshot_digest", "agent_configuration_digest", "accepted_task_digest", "state", "result_digest", "safe_failure_code")
	if !ok {
		return nil, false
	}
	if _, ok := resultString(m["entry_key"], 256); !ok {
		return nil, false
	}
	for _, name := range []string{"worker_ref", "task_ref"} {
		if m[name] != nil {
			if _, ok := resultString(m[name], 4096); !ok {
				return nil, false
			}
		}
	}
	for _, name := range []string{"role_snapshot_digest", "agent_configuration_digest", "accepted_task_digest", "result_digest"} {
		if m[name] != nil {
			v, ok := m[name].(string)
			if !ok || !ResultDigestValid(v) {
				return nil, false
			}
		}
	}
	state, ok := m["state"].(string)
	if !ok {
		return nil, false
	}
	switch state {
	case "completed", "failed", "cancelled", "expired":
		if m["result_digest"] == nil {
			return nil, false
		}
	case "unknown", "missing":
		if m["result_digest"] != nil {
			return nil, false
		}
	default:
		return nil, false
	}
	if m["safe_failure_code"] != nil {
		code, ok := resultString(m["safe_failure_code"], 128)
		if !ok || state == "completed" {
			return nil, false
		}
		for _, c := range code {
			if c != '_' && (c < 'A' || c > 'Z') && (c < '0' || c > '9') {
				return nil, false
			}
		}
	}
	return m, true
}
func evidenceObject(value any) bool {
	m, ok := value.(map[string]any)
	if !ok {
		return false
	}
	kind, _ := m["kind"].(string)
	git := func(v any) bool {
		s, ok := v.(string)
		if !ok || len(s) != 40 && len(s) != 64 || s != strings.ToLower(s) {
			return false
		}
		_, err := hex.DecodeString(s)
		return err == nil
	}
	switch kind {
	case "git_blob":
		if _, ok := closedResultObject(value, "kind", "commit", "blob", "path", "line_start", "line_end"); !ok || !git(m["commit"]) || !git(m["blob"]) {
			return false
		}
		p, ok := m["path"].(string)
		if !ok || !safeResultPath(p) {
			return false
		}
		for _, name := range []string{"line_start", "line_end"} {
			if m[name] != nil {
				n, ok := m[name].(json.Number)
				if !ok {
					return false
				}
				i, err := n.Int64()
				if err != nil || i < 1 || i > 9007199254740991 {
					return false
				}
			}
		}
	case "git_object":
		if _, ok := closedResultObject(value, "kind", "object"); !ok || !git(m["object"]) {
			return false
		}
	case "accepted_context":
		if _, ok := closedResultObject(value, "kind", "identity", "content"); !ok || !jsonBytesRef(m["content"]) {
			return false
		}
		if _, ok := resultString(m["identity"], 4096); !ok {
			return false
		}
	case "url":
		if _, ok := closedResultObject(value, "kind", "url", "content"); !ok || !jsonBytesRef(m["content"]) {
			return false
		}
		s, ok := resultString(m["url"], 4096)
		if !ok {
			return false
		}
		u, err := url.Parse(s)
		if err != nil || u.Scheme == "" {
			return false
		}
	default:
		return false
	}
	return true
}
func mergedFindingJSON(value any, key string) bool {
	m, ok := closedResultObject(value, "finding_key", "claim", "kind", "stance", "confidence", "evidence", "covered_questions", "limitations")
	if !ok || m["finding_key"] != key {
		return false
	}
	if _, ok := resultString(m["claim"], 8192); !ok {
		return false
	}
	if m["kind"] != "defect" && m["kind"] != "requirement" && m["kind"] != "risk" && m["kind"] != "observation" {
		return false
	}
	if m["stance"] != "supports" && m["stance"] != "opposes" && m["stance"] != "neutral" {
		return false
	}
	if m["confidence"] != "high" && m["confidence"] != "medium" && m["confidence"] != "low" {
		return false
	}
	evidence, ok := m["evidence"].([]any)
	if !ok || len(evidence) == 0 || len(evidence) > 64 {
		return false
	}
	for _, e := range evidence {
		if !evidenceObject(e) {
			return false
		}
	}
	return resultStringList(m["covered_questions"], 1, 64, 128, true) && resultStringList(m["limitations"], 0, 64, 4096, false)
}

// CheckedMergedOutputJSON recognizes the pinned merged_output body, not the
// distinct merged identity or the protobuf projection. It never merges inputs.
func CheckedMergedOutputJSON(data []byte) bool {
	if len(data) > 32<<20 {
		return false
	}
	var raw any
	if err := StrictResultJSON(data, &raw); err != nil {
		return false
	}
	// Preserve JSON integers for the closed evidence/BytesRef validation.
	d := json.NewDecoder(strings.NewReader(string(data)))
	d.UseNumber()
	if err := d.Decode(&raw); err != nil {
		return false
	}
	m, ok := closedResultObject(raw, "schema", "algorithm", "groups", "coverage")
	if !ok || m["schema"] != "dolgorae.merged-findings-output/v1" || m["algorithm"] != "merge-exact-findings-v1" {
		return false
	}
	coverage, ok := m["coverage"].([]any)
	if !ok || len(coverage) == 0 || len(coverage) > 64 {
		return false
	}
	sources := map[string]map[string]any{}
	for _, row := range coverage {
		source, ok := mergedSourceJSON(row)
		if !ok {
			return false
		}
		key := source["entry_key"].(string)
		if sources[key] != nil {
			return false
		}
		sources[key] = source
	}
	groups, ok := m["groups"].([]any)
	if !ok || len(groups) > 4096 {
		return false
	}
	keys := map[string]bool{}
	total := 0
	for _, row := range groups {
		g, ok := closedResultObject(row, "finding_key", "variants", "conflict")
		if !ok {
			return false
		}
		key, ok := resultString(g["finding_key"], 256)
		if !ok || keys[key] {
			return false
		}
		keys[key] = true
		variants, ok := g["variants"].([]any)
		if !ok || len(variants) == 0 || len(variants) > 64 {
			return false
		}
		conflict, ok := g["conflict"].(bool)
		if !ok || conflict != (len(variants) > 1) {
			return false
		}
		for _, row := range variants {
			v, ok := closedResultObject(row, "finding", "source_entry_keys")
			if !ok || !mergedFindingJSON(v["finding"], key) || !resultStringList(v["source_entry_keys"], 1, 64, 256, true) {
				return false
			}
			total++
			if total > 4096 {
				return false
			}
			for _, sourceKey := range v["source_entry_keys"].([]any) {
				source := sources[sourceKey.(string)]
				if source == nil || source["state"] != "completed" {
					return false
				}
			}
		}
	}
	return true
}
