package auth

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type sessionMemory struct {
	SessionRepository
	mu      sync.Mutex
	rows    map[string]Session
	failure error
}

func (r *sessionMemory) IssueSession(_ context.Context, digest string, session Session) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.failure != nil {
		return r.failure
	}
	r.rows[digest] = session
	return nil
}
func (r *sessionMemory) LookupSession(_ context.Context, digest string, now time.Time) (Session, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.failure != nil {
		return Session{}, r.failure
	}
	row, ok := r.rows[digest]
	if !ok || !now.Before(row.ExpiresAt) {
		return Session{}, ErrInvalidSession
	}
	return row, nil
}
func (r *sessionMemory) LookupSessionIdentity(_ context.Context, digest string) (SessionIdentity, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.failure != nil {
		return SessionIdentity{}, r.failure
	}
	row, ok := r.rows[digest]
	if !ok {
		return SessionIdentity{}, ErrInvalidSession
	}
	return row.SessionIdentity, nil
}
func (r *sessionMemory) EndSession(_ context.Context, id SessionIdentity, _ string, _ EndReason, _ time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.failure != nil {
		return r.failure
	}
	for digest, row := range r.rows {
		if row.SessionIdentity == id {
			delete(r.rows, digest)
			break
		}
	}
	return nil
}
func (r *sessionMemory) GrantStepUp(_ context.Context, id string, at, until time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for digest, row := range r.rows {
		if row.SessionID == id && at.Before(row.ExpiresAt) {
			row.StepUpAt, row.StepUpUntil = at, until
			r.rows[digest] = row
			return nil
		}
	}
	return ErrInvalidSession
}

func TestSessionCreationExpiryAndContextAuthority(t *testing.T) {
	r := &sessionMemory{rows: make(map[string]Session)}
	at := time.Now()
	s := NewSessionsWithClock(r, func() time.Time { return at })
	first, err := s.Issue(t.Context(), "saved-owner")
	if err != nil || !ValidSecret(first.Token) || first.CSRF == first.Token || first.Session.ExpiresAt.Sub(at) != SessionLifetime {
		t.Fatal("invalid session issuance", err)
	}
	second, err := s.Issue(t.Context(), "saved-owner")
	if err != nil || first.Token == second.Token {
		t.Fatal("session tokens reused", err)
	}
	if _, ok := r.rows[first.Token]; ok {
		t.Fatal("bearer persisted")
	}
	if row := r.rows[SecretDigest(first.Token)]; row != first.Session {
		t.Fatal("digest storage differs")
	}
	bound, release, err := s.Bind(t.Context(), first.Token, false)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if current, err := s.Current(bound); err != nil || current.SubjectID != "saved-owner" {
		t.Fatal("context subject", err)
	}
	if _, err := NewSessions(r).Current(bound); !errors.Is(err, ErrInvalidSession) {
		t.Fatal("foreign manager trusted", err)
	}
	if _, err := s.Current(t.Context()); !errors.Is(err, ErrInvalidSession) {
		t.Fatal("unbound context trusted", err)
	}
	at = at.Add(SessionLifetime)
	if _, err := s.Inspect(t.Context(), first.Token); !errors.Is(err, ErrInvalidSession) {
		t.Fatal("expired session trusted", err)
	}
	if _, err := s.Inspect(t.Context(), first.CSRF); !errors.Is(err, ErrInvalidSession) {
		t.Fatal("CSRF authenticated", err)
	}
}

func TestSessionRevocationCancelsAndObservesDurableChanges(t *testing.T) {
	for _, kind := range []string{"same-manager", "other-manager", "expiry", "dependency-failure"} {
		t.Run(kind, func(t *testing.T) {
			r := &sessionMemory{rows: make(map[string]Session)}
			s := NewSessions(r)
			credentials, err := s.Issue(t.Context(), "owner")
			if err != nil {
				t.Fatal(err)
			}
			bound, release, err := s.Bind(t.Context(), credentials.Token, true)
			if err != nil {
				t.Fatal(err)
			}
			defer release()
			switch kind {
			case "same-manager":
				err = s.Revoke(t.Context(), credentials.Token)
			case "other-manager":
				err = NewSessions(r).Revoke(t.Context(), credentials.Token)
			case "expiry":
				r.mu.Lock()
				row := r.rows[SecretDigest(credentials.Token)]
				row.ExpiresAt = time.Now().Add(-time.Second)
				r.rows[SecretDigest(credentials.Token)] = row
				r.mu.Unlock()
			case "dependency-failure":
				r.mu.Lock()
				r.failure = errors.New("private detail")
				r.mu.Unlock()
			}
			if err != nil {
				t.Fatal(err)
			}
			select {
			case <-bound.Done():
			case <-time.After(time.Second):
				t.Fatal("live request survived revocation")
			}
			if _, err := s.Current(bound); err == nil {
				t.Fatal("cancelled principal survived")
			}
		})
	}
}

