package logging

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/testutil"
)

func logDirectory(t *testing.T) string {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(base, "logs")
}

func readLogs(t *testing.T, directory string) string {
	t.Helper()
	var result strings.Builder
	paths, err := filepath.Glob(filepath.Join(directory, "gul.log*"))
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		result.Write(data)
	}
	return result.String()
}

func TestStructuredRecordsKeepSafeReferencesAcrossLifecycleAndStderr(t *testing.T) {
	const secret = "private-capability-and-reasoning-canary"
	digest := sha256.Sum256([]byte(secret))
	canaries := []string{secret, hex.EncodeToString(digest[:]), base64.StdEncoding.EncodeToString([]byte(secret)), "/private/controller-carrier"}
	var previousCorrelation string
	for range 2 {
		directory := logDirectory(t)
		log, err := Open(directory)
		if err != nil {
			t.Fatal(err)
		}
		if err := log.Record(HostStarted); err != nil {
			t.Fatal(err)
		}
		writer := log.Stderr()
		for _, value := range canaries {
			if _, err := writer.Write([]byte(value + "\n")); err != nil {
				t.Fatal(err)
			}
		}
		if err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		if err := log.Record(Event(secret)); err == nil || strings.Contains(err.Error(), secret) {
			t.Fatal("untrusted event was accepted or rendered")
		}
		if err := log.Record(HostStopped); err != nil {
			t.Fatal(err)
		}
		if err := log.Close(); err != nil {
			t.Fatal(err)
		}
		text := readLogs(t, directory)
		for _, canary := range canaries {
			if strings.Contains(text, canary) {
				t.Fatal("private or derived content reached structured metadata")
			}
		}
		lines := strings.Split(strings.TrimSpace(text), "\n")
		if len(lines) != len(canaries)+2 {
			t.Fatal("lifecycle or stderr event lost")
		}
		var correlation string
		for i, line := range lines {
			var record map[string]string
			if err := json.Unmarshal([]byte(line), &record); err != nil {
				t.Fatal("diagnostic event is not structured JSON", err)
			}
			if len(record) != 6 || record["gul"] != "gul" || record["provider"] != "dolgorae" || record["runtime_reference"] != "gul-process:"+strconv.Itoa(os.Getpid()) {
				t.Fatal("missing or untrusted diagnostic references")
			}
			if _, err := time.Parse(time.RFC3339Nano, record["timestamp"]); err != nil {
				t.Fatal("invalid diagnostic timestamp", err)
			}
			id, err := hex.DecodeString(record["correlation_id"])
			if err != nil || len(id) != 16 {
				t.Fatal("invalid diagnostic correlation")
			}
			if i == 0 {
				correlation = record["correlation_id"]
			} else if record["correlation_id"] != correlation {
				t.Fatal("one log owner lost its correlation")
			}
			expected := ProviderStderr
			if i == 0 {
				expected = HostStarted
			} else if i == len(lines)-1 {
				expected = HostStopped
			}
			if record["event"] != string(expected) {
				t.Fatal("structured event changed or included provider text")
			}
		}
		if correlation == previousCorrelation {
			t.Fatal("independent log owners reused a correlation")
		}
		previousCorrelation = correlation
	}
}

