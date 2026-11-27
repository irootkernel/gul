package storage

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"strconv"
	"time"

	"github.com/rootkernel/gul/internal/auth"
	"github.com/rootkernel/gul/internal/push"
)

func validDecimalCursor(s string) bool {
	if s == "" || len(s) > 20 {
		return false
	}
	if len(s) > 1 && s[0] == '0' {
		return false
	}
	_, err := strconv.ParseUint(s, 10, 64)
	return err == nil
}

func compareDecimalCursor(a, b string) int {
	au, _ := strconv.ParseUint(a, 10, 64)
	bu, _ := strconv.ParseUint(b, 10, 64)
	if au < bu {
		return -1
	}
	if au > bu {
		return 1
	}
	return 0
}

var pushStatements = []string{
	`CREATE TABLE push_vapid (
singleton INTEGER PRIMARY KEY CHECK(singleton=1),
private_key BLOB NOT NULL CHECK(length(private_key)=32)
)`,
	`CREATE TABLE push_subscriptions (
subscription_id TEXT PRIMARY KEY,
subject_id TEXT NOT NULL REFERENCES app_account(subject_id) ON DELETE CASCADE,
session_digest TEXT NOT NULL UNIQUE REFERENCES web_sessions(token_sha256) ON DELETE CASCADE,
endpoint TEXT NOT NULL UNIQUE,
public_key BLOB NOT NULL CHECK(length(public_key)=65),
auth_secret BLOB NOT NULL CHECK(length(auth_secret)=16),
version INTEGER NOT NULL CHECK(version>0)
)`,
	`CREATE TABLE push_baselines (
subject_id TEXT NOT NULL,
session_id TEXT NOT NULL,
binding_id TEXT NOT NULL,
event_head TEXT,
timeline_head TEXT,
PRIMARY KEY(subject_id,session_id,binding_id),
FOREIGN KEY(subject_id,session_id) REFERENCES primary_session_bindings(subject_id,session_id) ON DELETE CASCADE
)`,
	`CREATE TABLE push_sources (
subject_id TEXT NOT NULL,
session_id TEXT NOT NULL,
binding_id TEXT NOT NULL,
source_sha256 TEXT NOT NULL,
kind TEXT NOT NULL CHECK(kind IN ('approval','done','failed')),
PRIMARY KEY(subject_id,session_id,binding_id,source_sha256),
FOREIGN KEY(subject_id,session_id) REFERENCES primary_session_bindings(subject_id,session_id) ON DELETE CASCADE
)`,
	`CREATE TABLE push_deliveries (
delivery_id INTEGER PRIMARY KEY AUTOINCREMENT,
subscription_id TEXT NOT NULL REFERENCES push_subscriptions(subscription_id) ON DELETE CASCADE,
subscription_version INTEGER NOT NULL,
subject_id TEXT NOT NULL,
session_id TEXT NOT NULL,
binding_id TEXT NOT NULL,
kind TEXT NOT NULL CHECK(kind IN ('approval','done','failed')),
outcome TEXT NOT NULL CHECK(outcome IN ('queued','vendor_accepted','expired','rejected','delivery_unknown','suppressed','discarded')),
FOREIGN KEY(subject_id,session_id) REFERENCES primary_session_bindings(subject_id,session_id) ON DELETE CASCADE
)`,
	`CREATE INDEX push_delivery_queue ON push_deliveries(outcome,delivery_id)`,
}

var pushV2MigrationStatements = []string{
	`DROP TABLE push_deliveries`,
	`DROP TABLE push_sources`,
	`DROP TABLE push_baselines`,
	`CREATE TABLE push_baselines (
subject_id TEXT NOT NULL REFERENCES app_account(subject_id) ON DELETE CASCADE,
session_id TEXT NOT NULL,
binding_id TEXT NOT NULL,
event_head TEXT,
timeline_head TEXT,
PRIMARY KEY(subject_id,session_id,binding_id)
)`,
	`CREATE TABLE push_sources (
subject_id TEXT NOT NULL REFERENCES app_account(subject_id) ON DELETE CASCADE,
session_id TEXT NOT NULL,
binding_id TEXT NOT NULL,
source_sha256 TEXT NOT NULL,
kind TEXT NOT NULL CHECK(kind IN ('approval','done','failed')),
PRIMARY KEY(subject_id,session_id,binding_id,source_sha256)
)`,
	`CREATE TABLE push_deliveries (
delivery_id INTEGER PRIMARY KEY AUTOINCREMENT,
subscription_id TEXT NOT NULL REFERENCES push_subscriptions(subscription_id) ON DELETE CASCADE,
subscription_version INTEGER NOT NULL,
subject_id TEXT NOT NULL REFERENCES app_account(subject_id) ON DELETE CASCADE,
session_id TEXT NOT NULL,
binding_id TEXT NOT NULL,
kind TEXT NOT NULL CHECK(kind IN ('approval','done','failed')),
outcome TEXT NOT NULL CHECK(outcome IN ('queued','vendor_accepted','expired','rejected','delivery_unknown','suppressed','discarded'))
)`,
	`CREATE INDEX push_delivery_queue ON push_deliveries(outcome,delivery_id)`,
}

