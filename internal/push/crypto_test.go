package push

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"testing"
	"time"
)

func decode(t *testing.T, s string) []byte {
	t.Helper()
	b, err := encoding.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// Public test inputs and expected bytes from RFC 8291 section 5 and Appendix A:
// https://www.rfc-editor.org/rfc/rfc8291#appendix-A
func TestRFC8291Vector(t *testing.T) {
	private := decode(t, "yfWPiYE-n46HLnH0KqZOF1fJJU3MYrct3AELtAQ-oRw")
	public := decode(t, "BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4")
	auth := decode(t, "BTBZMqHH6r4Tts7J_aSIgg")
	key, err := ecdh.P256().NewPrivateKey(private)
	if err != nil {
		t.Fatal(err)
	}
	got, err := encrypt([]byte("When I grow up, I want to be a watermelon"), public, auth, decode(t, "DGv6ra1nlYgDCS1FRnbzlw"), key)
	if err != nil {
		t.Fatal(err)
	}
	want := decode(t, "DGv6ra1nlYgDCS1FRnbzlwAAEABBBP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A_yl95bQpu6cVPTpK4Mqgkf1CXztLVBSt2Ks3oZwbuwXPXLWyouBWLVWGNWQexSgSxsj_Qulcy4a-fN")
	if !bytes.Equal(got, want) {
		t.Fatalf("RFC vector mismatch: %s", encoding.EncodeToString(got))
	}
}

// This receiver uses standard-library HKDF rather than the sender's expanded
// HMAC steps. The fixed RFC vector above is the independent known-answer anchor.
func receive(t *testing.T, private, auth, body []byte) ([]byte, error) {
	t.Helper()
	if len(body) < 103 || body[20] != 65 || binary.BigEndian.Uint32(body[16:20]) != 4096 {
		return nil, ErrInvalid
	}
	key, err := ecdh.P256().NewPrivateKey(private)
	if err != nil {
		return nil, err
	}
	server, err := ecdh.P256().NewPublicKey(body[21:86])
	if err != nil {
		return nil, err
	}
	secret, err := key.ECDH(server)
	if err != nil {
		return nil, err
	}
	info := append([]byte("WebPush: info\x00"), key.PublicKey().Bytes()...)
	info = append(info, server.Bytes()...)
	ikm, err := hkdf.Key(sha256.New, secret, auth, string(info), 32)
	if err != nil {
		return nil, err
	}
	cek, err := hkdf.Key(sha256.New, ikm, body[:16], "Content-Encoding: aes128gcm\x00", 16)
	if err != nil {
		return nil, err
	}
	nonce, err := hkdf.Key(sha256.New, ikm, body[:16], "Content-Encoding: nonce\x00", 12)
	if err != nil {
		return nil, err
	}
	block, _ := aes.NewCipher(cek)
	gcm, _ := cipher.NewGCM(block)
	plain, err := gcm.Open(nil, nonce, body[86:], nil)
	if err != nil {
		return nil, err
	}
	if len(plain) == 0 || plain[len(plain)-1] != 2 {
		return nil, ErrInvalid
	}
	return plain[:len(plain)-1], nil
}

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestCapturedSendAndIndependentReceiver(t *testing.T) {
	private, err := NewKey()
	if err != nil {
		t.Fatal(err)
	}
	receiver, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	auth := bytes.Repeat([]byte{7}, 16)
	payload := Payload{1, "approval", "session-1"}
	calls := 0
	status := 201
	s, err := NewHTTPSender(private, transportFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != "POST" || r.URL.Host != "fcm.googleapis.com" || r.Header.Get("TTL") != "300" ||
			r.Header.Get("Urgency") != "high" || r.Header.Get("Content-Encoding") != "aes128gcm" ||
			r.Header.Get("Content-Type") != "application/octet-stream" {
			t.Fatal("request method or required headers")
		}
		header := r.Header.Get("Authorization")
		parts := strings.Split(strings.TrimPrefix(header, "vapid t="), ",k=")
		if len(parts) != 2 {
			t.Fatal("authorization format")
		}
		jwt := strings.Split(parts[0], ".")
		if len(jwt) != 3 {
			t.Fatal("jwt segments")
		}
		var claims struct {
			Aud string `json:"aud"`
			Exp int64  `json:"exp"`
			Sub string `json:"sub"`
		}
		if json.Unmarshal(decode(t, jwt[1]), &claims) != nil || claims.Aud != "https://fcm.googleapis.com" ||
			claims.Sub != defaultVAPIDSubject ||
			claims.Exp <= time.Now().Unix() || claims.Exp > time.Now().Add(24*time.Hour).Unix() {
			t.Fatal("claims", claims)
		}
		expectedPublic, err := PublicKey(private)
		if err != nil || parts[1] != encoding.EncodeToString(expectedPublic) {
			t.Fatal("VAPID signing identity changed", err)
		}
		var algorithm struct {
			Alg string `json:"alg"`
			Typ string `json:"typ"`
		}
		if json.Unmarshal(decode(t, jwt[0]), &algorithm) != nil || algorithm.Alg != "ES256" || algorithm.Typ != "JWT" {
			t.Fatal("VAPID algorithm")
		}
		pub, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), decode(t, parts[1]))
		if err != nil {
			t.Fatal(err)
		}
		signature := decode(t, jwt[2])
		if len(signature) != 64 {
			t.Fatal("signature size")
		}
		hash := sha256.Sum256([]byte(jwt[0] + "." + jwt[1]))
		if !ecdsa.Verify(pub, hash[:], new(big.Int).SetBytes(signature[:32]), new(big.Int).SetBytes(signature[32:])) {
			t.Fatal("VAPID signature")
		}
		body, _ := io.ReadAll(io.LimitReader(r.Body, 4097))
		if len(body) > 4096 {
			t.Fatal("oversized body")
		}
		plain, err := receive(t, receiver.Bytes(), auth, body)
		if err != nil {
			t.Fatal(err)
		}
		want, _ := payload.Bytes()
		if !bytes.Equal(plain, want) {
			t.Fatalf("payload %q", plain)
		}
		body[len(body)-1] ^= 1
		if _, err = receive(t, receiver.Bytes(), auth, body); err == nil {
			t.Fatal("tampered record accepted")
		}
		return &http.Response{StatusCode: status, Header: http.Header{"Location": {"https://evil.invalid/"}}, Body: io.NopCloser(strings.NewReader("discarded private vendor response"))}, nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	sub := Subscription{Endpoint: "https://fcm.googleapis.com/wp/opaque", Public: receiver.PublicKey().Bytes(), Auth: auth}
	for _, tc := range []struct {
		status int
		want   Delivery
	}{{201, Accepted}, {410, Gone}, {302, Rejected}, {503, Rejected}} {
		status = tc.status
		got, err := s.Send(t.Context(), sub, payload)
		if err != nil || got != tc.want {
			t.Fatal(got, err)
		}
	}
	if calls != 4 {
		t.Fatal("redirect or automatic resend", calls)
	}
	sub.Endpoint = "https://fcm.googleapis.com.evil.invalid/token"
	if _, err = s.Send(t.Context(), sub, payload); err == nil || calls != 4 {
		t.Fatal("endpoint rejection dispatched")
	}
	sub.Endpoint = "https://fcm.googleapis.com/wp/opaque"
	sub.Auth = nil
	if _, err = s.Send(t.Context(), sub, payload); err == nil || calls != 4 {
		t.Fatal("invalid keys dispatched")
	}
	if _, err = (Payload{1, "test", "session-1"}).Bytes(); err == nil {
		t.Fatal("nonminimal kind accepted")
	}
	if _, err = (Payload{1, "done", "../secret"}).Bytes(); err == nil {
		t.Fatal("unsafe session accepted")
	}
}

