package api

import (
	"context"
	"errors"
	"os"
	"runtime"
	"slices"

	"connectrpc.com/connect"
	pb "github.com/rootkernel/gul/api/generated/go/gul/v2"
	"github.com/rootkernel/gul/api/generated/go/gul/v2/gulv2connect"
	"github.com/rootkernel/gul/internal/app"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	"github.com/rootkernel/gul/internal/config"
	"github.com/rootkernel/gul/internal/dolgoraev2"
	"github.com/rootkernel/gul/internal/domain"
	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/settings"
	"github.com/rootkernel/gul/internal/workspace"
)

type SettingsHandler struct {
	Core              *app.Core
	Service           *settings.Service
	Workspaces        *workspace.Service
	Boundary          *BrowserBoundary
	Principal         PrincipalResolver
	ControllerAdopter func(context.Context, string, string) error
	RetryProbe        func(context.Context) error
	DolgoraeRow       func() settings.ToolRow
	ToolChanged       func(domain.ToolID)
	ToolHealth        func(context.Context, domain.ToolRegistration, workspace.Attachment, domain.ToolHealth) settings.ToolHealthObservation
	HostFacts         func() DiagnosticHostFacts
	ValidatePort      func(int) (string, bool)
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

func validationConnectError(field, code string, cause error) error {
	msg := "invalid settings (" + field + ": " + code + ")"
	if cause != nil && (errors.Is(cause, serviceclient.ErrHaepariSocketPathLength) ||
		errors.Is(cause, serviceclient.ErrSorageSocketPathLength) ||
		errors.Is(cause, serviceclient.ErrSocketPathLength) ||
		errors.Is(cause, serviceclient.ErrUnixSocketPathLength)) {
		msg = cause.Error()
	}
	out := connect.NewError(connect.CodeInvalidArgument, errors.New(msg))
	if detail, err := connect.NewErrorDetail(&pb.SettingsValidationError{Field: field, Code: code}); err == nil {
		out.AddDetail(detail)
	}
	return out
}

func settingsError(err error) error {
	var ve *settings.ValidationError
	if errors.As(err, &ve) {
		if errors.Is(err, serviceclient.ErrUnavailable) {
			return connect.NewError(connect.CodeUnavailable, errors.New("tool path unavailable"))
		}
		return validationConnectError(ve.Field, ve.Code, ve.Cause)
	}
	if errors.Is(err, serviceclient.ErrHaepariSocketPathLength) {
		return validationConnectError("locator.path", "haepari_socket_path_too_long", err)
	}
	if errors.Is(err, serviceclient.ErrSorageSocketPathLength) {
		return validationConnectError("locator.path", "sorage_socket_path_too_long", err)
	}
	if errors.Is(err, serviceclient.ErrUnixSocketPathLength) {
		return validationConnectError("locator.path", "unix_socket_path_too_long", err)
	}
	if errors.Is(err, serviceclient.ErrSocketPathLength) {
		return validationConnectError("locator.path", "haeryong_socket_path_too_long", err)
	}
	if errors.Is(err, config.ErrConflict) {
		return connect.NewError(connect.CodeAborted, errors.New("settings changed; reload before saving"))
	}
	if errors.Is(err, settings.ErrSetupRequired) || errors.Is(err, engine.ErrSetupRequired) {
		return connect.NewError(connect.CodeFailedPrecondition, errors.New("host setup required"))
	}
	if errors.Is(err, config.ErrInvalid) {
		return validationConnectError("settings", "invalid_settings", nil)
	}
	if errors.Is(err, settings.ErrCancelled) {
		return connect.NewError(connect.CodeCanceled, errors.New("host selection cancelled"))
	}
	return connect.NewError(connect.CodeUnavailable, errors.New("settings unavailable"))
}

func defaultMessage(d config.Defaults) *pb.SettingsDefaults {
	return &pb.SettingsDefaults{
		Profile:     d.Profile,
		Model:       d.Model,
		Effort:      d.Effort,
		Role:        d.Role,
		Policy:      d.Policy,
		EnterToSend: d.EnterToSend,
		Theme:       d.Theme,
	}
}

func hostMessage(r config.Record) *pb.HostSettings {
	enabled, autoStart := r.DolgoraeMode()
	out := &pb.HostSettings{
		Port:               uint32(r.Port),
		TailnetHost:        r.TailnetHost,
		DolgoraeExecutable: r.DolgoraeExecutable,
		DolgoraeSocket:     r.DolgoraeSocket,
		DolgoraeEnabled:    &enabled,
		DolgoraeAutoStart:  &autoStart,
		WorkspaceRoots:     slices.Clone(r.WorkspaceRoots),
		Policies:           slices.Clone(r.Policies),
	}
	if runtime.GOOS == "darwin" {
		out.HaeryongRemoteAiEnabled = new(r.HaeryongRemoteAIEnabled)
	}
	return out
}

func RestartRequired(saved, effective config.Record, explicit map[string]bool) bool {
	return !explicit["port"] && saved.Port != effective.Port ||
		!explicit["tailnet-host"] && saved.TailnetHost != effective.TailnetHost ||
		!explicit["dolgorae-executable"] && saved.DolgoraeExecutable != effective.DolgoraeExecutable ||
		!explicit["dolgorae-socket"] && saved.DolgoraeSocket != effective.DolgoraeSocket
}

func executableMissing(path string) bool {
	info, err := os.Stat(path)
	return err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0
}

func (h *SettingsHandler) snapshot(ctx context.Context) (*pb.SettingsSnapshot, error) {
	saved, effective, err := h.Service.HostSnapshot()
	if err != nil {
		return nil, settingsError(err)
	}
	enabled, autoStart := effective.DolgoraeMode()
	var profiles []settings.Profile
	var stale bool
	var profileErr error
	if enabled {
		profiles, stale, profileErr = h.Service.Profiles(ctx, false)
	}
	resolved, defaultsReady := settings.ResolveDefaults(saved.Defaults, profiles)
	status := h.Core.ProviderStatus()
	health := &pb.SettingsHealth{
		Code:                 pb.SettingsHealthCode_SETTINGS_HEALTH_CODE_OFFLINE,
		ProviderVersion:      status.Version,
		ProfilesStale:        stale,
		ConnectionConfigured: effective.TailnetHost != "",
	}
	if h.HostFacts != nil {
		facts := h.HostFacts()
		health.ServeHealth = diagnosticHealth(facts.Serve)
		health.ServeReason = diagnosticServeReason(facts.ServeReason)
	}
	if !config.ValidName(health.ProviderVersion) {
		health.ProviderVersion = ""
	}
	pending := RestartRequired(saved, h.Service.Effective, h.Service.Explicit)
	switch {
	case !enabled:
		health.Code = pb.SettingsHealthCode_SETTINGS_HEALTH_CODE_DISABLED
		health.ProviderVersion = ""
	case pending:
		health.Code = pb.SettingsHealthCode_SETTINGS_HEALTH_CODE_RESTART_REQUIRED
	case autoStart && effective.DolgoraeExecutable != "" && executableMissing(effective.DolgoraeExecutable):
		health.Code = pb.SettingsHealthCode_SETTINGS_HEALTH_CODE_PROVIDER_MISSING
	case status.Health == "incompatible":
		health.Code = pb.SettingsHealthCode_SETTINGS_HEALTH_CODE_INCOMPATIBLE
	case status.ChannelReady && profileErr == nil && !stale && defaultsReady:
		health.Code = pb.SettingsHealthCode_SETTINGS_HEALTH_CODE_READY
	case status.ChannelReady:
		health.Code = pb.SettingsHealthCode_SETTINGS_HEALTH_CODE_SETUP_REQUIRED
	}
	out := &pb.SettingsSnapshot{
		Revision:              saved.Revision,
		Defaults:              defaultMessage(saved.Defaults),
		Desktop:               h.desktop(ctx),
		SetupComplete:         saved.SetupComplete,
		RestartRequired:       pending,
		Health:                health,
		ProvisioningAvailable: true,
	}
	if defaultsReady {
		out.ResolvedDefaults = defaultMessage(resolved)
	}
	if effective.TailnetHost != "" {
		out.ConnectionUrl = config.TailnetURL(effective.TailnetHost)
	}
	if out.Desktop {
		out.NativeFilePickerAvailable = h.Service.Picker != nil
		out.SavedHost = hostMessage(saved)
		out.EffectiveHost = hostMessage(effective)
		for _, key := range []string{"port", "tailnet-host", "dolgorae-executable", "dolgorae-socket", "workspace-root", "policy"} {
			if h.Service.Explicit[key] {
				out.FlagOverrides = append(out.FlagOverrides, key)
			}
		}
	}
	return out, nil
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
	if m.HaeryongRemoteAiEnabled != nil && (runtime.GOOS != "darwin" || !h.desktop(ctx)) {
		return nil, accessError(connect.CodePermissionDenied, "Mac desktop authority required")
	}
	if !h.desktop(ctx) && (m.TailnetHost != nil || m.Port != nil || m.DolgoraeEnabled != nil || m.DolgoraeAutoStart != nil) {
		return nil, accessError(connect.CodePermissionDenied, "desktop authority required")
	}
	if m.ExpectedRevision == 0 {
		return nil, settingsError(&settings.ValidationError{Field: "expected_revision", Code: "missing_expected_revision"})
	}
	err := h.Service.Update(m.ExpectedRevision, m.DolgoraeEnabled != nil || m.DolgoraeAutoStart != nil, func(rec *config.Record) error {
		if m.HaeryongRemoteAiEnabled != nil {
			rec.HaeryongRemoteAIEnabled = *m.HaeryongRemoteAiEnabled
		}
		if m.DolgoraeEnabled != nil {
			rec.DolgoraeEnabled = m.DolgoraeEnabled
		}
		if m.DolgoraeAutoStart != nil {
			rec.DolgoraeAutoStart = m.DolgoraeAutoStart
		}
		if m.Profile != nil {
			if !config.ValidName(*m.Profile) {
				return &settings.ValidationError{Field: "profile", Code: "invalid_profile"}
			}
			rec.Defaults.Profile = *m.Profile
		}
		if m.Model != nil {
			if !config.ValidName(*m.Model) {
				return &settings.ValidationError{Field: "model", Code: "invalid_model"}
			}
			rec.Defaults.Model = *m.Model
		}
		if m.Effort != nil {
			if !config.ValidName(*m.Effort) {
				return &settings.ValidationError{Field: "effort", Code: "invalid_effort"}
			}
			rec.Defaults.Effort = *m.Effort
		}
		if m.Role != nil {
			if !config.ValidName(*m.Role) {
				return &settings.ValidationError{Field: "role", Code: "invalid_role"}
			}
			rec.Defaults.Role = *m.Role
		}
		if m.Policy != nil {
			if !config.ValidName(*m.Policy) {
				return &settings.ValidationError{Field: "policy", Code: "invalid_policy"}
			}
			rec.Defaults.Policy = *m.Policy
		}
		if m.EnterToSend != nil {
			rec.Defaults.EnterToSend = *m.EnterToSend
		}
		if m.Theme != nil {
			if !config.ValidTheme(*m.Theme) {
				return &settings.ValidationError{Field: "theme", Code: "invalid_theme"}
			}
			rec.Defaults.Theme = *m.Theme
		}
		if m.TailnetHost != nil {
			norm, err := config.NormalizeTailnetEndpoint(*m.TailnetHost)
			if err != nil {
				return &settings.ValidationError{Field: "tailnet_host", Code: "invalid_tailnet_host"}
			}
			rec.TailnetHost = norm
		}
		if m.Port != nil {
			if *m.Port == 0 || *m.Port > 65535 {
				return &settings.ValidationError{Field: "port", Code: "invalid_port"}
			}
			if h.ValidatePort != nil {
				if code, ok := h.ValidatePort(int(*m.Port)); !ok {
					if code == "" {
						code = "reserved_port"
					}
					return &settings.ValidationError{Field: "port", Code: code}
				}
			}
			rec.Port = int(*m.Port)
		}
		return nil
	})
	if err != nil {
		return nil, settingsError(err)
	}
	if h.ToolChanged != nil && (m.DolgoraeEnabled != nil || m.DolgoraeAutoStart != nil) {
		h.ToolChanged(domain.ToolDolgorae)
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
	profiles, stale, err := h.Service.Profiles(ctx, r.Msg.Refresh)
	if errors.Is(err, dolgoraev2.ErrDisabled) {
		return connect.NewResponse(&pb.ListProfilesResponse{}), nil
	}
	if err != nil {
		return connect.NewResponse(&pb.ListProfilesResponse{Stale: true}), nil
	}
	out := &pb.ListProfilesResponse{Stale: stale}
	for _, p := range profiles {
		cp := &pb.CompatibleProfile{
			Name:              p.Name,
			RuntimeVersion:    p.Version,
			RuntimeUnverified: !p.Available,
		}
		for _, m := range p.Models {
			cp.Models = append(cp.Models, &pb.ProfileModel{
				ModelId:   m.ID,
				IsDefault: m.Default,
				Efforts:   slices.Clone(m.Efforts),
			})
		}
		out.Profiles = append(out.Profiles, cp)
	}
	return connect.NewResponse(out), nil
}

func (h *SettingsHandler) GetHealth(ctx context.Context, _ *connect.Request[pb.GetHealthRequest]) (*connect.Response[pb.SettingsHealth], error) {
	if _, err := h.access(ctx); err != nil {
		return nil, err
	}
	snap, err := h.snapshot(ctx)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(snap.Health), nil
}

func (h *SettingsHandler) RetryProvider(ctx context.Context, _ *connect.Request[pb.RetryProviderRequest]) (*connect.Response[pb.SettingsHealth], error) {
	if _, err := h.access(ctx); err != nil {
		return nil, err
	}
	if enabled, _ := h.Service.DolgoraeMode(); enabled && h.RetryProbe != nil {
		_ = h.RetryProbe(ctx)
	}
	snap, err := h.snapshot(ctx)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(snap.Health), nil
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
	default:
		return nil, settingsError(&settings.ValidationError{Field: "kind", Code: "invalid_host_file_kind"})
	}
	if _, err := h.Service.ChooseHostFile(ctx, kind, r.Msg.ExpectedRevision); err != nil {
		return nil, settingsError(err)
	}
	v, err := h.snapshot(ctx)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(v), nil
}

func (h *SettingsHandler) CompleteSetup(ctx context.Context, r *connect.Request[pb.CompleteSetupRequest]) (*connect.Response[pb.SettingsSnapshot], error) {
	if _, err := h.access(ctx); err != nil {
		return nil, err
	}
	if !h.desktop(ctx) {
		return nil, accessError(connect.CodePermissionDenied, "desktop authority required")
	}
	if _, err := h.Service.CompleteSetup(ctx, r.Msg.ExpectedRevision); err != nil {
		return nil, settingsError(err)
	}
	v, err := h.snapshot(ctx)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(v), nil
}

func (h *SettingsHandler) AdoptController(ctx context.Context, _ *connect.Request[pb.AdoptControllerRequest]) (*connect.Response[pb.AdoptControllerResponse], error) {
	if _, err := h.access(ctx); err != nil {
		return nil, err
	}
	// Dolgorae v2 authenticates via UDS LOCAL_PEERCRED; no legacy controller carrier adoption needed.
	return connect.NewResponse(&pb.AdoptControllerResponse{}), nil
}

func (h *SettingsHandler) ListTools(ctx context.Context, r *connect.Request[pb.ListToolsRequest]) (*connect.Response[pb.ListToolsResponse], error) {
	subject, err := h.access(ctx)
	if err != nil {
		return nil, err
	}
	tool := domain.ToolID(r.Msg.GetToolId())
	if r.Msg.ToolId != nil && !slices.Contains(domain.ToolIDs(), tool) {
		return nil, settingsError(&settings.ValidationError{Field: "tool_id", Code: "invalid_tool_id"})
	}
	var target workspace.Attachment
	if r.Msg.WorkspaceId != nil {
		id := r.Msg.GetWorkspaceId()
		if id == "" || h.Workspaces == nil {
			return nil, settingsError(&settings.ValidationError{Field: "workspace_id", Code: "invalid_workspace_id"})
		}
		entries, err := h.Workspaces.List(ctx, subject)
		if err != nil {
			return nil, settingsError(err)
		}
		index := slices.IndexFunc(entries, func(entry workspace.Attachment) bool { return entry.ID == id })
		if index < 0 {
			return nil, settingsError(&settings.ValidationError{Field: "workspace_id", Code: "invalid_workspace_id"})
		}
		target = entries[index]
	}
	return h.listTools(ctx, tool, target)
}

func (h *SettingsHandler) SaveTool(ctx context.Context, r *connect.Request[pb.SaveToolRequest]) (*connect.Response[pb.ListToolsResponse], error) {
	subject, err := h.access(ctx)
	if err != nil {
		return nil, err
	}
	if !h.desktop(ctx) {
		return nil, accessError(connect.CodePermissionDenied, "desktop authority required")
	}
	registration := toolRegistration(r.Msg.Registration)
	if err := h.Service.SaveTool(ctx, r.Msg.ExpectedRevision, registration, subject, h.Workspaces); err != nil {
		return nil, settingsError(err)
	}
	if h.ToolChanged != nil {
		h.ToolChanged(registration.ID)
	}
	return h.listTools(ctx, "", workspace.Attachment{})
}

func (h *SettingsHandler) listTools(ctx context.Context, tool domain.ToolID, target workspace.Attachment) (*connect.Response[pb.ListToolsResponse], error) {
	var builtIn settings.ToolRow
	if h.DolgoraeRow == nil {
		enabled, _ := h.Service.DolgoraeMode()
		builtIn = settings.BuiltInDolgoraeRow("", dolgoraev2.APIVersion, dolgoraev2.ConsumerOpenAPIDigest, domain.ToolUnavailable, enabled)
	} else {
		builtIn = h.DolgoraeRow()
	}
	remote := h.Boundary.requestIngress(ctx) == remoteIngress
	var observe func(domain.ToolRegistration, domain.ToolHealth) settings.ToolHealthObservation
	if h.ToolHealth != nil {
		observe = func(reg domain.ToolRegistration, metadata domain.ToolHealth) settings.ToolHealthObservation {
			return h.ToolHealth(ctx, reg, target, metadata)
		}
	}
	revision, rows, err := h.Service.ListToolSelection(builtIn, remote, tool, target.ID, observe)
	if err != nil {
		return nil, settingsError(err)
	}
	desktop := h.desktop(ctx)
	out := &pb.ListToolsResponse{Desktop: desktop}
	if desktop {
		out.Revision = revision
	}
	for _, row := range rows {
		message := &pb.ToolRow{ToolId: string(row.ID), Health: string(row.Health), PollingEnabled: row.PollingEnabled}
		if desktop {
			message.BuiltIn, message.ApiVersion = row.BuiltIn, row.APIVersion
			if row.ID == domain.ToolDolgorae && row.BuiltIn {
				message.ConsumerOpenapiCommit = dolgoraev2.ConsumerOpenAPICommit
			}
			if runtime.GOOS == "darwin" && row.ID == domain.ToolPodway && row.Health == domain.ToolIncompatible {
				message.ObservedContractManifestDigest = row.ObservedContractManifestDigest
			}
			if row.Registration != nil {
				message.Registration = toolRegistrationMessage(*row.Registration)
			}
		}
		out.Tools = append(out.Tools, message)
	}
	return connect.NewResponse(out), nil
}

func toolRegistration(m *pb.ToolRegistration) domain.ToolRegistration {
	if m == nil || m.Locator == nil || m.Pin == nil {
		return domain.ToolRegistration{}
	}
	r := domain.ToolRegistration{
		ID: domain.ToolID(m.ToolId), Enabled: m.Enabled, Remote: m.Remote, WorkspaceIDs: m.WorkspaceIds,
		Locator: domain.ToolLocator{Kind: m.Locator.Kind, Path: m.Locator.Path, Profile: m.Locator.Profile},
		Pin:     domain.ToolPin{Kind: m.Pin.Kind, Value: m.Pin.Value, Min: m.Pin.Min, Max: m.Pin.Max, InstallationID: m.Pin.InstallationId},
	}
	if c := m.Cli; c != nil {
		r.CLI = &domain.ToolCLI{
			TargetMode: c.TargetMode, TargetFlag: c.TargetFlag, HandshakeArgv: c.HandshakeArgv,
			Environment: c.Environment, DeadlineMillis: c.DeadlineMillis,
		}
	}
	return r
}

func toolRegistrationMessage(r domain.ToolRegistration) *pb.ToolRegistration {
	m := &pb.ToolRegistration{
		ToolId: string(r.ID), Enabled: r.Enabled, Remote: r.Remote, WorkspaceIds: r.WorkspaceIDs,
		Locator: &pb.ToolLocator{Kind: r.Locator.Kind, Path: r.Locator.Path, Profile: r.Locator.Profile},
		Pin:     &pb.ToolIdentityPin{Kind: r.Pin.Kind, Value: r.Pin.Value, Min: r.Pin.Min, Max: r.Pin.Max, InstallationId: r.Pin.InstallationID},
	}
	if c := r.CLI; c != nil {
		m.Cli = &pb.ToolCliDeclaration{
			TargetMode: c.TargetMode, TargetFlag: c.TargetFlag, HandshakeArgv: c.HandshakeArgv,
			Environment: c.Environment, DeadlineMillis: c.DeadlineMillis,
		}
	}
	return m
}
