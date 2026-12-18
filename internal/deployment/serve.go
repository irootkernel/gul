// Package deployment validates the read-only Tailscale Serve snapshot and
// renders a user launchd agent. It does not change host configuration.
package deployment

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
)

var (
	ErrServeStatusInvalid          = errors.New("Serve status is malformed")
	ErrServeForegroundUnsupported  = errors.New("foreground Serve configuration claims Gul's port")
	ErrServeWrongUpstream          = errors.New("Serve proxy does not match verified loopback HTTPS target")
	ErrServeFunnelEnabled          = errors.New("Funnel route is malformed or exposes Gul's port")
	ErrServeEndpointMissing        = errors.New("expected endpoint must have one root proxy handler")
	ErrServeStaleWhenDisabled      = errors.New("Tailscale Serve still targets Gul's loopback port while remote access is disabled")
)

// ServeFailureReason maps a Serve validation error to a closed safe identifier.
func ServeFailureReason(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, ErrServeStaleWhenDisabled):
		return "stale_serve_when_disabled"
	case errors.Is(err, ErrServeForegroundUnsupported):
		return "foreground_serve_unsupported"
	case errors.Is(err, ErrServeWrongUpstream):
		return "wrong_upstream"
	case errors.Is(err, ErrServeFunnelEnabled):
		return "funnel_enabled"
	case errors.Is(err, ErrServeEndpointMissing):
		return "serve_missing"
	default:
		return "serve_unsafe"
	}
}

// ServeExpectation is supplied by the host after it has verified its own
// authenticated HTTPS listener, pinned local certificate, and absence of
// alternate Tailscale Service routes to Gul. HostPort is the
// exact tailnet DNS name and external HTTPS port (for example, node.ts.net:443).
type ServeExpectation struct {
	HostPort                 string
	LoopbackPort             uint16
	NodeAddresses            []netip.Addr
	Authenticated            bool
	LocalCertificateVerified bool
	NoServiceRoutesVerified  bool
}

// ParseTailnetEndpoint is the shared host, Serve and launchd endpoint contract.
func ParseTailnetEndpoint(endpoint string) (host, port string, err error) {
	host, port, err = net.SplitHostPort(endpoint)
	if err != nil || !strings.HasSuffix(host, ".ts.net") || host == ".ts.net" || strings.ToLower(host) != host {
		return "", "", errors.New("invalid tailnet HTTPS endpoint")
	}
	number, err := strconv.ParseUint(port, 10, 16)
	if err != nil || number == 0 || strconv.FormatUint(number, 10) != port {
		return "", "", errors.New("invalid tailnet HTTPS port")
	}
	return host, port, nil
}

