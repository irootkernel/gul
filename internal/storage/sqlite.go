package storage

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

const schemaVersion = 24

var ErrSchemaDrift = errors.New("Gul SQLite schema drift")

// Store keeps one serialized writer and at most four read-only connections.
// Callers must never hold a write transaction across provider or file I/O.
type Store struct {
	writer *sql.DB
	reader *sql.DB
	path   string
	now    func() time.Time
}

func Open(ctx context.Context, filename string) (*Store, error) {
	return OpenWithClock(ctx, filename, time.Now)
}

func OpenWithClock(ctx context.Context, filename string, now func() time.Time) (*Store, error) {
	if now == nil {
		now = time.Now
	}
	if filename == "" || !filepath.IsAbs(filename) {
		return nil, errors.New("Gul database path must be absolute")
	}
	path := filepath.Clean(filename)
	if err := prepareDatabaseFile(path); err != nil {
		return nil, err
	}
	writer, err := sql.Open("sqlite", databaseURL(path, false))
	if err != nil {
		return nil, err
	}
	writer.SetMaxOpenConns(1)
	writer.SetMaxIdleConns(1)
	if err := writer.PingContext(ctx); err != nil {
		writer.Close()
		return nil, err
	}
	if err := migrate(ctx, writer, path); err != nil {
		writer.Close()
		return nil, err
	}
	// A process exit can happen after a provider accepted a mutation but before
	// its response was saved. Pending transmissions are unresolved on reopen.
	if _, err := writer.ExecContext(ctx, "UPDATE provider_operation_attempts SET state='outcome_unknown' WHERE state='pending'"); err != nil {
		writer.Close()
		return nil, err
	}
	if _, err := writer.ExecContext(ctx, `UPDATE session_close_attempts SET dispatch_finished=1,
outcome_status='outcome_unknown',code='OUTCOME_UNKNOWN',next_action='RECONCILE_RUN' WHERE dispatch_finished=0`); err != nil {
		writer.Close()
		return nil, err
	}
	if _, err := writer.ExecContext(ctx, "UPDATE writer_attempt_details SET dispatch_finished=1 WHERE dispatch_finished=0"); err != nil {
		writer.Close()
		return nil, err
	}
	if _, err := writer.ExecContext(ctx, "UPDATE interrupt_attempt_details SET dispatch_finished=1 WHERE dispatch_finished=0"); err != nil {
		writer.Close()
		return nil, err
	}
	// An interrupted open retains its provisional principal-end or lease record.
	if _, err := writer.ExecContext(ctx, "UPDATE principal_cleanup_jobs SET open_pending=0 WHERE open_pending=1"); err != nil {
		writer.Close()
		return nil, err
	}
	reader, err := sql.Open("sqlite", databaseURL(path, true))
	if err != nil {
		writer.Close()
		return nil, err
	}
	reader.SetMaxOpenConns(4)
	reader.SetMaxIdleConns(4)
	if err := reader.PingContext(ctx); err != nil {
		reader.Close()
		writer.Close()
		return nil, err
	}
	return &Store{writer: writer, reader: reader, path: path, now: now}, nil
}

func prepareDatabaseFile(filename string) error {
	if err := validateOwnerOnlyComponent(filepath.Dir(filename), true); err != nil {
		return fmt.Errorf("unsafe Gul database directory: %w", err)
	}
	file, err := os.OpenFile(filename, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0600)
	if err == nil {
		if err := file.Close(); err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrExist) {
		return err
	}
	if err := validateOwnerOnlyComponent(filename, false); err != nil {
		return fmt.Errorf("unsafe Gul database file: %w", err)
	}
	return nil
}

func databaseURL(path string, readOnly bool) string {
	u := url.URL{Scheme: "file", Path: path}
	q := url.Values{}
	q.Add("_pragma", "foreign_keys(ON)")
	q.Add("_pragma", "synchronous(FULL)")
	q.Set("_busy_timeout", "5000")
	if readOnly {
		q.Set("mode", "ro")
	} else {
		q.Add("_pragma", "journal_mode(WAL)")
	}
	u.RawQuery = q.Encode()
	return u.String()
}

func (s *Store) Ready(ctx context.Context) error {
	if s == nil || s.writer == nil || s.reader == nil {
		return errors.New("Gul persistence unavailable")
	}
	if err := s.writer.PingContext(ctx); err != nil {
		return err
	}
	return s.reader.PingContext(ctx)
}

func (s *Store) Close() error {
	if s == nil {
		return nil
	}
	var err error
	if s.reader != nil {
		err = s.reader.Close()
	}
	if s.writer != nil {
		err = errors.Join(err, s.writer.Close())
	}
	return err
}

func migrate(ctx context.Context, db *sql.DB, path string) error {
	var version int
	if err := db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if version < 0 || version > schemaVersion {
		return fmt.Errorf("%w: unsupported version %d", ErrSchemaDrift, version)
	}
	if err := verifyDatabaseVersion(ctx, db, version); err != nil {
		return err
	}
	for next := version + 1; next <= schemaVersion; next++ {
		if version > 0 {
			// Each committed upgrade has its own consistent, no-overwrite rollback image.
			destination := filepath.Join(filepath.Dir(path), fmt.Sprintf(".gul-migration-v%d-%d.sqlite", next-1, time.Now().UnixNano()))
			if err := (&Store{writer: db, path: path}).Backup(ctx, destination); err != nil {
				return fmt.Errorf("Gul migration backup: %w", err)
			}
		}
		if err := applyMigration(ctx, db, next); err != nil {
			return err
		}
	}
	return verifyDatabaseVersion(ctx, db, schemaVersion)
}

