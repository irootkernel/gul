// Package clirunner runs the cockpit's verified, bounded CLI observation reads.
package clirunner

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/domain"
)

const (
	defaultDeadline    = 30 * time.Second
	defaultStdoutLimit = 8 << 20
	defaultStderrLimit = 64 << 10
	defaultRetryDelay  = 100 * time.Millisecond
)

// Runner coordinates all registered CLI tools in one cockpit. Share it across
// callers so both the tool and physical worktree limits apply to every read.
type Runner struct {
	lookupEnv                func(string) (string, bool)
	killGroup                func(int) error
	groupExitWait            time.Duration
	grace, retryDelay        time.Duration
	stdoutLimit, stderrLimit int

	mu      sync.Mutex
	active  map[domain.ToolID]int
	effects map[domain.ToolID]bool
	roots   map[rootID]bool
	changed chan struct{}
	flights map[flightKey]*flight
}

func New() *Runner {
	return &Runner{
		lookupEnv: os.LookupEnv, killGroup: killProcessGroup, grace: defaultTerminationGrace, retryDelay: defaultRetryDelay,
		groupExitWait: finalGroupWait,
		stdoutLimit:   defaultStdoutLimit, stderrLimit: defaultStderrLimit,
		active: make(map[domain.ToolID]int), effects: make(map[domain.ToolID]bool),
		roots: make(map[rootID]bool), changed: make(chan struct{}), flights: make(map[flightKey]*flight),
	}
}

// Tool binds the active registration to its verified handshake. Register
// again when the active registration or executable changes.
type Tool struct {
	runner   *Runner
	reg      domain.ToolRegistration
	reads    map[string]readPolicy
	deadline time.Duration
	mu       sync.Mutex
	active   map[rootID]int
	rejected map[string]rootID
}

// Register runs the target-independent handshake using the same process limits
// as subsequent reads.
func (r *Runner) Register(ctx context.Context, registration domain.ToolRegistration) (*Tool, error) {
	reg, argv, err := validatedRegistration(registration, r.lookupEnv)
	if err != nil {
		return nil, err
	}
	deadline := time.Duration(reg.CLI.DeadlineMillis) * time.Millisecond
	if deadline == 0 {
		deadline = defaultDeadline
	}
	t := &Tool{runner: r, reg: reg, deadline: deadline, active: make(map[rootID]int), rejected: make(map[string]rootID)}
	ctx, cancel := context.WithTimeout(ctx, deadline)
	defer cancel()
	out := t.execute(ctx, invocation{argv: argv, targetless: true})
	if err := r.processError(out, false); err != nil {
		return nil, err
	}
	if out.exit != 0 {
		return nil, contracts.ErrIncompatible
	}
	handshake, err := contracts.ReadHandshake(out.stdout, reg)
	if err != nil {
		return nil, err
	}
	t.reads, err = registeredReads(reg, handshake)
	if err != nil {
		return nil, err
	}
	return t, nil
}

// Snapshot is the last complete Mac-local document for this read and target.
type Snapshot struct {
	Data      json.RawMessage
	FetchedAt time.Time
}

type Result struct {
	Snapshot Snapshot             `json:"-"`
	Read     contracts.ReadResult `json:"-"`
	stderr   []byte
}

// LocalDiagnostics returns capped stderr even when output could not be decoded.
func (r Result) LocalDiagnostics() (body json.RawMessage, stderr []byte) {
	body, _ = r.Read.LocalDiagnostics()
	return body, slices.Clone(r.stderr)
}

// ProjectRemote uses the DTO for the current successful read, if authorized.
func (r Result) ProjectRemote() (json.RawMessage, error) {
	return contracts.ProjectRemote(r.Read)
}

type readCompletion struct {
	result    contracts.ReadResult
	stderr    []byte
	fetchedAt time.Time
	err       error
}

