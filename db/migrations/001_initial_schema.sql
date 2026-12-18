-- SutureHook M001.1 initial schema.
-- Local Postgres and Supabase. Service role bypasses RLS. anon/authenticated do not.

CREATE EXTENSION IF NOT EXISTS pgcrypto;

DO $$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'anon') THEN
    CREATE ROLE anon NOLOGIN;
  END IF;
  IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'authenticated') THEN
    CREATE ROLE authenticated NOLOGIN;
  END IF;
  IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'service_role') THEN
    CREATE ROLE service_role NOLOGIN BYPASSRLS;
  END IF;
EXCEPTION
  WHEN insufficient_privilege OR duplicate_object THEN
    RAISE NOTICE 'role bootstrap skipped: %', SQLERRM;
END $$;

CREATE OR REPLACE FUNCTION set_updated_at()
RETURNS trigger
LANGUAGE plpgsql
AS $$
BEGIN
  NEW.updated_at := clock_timestamp();
  RETURN NEW;
END;
$$;

CREATE TABLE routes (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  slug text NOT NULL,
  name text NOT NULL,
  upstream_secret_hash text NOT NULL,
  downstream_url text NOT NULL,
  expected_schema jsonb NOT NULL DEFAULT '{}'::jsonb,
  active_transform_version integer,
  risk_tier text NOT NULL,
  status text NOT NULL DEFAULT 'active',
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT routes_slug_unique UNIQUE (slug),
  CONSTRAINT routes_slug_format CHECK (slug ~ '^[a-z0-9]+(?:-[a-z0-9]+)*$' AND char_length(slug) <= 128),
  CONSTRAINT routes_name_present CHECK (char_length(btrim(name)) > 0 AND char_length(name) <= 200),
  CONSTRAINT routes_secret_hash_present CHECK (char_length(upstream_secret_hash) > 0),
  CONSTRAINT routes_downstream_url_http CHECK (downstream_url ~ '^https?://' AND char_length(downstream_url) <= 2048),
  CONSTRAINT routes_expected_schema_object CHECK (jsonb_typeof(expected_schema) = 'object'),
  CONSTRAINT routes_active_version_positive CHECK (active_transform_version IS NULL OR active_transform_version >= 1),
  CONSTRAINT routes_risk_tier_check CHECK (risk_tier IN ('low', 'medium', 'high')),
  CONSTRAINT routes_status_check CHECK (status IN ('active', 'paused', 'quarantined')),
  CONSTRAINT routes_time_order CHECK (updated_at >= created_at)
);

CREATE TABLE transform_versions (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  route_id uuid NOT NULL REFERENCES routes (id) ON DELETE RESTRICT,
  version integer NOT NULL,
  rules jsonb NOT NULL,
  status text NOT NULL,
  created_by text NOT NULL,
  verification_report jsonb,
  blast_radius_score integer NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT transform_versions_route_version_unique UNIQUE (route_id, version),
  CONSTRAINT transform_versions_version_positive CHECK (version >= 1),
  CONSTRAINT transform_versions_rules_array CHECK (jsonb_typeof(rules) = 'array'),
  CONSTRAINT transform_versions_status_check CHECK (
    status IN ('draft', 'staged', 'pending_approval', 'active', 'rejected', 'rolled_back')
  ),
  CONSTRAINT transform_versions_created_by_present CHECK (char_length(btrim(created_by)) > 0),
  CONSTRAINT transform_versions_report_object CHECK (
    verification_report IS NULL OR jsonb_typeof(verification_report) = 'object'
  ),
  CONSTRAINT transform_versions_blast_radius_check CHECK (blast_radius_score BETWEEN 0 AND 100)
);

CREATE TABLE webhook_events (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  route_id uuid NOT NULL REFERENCES routes (id) ON DELETE RESTRICT,
  idempotency_key text NOT NULL,
  raw_headers jsonb NOT NULL DEFAULT '{}'::jsonb,
  redacted_payload jsonb NOT NULL DEFAULT '{}'::jsonb,
  original_payload_enc text,
  signature_valid boolean,
  status text NOT NULL,
  http_status integer,
  error_reason text,
  attempt_count integer NOT NULL DEFAULT 0,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT webhook_events_route_idempotency_unique UNIQUE (route_id, idempotency_key),
  CONSTRAINT webhook_events_idempotency_present CHECK (char_length(idempotency_key) > 0),
  CONSTRAINT webhook_events_headers_object CHECK (jsonb_typeof(raw_headers) = 'object'),
  CONSTRAINT webhook_events_payload_object CHECK (jsonb_typeof(redacted_payload) = 'object'),
  CONSTRAINT webhook_events_status_check CHECK (
    status IN ('delivered', 'dlq', 'healing', 'replaying', 'failed')
  ),
  CONSTRAINT webhook_events_http_status_check CHECK (http_status IS NULL OR http_status BETWEEN 100 AND 599),
  CONSTRAINT webhook_events_attempt_count_check CHECK (attempt_count >= 0),
  CONSTRAINT webhook_events_time_order CHECK (updated_at >= created_at)
);

