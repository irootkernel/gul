package engine

import (
	"context"
	"errors"
	"time"

	"connectrpc.com/connect"
	"github.com/rootkernel/gul/internal/provider"
	"github.com/rootkernel/gul/internal/provider/observation"
)

const maxClosedTimelinePages = 512

func wrapClosedReadiness(runID string, err error) error {
	var existing *provider.ReadFailure
	if errors.As(err, &existing) {
		return err
	}
	var rpc *connect.Error
	if errors.Is(err, provider.ErrInvalid) || errors.Is(err, provider.ErrIncompatible) ||
		errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) ||
		errors.Is(err, provider.ErrUnavailable) || errors.As(err, &rpc) {
		return provider.ReadFailed(provider.ReadReadiness, runID, err)
	}
	return provider.ReadFailed(provider.ReadReadiness, runID, errors.Join(provider.ErrUnavailable, err))
}

func (e *Engine) closedSource(ctx context.Context, subject, id string) (provider.Reader, provider.Bound, error) {
	state, err := e.Repo.Get(ctx, subject, id)
	if err != nil {
		return nil, provider.Bound{}, err
	}
	if !state.Snapshot.Closed {
		return nil, provider.Bound{}, ErrNotFound
	}
	binding, err := e.Repo.Binding(ctx, subject, id)
	if err != nil {
		return nil, provider.Bound{}, err
	}
	if e.Ready != nil {
		if err = e.Ready(ctx); err != nil {
			return nil, provider.Bound{}, wrapClosedReadiness(binding.RunID, err)
		}
	}
	p, authority := e.ports()
	if p == nil || authority == nil {
		return nil, provider.Bound{}, provider.ReadFailed(provider.ReadReadiness, binding.RunID, errors.Join(provider.ErrUnavailable, errNotReady))
	}
	bound, err := authority.Resolve(ctx, binding)
	if err != nil {
		return nil, bound, err
	}
	snapshot, err := p.Snapshot(ctx, bound)
	if err != nil {
		return nil, bound, provider.ReadFailed(provider.ReadRun, binding.RunID, err)
	}
	if !snapshot.Closed {
		return nil, bound, provider.ReadFailed(provider.ReadRun, binding.RunID, provider.ErrInvalid)
	}
	return p, bound, nil
}

