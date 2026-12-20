"use client";

import { useState } from "react";

import { ApiError, formatJson, sendScenario } from "@/src/lib/api";
import type { Approval, EventRecord, HealingRun, RouteRecord, Scenario, SimulatorResult } from "@/src/lib/types";

import { DemoStepper } from "./DemoStepper";

const SCENARIOS: Array<{ id: Scenario; label: string }> = [
  { id: "valid", label: "Valid Order" },
  { id: "drift_rename_and_type", label: "Drift: Rename + Type" },
  { id: "drift_missing_required", label: "Drift: Missing Required" },
];

type StagedItem = { run: HealingRun };

export function SimulatorBar({
  routes,
  events,
  pending,
  staged,
  canSend,
  onSent,
}: {
  routes: RouteRecord[];
  events: EventRecord[];
  pending: Approval[];
  staged: StagedItem[];
  canSend: boolean;
  onSent: () => void;
}) {
  const [slug, setSlug] = useState("");
  const [pendingScenario, setPending] = useState<Scenario | "">("");
  const [result, setResult] = useState<SimulatorResult | null>(null);
  const [error, setError] = useState("");
  const selected = slug || routes[0]?.slug || "";

  async function fire(scenario: Scenario) {
    if (!selected) return;
    setPending(scenario);
    setError("");
    try {
      const next = await sendScenario(selected, scenario);
      setResult(next);
      onSent();
    } catch (cause) {
      setResult(null);
      setError(cause instanceof ApiError ? cause.message : "Simulator request failed.");
    } finally {
      setPending("");
    }
  }

  return (
    <section className="panel" aria-labelledby="simulator-title">
      <div className="panel-head">
        <h2 id="simulator-title">Producer simulator</h2>
        <p>Signed webhooks are posted through this gateway&apos;s ingress.</p>
      </div>
      <DemoStepper routes={routes} events={events} pending={pending} staged={staged} />
      <div className="simulator-row">
        <label>
          Route
          <select value={selected} onChange={(event) => setSlug(event.target.value)} disabled={routes.length === 0}>
            {routes.length === 0 ? <option value="">No routes</option> : null}
            {routes.map((route) => (
              <option key={route.id} value={route.slug}>
                {route.slug}
              </option>
            ))}
          </select>
        </label>
        {SCENARIOS.map((scenario) => (
          <button
            key={scenario.id}
            type="button"
            disabled={!canSend || !selected || pendingScenario !== ""}
            onClick={() => void fire(scenario.id)}
          >
            {pendingScenario === scenario.id ? "Sending" : scenario.label}
          </button>
        ))}
      </div>
      {!canSend ? <p className="muted">Viewer sessions cannot send simulator traffic.</p> : null}
      {error ? (
        <p className="form-error" role="alert">
          {error}
        </p>
      ) : null}
      {result ? (
        <div className="result-block">
          <p>
            Ingress status <strong>{result.status}</strong>
          </p>
          <pre>{formatJson(result.body)}</pre>
        </div>
      ) : null}
    </section>
  );
}
