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

// SpawnEvent describes one actually-started CLI subprocess lifetime interval
// for test-only telemetry. Concurrency is derived strictly from [Start, End].
type SpawnEvent struct {
	Tool        domain.ToolID
	ReadID      string
	Targetless  bool
	Argv        []string
	WorktreeDir string
	Start       time.Time
	End         time.Time
}

// Runner coordinates all registered CLI tools in one cockpit. Share it across
// callers so both the tool and physical worktree limits apply to every read.
type Runner struct {
	lookupEnv                func(string) (string, bool)
	killGroup                func(int) error
	groupExitWait            time.Duration
	grace, retryDelay        time.Duration
	stdoutLimit, stderrLimit int

	mu            sync.Mutex
	active        map[domain.ToolID]int
	effects       map[domain.ToolID]bool
	roots         map[rootID]bool
	changed       chan struct{}
	flights       map[flightKey]*flight
	spawnObserver func(SpawnEvent)
}

// SetSpawnObserver installs an optional test-only callback invoked outside r.mu
// after each actually-started CLI child exits. Non-test callers are forbidden
// by internal/archtest.
func (r *Runner) SetSpawnObserver(fn func(SpawnEvent)) {
	r.mu.Lock()
	r.spawnObserver = fn
	r.mu.Unlock()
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
	runner        *Runner
	reg           domain.ToolRegistration
	reads         map[string]readPolicy
	env           []string // Sanho uses the same resolved environment for its probe and reads.
	sanhoContract bool     // Delivered Sanho contract build using -C <worktree-root>.
	pollHardened  bool     // Sanho observation_reads_hardened: true (TASK-015 / D34).
	capabilities  []string // Verified handshake capabilities (consumed by Gaori SupportsContextRefFilter).
	deadline      time.Duration
	mu            sync.Mutex
	active        map[targetKey]int
	observed      map[targetKey]targetObservation
	readSequence  uint64
}

type targetKey struct {
	workspace string
	root      rootID
}

type targetObservation struct {
	sequence uint64
	rejected bool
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
	t := &Tool{runner: r, reg: reg, deadline: deadline, active: make(map[targetKey]int), observed: make(map[targetKey]targetObservation)}
	ctx, cancel := context.WithTimeout(ctx, deadline)
	defer cancel()
	env := commandEnvironment(reg.ID, reg.CLI.Environment, r.lookupEnv)
	if reg.ID == domain.ToolSanho {
		t.env = env
	}
	probeRaw := func(argv []string) (processOutput, error) {
		out := t.execute(ctx, invocation{argv: argv, env: env, targetless: true})
		if err := r.processError(out); err != nil {
			var overflow *OutputOverflow
			if errors.As(err, &overflow) {
				return processOutput{}, contracts.ErrIncompatible
			}
			return processOutput{}, err
		}
		return out, nil
	}
	probe := func(argv []string) ([]byte, error) {
		out, err := probeRaw(argv)
		if err != nil {
			return nil, err
		}
		if out.exit != 0 {
			return nil, contracts.ErrIncompatible
		}
		return out.stdout, nil
	}
	var handshake contracts.Handshake
	var identity contracts.PodwayIdentity
	var raw []byte
	switch reg.ID {
	case domain.ToolPodway:
		raw, err = probe(argv)
		if err != nil {
			return nil, err
		}
		identity, err = contracts.ReadPodwayIdentity(raw)
		if err != nil {
			return nil, err
		}
		var interim bool
		handshake, interim = identity.InterimHandshake()
		if !interim {
			raw, err = probe([]string{"version", "--json", "--read-schemas"})
			if err != nil {
				return nil, err
			}
			handshake, err = contracts.ReadPodwayProfile(raw, identity)
		}
	case domain.ToolSanho:
		var out processOutput
		out, err = probeRaw([]string{"version", "--contract", "--json"})
		if err != nil {
			return nil, err
		}
		if out.exit == 0 {
			handshake, err = contracts.ReadSanhoContractHandshake(out.stdout, reg)
			if err != nil {
				return nil, err
			}
			t.sanhoContract = true
			t.pollHardened = handshake.ObservationReadsHardened
		} else if contracts.IsSanhoUnsupportedContractProbe(out.stdout) {
			raw, err = probe([]string{"version", "--json"})
			if err != nil {
				return nil, err
			}
			handshake, err = contracts.ReadSanhoFallbackHandshake(raw, reg)
			if err != nil {
				return nil, err
			}
			t.sanhoContract = false
			t.pollHardened = false
		} else {
			return nil, contracts.ErrIncompatible
		}
	default:
		raw, err = probe(argv)
		if err != nil {
			return nil, err
		}
		handshake, err = contracts.ReadHandshake(raw, reg)
	}
	if err != nil {
		return nil, err
	}
	t.reads, err = registeredReads(reg, handshake, t.sanhoContract)
	if err != nil {
		return nil, err
	}
	if reg.ID == domain.ToolGaori && len(handshake.Capabilities) > 0 {
		t.capabilities = slices.Clone(handshake.Capabilities)
	}
	if reg.ID == domain.ToolPodway {
		if err := identity.CheckPin(reg.Pin.Value); err != nil {
			return nil, err
		}
	}
	return t, nil
}

