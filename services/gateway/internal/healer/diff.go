// Package healer turns a quarantined event into a verified transform.
package healer

import (
	"encoding/json"
	"strings"
)

// Diff is the contract agent's deterministic comparison.
type Diff struct {
	Missing        []string   `json:"missing"`
	TypeMismatches []Mismatch `json:"type_mismatches"`
	Extra          []string   `json:"extra"`
	Renames        []Rename   `json:"renames"`
	Coercions      []Coercion `json:"coercions"`
}

// Mismatch is a required field whose value has the wrong JSON type.
type Mismatch struct {
	Field    string `json:"field"`
	Expected string `json:"expected"`
	Actual   string `json:"actual"`
}

// Rename is a likely field move from an extra key to a missing required key.
type Rename struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// Coercion is a value that can be converted in place.
type Coercion struct {
	Path       string `json:"path"`
	TargetType string `json:"target_type"`
}

// ContractDiff compares a redacted payload with the route schema.
func ContractDiff(payload, schema json.RawMessage) (Diff, error) {
	var body map[string]any
	if len(payload) == 0 {
		body = map[string]any{}
	} else if err := json.Unmarshal(payload, &body); err != nil {
		return Diff{}, err
	}
	required, types := schemaFields(schema)
	diff := Diff{Missing: []string{}, TypeMismatches: []Mismatch{}, Extra: []string{}, Renames: []Rename{}, Coercions: []Coercion{}}
	present := map[string]struct{}{}
	for key := range body {
		present[key] = struct{}{}
	}
	requiredSet := map[string]struct{}{}
	for _, key := range required {
		requiredSet[key] = struct{}{}
		value, ok := body[key]
		if !ok || value == nil {
			diff.Missing = append(diff.Missing, key)
			continue
		}
		expected := types[key]
		if expected != "" && !typeMatches(value, expected) {
			diff.TypeMismatches = append(diff.TypeMismatches, Mismatch{Field: key, Expected: expected, Actual: jsonKind(value)})
			if expected == "integer" {
				if target, ok := centsOrInteger(value); ok {
					diff.Coercions = append(diff.Coercions, Coercion{Path: key, TargetType: target})
				}
			}
		}
	}
	for key := range body {
		if _, ok := requiredSet[key]; !ok && types[key] == "" {
			diff.Extra = append(diff.Extra, key)
		}
	}
	diff.Renames = renameCandidates(diff.Missing, diff.Extra)
	return diff, nil
}

func schemaFields(raw json.RawMessage) ([]string, map[string]string) {
	types := map[string]string{}
	var required []string
	if len(raw) == 0 {
		return required, types
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil {
		return required, types
	}
	if typed, ok := obj["types"]; ok {
		var typeMap map[string]string
		if json.Unmarshal(typed, &typeMap) == nil {
			types = typeMap
		}
		if req, ok := obj["required"]; ok {
			_ = json.Unmarshal(req, &required)
		}
		if len(required) == 0 {
			for key := range types {
				required = append(required, key)
			}
		}
		return required, types
	}
	for key, value := range obj {
		if key == "required" || key == "types" {
			continue
		}
		var kind string
		if json.Unmarshal(value, &kind) == nil && kind != "" {
			types[key] = kind
			required = append(required, key)
		}
	}
	return required, types
}

func typeMatches(value any, expected string) bool {
	switch expected {
	case "string":
		_, ok := value.(string)
		return ok
	case "integer":
		_, ok := asInt(value)
		return ok
	case "number":
		_, ok := value.(float64)
		return ok
	case "boolean":
		_, ok := value.(bool)
		return ok
	default:
		return true
	}
}

func asInt(value any) (int64, bool) {
	number, ok := value.(float64)
	if !ok || number != float64(int64(number)) {
		return 0, false
	}
	return int64(number), true
}

func centsOrInteger(value any) (string, bool) {
	text, ok := value.(string)
	if !ok {
		return "", false
	}
	if strings.Contains(text, ".") {
		return "integer_cents", true
	}
	return "integer", true
}

func jsonKind(value any) string {
	switch value.(type) {
	case string:
		return "string"
	case float64:
		return "number"
	case bool:
		return "boolean"
	case nil:
		return "null"
	case map[string]any:
		return "object"
	case []any:
		return "array"
	default:
		return "unknown"
	}
}

func renameCandidates(missing, extra []string) []Rename {
	used := map[string]struct{}{}
	var out []Rename
	for _, target := range missing {
		token := lastToken(target)
		if token == "" {
			continue
		}
		var match string
		count := 0
		for _, candidate := range extra {
			if _, taken := used[candidate]; taken {
				continue
			}
			if lastToken(candidate) == token {
				match = candidate
				count++
			}
		}
		if count == 1 {
			used[match] = struct{}{}
			out = append(out, Rename{From: match, To: target})
		}
	}
	return out
}

func lastToken(name string) string {
	name = strings.ToLower(name)
	if i := strings.LastIndex(name, "_"); i >= 0 && i < len(name)-1 {
		return name[i+1:]
	}
	return name
}
