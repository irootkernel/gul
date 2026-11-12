//go:build native_gate_b && !release && darwin

package storage

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	bindingmodel "github.com/rootkernel/gul/internal/controller/model"
	"github.com/rootkernel/gul/internal/engine"
	"modernc.org/sqlite"
)

const nativeSyntheticClosedPrefix = "m2-synthetic-closed-"

type ClosedBenchmarkSeedReceipt struct {
	Schema                 string   `json:"schema"`
	DBPath                 string   `json:"db_path"`
	SubjectID              string   `json:"subject_id"`
	TemplateSessionID      string   `json:"template_session_id"`
	SeededCount            int      `json:"seeded_count"`
	SyntheticSessionIDs    []string `json:"synthetic_session_ids"`
	ProviderRunsFabricated bool     `json:"provider_runs_fabricated"`
	SeededAt               string   `json:"seeded_at"`
}

type LocalActorReadMeasurement struct {
	Schema                        string   `json:"schema"`
	DBPath                        string   `json:"db_path"`
	SubjectID                     string   `json:"subject_id"`
	ActiveNativeSessionCount      int      `json:"active_native_session_count"`
	ActiveNativeSessionIDs        []string `json:"active_native_session_ids"`
	CoexistingSyntheticClosedRows int      `json:"coexisting_synthetic_closed_rows"`
	TotalRowsInDB                 int      `json:"total_rows_in_db"`
	OperationsMeasured            int      `json:"operations_measured"`
	SQLQueries                    int      `json:"sql_queries"`
	ReturnedRows                  int      `json:"returned_rows"`
	ReturnedValueBytes            int      `json:"returned_value_bytes"`
	QueriesPerRead                float64  `json:"queries_per_read"`
	RowsPerRead                   float64  `json:"rows_per_read"`
	BytesPerRead                  float64  `json:"bytes_per_read"`
	AllQueriesScopedBySessionID   bool     `json:"all_queries_scoped_by_session_id"`
	UnscopedHistoryScans          int      `json:"unscoped_history_scans"`
	TotalDurationMS               float64  `json:"total_duration_ms"`
	P95DurationMS                 float64  `json:"p95_duration_ms"`
	MaxDurationMS                 float64  `json:"max_duration_ms"`
	PhysicalDiskIO                string   `json:"physical_disk_io"`
	MeasurementKind               string   `json:"measurement_kind"`
	MeasuredAt                    string   `json:"measured_at"`
}

type nativeReadMeter struct {
	mu            sync.Mutex
	queries       int
	rows          int
	bytes         int
	scoped        bool
	unscopedScans int
}

type nativeMeteredDriver struct {
	base  driver.Driver
	meter *nativeReadMeter
}

type nativeMeteredConnector struct {
	driver *nativeMeteredDriver
	dsn    string
}

type nativeMeteredConn struct {
	driver.Conn
	meter *nativeReadMeter
}

type nativeMeteredRows struct {
	driver.Rows
	meter *nativeReadMeter
}

func (c nativeMeteredConnector) Connect(context.Context) (driver.Conn, error) {
	return c.driver.Open(c.dsn)
}

func (c nativeMeteredConnector) Driver() driver.Driver { return c.driver }

func (d *nativeMeteredDriver) Open(name string) (driver.Conn, error) {
	conn, err := d.base.Open(name)
	if err != nil {
		return nil, err
	}
	return &nativeMeteredConn{Conn: conn, meter: d.meter}, nil
}

func (c *nativeMeteredConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	rows, err := c.Conn.(driver.QueryerContext).QueryContext(ctx, query, args)
	if err != nil {
		return nil, err
	}
	c.meter.mu.Lock()
	c.meter.queries++
	isScoped := strings.Contains(query, "WHERE p.subject_id=? AND p.session_id=?") && len(args) == 2
	c.meter.scoped = c.meter.scoped && isScoped
	if !isScoped {
		c.meter.unscopedScans++
	}
	c.meter.mu.Unlock()
	return &nativeMeteredRows{Rows: rows, meter: c.meter}, nil
}

