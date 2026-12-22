// Package hostseed builds immutable per-process seeded fixtures (SQLite v24
// snapshots and loopback ECDSA P-256 localhost.pem) using sync.OnceValues so
// repeated host/API tests copy bytes instead of re-running 24 migrations,
// Argon2id setup, or ECDSA key generation.
//
// All temporary build directories are removed immediately inside each
// initializer, leaving zero /tmp/gul-* directories behind.
package hostseed

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/auth"
	"github.com/rootkernel/gul/internal/storage"
)

// DefaultPassword is the production-length password hashed once for the
// cached account SQLite snapshot.
const DefaultPassword = "isolated hostseed password"

type accountSeed struct {
	dbBytes []byte
	subject string
}

var (
	emptySQLiteOnce = sync.OnceValues(func() ([]byte, error) {
		return buildEmptySQLite()
	})
	defaultAccountOnce = sync.OnceValues(func() (accountSeed, error) {
		return buildAccountSQLite(DefaultPassword)
	})
	localhostPEMOnce = sync.OnceValues(func() ([]byte, error) {
		return buildLocalhostPEM()
	})

	customAccountMu    sync.Mutex
	customAccountCache = make(map[string]accountSeed)
)

func withSeedDir(prefix string, fn func(dir string) error) error {
	dir, err := os.MkdirTemp("/tmp", prefix)
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	if err := os.Chmod(dir, 0o700); err != nil {
		return err
	}
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return err
	}
	return fn(resolved)
}

func buildEmptySQLite() ([]byte, error) {
	var data []byte
	err := withSeedDir("gul-seed-v24-", func(dir string) error {
		ctx := context.Background()
		dbPath := filepath.Join(dir, "gul.sqlite")
		store, err := storage.Open(ctx, dbPath)
		if err != nil {
			return err
		}
		backupPath := filepath.Join(dir, "snapshot.sqlite")
		if err := store.Backup(ctx, backupPath); err != nil {
			_ = store.Close()
			return err
		}
		if err := store.Close(); err != nil {
			return err
		}
		data, err = os.ReadFile(backupPath)
		return err
	})
	return data, err
}

func buildAccountSQLite(password string) (accountSeed, error) {
	var seed accountSeed
	err := withSeedDir("gul-seed-acct-", func(dir string) error {
		ctx := context.Background()
		dbPath := filepath.Join(dir, "gul.sqlite")
		store, err := storage.Open(ctx, dbPath)
		if err != nil {
			return err
		}
		accounts := auth.NewService(store.Auth())
		grant, err := accounts.GrantLocalSetup(ctx)
		if err != nil {
			_ = store.Close()
			return err
		}
		subject, err := accounts.FirstRunSetup(ctx, grant, []byte(password))
		if err != nil {
			_ = store.Close()
			return err
		}
		backupPath := filepath.Join(dir, "snapshot.sqlite")
		if err := store.Backup(ctx, backupPath); err != nil {
			_ = store.Close()
			return err
		}
		if err := store.Close(); err != nil {
			return err
		}
		raw, err := os.ReadFile(backupPath)
		if err != nil {
			return err
		}
		seed = accountSeed{dbBytes: raw, subject: subject}
		return nil
	})
	return seed, err
}

func buildLocalhostPEM() ([]byte, error) {
	now := time.Now()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return nil, err
	}
	template := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: "Gul local host"},
		NotBefore:             now.Add(-time.Minute),
		NotAfter:              now.Add(825 * 24 * time.Hour),
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1")},
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		return nil, err
	}
	encoded, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, err
	}
	defer clear(encoded)
	return append(
		pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: encoded})...,
	), nil
}

// EmptySQLiteBytes returns a fresh copy of the cached empty v24 SQLite image.
func EmptySQLiteBytes() ([]byte, error) {
	raw, err := emptySQLiteOnce()
	if err != nil {
		return nil, err
	}
	return append([]byte(nil), raw...), nil
}

