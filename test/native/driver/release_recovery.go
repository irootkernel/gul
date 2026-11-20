package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	v2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
	"github.com/rootkernel/gul/api/generated/go/gul/v2/gulv2connect"
	"google.golang.org/protobuf/proto"
)

const releaseRecoverySchema = "gul.native-release-recovery-request/v1"
const releaseRecoveryCase = "release-recovery"
const recoveryTargetSchema = 20

type recoveryFile struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
}
type recoveryMaterials struct {
	SourceVersion int          `json:"source_version"`
	Seed          recoveryFile `json:"seed"`
	BackupScript  recoveryFile `json:"backup_script"`
	Python        recoveryFile `json:"python"`
}

func openRecoveryDatabase(path string) (*sql.DB, error) {
	return sql.Open("sqlite", (&url.URL{Scheme: "file", Path: path, RawQuery: "mode=ro&immutable=1"}).String())
}

func recoveryDatabaseVersion(path string) (int, error) {
	db, err := openRecoveryDatabase(path)
	if err != nil {
		return 0, err
	}
	defer db.Close()
	var version int
	err = db.QueryRow("PRAGMA user_version").Scan(&version)
	return version, err
}

// The seed stays immutable; only its exact approved bytes enter the empty root.
func copyRecoverySeed(seed recoveryFile, version int, data string) error {
	if version != 12 && version != 13 {
		return errors.New("unsupported recovery source schema")
	}
	info, err := os.Lstat(seed.Path)
	if err != nil {
		return err
	}
	identity, ok := info.Sys().(*syscall.Stat_t)
	if !ok || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || int(identity.Uid) != os.Getuid() || identity.Nlink != 1 || info.Size() > 8<<20 {
		return errors.New("recovery seed must be an owned private regular unlinked file")
	}
	canonical, err := filepath.EvalSymlinks(seed.Path)
	if err != nil || canonical != seed.Path || !filepath.IsAbs(seed.Path) {
		return errors.New("recovery seed alias refused")
	}
	body, err := os.ReadFile(seed.Path)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(body)
	if hex.EncodeToString(sum[:]) != seed.SHA256 {
		return errors.New("recovery seed checksum differs")
	}
	actual, err := recoveryDatabaseVersion(seed.Path)
	if err != nil || actual != version {
		return errors.New("recovery seed schema differs")
	}
	entries, err := os.ReadDir(data)
	if err != nil || len(entries) != 0 {
		return errors.New("recovery data root must be empty")
	}
	out, err := os.OpenFile(filepath.Join(data, "gul.sqlite"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, writeErr := out.Write(body)
	return errors.Join(writeErr, out.Close())
}

func recoveryHash(value any) string {
	body, err := json.Marshal(value)
	must(err)
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

func recoveryRows(db *sql.DB, query string) ([]string, error) {
	rows, err := db.Query(query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	columns, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	out := []string{}
	for rows.Next() {
		values := make([]any, len(columns))
		dest := make([]any, len(columns))
		for i := range values {
			dest[i] = &values[i]
		}
		if err := rows.Scan(dest...); err != nil {
			return nil, err
		}
		out = append(out, recoveryHash(values))
	}
	sort.Strings(out)
	return out, rows.Err()
}

func recoveryTable(name string) string { return "\"" + strings.ReplaceAll(name, "\"", "\"\"") + "\"" }

type recoveryDatabaseSnapshot struct {
	Version   int
	SchemaSHA string
	RowsSHA   string
}

func snapshotRecoveryDatabase(path string) (recoveryDatabaseSnapshot, error) {
	db, err := openRecoveryDatabase(path)
	if err != nil {
		return recoveryDatabaseSnapshot{}, err
	}
	defer db.Close()
	var snapshot recoveryDatabaseSnapshot
	if err := db.QueryRow("PRAGMA user_version").Scan(&snapshot.Version); err != nil {
		return snapshot, err
	}
	var integrity string
	if err := db.QueryRow("PRAGMA quick_check").Scan(&integrity); err != nil || integrity != "ok" {
		return snapshot, errors.New("recovery database integrity unavailable")
	}
	schema, err := recoveryRows(db, "SELECT type,name,tbl_name,sql FROM sqlite_master ORDER BY type,name")
	if err != nil {
		return snapshot, err
	}
	snapshot.SchemaSHA = recoveryHash(schema)
	tables, err := db.Query("SELECT name FROM sqlite_master WHERE type='table' ORDER BY name")
	if err != nil {
		return snapshot, err
	}
	names := []string{}
	for tables.Next() {
		var name string
		if err := tables.Scan(&name); err != nil {
			tables.Close()
			return snapshot, err
		}
		names = append(names, name)
	}
	if err := errors.Join(tables.Err(), tables.Close()); err != nil {
		return snapshot, err
	}
	data := map[string][]string{}
	for _, name := range names {
		data[name], err = recoveryRows(db, "SELECT * FROM "+recoveryTable(name))
		if err != nil {
			return snapshot, err
		}
	}
	snapshot.RowsSHA = recoveryHash(data)
	return snapshot, nil
}

func captureRecoveryLegacy(path string, version int) (map[string][]string, error) {
	db, err := openRecoveryDatabase(path)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	tables := []string{"app_account", "primary_session_bindings", "controller_binding_references", "controller_credential_metadata", "workspace_attachments", "provider_operation_attempts", "runtime_attachments", "runtime_timeline_cache"}
	if version >= 13 {
		tables = append(tables, "drafts", "submit_attempts", "session_modes")
	}
	out := map[string][]string{}
	for _, table := range tables {
		out[table], err = recoveryRows(db, "SELECT * FROM "+recoveryTable(table))
		if err != nil {
			return nil, err
		}
	}
	out["schema_migrations"], err = recoveryRows(db, fmt.Sprintf("SELECT version,digest FROM schema_migrations WHERE version<=%d", version))
	return out, err
}

func checkRecoveryLegacy(path string, version int, before map[string][]string, retired bool) error {
	after, err := captureRecoveryLegacyTables(path, version, before, retired)
	if err != nil {
		return err
	}
	for name, wanted := range before {
		if !retired && (name == "runtime_attachments" || name == "runtime_timeline_cache" || name == "session_modes") {
			continue
		}
		counts := map[string]int{}
		for _, row := range after[name] {
			counts[row]++
		}
		for _, row := range wanted {
			if counts[row] == 0 {
				return errors.New("recovery lost original legacy row at " + name)
			}
			counts[row]--
		}
	}
	return nil
}

func captureRecoveryLegacyTables(path string, version int, before map[string][]string, retired bool) (map[string][]string, error) {
	db, err := openRecoveryDatabase(path)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	out := map[string][]string{}
	for name := range before {
		if !retired && (name == "runtime_attachments" || name == "runtime_timeline_cache" || name == "session_modes") {
			continue
		}
		query := "SELECT * FROM " + recoveryTable(name)
		if name == "schema_migrations" {
			query = fmt.Sprintf("SELECT version,digest FROM schema_migrations WHERE version<=%d", version)
		}
		out[name], err = recoveryRows(db, query)
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

func recoveryInventory(root string) (string, error) {
	files := map[string]any{}
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if entry.IsDir() {
			files[relative] = info.Mode().Perm()
		} else if info.Mode().IsRegular() {
			files[relative] = []any{info.Mode().Perm(), info.Size(), digestFile(path)}
		} else {
			return errors.New("unexpected recovery source entry")
		}
		return nil
	})
	return recoveryHash(files), err
}

func runReleaseRecoveryMain(body []byte, approval string) {
	requireNativeDriverBuild()
	var input struct {
		request
		RunRoot              string            `json:"run_root"`
		Cases                []string          `json:"cases"`
		DevelopmentCandidate string            `json:"development_candidate"`
		H3Commit             string            `json:"h3_commit"`
		Recovery             recoveryMaterials `json:"recovery"`
	}
	must(json.Unmarshal(body, &input))
	if input.Schema != releaseRecoverySchema || len(input.Cases) != 1 || input.Cases[0] != releaseRecoveryCase || input.Recovery.Seed.Path != filepath.Join(input.RunRoot, "legacy-gul.sqlite") {
		panic("closed release recovery request required")
	}
	candidate, err := functionalDevelopmentCandidate(releaseLifecycleCase, input.DevelopmentCandidate, input.H3Commit, input.Images)
	must(err)
	names, err := functionalImageNames(releaseLifecycleCase, "", input.Images)
	must(err)
	for _, name := range names {
		if digestFile(input.Images[name].Path) != input.Images[name].SHA256 {
			panic("release recovery image changed")
		}
	}
	must(checkReleaseLifecycleImage(input.Images["gul"].Path))
	for _, file := range []recoveryFile{input.Recovery.BackupScript, input.Recovery.Python} {
		if digestFile(file.Path) != file.SHA256 {
			panic("recovery tool changed")
		}
	}
	evidence, err := os.OpenFile(filepath.Join(input.Home, "functional-events.jsonl"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	must(err)
	defer evidence.Close()
	r := &runner{input: input.request, developmentCandidate: candidate, evidence: evidence, lastTurn: map[string]string{},
		preexistingNative: nativeCandidates(string(nativeProcessTable()), input.Images["codex"].Path, os.Getuid(), nil)}
	defer func() {
		failure := recover()
		logical := true
		if len(r.sessions) > 0 && r.command == nil {
			if err := r.start(); err != nil {
				logical = false
			}
		}
		for _, id := range r.sessions {
			if prior := r.closes[id]; prior != nil && prior.ObservedClosed {
				continue
			}
			if r.command == nil || r.http == nil {
				logical = false
				continue
			}
			if err := r.settleFunctionalSession(releaseRecoveryCase, id); err != nil {
				logical = false
			}
		}
		if logical {
			if err := r.stop(); err != nil {
				logical = false
			}
		}
		_ = json.NewEncoder(os.Stdout).Encode(map[string]any{"schema": "gul.native-release-recovery-driver/v1", "source_version": input.Recovery.SourceVersion, "functional_complete": failure == nil, "logical_cleanup": logical, "failure": fmt.Sprint(failure), "full_task_pass": false})
		if failure != nil || !logical {
			os.Exit(1)
		}
	}()
	must(copyRecoverySeed(input.Recovery.Seed, input.Recovery.SourceVersion, input.Data))
	provisioning, err := os.ReadFile(input.ProvisioningFile)
	must(err)
	must(os.WriteFile(filepath.Join(input.Data, "provisioning-input.json"), provisioning, 0600))
	legacy, err := captureRecoveryLegacy(input.Recovery.Seed.Path, input.Recovery.SourceVersion)
	must(err)
	seedSnapshot, err := snapshotRecoveryDatabase(input.Recovery.Seed.Path)
	must(err)
	sourceInventory, err := recoveryInventory(input.Data)
	must(err)
	backups := filepath.Join(input.RunRoot, "recovery-backups")
	must(os.Mkdir(backups, 0700))
	operations := 0
	document := func(args ...string) string {
		for _, file := range []recoveryFile{input.Recovery.BackupScript, input.Recovery.Python} {
			if digestFile(file.Path) != file.SHA256 {
				panic("recovery tool changed during rehearsal")
			}
		}
		operations++
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		command := exec.CommandContext(ctx, input.Recovery.Python.Path, append([]string{"-B", input.Recovery.BackupScript.Path}, args...)...)
		command.Env = []string{"HOME=" + input.Home, "TMPDIR=" + filepath.Join(input.RunRoot, "t"), "PATH=/usr/bin:/bin:/usr/sbin:/sbin", "LANG=C", "LC_ALL=C"}
		command.Dir = input.RunRoot
		output, err := command.CombinedOutput()
		if err != nil {
			_ = os.WriteFile(filepath.Join(input.Home, fmt.Sprintf("recovery-document-error-%d.log", operations)), output, 0600)
			panic("documented recovery command failed: " + args[0])
		}
		return strings.TrimSpace(string(output))
	}
	backup := func(data string) string {
		p := document("backup", "--data-directory", data, "--provider-home", input.Home, "--workspace-root", input.Workspace, "--destination", backups)
		if filepath.Dir(p) != backups {
			panic("backup returned an unexpected package")
		}
		document("verify", "--backup", p)
		return p
	}
	preUpgrade := backup(input.Data)
	preUpgradeSnapshot, err := snapshotRecoveryDatabase(filepath.Join(preUpgrade, "gul", "gul.sqlite"))
	must(err)
	if preUpgradeSnapshot != seedSnapshot {
		panic("pre-upgrade backup changed original schema or rows")
	}
	upgrade := filepath.Join(input.RunRoot, "recovery-upgrade")
	document("restore-data", "--backup", preUpgrade, "--destination", upgrade)
	r.input.Data = upgrade
	must(r.start())
	workspace := gulv2connect.NewWorkspaceServiceClient(r.http, r.origin)
	registered, err := workspace.Register(context.Background(), auth(r, &v2.WorkspaceServiceRegisterRequest{RootId: "root-1", RelativePath: "."}, true))
	must(err)
	if registered.Msg.Workspace == nil {
		panic("recovery fixture workspace was not registered")
	}
	created := r.createMode(registered.Msg.Workspace.WorkspaceId, "release-recovery", "GUL_GATE_B_NEXT recovery-before", v2.SessionMode_SESSION_MODE_READ_ONLY)
	id := created.Session.SessionId
	r.final(id)
	firstTurn := r.lastTurn[id]
	r.save(id, "recovery retained draft")
	draft, err := r.sessionClient().GetDraft(context.Background(), auth(r, &v2.GetDraftRequest{SessionId: id}, false))
	must(err)
	before, err := readReplacementState(context.Background(), filepath.Join(upgrade, "gul.sqlite"), id, "native-create-release-recovery")
	must(err)
	must(r.stop())
	currentSnapshot, err := snapshotRecoveryDatabase(filepath.Join(upgrade, "gul.sqlite"))
	must(err)
	if currentSnapshot.Version != recoveryTargetSchema {
		panic("intended Gul did not migrate to the current schema")
	}
	carriers := filepath.Join(input.Home, ".dolgorae", "controller-carriers", "gul")
	carrierInventory, err := recoveryInventory(carriers)
	must(err)
	must(checkRecoveryLegacy(filepath.Join(upgrade, "gul.sqlite"), input.Recovery.SourceVersion, legacy, false))
	migrationImages, err := filepath.Glob(filepath.Join(upgrade, ".gul-migration-*.sqlite"))
	must(err)
	if len(migrationImages) == 0 {
		panic("actual Gul migration backup missing")
	}
	migrations := []map[string]any{}
	for _, path := range migrationImages {
		version, err := recoveryDatabaseVersion(path)
		must(err)
		if version < input.Recovery.SourceVersion || version >= recoveryTargetSchema {
			panic("migration backup schema outside the rehearsed range")
		}
		must(checkRecoveryLegacy(path, input.Recovery.SourceVersion, legacy, true))
		migrations = append(migrations, map[string]any{"path": path, "sha256": digestFile(path), "schema_version": version})
	}
	paired := backup(upgrade)
	pairedSnapshot, err := snapshotRecoveryDatabase(filepath.Join(paired, "gul", "gul.sqlite"))
	must(err)
	if pairedSnapshot != currentSnapshot {
		panic("paired backup changed stopped Gul schema or rows")
	}
	restored := filepath.Join(input.RunRoot, "recovery-restored")
	document("restore-data", "--backup", paired, "--destination", restored)
	restoredSnapshot, err := snapshotRecoveryDatabase(filepath.Join(restored, "gul.sqlite"))
	must(err)
	if restoredSnapshot != currentSnapshot {
		panic("Gul-only restore changed schema or rows")
	}
	for _, migration := range migrations {
		path := migration["path"].(string)
		copy := filepath.Join(restored, filepath.Base(path))
		originalSnapshot, err := snapshotRecoveryDatabase(path)
		must(err)
		copySnapshot, err := snapshotRecoveryDatabase(copy)
		must(err)
		if copySnapshot != originalSnapshot {
			panic("Gul-only restore changed automatic migration backup schema or rows")
		}
		migration["restored_sha256"] = digestFile(copy)
		migration["restored_logical_match"] = true
	}
	r.input.Data = restored
	must(r.start())
	after, err := readReplacementState(context.Background(), filepath.Join(restored, "gul.sqlite"), id, "native-create-release-recovery")
	must(err)
	if !sameReplacementState(before, after) || after.Schema != recoveryTargetSchema {
		panic("restored Gul changed original binding/creation/Run/Controller/draft")
	}
	restoredDraft, err := r.sessionClient().GetDraft(context.Background(), auth(r, &v2.GetDraftRequest{SessionId: id}, false))
	must(err)
	if !proto.Equal(draft.Msg, restoredDraft.Msg) {
		panic("public restored draft differs")
	}
	r.record("restored-draft", restoredDraft.Msg)
	r.send(id, "GUL_GATE_B_NEXT recovery-after", "release-recovery-after")
	r.final(id)
	if firstTurn == "" || r.lastTurn[id] == firstTurn {
		panic("restored Gul did not accept a distinct follow-up Turn")
	}
	must(r.close(id, "release-recovery-close"))
	must(r.stop())
	restoredCarriers, err := recoveryInventory(carriers)
	must(err)
	if restoredCarriers != carrierInventory {
		panic("Gul-only restore changed provider controller carrier bytes or modes")
	}
	afterInventory, err := recoveryInventory(input.Data)
	must(err)
	if afterInventory != sourceInventory || digestFile(input.Recovery.Seed.Path) != input.Recovery.Seed.SHA256 {
		panic("rehearsal changed original seed/data")
	}
	must(writeM2PrivateReceiptAtomic(filepath.Join(input.Home, "release-recovery-proof.json"), map[string]any{
		"schema": "gul.native-release-recovery-proof/v1", "approval_sha256": approval,
		"source_version": input.Recovery.SourceVersion, "target_schema": currentSnapshot.Version,
		"seed_sha256": input.Recovery.Seed.SHA256, "source_data_unchanged": true,
		"pre_upgrade_backup": preUpgrade, "paired_backup": paired, "restored_directory": restored,
		"paired_manifest_sha256":        digestFile(filepath.Join(paired, "manifest.json")),
		"carriers_sha256":               digestFile(filepath.Join(paired, "carriers.json")),
		"live_carrier_inventory_sha256": carrierInventory, "live_carriers_unchanged": true,
		"migration_backups": migrations, "legacy_rows_and_digests_preserved": true,
		"stopped_backup_and_restore_full_logical_match": true, "original_binding_preserved": true,
		"binding": after, "gul_session_id": id, "first_turn_id": firstTurn, "second_turn_id": r.lastTurn[id],
		"public_draft_preserved": true, "original_close_observed": true, "provider_namespace_restored": false,
		"document_commands": operations, "full_task_pass": false,
	}))
}
