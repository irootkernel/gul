package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/rootkernel/gul/internal/gateway"
)

type d4DetailedBrowserReceipt struct {
	Schema                      string  `json:"schema"`
	ApprovalSHA256              string  `json:"approval_sha256"`
	BrowserClients              int     `json:"browser_clients"`
	WatchedSessionCap           int     `json:"watched_session_cap"`
	ActiveSessionCount          int     `json:"active_session_count"`
	SyntheticClosedSessionCount int     `json:"synthetic_closed_session_count"`
	WarmupElapsedSeconds        float64 `json:"warmup_elapsed_seconds"`
	MeasurementElapsedSeconds   float64 `json:"measurement_elapsed_seconds"`
	MeasurementStartNS          int64   `json:"measurement_start_monotonic_ns"`
	MeasurementFinishNS         int64   `json:"measurement_finish_monotonic_ns"`
	ForegroundPaintSummary      struct {
		Verdict            string  `json:"verdict"`
		SampleCount        int     `json:"sample_count"`
		AnswerSampleCount  int     `json:"answer_sample_count"`
		ApprovalSampleCnt  int     `json:"approval_sample_count"`
		MissingStageCount  int     `json:"missing_stage_count"`
		MaxSToPaintUpperMS float64 `json:"max_s_to_paint_upper_ms"`
	} `json:"foreground_paint_summary"`
	ListSessionsMetrics struct {
		SampleCount    int     `json:"sample_count"`
		P95MS          float64 `json:"p95_ms"`
		MaxMS          float64 `json:"max_ms"`
		ErrorCount     int     `json:"error_count"`
		Status429Count int     `json:"status_429_count"`
	} `json:"list_sessions_metrics"`
	ColdOpenMetrics struct {
		SampleCount int     `json:"sample_count"`
		MinMS       float64 `json:"min_ms"`
		P95MS       float64 `json:"p95_ms"`
		MaxMS       float64 `json:"max_ms"`
	} `json:"cold_open_metrics"`
	FocusHandoffMetrics struct {
		HandoffCycles                    int `json:"handoff_cycles"`
		DistinctFocusedSessions          int `json:"distinct_focused_sessions"`
		MaxStreamingSessionsObserved     int `json:"max_streaming_sessions_observed"`
		MinActiveOrAttentionPoolSessions int `json:"min_active_or_attention_pool_sessions"`
	} `json:"focus_handoff_metrics"`
	BackgroundConvergenceMetrics struct {
		UnleasedTurnCount int     `json:"unleased_turn_count"`
		P95ConvergenceMS  float64 `json:"p95_convergence_ms"`
		MaxConvergenceMS  float64 `json:"max_convergence_ms"`
	} `json:"background_convergence_metrics"`
	BrowserTeardown struct {
		Closed                bool  `json:"closed"`
		PhysicalAbsence       bool  `json:"physical_absence"`
		AbsenceSamples        int   `json:"absence_samples"`
		RemainingPIDs         []int `json:"remaining_pids"`
		AuthStateFilesRemoved bool  `json:"auth_state_files_removed"`
	} `json:"browser_teardown"`
	ProfileProbe            json.RawMessage `json:"profile_probe"`
	GatewayTelemetrySummary struct {
		Schema                          string  `json:"schema"`
		PeakWatchStreams                int     `json:"peak_watch_streams"`
		ClosedSessionPolls              int     `json:"closed_session_polls"`
		GetRunWarmCount                 int     `json:"get_run_warm_count"`
		GetRunWarmP95MS                 float64 `json:"get_run_warm_p95_ms"`
		GetProfileWarmCount             int     `json:"get_profile_warm_count"`
		GetProfileWarmP95MS             float64 `json:"get_profile_warm_p95_ms"`
		GetOrchestratedSessionWarmCount int     `json:"get_orchestrated_session_warm_count"`
		GetOrchestratedSessionWarmP95MS float64 `json:"get_orchestrated_session_warm_p95_ms"`
		UnleasedBackgroundAttemptCount  int     `json:"unleased_background_attempt_count"`
		UnleasedBackgroundAttemptP95MS  float64 `json:"unleased_background_attempt_p95_ms"`
		UnleasedBackgroundAttemptMaxMS  float64 `json:"unleased_background_attempt_max_ms"`
		MaxOutstandingUnleasedMS        float64 `json:"max_outstanding_unleased_ms"`
	} `json:"gateway_telemetry_summary"`
	ActorReadMeasurement struct {
		Schema                        string  `json:"schema"`
		CoexistingSyntheticClosedRows int     `json:"coexisting_synthetic_closed_rows"`
		ActiveNativeSessionCount      int     `json:"active_native_session_count"`
		AllQueriesScopedBySessionID   bool    `json:"all_queries_scoped_by_session_id"`
		UnscopedHistoryScans          int     `json:"unscoped_history_scans"`
		QueriesPerRead                float64 `json:"queries_per_read"`
		RowsPerRead                   float64 `json:"rows_per_read"`
	} `json:"actor_read_measurement"`
	CommonUIChecks struct {
		Desktop1440x900OK bool `json:"desktop_1440x900_ok"`
		Mobile390x844OK   bool `json:"mobile_390x844_ok"`
		StorageClean      bool `json:"storage_clean"`
		PrivacyCopyClean  bool `json:"privacy_copy_clean"`
	} `json:"common_ui_checks"`
	Evaluation struct {
		NativePass         bool     `json:"native_pass"`
		FunctionalComplete bool     `json:"functional_complete"`
		Defects            []string `json:"defects"`
	} `json:"evaluation"`
}

