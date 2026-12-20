package replay

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"suturehook/gateway/internal/healer"
	"suturehook/gateway/internal/security"
	"suturehook/gateway/internal/store"
)

func TestReplayRejectsPendingTransform(t *testing.T) {
	repo := &memRepo{version: store.TransformVersion{ID: "t1", RouteID: "r1", Status: "pending_approval", Version: 1, Rules: json.RawMessage(`[]`)}}
	worker := &Worker{Store: repo, Box: testBox(t), Engine: okEngine{}}
	_, err := worker.Replay(context.Background(), "r1", "t1")
	if err != store.ErrInvalidState {
		t.Fatalf("err = %v", err)
	}
	if repo.promoted {
		t.Fatal("pending transform was promoted")
	}
}

func TestReplayRestoresRolledBackWithoutDLQ(t *testing.T) {
	repo := readyRepo("http://downstream.invalid", "")
	repo.version.Status = "rolled_back"
	repo.queue = nil
	worker := &Worker{Store: repo, Box: testBox(t), Engine: okEngine{}}
	result, err := worker.Replay(context.Background(), "r1", "t1")
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != "promoted" || !repo.promoted || result.Drained != 0 {
		t.Fatalf("result=%#v promoted=%v", result, repo.promoted)
	}
}

func TestReplayRestoresRolledBackThroughCanary(t *testing.T) {
	downstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer downstream.Close()
	box := testBox(t)
	cipher := mustEncrypt(t, box, []byte(`{"buyer_email":"ada@example.com","amount_cents":"129.50"}`))
	repo := readyRepo(downstream.URL, cipher)
	repo.version.Status = "rolled_back"
	worker := &Worker{Store: repo, Box: box, Engine: okEngine{payload: json.RawMessage(`{"customer_email":"ada@example.com","amount_cents":12950}`)}, Client: downstream.Client()}
	result, err := worker.Replay(context.Background(), "r1", "t1")
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != "promoted" || !repo.promoted || result.Drained != 1 {
		t.Fatalf("result=%#v promoted=%v", result, repo.promoted)
	}
}

func TestCanaryFailureDoesNotPromote(t *testing.T) {
	hits := 0
	downstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if r.Header.Get("X-SutureHook-Replayed") != "true" {
			t.Error("missing replay header")
		}
		w.WriteHeader(http.StatusUnprocessableEntity)
	}))
	defer downstream.Close()
	box := testBox(t)
	cipher := mustEncrypt(t, box, []byte(`{"order_id":"ord_1"}`))
	repo := readyRepo(downstream.URL, cipher)
	worker := &Worker{Store: repo, Box: box, Engine: okEngine{payload: json.RawMessage(`{"order_id":"ord_1","customer_email":"ada@example.com","amount_cents":12950,"currency":"USD"}`)}, Client: downstream.Client()}
	result, err := worker.Replay(context.Background(), "r1", "t1")
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != "canary_failed" || repo.promoted || hits != 1 {
		t.Fatalf("result=%#v promoted=%v hits=%d", result, repo.promoted, hits)
	}
	if repo.events["e1"] != "dlq" {
		t.Fatalf("canary status = %s", repo.events["e1"])
	}
	if !repo.sawAudit("canary.failed") {
		t.Fatalf("audits = %#v", repo.audits)
	}
}

func TestCanarySuccessPromotesAndDrains(t *testing.T) {
	var bodies []string
	var mu sync.Mutex
	downstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		mu.Lock()
		bodies = append(bodies, string(raw))
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer downstream.Close()
	box := testBox(t)
	cipher := mustEncrypt(t, box, []byte(`{"buyer_email":"ada@example.com","amount_cents":"129.50"}`))
	repo := readyRepo(downstream.URL, cipher)
	repo.queue = append(repo.queue, store.ReplayCandidate{ID: "e2", IdempotencyKey: "idem-2"})
	repo.ciphers["e2"] = cipher
	worker := &Worker{Store: repo, Box: box, Engine: okEngine{payload: json.RawMessage(`{"customer_email":"ada@example.com","amount_cents":12950}`)}, Client: downstream.Client()}
	result, err := worker.Replay(context.Background(), "r1", "t1")
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != "promoted" || !repo.promoted || result.Drained != 2 || result.Failed != 0 {
		t.Fatalf("result=%#v promoted=%v", result, repo.promoted)
	}
	if repo.events["e1"] != "delivered" || repo.events["e2"] != "delivered" {
		t.Fatalf("events = %#v", repo.events)
	}
	if len(bodies) != 2 || bodies[0] == `{"buyer_email":"ada@example.com","amount_cents":"129.50"}` {
		t.Fatalf("forwarded original payload: %#v", bodies)
	}
}

func testBox(t *testing.T) *security.Box {
	t.Helper()
	key := make([]byte, 32)
	for i := range key {
		key[i] = 0x11
	}
	box, err := security.NewBox(key)
	if err != nil {
		t.Fatal(err)
	}
	return box
}

func mustEncrypt(t *testing.T, box *security.Box, plain []byte) string {
	t.Helper()
	out, err := box.Encrypt(plain)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func readyRepo(downstream, cipher string) *memRepo {
	return &memRepo{
		version:    store.TransformVersion{ID: "t1", RouteID: "r1", Status: "staged", Version: 1, Rules: json.RawMessage(`[{"op":"default","path":"currency","value":"USD"}]`)},
		downstream: downstream,
		schema:     json.RawMessage(`{"customer_email":"string"}`),
		queue:      []store.ReplayCandidate{{ID: "e1", IdempotencyKey: "idem-1"}},
		ciphers:    map[string]string{"e1": cipher},
		events:     map[string]string{"e1": "dlq"},
	}
}

type okEngine struct{ payload json.RawMessage }

func (o okEngine) Evaluate(context.Context, []healer.Rule, json.RawMessage, json.RawMessage, int) (healer.Report, error) {
	return healer.Report{Transformed: o.payload, Valid: true, BlastRadius: 10, SafeToStage: true}, nil
}

type memRepo struct {
	version    store.TransformVersion
	downstream string
	schema     json.RawMessage
	queue      []store.ReplayCandidate
	ciphers    map[string]string
	events     map[string]string
	promoted   bool
	audits     []string
}

func (m *memRepo) GetTransformVersion(context.Context, string) (store.TransformVersion, error) {
	return m.version, nil
}
func (m *memRepo) GetRouteDelivery(context.Context, string) (string, json.RawMessage, error) {
	return m.downstream, m.schema, nil
}
func (m *memRepo) ListDLQEventsForReplay(context.Context, string, int) ([]store.ReplayCandidate, error) {
	return m.queue, nil
}
func (m *memRepo) GetEncryptedPayload(_ context.Context, id string) (string, error) {
	return m.ciphers[id], nil
}
func (m *memRepo) UpdateEventDelivery(_ context.Context, id string, delivery store.Delivery) error {
	m.events[id] = delivery.Status
	return nil
}
func (m *memRepo) PromoteTransformVersion(context.Context, string, string, int32) error {
	m.promoted = true
	return nil
}
func (m *memRepo) AppendAuditLog(_ context.Context, in store.NewAudit) (int64, error) {
	m.audits = append(m.audits, in.Action)
	return 1, nil
}
func (m *memRepo) sawAudit(action string) bool {
	for _, item := range m.audits {
		if item == action {
			return true
		}
	}
	return false
}
