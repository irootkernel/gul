package host

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	gulv1 "github.com/rootkernel/gul/api/generated/go/gul/v1"
	"github.com/rootkernel/gul/api/generated/go/gul/v1/gulv1connect"
	gulv2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
	"github.com/rootkernel/gul/api/generated/go/gul/v2/gulv2connect"
	publicv1 "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v1"
	"github.com/rootkernel/gul/contract/scenario"
	"github.com/rootkernel/gul/internal/app"
	"github.com/rootkernel/gul/internal/delivery/api"
	"github.com/rootkernel/gul/internal/gateway"
	"github.com/rootkernel/gul/internal/storage"
)

type recoveryGateway struct {
	*scenario.Harness
	mu        sync.Mutex
	available bool
	stopped   bool
	startErr  error
	stopErr   error
	stops     int
}

func (g *recoveryGateway) Start(context.Context) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.startErr
}
func (g *recoveryGateway) Stop(context.Context) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.stops++
	if g.stopErr != nil {
		return g.stopErr
	}
	g.stopped = true
	return nil
}
func (g *recoveryGateway) Ready(ctx context.Context) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if !g.available || g.stopped {
		return gateway.ErrUnavailable
	}
	return nil
}
func (g *recoveryGateway) Status() app.ProviderStatus {
	return app.ProviderStatus{ChannelReady: g.Ready(context.Background()) == nil}
}
func (g *recoveryGateway) NegotiatedCapabilities() *publicv1.GetCapabilitiesResponse {
	if g.Ready(context.Background()) != nil {
		return nil
	}
	caps, _ := g.Harness.GetCapabilities(context.Background(), &publicv1.GetCapabilitiesRequest{MinimumProtocolVersion: 1, MaximumProtocolVersion: 1})
	return caps
}
func (g *recoveryGateway) SetCarrierValidator(func(context.Context, string, *publicv1.ControllerCarrierRef, *publicv1.StartRunRequest) error) {
}

