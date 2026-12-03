package contracts

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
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
	if err != nil || u.User != nil || u.Path != "" || u.RawQuery != "" || u.ForceQuery ||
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

func DesktopLibraryOrigin(origin string) bool {
	canonical, err := normalizeOrigin(origin)
	return err == nil && origin == canonical && strings.HasPrefix(origin, "http://127.0.0.1:")
}

// LibraryOrigins validates Describe origins and selects only the current shell's
// renderer topology. The returned set is safe to use as CSP source expressions.
func LibraryOrigins(published, reserved []string, desktop bool) ([]string, error) {
	blocked := make(map[string]bool, len(reserved))
	for _, raw := range reserved {
		if raw != "" {
			origin, err := normalizeOrigin(raw)
			if err != nil {
				return nil, err
			}
			blocked[origin] = true
		}
	}
	var result []string
	for _, raw := range published {
		origin, err := normalizeOrigin(raw)
		if err != nil || blocked[origin] {
			return nil, errors.New("invalid or Gul-owned renderer origin")
		}
		u, _ := url.Parse(origin)
		ip := net.ParseIP(u.Hostname())
		local := u.Hostname() == "localhost" || strings.HasSuffix(u.Hostname(), ".localhost") ||
			ip != nil && (ip.IsLoopback() || ip.IsUnspecified())
		if desktop && u.Scheme == "http" && u.Hostname() == "127.0.0.1" && u.Port() != "" ||
			!desktop && u.Scheme == "https" && !local && (ip != nil || strings.Contains(u.Hostname(), ".")) {
			result = append(result, origin)
		}
	}
	slices.Sort(result)
	return slices.Compact(result), nil
}

func LibraryOriginsKey(origins []string) string {
	digest := sha256.Sum256([]byte(strings.Join(origins, " ")))
	return hex.EncodeToString(digest[:])
}

func LibraryHandoff(renderOrigin, raw string, allowed []string) (string, string, bool) {
	origin, err := normalizeOrigin(renderOrigin)
	if err != nil || !slices.Contains(allowed, origin) {
		return "", "", false
	}
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.EscapedPath() != "/__haeryong/handoff" ||
		u.RawQuery != "" || u.ForceQuery || strings.Contains(raw, "#") || u.Opaque != "" {
		return "", "", false
	}
	handoffOrigin, err := normalizeOrigin(u.Scheme + "://" + u.Host)
	if err != nil || origin != handoffOrigin {
		return "", "", false
	}
	return origin, origin + u.Path, true
}
