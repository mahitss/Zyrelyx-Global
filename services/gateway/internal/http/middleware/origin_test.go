package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func originNext() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTeapot)
	})
}

func TestSameOriginRejectsForeignOriginOnWrite(t *testing.T) {
	handler := SameOrigin([]string{"http://localhost:3000"})(originNext())

	req := httptest.NewRequest(http.MethodPost, "/api/routes", nil)
	req.Header.Set("Origin", "https://attacker.example")
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("foreign origin status = %d", rr.Code)
	}

	req = httptest.NewRequest(http.MethodPost, "/api/routes", nil)
	req.Header.Set("Origin", "http://localhost:3000")
	rr = httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusTeapot {
		t.Fatalf("allowed origin status = %d", rr.Code)
	}

	// No Origin at all is a server-to-server call and passes.
	req = httptest.NewRequest(http.MethodPost, "/api/routes", nil)
	rr = httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusTeapot {
		t.Fatalf("no origin status = %d", rr.Code)
	}

	// GET is a read and is never blocked.
	req = httptest.NewRequest(http.MethodGet, "/api/routes", nil)
	req.Header.Set("Origin", "https://attacker.example")
	rr = httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusTeapot {
		t.Fatalf("get with foreign origin status = %d", rr.Code)
	}

	// The literal wildcard is never an allowed origin.
	handler = SameOrigin([]string{"*"})(originNext())
	req = httptest.NewRequest(http.MethodPost, "/api/routes", nil)
	req.Header.Set("Origin", "https://anything.example")
	rr = httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("wildcard status = %d", rr.Code)
	}
}
