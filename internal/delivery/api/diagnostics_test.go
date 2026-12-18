package api

import (
	"context"
	"strings"
	"testing"

	"connectrpc.com/connect"
	pb "github.com/rootkernel/gul/api/generated/go/gul/v2"
	"github.com/rootkernel/gul/internal/app"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

type diagnosticProvider struct {
	status app.ProviderStatus
	probes int
}

func (p *diagnosticProvider) Ready(context.Context) error {
	p.probes++
	return app.ErrProviderUnavailable
}
func (p *diagnosticProvider) Status() app.ProviderStatus { return p.status }

type diagnosticPersistence struct{}

func (diagnosticPersistence) Ready(context.Context) error { return nil }

type diagnosticAuthorization struct{}

func (diagnosticAuthorization) Authorize(context.Context, app.Principal) error { return nil }

func TestDiagnosticsUsesHeldFactsAndClosesUntrustedStrings(t *testing.T) {
	canary := "/private/secret/controller-capability prompt answer push-auth="
	provider := &diagnosticProvider{status: app.ProviderStatus{
		Health: strings.Repeat(canary, 4096), Version: "1.2.3" + canary,
		Protocol: ^uint32(0), RestartsRemaining: ^uint32(0), ChannelReady: true,
		PersistentRuns: true, ControllerBinding: true, SocketCleanupUnsafe: true,
	}}
	core := app.NewCore(app.Dependencies{Provider: provider, Persistence: diagnosticPersistence{}, Authorization: diagnosticAuthorization{}})
	if err := core.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = core.Stop(context.Background()) })
	h := &DiagnosticsHandler{Core: core, Principal: func(context.Context) (app.Principal, error) {
		return app.Principal{Subject: "private-subject"}, nil
	}, HostFacts: func() DiagnosticHostFacts {
		return DiagnosticHostFacts{TailscaleVersion: strings.Repeat(canary, 1024), Certificate: pb.DiagnosticHealth(9999), Serve: pb.DiagnosticHealth(-1)}
	}}
	response, err := h.GetSummary(t.Context(), connect.NewRequest(&pb.GetSummaryRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	v := response.Msg
	data, err := protojson.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	if provider.probes != 0 || v.ProviderReady || v.ProviderChannelReady || v.ProviderProtocol != 0 ||
		v.ProviderRestartsRemaining != 0 || v.ProviderVersion != "unknown" || v.TailscaleVersion != "unknown" ||
		v.ProviderHealth != "unavailable" || v.CertificateHealth != pb.DiagnosticHealth_DIAGNOSTIC_HEALTH_UNAVAILABLE ||
		v.ServeHealth != pb.DiagnosticHealth_DIAGNOSTIC_HEALTH_UNAVAILABLE {
		t.Fatalf("unsafe diagnostic projection: %s probes=%d", data, provider.probes)
	}
	for _, secret := range []string{canary, "private-subject", "controller-capability", "push-auth"} {
		if strings.Contains(string(data), secret) {
			t.Fatal("diagnostic leaked a canary")
		}
	}
	if proto.Size(v) > 512 || len(v.SafeErrors) != 2 {
		t.Fatalf("unbounded diagnostics: %d", proto.Size(v))
	}

	provider.status = app.ProviderStatus{Health: "ready", Version: "0.1.4", Protocol: 2, ChannelReady: true, RestartsRemaining: 5}
	response, err = h.GetSummary(t.Context(), connect.NewRequest(&pb.GetSummaryRequest{}))
	if err != nil || !response.Msg.ProviderReady || response.Msg.ProviderVersion != "0.1.4" ||
		response.Msg.Compatibility != pb.DiagnosticHealth_DIAGNOSTIC_HEALTH_READY || provider.probes != 0 {
		t.Fatalf("cached qualified status: %v %v probes=%d", response, err, provider.probes)
	}

	prevHostFacts := h.HostFacts
	h.HostFacts = func() DiagnosticHostFacts {
		return DiagnosticHostFacts{Certificate: pb.DiagnosticHealth_DIAGNOSTIC_HEALTH_READY, Serve: pb.DiagnosticHealth_DIAGNOSTIC_HEALTH_NOT_PRESENT, ServeReason: "not_tested"}
	}
	notTestedResp, err := h.GetSummary(t.Context(), connect.NewRequest(&pb.GetSummaryRequest{}))
	if err != nil || notTestedResp.Msg.ServeReason != "not_tested" {
		t.Fatalf("not_tested serve reason dropped: %v err=%v", notTestedResp.Msg.GetServeReason(), err)
	}
	h.HostFacts = prevHostFacts

	fixture := newAuthFixture(t, true)
	h.Store = fixture.store
	if err := fixture.store.Close(); err != nil {
		t.Fatal(err)
	}
	response, err = h.GetSummary(t.Context(), connect.NewRequest(&pb.GetSummaryRequest{}))
	if response != nil || connect.CodeOf(err) != connect.CodeUnavailable ||
		err.Error() != "unavailable: diagnostic storage unavailable" || provider.probes != 0 {
		t.Fatal("diagnostic storage failure exposed details or probed provider", response, err)
	}
}

func TestDiagnosticVersionRejectsSuffixesInsteadOfTruncating(t *testing.T) {
	for _, value := range []string{"", "(devel)", "v0.1.4/path", "go1.27.1 prompt", strings.Repeat("1", 4096), "1.2.3\nsecret", "1.2.3-secret"} {
		if diagnosticVersion(value) != "unknown" {
			t.Fatalf("accepted unsafe version")
		}
	}
	for _, value := range []string{"0.1.4", "v0.1.4", "go1.27.1", "1.102.4"} {
		if diagnosticVersion(value) != value {
			t.Fatalf("rejected numeric version %q", value)
		}
	}
}