CREATE TABLE healing_runs (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  route_id uuid NOT NULL REFERENCES routes (id) ON DELETE RESTRICT,
  trigger_event_id uuid NOT NULL REFERENCES webhook_events (id) ON DELETE RESTRICT,
  state text NOT NULL,
  agent_trace jsonb NOT NULL DEFAULT '[]'::jsonb,
  proposed_transform_id uuid REFERENCES transform_versions (id) ON DELETE RESTRICT,
  error_message text,
  started_at timestamptz NOT NULL DEFAULT now(),
  completed_at timestamptz,
  CONSTRAINT healing_runs_state_check CHECK (
    state IN (
      'queued',
      'contract_diff',
      'synthesizing',
      'verifying',
      'pending_approval',
      'auto_staged',
      'completed',
      'failed'
    )
  ),
  CONSTRAINT healing_runs_trace_array CHECK (jsonb_typeof(agent_trace) = 'array'),
  CONSTRAINT healing_runs_time_order CHECK (completed_at IS NULL OR completed_at >= started_at)
);

CREATE TABLE approvals (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  healing_run_id uuid NOT NULL REFERENCES healing_runs (id) ON DELETE RESTRICT,
  transform_version_id uuid NOT NULL REFERENCES transform_versions (id) ON DELETE RESTRICT,
  route_id uuid NOT NULL REFERENCES routes (id) ON DELETE RESTRICT,
  decision text NOT NULL DEFAULT 'pending',
  decided_by text,
  decision_note text,
  created_at timestamptz NOT NULL DEFAULT now(),
  decided_at timestamptz,
  CONSTRAINT approvals_decision_check CHECK (decision IN ('pending', 'approved', 'rejected')),
  CONSTRAINT approvals_decision_complete CHECK (
    (
      decision = 'pending'
      AND decided_at IS NULL
    )
    OR (
      decision IN ('approved', 'rejected')
      AND decided_at IS NOT NULL
      AND decided_by IS NOT NULL
      AND char_length(btrim(decided_by)) > 0
      AND decided_at >= created_at
    )
  )
);

CREATE TABLE audit_logs (
  id bigserial PRIMARY KEY,
  actor text NOT NULL,
  action text NOT NULL,
  resource_type text NOT NULL,
  resource_id text,
  metadata jsonb NOT NULL DEFAULT '{}'::jsonb,
  prev_hash text NOT NULL,
  entry_hash text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT audit_logs_actor_present CHECK (char_length(btrim(actor)) > 0),
  CONSTRAINT audit_logs_action_present CHECK (char_length(btrim(action)) > 0),
  CONSTRAINT audit_logs_resource_type_present CHECK (char_length(btrim(resource_type)) > 0),
  CONSTRAINT audit_logs_metadata_object CHECK (jsonb_typeof(metadata) = 'object'),
  CONSTRAINT audit_logs_prev_hash_hex CHECK (prev_hash = '' OR prev_hash ~ '^[0-9a-f]{64}$'),
  CONSTRAINT audit_logs_entry_hash_hex CHECK (entry_hash ~ '^[0-9a-f]{64}$'),
  CONSTRAINT audit_logs_prev_hash_unique UNIQUE (prev_hash),
  CONSTRAINT audit_logs_entry_hash_unique UNIQUE (entry_hash)
);

CREATE INDEX routes_status_idx ON routes (status);
CREATE INDEX transform_versions_route_idx ON transform_versions (route_id, version DESC);
CREATE INDEX transform_versions_status_idx ON transform_versions (status);
CREATE INDEX webhook_events_route_created_idx ON webhook_events (route_id, created_at DESC);
CREATE INDEX webhook_events_status_idx ON webhook_events (status);
CREATE INDEX healing_runs_route_state_idx ON healing_runs (route_id, state);
CREATE INDEX healing_runs_trigger_event_idx ON healing_runs (trigger_event_id);
CREATE INDEX approvals_healing_run_idx ON approvals (healing_run_id);
CREATE INDEX approvals_transform_version_idx ON approvals (transform_version_id);
CREATE INDEX approvals_route_decision_idx ON approvals (route_id, decision);
CREATE INDEX audit_logs_resource_idx ON audit_logs (resource_type, resource_id);
CREATE INDEX audit_logs_created_idx ON audit_logs (created_at DESC);

CREATE TRIGGER routes_set_updated_at
BEFORE UPDATE ON routes
FOR EACH ROW
EXECUTE FUNCTION set_updated_at();

CREATE TRIGGER webhook_events_set_updated_at
BEFORE UPDATE ON webhook_events
FOR EACH ROW
EXECUTE FUNCTION set_updated_at();

