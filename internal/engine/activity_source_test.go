package engine

import (
	"context"
	"errors"
	"io"
	"sync"
	"testing"
	"time"

	session "github.com/rootkernel/gul/internal/controller/model"
	"github.com/rootkernel/gul/internal/provider"
)

type activitySourceProvider struct {
	testProvider
	frames []provider.Event
}
type activitySourceStream struct{ frames []provider.Event }

func (s *activitySourceStream) Receive() (provider.Event, error) {
	if len(s.frames) == 0 {
		return provider.Event{}, io.EOF
	}
	frame := s.frames[0]
	s.frames = s.frames[1:]
	return frame, nil
}
func (*activitySourceStream) Close() error { return nil }
func (p *activitySourceProvider) Watch(context.Context, provider.Bound, string) (provider.Stream, error) {
	return &activitySourceStream{frames: append([]provider.Event(nil), p.frames...)}, nil
}
func TestActivitySourceHeartbeatNotificationIsolationAndRestart(t *testing.T) {
	r := repo("one")
	state := r.states["one"]
	state.EventCursor = "1"
	state.Snapshot.Active = true
	r.states["one"] = state
	p := &activitySourceProvider{frames: []provider.Event{
		{Heartbeat: true, Head: "7", ActivitySource: "minimal"},
		{Heartbeat: true, Head: "8", ActivitySource: "minimal"},
		{Heartbeat: true, Head: "9", ActivitySource: "operational"},
	}}
	e := New(r, p, testAuthority{}, nil)
	a := &actor{binding: session.Binding{SubjectID: "owner", ID: "one"}, aggregateAt: time.Now()}
	e.actors[key("owner", "one")] = a
	if e.ActivitySource("owner", "one") != "unknown" || e.ActivitySource("other", "one") != "unknown" {
		t.Fatal("initial or subject leak")
	}
	// Exercise reads concurrently with the actual watch consumer under -race.
	var readers sync.WaitGroup
	done := make(chan struct{})
	readers.Add(1)
	go func() {
		defer readers.Done()
		for {
			select {
			case <-done:
				return
			default:
				e.ActivitySource("owner", "one")
			}
		}
	}()
	err := e.watch(t.Context(), a, provider.Bound{Binding: a.binding}, state)
	close(done)
	readers.Wait()
	if !errors.Is(err, io.EOF) {
		t.Fatal(err)
	}
	if e.ActivitySource("owner", "one") != "operational" || e.ActivitySource("other", "one") != "unknown" {
		t.Fatal("source or subject leak")
	}
	e.Hub.mu.Lock()
	events := append([]Delta(nil), e.Hub.rings["owner"].events...)
	_, other := e.Hub.rings["other"]
	e.Hub.mu.Unlock()
	if len(events) != 2 || other {
		t.Fatal("notification duplicated or subject leaked", events)
	}
	for _, event := range events {
		if event.Kind != "activity" || event.SessionID != "one" {
			t.Fatal(event)
		}
	}
	fresh, _ := r.Get(t.Context(), "owner", "one")
	if fresh.EventCursor != "1" || fresh.Snapshot.Revision != state.Snapshot.Revision || r.commits != 0 {
		t.Fatal("metadata advanced durable state", fresh, r.commits)
	}
	restarted := New(r, p, testAuthority{}, nil)
	if restarted.ActivitySource("owner", "one") != "unknown" {
		t.Fatal("source incorrectly durable")
	}
	e.mu.Lock()
	delete(e.actors, key("owner", "one"))
	e.mu.Unlock()
	if e.ActivitySource("owner", "one") != "unknown" {
		t.Fatal("removed actor source retained")
	}
}
