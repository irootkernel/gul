package api

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect"
	pb "github.com/rootkernel/gul/api/generated/go/gul/v2"
	"github.com/rootkernel/gul/api/generated/go/gul/v2/gulv2connect"
	public "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"github.com/rootkernel/gul/internal/app"
	"github.com/rootkernel/gul/internal/config"
	"github.com/rootkernel/gul/internal/presentation"
	"github.com/rootkernel/gul/internal/provider"
	"github.com/rootkernel/gul/internal/settings"
	"github.com/rootkernel/gul/internal/workspace"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

type settingsCatalog struct {
	provider.PublicV2Port
	alter bool
}

func (*settingsCatalog) ListProfiles(context.Context, *public.ListProfilesRequest) (*public.ListProfilesResponse, error) {
	return &public.ListProfilesResponse{Context: &public.ResponseContext{ServerInstanceId: "settings-instance"}, Items: []*public.ProfileProjection{{Name: "default", Compatibility: public.ProfileCompatibility_PROFILE_COMPATIBILITY_COMPATIBLE, SupportedExecutionLanes: []public.ExecutionLane{public.ExecutionLane_EXECUTION_LANE_DEDICATED}, Models: []*public.ModelCapability{{ModelId: "model", IsDefault: true, SupportedEfforts: []string{"medium", "high"}}}}}}, nil
}
func (p *settingsCatalog) GetProfile(ctx context.Context, _ *public.GetProfileRequest) (*public.GetProfileResponse, error) {
	r, _ := p.ListProfiles(ctx, nil)
	return &public.GetProfileResponse{Context: r.Context, Profile: r.Items[0]}, nil
}
func (p *settingsCatalog) ValidateProvisioning(_ context.Context, r *public.ValidateProvisioningRequest) (*public.ValidateProvisioningResponse, error) {
	in := proto.Clone(r.Input).(*public.ProvisioningInput)
	if p.alter {
		in.Selection.RoleName = "changed"
	}
	return &public.ValidateProvisioningResponse{Context: &public.ResponseContext{ServerInstanceId: "settings-instance"}, Captured: in}, nil
}

