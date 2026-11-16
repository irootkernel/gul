package host

import (
	"context"
	"io"
	"net/http"
	"path/filepath"
	"sync"
	"time"

	"github.com/rootkernel/gul/internal/app"
	"github.com/rootkernel/gul/internal/controller"
	"github.com/rootkernel/gul/internal/delivery/api"
	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/gateway"
	"github.com/rootkernel/gul/internal/storage"
)

type productionLifecycle struct {
	gateway      qualifiedGateway
	store        *storage.Store
	config       Config
	startGateway bool
	mu           sync.Mutex
	runtime      *Runtime
	reads        *engine.Engine
	cancel       context.CancelFunc
	done         chan struct{}
	boundary     *api.BrowserBoundary
	core         *app.Core
	routes       http.Handler
	pushHandler  *api.PushHandler
	diagnostics  *api.DiagnosticsHandler
}

func (p *productionLifecycle) currentRuntime() *Runtime {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.runtime
}
func (p *productionLifecycle) Ready(ctx context.Context) error {
	if err := p.gateway.Ready(ctx); err != nil {
		return err
	}
	if p.currentRuntime() == nil {
		return gateway.ErrUnavailable
	}
	return nil
}
func (p *productionLifecycle) Status() app.ProviderStatus {
	status := p.gateway.Status()
	if p.currentRuntime() == nil {
		status.ChannelReady = false
	}
	return status
}
func (p *productionLifecycle) Features(core *app.Core) api.FeatureHandlers {
	if r := p.currentRuntime(); r != nil {
		return r.Features(core)
	}
	f := defaultFeatures(core, p.store)
	f.Reads = &api.ReadHandler{Core: core, Engine: p.reads}
	return f
}
func (p *productionLifecycle) Routes(boundary *api.BrowserBoundary, core *app.Core) (http.Handler, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	features := defaultFeatures(core, p.store)
	features.Reads = &api.ReadHandler{Core: core, Engine: p.reads}
	if p.runtime != nil {
		features = p.runtime.Features(core)
	}
	if p.config.Settings != nil {
		features.Settings = &api.SettingsHandler{Core: core, Service: p.config.Settings, ControllerAdopter: controllerAdoption(p.currentRuntime, p.config.FilePicker)}
	}
	features.Push = p.pushHandler
	features.Diagnostics = p.diagnostics
	routes, err := api.NewAuthenticatedRoutes(boundary, features)
	if err != nil {
		return nil, err
	}
	p.boundary, p.core, p.routes = boundary, core, routes
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		p.mu.Lock()
		current := p.routes
		p.mu.Unlock()
		current.ServeHTTP(w, req)
	}), nil
}
func (p *productionLifecycle) Start(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.cancel != nil {
		return nil
	}
	if p.reads == nil {
		var err error
		p.reads, err = newReadEngine(p.store, p.config, p.gateway.Ready)
		if err != nil {
			return err
		}
	}
	if err := p.reads.Start(ctx); err != nil {
		return err
	}
	if p.startGateway {
		if err := p.gateway.Start(ctx); err != nil {
			return err
		}
	}
	lifetime, cancel := context.WithCancel(context.Background())
	p.cancel, p.done = cancel, make(chan struct{})
	go p.assemble(lifetime, p.done)
	return nil
}
func (p *productionLifecycle) assemble(ctx context.Context, done chan struct{}) {
	defer close(done)
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		var hasV2 bool
		if g2, ok := p.gateway.(qualifiedGatewayV2); ok && g2.NegotiatedCapabilitiesV2() != nil {
			hasV2 = true
		}
		if (hasV2 || p.gateway.NegotiatedCapabilities() != nil) && p.gateway.Ready(ctx) == nil {
			if r, err := p.buildRuntime(ctx); err == nil && r.Reads.RecoverV2Material(ctx) == nil {
				p.mu.Lock()
				p.reads.Attach(r.Reads.Provider, r.Reads.Authority)
				p.reads.AttachV2(r.Reads.V2Port, r.Reads.V2Store, r.Reads.Workspaces, r.Reads.Controllers, r.Reads.Provisioning, r.Reads.ProvisioningFile)
				r.Reads = p.reads
				var routes http.Handler
				if p.boundary != nil {
					features := r.Features(p.core)
					if p.config.Settings != nil {
						features.Settings = &api.SettingsHandler{Core: p.core, Service: p.config.Settings, ControllerAdopter: controllerAdoption(p.currentRuntime, p.config.FilePicker)}
					}
					features.Push = p.pushHandler
					features.Diagnostics = p.diagnostics
					routes, err = api.NewAuthenticatedRoutes(p.boundary, features)
				}
				if err == nil {
					err = r.Start(ctx)
				}
				if err == nil {
					p.runtime = r
					if routes != nil {
						p.routes = routes
					}
				}
				p.mu.Unlock()
				if err == nil {
					return
				}
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
func (p *productionLifecycle) buildRuntime(ctx context.Context) (*Runtime, error) {
	caps := p.gateway.NegotiatedCapabilities()
	inputRoot := filepath.Join(p.config.DataDirectory, "inputs")
	v2WriteRoot := filepath.Join(p.config.DataDirectory, "v2-writes")
	provFile := filepath.Join(p.config.DataDirectory, "provisioning-input.json")
	if err := privateDirectory(inputRoot); err != nil {
		return nil, err
	}
	if err := privateDirectory(v2WriteRoot); err != nil {
		return nil, err
	}
	g2, _ := p.gateway.(qualifiedGatewayV2)
	if g2 != nil && g2.NegotiatedCapabilitiesV2() != nil {
		capsV2 := g2.NegotiatedCapabilitiesV2()
		carriers, err := controller.NewV2(ctx, p.store, p.config.ProviderHome, p.config.WorkspaceRoots, capsV2)
		if err != nil {
			return nil, err
		}
		p.gateway.SetCarrierValidator(carriers.ValidateRPC)
		cfg := RuntimeConfig{
			Port:             p.gateway,
			V2Port:           g2.V2(),
			V2Caps:           capsV2,
			V2WriteRoot:      v2WriteRoot,
			ProvisioningFile: provFile,
			Picker:           p.config.DirectoryPicker,
			Carriers:         carriers,
			Roots:            p.config.WorkspaceRoots,
			Policies:         p.config.Policies,
			InputRoot:        inputRoot,
		}
		if p.config.Settings != nil {
			cfg.Provisioning = p.config.Settings.SelectProvisioning
			cfg.ApprovedPolicies = p.config.Settings.ApprovedPolicies
		}
		return NewRuntimeV2(p.store, cfg, capsV2)
	}
	carriers, err := controller.New(ctx, p.store, p.config.ProviderHome, p.config.WorkspaceRoots, caps)
	if err != nil {
		return nil, err
	}
	p.gateway.SetCarrierValidator(carriers.ValidateRPC)
	cfg := RuntimeConfig{
		Port:             p.gateway,
		V2WriteRoot:      v2WriteRoot,
		ProvisioningFile: provFile,
		Picker:           p.config.DirectoryPicker,
		Carriers:         carriers,
		Roots:            p.config.WorkspaceRoots,
		Policies:         p.config.Policies,
		InputRoot:        inputRoot,
	}
	if p.config.Settings != nil {
		cfg.Provisioning = p.config.Settings.SelectProvisioning
		cfg.ApprovedPolicies = p.config.Settings.ApprovedPolicies
	}
	return NewRuntimeV1(p.store, cfg, caps)
}
func (p *productionLifecycle) Stop(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	p.mu.Lock()
	stop, done := p.cancel, p.done
	p.mu.Unlock()
	if stop != nil {
		stop()
		select {
		case <-done:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	var err error
	if p.reads != nil {
		if err = p.reads.Stop(ctx); err != nil {
			return err
		}
	}
	if err = p.gateway.Stop(ctx); err != nil {
		return err
	}
	p.mu.Lock()
	p.cancel, p.runtime = nil, nil
	p.mu.Unlock()
	return nil
}

// productionAssembly is shared by ordinary desktop and headless startup. The
// explicit injected assembly remains available for fixture-qualified composition.
func productionAssembly(ctx context.Context, store *storage.Store, config Config) (Assembly, error) {
	roots, err := store.Presentation().WorkspaceRoots(ctx)
	if err != nil {
		return Assembly{}, err
	}
	roots = append(roots, config.WorkspaceRoots...)
	var stderr func() io.WriteCloser
	if config.logger != nil {
		stderr = config.logger.Stderr
	}
	g := gateway.New(gateway.Config{Executable: config.DolgoraeExecutable, Home: config.ProviderHome, DevelopmentCandidate: config.DevelopmentCandidate, WorkspaceRoots: roots, Stderr: stderr})
	assembled, err := assembleGateway(store, config, g)
	if err == nil {
		assembled.production.startGateway = true
	}
	return assembled, err
}

func newReadEngine(store *storage.Store, config Config, ready func(context.Context) error) (*engine.Engine, error) {
	retention, err := config.SettingsEffective.ConversationRetention()
	if err != nil {
		return nil, err
	}
	reads := engine.New(store.Engine(), nil, nil, ready)
	if err := reads.SetConversationRetention(retention); err != nil {
		return nil, err
	}
	return reads, nil
}

func assembleGateway(store *storage.Store, config Config, g *gateway.Gateway) (Assembly, error) {
	reads, err := newReadEngine(store, config, g.Ready)
	if err != nil {
		return Assembly{}, err
	}
	lifetime := &productionLifecycle{gateway: g, store: store, config: config, reads: reads}
	return Assembly{Provider: lifetime, Lifecycle: lifetime, Features: lifetime.Features, production: lifetime, gateway: g}, nil
}

var _ app.LifecyclePort = (*productionLifecycle)(nil)
var _ app.ProviderPort = (*productionLifecycle)(nil)
