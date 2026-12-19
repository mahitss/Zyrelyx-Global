"use client";

import { formatJson } from "@/src/lib/api";
import type { HealingRun, TraceStep } from "@/src/lib/types";

function stepsOf(run: HealingRun): TraceStep[] {
  return Array.isArray(run.agent_trace) ? (run.agent_trace as TraceStep[]) : [];
}

export function HealingTracePanel({
  runs,
  selected,
  loading,
  error,
  onSelect,
}: {
  runs: HealingRun[];
  selected: HealingRun | null;
  loading: boolean;
  error: string;
  onSelect: (id: string) => void;
}) {
  const detail = selected;
  const transform = detail?.proposed_transform;

  return (
    <section className="panel" aria-labelledby="healing-title">
      <div className="panel-head">
        <h2 id="healing-title">Healing runs</h2>
        <p>Agent trace from contract diff through the terminal state.</p>
      </div>
      {loading ? <p className="muted">Loading healing runs</p> : null}
      {error ? <p className="form-error">{error}</p> : null}
      {!loading && runs.length === 0 ? <p className="muted">No healing runs yet.</p> : null}
      <div className="split">
        <ul className="stack-list">
          {runs.map((run) => (
            <li key={run.id}>
              <button type="button" className="linkish" onClick={() => onSelect(run.id)}>
                {run.state}
              </button>
              <p className="muted">{run.id}</p>
            </li>
          ))}
        </ul>
        <div>
          {!detail ? <p className="muted">Select a run to read its trace.</p> : null}
          {detail ? (
            <>
              <p>
                State <strong>{detail.state}</strong>
              </p>
              {detail.error_message ? <p className="form-error">{detail.error_message}</p> : null}
              <ol className="trace">
                {stepsOf(detail).map((step, index) => (
                  <li key={`${step.step ?? "step"}-${index}`}>
                    <strong>{step.step ?? "step"}</strong>
                    {step.provider ? <span className="muted"> · {step.provider}</span> : null}
                    {typeof step.blast_radius_score === "number" ? (
                      <span className="muted"> · blast radius {step.blast_radius_score}</span>
                    ) : null}
                    {step.diff ? <pre>{formatJson(step.diff)}</pre> : null}
                    {step.rules ? <pre>{formatJson(step.rules)}</pre> : null}
                  </li>
                ))}
              </ol>
              {transform ? (
                <div className="result-block">
                  <p>
                    Proposed transform v{transform.version} · {transform.status} · blast radius {transform.blast_radius_score}
                  </p>
                  <div className="meter" aria-label={`Blast radius ${transform.blast_radius_score}`}>
                    <span style={{ width: `${Math.min(100, transform.blast_radius_score)}%` }} />
                  </div>
                  <pre>{formatJson(transform.rules)}</pre>
                </div>
              ) : null}
            </>
          ) : null}
        </div>
      </div>
    </section>
  );
}
