package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	clientv2 "github.com/rootkernel/gul/contract/generated/go/clientv2"
	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2/dolgoraev2connect"
	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/gateway"
	"github.com/rootkernel/gul/internal/provider"
)

const (
	pinnedTask093Commit = "9c9b9de96624c31b74f77f91d5843c2227c85da5"
	pinnedTask093SHA256 = "e4a760cbb0bddd198a00ef8541b651a985b0b8c1c615c357c841847ce278c061"
)

type secondaryCarrierIdentity struct {
	InstallationID string
	ControllerID   string
	SubjectID      string
	PrincipalRef   string
	CarrierPath    string
	CarrierRef     *pb.ControllerCarrierRef
}

func reqCtxV2(clientInstanceID string) *pb.RequestContext {
	return &pb.RequestContext{
		ProtocolVersion:  2,
		ClientRequestId:  uuid.NewString(),
		ClientInstanceId: clientInstanceID,
	}
}

func createSecondaryControllerCarrier(home, subjectID, policyName string) (secondaryCarrierIdentity, error) {
	installUUID, err := uuid.NewV7()
	if err != nil {
		return secondaryCarrierIdentity{}, err
	}
	ctrlUUID, err := uuid.NewV7()
	if err != nil {
		return secondaryCarrierIdentity{}, err
	}
	capBytes := make([]byte, 32)
	if _, err := rand.Read(capBytes); err != nil {
		return secondaryCarrierIdentity{}, err
	}
	defer clear(capBytes)

	installationID := installUUID.String()
	controllerID := ctrlUUID.String()
	principalRef, err := provider.PrincipalRef(controllerID, installationID, "interactive_client", subjectID)
	if err != nil {
		return secondaryCarrierIdentity{}, err
	}

	carrierDir := filepath.Join(home, ".dolgorae", "controller-carriers", "gul", installationID)
	if err := os.MkdirAll(carrierDir, 0o700); err != nil {
		return secondaryCarrierIdentity{}, err
	}
	for cur := carrierDir; cur != home && strings.HasPrefix(cur, home+"/"); cur = filepath.Dir(cur) {
		if err := os.Chmod(cur, 0o700); err != nil {
			return secondaryCarrierIdentity{}, err
		}
	}

	carrierPath := filepath.Join(carrierDir, controllerID+".json")
	payload := map[string]any{
		"schema_version": 1,
		"controller_id":  controllerID,
		"kind":           "interactive_client",
		"instance_id":    installationID,
		"subject_id":     subjectID,
		"capability":     base64.RawURLEncoding.EncodeToString(capBytes),
		"orchestration_launch": map[string]string{
			"use_case":               "dolgorae_orchestrated_session",
			"specialist_policy_name": policyName,
		},
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return secondaryCarrierIdentity{}, err
	}
	defer clear(raw)

	f, err := os.OpenFile(carrierPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return secondaryCarrierIdentity{}, err
	}
	_, writeErr := f.Write(raw)
	syncErr := f.Sync()
	closeErr := f.Close()
	if writeErr != nil {
		return secondaryCarrierIdentity{}, writeErr
	}
	if syncErr != nil {
		return secondaryCarrierIdentity{}, syncErr
	}
	if closeErr != nil {
		return secondaryCarrierIdentity{}, closeErr
	}

	return secondaryCarrierIdentity{
		InstallationID: installationID,
		ControllerID:   controllerID,
		SubjectID:      subjectID,
		PrincipalRef:   principalRef,
		CarrierPath:    carrierPath,
		CarrierRef: &pb.ControllerCarrierRef{
			AbsoluteFilePath:             carrierPath,
			ExpectedControllerId:         controllerID,
			ExpectedControllerGeneration: 1,
		},
	}, nil
}

