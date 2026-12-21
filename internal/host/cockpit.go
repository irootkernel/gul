package host

import (
	"context"
	"errors"
	"net"
	"os"
	"reflect"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rootkernel/gul/internal/auth"
	"github.com/rootkernel/gul/internal/cockpit/anchors"
	"github.com/rootkernel/gul/internal/cockpit/clirunner"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/fanin"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	settingsconfig "github.com/rootkernel/gul/internal/config"
	"github.com/rootkernel/gul/internal/domain"
	"github.com/rootkernel/gul/internal/settings"
	"github.com/rootkernel/gul/internal/workspace"
)

// CockpitService is a host-owned contract binding. Browser registration
// controls selection and exposure; these policies come from reviewed pins.
type CockpitService struct {
	PrincipalService
	TargetPath string
	Connect    func(context.Context, domain.ToolRegistration, serviceclient.Endpoint) (*serviceclient.Client, error)
	Policies   map[string]router.Policy
	Events     map[contracts.EventSource]CockpitEvent
}

type cockpitRegistration struct {
	mu                sync.Mutex
	configured        domain.ToolRegistration
	generation        uint64
	registrationEpoch atomic.Uint64
	replacing         uint64
	targetPath        string
	target            os.FileInfo
	service           *serviceclient.Client
	cli               *clirunner.Tool
	err               error
}

type cockpitRegistry struct {
	store          *settingsconfig.Store
	workspaces     *workspace.Service
	principals     principalTools
	services       map[domain.ToolID]CockpitService
	cli            *clirunner.Runner
	registered     map[domain.ToolID]*cockpitRegistration
	events         *fanin.Broker
	mulgae         *mulgaeReads
	correlation    *cockpitCorrelation
	inventoryMu    sync.Mutex
	inventories    map[inventoryKey]cachedInventory
	inventoryOrder []inventoryKey
	workspaceRefs  *workspaceRefIndex
}

func newCockpitRegistry(store *settingsconfig.Store, workspaces *workspace.Service, principals principalTools, services map[domain.ToolID]CockpitService, clock fanin.Clock) *cockpitRegistry {
	var now func() time.Time
	if clock != nil {
		now = clock.Now
	}
	r := &cockpitRegistry{store: store, workspaces: workspaces, principals: principals, services: services,
		cli: clirunner.New(), inventories: make(map[inventoryKey]cachedInventory), registered: make(map[domain.ToolID]*cockpitRegistration),
		mulgae: newMulgaeReads(now)}
	for _, tool := range domain.ToolIDs() {
		if tool != domain.ToolDolgorae {
			r.registered[tool] = new(cockpitRegistration)
		}
	}
	r.events = fanin.New(r.sources, clock)
	r.correlation = newCockpitCorrelation(r, now)
	r.events.SetOnResync(r.correlation.onWatchResync)
	r.events.SetOnObservation(r.correlation.observeFanin)
	r.workspaceRefs = newWorkspaceRefIndex(r)
	return r
}

func (r *cockpitRegistry) binding(reg domain.ToolRegistration) (CockpitService, bool, error) {
	binding, found := r.services[reg.ID]
	if reg.ID != domain.ToolHaeryong && reg.ID != domain.ToolHaepari && reg.ID != domain.ToolSorage {
		return binding, found, nil
	}
	if !found {
		var err error
		switch reg.ID {
		case domain.ToolHaeryong:
			binding, err = haeryongService(reg)
		case domain.ToolHaepari:
			binding, err = haepariService(reg)
		case domain.ToolSorage:
			binding, err = sorageService(reg)
		}
		if err != nil {
			return CockpitService{}, false, err
		}
	}
	entry := r.registered[reg.ID]
	epoch := entry.registrationEpoch.Load()
	binding.Registration.Endpoint.Current = func() bool {
		if entry.registrationEpoch.Load() != epoch {
			return false
		}
		record, err := r.store.Get()
		return err == nil && reflect.DeepEqual(record.Tools[reg.ID], reg) && entry.registrationEpoch.Load() == epoch
	}
	return binding, true, nil
}

