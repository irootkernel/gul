package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"strings"
	"testing"

	v2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
	"google.golang.org/protobuf/proto"
)

func TestFunctionalDiagnosticsRequiresReadyBoundedSafeProjection(t *testing.T) {
	valid := &v2.GetSummaryResponse{
		ProviderReady: true, PersistenceReady: true, ProviderChannelReady: true,
		ProviderProtocol: 2, ProviderVersion: "0.1.4", ProviderHealth: "ready",
		GulVersion: "unknown", ToolchainVersion: "go1.27.1", TailscaleVersion: "unknown", DatabaseVersion: 20,
		Compatibility:           v2.DiagnosticHealth_DIAGNOSTIC_HEALTH_READY,
		Reachability:            v2.DiagnosticHealth_DIAGNOSTIC_HEALTH_READY,
		ControllerBindingHealth: v2.DiagnosticHealth_DIAGNOSTIC_HEALTH_NOT_PRESENT,
		CheckpointState:         v2.DiagnosticHealth_DIAGNOSTIC_HEALTH_NOT_PRESENT,
		ProviderCapabilities:    &v2.ProviderCapabilities{PersistentRuns: true, ControllerBinding: true, ArtifactRetrieval: true},
	}
	if err := validateFunctionalDiagnostics(valid, nil); err != nil {
		t.Fatal(err)
	}
	if err := validateFunctionalDiagnostics(nil, nil); err == nil {
		t.Fatal("missing diagnostic projection accepted")
	}
	for _, change := range []func(*v2.GetSummaryResponse){
		func(v *v2.GetSummaryResponse) { v.ProviderReady = false },
		func(v *v2.GetSummaryResponse) { v.ProviderVersion = "other" },
		func(v *v2.GetSummaryResponse) { v.ProviderProtocol = 1 },
		func(v *v2.GetSummaryResponse) { v.Compatibility = v2.DiagnosticHealth_DIAGNOSTIC_HEALTH_UNAVAILABLE },
		func(v *v2.GetSummaryResponse) {
			v.ControllerBindingHealth = v2.DiagnosticHealth_DIAGNOSTIC_HEALTH_STORED
		},
		func(v *v2.GetSummaryResponse) { v.ProviderCapabilities = nil },
		func(v *v2.GetSummaryResponse) { v.GulVersion = strings.Repeat("x", 1024) },
		func(v *v2.GetSummaryResponse) { v.ProtoReflect().SetUnknown([]byte{0xf8, 0x07, 0x01}) },
	} {
		value := proto.Clone(valid).(*v2.GetSummaryResponse)
		change(value)
		if err := validateFunctionalDiagnostics(value, nil); err == nil {
			t.Fatal("invalid diagnostic projection accepted")
		}
	}
	secret := "private-diagnostic-auth-canary"
	digest := sha256.Sum256([]byte(secret))
	for _, canary := range []string{secret, hex.EncodeToString(digest[:]), base64.StdEncoding.EncodeToString([]byte(secret))} {
		value := proto.Clone(valid).(*v2.GetSummaryResponse)
		value.GulVersion = canary
		if err := validateFunctionalDiagnostics(value, []string{secret}); err == nil || strings.Contains(err.Error(), canary) {
			t.Fatal("private diagnostic material accepted or rendered")
		}
	}
}