func evaluateBusyHandoffRefusal(originalRunID string, observedRunIDs []string, err error, gulAdmissionWidened bool) error {
	if gulAdmissionWidened {
		return errors.New("Gul RC or production runtime admission must never be widened to accept old build")
	}
	if gateway.FixedH3SHA256 == pinnedTask093SHA256 {
		return errors.New("FixedH3SHA256 was widened to TASK-093 digest")
	}
	if originalRunID == "" {
		return errors.New("originalRunID must not be empty")
	}
	if err == nil {
		return errors.New("expected typed busy-build handoff refusal, got nil error")
	}
	var rpcErr *connect.Error
	if !errors.As(err, &rpcErr) || rpcErr.Code() != connect.CodeFailedPrecondition {
		return errors.New("busy build recovery requires the public.v2 RECOVERY_REQUIRED FAILED_PRECONDITION error")
	}
	busy := false
	for _, raw := range rpcErr.Details() {
		value, detailErr := raw.Value()
		if detailErr != nil {
			return fmt.Errorf("decode busy handoff detail: %w", detailErr)
		}
		detail, ok := value.(*pb.DolgoraeErrorDetail)
		if ok && detail.GetDetailVersion() == 2 && detail.GetDolgoraeErrorCode() == "RECOVERY_REQUIRED" &&
			detail.GetRunId() == originalRunID {
			busy = true
		}
	}
	if !busy {
		return errors.New("busy build recovery lacks a typed public.v2 RECOVERY_REQUIRED detail for the original Run")
	}
	if len(observedRunIDs) != 1 || observedRunIDs[0] != originalRunID {
		return fmt.Errorf("busy handoff duplicated or lost original run identity: got %v, want [%s]", observedRunIDs, originalRunID)
	}
	return nil
}

func evaluateSafeIdleHandoff(originalRunID, expectedStartReceiptID, expectedStartDigest string, currentRun *pb.GetRunResponse, retainedStartLookup *pb.LookupOperationResponse, retainedSubmitLookup *pb.LookupOperationResponse, observedLimitation string) error {
	if observedLimitation != "" {
		return fmt.Errorf("observed handoff or TASK-093 limitation cannot pass: %s", observedLimitation)
	}
	if currentRun == nil || currentRun.GetRun() == nil || currentRun.GetRun().GetRunId() != originalRunID {
		return errors.New("safe-idle handoff lost original Run identity")
	}
	if currentRun.GetRun().GetActiveTurn() != nil || currentRun.GetRun().GetLifecycle() != pb.RunLifecycle_RUN_LIFECYCLE_IDLE {
		return fmt.Errorf("safe-idle handoff run did not settle to IDLE: lifecycle=%s active_turn=%v",
			currentRun.GetRun().GetLifecycle().String(), currentRun.GetRun().GetActiveTurn())
	}
	startReceipt := retainedStartLookup.GetAccepted().GetReceipt()
	if startReceipt == nil || startReceipt.GetSubjects().GetRunId() != originalRunID {
		return errors.New("retained StartRun receipt was not readable after safe-idle handoff to current fixed H3")
	}
	if expectedStartReceiptID != "" && startReceipt.GetReceiptId() != expectedStartReceiptID {
		return fmt.Errorf("retained StartRun receipt_id changed across build handoff: got %q, want %q", startReceipt.GetReceiptId(), expectedStartReceiptID)
	}
	if expectedStartDigest != "" && startReceipt.GetAcceptedInputDigest() != expectedStartDigest {
		return fmt.Errorf("retained StartRun accepted_input_digest changed across build handoff: got %q, want %q", startReceipt.GetAcceptedInputDigest(), expectedStartDigest)
	}
	submitReceipt := retainedSubmitLookup.GetAccepted().GetReceipt()
	if submitReceipt == nil || submitReceipt.GetSubjects().GetRunId() != originalRunID || submitReceipt.GetSubjects().GetTurnId() == "" {
		return errors.New("retained SubmitTurn receipt was not readable after safe-idle handoff to current fixed H3")
	}
	return nil
}

func newUnixPublicV2HTTPClient(socket string) (*http.Client, func(), error) {
	info, err := os.Lstat(socket)
	if err != nil {
		return nil, nil, err
	}
	physical, err := filepath.EvalSymlinks(socket)
	if err != nil || physical != socket || info.Mode()&os.ModeSocket == 0 || info.Mode().Perm() != 0o600 {
		return nil, nil, errors.New("refusing non-private or aliased public.v2 unix socket")
	}
	protocols := new(http.Protocols)
	protocols.SetUnencryptedHTTP2(true)
	transport := &http.Transport{
		Protocols:       protocols,
		MaxConnsPerHost: 1,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			current, err := os.Lstat(socket)
			if err != nil || !os.SameFile(info, current) {
				return nil, errors.New("public.v2 socket identity changed during dial")
			}
			return (&net.Dialer{}).DialContext(ctx, "unix", socket)
		},
	}
	client := &http.Client{
		Transport: transport,
		Timeout:   20 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return errors.New("public.v2 redirect refused")
		},
	}
	return client, transport.CloseIdleConnections, nil
}