func (r *cockpitRegistry) health(ctx context.Context, reg domain.ToolRegistration, target workspace.Attachment, metadata domain.ToolHealth) settings.ToolHealthObservation {
	entry := r.registered[reg.ID]
	if entry == nil {
		return settings.ToolHealthObservation{Health: domain.ToolUnavailable}
	}
	if reg.ID == domain.ToolHaeryong && reg.Enabled && r.services[reg.ID].Registration.Tool.ID == "" &&
		reg.Pin.Value != contracts.HaeryongSchemaPin {
		return settings.ToolHealthObservation{Health: domain.ToolIncompatible}
	}
	if reg.ID == domain.ToolSorage && reg.Enabled && r.services[reg.ID].Registration.Tool.ID == "" &&
		reg.Pin.Value != contracts.SorageContractPin {
		return settings.ToolHealthObservation{Health: domain.ToolIncompatible}
	}
	var bumped bool
	if reg.ID == domain.ToolMulgae {
		// Runs after the unlock below: the store lock is a leaf.
		defer func() {
			if bumped {
				r.mulgae.purge()
			}
		}()
	}
	entry.mu.Lock()
	defer entry.mu.Unlock()
	if metadata != domain.ToolRegistered {
		if reflect.DeepEqual(entry.configured, reg) {
			entry.clear()
			if metadata == domain.ToolAbsent && reg.CLI != nil && entry.target != nil {
				return settings.ToolHealthObservation{Health: domain.ToolUnavailable}
			}
		}
		return settings.ToolHealthObservation{Health: metadata}
	}
	binding, hasService, err := r.binding(reg)
	if errors.Is(err, contracts.ErrIncompatible) {
		return settings.ToolHealthObservation{Health: domain.ToolIncompatible}
	}
	if err != nil {
		return settings.ToolHealthObservation{Health: domain.ToolUnavailable}
	}
	loopback := hasService && binding.Registration.Endpoint.Transport == serviceclient.LoopbackCredential
	before := entry.generation
	service, cli, verifyErr := r.verifyLocked(ctx, entry, reg, binding, hasService, loopback)
	bumped = entry.generation != before
	incompatible := errors.Is(verifyErr, contracts.ErrIncompatible) || errors.Is(verifyErr, domain.ErrInvalidTool)
	if hasService && binding.Registration.Endpoint.Transport == serviceclient.UDS && (service != nil || incompatible) {
		// An unchanged socket inode can outlive its listener. Use a fresh
		// verified dial, so a pooled HTTP connection cannot mask the stop.
		conn, err := serviceclient.DialVerifiedUnix(ctx, &net.Dialer{Timeout: time.Second}, binding.Registration.Endpoint.SocketPath)
		if err != nil {
			if ctx.Err() == nil {
				entry.clear()
			}
			return settings.ToolHealthObservation{Health: domain.ToolUnavailable}
		}
		_ = conn.Close()
	}
	record, err := r.store.Get()
	if err != nil || !reflect.DeepEqual(record.Tools[reg.ID], reg) {
		return settings.ToolHealthObservation{Health: domain.ToolUnavailable}
	}
	if incompatible {
		var mismatch *contracts.PodwayPinMismatch
		if errors.As(verifyErr, &mismatch) {
			return settings.ToolHealthObservation{Health: domain.ToolIncompatible, ObservedContractManifestDigest: mismatch.ObservedDigest}
		}
		return settings.ToolHealthObservation{Health: domain.ToolIncompatible}
	}
	if verifyErr != nil {
		return settings.ToolHealthObservation{Health: domain.ToolUnavailable}
	}
	if cli != nil {
		resolved := clirunner.Target{WorkspaceID: target.ID, Root: target.CanonicalRoot}
		if router.WorktreeTools(reg.ID) && target.ID != "" {
			resolved, err = r.worktreeTarget(ctx, target, "")
			if err != nil {
				return settings.ToolHealthObservation{Health: domain.ToolUnavailable}
			}
		}
		health := cli.Health(resolved)
		pollingEnabled := reg.ID == domain.ToolSanho && cli.PollSafe() &&
			health != domain.ToolUnavailable && health != domain.ToolIncompatible
		return settings.ToolHealthObservation{Health: health, PollingEnabled: pollingEnabled}
	}
	return settings.ToolHealthObservation{Health: domain.ToolCompatible}
}

func (r *cockpitRegistry) resolve(ctx context.Context, tool domain.ToolID, id string, remote bool) (router.Target, error) {
	return r.resolveMode(ctx, tool, id, remote, false)
}

