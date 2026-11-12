package host

import (
	"context"
	"sync"

	publicv1 "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v1"
	publicv2 "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"github.com/rootkernel/gul/contract/port"
	"github.com/rootkernel/gul/internal/app"
	"github.com/rootkernel/gul/internal/controller"
	session "github.com/rootkernel/gul/internal/controller/model"
	"github.com/rootkernel/gul/internal/delivery/api"
	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/files"
	"github.com/rootkernel/gul/internal/provider"
	"github.com/rootkernel/gul/internal/storage"
	"github.com/rootkernel/gul/internal/workspace"
	workspaceprovider "github.com/rootkernel/gul/internal/workspace/contractprovider"
)

type qualifiedGateway interface {
	port.PublicContractPort
	app.ProviderPort
	app.ProviderDiagnostics
	app.LifecyclePort
	NegotiatedCapabilities() *publicv1.GetCapabilitiesResponse
	SetCarrierValidator(func(context.Context, string, *publicv1.ControllerCarrierRef, *publicv1.StartRunRequest) error)
}
type qualifiedGatewayV2 interface {
	NegotiatedCapabilitiesV2() *publicv2.GetCapabilitiesResponse
	V2() provider.PublicV2Port
}

// RuntimeConfig supplies already selected, checked ports. It performs no
// executable discovery, transport selection or fallback.
type RuntimeConfig struct {
	Port             port.PublicContractPort
	V2Port           provider.PublicV2Port
	V2Caps           *publicv2.GetCapabilitiesResponse
	V2WriteRoot      string
	Provisioning     engine.ProvisioningSelector
	ProvisioningFile string
	Picker           workspace.Picker
	ApprovedPolicies func() []string
	Carriers         session.CarrierResolver
	Roots            []string
	Policies         []string
	InputRoot        string
}

// Private replay and images must not become browsable workspace content.
func privateMaterialRoots(c RuntimeConfig) error {
	for _, private := range []string{c.V2WriteRoot, c.InputRoot} {
		if private == "" {
			continue
		}
		for _, root := range c.Roots {
			if privateDirectoriesOverlap(root, private) {
				return provider.ErrInvalid
			}
		}
	}
	return nil
}

// Runtime assembles one modern engine with local workspace and controller
// services. The host retains the engine across initial provider absence.
type Runtime struct {
	store       *storage.Store
	config      RuntimeConfig
	Reads       *engine.Engine
	Workspaces  *workspace.Service
	Controllers *controller.Store
	inputImages *files.SubmitImages
	syncMu      sync.Mutex
}

// NewRuntimeV1 retains the explicitly injected frozen-provider read fixture.
// It supplies no browser-v1 service or modern mutation authority.
func NewRuntimeV1(store *storage.Store, c RuntimeConfig, caps *publicv1.GetCapabilitiesResponse) (*Runtime, error) {
	if store == nil || c.Port == nil || c.Carriers == nil {
		return nil, provider.ErrUnavailable
	}
	if err := provider.ValidateCapabilitiesV1(caps); err != nil {
		return nil, err
	}
	if err := privateMaterialRoots(c); err != nil {
		return nil, err
	}
	reader, err := provider.New(c.Port, caps)
	if err != nil {
		return nil, err
	}
	r := &Runtime{store: store, config: c}
	r.Controllers, _ = c.Carriers.(*controller.Store)
	r.Workspaces = workspace.NewService(workspaceprovider.ContractProvider{Port: c.Port}, store.Presentation(), c.Picker, c.Roots)
	if err := r.Workspaces.RootConfigurationError(); err != nil {
		return nil, err
	}
	r.inputImages = &files.SubmitImages{Root: c.InputRoot, Files: files.NewService(store.Presentation())}
	r.Reads = engine.New(store.Engine(), retainReadProvider(reader, r.inputImages), readAuthority{r}, r.Ready)
	return r, nil
}

func NewRuntimeV2(store *storage.Store, c RuntimeConfig, caps *publicv2.GetCapabilitiesResponse) (*Runtime, error) {
	if store == nil || c.V2Port == nil || c.Carriers == nil {
		return nil, provider.ErrUnavailable
	}
	if err := privateMaterialRoots(c); err != nil {
		return nil, err
	}
	reader, err := provider.NewV2(c.V2Port, caps)
	if err != nil {
		return nil, err
	}
	if c.V2Caps == nil {
		c.V2Caps = caps
	}
	r := &Runtime{store: store, config: c}
	r.Controllers, _ = c.Carriers.(*controller.Store)
	r.Workspaces = workspace.NewService(v2WorkspaceProvider{Port: c.V2Port}, store.Presentation(), c.Picker, c.Roots)
	if err := r.Workspaces.RootConfigurationError(); err != nil {
		return nil, err
	}
	r.inputImages = &files.SubmitImages{Root: c.InputRoot, Files: files.NewService(store.Presentation())}
	r.Reads = engine.New(store.Engine(), retainReadProvider(reader, r.inputImages), readAuthority{r}, r.Ready)
	r.Reads.AttachV2(c.V2Port, engine.V2WriteStore{Root: c.V2WriteRoot}, r.Workspaces,
		v2ControllerAdapter{store: store, controllers: r.Controllers, carriers: c.Carriers, policies: c.Policies, approvedPolicies: c.ApprovedPolicies}, c.Provisioning, c.ProvisioningFile)
	return r, nil
}

func (r *Runtime) Features(core *app.Core) api.FeatureHandlers {
	return api.FeatureHandlers{
		Reads: &api.ReadHandler{Core: core, Engine: r.Reads},
		Workspace: &api.WorkspaceHandler{Core: core, Workspaces: r.Workspaces, Metadata: workspace.NewMetadata(r.store.Presentation()), ValidateRoots: func(roots []string) error {
			c := r.config
			c.Roots = roots
			return privateMaterialRoots(c)
		}},
		Files:       &api.FileHandler{Core: core, Files: files.NewService(r.store.Presentation())},
		Diagnostics: &api.DiagnosticsHandler{Core: core, Store: r.store},
	}
}
func (r *Runtime) Ready(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if gate, ok := r.config.Port.(app.ProviderPort); ok {
		return gate.Ready(ctx)
	}
	return nil
}
func (r *Runtime) Start(ctx context.Context) error { return r.Reads.Start(ctx) }
func (r *Runtime) Stop(ctx context.Context) error  { return r.Reads.Stop(ctx) }

func (r *Runtime) AdoptController(ctx context.Context, subject, id, key string) error {
	if r == nil || r.config.V2Port == nil || r.config.V2Caps == nil {
		return session.ErrCarrierUnavailable
	}
	return r.adoptControllerV2(ctx, subject, id, key)
}