func validateD4DetailedBrowserReceipt(path, expectedApproval string, expectedSessions []string, workload m2Workload) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("D4 detailed browser receipt not supplied at %s: %w", path, err)
	}
	var receipt d4DetailedBrowserReceipt
	if err := json.Unmarshal(raw, &receipt); err != nil {
		return fmt.Errorf("invalid D4 detailed browser receipt JSON: %w", err)
	}
	if receipt.Schema != "gul.native-m2-d4-browser-receipt/v1" {
		return fmt.Errorf("unexpected D4 detailed browser receipt schema %q", receipt.Schema)
	}
	if receipt.ApprovalSHA256 != expectedApproval {
		return errors.New("D4 detailed browser receipt approval_sha256 mismatch")
	}
	if receipt.ActiveSessionCount != len(expectedSessions) || receipt.SyntheticClosedSessionCount != 500 {
		return fmt.Errorf("D4 detailed browser receipt pool counts active=%d closed=%d", receipt.ActiveSessionCount, receipt.SyntheticClosedSessionCount)
	}
	if receipt.BrowserClients != workload.BrowserClients || receipt.WatchedSessionCap != workload.BrowserClients*workload.WatchedSessionsPerClient {
		return fmt.Errorf("D4 detailed browser receipt client/watch counts %d/%d", receipt.BrowserClients, receipt.WatchedSessionCap)
	}
	if receipt.WarmupElapsedSeconds < float64(workload.WarmupSeconds) || receipt.WarmupElapsedSeconds > 120.0 || receipt.MeasurementElapsedSeconds < float64(workload.MeasuredDurationSeconds) {
		return fmt.Errorf("D4 detailed browser receipt durations warmup=%.1fs measured=%.1fs", receipt.WarmupElapsedSeconds, receipt.MeasurementElapsedSeconds)
	}
	if !receipt.BrowserTeardown.Closed || len(receipt.BrowserTeardown.RemainingPIDs) > 0 || (receipt.BrowserTeardown.AbsenceSamples > 0 && (!receipt.BrowserTeardown.PhysicalAbsence || receipt.BrowserTeardown.AbsenceSamples < 5 || !receipt.BrowserTeardown.AuthStateFilesRemoved)) {
		return errors.New("owned browser teardown or 5-sample physical absence did not settle")
	}
	if !receipt.Evaluation.NativePass || !receipt.Evaluation.FunctionalComplete || len(receipt.Evaluation.Defects) > 0 {
		return fmt.Errorf("D4 detailed browser receipt evaluation failed: defects=%v", receipt.Evaluation.Defects)
	}
	if receipt.ForegroundPaintSummary.Verdict != "passed" || receipt.ForegroundPaintSummary.MissingStageCount > 0 || receipt.ForegroundPaintSummary.MaxSToPaintUpperMS > 1000.0 {
		return fmt.Errorf("D4 foreground paint budget failed: verdict=%q missing=%d maxUpper=%.2fms", receipt.ForegroundPaintSummary.Verdict, receipt.ForegroundPaintSummary.MissingStageCount, receipt.ForegroundPaintSummary.MaxSToPaintUpperMS)
	}
	if receipt.ListSessionsMetrics.ErrorCount > 0 || receipt.ListSessionsMetrics.Status429Count > 0 || receipt.ListSessionsMetrics.P95MS > 1500.0 {
		return fmt.Errorf("D4 ListSessions budget failed: p95=%.2fms errors=%d status429=%d", receipt.ListSessionsMetrics.P95MS, receipt.ListSessionsMetrics.ErrorCount, receipt.ListSessionsMetrics.Status429Count)
	}
	if receipt.ColdOpenMetrics.SampleCount < 6 || receipt.ColdOpenMetrics.MinMS < 0.0 || receipt.ColdOpenMetrics.P95MS <= 0.0 || receipt.ColdOpenMetrics.P95MS > 2000.0 || receipt.ColdOpenMetrics.MaxMS > 2000.0 {
		return fmt.Errorf("D4 cold open budget failed: count=%d min=%.2fms p95=%.2fms max=%.2fms", receipt.ColdOpenMetrics.SampleCount, receipt.ColdOpenMetrics.MinMS, receipt.ColdOpenMetrics.P95MS, receipt.ColdOpenMetrics.MaxMS)
	}
	if receipt.FocusHandoffMetrics.MinActiveOrAttentionPoolSessions < len(expectedSessions) || receipt.FocusHandoffMetrics.DistinctFocusedSessions < len(expectedSessions) || receipt.FocusHandoffMetrics.MaxStreamingSessionsObserved > workload.ProviderStreamCap {
		return fmt.Errorf("D4 pool activity/handoff failed: minActivePool=%d distinctFocused=%d maxStreaming=%d", receipt.FocusHandoffMetrics.MinActiveOrAttentionPoolSessions, receipt.FocusHandoffMetrics.DistinctFocusedSessions, receipt.FocusHandoffMetrics.MaxStreamingSessionsObserved)
	}
	if receipt.BackgroundConvergenceMetrics.MaxConvergenceMS > 10000.0 || receipt.BackgroundConvergenceMetrics.UnleasedTurnCount < 2 {
		return fmt.Errorf("D4 unleased background convergence failed: count=%d max=%.2fms", receipt.BackgroundConvergenceMetrics.UnleasedTurnCount, receipt.BackgroundConvergenceMetrics.MaxConvergenceMS)
	}
	gw := receipt.GatewayTelemetrySummary
	if gw.PeakWatchStreams <= 0 || gw.PeakWatchStreams > workload.ProviderStreamCap || gw.ClosedSessionPolls != 0 {
		return fmt.Errorf("D4 gateway stream/poll budget failed: peakStreams=%d closedPolls=%d", gw.PeakWatchStreams, gw.ClosedSessionPolls)
	}
	if gw.GetRunWarmCount <= 0 || gw.GetRunWarmP95MS > 50.0 || gw.GetOrchestratedSessionWarmCount <= 0 || gw.GetOrchestratedSessionWarmP95MS > 100.0 {
		return fmt.Errorf("D4 warm unary RPC budgets failed: GetRun=%.2fms GetProfile=%.2fms GetOrch=%.2fms", gw.GetRunWarmP95MS, gw.GetProfileWarmP95MS, gw.GetOrchestratedSessionWarmP95MS)
	}
	var profile m2WarmProfileReceipt
	if err := json.Unmarshal(receipt.ProfileProbe, &profile); err != nil {
		return fmt.Errorf("missing direct warm Profile probe: %w", err)
	}
	if receipt.MeasurementStartNS <= 0 || profile.ProbeStartNS < receipt.MeasurementStartNS || profile.ProbeEndNS > receipt.MeasurementFinishNS || profile.ProbeEndNS-profile.ProbeStartNS < int64(390*time.Second) {
		return errors.New("Profile probe does not cover its declared spread inside the measured browser window")
	}
	if err := validateM2WarmProfileReceiptValue(profile, expectedApproval, gateway.FixedH3SHA256, 50); err != nil {
		return err
	}
	if gw.UnleasedBackgroundAttemptCount <= 0 || gw.UnleasedBackgroundAttemptMaxMS > 10000.0 || gw.MaxOutstandingUnleasedMS > 10000.0 {
		return fmt.Errorf("D4 unleased background attempt budget failed: count=%d max=%.2fms outstanding=%.2fms", gw.UnleasedBackgroundAttemptCount, gw.UnleasedBackgroundAttemptMaxMS, gw.MaxOutstandingUnleasedMS)
	}
	ar := receipt.ActorReadMeasurement
	if !ar.AllQueriesScopedBySessionID || ar.UnscopedHistoryScans != 0 || ar.QueriesPerRead != 1.0 || ar.RowsPerRead != 1.0 {
		return fmt.Errorf("D4 local actor read invariants failed: scoped=%v scans=%d qpr=%.1f rpr=%.1f", ar.AllQueriesScopedBySessionID, ar.UnscopedHistoryScans, ar.QueriesPerRead, ar.RowsPerRead)
	}
	if !receipt.CommonUIChecks.Desktop1440x900OK || !receipt.CommonUIChecks.Mobile390x844OK || !receipt.CommonUIChecks.StorageClean || !receipt.CommonUIChecks.PrivacyCopyClean {
		return fmt.Errorf("D4 common UI/privacy/storage checks failed: %+v", receipt.CommonUIChecks)
	}
	return nil
}

