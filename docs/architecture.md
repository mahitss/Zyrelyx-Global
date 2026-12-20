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

`POST /api/routes/{id}/transforms/{transform_id}/replay` accepts `staged`, `active`, and `rolled_back` versions. It decrypts the oldest DLQ payload in memory, runs `POST /v1/evaluate`, and forwards the transformed body with the original `Idempotency-Key` and `X-SutureHook-Replayed: true`. A canary `2xx` promotes that version to `active`, sets `routes.active_transform_version`, marks the canary delivered, and drains the rest of the DLQ in `created_at` order. A canary failure leaves the version unpromoted, keeps the event in `dlq`, audits `canary.failed`, and returns 422. A `rolled_back` version with an empty DLQ is promoted directly: it was already verified and live, and its quarantined rows were delivered by the earlier drain.

While a route has an active version, `POST /ingress/{slug}` applies those rules through the same sandbox before forwarding. If the sandbox is unreachable or the transformed payload fails schema validation, the event is quarantined instead of being sent downstream.

`POST /api/routes/{id}/rollback` marks the active version `rolled_back` and points the route at the previous rolled-back version, or clears the pointer when there is none. It audits `transform.rolled_back`.

Decrypted payloads are not logged and are not returned by read APIs.

## Control-plane auth, live events, and the producer simulator (M003.1)

Every `/api/*` route except `POST /api/auth/login` requires an HS256 JWT. `GET /healthz`, `GET /readyz`, and `POST /ingress/{slug}` stay outside that check. Ingress still requires the route HMAC.

Because production session cookies are `SameSite=None`, any `/api/*` request that carries an `Origin` header outside `ALLOWED_ORIGINS` is rejected with 403 before authentication. Requests without an `Origin` (server-to-server calls) are unaffected, and `GET`, `HEAD`, and preflights are never blocked.

The token is signed and verified with `crypto/hmac` and `hmac.Equal`. The header must be `alg=HS256`. `none`, a bad signature, a missing `sub` or `role`, a future `iat`, and an expired `exp` all return 401. Roles are `viewer`, `operator`, and `admin`.

`POST /api/auth/login` compares the username and password with SHA-256 digests and `subtle.ConstantTimeCompare`. The password may be `CONTROL_API_PASSWORD` or the hex SHA-256 in `CONTROL_API_PASS_HASH`. A successful login sets an `HttpOnly`, `SameSite=Lax` cookie named `suturehook_session` and also returns the JWT in JSON. `GET /api/auth/me` returns the authenticated `sub` and `role`.

- `viewer` may call `GET` on `/api/routes`, `/api/events`, `/api/healing-runs`, `/api/healing-runs/{id}`, `/api/approvals`, `/api/audit-logs`, and `/api/auth/me`, and may `POST /api/ws/ticket`.
- `operator` and `admin` may also `POST /api/routes`, `/api/events/{id}/heal`, `/api/approvals/{id}/decision`, `/api/routes/{id}/transforms/{tid}/replay`, `/api/routes/{id}/rollback`, and `/api/simulator/send`.
- A missing or invalid token returns 401. A valid token with the wrong role returns 403.

Approval `decided_by` and rollback audit actors are the JWT `sub`. A client-supplied `decided_by` is ignored.

Outside `APP_ENV=dev`, startup fails unless `CONTROL_API_USER` is set and either `CONTROL_API_PASSWORD` or `CONTROL_API_PASS_HASH` is set. Dev may omit them; login then returns 503.

`GET /ws/events` upgrades only when `Origin` is in `ALLOWED_ORIGINS`. `*` is rejected at config load. The socket authenticates with `Authorization: Bearer` or a single-use ticket from `POST /api/ws/ticket`. Tickets last 30 seconds and are deleted on the first consume, including an expired consume. The hub drops a client whose buffer is full instead of blocking ingress. Broadcasts carry event type, time, route id, event id, status, and a short reason code. They do not carry `original_payload_enc`, signing secrets, or raw payloads. Published types are `ingress.delivered`, `ingress.quarantined`, `healing.updated`, `approval.decided`, `transform.promoted`, `transform.rolled_back`, and `replay.completed`.

