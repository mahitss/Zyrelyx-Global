package gatewayhttp

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"suturehook/gateway/internal/config"
)

func testConfig() config.Config {
	return config.Config{
		Env:            "dev",
		Dev:            true,
		Port:           "8080",
		AllowedOrigins: []string{"http://localhost:3000"},
		RateLimitRPS:   10,
		RateLimitBurst: 20,
	}
}

func TestHealthzThroughMiddleware(t *testing.T) {
	handler := New(testConfig(), Dependencies{})
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	req.Header.Set("Origin", "http://localhost:3000")
	req.Header.Set("X-Request-Id", "req-123456")
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rr.Code, rr.Body.String())
	}
	var body map[string]string
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatalf("json: %v", err)
	}
	if body["status"] != "ok" {
		t.Fatalf("body = %#v", body)
	}
	if rr.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("security headers were not applied")
	}
	if rr.Header().Get("Access-Control-Allow-Origin") != "http://localhost:3000" {
		t.Fatalf("cors = %q", rr.Header().Get("Access-Control-Allow-Origin"))
	}
	if rr.Header().Get("X-Request-Id") != "req-123456" {
		t.Fatalf("request id = %q", rr.Header().Get("X-Request-Id"))
	}
}

func TestRequestIDReplacedWhenUnsafe(t *testing.T) {
	handler := New(testConfig(), Dependencies{})
	req := httptest.NewRequest(http.MethodGet, "/readyz", nil)
	req.Header.Set("X-Request-Id", "bad id\n")
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d", rr.Code)
	}
	got := rr.Header().Get("X-Request-Id")
	if got == "" || got == "bad id\n" {
		t.Fatalf("request id = %q", got)
	}
}

func TestOptionsPreflight(t *testing.T) {
	handler := New(testConfig(), Dependencies{})
	req := httptest.NewRequest(http.MethodOptions, "/healthz", nil)
	req.Header.Set("Origin", "http://localhost:3000")
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusNoContent {
		t.Fatalf("status = %d", rr.Code)
	}
	if rr.Header().Get("Access-Control-Allow-Origin") != "http://localhost:3000" {
		t.Fatalf("cors = %q", rr.Header().Get("Access-Control-Allow-Origin"))
	}
}