func TestStderrRedactsAllPayloadAndFlushesPartialLines(t *testing.T) {
	directory := logDirectory(t)
	log, err := Open(directory)
	if err != nil {
		t.Fatal(err)
	}
	writer := log.Stderr()
	for _, chunk := range []string{"token=canary-token\n/home/carriers/", "private.json /home/socket\n", "prompt canary-prompt\nanswer canary-answer"} {
		if n, err := writer.Write([]byte(chunk)); err != nil || n != len(chunk) {
			t.Fatal(n, err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := log.Close(); err != nil {
		t.Fatal(err)
	}
	text := readLogs(t, directory)
	if strings.Count(text, string(ProviderStderr)) != 4 {
		t.Fatal("line boundaries or final partial lost")
	}
	for _, secret := range []string{"canary", "/home", "private.json", "prompt", "answer", "token="} {
		if strings.Contains(text, secret) {
			t.Fatal("provider payload leaked")
		}
	}
}

func TestStderrChild(t *testing.T) {
	if os.Getenv("GUL_LOGGING_CHILD") != "1" {
		return
	}
	fmt.Fprint(os.Stderr, "capability=child-secret /private/socket\nprompt child-prompt")
}

func TestProcessStderrCaptureIsRedacted(t *testing.T) {
	directory := logDirectory(t)
	log, err := Open(directory)
	if err != nil {
		t.Fatal(err)
	}
	writer := log.Stderr()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(executable, "-test.run=^TestStderrChild$")
	cmd.Env = append(os.Environ(), "GUL_LOGGING_CHILD=1")
	cmd.Stderr, cmd.Stdout = writer, io.Discard
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := log.Close(); err != nil {
		t.Fatal(err)
	}
	text := readLogs(t, directory)
	if strings.Count(text, string(ProviderStderr)) != 2 || strings.Contains(text, "child-") || strings.Contains(text, "/private") {
		t.Fatal("child stderr was lost or exposed")
	}
}

func TestDeployUnit_RotationStaysBoundedWithConcurrentWriters(t *testing.T) {
	testutil.RequireDeploy(t)
	directory := logDirectory(t)
	log, err := Open(directory)
	if err != nil {
		t.Fatal(err)
	}
	log.limit = 256
	var workers sync.WaitGroup
	for range 4 {
		workers.Go(func() {
			writer := log.Stderr()
			defer writer.Close()
			if _, err := writer.Write(bytes.Repeat([]byte("secret\n"), 100)); err != nil {
				t.Error(err)
			}
		})
	}
	workers.Wait()
	if err := log.Close(); err != nil {
		t.Fatal(err)
	}
	paths, err := filepath.Glob(filepath.Join(directory, "gul.log*"))
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) != fileCount {
		t.Fatal("rotation did not retain five files")
	}
	for _, path := range paths {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Size() > log.limit || info.Mode().Perm() != 0600 {
			t.Fatal("unbounded or exposed rotated log")
		}
	}
	if strings.Contains(readLogs(t, directory), "secret") {
		t.Fatal("rotation exposed payload")
	}
}

func TestHugeUnterminatedLineRetainsNoPayload(t *testing.T) {
	directory := logDirectory(t)
	log, err := Open(directory)
	if err != nil {
		t.Fatal(err)
	}
	writer := log.Stderr()
	payload := bytes.Repeat([]byte("secret"), 2*1024*1024)
	if n, err := writer.Write(payload); err != nil || n != len(payload) {
		t.Fatal(n, err)
	}
	if text := readLogs(t, directory); text != "" {
		t.Fatal("partial text written")
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := log.Close(); err != nil {
		t.Fatal(err)
	}
	if text := readLogs(t, directory); strings.Contains(text, "secret") || strings.Count(text, string(ProviderStderr)) != 1 {
		t.Fatal("huge partial payload exposed")
	}
}

func TestUnsafeLogsAndOwnershipContentionAreRefused(t *testing.T) {
	for _, kind := range []string{"symlink", "hardlink", "permissions", "rotated", "lock"} {
		t.Run(kind, func(t *testing.T) {
			directory := logDirectory(t)
			if err := os.Mkdir(directory, 0700); err != nil {
				t.Fatal(err)
			}
			outside := filepath.Join(filepath.Dir(directory), "neighbor")
			if err := os.WriteFile(outside, []byte("untouched"), 0600); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(directory, "gul.log")
			switch kind {
			case "symlink":
				if err := os.Symlink(outside, path); err != nil {
					t.Fatal(err)
				}
			case "hardlink":
				if err := os.Link(outside, path); err != nil {
					t.Fatal(err)
				}
			case "permissions":
				if err := os.WriteFile(path, nil, 0644); err != nil {
					t.Fatal(err)
				}
				if err := os.Chmod(path, 0644); err != nil {
					t.Fatal(err)
				}
			case "rotated":
				if err := os.Symlink(outside, path+".4"); err != nil {
					t.Fatal(err)
				}
			case "lock":
				if err := os.Symlink(outside, filepath.Join(directory, ".gul-log.lock")); err != nil {
					t.Fatal(err)
				}
			}
			if log, err := Open(directory); !errors.Is(err, ErrUnsafe) {
				if log != nil {
					log.Close()
				}
				t.Fatal("unsafe file admitted", err)
			}
			data, err := os.ReadFile(outside)
			if err != nil || string(data) != "untouched" {
				t.Fatal("neighbor changed")
			}
		})
	}
	directory := logDirectory(t)
	first, err := Open(directory)
	if err != nil {
		t.Fatal(err)
	}
	if second, err := Open(directory); !errors.Is(err, ErrBusy) {
		if second != nil {
			second.Close()
		}
		t.Fatal("two log owners admitted", err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	second, err := Open(directory)
	if err != nil {
		t.Fatal("log lock retained", err)
	}
	second.Close()
}

func TestUnknownEventsCannotWriteArbitraryText(t *testing.T) {
	directory := logDirectory(t)
	log, err := Open(directory)
	if err != nil {
		t.Fatal(err)
	}
	if err := log.Record(Event("secret /private/carrier")); err == nil {
		t.Fatal("free text accepted")
	}
	if err := log.Record(HostStarted); err != nil {
		t.Fatal(err)
	}
	if err := log.Close(); err != nil {
		t.Fatal(err)
	}
	if text := readLogs(t, directory); strings.Contains(text, "secret") || !strings.Contains(text, string(HostStarted)) {
		t.Fatal("event validation failed")
	}
}

func TestOversizedExistingLogIsPreserved(t *testing.T) {
	directory := logDirectory(t)
	if err := os.Mkdir(directory, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(directory, "gul.log")
	before := bytes.Repeat([]byte("x"), maxBytes+1)
	if err := os.WriteFile(path, before, 0600); err != nil {
		t.Fatal(err)
	}
	if log, err := Open(directory); !errors.Is(err, ErrTooLarge) {
		if log != nil {
			log.Close()
		}
		t.Fatal("oversized log admitted", err)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("oversized source log changed")
	}
}

func TestUnsafeDirectoryAndParentSymlinkAreRefused(t *testing.T) {
	directory := logDirectory(t)
	if err := os.Mkdir(directory, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(directory, 0755); err != nil {
		t.Fatal(err)
	}
	if log, err := Open(directory); !errors.Is(err, ErrUnsafe) {
		if log != nil {
			log.Close()
		}
		t.Fatal("unprotected directory admitted", err)
	}
	alias := filepath.Join(filepath.Dir(directory), "alias")
	if err := os.Symlink(directory, alias); err != nil {
		t.Fatal(err)
	}
	if log, err := Open(filepath.Join(alias, "new")); !errors.Is(err, ErrUnsafe) {
		if log != nil {
			log.Close()
		}
		t.Fatal("symlink ancestor admitted", err)
	}
	if _, err := os.Stat(filepath.Join(directory, "new")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("symlink target changed")
	}
}

func TestRotationFailureStopsWritesAndReleasesOwner(t *testing.T) {
	directory := logDirectory(t)
	log, err := Open(directory)
	if err != nil {
		t.Fatal(err)
	}
	log.limit = 128
	path := filepath.Join(directory, "gul.log.4")
	if err := os.WriteFile(path, []byte("preserve"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	for range 4 {
		err = log.Record(HostStarted)
		if err != nil {
			break
		}
	}
	if !errors.Is(err, ErrUnsafe) || !errors.Is(log.Close(), ErrUnsafe) {
		t.Fatal("unsafe rotation did not fail closed", err)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "preserve" {
		t.Fatal("unsafe archive replaced")
	}
	if err := os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
	next, err := Open(directory)
	if err != nil {
		t.Fatal("failed logger retained lock", err)
	}
	next.Close()
}

func TestRecordHTTPRejectedScrubsSensitiveInputs(t *testing.T) {
	directory := logDirectory(t)
	log, err := Open(directory)
	if err != nil {
		t.Fatal(err)
	}
	if err := log.RecordHTTPRejected(HTTPRejectedMetadata{
		Status:       403,
		Code:         "secret token with spaces",
		Reason:       "BAD/REASON?secret=1",
		RequestID:    "not a safe id",
		RoutePattern: "/../../etc/passwd?token=abc",
		IngressClass: "evil.tailnet.ts.net:8443",
	}); err != nil {
		t.Fatal(err)
	}
	if err := log.RecordHTTPRejected(HTTPRejectedMetadata{
		Status:       401,
		Code:         "session_required",
		Reason:       "session_missing",
		RequestID:    "11111111-2222-3333-4444-555555555555",
		RoutePattern: "/gul.v2.SettingsService/Get",
		IngressClass: "remote",
	}); err != nil {
		t.Fatal(err)
	}
	if err := log.Close(); err != nil {
		t.Fatal(err)
	}
	text := readLogs(t, directory)
	for _, forbidden := range []string{"secret token", "BAD/REASON", "etc/passwd", "token=abc", "evil.tailnet"} {
		if strings.Contains(text, forbidden) {
			t.Fatalf("http.rejected leaked %q in %s", forbidden, text)
		}
	}
	if !strings.Contains(text, `"event":"http.rejected"`) ||
		!strings.Contains(text, `"code":"unknown"`) ||
		!strings.Contains(text, `"reason":"unspecified"`) ||
		!strings.Contains(text, `"request_id":"invalid"`) ||
		!strings.Contains(text, `"route_pattern":"/unmatched"`) ||
		!strings.Contains(text, `"ingress_class":"unknown"`) {
		t.Fatalf("http.rejected fallback scrubbing missing: %s", text)
	}
	if !strings.Contains(text, `"request_id":"11111111-2222-3333-4444-555555555555"`) ||
		!strings.Contains(text, `"route_pattern":"/gul.v2.SettingsService/Get"`) ||
		!strings.Contains(text, `"ingress_class":"remote"`) {
		t.Fatalf("valid http.rejected fields missing: %s", text)
	}
}
