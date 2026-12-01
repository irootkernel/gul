package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/auth"
	"github.com/rootkernel/gul/internal/push"
)

func seedDevicePush(t *testing.T, db *sql.DB, subject, id, digest string) {
	t.Helper()
	_, err := db.ExecContext(t.Context(), "INSERT INTO push_subscriptions VALUES(?,?,?,?,?,?,?)",
		id, subject, digest, "https://push.example/"+id, make([]byte, 65), make([]byte, 16), 1)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.ExecContext(t.Context(), `INSERT INTO push_deliveries
(subscription_id,subscription_version,subject_id,session_id,binding_id,kind,outcome)
VALUES(?,1,?,'provider-session','dolgorae-v2','done','queued')`, id, subject)
	if err != nil {
		t.Fatal(err)
	}
}

func TestV23DeviceSessionMigrationPreservesActiveCookiesAndPush(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "gul.sqlite")
	if err := prepareDatabaseFile(path); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", databaseURL(path, false))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	for v := 1; v <= 23; v++ {
		if err := applyMigration(ctx, db, v); err != nil {
			t.Fatalf("v%d: %v", v, err)
		}
	}
	if err := verifyDatabaseVersion(ctx, db, 23); err != nil {
		t.Fatal(err)
	}
	subject := provisionPassword(t, &Store{writer: db, reader: db}, []byte("saved browser password"))
	now := time.Now().UTC()
	tokens := make(map[string]string)
	for _, name := range []string{"active-a", "active-b", "revoked", "expired"} {
		token := auth.NewSecret()
		tokens[name] = token
		expiresAt := now.Add(time.Hour)
		var revokedAt any
		if name == "expired" {
			expiresAt = now.Add(-time.Hour)
		}
		if name == "revoked" {
			revokedAt = timestamp(now.Add(-time.Minute))
		}
		digest := auth.SecretDigest(token)
		if _, err := db.ExecContext(ctx, "INSERT INTO web_sessions VALUES (?,?,?,?)",
			digest, subject, timestamp(expiresAt), revokedAt); err != nil {
			t.Fatal(err)
		}
		seedDevicePush(t, db, subject, name, digest)
	}
	var rootPage int
	if err := db.QueryRowContext(ctx, "SELECT rootpage FROM sqlite_master WHERE name='web_sessions'").Scan(&rootPage); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	store, err := OpenWithClock(ctx, path, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	var version, afterRoot int
	if err := store.reader.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil || version != 24 {
		t.Fatal("v24 upgrade", version, err)
	}
	if err := store.reader.QueryRowContext(ctx, "SELECT rootpage FROM sqlite_master WHERE name='web_sessions'").Scan(&afterRoot); err != nil || afterRoot != rootPage {
		t.Fatal("web_sessions was replaced", err)
	}
	sessions := auth.NewSessionsWithClock(store.Auth(), func() time.Time { return now })
	refs := make(map[string]bool)
	ids := make(map[string]bool)
	validRef := regexp.MustCompile(`^gul-session:[0-9a-f]{32}$`)
	for name, token := range tokens {
		digest := auth.SecretDigest(token)
		id, err := store.Auth().LookupSessionIdentity(ctx, digest)
		if err != nil || !validRef.MatchString(id.PrincipalRef) || len(id.SessionID) != 32 ||
			refs[id.PrincipalRef] || ids[id.SessionID] || id.PrincipalRef == "gul-session:"+id.SessionID {
			t.Fatalf("%s migration identity: %+v, %v", name, id, err)
		}
		refs[id.PrincipalRef], ids[id.SessionID] = true, true
		row, err := sessions.Inspect(ctx, token)
		sub, pushErr := store.Push().Subscription(ctx, subject, digest)
		if name == "active-a" || name == "active-b" {
			if err != nil || row.StepUpValid || !row.CreatedAt.IsZero() || row.Device.Label != "" || row.Device.Origin != "" ||
				pushErr != nil || sub.ID != name {
				t.Fatalf("%s lost its legacy session or push subscription: %v, %v", name, err, pushErr)
			}
			continue
		}
		if !errors.Is(err, auth.ErrInvalidSession) || !errors.Is(pushErr, push.ErrNotFound) {
			t.Fatalf("%s retained authority: %v, %v", name, err, pushErr)
		}
		var ended, revoked, reason string
		if err := store.reader.QueryRowContext(ctx, "SELECT ended_at,revoked_at,end_reason FROM web_sessions WHERE session_id=?", id.SessionID).
			Scan(&ended, &revoked, &reason); err != nil || ended != revoked || reason != name {
			t.Fatalf("%s termination backfill: %s, %s, %s, %v", name, ended, revoked, reason, err)
		}
	}
	if err := sessions.SweepExpired(ctx); err != nil {
		t.Fatal(err)
	}
	assertRowCount(t, store, "principal_cleanup_jobs", 0)
	assertRowCount(t, store, "push_subscriptions", 2)
	assertRowCount(t, store, "push_deliveries", 2)
}

