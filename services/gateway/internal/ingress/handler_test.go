package ingress

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"suturehook/gateway/internal/security"
	"suturehook/gateway/internal/store"
)

func TestIngressDeliveredInvalidSignatureQuarantineDuplicateAndSize(t *testing.T) {
	secret := []byte("route-signing-secret")
	box, err := security.NewBox(bytes32(0x42))
	if err != nil {
		t.Fatal(err)
	}
	enc, err := box.Encrypt(secret)
	if err != nil {
		t.Fatal(err)
	}

	var hits int
	var hitMu sync.Mutex
	downstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hitMu.Lock()
		hits++
		hitMu.Unlock()
		body, _ := io.ReadAll(r.Body)
		if strings.Contains(string(body), `"amount_cents":"nope"`) {
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = w.Write([]byte(`{"error":"validation_failed"}`))
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"accepted"}`))
	}))
	defer downstream.Close()

	repo := &fakeStore{route: store.Route{
		ID:                "route-1",
		Slug:              "orders",
		Status:            "active",
		DownstreamURL:     downstream.URL,
		UpstreamSecretEnc: enc,
	}}
	handler := NewHandler(repo, box, true)
	handler.Client = downstream.Client()

	valid := []byte(`{"order_id":"ord_1","customer_email":"ada@example.com","amount_cents":1250}`)
	rr := postIngress(handler, valid, security.Sign(secret, valid), "idem-1")
	if rr.Code != http.StatusOK {
		t.Fatalf("delivered status = %d body=%s", rr.Code, rr.Body.String())
	}
	if repo.events["idem-1"].Status != "delivered" {
		t.Fatalf("stored status = %s", repo.events["idem-1"].Status)
	}
	if hits != 1 {
		t.Fatalf("hits = %d", hits)
	}

	bad := postIngress(handler, valid, "sha256=aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "idem-2")
	if bad.Code != http.StatusUnauthorized {
		t.Fatalf("invalid signature status = %d", bad.Code)
	}
	if hits != 1 {
		t.Fatal("invalid signature was forwarded")
	}
	if len(repo.audits) == 0 || repo.audits[0].Action != "signature.rejected" {
		t.Fatalf("audits = %#v", repo.audits)
	}

	drift := []byte(`{"order_id":"ord_2","customer_email":"ada@example.com","amount_cents":"nope"}`)
	quarantine := postIngress(handler, drift, security.Sign(secret, drift), "idem-3")
	if quarantine.Code != http.StatusAccepted {
		t.Fatalf("quarantine status = %d body=%s", quarantine.Code, quarantine.Body.String())
	}
	var qbody map[string]any
	if err := json.Unmarshal(quarantine.Body.Bytes(), &qbody); err != nil {
		t.Fatal(err)
	}
	if qbody["status"] != "quarantined" || qbody["reason"] != "downstream_status_422" {
		t.Fatalf("quarantine body = %#v", qbody)
	}
	if repo.events["idem-3"].Status != "dlq" {
		t.Fatalf("dlq status = %s", repo.events["idem-3"].Status)
	}
	if !hasAudit(repo.audits, "event.quarantined_dlq") {
		t.Fatalf("audits = %#v", repo.audits)
	}

	again := postIngress(handler, valid, security.Sign(secret, valid), "idem-1")
	if again.Code != http.StatusOK || !strings.Contains(again.Body.String(), `"deduplicated"`) {
		t.Fatalf("duplicate = %d %s", again.Code, again.Body.String())
	}
	if hits != 2 {
		t.Fatalf("duplicate forwarded, hits = %d", hits)
	}

	huge := strings.Repeat("a", maxBodyBytes+1)
	over := postIngress(handler, []byte(huge), security.Sign(secret, []byte(huge)), "idem-big")
	if over.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversize status = %d", over.Code)
	}
}

func postIngress(handler http.Handler, body []byte, signature, idem string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/ingress/orders", strings.NewReader(string(body)))
	req.SetPathValue("slug", "orders")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-SutureHook-Signature", signature)
	req.Header.Set("Idempotency-Key", idem)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	return rr
}

func bytes32(b byte) []byte {
	out := make([]byte, 32)
	for i := range out {
		out[i] = b
	}
	return out
}

func hasAudit(entries []store.NewAudit, action string) bool {
	for _, entry := range entries {
		if entry.Action == action {
			return true
		}
	}
	return false
}

type savedEvent struct {
	Status string
}

type fakeStore struct {
	mu     sync.Mutex
	route  store.Route
	events map[string]savedEvent
	audits []store.NewAudit
}

func (f *fakeStore) GetRouteBySlug(context.Context, string) (store.Route, error) {
	return f.route, nil
}

func (f *fakeStore) InsertEvent(_ context.Context, in store.NewEvent) (string, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.events == nil {
		f.events = map[string]savedEvent{}
	}
	if _, ok := f.events[in.IdempotencyKey]; ok {
		return "event-" + in.IdempotencyKey, true, nil
	}
	f.events[in.IdempotencyKey] = savedEvent{Status: "received"}
	if strings.Contains(in.OriginalPayloadEnc, "ada@example.com") {
		return "", false, errPlaintextStored
	}
	return "event-" + in.IdempotencyKey, false, nil
}

func (f *fakeStore) UpdateEventDelivery(_ context.Context, id string, delivery store.Delivery) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	key := strings.TrimPrefix(id, "event-")
	f.events[key] = savedEvent{Status: delivery.Status}
	return nil
}

func (f *fakeStore) AppendAuditLog(_ context.Context, in store.NewAudit) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.audits = append(f.audits, in)
	return int64(len(f.audits)), nil
}

var errPlaintextStored = errString("plaintext stored")

type errString string

func (e errString) Error() string { return string(e) }
