# Architecture baseline

M001.1 draws a hard line between deterministic code and future agent orchestration.

## ADR-001 — Four deployable boundaries

- **Gateway (Go).** Accepts HTTP, validates configuration, applies transport policy, and proxies signed webhooks. It stores routes, redacted events, and audit rows in Postgres. It does not evaluate transform rules and it does not call an LLM.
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

`GET /readyz` pings Postgres. With no `DATABASE_URL` in dev it returns `503 {"status":"degraded","db":"unconfigured"}`. A failed ping returns 503. It never reports ready when the database is down.

## Ingress and control API (M001.2)

`POST /ingress/{slug}` is the data-plane proxy.

1. The body is limited to 1 MiB.
2. The route is loaded by slug. Unknown routes return 404. `paused` and `quarantined` return 423.
3. `X-SutureHook-Signature` must be `sha256=<hex>` of HMAC-SHA256 over the raw body. Comparison uses `hmac.Equal`. A bad signature returns 401 and writes `signature.rejected` to `audit_logs`. Nothing is forwarded.
4. `routes.upstream_secret_hash` is the hex SHA-256 of the signing secret. `routes.upstream_secret_enc` is that same secret encrypted with AES-256-GCM under `PAYLOAD_ENC_KEY`. The list APIs never return either value.
5. The idempotency key is the `Idempotency-Key` header, or the SHA-256 hex of the raw body when the header is absent. A duplicate returns `200 {"status":"deduplicated"}` and is not forwarded again.
6. The original body is encrypted (12-byte nonce prepended, then base64) into `original_payload_enc`. A redacted JSON object is stored in `redacted_payload`. Sensitive keys become `[REDACTED_SECRET]`, token-shaped strings become `[REDACTED_TOKEN]`, and emails keep only the domain as `***@example.com`.
7. A 2xx from `downstream_url` marks the event `delivered` and the proxy returns 200. A 4xx, 5xx, timeout, or network error marks it `dlq`, writes `event.quarantined_dlq`, and returns `202 {"status":"quarantined","event_id":"...","reason":"..."}`.

Control routes, all unauthenticated in this milestone:

- `POST /api/routes` creates a route and audits `route.created`. `downstream_url` must be `http` or `https` with a host. Loopback, private addresses, and names such as `localhost` or `demo-consumer` are accepted only when `APP_ENV=dev` or `DOWNSTREAM_ALLOW_PRIVATE=true`. Link-local addresses are always rejected.
- `GET /api/routes`
- `GET /api/events?route_id=&status=&limit=` returns `redacted_payload` only.
- `GET /api/audit-logs?limit=`

`PAYLOAD_ENC_KEY` is 64 hex characters or standard base64 for exactly 32 bytes.

## Healing engine (M002.1)

The Rust library applies a closed set of declarative operations and nothing else: `rename`, `coerce` (`integer`, `integer_cents`, `string`, `boolean`), `default`, `drop`, and `extract_nested`. `POST /v1/evaluate` accepts at most 256 KiB and 20 rules. It returns the transformed object, schema errors, adversarial results for null fields, a missing key, an empty object, and a unicode value, plus the existing blast-radius score. The evaluator does not open sockets or read the filesystem. The binary is the only HTTP surface.

The Go healer is an explicit state machine:

`queued` → `contract_diff` → `synthesizing` → `verifying` → `auto_staged` or `pending_approval` or `failed`.

The contract agent diffs `redacted_payload` against `expected_schema`. The synthesizer asks OpenRouter or Gemini only when `LLM_PROVIDER` is set and a key is present. Every provider error, missing key, or illegal operation falls back to deterministic rules. The prompt is built from the redacted payload, the schema, and the diff. `original_payload_enc` is not a function argument. The verifier posts that same redacted JSON to the Rust sandbox. A low-risk route with a score of 35 or less and a valid verification is `auto_staged`. Anything else that still verifies becomes `pending_approval` and inserts an `approvals` row. Failures stay `failed`.

`POST /api/events/{id}/heal` runs that machine for a DLQ event. `GET /api/healing-runs`, `GET /api/healing-runs/{id}`, and `GET /api/approvals` read the records.

## Approval, replay, and hot-patch (M002.2)

`POST /api/approvals/{id}/decision` with `{"decision":"approved"|"rejected","decided_by":"...","note":"..."}` updates the approval, the transform version, and the healing run in one transaction. Approved moves the version to `staged` and the run to `completed`. Rejected marks both rejected and failed. A second decision returns 409.

`POST /api/routes/{id}/transforms/{transform_id}/replay` accepts only `staged` or `active` versions. It decrypts the oldest DLQ payload in memory, runs `POST /v1/evaluate`, and forwards the transformed body with the original `Idempotency-Key` and `X-SutureHook-Replayed: true`. A canary `2xx` promotes that version to `active`, sets `routes.active_transform_version`, marks the canary delivered, and drains the rest of the DLQ in `created_at` order. A canary failure leaves the version unpromoted, keeps the event in `dlq`, audits `canary.failed`, and returns 422.

While a route has an active version, `POST /ingress/{slug}` applies those rules through the same sandbox before forwarding. If the sandbox is unreachable or the transformed payload fails schema validation, the event is quarantined instead of being sent downstream.

`POST /api/routes/{id}/rollback` marks the active version `rolled_back` and points the route at the previous rolled-back version, or clears the pointer when there is none. It audits `transform.rolled_back`.

Decrypted payloads are not logged and are not returned by read APIs. The control API is still unauthenticated.

## Still out of scope

Console authentication and the Three.js topology canvas.
