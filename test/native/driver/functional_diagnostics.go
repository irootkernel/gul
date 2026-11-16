package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"time"

	"connectrpc.com/connect"
	v2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
	"github.com/rootkernel/gul/api/generated/go/gul/v2/gulv2connect"
	"github.com/rootkernel/gul/internal/delivery/api"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

const diagnosticsCase = "diagnostics"

func validateFunctionalDiagnostics(summary *v2.GetSummaryResponse, forbidden []string) error {
	if summary == nil || !summary.ProviderReady || !summary.PersistenceReady ||
		!summary.ProviderChannelReady || summary.ProviderProtocol != 2 ||
		summary.ProviderVersion != "0.1.4" || summary.ProviderHealth != "ready" ||
		summary.Compatibility != v2.DiagnosticHealth_DIAGNOSTIC_HEALTH_READY ||
		summary.Reachability != v2.DiagnosticHealth_DIAGNOSTIC_HEALTH_READY ||
		summary.DatabaseVersion == 0 || summary.GulVersion == "" || summary.ToolchainVersion == "" ||
		summary.TailscaleVersion == "" || len(summary.SafeErrors) != 0 ||
		summary.ControllerBindingHealth != v2.DiagnosticHealth_DIAGNOSTIC_HEALTH_NOT_PRESENT ||
		summary.CheckpointState != v2.DiagnosticHealth_DIAGNOSTIC_HEALTH_NOT_PRESENT ||
		summary.ProviderCapabilities == nil || !summary.ProviderCapabilities.PersistentRuns ||
		!summary.ProviderCapabilities.ControllerBinding || !summary.ProviderCapabilities.ArtifactRetrieval {
		return errors.New("actual provider diagnostic facts are not ready or complete")
	}
	if proto.Size(summary) > 512 || len(summary.ProtoReflect().GetUnknown()) != 0 {
		return errors.New("diagnostic projection exceeds its closed bound")
	}
	body, err := protojson.Marshal(summary)
	if err != nil || len(body) > 4096 {
		return errors.New("diagnostic projection serialization is invalid")
	}
	for _, value := range forbidden {
		if value == "" {
			continue
		}
		digest := sha256.Sum256([]byte(value))
		for _, canary := range []string{value, hex.EncodeToString(digest[:]), base64.StdEncoding.EncodeToString([]byte(value))} {
			if bytes.Contains(body, []byte(canary)) {
				return errors.New("diagnostic projection contains private material")
			}
		}
	}
	return nil
}

func (r *runner) runFunctionalDiagnostics() {
	must(r.start())
	client := gulv2connect.NewDiagnosticsServiceClient(r.http, r.origin)
	unauthenticated := auth(r, &v2.GetSummaryRequest{}, false)
	unauthenticated.Header().Del("Cookie")
	unauthenticated.Header().Del(api.CSRFHeader)
	_, err := client.GetSummary(context.Background(), unauthenticated)
	if connect.CodeOf(err) != connect.CodeUnauthenticated {
		panic("unauthenticated diagnostic request was not refused")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		response, err := client.GetSummary(ctx, auth(r, &v2.GetSummaryRequest{}, false))
		must(err)
		if response.Msg.ProviderReady {
			forbidden := []string{r.password, r.csrf, r.input.Home, r.input.Data,
				r.input.Workspace, r.input.CodexHome, r.input.AccountEnvironment["HOME"],
				"/private/", "/Users/", "/Volumes/", "controller-carriers"}
			if r.browserCookie != nil {
				forbidden = append(forbidden, r.browserCookie.Value)
			}
			must(validateFunctionalDiagnostics(response.Msg, forbidden))
			if len(r.sessions) != 0 {
				panic("diagnostic case created a Session")
			}
			r.record("authenticated-native-diagnostics", response.Msg)
			return
		}
		switch response.Msg.ProviderHealth {
		case "incompatible", "release_identity_missing", "collision", "restart_exhausted":
			panic("actual provider admission refused diagnostic qualification")
		}
		select {
		case <-ctx.Done():
			panic("actual provider diagnostic readiness exceeded its operation bound")
		case <-ticker.C:
		}
	}
}
