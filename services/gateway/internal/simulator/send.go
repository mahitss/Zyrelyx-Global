// Package simulator signs a scenario payload and posts it through ingress.
package simulator

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"suturehook/gateway/internal/security"
)

// Result is the ingress response.
type Result struct {
	Status int             `json:"status"`
	Body   json.RawMessage `json:"body"`
}

// Sender fires a real signed webhook at the gateway ingress URL.
type Sender struct {
	SecretFor func(ctx context.Context, slug string) (string, error)
	Box       *security.Box
	BaseURL   string
	Client    *http.Client
}

// Send builds one of the three scenarios and returns the ingress response.
func (s *Sender) Send(ctx context.Context, slug, scenario string) (Result, error) {
	body, err := scenarioBody(scenario)
	if err != nil {
		return Result{}, err
	}
	enc, err := s.SecretFor(ctx, slug)
	if err != nil {
		return Result{}, err
	}
	if s.Box == nil {
		return Result{}, fmt.Errorf("encryption is not configured")
	}
	secret, err := s.Box.Decrypt(enc)
	if err != nil {
		return Result{}, err
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return Result{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(s.BaseURL, "/")+"/ingress/"+slug, bytes.NewReader(raw))
	if err != nil {
		return Result{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-SutureHook-Signature", security.Sign(secret, raw))
	req.Header.Set("Idempotency-Key", "sim-"+scenario+"-"+strconv.FormatInt(time.Now().UnixNano(), 36))
	client := s.Client
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return Result{}, err
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return Result{}, err
	}
	if !json.Valid(payload) {
		payload = []byte(`{"raw":true}`)
	}
	return Result{Status: resp.StatusCode, Body: payload}, nil
}

func scenarioBody(scenario string) (map[string]any, error) {
	switch scenario {
	case "valid":
		return map[string]any{
			"order_id": "ord_sim", "customer_email": "ada@example.com", "amount_cents": 1250, "currency": "USD",
		}, nil
	case "drift_rename_and_type":
		return map[string]any{
			"order_id": "ord_drift", "buyer_email": "ada@example.com", "amount_cents": "129.50",
		}, nil
	case "drift_missing_required":
		return map[string]any{
			"order_id": "ord_missing", "amount_cents": 1250, "currency": "USD",
		}, nil
	default:
		return nil, fmt.Errorf("unknown scenario")
	}
}
