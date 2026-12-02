package host

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	gulv2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
	gulv2connect "github.com/rootkernel/gul/api/generated/go/gul/v2/gulv2connect"
	"github.com/rootkernel/gul/internal/auth"
	"github.com/rootkernel/gul/internal/delivery/api"
)

func certificateFixture(t *testing.T, now, before, after time.Time, host string) []byte {
	t.Helper()
	data, err := issueCertificate(now)
	if err != nil {
		t.Fatal(err)
	}
	defer clear(data)
	pair, err := tls.X509KeyPair(data, data)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	leaf.NotBefore, leaf.NotAfter = before, after
	leaf.IPAddresses = []net.IP{net.ParseIP(host)}
	key := pair.PrivateKey.(*ecdsa.PrivateKey)
	der, err := x509.CreateCertificate(rand.Reader, leaf, leaf, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	defer clear(encoded)
	return append(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: encoded})...)
}

func TestCertificateStartupRenewalThresholdAndExpiredLeaf(t *testing.T) {
	now := time.Date(2026, 11, 12, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name      string
		remaining time.Duration
		renew     bool
	}{
		{"above", 31 * 24 * time.Hour, false},
		{"at", 30 * 24 * time.Hour, false},
		{"below", 30*24*time.Hour - time.Second, true},
		{"expiry", 0, true},
		{"expired", -time.Minute, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := config(t)
			if err := privateDirectory(c.DataDirectory); err != nil {
				t.Fatal(err)
			}
			name := filepath.Join(c.DataDirectory, "localhost.pem")
			before := certificateFixture(t, now, now.Add(-time.Hour), now.Add(tc.remaining), "127.0.0.1")
			defer clear(before)
			if err := writePrivate(name, before); err != nil {
				t.Fatal(err)
			}
			pair, err := certificateAt(c.DataDirectory, now, writePrivate)
			if err != nil {
				t.Fatal(err)
			}
			after, err := readPrivate(name)
			if err != nil {
				t.Fatal(err)
			}
			defer clear(after)
			if changed := !bytes.Equal(before, after); changed != tc.renew {
				t.Fatal("incorrect renewal threshold", changed)
			}
			if tc.renew && !pair.Leaf.NotAfter.Equal(now.Add(825*24*time.Hour)) {
				t.Fatal("renewal did not use 825-day lifetime")
			}
			if mode, err := os.Stat(name); err != nil || mode.Mode().Perm() != 0600 {
				t.Fatal("renewal lost protected permissions", err)
			}
		})
	}
}

func TestCertificateRenewalRefusesUnsafeOrDamagedLeaf(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	for _, kind := range []string{"future", "host", "key", "signature", "oversized", "permissions", "symlink", "hardlink"} {
		t.Run(kind, func(t *testing.T) {
			c := config(t)
			if err := privateDirectory(c.DataDirectory); err != nil {
				t.Fatal(err)
			}
			before := now.Add(-time.Hour)
			host := "127.0.0.1"
			if kind == "future" {
				before = now.Add(time.Hour)
			}
			if kind == "host" {
				host = "127.0.0.2"
			}
			data := certificateFixture(t, now, before, now.Add(2*time.Hour), host)
			defer clear(data)
			if kind == "key" || kind == "signature" {
				block, remainder := pem.Decode(data)
				if kind == "signature" {
					block.Bytes[len(block.Bytes)-1] ^= 1
				} else {
					other, err := issueCertificate(now)
					if err != nil {
						t.Fatal(err)
					}
					_, remainder = pem.Decode(other)
					defer clear(other)
				}
				data = append(pem.EncodeToMemory(block), remainder...)
			}
			if kind == "oversized" {
				data = append(data, make([]byte, 64*1024)...)
			}
			name := filepath.Join(c.DataDirectory, "localhost.pem")
			if err := writePrivate(name, data); err != nil {
				t.Fatal(err)
			}
			switch kind {
			case "permissions":
				if err := os.Chmod(name, 0644); err != nil {
					t.Fatal(err)
				}
			case "symlink", "hardlink":
				original := filepath.Join(c.DataDirectory, "original.pem")
				if err := os.Rename(name, original); err != nil {
					t.Fatal(err)
				}
				if kind == "symlink" {
					if err := os.Symlink(original, name); err != nil {
						t.Fatal(err)
					}
				} else if err := os.Link(original, name); err != nil {
					t.Fatal(err)
				}
			}
			called := false
			_, err := certificateAt(c.DataDirectory, now, func(string, []byte) error {
				called = true
				return nil
			})
			if !errors.Is(err, ErrUnsafeState) || called {
				t.Fatal("unsafe leaf reached renewal publication", err, called)
			}
			after, err := os.ReadFile(name)
			if err != nil || !bytes.Equal(data, after) {
				t.Fatal("refused leaf changed", err)
			}
			clear(after)
		})
	}
}

