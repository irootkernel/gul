// Package composition assembles checked runtime adapters through explicit host injection.
// It never selects a transport, fixture, executable, or credential fallback.
package composition

import (
	"context"
	"errors"
	"sync"
	"time"

	publicv1 "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v1"
	publicv2 "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"github.com/rootkernel/gul/contract/port"
	"github.com/rootkernel/gul/internal/action"
	actionprovider "github.com/rootkernel/gul/internal/action/contractprovider"
	"github.com/rootkernel/gul/internal/app"
	"github.com/rootkernel/gul/internal/controller"
	"github.com/rootkernel/gul/internal/delivery/api"
	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/files"
	"github.com/rootkernel/gul/internal/history"
	historyprovider "github.com/rootkernel/gul/internal/history/contractprovider"
	"github.com/rootkernel/gul/internal/interaction"
	interactionprovider "github.com/rootkernel/gul/internal/interaction/contractprovider"
	"github.com/rootkernel/gul/internal/interrupt"
	"github.com/rootkernel/gul/internal/launch"
	launchprovider "github.com/rootkernel/gul/internal/launch/contractprovider"
	"github.com/rootkernel/gul/internal/mutation"
	mutationprovider "github.com/rootkernel/gul/internal/mutation/contractprovider"
	"github.com/rootkernel/gul/internal/observation"
	observationprovider "github.com/rootkernel/gul/internal/observation/contractprovider"
	"github.com/rootkernel/gul/internal/presentation"
	"github.com/rootkernel/gul/internal/provider"
	"github.com/rootkernel/gul/internal/reconnect"
	reconnectprovider "github.com/rootkernel/gul/internal/reconnect/contractprovider"
	"github.com/rootkernel/gul/internal/replay"
	"github.com/rootkernel/gul/internal/session"
	sessionprovider "github.com/rootkernel/gul/internal/session/contractprovider"
	"github.com/rootkernel/gul/internal/sessionclose"
	"github.com/rootkernel/gul/internal/storage"
	"github.com/rootkernel/gul/internal/submit"
	"github.com/rootkernel/gul/internal/workspace"
	workspaceprovider "github.com/rootkernel/gul/internal/workspace/contractprovider"
)

const providerID = "dolgorae"

// QualifiedGateway exposes host lifecycle and accepted transport capabilities.
// The host does not import the generated provider contract directly.
type QualifiedGateway interface {
	port.PublicContractPort
	app.ProviderPort
	app.ProviderDiagnostics
	app.LifecyclePort
	NegotiatedCapabilities() *publicv1.GetCapabilitiesResponse
	SetCarrierValidator(func(context.Context, string, *publicv1.ControllerCarrierRef, *publicv1.StartRunRequest) error)
}

// QualifiedGatewayV2 exposes public.v2 transport capabilities when negotiated.
type QualifiedGatewayV2 interface {
	NegotiatedCapabilitiesV2() *publicv2.GetCapabilitiesResponse
	V2() provider.PublicV2Port
}

type Config struct {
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
	ReplayRoot       string
	InputRoot        string
}

type Runtime struct {
	store                *storage.Store
	Reads                *engine.Engine
	config               Config
	Workspaces           *workspace.Service
	Sessions             *session.Service
	Controllers          *controller.Store
	actions              *action.Service
	history              *history.Service
	interactions         *interaction.Service
	close                *sessionclose.Service
	submissions          *submit.Service
	interrupts           *interrupt.Service
	mutations            *mutation.SubmitService
	starts               *mutation.StartService
	launch               *launch.Service
	createMu             sync.Mutex
	inputImages          *files.SubmitImages
	creationPurgeBlocked bool
	raw                  *actionprovider.Provider
	refresh              *sessionclose.AggregateRefresher
	observer             *interaction.Observer
	reconnect            *reconnect.Service
	probe                reconnectprovider.ContractProbe
	mu                   sync.Mutex
	syncMu               sync.Mutex
	cancel               context.CancelFunc
	done                 chan struct{}
	lifetime             context.Context
	providerReady        bool
}

