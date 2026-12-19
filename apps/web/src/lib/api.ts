import type {
  Actor,
  Approval,
  AuditEntry,
  AuditVerify,
  EventCluster,
  EventRecord,
  HealingRun,
  RouteRecord,
  Scenario,
  SimulatorResult,
} from "./types";

export class ApiError extends Error {
  status: number;
  body: unknown;

  constructor(status: number, body: unknown) {
    super(errorMessage(status, body));
    this.status = status;
    this.body = body;
  }
}

function errorMessage(status: number, body: unknown): string {
  if (body && typeof body === "object" && "error" in body && typeof body.error === "string") {
    return `${status} ${body.error}`;
  }
  return `Request failed with ${status}`;
}

function gatewayBase(): string {
  const raw = process.env.NEXT_PUBLIC_GATEWAY_URL?.trim() ?? "";
  return raw.replace(/\/$/, "");
}

async function request<T>(path: string, init: RequestInit = {}): Promise<T> {
  const base = gatewayBase();
  if (!base) {
    throw new ApiError(0, { error: "gateway_url_unconfigured" });
  }
  const headers = new Headers(init.headers);
  if (init.body && !headers.has("Content-Type")) {
    headers.set("Content-Type", "application/json");
  }
  const response = await fetch(`${base}${path}`, {
    ...init,
    headers,
    credentials: "include",
    cache: "no-store",
  });
  const text = await response.text();
  let body: unknown = null;
  if (text) {
    try {
      body = JSON.parse(text) as unknown;
    } catch {
      body = { error: "invalid_json" };
    }
  }
  if (!response.ok) {
    throw new ApiError(response.status, body);
  }
  return body as T;
}

export function canMutate(role: string): boolean {
  return role === "operator" || role === "admin";
}

export function login(username: string, password: string): Promise<Actor> {
  return request<Actor>("/api/auth/login", {
    method: "POST",
    body: JSON.stringify({ username, password }),
  });
}

export function logout(): Promise<{ status: string }> {
  return request<{ status: string }>("/api/auth/logout", { method: "POST" });
}

export function me(): Promise<Actor> {
  return request<Actor>("/api/auth/me");
}

export function listRoutes(): Promise<{ routes: RouteRecord[] }> {
  return request<{ routes: RouteRecord[] }>("/api/routes");
}

export function createRoute(input: {
  slug: string;
  name: string;
  signing_secret: string;
  downstream_url: string;
  expected_schema: unknown;
  risk_tier: string;
}): Promise<RouteRecord> {
  return request<RouteRecord>("/api/routes", {
    method: "POST",
    body: JSON.stringify(input),
  });
}

export function rollbackRoute(routeId: string): Promise<{ status: string }> {
  return request<{ status: string }>(`/api/routes/${routeId}/rollback`, { method: "POST" });
}

export function listEvents(filter: { routeId?: string; status?: string }): Promise<{ events: EventRecord[] }> {
  const query = new URLSearchParams();
  if (filter.routeId) query.set("route_id", filter.routeId);
  if (filter.status) query.set("status", filter.status);
  const suffix = query.size > 0 ? `?${query.toString()}` : "";
  return request<{ events: EventRecord[] }>(`/api/events${suffix}`);
}

export function listClusters(routeId?: string): Promise<{ clusters: EventCluster[] }> {
  const suffix = routeId ? `?route_id=${encodeURIComponent(routeId)}` : "";
  return request<{ clusters: EventCluster[] }>(`/api/events/clusters${suffix}`);
}

export function verifyAudit(): Promise<AuditVerify> {
  return request<AuditVerify>("/api/audit-logs/verify");
}

export function healEvent(eventId: string): Promise<unknown> {
  return request<unknown>(`/api/events/${eventId}/heal`, { method: "POST" });
}

export function listHealingRuns(): Promise<{ healing_runs: HealingRun[] }> {
  return request<{ healing_runs: HealingRun[] }>("/api/healing-runs");
}

export function getHealingRun(id: string): Promise<HealingRun> {
  return request<HealingRun>(`/api/healing-runs/${id}`);
}

export function listApprovals(decision?: string): Promise<{ approvals: Approval[] }> {
  const suffix = decision ? `?decision=${encodeURIComponent(decision)}` : "";
  return request<{ approvals: Approval[] }>(`/api/approvals${suffix}`);
}

export function decideApproval(id: string, decision: "approved" | "rejected", note: string): Promise<{ status: string }> {
  return request<{ status: string }>(`/api/approvals/${id}/decision`, {
    method: "POST",
    body: JSON.stringify({ decision, note }),
  });
}

export function replayTransform(routeId: string, transformId: string): Promise<unknown> {
  return request<unknown>(`/api/routes/${routeId}/transforms/${transformId}/replay`, { method: "POST" });
}

export function listAuditLogs(): Promise<{ audit_logs: AuditEntry[] }> {
  return request<{ audit_logs: AuditEntry[] }>("/api/audit-logs?limit=50");
}

export function sendScenario(routeSlug: string, scenario: Scenario): Promise<SimulatorResult> {
  return request<SimulatorResult>("/api/simulator/send", {
    method: "POST",
    body: JSON.stringify({ route_slug: routeSlug, scenario }),
  });
}

export function issueTicket(): Promise<{ ticket: string; expires_in: number }> {
  return request<{ ticket: string; expires_in: number }>("/api/ws/ticket", { method: "POST" });
}

export function eventSocketUrl(ticket: string): string {
  const base = gatewayBase();
  const url = new URL(base);
  url.protocol = url.protocol === "https:" ? "wss:" : "ws:";
  url.pathname = "/ws/events";
  url.search = `ticket=${encodeURIComponent(ticket)}`;
  return url.toString();
}

export function formatJson(value: unknown): string {
  try {
    return JSON.stringify(value, null, 2);
  } catch {
    return String(value);
  }
}
