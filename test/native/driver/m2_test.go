package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	v2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"github.com/rootkernel/gul/internal/gateway"
	"google.golang.org/protobuf/proto"
)

func TestM2ClockBracketedVerdictDistinguishesPassInconclusiveAndFail(t *testing.T) {
	brackets := []clockBracketSample{
		{HostSendNS: 100_000_000, BrowserPerfNS: 50_000_000, HostRecvNS: 102_000_000},
		{HostSendNS: 200_000_000, BrowserPerfNS: 150_000_000, HostRecvNS: 202_000_000},
	}

	passed, err := evaluateClockBracketedSample(
		"ev-pass", "run-1", "turn-1",
		300_000_000, 330_000_000, 340_000_000, 420_000_000,
		brackets, 1000.0,
	)
	if err != nil || passed.Verdict != "passed" || passed.SToPaintUpperMS > 1000.0 {
		t.Fatalf("expected passed verdict within 1s, got %+v err=%v", passed, err)
	}

	inconclusive, err := evaluateClockBracketedSample(
		"ev-inc", "run-1", "turn-2",
		300_000_000, 920_000_000, 940_000_000, 1_300_000_000,
		brackets, 1000.0,
	)
	if err != nil || inconclusive.Verdict != "inconclusive" {
		t.Fatalf("expected inconclusive when S-to-paint > 1s but R_pub-to-paint <= 1s, got %+v err=%v", inconclusive, err)
	}

	failed, err := evaluateClockBracketedSample(
		"ev-fail", "run-1", "turn-3",
		300_000_000, 340_000_000, 360_000_000, 1_400_000_000,
		brackets, 1000.0,
	)
	if err != nil || failed.Verdict != "failed" {
		t.Fatalf("expected failed when R_pub-to-paint lower bound > 1s, got %+v err=%v", failed, err)
	}

	if _, err := evaluateClockBracketedSample(
		"ev-bad", "run-1", "turn-4",
		400_000_000, 350_000_000, 360_000_000, 500_000_000,
		brackets, 1000.0,
	); err == nil {
		t.Fatal("expected causal ordering violation when publicReceiveNS < loopbackEmitNS")
	}
}

func TestM2WorkerLossRecoveryUsesOnlyPermittedPublicAction(t *testing.T) {
	recoverDec := decideWorkerLossAction(&v2.GetOperatorStateResponse{
		Action:     v2.OperatorAction_OPERATOR_ACTION_RECOVER,
		CanRecover: true,
	}, "base")
	if recoverDec.InvokeMethod != "RecoverRun" || recoverDec.ClientRequestID != "base-OPERATOR_ACTION_RECOVER" || recoverDec.PreserveUnknown {
		t.Fatalf("unexpected recover decision: %+v", recoverDec)
	}

	reconcileDec := decideWorkerLossAction(&v2.GetOperatorStateResponse{
		Action:       v2.OperatorAction_OPERATOR_ACTION_RECONCILE,
		CanReconcile: true,
	}, "base")
	if reconcileDec.InvokeMethod != "ReconcileRun" || reconcileDec.ClientRequestID != "base-OPERATOR_ACTION_RECONCILE" {
		t.Fatalf("unexpected reconcile decision: %+v", reconcileDec)
	}

	unpermittedDec := decideWorkerLossAction(&v2.GetOperatorStateResponse{
		Action:         v2.OperatorAction_OPERATOR_ACTION_EXTERNAL_REPAIR,
		CanRecover:     false,
		CanReconcile:   false,
		CanClose:       false,
		OutcomeUnknown: true,
	}, "base")
	if !unpermittedDec.PreserveUnknown || unpermittedDec.InvokeMethod != "" {
		t.Fatalf("expected unpermitted state to preserve unknown without mutation, got %+v", unpermittedDec)
	}
}

