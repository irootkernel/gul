package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"connectrpc.com/connect"
	v2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
	"github.com/rootkernel/gul/api/generated/go/gul/v2/gulv2connect"
	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2/dolgoraev2connect"
	"github.com/rootkernel/gul/internal/gateway"
	"github.com/rootkernel/gul/internal/storage"
)

const (
	pinnedV013SourceCommit = "07dc31331d03aae9ed7c0c862a0cbe8a5184024e"
	pinnedV013BinarySHA256 = "8154564ffaa3014bef235aed6a8cc0da017cdc1501267fa9c85aa927227bc824"
)

type m2SecondaryHandoff struct {
	SourceCommit          string   `json:"source_commit"`
	Home                  string   `json:"home"`
	Workspace             string   `json:"workspace"`
	GulRCAdmissionWidened bool     `json:"gul_rc_admission_widened"`
	Boundaries            []string `json:"boundaries"`
}

type m2LegacySeedSpec struct {
	Label                 string `json:"label"`
	ProfileName           string `json:"profile_name"`
	ControlMode           string `json:"control_mode"`
	ExecutionLane         string `json:"execution_lane"`
	RequiredAssurance     string `json:"required_assurance"`
	Purpose               string `json:"purpose"`
	IdempotencyKey        string `json:"idempotency_key"`
	ExpectedCompatibility string `json:"expected_compatibility"`
}

type m2LegacySeed struct {
	SourceCommit          string             `json:"source_commit"`
	PreparedInputManifest string             `json:"prepared_input_manifest"`
	SeedWorkspace         string             `json:"seed_workspace"`
	SeedHome              string             `json:"seed_home"`
	SeedReceiptPath       string             `json:"seed_receipt_path"`
	SeedSpecs             []m2LegacySeedSpec `json:"seed_specs"`
	MigrationBackupGlob   string             `json:"migration_backup_glob"`
}

type m2LegacySeededRecord struct {
	Label                 string `json:"label"`
	RunID                 string `json:"run_id"`
	WorkspaceID           string `json:"workspace_id"`
	ControllerID          string `json:"controller_id"`
	ControllerGeneration  uint64 `json:"controller_generation"`
	IdempotencyKey        string `json:"idempotency_key"`
	InitialState          string `json:"initial_state"`
	InitialStateVariant   string `json:"initial_state_variant"`
	ExpectedCompatibility string `json:"expected_compatibility"`
}

type m2LegacySeedReceipt struct {
	Schema                      string                 `json:"schema"`
	SourceCommit                string                 `json:"source_commit"`
	SourceBinaryPath            string                 `json:"source_binary_path"`
	SourceBinarySHA256          string                 `json:"source_binary_sha256"`
	PreparedInputManifest       string                 `json:"prepared_input_manifest"`
	PreparedInputManifestSHA256 string                 `json:"prepared_input_manifest_sha256"`
	SeedWorkspace               string                 `json:"seed_workspace"`
	SeedHome                    string                 `json:"seed_home"`
	WorkspaceID                 string                 `json:"workspace_id"`
	CanonicalWorkspacePath      string                 `json:"canonical_workspace_path"`
	ControllerID                string                 `json:"controller_id"`
	CarrierPath                 string                 `json:"carrier_path"`
	CarrierSHA256               string                 `json:"carrier_sha256"`
	SyntheticRecords            bool                   `json:"synthetic_records"`
	SeededRecords               []m2LegacySeededRecord `json:"seeded_records"`
}

type m2Workload struct {
	ActiveSessions           int            `json:"active_sessions"`
	BrowserClients           int            `json:"browser_clients"`
	WatchedSessionsPerClient int            `json:"watched_sessions_per_client"`
	ProviderStreamCap        int            `json:"provider_stream_cap"`
	SyntheticClosedRows      int            `json:"synthetic_closed_rows"`
	WarmupSeconds            int            `json:"warmup_seconds"`
	MeasuredDurationSeconds  int            `json:"measured_duration_seconds"`
	LargeTimelineMinTurns    int            `json:"large_timeline_min_turns"`
	LargeTimelineTargetItems int            `json:"large_timeline_target_items"`
	BudgetsMS                map[string]int `json:"budgets_ms"`
}

type m2RuntimeTool struct {
	Path    string `json:"path"`
	Version string `json:"version"`
	SHA256  string `json:"sha256"`
}

type m2BrowserRuntime struct {
	Python        m2RuntimeTool `json:"python"`
	Node          m2RuntimeTool `json:"node"`
	PlaywrightCLI m2RuntimeTool `json:"playwright_cli"`
	Chrome        m2RuntimeTool `json:"chrome"`
}

type m2Request struct {
	request
	SecondaryHandoff m2SecondaryHandoff `json:"secondary_handoff"`
	LegacySeed       m2LegacySeed       `json:"legacy_seed"`
	Workload         m2Workload         `json:"workload"`
	BrowserRuntime   m2BrowserRuntime   `json:"browser_runtime"`
}

type m2Runner struct {
	*runner
	m2Input        m2Request
	approval       string
	evidenceNeeded []map[string]string
}

func (m *m2Runner) markEvidenceNeeded(scope, reason string) {
	entry := map[string]string{"scope": scope, "reason": reason}
	m.evidenceNeeded = append(m.evidenceNeeded, entry)
	if m.runner != nil && m.evidence != nil {
		must(json.NewEncoder(m.evidence).Encode(map[string]any{
			"kind":   "m2-evidence-needed",
			"scope":  scope,
			"reason": reason,
		}))
	}
}

type clockBracketSample struct {
	HostSendNS    int64
	BrowserPerfNS int64
	HostRecvNS    int64
}

type clockBracketedEvaluation struct {
	EventID                     string  `json:"event_id"`
	RunID                       string  `json:"run_id"`
	TurnID                      string  `json:"turn_id"`
	LoopbackEmitNS              int64   `json:"loopback_emit_ns"`
	PublicReceiveNS             int64   `json:"public_receive_ns"`
	GulCommitNS                 int64   `json:"gul_commit_ns"`
	BrowserPaintPerfNS          int64   `json:"browser_paint_perf_ns"`
	MappedPaintNS               int64   `json:"mapped_paint_ns"`
	MapErrorMS                  float64 `json:"map_error_ms"`
	DriftErrorMS                float64 `json:"drift_error_ms"`
	MeasuredErrorMS             float64 `json:"measured_error_ms"`
	SToPaintNominalMS           float64 `json:"s_to_paint_nominal_ms"`
	SToPaintUpperMS             float64 `json:"s_to_paint_upper_ms"`
	PublicReceiveToPaintUpperMS float64 `json:"public_receive_to_paint_upper_ms"`
	PublicReceiveToPaintLowerMS float64 `json:"public_receive_to_paint_lower_ms"`
	GulCommitToPaintNominalMS   float64 `json:"gul_commit_to_paint_nominal_ms"`
	BoundMS                     float64 `json:"bound_ms"`
	Verdict                     string  `json:"verdict"`
}