func TestSessionFailuresAndBoundedRequests(t *testing.T) {
	r := &sessionMemory{rows: make(map[string]Session)}
	s := NewSessions(r)
	for _, token := range []string{"", NewSecret() + "=", "invalid", NewSecret()} {
		if _, err := s.Inspect(t.Context(), token); !errors.Is(err, ErrInvalidSession) {
			t.Fatal(err)
		}
	}
	credentials, err := s.Issue(t.Context(), "owner")
	if err != nil {
		t.Fatal(err)
	}
	var releases []func()
	defer func() {
		for _, release := range releases {
			release()
		}
	}()
	for range 128 {
		_, release, err := s.Bind(t.Context(), credentials.Token, false)
		if err != nil {
			t.Fatal(err)
		}
		releases = append(releases, release)
	}
	if _, _, err := s.Bind(t.Context(), credentials.Token, false); !errors.Is(err, ErrSessionCapacity) || !errors.Is(err, ErrUnavailable) {
		t.Fatal("unbounded active calls", err)
	}
	r.failure = errors.New("private dependency")
	if _, err := s.Issue(t.Context(), "owner"); err != ErrUnavailable {
		t.Fatal("issue error escaped", err)
	}
	if _, err := s.Inspect(t.Context(), credentials.Token); err != ErrUnavailable {
		t.Fatal("lookup error escaped", err)
	}
	if err := s.Revoke(t.Context(), credentials.Token); err != ErrUnavailable {
		t.Fatal("revoke error escaped", err)
	}
}

func TestStepUpWindowAndImmutableStreamBinding(t *testing.T) {
	repo := &sessionMemory{rows: make(map[string]Session)}
	start := time.Now().UTC()
	var elapsed atomic.Int64
	s := NewSessionsWithClock(repo, func() time.Time { return start.Add(time.Duration(elapsed.Load())) })
	first, err := s.Issue(t.Context(), "owner")
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.Issue(t.Context(), "owner")
	if err != nil || first.Session.SessionIdentity == second.Session.SessionIdentity {
		t.Fatal("device identities", err)
	}
	bound, release, err := s.Bind(t.Context(), first.Token, true)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	check := func(want bool) {
		t.Helper()
		session, err := s.Current(bound)
		if err != nil || session.StepUpValid != want || session.PrincipalRef != first.Session.PrincipalRef {
			t.Fatalf("current session grant = %v, want %v, err = %v", session.StepUpValid, want, err)
		}
	}
	check(false)
	if _, err := s.StepUp(bound, func(context.Context) (string, error) { return "", ErrInvalidCredentials }); err != ErrInvalidCredentials {
		t.Fatal("incorrect password granted", err)
	}
	check(false)
	if _, err := s.StepUp(bound, func(context.Context) (string, error) { return "foreign", nil }); err != ErrInvalidSession {
		t.Fatal("foreign password subject granted", err)
	}
	grant, err := s.StepUp(bound, func(context.Context) (string, error) { return "owner", nil })
	if err != nil || !grant.StepUpAt.Equal(start) || grant.StepUpUntil.Sub(grant.StepUpAt) != StepUpLifetime {
		t.Fatal("grant timestamps", err)
	}
	if other, err := s.Inspect(t.Context(), second.Token); err != nil || other.StepUpValid || !other.StepUpAt.IsZero() {
		t.Fatal("cross-device grant", err)
	}
	elapsed.Store(int64(StepUpLifetime - time.Nanosecond))
	check(true)
	elapsed.Store(int64(StepUpLifetime))
	check(false)
	elapsed.Add(1)
	check(false)

	entered, verified := make(chan struct{}), make(chan struct{})
	result := make(chan error, 1)
	go func() {
		_, err := s.StepUp(bound, func(context.Context) (string, error) {
			close(entered)
			<-verified
			return "owner", nil
		})
		result <- err
	}()
	<-entered
	if err := s.Revoke(t.Context(), first.Token); err != nil {
		t.Error(err)
	}
	close(verified)
	if err := <-result; err != ErrInvalidSession {
		t.Fatal("revocation during password verification allowed a grant", err)
	}
}
