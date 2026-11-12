package storage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func legacyRows(t *testing.T, db *sql.DB, query string) [][]any {
	t.Helper()
	rows, err := db.Query(query)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	columns, err := rows.Columns()
	if err != nil {
		t.Fatal(err)
	}
	var out [][]any
	for rows.Next() {
		values := make([]any, len(columns))
		dest := make([]any, len(columns))
		for i := range values {
			dest[i] = &values[i]
		}
		if err := rows.Scan(dest...); err != nil {
			t.Fatal(err)
		}
		out = append(out, values)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestV2UpgradeRestoresActualV12V13V15SchemaDataAndPrivateCarrierBackup(t *testing.T) {
	retired := map[string]bool{}
	for _, table := range retiredOperationalTables {
		retired[table] = true
	}
	for _, version := range []int{12, 13, 15} {
		t.Run(fmt.Sprint(version), func(t *testing.T) {
			temporary, err := os.MkdirTemp("/tmp", "gul-t1-upgrade-")
			if err != nil {
				t.Fatal(err)
			}
			root, err := filepath.EvalSymlinks(temporary)
			if err != nil {
				os.RemoveAll(temporary)
				t.Fatal(err)
			}
			defer os.RemoveAll(root)
			for _, dir := range []string{"data/legacy-attachments", "data/v2-writes/attachments", "data/v2-writes/replay", "home/.dolgorae/controller-carriers/gul/installation", "workspace/.dolgorae", "backups", "scratch"} {
				if err := os.MkdirAll(filepath.Join(root, dir), 0700); err != nil {
					t.Fatal(err)
				}
			}
			golden, err := os.ReadFile("testdata/v12.golden.sqlite")
			if err != nil {
				t.Fatal(err)
			}
			filename := filepath.Join(root, "data", "gul.sqlite")
			if err := os.WriteFile(filename, golden, 0600); err != nil {
				t.Fatal(err)
			}
			db, err := sql.Open("sqlite", databaseURL(filename, false))
			if err != nil {
				t.Fatal(err)
			}
			if version >= 13 {
				if err := applyMigration(t.Context(), db, 13); err != nil {
					t.Fatal(err)
				}
				if _, err := db.Exec("INSERT INTO drafts VALUES('golden-subject','golden-session','legacy editable draft','7|2026-11-07T00:00:00Z')"); err != nil {
					t.Fatal(err)
				}
			}
			if version == 15 {
				for _, v := range []int{14, 15} {
					if err := applyMigration(t.Context(), db, v); err != nil {
						t.Fatal(err)
					}
				}
			}
			for _, statement := range []string{
				"INSERT INTO controller_binding_references VALUES('golden-binding','golden-subject','controller-carriers/gul/installation/controller.json','controller','healthy')",
				"INSERT INTO controller_credential_metadata(binding_id,generation,instance_id,file_identity) VALUES('golden-binding','1','fixture-instance','{}')",
				"INSERT INTO runtime_attachments VALUES('golden-subject','legacy-runtime','2026-11-07T00:00:00Z')",
				"INSERT INTO runtime_timeline_cache VALUES('golden-subject','golden-session','legacy-head')",
				"INSERT INTO provider_operation_attempts VALUES('resolved-identity','golden-subject','StartRun','accepted-digest',NULL,0,'[]','resolved','2026-11-07T00:00:00Z')",
			} {
				if _, err := db.Exec(statement); err != nil {
					t.Fatal(err)
				}
			}
			if version == 15 {
				for _, state := range []string{"accepted", "unknown"} {
					id := "t1-" + state
					if _, err := db.Exec("INSERT INTO submit_attempts VALUES(?, 'golden-subject','golden-session',?,'original-digest','1','1',?,'2026-11-07T00:00:00Z')", id, "key-"+id, state); err != nil {
						t.Fatal(err)
					}
					if _, err := db.Exec(`INSERT INTO submit_attempt_details(subject_id,session_id,attempt_id,client_attempt_id,consumed_draft_revision,provider_workspace_id,run_id,had_unknown,write_intent,expected_state_revision,head_before,idempotency_key,credential_id,controller_id,controller_generation,principal_ref,replay_relpath,replay_sha256,updated_at)
VALUES('golden-subject','golden-session',?,?,1,'provider-workspace','golden-run',1,'write',1,'1',?,'golden-binding','controller',1,'original-principal','replay/t1-submit.pb',?,'2026-11-07T00:00:00Z')`, id, "client-"+id, "key-"+id, strings.Repeat("a", 64)); err != nil {
						t.Fatal(err)
					}
				}
				for _, q := range []string{
					"INSERT INTO session_attachments VALUES('golden-subject','golden-session','shared-image','image/png',11,'" + strings.Repeat("b", 64) + "','auto','image.png',0,'2026-11-07T00:00:00Z')",
					"INSERT INTO draft_attachment_refs VALUES('golden-subject','golden-session',0,'shared-image')",
					"INSERT INTO submit_attempt_attachments VALUES('golden-subject','golden-session','t1-unknown',0,'shared-image')",
					"INSERT INTO session_submit_locks VALUES('golden-subject','golden-session','t1-unknown')",
				} {
					if _, err := db.Exec(q); err != nil {
						t.Fatal(err)
					}
				}
			}
			schemas := legacyRows(t, db, "SELECT name,sql FROM sqlite_master WHERE type='table' ORDER BY name")
			digests := legacyRows(t, db, "SELECT version,digest FROM schema_migrations ORDER BY version")
			tables := []string{"primary_session_bindings", "controller_binding_references", "controller_credential_metadata", "workspace_attachments", "runtime_attachments", "runtime_timeline_cache", "provider_operation_attempts"}
			if version >= 13 {
				tables = append(tables, "drafts", "submit_attempts")
			}
			if version == 15 {
				for _, statement := range v2WriteStatements {
					tables = append(tables, strings.Fields(statement)[2])
				}
				tables = append(tables, "session_foundation")
			}
			before := make(map[string][][]any)
			for _, table := range tables {
				before[table] = legacyRows(t, db, "SELECT * FROM "+table+" ORDER BY 1,2")
			}
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}
			files := map[string][]byte{
				"data/v2-writes/attachments/image.png":                                []byte("image-bytes"),
				"data/v2-writes/replay/t1-submit.pb":                                  []byte("immutable submitted material"),
				"data/legacy-attachments/image.png":                                   []byte("legacy-attachment-bytes"),
				"home/.dolgorae/controller-carriers/gul/installation/controller.json": []byte("{\"capability\":\"synthetic-fixture-only\"}"),
				"workspace/.dolgorae/state.json":                                      []byte("{\"fixture\":true}"),
			}
			for name, data := range files {
				if err := os.WriteFile(filepath.Join(root, name), data, 0600); err != nil {
					t.Fatal(err)
				}
			}
			sourceDB, err := os.ReadFile(filename)
			if err != nil {
				t.Fatal(err)
			}
			run := func(args ...string) string {
				t.Helper()
				ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
				defer cancel()
				command := exec.CommandContext(ctx, "python3", append([]string{"-B", "../../scripts/backup-gul.py"}, args...)...)
				output, err := command.CombinedOutput()
				if err != nil {
					t.Fatalf("fixture backup command: %v: %s", err, output)
				}
				return strings.TrimSpace(string(output))
			}
			packagePath := run("backup", "--data-directory", filepath.Join(root, "data"), "--provider-home", filepath.Join(root, "home"), "--workspace-root", filepath.Join(root, "workspace"), "--destination", filepath.Join(root, "backups"))
			backupDB, err := os.ReadFile(filepath.Join(packagePath, "gul", "gul.sqlite"))
			if err != nil {
				t.Fatal(err)
			}
			carriers, err := os.ReadFile(filepath.Join(packagePath, "carriers.json"))
			if err != nil {
				t.Fatal(err)
			}
			var manifest []struct {
				ControllerID string `json:"controller_id"`
				SHA256       string `json:"sha256"`
			}
			if err := json.Unmarshal(carriers, &manifest); err != nil {
				t.Fatal(err)
			}
			carrierHash := sha256.Sum256(files["home/.dolgorae/controller-carriers/gul/installation/controller.json"])
			if len(manifest) != 1 || manifest[0].ControllerID != "controller" || manifest[0].SHA256 != hex.EncodeToString(carrierHash[:]) {
				t.Fatal("private carrier manifest lost", string(carriers))
			}
			restored := filepath.Join(root, "scratch", "restored")
			run("restore-data", "--backup", packagePath, "--destination", restored)
			raw, err := sql.Open("sqlite", databaseURL(filepath.Join(restored, "gul.sqlite"), true))
			if err != nil {
				t.Fatal(err)
			}
			if err := verifyDatabaseVersion(t.Context(), raw, version); err != nil {
				t.Fatal("actual restored historical schema changed", err)
			}
			if err := raw.Close(); err != nil {
				t.Fatal(err)
			}
			store, err := Open(t.Context(), filepath.Join(restored, "gul.sqlite"))
			if err != nil {
				t.Fatal(err)
			}
			assertRetiredInventory(t, store)
			// The consistent pre-drop image retains the discarded cache rows;
			// the final schema intentionally does not keep these projections.
			dropImages, err := filepath.Glob(filepath.Join(restored, ".gul-migration-v19-*.sqlite"))
			if err != nil || len(dropImages) != 1 {
				t.Fatal("missing pre-drop backup", err)
			}
			preDrop, err := sql.Open("sqlite", databaseURL(dropImages[0], true))
			if err != nil {
				t.Fatal(err)
			}
			if err := verifyDatabaseVersion(t.Context(), preDrop, 19); err != nil {
				t.Fatal("pre-drop schema", err)
			}
			for _, table := range tables {
				if retired[table] && !reflect.DeepEqual(legacyRows(t, preDrop, "SELECT * FROM "+table+" ORDER BY 1,2"), before[table]) {
					t.Fatal("pre-drop cache image changed", table)
				}
			}
			if err := preDrop.Close(); err != nil {
				t.Fatal(err)
			}
			for _, schema := range schemas {
				if retired[schema[0].(string)] {
					continue
				}
				var actual string
				if err := store.reader.QueryRow("SELECT sql FROM sqlite_master WHERE name=?", schema[0]).Scan(&actual); err != nil || actual != schema[1] {
					t.Fatal("historical schema changed", schema[0], err)
				}
			}
			if got := legacyRows(t, store.reader, fmt.Sprintf("SELECT version,digest FROM schema_migrations WHERE version<=%d ORDER BY version", version)); !reflect.DeepEqual(got, digests) {
				t.Fatal("historical migration digests changed")
			}
			for _, table := range tables {
				if retired[table] {
					continue
				}
				if got := legacyRows(t, store.reader, "SELECT * FROM "+table+" ORDER BY 1,2"); !reflect.DeepEqual(got, before[table]) {
					t.Fatal("historical identities/data changed", table)
				}
			}
			var currentVersion int
			if err := store.reader.QueryRow("PRAGMA user_version").Scan(&currentVersion); err != nil || currentVersion != schemaVersion {
				t.Fatal(currentVersion, err)
			}
			currentBackup := filepath.Join(root, "scratch", "upgraded.sqlite")
			if err := store.Backup(t.Context(), currentBackup); err != nil {
				t.Fatal(err)
			}
			reopened, err := Open(t.Context(), currentBackup)
			if err != nil {
				t.Fatal(err)
			}
			for _, table := range tables {
				if retired[table] {
					continue
				}
				if got := legacyRows(t, reopened.reader, "SELECT * FROM "+table+" ORDER BY 1,2"); !reflect.DeepEqual(got, before[table]) {
					t.Fatal("upgraded VACUUM INTO restore lost records", table)
				}
			}
			if err := reopened.Close(); err != nil {
				t.Fatal(err)
			}
			if err := store.Close(); err != nil {
				t.Fatal(err)
			}
			for name, data := range files {
				got, err := os.ReadFile(filepath.Join(root, name))
				if err != nil || !bytes.Equal(got, data) {
					t.Fatal("source carrier/attachment changed", name, err)
				}
			}
			image, err := os.ReadFile(filepath.Join(restored, "legacy-attachments/image.png"))
			if err != nil || !bytes.Equal(image, files["data/legacy-attachments/image.png"]) {
				t.Fatal("legacy attachment not restored", err)
			}
			afterSource, err := os.ReadFile(filename)
			if err != nil || !bytes.Equal(afterSource, sourceDB) {
				t.Fatal("source database changed", err)
			}
			afterBackup, err := os.ReadFile(filepath.Join(packagePath, "gul", "gul.sqlite"))
			if err != nil || !bytes.Equal(afterBackup, backupDB) {
				t.Fatal("original backup changed", err)
			}
			if _, err := os.Stat(filepath.Join(restored, ".dolgorae")); !os.IsNotExist(err) {
				t.Fatal("Gul-only restore wrote provider state", err)
			}
			run("verify", "--backup", packagePath)
		})
	}
}
