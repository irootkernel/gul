package api

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"connectrpc.com/connect"
	pb "github.com/rootkernel/gul/api/generated/go/gul/v2"
	"github.com/rootkernel/gul/internal/app"
	"github.com/rootkernel/gul/internal/config"
	"github.com/rootkernel/gul/internal/dolgoraev2"
	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/settings"
)

func TestDisabledProviderGuardsBypassedSessionRPCs(t *testing.T) {
	manager := dolgoraev2.NewManager(dolgoraev2.ManagerConfig{Disabled: true, SocketPath: filepath.Join(t.TempDir(), "fixture.sock")})
	core := app.NewCore(app.Dependencies{Persistence: ready{}, Authorization: allow{}})
	if err := core.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer core.Stop(context.Background())
	h := &ReadHandler{
		Core: core, Engine: engine.New(nil, manager.Client(), nil, ""),
		Principal: func(context.Context) (app.Principal, error) { return app.Principal{Subject: "owner"}, nil },
	}
	assertSessionBlocked := func(t *testing.T, err error) {
		t.Helper()
		assertWorkspaceError(t, err, connect.CodeFailedPrecondition, pb.ErrorCode_ERROR_CODE_PROVIDER_BLOCKED, pb.ActionClass_ACTION_CLASS_OPERATOR_REPAIR)
	}
	assertBlockedRPC(t, h.RecoverCreation, assertSessionBlocked)
	assertBlockedRPC(t, h.ResolveUnknownSubmit, assertSessionBlocked)
	assertBlockedRPC(t, h.GetResult, assertSessionBlocked)
	assertBlockedRPC(t, h.GetResultGroup, assertSessionBlocked)
	assertBlockedRPC(t, h.GetMergedResult, assertSessionBlocked)
	assertBlockedRPC(t, h.ReadResultChunk, assertSessionBlocked)
	assertBlockedRPC(t, h.RecoverInteraction, assertSessionBlocked)
	assertBlockedRPC(t, h.ReconcileRun, assertSessionBlocked)
	if _, err := h.access(t.Context()); err != nil {
		t.Fatalf("global Watch access while disabled: %v", err)
	}
}

func assertBlockedRPC[Request, Response any](t *testing.T, call func(context.Context, *connect.Request[Request]) (*connect.Response[Response], error), assert func(*testing.T, error)) {
	t.Helper()
	_, err := call(t.Context(), connect.NewRequest(new(Request)))
	assert(t, err)
}

