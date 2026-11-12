package storage

import (
	"testing"

	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/push"
)

func TestPushMissingAndIndependentBaselinesDoNotConsumeOldSources(t *testing.T) {
	s, _, _, _, _ := pushFixture(t)
	ctx := t.Context()
	assertCounts := func(want int) {
		t.Helper()
		for _, table := range []string{"push_sources", "push_deliveries"} {
			var count int
			if err := s.reader.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&count); err != nil || count != want {
				t.Fatal(table, count, want, err)
			}
		}
	}
	old := push.Signal{Source: "turn", ID: "before-baseline", Kind: "done", Cursor: "400", CursorDomain: "timeline"}
	if err := s.Engine().Commit(ctx, "owner", "session", engine.Batch{BindingID: "controller", HistoryOnly: true, HistoryStatus: "ready", PushSignals: []push.Signal{old}}); err != nil {
		t.Fatal(err)
	}
	assertCounts(0)
	// A first Watch signal exactly at its initial head is baseline, not new.
	atHead := push.Signal{Source: "turn", ID: "at-head", Kind: "done", Cursor: "1000", CursorDomain: "watch"}
	if err := s.Engine().Commit(ctx, "owner", "session", pushBatch("1000", atHead)); err != nil {
		t.Fatal(err)
	}
	assertCounts(0)
	if err := s.Engine().Commit(ctx, "owner", "session", engine.Batch{BindingID: "controller", HistoryOnly: true, HistoryStatus: "ready", PushTimelineBaseline: "500"}); err != nil {
		t.Fatal(err)
	}
	old.ID, old.Cursor = "new-timeline", "600"
	if err := s.Engine().Commit(ctx, "owner", "session", engine.Batch{BindingID: "controller", HistoryOnly: true, HistoryStatus: "ready", PushSignals: []push.Signal{old}}); err != nil {
		t.Fatal(err)
	}
	assertCounts(1) // 600 is new in timeline space despite being below Watch 1000.
	atHead.ID, atHead.Cursor = "old-watch", "999"
	if err := s.Engine().Commit(ctx, "owner", "session", pushBatch("1000", atHead)); err != nil {
		t.Fatal(err)
	}
	assertCounts(1)
}
func TestPushQueuedResumeAndSourceDedupAcrossRestart(t *testing.T) {
	s, file, _, _, sub := pushFixture(t)
	ctx := t.Context()
	if err := s.Engine().Commit(ctx, "owner", "session", pushBatch("1")); err != nil {
		t.Fatal(err)
	}
	a := push.Signal{Source: "turn", ID: "claimed", Kind: "done", Cursor: "2", CursorDomain: "watch"}
	b := push.Signal{Source: "turn", ID: "queued", Kind: "failed", Cursor: "3", CursorDomain: "watch"}
	if err := s.Engine().Commit(ctx, "owner", "session", pushBatch("3", a, b)); err != nil {
		t.Fatal(err)
	}
	if job, ok, err := s.Push().Claim(ctx); err != nil || !ok || job.Payload.Kind != "done" {
		t.Fatal(job, ok, err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	var err error
	s, err = Open(ctx, file)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.Engine().Commit(ctx, "owner", "session", pushBatch("3", a, b)); err != nil {
		t.Fatal(err)
	}
	job, ok, err := s.Push().Claim(ctx)
	if err != nil || !ok || job.Payload.Kind != "failed" {
		t.Fatal(job, ok, err)
	}
	if _, ok, err := s.Push().Claim(ctx); err != nil || ok {
		t.Fatal("restart replayed or duplicated", ok, err)
	}
	if err := s.Push().Finish(ctx, job, push.Gone); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Push().Subscription(ctx, "owner", sub.Digest); err != push.ErrNotFound {
		t.Fatal("current410 not pruned", err)
	}
}