func TestRuntimeAndAuthenticatedRoutesRecoverAfterInitialAbsence(t *testing.T) {
	c := config(t)
	if err := os.Mkdir(c.ProviderHome, 0700); err != nil {
		t.Fatal(err)
	}
	c.WorkspaceRoots = []string{filepath.Join(filepath.Dir(c.ProviderHome), "missing-workspace")}
	source := &recoveryGateway{Harness: scenario.NewRealtime()}
	var lifetime *productionLifecycle
	c.Assemble = func(store *storage.Store) (Assembly, error) {
		lifetime = &productionLifecycle{gateway: source, store: store, config: c}
		return Assembly{Provider: lifetime, Lifecycle: lifetime, Features: lifetime.Features, production: lifetime}, nil
	}
	h := started(t, c)
	if lifetime.currentRuntime() != nil || lifetime.Ready(t.Context()) == nil {
		t.Fatal("absent provider opened runtime")
	}
	httpClient := client(t, h)
	authClient := gulv1connect.NewAuthServiceClient(httpClient, h.Origin())
	attachment, err := Attach(t.Context(), c.DataDirectory)
	if err != nil {
		t.Fatal(err)
	}
	password := []byte("recovery fixture password")
	setup := connect.NewRequest(&gulv1.FirstRunSetupRequest{Password: password})
	setup.Header().Set("Origin", h.Origin())
	setup.Header().Set(api.BrowserHeader, "1")
	setup.Header().Set(api.SetupHeader, attachment.SetupCredential)
	if _, err = authClient.FirstRunSetup(t.Context(), setup); err != nil {
		t.Fatal(err)
	}
	login := connect.NewRequest(&gulv1.LoginRequest{Password: password})
	login.Header().Set("Origin", h.Origin())
	login.Header().Set(api.BrowserHeader, "1")
	loggedIn, err := authClient.Login(t.Context(), login)
	if err != nil {
		t.Fatal(err)
	}
	cookie := strings.Split(loggedIn.Header().Get("Set-Cookie"), ";")[0]
	request := func() *connect.Request[gulv1.ListRuntimeProfilesRequest] {
		q := connect.NewRequest(&gulv1.ListRuntimeProfilesRequest{})
		q.Header().Set("Origin", h.Origin())
		q.Header().Set(api.BrowserHeader, "1")
		q.Header().Set("Cookie", cookie)
		q.Header().Set(api.CSRFHeader, loggedIn.Msg.Session.CsrfToken)
		return q
	}
	runtimeClient := gulv1connect.NewRuntimeServiceClient(httpClient, h.Origin())
	if _, err := runtimeClient.ListRuntimeProfiles(t.Context(), request()); connect.CodeOf(err) != connect.CodeUnavailable {
		t.Fatal("initial gate", err)
	}
	source.mu.Lock()
	source.available = true
	source.mu.Unlock()
	deadline := time.Now().Add(3 * time.Second)
	for lifetime.Ready(t.Context()) != nil && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if lifetime.Ready(t.Context()) != nil {
		t.Fatal("runtime stranded after accepted handshake")
	}
	if _, err := runtimeClient.ListRuntimeProfiles(t.Context(), request()); err != nil {
		t.Fatal("recovered route", err)
	}
	if roots := lifetime.currentRuntime().Workspaces.ListRegistrableRoots(); len(roots) != 0 {
		t.Fatal("missing root available", roots)
	}
	account, err := h.store.Auth().PasswordAccount(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	lifetime.reads.Hub.Publish(account.SubjectID, "fixture-session", "state")
	watchCtx, cancelWatch := context.WithTimeout(t.Context(), time.Second)
	defer cancelWatch()
	watch := connect.NewRequest(&gulv2.WatchRequest{StreamId: "recovered-tab"})
	watch.Header().Set("Origin", h.Origin())
	watch.Header().Set(api.BrowserHeader, "1")
	watch.Header().Set("Cookie", cookie)
	watch.Header().Set(api.CSRFHeader, loggedIn.Msg.Session.CsrfToken)
	stream, err := gulv2connect.NewEventsServiceClient(httpClient, h.Origin()).Watch(watchCtx, watch)
	if err != nil {
		t.Fatal(err)
	}
	if !stream.Receive() || stream.Msg().SessionId != "fixture-session" {
		t.Fatal("recovered routes lost the running engine hub", stream.Err())
	}
	_ = stream.Close()
	if err := h.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	source.mu.Lock()
	stopped := source.stopped
	source.mu.Unlock()
	if !stopped || lifetime.currentRuntime() != nil {
		t.Fatal("recovered lifetime leaked")
	}
}

func TestFailedCoreStartRetainsProductionOwnershipUntilSettlementRecovers(t *testing.T) {
	c := config(t)
	startErr := errors.New("fixture gateway start failed")
	stopErr := errors.New("fixture owned child not settled")
	source := &recoveryGateway{Harness: scenario.NewRealtime(), startErr: startErr, stopErr: stopErr}
	var lifetime *productionLifecycle
	c.Assemble = func(store *storage.Store) (Assembly, error) {
		lifetime = &productionLifecycle{gateway: source, store: store, config: c, startGateway: true}
		return Assembly{Provider: lifetime, Lifecycle: lifetime, Features: lifetime.Features, production: lifetime}, nil
	}
	h := New(c)
	if err := h.Start(t.Context()); !errors.Is(err, startErr) || !errors.Is(err, stopErr) {
		t.Fatal("failed start/settlement lost", err)
	}
	if source.stops != 1 || h.production != lifetime || h.lock == nil || h.store == nil || h.store.Ready(t.Context()) != nil {
		t.Fatal("failed Core.Start discarded live ownership")
	}
	if err := New(c).Start(t.Context()); !errors.Is(err, ErrAlreadyRunning) {
		t.Fatal("successor acquired uncertain ownership", err)
	}
	if err := h.Stop(t.Context()); !errors.Is(err, stopErr) {
		t.Fatal("failed settlement accepted", err)
	}
	if source.stops != 2 || h.lock == nil || h.store == nil {
		t.Fatal("retry released uncertain ownership")
	}
	source.mu.Lock()
	source.stopErr = nil
	source.mu.Unlock()
	if err := h.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	if source.stops != 3 || !source.stopped || h.production != nil || h.store != nil || h.lock != nil {
		t.Fatal("successful settlement did not release ownership")
	}
	source.mu.Lock()
	source.startErr = nil
	source.mu.Unlock()
	started(t, c)
}
