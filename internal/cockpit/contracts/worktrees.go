package contracts

import (
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"
)

// WorktreeBranchLabel admits a Git-validated name for browser display. Ref
// names can contain path canaries and their percent-encoded forms.
func WorktreeBranchLabel(branch string, privatePaths []string) string {
	value := branch
	for range 3 {
		lower := strings.ToLower(value)
		if len(value) > 4096 || !utf8.ValidString(value) || strings.IndexFunc(value, unicode.IsControl) >= 0 ||
			containsCLIPath(value, "podway") || IsPrivateRef(value) || strings.Contains(lower, "%2f") || strings.Contains(lower, "%5c") {
			return ""
		}
		for _, path := range privatePaths {
			path = strings.ToLower(strings.TrimPrefix(path, "/"))
			if path != "" && strings.Contains(lower, path) {
				return ""
			}
		}
		decoded, err := url.PathUnescape(value)
		if err != nil || decoded == value {
			return branch
		}
		value = decoded
	}
	return ""
}
