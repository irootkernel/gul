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
			if wait := next.Sub(e.now()); wait > 0 {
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
				next = e.now().Add(10 * time.Second)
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
		var baselinePage *provider.Timeline
		if n == 0 {
			baselinePage, err = e.pushBaseline(pageCtx, a, b)
			if err != nil {
				cancel()
				e.markHistoryDegraded(ctx, a, old)
				return false, err
			}
		}
		if n == 0 && old.TimelineCursor == "0" {
			if latest, ok := p.(interface {
				LatestTimeline(context.Context, provider.Bound) (provider.Timeline, error)
			}); ok {
				cached, readErr := e.Repo.Conversation(pageCtx, a.binding.SubjectID, a.binding.ID, "", "", 1)
				if readErr != nil {
					cancel()
					return false, readErr
				}
				if len(cached.Items) == 0 {
					var page provider.Timeline
					var latestErr error
					if baselinePage != nil {
						page = *baselinePage
					} else {
						page, latestErr = latest.LatestTimeline(pageCtx, b)
					}
					if latestErr == nil && (page.Head == "" || !token(page.Head)) {
						latestErr = provider.ErrInvalid
					}
					if latestErr == nil {
						latestErr = e.commitHistoryPage(pageCtx, a, page, old.TimelineCursor, "pending")
					}
					if latestErr != nil {
						cancel()
						e.markHistoryDegraded(ctx, a, old)
						return false, latestErr
					}
					e.Hub.Publish(a.binding.SubjectID, a.binding.ID, "conversation")
				}
			}
		}
		page, err := p.Timeline(pageCtx, b, old.TimelineCursor)
		if err == nil && (!token(page.Head) || page.Head == "" || !token(page.Next) || page.Next != "" && page.Next == old.TimelineCursor) {
			err = provider.ErrInvalid
		}
		if err != nil {
			cancel()
			e.markHistoryDegraded(ctx, a, old)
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
		err = e.commitHistoryPage(pageCtx, a, page, after, status)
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

func (e *Engine) commitHistoryPage(ctx context.Context, a *actor, page provider.Timeline, after, status string) error {
	binding := a.binding
	for _, item := range page.Items {
		text, ok := page.InlineOriginals[item.Cursor]
		if !ok || item.Artifact == nil || item.Artifact.Kind != 0 || item.Artifact.ID != item.Cursor {
			continue
		}
		data := []byte(text)
		if !verifiedOriginal(*item.Artifact, data) {
			return provider.ErrInvalid
		}
		// Make the original available before publishing its row. A reader still
		// needs an authorized row with the same cursor and digest to access it.
		e.originals.put(originalKey(binding.SubjectID, binding.ID, item.Cursor, item.Artifact.SHA256), data)
	}
	batch := Batch{
		BindingID: binding.ControllerBindingID, HistoryOnly: true, HistoryStatus: status,
		TimelineHead: page.Head, TimelineCursor: after, Items: page.Items, InlineOriginals: page.InlineOriginals, PushSignals: terminalSignals(page.Terminals),
	}
	err := e.Repo.Commit(ctx, binding.SubjectID, binding.ID, batch)
	if err == nil && len(batch.PushSignals) > 0 {
		e.notifyPush()
	}
	return err
}

func (e *Engine) markHistoryDegraded(ctx context.Context, a *actor, old Summary) {
	statusCtx, stop := context.WithTimeout(ctx, time.Second)
	defer stop()
	_ = e.Repo.Commit(statusCtx, a.binding.SubjectID, a.binding.ID, Batch{BindingID: a.binding.ControllerBindingID, HistoryOnly: true, HistoryStatus: "degraded", TimelineCursor: old.TimelineCursor, TimelineHead: old.TimelineHead})
	e.Hub.Publish(a.binding.SubjectID, a.binding.ID, "conversation")
}

func token(value string) bool { return len(value) <= 2048 && utf8.ValidString(value) }
