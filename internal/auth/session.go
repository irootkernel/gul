package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"
	"time"
)

const (
	SessionLifetime = 7 * 24 * time.Hour
	StepUpLifetime  = 5 * time.Minute
)

var (
	ErrInvalidSession  = errors.New("Gul session is unavailable")
	ErrSessionCapacity = fmt.Errorf("session binding capacity exceeded: %w", ErrUnavailable)
)

type SessionIdentity struct {
	SessionID    string
	PrincipalRef string
}

type Device struct {
	Label  string
	Origin string
}

type Session struct {
	SessionIdentity
	SubjectID   string
	Device      Device
	CreatedAt   time.Time
	ExpiresAt   time.Time
	StepUpAt    time.Time
	StepUpUntil time.Time
	StepUpValid bool
}

type DeviceSession struct {
	SessionID string
	Device    Device
	CreatedAt time.Time
	ExpiresAt time.Time
	EndedAt   time.Time
	EndReason EndReason
	Active    bool
	Current   bool
}

type EndReason string

const (
	EndLogout   EndReason = "logout"
	EndReplaced EndReason = "replaced"
	EndRevoked  EndReason = "revoked"
	EndExpired  EndReason = "expired"
)

// SessionRepository retains bearer digests and requires the sole saved
// password account on lookup. A missing or inactive session returns ErrInvalidSession.
type SessionRepository interface {
	IssueSession(context.Context, string, Session) error
	LookupSession(context.Context, string, time.Time) (Session, error)
	LookupSessionIdentity(context.Context, string) (SessionIdentity, error)
	ListDeviceSessions(context.Context, string, time.Time) ([]DeviceSession, error)
	LookupDeviceSession(context.Context, string, string) (SessionIdentity, error)
	GrantStepUp(context.Context, string, time.Time, time.Time) error
	EndSession(context.Context, SessionIdentity, string, EndReason, time.Time) error
	ExpiredSessions(context.Context, time.Time, int) ([]SessionIdentity, error)
}

type Credentials struct {
	Token   string
	CSRF    string
	Session Session
}

type sessionBinding struct {
	owner   *Sessions
	digest  string
	session Session
}

type sessionContextKey struct{}

// Sessions owns bearer creation and request cancellation. Hosts share one
// instance with all handlers and authorization ports.
type Sessions struct {
	repository         SessionRepository
	now                func() time.Time
	mu                 sync.Mutex
	active             map[*sessionBinding]context.CancelFunc
	gates              map[string]*principalGate
	streamPollInterval time.Duration
	lifecycleInterval  time.Duration
}

func (s *Sessions) pollInterval() time.Duration {
	if s.streamPollInterval <= 0 {
		return 250 * time.Millisecond
	}
	return s.streamPollInterval
}

func (s *Sessions) tickInterval() time.Duration {
	if s.lifecycleInterval <= 0 {
		return time.Second
	}
	return s.lifecycleInterval
}

func NewSessions(repository SessionRepository) *Sessions {
	return NewSessionsWithClock(repository, time.Now)
}

func NewSessionsWithClock(repository SessionRepository, now func() time.Time) *Sessions {
	return &Sessions{repository: repository, now: now, active: make(map[*sessionBinding]context.CancelFunc), gates: make(map[string]*principalGate)}
}

func NewSecret() string {
	value := make([]byte, 32)
	rand.Read(value)
	defer clear(value)
	return base64.RawURLEncoding.EncodeToString(value)
}

func ValidSecret(token string) bool {
	if len(token) != 43 {
		return false
	}
	value, err := base64.RawURLEncoding.Strict().DecodeString(token)
	return err == nil && len(value) == 32 && base64.RawURLEncoding.EncodeToString(value) == token
}

func SecretDigest(token string) string {
	digest := sha256.Sum256([]byte(token))
	return hex.EncodeToString(digest[:])
}

// CSRFToken is domain-separated from the bearer and cannot authenticate a call.
// Only a same-origin session read exposes it to JavaScript.
func CSRFToken(token string) string {
	digest := sha256.Sum256([]byte("gul.csrf/v1\x00" + token))
	return base64.RawURLEncoding.EncodeToString(digest[:])
}

func (s *Sessions) Issue(ctx context.Context, subject string) (Credentials, error) {
	return s.IssueDevice(ctx, subject, Device{})
}

