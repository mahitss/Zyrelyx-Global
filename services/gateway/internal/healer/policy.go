package healer

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

// Report is the Rust sandbox response.
type Report struct {
	Transformed       json.RawMessage `json:"transformed_payload"`
	Valid             bool            `json:"valid_against_schema"`
	SchemaErrors      []string        `json:"schema_errors"`
	AdversarialChecks []struct {
		Name string `json:"name"`
		OK   bool   `json:"ok"`
	} `json:"adversarial_checks"`
	BlastRadius int  `json:"blast_radius_score"`
	SafeToStage bool `json:"safe_to_stage"`
}

// Evaluator runs the pure sandbox.
type Evaluator interface {
	Evaluate(ctx context.Context, rules []Rule, payload, schema json.RawMessage, totalFields int) (Report, error)
}

// HTTPEvaluator calls POST /v1/evaluate.
type HTTPEvaluator struct {
	BaseURL string
	Client  *http.Client
}

// Evaluate posts redacted JSON only.
func (h HTTPEvaluator) Evaluate(ctx context.Context, rules []Rule, payload, schema json.RawMessage, totalFields int) (Report, error) {
	if h.BaseURL == "" {
		return Report{}, fmt.Errorf("policy engine url is not configured")
	}
	body, err := json.Marshal(map[string]any{
		"rules":           rules,
		"sample_payload":  json.RawMessage(payload),
		"expected_schema": json.RawMessage(schema),
		"total_fields":    totalFields,
	})
	if err != nil {
		return Report{}, err
	}
	client := h.Client
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, stringsTrim(h.BaseURL)+"/v1/evaluate", bytes.NewReader(body))
	if err != nil {
		return Report{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return Report{}, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return Report{}, err
	}
	if resp.StatusCode != http.StatusOK {
		return Report{}, fmt.Errorf("policy engine status %d", resp.StatusCode)
	}
	var report Report
	if err := json.Unmarshal(raw, &report); err != nil {
		return Report{}, err
	}
	if report.BlastRadius < 0 || report.BlastRadius > 100 {
		return Report{}, fmt.Errorf("blast radius out of range")
	}
	return report, nil
}

func stringsTrim(value string) string {
	for len(value) > 0 && value[len(value)-1] == '/' {
		value = value[:len(value)-1]
	}
	return value
}
