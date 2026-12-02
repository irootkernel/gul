package host

import (
	"context"
	"errors"
	"net"
	"os"
	"reflect"
	"slices"
	"sync"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/clirunner"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/fanin"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	settingsconfig "github.com/rootkernel/gul/internal/config"
	"github.com/rootkernel/gul/internal/domain"
	"github.com/rootkernel/gul/internal/workspace"
)

// CockpitService is a host-owned contract binding. Browser registration
// controls selection and exposure; these policies come from reviewed pins.
type CockpitService struct {
	PrincipalService
	Policies map[string]router.Policy
	Events   map[contracts.EventSource]CockpitEvent
}

type cockpitRegistration struct {
	mu         sync.Mutex
	configured domain.ToolRegistration
	generation uint64
	replacing  uint64
	targetPath string
	target     os.FileInfo
	service    *serviceclient.Client
	cli        *clirunner.Tool
	err        error
}

type cockpitRegistry struct {
	store       *settingsconfig.Store
	workspaces  *workspace.Service
	principals  principalTools
	services    map[domain.ToolID]CockpitService
	cli         *clirunner.Runner
	registered  map[domain.ToolID]*cockpitRegistration
	events      *fanin.Broker
	gaoriMarker func(context.Context, clirunner.Target) (string, error)
}

func newCockpitRegistry(store *settingsconfig.Store, workspaces *workspace.Service, principals principalTools, services map[domain.ToolID]CockpitService, clock fanin.Clock) *cockpitRegistry {
	r := &cockpitRegistry{store: store, workspaces: workspaces, principals: principals, services: services,
		cli: clirunner.New(), registered: make(map[domain.ToolID]*cockpitRegistration)}
	for _, tool := range domain.ToolIDs() {
		if tool != domain.ToolDolgorae {
			r.registered[tool] = new(cockpitRegistration)
		}
	}
	r.events = fanin.New(r.sources, clock)
	return r
}

func (r *cockpitRegistry) health(ctx context.Context, reg domain.ToolRegistration, target workspace.Attachment, metadata domain.ToolHealth) domain.ToolHealth {
	entry := r.registered[reg.ID]
	if entry == nil {
		return domain.ToolUnavailable
	}
	entry.mu.Lock()
	defer entry.mu.Unlock()
	if metadata != domain.ToolRegistered {
		if reflect.DeepEqual(entry.configured, reg) {
			entry.clear()
			if metadata == domain.ToolAbsent && reg.CLI != nil && entry.target != nil {
				return domain.ToolUnavailable
			}
		}
		return metadata
	}
	binding, hasService := r.services[reg.ID]
	service, cli, verifyErr := r.verifyLocked(ctx, entry, reg, binding, hasService)
	incompatible := errors.Is(verifyErr, contracts.ErrIncompatible) || errors.Is(verifyErr, domain.ErrInvalidTool)
	if hasService && binding.Registration.Endpoint.Transport == serviceclient.UDS && (service != nil || incompatible) {
		// An unchanged socket inode can outlive its listener. Use a fresh
		// verified dial, so a pooled HTTP connection cannot mask the stop.
		conn, err := serviceclient.DialVerifiedUnix(ctx, &net.Dialer{Timeout: time.Second}, binding.Registration.Endpoint.SocketPath)
		if err != nil {
			if ctx.Err() == nil {
				entry.clear()
			}
			return domain.ToolUnavailable
		}
		_ = conn.Close()
	}
	record, err := r.store.Get()
	if err != nil || !reflect.DeepEqual(record.Tools[reg.ID], reg) {
		return domain.ToolUnavailable
	}
	if incompatible {
		return domain.ToolIncompatible
	}
	if verifyErr != nil {
		return domain.ToolUnavailable
	}
	if cli != nil {
		return cli.Health(clirunner.Target{WorkspaceID: target.ID, Root: target.CanonicalRoot})
	}
	return domain.ToolCompatible
}

