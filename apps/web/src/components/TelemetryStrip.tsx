"use client";

import type {
  AuditVerify,
  EventRecord,
  RouteRecord,
} from "@/src/lib/types";

const STREAM_LABEL: Record<string, string> = {
  live: "Live",
  reconnecting: "Reconnecting",
  connecting: "Reconnecting",
  error: "Error",
  idle: "Idle",
};

export function TelemetryStrip({
  routes,
  events,
  pendingApprovals,
  verification,
  stream,
}: {
  routes: RouteRecord[];
  events: EventRecord[];
  pendingApprovals: number;
  verification: AuditVerify | null;
  stream: string;
}) {
  const totalRoutes = routes.length;
  const activeHotPatches = routes.filter((r) => r.active_transform_version).length;
  const quarantinedDlq = events.filter((e) => e.status === "dlq").length;
  const chainOk = verification?.valid ?? false;
  const streamLabel = STREAM_LABEL[stream] ?? stream;
  const streamLive = stream === "live";

  return (
    <div className="telemetry-strip" role="status" aria-label="Live telemetry">
      <div className="telemetry-item">
        <span className="telemetry-label">Routes</span>
        <span className="telemetry-value">{totalRoutes}</span>
      </div>
      <div className="telemetry-item">
        <span className="telemetry-label">Hot-patches</span>
        <span className="telemetry-value">{activeHotPatches}</span>
      </div>
      <div className="telemetry-item">
        <span className="telemetry-label">Quarantined</span>
        <span className="telemetry-value">{quarantinedDlq}</span>
      </div>
      <div className="telemetry-item">
        <span className="telemetry-label">Pending approvals</span>
        <span className="telemetry-value">{pendingApprovals}</span>
      </div>
      <div className="telemetry-item">
        <span className="telemetry-label">Audit chain</span>
        <span className={`telemetry-value ${chainOk ? "chain-ok" : "chain-bad"}`}>
          {chainOk ? "Verified" : "Broken"}
        </span>
      </div>
      <div className="telemetry-item">
        <span className="telemetry-label">Stream</span>
        <span className={`telemetry-value ${streamLive ? "stream-live" : "stream-reconnecting"}`}>
          {streamLabel}
        </span>
      </div>
    </div>
  );
}