type PushRepository struct{ store *Store }

func (s *Store) Push() PushRepository { return PushRepository{s} }

func (r PushRepository) VAPID(ctx context.Context) ([]byte, error) {
	var key []byte
	err := r.store.reader.QueryRowContext(ctx, "SELECT private_key FROM push_vapid WHERE singleton=1").Scan(&key)
	if err == nil {
		if _, err = push.PublicKey(key); err != nil {
			return nil, push.ErrUnavailable
		}
		return key, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, push.ErrUnavailable
	}
	generated, err := push.NewKey()
	if err != nil {
		return nil, err
	}
	defer clear(generated)
	if _, err = r.store.writer.ExecContext(ctx, "INSERT OR IGNORE INTO push_vapid(singleton,private_key) VALUES(1,?)", generated); err != nil {
		return nil, push.ErrUnavailable
	}
	if err = r.store.reader.QueryRowContext(ctx, "SELECT private_key FROM push_vapid WHERE singleton=1").Scan(&key); err != nil {
		return nil, push.ErrUnavailable
	}
	if _, err = push.PublicKey(key); err != nil {
		return nil, push.ErrUnavailable
	}
	return key, nil
}
func (r PushRepository) authorized(ctx context.Context, subject, digest string) bool {
	session, err := r.store.Auth().LookupSession(ctx, digest, time.Now())
	return err == nil && session.SubjectID == subject
}
func scanSubscription(row interface{ Scan(...any) error }) (push.Subscription, error) {
	var s push.Subscription
	err := row.Scan(&s.ID, &s.Subject, &s.Digest, &s.Endpoint, &s.Public, &s.Auth, &s.Version)
	if errors.Is(err, sql.ErrNoRows) {
		return s, push.ErrNotFound
	}
	if err != nil {
		return push.Subscription{}, push.ErrUnavailable
	}
	return s, nil
}

const subscriptionColumns = "subscription_id,subject_id,session_digest,endpoint,public_key,auth_secret,version"

