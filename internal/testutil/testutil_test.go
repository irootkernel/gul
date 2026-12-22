package testutil

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

type fakeTB struct {
	testing.TB
	name     string
	failed   bool
	skipped  bool
	skipMsg  string
	logs     []string
	cleanups []func()
}

func (f *fakeTB) Helper()                      {}
func (f *fakeTB) Name() string                 { return f.name }
func (f *fakeTB) Failed() bool                 { return f.failed }
func (f *fakeTB) Cleanup(fn func())            { f.cleanups = append(f.cleanups, fn) }
func (f *fakeTB) Logf(format string, a ...any) { f.logs = append(f.logs, fmt.Sprintf(format, a...)) }
func (f *fakeTB) Skip(args ...any)             { f.skipped = true; f.skipMsg = fmt.Sprint(args...) }
func (f *fakeTB) Skipf(format string, a ...any) {
	f.skipped = true
	f.skipMsg = fmt.Sprintf(format, a...)
}
func (f *fakeTB) runCleanups() {
	for i := len(f.cleanups) - 1; i >= 0; i-- {
		f.cleanups[i]()
	}
}

func TestTempDirCreatesShortPrivateDirAndCleansUp(t *testing.T) {
	var dir string
	inner := &fakeTB{name: "TestTempDir"}
	dir = TempDir(inner, "gul-tu-")
	if !strings.HasPrefix(dir, "/tmp/") && !strings.HasPrefix(dir, "/private/tmp/") {
		t.Fatalf("TempDir = %q, want short /tmp path", dir)
	}
	info, err := os.Stat(dir)
	if err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("TempDir mode = %v, err = %v", info, err)
	}
	inner.runCleanups()
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("TempDir leaked after cleanup: %v", err)
	}
}

func TestRequireDeploy(t *testing.T) {
	t.Setenv("GUL_TEST_DEPLOY", "")
	unset := &fakeTB{name: "TestUnset"}
	RequireDeploy(unset)
	if !unset.skipped || !strings.Contains(unset.skipMsg, "GUL_TEST_DEPLOY=1") {
		t.Fatalf("expected skip when unset, got skipped=%v msg=%q", unset.skipped, unset.skipMsg)
	}

	t.Setenv("GUL_TEST_DEPLOY", "0")
	zero := &fakeTB{name: "TestZero"}
	RequireDeploy(zero)
	if !zero.skipped {
		t.Fatalf("expected skip when GUL_TEST_DEPLOY=0")
	}

	t.Setenv("GUL_TEST_DEPLOY", "1")
	enabled := &fakeTB{name: "TestEnabled"}
	RequireDeploy(enabled)
	if enabled.skipped {
		t.Fatalf("unexpected skip when GUL_TEST_DEPLOY=1")
	}
}

func TestRetainOnFailurePassLeavesZeroFiles(t *testing.T) {
	failureRoot := t.TempDir()
	t.Setenv("GUL_TEST_FAILURE_DIR", failureRoot)

	inner := &fakeTB{name: "TestPassingCase", failed: false}
	work := TempDir(inner, "gul-pass-")
	if err := os.WriteFile(filepath.Join(work, "gul.log"), []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	RetainOnFailure(inner, "pass", work)
	inner.runCleanups()

	if len(inner.logs) != 0 {
		t.Fatalf("passing test logged failure artifacts: %v", inner.logs)
	}
	entries, err := os.ReadDir(failureRoot)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("passing test retained %d entries in failure root", len(entries))
	}
	if _, err := os.Stat(work); !os.IsNotExist(err) {
		t.Fatalf("passing test leaked work dir: %v", err)
	}
}

