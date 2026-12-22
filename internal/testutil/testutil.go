// Package testutil provides stdlib-only test helpers shared across Gul test
// packages without introducing internal import cycles.
package testutil

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	defaultFailureRoot = "/private/tmp/gul-test-failures"
	maxArtifactBytes   = 4 << 20
	maxTotalBytes      = 16 << 20
	maxArtifactFiles   = 128
)

var (
	defaultRunIDOnce sync.Once
	defaultRunIDVal  string
)

func defaultRunID() string {
	defaultRunIDOnce.Do(func() {
		if env := strings.TrimSpace(os.Getenv("GUL_TEST_RUN_ID")); env != "" {
			defaultRunIDVal = sanitizeName(env, "run")
			return
		}
		var suffix [4]byte
		_, _ = rand.Read(suffix[:])
		defaultRunIDVal = fmt.Sprintf("%s-%d-%s", time.Now().UTC().Format("20060102T150405Z"), os.Getpid(), hex.EncodeToString(suffix[:]))
	})
	return defaultRunIDVal
}

var nonSafeName = regexp.MustCompile(`[^a-zA-Z0-9._-]+`)

func sanitizeName(raw, fallback string) string {
	cleaned := strings.Trim(nonSafeName.ReplaceAllString(raw, "_"), "._-")
	if cleaned == "" {
		return fallback
	}
	if len(cleaned) > 96 {
		cleaned = cleaned[:96]
	}
	return cleaned
}

func sanitizePrefix(prefix string) string {
	cleaned := nonSafeName.ReplaceAllString(prefix, "-")
	cleaned = strings.TrimLeft(cleaned, ".-")
	if cleaned == "" {
		return "gul-test-"
	}
	if len(cleaned) > 40 {
		cleaned = cleaned[:40]
	}
	return cleaned
}

// TempDir creates a short 0700 directory under /tmp suitable for macOS 103-byte
// Unix domain sockets and removes it completely when the test ends.
//
// Register RetainOnFailure after TempDir so LIFO cleanup copies redacted
// failure diagnostics before TempDir removes the directory.
func TempDir(t testing.TB, prefix string) string {
	t.Helper()
	raw, err := os.MkdirTemp("/tmp", sanitizePrefix(prefix))
	if err != nil {
		t.Fatalf("create short temp dir: %v", err)
	}
	if err := os.Chmod(raw, 0o700); err != nil {
		_ = os.RemoveAll(raw)
		t.Fatalf("chmod short temp dir: %v", err)
	}
	resolved, err := filepath.EvalSymlinks(raw)
	if err != nil {
		_ = os.RemoveAll(raw)
		t.Fatalf("resolve short temp dir: %v", err)
	}
	t.Cleanup(func() {
		_ = os.RemoveAll(resolved)
	})
	return resolved
}

// RequireDeploy skips the calling test unless GUL_TEST_DEPLOY=1 is set.
func RequireDeploy(t testing.TB) {
	t.Helper()
	if os.Getenv("GUL_TEST_DEPLOY") != "1" {
		t.Skip("skipping deploy-tier test; set GUL_TEST_DEPLOY=1 (or run make test-deploy) to execute")
	}
}

// RetainOnFailure preserves redacted diagnostic artifacts strictly when
// t.Failed() is true. Passing tests leave zero files behind.
func RetainOnFailure(t testing.TB, label string, paths ...string) {
	t.Helper()
	captured := slices.Clone(paths)
	t.Cleanup(func() {
		retainOnFailure(t, label, captured)
	})
}

type sqliteSummary struct {
	File           string           `json:"file"`
	SizeBytes      int64            `json:"size_bytes"`
	UserVersion    *int64           `json:"user_version,omitempty"`
	Migrations     []int64          `json:"migrations,omitempty"`
	TableRowCounts map[string]int64 `json:"table_row_counts,omitempty"`
	WALPresent     bool             `json:"wal_present,omitempty"`
	StaleRisk      string           `json:"stale_risk,omitempty"`
	Inspection     string           `json:"inspection"`
}

type failureSummary struct {
	Test            string          `json:"test"`
	Label           string          `json:"label,omitempty"`
	Timestamp       string          `json:"timestamp"`
	RetainedFiles   []string        `json:"retained_files"`
	SQLiteSummaries []sqliteSummary `json:"sqlite_summaries"`
	ExcludedCount   int             `json:"excluded_count"`
	SkippedCount    int             `json:"skipped_count"`
	TruncatedCount  int             `json:"truncated_count"`
}

