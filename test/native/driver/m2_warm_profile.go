package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2/dolgoraev2connect"
	"github.com/rootkernel/gul/internal/gateway"
)

const (
	m2WarmProfileReceiptSchema      = "gul.native-m2-warm-profile-receipt/v1"
	m2WarmProfileSourceClass        = "direct_public_rpc_probe_not_gul_inprocess"
	m2WarmProfileMethod             = "RuntimeService.GetProfile"
	m2WarmProfileDefaultName        = "gul-native-gate-b"
	m2WarmProfileDefaultWarmups     = 20
	m2WarmProfileDefaultSampleCount = 200
	m2WarmProfileDefaultSpread      = 400 * time.Second
	m2WarmProfileDefaultCallTimeout = 5 * time.Second
	m2WarmProfileDefaultBudgetMS    = 50.0
)

type m2GatewayProcessIdentity struct {
	PID          int   `json:"pid"`
	Seconds      int64 `json:"seconds"`
	Microseconds int32 `json:"microseconds"`
}

type m2GatewayOwner struct {
	Version int                      `json:"version"`
	Host    m2GatewayProcessIdentity `json:"host"`
	Child   m2GatewayProcessIdentity `json:"child"`
	SHA256  string                   `json:"executable_sha256"`
}

type m2D4TelemetrySpecForProfile struct {
	Schema               string   `json:"schema"`
	ApprovalSHA256       string   `json:"approval_sha256"`
	H3SHA256             string   `json:"h3_sha256"`
	WarmupEndMonotonicNS int64    `json:"warmup_end_monotonic_ns"`
	ActiveRunIDs         []string `json:"active_run_ids"`
	ClosedSessionPrefix  string   `json:"closed_session_prefix"`
}

type m2WarmProfileReceipt struct {
	Schema               string    `json:"schema"`
	ApprovalSHA256       string    `json:"approval_sha256"`
	H3SHA256             string    `json:"h3_sha256"`
	SourceClass          string    `json:"source_class"`
	GulInProcess         bool      `json:"gul_inprocess"`
	Method               string    `json:"method"`
	ProfileName          string    `json:"profile_name"`
	SocketPath           string    `json:"socket_path"`
	GatewayHostPID       int       `json:"gateway_host_pid"`
	GatewayChildPID      int       `json:"gateway_child_pid"`
	WarmupEndMonotonicNS int64     `json:"warmup_end_monotonic_ns"`
	ProbeStartNS         int64     `json:"probe_start_monotonic_ns"`
	ProbeEndNS           int64     `json:"probe_end_monotonic_ns"`
	WarmupCallCount      int       `json:"warmup_call_count"`
	WarmupErrorCount     int       `json:"warmup_error_count"`
	SampleCount          int       `json:"sample_count"`
	ErrorCount           int       `json:"error_count"`
	P95MS                float64   `json:"p95_ms"`
	MaxMS                float64   `json:"max_ms"`
	BudgetMS             float64   `json:"budget_ms"`
	SamplesMS            []float64 `json:"samples_ms"`
}