func newM2CloseRunClient(client *http.Client) dolgoraev2connect.RunServiceClient {
	long := *client
	long.Timeout = 90 * time.Second
	return dolgoraev2connect.NewRunServiceClient(&long, "http://localhost", connect.WithGRPC(), connect.WithReadMaxBytes(8<<20), connect.WithSendMaxBytes(8<<20))
}

func (m *m2Runner) closeM2PublicRun(ctx context.Context, client, closer dolgoraev2connect.RunServiceClient, carrier secondaryCarrierIdentity, run *pb.RunRef, revision uint64) error {
	ctx, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()
	closed, err := closer.CloseRun(ctx, connect.NewRequest(&pb.CloseRunRequest{
		Context: reqCtxV2(carrier.InstallationID), Run: run, Controller: carrier.CarrierRef,
		ExpectedStateRevision: revision, Interrupt: true,
	}))
	if err != nil {
		if connect.CodeOf(err) != connect.CodeUnavailable && connect.CodeOf(err) != connect.CodeDeadlineExceeded {
			return err
		}
		must(json.NewEncoder(m.evidence).Encode(map[string]any{
			"kind": "m2-direct-public-close-ack-unknown", "run_id": run.GetRunId(), "transport_code": connect.CodeOf(err).String(),
		}))
	} else {
		m.record("m2-direct-public-close", closed.Msg)
	}
	for {
		got, readErr := client.GetRun(ctx, connect.NewRequest(&pb.GetRunRequest{
			Context: reqCtxV2(carrier.InstallationID), Run: run,
		}))
		if readErr == nil && got.Msg.GetRun().GetRunId() == run.GetRunId() &&
			got.Msg.GetRun().GetLifecycle() == pb.RunLifecycle_RUN_LIFECYCLE_CLOSED && got.Msg.GetRun().GetActiveTurn() == nil &&
			got.Msg.GetRun().GetWriterAuthority().GetState() == pb.WriterAuthorityState_WRITER_AUTHORITY_STATE_NONE {
			m.record("m2-direct-public-closed-observed", got.Msg)
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("public Close of %s lacks observed CLOSED settlement: %w", run.GetRunId(), ctx.Err())
		case <-time.After(100 * time.Millisecond):
		}
	}
}

func (m *m2Runner) postLoopbackControl(path string, payload any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	url := fmt.Sprintf("http://127.0.0.1:%d%s", m.input.Ports["responses"], path)
	resp, err := http.Post(url, "application/json", bytes.NewReader(raw))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("loopback control %s returned status %d", path, resp.StatusCode)
	}
	return nil
}

func prepareSecondaryProvisioningInput(provisioningFile, providerWorkspaceID, canonicalRoot, mode string) (*pb.ProvisioningInput, error) {
	// Profile binding digests depend on the actual private Profile/CODEX_HOME.
	// Changing only a primary template's WorkspaceRef cannot provision this root.
	return engine.LoadProvisioningFromFile(provisioningFile, providerWorkspaceID, canonicalRoot, mode, "", "")
}

