package brain

import (
	"sync"
	"time"
)

// Event is pushed to connected clients over Server-Sent Events so dashboards
// update live when agents write notes.
type Event struct {
	Type string `json:"type"` // note | run | sync
	Data any    `json:"data"`
	At   int64  `json:"at"`
}

type Hub struct {
	mu   sync.Mutex
	subs map[chan Event]struct{}
}

func NewHub() *Hub { return &Hub{subs: map[chan Event]struct{}{}} }

func (h *Hub) Subscribe() (<-chan Event, func()) {
	ch := make(chan Event, 32)
	h.mu.Lock()
	h.subs[ch] = struct{}{}
	h.mu.Unlock()
	return ch, func() {
		h.mu.Lock()
		delete(h.subs, ch)
		h.mu.Unlock()
	}
}

// Publish never blocks: a slow client just misses events and refetches.
func (h *Hub) Publish(e Event) {
	e.At = time.Now().Unix()
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs {
		select {
		case ch <- e:
		default:
		}
	}
}
