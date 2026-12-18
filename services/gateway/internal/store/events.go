package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// InsertEvent stores a received webhook. A duplicate idempotency key returns the existing id.
func (s *Store) InsertEvent(ctx context.Context, in NewEvent) (id string, duplicate bool, err error) {
	headers := in.RawHeaders
	if len(headers) == 0 {
		headers = []byte(`{}`)
	}
	payload := in.RedactedPayload
	if len(payload) == 0 {
		payload = []byte(`{}`)
	}
	const insert = `
		INSERT INTO webhook_events (
			route_id, idempotency_key, raw_headers, redacted_payload, original_payload_enc, signature_valid, status, attempt_count
		) VALUES ($1::uuid, $2, $3::jsonb, $4::jsonb, $5, $6, 'received', 0)
		ON CONFLICT (route_id, idempotency_key) DO NOTHING
		RETURNING id::text`
	err = s.pool.QueryRow(ctx, insert,
		in.RouteID, in.IdempotencyKey, string(headers), string(payload), in.OriginalPayloadEnc, in.SignatureValid,
	).Scan(&id)
	if err == nil {
		return id, false, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return "", false, err
	}
	const existing = `
		SELECT id::text FROM webhook_events
		WHERE route_id = $1::uuid AND idempotency_key = $2`
	if err := s.pool.QueryRow(ctx, existing, in.RouteID, in.IdempotencyKey).Scan(&id); err != nil {
		return "", false, err
	}
	return id, true, nil
}

// UpdateEventDelivery records the forward result and increments attempt_count.
func (s *Store) UpdateEventDelivery(ctx context.Context, id string, delivery Delivery) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE webhook_events
		SET status = $2, http_status = $3, error_reason = $4, attempt_count = attempt_count + 1
		WHERE id = $1::uuid`,
		id, delivery.Status, delivery.HTTPStatus, delivery.ErrorReason)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// ListEvents returns redacted events only. original_payload_enc is not selected.
func (s *Store) ListEvents(ctx context.Context, filter EventFilter) ([]Event, error) {
	limit := filter.Limit
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	query := `
		SELECT id::text, route_id::text, idempotency_key, redacted_payload, signature_valid, status,
			http_status, COALESCE(error_reason, ''), attempt_count, created_at, updated_at
		FROM webhook_events
		WHERE TRUE`
	args := make([]any, 0, 3)
	if filter.RouteID != "" {
		args = append(args, filter.RouteID)
		query += fmt.Sprintf(" AND route_id = $%d::uuid", len(args))
	}
	if filter.Status != "" {
		args = append(args, filter.Status)
		query += fmt.Sprintf(" AND status = $%d", len(args))
	}
	args = append(args, limit)
	query += fmt.Sprintf(" ORDER BY created_at DESC LIMIT $%d", len(args))

	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Event{}
	for rows.Next() {
		var event Event
		if err := rows.Scan(
			&event.ID, &event.RouteID, &event.IdempotencyKey, &event.RedactedPayload, &event.SignatureValid,
			&event.Status, &event.HTTPStatus, &event.ErrorReason, &event.AttemptCount, &event.CreatedAt, &event.UpdatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, event)
	}
	return out, rows.Err()
}
