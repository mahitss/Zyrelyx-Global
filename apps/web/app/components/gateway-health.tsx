"use client";

import { useEffect, useState } from "react";

type HealthState = "unconfigured" | "checking" | "healthy" | "unreachable";

export function GatewayHealth({ gatewayUrl }: { gatewayUrl: string }) {
  const [probe, setProbe] = useState<Exclude<HealthState, "unconfigured">>("checking");
  const state: HealthState = gatewayUrl ? probe : "unconfigured";

  useEffect(() => {
    if (!gatewayUrl) {
      return;
    }

    const endpoint = `${gatewayUrl.replace(/\/$/, "")}/healthz`;
    let cancelled = false;
    const controllers = new Set<AbortController>();

    async function poll() {
      const controller = new AbortController();
      controllers.add(controller);
      const timer = setTimeout(() => controller.abort(), 4000);
      try {
        const response = await fetch(endpoint, {
          method: "GET",
          cache: "no-store",
          signal: controller.signal,
        });
        if (cancelled) {
          return;
        }
        if (!response.ok) {
          setProbe("unreachable");
          return;
        }
        const body = (await response.json()) as { status?: unknown };
        setProbe(body.status === "ok" ? "healthy" : "unreachable");
      } catch {
        if (!cancelled) {
          setProbe("unreachable");
        }
      } finally {
        clearTimeout(timer);
        controllers.delete(controller);
      }
    }

    void poll();
    const interval = setInterval(() => {
      void poll();
    }, 10000);

    return () => {
      cancelled = true;
      clearInterval(interval);
      for (const controller of controllers) {
        controller.abort();
      }
    };
  }, [gatewayUrl]);

  const label =
    state === "unconfigured"
      ? "Gateway URL not configured"
      : state === "checking"
        ? "Checking gateway"
        : state === "healthy"
          ? "Gateway healthy"
          : "Gateway unreachable";

  return (
    <p className="health" data-state={state} role="status" aria-live="polite">
      <span className="health-dot" aria-hidden="true" />
      {label}
    </p>
  );
}