func assertRowCount(t *testing.T, store *Store, table string, want int) {
	t.Helper()
	var count int
	if err := store.reader.QueryRowContext(t.Context(), "SELECT count(*) FROM "+table).Scan(&count); err != nil || count != want {
		t.Fatalf("%s rows = %d, want %d: %v", table, count, want, err)
	}
}

func TestV24DeviceRevocationAndPushExpiry(t *testing.T) {
	store, _ := openTestStore(t)
	now := time.Now().UTC()
	store.now = func() time.Time { return now }
	ctx := t.Context()
	subject := provisionPassword(t, store, []byte("saved browser password"))
	s := auth.NewSessionsWithClock(store.Auth(), store.now)
	first, err := s.IssueDevice(ctx, subject, auth.Device{Label: "Local browser", Origin: "https://127.0.0.1:17423"})
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Minute)
	second, err := s.IssueDevice(ctx, subject, auth.Device{Label: "Remote browser", Origin: "https://gul.example.ts.net"})
	if err != nil {
		t.Fatal(err)
	}
	for i, device := range []auth.Credentials{first, second} {
		seedDevicePush(t, store.writer, subject, fmt.Sprintf("push-%d", i), auth.SecretDigest(device.Token))
	}
	firstBound, releaseFirst, err := s.Bind(ctx, first.Token, false)
	if err != nil {
		t.Fatal(err)
	}
	defer releaseFirst()
	secondBound, releaseSecond, err := s.Bind(ctx, second.Token, false)
	if err != nil {
		t.Fatal(err)
	}
	defer releaseSecond()
	if _, err := s.StepUp(firstBound, func(context.Context) (string, error) { return subject, nil }); err != nil {
		t.Fatal(err)
	}
	if current, err := s.Current(firstBound); err != nil || !current.StepUpValid || !current.StepUpAt.Equal(now) ||
		!current.StepUpUntil.Equal(now.Add(auth.StepUpLifetime)) {
		t.Fatal("grant was not durably read", err)
	}
	rows, err := s.ListDeviceSessions(secondBound)
	if err != nil || len(rows) != 2 || !rows[0].Current || !rows[1].Active || rows[1].Current ||
		rows[1].SessionID != first.Session.SessionID || rows[1].Device != first.Session.Device {
		t.Fatal("device audit", rows, err)
	}
	for range 2 {
		if self, err := s.RevokeDeviceSession(secondBound, first.Session.SessionID); err != nil || self {
			t.Fatal("other-device revocation", self, err)
		}
	}
	if firstBound.Err() == nil || secondBound.Err() != nil {
		t.Fatal("revocation cancelled the wrong bindings")
	}
	rows, err = s.ListDeviceSessions(secondBound)
	if err != nil || len(rows) != 2 || rows[1].Active || rows[1].EndReason != auth.EndRevoked || !rows[1].EndedAt.Equal(now) {
		t.Fatal("device audit after revocation", rows, err)
	}
	var cleared int
	if err := store.reader.QueryRowContext(ctx, "SELECT count(*) FROM web_sessions WHERE session_id=? AND step_up_at IS NULL AND step_up_until IS NULL AND revoked_at=ended_at",
		first.Session.SessionID).Scan(&cleared); err != nil || cleared != 1 {
		t.Fatal("termination retained step-up", err)
	}
	assertRowCount(t, store, "push_subscriptions", 1)
	assertRowCount(t, store, "push_deliveries", 1)
	now = second.Session.ExpiresAt
	if _, err := store.Push().Subscription(ctx, subject, auth.SecretDigest(second.Token)); !errors.Is(err, push.ErrNotFound) {
		t.Fatal("push accepted session at exact expiry", err)
	}
	if _, ok, err := store.Push().Claim(ctx); err != nil || ok {
		t.Fatal("worker claimed an expired session's push", ok, err)
	}
	if err := s.SweepExpired(ctx); err != nil {
		t.Fatal(err)
	}
	if secondBound.Err() == nil {
		t.Fatal("expiry sweep did not cancel the binding")
	}
	assertRowCount(t, store, "push_subscriptions", 0)
	assertRowCount(t, store, "push_deliveries", 0)
}