// AccountSQLiteBytes returns a fresh copy of a cached v24 SQLite image seeded
// with one account hashed with production Argon2id parameters.
func AccountSQLiteBytes(password string) ([]byte, string, error) {
	if password == "" {
		password = DefaultPassword
	}
	if password == DefaultPassword {
		seed, err := defaultAccountOnce()
		if err != nil {
			return nil, "", err
		}
		return append([]byte(nil), seed.dbBytes...), seed.subject, nil
	}
	customAccountMu.Lock()
	if seed, ok := customAccountCache[password]; ok {
		customAccountMu.Unlock()
		return append([]byte(nil), seed.dbBytes...), seed.subject, nil
	}
	customAccountMu.Unlock()

	seed, err := buildAccountSQLite(password)
	if err != nil {
		return nil, "", err
	}
	customAccountMu.Lock()
	customAccountCache[password] = seed
	customAccountMu.Unlock()
	return append([]byte(nil), seed.dbBytes...), seed.subject, nil
}

// LocalhostPEMBytes returns a fresh copy of the cached ECDSA P-256 127.0.0.1
// loopback certificate/key PEM bundle.
func LocalhostPEMBytes() ([]byte, error) {
	raw, err := localhostPEMOnce()
	if err != nil {
		return nil, err
	}
	return append([]byte(nil), raw...), nil
}

// WriteEmptySQLite copies the cached empty v24 SQLite image to dest (0600)
// inside an owner-only 0700 directory.
func WriteEmptySQLite(t testing.TB, dest string) {
	t.Helper()
	raw, err := emptySQLiteOnce()
	if err != nil {
		t.Fatalf("seed empty sqlite: %v", err)
	}
	writePrivateSnapshot(t, dest, raw)
}

// WriteAccountSQLite copies a cached Argon2id-seeded v24 SQLite image to dest
// (0600) and returns its subject ID.
func WriteAccountSQLite(t testing.TB, dest, password string) string {
	t.Helper()
	raw, subject, err := AccountSQLiteBytes(password)
	if err != nil {
		t.Fatalf("seed account sqlite: %v", err)
	}
	writePrivateSnapshot(t, dest, raw)
	return subject
}

// WriteLocalhostPEM copies the cached loopback localhost.pem to dest (0600).
func WriteLocalhostPEM(t testing.TB, dest string) {
	t.Helper()
	raw, err := localhostPEMOnce()
	if err != nil {
		t.Fatalf("seed localhost.pem: %v", err)
	}
	writePrivateSnapshot(t, dest, raw)
}

func writePrivateSnapshot(t testing.TB, dest string, data []byte) {
	t.Helper()
	if !filepath.IsAbs(dest) {
		t.Fatalf("snapshot destination must be absolute: %q", dest)
	}
	dir := filepath.Dir(dest)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatalf("mkdir snapshot dir: %v", err)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatalf("chmod snapshot dir: %v", err)
	}
	if err := os.WriteFile(dest, data, 0o600); err != nil {
		t.Fatalf("write snapshot %s: %v", dest, err)
	}
	if err := os.Chmod(dest, 0o600); err != nil {
		t.Fatalf("chmod snapshot %s: %v", dest, err)
	}
}

// CopyToDataDir writes both an account-seeded gul.sqlite and localhost.pem
// into dataDir (ensuring 0700 dir / 0600 files) and returns the subject ID.
func CopyToDataDir(t testing.TB, dataDir, password string) string {
	t.Helper()
	if !filepath.IsAbs(dataDir) {
		t.Fatalf("dataDir must be absolute: %q", dataDir)
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		t.Fatal(fmt.Errorf("create dataDir: %w", err))
	}
	if err := os.Chmod(dataDir, 0o700); err != nil {
		t.Fatal(fmt.Errorf("chmod dataDir: %w", err))
	}
	WriteLocalhostPEM(t, filepath.Join(dataDir, "localhost.pem"))
	return WriteAccountSQLite(t, filepath.Join(dataDir, "gul.sqlite"), password)
}
