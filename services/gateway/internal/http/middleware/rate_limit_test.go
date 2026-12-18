package middleware

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRateLimitAllowsWithinBurstThenBlocks(t *testing.T) {
	limiter := NewRateLimiter(1, 2)
	handler := limiter.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))

	for i := 0; i < 2; i++ {
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, requestFrom("203.0.113.10:4000"))
		if rr.Code != http.StatusNoContent {
			t.Fatalf("request %d status = %d body=%s", i+1, rr.Code, rr.Body.String())
		}
	}

	blocked := httptest.NewRecorder()
	handler.ServeHTTP(blocked, requestFrom("203.0.113.10:4000"))
	if blocked.Code != http.StatusTooManyRequests {
		t.Fatalf("status = %d", blocked.Code)
	}
	if blocked.Header().Get("Retry-After") != "1" {
		t.Fatalf("Retry-After = %q", blocked.Header().Get("Retry-After"))
	}
	var body map[string]string
	if err := json.Unmarshal(blocked.Body.Bytes(), &body); err != nil {
		t.Fatalf("json: %v", err)
	}
	if body["error"] != "rate_limited" {
		t.Fatalf("body = %#v", body)
	}

	other := httptest.NewRecorder()
	handler.ServeHTTP(other, requestFrom("203.0.113.11:4000"))
	if other.Code != http.StatusNoContent {
		t.Fatalf("other ip status = %d", other.Code)
	}
}

func requestFrom(remote string) *http.Request {
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	req.RemoteAddr = remote
	return req
}
