package checks

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

//go:embed testdata/ready-release.py
var readyReleaseScript []byte

type GatedRun struct {
	dir      string
	gaoriPID int
	checkPID int
	done     chan struct{}
	waitErr  error // Published by the sole Cmd.Wait before it closes done.
}

// StartGatedRun configures a fixture-owned checkout and starts a real Gaori
// run. It returns after Gaori's check has published its process group.
func StartGatedRun(t testing.TB, env map[string]string, binary, repo string) *GatedRun {
	t.Helper()
	python, err := exec.LookPath("python3")
	if err != nil || !filepath.IsAbs(python) {
		t.Fatalf("locate an absolute python3 executable: %q (%v)", python, err)
	}
	dir, err := os.MkdirTemp(env["TMPDIR"], "gaori-gate-")
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(dir, "ready-release.py")
	if err := os.WriteFile(script, readyReleaseScript, 0600); err != nil {
		t.Fatal(err)
	}
	argv, err := json.Marshal([]string{python, "-I", "-B", script, dir})
	if err != nil {
		t.Fatal(err)
	}
	WriteTester(t, repo, fmt.Sprintf(`version: 2
commands:
  gated-check:
    command: %s
    tags: [unit]
    parser: generic
    timeout_sec: 40
`, argv))

	log, err := os.Create(filepath.Join(dir, "gaori.log"))
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()

	// testing cancels t.Context before Cleanup. Keep Gaori alive until cleanup
	// can release the gate and let Gaori reap its check.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), 45*time.Second)
	cmd := command(ctx, env, binary, "run", "gated-check", "--json", "--repo", repo)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Stdout, cmd.Stderr = log, log
	if err := cmd.Start(); err != nil {
		cancel()
		t.Fatal(err)
	}
	run := &GatedRun{dir: dir, gaoriPID: cmd.Process.Pid, done: make(chan struct{})}
	go func() {
		run.waitErr = cmd.Wait()
		close(run.done)
	}()
	t.Cleanup(func() {
		defer cancel()
		run.cleanup(t)
	})
	run.waitReady(t)
	return run
}

func (r *GatedRun) readReady() error {
	raw, err := os.ReadFile(filepath.Join(r.dir, "ready"))
	if err != nil {
		return err
	}
	var ready struct{ PID, PGID int }
	if err := json.Unmarshal(raw, &ready); err != nil {
		return err
	}
	if ready.PID <= 1 || ready.PID != ready.PGID || ready.PID == r.gaoriPID {
		return fmt.Errorf("unexpected check process identity: %+v", ready)
	}
	r.checkPID = ready.PID
	return nil
}

func (r *GatedRun) waitReady(t testing.TB) {
	t.Helper()
	timeout := time.NewTimer(8 * time.Second)
	defer timeout.Stop()
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	for {
		if err := r.readReady(); err == nil {
			r.RequireHeld(t)
			return
		} else if !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
		select {
		case <-r.done:
			t.Fatalf("Gaori exited before readiness: %v\n%s", r.waitErr, r.log())
		case <-timeout.C:
			t.Fatalf("Gaori check did not publish readiness\n%s", r.log())
		case <-tick.C:
		}
	}
}

// RequireHeld checks that the ready check still has its own live group.
func (r *GatedRun) RequireHeld(t testing.TB) {
	t.Helper()
	if pgid, err := syscall.Getpgid(r.checkPID); err != nil || pgid != r.checkPID {
		t.Fatalf("gated check PID %d is no longer held in its group: PGID %d (%v)", r.checkPID, pgid, err)
	}
}

// Release waits for Gaori to finish successfully and reap the check.
func (r *GatedRun) Release(t testing.TB) {
	t.Helper()
	if err := r.release(); err != nil {
		t.Fatal(err)
	}
	if !r.wait(8*time.Second) || r.waitErr != nil {
		t.Fatalf("Gaori did not finish successfully after release\n%s", r.log())
	}
}

// KillGaori reaps the killed producer while keeping the gated check available
// for an abandoned observation. Cleanup then stops the check's separate group.
func (r *GatedRun) KillGaori(t testing.TB) {
	t.Helper()
	if err := syscall.Kill(-r.gaoriPID, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	if !r.wait(8 * time.Second) {
		t.Fatal("Gaori did not exit after SIGKILL")
	}
	var exit *exec.ExitError
	if !errors.As(r.waitErr, &exit) || exit.Sys().(syscall.WaitStatus).Signal() != syscall.SIGKILL {
		t.Fatalf("Gaori was not killed by SIGKILL: %v", r.waitErr)
	}
	r.RequireHeld(t)
}

func (r *GatedRun) release() error {
	return os.WriteFile(filepath.Join(r.dir, "release"), nil, 0600)
}

func (r *GatedRun) log() []byte {
	raw, _ := os.ReadFile(filepath.Join(r.dir, "gaori.log"))
	return raw
}

func (r *GatedRun) wait(timeout time.Duration) bool {
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-r.done:
		return true
	case <-timer.C:
		return false
	}
}

func (r *GatedRun) cleanup(t testing.TB) {
	t.Helper()
	kill := func(pid int) {
		if err := syscall.Kill(-pid, syscall.SIGKILL); err != nil &&
			!errors.Is(err, syscall.ESRCH) && !errors.Is(err, syscall.EPERM) {
			t.Errorf("kill fixture process group %d: %v", pid, err)
		}
	}
	select {
	case <-r.done:
	default:
		if err := r.release(); err != nil {
			t.Error(err)
		}
	}
	reaped := r.wait(2 * time.Second)
	if !reaped && r.checkPID == 0 {
		if err := syscall.Kill(r.gaoriPID, syscall.SIGTERM); err != nil &&
			!errors.Is(err, syscall.ESRCH) && !errors.Is(err, syscall.EPERM) {
			t.Errorf("terminate fixture Gaori process %d: %v", r.gaoriPID, err)
		}
		reaped = r.wait(2 * time.Second)
	}
	if !reaped {
		kill(r.gaoriPID)
		reaped = r.wait(5 * time.Second)
		if !reaped {
			t.Error("timed out reaping Gaori")
		}
	}
	if r.checkPID == 0 {
		if err := r.readReady(); err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Errorf("read check identity during cleanup: %v", err)
		}
	}
	targets := []int{r.gaoriPID, -r.gaoriPID}
	if r.checkPID != 0 {
		if !reaped || r.waitErr != nil {
			kill(r.checkPID)
		}
		targets = append(targets, r.checkPID, -r.checkPID)
	}
	waitForESRCH(t, targets...)
}

func waitForESRCH(t testing.TB, targets ...int) {
	t.Helper()
	timeout := time.NewTimer(5 * time.Second)
	defer timeout.Stop()
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	for {
		remaining := targets[:0]
		for _, target := range targets {
			err := syscall.Kill(target, 0)
			switch {
			case errors.Is(err, syscall.ESRCH):
			case err == nil || errors.Is(err, syscall.EPERM):
				// macOS can report EPERM for an exiting zombie group.
				remaining = append(remaining, target)
			default:
				t.Errorf("probe fixture process or group %d: %v", target, err)
			}
		}
		targets = remaining
		if len(targets) == 0 {
			return
		}
		select {
		case <-timeout.C:
			t.Errorf("fixture processes or groups did not reach ESRCH: %v", targets)
			return
		case <-tick.C:
		}
	}
}