func (r *nativeMeteredRows) Next(dest []driver.Value) error {
	if err := r.Rows.Next(dest); err != nil {
		return err
	}
	r.meter.mu.Lock()
	defer r.meter.mu.Unlock()
	r.meter.rows++
	for _, value := range dest {
		switch typed := value.(type) {
		case string:
			r.meter.bytes += len(typed)
		case []byte:
			r.meter.bytes += len(typed)
		case int64:
			r.meter.bytes += 8
		case float64:
			r.meter.bytes += 8
		case bool:
			r.meter.bytes++
		case time.Time:
			r.meter.bytes += len(typed.Format(time.RFC3339Nano))
		}
	}
	return nil
}

func validateIsolatedNativePath(path string) (string, error) {
	cleaned := filepath.Clean(path)
	if !filepath.IsAbs(cleaned) || (!strings.HasPrefix(cleaned, "/private/tmp/") && !strings.HasPrefix(cleaned, "/tmp/")) {
		return "", errors.New("native M2 storage helper requires an isolated /private/tmp path")
	}
	return cleaned, nil
}

func validateExistingDatabaseFile(filename string) (string, error) {
	if filename == "" || !filepath.IsAbs(filename) {
		return "", errors.New("Gul database path must be absolute")
	}
	cleaned := filepath.Clean(filename)
	if err := validateOwnerOnlyComponent(filepath.Dir(cleaned), true); err != nil {
		return "", fmt.Errorf("unsafe Gul database directory: %w", err)
	}
	if err := validateOwnerOnlyComponent(cleaned, false); err != nil {
		return "", fmt.Errorf("unsafe Gul database file: %w", err)
	}
	return cleaned, nil
}

func verifyExistingDatabaseSchema(ctx context.Context, db *sql.DB) error {
	var version int
	if err := db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if version != schemaVersion {
		return fmt.Errorf("%w: version %d != %d", ErrSchemaDrift, version, schemaVersion)
	}
	return verifyDatabaseVersion(ctx, db, schemaVersion)
}

func openNativeExistingReadOnlyStore(ctx context.Context, filename string) (*Store, error) {
	cleaned, err := validateExistingDatabaseFile(filename)
	if err != nil {
		return nil, err
	}
	reader, err := sql.Open("sqlite", databaseURL(cleaned, true))
	if err != nil {
		return nil, err
	}
	reader.SetMaxOpenConns(4)
	reader.SetMaxIdleConns(4)
	if err := reader.PingContext(ctx); err != nil {
		_ = reader.Close()
		return nil, err
	}
	if err := verifyExistingDatabaseSchema(ctx, reader); err != nil {
		_ = reader.Close()
		return nil, err
	}
	return &Store{reader: reader}, nil
}

func openNativeExistingWriterDB(ctx context.Context, filename string) (*sql.DB, error) {
	cleaned, err := validateExistingDatabaseFile(filename)
	if err != nil {
		return nil, err
	}
	writer, err := sql.Open("sqlite", databaseURL(cleaned, false)+"&mode=rw")
	if err != nil {
		return nil, err
	}
	writer.SetMaxOpenConns(1)
	writer.SetMaxIdleConns(1)
	if err := writer.PingContext(ctx); err != nil {
		_ = writer.Close()
		return nil, err
	}
	if err := verifyExistingDatabaseSchema(ctx, writer); err != nil {
		_ = writer.Close()
		return nil, err
	}
	return writer, nil
}

func writeOwnerOnlyJSON(path string, value any) error {
	cleaned, err := validateIsolatedNativePath(path)
	if err != nil {
		return err
	}
	dir := filepath.Dir(cleaned)
	if err := validateOwnerOnlyComponent(dir, true); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".gul-native-m2-*")
	if err != nil {
		return err
	}
	tmpName := f.Name()
	defer os.Remove(tmpName)
	if err := f.Chmod(0o600); err != nil {
		_ = f.Close()
		return err
	}
	enc := json.NewEncoder(f)
	enc.SetIndent("", "  ")
	writeErr := enc.Encode(value)
	syncErr := f.Sync()
	closeErr := f.Close()
	if writeErr != nil {
		return writeErr
	}
	if syncErr != nil {
		return syncErr
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(tmpName, cleaned)
}