func retainOnFailure(t testing.TB, label string, paths []string) {
	if !t.Failed() {
		return
	}
	root := strings.TrimSpace(os.Getenv("GUL_TEST_FAILURE_DIR"))
	if root == "" {
		root = defaultFailureRoot
	}
	dirName := sanitizeName(t.Name(), "test")
	if label = strings.TrimSpace(label); label != "" {
		safeLabel := sanitizeName(label, "")
		if safeLabel != "" && safeLabel != dirName {
			dirName = sanitizeName(dirName+"__"+safeLabel, dirName)
		}
	}
	dest := filepath.Join(root, defaultRunID(), dirName)
	if err := mkdirAllPrivate(dest); err != nil {
		t.Logf("FAILURE_ARTIFACTS=%s (write failed: %v)", dest, err)
		return
	}

	collector := &artifactCollector{
		dest:    dest,
		seen:    make(map[string]struct{}),
		summary: failureSummary{Test: t.Name(), Label: label, Timestamp: time.Now().UTC().Format(time.RFC3339Nano), RetainedFiles: []string{}, SQLiteSummaries: []sqliteSummary{}},
	}
	for _, p := range paths {
		if p != "" {
			collector.collectPath(p)
		}
	}
	sort.Strings(collector.summary.RetainedFiles)
	raw, _ := json.MarshalIndent(collector.summary, "", "  ")
	_ = writePrivateFile(filepath.Join(dest, "summary.json"), append(raw, '\n'))
	t.Logf("FAILURE_ARTIFACTS=%s", dest)
}

type artifactCollector struct {
	dest       string
	seen       map[string]struct{}
	totalBytes int64
	summary    failureSummary
}

func (c *artifactCollector) collectPath(root string) {
	info, err := os.Lstat(root)
	if err != nil || info.Mode()&os.ModeSymlink != 0 {
		return
	}
	if !info.IsDir() {
		c.collectFile(root, filepath.Base(root), info)
		return
	}
	if isExcludedDir(filepath.Base(root)) {
		c.summary.ExcludedCount++
		return
	}
	_ = filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			c.summary.SkippedCount++
			return nil
		}
		if entry.Type()&os.ModeSymlink != 0 {
			c.summary.ExcludedCount++
			return nil
		}
		name := entry.Name()
		if entry.IsDir() {
			if path != root && (isExcludedDir(name) || isBrowserProfileDir(path)) {
				c.summary.ExcludedCount++
				return filepath.SkipDir
			}
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			c.summary.SkippedCount++
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			rel = name
		}
		c.collectFile(path, rel, info)
		return nil
	})
}

func (c *artifactCollector) collectFile(src, rel string, info fs.FileInfo) {
	if !info.Mode().IsRegular() {
		c.summary.SkippedCount++
		return
	}
	base := filepath.Base(rel)
	if isExcludedSecretFile(base) || isSQLiteSidecar(base) {
		c.summary.ExcludedCount++
		return
	}
	if isSQLiteDB(base) {
		c.recordSQLiteSummary(src, rel, info.Size())
		return
	}
	if len(c.summary.RetainedFiles) >= maxArtifactFiles || c.totalBytes >= maxTotalBytes {
		c.summary.SkippedCount++
		return
	}
	data, truncated, err := readBounded(src, maxArtifactBytes)
	if err != nil {
		c.summary.SkippedCount++
		return
	}
	if isSQLiteMagic(data) {
		c.recordSQLiteSummary(src, rel, info.Size())
		return
	}
	if containsPrivateKey(data) {
		c.summary.ExcludedCount++
		return
	}
	if truncated {
		c.summary.TruncatedCount++
	}
	outRel := filepath.ToSlash(rel)
	if _, dup := c.seen[outRel]; dup {
		outRel = sanitizeName(filepath.Base(filepath.Dir(src)), "dir") + "/" + outRel
	}
	c.seen[outRel] = struct{}{}

	if shouldRedact(base, data) {
		data = redactSecrets(data)
	}
	target := filepath.Join(c.dest, filepath.FromSlash(outRel))
	if err := mkdirAllPrivate(filepath.Dir(target)); err != nil {
		c.summary.SkippedCount++
		return
	}
	if err := writePrivateFile(target, data); err != nil {
		c.summary.SkippedCount++
		return
	}
	c.totalBytes += int64(len(data))
	c.summary.RetainedFiles = append(c.summary.RetainedFiles, outRel)
}

func (c *artifactCollector) recordSQLiteSummary(src, rel string, size int64) {
	c.summary.ExcludedCount++
	summary := summarizeSQLite(src, rel, size)
	c.summary.SQLiteSummaries = append(c.summary.SQLiteSummaries, summary)
	outRel := filepath.ToSlash(rel) + ".summary.json"
	target := filepath.Join(c.dest, filepath.FromSlash(outRel))
	if err := mkdirAllPrivate(filepath.Dir(target)); err == nil {
		raw, _ := json.MarshalIndent(summary, "", "  ")
		if err := writePrivateFile(target, append(raw, '\n')); err == nil {
			c.summary.RetainedFiles = append(c.summary.RetainedFiles, outRel)
		}
	}
}

