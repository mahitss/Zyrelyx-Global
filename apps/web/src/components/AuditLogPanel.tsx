"use client";

import { formatJson } from "@/src/lib/api";
import type { AuditEntry, AuditVerify } from "@/src/lib/types";
import { CopyButton } from "./CopyButton";

export function AuditLogPanel({
  entries,
  verification,
  loading,
  error,
}: {
  entries: AuditEntry[];
  verification: AuditVerify | null;
  loading: boolean;
  error: string;
}) {
  return (
    <section className="panel" aria-labelledby="audit-title">
      <div className="panel-head">
        <h2 id="audit-title">Audit log</h2>
        <p>Append-only hash chain. Read only.</p>
        {verification ? (
          <p className={verification.valid ? "chain-ok" : "chain-bad"} role="status">
            {verification.valid
              ? `Chain Verified · ${verification.checked_count} entries`
              : `Tamper Detected${verification.broken_at_id ? ` · id ${verification.broken_at_id}` : ""}`}
          </p>
        ) : null}
      </div>
      {loading ? <p className="muted">Loading audit log</p> : null}
      {error ? <p className="form-error">{error}</p> : null}
      {!loading && entries.length === 0 ? <p className="muted">No audit rows yet.</p> : null}
      <div className="table-wrap">
        <table>
          <thead>
            <tr>
              <th>ID</th>
              <th>Actor</th>
              <th>Action</th>
              <th>Resource</th>
              <th>Entry hash</th>
              <th>Prev hash</th>
            </tr>
          </thead>
          <tbody>
            {entries.map((entry) => (
              <tr key={entry.id}>
                <td>{entry.id}</td>
                <td>{entry.actor}</td>
                <td>{entry.action}</td>
                <td>
                  {entry.resource_type}
                  {entry.resource_id ? ` ${entry.resource_id}` : ""}
                  <pre>{formatJson(entry.metadata)}</pre>
                </td>
                <td className="hash" style={{ display: "flex", alignItems: "center", gap: 6 }}>
                  {entry.entry_hash}
                  <CopyButton text={entry.entry_hash} />
                </td>
                <td className="hash">{entry.prev_hash}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </section>
  );
}