-- Hash chain. row_security is disabled for this read so FORCE RLS cannot fork the chain.
CREATE OR REPLACE FUNCTION audit_logs_before_insert()
RETURNS trigger
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = public, extensions
AS $$
DECLARE
  prior text;
  prior_id bigint;
  payload text;
BEGIN
  PERFORM set_config('row_security', 'off', true);
  PERFORM pg_advisory_xact_lock(872341);

  SELECT id, entry_hash
    INTO prior_id, prior
  FROM audit_logs
  ORDER BY id DESC
  LIMIT 1
  FOR UPDATE;

  IF prior_id IS NOT NULL AND NEW.id IS NOT NULL AND NEW.id <= prior_id THEN
    RAISE EXCEPTION 'audit_logs id must increase monotonically'
      USING ERRCODE = '23514';
  END IF;

  IF NEW.created_at IS NULL THEN
    NEW.created_at := clock_timestamp();
  END IF;
  IF NEW.metadata IS NULL THEN
    NEW.metadata := '{}'::jsonb;
  END IF;

  NEW.prev_hash := COALESCE(prior, '');
  payload := jsonb_build_array(
    NEW.id,
    NEW.actor,
    NEW.action,
    NEW.resource_type,
    COALESCE(NEW.resource_id, ''),
    NEW.metadata,
    NEW.prev_hash,
    to_char(NEW.created_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS.US"Z"')
  )::text;
  NEW.entry_hash := encode(digest(convert_to(payload, 'UTF8'), 'sha256'), 'hex');
  RETURN NEW;
END;
$$;

CREATE OR REPLACE FUNCTION audit_logs_deny_mutation()
RETURNS trigger
LANGUAGE plpgsql
AS $$
BEGIN
  RAISE EXCEPTION 'audit_logs is append-only'
    USING ERRCODE = '42501';
END;
$$;

CREATE TRIGGER audit_logs_hash_chain
BEFORE INSERT ON audit_logs
FOR EACH ROW
EXECUTE FUNCTION audit_logs_before_insert();

CREATE TRIGGER audit_logs_no_update
BEFORE UPDATE ON audit_logs
FOR EACH ROW
EXECUTE FUNCTION audit_logs_deny_mutation();

CREATE TRIGGER audit_logs_no_delete
BEFORE DELETE ON audit_logs
FOR EACH ROW
EXECUTE FUNCTION audit_logs_deny_mutation();

CREATE TRIGGER audit_logs_no_truncate
BEFORE TRUNCATE ON audit_logs
FOR EACH STATEMENT
EXECUTE FUNCTION audit_logs_deny_mutation();

REVOKE ALL ON FUNCTION audit_logs_before_insert() FROM PUBLIC;
REVOKE ALL ON FUNCTION audit_logs_deny_mutation() FROM PUBLIC;
REVOKE ALL ON FUNCTION set_updated_at() FROM PUBLIC;

ALTER TABLE routes ENABLE ROW LEVEL SECURITY;
ALTER TABLE routes FORCE ROW LEVEL SECURITY;
ALTER TABLE transform_versions ENABLE ROW LEVEL SECURITY;
ALTER TABLE transform_versions FORCE ROW LEVEL SECURITY;
ALTER TABLE webhook_events ENABLE ROW LEVEL SECURITY;
ALTER TABLE webhook_events FORCE ROW LEVEL SECURITY;
ALTER TABLE healing_runs ENABLE ROW LEVEL SECURITY;
ALTER TABLE healing_runs FORCE ROW LEVEL SECURITY;
ALTER TABLE approvals ENABLE ROW LEVEL SECURITY;
ALTER TABLE approvals FORCE ROW LEVEL SECURITY;
ALTER TABLE audit_logs ENABLE ROW LEVEL SECURITY;
ALTER TABLE audit_logs FORCE ROW LEVEL SECURITY;

-- No policies. Non-bypass roles receive zero rows. service_role is created with BYPASSRLS.
REVOKE ALL ON TABLE
  routes,
  transform_versions,
  webhook_events,
  healing_runs,
  approvals,
  audit_logs
FROM PUBLIC;

REVOKE ALL ON ALL SEQUENCES IN SCHEMA public FROM PUBLIC;

DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'anon') THEN
    EXECUTE 'REVOKE ALL ON TABLE routes, transform_versions, webhook_events, healing_runs, approvals, audit_logs FROM anon';
  END IF;
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'authenticated') THEN
    EXECUTE 'REVOKE ALL ON TABLE routes, transform_versions, webhook_events, healing_runs, approvals, audit_logs FROM authenticated';
  END IF;
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'service_role') THEN
    EXECUTE 'GRANT ALL PRIVILEGES ON TABLE routes, transform_versions, webhook_events, healing_runs, approvals, audit_logs TO service_role';
    EXECUTE 'GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA public TO service_role';
    EXECUTE 'GRANT EXECUTE ON FUNCTION audit_logs_before_insert(), audit_logs_deny_mutation(), set_updated_at() TO service_role';
  END IF;
END $$;
