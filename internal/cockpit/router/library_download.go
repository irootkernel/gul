package router

import (
	"fmt"
	"path"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

var reservedDownloadName = regexp.MustCompile(`(?i)^(con|prn|aux|nul|com[1-9¹²³]|lpt[1-9¹²³])(?:\.|$)`)

func libraryDisposition(logicalPath string) string {
	name := strings.Trim(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || strings.ContainsRune("/\\:*?\"<>|", r) {
			return '_'
		}
		return r
	}, path.Base(logicalPath)), ". ")
	for len(name) > 160 {
		_, width := utf8.DecodeLastRuneInString(name)
		name = name[:len(name)-width]
	}
	name = strings.TrimRight(name, ". ")
	if name == "" || reservedDownloadName.MatchString(name) {
		name = "library-file"
	}
	var encoded strings.Builder
	for _, b := range []byte(name) {
		if b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' || strings.ContainsRune("!#$&+-.^_`|~", rune(b)) {
			encoded.WriteByte(b)
		} else {
			fmt.Fprintf(&encoded, "%%%02X", b)
		}
	}
	return fmt.Sprintf("attachment; filename=%q; filename*=UTF-8''%s", downloadFilename(name), encoded.String())
}

func sameValidator(request, response string) bool {
	return response != "" && (request == "*" || request != "" && strings.TrimPrefix(request, "W/") == strings.TrimPrefix(response, "W/"))
}

func validRangeETag(request, response string) bool {
	return !validETag(request) || !strings.HasPrefix(request, "W/") && request == response
}

func matchesByteRange(request, response string) bool {
	_, requested, _ := strings.Cut(request, "=")
	first, last, split := strings.Cut(requested, "-")
	_, returned, _ := strings.Cut(response, " ")
	bounds, size, _ := strings.Cut(returned, "/")
	start, end, _ := strings.Cut(bounds, "-")
	a, aOK := byteNumber(start)
	b, bOK := byteNumber(end)
	n, nOK := byteNumber(size)
	if !split || !aOK || !bOK || !nOK || n <= b {
		return false
	}
	if first == "" {
		length, ok := byteNumber(last)
		return ok && length > 0 && a == n-min(length, n) && b == n-1
	}
	from, ok := byteNumber(first)
	if !ok || from != a {
		return false
	}
	if last == "" {
		return b == n-1
	}
	to, ok := byteNumber(last)
	return ok && b == min(to, n-1)
}
