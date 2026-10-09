package engine

import (
	"context"
	"sync"
	"time"
)

const RingSize = 1000

type ring struct {
	seq    uint64
	events []Delta
	wake   chan struct{}
}

// Hub holds subject-scoped sequences. A slow browser resumes through an
// explicit resync, without SQLite polling or content in retained events.
type Hub struct {
	mu    sync.Mutex
	rings map[string]*ring
}

func NewHub() *Hub { return &Hub{rings: map[string]*ring{}} }
func (h *Hub) ring(subject string) *ring {
	r := h.rings[subject]
	if r == nil {
		r = &ring{wake: make(chan struct{})}
		h.rings[subject] = r
	}
	return r
}
func (h *Hub) Publish(subject, id, kind string) Delta {
	h.mu.Lock()
	defer h.mu.Unlock()
	r := h.ring(subject)
	r.seq++
	d := Delta{Sequence: r.seq, Version: r.seq, SessionID: id, Kind: kind, At: time.Now().UTC()}
	r.events = append(r.events, d)
	if len(r.events) > RingSize {
		r.events = r.events[len(r.events)-RingSize:]
	}
	close(r.wake)
	r.wake = make(chan struct{})
	return d
}
func (h *Hub) Read(ctx context.Context, subject string, after uint64) ([]Delta, error) {
	for {
		h.mu.Lock()
		r := h.ring(subject)
		if after > r.seq || len(r.events) > 0 && after+1 < r.events[0].Sequence {
			d := Delta{Sequence: r.seq, Version: r.seq, Kind: "resync", At: time.Now().UTC()}
			h.mu.Unlock()
			return []Delta{d}, nil
		}
		var out []Delta
		for _, d := range r.events {
			if d.Sequence > after {
				out = append(out, d)
			}
		}
		wake := r.wake
		h.mu.Unlock()
		if len(out) > 0 {
			return out, nil
		}
		timer := time.NewTimer(15 * time.Second)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		case <-wake:
			timer.Stop()
		case <-timer.C:
			return []Delta{{Sequence: after, Kind: "heartbeat", At: time.Now().UTC()}}, nil
		}
	}
}
