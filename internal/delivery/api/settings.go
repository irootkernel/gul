package api

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"

	"connectrpc.com/connect"
	pb "github.com/rootkernel/gul/api/generated/go/gul/v2"
	"github.com/rootkernel/gul/api/generated/go/gul/v2/gulv2connect"
	publicv2 "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"github.com/rootkernel/gul/internal/app"
	"github.com/rootkernel/gul/internal/config"
	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/settings"
	"github.com/rootkernel/gul/internal/workspace"
	"google.golang.org/protobuf/proto"
)

type SettingsHandler struct {
	Core              *app.Core
	Service           *settings.Service
	Workspaces        *workspace.Service
	Boundary          *BrowserBoundary
	Principal         PrincipalResolver
	ControllerAdopter func(context.Context, string, string) error
}

var _ gulv2connect.SettingsServiceHandler = (*SettingsHandler)(nil)

func (h *SettingsHandler) access(ctx context.Context) (string, error) {
	if h == nil || h.Service == nil || h.Service.Store == nil {
		return "", accessError(connect.CodeUnavailable, "settings unavailable")
	}
	return localAccess(ctx, h.Core, h.Principal)
}
func (h *SettingsHandler) desktop(ctx context.Context) bool {
	return h.Boundary != nil && h.Boundary.DesktopAllowed(ctx)
}
func settingsError(err error) error {
	if errors.Is(err, config.ErrConflict) {
		return connect.NewError(connect.CodeAborted, errors.New("settings changed; reload before saving"))
	}
	if errors.Is(err, settings.ErrSetupRequired) || errors.Is(err, engine.ErrSetupRequired) {
		return connect.NewError(connect.CodeFailedPrecondition, errors.New("host setup required"))
	}
	if errors.Is(err, config.ErrInvalid) {
		return connect.NewError(connect.CodeInvalidArgument, errors.New("invalid settings"))
	}
	if errors.Is(err, settings.ErrCancelled) {
		return connect.NewError(connect.CodeCanceled, errors.New("host selection cancelled"))
	}
	return connect.NewError(connect.CodeUnavailable, errors.New("settings unavailable"))
}
func defaultMessage(d config.Defaults) *pb.SettingsDefaults {
	return &pb.SettingsDefaults{Profile: d.Profile, Model: d.Model, Effort: d.Effort, Role: d.Role, Policy: d.Policy, EnterToSend: d.EnterToSend, Theme: d.Theme}
}
func hostMessage(r config.Record) *pb.HostSettings {
	return &pb.HostSettings{Port: uint32(r.Port), TailnetHost: r.TailnetHost, DolgoraeExecutable: r.DolgoraeExecutable, WorkspaceRoots: slices.Clone(r.WorkspaceRoots), Policies: slices.Clone(r.Policies)}
}
func restartRequired(saved, effective config.Record, explicit map[string]bool) bool {
	return !explicit["port"] && saved.Port != effective.Port || !explicit["tailnet-host"] && saved.TailnetHost != effective.TailnetHost || !explicit["dolgorae-executable"] && saved.DolgoraeExecutable != effective.DolgoraeExecutable || !explicit["workspace-root"] && !slices.Equal(saved.WorkspaceRoots, effective.WorkspaceRoots)
}
func (h *SettingsHandler) snapshot(ctx context.Context) (*pb.SettingsSnapshot, error) {
	saved, err := h.Service.Store.Get()
	if err != nil {
		return nil, settingsError(err)
	}
	effective := h.Service.ActiveHostFor(saved)
	profiles, stale, profileErr := h.Service.Profiles(ctx, false)
	resolved, defaultsReady := settings.ResolveDefaults(saved.Defaults, profiles)
	available, matchingDefaults := false, false
	if saved.ProvisioningFile != "" {
		items, err := engine.LoadProvisioningInputs(filepath.Join(h.Service.Store.Root(), saved.ProvisioningFile))
		available = err == nil
		for _, item := range items {
			selection := item.GetSelection()
			cfg := selection.GetConfiguration()
			if defaultsReady && selection.GetProfileName() == resolved.Profile && selection.GetRoleName() == resolved.Role &&
				selection.GetPolicyName() == resolved.Policy && cfg.GetModel() == resolved.Model && cfg.GetEffort() == resolved.Effort &&
				cfg.GetRequestedAccess() == publicv2.CreationMode_CREATION_MODE_WRITABLE && slices.Contains(effective.Policies, resolved.Policy) {
				matchingDefaults = true
			}
		}
	}
	status := h.Core.ProviderStatus()
	health := &pb.SettingsHealth{Code: pb.SettingsHealthCode_SETTINGS_HEALTH_CODE_OFFLINE, ProviderVersion: status.Version, ProfilesStale: stale, ConnectionConfigured: effective.TailnetHost != ""}
	if !config.ValidName(health.ProviderVersion) {
		health.ProviderVersion = ""
	}
	pending := restartRequired(saved, effective, h.Service.Explicit)
	switch {
	case pending:
		health.Code = pb.SettingsHealthCode_SETTINGS_HEALTH_CODE_RESTART_REQUIRED
	case effective.DolgoraeExecutable != "" && executableMissing(effective.DolgoraeExecutable):
		health.Code = pb.SettingsHealthCode_SETTINGS_HEALTH_CODE_PROVIDER_MISSING
	case status.Health == "incompatible" || status.Health == "release_identity_missing":
		health.Code = pb.SettingsHealthCode_SETTINGS_HEALTH_CODE_INCOMPATIBLE
	case status.ChannelReady && profileErr == nil && !stale && defaultsReady && matchingDefaults && resolved.Role != "" && resolved.Policy != "":
		health.Code = pb.SettingsHealthCode_SETTINGS_HEALTH_CODE_READY
	case status.ChannelReady:
		health.Code = pb.SettingsHealthCode_SETTINGS_HEALTH_CODE_SETUP_REQUIRED
	}
	out := &pb.SettingsSnapshot{Revision: saved.Revision, Defaults: defaultMessage(saved.Defaults), ResolvedDefaults: nil, Desktop: h.desktop(ctx), SetupComplete: saved.SetupComplete, RestartRequired: pending, Health: health, ProvisioningAvailable: available}
	if defaultsReady {
		out.ResolvedDefaults = defaultMessage(resolved)
	}
	if effective.TailnetHost != "" {
		out.ConnectionUrl = config.TailnetURL(effective.TailnetHost)
	}
	if out.Desktop {
		out.NativeFilePickerAvailable = h.Service.Picker != nil
		if h.ControllerAdopter != nil && out.NativeFilePickerAvailable && h.Service.Source != nil {
			port, instance := h.Service.Source()
			out.ControllerAdoptionAvailable = port != nil && instance != ""
		}
		out.SavedHost = hostMessage(saved)
		out.EffectiveHost = hostMessage(effective)
		for _, key := range []string{"port", "tailnet-host", "dolgorae-executable", "workspace-root", "policy"} {
			if h.Service.Explicit[key] {
				out.FlagOverrides = append(out.FlagOverrides, key)
			}
		}
	}
	return out, nil
}
func executableMissing(path string) bool {
	info, err := os.Stat(path)
	return err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0
}
func (h *SettingsHandler) Get(ctx context.Context, _ *connect.Request[pb.SettingsServiceGetRequest]) (*connect.Response[pb.SettingsSnapshot], error) {
	if _, err := h.access(ctx); err != nil {
		return nil, err
	}
	v, err := h.snapshot(ctx)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(v), nil
}
func (h *SettingsHandler) Update(ctx context.Context, r *connect.Request[pb.SettingsServiceUpdateRequest]) (*connect.Response[pb.SettingsSnapshot], error) {
	if _, err := h.access(ctx); err != nil {
		return nil, err
	}
	m := r.Msg
	if !h.desktop(ctx) && (m.Role != nil || m.Policy != nil || m.TailnetHost != nil || m.Port != nil) {
		return nil, accessError(connect.CodePermissionDenied, "desktop authority required")
	}
	if m.ExpectedRevision == 0 {
		return nil, settingsError(config.ErrInvalid)
	}
	// Defaults are selected from current compatible public projections. A stale
	// cache remains readable but never authorizes a new selection.
	if m.Profile != nil || m.Model != nil || m.Effort != nil {
		saved, err := h.Service.Store.Get()
		if err != nil {
			return nil, settingsError(err)
		}
		if m.Profile != nil {
			saved.Defaults.Profile = *m.Profile
		}
		if m.Model != nil {
			saved.Defaults.Model = *m.Model
		}
		if m.Effort != nil {
			saved.Defaults.Effort = *m.Effort
		}
		ps, stale, err := h.Service.Profiles(ctx, true)
		if err != nil || stale {
			return nil, settingsError(settings.ErrUnavailable)
		}
		resolved, ok := settings.ResolveDefaults(saved.Defaults, ps)
		if !ok || m.Profile != nil && resolved.Profile != *m.Profile || m.Model != nil && resolved.Model != *m.Model || m.Effort != nil && resolved.Effort != *m.Effort {
			return nil, settingsError(config.ErrInvalid)
		}
	}
	_, err := h.Service.Store.Update(m.ExpectedRevision, func(r *config.Record) error {
		if m.Profile != nil {
			r.Defaults.Profile = *m.Profile
		}
		if m.Model != nil {
			r.Defaults.Model = *m.Model
		}
		if m.Effort != nil {
			r.Defaults.Effort = *m.Effort
		}
		if m.Role != nil {
			r.Defaults.Role = *m.Role
		}
		if m.Policy != nil {
			r.Defaults.Policy = *m.Policy
		}
		if m.EnterToSend != nil {
			r.Defaults.EnterToSend = *m.EnterToSend
		}
		if m.Theme != nil {
			if !config.ValidTheme(*m.Theme) {
				return config.ErrInvalid
			}
			r.Defaults.Theme = *m.Theme
		}
		if m.TailnetHost != nil {
			endpoint, err := config.NormalizeTailnetEndpoint(*m.TailnetHost)
			if err != nil {
				return config.ErrInvalid
			}
			r.TailnetHost = endpoint
		}
		if m.Port != nil {
			r.Port = int(*m.Port)
		}
		return nil
	})
	if err != nil {
		return nil, settingsError(err)
	}
	v, err := h.snapshot(ctx)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(v), nil
}
func (h *SettingsHandler) ListProfiles(ctx context.Context, r *connect.Request[pb.ListProfilesRequest]) (*connect.Response[pb.ListProfilesResponse], error) {
	if _, err := h.access(ctx); err != nil {
		return nil, err
	}
	ps, stale, err := h.Service.Profiles(ctx, r.Msg.Refresh)
	if err != nil && len(ps) == 0 {
		return nil, settingsError(err)
	}
	out := &pb.ListProfilesResponse{Stale: stale}
	for _, p := range ps {
		v := &pb.CompatibleProfile{Name: p.Name, RuntimeVersion: p.Version, RuntimeUnverified: p.Unverified}
		for _, m := range p.Models {
			v.Models = append(v.Models, &pb.ProfileModel{ModelId: m.ID, IsDefault: m.Default, Efforts: m.Efforts})
		}
		out.Profiles = append(out.Profiles, v)
	}
	return connect.NewResponse(out), nil
}
func (h *SettingsHandler) GetHealth(ctx context.Context, _ *connect.Request[pb.GetHealthRequest]) (*connect.Response[pb.SettingsHealth], error) {
	if _, err := h.access(ctx); err != nil {
		return nil, err
	}
	v, err := h.snapshot(ctx)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(v.Health), nil
}

