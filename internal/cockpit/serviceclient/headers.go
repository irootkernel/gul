package serviceclient

import (
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
)

func validHeaderName(name string) bool {
	if name == "" {
		return false
	}
	for _, ch := range name {
		if !strings.ContainsRune("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789!#$%&'*+-.^`_|~", ch) {
			return false
		}
	}
	return true
}

func transportHeader(name string) bool {
	switch name {
	case "Authorization", "Host", "Content-Length", "Connection", "Keep-Alive",
		"Proxy-Authenticate", "Proxy-Authorization", "Proxy-Connection",
		"Te", "Trailer", "Transfer-Encoding", "Upgrade":
		return true
	}
	return false
}

func connectionHeaders(headers ...http.Header) map[string]bool {
	nominated := make(map[string]bool)
	for _, h := range headers {
		for name, values := range h {
			if !strings.EqualFold(name, "Connection") {
				continue
			}
			for _, value := range values {
				for field := range strings.SplitSeq(value, ",") {
					nominated[http.CanonicalHeaderKey(strings.TrimSpace(field))] = true
				}
			}
		}
	}
	return nominated
}

func headerAllowed(name string, allow []string) bool {
	for _, pattern := range allow {
		if strings.EqualFold(name, pattern) {
			return true
		}
		if prefix, ok := strings.CutSuffix(strings.ToLower(pattern), "-*"); ok &&
			strings.HasPrefix(strings.ToLower(name), prefix+"-") && len(name) > len(prefix)+1 {
			return true
		}
	}
	return false
}

// A nil allowlist permits all fields that are safe for the transport. Only
// trusted caller and registration headers use that mode.
func copyHeaders(dst, src http.Header, allow []string, nominated map[string]bool) {
	for raw, values := range src {
		name := http.CanonicalHeaderKey(raw)
		if !validHeaderName(name) || transportHeader(name) || nominated[name] {
			continue
		}
		if allow == nil || headerAllowed(name, allow) {
			dst[name] = append(dst[name], values...)
		}
	}
}

func operationHeaders(untrusted, trusted http.Header, allow []string) http.Header {
	nominated := connectionHeaders(untrusted, trusted)
	result := make(http.Header)
	copyHeaders(result, untrusted, slicesOrEmpty(allow), nominated)
	trustedFields := make(http.Header)
	// Hop-by-hop directives from the proxied request cannot suppress
	// independent context supplied by Gul.
	copyHeaders(trustedFields, trusted, nil, connectionHeaders(trusted))
	for name, values := range trustedFields {
		result[name] = values
	}
	return result
}

func responseHeaders(src http.Header, allow []string) http.Header {
	result := make(http.Header)
	copyHeaders(result, src, slicesOrEmpty(allow), connectionHeaders(src))
	return result
}

func slicesOrEmpty(allow []string) []string {
	if allow == nil {
		return []string{}
	}
	return allow
}

func requiredHeaders(names []string, registered http.Header) (http.Header, error) {
	available := make(http.Header)
	copyHeaders(available, registered, nil, connectionHeaders(registered))
	result := make(http.Header)
	for _, raw := range names {
		name := http.CanonicalHeaderKey(raw)
		values := available[name]
		if len(values) == 0 || slices.Contains(values, "") {
			return nil, fmt.Errorf("%w: missing registered protocol header %q", contracts.ErrIncompatible, raw)
		}
		result[name] = values
	}
	return result, nil
}
