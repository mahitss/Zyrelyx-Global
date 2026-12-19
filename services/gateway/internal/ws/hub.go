// Package ws fans out safe control-plane events to websocket clients.
package ws

import (
	"sync"
	"time"
)

// Event is a redacted live notification. It must not carry ciphertext or raw PII.
type Event struct {
	Type    string    `json:"type"`
	At      time.Time `json:"at"`
	RouteID string    `json:"route_id,omitempty"`
	EventID string    `json:"event_id,omitempty"`
	Status  string    `json:"status,omitempty"`
	Detail  string    `json:"detail,omitempty"`
}

// Publisher is implemented by Hub.
type Publisher interface {
	Publish(Event)
}

// Hub broadcasts without blocking the caller. A full buffer drops that client.
type Hub struct {
	mu   sync.Mutex
	subs map[int]subscription
	next int
}

type subscription struct {
	ch     chan Event
	cancel func()
}

// NewHub returns an empty hub.
func NewHub() *Hub {
	return &Hub{subs: map[int]subscription{}}
}

// Publish sends ev to every subscriber. Slow subscribers are removed.
func (h *Hub) Publish(ev Event) {
	if h == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for id, sub := range h.subs {
		select {
		case sub.ch <- ev:
		default:
			sub.cancel()
			delete(h.subs, id)
		}
	}
}

func (h *Hub) subscribe(cancel func()) (int, <-chan Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.next++
	id := h.next
	ch := make(chan Event, 8)
	h.subs[id] = subscription{ch: ch, cancel: cancel}
	return id, ch
}

func (h *Hub) unsubscribe(id int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.subs, id)
}