func TestM2DifferentBuildBusyAndIdleHandoffPredicates(t *testing.T) {
	home := t.TempDir()
	carrier, err := createSecondaryControllerCarrier(home, "sub-1", "gul-native-gate-b")
	if err != nil || carrier.ControllerID == "" || carrier.InstallationID == "" || carrier.CarrierRef.GetExpectedControllerGeneration() != 1 {
		t.Fatalf("createSecondaryControllerCarrier failed: %+v err=%v", carrier, err)
	}
	info, err := os.Lstat(carrier.CarrierPath)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("expected 0600 private carrier file, got info=%v err=%v", info, err)
	}

	busyErr := connect.NewError(connect.CodeFailedPrecondition, errors.New("busy build handoff refused"))
	busyDetail, detailErr := connect.NewErrorDetail(&pb.DolgoraeErrorDetail{
		DetailVersion: 2, DolgoraeErrorCode: "RECOVERY_REQUIRED", RunId: proto.String("run-093"),
	})
	if detailErr != nil {
		t.Fatal(detailErr)
	}
	busyErr.AddDetail(busyDetail)
	for _, runID := range []string{"", "another-run"} {
		detail, err := connect.NewErrorDetail(&pb.DolgoraeErrorDetail{
			DetailVersion: 2, DolgoraeErrorCode: "RECOVERY_REQUIRED", RunId: proto.String(runID),
		})
		if err != nil {
			t.Fatal(err)
		}
		unbound := connect.NewError(connect.CodeFailedPrecondition, errors.New("unbound recovery refusal"))
		unbound.AddDetail(detail)
		if err := evaluateBusyHandoffRefusal("run-093", []string{"run-093"}, unbound, false); err == nil {
			t.Fatalf("recovery refusal for Run %q qualified the original Run", runID)
		}
	}
	for _, code := range []connect.Code{connect.CodeUnavailable, connect.CodeFailedPrecondition, connect.CodeResourceExhausted, connect.CodeAborted} {
		untyped := connect.NewError(code, errors.New("not proof of a busy Run"))
		if err := evaluateBusyHandoffRefusal("run-093", []string{"run-093"}, untyped, false); err == nil {
			t.Fatalf("untyped %s qualified busy handoff", code)
		}
	}
	wrongDetail, detailErr := connect.NewErrorDetail(&pb.DolgoraeErrorDetail{DetailVersion: 2, DolgoraeErrorCode: "PROFILE_MISMATCH"})
	if detailErr != nil {
		t.Fatal(detailErr)
	}
	wrong := connect.NewError(connect.CodeFailedPrecondition, errors.New("profile mismatch"))
	wrong.AddDetail(wrongDetail)
	if err := evaluateBusyHandoffRefusal("run-093", []string{"run-093"}, wrong, false); err == nil {
		t.Fatal("PROFILE_MISMATCH qualified busy handoff")
	}
	if err := evaluateBusyHandoffRefusal("run-093", []string{"run-093"}, busyErr, false); err != nil {
		t.Fatalf("valid busy handoff refusal rejected: %v", err)
	}
	if err := evaluateBusyHandoffRefusal("run-093", []string{"run-093"}, busyErr, true); err == nil {
		t.Fatal("widened Gul RC admission was accepted")
	}
	if err := evaluateBusyHandoffRefusal("run-093", []string{"run-093", "run-dup"}, busyErr, false); err == nil {
		t.Fatal("duplicate run allocation during busy handoff was accepted")
	}
	if err := evaluateBusyHandoffRefusal("run-093", []string{"run-093"}, nil, false); err == nil {
		t.Fatal("missing busy refusal error was accepted")
	}

	validRun := &pb.GetRunResponse{
		Run: &pb.RunProjection{
			RunId:     "run-093",
			Lifecycle: pb.RunLifecycle_RUN_LIFECYCLE_IDLE,
		},
	}
	validStartLookup := &pb.LookupOperationResponse{
		Result: &pb.LookupOperationResponse_Accepted{
			Accepted: &pb.AcceptedOperation{
				Receipt: &pb.OperationReceipt{
					ReceiptId:           "rcpt-start-093",
					AcceptedInputDigest: "digest-start-093",
					Subjects: &pb.SubjectIdentities{
						RunId: proto.String("run-093"),
					},
				},
			},
		},
	}
	validSubmitLookup := &pb.LookupOperationResponse{
		Result: &pb.LookupOperationResponse_Accepted{
			Accepted: &pb.AcceptedOperation{
				Receipt: &pb.OperationReceipt{
					ReceiptId: "rcpt-submit-093",
					Subjects: &pb.SubjectIdentities{
						RunId:  proto.String("run-093"),
						TurnId: proto.String("turn-093"),
					},
				},
			},
		},
	}
	if err := evaluateSafeIdleHandoff("run-093", "rcpt-start-093", "digest-start-093", validRun, validStartLookup, validSubmitLookup, ""); err != nil {
		t.Fatalf("valid safe-idle handoff rejected: %v", err)
	}
	if err := evaluateSafeIdleHandoff("run-093", "rcpt-start-093", "digest-start-093", validRun, validStartLookup, validSubmitLookup, "TASK-093 schema limitation"); err == nil {
		t.Fatal("known TASK-093 limitation was relabelled as current pass")
	}
}

