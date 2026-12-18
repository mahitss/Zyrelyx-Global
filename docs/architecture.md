# Architecture baseline

M001.1 draws a hard line between deterministic code and future agent orchestration.

## ADR-001 — Four deployable boundaries

- **Gateway (Go).** Accepts HTTP, validates configuration, applies transport policy (headers, CORS, request id, rate limit), and exposes health. It does not evaluate transform rules and it does not call an LLM.
- **Policy engine (Rust).** Pure functions over rule structs: path validation and blast-radius scoring. The binary's HTTP listener is a health probe outside the library. The library has no socket, filesystem, or database API.
- **Demo consumer (Go).** A stand-in downstream. It enforces one order contract and deduplicates in memory. It is not the system of record.
- **Web console (Next.js).** Renders operator chrome and the live gateway health probe. It does not invent route or healing state.

Shared types cross these boundaries as JSON and SQL, not as a shared runtime module.

## ADR-002 — Deterministic core versus later agents

Healing, in a later milestone, may read `webhook_events`, propose a `transform_versions` row, and write an `approvals` row. That work is outside the webhook accept path.

Rules that can change a payload must pass through the Rust engine and a stored verification report before a route's `active_transform_version` changes. The engine in this milestone does not apply a transform. Scoring and structural validation are the whole contract.

`LLM_PROVIDER`, `OPENROUTER_API_KEY`, and `GEMINI_API_KEY` are reserved names. No process reads them.

## ADR-003 — Data ownership

Postgres is the system of record for routes, versions, events, healing runs, approvals, and the audit chain.

- Primary keys are UUIDs except `audit_logs.id`, which is `bigserial` so the hash chain has a total order.
- `original_payload_enc` is ciphertext text. Callers must encrypt before insert. The schema has no plaintext payload column.
- `webhook_events` is unique on `(route_id, idempotency_key)`.
- Deletes of parent rows are `RESTRICT` so history cannot disappear through a cascade.
- Row level security is enabled and forced on every application table. There are no `anon` or `authenticated` policies, so those roles see nothing. A role with `BYPASSRLS` (Supabase `service_role`, and the local Docker superuser) can read and write.
- The audit insert trigger is `SECURITY DEFINER`, takes a transaction advisory lock, turns `row_security` off for the chain read, and overwrites both hashes. `prev_hash` and `entry_hash` are each unique, so the table is a single linked list. `UPDATE`, `DELETE`, and `TRUNCATE` raise `42501`.

The local `POSTGRES_USER` in Docker is a superuser and bypasses RLS. That is local convenience, not the hosted Supabase posture.

## ADR-004 — Fail closed

`APP_ENV=dev` is the only mode that may boot without `DATABASE_URL`, `JWT_SECRET`, and `PAYLOAD_ENC_KEY`. Unset, `production`, and `staging` all require those values, reject placeholders, and require an explicit origin list. `ALLOWED_ORIGINS=*` is invalid in every mode.

The gateway does not open a database pool yet. Readiness must not be read as proof that Postgres is reachable.

## Out of scope for M001.1

Payload transformation, signature verification, healing runs, approval workflow, authentication of the console, and the Three.js topology canvas.
