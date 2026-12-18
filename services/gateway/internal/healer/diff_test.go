package healer

import (
	"encoding/json"
	"testing"
)

func TestContractDiffRenameAndCents(t *testing.T) {
	payload := json.RawMessage(`{"buyer_email":"ada@example.com","amount_cents":"129.50","note":"keep"}`)
	schema := json.RawMessage(`{"customer_email":"string","amount_cents":"integer"}`)
	diff, err := ContractDiff(payload, schema)
	if err != nil {
		t.Fatal(err)
	}
	if len(diff.Renames) != 1 || diff.Renames[0].From != "buyer_email" || diff.Renames[0].To != "customer_email" {
		t.Fatalf("renames = %#v", diff.Renames)
	}
	if len(diff.Coercions) != 1 || diff.Coercions[0].Path != "amount_cents" || diff.Coercions[0].TargetType != "integer_cents" {
		t.Fatalf("coercions = %#v", diff.Coercions)
	}
	if len(diff.Missing) != 1 || diff.Missing[0] != "customer_email" {
		t.Fatalf("missing = %#v", diff.Missing)
	}
}

func TestDeterministicRulesFromDiff(t *testing.T) {
	diff := Diff{
		Renames:   []Rename{{From: "buyer_email", To: "customer_email"}},
		Coercions: []Coercion{{Path: "amount_cents", TargetType: "integer_cents"}},
	}
	rules := DeterministicRules(diff)
	if len(rules) != 2 || rules[0].Op != "rename" || rules[1].Op != "coerce" || rules[1].TargetType != "integer_cents" {
		t.Fatalf("rules = %#v", rules)
	}
}