func TestRetainOnFailureRedactsAndExcludesSecrets(t *testing.T) {
	failureRoot := t.TempDir()
	t.Setenv("GUL_TEST_FAILURE_DIR", failureRoot)
	t.Setenv("GUL_TEST_RUN_ID", "unit-run-1")

	inner := &fakeTB{name: "TestFailingCase/Sub", failed: true}
	work := TempDir(inner, "gul-fail-")

	logContent := strings.Join([]string{
		"Authorization: Bearer super-secret-token",
		"Cookie: __Host-gul-session=abc123secret; other=val",
		"Set-Cookie: __Host-gul-session=xyz789secret; Path=/; HttpOnly",
		"X-Gul-CSRF: csrf-secret",
		"X-Gul-Desktop: desktop-secret",
		"X-Gul-Setup: setup-secret",
		"X-Gul-Native-Host: native-secret",
		"X-Gul-Library-Grant: grant-secret",
		"normal log line",
	}, "\n")
	if err := os.WriteFile(filepath.Join(work, "gul.log"), []byte(logContent), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "localhost.pem"), []byte("PRIVATE KEY"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "secret.carrier"), []byte("CARRIER"), 0o600); err != nil {
		t.Fatal(err)
	}
	profileDir := filepath.Join(work, "chrome-profile")
	if err := os.Mkdir(profileDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(profileDir, "Cookies"), []byte("browser-cookie"), 0o600); err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(work, "gul.sqlite")
	if sqliteBin, err := exec.LookPath("sqlite3"); err == nil {
		sql := "CREATE TABLE schema_migrations(version INTEGER); INSERT INTO schema_migrations VALUES (1),(2); CREATE TABLE items(id INTEGER); INSERT INTO items VALUES (10),(20),(30); PRAGMA user_version = 2;"
		if out, err := exec.Command(sqliteBin, dbPath, sql).CombinedOutput(); err != nil {
			t.Fatalf("seed sqlite: %v: %s", err, out)
		}
	} else {
		if err := os.WriteFile(dbPath, []byte("SQLite format 3\x00"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(dbPath+"-wal", []byte("wal-bytes"), 0o600); err != nil {
		t.Fatal(err)
	}

	RetainOnFailure(inner, "host", work)
	inner.runCleanups()

	if len(inner.logs) != 1 || !strings.HasPrefix(inner.logs[0], "FAILURE_ARTIFACTS=") {
		t.Fatalf("expected exactly one FAILURE_ARTIFACTS= line, got %v", inner.logs)
	}
	artifactDir := strings.TrimPrefix(inner.logs[0], "FAILURE_ARTIFACTS=")
	if _, err := os.Stat(work); !os.IsNotExist(err) {
		t.Fatalf("TempDir was not cleaned up after retaining failure artifacts: %v", err)
	}

	dirInfo, err := os.Stat(artifactDir)
	if err != nil || dirInfo.Mode().Perm() != 0o700 {
		t.Fatalf("artifact dir mode = %v, err = %v", dirInfo, err)
	}

	for _, forbidden := range []string{"localhost.pem", "secret.carrier", "chrome-profile", "gul.sqlite", "gul.sqlite-wal"} {
		if _, err := os.Stat(filepath.Join(artifactDir, forbidden)); !os.IsNotExist(err) {
			t.Fatalf("excluded artifact %q was copied", forbidden)
		}
	}

	redactedBytes, err := os.ReadFile(filepath.Join(artifactDir, "gul.log"))
	if err != nil {
		t.Fatal(err)
	}
	redacted := string(redactedBytes)
	for _, secret := range []string{"super-secret-token", "abc123secret", "xyz789secret", "csrf-secret", "desktop-secret", "setup-secret", "native-secret", "grant-secret"} {
		if strings.Contains(redacted, secret) {
			t.Fatalf("secret %q leaked in retained gul.log:\n%s", secret, redacted)
		}
	}
	if !strings.Contains(redacted, "normal log line") || !strings.Contains(redacted, "[REDACTED]") {
		t.Fatalf("redacted log missing expected content:\n%s", redacted)
	}
	logInfo, err := os.Stat(filepath.Join(artifactDir, "gul.log"))
	if err != nil || logInfo.Mode().Perm() != 0o600 {
		t.Fatalf("gul.log mode = %v, err = %v", logInfo, err)
	}

	rawSQLiteSummary, err := os.ReadFile(filepath.Join(artifactDir, "gul.sqlite.summary.json"))
	if err != nil {
		t.Fatalf("missing sqlite summary: %v", err)
	}
	var sum sqliteSummary
	if err := json.Unmarshal(rawSQLiteSummary, &sum); err != nil {
		t.Fatalf("invalid sqlite summary JSON: %v", err)
	}
	if sum.Inspection == "ok" {
		if sum.UserVersion == nil || *sum.UserVersion != 2 || len(sum.Migrations) != 2 || sum.TableRowCounts["items"] != 3 {
			t.Fatalf("unexpected sqlite summary: %+v", sum)
		}
	}

	rawSummary, err := os.ReadFile(filepath.Join(artifactDir, "summary.json"))
	if err != nil {
		t.Fatalf("missing summary.json: %v", err)
	}
	var fs failureSummary
	if err := json.Unmarshal(rawSummary, &fs); err != nil {
		t.Fatal(err)
	}
	if fs.ExcludedCount < 5 {
		t.Fatalf("expected >= 5 excluded items, got %d", fs.ExcludedCount)
	}
	if sumInfo, err := os.Stat(filepath.Join(artifactDir, "summary.json")); err != nil || sumInfo.Mode().Perm() != 0o600 {
		t.Fatalf("summary.json mode = %v, err = %v", sumInfo, err)
	}
}

func TestRetainOnFailureReviewFixes(t *testing.T) {
	failureRoot := t.TempDir()
	t.Setenv("GUL_TEST_FAILURE_DIR", failureRoot)
	t.Setenv("GUL_TEST_RUN_ID", "unit-run-fixes")

	inner := &fakeTB{name: "TestReviewFixes", failed: true}
	work := TempDir(inner, "gul-fix-")

	// F2: excluded filenames and content-sniffed secrets/SQLite.
	mustWrite := func(rel string, data []byte) {
		t.Helper()
		p := filepath.Join(work, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite("core.json", []byte(`{"capability":"cap-secret"}`))
	mustWrite("state/api-token", []byte("tok-secret"))
	mustWrite("data.sqlite3", []byte("SQLite format 3\x00"))
	mustWrite("data.sqlite3-wal", []byte("wal"))
	mustWrite(".gul-backup-abc", []byte("backup"))
	mustWrite(".gul-state-xyz", []byte("state"))
	mustWrite("disguised-db.dat", []byte("SQLite format 3\x00padding"))
	mustWrite("disguised-key.txt", []byte("-----BEGIN EC PRIVATE KEY-----\nabc\n-----END EC PRIVATE KEY-----"))

	// F3: rotated log, JSON array headers, Python dict reprs, camel/snake credentials.
	rotatedLog := strings.Join([]string{
		`{"X-Gul-CSRF":["arr-csrf-secret"],"Authorization":["Bearer arr-bearer-secret"]}`,
		`{'X-Gul-CSRF': 'py-dict-csrf', 'Cookie': 'py-dict-cookie'}`,
		`{"csrfToken":"json-csrf-tok","csrf_token":"snake-csrf-tok","desktopCredential":"desk-cred","desktop_credential":"desk-snake","setupCredential":"setup-cred","setup_credential":"setup-snake","capability":"cap-val"}`,
		"rotated safe line",
	}, "\n")
	mustWrite("gul.log.1", []byte(rotatedLog))

	// F4: repo browser profile dirs and Local State dir.
	mustWrite("browser/Cookies", []byte("bc"))
	mustWrite("browser-blocked/Cookies", []byte("bbc"))
	mustWrite("arbitrary-dir/Local State", []byte("{}"))
	mustWrite("arbitrary-dir/inner.txt", []byte("should-be-skipped"))

	// F1: FIFO special file skipped.
	fifoPath := filepath.Join(work, "event.fifo")
	if err := syscall.Mkfifo(fifoPath, 0o600); err != nil {
		t.Fatalf("mkfifo: %v", err)
	}

	// F7: SQLite DB with non-empty sibling -wal file.
	dbPath := filepath.Join(work, "waldb.sqlite")
	if sqliteBin, err := exec.LookPath("sqlite3"); err == nil {
		sql := "CREATE TABLE t(id INTEGER); PRAGMA user_version = 7;"
		if out, err := exec.Command(sqliteBin, dbPath, sql).CombinedOutput(); err != nil {
			t.Fatalf("seed waldb: %v: %s", err, out)
		}
	} else {
		mustWrite("waldb.sqlite", []byte("SQLite format 3\x00"))
	}
	mustWrite("waldb.sqlite-wal", []byte("non-empty-wal-bytes"))

	RetainOnFailure(inner, "fixes", work)
	inner.runCleanups()

	if len(inner.logs) != 1 || !strings.HasPrefix(inner.logs[0], "FAILURE_ARTIFACTS=") {
		t.Fatalf("expected one FAILURE_ARTIFACTS= line, got %v", inner.logs)
	}
	artifactDir := strings.TrimPrefix(inner.logs[0], "FAILURE_ARTIFACTS=")

	for _, forbidden := range []string{
		"core.json", "state/api-token", "data.sqlite3", "data.sqlite3-wal",
		".gul-backup-abc", ".gul-state-xyz", "disguised-db.dat", "disguised-key.txt",
		"browser", "browser-blocked", "arbitrary-dir", "event.fifo", "waldb.sqlite", "waldb.sqlite-wal",
	} {
		if _, err := os.Stat(filepath.Join(artifactDir, forbidden)); !os.IsNotExist(err) {
			t.Fatalf("excluded/special artifact %q leaked into %s", forbidden, artifactDir)
		}
	}

	if _, err := os.Stat(filepath.Join(artifactDir, "disguised-db.dat.summary.json")); err != nil {
		t.Fatalf("content-sniffed SQLite did not emit summary: %v", err)
	}

	rotBytes, err := os.ReadFile(filepath.Join(artifactDir, "gul.log.1"))
	if err != nil {
		t.Fatalf("rotated log not retained: %v", err)
	}
	rot := string(rotBytes)
	for _, secret := range []string{
		"arr-csrf-secret", "arr-bearer-secret", "py-dict-csrf", "py-dict-cookie",
		"json-csrf-tok", "snake-csrf-tok", "desk-cred", "desk-snake",
		"setup-cred", "setup-snake", "cap-val",
	} {
		if strings.Contains(rot, secret) {
			t.Fatalf("secret %q leaked in gul.log.1:\n%s", secret, rot)
		}
	}
	if !strings.Contains(rot, "rotated safe line") {
		t.Fatalf("safe line dropped from gul.log.1:\n%s", rot)
	}

	rawWALSummary, err := os.ReadFile(filepath.Join(artifactDir, "waldb.sqlite.summary.json"))
	if err != nil {
		t.Fatalf("missing waldb summary: %v", err)
	}
	var walSum sqliteSummary
	if err := json.Unmarshal(rawWALSummary, &walSum); err != nil {
		t.Fatal(err)
	}
	if !walSum.WALPresent || !strings.Contains(walSum.StaleRisk, "immutable=1") {
		t.Fatalf("expected wal_present=true and stale_risk, got %+v", walSum)
	}

	rawSummary, err := os.ReadFile(filepath.Join(artifactDir, "summary.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fs failureSummary
	if err := json.Unmarshal(rawSummary, &fs); err != nil {
		t.Fatal(err)
	}
	if fs.SkippedCount < 1 {
		t.Fatalf("expected skipped_count >= 1 for FIFO, got %d", fs.SkippedCount)
	}
}