func TestSettingsCompleteSetupRealRoutePrerequisitesAndCompletedEdits(t *testing.T) {
	f := newAuthFixture(t, true)
	core := app.NewCore(app.Dependencies{Authorization: f.boundary, Persistence: ready{}, Provider: ready{}})
	if err := core.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { core.Stop(context.Background()) })
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	initial := config.Record{Schema: config.Schema, Revision: 1, Port: 17424, WorkspaceRoots: []string{f.fileRoot}, Policies: []string{"policy"}, Defaults: config.Defaults{Profile: "default", Model: "model", Effort: "medium", Role: "general", Policy: "policy", EnterToSend: true}}
	store, err := config.Open(root, initial)
	if err != nil {
		t.Fatal(err)
	}
	port := &settingsCatalog{}
	svc := &settings.Service{Store: store, Effective: initial, Explicit: map[string]bool{}, Source: func() (provider.PublicV2Port, string) { return port, "settings-instance" }}
	ws := workspace.NewService(settingsWorkspaceProvider{}, f.store.Presentation(), &settingsDirectory{path: f.fileRoot}, initial.WorkspaceRoots)
	routes, err := NewAuthenticatedRoutes(f.boundary, FeatureHandlers{Settings: &SettingsHandler{Core: core, Service: svc}, Workspace: &WorkspaceHandler{Core: core, Workspaces: ws, Presentation: presentation.NewService(f.store.Presentation())}})
	if err != nil {
		t.Fatal(err)
	}
	f.server.Config.Handler = routes
	token, csrf := loginFixture(t, f, "")
	tick := time.Now()
	f.boundary.now = func() time.Time { tick = tick.Add(2 * time.Second); return tick }
	client := gulv2connect.NewSettingsServiceClient(f.server.Client(), f.server.URL)
	call := func(want connect.Code) {
		t.Helper()
		before, _ := store.Get()
		req := authHeaders(f, &pb.CompleteSetupRequest{ExpectedRevision: before.Revision}, token, csrf)
		req.Header().Set(DesktopHeader, f.boundary.GrantNativeDesktop())
		_, err := client.CompleteSetup(t.Context(), req)
		after, _ := store.Get()
		if want != 0 {
			if connect.CodeOf(err) != want || after.SetupComplete || after.Revision != before.Revision {
				t.Fatalf("premature completion: code=%v record=%+v", connect.CodeOf(err), after)
			}
		} else if err != nil || !after.SetupComplete || after.Revision != before.Revision+1 {
			t.Fatalf("completion: %+v %v", after, err)
		}
	}
	call(connect.CodeFailedPrecondition) // No connection endpoint.
	saved, err := store.Update(1, func(r *config.Record) error { r.TailnetHost = "settings.example.ts.net:443"; return nil })
	if err != nil {
		t.Fatal(err)
	}
	svc.Effective.TailnetHost = saved.TailnetHost
	call(connect.CodeFailedPrecondition) // No Workspace.
	if _, err = ws.RegisterFromHostSelection(t.Context(), "owner"); err != nil {
		t.Fatal(err)
	}
	call(connect.CodeFailedPrecondition) // No prepared capture.
	in := &public.ProvisioningInput{Workspace: &public.WorkspaceRef{AbsolutePath: f.fileRoot, ExpectedWorkspaceId: "settings-provider-workspace"}, Selection: &public.ProvisioningSelection{ProfileName: "default", RoleName: "general", PolicyName: "policy", Configuration: &public.AdmittedConfiguration{Model: "model", Effort: "medium", PurposeKind: public.PurposeKind_PURPOSE_KIND_INTERACTIVE, ExecutionLane: public.ExecutionLane_EXECUTION_LANE_DEDICATED, RequestedAccess: public.CreationMode_CREATION_MODE_WRITABLE}}, Instructions: &public.CapturedInstructions{RoleName: "general"}}
	raw, err := protojson.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(struct {
		Schema string            `json:"schema"`
		Inputs []json.RawMessage `json:"inputs"`
	}{"gul.v2.provisioning-inputs/v1", []json.RawMessage{raw}})
	if err = os.WriteFile(filepath.Join(root, "provisioning-test.json"), body, 0600); err != nil {
		t.Fatal(err)
	}
	saved, err = store.Update(saved.Revision, func(r *config.Record) error { r.ProvisioningFile = "provisioning-test.json"; return nil })
	if err != nil {
		t.Fatal(err)
	}
	svc.Explicit["policy"] = true
	svc.Effective.Policies = []string{"other"}
	call(connect.CodeFailedPrecondition)
	delete(svc.Explicit, "policy")
	port.alter = true
	call(connect.CodeFailedPrecondition)
	port.alter = false
	call(0)
	saved, _ = store.Get()
	req := authHeaders(f, &pb.SettingsServiceUpdateRequest{ExpectedRevision: saved.Revision, Effort: proto.String("high")}, token, csrf)
	if _, err = client.Update(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	saved, _ = store.Get()
	if !saved.SetupComplete || saved.Defaults.Effort != "high" {
		t.Fatal("ordinary edit reset first-run history", saved)
	}
}

func TestSettingsSnapshotSeparatesExplicitOverridesFromPendingRestart(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	saved := config.Record{Schema: config.Schema, Revision: 1, Port: 18424, TailnetHost: "saved.example.ts.net:443", DolgoraeExecutable: "/usr/bin/false", WorkspaceRoots: []string{"/saved"}}
	store, err := config.Open(root, saved)
	if err != nil {
		t.Fatal(err)
	}
	effective := saved
	effective.Port = 18425
	effective.TailnetHost = "active.example.ts.net:443"
	effective.DolgoraeExecutable = "/usr/bin/true"
	effective.WorkspaceRoots = []string{"/active"}
	svc := &settings.Service{Store: store, Effective: effective, Explicit: map[string]bool{"port": true, "tailnet-host": true, "dolgorae-executable": true, "workspace-root": true}}
	boundary := &BrowserBoundary{}
	h := &SettingsHandler{Core: app.NewCore(app.Dependencies{Provider: ready{}}), Service: svc, Boundary: boundary}
	ctx := context.WithValue(t.Context(), authRequestKey{}, &authRequest{owner: boundary, desktop: true})
	view, err := h.snapshot(ctx)
	if err != nil || view.RestartRequired || len(view.FlagOverrides) != 4 || view.SavedHost.Port != 18424 || view.EffectiveHost.Port != 18425 || view.ConnectionUrl != "https://active.example.ts.net/" || view.NativeFilePickerAvailable {
		t.Fatal("explicit override mislabeled pending", view, err)
	}
	svc.Explicit = map[string]bool{}
	view, err = h.snapshot(ctx)
	if err != nil || !view.RestartRequired {
		t.Fatal("unapplied unflagged host edit lost", view, err)
	}
	svc.Effective = saved
	view, err = h.snapshot(ctx)
	if err != nil || view.RestartRequired {
		t.Fatal("restart failed to apply saved settings", view, err)
	}
}
