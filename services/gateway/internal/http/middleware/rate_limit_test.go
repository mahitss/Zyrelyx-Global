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

func TestHealthProbesBypassExhaustedRateLimit(t *testing.T) {
	limiter := NewRateLimiter(1, 1)
	handler := limiter.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	first := httptest.NewRecorder()
	handler.ServeHTTP(first, requestFrom("203.0.113.20:4000"))
	if first.Code != http.StatusOK {
		t.Fatalf("first status = %d", first.Code)
	}

	blocked := httptest.NewRecorder()
	handler.ServeHTTP(blocked, requestFrom("203.0.113.20:4000"))
	if blocked.Code != http.StatusTooManyRequests {
		t.Fatalf("blocked status = %d", blocked.Code)
	}

	for _, path := range []string{"/healthz", "/readyz"} {
		for _, method := range []string{http.MethodGet, http.MethodHead} {
			req := httptest.NewRequest(method, path, nil)
			req.RemoteAddr = "203.0.113.20:4000"
			rr := httptest.NewRecorder()
			handler.ServeHTTP(rr, req)
			if rr.Code != http.StatusOK {
				t.Fatalf("%s %s status = %d", method, path, rr.Code)
			}
		}
	}

	stillBlocked := httptest.NewRecorder()
	handler.ServeHTTP(stillBlocked, requestFrom("203.0.113.20:4000"))
	if stillBlocked.Code != http.StatusTooManyRequests {
		t.Fatalf("probe requests consumed the rate-limit bucket: %d", stillBlocked.Code)
	}
}

func requestFrom(remote string) *http.Request {
	req := httptest.NewRequest(http.MethodGet, "/api/routes", nil)
	req.RemoteAddr = remote
	return req
}