// Read applies a successful document to the caller's snapshot. Shared runs
// publish one result and fetch time, and each caller retains its own fallback.
func (t *Tool) Read(ctx context.Context, req Request, previous Snapshot) (Result, error) {
	call, err := t.prepare(req)
	completed := readCompletion{err: err}
	if err == nil {
		if call.effect {
			completed = t.sharedRead(ctx, call)
		} else {
			ctx, cancel := context.WithTimeout(ctx, t.deadline)
			defer cancel()
			retry := req.Purpose != PurposePoll && req.Purpose != PurposeTerminal
			if t.reg.ID == domain.ToolPodway && req.ReadID == "history dag" {
				completed = t.readPodwayDAG(ctx, call, req.Params, retry)
			} else {
				completed = t.read(ctx, call, retry)
			}
		}
	}
	if data := completed.result.LocalData(); completed.err == nil && data != nil {
		previous = Snapshot{Data: data, FetchedAt: completed.fetchedAt}
	} else {
		previous.Data = slices.Clone(previous.Data)
	}
	return Result{Snapshot: previous, Read: completed.result, stderr: completed.stderr}, completed.err
}

func (t *Tool) read(ctx context.Context, call invocation, retry bool) readCompletion {
	for attempt := 0; ; attempt++ {
		out := t.execute(ctx, call)
		completed := readCompletion{stderr: out.stderr}
		usageInterrupted := t.reg.ID == domain.ToolGaebokchi && (out.exit == 130 || out.exit == 143)
		completed.err = t.runner.processError(out, usageInterrupted)
		if completed.err != nil {
			return completed
		}
		completed.result, completed.err = contracts.DecodeRead(call.policy.registration,
			contracts.ReadInput{Body: out.stdout, Stderr: out.stderr, ExitCode: &out.exit})
		failure, failed := completed.result.Failure()
		if completed.err != nil || !retry || call.effect || attempt == 1 || !failed ||
			failure.Class != contracts.ActionRetry || !failure.Retryable {
			if id := call.target.WorkspaceID; id != "" && completed.err == nil {
				t.mu.Lock()
				if failed && failure.Class == contracts.ActionTargetIncompatible {
					t.rejected[id] = call.root
				} else if completed.result.LocalData() != nil {
					delete(t.rejected, id)
				}
				t.mu.Unlock()
			}
			completed.fetchedAt = time.Now()
			return completed
		}
		timer := time.NewTimer(t.runner.retryDelay)
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			return readCompletion{stderr: out.stderr, err: interrupted(ctx.Err())}
		}
	}
}