func TestCertificateRenewalPublicationFailurePreservesState(t *testing.T) {
	c := config(t)
	if err := privateDirectory(c.DataDirectory); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	name := filepath.Join(c.DataDirectory, "localhost.pem")
	data := certificateFixture(t, now, now.Add(-time.Hour), now.Add(-time.Minute), "127.0.0.1")
	defer clear(data)
	if err := writePrivate(name, data); err != nil {
		t.Fatal(err)
	}
	authFile := filepath.Join(c.DataDirectory, "auth-canary")
	authBytes := []byte("private account state unchanged")
	if err := writePrivate(authFile, authBytes); err != nil {
		t.Fatal(err)
	}
	failure := errors.New("fixture atomic publication failure")
	calls := 0
	_, err := certificateAt(c.DataDirectory, now, func(path string, candidate []byte) error {
		calls++
		if path != name || bytes.Equal(candidate, data) {
			t.Fatal("wrong publication")
		}
		return failure
	})
	if !errors.Is(err, failure) || calls != 1 {
		t.Fatal("publication failure lost", err)
	}
	after, err := readPrivate(name)
	if err != nil || !bytes.Equal(after, data) {
		t.Fatal("failed renewal changed PEM", err)
	}
	clear(after)
	after, err = readPrivate(authFile)
	if err != nil || !bytes.Equal(after, authBytes) {
		t.Fatal("failed renewal changed auth", err)
	}
	clear(after)
}

func TestCertificateRenewalPreservesHostedSessionAndExactAttach(t *testing.T) {
	c := config(t)
	h := started(t, c)
	attachment, err := Attach(t.Context(), c.DataDirectory)
	if err != nil {
		t.Fatal(err)
	}
	rpc := gulv2connect.NewAuthServiceClient(client(t, h), h.Origin())
	setup := connect.NewRequest(&gulv2.FirstRunSetupRequest{Password: []byte("certificate renewal fixture password")})
	setup.Header().Set("Origin", h.Origin())
	setup.Header().Set(api.BrowserHeader, "1")
	browserFetchMetadata(setup.Header())
	setup.Header().Set(api.SetupHeader, attachment.SetupCredential)
	if _, err := rpc.FirstRunSetup(t.Context(), setup); err != nil {
		t.Fatal(err)
	}
	login := connect.NewRequest(&gulv2.LoginRequest{Password: []byte("certificate renewal fixture password")})
	login.Header().Set("Origin", h.Origin())
	login.Header().Set(api.BrowserHeader, "1")
	browserFetchMetadata(login.Header())
	loggedIn, err := rpc.Login(t.Context(), login)
	if err != nil {
		t.Fatal(err)
	}
	cookie := strings.Split(loggedIn.Header().Get("Set-Cookie"), ";")[0]
	csrf := loggedIn.Msg.Session.CsrfToken
	subject, err := h.store.Presentation().AccountSubject(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	revoked, err := h.Boundary.Sessions.Issue(t.Context(), subject)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Boundary.Sessions.Revoke(t.Context(), revoked.Token); err != nil {
		t.Fatal(err)
	}
	expiredSessions := auth.NewSessionsWithClock(h.store.Auth(), func() time.Time {
		return time.Now().Add(-auth.SessionLifetime - time.Minute)
	})
	expiredCredentials, err := expiredSessions.Issue(t.Context(), subject)
	if err != nil {
		t.Fatal(err)
	}
	expired := expiredCredentials.Token
	oldDER := h.CertificateDER()
	oldClient := client(t, h)
	if err := h.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	expiredPEM := certificateFixture(t, now, now.Add(-time.Hour), now.Add(-time.Minute), "127.0.0.1")
	if err := writePrivate(filepath.Join(c.DataDirectory, "localhost.pem"), expiredPEM); err != nil {
		t.Fatal(err)
	}
	clear(expiredPEM)
	next := started(t, c)
	if bytes.Equal(oldDER, next.CertificateDER()) {
		t.Fatal("expired certificate retained")
	}
	attached, err := Attach(t.Context(), c.DataDirectory)
	if err != nil || !bytes.Equal(attached.CertificateDER, next.CertificateDER()) {
		t.Fatal("Attach did not pin renewed leaf", err)
	}
	// The old, still-valid trust root cannot verify the replacement key.
	request, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, next.Origin(), nil)
	if response, err := oldClient.Do(request); err == nil {
		response.Body.Close()
		t.Fatal("old certificate trust accepted new leaf")
	}
	nextRPC := gulv2connect.NewAuthServiceClient(client(t, next), next.Origin())
	check := func(cookie string, authenticated bool) {
		t.Helper()
		state := connect.NewRequest(&gulv2.AuthServiceGetSessionRequest{})
		state.Header().Set("Origin", next.Origin())
		state.Header().Set(api.BrowserHeader, "1")
		browserFetchMetadata(state.Header())
		state.Header().Set("Cookie", cookie)
		result, err := nextRPC.GetSession(t.Context(), state)
		if err != nil || result.Msg.Session.Authenticated != authenticated {
			t.Fatal("renewal changed session validity", err)
		}
		if authenticated && result.Msg.Session.CsrfToken != csrf {
			t.Fatal("renewal changed CSRF")
		}
	}
	check(cookie, true)
	name := strings.SplitN(cookie, "=", 2)[0]
	check(name+"="+revoked.Token, false)
	check(name+"="+expired, false)
	logout := connect.NewRequest(&gulv2.LogoutRequest{})
	logout.Header().Set("Origin", next.Origin())
	logout.Header().Set(api.BrowserHeader, "1")
	browserFetchMetadata(logout.Header())
	logout.Header().Set("Cookie", cookie)
	logout.Header().Set(api.CSRFHeader, csrf)
	if _, err := nextRPC.Logout(t.Context(), logout); err != nil {
		t.Fatal("persisted CSRF rejected", err)
	}
	check(cookie, false)
}
