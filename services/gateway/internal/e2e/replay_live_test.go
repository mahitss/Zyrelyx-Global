package e2e

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"testing"
	"time"

	"suturehook/gateway/internal/security"
)

func TestLiveHealApproveReplayHotPatchRollback(t *testing.T) {
	if os.Getenv("SUTUREHOOK_E2E") != "1" {
		t.Skip("set SUTUREHOOK_E2E=1 to run the live replay test")
	}
	gatewayURL := os.Getenv("E2E_GATEWAY_URL")
	consumerURL := os.Getenv("E2E_CONSUMER_URL")
	if gatewayURL == "" || consumerURL == "" {
		t.Fatal("E2E_GATEWAY_URL and E2E_CONSUMER_URL are required")
	}
	secret := "route-signing-secret-e2e"
	client := &http.Client{Timeout: 20 * time.Second}
	loginControlPlane(t, client, gatewayURL)
	schema := map[string]string{
		"order_id": "string", "customer_email": "string", "amount_cents": "integer", "currency": "string",
	}
	create := map[string]any{
		"slug": "orders-heal", "name": "Orders heal", "signing_secret": secret,
		"downstream_url": consumerURL, "risk_tier": "high", "expected_schema": schema,
	}
	raw, _ := json.Marshal(create)
	created := mustDo(t, client, http.MethodPost, gatewayURL+"/api/routes", raw, "")
	if created.StatusCode != http.StatusCreated {
		t.Fatalf("create = %d %s", created.StatusCode, created.Body)
	}
	var route struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal([]byte(created.Body), &route); err != nil || route.ID == "" {
		t.Fatalf("route json: %v %s", err, created.Body)
	}

	valid := []byte(`{"order_id":"ord_ok","customer_email":"ada@example.com","amount_cents":1250,"currency":"USD"}`)
	okResp := mustDo(t, client, http.MethodPost, gatewayURL+"/ingress/orders-heal", valid, security.Sign([]byte(secret), valid))
	if okResp.StatusCode != http.StatusOK {
		t.Fatalf("valid = %d %s", okResp.StatusCode, okResp.Body)
	}

	drift := []byte(`{"order_id":"ord_drift","buyer_email":"ada@example.com","amount_cents":"129.50"}`)
	quarantine := mustDo(t, client, http.MethodPost, gatewayURL+"/ingress/orders-heal", drift, security.Sign([]byte(secret), drift))
	if quarantine.StatusCode != http.StatusAccepted {
		t.Fatalf("drift = %d %s", quarantine.StatusCode, quarantine.Body)
	}
	var qbody struct {
		EventID string `json:"event_id"`
	}
	if err := json.Unmarshal([]byte(quarantine.Body), &qbody); err != nil || qbody.EventID == "" {
		t.Fatalf("quarantine json: %v %s", err, quarantine.Body)
	}

	healed := mustDo(t, client, http.MethodPost, gatewayURL+"/api/events/"+qbody.EventID+"/heal", nil, "")
	if healed.StatusCode != http.StatusCreated || !bytes.Contains([]byte(healed.Body), []byte(`"pending_approval"`)) {
		t.Fatalf("heal = %d %s", healed.StatusCode, healed.Body)
	}
	approvals := mustDo(t, client, http.MethodGet, gatewayURL+"/api/approvals?decision=pending", nil, "")
	var inbox struct {
		Approvals []struct {
			ID                 string `json:"id"`
			TransformVersionID string `json:"transform_version_id"`
			RouteID            string `json:"route_id"`
		} `json:"approvals"`
	}
	if err := json.Unmarshal([]byte(approvals.Body), &inbox); err != nil || len(inbox.Approvals) == 0 {
		t.Fatalf("approvals = %d %s err=%v", approvals.StatusCode, approvals.Body, err)
	}
	approval := inbox.Approvals[0]
	decision := mustDo(t, client, http.MethodPost, gatewayURL+"/api/approvals/"+approval.ID+"/decision", []byte(`{"decision":"approved","decided_by":"ada","note":"canary"}`), "")
	if decision.StatusCode != http.StatusOK {
		t.Fatalf("decision = %d %s", decision.StatusCode, decision.Body)
	}
	again := mustDo(t, client, http.MethodPost, gatewayURL+"/api/approvals/"+approval.ID+"/decision", []byte(`{"decision":"approved","decided_by":"ada"}`), "")
	if again.StatusCode != http.StatusConflict {
		t.Fatalf("second decision = %d %s", again.StatusCode, again.Body)
	}

	replay := mustDo(t, client, http.MethodPost, gatewayURL+"/api/routes/"+approval.RouteID+"/transforms/"+approval.TransformVersionID+"/replay", nil, "")
	if replay.StatusCode != http.StatusOK || !bytes.Contains([]byte(replay.Body), []byte(`"promoted"`)) {
		t.Fatalf("replay = %d %s", replay.StatusCode, replay.Body)
	}

	second := []byte(`{"order_id":"ord_hot","buyer_email":"ada@example.com","amount_cents":"129.50"}`)
	hot := mustDo(t, client, http.MethodPost, gatewayURL+"/ingress/orders-heal", second, security.Sign([]byte(secret), second))
	if hot.StatusCode != http.StatusOK || !bytes.Contains([]byte(hot.Body), []byte(`"delivered"`)) {
		t.Fatalf("hot patch = %d %s", hot.StatusCode, hot.Body)
	}

	rolled := mustDo(t, client, http.MethodPost, gatewayURL+"/api/routes/"+route.ID+"/rollback", nil, "")
	if rolled.StatusCode != http.StatusOK {
		t.Fatalf("rollback = %d %s", rolled.StatusCode, rolled.Body)
	}
}