func New(ctx context.Context, store *storage.Store, c Config) (*Runtime, error) {
	if store == nil || c.Port == nil || c.Carriers == nil {
		return nil, reconnect.ErrUnavailable
	}
	probe := reconnectprovider.ContractProbe{Port: c.Port}
	if err := probe.Check(ctx); err != nil {
		return nil, err
	}
	caps, err := c.Port.GetCapabilities(ctx, &publicv1.GetCapabilitiesRequest{MinimumProtocolVersion: 1, MaximumProtocolVersion: 1})
	if err != nil {
		return nil, err
	}
	return NewQualified(store, c, caps)
}

// NewQualified assembles services from an accepted handshake without another
// network startup gate. Live probes continue to guard runtime operations.
func NewQualified(store *storage.Store, c Config, caps *publicv1.GetCapabilitiesResponse) (*Runtime, error) {
	if store == nil || c.Port == nil || c.Carriers == nil {
		return nil, reconnect.ErrUnavailable
	}
	if err := reconnectprovider.ValidateCapabilities(caps); err != nil {
		return nil, err
	}
	probe := reconnectprovider.ContractProbe{Port: c.Port}
	raw, err := actionprovider.New(c.Port, caps)
	if err != nil {
		return nil, err
	}
	hp, err := historyprovider.New(c.Port, caps)
	if err != nil {
		return nil, err
	}
	ip, err := interactionprovider.New(c.Port, caps)
	if err != nil {
		return nil, err
	}
	cp, err := actionprovider.NewSessionControl(c.Port)
	if err != nil {
		return nil, err
	}
	r := &Runtime{store: store, config: c, raw: raw, probe: probe, providerReady: true}
	r.Controllers, _ = c.Carriers.(*controller.Store)
	r.launch = launch.NewService(launchprovider.Provider{Port: c.Port}, c.Policies)
	if r.Controllers != nil && c.ReplayRoot != "" {
		r.starts = &mutation.StartService{Attempts: store.Attempts(), Replay: replay.Store{Root: c.ReplayRoot}, Resolver: r, Provider: mutationprovider.StartProvider{Port: c.Port}, Gate: r.startReady}
	}
	local := store.Presentation()
	r.Workspaces = workspace.NewService(workspaceprovider.ContractProvider{Port: c.Port}, local, c.Picker, c.Roots)
	if err = r.Workspaces.RootConfigurationError(); err != nil {
		return nil, err
	}
	r.Sessions = session.NewService(r.Workspaces, local, sessionprovider.Provider{Port: c.Port}, c.Carriers)
	r.refresh = &sessionclose.AggregateRefresher{Cache: store.CloseRefresh(), Sessions: r.Sessions, Writer: raw, Interactions: ip, History: hp}
	r.observer = &interaction.Observer{Live: observation.NewManager(store.Observation(), observationprovider.Provider{Port: c.Port}, r)}
	r.reconnect = &reconnect.Service{Compatibility: probe, Snapshots: raw, Invalidator: store, Notifier: store, Converger: store.Actions(providerID), Refresher: r.refresh}
	r.actions = &action.Service{Repository: store.Actions(providerID), Workspaces: r.Workspaces, Carriers: c.Carriers, Provider: retainedActionProvider{Provider: raw, runtime: r}, Attempts: store.WriterAttempts(), Gate: r.readReady}
	r.history = history.New(local, r.Workspaces, c.Carriers, hp)
	r.interactions = &interaction.Service{Actions: r.actions, Repository: local, Workspaces: r.Workspaces, Carriers: c.Carriers, Provider: ip, Attempts: store.InteractionAttempts()}
	r.observer.Poll = &interaction.Poller{Service: r.interactions, Notify: store.Observation()}
	r.close = &sessionclose.Service{Repository: store.SessionClose(), Actions: r.actions, Sessions: r.Sessions, Provider: cp, Refresh: r.refresh}
	r.mutations = &mutation.SubmitService{Attempts: store.Attempts(), Provider: mutationprovider.SubmitProvider{Port: c.Port, Bindings: r}, Gate: r.runReady}
	r.inputImages = &files.SubmitImages{Root: c.InputRoot, Files: files.NewService(local)}
	r.submissions = &submit.Service{Actions: r.actions, Dispatcher: mutationprovider.TextDispatcher{Service: r.mutations, Images: r.inputImages, Port: c.Port, Profiles: launchprovider.Provider{Port: c.Port}}}
	r.interrupts = &interrupt.Service{Actions: r.actions, Repository: store.InterruptAttempts(), Provider: raw, Timeline: hp}
	readProvider, err := provider.New(c.Port, caps)
	if err != nil {
		return nil, err
	}
	var reader provider.Reader = readProvider
	if c.V2Port != nil && c.V2Caps != nil {
		v2Reader, err := provider.NewV2(c.V2Port, c.V2Caps)
		if err != nil {
			return nil, err
		}
		reader = v2Reader
	}
	r.Reads = engine.New(store.Engine(), retainReadProvider(reader, r.inputImages), readAuthority{r}, r.Ready)
	if c.V2Port != nil {
		r.Reads.AttachV2(c.V2Port, engine.V2WriteStore{Root: c.V2WriteRoot}, r.Workspaces, v2ControllerAdapter{store: store, controllers: r.Controllers, carriers: c.Carriers, policies: c.Policies, approvedPolicies: c.ApprovedPolicies}, c.Provisioning, c.ProvisioningFile)
	}
	return r, nil
}