func evaluateClockBracketedSample(
	eventID, runID, turnID string,
	loopbackEmitNS, publicReceiveNS, gulCommitNS, browserPaintPerfNS int64,
	brackets []clockBracketSample,
	boundMS float64,
) (*clockBracketedEvaluation, error) {
	if len(brackets) == 0 {
		return nil, errors.New("at least one clock bracket is required")
	}
	if !(loopbackEmitNS <= publicReceiveNS && publicReceiveNS <= gulCommitNS) {
		return nil, errors.New("monotonic causal violation: expected loopbackEmitNS <= publicReceiveNS <= gulCommitNS")
	}
	var (
		offsets   = make([]float64, 0, len(brackets))
		maxHalfRT float64
		minOffset = math.MaxFloat64
		maxOffset = -math.MaxFloat64
	)
	for _, b := range brackets {
		if b.HostRecvNS < b.HostSendNS {
			return nil, errors.New("clock bracket HostRecvNS < HostSendNS")
		}
		mid := float64(b.HostSendNS+b.HostRecvNS) / 2.0
		offset := mid - float64(b.BrowserPerfNS)
		halfRT := float64(b.HostRecvNS-b.HostSendNS) / 2.0
		offsets = append(offsets, offset)
		if halfRT > maxHalfRT {
			maxHalfRT = halfRT
		}
		if offset < minOffset {
			minOffset = offset
		}
		if offset > maxOffset {
			maxOffset = offset
		}
	}
	latestOffset := offsets[len(offsets)-1]
	driftNS := 0.0
	if len(offsets) > 1 {
		driftNS = maxOffset - minOffset
	}
	totalUncertaintyNS := maxHalfRT + driftNS
	mappedPaintNS := float64(browserPaintPerfNS) + latestOffset
	if mappedPaintNS+totalUncertaintyNS < float64(gulCommitNS) {
		return nil, errors.New("mapped browser paint precedes gulCommitNS beyond measured clock uncertainty")
	}

	sToPaintNominalMS := (mappedPaintNS - float64(loopbackEmitNS)) / 1e6
	sToPaintUpperMS := ((mappedPaintNS - float64(loopbackEmitNS)) + totalUncertaintyNS) / 1e6
	rpubToPaintUpperMS := ((mappedPaintNS - float64(publicReceiveNS)) + totalUncertaintyNS) / 1e6
	rpubToPaintLowerMS := math.Max(0, ((mappedPaintNS-float64(publicReceiveNS))-totalUncertaintyNS)/1e6)
	gulToPaintNominalMS := (mappedPaintNS - float64(gulCommitNS)) / 1e6

	verdict := "inconclusive"
	if mappedPaintNS-totalUncertaintyNS >= float64(gulCommitNS) && sToPaintUpperMS <= boundMS {
		verdict = "passed"
	} else if rpubToPaintLowerMS > boundMS {
		verdict = "failed"
	}
	return &clockBracketedEvaluation{
		EventID:                     eventID,
		RunID:                       runID,
		TurnID:                      turnID,
		LoopbackEmitNS:              loopbackEmitNS,
		PublicReceiveNS:             publicReceiveNS,
		GulCommitNS:                 gulCommitNS,
		BrowserPaintPerfNS:          browserPaintPerfNS,
		MappedPaintNS:               int64(math.Round(mappedPaintNS)),
		MapErrorMS:                  maxHalfRT / 1e6,
		DriftErrorMS:                driftNS / 1e6,
		MeasuredErrorMS:             totalUncertaintyNS / 1e6,
		SToPaintNominalMS:           sToPaintNominalMS,
		SToPaintUpperMS:             sToPaintUpperMS,
		PublicReceiveToPaintUpperMS: rpubToPaintUpperMS,
		PublicReceiveToPaintLowerMS: rpubToPaintLowerMS,
		GulCommitToPaintNominalMS:   gulToPaintNominalMS,
		BoundMS:                     boundMS,
		Verdict:                     verdict,
	}, nil
}

type workerLossDecision struct {
	InvokeMethod    string
	ClientRequestID string
	PreserveUnknown bool
}

type m2WorkerLossReceipt struct {
	Schema         string `json:"schema"`
	ApprovalSHA256 string `json:"approval_sha256"`
	RunID          string `json:"run_id"`
	WorkerProcess  struct {
		Role        string   `json:"role"`
		UID         int      `json:"uid"`
		PID         int      `json:"pid"`
		PGID        int      `json:"pgid"`
		Birth       string   `json:"birth"`
		Argv        []string `json:"argv"`
		ImageSHA256 string   `json:"image_sha256"`
		ImagePath   string   `json:"image_path"`
	} `json:"worker_process"`
	SignalRecord struct {
		Role              string `json:"role"`
		PID               int    `json:"pid"`
		PGID              int    `json:"pgid"`
		Birth             string `json:"birth"`
		ImageSHA256       string `json:"image_sha256"`
		Signal            string `json:"signal"`
		IdentityRechecked bool   `json:"identity_rechecked"`
		PhysicalAbsence   bool   `json:"physical_absence"`
		AbsenceSamples    int    `json:"absence_samples"`
		SignaledAtNS      int64  `json:"signaled_at_ns"`
	} `json:"signal_record"`
}

func resolvePersistedProviderRunID(ctx context.Context, dbPath, gulSessionID string) (string, error) {
	return storage.ResolveNativeM2PersistedProviderRunID(ctx, dbPath, gulSessionID)
}

func (m *m2Runner) providerRunID(gulSessionID string) string {
	dbPath := filepath.Join(m.input.Data, "gul.sqlite")
	runID, err := resolvePersistedProviderRunID(context.Background(), dbPath, gulSessionID)
	must(err)
	return runID
}

func validateWorkerLossReceipt(path, expectedApproval, expectedProviderRunID string) (*m2WorkerLossReceipt, error) {
	var r m2WorkerLossReceipt
	if err := readM2PrivateJSON(path, &r); err != nil {
		return nil, err
	}
	if r.Schema != "gul.native-m2-worker-loss-receipt/v1" {
		return nil, fmt.Errorf("unexpected worker-loss receipt schema %q", r.Schema)
	}
	if r.ApprovalSHA256 != expectedApproval {
		return nil, errors.New("worker-loss receipt approval_sha256 mismatch")
	}
	if expectedProviderRunID == "" || r.RunID != expectedProviderRunID {
		return nil, fmt.Errorf("worker-loss receipt run_id %q != persisted provider RunID %q", r.RunID, expectedProviderRunID)
	}
	p, s := r.WorkerProcess, r.SignalRecord
	if p.Role != "run_worker" || p.UID != os.Getuid() || p.PID <= 1 || p.PGID != p.PID || p.Birth == "" ||
		p.ImagePath != filepath.Join(filepath.Dir(path), "Library/Caches/Gul/runtime", "i-"+gateway.FixedH3SHA256[:10], "dolgorae") ||
		len(p.Argv) < 2 || p.Argv[0] != p.ImagePath || p.Argv[1] != "__worker" ||
		p.ImageSHA256 != gateway.FixedH3SHA256 {
		return nil, errors.New("worker-loss receipt missing verified run_worker process identity")
	}
	if s.PGID != p.PGID || s.Birth != p.Birth || s.ImageSHA256 != p.ImageSHA256 || s.SignaledAtNS <= 0 {
		return nil, errors.New("worker-loss signal does not bind the same process birth, group, image and signal time")
	}
	if r.SignalRecord.Role != "run_worker" || r.SignalRecord.PID != r.WorkerProcess.PID ||
		r.SignalRecord.Signal != "SIGTERM" || !r.SignalRecord.IdentityRechecked ||
		!r.SignalRecord.PhysicalAbsence || r.SignalRecord.AbsenceSamples < 5 {
		return nil, errors.New("worker-loss receipt missing 5-sample physical absence or identity recheck")
	}
	return &r, nil
}

func waitForVerifiedWorkerLossReceipt(path, expectedApproval, expectedProviderRunID string, timeout time.Duration) (*m2WorkerLossReceipt, error) {
	var receipt m2WorkerLossReceipt
	if err := waitM2PrivateJSON(context.Background(), path, &receipt, timeout); err != nil {
		return nil, err
	}
	return validateWorkerLossReceipt(path, expectedApproval, expectedProviderRunID)
}

func decideWorkerLossAction(state *v2.GetOperatorStateResponse, baseKey string) workerLossDecision {
	if state == nil {
		return workerLossDecision{PreserveUnknown: true}
	}
	if state.Action == v2.OperatorAction_OPERATOR_ACTION_RECOVER && state.CanRecover {
		return workerLossDecision{
			InvokeMethod:    "RecoverRun",
			ClientRequestID: baseKey + "-" + state.Action.String(),
		}
	}
	if state.Action == v2.OperatorAction_OPERATOR_ACTION_RECONCILE && state.CanReconcile {
		return workerLossDecision{
			InvokeMethod:    "ReconcileRun",
			ClientRequestID: baseKey + "-" + state.Action.String(),
		}
	}
	if state.CanClose && !state.Closing {
		return workerLossDecision{
			InvokeMethod:    "Close",
			ClientRequestID: baseKey + "-close",
		}
	}
	return workerLossDecision{PreserveUnknown: true}
}

