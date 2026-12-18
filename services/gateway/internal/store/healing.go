package store

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// RouteSummary is the route data the healer is allowed to see. No signing secret.
type RouteSummary struct {
	ID             string
	Slug           string
	ExpectedSchema json.RawMessage
	RiskTier       string
	Status         string
}

// TransformVersion is a proposed rule set.
type TransformVersion struct {
	ID                 string          `json:"id"`
	RouteID            string          `json:"route_id"`
	Version            int32           `json:"version"`
	Rules              json.RawMessage `json:"rules"`
	Status             string          `json:"status"`
	CreatedBy          string          `json:"created_by"`
	VerificationReport json.RawMessage `json:"verification_report,omitempty"`
	BlastRadiusScore   int32           `json:"blast_radius_score"`
	CreatedAt          time.Time       `json:"created_at"`
}

// HealingRun is one orchestrated attempt.
type HealingRun struct {
	ID                  string            `json:"id"`
	RouteID             string            `json:"route_id"`
	TriggerEventID      string            `json:"trigger_event_id"`
	State               string            `json:"state"`
	AgentTrace          json.RawMessage   `json:"agent_trace"`
	ProposedTransformID string            `json:"proposed_transform_id,omitempty"`
	ErrorMessage        string            `json:"error_message,omitempty"`
	StartedAt           time.Time         `json:"started_at"`
	CompletedAt         *time.Time        `json:"completed_at,omitempty"`
	ProposedTransform   *TransformVersion `json:"proposed_transform,omitempty"`
}

// Approval is a policy-gate decision row.
type Approval struct {
	ID                 string     `json:"id"`
	HealingRunID       string     `json:"healing_run_id"`
	TransformVersionID string     `json:"transform_version_id"`
	RouteID            string     `json:"route_id"`
	Decision           string     `json:"decision"`
	DecidedBy          string     `json:"decided_by,omitempty"`
	DecisionNote       string     `json:"decision_note,omitempty"`
	CreatedAt          time.Time  `json:"created_at"`
	DecidedAt          *time.Time `json:"decided_at,omitempty"`
}

// GetEvent loads one event without the encrypted payload column.
func (s *Store) GetEvent(ctx context.Context, id string) (Event, error) {
	const query = `
		SELECT id::text, route_id::text, idempotency_key, redacted_payload, signature_valid, status,
			http_status, COALESCE(error_reason, ''), attempt_count, created_at, updated_at
		FROM webhook_events WHERE id = $1::uuid`
	var event Event
	err := s.pool.QueryRow(ctx, query, id).Scan(
		&event.ID, &event.RouteID, &event.IdempotencyKey, &event.RedactedPayload, &event.SignatureValid,
		&event.Status, &event.HTTPStatus, &event.ErrorReason, &event.AttemptCount, &event.CreatedAt, &event.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return Event{}, ErrNotFound
	}
	return event, err
}

// GetRouteSummary loads heal inputs and does not select secret columns.
func (s *Store) GetRouteSummary(ctx context.Context, id string) (RouteSummary, error) {
	const query = `
		SELECT id::text, slug, expected_schema, risk_tier, status
		FROM routes WHERE id = $1::uuid`
	var route RouteSummary
	err := s.pool.QueryRow(ctx, query, id).Scan(&route.ID, &route.Slug, &route.ExpectedSchema, &route.RiskTier, &route.Status)
	if errors.Is(err, pgx.ErrNoRows) {
		return RouteSummary{}, ErrNotFound
	}
	return route, err
}

// CreateHealingRun inserts a queued run.
func (s *Store) CreateHealingRun(ctx context.Context, routeID, eventID string) (HealingRun, error) {
	const query = `
		INSERT INTO healing_runs (route_id, trigger_event_id, state, agent_trace)
		VALUES ($1::uuid, $2::uuid, 'queued', '[]'::jsonb)
		RETURNING id::text, route_id::text, trigger_event_id::text, state, agent_trace, started_at`
	var run HealingRun
	err := s.pool.QueryRow(ctx, query, routeID, eventID).Scan(
		&run.ID, &run.RouteID, &run.TriggerEventID, &run.State, &run.AgentTrace, &run.StartedAt,
	)
	return run, err
}