func TestM2LegacySeedOutputReceiptAndMixedWorkspacePredicates(t *testing.T) {
	seedRecord := m2LegacySeededRecord{
		Label:                 "legacy-v013-migrated-verified",
		RunID:                 "01950000-0000-7000-8000-000000000013",
		WorkspaceID:           "ws-mixed-1",
		ControllerID:          "ctrl-legacy-v013",
		ControllerGeneration:  1,
		IdempotencyKey:        "m2-legacy-v013-seed-1",
		InitialState:          "idle",
		InitialStateVariant:   "dedicated_unstarted",
		ExpectedCompatibility: "RECORD_COMPATIBILITY_ACCEPTED_LEGACY_READ_RECOVER_CLOSE",
	}
	receipt := m2LegacySeedReceipt{
		Schema:             "gul.native-m2-legacy-seed-receipt/v1",
		SourceCommit:       pinnedV013SourceCommit,
		SourceBinarySHA256: pinnedV013BinarySHA256,
		WorkspaceID:        "ws-mixed-1",
		ControllerID:       "ctrl-legacy-v013",
		CarrierPath:        "/private/tmp/m2/v013-carrier.json",
		SyntheticRecords:   false,
		SeededRecords:      []m2LegacySeededRecord{seedRecord},
	}
	if err := validateLegacySeedOutputReceipt(receipt); err != nil {
		t.Fatalf("valid legacy seed output receipt rejected: %v", err)
	}
	synthetic := receipt
	synthetic.SyntheticRecords = true
	if err := validateLegacySeedOutputReceipt(synthetic); err == nil {
		t.Fatal("synthetic legacy seed receipt was accepted")
	}

	legacyProj := &pb.RunProjection{
		RunId:               seedRecord.RunID,
		RecordCompatibility: pb.RecordCompatibility_RECORD_COMPATIBILITY_ACCEPTED_LEGACY_READ_RECOVER_CLOSE,
		Controller: &pb.ControllerProjection{
			ControllerId: "ctrl-legacy-v013",
			Generation:   1,
		},
	}
	modernProj := &pb.RunProjection{
		RunId:               "01950000-0000-7000-8000-000000000099",
		RecordCompatibility: pb.RecordCompatibility_RECORD_COMPATIBILITY_MODERN,
		Controller: &pb.ControllerProjection{
			ControllerId: "ctrl-modern-v2",
			Generation:   1,
		},
	}
	if err := evaluateMixedWorkspaceLegacyAndModern(
		[]m2LegacySeededRecord{seedRecord},
		map[string]*pb.RunProjection{seedRecord.RunID: legacyProj},
		modernProj,
		"ctrl-modern-v2",
		[]*pb.RunProjection{legacyProj, modernProj},
	); err != nil {
		t.Fatalf("valid mixed-workspace legacy+modern evaluation failed: %v", err)
	}

	if err := evaluateMixedWorkspaceLegacyAndModern(
		[]m2LegacySeededRecord{seedRecord},
		map[string]*pb.RunProjection{seedRecord.RunID: legacyProj},
		modernProj,
		"ctrl-modern-v2",
		[]*pb.RunProjection{modernProj},
	); err == nil {
		t.Fatal("mixed-workspace ListRuns omitting retained legacy run was accepted")
	}
	for _, compatibility := range []pb.RecordCompatibility{
		pb.RecordCompatibility_RECORD_COMPATIBILITY_MODERN,
		pb.RecordCompatibility_RECORD_COMPATIBILITY_UNSPECIFIED,
		pb.RecordCompatibility_RECORD_COMPATIBILITY_UNSUPPORTED_SCHEMA,
	} {
		wrong := proto.Clone(legacyProj).(*pb.RunProjection)
		wrong.RecordCompatibility = compatibility
		if err := evaluateMixedWorkspaceLegacyAndModern(
			[]m2LegacySeededRecord{seedRecord},
			map[string]*pb.RunProjection{seedRecord.RunID: wrong},
			modernProj, "ctrl-modern-v2", []*pb.RunProjection{wrong, modernProj},
		); err == nil {
			t.Fatalf("unexpected legacy compatibility %s qualified", compatibility)
		}
	}
}

func TestM2EvidenceNeededAndD4SeamReceiptPreventFalsePass(t *testing.T) {
	m := &m2Runner{}
	m.markEvidenceNeeded("case6_large_timeline_target_500", "observed 480 items (< 500)")
	if len(m.evidenceNeeded) != 1 || m.evidenceNeeded[0]["scope"] != "case6_large_timeline_target_500" {
		t.Fatalf("expected evidenceNeeded to be recorded, got %+v", m.evidenceNeeded)
	}

	missingPath := filepath.Join(t.TempDir(), "missing-d4-receipt.json")
	workload := m2Workload{
		ActiveSessions:           10,
		BrowserClients:           3,
		WatchedSessionsPerClient: 2,
		ProviderStreamCap:        6,
		WarmupSeconds:            30,
		MeasuredDurationSeconds:  600,
	}
	if err := validateD4LoadCampaignReceipt(missingPath, "a", make([]string, 10), workload); err == nil {
		t.Fatal("missing D4 load campaign receipt was accepted")
	}
}

