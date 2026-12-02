package contracts

import (
	"net/url"
	"regexp"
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