func p95DurationMS(samples []float64) float64 {
	if len(samples) == 0 {
		return 0
	}
	sorted := append([]float64(nil), samples...)
	sort.Float64s(sorted)
	idx := (95*len(sorted)+99)/100 - 1
	if idx < 0 {
		idx = 0
	}
	return sorted[idx]
}

func validateLegacySeedOutputReceipt(receipt m2LegacySeedReceipt) error {
	if receipt.Schema != "gul.native-m2-legacy-seed-receipt/v1" {
		return fmt.Errorf("unexpected legacy seed receipt schema: %q", receipt.Schema)
	}
	if receipt.SourceCommit != pinnedV013SourceCommit {
		return fmt.Errorf("unexpected legacy seed source_commit: %q", receipt.SourceCommit)
	}
	if receipt.SourceBinarySHA256 != pinnedV013BinarySHA256 {
		return fmt.Errorf("unexpected legacy seed source_binary_sha256: %q", receipt.SourceBinarySHA256)
	}
	if receipt.SyntheticRecords {
		return errors.New("synthetic legacy seed records are forbidden in M2 native qualification")
	}
	if receipt.WorkspaceID == "" || receipt.ControllerID == "" || receipt.CarrierPath == "" {
		return errors.New("legacy seed receipt missing workspace_id, controller_id, or carrier_path")
	}
	if len(receipt.SeededRecords) == 0 {
		return errors.New("legacy seed receipt contains zero provider-seeded records")
	}
	for _, rec := range receipt.SeededRecords {
		if rec.RunID == "" || rec.WorkspaceID != receipt.WorkspaceID || rec.ControllerID != receipt.ControllerID {
			return fmt.Errorf("invalid seeded record in legacy seed receipt: %+v", rec)
		}
	}
	return nil
}

func (m *m2Runner) runCase1FirstWriteApprovalAndClose(workspaceID string) {
	created := m.create(workspaceID, "m2-case1-first-write", "M2_FIRST_WRITE_APPROVAL first")
	sessionID := created.Session.SessionId
	m.answer(sessionID, false, "approved-first-write")
	m.finalM2(sessionID)
	must(m.close(sessionID, "m2-case1-close"))
}

