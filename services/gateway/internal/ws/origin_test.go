package ws

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestOriginRejectedBeforeUpgrade(t *testing.T) {
	handler := &Handler{
		Hub:     NewHub(),
		Tickets: NewTickets(),
		Secret:  []byte("jwt-secret-jwt-secret-jwt-secret"),
		Origins: map[string]struct{}{"http://localhost:3000": {}},
	}
	req := httptest.NewRequest(http.MethodGet, "/ws/events", nil)
	req.Header.Set("Origin", "https://evil.example")
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("status = %d body=%s", rr.Code, rr.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/ws/events", nil)
	req.Header.Set("Origin", "http://localhost:3000")
	rr = httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("missing auth status = %d body=%s", rr.Code, rr.Body.String())
	}
}
