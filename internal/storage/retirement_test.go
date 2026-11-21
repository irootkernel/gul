package storage

import (
	"bytes"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/auth"
)

// Frozen from committed pre-retirement source 7f93f39bfb2e, independently of
// the migration implementation under test.
var historicalMigrationDigests = map[int]string{
	1:  "68fc5c341806d0c7f164a440b635146075b31034dfa5cb3ba22c1a6e8dfc824a",
	2:  "4a1fa897ed4c8be28cd77e967d4c2169e8f7e738e2b401b6ba8e431c8ff1e267",
	3:  "8c39219d26e4452e4be89fccefa599c94c2d7517f1402afbd761c66a0d0cef34",
	4:  "135ca69f884e48e9ce0f0c00fadfbcee794726b3d15ca2a1c93be7e479e68301",
	5:  "0f6ba055ef478eb4904da2f0d3e33ac82ac8bbf176d5834770dd3443518829af",
	6:  "b8cc210634738a9d5af6742bde72403868b90911b203736d68046e6b18cec5fc",
	7:  "81d31946d5da14f679b8b893959046d2214750ac92af4e3110effd73126d9fac",
	8:  "83a75e8dbe157b2e78325f1591b4bf9f4f96e85987f9de682e47f562bc6c5811",
	9:  "f31494db9545bf0813a9df4a9b67e1717c19b2f19dc6ac76a8e0cc93779cfcf7",
	10: "eced46bce1564183ac7acdb30cc6e182ae56187b345f3af8eca17e019e3ca1a0",
	11: "cb8b6e593ec6795e610fac269afc0a5d469a0c1c6c3269321d7879a8138833e9",
	12: "cd39b4916fa67c0b76af91e5ebd4fdd4a0cecec3a5594a673278473f11c3ffb4",
	13: "f8dcbe35c657587d387f71593efca4f386a97ca0e44cdc6ebd0feadcba9c6b60",
	14: "2e19b9d332f7beb1b69bd0f5284f072a77c841679ce47d32c11e9c248a293d4f",
	15: "5a21bf994fac56ab97e23d1fc8806748727302d12aebebd019c439398f7fc234",
	16: "edd97eaf4e9928f451ea8e5e39ca92ee4c01f471049e30574a141f8884881acb",
	17: "362ebc437a548c881378122078eb7ec058eca61339da3d109b92179753a2ef60",
	18: "5e9a7a1cf573eab1b6a8d5925bce4e917c38b0c306bfc25a677f3240f1ed6d11",
	19: "900577b775ead683051862ed5f2c15ce15e0074de27e1a0991e85d99353d8ce5",
}

func TestHistoricalMigrationBytesRemainImmutable(t *testing.T) {
	for version, expected := range historicalMigrationDigests {
		if got := digestStatements(migrationStatements(version)); got != expected {
			t.Fatalf("historical migration %d changed", version)
		}
	}
	if digestStatements(engineMigrationData) != "7cc4dd2e01f62105ffa2b58e669f7741d0c610c55357fcf22b69cb22ff4faa21" || digestStatements(v2WriteMigrationData) != "0bd5dd099152bc52d0b095667cfd6042223e54eb15bf2b1e0ac96b0d0779ecd0" {
		t.Fatal("historical data transform changed")
	}
}

func historicalStore(t *testing.T, version int) (*Store, string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "gul.sqlite")
	if err := os.WriteFile(file, nil, 0600); err != nil {
		t.Fatal(err)
	}
	writer, err := sql.Open("sqlite", databaseURL(file, false))
	if err != nil {
		t.Fatal(err)
	}
	writer.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = writer.Close() })
	for next := 1; next <= version; next++ {
		if err := applyMigration(t.Context(), writer, next); err != nil {
			t.Fatal(next, err)
		}
	}
	reader, err := sql.Open("sqlite", databaseURL(file, true))
	if err != nil {
		t.Fatal(err)
	}
	reader.SetMaxOpenConns(4)
	s := &Store{writer: writer, reader: reader, path: file}
	t.Cleanup(func() { _ = s.Close() })
	return s, file
}

func assertRetiredInventory(t *testing.T, s *Store) {
	t.Helper()
	for _, table := range retiredOperationalTables {
		var count int
		if err := s.reader.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE name=?", table).Scan(&count); err != nil || count != 0 {
			t.Fatal("retired table survived", table, err)
		}
	}
	if err := verifyDatabaseVersion(t.Context(), s.writer, schemaVersion); err != nil {
		t.Fatal("final schema/ledger", err)
	}
}

