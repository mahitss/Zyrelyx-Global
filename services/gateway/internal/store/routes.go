package store

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// CreateRoute inserts a route. The signing secret is already hashed and encrypted.
func (s *Store) CreateRoute(ctx context.Context, in NewRoute) (Route, error) {
	schema := in.ExpectedSchema
	if len(schema) == 0 {
		schema = []byte(`{}`)
	}
	const query = `
		INSERT INTO routes (
			slug, name, upstream_secret_hash, upstream_secret_enc, downstream_url, expected_schema, risk_tier, status
		) VALUES ($1, $2, $3, $4, $5, $6::jsonb, $7, 'active')
		RETURNING id::text, slug, name, upstream_secret_hash, upstream_secret_enc, downstream_url,
			expected_schema, active_transform_version, risk_tier, status, created_at, updated_at`
	row := s.pool.QueryRow(ctx, query,
		in.Slug, in.Name, in.UpstreamSecretHash, in.UpstreamSecretEnc, in.DownstreamURL, string(schema), in.RiskTier)
	route, err := scanRoute(row)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return Route{}, ErrConflict
		}
		return Route{}, err
	}
	return route, nil
}

// GetRouteBySlug returns the route used by ingress, including the encrypted signing secret.
func (s *Store) GetRouteBySlug(ctx context.Context, slug string) (Route, error) {
	const query = `
		SELECT id::text, slug, name, upstream_secret_hash, upstream_secret_enc, downstream_url,
			expected_schema, active_transform_version, risk_tier, status, created_at, updated_at
		FROM routes
		WHERE slug = $1`
	route, err := scanRoute(s.pool.QueryRow(ctx, query, slug))
	if errors.Is(err, pgx.ErrNoRows) {
		return Route{}, ErrNotFound
	}
	return route, err
}

// ListRoutes returns public route rows, newest first.
func (s *Store) ListRoutes(ctx context.Context, limit int) ([]PublicRoute, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	const query = `
		SELECT id::text, slug, name, downstream_url, expected_schema, risk_tier, status, active_transform_version, created_at, updated_at
		FROM routes
		ORDER BY created_at DESC
		LIMIT $1`
	rows, err := s.pool.Query(ctx, query, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PublicRoute
	for rows.Next() {
		var route PublicRoute
		if err := rows.Scan(
			&route.ID, &route.Slug, &route.Name, &route.DownstreamURL, &route.ExpectedSchema,
			&route.RiskTier, &route.Status, &route.ActiveTransformVersion, &route.CreatedAt, &route.UpdatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, route)
	}
	if out == nil {
		out = []PublicRoute{}
	}
	return out, rows.Err()
}

// GetRouteDelivery loads the downstream URL and schema without secret columns.
func (s *Store) GetRouteDelivery(ctx context.Context, id string) (string, json.RawMessage, error) {
	var downstream string
	var schema json.RawMessage
	err := s.pool.QueryRow(ctx, `
		SELECT downstream_url, expected_schema FROM routes WHERE id = $1::uuid`, id).Scan(&downstream, &schema)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil, ErrNotFound
	}
	return downstream, schema, err
}

// GetActiveRules returns the JSON rule array for the route's active version.
func (s *Store) GetActiveRules(ctx context.Context, routeID string, version int32) (json.RawMessage, error) {
	var rules json.RawMessage
	err := s.pool.QueryRow(ctx, `
		SELECT rules FROM transform_versions
		WHERE route_id = $1::uuid AND version = $2 AND status = 'active'`, routeID, version).Scan(&rules)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return rules, err
}

// UpdateRouteStatus sets active, paused, or quarantined.
func (s *Store) UpdateRouteStatus(ctx context.Context, id, status string) error {
	tag, err := s.pool.Exec(ctx, `UPDATE routes SET status = $2 WHERE id = $1::uuid`, id, status)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanRoute(row rowScanner) (Route, error) {
	var route Route
	var secretEnc *string
	err := row.Scan(
		&route.ID, &route.Slug, &route.Name, &route.UpstreamSecretHash, &secretEnc, &route.DownstreamURL,
		&route.ExpectedSchema, &route.ActiveTransformVersion, &route.RiskTier, &route.Status,
		&route.CreatedAt, &route.UpdatedAt,
	)
	if secretEnc != nil {
		route.UpstreamSecretEnc = *secretEnc
	}
	return route, err
}