// ValidateServeStatus checks the output of `tailscale serve status --json`.
// It is deliberately pure: the caller obtains the snapshot and must refresh it
// after any Serve configuration change. An error means remote readiness is blocked.
func ValidateServeStatus(status []byte, want ServeExpectation) error {
	if len(status) == 0 || len(status) > 1<<20 {
		return errors.New("Serve status is empty or exceeds 1 MiB")
	}
	_, port, err := ParseTailnetEndpoint(want.HostPort)
	if err != nil || want.LoopbackPort == 0 {
		return errors.New("invalid expected tailnet HTTPS endpoint or loopback port")
	}
	if !want.Authenticated || !want.LocalCertificateVerified || !want.NoServiceRoutesVerified {
		return errors.New("authenticated loopback HTTPS, local certificate, and Service routes must be verified")
	}
	var config serveConfig
	decoder := json.NewDecoder(bytes.NewReader(status))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&config); err != nil {
		return fmt.Errorf("decode Serve status: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return errors.New("Serve status contains trailing JSON")
	}
	if bytes.Equal(bytes.TrimSpace(status), []byte("null")) {
		return errors.New("Serve status is null")
	}
	if len(config.Services) != 0 {
		return errors.New("service Serve configuration cannot be qualified")
	}
	if err := validateRoutes(config, want, port, true); err != nil {
		return err
	}
	for _, raw := range config.Foreground {
		var foreground serveConfig
		d := json.NewDecoder(bytes.NewReader(raw))
		d.DisallowUnknownFields()
		if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) || d.Decode(&foreground) != nil || d.Decode(new(any)) != io.EOF {
			return errors.New("foreground Serve configuration is malformed")
		}
		if len(foreground.Foreground) != 0 || len(foreground.Services) != 0 || len(foreground.TCP) == 0 {
			return errors.New("foreground Serve configuration is incomplete or nested")
		}
		if err := validateRoutes(foreground, want, port, false); err != nil {
			return err
		}
	}
	tcp := config.TCP[port]
	if tcp == nil || !tcp.HTTPS || tcp.HTTP || tcp.TCPForward != "" || tcp.TerminateTLS != "" || tcp.ProxyProtocol != 0 {
		return ErrServeEndpointMissing
	}
	web := config.Web[want.HostPort]
	if web == nil || len(web.Handlers) != 1 || web.Handlers["/"] == nil {
		return ErrServeEndpointMissing
	}
	target := "https+insecure://127.0.0.1:" + strconv.FormatUint(uint64(want.LoopbackPort), 10)
	handler := web.Handlers["/"]
	if handler.Proxy != target && handler.Proxy != target+"/" {
		return ErrServeWrongUpstream
	}
	if handler.Path != "" || handler.Text != "" || handler.Redirect != "" || len(handler.AcceptAppCaps) != 0 {
		return ErrServeWrongUpstream
	}
	return nil
}

// ValidateServeDisabled verifies that an active Tailscale Serve config does not
// expose any of Gul's loopback ports when remote access is disabled.
func ValidateServeDisabled(status []byte, loopbackPorts ...uint16) error {
	if len(status) == 0 || len(status) > 1<<20 {
		return errors.New("Serve status is empty or exceeds 1 MiB")
	}
	if bytes.Equal(bytes.TrimSpace(status), []byte("null")) {
		return nil
	}
	var config serveConfig
	decoder := json.NewDecoder(bytes.NewReader(status))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&config); err != nil {
		return fmt.Errorf("decode Serve status: %w", err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return errors.New("Serve status contains trailing JSON")
	}
	if err := validateDisabledConfig(config, loopbackPorts, 0); err != nil {
		return err
	}
	return nil
}

func decodeStrictServeConfig(raw json.RawMessage) (serveConfig, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return serveConfig{}, ErrServeStatusInvalid
	}
	var cfg serveConfig
	d := json.NewDecoder(bytes.NewReader(trimmed))
	d.DisallowUnknownFields()
	if err := d.Decode(&cfg); err != nil {
		return serveConfig{}, ErrServeStatusInvalid
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return serveConfig{}, ErrServeStatusInvalid
	}
	return cfg, nil
}

func validateDisabledConfig(config serveConfig, loopbackPorts []uint16, depth int) error {
	if depth > 4 {
		return ErrServeStatusInvalid
	}
	targetsGulPort := func(target string) bool {
		for _, port := range loopbackPorts {
			if port != 0 && proxyUsesPort(target, port) {
				return true
			}
		}
		return false
	}
	exposedPorts := make(map[string]bool)
	for port, handler := range config.TCP {
		if !canonicalPort(port) || handler == nil {
			return ErrServeStatusInvalid
		}
		if handler.TCPForward != "" && targetsGulPort(handler.TCPForward) {
			return ErrServeStaleWhenDisabled
		}
	}
	for address, server := range config.Web {
		port, err := routePort(address)
		if err != nil || server == nil {
			return ErrServeStatusInvalid
		}
		for _, handler := range server.Handlers {
			if handler == nil {
				return ErrServeStatusInvalid
			}
			if handler.Proxy != "" && targetsGulPort(handler.Proxy) {
				exposedPorts[port] = true
				return ErrServeStaleWhenDisabled
			}
		}
	}
	for address, enabled := range config.AllowFunnel {
		port, err := routePort(address)
		if err != nil {
			return ErrServeStatusInvalid
		}
		if enabled && exposedPorts[port] {
			return ErrServeFunnelEnabled
		}
	}
	for _, raw := range config.Foreground {
		foreground, err := decodeStrictServeConfig(raw)
		if err != nil {
			return err
		}
		if err := validateDisabledConfig(foreground, loopbackPorts, depth+1); err != nil {
			return err
		}
	}
	for _, raw := range config.Services {
		svc, err := decodeStrictServeConfig(raw)
		if err != nil {
			return err
		}
		if err := validateDisabledConfig(svc, loopbackPorts, depth+1); err != nil {
			return err
		}
	}
	return nil
}

