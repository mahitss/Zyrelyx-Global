package security

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestRedactNestedSecretsWithoutMutatingInput(t *testing.T) {
	original := map[string]any{
		"order_id": "ord_1",
		"password": "hunter2",
		"nested": map[string]any{
			"api_key": "sk_live_secret",
			"note":    "keep",
			"items": []any{
				"ada@example.com",
				"eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.payload.signature",
				map[string]any{"card_number": "4242424242424242"},
			},
		},
		"amount_cents": 1250.0,
	}
	before, err := json.Marshal(original)
	if err != nil {
		t.Fatal(err)
	}

	redacted, ok := Redact(original).(map[string]any)
	if !ok {
		t.Fatal("redacted value was not an object")
	}
	after, err := json.Marshal(original)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatalf("input changed\nbefore %s\nafter %s", before, after)
	}

	if redacted["password"] != RedactedSecret {
		t.Fatalf("password = %#v", redacted["password"])
	}
	if redacted["order_id"] != "ord_1" || redacted["amount_cents"] != 1250.0 {
		t.Fatalf("plain fields changed: %#v", redacted)
	}
	nested := redacted["nested"].(map[string]any)
	if nested["api_key"] != RedactedSecret {
		t.Fatalf("api_key = %#v", nested["api_key"])
	}
	if nested["note"] != "keep" {
		t.Fatalf("note = %#v", nested["note"])
	}
	items := nested["items"].([]any)
	if items[0] != "***@example.com" {
		t.Fatalf("email = %#v", items[0])
	}
	if items[1] != RedactedToken {
		t.Fatalf("jwt = %#v", items[1])
	}
	card := items[2].(map[string]any)
	if card["card_number"] != RedactedSecret {
		t.Fatalf("card = %#v", card["card_number"])
	}
}

func TestRedactTokenPrefixes(t *testing.T) {
	values := []string{"sk_test_123", "pk_live_123", "ghp_abcdefghijklmnopqrst", "xoxb-123"}
	for _, value := range values {
		if got := redactString(value); got != RedactedToken {
			t.Fatalf("%s -> %s", value, got)
		}
	}
	if got := redactString("Bearer eyJabc.def.ghi"); got != RedactedToken {
		t.Fatalf("bearer -> %s", got)
	}
}