// Replaces the existing all-historical upgrade campaign in observation_test.go.
// Empty and retained versions end at the exact current inventory.
func TestMigrationFromEveryRetainedVersionToFinalSchema(t *testing.T) {
	for version := 0; version < schemaVersion; version++ {
		t.Run(fmt.Sprint(version), func(t *testing.T) {
			s, file := historicalStore(t, version)
			if version > 0 {
				if _, err := s.writer.Exec("INSERT INTO app_account VALUES('retained-owner','historical')"); err != nil {
					t.Fatal(err)
				}
			}
			if err := migrate(t.Context(), s.writer, file); err != nil {
				t.Fatal("upgrade", err)
			}
			assertRetiredInventory(t, s)
			var identities int
			if err := s.reader.QueryRow("SELECT COUNT(*) FROM app_account WHERE subject_id='retained-owner' AND created_at='historical'").Scan(&identities); err != nil || identities != min(version, 1) {
				t.Fatal("identity changed", err)
			}
			for old := 1; old <= 19; old++ {
				var digest string
				if err := s.reader.QueryRow("SELECT digest FROM schema_migrations WHERE version=?", old).Scan(&digest); err != nil || digest != historicalMigrationDigests[old] {
					t.Fatal("ledger changed", old, err)
				}
			}
			priorVersion := max(19, version)
			backups, err := filepath.Glob(filepath.Join(filepath.Dir(file), fmt.Sprintf(".gul-migration-v%d-*.sqlite", priorVersion)))
			if err != nil || len(backups) != 1 {
				t.Fatal("missing pre-drop image", err)
			}
			info, err := os.Stat(backups[0])
			if err != nil || info.Mode().Perm() != 0600 {
				t.Fatal("unsafe pre-drop image", err)
			}
			backup, err := sql.Open("sqlite", databaseURL(backups[0], true))
			if err != nil {
				t.Fatal(err)
			}
			if err := verifyDatabaseVersion(t.Context(), backup, priorVersion); err != nil {
				t.Fatal("backup lost exact historical schema", err)
			}
			if err := backup.Close(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestRetirementFailureRollsBackEveryDropAndLedger(t *testing.T) {
	s, _ := historicalStore(t, 19)
	original := retirementStatements
	retirementStatements = append([]string(nil), original...)
	retirementStatements[5] = "DROP TABLE missing_retirement_fault"
	t.Cleanup(func() { retirementStatements = original })
	if err := applyMigration(t.Context(), s.writer, 20); err == nil {
		t.Fatal("injected middle-drop failure succeeded")
	}
	retirementStatements = original
	if err := verifyDatabaseVersion(t.Context(), s.writer, 19); err != nil {
		t.Fatal("drop rollback lost schema or ledger", err)
	}
}

func TestRetirementBackupFailurePreventsDDL(t *testing.T) {
	s, file := historicalStore(t, 19)
	dir := filepath.Dir(file)
	if err := os.Chmod(dir, 0755); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0700)
	err := migrate(t.Context(), s.writer, file)
	if err == nil || !strings.Contains(err.Error(), "Gul migration backup:") {
		t.Fatal("backup failure did not stop migration", err)
	}
	if err := verifyDatabaseVersion(t.Context(), s.writer, 19); err != nil {
		t.Fatal("backup failure changed database", err)
	}
}

func TestRetirementFrom19PreservesAuthenticationAndPushRecords(t *testing.T) {
	s, file := historicalStore(t, 19)
	_, _, _, credential, _ := seedPushFixture(t, s, file)
	key, err := s.Push().VAPID(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer clear(key)
	if err := s.Push().QueueTest(t.Context(), "owner", auth.SecretDigest(credential.Token), func() string {
		sub, err := s.Push().Subscription(t.Context(), "owner", auth.SecretDigest(credential.Token))
		if err != nil {
			t.Fatal(err)
		}
		return sub.ID
	}(), "session"); err != nil {
		t.Fatal(err)
	}
	removed := map[string]bool{}
	for _, name := range retiredOperationalTables {
		removed[name] = true
	}
	var tables []string
	rows, err := s.reader.Query("SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%' ORDER BY name")
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		if name != "schema_migrations" && !removed[name] {
			tables = append(tables, name)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	rows.Close()
	before := map[string][][]any{}
	for _, table := range tables {
		before[table] = legacyRows(t, s.reader, "SELECT * FROM "+table+" ORDER BY 1")
	}
	if err := migrate(t.Context(), s.writer, file); err != nil {
		t.Fatal(err)
	}
	assertRetiredInventory(t, s)
	for _, table := range tables {
		if !reflect.DeepEqual(before[table], legacyRows(t, s.reader, "SELECT * FROM "+table+" ORDER BY 1")) {
			t.Fatal("retained record changed", table)
		}
	}
	if _, err := s.Auth().LookupSession(t.Context(), auth.SecretDigest(credential.Token), time.Now()); err != nil {
		t.Fatal("authentication invalidated", err)
	}
	after, err := s.Push().VAPID(t.Context())
	defer clear(after)
	if err != nil || !bytes.Equal(key, after) {
		t.Fatal("VAPID identity changed", err)
	}
}
