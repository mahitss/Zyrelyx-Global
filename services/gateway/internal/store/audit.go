package store

import "context"

// AppendAuditLog inserts one audit row. The database trigger fills the hash chain.
func (s *Store) AppendAuditLog(ctx context.Context, in NewAudit) (int64, error) {
	metadata := in.Metadata
	if len(metadata) == 0 {
		metadata = []byte(`{}`)
	}
	var id int64
	err := s.pool.QueryRow(ctx, `
		INSERT INTO audit_logs (actor, action, resource_type, resource_id, metadata)
		VALUES ($1, $2, $3, NULLIF($4, ''), $5::jsonb)
		RETURNING id`,
		in.Actor, in.Action, in.ResourceType, in.ResourceID, string(metadata),
	).Scan(&id)
	return id, err
}

// ListAuditLogs returns the newest audit rows.
func (s *Store) ListAuditLogs(ctx context.Context, limit int) ([]AuditEntry, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, actor, action, resource_type, COALESCE(resource_id, ''), metadata, prev_hash, entry_hash, created_at
		FROM audit_logs
		ORDER BY id DESC
		LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AuditEntry{}
	for rows.Next() {
		var entry AuditEntry
		if err := rows.Scan(
			&entry.ID, &entry.Actor, &entry.Action, &entry.ResourceType, &entry.ResourceID,
			&entry.Metadata, &entry.PrevHash, &entry.EntryHash, &entry.CreatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, entry)
	}
	return out, rows.Err()
}