func TestM2WorkerLossReceipt(t *testing.T) {
	const (
		gulSessionID  = "gul-session-case3-distinct"
		providerRunID = "01950000-0000-7000-8000-000000000333"
	)
	receiptPath := filepath.Join(t.TempDir(), "m2-worker-loss-receipt.json")
	approval := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	validReceipt := m2WorkerLossReceipt{
		Schema:         "gul.native-m2-worker-loss-receipt/v1",
		ApprovalSHA256: approval,
		RunID:          providerRunID,
	}
	validReceipt.WorkerProcess.UID = os.Getuid()
	validReceipt.WorkerProcess.ImagePath = filepath.Join(filepath.Dir(receiptPath), "Library/Caches/Gul/runtime", "i-"+gateway.FixedH3SHA256[:10], "dolgorae")
	validReceipt.WorkerProcess.Argv = []string{validReceipt.WorkerProcess.ImagePath, "__worker"}
	validReceipt.WorkerProcess.ImageSHA256 = gateway.FixedH3SHA256
	validReceipt.WorkerProcess.Role = "run_worker"
	validReceipt.WorkerProcess.PID = 42424
	validReceipt.WorkerProcess.PGID = 42424
	validReceipt.WorkerProcess.Birth = "Tue Nov 10 02:00:00 2026"
	validReceipt.SignalRecord.Role = "run_worker"
	validReceipt.SignalRecord.PID = 42424
	validReceipt.SignalRecord.PGID = 42424
	validReceipt.SignalRecord.Birth = "Tue Nov 10 02:00:00 2026"
	validReceipt.SignalRecord.ImageSHA256 = validReceipt.WorkerProcess.ImageSHA256
	validReceipt.SignalRecord.SignaledAtNS = 1
	validReceipt.SignalRecord.Signal = "SIGTERM"
	validReceipt.SignalRecord.IdentityRechecked = true
	validReceipt.SignalRecord.PhysicalAbsence = true
	validReceipt.SignalRecord.AbsenceSamples = 5

	raw, err := json.Marshal(validReceipt)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(receiptPath, raw, 0o600); err != nil {
		t.Fatal(err)
	}

	gotReceipt, err := waitForVerifiedWorkerLossReceipt(receiptPath, approval, providerRunID, 500*time.Millisecond)
	if err != nil || gotReceipt.RunID != providerRunID || gotReceipt.SignalRecord.PID != 42424 {
		t.Fatalf("expected valid worker-loss receipt for provider RunID, got %+v err=%v", gotReceipt, err)
	}

	for _, change := range []func(*m2WorkerLossReceipt){
		func(r *m2WorkerLossReceipt) { r.WorkerProcess.UID++ },
		func(r *m2WorkerLossReceipt) { r.WorkerProcess.PGID++ },
		func(r *m2WorkerLossReceipt) { r.WorkerProcess.Argv = nil },
		func(r *m2WorkerLossReceipt) { r.WorkerProcess.ImageSHA256 = strings.Repeat("0", 64) },
		func(r *m2WorkerLossReceipt) { r.SignalRecord.Birth = "different birth" },
		func(r *m2WorkerLossReceipt) { r.SignalRecord.ImageSHA256 = strings.Repeat("0", 64) },
		func(r *m2WorkerLossReceipt) { r.SignalRecord.SignaledAtNS = 0 },
	} {
		bad := validReceipt
		change(&bad)
		if err := writeM2PrivateReceiptAtomic(receiptPath, bad); err != nil {
			t.Fatal(err)
		}
		if _, err := validateWorkerLossReceipt(receiptPath, approval, providerRunID); err == nil {
			t.Fatal("worker loss qualified with mismatched or incomplete identity")
		}
	}
	if err := writeM2PrivateReceiptAtomic(receiptPath, validReceipt); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(receiptPath, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := validateWorkerLossReceipt(receiptPath, approval, providerRunID); err == nil {
		t.Fatal("publicly readable worker receipt qualified")
	}
	if err := os.Chmod(receiptPath, 0600); err != nil {
		t.Fatal(err)
	}

	// Using Gul session ID instead of persisted provider RunID must fail validation.
	if _, err := validateWorkerLossReceipt(receiptPath, approval, gulSessionID); err == nil {
		t.Fatal("worker-loss receipt matched against Gul sessionID instead of provider RunID was accepted")
	}
}
