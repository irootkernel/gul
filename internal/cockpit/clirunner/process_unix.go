//go:build unix

package clirunner

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"syscall"
	"time"
)

const (
	defaultTerminationGrace = 3 * time.Second
	groupCheckInterval      = 10 * time.Millisecond
	finalGroupWait          = 500 * time.Millisecond
	finalPipeDrain          = 250 * time.Millisecond
)

var (
	ErrOutputOverflow = errors.New("CLI stdout exceeds its byte limit")
	ErrTimeout        = errors.New("CLI execution timed out")
	ErrCancelled      = errors.New("CLI execution cancelled")
	errGroupExitWait  = errors.New("CLI process group did not exit after SIGKILL")
)

type OutputOverflow struct{ Limit int }

func (e *OutputOverflow) Error() string {
	return fmt.Sprintf("%s (%d bytes)", ErrOutputOverflow, e.Limit)
}
func (e *OutputOverflow) Unwrap() error { return ErrOutputOverflow }

type Timeout struct{}

func (*Timeout) Error() string   { return ErrTimeout.Error() }
func (*Timeout) Unwrap() []error { return []error{ErrTimeout, context.DeadlineExceeded} }

type Cancelled struct{}

func (*Cancelled) Error() string   { return ErrCancelled.Error() }
func (*Cancelled) Unwrap() []error { return []error{ErrCancelled, context.Canceled} }

func interrupted(err error) error {
	if errors.Is(err, context.DeadlineExceeded) {
		return &Timeout{}
	}
	return &Cancelled{}
}

type cappedOutput struct {
	data     bytes.Buffer
	limit    int
	overflow bool
}

func (out *cappedOutput) Write(p []byte) (int, error) {
	count := min(len(p), out.limit-out.data.Len())
	out.overflow = out.overflow || count < len(p)
	_, _ = out.data.Write(p[:count])
	return len(p), nil
}

type processOutput struct {
	stdout, stderr []byte
	exit           int
	pendingGroup   int
	started        bool
	startTime      time.Time
	endTime        time.Time
	overflow       bool
	interruption   error
	err            error
}

// runProcess owns the pipe read ends so reaping the leader never closes a pipe
// that a descendant is still writing. Each drain retains only its capped prefix.
func (r *Runner) runProcess(ctx context.Context, binary string, argv, env []string, dir string, beforeStart func() error) processOutput {
	if err := ctx.Err(); err != nil {
		return processOutput{interruption: err}
	}
	cmd := exec.Command(binary, argv...)
	cmd.Env, cmd.Dir = env, dir
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	stdout, stdoutChild, err := os.Pipe()
	if err != nil {
		return processOutput{err: err}
	}
	defer stdout.Close()
	defer stdoutChild.Close()
	stderr, stderrChild, err := os.Pipe()
	if err != nil {
		return processOutput{err: err}
	}
	defer stderr.Close()
	defer stderrChild.Close()
	cmd.Stdout, cmd.Stderr = stdoutChild, stderrChild
	if err := beforeStart(); err != nil {
		return processOutput{err: err}
	}
	if err := ctx.Err(); err != nil {
		return processOutput{interruption: err}
	}
	if err := cmd.Start(); err != nil {
		return processOutput{err: fmt.Errorf("start CLI: %w", err)}
	}
	startTime := time.Now()
	stdoutChild.Close()
	stderrChild.Close()

	out, diag := cappedOutput{limit: r.stdoutLimit}, cappedOutput{limit: r.stderrLimit}
	drained := make(chan error, 2)
	go func() {
		_, err := io.Copy(&out, stdout)
		drained <- err
	}()
	go func() {
		_, err := io.Copy(&diag, stderr)
		drained <- err
	}()

	waited := make(chan error, 1)
	go func() { waited <- cmd.Wait() }()
	pgid := cmd.Process.Pid
	var waitErr, groupErr, cause error
	reaped := false
	select {
	case waitErr = <-waited:
		reaped = true
	case <-ctx.Done():
		cause = ctx.Err()
	}

	// Clean up a live group even if its leader exited normally.
	if !reaped || groupExists(pgid) {
		_ = syscall.Kill(-pgid, syscall.SIGTERM)
		grace := time.NewTimer(r.grace)
		ticker := time.NewTicker(groupCheckInterval)
	groupCleanup:
		for !reaped || groupExists(pgid) {
			select {
			case waitErr = <-waited:
				reaped = true
			case <-ticker.C:
			case <-grace.C:
				killErr := r.killGroup(pgid)
				if !reaped {
					waitErr = <-waited
				}
				if killErr != nil && !errors.Is(killErr, syscall.ESRCH) {
					groupErr = fmt.Errorf("kill CLI process group: %w", killErr)
				} else {
					groupErr = waitForGroupExit(pgid, r.groupExitWait)
				}
				break groupCleanup
			}
		}
		grace.Stop()
		ticker.Stop()
	}
	// A process that changed groups could still hold an inherited pipe.
	// Bound that drain and treat an incomplete read as a transport failure.
	drainTimer := time.NewTimer(finalPipeDrain)
	defer drainTimer.Stop()
	var drainErr error
	for range 2 {
		select {
		case err := <-drained:
			drainErr = errors.Join(drainErr, err)
		case <-drainTimer.C:
			stdout.Close()
			stderr.Close()
			<-drained
			drainErr = errors.New("CLI output pipes did not close")
		}
	}
	exit := cmd.ProcessState.ExitCode()
	var exitErr *exec.ExitError
	if errors.As(waitErr, &exitErr) {
		waitErr = nil // A native exit code is interpreted by the read profile.
	}
	if cause == nil {
		cause = ctx.Err()
	}
	pendingGroup := 0
	if groupErr != nil {
		pendingGroup = pgid
	}
	endTime := time.Now()
	return processOutput{stdout: out.data.Bytes(), stderr: diag.data.Bytes(), exit: exit, pendingGroup: pendingGroup,
		started: true, startTime: startTime, endTime: endTime,
		overflow: out.overflow, interruption: cause, err: errors.Join(waitErr, groupErr, drainErr)}
}

func groupExists(pgid int) bool {
	err := syscall.Kill(-pgid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

func killProcessGroup(pgid int) error { return syscall.Kill(-pgid, syscall.SIGKILL) }

func waitForGroupExit(pgid int, limit time.Duration) error {
	deadline := time.NewTimer(limit)
	defer deadline.Stop()
	ticker := time.NewTicker(groupCheckInterval)
	defer ticker.Stop()
	for {
		err := syscall.Kill(-pgid, 0)
		if errors.Is(err, syscall.ESRCH) {
			return nil
		}
		if err != nil && !errors.Is(err, syscall.EPERM) {
			return fmt.Errorf("check CLI process group exit: %w", err)
		}
		select {
		case <-deadline.C:
			return errGroupExitWait
		case <-ticker.C:
		}
	}
}

func (r *Runner) reapGroup(pgid int, release func()) {
	defer release()
	for !errors.Is(syscall.Kill(-pgid, 0), syscall.ESRCH) {
		_ = r.killGroup(pgid)
		time.Sleep(groupCheckInterval)
	}
}