`POST /api/simulator/send` accepts `{"route_slug":"...","scenario":"valid"|"drift_rename_and_type"|"drift_missing_required"}`. It decrypts that route's signing secret, HMAC-signs the generated body, and posts it to this gateway's own `POST /ingress/{slug}`. The response is the ingress status and JSON body.

Rollback of an active version reactivates the newest older version whose status is `rolled_back`. If there is no such version, `active_transform_version` is cleared.

## Control console (M003.2)

The Next.js console signs in with `POST /api/auth/login` and restores the session with `GET /api/auth/me`. Requests use `credentials: "include"` so the `HttpOnly` `suturehook_session` cookie is sent. The JWT from the login body is not stored. `POST /api/auth/logout` clears that cookie.

After login the console requests a single-use ticket from `POST /api/ws/ticket` and opens `ws` or `wss` to `/ws/events?ticket=...`. A disconnect reconnects with backoff capped at 15 seconds. Live events refresh the route, event, healing, approval, and audit panels.

The topology canvas is a client-only Three.js scene: upstream, gateway, policy sandbox, consumer, and DLQ. Pulses follow `ingress.delivered`, `ingress.quarantined`, `healing.updated`, `approval.decided`, `transform.promoted`, `replay.completed`, and `transform.rolled_back`. Animation pauses while `document.hidden` is true. If WebGL is unavailable the console shows the same path as text.

Operator actions call the real control API: simulator send, route create and rollback, heal, approve or reject, and canary replay. Viewer sessions can read those panels and cannot press the mutating buttons. Event payloads shown in the console are the redacted records returned by `GET /api/events`.

The console CSP `connect-src` allows `'self'`, the `NEXT_PUBLIC_GATEWAY_URL` origin, and the matching `ws` or `wss` origin.

## Production hardening and console surfaces (M005.1)

Stale-event reaper. A `reaper.Worker` polls `ReapStaleReceived` on a configurable interval (default 30s) and moves `received` events older than the stale threshold (default 120s) into the DLQ with `error_reason = 'reaped_stale_received'`. Each reap is audited as `event.reaped_dlq` by actor `reaper`. Wired into `cmd/suturehook/main.go`; configured via `REAPER_INTERVAL_SECONDS` and `REAPER_STALE_SECONDS`.

Audit chain verifier. `GET /api/audit-logs/verify` recomputes the Postgres audit-trigger hash for every `audit_logs` row in id order and returns `{ valid, checked_count, head_hash, broken_at_id }`. The `AuditLogPanel` renders "Chain Verified · N entries" when valid and "Tamper Detected · id N" on mismatch. Viewer-role access is granted in `auth/rbac.go`.

DLQ clusters strip. `GET /api/events/clusters?route_id=` groups `dlq` events by `error_reason` via `ListDLQClusters`, ordered by count then latest timestamp. The `EventsPanel` renders a `cluster-strip` of cluster cards, each with a "Heal Cluster" button that triggers `healEvent` on the cluster's latest event; the button is disabled for viewer sessions.

Side-by-side diff. The `ApprovalInbox` renders each pending approval with a `diff` block showing `redacted_payload` next to `transformed_payload` from the verification report, plus declarative rules and a blast-radius meter.

Chaos test. `TestConcurrentWebhookChaosSettlesCleanly` runs 24 concurrent workers against ingress across valid, drift, bad-signature, and oversized-body scenarios and asserts each event settles to `delivered` or `dlq` with the expected split.

### Verification (M005.1)

- `go test ./...` — pass, including `middleware/origin` and `replay rolled_back` tests.
- `npx tsc --noEmit` — pass.
- `npx eslint .` — pass.
- `npx next build` — pass (Next.js 16.5.3 Turbopack).
- `cargo check --locked` — finished.
- Live browser check — not possible: Docker daemon down, no Postgres on localhost:5432, no web/gateway ports running. Targeted component checks confirmed the three surfaces exist and wire correctly (`ApprovalInbox.tsx` diff, `AuditLogPanel.tsx` badge, `EventsPanel.tsx` cluster strip + Heal Cluster button, wired in `ConsoleApp.tsx` via `listClusters`/`verifyAudit`; backend `handler.go`, `store/clusters.go`, `store/audit_verify.go`, `reaper/reaper.go`).
- Live Postgres concurrent chaos test — not verified (no Postgres available). Remaining follow-up.

## Still out of scope

No further console milestone beyond M005.1 is defined here.
