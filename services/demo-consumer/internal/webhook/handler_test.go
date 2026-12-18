package webhook

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestValidPayloadAccepted(t *testing.T) {
	rr := post(t, NewRouter(NewStore()), validOrder("ord_1"), "idem-1")
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rr.Code, rr.Body.String())
	}
	body := decodeAccept(t, rr)
	if body.Status != "accepted" || body.OrderID != "ord_1" || body.Deduplicated {
		t.Fatalf("body = %#v", body)
	}
}

func TestMissingAndWrongTypeFields(t *testing.T) {
	handler := NewRouter(NewStore())

	t.Run("missing field", func(t *testing.T) {
		body := `{"customer_email":"ada@example.com","amount_cents":1250,"currency":"USD"}`
		rr := post(t, handler, body, "")
		if rr.Code != http.StatusUnprocessableEntity {
			t.Fatalf("status = %d body=%s", rr.Code, rr.Body.String())
		}
		errBody := decodeError(t, rr)
		if errBody.Error != "validation_failed" {
			t.Fatalf("error = %#v", errBody)
		}
		if !hasField(errBody.Fields, "order_id", "required") {
			t.Fatalf("fields = %#v", errBody.Fields)
		}
	})

	t.Run("wrong type", func(t *testing.T) {
		body := `{"order_id":"ord_2","customer_email":"ada@example.com","amount_cents":"1250","currency":"USD"}`
		rr := post(t, handler, body, "")
		if rr.Code != http.StatusUnprocessableEntity {
			t.Fatalf("status = %d body=%s", rr.Code, rr.Body.String())
		}
		errBody := decodeError(t, rr)
		if !hasField(errBody.Fields, "amount_cents", "must be an integer") {
			t.Fatalf("fields = %#v", errBody.Fields)
		}
	})
}

func TestDuplicateIdempotencyKey(t *testing.T) {
	handler := NewRouter(NewStore())
	first := post(t, handler, validOrder("ord_9"), "same-key")
	second := post(t, handler, validOrder("ord_9"), "same-key")

	if first.Code != http.StatusOK || second.Code != http.StatusOK {
		t.Fatalf("statuses = %d %d", first.Code, second.Code)
	}
	if decodeAccept(t, first).Deduplicated {
		t.Fatal("first request was marked deduplicated")
	}
	replay := decodeAccept(t, second)
	if !replay.Deduplicated || replay.OrderID != "ord_9" || replay.Status != "accepted" {
		t.Fatalf("replay = %#v", replay)
	}
}

func TestDuplicateOrderIDWithoutHeader(t *testing.T) {
	handler := NewRouter(NewStore())
	first := post(t, handler, validOrder("ord_7"), "")
	second := post(t, handler, validOrder("ord_7"), "")
	if !decodeAccept(t, second).Deduplicated || decodeAccept(t, first).Deduplicated {
		t.Fatalf("first=%s second=%s", first.Body.String(), second.Body.String())
	}
}

func TestConcurrentIdempotency(t *testing.T) {
	handler := NewRouter(NewStore())
	const n = 16
	codes := make([]int, n)
	deduped := make([]bool, n)
	errs := make([]string, n)
	var wg sync.WaitGroup
	wg.Add(n)
	for i := 0; i < n; i++ {
		go func(i int) {
			defer wg.Done()
			rr := postRaw(handler, validOrder("ord_race"), "race-key")
			codes[i] = rr.Code
			var body acceptBody
			if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
				errs[i] = err.Error()
				return
			}
			deduped[i] = body.Deduplicated
		}(i)
	}
	wg.Wait()

	fresh := 0
	for i := 0; i < n; i++ {
		if errs[i] != "" {
			t.Fatalf("request %d: %s", i, errs[i])
		}
		if codes[i] != http.StatusOK {
			t.Fatalf("request %d status = %d", i, codes[i])
		}
		if !deduped[i] {
			fresh++
		}
	}
	if fresh != 1 {
		t.Fatalf("accepted %d fresh writes", fresh)
	}
}

func TestHealthz(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rr := httptest.NewRecorder()
	NewRouter(NewStore()).ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d", rr.Code)
	}
}

func post(t *testing.T, handler http.Handler, body, idem string) *httptest.ResponseRecorder {
	t.Helper()
	return postRaw(handler, body, idem)
}

func postRaw(handler http.Handler, body, idem string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/webhooks/orders", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if idem != "" {
		req.Header.Set("Idempotency-Key", idem)
	}
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	return rr
}

func validOrder(id string) string {
	return `{"order_id":"` + id + `","customer_email":"ada@example.com","amount_cents":1250,"currency":"USD"}`
}

func decodeAccept(t *testing.T, rr *httptest.ResponseRecorder) acceptBody {
	t.Helper()
	var body acceptBody
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatalf("json: %v body=%s", err, rr.Body.String())
	}
	return body
}

func decodeError(t *testing.T, rr *httptest.ResponseRecorder) errorBody {
	t.Helper()
	var body errorBody
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatalf("json: %v body=%s", err, rr.Body.String())
	}
	return body
}

func hasField(fields []fieldError, name, message string) bool {
	for _, field := range fields {
		if field.Field == name && field.Message == message {
			return true
		}
	}
	return false
}
