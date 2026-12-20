"use client";

import { useState } from "react";

import { ApiError, formatJson, healEvent } from "@/src/lib/api";
import type { EventCluster, EventRecord, RouteRecord } from "@/src/lib/types";
import { CopyButton } from "./CopyButton";

const STATUSES = ["", "received", "delivered", "dlq", "healing", "replaying", "failed"];

export function EventsPanel({
  events,
  clusters,
  routes,
  status,
  routeId,
  canMutate,
  loading,
  error,
  onFilter,
  onChanged,
}: {
  events: EventRecord[];
  clusters: EventCluster[];
  routes: RouteRecord[];
  status: string;
  routeId: string;
  canMutate: boolean;
  loading: boolean;
  error: string;
  onFilter: (next: { status: string; routeId: string }) => void;
  onChanged: () => void;
}) {
  const [actionError, setActionError] = useState("");
  const [healingId, setHealingId] = useState("");

  async function onHeal(eventId: string) {
    setHealingId(eventId);
    setActionError("");
    try {
      await healEvent(eventId);
      onChanged();
    } catch (cause) {
      setActionError(cause instanceof ApiError ? cause.message : "Heal failed.");
    } finally {
      setHealingId("");
    }
  }

  return (
    <section className="panel" aria-labelledby="events-title">
      <div className="panel-head">
        <h2 id="events-title">Events and DLQ</h2>
        <div className="filters">
          <label>
            Status
            <select value={status} onChange={(event) => onFilter({ status: event.target.value, routeId })}>
              {STATUSES.map((value) => (
                <option key={value || "all"} value={value}>
                  {value || "all"}
                </option>
              ))}
            </select>
          </label>
          <label>
            Route
            <select value={routeId} onChange={(event) => onFilter({ status, routeId: event.target.value })}>
              <option value="">all</option>
              {routes.map((route) => (
                <option key={route.id} value={route.id}>
                  {route.slug}
                </option>
              ))}
            </select>
          </label>
        </div>
      </div>
      <div className="cluster-strip" aria-label="DLQ error clusters">
        {clusters.length === 0 ? <p className="muted">No DLQ clusters.</p> : null}
        {clusters.map((cluster) => (
          <div key={cluster.cluster_key} className="cluster-card">
            <strong>{cluster.cluster_key}</strong>
            <p className="muted">
              {cluster.count} events · {cluster.error_reason}
            </p>
            <button type="button" disabled={!canMutate || healingId === cluster.event_id} onClick={() => void onHeal(cluster.event_id)}>
              {healingId === cluster.event_id ? "Healing" : "Heal Cluster"}
            </button>
          </div>
        ))}
      </div>
      {loading ? <p className="muted">Loading events</p> : null}
      {error ? <p className="form-error">{error}</p> : null}
      {actionError ? <p className="form-error">{actionError}</p> : null}
      {!loading && events.length === 0 ? <p className="muted">No events match this filter.</p> : null}
      <ul className="stack-list">
        {events.map((event) => (
          <li key={event.id}>
            <div>
              <span className={`badge status-${event.status}`}>{event.status}</span>
              <CopyButton text={event.id} />
              <p className="muted">
                HTTP {event.http_status ?? "—"} · {event.error_reason || "no error"} · attempt {event.attempt_count}
              </p>
              <pre>{formatJson(event.redacted_payload)}</pre>
            </div>
            {event.status === "dlq" ? (
              <button type="button" disabled={!canMutate || healingId === event.id} onClick={() => void onHeal(event.id)}>
                {healingId === event.id ? "Healing" : "Heal Event"}
              </button>
            ) : null}
          </li>
        ))}
      </ul>
    </section>
  );
}
