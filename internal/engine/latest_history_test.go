package engine

import (
	"context"
	"errors"
	"testing"

	session "github.com/rootkernel/gul/internal/controller/model"
	"github.com/rootkernel/gul/internal/provider"
)

type latestHistoryRepo struct {
	*testRepo
	pages []Batch
	items []provider.Item
}

func (r *latestHistoryRepo) Commit(ctx context.Context, subject, id string, batch Batch) error {
	if err := r.testRepo.Commit(ctx, subject, id, batch); err != nil {
		return err
	}
	if batch.HistoryOnly {
		r.pages = append(r.pages, batch)
		r.items = append(r.items, batch.Items...)
	}
	return nil
}
func (r *latestHistoryRepo) Conversation(context.Context, string, string, string, string, int) (Page, error) {
	return Page{Items: r.items}, nil
}

type latestHistoryProvider struct {
	testProvider
	latestErr   error
	forward     func(string) (provider.Timeline, error)
	latestCalls int
}

func (p *latestHistoryProvider) LatestTimeline(context.Context, provider.Bound) (provider.Timeline, error) {
	p.latestCalls++
	return provider.Timeline{Head: "signed:head", Items: []provider.Item{{Cursor: "500", Kind: "assistant", Text: "newest answer"}}}, p.latestErr
}
func (p *latestHistoryProvider) Timeline(_ context.Context, _ provider.Bound, after string) (provider.Timeline, error) {
	return p.forward(after)
}
func TestLatestHistoryCommitsBeforeForwardBackfillAndRetainsPageProgressOnFailure(t *testing.T) {
	r := &latestHistoryRepo{testRepo: repo("one")}
	p := &latestHistoryProvider{}
	e := New(r, p, testAuthority{}, nil)
	a := &actor{binding: session.Binding{SubjectID: "owner", ID: "one"}}
	_, b, err := e.resync(t.Context(), a, nil, "4")
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	p.forward = func(after string) (provider.Timeline, error) {
		calls++
		if calls == 1 {
			if after != "0" || len(r.pages) != 1 || r.pages[0].Items[0].Cursor != "500" || r.pages[0].TimelineCursor != "0" {
				t.Fatal("latest paint lost or advanced backfill cursor", after, r.pages)
			}
			return provider.Timeline{Head: "signed:head", Next: "signed:next", Items: []provider.Item{{Cursor: "1", Kind: "user", Text: "older input"}}}, nil
		}
		if after != "signed:next" {
			t.Fatal("opaque resume changed", after)
		}
		return provider.Timeline{}, context.DeadlineExceeded
	}
	if _, err = e.historyPages(t.Context(), a, b); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	got, _ := r.Get(t.Context(), "owner", "one")
	if got.Health != "READY" || got.HistoryStatus != "degraded" || got.TimelineCursor != "signed:next" || got.EventCursor != "4" {
		t.Fatal("history failure damaged independent state/progress", got)
	}
	if len(r.items) != 2 || r.items[0].Cursor != "500" || r.items[1].Cursor != "1" {
		t.Fatal("committed pages disappeared", r.items)
	}
	if p.latestCalls != 1 {
		t.Fatal(p.latestCalls)
	}
}
func TestLatestHistoryFailureLeavesAuthoritativeStateReady(t *testing.T) {
	r := &latestHistoryRepo{testRepo: repo("one")}
	p := &latestHistoryProvider{latestErr: provider.ErrInvalid}
	p.forward = func(string) (provider.Timeline, error) {
		t.Fatal("forward after failed latest")
		return provider.Timeline{}, nil
	}
	e := New(r, p, testAuthority{}, nil)
	a := &actor{binding: session.Binding{SubjectID: "owner", ID: "one"}}
	_, b, err := e.resync(t.Context(), a, nil, "4")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = e.historyPages(t.Context(), a, b); !errors.Is(err, provider.ErrInvalid) {
		t.Fatal(err)
	}
	got, _ := r.Get(t.Context(), "owner", "one")
	if got.Health != "READY" || got.HistoryStatus != "degraded" || got.TimelineCursor != "0" {
		t.Fatal(got)
	}
}
