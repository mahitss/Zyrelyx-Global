package e2e

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"suturehook/gateway/internal/security"
)

func TestLiveIngressAgainstPostgresAndConsumer(t *testing.T) {
	if os.Getenv("SUTUREHOOK_E2E") != "1" {
		t.Skip("set SUTUREHOOK_E2E=1 to run the live data-plane test")
	}
	gatewayURL := os.Getenv("E2E_GATEWAY_URL")
	consumerURL := os.Getenv("E2E_CONSUMER_URL")
	if gatewayURL == "" || consumerURL == "" {
		t.Fatal("E2E_GATEWAY_URL and E2E_CONSUMER_URL are required")
	}
	secret := "route-signing-secret-e2e"
	client := &http.Client{Timeout: 15 * time.Second}
	loginControlPlane(t, client, gatewayURL)

	createBody := map[string]any{
		"slug":            "orders",
		"name":            "Orders",
		"signing_secret":  secret,
		"downstream_url":  consumerURL,
		"risk_tier":       "medium",
		"expected_schema": map[string]any{},
	}
	raw, _ := json.Marshal(createBody)
	resp := mustDo(t, client, http.MethodPost, gatewayURL+"/api/routes", raw, "")
	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusConflict {
		t.Fatalf("create route status = %d body=%s", resp.StatusCode, resp.Body)
	}

	ready := mustDo(t, client, http.MethodGet, gatewayURL+"/readyz", nil, "")
	if ready.StatusCode != http.StatusOK || !bytes.Contains([]byte(ready.Body), []byte(`"db":"ok"`)) {
		t.Fatalf("readyz = %d %s", ready.StatusCode, ready.Body)
	}

	valid := []byte(`{"order_id":"ord_live_1","customer_email":"ada@example.com","amount_cents":1250,"currency":"USD"}`)
	delivered := mustDo(t, client, http.MethodPost, gatewayURL+"/ingress/orders", valid, security.Sign([]byte(secret), valid))
	if delivered.StatusCode != http.StatusOK || !bytes.Contains([]byte(delivered.Body), []byte(`"delivered"`)) {
		t.Fatalf("valid ingress = %d %s", delivered.StatusCode, delivered.Body)
	}

	drift := []byte(`{"order_id":"ord_live_2","customer_email":"ada@example.com","amount_cents":"nope","currency":"USD"}`)
	quarantined := mustDo(t, client, http.MethodPost, gatewayURL+"/ingress/orders", drift, security.Sign([]byte(secret), drift))
	if quarantined.StatusCode != http.StatusAccepted || !bytes.Contains([]byte(quarantined.Body), []byte(`"quarantined"`)) {
		t.Fatalf("drift ingress = %d %s", quarantined.StatusCode, quarantined.Body)
	}

	events := mustDo(t, client, http.MethodGet, gatewayURL+"/api/events?status=dlq", nil, "")
	if events.StatusCode != http.StatusOK {
		t.Fatalf("events = %d %s", events.StatusCode, events.Body)
	}
	if bytes.Contains([]byte(events.Body), []byte("original_payload_enc")) {
		t.Fatal("event list included original_payload_enc")
	}
	if !bytes.Contains([]byte(events.Body), []byte("***@example.com")) {
		t.Fatalf("redacted email missing: %s", events.Body)
	}
	if bytes.Contains([]byte(events.Body), []byte("ada@example.com")) {
		t.Fatal("event list contained a raw email")
	}
}

type recorded struct {
	StatusCode int
	Body       string
}

func mustDo(t *testing.T, client *http.Client, method, url string, body []byte, signature string) recorded {
	t.Helper()
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-SutureHook-Signature", signature)
		req.Header.Set("Idempotency-Key", "e2e-"+security.HashSecret(string(body))[:16])
	}
	if e2eToken != "" && strings.Contains(url, "/api/") && !strings.Contains(url, "/api/auth/login") {
		req.Header.Set("Authorization", "Bearer "+e2eToken)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return recorded{StatusCode: resp.StatusCode, Body: string(payload)}
}

var e2eToken string

func loginControlPlane(t *testing.T, client *http.Client, gatewayURL string) {
	t.Helper()
	user := os.Getenv("E2E_CONTROL_USER")
	pass := os.Getenv("E2E_CONTROL_PASSWORD")
	if user == "" {
		user = os.Getenv("CONTROL_API_USER")
	}
	if pass == "" {
		pass = os.Getenv("CONTROL_API_PASSWORD")
	}
	if user == "" || pass == "" {
		t.Fatal("CONTROL_API_USER and CONTROL_API_PASSWORD are required")
	}
	raw, _ := json.Marshal(map[string]string{"username": user, "password": pass})
	resp := mustDo(t, client, http.MethodPost, gatewayURL+"/api/auth/login", raw, "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("login = %d %s", resp.StatusCode, resp.Body)
	}
	var body struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal([]byte(resp.Body), &body); err != nil || body.Token == "" {
		t.Fatalf("login token: %v body=%s", err, resp.Body)
	}
	e2eToken = body.Token
}