func resolveOwnedPrimaryGatewaySocket(
	home, expectedH3SHA256 string,
	identityFn func(int) (m2GatewayProcessIdentity, error),
) (string, m2GatewayOwner, error) {
	if home == "" || len(expectedH3SHA256) != 64 {
		return "", m2GatewayOwner{}, errors.New("home and 64-hex expectedH3SHA256 are required")
	}
	if identityFn == nil {
		identityFn = m2KernelProcessIdentity
	}
	runtimeRoot := filepath.Join(home, "Library/Caches/Gul/runtime")
	entries, err := os.ReadDir(runtimeRoot)
	if err != nil {
		return "", m2GatewayOwner{}, fmt.Errorf("read Gul runtime directory %s: %w", runtimeRoot, err)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() && strings.HasPrefix(entry.Name(), "g-") {
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)

	var (
		matchedSocket string
		matchedOwner  m2GatewayOwner
		matchedCount  int
	)
	for _, name := range names {
		parent := filepath.Join(runtimeRoot, name)
		ownerPath := filepath.Join(parent, "owner.json")
		var owner m2GatewayOwner
		if err := readM2PrivateJSON(ownerPath, &owner); err != nil {
			continue
		}
		if owner.Version != 1 || owner.Host.PID <= 1 || owner.Child.PID <= 1 ||
			owner.Host.Seconds <= 0 || owner.Child.Seconds <= 0 || owner.SHA256 != expectedH3SHA256 {
			continue
		}
		hostIdent, hostErr := identityFn(owner.Host.PID)
		if hostErr != nil || hostIdent != owner.Host {
			continue
		}
		childIdent, childErr := identityFn(owner.Child.PID)
		if childErr != nil || childIdent != owner.Child {
			continue
		}
		sockPath := filepath.Join(parent, "rpc.sock")
		info, statErr := os.Lstat(sockPath)
		if statErr != nil || info.Mode()&os.ModeSocket == 0 || info.Mode().Perm() != 0o600 {
			continue
		}
		matchedSocket = sockPath
		matchedOwner = owner
		matchedCount++
	}
	if matchedCount != 1 {
		return "", m2GatewayOwner{}, fmt.Errorf("expected exactly 1 live owned primary g-*/rpc.sock under %s, found %d", runtimeRoot, matchedCount)
	}
	return matchedSocket, matchedOwner, nil
}

func waitForM2D4WarmupEnd(
	ctx context.Context,
	home, expectedApproval, expectedH3 string,
	nowFn func() int64,
) (m2D4TelemetrySpecForProfile, error) {
	if nowFn == nil {
		nowFn = gateway.NativeM2D4NowNS
	}
	specPath := filepath.Join(home, "m2-d4-profile-measurement-spec.json")
	var spec m2D4TelemetrySpecForProfile
	for {
		if err := ctx.Err(); err != nil {
			return m2D4TelemetrySpecForProfile{}, err
		}
		if err := readM2PrivateJSON(specPath, &spec); err == nil {
			if spec.Schema != "gul.native-m2-d4-telemetry-spec/v1" {
				return m2D4TelemetrySpecForProfile{}, fmt.Errorf("unexpected telemetry spec schema %q", spec.Schema)
			}
			if spec.ApprovalSHA256 != expectedApproval || spec.H3SHA256 != expectedH3 {
				return m2D4TelemetrySpecForProfile{}, errors.New("telemetry spec approval_sha256 or h3_sha256 mismatch")
			}
			if spec.WarmupEndMonotonicNS > 0 {
				break
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return m2D4TelemetrySpecForProfile{}, err
		}
		select {
		case <-ctx.Done():
			return m2D4TelemetrySpecForProfile{}, ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}

	for {
		nowNS := nowFn()
		if nowNS <= 0 {
			return m2D4TelemetrySpecForProfile{}, errors.New("monotonic clock unavailable (NativeM2D4NowNS <= 0)")
		}
		if nowNS >= spec.WarmupEndMonotonicNS {
			return spec, nil
		}
		remaining := time.Duration(spec.WarmupEndMonotonicNS - nowNS)
		if remaining > 100*time.Millisecond {
			remaining = 100 * time.Millisecond
		}
		select {
		case <-ctx.Done():
			return m2D4TelemetrySpecForProfile{}, ctx.Err()
		case <-time.After(remaining):
		}
	}
}

func writeM2PrivateReceiptAtomic(path string, value any) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".m2-warm-profile-*")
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
	return os.Rename(tmpName, path)
}

func maxDurationMS(samples []float64) float64 {
	var maxVal float64
	for _, s := range samples {
		if s > maxVal {
			maxVal = s
		}
	}
	return maxVal
}

func invokeDirectGetProfileOnce(
	ctx context.Context,
	client dolgoraev2connect.RuntimeServiceClient,
	stableUUID string,
	pinnedServerInstanceID *string,
	nowFn func() int64,
) (float64, error) {
	callCtx, cancel := context.WithTimeout(ctx, m2WarmProfileDefaultCallTimeout)
	defer cancel()
	req := &pb.GetProfileRequest{
		Context:     reqCtxV2(stableUUID),
		ProfileName: m2WarmProfileDefaultName,
	}
	startNS := nowFn()
	resp, err := client.GetProfile(callCtx, connect.NewRequest(req))
	endNS := nowFn()
	if err != nil {
		return 0, err
	}
	if resp == nil || resp.Msg == nil {
		return 0, errors.New("empty GetProfile response")
	}
	serverID := resp.Msg.GetContext().GetServerInstanceId()
	if resp.Msg.GetContext().GetProtocolVersion() != 2 || serverID == "" {
		return 0, errors.New("invalid GetProfile ResponseContext")
	}
	if *pinnedServerInstanceID == "" {
		*pinnedServerInstanceID = serverID
	} else if serverID != *pinnedServerInstanceID {
		return 0, fmt.Errorf("GetProfile server_instance_id changed from %q to %q", *pinnedServerInstanceID, serverID)
	}
	if resp.Msg.GetProfile().GetName() != m2WarmProfileDefaultName {
		return 0, fmt.Errorf("GetProfile returned profile %q, want %q", resp.Msg.GetProfile().GetName(), m2WarmProfileDefaultName)
	}
	if endNS < startNS || startNS <= 0 {
		return 0, errors.New("invalid monotonic timestamps around GetProfile")
	}
	return float64(endNS-startNS) / 1e6, nil
}

// runM2WarmProfileProbe waits for the browser-published measurement-start spec,
// resolves the live owned primary g-*/rpc.sock under HOME via newUnixPublicV2HTTPClient,
// performs 20 untimed warmup calls and 200 timed RuntimeService.GetProfile("gul-native-gate-b")
// calls spread over 400s, and writes 0600 HOME/m2-warm-profile-receipt.json.
func runM2WarmProfileProbe(ctx context.Context, home, approvalSHA256, h3SHA256 string) (*m2WarmProfileReceipt, error) {
	return runM2WarmProfileProbeWithDeps(
		ctx,
		home,
		approvalSHA256,
		h3SHA256,
		m2WarmProfileDefaultSpread,
		gateway.NativeM2D4NowNS,
		m2KernelProcessIdentity,
	)
}

func runM2WarmProfileProbeWithDeps(
	ctx context.Context,
	home, approvalSHA256, h3SHA256 string,
	spreadDuration time.Duration,
	nowFn func() int64,
	identityFn func(int) (m2GatewayProcessIdentity, error),
) (*m2WarmProfileReceipt, error) {
	if nowFn == nil {
		nowFn = gateway.NativeM2D4NowNS
	}
	if identityFn == nil {
		identityFn = m2KernelProcessIdentity
	}

	spec, err := waitForM2D4WarmupEnd(ctx, home, approvalSHA256, h3SHA256, nowFn)
	if err != nil {
		return nil, err
	}

	socketPath, owner, err := resolveOwnedPrimaryGatewaySocket(home, h3SHA256, identityFn)
	if err != nil {
		return nil, err
	}
	httpClient, closeIdle, err := newUnixPublicV2HTTPClient(socketPath)
	if err != nil {
		return nil, err
	}
	defer closeIdle()

	runtimeClient := dolgoraev2connect.NewRuntimeServiceClient(
		httpClient,
		"http://localhost",
		connect.WithGRPC(),
		connect.WithReadMaxBytes(8<<20),
		connect.WithSendMaxBytes(8<<20),
	)

	stableUUID := uuid.NewString()
	var pinnedServerInstanceID string
	warmupErrors := 0
	for i := 0; i < m2WarmProfileDefaultWarmups; i++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if _, callErr := invokeDirectGetProfileOnce(ctx, runtimeClient, stableUUID, &pinnedServerInstanceID, nowFn); callErr != nil {
			warmupErrors++
		}
	}

	var stepInterval time.Duration
	if spreadDuration > 0 {
		stepInterval = spreadDuration / time.Duration(m2WarmProfileDefaultSampleCount)
	}

	probeStartNS := nowFn()
	samplesMS := make([]float64, 0, m2WarmProfileDefaultSampleCount)
	errorCount := 0
	for i := 0; i < m2WarmProfileDefaultSampleCount; i++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		iterStart := time.Now()
		durMS, callErr := invokeDirectGetProfileOnce(ctx, runtimeClient, stableUUID, &pinnedServerInstanceID, nowFn)
		if callErr != nil {
			errorCount++
		} else {
			samplesMS = append(samplesMS, durMS)
		}
		if i+1 < m2WarmProfileDefaultSampleCount && stepInterval > 0 {
			sleepDur := stepInterval - time.Since(iterStart)
			if sleepDur > 0 {
				select {
				case <-ctx.Done():
					return nil, ctx.Err()
				case <-time.After(sleepDur):
				}
			}
		}
	}
	probeEndNS := nowFn()

	receipt := &m2WarmProfileReceipt{
		Schema:               m2WarmProfileReceiptSchema,
		ApprovalSHA256:       approvalSHA256,
		H3SHA256:             h3SHA256,
		SourceClass:          m2WarmProfileSourceClass,
		GulInProcess:         false,
		Method:               m2WarmProfileMethod,
		ProfileName:          m2WarmProfileDefaultName,
		SocketPath:           socketPath,
		GatewayHostPID:       owner.Host.PID,
		GatewayChildPID:      owner.Child.PID,
		WarmupEndMonotonicNS: spec.WarmupEndMonotonicNS,
		ProbeStartNS:         probeStartNS,
		ProbeEndNS:           probeEndNS,
		WarmupCallCount:      m2WarmProfileDefaultWarmups,
		WarmupErrorCount:     warmupErrors,
		SampleCount:          len(samplesMS),
		ErrorCount:           errorCount,
		P95MS:                p95DurationMS(samplesMS),
		MaxMS:                maxDurationMS(samplesMS),
		BudgetMS:             m2WarmProfileDefaultBudgetMS,
		SamplesMS:            samplesMS,
	}

	receiptPath := filepath.Join(home, "m2-warm-profile-receipt.json")
	if err := writeM2PrivateReceiptAtomic(receiptPath, receipt); err != nil {
		return nil, err
	}
	if err := validateM2WarmProfileReceiptValue(*receipt, approvalSHA256, h3SHA256, m2WarmProfileDefaultBudgetMS); err != nil {
		return receipt, err
	}
	return receipt, nil
}

