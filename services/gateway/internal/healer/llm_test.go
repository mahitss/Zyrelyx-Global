package healer

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestDeterministicFallbackAndUnknownOp(t *testing.T) {
	diff := Diff{
		Missing:   []string{"customer_email"},
		Renames:   []Rename{{From: "buyer_email", To: "customer_email"}},
		Coercions: []Coercion{{Path: "amount_cents", TargetType: "integer_cents"}},
	}
	got, err := Synthesize(context.Background(), SynthesizeInput{
		Provider: "deterministic",
		Redacted: json.RawMessage(`{"buyer_email":"***@example.com","amount_cents":"129.50"}`),
		Schema:   json.RawMessage(`{"customer_email":"string","amount_cents":"integer"}`),
		Diff:     diff,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.Provider != "deterministic" || len(got.Rules) != 2 {
		t.Fatalf("synthesis = %#v", got)
	}
	if err := ValidateRules([]Rule{{Op: "exec", Path: "amount_cents"}}); err == nil {
		t.Fatal("unknown op was accepted")
	}
}

func TestInvalidModelRulesFallBackWithoutSendingSecrets(t *testing.T) {
	var seen string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		seen = string(body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"rules\":[{\"op\":\"exec\",\"path\":\"x\"}]}"}}]}`))
	}))
	defer server.Close()

	diff := Diff{Renames: []Rename{{From: "buyer_email", To: "customer_email"}}}
	got, err := Synthesize(context.Background(), SynthesizeInput{
		Provider: "openrouter",
		APIKey:   "test-key",
		BaseURL:  server.URL,
		Redacted: json.RawMessage(`{"buyer_email":"[REDACTED_EMAIL]","password":"[REDACTED_SECRET]"}`),
		Schema:   json.RawMessage(`{"customer_email":"string"}`),
		Diff:     diff,
		HTTP:     server.Client(),
		Sleep:    func(time.Duration) {},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !got.Fallback || got.Provider != "deterministic" {
		t.Fatalf("expected fallback, got %#v", got)
	}
	if len(got.Rules) != 1 || got.Rules[0].Op != "rename" {
		t.Fatalf("rules = %#v", got.Rules)
	}
	if strings.Contains(seen, "original_payload_enc") || strings.Contains(seen, "hunter2") {
		t.Fatalf("provider saw secret material: %s", seen)
	}
}
