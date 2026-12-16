package serviceclient

import (
	"bufio"
	"bytes"
	"fmt"
	"net"
	"net/http"
	"net/textproto"
	"slices"
	"strings"
	"sync"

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

func reservedHeader(name string) bool {
	name = http.CanonicalHeaderKey(name)
	if transportHeader(name) {
		return true
	}
	switch name {
	case "Cookie", "Set-Cookie", "Idempotency-Key", "X-Idempotency-Key", "Idempotency-Mode",
		"Forwarded", "Via", "X-Real-Ip", "Origin", "Referer", "Clear-Site-Data",
		"Refresh", "Location", "Content-Disposition", "Content-Security-Policy",
		"Content-Security-Policy-Report-Only", "Strict-Transport-Security", "X-Content-Type-Options", "Cache-Control",
		"Content-Encoding", "Content-Location", "Alt-Svc", "Link", "Www-Authenticate",
		"Accept-Ch", "Critical-Ch", "Permissions-Policy", "Referrer-Policy",
		// Haepari context carriers are never passed (GUL-COCKPIT §4.6, I7).
		"X-Haepari-Parent-Context", "X-Haepari-Lock-Grant":
		return true
	}
	for _, prefix := range []string{"Aquarium-", "X-Gul-", "X-Forwarded-", "Sec-", "Access-Control-"} {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

func trustedContextHeader(name string) bool {
	switch name {
	case "Aquarium-Origin", "Aquarium-Shell-Origin", "Aquarium-Principal-Ref",
		"Aquarium-Auth-Strength", "Aquarium-Step-Up-At", "Aquarium-Actor",
		"Aquarium-Request-Id", "Aquarium-Client", "Aquarium-Actor-Via",
		"Aquarium-Passive-Read", "Idempotency-Key", "Idempotency-Mode":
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
					name := http.CanonicalHeaderKey(strings.TrimSpace(field))
					if name != "Close" && name != "Keep-Alive" {
						nominated[name] = true
					}
				}
			}
		}
	}
	return nominated
}

// net/http removes the entire Connection field from HTTP/1.1 responses it
// closes. Observe the header block before that normalization so a close token
// cannot conceal other nominations. net/http still owns framing and I/O.
type responseHeaderConn struct {
	net.Conn
	mu      sync.Mutex
	pending *responseHeaderCapture
}

type responseHeaderCapture struct {
	raw        []byte
	connection []string
	complete   bool
	upload     *uploadBody
}

func (c *responseHeaderConn) beginResponse(upload *uploadBody) *responseHeaderCapture {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.pending = &responseHeaderCapture{upload: upload}
	return c.pending
}

func (c *responseHeaderConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	c.mu.Lock()
	capture := c.pending
	var upload *uploadBody
	if capture != nil && !capture.complete && (capture.read(p[:n]) || err != nil) {
		switch {
		case !capture.complete:
			upload, c.pending = capture.upload, nil
		case capture.upload == nil:
			c.pending = nil
		}
	}
	c.mu.Unlock()
	if upload != nil {
		upload.abortRead()
	}
	return n, err
}

func (c *responseHeaderConn) Close() error {
	err := c.Conn.Close()
	c.mu.Lock()
	capture := c.pending
	c.pending = nil
	c.mu.Unlock()
	if capture != nil && capture.upload != nil {
		capture.upload.abortRead()
	}
	return err
}

// read observes only headers. An informational response starts a new block.
func (c *responseHeaderCapture) read(p []byte) (done bool) {
	const maxHeaderBytes = 10 << 20 // Match the HTTP transport's default.
	for len(p) != 0 {
		end := bytes.IndexByte(p, '\n')
		if end == -1 {
			end = len(p) - 1
		}
		if len(c.raw)+end+1 > maxHeaderBytes {
			c.raw = nil
			return true
		}
		c.raw = append(c.raw, p[:end+1]...)
		p = p[end+1:]
		if !bytes.HasSuffix(c.raw, []byte("\n\r\n")) && !bytes.HasSuffix(c.raw, []byte("\n\n")) {
			continue
		}
		reader := textproto.NewReader(bufio.NewReader(bytes.NewReader(c.raw)))
		line, err := reader.ReadLine()
		c.raw = nil
		_, status, ok := strings.Cut(line, " ")
		if err != nil || !ok {
			return true
		}
		status, _, _ = strings.Cut(strings.TrimLeft(status, " "), " ")
		if len(status) == 3 && status[0] == '1' && status != "101" {
			continue
		}
		header, err := reader.ReadMIMEHeader()
		if err == nil {
			c.connection, c.complete = header.Values("Connection"), true
		}
		return true
	}
	return false
}

func (c *responseHeaderConn) restoreConnection(resp *http.Response, capture *responseHeaderCapture) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !capture.complete {
		return false
	}
	if len(capture.connection) != 0 {
		resp.Header["Connection"] = capture.connection
	}
	return true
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

// A nil allowlist permits all nonreserved fields for internal protocol use.
func copyHeaders(dst, src http.Header, allow []string, nominated map[string]bool, trusted bool) {
	for raw, values := range src {
		name := http.CanonicalHeaderKey(raw)
		if !validHeaderName(name) || nominated[name] || reservedHeader(name) && !(trusted && trustedContextHeader(name)) {
			continue
		}
		if allow == nil || headerAllowed(name, allow) {
			dst[name] = append(dst[name], values...)
		}
	}
}

func operationHeaders(untrusted, trusted http.Header, allow []string) http.Header {
	result := FilterRequestHeaders(untrusted, allow)
	trustedFields := make(http.Header)
	// Hop-by-hop directives from the proxied request cannot suppress
	// independent context supplied by Gul.
	copyHeaders(trustedFields, trusted, nil, connectionHeaders(trusted), true)
	for name, values := range trustedFields {
		result[name] = values
	}
	return result
}

// FilterRequestHeaders returns the caller fields that survive manifest and
// transport filtering, before trusted context or registration is applied.
func FilterRequestHeaders(untrusted http.Header, allow []string) http.Header {
	result := make(http.Header)
	copyHeaders(result, untrusted, slicesOrEmpty(allow), connectionHeaders(untrusted), false)
	return result
}

func responseHeaders(src http.Header, allow []string) http.Header {
	result := make(http.Header)
	copyHeaders(result, src, slicesOrEmpty(allow), connectionHeaders(src), false)
	return result
}

func slicesOrEmpty(allow []string) []string {
	if allow == nil {
		return []string{}
	}
	return allow
}

func requiredHeaders(names []string, registered http.Header) (http.Header, error) {
	if err := validateProtocolHeaders(registered); err != nil {
		return nil, err
	}
	available := make(http.Header)
	copyHeaders(available, registered, nil, nil, false)
	result := make(http.Header)
	for _, raw := range names {
		name := http.CanonicalHeaderKey(raw)
		values := available[name]
		if reservedHeader(name) || len(values) == 0 || slices.Contains(values, "") {
			return nil, fmt.Errorf("%w: missing registered protocol header %q", contracts.ErrIncompatible, raw)
		}
		result[name] = values
	}
	return result, nil
}

func validateProtocolHeaders(headers http.Header) error {
	for name := range headers {
		if !validHeaderName(name) || reservedHeader(name) {
			return fmt.Errorf("%w: reserved registered protocol header", contracts.ErrIncompatible)
		}
	}
	return nil
}