// NewQualifiedV2 assembles the public.v2 runtime from an accepted v2 handshake.
func NewQualifiedV2(store *storage.Store, c Config, caps *publicv2.GetCapabilitiesResponse) (*Runtime, error) {
	if store == nil || c.V2Port == nil || c.Carriers == nil {
		return nil, reconnect.ErrUnavailable
	}
	v2Reader, err := provider.NewV2(c.V2Port, caps)
	if err != nil {
		return nil, err
	}
	if c.V2Caps == nil && caps != nil {
		c.V2Caps = caps
	}
	r := &Runtime{store: store, config: c, providerReady: true}
	r.Controllers, _ = c.Carriers.(*controller.Store)
	local := store.Presentation()
	r.Workspaces = workspace.NewService(v2WorkspaceProvider{Port: c.V2Port}, local, c.Picker, c.Roots)
	if err = r.Workspaces.RootConfigurationError(); err != nil {
		return nil, err
	}
	r.inputImages = &files.SubmitImages{Root: c.InputRoot, Files: files.NewService(local)}
	r.Reads = engine.New(store.Engine(), retainReadProvider(v2Reader, r.inputImages), readAuthority{r}, r.Ready)
	r.Reads.AttachV2(c.V2Port, engine.V2WriteStore{Root: c.V2WriteRoot}, r.Workspaces, v2ControllerAdapter{store: store, controllers: r.Controllers, carriers: c.Carriers, policies: c.Policies, approvedPolicies: c.ApprovedPolicies}, c.Provisioning, c.ProvisioningFile)
	return r, nil
}