// Health reports observed state for this verified binary without running a read.
func (t *Tool) Health(target Target) domain.ToolHealth {
	var root rootID
	if target.WorkspaceID != "" && t.reg.CLI.TargetMode != domain.TargetNone {
		var err error
		root, err = validateTarget(t.reg, target, false)
		if err != nil {
			return domain.ToolUnavailable
		}
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.active[root] != 0 || target.WorkspaceID == "" && len(t.active) != 0 {
		return domain.ToolBusy
	}
	if rejected, ok := t.rejected[target.WorkspaceID]; ok {
		if rejected == root {
			return domain.ToolTargetIncompatible
		}
		delete(t.rejected, target.WorkspaceID)
	}
	return domain.ToolCompatible
}

func (r *Runner) processError(out processOutput, usageInterrupted bool) error {
	switch {
	case out.overflow:
		return &OutputOverflow{Limit: r.stdoutLimit}
	case out.interruption != nil && !usageInterrupted:
		return interrupted(out.interruption)
	case out.err != nil:
		return out.err
	case out.exit == -1:
		return &Cancelled{}
	default:
		return nil
	}
}

func (t *Tool) execute(ctx context.Context, call invocation) processOutput {
	release, err := t.runner.acquire(ctx, t.reg.ID, call.root, call.effect)
	if err != nil {
		return processOutput{interruption: err}
	}
	defer func() {
		if release != nil {
			release()
		}
	}()

	// Targets may change while queued behind another invocation.
	root, err := validateTarget(t.reg, call.target, call.targetless)
	if err != nil || root != call.root {
		return processOutput{err: ErrTarget}
	}
	env := commandEnvironment(t.reg.CLI.Environment, t.runner.lookupEnv)
	if call.policy.registration.Tool != "" {
		t.mu.Lock()
		t.active[root]++
		t.mu.Unlock()
		defer func() {
			t.mu.Lock()
			t.active[root]--
			if t.active[root] == 0 {
				delete(t.active, root)
			}
			t.mu.Unlock()
		}()
	}
	dir := call.dir
	if call.targetless {
		if _, err := os.Lstat(filepath.Join(neutralCLIWorkingDirectory, ".git")); !errors.Is(err, os.ErrNotExist) {
			return processOutput{err: ErrTarget}
		}
		dir = neutralCLIWorkingDirectory
	}
	out := t.runner.runProcess(ctx, t.reg.Locator.Path, call.argv, env, dir)
	if out.pendingGroup != 0 {
		go t.runner.reapGroup(out.pendingGroup, release)
		release = nil
	}
	return out
}

func toolLimit(tool domain.ToolID) int {
	switch tool {
	case domain.ToolPodway:
		return 4
	case domain.ToolSanho:
		return 2
	default: // Gaori, Mulgae, Gaebokchi.
		return 1
	}
}

func (r *Runner) acquire(ctx context.Context, tool domain.ToolID, root rootID, effect bool) (func(), error) {
	hasRoot := root != (rootID{})
	for ctx.Err() == nil {
		r.mu.Lock()
		if r.active[tool] < toolLimit(tool) && (!hasRoot || !r.roots[root]) && (!effect || !r.effects[tool]) {
			r.active[tool]++
			if hasRoot {
				r.roots[root] = true
			}
			if effect {
				r.effects[tool] = true
			}
			r.mu.Unlock()
			return func() {
				r.mu.Lock()
				r.active[tool]--
				if hasRoot {
					delete(r.roots, root)
				}
				if effect {
					delete(r.effects, tool)
				}
				close(r.changed)
				r.changed = make(chan struct{})
				r.mu.Unlock()
			}, nil
		}
		changed := r.changed
		r.mu.Unlock()
		select {
		case <-ctx.Done():
		case <-changed:
		}
	}
	return nil, ctx.Err()
}

type flightKey struct {
	tool *Tool
	root rootID
	read string
	argv string
}

type flight struct {
	done      chan struct{}
	cancel    context.CancelFunc
	waiters   int
	completed readCompletion
}

func (t *Tool) sharedRead(ctx context.Context, call invocation) readCompletion {
	r := t.runner
	key := flightKey{t, call.root, call.policy.registration.ID, strings.Join(call.argv, "\x00")}
	for ctx.Err() == nil {
		r.mu.Lock()
		f := r.flights[key]
		if f != nil && f.waiters == 0 {
			r.mu.Unlock()
			select {
			case <-f.done:
			case <-ctx.Done():
			}
			continue
		}
		if f == nil {
			runCtx, cancel := context.WithTimeout(context.Background(), t.deadline)
			f = &flight{done: make(chan struct{}), cancel: cancel}
			r.flights[key] = f
			go func(f *flight) {
				defer cancel()
				completed := t.read(runCtx, call, false)
				r.mu.Lock()
				f.completed = completed
				delete(r.flights, key)
				close(f.done)
				r.mu.Unlock()
			}(f)
		}
		f.waiters++
		r.mu.Unlock()
		return r.waitForRead(ctx, f)
	}
	return readCompletion{err: interrupted(ctx.Err())}
}

func (r *Runner) waitForRead(ctx context.Context, f *flight) readCompletion {
	select {
	case <-f.done:
		return f.completed
	case <-ctx.Done():
		r.mu.Lock()
		select {
		case <-f.done:
			r.mu.Unlock()
			return f.completed
		default:
		}
		f.waiters--
		last := f.waiters == 0
		if last {
			f.cancel()
		}
		r.mu.Unlock()
		if last {
			// Final output can still contain an overflow or a complete native
			// snapshot from a tool's SIGTERM handler.
			<-f.done
			if errors.Is(f.completed.err, ErrCancelled) && errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return readCompletion{stderr: f.completed.stderr, err: &Timeout{}}
			}
			return f.completed
		}
		return readCompletion{err: interrupted(ctx.Err())}
	}
}