func (s *Sessions) IssueDevice(ctx context.Context, subject string, device Device) (Credentials, error) {
	if s == nil || s.repository == nil || subject == "" {
		return Credentials{}, ErrUnavailable
	}
	var id, ref [16]byte
	rand.Read(id[:])
	rand.Read(ref[:])
	now := s.now().UTC()
	result := Credentials{Token: NewSecret(), Session: Session{
		SessionIdentity: SessionIdentity{
			SessionID: hex.EncodeToString(id[:]), PrincipalRef: "gul-session:" + base64.RawURLEncoding.EncodeToString(ref[:]),
		},
		SubjectID: subject, Device: device, CreatedAt: now, ExpiresAt: now.Add(SessionLifetime),
	}}
	result.CSRF = CSRFToken(result.Token)
	if err := s.repository.IssueSession(ctx, SecretDigest(result.Token), result.Session); err != nil {
		return Credentials{}, ErrUnavailable
	}
	return result, nil
}

func (s *Sessions) lookup(ctx context.Context, digest string) (Session, error) {
	if s == nil || s.repository == nil {
		return Session{}, ErrUnavailable
	}
	result, err := s.repository.LookupSession(ctx, digest, s.now())
	if err != nil {
		return Session{}, sessionError(err)
	}
	now := s.now()
	if !now.Before(result.ExpiresAt) {
		return Session{}, ErrInvalidSession
	}
	if result.SubjectID == "" || result.SessionID == "" || result.PrincipalRef == "" {
		return Session{}, ErrUnavailable
	}
	result.StepUpValid = !result.StepUpAt.IsZero() && now.Before(result.StepUpUntil)
	return result, nil
}

func sessionError(err error) error {
	if errors.Is(err, ErrInvalidSession) {
		return ErrInvalidSession
	}
	return ErrUnavailable
}

func (s *Sessions) Inspect(ctx context.Context, token string) (Session, error) {
	if !ValidSecret(token) {
		return Session{}, ErrInvalidSession
	}
	digest := SecretDigest(token)
	row, err := s.lookup(ctx, digest)
	if err != nil {
		return Session{}, err
	}
	gate, unlock := s.lockPrincipal(row.PrincipalRef)
	defer unlock()
	return s.currentLocked(ctx, digest, row, gate)
}

// Bind bounds calls by session expiry. Streams also observe durable
// revocation every 250ms, including revocation through another repository.
func (s *Sessions) Bind(ctx context.Context, token string, stream bool) (context.Context, func(), error) {
	if !ValidSecret(token) {
		return nil, nil, ErrInvalidSession
	}
	return s.bind(ctx, SecretDigest(token), SessionIdentity{}, stream)
}

// SessionGrant is an in-process reference to an already authenticated session.
// Its private fields carry no raw cookie token.
type SessionGrant struct {
	owner    *Sessions
	digest   string
	identity SessionIdentity
}

func (s *Sessions) Grant(ctx context.Context) (SessionGrant, error) {
	binding, err := s.binding(ctx)
	if err != nil {
		return SessionGrant{}, err
	}
	session, err := s.Current(ctx)
	if err != nil {
		return SessionGrant{}, err
	}
	return SessionGrant{s, binding.digest, session.SessionIdentity}, nil
}

func (s *Sessions) BindGrant(ctx context.Context, grant SessionGrant, stream bool) (context.Context, func(), error) {
	if grant.owner != s {
		return nil, nil, ErrInvalidSession
	}
	return s.bind(ctx, grant.digest, grant.identity, stream)
}

func (s *Sessions) bind(ctx context.Context, digest string, expected SessionIdentity, stream bool) (context.Context, func(), error) {
	session, err := s.lookup(ctx, digest)
	if err != nil {
		return nil, nil, err
	}
	if expected != (SessionIdentity{}) && session.SessionIdentity != expected {
		return nil, nil, ErrInvalidSession
	}
	gate, unlock := s.lockPrincipal(session.PrincipalRef)
	defer unlock()
	session, err = s.currentLocked(ctx, digest, session, gate)
	if err != nil {
		return nil, nil, err
	}
	binding := &sessionBinding{owner: s, digest: digest, session: session}
	bound, cancel := context.WithTimeout(ctx, session.ExpiresAt.Sub(s.now()))
	s.mu.Lock()
	if len(s.active) >= 128 {
		s.mu.Unlock()
		cancel()
		return nil, nil, ErrSessionCapacity
	}
	s.active[binding] = cancel
	s.mu.Unlock()
	cleanup := func() { cancel(); s.mu.Lock(); delete(s.active, binding); s.mu.Unlock() }
	bound = context.WithValue(bound, sessionContextKey{}, binding)
	if stream {
		go func() {
			ticker := time.NewTicker(s.pollInterval())
			defer ticker.Stop()
			for {
				select {
				case <-bound.Done():
					return
				case <-ticker.C:
					if _, err := s.Current(bound); err != nil {
						cancel()
						return
					}
				}
			}
		}()
	}
	return bound, cleanup, nil
}