func (r *cockpitRegistry) resolve(ctx context.Context, tool domain.ToolID, id string, remote bool) (router.Target, error) {
	var target router.Target
	entry := r.registered[tool]
	if r.store == nil || entry == nil {
		return target, serviceclient.ErrUnavailable
	}
	record, err := r.store.Get()
	if err != nil {
		return target, err
	}
	reg, ok := record.Tools[tool]
	if !ok || !reg.Enabled || remote && !reg.Remote ||
		len(reg.WorkspaceIDs) != 0 && !slices.Contains(reg.WorkspaceIDs, id) {
		return target, clirunner.ErrRemote
	}
	target.Registration = reg
	if id != "" {
		session, err := r.principals.sessions.Current(ctx)
		if err != nil || r.workspaces == nil {
			return target, clirunner.ErrRemote
		}
		entries, err := r.workspaces.List(ctx, session.SubjectID)
		if err != nil {
			return target, err
		}
		index := slices.IndexFunc(entries, func(entry workspace.Attachment) bool { return entry.ID == id })
		if index < 0 {
			return target, clirunner.ErrRemote
		}
		target.Workspace = clirunner.Target{WorkspaceID: id, Root: entries[index].CanonicalRoot}
	}
	binding, hasService := r.services[tool]
	service, cli, err := r.verify(ctx, entry, reg, binding, hasService)
	if err != nil {
		return target, err
	}
	// A registration update may have raced discovery. Recheck the tool row
	// before handing old endpoint or exposure policy back to the router.
	latest, err := r.store.Get()
	if err != nil {
		return target, err
	}
	if !reflect.DeepEqual(latest.Tools[tool], reg) {
		return target, serviceclient.ErrUnavailable
	}
	target.Service, target.Policies, target.CLI = service, binding.Policies, cli
	target.ObserveIncompatible = func() {
		entry.mu.Lock()
		defer entry.mu.Unlock()
		// An in-flight response belongs only to the client that produced it.
		if entry.service == service && entry.cli == cli {
			entry.clear()
			entry.err = contracts.ErrIncompatible
		}
	}
	if service != nil {
		bound := binding.PrincipalService
		target.OpenPrincipal = func(ctx context.Context, op string, input serviceclient.Request, decode func(*serviceclient.Response) (string, error), publish func(string) error) error {
			return r.principals.openVerified(ctx, bound, service, op, input, decode, publish)
		}
	}
	return target, nil
}

func (r *cockpitRegistry) verify(ctx context.Context, entry *cockpitRegistration, reg domain.ToolRegistration, binding CockpitService, hasService bool) (*serviceclient.Client, *clirunner.Tool, error) {
	entry.mu.Lock()
	defer entry.mu.Unlock()
	return r.verifyLocked(ctx, entry, reg, binding, hasService)
}

func (r *cockpitRegistry) verifyLocked(ctx context.Context, entry *cockpitRegistration, reg domain.ToolRegistration, binding CockpitService, hasService bool) (*serviceclient.Client, *clirunner.Tool, error) {
	path := ""
	switch {
	case hasService:
		path = binding.Registration.Endpoint.SocketPath
	case reg.CLI != nil:
		path = reg.Locator.Path
	}
	target := cockpitTarget(path, hasService)
	sameTarget := entry.targetPath == path && sameCockpitTarget(entry.target, target)
	if sameTarget && reflect.DeepEqual(entry.configured, reg) && (entry.service != nil || entry.cli != nil || entry.err != nil) {
		return entry.service, entry.cli, entry.err
	}
	if sameTarget && entry.err != nil {
		previous := entry.configured
		previous.Remote, previous.WorkspaceIDs = reg.Remote, reg.WorkspaceIDs
		if reflect.DeepEqual(previous, reg) {
			return nil, nil, entry.err
		}
	}
	entry.clear()
	entry.generation++
	entry.configured, entry.targetPath, entry.target = reg, path, target
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var err error
	switch {
	case hasService:
		pinned := binding.Registration
		if pinned.Tool.ID != reg.ID || pinned.Tool.Locator != reg.Locator || pinned.Tool.Pin != reg.Pin {
			err = contracts.ErrIncompatible
		} else {
			pinned.Tool = reg
			entry.service, err = serviceclient.Connect(ctx, pinned)
		}
	case reg.CLI != nil:
		entry.cli, err = r.cli.Register(ctx, reg)
	default:
		err = serviceclient.ErrUnavailable
	}
	if !sameCockpitTarget(target, cockpitTarget(path, hasService)) {
		entry.clear()
		return nil, nil, serviceclient.ErrUnavailable
	}
	if errors.Is(err, contracts.ErrIncompatible) {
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
	if entry := r.registered[tool]; entry != nil {
		entry.mu.Lock()
		entry.clear()
		entry.mu.Unlock()
		r.events.Refresh(tool)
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
		entry.mu.Lock()
		entry.clear()
		entry.mu.Unlock()
	}
}