// validateRoutes proves that every foreign route is disjoint from Gul. Gul's
// own listener is admitted only in the root/background configuration above.
func validateRoutes(config serveConfig, want ServeExpectation, gulPort string, root bool) error {
	for address, enabled := range config.AllowFunnel {
		port, err := routePort(address)
		if err != nil || (enabled && port == gulPort) {
			return ErrServeFunnelEnabled
		}
	}
	for port, handler := range config.TCP {
		if !canonicalPort(port) || handler == nil {
			return errors.New("TCP Serve route is malformed")
		}
		if port == gulPort {
			if !root {
				return ErrServeForegroundUnsupported
			}
			continue // The root Gul handler is checked exactly by the caller.
		}
		modes := 0
		if handler.HTTPS {
			modes++
		}
		if handler.HTTP {
			modes++
		}
		if handler.TCPForward != "" {
			modes++
		}
		if modes != 1 || (handler.TCPForward == "" && (handler.TerminateTLS != "" || handler.ProxyProtocol != 0)) || handler.ProxyProtocol < 0 || handler.ProxyProtocol > 2 {
			return errors.New("TCP Serve handler has an unsupported mode")
		}
		if handler.TCPForward != "" {
			if !validForward(handler.TCPForward) || proxyUsesPort(handler.TCPForward, want.LoopbackPort) || proxyUsesServeEndpoint(handler.TCPForward, want) {
				return errors.New("another TCP Serve route targets a Unix socket or the Gul listener")
			}
		}
	}
	for address, server := range config.Web {
		port, err := routePort(address)
		if err != nil || server == nil || len(server.Handlers) == 0 {
			return errors.New("Web Serve route is malformed")
		}
		if port == gulPort {
			if !root || address != want.HostPort {
				return ErrServeForegroundUnsupported
			}
			continue // The root Gul handler is checked exactly by the caller.
		}
		tcp := config.TCP[port]
		if tcp == nil || (!tcp.HTTPS && !tcp.HTTP) || tcp.TCPForward != "" {
			return errors.New("Web Serve route lacks an HTTP listener")
		}
		for mount, handler := range server.Handlers {
			if !strings.HasPrefix(mount, "/") || handler == nil {
				return errors.New("Web Serve handler is malformed")
			}
			modes := 0
			for _, value := range []string{handler.Proxy, handler.Path, handler.Text, handler.Redirect} {
				if value != "" {
					modes++
				}
			}
			if modes != 1 || len(handler.AcceptAppCaps) != 0 {
				return errors.New("Web Serve handler has an unsupported mode")
			}
			if handler.Proxy != "" && (!validProxy(handler.Proxy) || proxyUsesPort(handler.Proxy, want.LoopbackPort) || proxyUsesServeEndpoint(handler.Proxy, want)) {
				return errors.New("another Web Serve route targets a Unix socket or the Gul listener")
			}
		}
	}
	return nil
}