// RetryProvider refreshes readiness/configuration reads. Existing host
// supervision owns process retries; this call never restarts a live provider.
func (h *SettingsHandler) RetryProvider(ctx context.Context, _ *connect.Request[pb.RetryProviderRequest]) (*connect.Response[pb.SettingsHealth], error) {
	if _, err := h.access(ctx); err != nil {
		return nil, err
	}
	_, _, _ = h.Service.Profiles(ctx, true)
	v, err := h.snapshot(ctx)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(v.Health), nil
}
func (h *SettingsHandler) ChooseHostFile(ctx context.Context, r *connect.Request[pb.ChooseHostFileRequest]) (*connect.Response[pb.SettingsSnapshot], error) {
	if _, err := h.access(ctx); err != nil {
		return nil, err
	}
	if !h.desktop(ctx) {
		return nil, accessError(connect.CodePermissionDenied, "desktop authority required")
	}
	kind := ""
	switch r.Msg.Kind {
	case pb.HostFileKind_HOST_FILE_KIND_EXECUTABLE:
		kind = "executable"
	case pb.HostFileKind_HOST_FILE_KIND_PROVISIONING:
		kind = "provisioning"
	default:
		return nil, settingsError(config.ErrInvalid)
	}
	if _, err := h.Service.Choose(ctx, kind, r.Msg.ExpectedRevision); err != nil {
		return nil, settingsError(err)
	}
	v, err := h.snapshot(ctx)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(v), nil
}
func (h *SettingsHandler) CompleteSetup(ctx context.Context, r *connect.Request[pb.CompleteSetupRequest]) (*connect.Response[pb.SettingsSnapshot], error) {
	subject, err := h.access(ctx)
	if err != nil {
		return nil, err
	}
	if !h.desktop(ctx) {
		return nil, accessError(connect.CodePermissionDenied, "desktop authority required")
	}
	saved, err := h.Service.Store.Get()
	if err != nil {
		return nil, settingsError(err)
	}
	if saved.Revision != r.Msg.ExpectedRevision {
		return nil, settingsError(config.ErrConflict)
	}
	if restartRequired(saved, h.Service.ActiveHostFor(saved), h.Service.Explicit) || h.Workspaces == nil {
		return nil, settingsError(settings.ErrSetupRequired)
	}
	entries, err := h.Workspaces.List(ctx, subject)
	if err != nil {
		return nil, settingsError(err)
	}
	ready := false
	for _, w := range entries {
		if w.Hidden {
			continue
		}
		current, err := h.Workspaces.Revalidate(ctx, subject, w.ID)
		if err != nil {
			continue
		}
		input, err := h.Service.SelectProvisioning(ctx, current.ProviderID, current.CanonicalRoot, "can_edit", "", "")
		if err != nil {
			continue
		}
		port, instance := h.Service.Source()
		if port == nil {
			continue
		}
		validated, err := port.ValidateProvisioning(ctx, &publicv2.ValidateProvisioningRequest{Input: input})
		if err == nil && validated != nil && validated.GetContext().GetServerInstanceId() == instance && len(validated.GetBlockers()) == 0 && proto.Equal(input, validated.GetCaptured()) {
			ready = true
			break
		}
	}
	if !ready {
		return nil, settingsError(settings.ErrSetupRequired)
	}
	if _, err := h.Service.Store.Update(saved.Revision, func(r *config.Record) error { r.SetupComplete = true; return nil }); err != nil {
		return nil, settingsError(err)
	}
	v, err := h.snapshot(ctx)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(v), nil
}
