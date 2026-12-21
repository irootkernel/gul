package host

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	"github.com/rootkernel/gul/internal/domain"
)

const (
	sorageRealBinEnv           = "GUL_E29_SORAGE_BIN"
	sorageV016RealBinEnv       = "GUL_E29_SORAGE_V016_BIN"
	sorageEPIC026BinarySH      = "1ee60019e3ecc781985eec30134c861ffb74d916eeed920fba0f1888dc86c2e1"
	sorageEPIC026OpenAPIDigest = "sha256:3e2aa9ae68f786d6859cb24ce8ea0a64914e5029e5bb82b0696ce6f8f7ff5c3e"
	sorageV016BinarySHA        = "31e2a3ec197b03ce4c3f99779cd271c7482d78e1e0da3169d3ffc074b595b228"
)

func sha256File(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func freeLoopbackPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

func runIsolatedSorage(t *testing.T, bin, cwd string, env []string, args ...string) []byte {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = cwd
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("sorage %v failed: %v\noutput:\n%s", args, err, out)
	}
	return out
}

func prepareIsolatedSorageBinary(t *testing.T, envName, wantSHA, prefix string) (workRoot, binCopy, sorageHome, homeDir, tmpDir string, sorageEnv []string, stopDaemon func()) {
	t.Helper()
	srcBin := os.Getenv(envName)
	if srcBin == "" {
		t.Skipf("set %s to run isolated real sorage binary tests", envName)
	}
	if !filepath.IsAbs(srcBin) {
		t.Fatalf("%s must be an absolute path, got %q", envName, srcBin)
	}
	info, err := os.Stat(srcBin)
	if err != nil || !info.Mode().IsRegular() {
		t.Fatalf("%s stat failed or not regular file: %v", srcBin, err)
	}
	gotHash, err := sha256File(srcBin)
	if err != nil {
		t.Fatalf("hash %s: %v", srcBin, err)
	}
	if gotHash != wantSHA {
		t.Fatalf("%s SHA-256=%s want=%s", srcBin, gotHash, wantSHA)
	}

	// Short /private/tmp path keeps <SORAGE_HOME>/run/daemon.sock well under 103 bytes.
	workRoot, err = os.MkdirTemp("/private/tmp", prefix)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(workRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	workRoot, err = filepath.EvalSymlinks(workRoot)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(workRoot) })

	binCopy = filepath.Join(workRoot, "sorage")
	rawBin, err := os.ReadFile(srcBin)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(binCopy, rawBin, 0o700); err != nil {
		t.Fatal(err)
	}
	rehash, err := sha256File(binCopy)
	if err != nil || rehash != wantSHA {
		t.Fatalf("copied binary SHA-256=%s err=%v want=%s", rehash, err, wantSHA)
	}

	homeDir = filepath.Join(workRoot, "h")
	sorageHome = filepath.Join(workRoot, "s")
	tmpDir = filepath.Join(workRoot, "t")
	for _, dir := range []string{homeDir, tmpDir} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if sock, err := serviceclient.SorageSocketPath(sorageHome); err != nil {
		// sorageHome may not exist yet before init; check length directly.
		if len(filepath.Join(sorageHome, "run", "daemon.sock")) > 103 {
			t.Fatalf("sorage socket path too long (%d): %v", len(filepath.Join(sorageHome, "run", "daemon.sock")), err)
		}
	} else if len(sock) > 103 {
		t.Fatalf("sorage socket path too long: %s", sock)
	}

	sorageEnv = []string{
		"PATH=/usr/bin:/bin",
		"HOME=" + homeDir,
		"TMPDIR=" + tmpDir,
		"SORAGE_HOME=" + sorageHome,
		"SORAGE_WEB_SUPPRESS_OPEN=1",
	}

	var daemonStopped atomic.Bool
	stopOnce := func() {
		if daemonStopped.Swap(true) {
			return
		}
		var pid int
		if raw, err := os.ReadFile(serviceclient.SorageDaemonRecordPath(sorageHome)); err == nil {
			var rec serviceclient.SorageDaemonRecord
			if json.Unmarshal(raw, &rec) == nil {
				pid = rec.PID
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, binCopy, "daemon", "stop", "--json")
		cmd.Dir = workRoot
		cmd.Env = sorageEnv
		stopOut, stopErr := cmd.CombinedOutput()
		if pid <= 1 {
			lower := strings.ToLower(string(stopOut))
			if stopErr != nil && !strings.Contains(lower, "not running") && !strings.Contains(lower, "daemon_unavailable") && !strings.Contains(lower, "no live daemon") {
				t.Errorf("sorage daemon stop failed (no pid): %v\noutput:\n%s", stopErr, stopOut)
			}
			return
		}
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			if err := syscall.Kill(pid, 0); err != nil {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		psOut, psErr := exec.Command("ps", "-p", strconv.Itoa(pid), "-o", "command=").Output()
		cmdline := strings.TrimSpace(string(psOut))
		if psErr == nil && strings.Contains(cmdline, binCopy) {
			_ = syscall.Kill(pid, syscall.SIGKILL)
			killDeadline := time.Now().Add(2 * time.Second)
			for time.Now().Before(killDeadline) {
				if err := syscall.Kill(pid, 0); err != nil {
					break
				}
				time.Sleep(50 * time.Millisecond)
			}
			t.Errorf("owned sorage daemon pid %d (%q) required fallback SIGKILL (stopErr=%v out=%s)", pid, cmdline, stopErr, stopOut)
			return
		}
		if err := syscall.Kill(pid, 0); err == nil {
			t.Errorf("sorage daemon pid %d remained alive after stop with unexpected command %q (psErr=%v)", pid, cmdline, psErr)
		}
	}
	stopDaemon = func() {
		daemonStopped.Store(false)
		stopOnce()
	}
	t.Cleanup(stopDaemon)
	return workRoot, binCopy, sorageHome, homeDir, tmpDir, sorageEnv, stopDaemon
}

// TestSorageEPIC026PreEPIC028PinMismatchFailClosed verifies that after Gul E31-T1
// re-pins SorageContractPin to Sorage EPIC-028 (SVC-007), a live Gate K6
// sorage-epic026 daemon advertising the superseded OpenAPI digest (3e2aa9ae...)
// fails closed as ToolIncompatible / HTTP 409 with zero fallback.
func TestSorageEPIC026PreEPIC028PinMismatchFailClosed(t *testing.T) {
	workRoot, binCopy, sorageHome, _, _, sorageEnv, _ := prepareIsolatedSorageBinary(
		t, sorageRealBinEnv, sorageEPIC026BinarySH, "e29-*",
	)
	port := freeLoopbackPort(t)
	runIsolatedSorage(t, binCopy, workRoot, sorageEnv, "init", "--non-interactive", "--port", strconv.Itoa(port), "--json")
	runIsolatedSorage(t, binCopy, workRoot, sorageEnv, "daemon", "start", "--json")

	sockPath, err := serviceclient.SorageSocketPath(sorageHome)
	if err != nil {
		t.Fatalf("SorageSocketPath(%q): %v", sorageHome, err)
	}
	udsClient := &http.Client{
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(ctx, "unix", sockPath)
			},
		},
	}
	descResp, err := udsClient.Get("http://localhost/aquarium/v1/describe")
	if err != nil {
		t.Fatalf("GET /aquarium/v1/describe over isolated UDS: %v", err)
	}
	descBody, _ := io.ReadAll(descResp.Body)
	_ = descResp.Body.Close()
	if descResp.StatusCode != http.StatusOK {
		t.Fatalf("describe status=%d body=%s", descResp.StatusCode, descBody)
	}
	if !strings.Contains(string(descBody), sorageEPIC026OpenAPIDigest) {
		t.Fatalf("expected pre-EPIC-028 digest %s in describe, got %s", sorageEPIC026OpenAPIDigest, descBody)
	}
	if sorageEPIC026OpenAPIDigest == contracts.SorageContractPin {
		t.Fatalf("expected SorageContractPin to be re-pinned past EPIC-026")
	}

	// Register against Gul with the E31-T1 SorageContractPin: MUST fail closed
	// as ToolIncompatible and HTTP 409 on Invoke with zero fallback.
	f := platformConfigured(t, config(t), platformSockets(t), "", func(c *Config) {
		c.CockpitServices = nil
	})
	f.desktop.save(t, sorageRegistrationPB(sorageHome))
	platformRow(t, f.desktop.list(t, string(domain.ToolSorage), ""), domain.ToolSorage, domain.ToolIncompatible)
	f.remote.invokeNoPace(t, router.Request{Tool: domain.ToolSorage, Operation: "project.list"}, http.StatusConflict)
	f.desktop.invokeNoPace(t, router.Request{Tool: domain.ToolSorage, Operation: "runtime.identity"}, http.StatusConflict)
	f.remote.invokeNoPace(t, router.Request{Tool: domain.ToolSorage, Operation: "handoff.list"}, http.StatusConflict)
}

