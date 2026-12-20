package api

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/textproto"
	"slices"
	"strings"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/router"
)

const (
	inertRenderCSP    = "default-src 'none'; sandbox; frame-ancestors 'none'"
	sandboxRenderCSP  = "sandbox allow-scripts allow-forms allow-popups; frame-ancestors 'self'"
	renderProxyMaxErr = 4096
)

// LibraryRenderProxy proxies single-port opaque-sandbox renderer traffic
// (/r/{token}/..., /rd/{token}/..., and /__haeryong/loader.js) to Haeryong's
// UDS-attested 127.0.0.1 content listener after live UDS peer-UID and session
// binding verification on both HTTPS and Desktop Library listeners.
func (b *BrowserBoundary) LibraryRenderProxy(routes *router.Router) http.Handler {
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	client := &http.Client{
		Timeout: 15 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
		Transport: &http.Transport{
			Proxy: nil,
			DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
				host, _, err := net.SplitHostPort(addr)
				if err != nil || host != "127.0.0.1" {
					return nil, errors.New("render proxy requires 127.0.0.1 upstream")
				}
				return dialer.DialContext(ctx, "tcp4", addr)
			},
			MaxIdleConnsPerHost: 8,
		},
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		setInertHeaders := func() {
			w.Header().Set("Content-Security-Policy", inertRenderCSP)
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("Referrer-Policy", "no-referrer")
		}
		deny := func(status int, code, reason, ingressClass, message string) {
			setInertHeaders()
			ObserveRejection(ctx, code, reason, ingressClass)
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.WriteHeader(status)
			if r.Method != http.MethodHead {
				_, _ = io.WriteString(w, message)
			}
		}

		var (
			ingressClass router.Ingress
			ingressLabel string
			shellOrigin  string
			originTag    string
		)
		if r.TLS == nil {
			if b == nil || b.libraryOrigin == "" || r.Host != strings.TrimPrefix(b.libraryOrigin, "http://") || !DirectLoopback(r) {
				deny(http.StatusForbidden, "permission_denied", "render_origin_denied", string(router.DesktopLibrary), "render access denied")
				return
			}
			ingressClass = router.DesktopLibrary
			ingressLabel = string(router.DesktopLibrary)
			shellOrigin = b.libraryOrigin
			originTag = "local"
		} else {
			origin := "https://" + r.Host
			verified, _ := ctx.Value(verifiedServeKey{}).(bool)
			if b == nil || !verified || !b.origins[origin] || origin == b.localOrigin {
				deny(http.StatusForbidden, "permission_denied", "render_origin_denied", string(remoteIngress), "render access denied")
				return
			}
			ingressClass = router.Remote
			ingressLabel = string(remoteIngress)
			shellOrigin = origin
			originTag = "remote"
		}
		SetIngressClass(ctx, ingressLabel)

		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			deny(http.StatusMethodNotAllowed, "method_not_allowed", "render_method_denied", ingressLabel, "method not allowed")
			return
		}
		if slices.Contains(r.Header.Values("Sec-Fetch-Dest"), "document") {
			deny(http.StatusForbidden, "permission_denied", "render_top_level_navigation_denied", ingressLabel, "render document cannot open top-level")
			return
		}
		wirePath := r.URL.RawPath
		if wirePath == "" {
			wirePath = r.URL.EscapedPath()
		}
		kind, token, _, ok := contracts.ParseRenderProxyPath(wirePath)
		if !ok {
			deny(http.StatusNotFound, "not_found", "route_not_found", ingressLabel, "not found")
			return
		}
		if routes == nil {
			deny(http.StatusServiceUnavailable, "unavailable", "render_unavailable", ingressLabel, "render unavailable")
			return
		}

		checkCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		var upstreamOrigin string
		var authorized bool
		if kind == "loader" {
			upstreamOrigin, authorized = routes.ResolveRenderLoader(checkCtx, shellOrigin, ingressClass, b.LibraryReservedOrigins())
		} else {
			upstreamOrigin, authorized = routes.AuthorizeRenderProxy(checkCtx, shellOrigin, ingressClass, kind, token, b.LibraryReservedOrigins())
		}
		cancel()
		if !authorized || !contracts.DesktopLibraryOrigin(upstreamOrigin) {
			reason := "render_proxy_denied"
			if kind == "loader" {
				reason = "render_loader_denied"
			}
			deny(http.StatusForbidden, "permission_denied", reason, ingressLabel, "render access denied")
			return
		}

		targetURL := upstreamOrigin + wirePath
		if r.URL.RawQuery != "" {
			targetURL += "?" + r.URL.RawQuery
		}
		outReq, err := http.NewRequestWithContext(ctx, r.Method, targetURL, nil)
		if err != nil {
			deny(http.StatusBadRequest, "invalid_request", "fix_request", ingressLabel, "invalid request")
			return
		}
		nominated := connectionHeaderTokens(r.Header)
		for _, name := range []string{
			"Accept", "Range", "If-Range", "If-Match", "If-None-Match",
			"If-Modified-Since", "If-Unmodified-Since", "Sec-Fetch-Dest", "Sec-Fetch-Mode",
		} {
			if nominated[strings.ToLower(name)] {
				continue
			}
			for _, value := range r.Header.Values(name) {
				if cleanHeaderValue(value) {
					outReq.Header.Add(name, value)
				}
			}
		}
		// Never forward inbound Cookie, Authorization, Aquarium-*, X-Gul-*, or
		// X-Forwarded-* headers; emit Gul's verified shell & origin tags once.
		outReq.Header.Set("Aquarium-Shell-Origin", shellOrigin)
		outReq.Header.Set("Aquarium-Origin", originTag)

		resp, err := client.Do(outReq)
		if err != nil {
			deny(http.StatusBadGateway, "unavailable", "render_upstream_unavailable", ingressLabel, "render upstream unavailable")
			return
		}
		defer resp.Body.Close()

		if resp.StatusCode >= 300 && resp.StatusCode < 400 && resp.StatusCode != http.StatusNotModified {
			deny(http.StatusBadGateway, "tool_redirect", "render_upstream_redirect", ingressLabel, "render redirect blocked")
			return
		}
		if resp.StatusCode >= 400 {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, renderProxyMaxErr))
			code, reason := "render_upstream_error", "render_upstream_error"
			switch resp.StatusCode {
			case http.StatusForbidden, http.StatusGone:
				code, reason = "permission_denied", "render_proxy_denied"
			case http.StatusNotFound:
				code, reason = "not_found", "route_not_found"
			case http.StatusRequestedRangeNotSatisfiable:
				code, reason = "range_not_satisfiable", "fix_request"
			}
			deny(resp.StatusCode, code, reason, ingressLabel, http.StatusText(resp.StatusCode))
			return
		}

		respNominated := connectionHeaderTokens(resp.Header)
		for _, name := range []string{
			"Content-Type", "Content-Length", "ETag", "Last-Modified",
			"Accept-Ranges", "Content-Range", "Vary",
		} {
			if respNominated[strings.ToLower(name)] {
				continue
			}
			for _, value := range resp.Header.Values(name) {
				if cleanHeaderValue(value) {
					w.Header().Add(name, value)
				}
			}
		}
		w.Header().Set("Content-Security-Policy", sandboxRenderCSP)
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		if (resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusPartialContent || resp.StatusCode == http.StatusNotModified) &&
			slices.Equal(r.Header.Values("Origin"), []string{"null"}) {
			// Opaque sandbox subframes send Origin: null for ES module and fetch
			// requests; upstream Access-Control-* is always stripped and never echoed.
			w.Header().Set("Access-Control-Allow-Origin", "*")
		}

		w.WriteHeader(resp.StatusCode)
		if r.Method == http.MethodHead || resp.StatusCode == http.StatusNotModified {
			return
		}
		_, _ = io.Copy(w, resp.Body)
	})
}

func connectionHeaderTokens(header http.Header) map[string]bool {
	tokens := make(map[string]bool)
	for _, value := range header.Values("Connection") {
		for part := range strings.SplitSeq(value, ",") {
			if token := strings.ToLower(strings.TrimSpace(part)); token != "" {
				tokens[token] = true
			}
		}
	}
	return tokens
}

func cleanHeaderValue(value string) bool {
	if len(value) > 4096 {
		return false
	}
	for i := 0; i < len(value); i++ {
		b := value[i]
		if b < 0x20 && b != '\t' || b == 0x7f {
			return false
		}
	}
	return textproto.TrimString(value) == value || strings.TrimSpace(value) != ""
}
