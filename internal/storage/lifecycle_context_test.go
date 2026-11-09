package storage

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rootkernel/gul/internal/sessionclose"
)

func TestV16LifecycleContextMigrationPreservesExistingAttempts(t *testing.T) {
	root, err := os.MkdirTemp("/tmp", "gul-v16-lifecycle-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(root)
	raw, err := os.ReadFile("testdata/v12.golden.sqlite")
	if err != nil {
		t.Fatal(err)
	}
	filename := filepath.Join(root, "gul.sqlite")
	if err = os.WriteFile(filename, raw, 0600); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", databaseURL(filename, false))
	if err != nil {
		t.Fatal(err)
	}
	for v := 13; v <= 16; v++ {
		if err = applyMigration(t.Context(), db, v); err != nil {
			db.Close()
			t.Fatal(err)
		}
	}
	digest := strings.Repeat("a", 64)
	if _, err = db.Exec(`INSERT INTO provider_operation_attempts(operation_id,subject_id,operation_kind,request_sha256,replay_available,controller_references,state,created_at) VALUES ('legacy-rejection','golden-subject','CloseRun',?,0,'[]','resolved','2026-11-09T00:00:00Z')`, digest); err != nil {
		db.Close()
		t.Fatal(err)
	}
	if _, err = db.Exec(`INSERT INTO session_close_attempts VALUES ('legacy-rejection','golden-subject','golden-session','original-key',?,'CloseRun',0,'2026-11-09T00:00:00Z',1,'rejected','','PROVIDER_BLOCKED','OPERATOR_REPAIR')`, digest); err != nil {
		db.Close()
		t.Fatal(err)
	}
	const query = `SELECT group_concat(version || ':' || digest,'|') FROM (SELECT version,digest FROM schema_migrations WHERE version<=16 ORDER BY version)`
	var before string
	if err = db.QueryRow(query).Scan(&before); err != nil {
		db.Close()
		t.Fatal(err)
	}
	db.Close()
	s, err := Open(t.Context(), filename)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var after string
	if err = s.reader.QueryRow(query).Scan(&after); err != nil || before != after {
		t.Fatal("applied migration digests changed", err)
	}
	old, found, err := s.SessionClose().Find(t.Context(), "golden-subject", "golden-session", "original-key")
	if err != nil || !found || old.ID != "legacy-rejection" || old.RequestSHA256 != digest || old.Outcome.Status != sessionclose.Rejected || old.Outcome.Code != "PROVIDER_BLOCKED" || old.AuthoritySHA256 != "" {
		t.Fatal("legacy attempt changed or acquired invented authority", old, found, err)
	}
	var count int
	if err = s.reader.QueryRow("SELECT COUNT(*) FROM v2_lifecycle_attempt_context").Scan(&count); err != nil || count != 0 {
		t.Fatal(count, err)
	}
	if err = s.Ready(t.Context()); err != nil {
		t.Fatal(err)
	}
}