func TestSorageV016RealFailClosed(t *testing.T) {
	workRoot, binCopy, sorageHome, _, _, sorageEnv, _ := prepareIsolatedSorageBinary(
		t, sorageV016RealBinEnv, sorageV016BinarySHA, "e29v16-*",
	)
	port := freeLoopbackPort(t)
	runIsolatedSorage(t, binCopy, workRoot, sorageEnv, "init", "--non-interactive", "--port", strconv.Itoa(port), "--json")
	runIsolatedSorage(t, binCopy, workRoot, sorageEnv, "daemon", "start", "--json")

	// Confirm pre-EPIC-026 sorage v0.1.6 wrote daemon.json without socketPath and has no daemon.sock.
	rawRec, err := os.ReadFile(serviceclient.SorageDaemonRecordPath(sorageHome))
	if err != nil {
		t.Fatalf("read v0.1.6 daemon.json: %v", err)
	}
	var rec serviceclient.SorageDaemonRecord
	if err := json.Unmarshal(rawRec, &rec); err != nil || rec.SocketPath != "" {
		t.Fatalf("expected v0.1.6 daemon.json without socketPath, got %s (err=%v)", rawRec, err)
	}
	if _, err := os.Stat(filepath.Join(sorageHome, "run", "daemon.sock")); !os.IsNotExist(err) {
		t.Fatalf("expected no daemon.sock for v0.1.6, stat err=%v", err)
	}

	// Boot Gul Host registered against the running v0.1.6 Sorage root:
	// MUST fail closed (unavailable, Invoke 502) with zero loopback or CLI fallback!
	f := platformConfigured(t, config(t), platformSockets(t), "", func(c *Config) {
		c.CockpitServices = nil
	})
	f.desktop.save(t, sorageRegistrationPB(sorageHome))
	platformRow(t, f.desktop.list(t, string(domain.ToolSorage), ""), domain.ToolSorage, domain.ToolUnavailable)
	f.remote.invokeNoPace(t, router.Request{Tool: domain.ToolSorage, Operation: "project.list"}, http.StatusBadGateway)
	f.desktop.invokeNoPace(t, router.Request{Tool: domain.ToolSorage, Operation: "runtime.identity"}, http.StatusBadGateway)
}
