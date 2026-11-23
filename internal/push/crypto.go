// Package push implements minimal encrypted Web Push without provider authority.
package push

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"time"
)

const defaultVAPIDSubject = "https://gul.local"

var ErrInvalid = errors.New("invalid push registration")
var ErrUnavailable = errors.New("push unavailable")

var encoding = base64.RawURLEncoding.Strict()

// Payload is deliberately the entire plaintext schema.
type Payload struct {
	Version int    `json:"v"`
	Kind    string `json:"k"`
	Session string `json:"s"`
}

func ValidSession(id string) bool {
	if len(id) == 0 || len(id) > 256 {
		return false
	}
	for _, c := range id {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

func (p Payload) Bytes() ([]byte, error) {
	if p.Version != 1 || !ValidSession(p.Session) || (p.Kind != "approval" && p.Kind != "done" && p.Kind != "failed") {
		return nil, ErrInvalid
	}
	return json.Marshal(p)
}

func ValidKeys(public, auth []byte) bool {
	if len(public) != 65 || len(auth) != 16 {
		return false
	}
	_, err := ecdh.P256().NewPublicKey(public)
	return err == nil
}

func NewKey() ([]byte, error) {
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return nil, ErrUnavailable
	}
	return key.Bytes(), nil
}

func PublicKey(private []byte) ([]byte, error) {
	key, err := ecdh.P256().NewPrivateKey(private)
	if err != nil {
		return nil, ErrInvalid
	}
	return key.PublicKey().Bytes(), nil
}

// Encrypt creates a fresh ECDH key and salt for every RFC 8291 single record.
// The VAPID signing key is never used as this ephemeral encryption key.
func Encrypt(plaintext, public, auth []byte) ([]byte, error) {
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return nil, ErrUnavailable
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return nil, ErrUnavailable
	}
	return encrypt(plaintext, public, auth, salt, key)
}

func mac(key, body []byte) []byte {
	h := hmac.New(sha256.New, key)
	h.Write(body)
	return h.Sum(nil)
}

func encrypt(plaintext, public, auth, salt []byte, key *ecdh.PrivateKey) ([]byte, error) {
	if !ValidKeys(public, auth) || len(salt) != 16 || len(plaintext) > 3993 || key == nil || key.Curve() != ecdh.P256() {
		return nil, ErrInvalid
	}
	receiver, _ := ecdh.P256().NewPublicKey(public)
	shared, err := key.ECDH(receiver)
	if err != nil {
		return nil, ErrInvalid
	}
	defer clear(shared)
	combined := mac(auth, shared)
	defer clear(combined)
	info := append([]byte("WebPush: info\x00"), public...)
	info = append(info, key.PublicKey().Bytes()...)
	ikm := mac(combined, append(info, 1))
	defer clear(ikm)
	prk := mac(salt, ikm)
	defer clear(prk)
	cek := mac(prk, []byte("Content-Encoding: aes128gcm\x00\x01"))
	defer clear(cek)
	nonce := mac(prk, []byte("Content-Encoding: nonce\x00\x01"))
	defer clear(nonce)
	block, err := aes.NewCipher(cek[:16])
	if err != nil {
		return nil, ErrUnavailable
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, ErrUnavailable
	}
	header := make([]byte, 86)
	copy(header, salt)
	binary.BigEndian.PutUint32(header[16:20], 4096)
	header[20] = 65
	copy(header[21:], key.PublicKey().Bytes())
	// RFC 8291 section 4 requires rs to be strictly greater than record length.
	if len(plaintext)+1+aead.Overhead() >= 4096 {
		return nil, ErrInvalid
	}
	record := append(append([]byte(nil), plaintext...), 2)
	defer clear(record)
	return aead.Seal(header, nonce[:12], record, nil), nil
}

func validVAPIDSubject(subject string) bool {
	if len(subject) == 0 || len(subject) > 256 || strings.ContainsFunc(subject, func(r rune) bool { return r < 32 || r == 127 }) {
		return false
	}
	if strings.HasPrefix(subject, "mailto:") {
		addr := strings.TrimPrefix(subject, "mailto:")
		at := strings.IndexByte(addr, '@')
		return strings.Count(addr, "@") == 1 && at > 0 && at < len(addr)-1 && !strings.ContainsAny(addr, " \t<>")
	}
	u, err := url.Parse(subject)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && u.RawQuery == "" && u.Fragment == ""
}

// authorization follows RFC 8292. aud is the already validated endpoint origin;
// sub is configured from trusted host settings (never an untrusted request Host)
// with a static RFC 8292 fallback required by Apple Web Push.
func authorization(private []byte, origin, subject string, now time.Time) (string, error) {
	key, err := ecdsa.ParseRawPrivateKey(elliptic.P256(), private)
	if err != nil {
		return "", ErrInvalid
	}
	public, err := key.PublicKey.Bytes()
	if err != nil {
		return "", ErrInvalid
	}
	if !validVAPIDSubject(subject) {
		subject = defaultVAPIDSubject
	}
	header := encoding.EncodeToString([]byte(`{"typ":"JWT","alg":"ES256"}`))
	claims, _ := json.Marshal(struct {
		Audience string `json:"aud"`
		Expires  int64  `json:"exp"`
		Subject  string `json:"sub"`
	}{origin, now.Add(12 * time.Hour).Unix(), subject})
	unsigned := header + "." + encoding.EncodeToString(claims)
	digest := sha256.Sum256([]byte(unsigned))
	r, s, err := ecdsa.Sign(rand.Reader, key, digest[:])
	if err != nil {
		return "", ErrUnavailable
	}
	signature := make([]byte, 64)
	r.FillBytes(signature[:32])
	s.FillBytes(signature[32:])
	return "vapid t=" + unsigned + "." + encoding.EncodeToString(signature) + ",k=" + encoding.EncodeToString(public), nil
}
