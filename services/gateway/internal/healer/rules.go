package healer

import (
	"encoding/json"
	"fmt"
)

const maxRules = 20

// Rule is one declarative transform op.
type Rule struct {
	Op         string          `json:"op"`
	From       string          `json:"from,omitempty"`
	To         string          `json:"to,omitempty"`
	Path       string          `json:"path,omitempty"`
	TargetType string          `json:"target_type,omitempty"`
	Value      json.RawMessage `json:"value,omitempty"`
}

// DeterministicRules builds the offline rule set from a contract diff.
func DeterministicRules(diff Diff) []Rule {
	rules := make([]Rule, 0, len(diff.Renames)+len(diff.Coercions))
	for _, rename := range diff.Renames {
		rules = append(rules, Rule{Op: "rename", From: rename.From, To: rename.To})
	}
	for _, coercion := range diff.Coercions {
		rules = append(rules, Rule{Op: "coerce", Path: coercion.Path, TargetType: coercion.TargetType})
	}
	for _, missing := range diff.Missing {
		if missing == "currency" && !renameTargets(diff, "currency") {
			rules = append(rules, Rule{Op: "default", Path: "currency", Value: json.RawMessage(`"USD"`)})
		}
	}
	if len(rules) > maxRules {
		return rules[:maxRules]
	}
	return rules
}

func renameTargets(diff Diff, field string) bool {
	for _, rename := range diff.Renames {
		if rename.To == field {
			return true
		}
	}
	return false
}

// ValidateRules accepts only the five declarative ops and at most 20 rules.
func ValidateRules(rules []Rule) error {
	if len(rules) > maxRules {
		return fmt.Errorf("too many rules")
	}
	for _, rule := range rules {
		switch rule.Op {
		case "rename":
			if rule.From == "" || rule.To == "" {
				return fmt.Errorf("rename requires from and to")
			}
		case "coerce":
			switch rule.TargetType {
			case "integer_cents", "integer", "string", "boolean":
			default:
				return fmt.Errorf("invalid coerce target")
			}
			if rule.Path == "" {
				return fmt.Errorf("coerce requires path")
			}
		case "default":
			if rule.Path == "" || len(rule.Value) == 0 {
				return fmt.Errorf("default requires path and value")
			}
		case "drop":
			if rule.Path == "" {
				return fmt.Errorf("drop requires path")
			}
		case "extract_nested":
			if rule.From == "" || rule.To == "" {
				return fmt.Errorf("extract_nested requires from and to")
			}
		default:
			return fmt.Errorf("unknown op %s", rule.Op)
		}
	}
	return nil
}

// ParseRules validates a JSON rule array.
func ParseRules(raw []byte) ([]Rule, error) {
	var rules []Rule
	if err := json.Unmarshal(raw, &rules); err != nil {
		return nil, err
	}
	if err := ValidateRules(rules); err != nil {
		return nil, err
	}
	return rules, nil
}
