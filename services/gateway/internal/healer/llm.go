package healer

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// SynthesizeInput is the only payload a model is allowed to see.
type SynthesizeInput struct {
	Provider string
	APIKey   string
	Model    string
	BaseURL  string
	Redacted json.RawMessage
	Schema   json.RawMessage
	Diff     Diff
	HTTP     *http.Client
	Sleep    func(time.Duration)
}

// Synthesis records which provider produced the rules.
type Synthesis struct {
	Rules    []Rule
	Provider string
	Fallback bool
	Attempts int
}

// Synthesize asks the configured provider, then falls back to deterministic rules.
func Synthesize(ctx context.Context, in SynthesizeInput) (Synthesis, error) {
	local := DeterministicRules(in.Diff)
	if err := ValidateRules(local); err != nil {
		return Synthesis{}, err
	}
	provider := strings.ToLower(strings.TrimSpace(in.Provider))
	if provider == "" || provider == "deterministic" || strings.TrimSpace(in.APIKey) == "" {
		return Synthesis{Rules: local, Provider: "deterministic", Fallback: provider != "" && provider != "deterministic", Attempts: 0}, nil
	}
	rules, attempts, err := callProvider(ctx, in)
	if err != nil {
		return Synthesis{Rules: local, Provider: "deterministic", Fallback: true, Attempts: attempts}, nil
	}
	return Synthesis{Rules: rules, Provider: provider, Attempts: attempts}, nil
}

func callProvider(ctx context.Context, in SynthesizeInput) ([]Rule, int, error) {
	client := in.HTTP
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	sleep := in.Sleep
	if sleep == nil {
		sleep = time.Sleep
	}
	backoffs := []time.Duration{0, 200 * time.Millisecond, 800 * time.Millisecond}
	var last error
	attempts := 0
	for i := 0; i < 3; i++ {
		if backoffs[i] > 0 {
			sleep(backoffs[i])
		}
		attempts++
		attemptCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		raw, err := postProvider(attemptCtx, client, in)
		cancel()
		if err != nil {
			last = err
			continue
		}
		rules, err := rulesFromModel(raw)
		if err != nil {
			return nil, attempts, err
		}
		return rules, attempts, nil
	}
	return nil, attempts, last
}

func postProvider(ctx context.Context, client *http.Client, in SynthesizeInput) ([]byte, error) {
	prompt, err := prompt(in)
	if err != nil {
		return nil, err
	}
	var url string
	var body []byte
	switch strings.ToLower(in.Provider) {
	case "openrouter":
		url = strings.TrimRight(in.BaseURL, "/")
		if url == "" {
			url = "https://openrouter.ai/api/v1/chat/completions"
		}
		model := in.Model
		if model == "" {
			model = "google/gemini-2.5-flash"
		}
		body, _ = json.Marshal(map[string]any{
			"model":           model,
			"messages":        []map[string]string{{"role": "user", "content": prompt}},
			"response_format": map[string]string{"type": "json_object"},
		})
	case "gemini":
		model := in.Model
		if model == "" {
			model = "gemini-2.5-flash"
		}
		base := strings.TrimRight(in.BaseURL, "/")
		if base == "" {
			base = "https://generativelanguage.googleapis.com/v1beta/models/" + model + ":generateContent"
		}
		url = base + "?key=" + in.APIKey
		body, _ = json.Marshal(map[string]any{
			"contents":         []map[string]any{{"parts": []map[string]string{{"text": prompt}}}},
			"generationConfig": map[string]string{"responseMimeType": "application/json"},
		})
	default:
		return nil, fmt.Errorf("unknown provider")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if strings.EqualFold(in.Provider, "openrouter") {
		req.Header.Set("Authorization", "Bearer "+in.APIKey)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("provider status %d", resp.StatusCode)
	}
	return payload, nil
}

func prompt(in SynthesizeInput) (string, error) {
	redacted := in.Redacted
	if len(redacted) > 32<<10 {
		redacted = redacted[:32<<10]
	}
	packet := map[string]any{
		"redacted_payload": json.RawMessage(redacted),
		"expected_schema":  json.RawMessage(in.Schema),
		"diff":             in.Diff,
	}
	raw, err := json.Marshal(packet)
	if err != nil {
		return "", err
	}
	return "Return JSON {\"rules\":[...]} using only rename, coerce, default, drop, extract_nested. Context: " + string(raw), nil
}

func rulesFromModel(raw []byte) ([]Rule, error) {
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return nil, err
	}
	if text := extractText(envelope); text != "" {
		return parseRuleObject([]byte(text))
	}
	if rules, ok := envelope["rules"]; ok {
		return ParseRules(rules)
	}
	return nil, fmt.Errorf("model response has no rules")
}

func extractText(envelope map[string]json.RawMessage) string {
	if choices, ok := envelope["choices"]; ok {
		var items []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		}
		if json.Unmarshal(choices, &items) == nil && len(items) > 0 {
			return items[0].Message.Content
		}
	}
	if candidates, ok := envelope["candidates"]; ok {
		var items []struct {
			Content struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"content"`
		}
		if json.Unmarshal(candidates, &items) == nil && len(items) > 0 && len(items[0].Content.Parts) > 0 {
			return items[0].Content.Parts[0].Text
		}
	}
	return ""
}

func parseRuleObject(raw []byte) ([]Rule, error) {
	var wrapped struct {
		Rules []Rule `json:"rules"`
	}
	if err := json.Unmarshal(raw, &wrapped); err != nil {
		return ParseRules(raw)
	}
	if err := ValidateRules(wrapped.Rules); err != nil {
		return nil, err
	}
	return wrapped.Rules, nil
}
