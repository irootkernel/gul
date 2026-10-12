package composition

import (
	"context"
	"time"

	"github.com/rootkernel/gul/internal/action"
	actionprovider "github.com/rootkernel/gul/internal/action/contractprovider"
	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/files"
	"github.com/rootkernel/gul/internal/provider"
	"github.com/rootkernel/gul/internal/reconnect"
	"github.com/rootkernel/gul/internal/session"
)

type readAuthority struct{ runtime *Runtime }

// Keep retained input cleanup on the single engine's checked observations.
type retainedReadProvider struct {
	*provider.Adapter
	images *files.SubmitImages
}

func (p retainedReadProvider) Snapshot(ctx context.Context, b provider.Bound) (provider.Snapshot, error) {
	observedAfter := time.Now()
	s, err := p.Adapter.Snapshot(ctx, b)
	if err != nil {
		return s, err
	}
	if s.Closed || s.Lifecycle == "RUN_LIFECYCLE_START_FAILED" {
		p.images.ReleaseRun(b.Binding.RunID, true, observedAfter)
	} else if s.Lifecycle == "RUN_LIFECYCLE_IDLE" && !s.Active {
		p.images.ReleaseRun(b.Binding.RunID, false, observedAfter)
	}
	return s, nil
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
	return provider.Bound{Binding: b, Workspace: w, Carrier: c}, nil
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