func isBrowserProfileDir(dir string) bool {
	info, err := os.Lstat(filepath.Join(dir, "Local State"))
	return err == nil && info.Mode().IsRegular()
}

func isExcludedDir(name string) bool {
	lower := strings.ToLower(name)
	switch lower {
	case "browser", "browser-blocked", "profile", "browser-profile", "chrome-profile", "chromium-profile",
		"user-data-dir", "default", "cache", "code cache", "gpucache",
		"indexeddb", "local storage", "session storage", "service worker":
		return true
	}
	return strings.Contains(lower, "carrier") || strings.Contains(lower, "profile")
}

func isLogFilename(lower string) bool {
	if strings.HasSuffix(lower, ".log") {
		return true
	}
	idx := strings.LastIndex(lower, ".log.")
	if idx < 0 {
		return false
	}
	suffix := lower[idx+len(".log."):]
	if suffix == "" {
		return false
	}
	for i := 0; i < len(suffix); i++ {
		if suffix[i] < '0' || suffix[i] > '9' {
			return false
		}
	}
	return true
}

func isExcludedSecretFile(name string) bool {
	lower := strings.ToLower(name)
	switch lower {
	case "localhost.pem", "cookies", "cookies-journal", "singletonlock", "core.json", "core.lock", "api-token":
		return true
	}
	if strings.HasPrefix(lower, ".gul-backup-") || strings.HasPrefix(lower, ".gul-state-") {
		return true
	}
	if strings.HasSuffix(lower, ".pem") || strings.HasSuffix(lower, ".key") || strings.HasSuffix(lower, ".p12") || strings.HasSuffix(lower, ".pfx") {
		return true
	}
	if strings.Contains(lower, "carrier") {
		return true
	}
	return strings.Contains(lower, "token") && !isLogFilename(lower)
}

func isSQLiteDB(name string) bool {
	lower := strings.ToLower(name)
	return strings.HasSuffix(lower, ".sqlite") || strings.HasSuffix(lower, ".sqlite3") || strings.HasSuffix(lower, ".db")
}

func isSQLiteSidecar(name string) bool {
	lower := strings.ToLower(name)
	for _, suffix := range []string{
		".sqlite-wal", ".sqlite-shm", ".sqlite-journal",
		".sqlite3-wal", ".sqlite3-shm", ".sqlite3-journal",
		".db-wal", ".db-shm", ".db-journal",
	} {
		if strings.HasSuffix(lower, suffix) {
			return true
		}
	}
	return false
}

var sqliteMagic = []byte("SQLite format 3\x00")

func isSQLiteMagic(data []byte) bool {
	return bytes.HasPrefix(data, sqliteMagic)
}

func containsPrivateKey(data []byte) bool {
	return bytes.Contains(data, []byte("PRIVATE KEY"))
}

func shouldRedact(name string, data []byte) bool {
	lower := strings.ToLower(name)
	for _, ext := range []string{".png", ".jpg", ".jpeg", ".gif", ".webp", ".pdf", ".zip", ".gz"} {
		if strings.HasSuffix(lower, ext) {
			return false
		}
	}
	return !bytes.ContainsRune(data, 0)
}

var (
	headerRedactRe    = regexp.MustCompile(`(?im)^(\s*(?:authorization|cookie|set-cookie|x-gul-csrf|x-gul-desktop|x-gul-setup|x-gul-native-host|x-gul-library-grant)\s*:\s*)(.+)$`)
	bearerRedactRe    = regexp.MustCompile(`(?i)\bbearer\s+[a-z0-9._~+/=-]+`)
	cookieRedactRe    = regexp.MustCompile(`(__Host-gul-session=)[^;\s"'&]+`)
	credArrayRedactRe = regexp.MustCompile(`(?i)(["']?(?:cookie|set-cookie|authorization|x-gul-csrf|x-gul-desktop|x-gul-setup|x-gul-native-host|x-gul-library-grant|csrfToken|csrf_token|desktopCredential|desktop_credential|setupCredential|setup_credential|capability)["']?\s*[:=]\s*\[)[^\]]*(\])`)
	tokenKVRe         = regexp.MustCompile(`(?i)(["']?(?:cookie|set-cookie|authorization|x-gul-csrf|x-gul-desktop|x-gul-setup|x-gul-native-host|x-gul-library-grant|csrfToken|csrf_token|desktopCredential|desktop_credential|setupCredential|setup_credential|capability)["']?\s*[:=]\s*["']?)([^"'\s,;\]\}]+)`)
)