func (m *m2Runner) finalM2(id string) {
	deadline := time.Now().Add(120 * time.Second)
	for {
		state, e := m.sessionClient().GetSession(context.Background(), auth(m.runner, &v2.GetSessionRequest{SessionId: id}, false))
		if e == nil && state.Msg.SendEligible {
			page, e := gulv2connect.NewConversationServiceClient(m.http, m.origin).ListConversation(context.Background(), auth(m.runner, &v2.ListConversationRequest{SessionId: id, Limit: 20}, false))
			if e == nil {
				for _, item := range page.Msg.Items {
					if m.lastTurn[id] != "" && item.TurnId == m.lastTurn[id] && item.Kind == v2.ConversationKind_CONVERSATION_KIND_ASSISTANT &&
						(strings.Contains(item.Text, "M2_FINAL") || strings.Contains(item.Text, "M2_TIMELINE_ITEM_") || strings.Contains(item.Text, "GUL_GATE_B_FINAL")) {
						m.record("m2-final-conversation", page.Msg)
						return
					}
				}
			}
		}
		if time.Now().After(deadline) {
			panic("M2 final/Turn settlement exceeded 120s operation bound")
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func (m *m2Runner) runCase3WorkerLossOrphanedAdmission(workspaceID string) {
	created := m.create(workspaceID, "m2-case3-worker-loss", "M2_WARMUP")
	sessionID := created.Session.SessionId
	m.finalM2(sessionID)
	providerRunID := m.providerRunID(sessionID)

	receiptPath := filepath.Join(m.input.Home, "m2-worker-loss-receipt.json")
	_ = os.Remove(receiptPath)

	prompt := fmt.Sprintf("M2_HOLD_FOR_WORKER_LOSS|%s|", providerRunID)
	saved := m.save(sessionID, prompt)
	m.waitSendEligible(sessionID)
	_, _ = m.mutationSessionClient().Submit(context.Background(), auth(m.runner, &v2.SubmitRequest{
		SessionId:             sessionID,
		ConsumedDraftRevision: saved.Revision,
		ClientAttemptId:       "m2-worker-loss-submit",
	}, true))

	lossReceipt, err := waitForVerifiedWorkerLossReceipt(receiptPath, m.approval, providerRunID, 30*time.Second)
	if err != nil {
		panic(fmt.Sprintf("Case 3 worker-loss receipt missing; stop before later workspace mutations: %v", err))
	}

	var opStateMsg *v2.GetOperatorStateResponse
	stateDeadline := time.Now().Add(15 * time.Second)
	for {
		opState, err := m.operatorClient().GetOperatorState(context.Background(), auth(m.runner, &v2.GetOperatorStateRequest{SessionId: sessionID}, false))
		must(err)
		opStateMsg = opState.Msg
		if opStateMsg.GetAction() != v2.OperatorAction_OPERATOR_ACTION_NONE || opStateMsg.GetOutcomeUnknown() || opStateMsg.GetAttention() || !time.Now().Before(stateDeadline) {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	m.record("m2-worker-loss-operator-state", opStateMsg)
	decision := decideWorkerLossAction(opStateMsg, "m2-worker-loss")
	switch decision.InvokeMethod {
	case "RecoverRun":
		resp, err := m.operatorClient().RecoverRun(context.Background(), auth(m.runner, &v2.RecoverRunRequest{
			SessionId:        sessionID,
			ClientRequestId:  decision.ClientRequestID,
			Confirmed:        true,
			InterruptConsent: true,
		}, true))
		must(err)
		m.record("m2-worker-loss-recover-run", resp.Msg)
	case "ReconcileRun":
		resp, err := m.operatorClient().ReconcileRun(context.Background(), auth(m.runner, &v2.ReconcileRunRequest{
			SessionId:        sessionID,
			ClientRequestId:  decision.ClientRequestID,
			Confirmed:        true,
			InterruptConsent: true,
		}, true))
		must(err)
		m.record("m2-worker-loss-reconcile-run", resp.Msg)
	case "Close":
		must(m.close(sessionID, decision.ClientRequestID))
		return
	default:
		must(json.NewEncoder(m.evidence).Encode(map[string]any{
			"kind":             "m2-worker-loss-preserved-unknown",
			"session_id":       sessionID,
			"provider_run_id":  providerRunID,
			"worker_pid":       lossReceipt.SignalRecord.PID,
			"operator_action":  opStateMsg.GetAction().String(),
			"outcome_unknown":  opStateMsg.GetOutcomeUnknown(),
			"preserve_unknown": decision.PreserveUnknown,
		}))
		m.markEvidenceNeeded("case3_worker_loss_settlement", "public operator exposes no permitted settlement action; unknown state is preserved")
		return
	}
	// Recover/Reconcile proves an operation result, not whole-session settlement.
	must(m.close(sessionID, "m2-worker-loss-final-close"))
}

func evaluateMixedWorkspaceLegacyAndModern(
	seededRecords []m2LegacySeededRecord,
	observedLegacyRuns map[string]*pb.RunProjection,
	modernRun *pb.RunProjection,
	modernControllerID string,
	listedItems []*pb.RunProjection,
) error {
	if len(seededRecords) == 0 {
		return errors.New("zero seeded v0.1.3 records to verify")
	}
	listedByID := make(map[string]*pb.RunProjection, len(listedItems))
	for _, item := range listedItems {
		if item != nil && item.GetRunId() != "" {
			listedByID[item.GetRunId()] = item
		}
	}
	for _, seeded := range seededRecords {
		proj := observedLegacyRuns[seeded.RunID]
		if proj == nil {
			return fmt.Errorf("retained v0.1.3 Run %s (%s) not readable via public.v2 GetRun", seeded.RunID, seeded.Label)
		}
		expected, known := pb.RecordCompatibility_value[seeded.ExpectedCompatibility]
		if !known || expected == int32(pb.RecordCompatibility_RECORD_COMPATIBILITY_UNSPECIFIED) ||
			expected == int32(pb.RecordCompatibility_RECORD_COMPATIBILITY_MODERN) ||
			proj.GetRecordCompatibility() != pb.RecordCompatibility(expected) {
			return fmt.Errorf("retained v0.1.3 Run %s compatibility %s != expected legacy value %s", seeded.RunID, proj.GetRecordCompatibility(), seeded.ExpectedCompatibility)
		}
		if proj.GetController().GetControllerId() != seeded.ControllerID {
			return fmt.Errorf("retained v0.1.3 Run %s writer-holder controller_id %q != %q", seeded.RunID, proj.GetController().GetControllerId(), seeded.ControllerID)
		}
		if listedByID[seeded.RunID] == nil {
			return fmt.Errorf("mixed-workspace public.v2 ListRuns omitted retained v0.1.3 Run %s", seeded.RunID)
		}
	}
	if modernRun == nil || modernRun.GetRunId() == "" {
		return errors.New("modern v2 Run in mixed workspace is nil or missing run_id")
	}
	if modernRun.GetRecordCompatibility() != pb.RecordCompatibility_RECORD_COMPATIBILITY_MODERN {
		return fmt.Errorf("modern v2 Run compatibility %s != RECORD_COMPATIBILITY_MODERN", modernRun.GetRecordCompatibility().String())
	}
	if modernRun.GetController().GetControllerId() != modernControllerID {
		return fmt.Errorf("modern v2 Run writer-holder controller_id %q != %q", modernRun.GetController().GetControllerId(), modernControllerID)
	}
	if listedByID[modernRun.GetRunId()] == nil {
		return fmt.Errorf("mixed-workspace public.v2 ListRuns omitted modern v2 Run %s", modernRun.GetRunId())
	}
	return nil
}

func (m *m2Runner) runCase5LegacyV013MixedWorkspace(workspaceID string) {
	receiptRaw, err := os.ReadFile(m.m2Input.LegacySeed.SeedReceiptPath)
	if err != nil {
		m.markEvidenceNeeded("case5_legacy_seed_receipt", fmt.Sprintf("missing OUTPUT legacy seed receipt at %s: %v", m.m2Input.LegacySeed.SeedReceiptPath, err))
		return
	}
	var receipt m2LegacySeedReceipt
	if err := json.Unmarshal(receiptRaw, &receipt); err != nil {
		m.markEvidenceNeeded("case5_legacy_seed_receipt_json", err.Error())
		return
	}
	if err := validateLegacySeedOutputReceipt(receipt); err != nil {
		m.markEvidenceNeeded("case5_legacy_seed_receipt_validation", err.Error())
		return
	}
	if digestFile(receipt.CarrierPath) != receipt.CarrierSHA256 {
		m.markEvidenceNeeded("case5_legacy_seed_carrier_digest", "seeded v0.1.3 carrier digest changed after seeding")
		return
	}

	// Start current fixed H3 against the v0.1.3 seeded home/workspace via OwnedProcessRegistry.
	upgSocket := filepath.Join(receipt.SeedHome, "v013-upgrade-check.sock")
	upgArgv := []string{m.input.Images["h3"].Path, "serve", "--socket", upgSocket}
	upgCmd := exec.Command(upgArgv[0], upgArgv[1:]...)
	upgCmd.Env = append(gulEnvironment(os.Environ()),
		"HOME="+receipt.SeedHome,
		"DOLGORAE_HOME="+filepath.Join(receipt.SeedHome, ".dolgorae"),
		"CODEX_HOME="+filepath.Join(receipt.SeedHome, "codex"),
		"TMPDIR="+filepath.Join(receipt.SeedHome, "tmp"),
	)
	upgCmd.Dir = receipt.SeedWorkspace
	upgCmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := upgCmd.Start(); err != nil {
		m.markEvidenceNeeded("case5_legacy_upgrade_gateway_start", err.Error())
		return
	}
	upgDone := make(chan error, 1)
	go func() { upgDone <- upgCmd.Wait() }()
	upgPGID, err := syscall.Getpgid(upgCmd.Process.Pid)
	if err != nil {
		m.markEvidenceNeeded("case5_legacy_upgrade_gateway_pgid", err.Error())
		return
	}
	must(m.postLoopbackControl("/v1/m2-register-owned-gateway", map[string]any{
		"role":      "legacy_upgrade_h3_gateway",
		"pid":       upgCmd.Process.Pid,
		"pgid":      upgPGID,
		"argv":      upgArgv,
		"image_key": "h3",
	}))
	defer func() {
		_ = m.postLoopbackControl("/v1/m2-stop-owned-gateway", map[string]any{
			"role": "legacy_upgrade_h3_gateway",
			"pid":  upgCmd.Process.Pid,
		})
		<-upgDone
	}()

	deadline := time.Now().Add(20 * time.Second)
	socketReady := false
	for time.Now().Before(deadline) {
		if _, err := os.Lstat(upgSocket); err == nil {
			socketReady = true
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !socketReady {
		m.markEvidenceNeeded("case5_legacy_upgrade_gateway_socket", "current fixed H3 did not open upgrade socket on v0.1.3 seed_home within 20s")
		return
	}

	httpClient, closeIdle, err := newUnixPublicV2HTTPClient(upgSocket)
	if err != nil {
		m.markEvidenceNeeded("case5_legacy_upgrade_client", err.Error())
		return
	}
	defer closeIdle()

	ctx := context.Background()
	provClient := dolgoraev2connect.NewProvisioningServiceClient(httpClient, "http://localhost", connect.WithGRPC(), connect.WithReadMaxBytes(8<<20), connect.WithSendMaxBytes(8<<20))
	runClient := dolgoraev2connect.NewRunServiceClient(httpClient, "http://localhost", connect.WithGRPC(), connect.WithReadMaxBytes(8<<20), connect.WithSendMaxBytes(8<<20))

	backupMatches, _ := filepath.Glob(filepath.Join(receipt.SeedHome, ".dolgorae", m.m2Input.LegacySeed.MigrationBackupGlob))
	observedRecords := make([]map[string]any, 0, len(receipt.SeededRecords))
	observedLegacyRuns := make(map[string]*pb.RunProjection, len(receipt.SeededRecords))
	wsRef := &pb.WorkspaceRef{
		AbsolutePath:        receipt.CanonicalWorkspacePath,
		ExpectedWorkspaceId: receipt.WorkspaceID,
	}
	for _, seeded := range receipt.SeededRecords {
		gotRun, getErr := runClient.GetRun(ctx, connect.NewRequest(&pb.GetRunRequest{
			Context: reqCtxV2("m2-v013-seed-client"),
			Run: &pb.RunRef{
				RunId:     seeded.RunID,
				Workspace: wsRef,
			},
		}))
		if getErr != nil {
			observedRecords = append(observedRecords, map[string]any{
				"label":                  seeded.Label,
				"run_id":                 seeded.RunID,
				"expected_compatibility": seeded.ExpectedCompatibility,
				"error":                  getErr.Error(),
			})
			continue
		}
		proj := gotRun.Msg.GetRun()
		observedLegacyRuns[seeded.RunID] = proj
		observedRecords = append(observedRecords, map[string]any{
			"label":                  seeded.Label,
			"run_id":                 seeded.RunID,
			"expected_compatibility": seeded.ExpectedCompatibility,
			"observed_compatibility": proj.GetRecordCompatibility().String(),
			"writer_controller_id":   proj.GetController().GetControllerId(),
			"lifecycle":              proj.GetLifecycle().String(),
		})
	}

	// Legacy reads above establish the upgrade before configuring the modern carrier policy.
	for _, args := range [][]string{
		{"specialist", "policy", "validate", "--workspace", receipt.SeedWorkspace, "--file", m.input.PolicyFile},
		{"specialist", "policy", "add", "gul-native-gate-b", "--workspace", receipt.SeedWorkspace, "--file", m.input.PolicyFile},
		{"specialist", "policy", "show", "gul-native-gate-b", "--workspace", receipt.SeedWorkspace},
	} {
		command := exec.CommandContext(ctx, m.input.Images["h3"].Path, args...)
		command.Env, command.Dir = upgCmd.Env, receipt.SeedWorkspace
		raw, commandErr := command.Output()
		var envelope struct {
			OK bool `json:"ok"`
		}
		decodeErr := json.Unmarshal(raw, &envelope)
		must(json.NewEncoder(m.evidence).Encode(map[string]any{
			"kind": "m2-case5-modern-policy-bootstrap", "argv": args,
			"success": commandErr == nil && decodeErr == nil && envelope.OK,
		}))
		if commandErr != nil || decodeErr != nil || !envelope.OK {
			m.markEvidenceNeeded("case5_modern_policy_bootstrap", "fixed H3 policy bootstrap failed after legacy upgrade")
			return
		}
	}
	// Create a modern v2 Run in the SAME mixed workspace on fixed H3 with a distinct modern controller carrier.
	modernCarrier, err := createSecondaryControllerCarrier(receipt.SeedHome, "m2-case5-modern-subject", "gul-native-gate-b")
	must(err)
	var modernProj *pb.RunProjection
	if preparedProv, provErr := prepareSecondaryProvisioningInput(m.input.ProvisioningFile, receipt.WorkspaceID, receipt.CanonicalWorkspacePath, "can_edit"); provErr == nil {
		if validated, valErr := provClient.ValidateProvisioning(ctx, connect.NewRequest(&pb.ValidateProvisioningRequest{
			Context: reqCtxV2(modernCarrier.InstallationID),
			Input:   preparedProv,
		})); valErr == nil && len(validated.Msg.GetBlockers()) == 0 && validated.Msg.GetCaptured().GetSelection() != nil {
			sel := validated.Msg.GetCaptured().GetSelection()
			cfg := sel.GetConfiguration()
			startReq := &pb.StartRunRequest{
				Context:              reqCtxV2(modernCarrier.InstallationID),
				IdempotencyKey:       "start-m2-case5-mixed-modern",
				Workspace:            wsRef,
				Controller:           modernCarrier.CarrierRef,
				Provisioning:         sel,
				RequestedMode:        cfg.GetRequestedAccess(),
				ExecutionLane:        cfg.GetExecutionLane(),
				Purpose:              cfg.GetPurposeKind(),
				PurposeLabel:         cfg.PurposeLabel,
				RequiredAssurance:    cfg.GetRequiredAssurance(),
				RequiredCapabilities: append([]string(nil), cfg.GetRequiredCapabilities()...),
				Instructions:         validated.Msg.GetCaptured().GetInstructions(),
			}
			if modelID := cfg.GetModel(); modelID != "" {
				startReq.Model = &modelID
			}
			if effort := cfg.GetEffort(); effort != "" {
				startReq.Effort = &effort
			}
			if started, sErr := runClient.StartRun(ctx, connect.NewRequest(startReq)); sErr == nil {
				modernProj = started.Msg.GetRun()
			}
		}
	}

	var listedItems []*pb.RunProjection
	if listedRuns, lErr := runClient.ListRuns(ctx, connect.NewRequest(&pb.ListRunsRequest{
		Context:   reqCtxV2(modernCarrier.InstallationID),
		Workspace: wsRef,
	})); lErr == nil {
		listedItems = listedRuns.Msg.GetItems()
	}

	mixedErr := evaluateMixedWorkspaceLegacyAndModern(receipt.SeededRecords, observedLegacyRuns, modernProj, modernCarrier.ControllerID, listedItems)
	if mixedErr != nil {
		m.markEvidenceNeeded("case5_mixed_workspace_legacy_and_modern", mixedErr.Error())
	}
	// Retain provider proof before later Close or Gul checks can fail.
	must(json.NewEncoder(m.evidence).Encode(map[string]any{
		"kind":                   "m2-legacy-v013-provider-read-proof",
		"mixed_workspace_valid":  mixedErr == nil,
		"seed_receipt_path":      m.m2Input.LegacySeed.SeedReceiptPath,
		"seeded_records_checked": observedRecords,
		"migration_backups":      backupMatches,
		"modern_provider_run":    modernProj,
	}))

	if modernProj != nil && modernProj.GetRunId() != "" {
		if err := m.closeM2PublicRun(ctx, runClient, newM2CloseRunClient(httpClient), modernCarrier,
			&pb.RunRef{RunId: modernProj.GetRunId(), Workspace: wsRef}, modernProj.GetStateRevision()); err != nil {
			m.markEvidenceNeeded("case5_modern_public_close", err.Error())
		}
	}

	// Also exercise the Gul production path for modern session creation and listing in the primary workspace.
	modern := m.create(workspaceID, "m2-case5-modern-coexisting", "M2_MODERN_IN_MIXED_WORKSPACE")
	modernID := modern.Session.SessionId
	m.finalM2(modernID)
	gulListed, err := m.sessionClient().ListSessions(ctx, auth(m.runner, &v2.ListSessionsRequest{Limit: 50}, false))
	must(err)
	foundGulModern := false
	for _, s := range gulListed.Msg.GetSessions() {
		if s.GetSessionId() == modernID {
			foundGulModern = true
			break
		}
	}
	if !foundGulModern {
		m.markEvidenceNeeded("case5_gul_modern_session_listing", "Gul ListSessions did not return newly created modern session")
	}
	must(m.close(modernID, "m2-case5-modern-close"))

	must(json.NewEncoder(m.evidence).Encode(map[string]any{
		"kind":                   "m2-legacy-v013-upgrade-check",
		"seed_receipt_path":      m.m2Input.LegacySeed.SeedReceiptPath,
		"seeded_records_checked": observedRecords,
		"migration_backups":      backupMatches,
		"modern_gul_session_id":  modernID,
	}))
}

func (m *m2Runner) runCase6LargeTimelineAndPartialHistoryFault(workspaceID, workspaceRoot string) {
	created := m.create(workspaceID, "m2-case6-large-timeline", "M2_LARGE_TIMELINE_TURN 1")
	sessionID := created.Session.SessionId
	m.finalM2(sessionID)
	m.runCase6HistoryRemainder(sessionID, 1, workspaceRoot)
}

func (m *m2Runner) runCase6HistoryRemainder(sessionID string, completedTurns int, workspaceRoot string) {
	minTurns := m.m2Input.Workload.LargeTimelineMinTurns
	if minTurns < 30 {
		minTurns = 30
	}
	targetItems := m.m2Input.Workload.LargeTimelineTargetItems
	if targetItems < 500 {
		targetItems = 500
	}
	// Conversation projects one user and one final assistant item per Turn.
	// Multiple model output messages do not create extra conversation rows.
	if required := (targetItems + 1) / 2; required > minTurns {
		minTurns = required
	}
	focus := gulv2connect.NewEventsServiceClient(m.http, m.origin)
	setFocus := func(visible bool) {
		_, err := focus.Focus(context.Background(), auth(m.runner, &v2.FocusRequest{StreamId: "m2-large-history", SessionIds: []string{sessionID}, Visible: visible}, false))
		must(err)
	}
	setFocus(true)
	defer func() {
		_, _ = focus.Focus(context.Background(), auth(m.runner, &v2.FocusRequest{StreamId: "m2-large-history", Visible: false}, false))
	}()
	for turnIdx := completedTurns + 1; turnIdx <= minTurns; turnIdx++ {
		setFocus(true)
		m.send(sessionID, fmt.Sprintf("M2_LARGE_TIMELINE_TURN %d", turnIdx), fmt.Sprintf("m2-large-turn-%02d", turnIdx))
		m.finalM2(sessionID)
	}

	// Page through the entire timeline and verify monotonic cursors and non-empty items.
	convClient := gulv2connect.NewConversationServiceClient(m.http, m.origin)
	seenCursors := map[string]bool{}
	totalItems := 0
	beforeCursor := ""
	pages := 0
	for {
		page, err := convClient.ListConversation(context.Background(), auth(m.runner, &v2.ListConversationRequest{
			SessionId: sessionID,
			Before:    beforeCursor,
			Limit:     50,
		}, false))
		must(err)
		pages++
		for _, item := range page.Msg.GetItems() {
			if item.GetCursor() == "" || item.GetText() == "" {
				panic("timeline item missing cursor or text")
			}
			if seenCursors[item.GetCursor()] {
				panic("duplicate timeline cursor across pages: " + item.GetCursor())
			}
			seenCursors[item.GetCursor()] = true
			totalItems++
		}
		if page.Msg.GetBefore() == "" || len(page.Msg.GetItems()) == 0 {
			break
		}
		beforeCursor = page.Msg.GetBefore()
	}

	target500Status := "verified"
	if totalItems < targetItems || pages < 2 {
		target500Status = "evidence-needed"
		m.markEvidenceNeeded(
			"case6_large_timeline_target_500",
			fmt.Sprintf("observed %d timeline items across %d pages after %d turns; required >= %d items across >= 2 pages", totalItems, pages, minTurns, targetItems),
		)
	}
	must(json.NewEncoder(m.evidence).Encode(map[string]any{
		"kind":                    "m2-large-timeline-pagination",
		"session_id":              sessionID,
		"turns_completed":         minTurns,
		"pages_fetched":           pages,
		"observed_timeline_items": totalItems,
		"target_500_items_status": target500Status,
	}))

	m.runCase6PartialHistoryFault(sessionID, workspaceRoot, nil)
}

// This smaller proof is separate from the retained large-timeline receipt.
func (m *m2Runner) runCase6PartialHistoryFaultOnly(workspaceID, workspaceRoot string) {
	created := m.create(workspaceID, "m2-case6-history-fault", "M2_PARTIAL_HISTORY_BASELINE")
	sessionID := created.Session.SessionId
	m.finalM2(sessionID)
	focus := gulv2connect.NewEventsServiceClient(m.http, m.origin)
	_, err := focus.Focus(context.Background(), auth(m.runner, &v2.FocusRequest{StreamId: "m2-history-fault", SessionIds: []string{sessionID}, Visible: true}, false))
	must(err)
	defer func() {
		_, _ = focus.Focus(context.Background(), auth(m.runner, &v2.FocusRequest{StreamId: "m2-history-fault", Visible: false}, false))
	}()
	m.runCase6PartialHistoryFault(sessionID, workspaceRoot, nil)
}

func (m *m2Runner) runCase6PartialHistoryFault(sessionID, workspaceRoot string, whileDegraded func(string)) {
	convClient := gulv2connect.NewConversationServiceClient(m.http, m.origin)
	// Capture baseline revision before arming one-shot client timeline read fault.
	sessBefore, err := m.sessionClient().GetSession(context.Background(), auth(m.runner, &v2.GetSessionRequest{SessionId: sessionID}, false))
	must(err)
	beforeRev := sessBefore.Msg.GetSession().GetStateRevision()
	providerRunID := m.providerRunID(sessionID)

	// Hold the client timeline read fault until real newer Interaction/aggregate
	// progress is observed, then remove it explicitly to permit history recovery.
	// Arm HOME/m2-timeline-fault.json and verify
	// partial-history degradation while real newer Run/Interaction/aggregate progress occurs.
	faultSpec := map[string]any{
		"schema":          "gul.native-m2-timeline-fault/v1",
		"approval_sha256": m.approval,
		"h3_sha256":       m.input.Images["h3"].SHA256,
		"workspace":       workspaceRoot,
		"run_id":          providerRunID,
		"after_cursor":    "",
	}
	faultPath := filepath.Join(m.input.Home, "m2-timeline-fault.json")
	must(writeM2PrivateReceiptAtomic(faultPath, faultSpec))
	defer os.Remove(faultPath)

	// Cached conversation reads need not reach the provider. The new Turn
	// below must drive a native history refresh and produce the fault receipt.
	// Drive real newer Run, Interaction, and operator aggregate progress while history was degraded.
	prompt := "M2_PARTIAL_HISTORY_APPROVAL newer progress while history degraded"
	protected := m.developmentCandidate == gateway.StartupQuiescenceCandidate || m.developmentCandidate == gateway.H3ReleaseCandidate
	if protected {
		prompt = "GUL_E16_HISTORY_PROTECTED_INPUT"
	}
	for i, root := range m.input.PoolWorkspaces {
		if root == workspaceRoot {
			prompt += fmt.Sprintf(" M2_POOL_WORKSPACE_INDEX=%d", i)
		}
	}
	m.send(sessionID, prompt, "m2-case6-partial-history-turn")
	var duringRev uint64
	var pendingRequestID, duringHistory string
	approvalDeadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(approvalDeadline) {
		_, historyErr := convClient.ListConversation(context.Background(), auth(m.runner, &v2.ListConversationRequest{SessionId: sessionID, Limit: 10}, false))
		curSess, sErr := m.sessionClient().GetSession(context.Background(), auth(m.runner, &v2.GetSessionRequest{SessionId: sessionID}, false))
		listedCards, lErr := m.operatorClient().ListInteractions(context.Background(), auth(m.runner, &v2.ListInteractionsRequest{SessionId: sessionID}, false))
		if sErr == nil && lErr == nil && len(listedCards.Msg.GetCards()) > 0 &&
			curSess.Msg.GetSession().GetStateRevision() > beforeRev &&
			curSess.Msg.GetSession().GetHistoryStatus() == "degraded" {
			listed := listedCards.Msg.GetCards()[0]
			// ListInteractions is a summary; only GetInteraction carries the fences.
			detail, detailErr := m.operatorClient().GetInteraction(context.Background(), auth(m.runner, &v2.GetInteractionRequest{SessionId: sessionID, InteractionId: listed.GetInteractionId()}, false))
			if detailErr != nil || detail.Msg.GetCard() == nil {
				time.Sleep(100 * time.Millisecond)
				continue
			}
			card := detail.Msg.GetCard()
			if protected && !card.GetContainsProtectedInput() {
				panic("timeline fault fixture expected a protected input card")
			}
			duringOperator, operatorErr := m.operatorClient().GetOperatorState(context.Background(), auth(m.runner, &v2.GetOperatorStateRequest{SessionId: sessionID}, false))
			if operatorErr == nil && duringOperator.Msg.GetCanResolve() && card.GetTurnRef() != "" &&
				card.GetTurnRef() == duringOperator.Msg.GetTurnRef() && card.GetState() == v2.InteractionState_INTERACTION_STATE_PENDING {
				if _, err := os.Stat(filepath.Join(m.input.Home, "m2-timeline-fault-receipt.json")); err != nil {
					time.Sleep(100 * time.Millisecond)
					continue
				}
				duringHistory = curSess.Msg.GetSession().GetHistoryStatus()
				duringRev = curSess.Msg.GetSession().GetStateRevision()
				pendingRequestID = card.GetInteractionId()
				m.record("m2-history-degraded-during-new-interaction", curSess.Msg)
				m.record("m2-history-degraded-operator-progress", duringOperator.Msg)
				must(json.NewEncoder(m.evidence).Encode(map[string]any{"kind": "m2-history-fault-reobserved", "session_id": sessionID, "turn_id": m.lastTurn[sessionID], "turn_ref": card.GetTurnRef(), "interaction_id": pendingRequestID, "read_failed": historyErr != nil}))
				break
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	if pendingRequestID == "" {
		lastSession, sessionErr := m.sessionClient().GetSession(context.Background(), auth(m.runner, &v2.GetSessionRequest{SessionId: sessionID}, false))
		lastCards, cardsErr := m.operatorClient().ListInteractions(context.Background(), auth(m.runner, &v2.ListInteractionsRequest{SessionId: sessionID}, false))
		lastOperator, operatorErr := m.operatorClient().GetOperatorState(context.Background(), auth(m.runner, &v2.GetOperatorStateRequest{SessionId: sessionID}, false))
		if sessionErr == nil {
			m.record("m2-history-fault-last-session", lastSession.Msg)
		}
		if cardsErr == nil {
			m.record("m2-history-fault-last-cards", lastCards.Msg)
		}
		if operatorErr == nil {
			m.record("m2-history-fault-last-operator", lastOperator.Msg)
		}
		must(json.NewEncoder(m.evidence).Encode(map[string]any{"kind": "m2-history-fault-timeout", "session_id": sessionID, "before_revision": beforeRev, "session_error": fmt.Sprint(sessionErr), "cards_error": fmt.Sprint(cardsErr), "operator_error": fmt.Sprint(operatorErr)}))
		panic("history degradation did not coexist with a new pending Interaction and revision advance")
	}
	if whileDegraded != nil {
		whileDegraded(pendingRequestID)
	}
	m.answer(sessionID, protected, "approved-during-partial-history")
	must(os.Remove(faultPath))
	m.finalM2(sessionID)

	sessAfter, err := m.sessionClient().GetSession(context.Background(), auth(m.runner, &v2.GetSessionRequest{SessionId: sessionID}, false))
	must(err)
	opAfter, err := m.operatorClient().GetOperatorState(context.Background(), auth(m.runner, &v2.GetOperatorStateRequest{SessionId: sessionID}, false))
	must(err)
	afterRev := sessAfter.Msg.GetSession().GetStateRevision()
	if protected && sessAfter.Msg.GetSession().GetHistoryStatus() != "ready" {
		panic("timeline did not return to ready after removing the isolated fault")
	}
	if !(duringRev > beforeRev && afterRev > duringRev && pendingRequestID != "") {
		m.markEvidenceNeeded(
			"case6_partial_history_live_progress",
			fmt.Sprintf("expected real newer Run/Interaction/aggregate progress (beforeRev=%d duringRev=%d afterRev=%d requestID=%q)", beforeRev, duringRev, afterRev, pendingRequestID),
		)
	}
	must(json.NewEncoder(m.evidence).Encode(map[string]any{
		"kind":                        "m2-partial-history-degradation-verified",
		"session_id":                  sessionID,
		"revision_before_fault":       beforeRev,
		"revision_during_interaction": duringRev,
		"revision_after_settlement":   afterRev,
		"interaction_request_id":      pendingRequestID,
		"session_state_after":         sessAfter.Msg.GetSession().GetState().String(),
		"operator_action_after":       opAfter.Msg.GetAction().String(),
		"history_status_during_fault": duringHistory,
		"history_status_after":        sessAfter.Msg.GetSession().GetHistoryStatus(),
	}))
	_ = os.Remove(faultPath)
	must(m.close(sessionID, "m2-case6-close"))
}

type d4LoadCampaignReceipt struct {
	Schema                  string   `json:"schema"`
	ApprovalSHA256          string   `json:"approval_sha256"`
	ActiveSessionIDs        []string `json:"active_session_ids"`
	BrowserClientCount      int      `json:"browser_client_count"`
	WatchedSessionsTotal    int      `json:"watched_sessions_total"`
	MaxProviderStreams      int      `json:"max_provider_streams"`
	WarmupSeconds           float64  `json:"warmup_seconds"`
	MeasuredDurationSeconds float64  `json:"measured_duration_seconds"`
	CampaignVerdict         string   `json:"campaign_verdict"`
}

func validateD4LoadCampaignReceipt(path, expectedApproval string, expectedSessions []string, workload m2Workload) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("D4 600s browser load campaign receipt not supplied at %s: %w", path, err)
	}
	var receipt d4LoadCampaignReceipt
	if err := json.Unmarshal(raw, &receipt); err != nil {
		return fmt.Errorf("invalid D4 load campaign receipt JSON: %w", err)
	}
	if receipt.Schema != "gul.native-m2-d4-load-campaign-receipt/v1" {
		return fmt.Errorf("unexpected D4 load campaign receipt schema %q", receipt.Schema)
	}
	if receipt.ApprovalSHA256 != expectedApproval {
		return errors.New("D4 load campaign receipt approval_sha256 mismatch")
	}
	if len(receipt.ActiveSessionIDs) != len(expectedSessions) {
		return fmt.Errorf("D4 load campaign active session count %d != %d", len(receipt.ActiveSessionIDs), len(expectedSessions))
	}
	expected := make(map[string]bool, len(expectedSessions))
	for _, id := range expectedSessions {
		if id == "" || expected[id] {
			return errors.New("invalid expected D4 session identities")
		}
		expected[id] = true
	}
	for _, id := range receipt.ActiveSessionIDs {
		if !expected[id] {
			return errors.New("D4 receipt changed active session identity")
		}
		delete(expected, id)
	}
	if len(expected) != 0 {
		return errors.New("D4 receipt omitted an active session")
	}
	if receipt.BrowserClientCount != workload.BrowserClients {
		return fmt.Errorf("D4 load campaign browser_client_count %d != %d", receipt.BrowserClientCount, workload.BrowserClients)
	}
	if receipt.WatchedSessionsTotal != workload.BrowserClients*workload.WatchedSessionsPerClient {
		return fmt.Errorf("D4 load campaign watched_sessions_total %d != %d", receipt.WatchedSessionsTotal, workload.BrowserClients*workload.WatchedSessionsPerClient)
	}
	if receipt.MaxProviderStreams > workload.ProviderStreamCap || receipt.MaxProviderStreams <= 0 {
		return fmt.Errorf("D4 load campaign max_provider_streams %d violates cap %d", receipt.MaxProviderStreams, workload.ProviderStreamCap)
	}
	if receipt.WarmupSeconds < float64(workload.WarmupSeconds) {
		return fmt.Errorf("D4 load campaign warmup_seconds %.1f < %d", receipt.WarmupSeconds, workload.WarmupSeconds)
	}
	if receipt.MeasuredDurationSeconds < float64(workload.MeasuredDurationSeconds) {
		return fmt.Errorf("D4 load campaign measured_duration_seconds %.1f < %d", receipt.MeasuredDurationSeconds, workload.MeasuredDurationSeconds)
	}
	if receipt.CampaignVerdict != "passed" {
		return fmt.Errorf("D4 load campaign verdict is %q (required \"passed\")", receipt.CampaignVerdict)
	}
	return nil
}

func (m *m2Runner) runCase7SaturatedPoolAndActorReads() {
	ctx := context.Background()
	wsClient := gulv2connect.NewWorkspaceServiceClient(m.http, m.origin)
	activeSessionIDs := make([]string, 0, 10)
	for i := 0; i < 10; i++ {
		rootID := fmt.Sprintf("root-%d", i+2)
		reg, err := wsClient.Register(ctx, auth(m.runner, &v2.WorkspaceServiceRegisterRequest{
			RootId:       rootID,
			RelativePath: ".",
		}, true))
		must(err)
		wsID := reg.Msg.GetWorkspace().GetWorkspaceId()
		if wsID == "" {
			panic("pool workspace registration produced no verified identity")
		}
		created := m.create(wsID, fmt.Sprintf("m2-pool-%02d", i), fmt.Sprintf("M2_POOL_INIT_%02d", i))
		activeSessionIDs = append(activeSessionIDs, created.Session.SessionId)
	}
	for _, id := range activeSessionIDs {
		m.finalM2(id)
	}

	// Seed 500 synthetic CLOSED Gul-cache rows in the SAME SQLite DB before warmup.
	dbPath := filepath.Join(m.input.Data, "gul.sqlite")
	seedReceiptPath := filepath.Join(m.input.Home, "m2-closed-seed-receipt.json")
	seedReceipt, err := storage.SeedNativeM2ClosedBenchmarkRows(ctx, dbPath, 500, m.input.Workspace, seedReceiptPath)
	must(err)
	if seedReceipt.SeededCount != 500 || seedReceipt.ProviderRunsFabricated {
		panic("failed to seed 500 synthetic CLOSED Gul-cache rows before warmup")
	}

	// Meter local actor reads against the shared 510-row SQLite DB.
	actorReceiptPath := filepath.Join(m.input.Home, "m2-actor-read-measurement.json")
	actorMeasurement, err := storage.MeasureNativeM2LocalActorReads(ctx, dbPath, activeSessionIDs, 500, actorReceiptPath)
	must(err)

	activeSessions := make([]map[string]string, 0, len(activeSessionIDs))
	for _, id := range activeSessionIDs {
		activeSessions = append(activeSessions, map[string]string{"session_id": id, "run_id": m.providerRunID(id)})
	}
	// The browser receives actual persisted Gul-to-provider bindings.
	seamInputPath := filepath.Join(m.input.Home, "m2-d4-pool-seam-input.json")
	loadReceiptPath := filepath.Join(m.input.Home, "m2-d4-load-campaign-receipt.json")
	seamInput := map[string]any{
		"schema":                      "gul.native-m2-d4-pool-seam-input/v1",
		"approval_sha256":             m.approval,
		"gul_origin":                  m.origin,
		"loopback_emissions_url":      fmt.Sprintf("http://127.0.0.1:%d/v1/m2-emissions", m.input.Ports["responses"]),
		"sqlite_db_path":              dbPath,
		"active_session_ids":          activeSessionIDs,
		"active_sessions":             activeSessions,
		"password":                    m.password,
		"browser_runtime":             m.m2Input.BrowserRuntime,
		"h3_sha256":                   m.input.Images["h3"].SHA256,
		"watched_session_ids":         activeSessionIDs[:6],
		"background_session_ids":      activeSessionIDs[6:],
		"browser_clients":             m.m2Input.Workload.BrowserClients,
		"watched_sessions_per_client": m.m2Input.Workload.WatchedSessionsPerClient,
		"provider_stream_cap":         m.m2Input.Workload.ProviderStreamCap,
		"warmup_seconds":              m.m2Input.Workload.WarmupSeconds,
		"measured_duration_seconds":   m.m2Input.Workload.MeasuredDurationSeconds,
		"closed_seed_receipt_path":    seedReceiptPath,
		"actor_read_receipt_path":     actorReceiptPath,
		"expected_load_receipt_path":  loadReceiptPath,
	}
	must(writeM2PrivateReceiptAtomic(seamInputPath, seamInput))

	script := os.Getenv("GUL_M2_BROWSER_SCRIPT")
	if script == "" || digestFile(script) != os.Getenv("GUL_M2_BROWSER_SCRIPT_SHA256") {
		panic("approved M2 browser harness identity is missing or changed")
	}
	campaignBudget := time.Duration(m.m2Input.Workload.WarmupSeconds+m.m2Input.Workload.MeasuredDurationSeconds)*time.Second + 12*time.Minute
	campaignCtx, cancelCampaign := context.WithTimeout(ctx, campaignBudget)
	defer cancelCampaign()
	profileDone := make(chan error, 1)
	go func() {
		_, err := runM2WarmProfileProbe(campaignCtx, m.input.Home, m.approval, m.input.Images["h3"].SHA256)
		profileDone <- err
	}()
	browserErr := runD4BrowserCampaignProcess(campaignCtx, script, seamInputPath, campaignBudget)
	if browserErr != nil {
		cancelCampaign()
	}
	profileErr := <-profileDone
	must(errors.Join(browserErr, profileErr))
	must(validateD4DetailedBrowserReceipt(filepath.Join(m.input.Home, "m2-d4-browser-receipt.json"), m.approval, activeSessionIDs, m.m2Input.Workload))
	if err := validateD4LoadCampaignReceipt(loadReceiptPath, m.approval, activeSessionIDs, m.m2Input.Workload); err != nil {
		m.markEvidenceNeeded("case7_d4_browser_600s_load_campaign", err.Error())
	}

	must(json.NewEncoder(m.evidence).Encode(map[string]any{
		"kind":                    "m2-saturated-pool-actor-reads",
		"actor_read_measurement":  actorMeasurement,
		"closed_seed_receipt_sha": digestFile(seedReceiptPath),
		"d4_pool_seam_input_path": seamInputPath,
		"d4_load_receipt_path":    loadReceiptPath,
	}))

	for _, id := range activeSessionIDs {
		must(m.close(id, "m2-pool-close-"+id))
	}
}

func runM2Main(body []byte, approval string) {
	var input m2Request
	must(json.Unmarshal(body, &input))
	for _, name := range []string{"gul", "h3", "secondary_h3", "legacy_v013", "codex", "companion", "driver"} {
		if digestFile(input.Images[name].Path) != input.Images[name].SHA256 {
			panic("M2 image changed after preflight: " + name)
		}
	}
	evidence, e := os.OpenFile(filepath.Join(input.Home, "m2-driver-events.jsonl"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	must(e)
	defer evidence.Close()
	r := &runner{
		input:             input.request,
		evidence:          evidence,
		lastTurn:          map[string]string{},
		preexistingNative: nativeCandidates(string(nativeProcessTable()), input.Images["codex"].Path, os.Getuid(), nil),
	}
	m := &m2Runner{runner: r, m2Input: input, approval: approval}
	defer func() {
		failure := recover()
		if failure != nil {
			must(json.NewEncoder(evidence).Encode(map[string]any{"kind": "m2-driver-failure", "failure": fmt.Sprint(failure)}))
		}
		logical := true
		if (failure != nil || len(m.evidenceNeeded) != 0) && r.http != nil {
			for _, id := range r.sessions {
				if e := r.close(id, "m2-failure-cleanup-"+id); e != nil {
					logical = false
				}
			}
		}
		if e := r.stop(); e != nil {
			logical = false
		}
		functionalComplete := failure == nil && len(m.evidenceNeeded) == 0
		_ = json.NewEncoder(os.Stdout).Encode(map[string]any{
			"schema":              "gul.native-m2-public-driver/v1",
			"logical_cleanup":     logical,
			"functional_complete": functionalComplete,
			"evidence_needed":     m.evidenceNeeded,
			"approval_sha256":     approval,
			"failure":             fmt.Sprint(failure),
		})
		if !functionalComplete || !logical {
			os.Exit(1)
		}
	}()

	provisioning, e := os.ReadFile(input.ProvisioningFile)
	must(e)
	output, e := os.OpenFile(filepath.Join(input.Data, "provisioning-input.json"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	must(e)
	_, e = output.Write(provisioning)
	must(e)
	must(output.Close())

	must(r.start())
	workspaceID := r.readyWorkspace()
	m.runCase1FirstWriteApprovalAndClose(workspaceID)
	m.runCase2GatewayLossMidSubmit(workspaceID)
	m.runCase3WorkerLossOrphanedAdmission(workspaceID)
	m.runSecondaryBuildHandoffCase()
	m.runCase5LegacyV013MixedWorkspace(workspaceID)
	m.runCase6LargeTimelineAndPartialHistoryFault(workspaceID, input.Workspace)
	m.runCase7SaturatedPoolAndActorReads()
	must(r.stop())
}
