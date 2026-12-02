package host

import (
	"context"
	"errors"
	"path/filepath"

	"github.com/rootkernel/gul/internal/app"
	"github.com/rootkernel/gul/internal/delivery/api"
	"github.com/rootkernel/gul/internal/dolgoraev2"
	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/files"
	"github.com/rootkernel/gul/internal/storage"
	"github.com/rootkernel/gul/internal/workspace"
)

type productionLifecycle struct {
	manager     *dolgoraev2.Manager
	store       *storage.Store
	config      Config
	reads       *engine.Engine
	workspaces  *workspace.Service
	pushHandler *api.PushHandler
	diagnostics *api.DiagnosticsHandler
}

func (p *productionLifecycle) Ready(ctx context.Context) error {
	return p.manager.Ready(ctx)
}

func (p *productionLifecycle) Status() app.ProviderStatus {
	return p.manager.Status()
}

func (p *productionLifecycle) Start(ctx context.Context) error {
	if err := p.reads.Start(ctx); err != nil {
		return err
	}
	return p.manager.Start(ctx)
}

func (p *productionLifecycle) Stop(ctx context.Context) error {
	return errors.Join(p.manager.Stop(ctx), p.reads.Stop(ctx))
}

func (p *productionLifecycle) Features(core *app.Core) api.FeatureHandlers {
	local := p.store.Presentation()
	f := api.FeatureHandlers{
		Reads:       &api.ReadHandler{Core: core, Engine: p.reads, Settings: p.config.Settings},
		Workspace:   &api.WorkspaceHandler{Core: core, Workspaces: p.workspaces, Metadata: workspace.NewMetadata(local)},
		Files:       &api.FileHandler{Core: core, Files: files.NewService(local)},
		Diagnostics: p.diagnostics,
		Push:        p.pushHandler,
	}
	return f
}

func productionAssembly(ctx context.Context, store *storage.Store, config Config) (Assembly, error) {
	roots, err := store.Presentation().WorkspaceRoots(ctx)
	if err != nil {
		return Assembly{}, err
	}
	roots = append(roots, config.WorkspaceRoots...)
	socketPath := config.DolgoraeSocket
	if socketPath == "" {
		socketPath = config.SettingsEffective.DolgoraeSocket
	}
	executable := config.DolgoraeExecutable
	if executable == "" && !config.FlagOverrides["dolgorae-executable"] {
		executable = config.SettingsEffective.DolgoraeExecutable
	}
	enabled, autoStart := config.SettingsEffective.DolgoraeMode()
	mgr := dolgoraev2.NewManager(dolgoraev2.ManagerConfig{
		SocketPath:  socketPath,
		HomeDir:     config.ProviderHome,
		Executable:  executable,
		AutoStart:   autoStart,
		Disabled:    !enabled,
		ConnectOnly: executable == "" && (socketPath != "" || config.FlagOverrides["dolgorae-socket"]),
	})
	inputRoot := filepath.Join(config.DataDirectory, "inputs")
	_ = privateDirectory(inputRoot)
	reads := engine.New(store.V2Meta(), mgr.Client(), mgr.Ready, inputRoot)
	reads.CachedCapabilities = mgr.Capabilities
	reads.SetPushRecorder(store.Push().RecordV2Push)
	mgr.SetOnChange(func() {
		reads.Hub.Publish("", "health", 0)
	})
	ws := workspace.NewService(workspace.LocalInspector{}, store.Presentation(), config.DirectoryPicker, roots)
	lifetime := &productionLifecycle{
		manager:    mgr,
		store:      store,
		config:     config,
		reads:      reads,
		workspaces: ws,
	}
	return Assembly{
		manager:    mgr,
		production: lifetime,
		Provider:   lifetime,
		Lifecycle:  lifetime,
		Features:   lifetime.Features,
	}, nil
}

var (
	_ app.LifecyclePort       = (*productionLifecycle)(nil)
	_ app.ProviderPort        = (*productionLifecycle)(nil)
	_ app.ProviderDiagnostics = (*productionLifecycle)(nil)
)
