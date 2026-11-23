package push

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"time"
)

var ErrNotFound = errors.New("push registration unavailable")

// Signal is validated provider metadata, never card text or answer material.
type Signal struct {
	Source, ID, Kind, Cursor, CursorDomain string
}

type Job struct {
	ID           int64
	Subscription Subscription
	Payload      Payload
	BindingID    string
}

type Repository interface {
	VAPID(context.Context) ([]byte, error)
	Subscription(context.Context, string, string) (Subscription, error)
	Subscribe(context.Context, Subscription) (Subscription, error)
	Unsubscribe(context.Context, string, string, string) error
	QueueTest(context.Context, string, string, string, string) error
	Claim(context.Context) (Job, bool, error)
	Current(context.Context, Job) (bool, error)
	Finish(context.Context, Job, Delivery) error
}

type Status struct {
	PublicKey      []byte
	SubscriptionID string
}

type Service struct {
	repo    Repository
	sender  *HTTPSender
	public  []byte
	viewed  func(string, string) bool
	wake    chan struct{}
	mu      sync.Mutex
	running bool
}

func NewService(ctx context.Context, repo Repository, transport http.RoundTripper, viewed func(string, string) bool) (*Service, error) {
	if repo == nil {
		return nil, ErrUnavailable
	}
	private, err := repo.VAPID(ctx)
	if err != nil {
		return nil, ErrUnavailable
	}
	defer clear(private)
	public, err := PublicKey(private)
	if err != nil {
		return nil, ErrUnavailable
	}
	sender, err := NewHTTPSender(private, transport)
	if err != nil {
		return nil, err
	}
	return &Service{repo: repo, sender: sender, public: public, viewed: viewed, wake: make(chan struct{}, 1)}, nil
}

func (s *Service) Status(ctx context.Context, subject, digest string) (Status, error) {
	sub, err := s.repo.Subscription(ctx, subject, digest)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return Status{}, ErrUnavailable
	}
	return Status{PublicKey: append([]byte(nil), s.public...), SubscriptionID: sub.ID}, nil
}
func (s *Service) Subscribe(ctx context.Context, sub Subscription) (string, error) {
	if _, err := Endpoint(sub.Endpoint); err != nil || !ValidKeys(sub.Public, sub.Auth) {
		return "", ErrInvalid
	}
	saved, err := s.repo.Subscribe(ctx, sub)
	if err != nil {
		return "", err
	}
	return saved.ID, nil
}
func (s *Service) Unsubscribe(ctx context.Context, subject, digest, id string) error {
	return s.repo.Unsubscribe(ctx, subject, digest, id)
}
func (s *Service) SendTest(ctx context.Context, subject, digest, id, session string) error {
	if !ValidSession(session) {
		return ErrInvalid
	}
	if err := s.repo.QueueTest(ctx, subject, digest, id, session); err != nil {
		return err
	}
	s.Notify()
	return nil
}

// Close is called only after Run joins, or when startup fails before Run.
func (s *Service) Close() { s.sender.Close() }

// SetSubject configures the trusted RFC 8292 VAPID sub claim used for delivery.
func (s *Service) SetSubject(subject string) { s.sender.SetSubject(subject) }

func (s *Service) Notify() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// Run has one host-owned worker. Durable claims are consumed before network I/O;
// a crash or lost response cannot cause an automatic resend. Queued work that
// was never claimed remains deliverable. No actor/Hub/SQLite lock spans HTTP.
func (s *Service) Run(ctx context.Context) {
	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return
	}
	s.running = true
	s.mu.Unlock()
	defer s.sender.Close()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.wake:
		case <-ticker.C:
		}
		// Bounded batches give cancellation and current auth/focus a fresh check.
		for n := 0; n < 32; n++ {
			if ctx.Err() != nil {
				return
			}
			job, ok, err := s.repo.Claim(ctx)
			if err != nil || !ok {
				break
			}
			current, err := s.repo.Current(ctx, job)
			result := Unknown
			if err == nil {
				result = Discarded
				if current {
					result = Suppressed
					if s.viewed == nil || !s.viewed(job.Subscription.Subject, job.Payload.Session) {
						result, _ = s.sender.Send(ctx, job.Subscription, job.Payload)
					}
				}
			}
			// A canceled HTTP call remains conservatively delivery_unknown.
			if ctx.Err() != nil {
				return
			}
			_ = s.repo.Finish(ctx, job, result)
		}
	}
}
