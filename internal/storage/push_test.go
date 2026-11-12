package storage

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/auth"
	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/provider"
	"github.com/rootkernel/gul/internal/push"
)

func removePushFixtureSchema(t *testing.T, s *Store) {
	t.Helper()
	for _, table := range []string{"push_deliveries", "push_sources", "push_baselines", "push_subscriptions", "push_vapid"} {
		if _, err := s.writer.ExecContext(t.Context(), "DROP TABLE "+table); err != nil {
			t.Fatal(err)
		}
	}
}
func pushFixture(t *testing.T) (*Store, string, *auth.Sessions, auth.Credentials, push.Subscription) {
	t.Helper()
	s, file := openTestStore(t)
	return seedPushFixture(t, s, file)
}
func seedPushFixture(t *testing.T, s *Store, file string) (*Store, string, *auth.Sessions, auth.Credentials, push.Subscription) {
	t.Helper()
	observationBinding(t, s)
	if subject := provisionPassword(t, s, []byte("push fixture password only")); subject != "owner" {
		t.Fatal(subject)
	}
	sessions := auth.NewSessions(s.Auth())
	credential, err := sessions.Issue(t.Context(), "owner")
	if err != nil {
		t.Fatal(err)
	}
	key, err := push.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	defer clear(key)
	public, err := push.PublicKey(key)
	if err != nil {
		t.Fatal(err)
	}
	sub, err := s.Push().Subscribe(t.Context(), push.Subscription{Subject: "owner", Digest: auth.SecretDigest(credential.Token), Endpoint: "https://fcm.googleapis.com/wp/fixture", Public: public, Auth: bytes.Repeat([]byte{3}, 16)})
	if err != nil {
		t.Fatal(err)
	}
	return s, file, sessions, credential, sub
}
func pushBatch(head string, signals ...push.Signal) engine.Batch {
	return engine.Batch{BindingID: "controller", Snapshot: provider.Snapshot{At: time.Now().UTC(), Head: head, Revision: 1, Lifecycle: "active"}, Health: "READY", EventCursor: head, PushSignals: signals}
}
func TestPushMigrationFrom18PreservesAuthorityAndVAPIDAcrossReopen(t *testing.T) {
	historical, file := historicalStore(t, 19)
	s, file, _, credential, _ := seedPushFixture(t, historical, file)
	ctx := t.Context()
	before, err := s.Engine().Binding(ctx, "owner", "session")
	if err != nil {
		t.Fatal(err)
	}
	removePushFixtureSchema(t, s)
	for _, query := range []string{"DELETE FROM schema_migrations WHERE version=19", "PRAGMA user_version=18"} {
		if _, err := s.writer.ExecContext(ctx, query); err != nil {
			t.Fatal(err)
		}
	}
	digests := func(s *Store) string {
		var value string
		if err := s.reader.QueryRowContext(ctx, "SELECT group_concat(value, ',') FROM (SELECT version||':'||digest AS value FROM schema_migrations WHERE version<=18 ORDER BY version)").Scan(&value); err != nil {
			t.Fatal(err)
		}
		return value
	}
	original := digests(s)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(ctx, file)
	if err != nil {
		t.Fatal(err)
	}
	if got := digests(s); got != original {
		t.Fatal("applied migrations changed")
	}
	after, err := s.Engine().Binding(ctx, "owner", "session")
	if err != nil || !reflect.DeepEqual(after, before) {
		t.Fatal("binding changed", after, err)
	}
	if _, err := s.Auth().LookupSession(ctx, auth.SecretDigest(credential.Token), time.Now()); err != nil {
		t.Fatal("auth session changed", err)
	}
	key, err := s.Push().VAPID(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer clear(key)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(ctx, file)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	reopened, err := s.Push().VAPID(ctx)
	defer clear(reopened)
	if err != nil || !bytes.Equal(key, reopened) {
		t.Fatal("VAPID identity changed", err)
	}
}

func TestPushAtomicSignalsIndependentCursorBaselinesAndRestart(t *testing.T) {
	s, file, _, _, _ := pushFixture(t)
	ctx := t.Context()
	if err := s.Engine().Commit(ctx, "owner", "session", pushBatch("1000")); err != nil {
		t.Fatal(err)
	}
	b := engine.Batch{BindingID: "controller", HistoryOnly: true, HistoryStatus: "ready", TimelineCursor: "opaque-page", PushTimelineBaseline: "500",
		PushSignals: []push.Signal{{Source: "turn", ID: "between-baselines", Kind: "done", Cursor: "400", CursorDomain: "timeline"}}}
	if err := s.Engine().Commit(ctx, "owner", "session", b); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"push_sources", "push_deliveries"} {
		var count int
		if err := s.reader.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&count); err != nil || count != 0 {
			t.Fatal("baseline consumed source", table, count, err)
		}
	}
	// A history baseline must not consume the identity of a new live event;
	// timeline item sequence 400 and Watch cursor 1001 are not comparable.
	signal := push.Signal{Source: "turn", ID: "between-baselines", Kind: "done", Cursor: "1001", CursorDomain: "watch"}
	if err := s.Engine().Commit(ctx, "owner", "session", pushBatch("1001", signal)); err != nil {
		t.Fatal(err)
	}
	b.PushTimelineBaseline = ""
	b.PushSignals[0].Cursor = "501"
	if err := s.Engine().Commit(ctx, "owner", "session", b); err != nil {
		t.Fatal(err)
	}
	if err := s.Engine().Commit(ctx, "owner", "session", pushBatch("1001", signal)); err != nil {
		t.Fatal(err)
	}
	job, ok, err := s.Push().Claim(ctx)
	if err != nil || !ok || job.Payload.Kind != "done" {
		t.Fatal(job, ok, err)
	}
	if current, err := s.Push().Current(ctx, job); err != nil || !current {
		t.Fatal("current", current, err)
	}
	if _, ok, err := s.Push().Claim(ctx); err != nil || ok {
		t.Fatal("duplicate", ok, err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(ctx, file)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.Engine().Commit(ctx, "owner", "session", pushBatch("1001", signal)); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := s.Push().Claim(ctx); err != nil || ok {
		t.Fatal("claimed unknown replayed on restart", ok, err)
	}
	var outcome string
	if err := s.reader.QueryRow("SELECT outcome FROM push_deliveries WHERE delivery_id=?", job.ID).Scan(&outcome); err != nil || outcome != "delivery_unknown" {
		t.Fatal(outcome, err)
	}
}
func TestPushRollbackBindingAndPrivateSourceCanary(t *testing.T) {
	s, _, _, _, _ := pushFixture(t)
	ctx := t.Context()
	if err := s.Engine().Commit(ctx, "owner", "session", pushBatch("10")); err != nil {
		t.Fatal(err)
	}
	signal := push.Signal{Source: "interaction", ID: "private-answer-command-path-canary", Kind: "approval"}
	if _, err := s.writer.ExecContext(ctx, "CREATE TRIGGER push_fault BEFORE INSERT ON engine_snapshots BEGIN SELECT RAISE(ABORT,'fixture failure'); END"); err != nil {
		t.Fatal(err)
	}
	if err := s.Engine().Commit(ctx, "owner", "session", pushBatch("11", signal)); err == nil {
		t.Fatal("commit failure absent")
	}
	var count int
	if err := s.reader.QueryRow("SELECT COUNT(*) FROM push_sources").Scan(&count); err != nil || count != 0 {
		t.Fatal("partial source", count, err)
	}
	if _, err := s.writer.ExecContext(ctx, "DROP TRIGGER push_fault"); err != nil {
		t.Fatal(err)
	}
	old := pushBatch("11", signal)
	old.BindingID = "old-controller"
	if err := s.Engine().Commit(ctx, "owner", "session", old); !errors.Is(err, engine.ErrConflict) {
		t.Fatal("old binding", err)
	}
	if err := s.Engine().Commit(ctx, "owner", "session", pushBatch("11", signal)); err != nil {
		t.Fatal(err)
	}
	var source string
	if err := s.reader.QueryRow("SELECT source_sha256 FROM push_sources").Scan(&source); err != nil || len(source) != 64 || strings.Contains(source, signal.ID) {
		t.Fatal("source privacy", err)
	}
	job, ok, err := s.Push().Claim(ctx)
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	body, err := job.Payload.Bytes()
	if err != nil || string(body) != "{\"v\":1,\"k\":\"approval\",\"s\":\"session\"}" {
		t.Fatal("nonminimal payload", string(body), err)
	}
}
func TestPushAuthOwnershipRevocationAndStaleGone(t *testing.T) {
	s, _, sessions, credential, sub := pushFixture(t)
	ctx := t.Context()
	other, err := sessions.Issue(ctx, "owner")
	if err != nil {
		t.Fatal(err)
	}
	otherDigest := auth.SecretDigest(other.Token)
	if _, err := s.Push().Subscription(ctx, "owner", otherDigest); !errors.Is(err, push.ErrNotFound) {
		t.Fatal("cross-session status", err)
	}
	if err := s.Push().Unsubscribe(ctx, "owner", otherDigest, sub.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.Push().QueueTest(ctx, "owner", otherDigest, sub.ID, "session"); !errors.Is(err, push.ErrNotFound) {
		t.Fatal("cross-session test", err)
	}
	if err := s.Push().QueueTest(ctx, "owner", sub.Digest, sub.ID, "session"); err != nil {
		t.Fatal(err)
	}
	job, ok, err := s.Push().Claim(ctx)
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	newSub, err := s.Push().Subscribe(ctx, sub)
	if err != nil || newSub.ID == sub.ID {
		t.Fatal("fresh registration identity", err)
	}
	if err := s.Push().Finish(ctx, job, push.Gone); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Push().Subscription(ctx, "owner", sub.Digest); err != nil || got.ID != newSub.ID {
		t.Fatal("old410 deleted new subscription", err)
	}
	if err := s.Push().QueueTest(ctx, "owner", newSub.Digest, newSub.ID, "session"); err != nil {
		t.Fatal(err)
	}
	job, ok, err = s.Push().Claim(ctx)
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	if err := sessions.Revoke(ctx, credential.Token); err != nil {
		t.Fatal(err)
	}
	if current, err := s.Push().Current(ctx, job); err != nil || current {
		t.Fatal("revoked dispatch", current, err)
	}
}

type pushCapture func(*http.Request) (*http.Response, error)

func (f pushCapture) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type pushObserved struct {
	push.Repository
	done chan push.Delivery
}

func (r pushObserved) Finish(ctx context.Context, j push.Job, d push.Delivery) error {
	err := r.Repository.Finish(ctx, j, d)
	r.done <- d
	return err
}
func TestPushWorkerSuppressesViewedAndDoesNotHoldWriterDuringHTTP(t *testing.T) {
	s, _, _, _, sub := pushFixture(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan push.Delivery, 3)
	entered := make(chan struct{}, 1)
	release := make(chan struct{})
	var calls atomic.Int32
	var viewed atomic.Bool
	viewed.Store(true)
	service, err := push.NewService(ctx, pushObserved{s.Push(), done}, pushCapture(func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		entered <- struct{}{}
		select {
		case <-release:
		case <-r.Context().Done():
			return nil, r.Context().Err()
		}
		return &http.Response{StatusCode: 201, Body: io.NopCloser(strings.NewReader(""))}, nil
	}), func(string, string) bool { return viewed.Load() })
	if err != nil {
		t.Fatal(err)
	}
	stopped := make(chan struct{})
	go func() { defer close(stopped); service.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-stopped })
	wait := func() push.Delivery {
		t.Helper()
		select {
		case value := <-done:
			return value
		case <-time.After(5 * time.Second):
			t.Fatal("worker did not settle")
			return ""
		}
	}
	if err := service.SendTest(ctx, "owner", sub.Digest, sub.ID, "session"); err != nil {
		t.Fatal(err)
	}
	if got := wait(); got != push.Suppressed || calls.Load() != 0 {
		t.Fatal("viewed notification", got, calls.Load())
	}
	viewed.Store(false)
	if err := service.SendTest(ctx, "owner", sub.Digest, sub.ID, "session"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("sender not entered")
	}
	if err := s.Engine().Commit(ctx, "owner", "session", pushBatch("12")); err != nil {
		t.Fatal("HTTP retained writer", err)
	}
	close(release)
	if got := wait(); got != push.Accepted || calls.Load() != 1 {
		t.Fatal(got, calls.Load())
	}
}
