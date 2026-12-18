package store

import (
	"encoding/json"
	"time"
)

// Route is a webhook route. Secret material is not part of the public API model.
type Route struct {
	ID                     string
	Slug                   string
	Name                   string
	UpstreamSecretHash     string
	UpstreamSecretEnc      string
	DownstreamURL          string
	ExpectedSchema         json.RawMessage
	ActiveTransformVersion *int32
	RiskTier               string
	Status                 string
	CreatedAt              time.Time
	UpdatedAt              time.Time
}

// PublicRoute is safe to return from the control API.
type PublicRoute struct {
	ID                     string          `json:"id"`
	Slug                   string          `json:"slug"`
	Name                   string          `json:"name"`
	DownstreamURL          string          `json:"downstream_url"`
	ExpectedSchema         json.RawMessage `json:"expected_schema"`
	RiskTier               string          `json:"risk_tier"`
	Status                 string          `json:"status"`
	ActiveTransformVersion *int32          `json:"active_transform_version,omitempty"`
	CreatedAt              time.Time       `json:"created_at"`
	UpdatedAt              time.Time       `json:"updated_at"`
}

// Public returns the route without signing-secret fields.
func (r Route) Public() PublicRoute {
	schema := r.ExpectedSchema
	if len(schema) == 0 {
		schema = json.RawMessage(`{}`)
	}
	return PublicRoute{
		ID:                     r.ID,
		Slug:                   r.Slug,
		Name:                   r.Name,
		DownstreamURL:          r.DownstreamURL,
		ExpectedSchema:         schema,
		RiskTier:               r.RiskTier,
		Status:                 r.Status,
		ActiveTransformVersion: r.ActiveTransformVersion,
		CreatedAt:              r.CreatedAt,
		UpdatedAt:              r.UpdatedAt,
	}
}

// NewRoute is the write model for CreateRoute.
type NewRoute struct {
	Slug               string
	Name               string
	UpstreamSecretHash string
	UpstreamSecretEnc  string
	DownstreamURL      string
	ExpectedSchema     json.RawMessage
	RiskTier           string
}

// Event is a stored webhook attempt. Ciphertext is intentionally absent.
type Event struct {
	ID              string          `json:"id"`
	RouteID         string          `json:"route_id"`
	IdempotencyKey  string          `json:"idempotency_key"`
	RedactedPayload json.RawMessage `json:"redacted_payload"`
	SignatureValid  bool            `json:"signature_valid"`
	Status          string          `json:"status"`
	HTTPStatus      *int32          `json:"http_status,omitempty"`
	ErrorReason     string          `json:"error_reason,omitempty"`
	AttemptCount    int32           `json:"attempt_count"`
	CreatedAt       time.Time       `json:"created_at"`
	UpdatedAt       time.Time       `json:"updated_at"`
}

// NewEvent is the first persisted state, before delivery.
type NewEvent struct {
	RouteID            string
	IdempotencyKey     string
	RawHeaders         json.RawMessage
	RedactedPayload    json.RawMessage
	OriginalPayloadEnc string
	SignatureValid     bool
}

// Delivery is the outcome of one forward attempt.
type Delivery struct {
	Status      string
	HTTPStatus  *int32
	ErrorReason string
}

// AuditEntry is one append-only audit row. Hashes are filled by the database trigger.
type AuditEntry struct {
	ID           int64           `json:"id"`
	Actor        string          `json:"actor"`
	Action       string          `json:"action"`
	ResourceType string          `json:"resource_type"`
	ResourceID   string          `json:"resource_id,omitempty"`
	Metadata     json.RawMessage `json:"metadata"`
	PrevHash     string          `json:"prev_hash"`
	EntryHash    string          `json:"entry_hash"`
	CreatedAt    time.Time       `json:"created_at"`
}

// NewAudit is written by the gateway. prev_hash and entry_hash are left to the trigger.
type NewAudit struct {
	Actor        string
	Action       string
	ResourceType string
	ResourceID   string
	Metadata     json.RawMessage
}

// EventFilter selects a page of webhook events.
type EventFilter struct {
	RouteID string
	Status  string
	Limit   int
}
