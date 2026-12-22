package auth

import (
	"context"
	"errors"
	"sync"
	"time"
)

const (
	lifecycleBatch    = 16
	principalCallTime = 3 * time.Second
)

type CleanupMode string

const (
	CleanupPrincipalEnd CleanupMode = "principal_end"
	CleanupClose        CleanupMode = "close"
	CleanupLease        CleanupMode = "lease"
)

// CleanupTarget identifies the original verified service. Its values contain
// no credentials, and a replacement registration cannot inherit its jobs.
type CleanupTarget struct {
	ToolID     string
	EndpointID string
	PinID      string
	InstanceID string
}

type CleanupJob struct {
	ID           int64
	PrincipalRef string
	Target       CleanupTarget
	Mode         CleanupMode
	HandleID     string
	Attempts     int
}

// CleanupRepository journals an open before dispatch, then records the result
// before publication. The session repository activates its jobs on termination.
type CleanupRepository interface {
	BeginPrincipalOpen(context.Context, string, CleanupTarget, CleanupMode, time.Time, time.Time) (int64, error)
	FinishPrincipalOpen(context.Context, int64, string) error
	DuePrincipalCleanup(context.Context, time.Time, int) ([]CleanupJob, error)
	RecordPrincipalCleanup(ctx context.Context, job CleanupJob, now, next time.Time, failure, terminalReason string) error
}

// CleanupAdapter returns an audit reason on permanent rejection or target loss,
// an error on retryable failure, and empty values on acknowledgement or expiry.
type CleanupAdapter interface {
	CleanupPrincipal(context.Context, CleanupJob) (abandonedReason string, err error)
}

type sessionEnd struct {
	id     SessionIdentity
	actor  string
	reason EndReason
}

type principalGate struct {
	mu         sync.Mutex
	refs       int // guarded by Sessions.mu
	ending     *sessionEnd
	opens      map[int64]context.CancelFunc
	unrecorded map[int64]string
}

func (s *Sessions) lockPrincipal(ref string) (*principalGate, func()) {
	s.mu.Lock()
	gate := s.gates[ref]
	if gate == nil {
		gate = &principalGate{}
		s.gates[ref] = gate
	}
	gate.refs++
	s.mu.Unlock()
	gate.mu.Lock()
	return gate, func() {
		s.mu.Lock()
		gate.refs--
		if gate.refs == 0 && gate.ending == nil && len(gate.opens) == 0 && len(gate.unrecorded) == 0 {
			delete(s.gates, ref)
		}
		s.mu.Unlock()
		gate.mu.Unlock()
	}
}

func (s *Sessions) end(ctx context.Context, id SessionIdentity, actor string, reason EndReason) error {
	gate, unlock := s.lockPrincipal(id.PrincipalRef)
	defer unlock()
	return s.endLocked(ctx, gate, sessionEnd{id: id, actor: actor, reason: reason})
}

func (s *Sessions) endLocked(ctx context.Context, gate *principalGate, end sessionEnd) error {
	err := s.repository.EndSession(ctx, end.id, end.actor, end.reason, s.now())
	if errors.Is(err, ErrInvalidSession) {
		// The actor may have ended while this request was waiting for the target.
		return ErrInvalidSession
	}
	if err != nil {
		gate.ending = &end
		return ErrUnavailable
	}
	gate.ending = nil
	s.mu.Lock()
	for binding, cancel := range s.active {
		if binding.session.PrincipalRef == end.id.PrincipalRef {
			cancel()
		}
	}
	s.mu.Unlock()
	for _, cancel := range gate.opens {
		cancel()
	}
	return nil
}

func (s *Sessions) SweepExpired(ctx context.Context) error {
	for {
		ids, err := s.repository.ExpiredSessions(ctx, s.now(), lifecycleBatch)
		if err != nil {
			return ErrUnavailable
		}
		for _, id := range ids {
			if err := s.end(ctx, id, "", EndExpired); err != nil {
				return err
			}
		}
		if len(ids) < lifecycleBatch {
			return nil
		}
	}
}

