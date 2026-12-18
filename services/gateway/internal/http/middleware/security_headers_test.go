package middleware

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSecurityHeadersAndStrictCORS(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	handler := SecurityHeaders([]string{"http://localhost:3000", "*"})(next)

	t.Run("allowlisted origin", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
		req.Header.Set("Origin", "http://localhost:3000")
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, req)

		if rr.Code != http.StatusOK {
			t.Fatalf("status = %d", rr.Code)
		}
		assertHeader(t, rr, "X-Content-Type-Options", "nosniff")
		assertHeader(t, rr, "X-Frame-Options", "DENY")
		assertHeader(t, rr, "Referrer-Policy", "no-referrer")
		assertHeader(t, rr, "Cache-Control", "no-store")
		assertHeader(t, rr, "Access-Control-Allow-Origin", "http://localhost:3000")
		assertHeader(t, rr, "Access-Control-Allow-Credentials", "true")
		if strings.Contains(rr.Header().Get("Access-Control-Allow-Origin"), "*") {
			t.Fatal("allowlisted response used a wildcard origin")
		}
	})

	t.Run("rejected origin", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
		req.Header.Set("Origin", "https://evil.example")
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, req)

		if rr.Header().Get("Access-Control-Allow-Origin") != "" {
			t.Fatalf("origin reflected: %s", rr.Header().Get("Access-Control-Allow-Origin"))
		}
		if rr.Header().Get("Access-Control-Allow-Credentials") != "" {
			t.Fatal("credentials header set for a rejected origin")
		}
	})

	t.Run("wildcard request origin", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
		req.Header.Set("Origin", "*")
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, req)

		if got := rr.Header().Get("Access-Control-Allow-Origin"); got != "" {
			t.Fatalf("Access-Control-Allow-Origin = %q", got)
		}
	})
}

func assertHeader(t *testing.T, rr *httptest.ResponseRecorder, key, want string) {
	t.Helper()
	if got := rr.Header().Get(key); got != want {
		t.Fatalf("%s = %q, want %q", key, got, want)
	}
}