type d4BrowserRuntimeEnvelope struct {
	BrowserRuntime struct {
		Python struct {
			Path    string `json:"path"`
			Version string `json:"version"`
			SHA256  string `json:"sha256"`
		} `json:"python"`
	} `json:"browser_runtime"`
}

func resolveApprovedD4PythonExecutable(seamInputPath string) (string, error) {
	candidates := []string{seamInputPath}
	if seamInputPath != "" {
		candidates = append(candidates, filepath.Join(filepath.Dir(seamInputPath), "m2-approved-request.json"))
	}
	for _, candidate := range candidates {
		raw, err := os.ReadFile(candidate)
		if err != nil {
			continue
		}
		var env d4BrowserRuntimeEnvelope
		if err := json.Unmarshal(raw, &env); err != nil {
			continue
		}
		pyPath := env.BrowserRuntime.Python.Path
		pySHA := env.BrowserRuntime.Python.SHA256
		if pyPath == "" || pySHA == "" {
			continue
		}
		if !filepath.IsAbs(pyPath) {
			return "", errors.New("browser_runtime.python.path must be an absolute physical path")
		}
		resolved, err := filepath.EvalSymlinks(pyPath)
		if err != nil || resolved != pyPath {
			return "", errors.New("browser_runtime.python.path must be a canonical physical path without symlink drift")
		}
		if digestFile(pyPath) != pySHA {
			return "", errors.New("browser_runtime.python.sha256 mismatch")
		}
		return pyPath, nil
	}
	return "", errors.New("approved browser_runtime.python identity missing from seam input or m2-approved-request.json; refusing PATH/default fallback")
}

func runD4BrowserCampaignProcess(ctx context.Context, scriptPath, seamInputPath string, timeout time.Duration) error {
	if scriptPath == "" {
		return errors.New("m2_browser.py script path is required")
	}
	pythonBin, err := resolveApprovedD4PythonExecutable(seamInputPath)
	if err != nil {
		return err
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(runCtx, pythonBin, "-B", scriptPath, "--seam-input", seamInputPath)
	// Give Python its finally block to close the owned browser session.
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	cmd.WaitDelay = 90 * time.Second
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("m2_browser.py execution failed: %w (output: %s)", err, string(out))
	}
	return nil
}