// Expired closed content is read on demand and never reinserted into SQLite.
// The forward-only provider contract requires scanning while retaining only
// the newest requested page, not accumulating the complete conversation.
func (e *Engine) closedConversation(ctx context.Context, subject, id string, q ConversationQuery) (Page, error) {
	anchors := 0
	if q.Before != "" {
		anchors++
	}
	if q.After != "" {
		anchors++
	}
	if q.Around != "" {
		anchors++
	}
	if q.Limit < 1 || q.Limit > 100 || anchors > 1 ||
		(q.Before != "" && !observation.Cursor(q.Before).Valid()) ||
		(q.After != "" && !observation.Cursor(q.After).Valid()) ||
		(q.Around != "" && !observation.Cursor(q.Around).Valid()) ||
		(q.Kind != "" && q.Kind != "user" && q.Kind != "assistant") {
		return Page{}, ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	p, bound, err := e.closedSource(ctx, subject, id)
	if err != nil {
		return Page{}, err
	}
	limit := q.Limit
	if q.Around != "" {
		older := make([]provider.Item, 0, limit+1)
		newer := make([]provider.Item, 0, limit)
		hasEvictedOlder := false
		var promptOrdinal uint64
		err = walkClosedTimeline(ctx, p, bound, func(page provider.Timeline) bool {
			for _, item := range page.Items {
				if item.Kind == "user" {
					promptOrdinal++
					item.PromptOrdinal = promptOrdinal
				}
				if q.Kind != "" && item.Kind != q.Kind {
					continue
				}
				if original, ok := page.InlineOriginals[item.Cursor]; ok {
					item.Text = originalPreview(original)
				}
				if observation.Cursor(item.Cursor).Compare(observation.Cursor(q.Around)) <= 0 {
					if len(older) == limit+1 {
						copy(older, older[1:])
						older[limit] = item
						hasEvictedOlder = true
					} else {
						older = append(older, item)
					}
				} else if len(newer) < limit {
					newer = append(newer, item)
					if len(newer) >= limit {
						return false
					}
				}
			}
			return true
		})
		if err != nil {
			return Page{}, err
		}
		wantNewer := (limit - 1) / 2
		takeNewer := min(len(newer), max(wantNewer, limit-min(len(older), limit)))
		takeOlder := min(len(older), limit-takeNewer)
		out := Page{Items: make([]provider.Item, 0, takeNewer+takeOlder)}
		for i := takeNewer - 1; i >= 0; i-- {
			out.Items = append(out.Items, newer[i])
		}
		for i := len(older) - 1; i >= len(older)-takeOlder; i-- {
			out.Items = append(out.Items, older[i])
		}
		if (hasEvictedOlder || len(older) > takeOlder) && len(out.Items) > 0 {
			out.Before = out.Items[len(out.Items)-1].Cursor
		}
		if len(out.Items) > 0 {
			out.After = out.Items[0].Cursor
		}
		return out, nil
	}
	newest := make([]provider.Item, 0, limit+1)
	var promptOrdinal uint64
	err = walkClosedTimeline(ctx, p, bound, func(page provider.Timeline) bool {
		for _, item := range page.Items {
			if item.Kind == "user" {
				promptOrdinal++
				item.PromptOrdinal = promptOrdinal
			}
			if q.Kind != "" && item.Kind != q.Kind {
				continue
			}
			if q.Before != "" && observation.Cursor(item.Cursor).Compare(observation.Cursor(q.Before)) >= 0 {
				continue
			}
			if q.After != "" && observation.Cursor(item.Cursor).Compare(observation.Cursor(q.After)) <= 0 {
				continue
			}
			if original, ok := page.InlineOriginals[item.Cursor]; ok {
				item.Text = originalPreview(original)
			}
			newest = append(newest, item)
			if len(newest) > limit+1 {
				copy(newest, newest[1:])
				newest = newest[:limit+1]
			}
		}
		return true
	})
	if err != nil {
		return Page{}, err
	}
	out := Page{Items: make([]provider.Item, 0, min(limit, len(newest)))}
	for i := len(newest) - 1; i >= 0 && len(out.Items) < limit; i-- {
		out.Items = append(out.Items, newest[i])
	}
	if len(newest) > limit {
		out.Before = out.Items[len(out.Items)-1].Cursor
	}
	if len(out.Items) > 0 {
		out.After = out.Items[0].Cursor
	}
	return out, nil
}
func (e *Engine) closedEntry(ctx context.Context, subject, id, cursor string) (*provider.Item, []byte, error) {
	if cursor == "0" || !observation.Cursor(cursor).Valid() {
		return nil, nil, ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	p, bound, err := e.closedSource(ctx, subject, id)
	if err != nil {
		return nil, nil, err
	}
	var found *provider.Item
	var inline []byte
	err = walkClosedTimeline(ctx, p, bound, func(page provider.Timeline) bool {
		for _, item := range page.Items {
			if item.Cursor == cursor {
				found = &item
				if text, ok := page.InlineOriginals[cursor]; ok {
					inline = []byte(text)
				}
				return false
			}
		}
		return true
	})
	if err != nil {
		return nil, nil, err
	}
	if found != nil {
		return found, inline, nil
	}
	return nil, nil, ErrNotFound
}

func walkClosedTimeline(ctx context.Context, p provider.Reader, bound provider.Bound, visit func(provider.Timeline) bool) error {
	cursor := "0"
	seen := map[string]bool{cursor: true}
	var lastItemCursor observation.Cursor
	for pages := 0; pages < maxClosedTimelinePages; pages++ {
		if err := ctx.Err(); err != nil {
			return provider.ReadFailed(provider.ReadTimeline, bound.Binding.RunID, err)
		}
		page, err := p.Timeline(ctx, bound, cursor)
		if err != nil {
			return provider.ReadFailed(provider.ReadTimeline, bound.Binding.RunID, err)
		}
		for _, item := range page.Items {
			c := observation.Cursor(item.Cursor)
			if !c.Valid() || (lastItemCursor != "" && c.Compare(lastItemCursor) <= 0) {
				return provider.ReadFailed(provider.ReadTimeline, bound.Binding.RunID, provider.ErrInvalid)
			}
			lastItemCursor = c
		}
		if !visit(page) || page.Next == "" {
			return nil
		}
		if !token(page.Next) || seen[page.Next] {
			return provider.ReadFailed(provider.ReadTimeline, bound.Binding.RunID, provider.ErrInvalid)
		}
		cursor = page.Next
		seen[cursor] = true
	}
	return provider.ReadFailed(provider.ReadTimeline, bound.Binding.RunID, provider.ErrInvalid)
}
