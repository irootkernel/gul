package gateway

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestMain(m *testing.M) {
	if os.Getenv("GUL_OWNER_FIXTURE") == "1" {
		signals := make(chan os.Signal, 1)
		signal.Notify(signals, syscall.SIGTERM)
		if err := os.WriteFile(os.Args[3]+".ready", []byte("ready"), 0600); err != nil {
			os.Exit(1)
		}
		for range signals {
			if os.Getenv("GUL_OWNER_STUBBORN") != "1" {
				os.Exit(0)
			}
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}
func ownedFixtureChild(t *testing.T, parent string, stubborn bool, stable ...bool) (*exec.Cmd, processIdentity, string) {
	t.Helper()
	source, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(data)
	executable := filepath.Join(parent, "dolgorae")
	if len(stable) != 0 && stable[0] {
		executable = runtimeImagePath(filepath.Dir(parent), hex.EncodeToString(digest[:]))
		if err := os.Mkdir(filepath.Dir(executable), 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(executable, data, 0700); err != nil {
		t.Fatal(err)
	}
	socket := filepath.Join(parent, "rpc.sock")
	cmd := exec.Command(executable, "serve", "--socket", socket)
	cmd.Env = []string{"GUL_OWNER_FIXTURE=1", "PATH=/usr/bin:/bin", "HOME=" + parent, "TMPDIR=" + parent}
	if stubborn {
		cmd.Env = append(cmd.Env, "GUL_OWNER_STUBBORN=1")
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	deadline := time.Now().Add(3 * time.Second)
	for {
		if _, err := os.Stat(socket + ".ready"); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("fixture not ready")
		}
		time.Sleep(time.Millisecond)
	}
	id, err := identity(cmd.Process.Pid)
	if err != nil {
		t.Fatal(err)
	}
	return cmd, id, hex.EncodeToString(digest[:])
}
func ownerFixtureRoot(t *testing.T) (string, string) {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	parent := filepath.Join(root, "g-fixture")
	if err := os.Mkdir(parent, 0700); err != nil {
		t.Fatal(err)
	}
	return root, parent
}
func saveFixtureOwner(t *testing.T, parent string, owner gatewayOwner) {
	t.Helper()
	data, err := json.Marshal(owner)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(parent, "owner.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
}
func TestVerifiedOrphanSettlementAndUnknownOwnership(t *testing.T) {
	for _, stubborn := range []bool{false, true} {
		t.Run(map[bool]string{false: "graceful", true: "kill-after-grace"}[stubborn], func(t *testing.T) {
			root, parent := ownerFixtureRoot(t)
			child, id, digest := ownedFixtureChild(t, parent, stubborn)
			host, err := identity(os.Getpid())
			if err != nil {
				t.Fatal(err)
			}
			// A mismatching host generation represents a former host, never the current
			// process. The verified child still requires exact generation/image/argv.
			host.Seconds--
			owner := gatewayOwner{Version: 1, Host: host, Child: id, SHA256: digest}
			saveFixtureOwner(t, parent, owner)
			otherParent := filepath.Join(root, "unrelated")
			if err := os.Mkdir(otherParent, 0700); err != nil {
				t.Fatal(err)
			}
			other, _, _ := ownedFixtureChild(t, otherParent, false)
			socket := filepath.Join(parent, "rpc.sock")
			if err := os.WriteFile(socket, []byte("retain provider node"), 0600); err != nil {
				t.Fatal(err)
			}
			started := time.Now()
			if err := settleOwnedRoot(t.Context(), root, digest); !errors.Is(err, errStaleSocket) {
				t.Fatal("settled orphan retained a provider socket", err)
			}
			for _, path := range []string{"owner.json", "dolgorae"} {
				if _, err := os.Lstat(filepath.Join(parent, path)); err != nil {
					t.Fatal("unsafe orphan cleanup removed ownership evidence", path, err)
				}
			}
			if stubborn && time.Since(started) < 700*time.Millisecond {
				t.Fatal("kill skipped grace")
			}
			if _, err := identity(child.Process.Pid); !errors.Is(err, unix.ESRCH) {
				t.Fatal("verified orphan remains live", err)
			}
			if err := other.Process.Signal(syscall.Signal(0)); err != nil {
				t.Fatal("unrelated child signaled", err)
			}
			data, err := os.ReadFile(socket)
			if err != nil || string(data) != "retain provider node" {
				t.Fatal("provider node changed", err)
			}
		})
	}
	t.Run("live-host", func(t *testing.T) {
		root, parent := ownerFixtureRoot(t)
		child, id, digest := ownedFixtureChild(t, parent, false)
		host, err := identity(os.Getpid())
		if err != nil {
			t.Fatal(err)
		}
		saveFixtureOwner(t, parent, gatewayOwner{Version: 1, Host: host, Child: id, SHA256: digest})
		if err := settleOwnedRoot(t.Context(), root, digest); !errors.Is(err, ErrAlreadyRunning) {
			t.Fatal("live owner displaced", err)
		}
		if err := child.Process.Signal(syscall.Signal(0)); err != nil {
			t.Fatal("active owner child signaled", err)
		}
	})
	t.Run("wrong-generation", func(t *testing.T) {
		root, parent := ownerFixtureRoot(t)
		child, id, digest := ownedFixtureChild(t, parent, false)
		host, err := identity(os.Getpid())
		if err != nil {
			t.Fatal(err)
		}
		host.Seconds--
		id.Seconds--
		saveFixtureOwner(t, parent, gatewayOwner{Version: 1, Host: host, Child: id, SHA256: digest})
		if err := settleOwnedRoot(t.Context(), root, digest); !errors.Is(err, ErrSocket) {
			t.Fatal("PID alone granted ownership", err)
		}
		if err := child.Process.Signal(syscall.Signal(0)); err != nil {
			t.Fatal("unverified child signaled", err)
		}
	})
}
func TestOwnerRecordAndImageRefuseUnsafePaths(t *testing.T) {
	root, parent := ownerFixtureRoot(t)
	child, id, digest := ownedFixtureChild(t, parent, false)
	host, err := identity(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	host.Seconds--
	owner := gatewayOwner{Version: 1, Host: host, Child: id, SHA256: digest}
	saveFixtureOwner(t, parent, owner)
	if !matchesExecutable(parent, child.Process.Pid, digest) {
		t.Fatal("fixture native image/argv rejected")
	}
	if err := os.Chmod(filepath.Join(parent, "owner.json"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := settleOwnedRoot(t.Context(), root, digest); !errors.Is(err, ErrSocket) {
		t.Fatal("permissive record admitted", err)
	}
	if err := child.Process.Signal(syscall.Signal(0)); err != nil {
		t.Fatal("unsafe record signaled child", err)
	}
	if err := os.Chmod(filepath.Join(parent, "owner.json"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(parent, "dolgorae"), []byte("changed image"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := settleOwnedRoot(t.Context(), root, digest); !errors.Is(err, ErrSocket) {
		t.Fatal("changed image admitted", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := settleOrphan(ctx, parent, owner); err == nil {
		t.Fatal("unsafe orphan accepted")
	}
	if err := child.Process.Signal(syscall.Signal(0)); err != nil {
		t.Fatal("changed image signaled child", err)
	}
}

func TestOwnerWriterIsPrivateExclusiveAndGenerationBound(t *testing.T) {
	_, parent := ownerFixtureRoot(t)
	child, id, _ := ownedFixtureChild(t, parent, false)
	if err := writeOwner(parent, child.Process.Pid); err != nil {
		t.Fatal(err)
	}
	record := filepath.Join(parent, "owner.json")
	data, err := os.ReadFile(record)
	if err != nil {
		t.Fatal(err)
	}
	var owner gatewayOwner
	if err := json.Unmarshal(data, &owner); err != nil || owner.Child != id || owner.Host.PID != os.Getpid() {
		t.Fatal("wrong process generation", owner, err)
	}
	info, err := os.Stat(record)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("owner record mode", err)
	}
	if err := writeOwner(parent, child.Process.Pid); err == nil {
		t.Fatal("owner record overwritten")
	}
	current, err := os.ReadFile(record)
	if err != nil || string(current) != string(data) {
		t.Fatal("existing record changed", err)
	}
}
func TestUnknownSocketAndLinkedOwnerArePreserved(t *testing.T) {
	root, parent := ownerFixtureRoot(t)
	socket := filepath.Join(parent, "rpc.sock")
	if err := os.WriteFile(socket, []byte("unknown"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := settleOwnedRoot(t.Context(), root, "unused"); !errors.Is(err, ErrSocket) {
		t.Fatal("unverified leftover socket ignored", err)
	}
	data, err := os.ReadFile(socket)
	if err != nil || string(data) != "unknown" {
		t.Fatal("unknown socket changed", err)
	}
	ownerPath := filepath.Join(parent, "owner.json")
	target := filepath.Join(root, "private-record")
	if err := os.WriteFile(target, []byte("preserve"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, ownerPath); err != nil {
		t.Fatal(err)
	}
	if _, err := readOwner(parent, "unused"); !errors.Is(err, ErrSocket) && !errors.Is(err, unix.ELOOP) {
		t.Fatal("linked owner read", err)
	}
	data, err = os.ReadFile(target)
	if err != nil || string(data) != "preserve" {
		t.Fatal("linked target changed", err)
	}
}

func TestStableRuntimeImageKeepsExactGatewayOwnership(t *testing.T) {
	root, parent := ownerFixtureRoot(t)
	child, id, digest := ownedFixtureChild(t, parent, false, true)
	if !matchesExecutable(parent, child.Process.Pid, digest) {
		t.Fatal("stable image and exact socket argv not recognized")
	}
	if matchesExecutable(filepath.Join(root, "g-another"), child.Process.Pid, digest) {
		t.Fatal("different socket parent admitted")
	}
	host, err := identity(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	host.Seconds--
	saveFixtureOwner(t, parent, gatewayOwner{Version: 1, Host: host, Child: id, SHA256: digest})
	if err := settleOwnedRoot(t.Context(), root, digest); err != nil {
		t.Fatal("stable-image orphan did not settle", err)
	}
	if _, err := identity(child.Process.Pid); !errors.Is(err, unix.ESRCH) {
		t.Fatal("stable-image orphan remains live", err)
	}
	if _, err := os.Lstat(runtimeImagePath(root, digest)); err != nil {
		t.Fatal("orphan settlement removed persistent image", err)
	}
}

func TestReapedChildWithStaleSocketIsUnsafeBeforeLiveHostCollision(t *testing.T) {
	_, parent := ownerFixtureRoot(t)
	child, id, digest := ownedFixtureChild(t, parent, false)
	host, err := identity(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	saveFixtureOwner(t, parent, gatewayOwner{Version: 1, Host: host, Child: id, SHA256: digest})
	if err := child.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = child.Wait()
	socket := filepath.Join(parent, "rpc.sock")
	if err := os.WriteFile(socket, []byte("provider-owned node"), 0600); err != nil {
		t.Fatal(err)
	}
	err = settleOwnedRoot(t.Context(), filepath.Dir(parent), digest)
	if !errors.Is(err, errStaleSocket) || errors.Is(err, ErrAlreadyRunning) {
		t.Fatal("stale socket mislabeled as active host collision", err)
	}
	g := New(Config{})
	g.setFailure(err)
	if !g.Status().SocketCleanupUnsafe || g.Status().Health == "collision" {
		t.Fatal("stale socket diagnostic missing", g.Status())
	}
	for _, path := range []string{"owner.json", "rpc.sock", "dolgorae"} {
		if _, err := os.Lstat(filepath.Join(parent, path)); err != nil {
			t.Fatal("stale ownership evidence removed", path, err)
		}
	}
}

func TestEarlyOwnedChildExitIsTransientOnlyAfterSafeReaping(t *testing.T) {
	for _, leftover := range []bool{false, true} {
		t.Run(map[bool]string{false: "clean", true: "provider-node-retained"}[leftover], func(t *testing.T) {
			_, parent := ownerFixtureRoot(t)
			socket := filepath.Join(parent, "rpc.sock")
			if leftover {
				if err := os.WriteFile(socket, []byte("provider node"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			cmd := exec.Command("/usr/bin/true")
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			exited := make(chan struct{})
			go func() { _ = cmd.Wait(); close(exited) }()
			select {
			case <-exited:
			case <-time.After(3 * time.Second):
				t.Fatal("fixture child not reaped")
			}
			g := New(Config{})
			g.child, g.exited, g.parent, g.socket = cmd, exited, parent, socket
			err := g.recordOwner(t.Context(), parent, cmd.Process.Pid, exited)
			if leftover {
				if !errors.Is(err, ErrSocket) || !terminalFailure(err) {
					t.Fatal("unsafe cleanup became transient", err)
				}
				data, readErr := os.ReadFile(socket)
				if readErr != nil || string(data) != "provider node" {
					t.Fatal("provider node changed", readErr)
				}
			} else {
				if !errors.Is(err, ErrUnavailable) || terminalFailure(err) {
					t.Fatal("reaped early exit stopped supervision", err)
				}
				if _, err := os.Stat(parent); !errors.Is(err, os.ErrNotExist) {
					t.Fatal("owned child directory not settled", err)
				}
			}
			if g.child != nil {
				t.Fatal("reaped child retained")
			}
		})
	}
}

func TestGatewayStopRetriesUnconfirmedOwnedChildSettlement(t *testing.T) {
	_, parent := ownerFixtureRoot(t)
	child := exec.Command("/bin/sleep", "30")
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	waited, release, exited := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	go func() { _ = child.Wait(); close(waited); <-release; close(exited) }()
	t.Cleanup(func() {
		_ = child.Process.Kill()
		releaseOnce.Do(func() { close(release) })
		select {
		case <-exited:
		case <-time.After(3 * time.Second):
			t.Error("fixture child settlement leaked")
		}
	})
	lifetime, cancelLifetime := context.WithCancel(context.Background())
	defer cancelLifetime()
	done := make(chan struct{})
	close(done)
	g := New(Config{})
	g.child, g.exited, g.parent, g.socket = child, exited, parent, filepath.Join(parent, "rpc.sock")
	g.lifetime, g.cancel, g.done = lifetime, cancelLifetime, done
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	// Model the production Wait -> stderr.Close -> exited publication sequence.
	// Cancel after Wait, while stderr finalization still blocks the settlement signal.
	go func() { <-waited; cancel() }()
	if err := g.Stop(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal("uncertain first settlement accepted", err)
	}
	if g.child == nil {
		t.Fatal("unconfirmed child discarded")
	}
	retry, stopRetry := context.WithTimeout(t.Context(), 10*time.Millisecond)
	err := g.Stop(retry)
	stopRetry()
	if err == nil {
		t.Fatal("second Stop bypassed unconfirmed settlement")
	}
	releaseOnce.Do(func() { close(release) })
	select {
	case <-exited:
	case <-time.After(3 * time.Second):
		t.Fatal("owned Wait settlement did not publish")
	}
	if err := g.Stop(t.Context()); err != nil {
		t.Fatal("settled child did not recover", err)
	}
	if g.child != nil || g.cancel != nil {
		t.Fatal("settled ownership retained")
	}
	if _, err := os.Stat(parent); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("owned directory not cleaned", err)
	}
}

func TestGatewayStopRetriesUnsafeCleanupWithoutUnlinkingProviderNode(t *testing.T) {
	_, parent := ownerFixtureRoot(t)
	socket := filepath.Join(parent, "rpc.sock")
	if err := os.WriteFile(socket, []byte("provider-owned fixture node"), 0600); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	close(done)
	exited := make(chan struct{})
	close(exited)
	child := exec.Command("/usr/bin/true")
	if err := child.Run(); err != nil {
		t.Fatal(err)
	}
	_, cancel := context.WithCancel(context.Background())
	defer cancel()
	g := New(Config{})
	g.child, g.exited, g.parent, g.socket = child, exited, parent, socket
	g.cancel, g.done = cancel, done
	for i := 0; i < 2; i++ {
		if err := g.Stop(t.Context()); !errors.Is(err, ErrSocket) {
			t.Fatal("unsafe cleanup forgotten on retry", i, err)
		}
		data, err := os.ReadFile(socket)
		if err != nil || string(data) != "provider-owned fixture node" {
			t.Fatal("provider node changed", err)
		}
	}
	// The fixture owner completes its own cleanup; production Gul never unlinks it.
	if err := os.Remove(socket); err != nil {
		t.Fatal(err)
	}
	if err := g.Stop(t.Context()); err != nil {
		t.Fatal("owner cleanup did not recover", err)
	}
	if g.cancel != nil {
		t.Fatal("settled lifecycle retained")
	}
}
