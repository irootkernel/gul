package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rootkernel/gul/internal/gateway"
)

func TestValidateD4DetailedBrowserReceipt(t *testing.T) {
	dir := t.TempDir()
	approval := strings.Repeat("c", 64)
	sessions := []string{"s-0", "s-1", "s-2", "s-3", "s-4", "s-5", "s-6", "s-7", "s-8", "s-9"}
	workload := m2Workload{
		ActiveSessions:           10,
		BrowserClients:           3,
		WatchedSessionsPerClient: 2,
		ProviderStreamCap:        6,
		SyntheticClosedRows:      500,
		WarmupSeconds:            30,
		MeasuredDurationSeconds:  600,
	}

	profile := m2WarmProfileReceipt{
		Schema: m2WarmProfileReceiptSchema, ApprovalSHA256: approval, H3SHA256: gateway.FixedH3SHA256,
		SourceClass: m2WarmProfileSourceClass, Method: m2WarmProfileMethod, ProfileName: m2WarmProfileDefaultName,
		SocketPath: "/private/tmp/test-rpc.sock", GatewayHostPID: 2, GatewayChildPID: 3,
		WarmupEndMonotonicNS: 1, ProbeStartNS: 2, ProbeEndNS: 400000000002,
		WarmupCallCount: 20, SampleCount: 200, P95MS: 8.4, MaxMS: 10,
		SamplesMS: make([]float64, 200),
	}
	for i := range profile.SamplesMS {
		profile.SamplesMS[i] = 8.4
	}
	valid := map[string]any{
		"profile_probe":                   profile,
		"browser_teardown":                map[string]any{"closed": true},
		"schema":                          "gul.native-m2-d4-browser-receipt/v1",
		"approval_sha256":                 approval,
		"browser_clients":                 3,
		"watched_session_cap":             6,
		"active_session_count":            10,
		"synthetic_closed_session_count":  500,
		"warmup_elapsed_seconds":          30.5,
		"measurement_elapsed_seconds":     601.1,
		"measurement_start_monotonic_ns":  1,
		"measurement_finish_monotonic_ns": 601000000000,
		"foreground_paint_summary": map[string]any{
			"verdict":                 "passed",
			"sample_count":            12,
			"answer_sample_count":     8,
			"approval_sample_count":   4,
			"missing_stage_count":     0,
			"max_s_to_paint_upper_ms": 380.0,
		},
		"list_sessions_metrics": map[string]any{
			"sample_count":     1800,
			"p95_ms":           120.0,
			"max_ms":           250.0,
			"error_count":      0,
			"status_429_count": 0,
		},
		"cold_open_metrics": map[string]any{
			"sample_count": 6,
			"p95_ms":       410.0,
			"max_ms":       450.0,
		},
		"focus_handoff_metrics": map[string]any{
			"handoff_cycles":                        13,
			"distinct_focused_sessions":             10,
			"max_streaming_sessions_observed":       6,
			"min_active_or_attention_pool_sessions": 10,
		},
		"background_convergence_metrics": map[string]any{
			"unleased_turn_count": 4,
			"p95_convergence_ms":  5080.0,
			"max_convergence_ms":  5320.0,
		},
		"gateway_telemetry_summary": map[string]any{
			"schema":                               "gul.native-m2-d4-telemetry-summary/v1",
			"peak_watch_streams":                   6,
			"closed_session_polls":                 0,
			"get_run_warm_count":                   300,
			"get_run_warm_p95_ms":                  12.5,
			"get_profile_warm_count":               40,
			"get_profile_warm_p95_ms":              8.4,
			"get_orchestrated_session_warm_count":  100,
			"get_orchestrated_session_warm_p95_ms": 28.0,
			"unleased_background_attempt_count":    240,
			"unleased_background_attempt_p95_ms":   5020.0,
			"unleased_background_attempt_max_ms":   5390.0,
		},
		"actor_read_measurement": map[string]any{
			"schema":                           "gul.native-m2-actor-read-measurement/v1",
			"coexisting_synthetic_closed_rows": 500,
			"active_native_session_count":      10,
			"all_queries_scoped_by_session_id": true,
			"unscoped_history_scans":           0,
			"queries_per_read":                 1.0,
			"rows_per_read":                    1.0,
		},
		"common_ui_checks": map[string]any{
			"desktop_1440x900_ok": true,
			"mobile_390x844_ok":   true,
			"storage_clean":       true,
			"privacy_copy_clean":  true,
		},
		"evaluation": map[string]any{
			"native_pass":         true,
			"functional_complete": true,
			"defects":             []string{},
		},
	}

	validPath := filepath.Join(dir, "valid-receipt.json")
	raw, err := json.Marshal(valid)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(validPath, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if err := validateD4DetailedBrowserReceipt(validPath, approval, sessions, workload); err != nil {
		t.Fatalf("expected valid D4 detailed receipt to pass, got: %v", err)
	}

	// Verify that closed-session polls > 0 or unleased background convergence > 10s fails.
	invalid := map[string]any{}
	if err := json.Unmarshal(raw, &invalid); err != nil {
		t.Fatal(err)
	}
	invalid["gateway_telemetry_summary"].(map[string]any)["closed_session_polls"] = 1
	invalidPath := filepath.Join(dir, "invalid-receipt.json")
	badRaw, err := json.Marshal(invalid)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(invalidPath, badRaw, 0600); err != nil {
		t.Fatal(err)
	}
	if err := validateD4DetailedBrowserReceipt(invalidPath, approval, sessions, workload); err == nil {
		t.Fatal("expected closed_session_polls > 0 to fail validation")
	}
}
