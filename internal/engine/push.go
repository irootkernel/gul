package engine

import (
	"context"

	"github.com/rootkernel/gul/internal/provider"
	"github.com/rootkernel/gul/internal/provider/observation"
	"github.com/rootkernel/gul/internal/push"
)

// Viewed reuses the subject-scoped, expiring visible Focus leases. A hidden
// client or a different session cannot suppress this session's notification.
func (e *Engine) Viewed(subject, id string) bool { return e.viewed(subject, id) }

type pushBaselineRepository interface {
	PushTimelineBaseline(context.Context, string, string, string) (bool, error)
}

// Establish a baseline in the timeline-item namespace. Captured head and page
// tokens are opaque and must never be compared with Watch or item sequences.
func (e *Engine) pushBaseline(ctx context.Context, a *actor, b provider.Bound) (*provider.Timeline, error) {
	repo, ok := e.Repo.(pushBaselineRepository)
	if !ok || a.binding.ControllerBindingID == "" {
		return nil, nil
	}
	known, err := repo.PushTimelineBaseline(ctx, a.binding.SubjectID, a.binding.ID, a.binding.ControllerBindingID)
	if err != nil || known {
		return nil, err
	}
	e.portsMu.RLock()
	modern := e.V2Port != nil
	e.portsMu.RUnlock()
	if !modern {
		return nil, nil
	}
	p, _ := e.ports()
	latest, ok := p.(interface {
		LatestTimeline(context.Context, provider.Bound) (provider.Timeline, error)
	})
	if !ok {
		return nil, nil
	}
	page, err := latest.LatestTimeline(ctx, b)
	if err != nil {
		return nil, err
	}
	if page.HighestCursor == "" {
		return &page, nil
	} // Legacy/injected readers do not qualify a Push baseline.
	old, err := e.Repo.Get(ctx, a.binding.SubjectID, a.binding.ID)
	if err != nil {
		return nil, err
	}
	err = e.Repo.Commit(ctx, a.binding.SubjectID, a.binding.ID, Batch{BindingID: a.binding.ControllerBindingID, HistoryOnly: true, HistoryStatus: old.HistoryStatus, TimelineHead: old.TimelineHead, TimelineCursor: old.TimelineCursor, PushTimelineBaseline: page.HighestCursor})
	if err != nil {
		return nil, err
	}
	return &page, nil
}

func terminalSignals(terminals []provider.TurnTerminal) []push.Signal {
	signals := make([]push.Signal, 0, len(terminals))
	for _, terminal := range terminals {
		// Optional Push metadata must not reject an otherwise valid history page.
		if terminal.TurnID == "" || len(terminal.TurnID) > 256 || !observation.Cursor(terminal.Cursor).Valid() {
			continue
		}
		kind := ""
		switch terminal.Status {
		case "completed":
			kind = "done"
		case "failed":
			kind = "failed"
		}
		if kind != "" {
			signals = append(signals, push.Signal{Source: "turn", ID: terminal.TurnID, Kind: kind, Cursor: terminal.Cursor, CursorDomain: "timeline"})
		}
	}
	return signals
}