func (r *Runtime) Features(core *app.Core) api.FeatureHandlers {
	metadata := presentation.NewService(r.store.Presentation())
	return api.FeatureHandlers{
		Reads:     &api.ReadHandler{Core: core, Engine: r.Reads},
		Runtime:   &api.RuntimeHandler{Core: core, Launch: r.launch},
		Workspace: &api.WorkspaceHandler{Core: core, Workspaces: r.Workspaces, Presentation: metadata},
		Direct:    &api.DirectPresentationHandler{Core: core, Presentation: metadata, Sessions: r.Sessions, History: r.history, Close: r.close, Submissions: r.submissions, Interrupts: r.interrupts, Creator: r, WakeReads: r.Reads.Wake},
		Artifact:  &api.ArtifactHandler{Core: core, History: r.history}, Interaction: &api.InteractionHandler{Core: core, Interactions: r.interactions}, Writer: &api.WriterHandler{Core: core, Actions: r.actions},
		Files: &api.FileHandler{Core: core, Files: files.NewService(r.store.Presentation())}, Events: &api.ClientEventHandler{Core: core, Events: r.store.Observation(), FocusReads: r.Reads.Focus}, Diagnostics: &api.DiagnosticsHandler{Core: core},
	}
}
func (r *Runtime) Ready(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if provider, ok := r.config.Port.(app.ProviderPort); ok {
		return provider.Ready(ctx)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.providerReady {
		return reconnect.ErrUnavailable
	}
	return nil
}

// Start scopes every stream, poller and retry to the host rather than a request.
// Provider loss leaves the authenticated local host running with closed gates.
func (r *Runtime) Start(ctx context.Context) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cancel != nil {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if r.starts != nil {
		if err := r.starts.Purge(ctx); err != nil {
			return err
		}
	}
	if r.Reads != nil {
		if err := r.Reads.Start(ctx); err != nil {
			return err
		}
	}
	r.lifetime, r.cancel = context.WithCancel(context.Background())
	r.done = make(chan struct{})
	if r.reconnect != nil {
		r.reconnect.Observer = readObserver{r.Reads}
	}
	go r.run(r.lifetime, r.done)
	return nil
}
func (r *Runtime) Stop(ctx context.Context) error {
	r.mu.Lock()
	cancel, done := r.cancel, r.done
	r.mu.Unlock()
	if cancel == nil {
		return nil
	}
	cancel()
	if r.Reads != nil {
		if err := r.Reads.Stop(ctx); err != nil {
			return err
		}
	}
	select {
	case <-done:
	case <-ctx.Done():
		return ctx.Err()
	}
	r.mu.Lock()
	r.cancel = nil
	r.mu.Unlock()
	return nil
}
func (r *Runtime) run(ctx context.Context, done chan struct{}) {
	defer close(done)
	if r.mutations != nil {
		defer r.mutations.DropProcessMemory()
	}
	if r.observer != nil {
		defer r.observer.Close()
	}
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	nextPurge := time.Now().Add(mutation.PurgeInterval)
	for {
		if r.starts != nil && !time.Now().Before(nextPurge) {
			err := r.starts.Purge(ctx)
			r.mu.Lock()
			r.creationPurgeBlocked = err != nil
			r.mu.Unlock()
			nextPurge = time.Now().Add(mutation.PurgeInterval)
			if err != nil {
				nextPurge = time.Now().Add(time.Minute)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// Synchronize reconstructs authority and refreshes projections without replaying mutations.
func (r *Runtime) Synchronize(ctx context.Context) error {
	r.syncMu.Lock()
	defer r.syncMu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	bindings, err := r.store.Presentation().BoundSessions(ctx)
	if err != nil {
		return err
	}
	var bounds []action.Bound
	for _, binding := range bindings {
		w, e := r.store.Presentation().Attachment(ctx, binding.SubjectID, binding.WorkspaceID)
		if e != nil {
			return e
		}
		carrier, e := r.config.Carriers.Resolve(ctx, binding.SubjectID, binding.ControllerBindingID)
		if e != nil {
			return e
		}
		bounds = append(bounds, action.Bound{Binding: binding, Workspace: w, Carrier: carrier})
	}
	if err = r.probe.Check(ctx); err != nil {
		r.mu.Lock()
		r.providerReady = false
		r.mu.Unlock()
		return errors.Join(err, r.disconnect(ctx, bounds))
	}
	r.mu.Lock()
	r.providerReady = true
	r.mu.Unlock()
	var needsRecovery bool
	for _, b := range bounds {
		if _, err = r.Workspaces.Revalidate(ctx, b.Binding.SubjectID, b.Binding.WorkspaceID); err != nil {
			return errors.Join(err, r.disconnect(ctx, bounds))
		}
		if !r.reconnect.Ready(b.Binding.SubjectID, b.Binding.ID) {
			needsRecovery = true
			continue
		}
		observedAfter := time.Now()
		input, e := r.raw.Read(ctx, b)
		if e != nil {
			return errors.Join(e, r.disconnect(ctx, bounds))
		}
		ready, e := r.store.Actions(providerID).Converge(ctx, b, input)
		if e != nil {
			return e
		}
		if !ready {
			if e = r.refresh.Refresh(ctx, b, input.Run); e != nil {
				return e
			}
			observedAfter = time.Now()
			input, e = r.raw.Read(ctx, b)
			if e != nil {
				return e
			}
			ready, e = r.store.Actions(providerID).Converge(ctx, b, input)
			if e != nil {
				return e
			}
			if !ready {
				return reconnect.ErrUnavailable
			}
		}
		if input.Run.Lifecycle == action.Closed || input.Run.Lifecycle == action.StartFailed {
			r.inputImages.ReleaseRun(b.Binding.RunID, true, observedAfter)
			continue
		}
		if input.Run.ActiveTurn == action.Missing && input.Run.Lifecycle == action.Idle {
			r.inputImages.ReleaseRun(b.Binding.RunID, false, observedAfter)
		}
	}
	if needsRecovery {
		return r.reconnect.Recover(ctx, bounds)
	}
	return nil
}

// Disconnect once per loss; a failed durable invalidation is retried.
func (r *Runtime) disconnect(ctx context.Context, bounds []action.Bound) error {
	var changed []action.Bound
	for _, b := range bounds {
		status := r.reconnect.State(b.Binding.SubjectID, b.Binding.ID)
		if status.Connection != "disconnected" || status.Blocker != "provider" {
			changed = append(changed, b)
		}
	}
	if len(changed) == 0 {
		return nil
	}
	return r.reconnect.Disconnect(ctx, changed)
}

// Refresh is the observation bridge. Raw reads avoid the gate it helps open.
func (r *Runtime) Refresh(ctx context.Context, b observation.Binding, _ observation.Refresh, floor observation.Stamp) error {
	bound, err := r.bound(ctx, b.SubjectID, b.SessionID)
	if err != nil {
		return err
	}
	if bound.Binding.RunID != b.RunID || bound.Workspace.ProviderID != b.WorkspaceID || bound.Workspace.CanonicalRoot != b.AbsoluteRoot {
		return action.ErrAuthority
	}
	input, err := r.raw.Read(ctx, bound)
	if err != nil {
		return err
	}
	if !input.Run.Stamp.Covers(floor) {
		return observation.ErrRefresh
	}
	if err = r.refresh.Refresh(ctx, bound, input.Run); err != nil {
		return err
	}
	return nil
}
func (r *Runtime) bound(ctx context.Context, subject, id string) (action.Bound, error) {
	b, err := r.store.Presentation().Binding(ctx, subject, id)
	if err != nil {
		return action.Bound{}, err
	}
	w, err := r.Workspaces.Revalidate(ctx, subject, b.WorkspaceID)
	if err != nil {
		return action.Bound{}, err
	}
	c, err := r.config.Carriers.Resolve(ctx, subject, b.ControllerBindingID)
	if err != nil {
		return action.Bound{}, err
	}
	return action.Bound{Binding: b, Workspace: w, Carrier: c}, nil
}
func (r *Runtime) runReady(ctx context.Context, subject, run string) bool {
	b, err := r.store.Presentation().BindingByRun(ctx, subject, run)
	return err == nil && r.readReady(subject, b.ID)
}
func (r *Runtime) Resolve(ctx context.Context, subject, run, binding, controller string) (string, string, string, uint64, error) {
	b, err := r.store.Presentation().BindingByRun(ctx, subject, run)
	if err != nil {
		return "", "", "", 0, err
	}
	if b.ControllerBindingID != binding {
		return "", "", "", 0, action.ErrAuthority
	}
	bound, err := r.bound(ctx, subject, b.ID)
	if err != nil {
		return "", "", "", 0, err
	}
	if bound.Carrier.ControllerID != controller {
		return "", "", "", 0, action.ErrAuthority
	}
	return bound.Workspace.CanonicalRoot, bound.Workspace.ProviderID, bound.Carrier.AbsolutePath, bound.Carrier.Generation, nil
}

func (r *Runtime) ReconnectState(subject, id string) reconnect.Status {
	if r.readReady(subject, id) {
		return reconnect.Status{Connection: "connected", Ready: true}
	}
	return r.reconnect.State(subject, id)
}
