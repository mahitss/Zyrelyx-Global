package webhook

import "sync"

// Store remembers accepted orders in process memory.
type Store struct {
	mu      sync.Mutex
	byIdem  map[string]string
	byOrder map[string]struct{}
}

// NewStore returns an empty idempotency store.
func NewStore() *Store {
	return &Store{
		byIdem:  make(map[string]string),
		byOrder: make(map[string]struct{}),
	}
}

// Reserve returns the stored order id. dedup is true when the idempotency key
// or the order id was already accepted.
func (s *Store) Reserve(idemKey, orderID string) (storedOrder string, dedup bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if idemKey != "" {
		if existing, ok := s.byIdem[idemKey]; ok {
			return existing, true
		}
	}
	if _, ok := s.byOrder[orderID]; ok {
		return orderID, true
	}
	if idemKey != "" {
		s.byIdem[idemKey] = orderID
	}
	s.byOrder[orderID] = struct{}{}
	return orderID, false
}