func (r *cockpitRegistry) resolveUsageSnapshot(_ context.Context, tool domain.ToolID, id string, remote bool) (router.Target, error) {
	entry := r.registered[domain.ToolGaebokchi]
	epoch := entry.registrationEpoch.Load()
	reg, err := r.scopedRegistration(tool, id, remote)
	if err != nil {
		return router.Target{}, err
	}
	info := cockpitTarget(reg.Locator.Path, false)
	if info == nil || !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 {
		return router.Target{}, serviceclient.ErrUnavailable
	}
	current := r.currentUsageRegistration(reg, entry, epoch, info)
	entry.mu.Lock()
	defer entry.mu.Unlock()
	if !current() {
		return router.Target{}, serviceclient.ErrUnavailable
	}
	target := router.Target{Registration: reg, CurrentRegistration: current}
	if reflect.DeepEqual(entry.configured, reg) && sameCockpitTarget(entry.target, info) && entry.err != nil {
		return target, entry.err
	}
	return target, nil
}

func (r *cockpitRegistry) currentUsageRegistration(reg domain.ToolRegistration, entry *cockpitRegistration, epoch uint64, info os.FileInfo) func() bool {
	return func() bool {
		current, err := r.store.Get()
		return err == nil && reflect.DeepEqual(current.Tools[reg.ID], reg) &&
			sameCockpitTarget(info, cockpitTarget(reg.Locator.Path, false)) && entry.registrationEpoch.Load() == epoch
	}
}

func (r *cockpitRegistry) resolveLibrary(ctx context.Context, tool domain.ToolID, id string, remote bool) (router.Target, error) {
	return r.resolveMode(ctx, tool, id, remote, true)
}

// resolveLibraryRenderProxy validates registration, workspace binding, live UDS
// peer identity, and durable session ownership for unauthenticated opaque-sandbox
// proxy requests using the principal identity bound when the render session opened.
func (r *cockpitRegistry) resolveLibraryRenderProxy(ctx context.Context, subjectID, principalRef, workspaceID string, remote bool) (router.Target, error) {
	var target router.Target
	reg, err := r.scopedRegistration(domain.ToolHaeryong, workspaceID, remote)
	if err != nil {
		return target, err
	}
	entry := r.registered[domain.ToolHaeryong]
	target.Registration = reg
	if workspaceID != "" {
		if r.workspaces == nil || subjectID == "" {
			return target, clirunner.ErrRemote
		}
		attachment, err := r.workspaces.VerifyLocalIdentity(ctx, subjectID, workspaceID)
		if errors.Is(err, workspace.ErrReattachRequired) {
			return target, errors.Join(clirunner.ErrRemote, err)
		}
		if err != nil {
			return target, err
		}
		target.Workspace = clirunner.Target{WorkspaceID: workspaceID, Root: attachment.CanonicalRoot}
	}
	binding, hasService, err := r.binding(reg)
	if err != nil {
		return target, err
	}
	entry.mu.Lock()
	before := entry.generation
	service, _, err := r.verifyLocked(ctx, entry, reg, binding, hasService, true)
	entry.mu.Unlock()
	_ = before
	if err != nil {
		return target, err
	}
	target.CurrentRegistration = func() bool {
		current, err := r.store.Get()
		return err == nil && reflect.DeepEqual(current.Tools[domain.ToolHaeryong], reg)
	}
	target.Service = service
	if service != nil && principalRef != "" {
		bound := binding.PrincipalService
		if repo, ok := r.principals.repo.(interface {
			OwnsPrincipalHandle(context.Context, string, auth.CleanupTarget, string) (bool, error)
		}); ok {
			clientTarget := bound.clientTarget(service)
			if clientTarget.InstanceID != "" {
				target.OwnsPrincipal = func(ctx context.Context, handle string) (bool, error) {
					return repo.OwnsPrincipalHandle(ctx, principalRef, clientTarget, handle)
				}
			}
		}
	}
	return target, nil
}

func (r *cockpitRegistry) resolveMode(ctx context.Context, tool domain.ToolID, id string, remote, fresh bool) (router.Target, error) {
	return r.resolveTarget(ctx, tool, id, "", remote, fresh)
}