func TestEndpointAndPinnedDNS(t *testing.T) {
	for _, host := range []string{"web.push.apple.com", "fcm.googleapis.com", "updates.push.services.mozilla.com"} {
		if _, err := Endpoint("https://" + host + "/opaque"); err != nil {
			t.Fatal(host, err)
		}
	}
	for _, value := range []string{"http://fcm.googleapis.com/opaque", "https://user@fcm.googleapis.com/opaque", "https://fcm.googleapis.com:444/opaque", "https://fcm.googleapis.com/opaque#secret", "https://fcm.googleapis.com.evil.invalid/opaque", "https://127.0.0.1/opaque", "https://fcm.googleapis.com./opaque"} {
		if _, err := Endpoint(value); err == nil {
			t.Fatal("endpoint accepted", value)
		}
	}
	for _, ip := range []string{"127.0.0.1", "10.1.2.3", "169.254.169.254", "100.64.0.1", "::1", "fc00::1", "fe80::1", "0.0.0.0", "224.0.0.1", "0.1.2.3", "198.18.0.1", "198.51.100.1", "240.0.0.1", "64:ff9b::a00:1", "64:ff9b:1::1", "2002:a00:1::1", "2001:db8::1"} {
		calls := 0
		_, err := dialEndpoint(t.Context(), "tcp", "fcm.googleapis.com:443", func(context.Context, string, string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr(ip)}, nil
		}, func(context.Context, string, string) (net.Conn, error) {
			calls++
			return nil, errors.New("must not dial")
		})
		if err == nil || calls != 0 {
			t.Fatal("private DNS dial", ip, calls)
		}
	}
	for _, answer := range [][]string{{"8.8.8.8", "10.0.0.1"}, {"10.0.0.1", "8.8.8.8"}} {
		dials := 0
		_, err := dialEndpoint(t.Context(), "tcp", "fcm.googleapis.com:443", func(context.Context, string, string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr(answer[0]), netip.MustParseAddr(answer[1])}, nil
		}, func(context.Context, string, string) (net.Conn, error) {
			dials++
			return nil, errors.New("must not dial")
		})
		if err == nil || dials != 0 {
			t.Fatal("mixed DNS answer dialed", answer, dials)
		}
	}
	if !publicAddress(netip.MustParseAddr("64:ff9b::808:808")) {
		t.Fatal("public NAT64 refused")
	}
	private, err := NewKey()
	if err != nil {
		t.Fatal(err)
	}
	production, err := NewHTTPSender(private, nil)
	clear(private)
	if err != nil {
		t.Fatal(err)
	}
	defer production.Close()
	if production.transport == nil || production.transport.Proxy != nil || production.transport.DialContext == nil ||
		production.transport.TLSClientConfig.InsecureSkipVerify || production.client.CheckRedirect(nil, nil) != http.ErrUseLastResponse {
		t.Fatal("production transport protection missing")
	}
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	calls := 0
	conn, err := dialEndpoint(t.Context(), "tcp", "fcm.googleapis.com:443", func(context.Context, string, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("8.8.8.8")}, nil
	}, func(_ context.Context, network, address string) (net.Conn, error) {
		calls++
		if address != "8.8.8.8:443" {
			t.Fatal("DNS re-resolution", address)
		}
		return a, nil
	})
	if err != nil || conn != a || calls != 1 {
		t.Fatal("pinned dial", err, calls)
	}
}