// ResolveNativeM2PersistedProviderRunID resolves a Gul session's persisted provider
// RunID from an existing SQLite DB in read-only mode without running Open recovery.
func ResolveNativeM2PersistedProviderRunID(ctx context.Context, dbPath, gulSessionID string) (string, error) {
	if gulSessionID == "" {
		return "", errors.New("gulSessionID must not be empty")
	}
	if strings.HasPrefix(gulSessionID, nativeSyntheticClosedPrefix) {
		return "", fmt.Errorf("synthetic closed cache row %q has no provider RunID", gulSessionID)
	}
	store, err := openNativeExistingReadOnlyStore(ctx, dbPath)
	if err != nil {
		return "", err
	}
	defer store.Close()

	repo := store.Engine()
	bindings, err := repo.Bindings(ctx)
	if err != nil {
		return "", err
	}
	var matched []bindingmodel.Binding
	for _, b := range bindings {
		if b.ID == gulSessionID {
			matched = append(matched, b)
		}
	}
	if len(matched) == 0 {
		return "", fmt.Errorf("no persisted binding found in %s for Gul session %s", dbPath, gulSessionID)
	}
	if len(matched) > 1 {
		return "", fmt.Errorf("ambiguous persisted binding in %s for Gul session %s", dbPath, gulSessionID)
	}
	binding, err := repo.Binding(ctx, matched[0].SubjectID, gulSessionID)
	if err != nil {
		return "", err
	}
	summary, err := repo.Get(ctx, binding.SubjectID, gulSessionID)
	if err != nil {
		return "", err
	}
	if summary.ID != gulSessionID || binding.RunID == "" || strings.HasPrefix(binding.RunID, nativeSyntheticClosedPrefix) {
		return "", fmt.Errorf("persisted binding for Gul session %s has invalid provider RunID %q", gulSessionID, binding.RunID)
	}
	return binding.RunID, nil
}

// SeedNativeM2ClosedBenchmarkRows seeds bounded synthetic CLOSED Gul-cache rows into
// the isolated native-case SQLite DB before warmup without fabricating provider runs
// or invoking Open startup recovery rewrites on the live database.
func SeedNativeM2ClosedBenchmarkRows(ctx context.Context, dbPath string, count int, workspaceRoot string, receiptPath string) (*ClosedBenchmarkSeedReceipt, error) {
	cleanedDB, err := validateIsolatedNativePath(dbPath)
	if err != nil {
		return nil, err
	}
	if _, err := validateIsolatedNativePath(workspaceRoot); err != nil {
		return nil, err
	}
	if count <= 0 || count > 500 {
		return nil, fmt.Errorf("invalid synthetic closed row count %d (expected 1..500)", count)
	}
	writer, err := openNativeExistingWriterDB(ctx, cleanedDB)
	if err != nil {
		return nil, err
	}
	defer writer.Close()

	tx, err := writer.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	var subjectID, templateSessionID, workspaceID string
	if err := tx.QueryRowContext(
		ctx,
		`SELECT subject_id, session_id, workspace_id FROM primary_session_bindings
		 WHERE session_id NOT LIKE 'm2-synthetic-closed-%'
		 ORDER BY subject_id, session_id LIMIT 1`,
	).Scan(&subjectID, &templateSessionID, &workspaceID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, errors.New("cannot seed synthetic CLOSED rows before at least one active session binding exists")
		}
		return nil, err
	}

	base := time.Date(2026, 3, 29, 0, 0, 0, 0, time.UTC)
	heavyContent := strings.Repeat("한🦊", 10000)
	syntheticIDs := make([]string, 0, count)
	for i := 0; i < count; i++ {
		id := fmt.Sprintf("m2-synthetic-closed-%03d", i)
		controllerBindingID := fmt.Sprintf("m2-synthetic-closed-controller-%03d", i)
		providerSessionID := fmt.Sprintf("m2-synthetic-closed-provider-session-%03d", i)
		closedStamp := base.Add(time.Duration(i) * time.Minute).Format(time.RFC3339Nano)
		if _, err := tx.ExecContext(
			ctx,
			`INSERT OR IGNORE INTO direct_session_presentations (subject_id, session_id, workspace_id, display_name, hidden)
			 VALUES (?, ?, ?, ?, 0)`,
			subjectID,
			id,
			workspaceID,
			id,
		); err != nil {
			return nil, err
		}
		if _, err := tx.ExecContext(
			ctx,
			`INSERT OR IGNORE INTO primary_session_bindings (subject_id, session_id, workspace_id, run_id, controller_binding_id, provider_session_id, configuration_json, observed_at)
			 VALUES (?, ?, ?, ?, ?, ?, '{}', ?)`,
			subjectID,
			id,
			workspaceID,
			id,
			controllerBindingID,
			providerSessionID,
			closedStamp,
		); err != nil {
			return nil, err
		}
		if _, err := tx.ExecContext(
			ctx,
			`INSERT OR IGNORE INTO engine_snapshots (subject_id, session_id, lifecycle, health, revision, timeline_cursor, event_cursor, pending_approvals, active, closed_at, observed_at)
			 VALUES (?, ?, 'RUN_LIFECYCLE_CLOSED', 'READY', '1', '1', '1', 0, 0, ?, ?)`,
			subjectID,
			id,
			closedStamp,
			closedStamp,
		); err != nil {
			return nil, err
		}
		if _, err := tx.ExecContext(
			ctx,
			`INSERT OR IGNORE INTO conversation_items (subject_id, session_id, cursor, turn_id, kind, content, artifact_json, occurred_at)
			 VALUES (?, ?, '1', 'synthetic-closed-seed', 'assistant', ?, '', ?)`,
			subjectID,
			id,
			heavyContent,
			closedStamp,
		); err != nil {
			return nil, err
		}
		syntheticIDs = append(syntheticIDs, id)
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}

	receipt := &ClosedBenchmarkSeedReceipt{
		Schema:                 "gul.native-m2-closed-seed-receipt/v1",
		DBPath:                 cleanedDB,
		SubjectID:              subjectID,
		TemplateSessionID:      templateSessionID,
		SeededCount:            len(syntheticIDs),
		SyntheticSessionIDs:    syntheticIDs,
		ProviderRunsFabricated: false,
		SeededAt:               time.Now().UTC().Format(time.RFC3339Nano),
	}
	if receiptPath != "" {
		if err := writeOwnerOnlyJSON(receiptPath, receipt); err != nil {
			return nil, err
		}
	}
	return receipt, nil
}

