"use client";

import { useEffect, useRef, useState } from "react";

import {
  ApiError,
  canMutate,
  getHealingRun,
  listApprovals,
  listAuditLogs,
  listClusters,
  listEvents,
  listHealingRuns,
  listRoutes,
  logout,
  me,
  verifyAudit,
} from "@/src/lib/api";
import type {
  Actor,
  Approval,
  AuditEntry,
  AuditVerify,
  EventCluster,
  EventRecord,
  HealingRun,
  LiveEvent,
  RouteRecord,
} from "@/src/lib/types";
import { useEventStream } from "@/src/hooks/useEventStream";

import { ApprovalInbox } from "./ApprovalInbox";
import { AuditLogPanel } from "./AuditLogPanel";
import { EventsPanel } from "./EventsPanel";
import { Header } from "./Header";
import { HealingTracePanel } from "./HealingTracePanel";
import { LoginView } from "./LoginView";
import { RoutesPanel } from "./RoutesPanel";
import { SimulatorBar } from "./SimulatorBar";
import { TelemetryStrip } from "./TelemetryStrip";
import { TopologyMount } from "./TopologyMount";

export function ConsoleApp({ gatewayUrl }: { gatewayUrl: string }) {
  const [actor, setActor] = useState<Actor | null>(null);
  const [booting, setBooting] = useState(true);
  const [routes, setRoutes] = useState<RouteRecord[]>([]);
  const [events, setEvents] = useState<EventRecord[]>([]);
  const [clusters, setClusters] = useState<EventCluster[]>([]);
  const [verification, setVerification] = useState<AuditVerify | null>(null);
  const [runs, setRuns] = useState<HealingRun[]>([]);
  const [selectedRun, setSelectedRun] = useState<HealingRun | null>(null);
  const [pending, setPending] = useState<Approval[]>([]);
  const [approved, setApproved] = useState<Approval[]>([]);
  const [runDetails, setRunDetails] = useState<Record<string, HealingRun>>({});
  const [audit, setAudit] = useState<AuditEntry[]>([]);
  const [statusFilter, setStatusFilter] = useState("");
  const [routeFilter, setRouteFilter] = useState("");
  const [loadError, setLoadError] = useState("");
  const [loading, setLoading] = useState(true);
  const [liveEvent, setLiveEvent] = useState<LiveEvent | null>(null);
  const [coldStart, setColdStart] = useState(false);
  const selectedId = useRef<string | null>(null);
  const refreshInFlight = useRef(false);
  const refreshQueued = useRef(false);
  const refreshRef = useRef<() => Promise<void>>(async () => {});

  async function refresh() {
    if (!actor) return;
    if (refreshInFlight.current) {
      refreshQueued.current = true;
      return;
    }
    refreshInFlight.current = true;
    try {
      const [routeBody, eventBody, runBody, pendingBody, approvedBody, auditBody, clusterBody, verifyBody] = await Promise.all([
        listRoutes(),
        listEvents({ status: statusFilter, routeId: routeFilter }),
        listHealingRuns(),
        listApprovals("pending"),
        listApprovals("approved"),
        listAuditLogs(),
        listClusters(routeFilter),
        verifyAudit(),
      ]);
      setRoutes(routeBody.routes ?? []);
      setEvents(eventBody.events ?? []);
      setRuns(runBody.healing_runs ?? []);
      setPending(pendingBody.approvals ?? []);
      setApproved(approvedBody.approvals ?? []);
      setAudit(auditBody.audit_logs ?? []);
      setClusters(clusterBody.clusters ?? []);
      setVerification(verifyBody);

      const ids = new Set<string>();
      for (const approval of [...(pendingBody.approvals ?? []), ...(approvedBody.approvals ?? [])]) {
        ids.add(approval.healing_run_id);
      }
      const details: Record<string, HealingRun> = {};
      await Promise.all(
        [...ids].map(async (id) => {
          details[id] = await getHealingRun(id);
        }),
      );
      setRunDetails(details);
      if (selectedId.current) {
        setSelectedRun(details[selectedId.current] ?? (await getHealingRun(selectedId.current)));
      }
    } catch (cause) {
      if (cause instanceof ApiError && cause.status === 401) {
        setActor(null);
        return;
      }
      const isNetworkOrServerError =
        !(cause instanceof ApiError) || cause.status === 0 || cause.status >= 500;
      setLoadError(
        isNetworkOrServerError
          ? "Gateway may be waking up—retrying..."
          : cause instanceof ApiError
            ? cause.message
            : "Console data failed to load.",
      );
      setColdStart(isNetworkOrServerError);
    } finally {
      refreshInFlight.current = false;
      setLoading(false);
      if (refreshQueued.current) {
        refreshQueued.current = false;
        window.setTimeout(() => {
          void refreshRef.current();
        }, 400);
      }
    }
  }

  useEffect(() => {
    refreshRef.current = refresh;
  });

  useEffect(() => {
    let cancelled = false;
    me()
      .then((next) => {
        if (!cancelled) setActor(next);
      })
      .catch(() => {
        if (!cancelled) setActor(null);
      })
      .finally(() => {
        if (!cancelled) setBooting(false);
      });
    return () => {
      cancelled = true;
    };
  }, []);

  useEffect(() => {
    if (!actor) return;
    const timer = setTimeout(() => {
      void refreshRef.current();
    }, 0);
    return () => clearTimeout(timer);
  }, [actor, routeFilter, statusFilter]);

  useEffect(() => {
    if (!coldStart) return;
    const timer = setTimeout(() => {
      setColdStart(false);
      setLoadError("");
      void refreshRef.current();
    }, 5000);
    return () => clearTimeout(timer);
  }, [coldStart]);

  const stream = useEventStream(Boolean(actor), (event) => {
    setLiveEvent(event);
    window.setTimeout(() => {
      void refreshRef.current();
    }, 400);
  });

  async function onLogout() {
    try {
      await logout();
    } finally {
      setActor(null);
      setLiveEvent(null);
    }
  }

  async function onSelectRun(id: string) {
    selectedId.current = id;
    try {
      setSelectedRun(await getHealingRun(id));
    } catch (cause) {
      setLoadError(cause instanceof ApiError ? cause.message : "Healing run failed to load.");
    }
  }

  if (booting) {
    return (
      <main className="login-shell">
        <p className="muted">Checking session</p>
      </main>
    );
  }

  if (!actor) {
    return <LoginView onSignedIn={setActor} />;
  }

  const mutable = canMutate(actor.role);
  const staged = approved
    .map((approval) => ({ approval, run: runDetails[approval.healing_run_id] }))
    .filter((item): item is { approval: Approval; run: HealingRun } => item.run?.proposed_transform?.status === "staged");

  return (
    <main className="shell console-shell">
      <Header actor={actor} gatewayUrl={gatewayUrl} stream={stream} onLogout={() => void onLogout()} />
      <TelemetryStrip
        routes={routes}
        events={events}
        pendingApprovals={pending.length}
        verification={verification}
        stream={stream}
      />
      {loadError ? (
        <div className="load-error-banner" role="alert">
          {loadError}
          <button
            type="button"
            className="ghost"
            onClick={() => {
              setLoadError("");
              setColdStart(false);
              void refresh();
            }}
          >
            Retry
          </button>
        </div>
      ) : null}
      <SimulatorBar
        routes={routes}
        events={events}
        pending={pending}
        staged={staged}
        canSend={mutable}
        onSent={() => void refresh()}
      />
      <section className="panel topology-panel" aria-labelledby="topology-title">
        <div className="panel-head">
          <h2 id="topology-title">Live topology</h2>
          <p>{liveEvent ? liveEvent.type : "Waiting for gateway events"}</p>
        </div>
        <TopologyMount event={liveEvent} />
      </section>
      <div className="console-grid">
        <RoutesPanel
          routes={routes}
          canMutate={mutable}
          loading={loading}
          error=""
          onChanged={() => void refresh()}
        />
        <EventsPanel
          events={events}
          clusters={clusters}
          routes={routes}
          status={statusFilter}
          routeId={routeFilter}
          canMutate={mutable}
          loading={loading}
          error=""
          onFilter={(next) => {
            setStatusFilter(next.status);
            setRouteFilter(next.routeId);
          }}
          onChanged={() => void refresh()}
        />
      </div>
      <HealingTracePanel
        runs={runs}
        selected={selectedRun}
        loading={loading}
        error=""
        onSelect={(id) => void onSelectRun(id)}
      />
      <ApprovalInbox
        pending={pending}
        staged={staged}
        routes={routes}
        runs={runDetails}
        events={events}
        canMutate={mutable}
        loading={loading}
        error=""
        onChanged={() => void refresh()}
      />
      <AuditLogPanel entries={audit} verification={verification} loading={loading} error="" />
    </main>
  );
}
