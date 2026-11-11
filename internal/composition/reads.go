package composition

import (
	"context"
	"fmt"
	"time"

	publicv2 "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"github.com/rootkernel/gul/internal/action"
	actionprovider "github.com/rootkernel/gul/internal/action/contractprovider"
	"github.com/rootkernel/gul/internal/controller"
	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/files"
	"github.com/rootkernel/gul/internal/provider"
	"github.com/rootkernel/gul/internal/reconnect"
	"github.com/rootkernel/gul/internal/session"
	"github.com/rootkernel/gul/internal/storage"
	"github.com/rootkernel/gul/internal/workspace"
)

type readAuthority struct{ runtime *Runtime }

// Keep retained input cleanup on the single engine's checked observations.
type retainedReadProvider struct {
	provider.Reader
	images *files.SubmitImages
}

type latestTimelineReader interface {
	LatestTimeline(context.Context, provider.Bound) (provider.Timeline, error)
}

type confirmedClosureReader interface {
	ConfirmedClosure(context.Context, provider.Bound) (bool, error)
}

type retainedClosedReadProvider struct {
	retainedReadProvider
	closure confirmedClosureReader
}

func (p retainedClosedReadProvider) ConfirmedClosure(ctx context.Context, b provider.Bound) (bool, error) {
	return p.closure.ConfirmedClosure(ctx, b)
}

type retainedLatestClosedReadProvider struct {
	retainedLatestReadProvider
	closure confirmedClosureReader
}

func (p retainedLatestClosedReadProvider) ConfirmedClosure(ctx context.Context, b provider.Bound) (bool, error) {
	return p.closure.ConfirmedClosure(ctx, b)
}

type retainedLatestReadProvider struct {
	retainedReadProvider
	latest latestTimelineReader
}

func retainReadProvider(reader provider.Reader, images *files.SubmitImages) provider.Reader {
	retained := retainedReadProvider{Reader: reader, images: images}
	closure, hasClosure := reader.(confirmedClosureReader)
	if latest, ok := reader.(latestTimelineReader); ok {
		withLatest := retainedLatestReadProvider{retainedReadProvider: retained, latest: latest}
		if hasClosure {
			return retainedLatestClosedReadProvider{retainedLatestReadProvider: withLatest, closure: closure}
		}
		return withLatest
	}
	if hasClosure {
		return retainedClosedReadProvider{retainedReadProvider: retained, closure: closure}
	}
	return retained
}

func (p retainedLatestReadProvider) LatestTimeline(ctx context.Context, b provider.Bound) (provider.Timeline, error) {
	return p.latest.LatestTimeline(ctx, b)
}

func (p retainedReadProvider) Snapshot(ctx context.Context, b provider.Bound) (provider.Snapshot, error) {
	observedAfter := time.Now()
	s, err := p.Reader.Snapshot(ctx, b)
	if err != nil {
		return s, err
	}
	if p.images != nil {
		if s.Closed || s.Lifecycle == "RUN_LIFECYCLE_START_FAILED" {
			p.images.ReleaseRun(b.Binding.RunID, true, observedAfter)
		} else if s.Lifecycle == "RUN_LIFECYCLE_IDLE" && !s.Active {
			p.images.ReleaseRun(b.Binding.RunID, false, observedAfter)
		}
	}
	return s, nil
}

func (p retainedReadProvider) AggregateState(ctx context.Context, b provider.Bound) (provider.AggregateState, error) {
	if ext, ok := p.Reader.(interface {
		AggregateState(context.Context, provider.Bound) (provider.AggregateState, error)
	}); ok {
		return ext.AggregateState(ctx, b)
	}
	active, pending, err := p.Reader.Aggregate(ctx, b)
	return provider.AggregateState{Active: active, Pending: pending}, err
}

type v2ControllerAdapter struct {
	store            *storage.Store
	controllers      *controller.Store
	carriers         session.CarrierResolver
	policies         []string
	approvedPolicies func() []string
}

func (a v2ControllerAdapter) Allocate(ctx context.Context, subject string) (engine.AllocatedCredential, error) {
	if a.controllers == nil {
		return engine.AllocatedCredential{}, session.ErrCarrierUnavailable
	}
	if len(a.policies) != 1 || a.policies[0] == "" {
		return engine.AllocatedCredential{}, engine.ErrSetupRequired
	}
	return a.AllocateForPolicy(ctx, subject, a.policies[0])
}

func (a v2ControllerAdapter) AllocateForPolicy(ctx context.Context, subject, policy string) (engine.AllocatedCredential, error) {
	if a.controllers == nil {
		return engine.AllocatedCredential{}, session.ErrCarrierUnavailable
	}
	policies := a.policies
	if a.approvedPolicies != nil {
		policies = a.approvedPolicies()
	}
	approved := false
	for _, name := range policies {
		if name != "" && name == policy {
			approved = true
		}
	}
	if !approved {
		return engine.AllocatedCredential{}, engine.ErrSetupRequired
	}
	meta, err := a.controllers.Create(ctx, subject, policy)
	if err != nil {
		return engine.AllocatedCredential{}, err
	}
	carrier, err := a.controllers.Resolve(ctx, subject, meta.BindingID)
	if err != nil {
		return engine.AllocatedCredential{}, err
	}
	return engine.AllocatedCredential{
		BindingID:    meta.BindingID,
		ControllerID: meta.ExpectedControllerID,
		Generation:   meta.Generation,
		InstanceID:   meta.InstanceID,
		Carrier:      carrier,
	}, nil
}

