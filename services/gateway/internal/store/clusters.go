package store

import (
	"context"
	"time"
)

// EventCluster groups quarantined events that share one error reason.
type EventCluster struct {
	ClusterKey  string    `json:"cluster_key"`
	Count       int       `json:"count"`
	EventID     string    `json:"event_id"`
	LatestAt    time.Time `json:"created_at"`
	ErrorReason string    `json:"error_reason"`
}

// ListDLQClusters groups dlq events by error_reason. An empty routeID includes every route.
func (s *Store) ListDLQClusters(ctx context.Context, routeID string) ([]EventCluster, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT COALESCE(NULLIF(error_reason, ''), 'unknown'),
			COUNT(*)::int,
			(ARRAY_AGG(id::text ORDER BY created_at DESC))[1],
			MAX(created_at)
		FROM webhook_events
		WHERE status = 'dlq' AND ($1 = '' OR route_id = $1::uuid)
		GROUP BY 1
		ORDER BY COUNT(*) DESC, MAX(created_at) DESC`, routeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []EventCluster{}
	for rows.Next() {
		var cluster EventCluster
		if err := rows.Scan(&cluster.ErrorReason, &cluster.Count, &cluster.EventID, &cluster.LatestAt); err != nil {
			return nil, err
		}
		cluster.ClusterKey = cluster.ErrorReason
		out = append(out, cluster)
	}
	return out, rows.Err()
}

// ReapStaleReceived moves old received events to the DLQ and returns their ids.
func (s *Store) ReapStaleReceived(ctx context.Context, staleSeconds int) ([]string, error) {
	rows, err := s.pool.Query(ctx, `
		UPDATE webhook_events
		SET status = 'dlq', error_reason = 'reaped_stale_received'
		WHERE status = 'received'
			AND updated_at < now() - make_interval(secs => $1)
		RETURNING id::text`, staleSeconds)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