func (r PushRepository) Subscription(ctx context.Context, subject, digest string) (push.Subscription, error) {
	if !r.authorized(ctx, subject, digest) {
		return push.Subscription{}, push.ErrNotFound
	}
	return scanSubscription(r.store.reader.QueryRowContext(ctx, "SELECT "+subscriptionColumns+" FROM push_subscriptions WHERE subject_id=? AND session_digest=?", subject, digest))
}
func (r PushRepository) Subscribe(ctx context.Context, s push.Subscription) (push.Subscription, error) {
	if _, err := push.Endpoint(s.Endpoint); err != nil || !push.ValidKeys(s.Public, s.Auth) || !r.authorized(ctx, s.Subject, s.Digest) {
		return push.Subscription{}, push.ErrInvalid
	}
	conn, err := r.store.writer.Conn(ctx)
	if err != nil {
		return push.Subscription{}, push.ErrUnavailable
	}
	defer conn.Close()
	if _, err = conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return push.Subscription{}, push.ErrUnavailable
	}
	defer conn.ExecContext(context.Background(), "ROLLBACK")
	var valid int
	if err = conn.QueryRowContext(ctx, "SELECT COUNT(*) FROM web_sessions WHERE token_sha256=? AND subject_id=? AND revoked_at IS NULL AND expires_at>?", s.Digest, s.Subject, timestamp(time.Now())).Scan(&valid); err != nil || valid != 1 {
		return push.Subscription{}, push.ErrNotFound
	}
	var existingSubject string
	err = conn.QueryRowContext(ctx, "SELECT subject_id FROM push_subscriptions WHERE endpoint=?", s.Endpoint).Scan(&existingSubject)
	if err != nil && !errors.Is(err, sql.ErrNoRows) || err == nil && existingSubject != s.Subject {
		return push.Subscription{}, push.ErrNotFound
	}
	// An explicit fresh registration replaces this auth session's previous
	// endpoint and transfers only the same account's exact endpoint.
	if _, err = conn.ExecContext(ctx, "DELETE FROM push_subscriptions WHERE subject_id=? AND (session_digest=? OR endpoint=?)", s.Subject, s.Digest, s.Endpoint); err != nil {
		return push.Subscription{}, push.ErrUnavailable
	}
	if _, err = conn.ExecContext(ctx, "DELETE FROM push_subscriptions WHERE session_digest IN (SELECT token_sha256 FROM web_sessions WHERE revoked_at IS NOT NULL OR expires_at<=?)", timestamp(time.Now())); err != nil {
		return push.Subscription{}, push.ErrUnavailable
	}
	var count int
	if err = conn.QueryRowContext(ctx, "SELECT COUNT(*) FROM push_subscriptions").Scan(&count); err != nil || count >= 64 {
		return push.Subscription{}, push.ErrUnavailable
	}
	s.ID = auth.NewSecret()
	s.Version = 1
	if _, err = conn.ExecContext(ctx, "INSERT INTO push_subscriptions VALUES(?,?,?,?,?,?,?)", s.ID, s.Subject, s.Digest, s.Endpoint, s.Public, s.Auth, s.Version); err != nil {
		return push.Subscription{}, push.ErrUnavailable
	}
	if _, err = conn.ExecContext(ctx, "COMMIT"); err != nil {
		return push.Subscription{}, push.ErrUnavailable
	}
	return s, nil
}
func (r PushRepository) Unsubscribe(ctx context.Context, subject, digest, id string) error {
	if !r.authorized(ctx, subject, digest) || !auth.ValidSecret(id) {
		return push.ErrNotFound
	}
	_, err := r.store.writer.ExecContext(ctx, "DELETE FROM push_subscriptions WHERE subscription_id=? AND subject_id=? AND session_digest=?", id, subject, digest)
	if err != nil {
		return push.ErrUnavailable
	}
	return nil
}
func (r PushRepository) QueueTest(ctx context.Context, subject, digest, id, session string) error {
	if !auth.ValidSecret(id) || !push.ValidSession(session) || !r.authorized(ctx, subject, digest) {
		return push.ErrNotFound
	}
	result, err := r.store.writer.ExecContext(ctx, `INSERT INTO push_deliveries(subscription_id,subscription_version,subject_id,session_id,binding_id,kind,outcome)
SELECT s.subscription_id,s.version,m.subject_id,m.session_id,'dolgorae-v2','done','queued'
FROM push_subscriptions s JOIN dolgoraev2_session_meta m ON m.subject_id=s.subject_id
JOIN web_sessions w ON w.token_sha256=s.session_digest
WHERE s.subscription_id=? AND s.subject_id=? AND s.session_digest=? AND m.session_id=?
AND w.revoked_at IS NULL AND w.expires_at>?`, id, subject, digest, session, timestamp(time.Now()))
	if err != nil {
		return push.ErrUnavailable
	}
	n, _ := result.RowsAffected()
	if n != 1 {
		return push.ErrNotFound
	}
	return nil
}

