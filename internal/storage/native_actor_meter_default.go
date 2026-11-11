//go:build !native_gate_b || release || !darwin

package storage

import (
	"context"
	"errors"
)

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

func ResolveNativeM2PersistedProviderRunID(context.Context, string, string) (string, error) {
	return "", errors.New("ResolveNativeM2PersistedProviderRunID is disabled outside native_gate_b darwin test builds")
}

func SeedNativeM2ClosedBenchmarkRows(context.Context, string, int, string, string) (*ClosedBenchmarkSeedReceipt, error) {
	return nil, errors.New("SeedNativeM2ClosedBenchmarkRows is disabled outside native_gate_b darwin test builds")
}

func MeasureNativeM2LocalActorReads(context.Context, string, []string, int, string) (*LocalActorReadMeasurement, error) {
	return nil, errors.New("MeasureNativeM2LocalActorReads is disabled outside native_gate_b darwin test builds")
}