func TestVAPIDAuthorizationIncludesSubClaimAndSupportsConfiguredSubject(t *testing.T) {
	private, err := NewKey()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		input string
		want  string
	}{
		{"", defaultVAPIDSubject},
		{"https://gul.example.ts.net", "https://gul.example.ts.net"},
		{"https://gul.example.ts.net:8443", "https://gul.example.ts.net:8443"},
		{"mailto:ops@example.com", "mailto:ops@example.com"},
		{"http://insecure.invalid", defaultVAPIDSubject},
		{"https://:443", defaultVAPIDSubject},
		{"https://", defaultVAPIDSubject},
		{"mailto:a@b@c.example", defaultVAPIDSubject},
		{"mailto:ops\x07@example.com", defaultVAPIDSubject},
		{"mailto:ops\x7f@example.com", defaultVAPIDSubject},
		{"https://gul.example\x1b.ts.net", defaultVAPIDSubject},
		{"not-a-uri", defaultVAPIDSubject},
	} {
		header, err := authorization(private, "https://web.push.apple.com", tc.input, time.Now())
		if err != nil {
			t.Fatalf("%q: %v", tc.input, err)
		}
		parts := strings.Split(strings.TrimPrefix(header, "vapid t="), ",k=")
		jwt := strings.Split(parts[0], ".")
		var claims struct {
			Aud string `json:"aud"`
			Sub string `json:"sub"`
			Exp int64  `json:"exp"`
		}
		if err := json.Unmarshal(decode(t, jwt[1]), &claims); err != nil {
			t.Fatal(err)
		}
		if claims.Aud != "https://web.push.apple.com" || claims.Sub != tc.want {
			t.Fatalf("input %q: got claims %+v, want sub=%q", tc.input, claims, tc.want)
		}
	}
}