// claim consumes one dispatch durably before exposing its keys to the sender.
// This is conservative at-most-once effort, not proof of vendor delivery.
func (r PushRepository) Claim(ctx context.Context) (push.Job, bool, error) {
	conn, err := r.store.writer.Conn(ctx)
	if err != nil {
		return push.Job{}, false, push.ErrUnavailable
	}
	defer conn.Close()
	if _, err = conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return push.Job{}, false, push.ErrUnavailable
	}
	defer conn.ExecContext(context.Background(), "ROLLBACK")
	var j push.Job
	err = conn.QueryRowContext(ctx, `SELECT d.delivery_id,d.session_id,d.binding_id,d.kind,
s.subscription_id,s.subject_id,s.session_digest,s.endpoint,s.public_key,s.auth_secret,s.version
FROM push_deliveries d JOIN push_subscriptions s ON s.subscription_id=d.subscription_id AND s.version=d.subscription_version
WHERE d.outcome='queued' ORDER BY d.delivery_id LIMIT 1`).Scan(&j.ID, &j.Payload.Session, &j.BindingID, &j.Payload.Kind, &j.Subscription.ID, &j.Subscription.Subject, &j.Subscription.Digest, &j.Subscription.Endpoint, &j.Subscription.Public, &j.Subscription.Auth, &j.Subscription.Version)
	if errors.Is(err, sql.ErrNoRows) {
		return j, false, nil
	}
	if err != nil {
		return j, false, push.ErrUnavailable
	}
	j.Payload.Version = 1
	if _, err = conn.ExecContext(ctx, "UPDATE push_deliveries SET outcome='delivery_unknown' WHERE delivery_id=? AND outcome='queued'", j.ID); err != nil {
		return push.Job{}, false, push.ErrUnavailable
	}
	if _, err = conn.ExecContext(ctx, "COMMIT"); err != nil {
		return push.Job{}, false, push.ErrUnavailable
	}
	return j, true, nil
}
func (r PushRepository) Current(ctx context.Context, j push.Job) (bool, error) {
	if !r.authorized(ctx, j.Subscription.Subject, j.Subscription.Digest) {
		return false, nil
	}
	if !push.ValidSession(j.Payload.Session) {
		return false, nil
	}
	var valid int
	if j.BindingID == "dolgorae-v2" {
		err := r.store.reader.QueryRowContext(ctx, `SELECT COUNT(*) FROM push_subscriptions s
WHERE s.subscription_id=? AND s.version=? AND s.session_digest=? AND s.subject_id=?`,
			j.Subscription.ID, j.Subscription.Version, j.Subscription.Digest, j.Subscription.Subject).Scan(&valid)
		if err != nil {
			return false, push.ErrUnavailable
		}
		return valid == 1, nil
	}
	err := r.store.reader.QueryRowContext(ctx, `SELECT COUNT(*) FROM push_subscriptions s
JOIN primary_session_bindings b ON b.subject_id=s.subject_id
WHERE s.subscription_id=? AND s.version=? AND s.session_digest=? AND s.subject_id=?
AND b.session_id=? AND b.controller_binding_id=?
AND NOT EXISTS(SELECT 1 FROM controller_adoption_refresh p WHERE p.binding_id=b.controller_binding_id AND p.pending=1)`, j.Subscription.ID, j.Subscription.Version, j.Subscription.Digest, j.Subscription.Subject, j.Payload.Session, j.BindingID).Scan(&valid)
	if err != nil {
		return false, push.ErrUnavailable
	}
	return valid == 1, nil
}
func (r PushRepository) Finish(ctx context.Context, j push.Job, outcome push.Delivery) error {
	switch outcome {
	case push.Accepted, push.Gone, push.Rejected, push.Unknown, push.Suppressed, push.Discarded:
	default:
		return push.ErrInvalid
	}
	conn, err := r.store.writer.Conn(ctx)
	if err != nil {
		return push.ErrUnavailable
	}
	defer conn.Close()
	if _, err = conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return push.ErrUnavailable
	}
	defer conn.ExecContext(context.Background(), "ROLLBACK")
	if _, err = conn.ExecContext(ctx, "UPDATE push_deliveries SET outcome=? WHERE delivery_id=?", string(outcome), j.ID); err != nil {
		return push.ErrUnavailable
	}
	if outcome == push.Gone {
		if _, err = conn.ExecContext(ctx, "DELETE FROM push_subscriptions WHERE subscription_id=? AND version=? AND session_digest=?", j.Subscription.ID, j.Subscription.Version, j.Subscription.Digest); err != nil {
			return push.ErrUnavailable
		}
	}
	if _, err = conn.ExecContext(ctx, "COMMIT"); err != nil {
		return push.ErrUnavailable
	}
	return nil
}

func (r PushRepository) PushTimelineBaseline(ctx context.Context, subject, id, binding string) (bool, error) {
	var head sql.NullString
	err := r.store.reader.QueryRowContext(ctx, "SELECT timeline_head FROM push_baselines WHERE subject_id=? AND session_id=? AND binding_id=?", subject, id, binding).Scan(&head)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return head.Valid, err
}

