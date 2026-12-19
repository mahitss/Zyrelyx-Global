"use client";

import { useState } from "react";

import { ApiError, decideApproval, formatJson, replayTransform } from "@/src/lib/api";
import type { Approval, EventRecord, HealingRun, RouteRecord } from "@/src/lib/types";

export function ApprovalInbox({
  pending,
  staged,
  routes,
  runs,
  events,
  canMutate,
  loading,
  error,
  onChanged,
}: {
  pending: Approval[];
  staged: Array<{ approval: Approval; run: HealingRun }>;
  routes: RouteRecord[];
  runs: Record<string, HealingRun>;
  events: EventRecord[];
  canMutate: boolean;
  loading: boolean;
  error: string;
  onChanged: () => void;
}) {
  const [note, setNote] = useState("");
  const [actionError, setActionError] = useState("");
  const [busy, setBusy] = useState("");

  async function decide(id: string, decision: "approved" | "rejected") {
    setBusy(id);
    setActionError("");
    try {
      await decideApproval(id, decision, note);
      onChanged();
    } catch (cause) {
      setActionError(cause instanceof ApiError ? cause.message : "Decision failed.");
    } finally {
      setBusy("");
    }
  }

  async function replay(routeId: string, transformId: string) {
    setBusy(transformId);
    setActionError("");
    try {
      await replayTransform(routeId, transformId);
      onChanged();
    } catch (cause) {
      setActionError(cause instanceof ApiError ? cause.message : "Replay failed.");
    } finally {
      setBusy("");
    }
  }

  return (
    <section className="panel" aria-labelledby="approvals-title">
      <div className="panel-head">
        <h2 id="approvals-title">Approval inbox</h2>
        <label>
          Decision note
          <input value={note} onChange={(event) => setNote(event.target.value)} />
        </label>
      </div>
      {loading ? <p className="muted">Loading approvals</p> : null}
      {error ? <p className="form-error">{error}</p> : null}
      {actionError ? <p className="form-error">{actionError}</p> : null}
      {!loading && pending.length === 0 ? <p className="muted">No pending approvals.</p> : null}
      <ul className="stack-list">
        {pending.map((approval) => {
          const run = runs[approval.healing_run_id];
          const route = routes.find((item) => item.id === approval.route_id);
          const transform = run?.proposed_transform;
          const score = transform?.blast_radius_score ?? 0;
          const source = events.find((event) => event.id === run?.trigger_event_id);
          const transformed = transformedPayload(transform?.verification_report);
          return (
            <li key={approval.id} className="approval-card">
              <p className="muted">
                {route?.slug ?? approval.route_id} · run {approval.healing_run_id}
              </p>
              <div className="meter" aria-label={`Blast radius ${score}`}>
                <span style={{ width: `${Math.min(100, score)}%` }} />
              </div>
              <p>Blast radius {score}</p>
              <div className="diff">
                <div>
                  <h3>Redacted payload</h3>
                  <pre>{formatJson(source?.redacted_payload ?? {})}</pre>
                </div>
                <div>
                  <h3>Transformed payload</h3>
                  <pre>{formatJson(transformed)}</pre>
                </div>
              </div>
              <div>
                <h3>Declarative rules</h3>
                <pre>{formatJson(transform?.rules ?? [])}</pre>
              </div>
              <div className="row-actions">
                <button type="button" disabled={!canMutate || busy === approval.id} onClick={() => void decide(approval.id, "approved")}>
                  Approve
                </button>
                <button
                  type="button"
                  className="ghost"
                  disabled={!canMutate || busy === approval.id}
                  onClick={() => void decide(approval.id, "rejected")}
                >
                  Reject
                </button>
              </div>
            </li>
          );
        })}
      </ul>
      <h3 className="subhead">Staged transforms</h3>
      {staged.length === 0 ? <p className="muted">No staged transforms waiting for canary replay.</p> : null}
      <ul className="stack-list">
        {staged.map(({ approval, run }) => (
          <li key={approval.transform_version_id}>
            <div>
              <strong>v{run.proposed_transform?.version ?? "?"}</strong>
              <p className="muted">{approval.transform_version_id}</p>
            </div>
            <button
              type="button"
              disabled={!canMutate || busy === approval.transform_version_id}
              onClick={() => void replay(approval.route_id, approval.transform_version_id)}
            >
              Canary Replay & Drain
            </button>
          </li>
        ))}
      </ul>
    </section>
  );
}

function transformedPayload(report: unknown): unknown {
  if (report && typeof report === "object" && "transformed_payload" in report) {
    return (report as { transformed_payload?: unknown }).transformed_payload ?? null;
  }
  return null;
}