func TestFailedSessionTerminationBlocksAndRetries(t *testing.T) {
	store, _ := openTestStore(t)
	ctx := t.Context()
	subject := provisionPassword(t, store, []byte("saved browser password"))
	s := auth.NewSessions(store.Auth())
	creds, err := s.Issue(ctx, subject)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.writer.ExecContext(ctx, `CREATE TEMP TRIGGER refuse_end BEFORE UPDATE OF ended_at ON web_sessions
BEGIN SELECT RAISE(ABORT,'fixture write failure'); END`); err != nil {
		t.Fatal(err)
	}
	if err := s.Revoke(ctx, creds.Token); !errors.Is(err, auth.ErrUnavailable) {
		t.Fatal("failed transaction acknowledged", err)
	}
	if _, _, err := s.Bind(ctx, creds.Token, false); !errors.Is(err, auth.ErrInvalidSession) {
		t.Fatal("ending session admitted a binding", err)
	}
	if _, err := store.writer.ExecContext(ctx, "DROP TRIGGER refuse_end"); err != nil {
		t.Fatal(err)
	}
	if err := s.Revoke(ctx, creds.Token); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Inspect(ctx, creds.Token); !errors.Is(err, auth.ErrInvalidSession) {
		t.Fatal("retry did not commit termination", err)
	}
}

func TestDeviceAuditReturnsAllActiveAndCapsRecentEnded(t *testing.T) {
	ctx := t.Context()
	store, _ := openTestStore(t)
	now := time.Now().UTC()
	subject := provisionPassword(t, store, []byte("saved browser password"))
	repo := store.Auth()
	const activeCount = 102
	const endedCount = 105
	seed := func(id string, created time.Time) auth.SessionIdentity {
		t.Helper()
		identity := auth.SessionIdentity{SessionID: id, PrincipalRef: "gul-session:" + id}
		row := auth.Session{SessionIdentity: identity, SubjectID: subject, CreatedAt: created, ExpiresAt: now.Add(time.Hour)}
		if err := repo.IssueSession(ctx, auth.SecretDigest(id), row); err != nil {
			t.Fatal(err)
		}
		return identity
	}
	for i := range activeCount {
		seed(fmt.Sprintf("active-%03d", i), now.Add(-time.Hour))
	}
	for i := range endedCount {
		// Newer end times belong to older sessions.
		id := seed(fmt.Sprintf("ended-%03d", i), now.Add(-time.Duration(i+1)*time.Minute))
		if err := repo.EndSession(ctx, id, "", auth.EndRevoked, now.Add(-time.Duration(endedCount-i)*time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := repo.ListDeviceSessions(ctx, subject, now)
	if err != nil || len(rows) != activeCount+100 {
		t.Fatal("bounded audit size", len(rows), err)
	}
	found := make(map[string]auth.DeviceSession, len(rows))
	for _, row := range rows {
		found[row.SessionID] = row
	}
	for i := range activeCount {
		id := fmt.Sprintf("active-%03d", i)
		if !found[id].Active {
			t.Fatal("active session omitted", id)
		}
	}
	for i := range endedCount {
		id := fmt.Sprintf("ended-%03d", i)
		_, present := found[id]
		if present != (i >= endedCount-100) {
			t.Fatal("history selected by creation time or capped incorrectly", id, present)
		}
	}
}