func TestSettingsDolgoraeModeAuthorityAndDisabledHealth(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	initial := config.Record{Port: 17423, TailnetHost: "gul.example.ts.net:443", DolgoraeExecutable: filepath.Join(dir, "missing")}
	store, err := config.Open(dir, initial)
	if err != nil {
		t.Fatal(err)
	}
	manager := dolgoraev2.NewManager(dolgoraev2.ManagerConfig{AutoStart: true, SocketPath: filepath.Join(dir, "fixture.sock")})
	core := app.NewCore(app.Dependencies{Persistence: ready{}, Authorization: allow{}})
	if err := core.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer core.Stop(context.Background())
	boundary := &BrowserBoundary{}
	ctx := context.WithValue(t.Context(), authRequestKey{}, &authRequest{owner: boundary, ingress: desktopIngress})
	ioCalls := 0
	h := &SettingsHandler{
		Core: core, Boundary: boundary,
		Principal: func(context.Context) (app.Principal, error) { return app.Principal{Subject: "owner"}, nil },
		Service: &settings.Service{
			Store: store, Effective: initial, Manager: manager,
			Capabilities: func(context.Context, bool) (*dolgoraev2.Capabilities, error) {
				ioCalls++
				return nil, nil
			},
		},
		RetryProbe: func(context.Context) error { ioCalls++; return nil },
	}
	off := false
	for _, patch := range []*pb.SettingsServiceUpdateRequest{
		{ExpectedRevision: 1, DolgoraeEnabled: &off},
		{ExpectedRevision: 1, DolgoraeAutoStart: &off},
	} {
		if _, err := h.Update(t.Context(), connect.NewRequest(patch)); connect.CodeOf(err) != connect.CodePermissionDenied {
			t.Fatalf("browser mode update = %v", err)
		}
	}
	manual, err := h.Update(ctx, connect.NewRequest(&pb.SettingsServiceUpdateRequest{ExpectedRevision: 1, DolgoraeAutoStart: &off}))
	if err != nil {
		t.Fatal(err)
	}
	if manual.Msg.RestartRequired || manual.Msg.EffectiveHost.GetDolgoraeAutoStart() ||
		manual.Msg.Health.Code == pb.SettingsHealthCode_SETTINGS_HEALTH_CODE_PROVIDER_MISSING {
		t.Fatalf("manual settings = %v", manual.Msg)
	}
	ioCalls = 0
	port := uint32(17424)
	const disabled = pb.SettingsHealthCode_SETTINGS_HEALTH_CODE_DISABLED
	res, err := h.Update(ctx, connect.NewRequest(&pb.SettingsServiceUpdateRequest{ExpectedRevision: 2, DolgoraeEnabled: &off, Port: &port}))
	if err != nil {
		t.Fatal(err)
	}
	if msg := res.Msg; !msg.RestartRequired || msg.Health.Code != disabled || msg.SavedHost.Port != port ||
		msg.EffectiveHost.Port != uint32(initial.Port) || msg.EffectiveHost.GetDolgoraeEnabled() || msg.SavedHost.GetDolgoraeEnabled() ||
		msg.ConnectionUrl != config.TailnetURL(initial.TailnetHost) {
		t.Fatalf("disabled settings = %v", msg)
	}
	remote, err := h.Get(t.Context(), connect.NewRequest(&pb.SettingsServiceGetRequest{}))
	if err != nil || remote.Msg.Health.Code != disabled || remote.Msg.SavedHost != nil || remote.Msg.EffectiveHost != nil {
		t.Fatalf("remote settings = %v, %v", remote, err)
	}
	health, err := h.GetHealth(ctx, connect.NewRequest(&pb.GetHealthRequest{}))
	if err != nil || health.Msg.Code != disabled {
		t.Fatalf("health = %v, %v", health, err)
	}
	retry, err := h.RetryProvider(ctx, connect.NewRequest(&pb.RetryProviderRequest{}))
	if err != nil || retry.Msg.Code != disabled {
		t.Fatalf("retry = %v, %v", retry, err)
	}
	profiles, err := h.ListProfiles(ctx, connect.NewRequest(&pb.ListProfilesRequest{Refresh: true}))
	if err != nil || profiles.Msg.Stale || len(profiles.Msg.Profiles) != 0 {
		t.Fatalf("profiles = %v, %v", profiles, err)
	}
	complete, err := h.CompleteSetup(ctx, connect.NewRequest(&pb.CompleteSetupRequest{ExpectedRevision: 3}))
	if err != nil || !complete.Msg.SetupComplete || complete.Msg.Health.Code != disabled || ioCalls != 0 {
		t.Fatalf("complete setup = %v, %v, provider calls = %d", complete, err, ioCalls)
	}
}

func TestDolgoraeHostRestartOnlyForUnappliedFields(t *testing.T) {
	startup := config.Record{Port: 17423}
	for _, tc := range []struct {
		flag string
		edit func(*config.Record)
	}{
		{"port", func(r *config.Record) { r.Port = 17424 }},
		{"tailnet-host", func(r *config.Record) { r.TailnetHost = "gul.example.ts.net:443" }},
		{"dolgorae-executable", func(r *config.Record) { r.DolgoraeExecutable = "/fixture/dolgorae" }},
		{"dolgorae-socket", func(r *config.Record) { r.DolgoraeSocket = "/fixture/d.sock" }},
	} {
		t.Run(tc.flag, func(t *testing.T) {
			saved := startup
			tc.edit(&saved)
			if !restartRequired(saved, startup, nil) || restartRequired(saved, startup, map[string]bool{tc.flag: true}) {
				t.Fatal("restart decision did not respect explicit flags")
			}
		})
	}
	off := false
	saved := startup
	saved.WorkspaceRoots = []string{"/fixture"}
	saved.DolgoraeEnabled, saved.DolgoraeAutoStart = &off, &off
	if restartRequired(saved, startup, nil) {
		t.Fatal("live Settings required a restart")
	}
}