func applyMigration(ctx context.Context, db *sql.DB, next int) error {
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err = conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return err
	}
	defer conn.ExecContext(context.Background(), "ROLLBACK")
	var current int
	if err = conn.QueryRowContext(ctx, "PRAGMA user_version").Scan(&current); err != nil {
		return err
	}
	if current != next-1 {
		return ErrSchemaDrift
	}
	statements := migrationStatements(next)
	if len(statements) == 0 {
		return ErrSchemaDrift
	}
	appliedAt := timestamp(time.Now())
	for _, statement := range statements {
		var args []any
		if statement == backfillDeviceSessions {
			args = []any{appliedAt}
		}
		if _, err = conn.ExecContext(ctx, statement, args...); err != nil {
			return fmt.Errorf("Gul migration %d: %w", next, err)
		}
	}
	if _, err = conn.ExecContext(ctx, "INSERT INTO schema_migrations(version,digest,applied_at) VALUES (?,?,?)", next, digestStatements(statements), appliedAt); err != nil {
		return err
	}
	if next == 1 {
		if _, err = conn.ExecContext(ctx, "INSERT INTO client_delivery_counter(id,next_sequence) VALUES (1,0)"); err != nil {
			return err
		}
	}
	if next == 13 {
		for _, statement := range engineMigrationData {
			if _, err = conn.ExecContext(ctx, statement); err != nil {
				return err
			}
		}
	}
	if next == 15 {
		for _, statement := range v2WriteMigrationData {
			if _, err = conn.ExecContext(ctx, statement); err != nil {
				return err
			}
		}
	}
	if _, err = conn.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", next)); err != nil {
		return err
	}
	_, err = conn.ExecContext(ctx, "COMMIT")
	return err
}

func verifyDatabaseVersion(ctx context.Context, db *sql.DB, version int) error {
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if version > 0 {
		for migration := 1; migration <= version; migration++ {
			var digest string
			if err = conn.QueryRowContext(ctx, "SELECT digest FROM schema_migrations WHERE version=?", migration).Scan(&digest); err != nil || digest != digestStatements(migrationStatements(migration)) {
				return ErrSchemaDrift
			}
		}
		var count int
		if err = conn.QueryRowContext(ctx, "SELECT COUNT(*) FROM schema_migrations").Scan(&count); err != nil || count != version {
			return ErrSchemaDrift
		}
	}
	return verifySchemaAt(ctx, conn, version)
}

func digestStatements(statements []string) string {
	digest := sha256.Sum256([]byte(strings.Join(statements, "\n")))
	return hex.EncodeToString(digest[:])
}

func migrationStatements(version int) []string {
	switch version {
	case 1:
		return schemaStatements
	case 2:
		return attachmentStatements
	case 3:
		return presentationStatements
	case 4:
		return sessionStatements
	case 5:
		return observationStatements
	case 6:
		return closeStatements
	case 7:
		return mutationStatements
	case 8:
		return writerReconciliationStatements
	case 9:
		return passwordAccountStatements
	case 10:
		return controllerStoreStatements
	case 11:
		return creationStatements
	case 12:
		return interruptStatements
	case 13:
		return engineStatements
	case 14:
		return foundationStatements
	case 15:
		return v2WriteStatements
	case 16:
		return v2ActionStatements
	case 17:
		return lifecycleContextStatements
	case 18:
		return v2WriterStatements
	case 19:
		return pushStatements
	case 20:
		return retirementStatements
	case 21:
		return workspaceUsageStatements
	case 22:
		return dolgoraeV2Statements
	case 23:
		return pushV2MigrationStatements
	case 24:
		return deviceSessionMigration()
	default:
		return nil
	}
}

func verifySchemaAt(ctx context.Context, conn *sql.Conn, versionLimit int) error {
	rows, err := conn.QueryContext(ctx, "SELECT type, name, sql FROM sqlite_master WHERE name NOT LIKE 'sqlite_%'")
	if err != nil {
		return err
	}
	defer rows.Close()
	expected := make(map[string]string)
	for version := 1; version <= versionLimit; version++ {
		if version == 20 {
			for _, table := range retiredOperationalTables {
				delete(expected, table)
			}
			continue
		}
		statements := migrationStatements(version)
		if version == 24 {
			expected["web_sessions"] = deviceSessionDDL(expected["web_sessions"])
			statements = deviceSessionObjects
		}
		for _, statement := range statements {
			fields := strings.Fields(statement)
			if len(fields) >= 3 && strings.EqualFold(fields[0], "DROP") {
				delete(expected, fields[2])
				continue
			}
			name := fields[2]
			if fields[1] == "UNIQUE" {
				name = fields[3]
			}
			expected[name] = statement
		}
	}
	count := 0
	for rows.Next() {
		var kind, name, statement string
		if err := rows.Scan(&kind, &name, &statement); err != nil {
			return err
		}
		if (kind != "table" && kind != "index") || expected[name] != statement {
			return fmt.Errorf("%w: schema object %s", ErrSchemaDrift, name)
		}
		count++
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if count != len(expected) {
		return fmt.Errorf("%w: table inventory", ErrSchemaDrift)
	}
	return nil
}
