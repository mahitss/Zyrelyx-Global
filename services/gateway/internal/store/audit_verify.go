package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"strings"
)

// ChainReport is the independent audit hash-chain verification result.
type ChainReport struct {
	Valid      bool   `json:"valid"`
	Checked    int    `json:"checked_count"`
	HeadHash   string `json:"head_hash"`
	BrokenAtID *int64 `json:"broken_at_id"`
}

type auditChainRow struct {
	ID           int64
	Actor        string
	Action       string
	ResourceType string
	ResourceID   string
	Metadata     string
	PrevHash     string
	EntryHash    string
	CreatedAt    string
}

// VerifyAuditChain recomputes the Postgres audit trigger hash for every row in id order.
func (s *Store) VerifyAuditChain(ctx context.Context) (ChainReport, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, actor, action, resource_type, COALESCE(resource_id, ''), metadata::text, prev_hash, entry_hash,
			to_char(created_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS.US"Z"')
		FROM audit_logs
		ORDER BY id ASC`)
	if err != nil {
		return ChainReport{}, err
	}
	defer rows.Close()

	report := ChainReport{Valid: true}
	prev := ""
	for rows.Next() {
		var row auditChainRow
		if err := rows.Scan(
			&row.ID, &row.Actor, &row.Action, &row.ResourceType, &row.ResourceID,
			&row.Metadata, &row.PrevHash, &row.EntryHash, &row.CreatedAt,
		); err != nil {
			return ChainReport{}, err
		}
		report.Checked++
		want := AuditEntryHash(row.ID, row.Actor, row.Action, row.ResourceType, row.ResourceID, row.Metadata, row.PrevHash, row.CreatedAt)
		if row.PrevHash != prev || row.EntryHash != want {
			id := row.ID
			report.Valid = false
			report.BrokenAtID = &id
			report.HeadHash = prev
			return report, rows.Err()
		}
		prev = row.EntryHash
		report.HeadHash = row.EntryHash
	}
	return report, rows.Err()
}

// AuditEntryHash matches audit_logs_before_insert in 001_initial_schema.sql.
// metadataJSON must be the Postgres jsonb text of the stored metadata object.
func AuditEntryHash(id int64, actor, action, resourceType, resourceID, metadataJSON, prevHash, createdAt string) string {
	payload := "[" + strings.Join([]string{
		strconv.FormatInt(id, 10),
		pgJSONString(actor),
		pgJSONString(action),
		pgJSONString(resourceType),
		pgJSONString(resourceID),
		metadataJSON,
		pgJSONString(prevHash),
		pgJSONString(createdAt),
	}, ", ") + "]"
	sum := sha256.Sum256([]byte(payload))
	return hex.EncodeToString(sum[:])
}

func pgJSONString(value string) string {
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(value)
	return strings.TrimSpace(b.String())
}
