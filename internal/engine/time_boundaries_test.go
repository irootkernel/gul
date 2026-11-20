package engine

import (
	"testing"
	"time"

	session "github.com/rootkernel/gul/internal/controller/model"
	"github.com/rootkernel/gul/internal/provider"
)

func TestInjectedTimeFocusAndPollBoundaries(t *testing.T) {
	now := time.Unix(2_000_000_000, 0).UTC()
	e := New(&testRepo{states: map[string]Summary{"s": {SubjectID: "owner", ID: "s"}}}, nil, nil, nil)
	e.Now = func() time.Time { return now }
	if err := e.Focus(t.Context(), "owner", "browser", []string{"s"}, true); err != nil {
		t.Fatal(err)
	}
	observed := now
	a := &actor{observedAt: observed}
	for _, step := range []struct {
		elapsed time.Duration
		viewed  bool
		delay   time.Duration
	}{
		{0, true, 5 * time.Second},
		{5*time.Second - time.Nanosecond, true, time.Nanosecond},
		{5 * time.Second, true, 0},
		{time.Minute - time.Nanosecond, true, 5*time.Second - time.Minute + time.Nanosecond},
		{time.Minute, false, -55 * time.Second},
		{24 * time.Hour, false, 5*time.Second - 24*time.Hour},
	} {
		now = observed.Add(step.elapsed)
		if got := e.viewed("owner", "s"); got != step.viewed {
			t.Fatalf("focus at %s: got %v want %v", step.elapsed, got, step.viewed)
		}
		if got := e.pollDelay(a); got != step.delay {
			t.Fatalf("poll at %s: got %s want %s", step.elapsed, got, step.delay)
		}
	}
}

func TestInjectedTimeLeaseRotationAndRelease(t *testing.T) {
	now := time.Unix(2_000_000_000, 0).UTC()
	e := New(&testRepo{}, nil, nil, nil)
	e.Now = func() time.Time { return now }
	actors := []*actor{}
	for _, id := range []string{"a", "b", "c", "d", "e", "f", "g"} {
		a := &actor{binding: session.Binding{SubjectID: "owner", ID: id}, wake: make(chan struct{}, 1)}
		actors = append(actors, a)
		e.candidates[key("owner", id)] = candidate{summary: Summary{SubjectID: "owner", ID: id, Snapshot: provider.Snapshot{Active: true}}, observed: now}
	}
	e.rebalance(now)
	releases := []func(){}
	for _, a := range actors[:6] {
		_, release, ok := e.acquire(t.Context(), a)
		if !ok {
			t.Fatal("initial stream not allocated")
		}
		releases = append(releases, release)
	}
	t.Cleanup(func() {
		for _, release := range releases {
			release()
		}
	})
	if len(e.streams) != 6 || e.desired[key("owner", "g")] {
		t.Fatal("initial six-stream bound lost")
	}
	now = now.Add(9*time.Second - time.Nanosecond)
	e.rebalance(now)
	if e.desired[key("owner", "g")] {
		t.Fatal("lease yielded before rotation boundary")
	}
	now = now.Add(time.Nanosecond)
	e.rebalance(now)
	if !e.desired[key("owner", "g")] || len(e.streams) != 6 {
		t.Fatal("rotation failed or released an unjoined stream slot")
	}
	if _, _, ok := e.acquire(t.Context(), actors[6]); ok {
		t.Fatal("seventh live stream bypassed cancellation/join")
	}
}