func (r *cockpitRegistry) resolveWorktree(ctx context.Context, tool domain.ToolID, id string, ref anchors.Ref, remote bool) (router.Target, error) {
	if !router.WorktreeTools(tool) || id == "" {
		return router.Target{}, clirunner.ErrTarget
	}
	return r.resolveTarget(ctx, tool, id, ref, remote, false)
}

func (r *cockpitRegistry) scopedRegistration(tool domain.ToolID, id string, remote bool) (domain.ToolRegistration, error) {
	if r.store == nil || r.registered[tool] == nil {
		return domain.ToolRegistration{}, serviceclient.ErrUnavailable
	}
	record, err := r.store.Get()
	if err != nil {
		return domain.ToolRegistration{}, err
	}
	reg, ok := record.Tools[tool]
	if !ok || !reg.Enabled || remote && !reg.Remote ||
		len(reg.WorkspaceIDs) != 0 && !slices.Contains(reg.WorkspaceIDs, id) {
		return domain.ToolRegistration{}, clirunner.ErrRemote
	}
	return reg, nil
}

func (r *cockpitRegistry) resolveTarget(ctx context.Context, tool domain.ToolID, id string, ref anchors.Ref, remote, fresh bool) (router.Target, error) {
	var target router.Target
	var attached workspace.Attachment
	reg, err := r.scopedRegistration(tool, id, remote)
	if err != nil {
		return target, err
	}
	entry := r.registered[tool]
	target.Registration = reg
	if id != "" {
		if r.principals.sessions == nil || r.workspaces == nil {
			return target, clirunner.ErrRemote
		}
		session, err := r.principals.sessions.Current(ctx)
		if err != nil {
			return target, clirunner.ErrRemote
		}
		attachment, err := r.workspaces.VerifyLocalIdentity(ctx, session.SubjectID, id)
		if errors.Is(err, workspace.ErrReattachRequired) {
			return target, errors.Join(clirunner.ErrRemote, err)
		}
		if err != nil {
			return target, err
		}
		attached = attachment
		target.Workspace = clirunner.Target{WorkspaceID: id, Root: attachment.CanonicalRoot}
		if router.WorktreeTools(tool) {
			selected, err := r.worktreeTarget(ctx, attachment, ref)
			if err != nil {
				return target, err
			}
			if tool == domain.ToolSanho && ref == "" && selected.Root != attachment.CanonicalRoot {
				return target, router.ErrSanhoSubdirectory
			}
			target.Workspace = selected
		}
		target.CurrentWorkspace = func(ctx context.Context, subject string) bool {
			current, err := r.workspaces.VerifyLocalIdentity(ctx, subject, id)
			return err == nil && sameAttachment(current, attachment)
		}
	}
	binding, hasService, err := r.binding(reg)
	if err != nil {
		return target, err
	}
	var service *serviceclient.Client
	var cli *clirunner.Tool
	if tool == domain.ToolGaebokchi {
		epoch := entry.registrationEpoch.Load()
		info := cockpitTarget(reg.Locator.Path, false)
		target.CurrentRegistration = r.currentUsageRegistration(reg, entry, epoch, info)
	}
	if fresh {
		service, err = freshLibraryService(ctx, reg, binding)
	} else {
		service, cli, err = r.verify(ctx, entry, reg, binding, hasService)
	}
	if err != nil {
		return target, err
	}
	// A registration update may have raced discovery. Recheck the tool row
	// before handing old endpoint or exposure policy back to the router.
	latest, err := r.store.Get()
	if err != nil || !reflect.DeepEqual(latest.Tools[tool], reg) ||
		target.CurrentRegistration != nil && !target.CurrentRegistration() {
		if fresh && service != nil {
			service.CloseIdleConnections()
		}
		return target, serviceclient.ErrUnavailable
	}
	target.Service, target.Policies, target.CLI = service, binding.Policies, cli
	if tool == domain.ToolMulgae && cli != nil && id != "" {
		entry.mu.Lock()
		current, generation := entry.cli == cli, entry.generation
		epoch := entry.registrationEpoch.Load()
		entry.mu.Unlock()
		if !current {
			return target, serviceclient.ErrUnavailable
		}
		// Watch builds the same scope, so both ingress paths share floors.
		scope := newMulgaeScope(attached, epoch, generation)
		target.MulgaeRead = func(ctx context.Context, req clirunner.Request) (clirunner.Result, error) {
			return r.mulgae.Read(ctx, scope, req, mulgaeRunner(cli))
		}
	}
	if target.CurrentRegistration == nil {
		target.CurrentRegistration = func() bool {
			current, err := r.store.Get()
			return err == nil && reflect.DeepEqual(current.Tools[tool], reg)
		}
	}
	target.ObserveIncompatible = func() {
		entry.mu.Lock()
		// An in-flight response belongs only to the client that produced it.
		if entry.service == service && entry.cli == cli {
			entry.clear()
			entry.err = contracts.ErrIncompatible
		}
		entry.mu.Unlock()
		if tool == domain.ToolMulgae {
			r.mulgae.purge()
		}
		r.correlation.clearTool(tool)
	}
	if tool == domain.ToolSanho && r.events != nil {
		target.ObserveSanhoStatus = r.events.ResetSanhoMarker
	}
	if tool == domain.ToolHaeryong {
		target.RemoteAIEnabled = func() bool {
			current, err := r.store.Get()
			return err == nil && current.HaeryongRemoteAIEnabled && reflect.DeepEqual(current.Tools[tool], reg)
		}
		target.WatchLibrary = r.watchLibrary
	}
	if service != nil {
		bound := binding.PrincipalService
		if owns := r.principalOwner(bound.clientTarget(service)); owns != nil {
			target.OwnsPrincipal = func(ctx context.Context, handle string) (bool, error) {
				session, err := r.principals.sessions.Current(ctx)
				if err != nil {
					return false, err
				}
				return owns(ctx, fanin.Viewer{PrincipalRef: session.PrincipalRef}, handle), nil
			}
		}
		if repo, ok := r.principals.repo.(interface {
			ClosePrincipalHandle(context.Context, string, auth.CleanupTarget, string) error
		}); ok {
			target.ClosePrincipal = func(ctx context.Context, principal, handle string) error {
				return repo.ClosePrincipalHandle(ctx, principal, bound.clientTarget(service), handle)
			}
		}
		target.OpenPrincipal = func(ctx context.Context, op string, input serviceclient.Request, decode func(*serviceclient.Response) (string, error), publish func(string) error) error {
			return r.principals.openVerified(ctx, bound, service, op, input, decode, publish)
		}
	}
	return target, nil
}

