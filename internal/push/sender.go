package push

import (
	"bytes"
	"context"
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"time"
)

type Subscription struct {
	ID, Subject, Digest, Endpoint string
	Version                       uint64
	Public, Auth                  []byte
}

type Delivery string

const (
	Accepted   Delivery = "vendor_accepted"
	Gone       Delivery = "expired"
	Rejected   Delivery = "rejected"
	Unknown    Delivery = "delivery_unknown"
	Suppressed Delivery = "suppressed"
	Discarded  Delivery = "discarded"
)

type Sender interface {
	Send(context.Context, Subscription, Payload) (Delivery, error)
}

func Endpoint(value string) (*url.URL, error) {
	if len(value) == 0 || len(value) > 4096 || strings.ContainsAny(value, "\x00\r\n\\") {
		return nil, ErrInvalid
	}
	u, err := url.Parse(value)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Fragment != "" || u.Opaque != "" || (u.Port() != "" && u.Port() != "443") || u.Path == "" || u.Path == "/" {
		return nil, ErrInvalid
	}
	switch u.Hostname() {
	case "web.push.apple.com", "fcm.googleapis.com", "updates.push.services.mozilla.com":
	default:
		return nil, ErrInvalid
	}
	return u, nil
}

var nonPublicPrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("64:ff9b:1::/48"),
	netip.MustParsePrefix("100::/64"),
	netip.MustParsePrefix("100:0:0:1::/64"),
	netip.MustParsePrefix("2001::/32"),
	netip.MustParsePrefix("2001:2::/48"),
	netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("2002::/16"),
}

var wellKnownNAT64 = netip.MustParsePrefix("64:ff9b::/96")

func publicAddress(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsValid() || !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() ||
		ip.IsLinkLocalUnicast() || ip.IsMulticast() || ip.IsUnspecified() {
		return false
	}
	// Keep public NAT64 usable, but never translate a private IPv4 destination.
	if wellKnownNAT64.Contains(ip) {
		value := ip.As16()
		return publicAddress(netip.AddrFrom4([4]byte(value[12:16])))
	}
	for _, prefix := range nonPublicPrefixes {
		if prefix.Contains(ip) {
			return false
		}
	}
	return true
}

// Dial only inspected addresses, preserving the original URL host for SNI and
// ordinary certificate verification. No second DNS lookup follows validation.
func dialPublic(ctx context.Context, network, address string) (net.Conn, error) {
	dialer := net.Dialer{Timeout: 5 * time.Second}
	return dialEndpoint(ctx, network, address, net.DefaultResolver.LookupNetIP, dialer.DialContext)
}

func dialEndpoint(ctx context.Context, network, address string, lookup func(context.Context, string, string) ([]netip.Addr, error), dial func(context.Context, string, string) (net.Conn, error)) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil || port != "443" {
		return nil, ErrUnavailable
	}
	switch host {
	case "web.push.apple.com", "fcm.googleapis.com", "updates.push.services.mozilla.com":
	default:
		return nil, ErrUnavailable
	}
	addresses, err := lookup(ctx, "ip", host)
	if err != nil || len(addresses) == 0 || len(addresses) > 64 {
		return nil, ErrUnavailable
	}
	for _, ip := range addresses {
		if !publicAddress(ip) {
			return nil, ErrUnavailable
		}
	}
	for _, ip := range addresses {
		conn, err := dial(ctx, network, net.JoinHostPort(ip.String(), port))
		if err == nil {
			return conn, nil
		}
		if ctx.Err() != nil {
			break
		}
	}
	return nil, ErrUnavailable
}

type vapidToken struct {
	header  string
	created time.Time
}
type HTTPSender struct {
	client    *http.Client
	private   []byte
	mu        sync.Mutex
	subject   string
	tokens    map[string]vapidToken
	transport *http.Transport
}

// A non-nil transport is the host's typed in-memory test seam. It does not
// alter Endpoint validation or expose any browser/CLI endpoint override.
func NewHTTPSender(private []byte, transport http.RoundTripper) (*HTTPSender, error) {
	if _, err := PublicKey(private); err != nil {
		return nil, err
	}
	s := &HTTPSender{private: append([]byte(nil), private...), subject: defaultVAPIDSubject, tokens: map[string]vapidToken{}}
	if transport == nil {
		s.transport = &http.Transport{Proxy: nil, DialContext: dialPublic,
			TLSClientConfig:   &tls.Config{MinVersion: tls.VersionTLS12},
			ForceAttemptHTTP2: true, MaxConnsPerHost: 2, MaxIdleConns: 3,
			IdleConnTimeout: time.Minute, ResponseHeaderTimeout: 5 * time.Second,
			MaxResponseHeaderBytes: 16 << 10}
		transport = s.transport
	}
	s.client = &http.Client{Transport: transport, Timeout: 10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return s, nil
}

// SetSubject configures the trusted RFC 8292 VAPID sub claim. Invalid values
// fall back to defaultVAPIDSubject.
func (s *HTTPSender) SetSubject(subject string) {
	if !validVAPIDSubject(subject) {
		subject = defaultVAPIDSubject
	}
	s.mu.Lock()
	if s.subject != subject {
		s.subject = subject
		clear(s.tokens)
	}
	s.mu.Unlock()
}

func (s *HTTPSender) token(origin string, now time.Time) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if cached, ok := s.tokens[origin]; ok && !now.Before(cached.created) && now.Before(cached.created.Add(time.Hour)) {
		return cached.header, nil
	}
	header, err := authorization(s.private, origin, s.subject, now)
	if err != nil {
		return "", err
	}
	// There are exactly three allowed origins. Apple requests hourly JWT reuse.
	s.tokens[origin] = vapidToken{header, now}
	return header, nil
}

func (s *HTTPSender) Send(ctx context.Context, subscription Subscription, payload Payload) (Delivery, error) {
	endpoint, err := Endpoint(subscription.Endpoint)
	if err != nil || !ValidKeys(subscription.Public, subscription.Auth) {
		return Rejected, ErrInvalid
	}
	plaintext, err := payload.Bytes()
	if err != nil {
		return Rejected, err
	}
	defer clear(plaintext)
	body, err := Encrypt(plaintext, subscription.Public, subscription.Auth)
	if err != nil {
		return Rejected, ErrUnavailable
	}
	header, err := s.token("https://"+endpoint.Hostname(), time.Now())
	if err != nil {
		return Rejected, ErrUnavailable
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.String(), bytes.NewReader(body))
	if err != nil {
		return Rejected, ErrInvalid
	}
	req.Header.Set("Authorization", header)
	req.Header.Set("TTL", "300")
	req.Header.Set("Urgency", "high")
	req.Header.Set("Content-Encoding", "aes128gcm")
	req.Header.Set("Content-Type", "application/octet-stream")
	response, err := s.client.Do(req)
	if err != nil {
		// net/http errors contain the secret endpoint. Never propagate them.
		return Unknown, ErrUnavailable
	}
	defer response.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
	switch response.StatusCode {
	case http.StatusCreated:
		return Accepted, nil
	case http.StatusGone:
		return Gone, nil
	default:
		return Rejected, nil
	}
}

func (s *HTTPSender) Close() {
	if s.transport != nil {
		s.transport.CloseIdleConnections()
	}
	clear(s.private)
}