func (a v2ControllerAdapter) Resolve(ctx context.Context, subject, bindingID string) (session.Carrier, string, error) {
	if a.carriers == nil || a.store == nil {
		return session.Carrier{}, "", session.ErrCarrierUnavailable
	}
	pending, err := a.store.Presentation().ControllerRefreshPending(ctx, bindingID)
	if err != nil || pending {
		return session.Carrier{}, "", session.ErrCarrierUnavailable
	}
	carrier, err := a.carriers.Resolve(ctx, subject, bindingID)
	if err != nil {
		return session.Carrier{}, "", err
	}
	var instanceID string
	if stored, err := a.store.Presentation().ControllerCredential(ctx, subject, bindingID); err == nil && stored.InstanceID != "" {
		instanceID = stored.InstanceID
	} else if inst, err := a.store.Presentation().InstallationID(ctx); err == nil {
		instanceID = inst
	}
	if instanceID == "" {
		return session.Carrier{}, "", session.ErrCarrierUnavailable
	}
	return carrier, instanceID, nil
}

type v2WorkspaceProvider struct {
	Port provider.PublicV2Port
}

func (p v2WorkspaceProvider) InspectWorkspace(ctx context.Context, absolutePath string, expectedID *string) (workspace.Inspection, error) {
	if p.Port == nil {
		return workspace.Inspection{}, workspace.ErrWorkspaceBlocked
	}
	req := &publicv2.InspectWorkspaceRequest{AbsolutePath: absolutePath}
	if expectedID != nil {
		req.ExpectedWorkspaceId = expectedID
	}
	resp, err := p.Port.InspectWorkspace(ctx, req)
	if err != nil {
		return workspace.Inspection{}, fmt.Errorf("%w: %v", workspace.ErrWorkspaceBlocked, err)
	}
	if resp == nil || resp.GetCanonicalPath() == nil || resp.GetCanonicalPath().GetUtf8Path() == "" {
		return workspace.Inspection{}, workspace.ErrWorkspaceBlocked
	}
	return workspace.Inspection{
		CanonicalRoot: resp.GetCanonicalPath().GetUtf8Path(),
		ProviderID:    resp.GetWorkspaceId(),
		Compatible:    resp.GetStatus() == publicv2.WorkspaceInspectionStatus_WORKSPACE_INSPECTION_STATUS_COMPATIBLE,
	}, nil
}

func (a readAuthority) Resolve(ctx context.Context, b session.Binding) (provider.Bound, error) {
	// Revalidate local filesystem ownership and resolve the carrier in memory.
	// No credential or absolute carrier path is added to a read projection.
	w, err := a.runtime.Workspaces.Revalidate(ctx, b.SubjectID, b.WorkspaceID)
	if err != nil {
		return provider.Bound{}, err
	}
	c, err := a.runtime.config.Carriers.Resolve(ctx, b.SubjectID, b.ControllerBindingID)
	if err != nil {
		return provider.Bound{}, err
	}
	bound := provider.Bound{Binding: b, Workspace: w, Carrier: c}
	if a.runtime.config.V2Port != nil {
		pending, err := a.runtime.store.Presentation().ControllerRefreshPending(ctx, b.ControllerBindingID)
		if err != nil {
			return provider.Bound{}, err
		}
		if pending {
			if err := a.runtime.refreshAdoptedControllerV2(ctx, bound, ""); err != nil {
				return provider.Bound{}, err
			}
		}
	}
	return bound, nil
}

// Retained v1 recovery consumes committed engine observations instead of
// creating another background poller or provider stream.
type readObserver struct{ engine *engine.Engine }

// The retained v1 surface refreshes its checked dependent projections only
// when a caller reads them. It owns no background provider observation.
type retainedActionProvider struct {
	*actionprovider.Provider
	runtime *Runtime
}

func (p retainedActionProvider) Read(ctx context.Context, b action.Bound) (action.Input, error) {
	input, err := p.Provider.Read(ctx, b)
	if err != nil {
		return input, err
	}
	if err = p.runtime.refresh.Refresh(ctx, b, input.Run); err != nil {
		return action.Input{}, err
	}
	return p.Provider.Read(ctx, b)
}

func (r *Runtime) readReady(subject, id string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if r.Ready(ctx) != nil {
		return false
	}
	// Explicit legacy recovery remains usable for trusted host callers.
	if r.reconnect.Ready(subject, id) {
		return true
	}
	s, err := r.Reads.Repo.Get(ctx, subject, id)
	return err == nil && s.Health == "READY" && !s.Snapshot.At.IsZero()
}

func (o readObserver) Resume(ctx context.Context, runs []reconnect.ReadyRun) (map[string]string, error) {
	modes := make(map[string]string, len(runs))
	for _, run := range runs {
		s, err := o.engine.Repo.Get(ctx, run.Bound.Binding.SubjectID, run.Bound.Binding.ID)
		if err != nil || s.Health != "READY" {
			return nil, reconnect.ErrUnavailable
		}
		mode := "polling"
		if s.Snapshot.Closed {
			mode = "terminal"
		}
		modes[run.Bound.Binding.RunID] = mode
	}
	return modes, nil
}