func (s *Sessions) binding(ctx context.Context) (*sessionBinding, error) {
	binding, ok := ctx.Value(sessionContextKey{}).(*sessionBinding)
	if ctx.Err() != nil || !ok || binding.owner != s {
		return nil, ErrInvalidSession
	}
	return binding, nil
}

func (s *Sessions) Current(ctx context.Context) (Session, error) {
	binding, err := s.binding(ctx)
	if err != nil {
		return Session{}, err
	}
	gate, unlock := s.lockPrincipal(binding.session.PrincipalRef)
	defer unlock()
	return s.currentLocked(ctx, binding.digest, binding.session, gate)
}

// WithCurrent serializes a local dispatch handoff with principal revocation.
// The callback must be bounded and must not call back into Sessions.
func (s *Sessions) WithCurrent(ctx context.Context, handoff func(Session)) error {
	binding, err := s.binding(ctx)
	if err != nil {
		return err
	}
	gate, unlock := s.lockPrincipal(binding.session.PrincipalRef)
	defer unlock()
	current, err := s.currentLocked(ctx, binding.digest, binding.session, gate)
	if err == nil {
		handoff(current)
	}
	return err
}

// StepUpStillValid checks a captured grant against the session clock. A
// dispatch callback can use it while WithCurrent holds the principal gate.
func (s *Sessions) StepUpStillValid(session Session) bool {
	return session.StepUpValid && s.now().Before(session.StepUpUntil)
}

func (s *Sessions) currentLocked(ctx context.Context, digest string, original Session, gate *principalGate) (Session, error) {
	if ctx.Err() != nil || gate.ending != nil {
		return Session{}, ErrInvalidSession
	}
	current, err := s.lookup(ctx, digest)
	if err != nil {
		return Session{}, err
	}
	if current.SessionIdentity != original.SessionIdentity || current.SubjectID != original.SubjectID {
		return Session{}, ErrInvalidSession
	}
	return current, nil
}

// StepUp grants a new window only to the session that requested password
// verification. The repository guards the write with the active predicate.
func (s *Sessions) StepUp(ctx context.Context, verify func(context.Context) (string, error)) (Session, error) {
	binding, err := s.binding(ctx)
	if err != nil {
		return Session{}, err
	}
	if _, err := s.Current(ctx); err != nil {
		return Session{}, err
	}
	subject, err := verify(ctx)
	if err != nil {
		return Session{}, err
	}
	if subject != binding.session.SubjectID {
		return Session{}, ErrInvalidSession
	}
	gate, unlock := s.lockPrincipal(binding.session.PrincipalRef)
	defer unlock()
	current, err := s.currentLocked(ctx, binding.digest, binding.session, gate)
	if err != nil {
		return Session{}, err
	}
	now := s.now().UTC()
	until := now.Add(StepUpLifetime)
	if err := s.repository.GrantStepUp(ctx, current.SessionID, now, until); err != nil {
		return Session{}, sessionError(err)
	}
	current.StepUpAt, current.StepUpUntil, current.StepUpValid = now, until, true
	return current, nil
}

func (s *Sessions) ListDeviceSessions(ctx context.Context) ([]DeviceSession, error) {
	current, err := s.Current(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.repository.ListDeviceSessions(ctx, current.SubjectID, s.now())
	if err != nil {
		return nil, ErrUnavailable
	}
	for i := range rows {
		rows[i].Current = rows[i].SessionID == current.SessionID
	}
	return rows, nil
}

func (s *Sessions) RevokeDeviceSession(ctx context.Context, sessionID string) (bool, error) {
	current, err := s.Current(ctx)
	if err != nil {
		return false, err
	}
	id, err := s.repository.LookupDeviceSession(ctx, current.SubjectID, sessionID)
	if err != nil {
		return false, sessionError(err)
	}
	err = s.end(ctx, id, current.SessionID, EndRevoked)
	return err == nil && id.SessionID == current.SessionID, err
}

func (s *Sessions) Revoke(ctx context.Context, token string) error {
	return s.endToken(ctx, token, EndLogout)
}

func (s *Sessions) Replace(ctx context.Context, token string) error {
	return s.endToken(ctx, token, EndReplaced)
}

func (s *Sessions) endToken(ctx context.Context, token string, reason EndReason) error {
	if s == nil || s.repository == nil {
		return ErrUnavailable
	}
	if !ValidSecret(token) {
		return ErrInvalidSession
	}
	id, err := s.repository.LookupSessionIdentity(ctx, SecretDigest(token))
	if errors.Is(err, ErrInvalidSession) {
		return nil
	}
	if err != nil {
		return ErrUnavailable
	}
	return s.end(ctx, id, "", reason)
}