// Snapshot is the last complete Mac-local document for this read and target.
type Snapshot struct {
	Data      json.RawMessage
	FetchedAt time.Time
}

type Result struct {
	Snapshot     Snapshot             `json:"-"`
	Read         contracts.ReadResult `json:"-"`
	Interruption error                `json:"-"` // Cause retained when a grace document was accepted.
	stderr       []byte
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
	result       contracts.ReadResult
	stderr       []byte
	fetchedAt    time.Time
	interruption error
	err          error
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
			call, record := t.trackTargetRead(call)
			retry := req.Purpose != PurposePoll && req.Purpose != PurposeMarker && req.Purpose != PurposeTerminal
			if t.reg.ID == domain.ToolPodway && req.ReadID == "history dag" {
				completed = t.readPodwayDAG(ctx, call, req.Params, retry)
			} else if t.reg.ID == domain.ToolGaori && req.ReadID == "excerpt" {
				completed = t.readGaoriExcerpt(ctx, req, call)
			} else if t.reg.ID == domain.ToolGaori && req.ReadID == "runs list" {
				completed = t.readGaoriList(ctx, req, call, retry)
			} else {
				completed = t.read(ctx, call, retry)
				if t.reg.ID == domain.ToolGaori && req.ReadID == "runs show" &&
					completed.err == nil && completed.result.HasData() && !completed.result.MatchesGaoriRun(req.Params.RunID, req.Params.AttemptID) {
					completed = readCompletion{err: contracts.ErrGaoriExcerptEvidence}
				}
			}
			record(completed)
		}
	}
	if data := completed.result.LocalData(); completed.err == nil && data != nil {
		previous = Snapshot{Data: data, FetchedAt: completed.fetchedAt}
	} else {
		previous.Data = slices.Clone(previous.Data)
	}
	return Result{Snapshot: previous, Read: completed.result, Interruption: completed.interruption, stderr: completed.stderr}, completed.err
}

func (t *Tool) read(ctx context.Context, call invocation, retry bool) readCompletion {
	for attempt := 0; ; attempt++ {
		completed := t.decodeRead(call, t.execute(ctx, call))
		if completed.err != nil {
			return completed
		}
		failure, failed := completed.result.Failure()
		if !retry || call.effect || attempt == 1 || !failed ||
			failure.Class != contracts.ActionRetry || !failure.Retryable ||
			t.reg.ID == domain.ToolGaori && failure.Code != "publish_in_progress" {
			completed.fetchedAt = time.Now()
			return completed
		}
		timer := time.NewTimer(t.runner.retryDelay)
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			return readCompletion{stderr: completed.stderr, err: interrupted(ctx.Err())}
		}
	}
}

