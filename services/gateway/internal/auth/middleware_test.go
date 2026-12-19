package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestRBACViewerGetAllowedPostForbiddenAndAnonymousRejected(t *testing.T) {
	secret := []byte("jwt-secret-jwt-secret-jwt-secret")
	now := time.Now().UTC()
	viewer, err := SignHS256(secret, "ada", "viewer", now)
	if err != nil {
		t.Fatal(err)
	}
	operator, err := SignHS256(secret, "ada", "operator", now)
	if err != nil {
		t.Fatal(err)
	}
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	handler := Middleware(secret, next)

	anon := httptest.NewRequest(http.MethodGet, "/api/routes", nil)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, anon)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("anon = %d", rr.Code)
	}

	get := httptest.NewRequest(http.MethodGet, "/api/events", nil)
	get.Header.Set("Authorization", "Bearer "+viewer)
	rr = httptest.NewRecorder()
	handler.ServeHTTP(rr, get)
	if rr.Code != http.StatusNoContent {
		t.Fatalf("viewer get = %d", rr.Code)
	}

	post := httptest.NewRequest(http.MethodPost, "/api/events/11111111-1111-1111-1111-111111111111/heal", nil)
	post.Header.Set("Authorization", "Bearer "+viewer)
	rr = httptest.NewRecorder()
	handler.ServeHTTP(rr, post)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("viewer post = %d", rr.Code)
	}

	heal := httptest.NewRequest(http.MethodPost, "/api/events/11111111-1111-1111-1111-111111111111/heal", nil)
	heal.Header.Set("Authorization", "Bearer "+operator)
	rr = httptest.NewRecorder()
	handler.ServeHTTP(rr, heal)
	if rr.Code != http.StatusNoContent {
		t.Fatalf("operator post = %d", rr.Code)
	}
}
