export type Role = "viewer" | "operator" | "admin";

export type Actor = {
  sub: string;
  role: Role;
};

export type RouteRecord = {
  id: string;
  slug: string;
  name: string;
  downstream_url: string;
  expected_schema: unknown;
  risk_tier: string;
  status: string;
  active_transform_version?: number;
  created_at: string;
  updated_at: string;
};

export type EventRecord = {
  id: string;
  route_id: string;
  idempotency_key: string;
  redacted_payload: unknown;
  signature_valid: boolean;
  status: string;
  http_status?: number;
  error_reason?: string;
  attempt_count: number;
  created_at: string;
  updated_at: string;
};

export type TransformVersion = {
  id: string;
  route_id: string;
  version: number;
  rules: unknown;
  status: string;
  created_by: string;
  verification_report?: { transformed_payload?: unknown } | unknown;
  blast_radius_score: number;
  created_at: string;
};

export type TraceStep = {
  step?: string;
  at?: string;
  diff?: unknown;
  provider?: string;
  fallback?: boolean;
  rules?: unknown;
  valid?: boolean;
  blast_radius_score?: number;
  safe_to_stage?: boolean;
};

export type HealingRun = {
  id: string;
  route_id: string;
  trigger_event_id: string;
  state: string;
  agent_trace: TraceStep[] | unknown;
  proposed_transform_id?: string;
  error_message?: string;
  started_at: string;
  completed_at?: string;
  proposed_transform?: TransformVersion;
};

export type Approval = {
  id: string;
  healing_run_id: string;
  transform_version_id: string;
  route_id: string;
  decision: string;
  decided_by?: string;
  decision_note?: string;
  created_at: string;
  decided_at?: string;
};

export type AuditVerify = {
  valid: boolean;
  checked_count: number;
  head_hash: string;
  broken_at_id: number | null;
};

export type EventCluster = {
  cluster_key: string;
  count: number;
  event_id: string;
  created_at: string;
  error_reason: string;
};

export type AuditEntry = {
  id: number;
  actor: string;
  action: string;
  resource_type: string;
  resource_id?: string;
  metadata: unknown;
  prev_hash: string;
  entry_hash: string;
  created_at: string;
};

export type SimulatorResult = {
  status: number;
  body: unknown;
};

export type LiveEvent = {
  type: string;
  at: string;
  route_id?: string;
  event_id?: string;
  status?: string;
  detail?: string;
};

export type Scenario = "valid" | "drift_rename_and_type" | "drift_missing_required";
