package ws

import (
	"testing"
	"time"
)

func TestTicketSingleUseAndExpiry(t *testing.T) {
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	store := NewTickets()
	store.now = func() time.Time { return now }
	value, _ := store.Issue("ada", "viewer")
	subject, role, ok := store.Consume(value)
	if !ok || subject != "ada" || role != "viewer" {
		t.Fatalf("first consume = %s %s %v", subject, role, ok)
	}
	if _, _, ok := store.Consume(value); ok {
		t.Fatal("ticket was reused")
	}

	expired, _ := store.Issue("ada", "viewer")
	store.now = func() time.Time { return now.Add(31 * time.Second) }
	if _, _, ok := store.Consume(expired); ok {
		t.Fatal("expired ticket was accepted")
	}
}
