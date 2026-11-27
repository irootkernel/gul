package engine

import (
	"sync"
	"sync/atomic"
	"time"
)

// Hub fans out real-time session/health deltas to connected ConnectRPC Watch streams.
type Hub struct {
	mu      sync.RWMutex
	seq     atomic.Uint64
	subs    map[uint64]chan WatchEvent
	nextID  uint64
	focused map[string]focusEntry
}

type focusEntry struct {
	subject string
	ids     map[string]bool
	expires time.Time
}

func NewHub() *Hub {
	return &Hub{
		subs:    make(map[uint64]chan WatchEvent),
		focused: make(map[string]focusEntry),
	}
}

func (h *Hub) Subscribe() (uint64, <-chan WatchEvent) {
	ch := make(chan WatchEvent, 128)
	h.mu.Lock()
	h.nextID++
	id := h.nextID
	h.subs[id] = ch
	h.mu.Unlock()
	return id, ch
}

func (h *Hub) Unsubscribe(id uint64) {
	h.mu.Lock()
	if ch, ok := h.subs[id]; ok {
		delete(h.subs, id)
		close(ch)
	}
	h.mu.Unlock()
}

func (h *Hub) Publish(sessionID, kind string, entityVersion uint64) {
	seq := h.seq.Add(1)
	if entityVersion == 0 {
		entityVersion = seq
	}
	ev := WatchEvent{
		Sequence:      seq,
		EntityVersion: entityVersion,
		SessionID:     sessionID,
		Kind:          kind,
		EmittedAt:     time.Now().UTC(),
	}
	h.mu.RLock()
	for _, ch := range h.subs {
		select {
		case ch <- ev:
		default:
			// Slow consumer: drop oldest and enqueue resync marker if room.
			select {
			case <-ch:
			default:
			}
			select {
			case ch <- WatchEvent{Sequence: ev.Sequence, SessionID: sessionID, Kind: "resync", EmittedAt: ev.EmittedAt}:
			default:
			}
		}
	}
	h.mu.RUnlock()
}

func (h *Hub) CurrentSeq() uint64 {
	return h.seq.Load()
}

func (h *Hub) Focus(subject, streamID string, sessionIDs []string, visible bool) {
	if streamID == "" || len(streamID) > 128 {
		return
	}
	now := time.Now()
	h.mu.Lock()
	defer h.mu.Unlock()
	for k, f := range h.focused {
		if !now.Before(f.expires) {
			delete(h.focused, k)
		}
	}
	if !visible || len(sessionIDs) == 0 {
		delete(h.focused, streamID)
		return
	}
	if len(sessionIDs) > 64 {
		sessionIDs = sessionIDs[:64]
	}
	set := make(map[string]bool, len(sessionIDs))
	for _, id := range sessionIDs {
		if id != "" && len(id) <= 256 {
			set[id] = true
		}
	}
	h.focused[streamID] = focusEntry{
		subject: subject,
		ids:     set,
		expires: now.Add(2 * time.Minute),
	}
}

func (h *Hub) Viewed(subject, sessionID string) bool {
	now := time.Now()
	h.mu.RLock()
	defer h.mu.RUnlock()
	for _, f := range h.focused {
		if f.subject == subject && now.Before(f.expires) && f.ids[sessionID] {
			return true
		}
	}
	return false
}
