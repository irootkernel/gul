package contracts

import (
	"errors"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

const LibraryViewPath = "/cockpit/library/view"
const LibraryLogicalPrefix = "/cockpit/library/route/"

var originName = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9.-]*[a-z0-9])?$`)
var numericHost = regexp.MustCompile(`(?:^|\.)(?:[0-9]+|0x[0-9a-f]+)$`)
var libraryID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

func LibraryID(id string) bool { return libraryID.MatchString(id) }

func LibraryPage(page string) bool {
	if len(page) > 4096 || strings.Contains(strings.SplitN(page, "/", 2)[0], ":") || strings.ContainsAny(page, "\\") || strings.ContainsFunc(page, func(r rune) bool { return r < 32 || r == 127 }) {
		return false
	}
	for segment := range strings.SplitSeq(page, "/") {
		if segment == "" || segment == "." || segment == ".." {
			return false
		}
	}
	return true
}

func normalizeOrigin(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Path != "" || u.RawQuery != "" || u.ForceQuery || strings.HasSuffix(u.Host, ":") ||
		u.Fragment != "" || u.Opaque != "" || strings.Contains(raw, "#") ||
		(u.Scheme != "http" && u.Scheme != "https") {
		return "", errors.New("invalid content origin")
	}
	name := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if ip := net.ParseIP(name); ip != nil {
		name = ip.String()
		if strings.Contains(name, ":") {
			name = "[" + name + "]"
		}
	} else if !originName.MatchString(name) || len(name) > 253 || strings.Contains(name, "..") || numericHost.MatchString(name) {
		return "", errors.New("invalid content origin hostname")
	}
	port := u.Port()
	if port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return "", errors.New("invalid content origin port")
		}
		if u.Scheme == "http" && n == 80 || u.Scheme == "https" && n == 443 {
			port = ""
		} else {
			port = ":" + strconv.Itoa(n)
		}
	}
	return u.Scheme + "://" + name + port, nil
}

// ValidLibraryOrigin accepts a bare HTTP(S) origin without credentials or a path.
func ValidLibraryOrigin(origin string) bool {
	_, err := normalizeOrigin(origin)
	return err == nil
}

func DesktopLibraryOrigin(origin string) bool {
	canonical, err := normalizeOrigin(origin)
	return err == nil && origin == canonical && strings.HasPrefix(origin, "http://127.0.0.1:")
}

const (
	RenderProxyVersionPrefix = "/r/"
	RenderProxyDraftPrefix   = "/rd/"
	RenderLoaderPath         = "/__haeryong/loader.js"
)

var renderCapabilityToken = regexp.MustCompile(`^[A-Za-z0-9_-]{16,128}$`)

// ParseRenderProxyPath classifies single-gateway Haeryong renderer paths:
// /__haeryong/loader.js ("loader"), /r/{token}/{subpath...} ("version"), and
// /rd/{token}/{subpath...} ("draft"). Escaped separators, double-escapes, and
// dot segments fail closed while valid percent-encoded UTF-8/space paths pass.
func ParseRenderProxyPath(escapedPath string) (kind, token, rest string, ok bool) {
	if strings.ContainsAny(escapedPath, "\\#?") {
		return "", "", "", false
	}
	if escapedPath == RenderLoaderPath {
		return "loader", "", "", true
	}
	var tail string
	switch {
	case strings.HasPrefix(escapedPath, RenderProxyVersionPrefix):
		kind = "version"
		tail = strings.TrimPrefix(escapedPath, RenderProxyVersionPrefix)
	case strings.HasPrefix(escapedPath, RenderProxyDraftPrefix):
		kind = "draft"
		tail = strings.TrimPrefix(escapedPath, RenderProxyDraftPrefix)
	default:
		return "", "", "", false
	}
	tok, sub, hasSlash := strings.Cut(tail, "/")
	if !hasSlash || !renderCapabilityToken.MatchString(tok) {
		return "", "", "", false
	}
	if sub != "" && !validEscapedRenderSubpath(sub) {
		return "", "", "", false
	}
	return kind, tok, sub, true
}

func validEscapedRenderSubpath(sub string) bool {
	lower := strings.ToLower(sub)
	if strings.Contains(lower, "%2f") || strings.Contains(lower, "%5c") ||
		strings.Contains(lower, "%00") || strings.Contains(lower, "%25") {
		return false
	}
	for segment := range strings.SplitSeq(sub, "/") {
		if segment == "" {
			return false
		}
		decodedSeg, err := url.PathUnescape(segment)
		if err != nil || !utf8.ValidString(decodedSeg) || decodedSeg == "" ||
			decodedSeg == "." || decodedSeg == ".." || strings.ContainsAny(decodedSeg, "/\\") {
			return false
		}
	}
	decodedSub, err := url.PathUnescape(sub)
	if err != nil || !utf8.ValidString(decodedSub) {
		return false
	}
	return LibraryPage(decodedSub)
}

// IsRenderProxyPath reports whether escapedPath targets /r/{token}/...,
// /rd/{token}/..., or /__haeryong/loader.js.
func IsRenderProxyPath(escapedPath string) bool {
	_, _, _, ok := ParseRenderProxyPath(escapedPath)
	return ok
}
