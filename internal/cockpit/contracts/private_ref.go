package contracts

import (
	"net/url"
	"regexp"

	"github.com/rootkernel/gul/internal/cockpit/anchors"
)

var (
	privateRef = regexp.MustCompile(`(?i)aq:[a-z0-9-]+:(?:lock-request|request-key|grant(?:-id)?|mutation-key|plan-token|page-token|credential|token|local-path):`)
	credential = regexp.MustCompile(`(?i)(?:\bbearer\s+\S|\b(?:sk-(?:proj-)?[a-z0-9_-]{12,}|gh[pousr]_[a-z0-9]+)|://[^/\s]+:[^/\s]+@)`)
)

// IsPrivateRef detects private ref kinds and credential material in ref values.
func IsPrivateRef(value string) bool {
	for range 2 {
		decoded, err := url.PathUnescape(value)
		if err != nil || decoded == value {
			break
		}
		value = decoded
	}
	return privateRef.MatchString(value) || credential.MatchString(value)
}

// ValidPublicContextRef reports whether ref is a valid strict I5 ref safe for
// any local or remote browser DTO (§11, R2-09, R3-09, R5-05).
func ValidPublicContextRef(ref string) bool {
	if haepariUnsafe(ref) {
		return false
	}
	_, err := anchors.ParseRef(ref)
	return err == nil
}

// ValidPublicWireContextRef reports whether ref is a valid wire-grammar I5 ref
// safe for browser delivery (used where producer wire refs allow non-canonical
// Git commit lengths, e.g., Dolgorae session summaries).
func ValidPublicWireContextRef(ref string) bool {
	if haepariUnsafe(ref) {
		return false
	}
	_, err := anchors.ParseWireRef(ref)
	return err == nil
}

// PublicContextRefs filters strict I5 refs for browser delivery on both local
// and remote ingresses: strips handle/private/credential/path refs, preserves
// first-seen order, deduplicates, and caps at anchors.MaxRefs (16).
func PublicContextRefs(refs []string) []string {
	return filterPublicContextRefs(refs, ValidPublicContextRef)
}

// PublicWireContextRefs filters wire-grammar I5 refs for browser delivery on
// both local and remote ingresses through the same single handle/path guard.
func PublicWireContextRefs(refs []string) []string {
	return filterPublicContextRefs(refs, ValidPublicWireContextRef)
}

func filterPublicContextRefs(refs []string, valid func(string) bool) []string {
	if len(refs) == 0 {
		return nil
	}
	var out []string
	seen := make(map[string]bool, min(len(refs), anchors.MaxRefs))
	for _, ref := range refs {
		if len(out) == anchors.MaxRefs {
			break
		}
		if seen[ref] || !valid(ref) {
			continue
		}
		seen[ref] = true
		out = append(out, ref)
	}
	return out
}

// publicContextRefsFromAny filters JSON-decoded context_refs slices through the
// single ValidPublicContextRef guard, preserving presence of an empty slice for
// projections that distinguish omitted vs empty arrays.
func publicContextRefsFromAny(value any) ([]string, bool) {
	switch items := value.(type) {
	case []any:
		out := make([]string, 0, min(len(items), anchors.MaxRefs))
		seen := make(map[string]bool, anchors.MaxRefs)
		for _, item := range items {
			if len(out) == anchors.MaxRefs {
				break
			}
			ref, ok := item.(string)
			if !ok || seen[ref] || !ValidPublicContextRef(ref) {
				continue
			}
			seen[ref] = true
			out = append(out, ref)
		}
		return out, true
	case []string:
		out := make([]string, 0, min(len(items), anchors.MaxRefs))
		seen := make(map[string]bool, anchors.MaxRefs)
		for _, ref := range items {
			if len(out) == anchors.MaxRefs {
				break
			}
			if seen[ref] || !ValidPublicContextRef(ref) {
				continue
			}
			seen[ref] = true
			out = append(out, ref)
		}
		return out, true
	default:
		return nil, false
	}
}
