"use client";

import { FormEvent, useState } from "react";

import { ApiError, createRoute, rollbackRoute } from "@/src/lib/api";
import type { RouteRecord } from "@/src/lib/types";
import { CopyButton } from "./CopyButton";

const DEFAULT_SCHEMA = `{
  "order_id": "string",
  "customer_email": "string",
  "amount_cents": "integer",
  "currency": "string"
}`;

export function RoutesPanel({
  routes,
  canMutate,
  loading,
  error,
  onChanged,
}: {
  routes: RouteRecord[];
  canMutate: boolean;
  loading: boolean;
  error: string;
  onChanged: () => void;
}) {
  const [open, setOpen] = useState(false);
  const [pending, setPending] = useState(false);
  const [formError, setFormError] = useState("");
  const [actionError, setActionError] = useState("");

  async function onCreate(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const data = new FormData(event.currentTarget);
    let schema: unknown;
    try {
      schema = JSON.parse(String(data.get("expected_schema") ?? "{}"));
    } catch {
      setFormError("Expected schema must be JSON.");
      return;
    }
    setPending(true);
    setFormError("");
    try {
      await createRoute({
        slug: String(data.get("slug") ?? ""),
        name: String(data.get("name") ?? ""),
        signing_secret: String(data.get("signing_secret") ?? ""),
        downstream_url: String(data.get("downstream_url") ?? ""),
        expected_schema: schema,
        risk_tier: String(data.get("risk_tier") ?? "high"),
      });
      setOpen(false);
      onChanged();
    } catch (cause) {
      setFormError(cause instanceof ApiError ? cause.message : "Route was not created.");
    } finally {
      setPending(false);
    }
  }

  async function onRollback(routeId: string) {
    setActionError("");
    try {
      await rollbackRoute(routeId);
      onChanged();
    } catch (cause) {
      setActionError(cause instanceof ApiError ? cause.message : "Rollback failed.");
    }
  }

  return (
    <section className="panel" aria-labelledby="routes-title">
      <div className="panel-head">
        <h2 id="routes-title">Routes</h2>
        <button type="button" disabled={!canMutate} onClick={() => setOpen(true)}>
          Create route
        </button>
      </div>
      {loading ? <p className="muted">Loading routes</p> : null}
      {error ? <p className="form-error">{error}</p> : null}
      {actionError ? <p className="form-error">{actionError}</p> : null}
      {!loading && routes.length === 0 ? <p className="muted">No routes yet.</p> : null}
      <ul className="stack-list">
        {routes.map((route) => (
          <li key={route.id}>
            <div>
              <strong>{route.name}</strong>
              <p className="muted" style={{ display: "flex", alignItems: "center", gap: 8 }}>
                {route.slug} · {route.risk_tier} · {route.status}
                <CopyButton text={route.slug} />
              </p>
              <p className="muted" style={{ display: "flex", alignItems: "center", gap: 8 }}>
                {route.downstream_url}
                <CopyButton text={route.downstream_url} />
              </p>
            </div>
            <div className="row-actions">
              <span className="badge">
                {route.active_transform_version ? `transform v${route.active_transform_version}` : "no active transform"}
              </span>
              <button
                type="button"
                className="ghost"
                disabled={!canMutate || !route.active_transform_version}
                onClick={() => void onRollback(route.id)}
              >
                Rollback
              </button>
            </div>
          </li>
        ))}
      </ul>
      {open ? (
        <div className="drawer" role="dialog" aria-labelledby="create-route-title">
          <form onSubmit={onCreate}>
            <h3 id="create-route-title">Create route</h3>
            <label>
              Slug
              <input name="slug" required pattern="[a-z0-9]+(?:-[a-z0-9]+)*" />
            </label>
            <label>
              Name
              <input name="name" required />
            </label>
            <label>
              Signing secret
              <input name="signing_secret" required minLength={16} />
            </label>
            <label>
              Downstream URL
              <input name="downstream_url" required defaultValue="http://localhost:18081/webhooks/orders" />
            </label>
            <label>
              Risk tier
              <select name="risk_tier" defaultValue="high">
                <option value="low">low</option>
                <option value="medium">medium</option>
                <option value="high">high</option>
              </select>
            </label>
            <label>
              Expected schema
              <textarea name="expected_schema" rows={7} defaultValue={DEFAULT_SCHEMA} />
            </label>
            {formError ? <p className="form-error">{formError}</p> : null}
            <div className="row-actions">
              <button type="submit" disabled={pending}>
                {pending ? "Creating" : "Create"}
              </button>
              <button type="button" className="ghost" onClick={() => setOpen(false)}>
                Cancel
              </button>
            </div>
          </form>
        </div>
      ) : null}
    </section>
  );
}