func (r *cockpitRegistry) verify(ctx context.Context, entry *cockpitRegistration, reg domain.ToolRegistration, binding CockpitService, hasService bool) (*serviceclient.Client, *clirunner.Tool, error) {
	entry.mu.Lock()
	before := entry.generation
	service, cli, err := r.verifyLocked(ctx, entry, reg, binding, hasService, false)
	bumped := entry.generation != before
	entry.mu.Unlock()
	if bumped && reg.ID == domain.ToolMulgae {
		r.mulgae.purge()
	}
	return service, cli, err
}

func (r *cockpitRegistry) verifyLocked(ctx context.Context, entry *cockpitRegistration, reg domain.ToolRegistration, binding CockpitService, hasService, refreshLoopback bool) (*serviceclient.Client, *clirunner.Tool, error) {
	path := ""
	socketTarget := hasService
	switch {
	case hasService && binding.TargetPath != "":
		path = binding.TargetPath
		socketTarget = false
	case hasService:
		path = binding.Registration.Endpoint.SocketPath
	case reg.CLI != nil:
		path = reg.Locator.Path
	}
	target := cockpitTarget(path, socketTarget)
	sameTarget := entry.targetPath == path && sameCockpitTarget(entry.target, target)
	sameRegistration := sameTarget && reflect.DeepEqual(entry.configured, reg)
	cachedFailure := entry.err != nil && (reg.ID != domain.ToolGaebokchi || errors.Is(entry.err, contracts.ErrIncompatible))
	if !refreshLoopback && sameRegistration && (entry.service != nil || entry.cli != nil || cachedFailure) &&
		(entry.service == nil || entry.service.VerifyBinding() == nil) {
		return entry.service, entry.cli, entry.err
	}
	if !refreshLoopback && sameTarget && cachedFailure {
		previous := entry.configured
		previous.Remote, previous.WorkspaceIDs = reg.Remote, reg.WorkspaceIDs
		if reflect.DeepEqual(previous, reg) {
			return nil, nil, entry.err
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var service *serviceclient.Client
	var cli *clirunner.Tool
	var err error
	switch {
	case hasService:
		pinned := binding.Registration
		if pinned.Tool.ID != reg.ID || pinned.Tool.Locator != reg.Locator || pinned.Tool.Pin != reg.Pin {
			err = contracts.ErrIncompatible
		} else if binding.Connect != nil {
			service, err = binding.Connect(ctx, reg, pinned.Endpoint)
		} else {
			pinned.Tool = reg
			service, err = serviceclient.Connect(ctx, pinned)
		}
	case reg.CLI != nil:
		cli, err = r.cli.Register(ctx, reg)
	default:
		err = serviceclient.ErrUnavailable
	}
	if refreshLoopback && sameRegistration && service != nil && entry.service != nil &&
		entry.service.VerifyBinding() == nil && service.SameDiscovery(entry.service) {
		// A fresh connection checked reachability, credentials and both pins.
		// Keep active event sources when discovery is unchanged.
		service.CloseIdleConnections()
		return entry.service, nil, nil
	}
	entry.clear()
	entry.generation++
	entry.configured, entry.targetPath, entry.target = reg, path, target
	if !sameCockpitTarget(target, cockpitTarget(path, socketTarget)) {
		if service != nil {
			service.CloseIdleConnections()
		}
		return nil, nil, serviceclient.ErrUnavailable
	}
	entry.service, entry.cli = service, cli
	if reg.ID == domain.ToolGaebokchi || errors.Is(err, contracts.ErrIncompatible) {
		entry.err = err
	}
	return entry.service, entry.cli, err
}

func cockpitTarget(path string, socket bool) os.FileInfo {
	if path == "" {
		return nil
	}
	stat := os.Stat
	if socket {
		stat = os.Lstat
	}
	info, _ := stat(path)
	return info
}

func sameCockpitTarget(a, b os.FileInfo) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return os.SameFile(a, b) && a.Mode() == b.Mode() && a.Size() == b.Size() && a.ModTime().Equal(b.ModTime())
}

// InvalidateCockpitRegistration forces the next request to reverify the
// target. Host adapters use it when a loopback service changes identity.
func (h *Host) InvalidateCockpitRegistration(tool domain.ToolID) {
	h.operation.Lock()
	defer h.operation.Unlock()
	if h.cockpitTools == nil {
		return
	}
	h.cockpitTools.invalidate(tool)
}

func (r *cockpitRegistry) invalidate(tool domain.ToolID) {
	if r.correlation != nil {
		r.correlation.clearTool(tool)
	}
	if entry := r.registered[tool]; entry != nil {
		entry.registrationEpoch.Add(1)
		entry.mu.Lock()
		entry.clear()
		entry.mu.Unlock()
		r.events.Refresh(tool)
		if tool == domain.ToolMulgae {
			r.mulgae.purge()
		}
	}
}

func (r *cockpitRegistry) clearWorkspace(workspaceID string) {
	if r != nil && r.correlation != nil {
		r.correlation.clearWorkspace(workspaceID)
	}
}

func (entry *cockpitRegistration) clear() {
	if entry.service != nil {
		entry.service.CloseIdleConnections()
	}
	entry.service, entry.cli, entry.err = nil, nil, nil
}

func (r *cockpitRegistry) close() {
	r.events.Close()
	for _, entry := range r.registered {
		entry.registrationEpoch.Add(1)
		entry.mu.Lock()
		entry.clear()
		entry.mu.Unlock()
	}
}

// Each Library document and explicit Open uses fresh, pin-verified discovery.
// Its transient client is independent of the general cockpit event cache.
func freshLibraryService(ctx context.Context, reg domain.ToolRegistration, binding CockpitService) (*serviceclient.Client, error) {
	pinned := binding.Registration
	if reg.ID != domain.ToolHaeryong || pinned.Tool.ID != reg.ID || pinned.Tool.Locator != reg.Locator || pinned.Tool.Pin != reg.Pin {
		return nil, contracts.ErrIncompatible
	}
	pinned.Tool = reg
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	return serviceclient.Connect(ctx, pinned)
}
