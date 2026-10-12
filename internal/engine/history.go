package engine

import (
	"context"
	"time"
	"unicode/utf8"

	"github.com/rootkernel/gul/internal/provider"
)

func (e *Engine) scheduleHistory(a *actor, b provider.Bound) {
	select {
	case a.historyWake <- b:
	default:
	}
}

// History has its own worker, page transaction and retry budget. It cannot
// delay authority refreshes or advance the delivered-event checkpoint.
func (e *Engine) historyLoop(ctx context.Context, a *actor) {
	var next time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case b := <-a.historyWake:
			if wait := time.Until(next); wait > 0 {
				timer := time.NewTimer(wait)
				select {
				case <-ctx.Done():
					timer.Stop()
					return
				case <-timer.C:
				}
			}
			more, err := e.historyPages(ctx, a, b)
			next = time.Time{}
			if err != nil {
				next = time.Now().Add(10 * time.Second)
			}
			if more || err != nil {
				e.scheduleHistory(a, b)
			}
		}
	}
}

func (e *Engine) historyPages(ctx context.Context, a *actor, b provider.Bound) (bool, error) {
	p, _ := e.ports()
	if p == nil {
		return false, provider.ErrInvalid
	}
	for n := 0; n < 4; n++ {
		pageCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		old, err := e.Repo.Get(pageCtx, a.binding.SubjectID, a.binding.ID)
		if err != nil {
			cancel()
			return false, err
		}
		if old.Snapshot.Closed {
			cancel()
			return false, nil
		}
		page, err := p.Timeline(pageCtx, b, old.TimelineCursor)
		if err == nil && (!token(page.Head) || page.Head == "" || !token(page.Next) || page.Next != "" && page.Next == old.TimelineCursor) {
			err = provider.ErrInvalid
		}
		if err != nil {
			cancel()
			statusCtx, stop := context.WithTimeout(ctx, time.Second)
			_ = e.Repo.Commit(statusCtx, a.binding.SubjectID, a.binding.ID, Batch{HistoryOnly: true, HistoryStatus: "degraded", TimelineCursor: old.TimelineCursor, TimelineHead: old.TimelineHead})
			stop()
			e.Hub.Publish(a.binding.SubjectID, a.binding.ID, "conversation")
			return false, err
		}
		after := page.Next
		if after == "" {
			after = page.Head
		}
		status := "pending"
		if page.Next == "" {
			status = "ready"
		}
		err = e.Repo.Commit(pageCtx, a.binding.SubjectID, a.binding.ID, Batch{HistoryOnly: true, HistoryStatus: status, TimelineHead: page.Head, TimelineCursor: after, Items: page.Items})
		cancel()
		if err != nil {
			return false, err
		}
		e.Hub.Publish(a.binding.SubjectID, a.binding.ID, "conversation")
		if page.Next == "" {
			return false, nil
		}
	}
	return true, nil
}
func token(value string) bool { return len(value) <= 2048 && utf8.ValidString(value) }