// OpenPrincipal dispatches a verified principal-bound open. The lease bound
// covers dispatch through expiry of an unrenewed, possibly accepted open.
// publish must perform only a short local handoff.
func (s *Sessions) OpenPrincipal(ctx context.Context, repo CleanupRepository, target CleanupTarget, principalEnd bool, lostOpenLease time.Duration,
	open func(context.Context, string) (string, error), publish func(string) error,
) error {
	binding, err := s.binding(ctx)
	if err != nil {
		return err
	}
	if lostOpenLease <= 0 {
		return ErrUnavailable
	}
	ref := binding.session.PrincipalRef
	mode := CleanupPrincipalEnd
	if !principalEnd {
		mode = CleanupLease
	}

	gate, unlock := s.lockPrincipal(ref)
	if _, err := s.currentLocked(ctx, binding.digest, binding.session, gate); err != nil {
		unlock()
		return err
	}
	now := s.now()
	leaseUntil := now.Add(principalCallTime).Add(lostOpenLease)
	openCtx, cancel := context.WithTimeout(ctx, principalCallTime)
	defer cancel()
	id, err := repo.BeginPrincipalOpen(openCtx, ref, target, mode, now, leaseUntil)
	if err != nil {
		unlock()
		return sessionError(err)
	}
	if gate.opens == nil {
		gate.opens = make(map[int64]context.CancelFunc)
	}
	gate.opens[id] = cancel
	unlock()

	handle, openErr := open(openCtx, ref)
	if openErr != nil {
		handle = "" // A partial response cannot confirm a handle.
	}
	gate, unlock = s.lockPrincipal(ref)
	defer unlock()
	delete(gate.opens, id)
	saveCtx, stop := context.WithTimeout(context.WithoutCancel(ctx), principalCallTime)
	defer stop()
	if err := repo.FinishPrincipalOpen(saveCtx, id, handle); err != nil {
		if gate.unrecorded == nil {
			gate.unrecorded = make(map[int64]string)
		}
		gate.unrecorded[id] = handle
		return ErrUnavailable
	}
	if _, err := s.currentLocked(ctx, binding.digest, binding.session, gate); err != nil {
		return err
	}
	if openErr != nil {
		return openErr
	}
	if err := openCtx.Err(); err != nil {
		return err
	}
	if handle == "" {
		return ErrUnavailable
	}
	return publish(handle)
}

func (s *Sessions) retryLifecycleWrites(ctx context.Context, repo CleanupRepository) {
	s.mu.Lock()
	refs := make([]string, 0, len(s.gates))
	for ref := range s.gates {
		refs = append(refs, ref)
	}
	s.mu.Unlock()
	for _, ref := range refs {
		if ctx.Err() != nil {
			return
		}
		gate, unlock := s.lockPrincipal(ref)
		if gate.ending != nil && errors.Is(s.endLocked(ctx, gate, *gate.ending), ErrInvalidSession) {
			gate.ending = nil
		}
		for id, handle := range gate.unrecorded {
			if repo.FinishPrincipalOpen(ctx, id, handle) == nil {
				delete(gate.unrecorded, id)
			}
		}
		unlock()
	}
}

func (s *Sessions) ProcessCleanup(ctx context.Context, repo CleanupRepository, adapter CleanupAdapter) error {
	jobs, err := repo.DuePrincipalCleanup(ctx, s.now(), lifecycleBatch)
	if err != nil {
		return ErrUnavailable
	}
	for _, job := range jobs {
		if err := ctx.Err(); err != nil {
			return err
		}
		// A due row can become visible as soon as the local transaction commits.
		// Cross the same gate to wait for local stream and open cancellation.
		_, unlock := s.lockPrincipal(job.PrincipalRef)
		unlock()
		callCtx, cancel := context.WithTimeout(ctx, principalCallTime)
		reason, err := adapter.CleanupPrincipal(callCtx, job)
		cancel()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		now := s.now()
		var next time.Time
		var failure string
		if err != nil {
			reason = ""
			delay := min(time.Second<<min(job.Attempts, 6), time.Minute)
			next = now.Add(delay)
			failure = "tool_cleanup_unacknowledged"
		}
		if err := repo.RecordPrincipalCleanup(ctx, job, now, next, failure, reason); err != nil {
			return ErrUnavailable
		}
	}
	return nil
}

// RunLifecycle owns the idle sweeper and the serial cleanup worker. The host
// sweeps once before admitting requests and joins this method before store close.
func (s *Sessions) RunLifecycle(ctx context.Context, repo CleanupRepository, adapter CleanupAdapter) {
	interval := s.tickInterval()
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for ctx.Err() == nil {
			_ = s.ProcessCleanup(ctx, repo, adapter)
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			<-done
			return
		case <-ticker.C:
			s.retryLifecycleWrites(ctx, repo)
			_ = s.SweepExpired(ctx)
		}
	}
}