func validateM2WarmProfileReceiptValue(receipt m2WarmProfileReceipt, expectedApproval, expectedH3 string, budgetMS float64) error {
	if budgetMS <= 0 {
		budgetMS = m2WarmProfileDefaultBudgetMS
	}
	if receipt.Schema != m2WarmProfileReceiptSchema {
		return fmt.Errorf("unexpected warm profile receipt schema %q", receipt.Schema)
	}
	if receipt.ApprovalSHA256 != expectedApproval || receipt.H3SHA256 != expectedH3 {
		return errors.New("warm profile receipt approval_sha256 or h3_sha256 mismatch")
	}
	if receipt.SourceClass != m2WarmProfileSourceClass || receipt.GulInProcess {
		return fmt.Errorf("warm profile receipt must declare source_class=%q and gul_inprocess=false", m2WarmProfileSourceClass)
	}
	if receipt.Method != m2WarmProfileMethod || receipt.ProfileName != m2WarmProfileDefaultName {
		return fmt.Errorf("warm profile receipt unexpected method=%q or profile_name=%q", receipt.Method, receipt.ProfileName)
	}
	if receipt.GatewayHostPID <= 1 || receipt.GatewayChildPID <= 1 || receipt.SocketPath == "" {
		return errors.New("warm profile receipt missing verified gateway host/child PID or socket path")
	}
	if receipt.WarmupEndMonotonicNS <= 0 || receipt.ProbeStartNS < receipt.WarmupEndMonotonicNS || receipt.ProbeEndNS < receipt.ProbeStartNS {
		return errors.New("warm profile probe ran before warmup_end_monotonic_ns or with non-monotonic timestamps")
	}
	if receipt.WarmupCallCount != m2WarmProfileDefaultWarmups || receipt.WarmupErrorCount != 0 {
		return fmt.Errorf("warm profile probe warmup failed: calls=%d errors=%d", receipt.WarmupCallCount, receipt.WarmupErrorCount)
	}
	if receipt.ErrorCount != 0 || receipt.SampleCount < m2WarmProfileDefaultSampleCount || len(receipt.SamplesMS) != receipt.SampleCount {
		return fmt.Errorf("warm profile probe sample/error invariant violated: samples=%d errors=%d", receipt.SampleCount, receipt.ErrorCount)
	}
	if receipt.P95MS <= 0 || receipt.P95MS > budgetMS {
		return fmt.Errorf("warm GetProfile p95 %.3fms exceeds %.1fms budget", receipt.P95MS, budgetMS)
	}
	return nil
}

func validateM2WarmProfileReceipt(path, expectedApproval, expectedH3 string, budgetMS float64) (*m2WarmProfileReceipt, error) {
	var receipt m2WarmProfileReceipt
	if err := readM2PrivateJSON(path, &receipt); err != nil {
		return nil, err
	}
	if err := validateM2WarmProfileReceiptValue(receipt, expectedApproval, expectedH3, budgetMS); err != nil {
		return &receipt, err
	}
	return &receipt, nil
}
