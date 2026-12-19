package simulator

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"suturehook/gateway/internal/ingress"
	"suturehook/gateway/internal/security"
	"suturehook/gateway/internal/store"
)

func TestSimulatorValidAndDriftHitIngress(t *testing.T) {
	secret := []byte("route-signing-secret")
	box := testBox(t)
	enc, err := box.Encrypt(secret)
	if err != nil {
		t.Fatal(err)
	}
	repo := &ingressFake{route: store.Route{
		ID: "route-1", Slug: "orders", Status: "active", UpstreamSecretEnc: enc,
		DownstreamURL: "http://127.0.0.1:9/unused",
	}}
	handler := ingress.NewHandler(repo, box, true)
	downstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if string(body) == "" {
			w.WriteHeader(http.StatusUnprocessableEntity)
			return
		}
		if strings.Contains(string(body), "buyer_email") || strings.Contains(string(body), "ord_missing") {
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = w.Write([]byte(`{"error":"validation_failed"}`))
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"accepted"}`))
	}))
	defer downstream.Close()
	repo.route.DownstreamURL = downstream.URL
	handler.Client = downstream.Client()
	mux := http.NewServeMux()
	mux.Handle("POST /ingress/{slug}", handler)
	server := httptest.NewServer(mux)
	defer server.Close()

	sender := &Sender{SecretFor: func(context.Context, string) (string, error) { return enc, nil }, Box: box, BaseURL: server.URL, Client: server.Client()}
	valid, err := sender.Send(context.Background(), "orders", "valid")
	if err != nil {
		t.Fatal(err)
	}
	if valid.Status != http.StatusOK {
		t.Fatalf("valid = %d %s", valid.Status, valid.Body)
	}
	drift, err := sender.Send(context.Background(), "orders", "drift_rename_and_type")
	if err != nil {
		t.Fatal(err)
	}
	if drift.Status != http.StatusAccepted {
		t.Fatalf("drift = %d %s", drift.Status, drift.Body)
	}
	missing, err := sender.Send(context.Background(), "orders", "drift_missing_required")
	if err != nil {
		t.Fatal(err)
	}
	if missing.Status != http.StatusAccepted {
		t.Fatalf("missing = %d %s", missing.Status, missing.Body)
	}
}

func testBox(t *testing.T) *security.Box {
	t.Helper()
	key := make([]byte, 32)
	for i := range key {
		key[i] = 7
	}
	box, err := security.NewBox(key)
	if err != nil {
		t.Fatal(err)
	}
	return box
}

type ingressFake struct {
	route store.Route
}

func (f *ingressFake) GetRouteBySlug(context.Context, string) (store.Route, error) {
	return f.route, nil
}
func (f *ingressFake) InsertEvent(context.Context, store.NewEvent) (string, bool, error) {
	return "event-1", false, nil
}
func (f *ingressFake) UpdateEventDelivery(context.Context, string, store.Delivery) error {
	return nil
}
func (f *ingressFake) AppendAuditLog(context.Context, store.NewAudit) (int64, error) {
	return 1, nil
}
func (f *ingressFake) GetActiveRules(context.Context, string, int32) (json.RawMessage, error) {
	return nil, store.ErrNotFound
}