func redactSecrets(in []byte) []byte {
	out := headerRedactRe.ReplaceAll(in, []byte("${1}[REDACTED]"))
	out = credArrayRedactRe.ReplaceAll(out, []byte(`${1}"[REDACTED]"${2}`))
	out = bearerRedactRe.ReplaceAll(out, []byte("Bearer [REDACTED]"))
	out = cookieRedactRe.ReplaceAll(out, []byte("${1}[REDACTED]"))
	out = tokenKVRe.ReplaceAll(out, []byte("${1}[REDACTED]"))
	return out
}

func readBounded(path string, limit int64) ([]byte, bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, false, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, false, err
	}
	if int64(len(data)) > limit {
		const marker = "\n...[truncated]...\n"
		data = append(data[:limit], marker...)
		return data, true, nil
	}
	return data, false, nil
}

func mkdirAllPrivate(dir string) error {
	clean := filepath.Clean(dir)
	if err := os.MkdirAll(clean, 0o700); err != nil {
		return err
	}
	return os.Chmod(clean, 0o700)
}

func writePrivateFile(path string, data []byte) error {
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return err
	}
	return os.Chmod(path, 0o600)
}

var validSQLiteIdent = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*$`)

func summarizeSQLite(path, rel string, size int64) sqliteSummary {
	summary := sqliteSummary{
		File:       filepath.ToSlash(rel),
		SizeBytes:  size,
		Inspection: "unavailable",
	}
	if walInfo, err := os.Lstat(path + "-wal"); err == nil && walInfo.Mode().IsRegular() && walInfo.Size() > 0 {
		summary.WALPresent = true
		summary.StaleRisk = "non-empty WAL ignored by immutable=1"
	}
	sqliteBin, err := exec.LookPath("sqlite3")
	if err != nil {
		return summary
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	// Read-only immutable query avoids creating WAL/SHM sidecars or mutating the DB.
	query := func(sql string) ([]byte, error) {
		cmd := exec.CommandContext(ctx, sqliteBin, "-readonly", "-json", "file:"+path+"?mode=ro&immutable=1", sql)
		var out bytes.Buffer
		cmd.Stdout = &out
		if err := cmd.Run(); err != nil {
			return nil, err
		}
		return bytes.TrimSpace(out.Bytes()), nil
	}

	if raw, err := query("PRAGMA user_version;"); err == nil && len(raw) > 0 {
		var rows []struct {
			UserVersion int64 `json:"user_version"`
		}
		if json.Unmarshal(raw, &rows) == nil && len(rows) == 1 {
			v := rows[0].UserVersion
			summary.UserVersion = &v
			summary.Inspection = "ok"
		}
	}
	if summary.Inspection != "ok" {
		return summary
	}

	if raw, err := query("SELECT version FROM schema_migrations ORDER BY version;"); err == nil && len(raw) > 0 {
		var rows []struct {
			Version int64 `json:"version"`
		}
		if json.Unmarshal(raw, &rows) == nil {
			summary.Migrations = make([]int64, 0, len(rows))
			for _, r := range rows {
				summary.Migrations = append(summary.Migrations, r.Version)
			}
		}
	}

	rawTables, err := query("SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%' ORDER BY name;")
	if err == nil && len(rawTables) > 0 {
		var tables []struct {
			Name string `json:"name"`
		}
		if json.Unmarshal(rawTables, &tables) == nil && len(tables) > 0 {
			counts := make(map[string]int64, len(tables))
			for _, tbl := range tables {
				if !validSQLiteIdent.MatchString(tbl.Name) {
					continue
				}
				rawCount, err := query(`SELECT COUNT(*) AS count FROM "` + tbl.Name + `";`)
				if err != nil || len(rawCount) == 0 {
					continue
				}
				var cRows []struct {
					Count int64 `json:"count"`
				}
				if json.Unmarshal(rawCount, &cRows) == nil && len(cRows) == 1 {
					counts[tbl.Name] = cRows[0].Count
				}
			}
			summary.TableRowCounts = counts
		}
	}
	return summary
}

// IsExcludedForTest reports whether a relative path is excluded from retention.
func IsExcludedForTest(rel string) bool {
	parts := strings.Split(filepath.ToSlash(rel), "/")
	for i, part := range parts {
		if i < len(parts)-1 && isExcludedDir(part) {
			return true
		}
		if i == len(parts)-1 && (isExcludedSecretFile(part) || isSQLiteSidecar(part)) {
			return true
		}
	}
	return false
}
