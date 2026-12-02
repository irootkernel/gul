// Package anchors computes advisory workspace refs and validates I5 carriers.
package anchors

import (
	"errors"
	"regexp"
	"strings"
)

const MaxRefBytes = 256

type Ref string

var (
	refPattern    = regexp.MustCompile("^aq:[a-z][a-z0-9]{0,31}:[a-z][a-z0-9-]{0,31}:[A-Za-z0-9][A-Za-z0-9._-]{0,186}$")
	errInvalidRef = errors.New("invalid context ref")
)

// ParseWireRef validates the common I5 ref grammar and byte limit.
func ParseWireRef(raw string) (Ref, error) {
	if len(raw) > MaxRefBytes || !refPattern.MatchString(raw) {
		return "", errInvalidRef
	}
	return Ref(raw), nil
}

func ParseRef(value string) (Ref, error) {
	ref, err := ParseWireRef(value)
	if err != nil {
		return "", err
	}
	parts := strings.SplitN(value, ":", 4)
	if parts[1] == "git" {
		id := parts[3]
		switch parts[2] {
		case "commit":
			if (len(id) != 40 && len(id) != 64) || !lowerHex(id) {
				return "", errInvalidRef
			}
		case "repo", "worktree":
			if len(id) != 64 || !lowerHex(id) {
				return "", errInvalidRef
			}
		}
	}
	return ref, nil
}

func lowerHex(value string) bool {
	for _, c := range value {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}
