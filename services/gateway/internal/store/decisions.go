package store

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
)

// DecisionInput is an approval decision.
type DecisionInput struct {
	Decision  string
	DecidedBy string
	Note      string
}

// DecideApproval commits one approval and the linked transform and healing run.
func (s *Store) DecideApproval(ctx context.Context, approvalID string, in DecisionInput) error {
	if in.Decision != "approved" && in.Decision != "rejected" {
		return ErrInvalidState
	}
	if strings.TrimSpace(in.DecidedBy) == "" {
		return ErrInvalidState
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	var runID, versionID, routeID, current string
	err = tx.QueryRow(ctx, `
		SELECT healing_run_id::text, transform_version_id::text, route_id::text, decision
		FROM approvals WHERE id = $1::uuid FOR UPDATE`, approvalID).Scan(&runID, &versionID, &routeID, &current)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if current != "pending" {
		return ErrAlreadyDecided
	}
	tag, err := tx.Exec(ctx, `
		UPDATE approvals
		SET decision = $2, decided_by = $3, decision_note = NULLIF($4, ''), decided_at = clock_timestamp()
		WHERE id = $1::uuid AND decision = 'pending'`, approvalID, in.Decision, in.DecidedBy, in.Note)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrAlreadyDecided
	}

	versionStatus := "rejected"
	runState := "failed"
	action := "approval.rejected"
	if in.Decision == "approved" {
		versionStatus = "staged"
		runState = "completed"
		action = "approval.approved"
	}
	tag, err = tx.Exec(ctx, `
		UPDATE transform_versions SET status = $2
		WHERE id = $1::uuid AND status = 'pending_approval'`, versionID, versionStatus)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrInvalidState
	}
	tag, err = tx.Exec(ctx, `
		UPDATE healing_runs
		SET state = $2, completed_at = clock_timestamp()
		WHERE id = $1::uuid`, runID, runState)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrNotFound
	}
	if err := insertAudit(ctx, tx, "gateway", action, "approval", approvalID, map[string]any{
		"decision": in.Decision, "healing_run_id": runID, "transform_version_id": versionID, "route_id": routeID,
	}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// PromoteTransformVersion makes one staged version the route's active transform.
func (s *Store) PromoteTransformVersion(ctx context.Context, routeID, transformID string, version int32) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SELECT id FROM routes WHERE id = $1::uuid FOR UPDATE`, routeID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE transform_versions SET status = 'rolled_back'
		WHERE route_id = $1::uuid AND status = 'active' AND id <> $2::uuid`, routeID, transformID); err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `
		UPDATE transform_versions SET status = 'active'
		WHERE id = $1::uuid AND route_id = $2::uuid AND status IN ('staged', 'active', 'rolled_back')`, transformID, routeID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrInvalidState
	}
	tag, err = tx.Exec(ctx, `
		UPDATE routes SET active_transform_version = $2 WHERE id = $1::uuid`, routeID, version)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrNotFound
	}
	if err := insertAudit(ctx, tx, "gateway", "transform.promoted", "transform_version", transformID, map[string]any{
		"route_id": routeID, "version": version,
	}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// RollbackRouteTransform clears or restores the route's active transform.
func (s *Store) RollbackRouteTransform(ctx context.Context, routeID, actor string) error {
	if strings.TrimSpace(actor) == "" {
		actor = "gateway"
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var current *int32
	err = tx.QueryRow(ctx, `
		SELECT active_transform_version FROM routes WHERE id = $1::uuid FOR UPDATE`, routeID).Scan(&current)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if current == nil {
		return ErrInvalidState
	}
	if _, err := tx.Exec(ctx, `
		UPDATE transform_versions SET status = 'rolled_back'
		WHERE route_id = $1::uuid AND version = $2 AND status = 'active'`, routeID, *current); err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `
		SELECT version FROM transform_versions
		WHERE route_id = $1::uuid AND version < $2 AND status = 'rolled_back'`, routeID, *current)
	if err != nil {
		return err
	}
	var rolled []int32
	for rows.Next() {
		var version int32
		if err := rows.Scan(&version); err != nil {
			rows.Close()
			return err
		}
		rolled = append(rolled, version)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	previous := PreviousRolledBackVersion(*current, rolled)
	if previous != nil {
		if _, err := tx.Exec(ctx, `
			UPDATE transform_versions SET status = 'active'
			WHERE route_id = $1::uuid AND version = $2`, routeID, *previous); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `
		UPDATE routes SET active_transform_version = $2 WHERE id = $1::uuid`, routeID, previous); err != nil {
		return err
	}
	if err := insertAudit(ctx, tx, actor, "transform.rolled_back", "route", routeID, map[string]any{
		"from_version": *current, "to_version": previous,
	}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// ReplayCandidate is one DLQ row in replay order. Ciphertext is loaded separately.
type ReplayCandidate struct {
	ID             string
	IdempotencyKey string
}

// ListDLQEventsForReplay returns the oldest quarantined events for a route.
func (s *Store) ListDLQEventsForReplay(ctx context.Context, routeID string, limit int) ([]ReplayCandidate, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id::text, idempotency_key
		FROM webhook_events
		WHERE route_id = $1::uuid AND status = 'dlq'
		ORDER BY created_at ASC
		LIMIT $2`, routeID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ReplayCandidate{}
	for rows.Next() {
		var item ReplayCandidate
		if err := rows.Scan(&item.ID, &item.IdempotencyKey); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// GetEncryptedPayload returns ciphertext for the replay worker only.
func (s *Store) GetEncryptedPayload(ctx context.Context, eventID string) (string, error) {
	var payload *string
	err := s.pool.QueryRow(ctx, `
		SELECT original_payload_enc FROM webhook_events WHERE id = $1::uuid`, eventID).Scan(&payload)
	if errors.Is(err, pgx.ErrNoRows) || payload == nil || *payload == "" {
		if err == nil || errors.Is(err, pgx.ErrNoRows) {
			return "", ErrNotFound
		}
	}
	if err != nil {
		return "", err
	}
	return *payload, nil
}

func insertAudit(ctx context.Context, tx pgx.Tx, actor, action, resourceType, resourceID string, metadata map[string]any) error {
	raw, err := json.Marshal(metadata)
	if err != nil {
		raw = []byte(`{}`)
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO audit_logs (actor, action, resource_type, resource_id, metadata)
		VALUES ($1, $2, $3, NULLIF($4, ''), $5::jsonb)`,
		actor, action, resourceType, resourceID, string(raw))
	return err
}