// UpdateHealingRun persists the orchestrator state.
func (s *Store) UpdateHealingRun(ctx context.Context, run HealingRun) error {
	trace := run.AgentTrace
	if len(trace) == 0 {
		trace = []byte(`[]`)
	}
	tag, err := s.pool.Exec(ctx, `
		UPDATE healing_runs
		SET state = $2,
			agent_trace = $3::jsonb,
			proposed_transform_id = NULLIF($4, '')::uuid,
			error_message = NULLIF($5, ''),
			completed_at = $6
		WHERE id = $1::uuid`,
		run.ID, run.State, string(trace), run.ProposedTransformID, run.ErrorMessage, run.CompletedAt,
	)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// GetHealingRun loads one run and its proposed transform when present.
func (s *Store) GetHealingRun(ctx context.Context, id string) (HealingRun, error) {
	const query = `
		SELECT id::text, route_id::text, trigger_event_id::text, state, agent_trace,
			COALESCE(proposed_transform_id::text, ''), COALESCE(error_message, ''), started_at, completed_at
		FROM healing_runs WHERE id = $1::uuid`
	var run HealingRun
	err := s.pool.QueryRow(ctx, query, id).Scan(
		&run.ID, &run.RouteID, &run.TriggerEventID, &run.State, &run.AgentTrace,
		&run.ProposedTransformID, &run.ErrorMessage, &run.StartedAt, &run.CompletedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return HealingRun{}, ErrNotFound
	}
	if err != nil {
		return HealingRun{}, err
	}
	if run.ProposedTransformID != "" {
		version, err := s.GetTransformVersion(ctx, run.ProposedTransformID)
		if err != nil {
			return HealingRun{}, err
		}
		run.ProposedTransform = &version
	}
	return run, nil
}

// ListHealingRuns returns newest runs, optionally for one route.
func (s *Store) ListHealingRuns(ctx context.Context, routeID string, limit int) ([]HealingRun, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	query := `
		SELECT id::text, route_id::text, trigger_event_id::text, state, agent_trace,
			COALESCE(proposed_transform_id::text, ''), COALESCE(error_message, ''), started_at, completed_at
		FROM healing_runs WHERE TRUE`
	args := []any{}
	if routeID != "" {
		args = append(args, routeID)
		query += ` AND route_id = $1::uuid`
	}
	args = append(args, limit)
	query += ` ORDER BY started_at DESC LIMIT $` + itoa(len(args))
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []HealingRun{}
	for rows.Next() {
		var run HealingRun
		if err := rows.Scan(
			&run.ID, &run.RouteID, &run.TriggerEventID, &run.State, &run.AgentTrace,
			&run.ProposedTransformID, &run.ErrorMessage, &run.StartedAt, &run.CompletedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, run)
	}
	return out, rows.Err()
}

// CreateTransformVersion inserts the next version for a route.
func (s *Store) CreateTransformVersion(ctx context.Context, routeID string, rules, report json.RawMessage, status string, score int32) (TransformVersion, error) {
	if len(rules) == 0 {
		rules = []byte(`[]`)
	}
	const query = `
		INSERT INTO transform_versions (route_id, version, rules, status, created_by, verification_report, blast_radius_score)
		SELECT $1::uuid,
			COALESCE((SELECT MAX(version) FROM transform_versions WHERE route_id = $1::uuid), 0) + 1,
			$2::jsonb, $3, 'healer', $4::jsonb, $5
		RETURNING id::text, route_id::text, version, rules, status, created_by, verification_report, blast_radius_score, created_at`
	var version TransformVersion
	err := s.pool.QueryRow(ctx, query, routeID, string(rules), status, string(report), score).Scan(
		&version.ID, &version.RouteID, &version.Version, &version.Rules, &version.Status,
		&version.CreatedBy, &version.VerificationReport, &version.BlastRadiusScore, &version.CreatedAt,
	)
	return version, err
}

// GetTransformVersion loads one version.
func (s *Store) GetTransformVersion(ctx context.Context, id string) (TransformVersion, error) {
	const query = `
		SELECT id::text, route_id::text, version, rules, status, created_by,
			COALESCE(verification_report, '{}'::jsonb), blast_radius_score, created_at
		FROM transform_versions WHERE id = $1::uuid`
	var version TransformVersion
	err := s.pool.QueryRow(ctx, query, id).Scan(
		&version.ID, &version.RouteID, &version.Version, &version.Rules, &version.Status,
		&version.CreatedBy, &version.VerificationReport, &version.BlastRadiusScore, &version.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return TransformVersion{}, ErrNotFound
	}
	return version, err
}

// CreateApproval inserts a pending approval.
func (s *Store) CreateApproval(ctx context.Context, runID, versionID, routeID string) (Approval, error) {
	const query = `
		INSERT INTO approvals (healing_run_id, transform_version_id, route_id, decision)
		VALUES ($1::uuid, $2::uuid, $3::uuid, 'pending')
		RETURNING id::text, healing_run_id::text, transform_version_id::text, route_id::text, decision, created_at`
	var approval Approval
	err := s.pool.QueryRow(ctx, query, runID, versionID, routeID).Scan(
		&approval.ID, &approval.HealingRunID, &approval.TransformVersionID, &approval.RouteID, &approval.Decision, &approval.CreatedAt,
	)
	return approval, err
}

// ListApprovals returns decisions, optionally filtered.
func (s *Store) ListApprovals(ctx context.Context, decision string, limit int) ([]Approval, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	query := `
		SELECT id::text, healing_run_id::text, transform_version_id::text, route_id::text, decision,
			COALESCE(decided_by, ''), COALESCE(decision_note, ''), created_at, decided_at
		FROM approvals WHERE TRUE`
	args := []any{}
	if decision != "" {
		args = append(args, decision)
		query += ` AND decision = $1`
	}
	args = append(args, limit)
	query += ` ORDER BY created_at DESC LIMIT $` + itoa(len(args))
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Approval{}
	for rows.Next() {
		var approval Approval
		if err := rows.Scan(
			&approval.ID, &approval.HealingRunID, &approval.TransformVersionID, &approval.RouteID, &approval.Decision,
			&approval.DecidedBy, &approval.DecisionNote, &approval.CreatedAt, &approval.DecidedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, approval)
	}
	return out, rows.Err()
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [12]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
