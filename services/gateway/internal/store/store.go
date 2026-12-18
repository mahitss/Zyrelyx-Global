// Package store is the gateway's PostgreSQL access layer. Queries are parameterized.
package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	maxPoolConns     = 10
	connLifetime     = time.Hour
	connIdleLifetime = 30 * time.Minute
	pingTimeout      = 2 * time.Second
)

// ErrNotFound is returned when a row does not exist.
var ErrNotFound = errors.New("not found")

// ErrConflict is returned when a unique constraint rejects a write.
var ErrConflict = errors.New("conflict")

// ErrAlreadyDecided means an approval was already approved or rejected.
var ErrAlreadyDecided = errors.New("already decided")

// ErrInvalidState means the row is not in a state that allows the transition.
var ErrInvalidState = errors.New("invalid state")

// Store is a pgx connection pool.
type Store struct {
	pool *pgxpool.Pool
}

// Connect opens a pool and checks that Postgres answers.
func Connect(ctx context.Context, databaseURL string) (*Store, error) {
	cfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, fmt.Errorf("parse database url: %w", err)
	}
	cfg.MaxConns = maxPoolConns
	cfg.MinConns = 0
	cfg.MaxConnLifetime = connLifetime
	cfg.MaxConnIdleTime = connIdleLifetime
	cfg.HealthCheckPeriod = time.Minute

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("open database pool: %w", err)
	}
	store := &Store{pool: pool}
	if err := store.Ping(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	return store, nil
}

// Close releases the pool.
func (s *Store) Close() {
	if s != nil && s.pool != nil {
		s.pool.Close()
	}
}

// Ping checks the database with a short timeout.
func (s *Store) Ping(ctx context.Context) error {
	if s == nil || s.pool == nil {
		return errors.New("database is not configured")
	}
	pingCtx, cancel := context.WithTimeout(ctx, pingTimeout)
	defer cancel()
	if err := s.pool.Ping(pingCtx); err != nil {
		return errors.New("database is unreachable")
	}
	return nil
}
