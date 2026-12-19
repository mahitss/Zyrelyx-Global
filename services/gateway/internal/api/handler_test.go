package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"suturehook/gateway/internal/security"
	"suturehook/gateway/internal/store"
)

func TestCreateRouteRejectsPrivateURLAndListHidesCiphertext(t *testing.T) {
	box, err := security.NewBox(bytes32(0x7))
	if err != nil {
		t.Fatal(err)
	}
	repo := &fakeAPI{}
	handler := &Handler{Store: repo, Box: box, AllowPrivate: false}

	body := `{
		"slug":"orders",
		"name":"Orders",
		"signing_secret":"route-signing-secret",
		"downstream_url":"http://127.0.0.1:8081/webhooks/orders",
		"risk_tier":"medium"
	}`
	req := httptest.NewRequest(http.MethodPost, "/api/routes", strings.NewReader(body))
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("private url status = %d body=%s", rr.Code, rr.Body.String())
	}

	handler.AllowPrivate = true
	req = httptest.NewRequest(http.MethodPost, "/api/routes", strings.NewReader(body))
	rr = httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusCreated {
		t.Fatalf("create status = %d body=%s", rr.Code, rr.Body.String())
	}
	if strings.Contains(rr.Body.String(), "signing_secret") || strings.Contains(rr.Body.String(), "upstream_secret") {
		t.Fatalf("response leaked secret material: %s", rr.Body.String())
	}
	if len(repo.audits) != 1 || repo.audits[0].Action != "route.created" {
		t.Fatalf("audits = %#v", repo.audits)
	}

	repo.events = []store.Event{{
		ID:              "event-1",
		RouteID:         "11111111-1111-1111-1111-111111111111",
		RedactedPayload: json.RawMessage(`{"email":"***@example.com"}`),
		Status:          "dlq",
	}}
	req = httptest.NewRequest(http.MethodGet, "/api/events?status=dlq", nil)
	rr = httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("events status = %d", rr.Code)
	}
	if strings.Contains(rr.Body.String(), "original_payload_enc") {
		t.Fatalf("events leaked ciphertext field: %s", rr.Body.String())
	}
}

func bytes32(b byte) []byte {
	out := make([]byte, 32)
	for i := range out {
		out[i] = b
	}
	return out
}

type fakeAPI struct {
	audits []store.NewAudit
	events []store.Event
}

func (f *fakeAPI) CreateRoute(_ context.Context, in store.NewRoute) (store.Route, error) {
	if strings.Contains(in.UpstreamSecretEnc, in.UpstreamSecretHash) {
		return store.Route{}, errLeak
	}
	return store.Route{
		ID:            "route-1",
		Slug:          in.Slug,
		Name:          in.Name,
		DownstreamURL: in.DownstreamURL,
		RiskTier:      in.RiskTier,
		Status:        "active",
	}, nil
}

func (f *fakeAPI) ListRoutes(context.Context, int) ([]store.PublicRoute, error) {
	return []store.PublicRoute{}, nil
}

func (f *fakeAPI) ListEvents(context.Context, store.EventFilter) ([]store.Event, error) {
	if f.events == nil {
		return []store.Event{}, nil
	}
	return f.events, nil
}

func (f *fakeAPI) ListAuditLogs(context.Context, int) ([]store.AuditEntry, error) {
	return []store.AuditEntry{}, nil
}

func (f *fakeAPI) VerifyAuditChain(context.Context) (store.ChainReport, error) {
	return store.ChainReport{Valid: true}, nil
}

func (f *fakeAPI) ListDLQClusters(context.Context, string) ([]store.EventCluster, error) {
	return []store.EventCluster{}, nil
}

func (f *fakeAPI) AppendAuditLog(_ context.Context, in store.NewAudit) (int64, error) {
	f.audits = append(f.audits, in)
	return 1, nil
}

func (f *fakeAPI) ListHealingRuns(context.Context, string, int) ([]store.HealingRun, error) {
	return []store.HealingRun{}, nil
}

func (f *fakeAPI) GetHealingRun(context.Context, string) (store.HealingRun, error) {
	return store.HealingRun{}, store.ErrNotFound
}

func (f *fakeAPI) ListApprovals(context.Context, string, int) ([]store.Approval, error) {
	return []store.Approval{}, nil
}

var errLeak = errString("secret material echoed")

type errString string

func (e errString) Error() string { return string(e) }
