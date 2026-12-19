package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"suturehook/gateway/internal/ingress"
	"suturehook/gateway/internal/security"
	"suturehook/gateway/internal/store"
)

func TestConcurrentWebhookChaosSettlesCleanly(t *testing.T) {
	secret := []byte("route-signing-secret")
	box, err := security.NewBox(bytesOf(0x24))
	if err != nil {
		t.Fatal(err)
	}
	enc, err := box.Encrypt(secret)
	if err != nil {
		t.Fatal(err)
	}
	downstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if strings.Contains(string(body), "buyer_email") {
			w.WriteHeader(http.StatusUnprocessableEntity)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer downstream.Close()

	repo := &chaosStore{route: store.Route{
		ID: "route-1", Slug: "orders", Status: "active", UpstreamSecretEnc: enc, DownstreamURL: downstream.URL,
	}}
	handler := ingress.NewHandler(repo, box, true)
	handler.Client = downstream.Client()
	mux := http.NewServeMux()
	mux.Handle("POST /ingress/{slug}", handler)

	const workers = 24
	var wg sync.WaitGroup
	errs := make(chan string, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			var body []byte
			var signature string
			want := http.StatusOK
			switch i % 4 {
			case 0:
				body = []byte(fmt.Sprintf(`{"order_id":"ord_%d","customer_email":"ada@example.com","amount_cents":1250,"currency":"USD"}`, i))
				signature = security.Sign(secret, body)
			case 1:
				body = []byte(fmt.Sprintf(`{"order_id":"drift_%d","buyer_email":"ada@example.com","amount_cents":"129.50"}`, i))
				signature = security.Sign(secret, body)
				want = http.StatusAccepted
			case 2:
				body = []byte(fmt.Sprintf(`{"order_id":"bad_%d"}`, i))
				signature = "sha256=00"
				want = http.StatusUnauthorized
			default:
				body = bytes.Repeat([]byte("a"), (1<<20)+8)
				signature = security.Sign(secret, body)
				want = http.StatusRequestEntityTooLarge
			}
			req := httptest.NewRequest(http.MethodPost, "/ingress/orders", bytes.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("X-SutureHook-Signature", signature)
			req.Header.Set("Idempotency-Key", fmt.Sprintf("chaos-%d", i))
			rr := httptest.NewRecorder()
			mux.ServeHTTP(rr, req)
			if rr.Code != want {
				errs <- fmt.Sprintf("worker %d status %d want %d body %s", i, rr.Code, want, rr.Body.String())
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for msg := range errs {
		t.Error(msg)
	}

	delivered, dlq := repo.counts()
	if delivered != workers/4 || dlq != workers/4 {
		t.Fatalf("delivered=%d dlq=%d", delivered, dlq)
	}
}

func bytesOf(value byte) []byte {
	key := make([]byte, 32)
	for i := range key {
		key[i] = value
	}
	return key
}

type chaosStore struct {
	mu     sync.Mutex
	route  store.Route
	events map[string]string
}

func (s *chaosStore) GetRouteBySlug(context.Context, string) (store.Route, error) {
	return s.route, nil
}

func (s *chaosStore) InsertEvent(_ context.Context, in store.NewEvent) (string, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.events == nil {
		s.events = map[string]string{}
	}
	if _, ok := s.events[in.IdempotencyKey]; ok {
		return in.IdempotencyKey, true, nil
	}
	s.events[in.IdempotencyKey] = "received"
	return in.IdempotencyKey, false, nil
}

func (s *chaosStore) UpdateEventDelivery(_ context.Context, id string, delivery store.Delivery) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.events[id] = delivery.Status
	return nil
}

func (s *chaosStore) AppendAuditLog(context.Context, store.NewAudit) (int64, error) {
	return 1, nil
}

func (s *chaosStore) GetActiveRules(context.Context, string, int32) (json.RawMessage, error) {
	return nil, store.ErrNotFound
}

func (s *chaosStore) counts() (int, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delivered, dlq := 0, 0
	for _, status := range s.events {
		switch status {
		case "delivered":
			delivered++
		case "dlq":
			dlq++
		}
	}
	return delivered, dlq
}