func canonicalPort(value string) bool {
	port, err := strconv.ParseUint(value, 10, 16)
	return err == nil && port > 0 && strconv.FormatUint(port, 10) == value
}

func routePort(address string) (string, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil || host == "" || host != strings.ToLower(host) || !canonicalPort(port) {
		return "", errors.New("invalid Serve route address")
	}
	return port, nil
}

func validForward(target string) bool {
	host, port, err := net.SplitHostPort(target)
	return err == nil && !strings.HasPrefix(target, "unix:") && host != "" && canonicalPort(port) && !strings.ContainsAny(host, "/\\\\")
}

func validProxy(target string) bool {
	parsed, err := url.Parse(target)
	if err != nil || parsed.Host == "" || parsed.User != nil || parsed.Opaque != "" || parsed.Fragment != "" {
		return false
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" && parsed.Scheme != "https+insecure" {
		return false
	}
	return parsed.Hostname() != "" && (parsed.Port() == "" || canonicalPort(parsed.Port()))
}

type serveConfig struct {
	TCP         map[string]*tcpHandler     `json:"TCP"`
	Web         map[string]*webServer      `json:"Web"`
	AllowFunnel map[string]bool            `json:"AllowFunnel"`
	Foreground  map[string]json.RawMessage `json:"Foreground"`
	Services    map[string]json.RawMessage `json:"Services"`
}

type tcpHandler struct {
	HTTPS         bool   `json:"HTTPS"`
	HTTP          bool   `json:"HTTP"`
	TCPForward    string `json:"TCPForward"`
	TerminateTLS  string `json:"TerminateTLS"`
	ProxyProtocol int    `json:"ProxyProtocol"`
}

type webServer struct {
	Handlers map[string]*webHandler `json:"Handlers"`
}

type webHandler struct {
	Proxy         string   `json:"Proxy"`
	Path          string   `json:"Path"`
	Text          string   `json:"Text"`
	Redirect      string   `json:"Redirect"`
	AcceptAppCaps []string `json:"AcceptAppCaps"`
}

func proxyUsesPort(raw string, port uint16) bool {
	if raw == "" {
		return false
	}
	parsed, err := url.Parse(raw)
	var value string
	if err == nil && parsed.Host != "" {
		value = parsed.Port()
		if value == "" {
			switch parsed.Scheme {
			case "http":
				return port == 80
			case "https", "https+insecure":
				return port == 443
			}
		}
	} else {
		_, value, err = net.SplitHostPort(raw)
		if err != nil {
			return false
		}
	}
	number, err := strconv.ParseUint(value, 10, 16)
	return err == nil && number == uint64(port)
}

// proxyUsesServeEndpoint refuses a second hop through this node's own Serve
// listener. A self-dial is a local connection, so the second proxy hop clears
// the original Funnel marker. Unrelated nodes and external HTTPS services remain
// permitted; the inspector supplies this node's addresses from the same probe.
func proxyUsesServeEndpoint(raw string, want ServeExpectation) bool {
	expectedHost, expectedPort, err := ParseTailnetEndpoint(want.HostPort)
	if err != nil {
		return true
	}
	var host, port string
	parsed, err := url.Parse(raw)
	if err == nil && parsed.Host != "" {
		host, port = parsed.Hostname(), parsed.Port()
		if port == "" {
			switch parsed.Scheme {
			case "http":
				port = "80"
			case "https", "https+insecure":
				port = "443"
			}
		}
	} else {
		host, port, err = net.SplitHostPort(raw)
		if err != nil {
			return false
		} // Delivery-shape validation rejects malformed targets.
	}
	if port != expectedPort {
		return false
	}
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	short, _, _ := strings.Cut(expectedHost, ".")
	if host == expectedHost || host == short {
		return true
	}
	address, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	address = address.WithZone("").Unmap()
	for _, own := range want.NodeAddresses {
		if address == own.WithZone("").Unmap() {
			return true
		}
	}
	return false
}
