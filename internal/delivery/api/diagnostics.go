package api

import (
	"context"
	"regexp"
	"runtime"
	"runtime/debug"

	"connectrpc.com/connect"
	pb "github.com/rootkernel/gul/api/generated/go/gul/v2"
	"github.com/rootkernel/gul/internal/app"
	"github.com/rootkernel/gul/internal/storage"
)

// DiagnosticHostFacts are held host facts, read without native inspection or
// provider RPCs. The handler closes every value before exposing it.
type DiagnosticHostFacts struct {
	TailscaleVersion   string
	Certificate, Serve pb.DiagnosticHealth
	ServeReason        string
}

// Diagnostics exposes a bounded projection, never raw logs or identities.
type DiagnosticsHandler struct {
	Core      *app.Core
	Principal PrincipalResolver
	Store     *storage.Store
	HostFacts func() DiagnosticHostFacts
}

// package-app.sh stamps this from the same VERSION as the bundle and manifest.
// Unstamped source builds retain their Go module version or unknown.
var packagedVersion string

var diagnosticVersionPattern = regexp.MustCompile(`^(go|v)?[0-9]{1,5}\.[0-9]{1,5}(\.[0-9]{1,5})?$`)

func diagnosticVersion(value string) string {
	if len(value) <= 24 && diagnosticVersionPattern.MatchString(value) {
		return value
	}
	return "unknown"
}
func diagnosticHealth(value pb.DiagnosticHealth) pb.DiagnosticHealth {
	switch value {
	case pb.DiagnosticHealth_DIAGNOSTIC_HEALTH_READY,
		pb.DiagnosticHealth_DIAGNOSTIC_HEALTH_UNAVAILABLE,
		pb.DiagnosticHealth_DIAGNOSTIC_HEALTH_BLOCKED,
		pb.DiagnosticHealth_DIAGNOSTIC_HEALTH_INCOMPATIBLE,
		pb.DiagnosticHealth_DIAGNOSTIC_HEALTH_STORED,
		pb.DiagnosticHealth_DIAGNOSTIC_HEALTH_NOT_PRESENT:
		return value
	default:
		return pb.DiagnosticHealth_DIAGNOSTIC_HEALTH_UNAVAILABLE
	}
}

func diagnosticServeReason(value string) string {
	switch value {
	case "disabled_clean", "not_tested", "verified", "stale_serve_when_disabled",
		"foreground_serve_unsupported", "wrong_upstream", "funnel_enabled",
		"serve_missing", "node_mismatch", "tailscale_unavailable",
		"serve_unsafe", "proof_expired":
		return value
	default:
		return ""
	}
}
func (h *DiagnosticsHandler) GetSummary(ctx context.Context, _ *connect.Request[pb.GetSummaryRequest]) (*connect.Response[pb.GetSummaryResponse], error) {
	subject, err := localAccess(ctx, h.Core, h.Principal)
	if err != nil {
		return nil, err
	}
	status := h.Core.ProviderStatus()
	health := "unavailable"
	switch status.Health {
	case "ready", "unavailable", "incompatible", "release_identity_missing",
		"collision", "restart_exhausted", "restarting", "cooldown", "stopped":
		health = status.Health
	}
	ready := health == "ready" && status.ChannelReady && (status.Protocol == 1 || status.Protocol == 2)
	unavailable := pb.DiagnosticHealth_DIAGNOSTIC_HEALTH_UNAVAILABLE
	out := &pb.GetSummaryResponse{
		ProviderReady: ready, PersistenceReady: true, ProviderHealth: health,
		ProviderVersion: diagnosticVersion(status.Version), ProviderChannelReady: ready,
		ProviderSocketCleanupUnsafe: status.SocketCleanupUnsafe,
		GulVersion:                  "unknown", ToolchainVersion: diagnosticVersion(runtime.Version()),
		TailscaleVersion: "unknown", Compatibility: unavailable, Reachability: unavailable,
		CheckpointState: unavailable, ControllerBindingHealth: unavailable,
		CertificateHealth: unavailable, ServeHealth: unavailable,
		ProviderCapabilities: &pb.ProviderCapabilities{
			PersistentRuns: status.PersistentRuns, EventReplay: status.EventReplay,
			ControllerBinding: status.ControllerBinding, ArtifactRetrieval: status.Artifacts,
			ReaderWriterAccess: status.ReaderWriter, DedicatedWriterSupport: status.DedicatedWriter,
			DurableWriterAuthority: status.DurableWriter, FirstWriteViaSubmitTurn: status.FirstWriteViaSubmit,
		},
	}
	if packagedVersion != "" {
		out.GulVersion = diagnosticVersion(packagedVersion)
	} else if info, ok := debug.ReadBuildInfo(); ok {
		out.GulVersion = diagnosticVersion(info.Main.Version)
	}
	if status.Protocol == 1 || status.Protocol == 2 {
		out.ProviderProtocol = status.Protocol
	}
	if status.RestartsRemaining <= 5 {
		out.ProviderRestartsRemaining = status.RestartsRemaining
	}
	if ready {
		out.Compatibility, out.Reachability = pb.DiagnosticHealth_DIAGNOSTIC_HEALTH_READY, pb.DiagnosticHealth_DIAGNOSTIC_HEALTH_READY
	} else {
		out.SafeErrors = append(out.SafeErrors, "PROVIDER_UNAVAILABLE")
	}
	if health == "incompatible" || health == "release_identity_missing" {
		out.Compatibility = pb.DiagnosticHealth_DIAGNOSTIC_HEALTH_INCOMPATIBLE
		out.SafeErrors = append(out.SafeErrors, "PROVIDER_INCOMPATIBLE")
	}
	if status.SocketCleanupUnsafe {
		out.SafeErrors = append(out.SafeErrors, "SOCKET_CLEANUP_BLOCKED")
	}
	if h.Store != nil {
		state, err := h.Store.DiagnosticState(ctx, subject)
		if err != nil {
			return nil, accessError(connect.CodeUnavailable, "diagnostic storage unavailable")
		}
		out.DatabaseVersion = state.Version
		out.CheckpointState = pb.DiagnosticHealth_DIAGNOSTIC_HEALTH_NOT_PRESENT
		if state.HasCheckpoint {
			out.CheckpointState = pb.DiagnosticHealth_DIAGNOSTIC_HEALTH_STORED
		}
		out.ControllerBindingHealth = pb.DiagnosticHealth_DIAGNOSTIC_HEALTH_NOT_PRESENT
		if state.HasBinding {
			out.ControllerBindingHealth = pb.DiagnosticHealth_DIAGNOSTIC_HEALTH_STORED
		}
		if state.UnhealthyBinding {
			out.ControllerBindingHealth = pb.DiagnosticHealth_DIAGNOSTIC_HEALTH_BLOCKED
			out.SafeErrors = append(out.SafeErrors, "CONTROLLER_BINDING_UNVERIFIED")
		}
	}
	if h.HostFacts != nil {
		facts := h.HostFacts()
		out.TailscaleVersion = diagnosticVersion(facts.TailscaleVersion)
		out.CertificateHealth, out.ServeHealth = diagnosticHealth(facts.Certificate), diagnosticHealth(facts.Serve)
		out.ServeReason = diagnosticServeReason(facts.ServeReason)
	}
	return connect.NewResponse(out), nil
}
