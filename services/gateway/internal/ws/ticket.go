package ws

import (
	"crypto/rand"
	"encoding/hex"
	"sync"
	"time"
)

const ticketTTL = 30 * time.Second

type ticket struct {
	subject string
	role    string
	expires time.Time
}

// Tickets are single-use and expire after 30 seconds.
type Tickets struct {
	mu    sync.Mutex
	items map[string]ticket
	now   func() time.Time
}

// NewTickets returns an empty ticket store.
func NewTickets() *Tickets {
	return &Tickets{items: map[string]ticket{}, now: time.Now}
}

// Issue creates a single-use ticket for a websocket upgrade.
func (t *Tickets) Issue(subject, role string) (string, time.Time) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", time.Time{}
	}
	value := hex.EncodeToString(buf)
	expires := t.now().Add(ticketTTL)
	t.mu.Lock()
	t.items[value] = ticket{subject: subject, role: role, expires: expires}
	t.mu.Unlock()
	return value, expires
}

// Consume returns the actor and deletes the ticket. A second consume fails.
func (t *Tickets) Consume(value string) (subject, role string, ok bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	item, found := t.items[value]
	if !found {
		return "", "", false
	}
	delete(t.items, value)
	if t.now().After(item.expires) {
		return "", "", false
	}
	return item.subject, item.role, true
}
