package hostseed

import (
	"crypto/tls"
	"crypto/x509"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/auth"
	"github.com/rootkernel/gul/internal/storage"
	"github.com/rootkernel/gul/internal/testutil"
)

func TestEmptySQLiteSnapshotIsValidAndIsolated(t *testing.T) {
	dirA := testutil.TempDir(t, "gul-hs-a-")
	dirB := testutil.TempDir(t, "gul-hs-b-")
	pathA := filepath.Join(dirA, "gul.sqlite")
	pathB := filepath.Join(dirB, "gul.sqlite")

	WriteEmptySQLite(t, pathA)
	WriteEmptySQLite(t, pathB)

	info, err := os.Stat(pathA)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("snapshot mode = %v, err = %v", info, err)
	}

	storeA, err := storage.Open(t.Context(), pathA)
	if err != nil {
		t.Fatalf("open snapshot A: %v", err)
	}
	defer storeA.Close()
	if err := storeA.Auth().CreateAccount(t.Context(), "only-in-a", time.Now()); err != nil {
		t.Fatalf("mutate snapshot A: %v", err)
	}
	if _, err := storeA.Auth().InitializePasswordAccount(t.Context(), auth.PasswordAccount{
		SubjectID: "only-in-a",
		Hash:      validCachedHash(t),
	}, time.Now()); err != nil {
		t.Fatalf("initialize password account in A: %v", err)
	}
	configuredA, err := auth.NewService(storeA.Auth()).AccountConfigured(t.Context())
	if err != nil || !configuredA {
		t.Fatalf("snapshot A configured = %v, %v", configuredA, err)
	}

	storeB, err := storage.Open(t.Context(), pathB)
	if err != nil {
		t.Fatalf("open snapshot B: %v", err)
	}
	defer storeB.Close()
	configuredB, err := auth.NewService(storeB.Auth()).AccountConfigured(t.Context())
	if err != nil || configuredB {
		t.Fatalf("snapshot B leaked mutation from A: configured=%v err=%v", configuredB, err)
	}
}

func validCachedHash(t *testing.T) string {
	t.Helper()
	dir := testutil.TempDir(t, "gul-hs-hash-")
	dbPath := filepath.Join(dir, "seed.sqlite")
	WriteAccountSQLite(t, dbPath, DefaultPassword)
	s, err := storage.Open(t.Context(), dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	acct, err := s.Auth().PasswordAccount(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return acct.Hash
}

func TestAccountSQLiteSnapshotUsesProductionArgon2id(t *testing.T) {
	dir := testutil.TempDir(t, "gul-hs-acct-")
	dbPath := filepath.Join(dir, "gul.sqlite")
	subject := WriteAccountSQLite(t, dbPath, DefaultPassword)
	if subject == "" {
		t.Fatal("empty subject returned")
	}
	store, err := storage.Open(t.Context(), dbPath)
	if err != nil {
		t.Fatalf("open account snapshot: %v", err)
	}
	defer store.Close()

	account, err := store.Auth().PasswordAccount(t.Context())
	if err != nil {
		t.Fatalf("read password account: %v", err)
	}
	if account.SubjectID != subject {
		t.Fatalf("subject mismatch: got %q, want %q", account.SubjectID, subject)
	}
	if !auth.ValidPasswordHash(account.Hash) {
		t.Fatalf("password hash does not match production Argon2id format: %q", account.Hash)
	}
	verified, err := auth.NewService(store.Auth()).VerifyPassword(t.Context(), []byte(DefaultPassword))
	if err != nil || verified != subject {
		t.Fatalf("verify password failed: subject=%q err=%v", verified, err)
	}
}

func TestLocalhostPEMSnapshotIsValidLoopbackCert(t *testing.T) {
	dir := testutil.TempDir(t, "gul-hs-cert-")
	pemPath := filepath.Join(dir, "localhost.pem")
	WriteLocalhostPEM(t, pemPath)

	info, err := os.Stat(pemPath)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("localhost.pem mode = %v, err = %v", info, err)
	}
	data, err := os.ReadFile(pemPath)
	if err != nil {
		t.Fatal(err)
	}
	pair, err := tls.X509KeyPair(data, data)
	if err != nil || len(pair.Certificate) != 1 {
		t.Fatalf("invalid keypair: %v", err)
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	if err := leaf.VerifyHostname("127.0.0.1"); err != nil {
		t.Fatalf("cert does not verify 127.0.0.1: %v", err)
	}
	now := time.Now()
	if now.Before(leaf.NotBefore) || !now.Before(leaf.NotAfter) {
		t.Fatalf("cert not currently valid: [%v, %v]", leaf.NotBefore, leaf.NotAfter)
	}
}