func (t *Tool) decodeRead(call invocation, out processOutput) readCompletion {
	completed := readCompletion{stderr: out.stderr}
	cause := out.interruption
	if t.reg.ID == domain.ToolGaebokchi && contracts.UsageDocumentExit(out.exit) {
		// A native result can arrive while the process group drains after TERM.
		out.interruption = nil
	}
	completed.err = t.runner.processError(out)
	if completed.err == nil {
		completed.result, completed.err = contracts.DecodeRead(call.policy.registration,
			contracts.ReadInput{Body: out.stdout, Stderr: out.stderr, ExitCode: &out.exit, PodwayArchiveLimit: call.archiveLimit})
	}
	if cause != nil && !out.overflow {
		if completed.result.HasData() {
			completed.interruption = cause
		} else {
			completed.result, completed.err = contracts.ReadResult{}, interrupted(cause)
		}
	}
	return completed
}

// Assign the order at the first subprocess admission, while the target slot
// is held. Retries and DAG pages belong to the same logical read.
func (t *Tool) trackTargetRead(call invocation) (invocation, func(readCompletion)) {
	key := targetKey{call.target.WorkspaceID, call.root}
	if key.workspace == "" {
		return call, func(readCompletion) {}
	}
	var sequence uint64
	authorize := call.authorize
	call.authorize = func(ctx context.Context) bool {
		if authorize != nil && !authorize(ctx) {
			return false
		}
		if sequence == 0 {
			t.mu.Lock()
			t.readSequence++
			sequence = t.readSequence
			t.mu.Unlock()
		}
		return true
	}
	return call, func(completed readCompletion) { t.recordTargetRead(key, sequence, completed) }
}

func (t *Tool) recordTargetRead(key targetKey, sequence uint64, completed readCompletion) {
	if sequence == 0 || completed.err != nil {
		return
	}
	failure, failed := completed.result.Failure()
	rejected := failed && failure.Class == contracts.ActionTargetIncompatible
	if !rejected && !completed.result.HasData() {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if sequence > t.observed[key].sequence {
		t.observed[key] = targetObservation{sequence, rejected}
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
	key := targetKey{target.WorkspaceID, root}
	if t.active[key] != 0 || target.WorkspaceID == "" && len(t.active) != 0 {
		return domain.ToolBusy
	}
	if t.observed[key].rejected {
		return domain.ToolTargetIncompatible
	}
	return domain.ToolCompatible
}

func (r *Runner) processError(out processOutput) error {
	switch {
	case out.overflow:
		return &OutputOverflow{Limit: r.stdoutLimit}
	case out.interruption != nil:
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

	env := call.env
	if env == nil {
		env = t.env
	}
	if env == nil {
		env = commandEnvironment(t.reg.ID, t.reg.CLI.Environment, t.runner.lookupEnv)
	}
	key := targetKey{call.target.WorkspaceID, call.root}
	if call.policy.registration.Tool != "" {
		t.mu.Lock()
		t.active[key]++
		t.mu.Unlock()
		defer func() {
			t.mu.Lock()
			t.active[key]--
			if t.active[key] == 0 {
				delete(t.active, key)
			}
			t.mu.Unlock()
		}()
	}

	dir := call.dir
	if call.targetless || call.neutralDir {
		if _, err := os.Lstat(filepath.Join(neutralCLIWorkingDirectory, ".git")); !errors.Is(err, os.ErrNotExist) {
			return processOutput{err: ErrTarget}
		}
		dir = neutralCLIWorkingDirectory
	}
	// Run this check on every attempt and every DAG page, after admission
	// to the process slot and immediately before starting the child.
	out := t.runner.runProcess(ctx, t.reg.Locator.Path, call.argv, env, dir, func() error {
		if call.authorize != nil && !call.authorize(ctx) {
			return ErrDemand
		}
		root, err := validateTarget(t.reg, call.target, call.targetless)
		if err != nil || root != call.root {
			return ErrTarget
		}
		return nil
	})
	if out.started {
		t.runner.mu.Lock()
		obs := t.runner.spawnObserver
		t.runner.mu.Unlock()
		if obs != nil {
			obs(SpawnEvent{
				Tool:        t.reg.ID,
				ReadID:      call.policy.registration.ID,
				Targetless:  call.targetless,
				Argv:        slices.Clone(call.argv),
				WorktreeDir: call.target.Root,
				Start:       out.startTime,
				End:         out.endTime,
			})
		}
	}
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
				tracked, record := t.trackTargetRead(call)
				completed := t.read(runCtx, tracked, false)
				record(completed)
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