// RecordV2Push enqueues a Dolgorae v2 approval or turn-completion notification
// for active web push subscriptions without storing any provider content.
func (r PushRepository) RecordV2Push(ctx context.Context, sessionID, eventID, kind string) error {
	if !push.ValidSession(sessionID) || eventID == "" || len(eventID) > 256 {
		return nil
	}
	var sig push.Signal
	var eventHead string
	switch kind {
	case "interaction_requested":
		sig = push.Signal{Source: "interaction", Kind: "approval", ID: eventID}
	case "turn_completed":
		if !validDecimalCursor(eventID) {
			return nil
		}
		eventHead = "0"
		sig = push.Signal{Source: "turn", Kind: "done", ID: eventID, Cursor: eventID, CursorDomain: "watch"}
	default:
		return nil
	}
	var subject string
	err := r.store.reader.QueryRowContext(ctx, "SELECT subject_id FROM dolgoraev2_session_meta WHERE session_id=? LIMIT 1", sessionID).Scan(&subject)
	if errors.Is(err, sql.ErrNoRows) {
		err = r.store.reader.QueryRowContext(ctx, "SELECT subject_id FROM app_account LIMIT 1").Scan(&subject)
	}
	if err != nil {
		return nil
	}
	conn, err := r.store.writer.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return err
	}
	if err := recordPush(ctx, conn, subject, sessionID, "dolgorae-v2", eventHead, "", []push.Signal{sig}); err != nil {
		_, _ = conn.ExecContext(context.Background(), "ROLLBACK")
		return err
	}
	_, err = conn.ExecContext(ctx, "COMMIT")
	return err
}

// recordPush is part of the existing binding-fenced projection transaction.
// No network calls, provider content or raw source IDs enter these tables.
func recordPush(ctx context.Context, conn *sql.Conn, subject, id, binding, eventHead, timelineHead string, signals []push.Signal) error {
	if binding == "" || !push.ValidSession(id) {
		return nil
	}
	if eventHead != "" && !validDecimalCursor(eventHead) || timelineHead != "" && !validDecimalCursor(timelineHead) {
		return push.ErrInvalid
	}
	if _, err := conn.ExecContext(ctx, "INSERT INTO push_baselines VALUES(?,?,?,NULLIF(?,''),NULLIF(?,'')) ON CONFLICT(subject_id,session_id,binding_id) DO UPDATE SET event_head=COALESCE(push_baselines.event_head,excluded.event_head),timeline_head=COALESCE(push_baselines.timeline_head,excluded.timeline_head)", subject, id, binding, eventHead, timelineHead); err != nil {
		return err
	}
	var eventBaseline, timelineBaseline sql.NullString
	err := conn.QueryRowContext(ctx, "SELECT event_head,timeline_head FROM push_baselines WHERE subject_id=? AND session_id=? AND binding_id=?", subject, id, binding).Scan(&eventBaseline, &timelineBaseline)
	if err != nil {
		return err
	}
	if len(signals) > 356 {
		return push.ErrInvalid
	}
	for _, s := range signals {
		if s.ID == "" || len(s.ID) > 256 {
			return push.ErrInvalid
		}
		if s.Source == "interaction" && s.Kind == "approval" {
		} else if s.Source == "turn" && (s.Kind == "done" || s.Kind == "failed") {
			if !validDecimalCursor(s.Cursor) {
				return push.ErrInvalid
			}
		} else {
			return push.ErrInvalid
		}
		if s.Source == "turn" {
			baseline := eventBaseline
			switch s.CursorDomain {
			case "watch":
			case "timeline":
				baseline = timelineBaseline
			default:
				return push.ErrInvalid
			}
			// Baseline history must not consume a new live Watch identity. Each
			// cursor is compared only inside its own numeric namespace.
			if !baseline.Valid || compareDecimalCursor(s.Cursor, baseline.String) <= 0 {
				continue
			}
		}
		hash := sha256.Sum256([]byte(s.Source + "\x00" + s.ID))
		insert, err := conn.ExecContext(ctx, "INSERT OR IGNORE INTO push_sources VALUES(?,?,?,?,?)", subject, id, binding, hex.EncodeToString(hash[:]), s.Kind)
		if err != nil {
			return err
		}
		n, _ := insert.RowsAffected()
		if n == 0 {
			continue
		}
		_, err = conn.ExecContext(ctx, `INSERT INTO push_deliveries(subscription_id,subscription_version,subject_id,session_id,binding_id,kind,outcome)
SELECT s.subscription_id,s.version,?,?,?,?,'queued' FROM push_subscriptions s
JOIN web_sessions w ON w.token_sha256=s.session_digest
WHERE s.subject_id=? AND w.revoked_at IS NULL AND w.expires_at>?`, subject, id, binding, s.Kind, subject, timestamp(time.Now()))
		if err != nil {
			return err
		}
	}
	return nil
}

var _ push.Repository = PushRepository{}
