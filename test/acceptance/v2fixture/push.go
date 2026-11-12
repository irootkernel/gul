package v2fixture

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
)

// PushOutcomes reads only this isolated fixture's Gul-owned delivery enums.
// This stdin-only evidence seam adds no production diagnostic or HTTP route.
func (f *Fixture) PushOutcomes(ctx context.Context) (map[string]int, error) {
	dsn := (&url.URL{Scheme: "file", Path: filepath.Join(f.Data, "gul.sqlite"), RawQuery: "mode=ro"}).String()
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, errors.New("fixture push evidence unavailable")
	}
	defer db.Close()
	rows, err := db.QueryContext(ctx, "SELECT outcome,COUNT(*) FROM push_deliveries GROUP BY outcome")
	if err != nil {
		return nil, errors.New("fixture push evidence unavailable")
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var name string
		var n int
		if err := rows.Scan(&name, &n); err != nil {
			return nil, errors.New("fixture push evidence unavailable")
		}
		out[name] = n
	}
	return out, rows.Err()
}

// PushCapture is a test-only vendor substitute. It decrypts with the browser
// fixture's receiver key using standard-library HKDF, independently of push's
// expanded HMAC sender. No endpoint, VAPID token or private key enters receipts.
type PushCapture struct {
	mu                sync.Mutex
	key               *ecdh.PrivateKey
	auth              []byte
	status            int
	receipts          []PushReceipt
	requests, invalid int
}
type PushReceipt struct {
	Version          int    `json:"v"`
	Kind             string `json:"k"`
	Session          string `json:"s"`
	CiphertextSHA256 string `json:"ciphertext_sha256"`
}
type PushState struct {
	Receipts []PushReceipt `json:"receipts"`
	Requests int           `json:"requests"`
	Invalid  int           `json:"invalid"`
}

func NewPushCapture() *PushCapture { return &PushCapture{status: 201} }
func (p *PushCapture) Receiver(private, auth []byte) error {
	key, err := ecdh.P256().NewPrivateKey(private)
	if err != nil || len(auth) != 16 {
		return errors.New("invalid fixture push receiver")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	clear(p.auth)
	p.key = key
	p.auth = append([]byte(nil), auth...)
	return nil
}
func (p *PushCapture) SetStatus(status int) error {
	switch status {
	case 201, 410, 503:
	default:
		return errors.New("invalid fixture push response")
	}
	p.mu.Lock()
	p.status = status
	p.mu.Unlock()
	return nil
}
func (p *PushCapture) State() PushState {
	p.mu.Lock()
	defer p.mu.Unlock()
	return PushState{Receipts: append([]PushReceipt(nil), p.receipts...), Requests: p.requests, Invalid: p.invalid}
}
func (p *PushCapture) RoundTrip(request *http.Request) (*http.Response, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.requests++
	bad := func() (*http.Response, error) { p.invalid++; return nil, errors.New("invalid fixture encrypted push") }
	if p.key == nil || request.URL.Scheme != "https" || request.URL.Hostname() != "fcm.googleapis.com" ||
		request.Method != "POST" || request.Header.Get("TTL") != "300" || request.Header.Get("Content-Encoding") != "aes128gcm" ||
		request.Header.Get("Content-Type") != "application/octet-stream" || !strings.HasPrefix(request.Header.Get("Authorization"), "vapid t=") {
		return bad()
	}
	body, err := io.ReadAll(io.LimitReader(request.Body, 4097))
	if err != nil || len(body) < 103 || len(body) > 4096 || body[20] != 65 || binary.BigEndian.Uint32(body[16:20]) != 4096 {
		return bad()
	}
	public, err := ecdh.P256().NewPublicKey(body[21:86])
	if err != nil {
		return bad()
	}
	shared, err := p.key.ECDH(public)
	if err != nil {
		return bad()
	}
	defer clear(shared)
	info := append([]byte("WebPush: info\x00"), p.key.PublicKey().Bytes()...)
	info = append(info, public.Bytes()...)
	ikm, err := hkdf.Key(sha256.New, shared, p.auth, string(info), 32)
	if err != nil {
		return bad()
	}
	defer clear(ikm)
	cek, err := hkdf.Key(sha256.New, ikm, body[:16], "Content-Encoding: aes128gcm\x00", 16)
	if err != nil {
		return bad()
	}
	defer clear(cek)
	nonce, err := hkdf.Key(sha256.New, ikm, body[:16], "Content-Encoding: nonce\x00", 12)
	if err != nil {
		return bad()
	}
	defer clear(nonce)
	block, err := aes.NewCipher(cek)
	if err != nil {
		return bad()
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return bad()
	}
	plain, err := gcm.Open(nil, nonce, body[86:], nil)
	if err != nil || len(plain) == 0 || plain[len(plain)-1] != 2 || len(plain) > 513 {
		return bad()
	}
	defer clear(plain)
	var payload struct {
		Version int    `json:"v"`
		Kind    string `json:"k"`
		Session string `json:"s"`
	}
	decoder := json.NewDecoder(strings.NewReader(string(plain[:len(plain)-1])))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&payload) != nil || decoder.Decode(new(any)) != io.EOF || payload.Version != 1 ||
		(payload.Kind != "approval" && payload.Kind != "done" && payload.Kind != "failed") || len(payload.Session) == 0 || len(payload.Session) > 256 {
		return bad()
	}
	sum := sha256.Sum256(body)
	if len(p.receipts) >= 64 {
		return bad()
	}
	p.receipts = append(p.receipts, PushReceipt{payload.Version, payload.Kind, payload.Session, hex.EncodeToString(sum[:])})
	return &http.Response{StatusCode: p.status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(""))}, nil
}
