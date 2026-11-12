package engine

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/rootkernel/gul/internal/provider"
	"github.com/rootkernel/gul/internal/provider/observation"
)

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
			return nil, provider.Bound{}, err
		}
	}
	p, authority := e.ports()
	if p == nil || authority == nil {
		return nil, provider.Bound{}, errors.New("read provider unavailable")
	}
	bound, err := authority.Resolve(ctx, binding)
	if err != nil {
		return nil, bound, err
	}
	snapshot, err := p.Snapshot(ctx, bound)
	if err != nil {
		return nil, bound, err
	}
	if !snapshot.Closed {
		return nil, bound, provider.ErrInvalid
	}
	return p, bound, nil
}

// Expired closed content is read on demand and never reinserted into SQLite.
// The forward-only provider contract requires scanning while retaining only
// the newest requested page, not accumulating the complete conversation.
func (e *Engine) closedConversation(ctx context.Context, subject, id, before, after string, limit int) (Page, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	p, bound, err := e.closedSource(ctx, subject, id)
	if err != nil {
		return Page{}, err
	}
	cursor := "0"
	newest := make([]provider.Item, 0, limit+1)
	for {
		if err = ctx.Err(); err != nil {
			return Page{}, err
		}
		page, err := p.Timeline(ctx, bound, cursor)
		if err != nil {
			return Page{}, err
		}
		for _, item := range page.Items {
			if before != "" && observation.Cursor(item.Cursor).Compare(observation.Cursor(before)) >= 0 {
				continue
			}
			if after != "" && observation.Cursor(item.Cursor).Compare(observation.Cursor(after)) <= 0 {
				continue
			}
			newest = append(newest, item)
			if len(newest) > limit+1 {
				copy(newest, newest[1:])
				newest = newest[:limit+1]
			}
		}
		if page.Next == "" {
			break
		}
		if !observation.Cursor(page.Next).Valid() || observation.Cursor(page.Next).Compare(observation.Cursor(cursor)) <= 0 {
			return Page{}, provider.ErrInvalid
		}
		cursor = page.Next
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
func (e *Engine) closedEntry(ctx context.Context, subject, id, cursor string) (*provider.Item, error) {
	value, err := strconv.ParseUint(cursor, 10, 64)
	if err != nil || value == 0 || !observation.Cursor(cursor).Valid() {
		return nil, ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	p, bound, err := e.closedSource(ctx, subject, id)
	if err != nil {
		return nil, err
	}
	page, err := p.Timeline(ctx, bound, strconv.FormatUint(value-1, 10))
	if err != nil {
		return nil, err
	}
	for _, item := range page.Items {
		if item.Cursor == cursor {
			return &item, nil
		}
	}
	return nil, ErrNotFound
}
