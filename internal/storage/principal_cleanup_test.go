package storage

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/auth"
)

type cleanupFunc func(context.Context, auth.CleanupJob) (string, error)

func (f cleanupFunc) CleanupPrincipal(ctx context.Context, job auth.CleanupJob) (string, error) {
	return f(ctx, job)
}

func TestPrincipalCleanupWaitsForOpenAndRetriesAfterRestart(t *testing.T) {
	store, path := openTestStore(t)
	ctx := t.Context()
	now := time.Now().UTC()
	clock := func() time.Time { return now }
	subject := provisionPassword(t, store, []byte("saved browser password"))
	s := auth.NewSessionsWithClock(store.Auth(), clock)
	creds, err := s.Issue(ctx, subject)
	if err != nil {
		t.Fatal(err)
	}
	seedDevicePush(t, store.writer, subject, "racing-device", auth.SecretDigest(creds.Token))
	bound, release, err := s.Bind(ctx, creds.Token, false)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	target := auth.CleanupTarget{ToolID: "haeryong", EndpointID: "endpoint", PinID: "pin", InstanceID: "instance"}
	if err := s.OpenPrincipal(bound, store.Auth(), target, true, time.Minute,
		func(context.Context, string) (string, error) { return "earlier-handle", nil },
		func(string) error { return nil }); err != nil {
		t.Fatal(err)
	}
	entered, cancelled, finish := make(chan struct{}), make(chan struct{}), make(chan struct{})
	defer func() {
		select {
		case <-finish:
		default:
			close(finish)
		}
	}()
	openResult := make(chan error, 1)
	go func() {
		openResult <- s.OpenPrincipal(bound, store.Auth(), target, true, time.Minute,
			func(openCtx context.Context, principal string) (string, error) {
				if principal != creds.Session.PrincipalRef {
					t.Error("wrong principal")
				}
				close(entered)
				<-openCtx.Done()
				close(cancelled)
				<-finish
				return "late-handle", nil
			}, func(string) error {
				t.Error("late handle was published")
				return nil
			})
	}()
	select {
	case <-entered:
	case err := <-openResult:
		t.Fatal("open did not dispatch", err)
	}
	if err := s.Replace(ctx, creds.Token); err != nil {
		t.Fatal(err)
	}
	<-cancelled
	if bound.Err() == nil {
		t.Fatal("local binding survived")
	}
	assertRowCount(t, store, "push_subscriptions", 0)
	assertRowCount(t, store, "push_deliveries", 0)
	noCall := cleanupFunc(func(context.Context, auth.CleanupJob) (string, error) {
		t.Error("cleanup ran before the racing open settled or before retry was due")
		return "", nil
	})
	if err := s.ProcessCleanup(ctx, store.Auth(), noCall); err != nil {
		t.Fatal(err)
	}
	close(finish)
	if err := <-openResult; !errors.Is(err, auth.ErrInvalidSession) {
		t.Fatal("racing open retained authority", err)
	}
	calls := 0
	exp := cleanupFunc(func(_ context.Context, job auth.CleanupJob) (string, error) {
		if job.PrincipalRef != creds.Session.PrincipalRef || job.Target != target || job.Mode != auth.CleanupPrincipalEnd ||
			job.Attempts != calls {
			t.Errorf("wrong cleanup job: %+v", job)
		}
		calls++
		if calls == 1 {
			return "", errors.New("fixture tool offline")
		}
		return "", nil
	})
	if err := s.ProcessCleanup(ctx, store.Auth(), exp); err != nil || calls != 1 {
		t.Fatal("initial attempt", calls, err)
	}
	var next, lastError string
	if err := store.reader.QueryRowContext(ctx, "SELECT next_attempt_at,last_error FROM principal_cleanup_jobs WHERE job_id=1").
		Scan(&next, &lastError); err != nil || next != timestamp(now.Add(time.Second)) || lastError != "tool_cleanup_unacknowledged" {
		t.Fatal("retry state was not recorded", next, lastError, err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenWithClock(ctx, path, clock)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	resumed := auth.NewSessionsWithClock(reopened.Auth(), clock)
	now = now.Add(time.Second - time.Nanosecond)
	if err := resumed.ProcessCleanup(ctx, reopened.Auth(), noCall); err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Nanosecond)
	if err := resumed.ProcessCleanup(ctx, reopened.Auth(), exp); err != nil || calls != 2 {
		t.Fatal("restart did not retry and acknowledge", calls, err)
	}
	var complete int
	if err := reopened.reader.QueryRowContext(ctx, "SELECT count(*) FROM principal_cleanup_jobs WHERE status='done' AND attempts=2").
		Scan(&complete); err != nil || complete != 2 {
		t.Fatal("bulk cleanup did not settle both opens", complete, err)
	}
}

func TestPrincipalCleanupClosesHandlesAndSettlesLostResponseByLease(t *testing.T) {
	store, _ := openTestStore(t)
	ctx := t.Context()
	now := time.Now().UTC()
	s := auth.NewSessionsWithClock(store.Auth(), func() time.Time { return now })
	subject := provisionPassword(t, store, []byte("saved browser password"))
	creds, err := s.Issue(ctx, subject)
	if err != nil {
		t.Fatal(err)
	}
	bound, release, err := s.Bind(ctx, creds.Token, false)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	target := auth.CleanupTarget{ToolID: "haeryong", EndpointID: "endpoint", PinID: "pin", InstanceID: "instance"}
	const lease = 30 * time.Second
	for _, handle := range []string{"first", "second"} {
		if err := s.OpenPrincipal(bound, store.Auth(), target, false, lease,
			func(context.Context, string) (string, error) { return handle, nil },
			func(got string) error {
				var saved string
				err := store.reader.QueryRowContext(ctx, "SELECT handle_id FROM principal_cleanup_jobs WHERE handle_id=? AND cleanup_mode='close'", got).Scan(&saved)
				if err != nil || saved != handle {
					t.Fatal("handle published before journal write", err)
				}
				return nil
			}); err != nil {
			t.Fatal(err)
		}
	}
	lost := errors.New("lost open response")
	if err := s.OpenPrincipal(bound, store.Auth(), target, false, lease,
		func(context.Context, string) (string, error) { return "", lost },
		func(string) error { t.Error("lost response published"); return nil }); !errors.Is(err, lost) {
		t.Fatal(err)
	}
	if err := s.Revoke(ctx, creds.Token); err != nil {
		t.Fatal(err)
	}
	calls := make(map[string]int)
	adapter := cleanupFunc(func(_ context.Context, job auth.CleanupJob) (string, error) {
		calls[job.HandleID]++
		switch job.HandleID {
		case "":
			if job.Mode != auth.CleanupLease {
				t.Error("unknown handle was not assigned to its lease")
			}
		case "second":
			return "registration_removed", nil
		case "first":
			if job.Mode != auth.CleanupClose {
				t.Error("known handle was not closed individually")
			}
		}
		return "", nil
	})
	if err := s.ProcessCleanup(ctx, store.Auth(), adapter); err != nil || calls["first"] != 1 || calls["second"] != 1 || calls[""] != 0 {
		t.Fatal("cleanup modes before lease end", calls, err)
	}
	var due string
	if err := store.reader.QueryRowContext(ctx, "SELECT lease_until FROM principal_cleanup_jobs WHERE cleanup_mode='lease'").Scan(&due); err != nil {
		t.Fatal(err)
	}
	leaseEnd, err := time.Parse(time.RFC3339Nano, due)
	if err != nil || leaseEnd.Before(now.Add(lease)) {
		t.Fatal("invalid conservative lease deadline", due, err)
	}
	now = leaseEnd.Add(-time.Nanosecond)
	if err := s.ProcessCleanup(ctx, store.Auth(), adapter); err != nil || calls[""] != 0 {
		t.Fatal("lease settled too early", calls, err)
	}
	now = leaseEnd
	if err := s.ProcessCleanup(ctx, store.Auth(), adapter); err != nil || calls[""] != 1 {
		t.Fatal("lease did not settle at expiry", calls, err)
	}
	var records int
	if err := store.reader.QueryRowContext(ctx, `SELECT count(*) FROM principal_cleanup_jobs WHERE
(status='done' AND terminal_reason='tool_lease_expired') OR (status='abandoned' AND terminal_reason='registration_removed')`).
		Scan(&records); err != nil || records != 2 {
		t.Fatal("terminal reasons unavailable", records, err)
	}
}

func TestIdleExpiryResumesInterruptedOpenAfterRestart(t *testing.T) {
	store, path := openTestStore(t)
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	start := time.Now().UTC()
	var elapsed atomic.Int64
	clock := func() time.Time { return start.Add(time.Duration(elapsed.Load())) }
	subject := provisionPassword(t, store, []byte("saved browser password"))
	s := auth.NewSessionsWithClock(store.Auth(), clock)
	creds, err := s.Issue(ctx, subject)
	if err != nil {
		t.Fatal(err)
	}
	seedDevicePush(t, store.writer, subject, "idle-device", auth.SecretDigest(creds.Token))
	target := auth.CleanupTarget{ToolID: "haeryong", EndpointID: "endpoint", PinID: "pin", InstanceID: "instance"}
	if _, err := store.Auth().BeginPrincipalOpen(ctx, creds.Session.PrincipalRef, target, auth.CleanupLease, start, start.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	// The process exited after writing its attempt, before confirming a handle.
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenWithClock(ctx, path, clock)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	resumed := auth.NewSessionsWithClock(reopened.Auth(), clock)
	elapsed.Store(int64(auth.SessionLifetime - time.Nanosecond))
	if err := resumed.SweepExpired(ctx); err != nil {
		t.Fatal(err)
	}
	assertRowCount(t, reopened, "push_subscriptions", 1)
	jobs := make(chan auth.CleanupJob, 1)
	adapter := cleanupFunc(func(_ context.Context, job auth.CleanupJob) (string, error) {
		jobs <- job
		return "", nil
	})
	workerCtx, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		resumed.RunLifecycle(workerCtx, reopened.Auth(), adapter)
	}()
	defer func() { stop(); <-done }()
	elapsed.Add(1)
	select {
	case job := <-jobs:
		if job.Mode != auth.CleanupLease || job.HandleID != "" || job.PrincipalRef != creds.Session.PrincipalRef {
			t.Fatal("interrupted open did not resume on its lease", job)
		}
	case <-ctx.Done():
		t.Fatal("idle expiry never reached cleanup")
	}
	rows, err := reopened.Auth().ListDeviceSessions(ctx, subject, clock())
	if err != nil || len(rows) != 1 || rows[0].Active || rows[0].EndReason != auth.EndExpired ||
		!rows[0].EndedAt.Equal(creds.Session.ExpiresAt) {
		t.Fatal("idle sweep did not persist exact expiry", rows, err)
	}
	assertRowCount(t, reopened, "push_subscriptions", 0)
	assertRowCount(t, reopened, "push_deliveries", 0)
}

func TestPrincipalEndAcknowledgementKeepsUnconfirmedLeaseAcrossRestart(t *testing.T) {
	for _, interrupted := range []bool{false, true} {
		name := "timeout"
		if interrupted {
			name = "interrupted"
		}
		t.Run(name, func(t *testing.T) {
			ctx := t.Context()
			store, path := openTestStore(t)
			now := time.Now().UTC()
			clock := func() time.Time { return now }
			s := auth.NewSessionsWithClock(store.Auth(), clock)
			subject := provisionPassword(t, store, []byte("saved browser password"))
			creds, err := s.Issue(ctx, subject)
			if err != nil {
				t.Fatal(err)
			}
			bound, release, err := s.Bind(ctx, creds.Token, false)
			if err != nil {
				t.Fatal(err)
			}
			defer release()
			target := auth.CleanupTarget{ToolID: "haeryong", EndpointID: "endpoint", PinID: "pin", InstanceID: "instance"}
			publish := func(handle string) error {
				t.Helper()
				if handle != "confirmed" {
					t.Fatalf("unconfirmed handle %q was published", handle)
				}
				return nil
			}
			if err := s.OpenPrincipal(bound, store.Auth(), target, true, time.Minute,
				func(context.Context, string) (string, error) { return "confirmed", nil }, publish); err != nil {
				t.Fatal(err)
			}
			if interrupted {
				if _, err := store.Auth().BeginPrincipalOpen(ctx, creds.Session.PrincipalRef, target,
					auth.CleanupPrincipalEnd, now, now.Add(time.Minute)); err != nil {
					t.Fatal(err)
				}
			} else if err := s.OpenPrincipal(bound, store.Auth(), target, true, time.Minute,
				func(context.Context, string) (string, error) { return "partial", context.DeadlineExceeded }, publish); !errors.Is(err, context.DeadlineExceeded) {
				t.Fatal("lost open response", err)
			}
			if err := s.Revoke(ctx, creds.Token); err != nil {
				t.Fatal(err)
			}
			if err := store.Close(); err != nil {
				t.Fatal(err)
			}
			reopened, err := OpenWithClock(ctx, path, clock)
			if err != nil {
				t.Fatal(err)
			}
			defer reopened.Close()
			resumed := auth.NewSessionsWithClock(reopened.Auth(), clock)
			bulk, leases := 0, 0
			adapter := cleanupFunc(func(_ context.Context, job auth.CleanupJob) (string, error) {
				switch job.Mode {
				case auth.CleanupPrincipalEnd:
					bulk++
				case auth.CleanupLease:
					leases++
				default:
					t.Errorf("unexpected cleanup mode %q", job.Mode)
				}
				return "", nil
			})
			if err := resumed.ProcessCleanup(ctx, reopened.Auth(), adapter); err != nil || bulk != 1 || leases != 0 {
				t.Fatal("early principal_end acknowledgement", bulk, leases, err)
			}
			var pending, due string
			if err := reopened.reader.QueryRowContext(ctx, "SELECT status,next_attempt_at FROM principal_cleanup_jobs WHERE handle_id='' AND cleanup_mode='lease'").
				Scan(&pending, &due); err != nil || pending != "pending" {
				t.Fatal("early acknowledgement discarded unconfirmed open", pending, err)
			}
			var confirmed string
			if err := reopened.reader.QueryRowContext(ctx, "SELECT status FROM principal_cleanup_jobs WHERE handle_id='confirmed'").
				Scan(&confirmed); err != nil || confirmed != "done" {
				t.Fatal("confirmed handle was not settled by the acknowledgement", confirmed, err)
			}
			expires, err := time.Parse(time.RFC3339Nano, due)
			if err != nil || expires.Before(now.Add(time.Minute)) {
				t.Fatal("lease deadline", expires, err)
			}
			now = expires.Add(-time.Nanosecond)
			if err := resumed.ProcessCleanup(ctx, reopened.Auth(), adapter); err != nil || bulk != 1 || leases != 0 {
				t.Fatal("premature settlement", bulk, leases, err)
			}
			now = expires
			if err := resumed.ProcessCleanup(ctx, reopened.Auth(), adapter); err != nil || bulk != 1 || leases != 1 {
				t.Fatal("lease did not settle at expiry", bulk, leases, err)
			}
			var status, reason string
			if err := reopened.reader.QueryRowContext(ctx, "SELECT status,terminal_reason FROM principal_cleanup_jobs WHERE handle_id=''").
				Scan(&status, &reason); err != nil || status != "done" || reason != "tool_lease_expired" {
				t.Fatal("lease settlement was not recorded", status, reason, err)
			}
		})
	}
}

func TestPrincipalCleanupStopsOnPermanentRejection(t *testing.T) {
	ctx := t.Context()
	store, _ := openTestStore(t)
	now := time.Now().UTC()
	s := auth.NewSessionsWithClock(store.Auth(), func() time.Time { return now })
	subject := provisionPassword(t, store, []byte("saved browser password"))
	creds, err := s.Issue(ctx, subject)
	if err != nil {
		t.Fatal(err)
	}
	bound, release, err := s.Bind(ctx, creds.Token, false)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	target := auth.CleanupTarget{ToolID: "haeryong", EndpointID: "endpoint", PinID: "pin", InstanceID: "instance"}
	if err := s.OpenPrincipal(bound, store.Auth(), target, true, time.Minute,
		func(context.Context, string) (string, error) { return "confirmed", nil },
		func(string) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if err := s.Revoke(ctx, creds.Token); err != nil {
		t.Fatal(err)
	}
	count := 0
	adapter := cleanupFunc(func(context.Context, auth.CleanupJob) (string, error) {
		count++
		return "tool_cleanup_denied", nil
	})
	if err := s.ProcessCleanup(ctx, store.Auth(), adapter); err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Hour)
	if err := s.ProcessCleanup(ctx, store.Auth(), adapter); err != nil || count != 1 {
		t.Fatal("permanently denied cleanup was retried", count, err)
	}
	var status, reason string
	if err := store.reader.QueryRowContext(ctx, "SELECT status,terminal_reason FROM principal_cleanup_jobs").
		Scan(&status, &reason); err != nil || status != "abandoned" || reason != "tool_cleanup_denied" {
		t.Fatal("permanent rejection was not recorded", status, reason, err)
	}
}