func (m *m2Runner) runSecondaryBuildHandoffCase() {
	sec := m.m2Input.SecondaryHandoff
	if sec.SourceCommit != pinnedTask093Commit || sec.GulRCAdmissionWidened {
		panic("secondary_handoff violated TASK-093 commit or Gul RC admission lock")
	}
	secBinary := m.m2Input.Images["secondary_h3"].Path
	if digestFile(secBinary) != pinnedTask093SHA256 {
		panic("secondary_h3 binary digest mismatch")
	}
	if gateway.FixedH3SHA256 == pinnedTask093SHA256 {
		panic("Gul RC admission must never accept TASK-093 binary")
	}

	carrier, err := createSecondaryControllerCarrier(sec.Home, "m2-secondary-handoff-subject", "gul-native-gate-b")
	must(err)

	secSocket := filepath.Join(sec.Home, "task093-rpc.sock")
	secArgv := []string{secBinary, "serve", "--socket", secSocket}
	cmd := exec.Command(secArgv[0], secArgv[1:]...)
	cmd.Env = append(gulEnvironment(os.Environ()),
		"HOME="+sec.Home,
		"DOLGORAE_HOME="+filepath.Join(sec.Home, ".dolgorae"),
		"CODEX_HOME="+filepath.Join(sec.Home, "codex"),
		"TMPDIR="+filepath.Join(sec.Home, "tmp"),
	)
	cmd.Dir = sec.Workspace
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	must(cmd.Start())
	cmdDone := make(chan error, 1)
	go func() { cmdDone <- cmd.Wait() }()

	pgid, err := syscall.Getpgid(cmd.Process.Pid)
	must(err)
	must(m.postLoopbackControl("/v1/m2-register-secondary-gateway", map[string]any{
		"pid":  cmd.Process.Pid,
		"pgid": pgid,
		"argv": secArgv,
	}))

	deadline := time.Now().Add(30 * time.Second)
	for {
		if _, err := os.Lstat(secSocket); err == nil {
			break
		}
		if time.Now().After(deadline) {
			panic("secondary TASK-093 gateway socket did not appear within 30s")
		}
		time.Sleep(50 * time.Millisecond)
	}

	httpClient, closeIdle, err := newUnixPublicV2HTTPClient(secSocket)
	must(err)
	defer closeIdle()

	ctx := context.Background()
	runtimeClient := dolgoraev2connect.NewRuntimeServiceClient(httpClient, "http://localhost", connect.WithGRPC(), connect.WithReadMaxBytes(8<<20), connect.WithSendMaxBytes(8<<20))
	provClient := dolgoraev2connect.NewProvisioningServiceClient(httpClient, "http://localhost", connect.WithGRPC(), connect.WithReadMaxBytes(8<<20), connect.WithSendMaxBytes(8<<20))
	runClient := dolgoraev2connect.NewRunServiceClient(httpClient, "http://localhost", connect.WithGRPC(), connect.WithReadMaxBytes(8<<20), connect.WithSendMaxBytes(8<<20))
	opClient := dolgoraev2connect.NewOperationServiceClient(httpClient, "http://localhost", connect.WithGRPC(), connect.WithReadMaxBytes(8<<20), connect.WithSendMaxBytes(8<<20))

	caps, err := runtimeClient.GetCapabilities(ctx, connect.NewRequest(&pb.GetCapabilitiesRequest{
		Context:                reqCtxV2(carrier.InstallationID),
		MinimumProtocolVersion: 2,
		MaximumProtocolVersion: 2,
	}))
	must(err)
	must(provider.ValidateCapabilitiesV2(caps.Msg, provider.RequiredT1MethodsV2()...))

	inspected, err := runtimeClient.InspectWorkspace(ctx, connect.NewRequest(&pb.InspectWorkspaceRequest{
		Context:      reqCtxV2(carrier.InstallationID),
		AbsolutePath: sec.Workspace,
	}))
	must(err)
	wsID := inspected.Msg.GetWorkspaceId()
	if wsID == "" {
		panic("secondary TASK-093 InspectWorkspace returned empty workspace_id")
	}

	preparedProv, err := prepareSecondaryProvisioningInput(m.input.ProvisioningFile, wsID, sec.Workspace, "read_only")
	must(err)
	validatedProv, err := provClient.ValidateProvisioning(ctx, connect.NewRequest(&pb.ValidateProvisioningRequest{
		Context: reqCtxV2(carrier.InstallationID),
		Input:   preparedProv,
	}))
	must(err)
	if len(validatedProv.Msg.GetBlockers()) > 0 || validatedProv.Msg.GetCaptured().GetSelection() == nil {
		panic("secondary TASK-093 ValidateProvisioning returned blockers or nil selection")
	}
	captured := validatedProv.Msg.GetCaptured()
	sel := captured.GetSelection()
	cfg := sel.GetConfiguration()
	if cfg.GetRequestedAccess() != pb.CreationMode_CREATION_MODE_READ_ONLY {
		panic("build-handoff requires read-only secondary provisioning before StartRun")
	}

	startKey := "start-m2-task093-handoff"
	startReq := &pb.StartRunRequest{
		Context:              reqCtxV2(carrier.InstallationID),
		IdempotencyKey:       startKey,
		Workspace:            &pb.WorkspaceRef{AbsolutePath: sec.Workspace, ExpectedWorkspaceId: wsID},
		Controller:           carrier.CarrierRef,
		Provisioning:         sel,
		RequestedMode:        cfg.GetRequestedAccess(),
		ExecutionLane:        cfg.GetExecutionLane(),
		Purpose:              cfg.GetPurposeKind(),
		PurposeLabel:         cfg.PurposeLabel,
		RequiredAssurance:    cfg.GetRequiredAssurance(),
		RequiredCapabilities: append([]string(nil), cfg.GetRequiredCapabilities()...),
		Instructions:         captured.GetInstructions(),
	}
	if modelID := cfg.GetModel(); modelID != "" {
		startReq.Model = &modelID
	}
	if effort := cfg.GetEffort(); effort != "" {
		startReq.Effort = &effort
	}

	started, err := runClient.StartRun(ctx, connect.NewRequest(startReq))
	must(err)
	originalRun := started.Msg.GetRun()
	if originalRun == nil || originalRun.GetRunId() == "" || originalRun.GetWorkspaceId() != wsID {
		panic("secondary TASK-093 StartRun did not return a valid RunProjection")
	}
	originalRunID := originalRun.GetRunId()
	runRef := &pb.RunRef{
		RunId:     originalRunID,
		Workspace: &pb.WorkspaceRef{AbsolutePath: sec.Workspace, ExpectedWorkspaceId: wsID},
	}

	startOpRef := provider.StartRunOperationRef(carrier.PrincipalRef, wsID, startKey, 1)
	initialStartLookup, err := opClient.LookupOperation(ctx, connect.NewRequest(&pb.LookupOperationRequest{
		Context:    reqCtxV2(carrier.InstallationID),
		Controller: carrier.CarrierRef,
		Operation:  startOpRef,
	}))
	must(err)
	must(clientv2.ValidateLookup(initialStartLookup.Msg, startOpRef))
	originalStartReceipt := initialStartLookup.Msg.GetAccepted().GetReceipt()
	if originalStartReceipt == nil || originalStartReceipt.GetSubjects().GetRunId() != originalRunID {
		panic("secondary TASK-093 StartRun receipt missing or mismatched before handoff")
	}

	submitKey := "submit-m2-task093-busy"
	submitOpRef := provider.SubmitTurnOperationRef(carrier.PrincipalRef, wsID, originalRunID, submitKey, 1)
	_, err = runClient.SubmitTurn(ctx, connect.NewRequest(&pb.SubmitTurnRequest{
		Context:               reqCtxV2(carrier.InstallationID),
		IdempotencyKey:        submitKey,
		Run:                   runRef,
		Controller:            carrier.CarrierRef,
		ExpectedStateRevision: originalRun.GetStateRevision(),
		WriteIntent:           pb.WriteIntent_WRITE_INTENT_READ,
		Message:               "M2_HANDOFF_BUSY_HOLD",
	}))
	must(err)

	// Prove the run is genuinely BUSY in the old build before stopping TASK-093 gateway.
	busyDeadline := time.Now().Add(15 * time.Second)
	var busyRevision uint64
	for {
		gotBusy, getErr := runClient.GetRun(ctx, connect.NewRequest(&pb.GetRunRequest{
			Context: reqCtxV2(carrier.InstallationID),
			Run:     runRef,
		}))
		if getErr == nil && gotBusy.Msg.GetRun() != nil &&
			(gotBusy.Msg.GetRun().GetActiveTurn() != nil || gotBusy.Msg.GetRun().GetLifecycle() == pb.RunLifecycle_RUN_LIFECYCLE_RUNNING) {
			busyRevision = gotBusy.Msg.GetRun().GetStateRevision()
			m.record("m2-secondary-handoff-verified-busy-before-stop", gotBusy.Msg)
			break
		}
		if time.Now().After(busyDeadline) {
			panic("secondary TASK-093 run did not enter verified busy state before boundary stop")
		}
		time.Sleep(50 * time.Millisecond)
	}

	// Shut down ONLY the identity-bound TASK-093 gateway at the verified busy boundary.
	must(m.postLoopbackControl("/v1/m2-stop-secondary-gateway", map[string]any{"boundary": "busy"}))
	<-cmdDone

	// Start the selected fixed H3 against the secondary home while the old-build Run is busy.
	curSocket := filepath.Join(sec.Home, "task094-handoff-rpc.sock")
	curArgv := []string{m.input.Images["h3"].Path, "serve", "--socket", curSocket}
	curCmd := exec.Command(curArgv[0], curArgv[1:]...)
	curCmd.Env = append(gulEnvironment(os.Environ()),
		"HOME="+sec.Home,
		"DOLGORAE_HOME="+filepath.Join(sec.Home, ".dolgorae"),
		"CODEX_HOME="+filepath.Join(sec.Home, "codex"),
		"TMPDIR="+filepath.Join(sec.Home, "tmp"),
	)
	curCmd.Dir = sec.Workspace
	curCmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	must(curCmd.Start())
	curDone := make(chan error, 1)
	go func() { curDone <- curCmd.Wait() }()
	curPGID, err := syscall.Getpgid(curCmd.Process.Pid)
	must(err)
	must(m.postLoopbackControl("/v1/m2-register-owned-gateway", map[string]any{
		"role":      "current_h3_handoff_gateway",
		"pid":       curCmd.Process.Pid,
		"pgid":      curPGID,
		"argv":      curArgv,
		"image_key": "h3",
	}))
	defer func() {
		_ = m.postLoopbackControl("/v1/m2-stop-owned-gateway", map[string]any{
			"role": "current_h3_handoff_gateway",
			"pid":  curCmd.Process.Pid,
		})
		<-curDone
	}()

	deadline = time.Now().Add(30 * time.Second)
	for {
		if _, err := os.Lstat(curSocket); err == nil {
			break
		}
		if time.Now().After(deadline) {
			panic("current fixed H3 handoff socket did not appear within 30s")
		}
		time.Sleep(50 * time.Millisecond)
	}

	curHTTP, curCloseIdle, err := newUnixPublicV2HTTPClient(curSocket)
	must(err)
	defer curCloseIdle()
	curRunClient := dolgoraev2connect.NewRunServiceClient(curHTTP, "http://localhost", connect.WithGRPC(), connect.WithReadMaxBytes(8<<20), connect.WithSendMaxBytes(8<<20))
	curOpClient := dolgoraev2connect.NewOperationServiceClient(curHTTP, "http://localhost", connect.WithGRPC(), connect.WithReadMaxBytes(8<<20), connect.WithSendMaxBytes(8<<20))

	// Only named recovery performs a cross-build handoff. An ordinary Submit
	// rejects build mismatch even when idle and cannot qualify the busy blocker.
	_, busyErr := curRunClient.RecoverRun(ctx, connect.NewRequest(&pb.RecoverRunRequest{
		Context:               reqCtxV2(carrier.InstallationID),
		Run:                   runRef,
		Controller:            carrier.CarrierRef,
		ExpectedStateRevision: busyRevision,
	}))
	listedBusy, listErr := curRunClient.ListRuns(ctx, connect.NewRequest(&pb.ListRunsRequest{
		Context:   reqCtxV2(carrier.InstallationID),
		Workspace: &pb.WorkspaceRef{AbsolutePath: sec.Workspace, ExpectedWorkspaceId: wsID},
	}))
	must(listErr)
	observedIDs := make([]string, 0, len(listedBusy.Msg.GetItems()))
	for _, item := range listedBusy.Msg.GetItems() {
		observedIDs = append(observedIDs, item.GetRunId())
	}
	if err := evaluateBusyHandoffRefusal(originalRunID, observedIDs, busyErr, sec.GulRCAdmissionWidened); err != nil {
		m.markEvidenceNeeded("case4_busy_handoff_refusal", err.Error())
		return
	}

	// Release busy hold and wait for the run to reach safe idle before verifying handoff and retained receipts.
	must(m.postLoopbackControl("/v1/m2-release-busy-hold", map[string]any{"release": true}))
	var gotIdleRun *pb.GetRunResponse
	var observedLimitation string
	idleDeadline := time.Now().Add(30 * time.Second)
	for {
		gotRun, getErr := curRunClient.GetRun(ctx, connect.NewRequest(&pb.GetRunRequest{
			Context: reqCtxV2(carrier.InstallationID),
			Run:     runRef,
		}))
		if getErr != nil {
			observedLimitation = fmt.Sprintf("GetRun after busy release failed: %v", getErr)
		} else if gotRun.Msg.GetRun() != nil {
			gotIdleRun = gotRun.Msg
			observedLimitation = ""
			if gotIdleRun.GetRun().GetActiveTurn() == nil && gotIdleRun.GetRun().GetLifecycle() == pb.RunLifecycle_RUN_LIFECYCLE_IDLE &&
				gotIdleRun.GetRun().GetWriterAuthority().GetState() == pb.WriterAuthorityState_WRITER_AUTHORITY_STATE_NONE {
				break
			}
		}
		if time.Now().After(idleDeadline) {
			if observedLimitation == "" {
				observedLimitation = "run did not settle to IDLE within 30s after releasing busy hold"
			}
			break
		}
		time.Sleep(100 * time.Millisecond)
	}

	if observedLimitation != "" || gotIdleRun == nil {
		m.markEvidenceNeeded("case4_safe_idle_handoff", observedLimitation)
		return
	}
	m.record("m2-secondary-handoff-safe-idle-before-recovery", gotIdleRun)
	recovered, recoveryErr := curRunClient.RecoverRun(ctx, connect.NewRequest(&pb.RecoverRunRequest{
		Context: reqCtxV2(carrier.InstallationID), Run: runRef, Controller: carrier.CarrierRef,
		ExpectedStateRevision: gotIdleRun.GetRun().GetStateRevision(),
	}))
	if recoveryErr != nil {
		m.markEvidenceNeeded("case4_safe_idle_named_recovery", recoveryErr.Error())
		return
	}
	m.record("m2-secondary-handoff-named-recovery", recovered.Msg)
	afterHandoff, handoffReadErr := curRunClient.GetRun(ctx, connect.NewRequest(&pb.GetRunRequest{
		Context: reqCtxV2(carrier.InstallationID), Run: runRef,
	}))
	if handoffReadErr != nil {
		m.markEvidenceNeeded("case4_safe_idle_after_recovery_read", handoffReadErr.Error())
		return
	}
	gotIdleRun = afterHandoff.Msg

	retainedStartLookup, startLookupErr := curOpClient.LookupOperation(ctx, connect.NewRequest(&pb.LookupOperationRequest{
		Context:    reqCtxV2(carrier.InstallationID),
		Controller: carrier.CarrierRef,
		Operation:  startOpRef,
	}))
	if startLookupErr != nil && observedLimitation == "" {
		observedLimitation = fmt.Sprintf("StartRun LookupOperation after handoff failed: %v", startLookupErr)
	}
	retainedSubmitLookup, submitLookupErr := curOpClient.LookupOperation(ctx, connect.NewRequest(&pb.LookupOperationRequest{
		Context:    reqCtxV2(carrier.InstallationID),
		Controller: carrier.CarrierRef,
		Operation:  submitOpRef,
	}))
	if submitLookupErr != nil && observedLimitation == "" {
		observedLimitation = fmt.Sprintf("SubmitTurn LookupOperation after handoff failed: %v", submitLookupErr)
	}

	var startLookupMsg, submitLookupMsg *pb.LookupOperationResponse
	if retainedStartLookup != nil {
		startLookupMsg = retainedStartLookup.Msg
	}
	if retainedSubmitLookup != nil {
		submitLookupMsg = retainedSubmitLookup.Msg
	}
	if err := evaluateSafeIdleHandoff(
		originalRunID,
		originalStartReceipt.GetReceiptId(),
		originalStartReceipt.GetAcceptedInputDigest(),
		gotIdleRun,
		startLookupMsg,
		submitLookupMsg,
		observedLimitation,
	); err != nil {
		m.markEvidenceNeeded("case4_safe_idle_handoff", err.Error())
		return
	}
	m.record("m2-secondary-handoff-safe-idle-run", gotIdleRun)
	m.record("m2-secondary-handoff-retained-start-lookup", startLookupMsg)
	m.record("m2-secondary-handoff-retained-submit-lookup", submitLookupMsg)

	// Consented close of the secondary handoff run on current fixed H3 before stopping curCmd.
	closeErr := m.closeM2PublicRun(ctx, curRunClient, newM2CloseRunClient(curHTTP), carrier, runRef, gotIdleRun.GetRun().GetStateRevision())
	if closeErr != nil {
		m.markEvidenceNeeded("case4_secondary_handoff_close", closeErr.Error())
	}
}