// MeasureNativeM2LocalActorReads meters production EngineRepository.Get reads on the
// active native sessions in the same SQLite DB that holds the 500 synthetic CLOSED rows
// using read-only SQLite connections without invoking Open recovery rewrites.
func MeasureNativeM2LocalActorReads(ctx context.Context, dbPath string, activeNativeSessionIDs []string, expectedSyntheticClosedCount int, receiptPath string) (*LocalActorReadMeasurement, error) {
	cleanedDB, err := validateIsolatedNativePath(dbPath)
	if err != nil {
		return nil, err
	}
	if len(activeNativeSessionIDs) == 0 {
		return nil, errors.New("activeNativeSessionIDs must not be empty")
	}
	for _, id := range activeNativeSessionIDs {
		if strings.HasPrefix(id, nativeSyntheticClosedPrefix) {
			return nil, fmt.Errorf("synthetic closed row %q cannot be passed as an active native session", id)
		}
	}

	verifyStore, err := openNativeExistingReadOnlyStore(ctx, cleanedDB)
	if err != nil {
		return nil, err
	}
	defer verifyStore.Close()

	bindings, err := verifyStore.Engine().Bindings(ctx)
	if err != nil {
		return nil, err
	}
	if len(bindings) == 0 {
		return nil, errors.New("no session bindings found in SQLite DB")
	}
	subjectID := bindings[0].SubjectID

	allRows, err := verifyStore.Engine().List(ctx, subjectID)
	if err != nil {
		return nil, err
	}
	syntheticCount := 0
	rowByID := make(map[string]engine.Summary, len(allRows))
	for _, r := range allRows {
		rowByID[r.ID] = r
		if strings.HasPrefix(r.ID, nativeSyntheticClosedPrefix) {
			if !r.Snapshot.Closed || r.Snapshot.Active || r.Snapshot.Pending != 0 || r.Snapshot.Attention || r.Snapshot.Closing {
				return nil, fmt.Errorf("synthetic closed row %q has non-zero active/pending/attention state: %+v", r.ID, r.Snapshot)
			}
			syntheticCount++
		}
	}
	if expectedSyntheticClosedCount > 0 && syntheticCount != expectedSyntheticClosedCount {
		return nil, fmt.Errorf("coexisting synthetic closed row count mismatch: got %d, want %d", syntheticCount, expectedSyntheticClosedCount)
	}
	for _, activeID := range activeNativeSessionIDs {
		r, ok := rowByID[activeID]
		if !ok {
			return nil, fmt.Errorf("active native session %q missing from shared SQLite DB", activeID)
		}
		if r.Snapshot.Closed {
			return nil, fmt.Errorf("active native session %q is CLOSED during active pool read measurement", activeID)
		}
	}

	meter := &nativeReadMeter{scoped: true}
	metered := sql.OpenDB(nativeMeteredConnector{
		driver: &nativeMeteredDriver{base: &sqlite.Driver{}, meter: meter},
		dsn:    databaseURL(cleanedDB, true),
	})
	defer metered.Close()
	metered.SetMaxOpenConns(1)

	originalReader := verifyStore.reader
	verifyStore.reader = metered
	defer func() { verifyStore.reader = originalReader }()

	repo := verifyStore.Engine()
	repeats := 20
	ops := repeats * len(activeNativeSessionIDs)
	durationsMS := make([]float64, 0, ops)
	totalStart := time.Now()
	for repeat := 0; repeat < repeats; repeat++ {
		for _, activeID := range activeNativeSessionIDs {
			opStart := time.Now()
			row, err := repo.Get(ctx, subjectID, activeID)
			opMS := float64(time.Since(opStart).Nanoseconds()) / 1e6
			if err != nil {
				return nil, err
			}
			if row.ID != activeID || row.Snapshot.Closed {
				return nil, fmt.Errorf("unexpected row returned for active session %q: %+v", activeID, row)
			}
			durationsMS = append(durationsMS, opMS)
		}
	}
	totalMS := float64(time.Since(totalStart).Nanoseconds()) / 1e6

	sorted := append([]float64(nil), durationsMS...)
	sort.Float64s(sorted)
	p95Idx := (95*len(sorted)+99)/100 - 1
	if p95Idx < 0 {
		p95Idx = 0
	}
	maxMS := sorted[len(sorted)-1]

	meter.mu.Lock()
	queries := meter.queries
	rows := meter.rows
	valueBytes := meter.bytes
	scoped := meter.scoped
	unscoped := meter.unscopedScans
	meter.mu.Unlock()

	measurement := &LocalActorReadMeasurement{
		Schema:                        "gul.native-m2-actor-read-measurement/v1",
		DBPath:                        cleanedDB,
		SubjectID:                     subjectID,
		ActiveNativeSessionCount:      len(activeNativeSessionIDs),
		ActiveNativeSessionIDs:        append([]string(nil), activeNativeSessionIDs...),
		CoexistingSyntheticClosedRows: syntheticCount,
		TotalRowsInDB:                 len(allRows),
		OperationsMeasured:            ops,
		SQLQueries:                    queries,
		ReturnedRows:                  rows,
		ReturnedValueBytes:            valueBytes,
		QueriesPerRead:                float64(queries) / float64(ops),
		RowsPerRead:                   float64(rows) / float64(ops),
		BytesPerRead:                  float64(valueBytes) / float64(ops),
		AllQueriesScopedBySessionID:   scoped,
		UnscopedHistoryScans:          unscoped,
		TotalDurationMS:               totalMS,
		P95DurationMS:                 sorted[p95Idx],
		MaxDurationMS:                 maxMS,
		PhysicalDiskIO:                "not measured",
		MeasurementKind:               "sqlite_driver_logical_rows_and_value_bytes",
		MeasuredAt:                    time.Now().UTC().Format(time.RFC3339Nano),
	}
	if !measurement.AllQueriesScopedBySessionID || measurement.SQLQueries != ops || measurement.ReturnedRows != ops || measurement.UnscopedHistoryScans != 0 || measurement.BytesPerRead > 2000 {
		return measurement, fmt.Errorf("actor read metering invariant violated: queries=%d rows=%d bytes=%d scoped=%t unscoped=%d",
			measurement.SQLQueries, measurement.ReturnedRows, measurement.ReturnedValueBytes, measurement.AllQueriesScopedBySessionID, measurement.UnscopedHistoryScans)
	}
	if receiptPath != "" {
		if err := writeOwnerOnlyJSON(receiptPath, measurement); err != nil {
			return nil, err
		}
	}
	return measurement, nil
}
