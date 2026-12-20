# Continuous Engineering Ledger

## M001.1 — Foundation and architecture baseline

- Date: 2026-12-19
- Branch: `feat/m001-1-monorepo-scaffold`
- Starting point: GitHub `mahitss/Zyrelyx-Global` was empty (HTTP 409 on the commits API). The workspace was not a git repository and contained no files. Starting SHA: none.

### Scope

Monorepo boundaries for the Go gateway, Rust policy engine, Go demo consumer, and Next.js console. Postgres schema with forced RLS and an append-only hash-chained audit log. Fail-closed config, security headers, strict CORS, Compose, and CI.

### Decisions

- Only `APP_ENV=dev` may boot without `DATABASE_URL`, `JWT_SECRET`, and `PAYLOAD_ENC_KEY`. Every other value fail-closes. `ALLOWED_ORIGINS=*` is invalid in every mode.
- Gateway `/readyz` reports configuration acceptance. It does not claim a database connection.
- The Rust library scores blast radius and validates rule paths. It does not transform payloads and does not call a model.
- `audit_logs` overwrites `prev_hash` and `entry_hash` in a `SECURITY DEFINER` trigger, locks the chain with `pg_advisory_xact_lock`, and rejects `UPDATE`, `DELETE`, and `TRUNCATE`.
- Three.js is not installed. The console reserves a topology frame and does not draw a fake graph.
- LLM environment variables are documented and unread.

### Verification

| Check | Result |
| --- | --- |
| Gateway unit tests | Pass (`go test` on the host, and `go test -race` in `golang:1.27`) |
| Demo consumer unit tests | Pass (same split) |
| Policy engine `cargo test` and `cargo build` | Pass on the host with the gnu self-contained linker |
| Web `npm run lint`, `tsc --noEmit`, `npm run build` | Pass (Next.js 16.5.3) |
| Schema apply on Postgres 16.16 | Pass. Hash chain links. Update, delete, and truncate of `audit_logs` raise `audit_logs is append-only`. `anon` sees 0 route rows. `service_role` sees 1. Blast radius 101 is rejected. |
| Console in the browser | Pass. Status moved from "Checking gateway" to "Gateway healthy" against a live gateway, then to "Gateway unreachable" after that process stopped. Desktop and 390px layouts checked. |
| Production gateway boot without secrets | Exit 1: `DATABASE_URL`, `JWT_SECRET`, `PAYLOAD_ENC_KEY`, and `ALLOWED_ORIGINS` are required. |
| Host `go test -race` | Fail. `go: -race requires cgo; enable cgo by setting CGO_ENABLED=1`. Host `go vet` exits 0. The installed `gcc` is a link-only shim and cannot compile the race runtime. |
| `docker compose up --build` | Not run. Service images were not built. |
| GitHub Actions | Configured. Not executed; the branch was not pushed. |

### Follow-ups

- Payload transformation, signature checks, healing runs, and the topology canvas are later milestones.
- Push the feature branch before CI can be observed.
- A C compiler that can compile, not only link, is required before `-race` works on this Windows host.

## M001.2 — Core data plane

- Date: 2026-12-19
- Branch: `feat/m001-2-core-data-plane`
- Starting SHA: `eb394c9f62d26a77269a158ef49dab99483c6fa3` on `main`

### Scope

Postgres-backed gateway ingress. HMAC-SHA256 verification, AES-256-GCM payload encryption, deterministic redaction, downstream proxy, and DLQ quarantine with audit rows.

### Decisions

- `routes.upstream_secret_hash` stores SHA-256 hex of the signing secret. `routes.upstream_secret_enc` stores the secret as AES-256-GCM ciphertext so signatures can be checked after restart. List APIs return neither.
- `webhook_events.status` gained `received` so a row can exist before the forward attempt. Migration `002_ingress_status_and_secret.sql`.
- `PAYLOAD_ENC_KEY` must decode to 32 bytes (64 hex chars or standard base64) whenever it is set. Dev may leave it empty; ingress then returns 503 instead of storing plaintext.
- Loopback and private downstreams are allowed only in dev or with `DOWNSTREAM_ALLOW_PRIVATE=true`. Link-local addresses are always rejected.
- The control API is not authenticated yet.

### Verification

Host `go test ./...` passed for api, config, health, http, ingress, and security.

`docker run ... golang:1.27 sh -c "go vet ./... && go test -race ./... && go build -o /tmp/suturehook ./cmd/suturehook"` exited 0:

```text
ok  	suturehook/gateway/internal/api	1.091s
ok  	suturehook/gateway/internal/config	1.217s
ok  	suturehook/gateway/internal/e2e	1.285s
ok  	suturehook/gateway/internal/health	1.272s
ok  	suturehook/gateway/internal/http	1.056s
ok  	suturehook/gateway/internal/http/middleware	1.067s
ok  	suturehook/gateway/internal/ingress	1.769s
ok  	suturehook/gateway/internal/security	3.079s
```

Demo consumer, same container command, exited 0:

```text
ok  	suturehook/demo-consumer/internal/webhook	1.081s
```

Live test `SUTUREHOOK_E2E=1 go test ./internal/e2e -count=1 -v` against Postgres 16 on port 54329 and demo-consumer on port 18081:

```text
=== RUN   TestLiveIngressAgainstPostgresAndConsumer
--- PASS: TestLiveIngressAgainstPostgresAndConsumer (0.53s)
PASS
ok  	suturehook/gateway/internal/e2e	3.120s
```

That run created a route, saw `/readyz` report `db: ok`, delivered a valid order with 200, quarantined a string `amount_cents` as DLQ with 202, and listed the event with `***@example.com` and no `original_payload_enc`.

### Follow-ups

- `UpdateRouteStatus` is implemented and not covered by its own test.
- Control-plane authentication is still absent.
- GitHub Actions has not run on this branch.

## M002.1 — Healing engine

- Date: 2026-12-19
- Branch: `feat/m002-1-healing-engine`
- Starting SHA: `8ffa887c636d0fe5bf812a977d685dab16db3fcf` on `main`

### Scope

Rust `POST /v1/evaluate` executes rename, coerce, default, drop, and extract_nested. The Go healer diffs a DLQ event, synthesizes rules with a deterministic fallback, verifies them in the sandbox, and either auto-stages or opens an approval.

### Decisions

- Low risk and blast radius `<= 35`, with a valid adversarial report, ends in `auto_staged`. Every other successful verification ends in `pending_approval` and inserts `approvals.decision = 'pending'`.
- `LLM_PROVIDER=deterministic`, a missing key, a provider error, or an illegal op all use the offline rules. The model request is built only from `redacted_payload`, the schema, and the diff.
- The sandbox body cap is 256 KiB and the rule cap is 20. Scoring still uses the existing blast-radius function.
- `integer_cents` treats a decimal string as dollars (`"129.50"` → `12950`) and leaves an integer value unchanged.

### Verification

`cargo test` in `services/policy-engine`: 9 passed, including the five transform ops, schema failure, unknown op, adversarial checks, blast-radius clamp, and `POST /v1/evaluate`. `cargo build` finished the dev profile.

`golang:1.27` `go vet ./... && go test -race ./... && go build` exited 0:

```text
ok  	suturehook/gateway/internal/api	1.041s
ok  	suturehook/gateway/internal/config	1.046s
ok  	suturehook/gateway/internal/e2e	1.040s
ok  	suturehook/gateway/internal/healer	1.097s
ok  	suturehook/gateway/internal/health	1.036s
ok  	suturehook/gateway/internal/http	1.033s
ok  	suturehook/gateway/internal/http/middleware	1.034s
ok  	suturehook/gateway/internal/ingress	1.082s
ok  	suturehook/gateway/internal/security	3.036s
```

The healer tests cover `buyer_email` → `customer_email`, `"129.50"` as `integer_cents`, deterministic rules, rejection of op `exec`, low-risk `auto_staged`, and high-risk `pending_approval` with an approval row and a populated `agent_trace`.

### Follow-ups

- Healing SQL was not executed against Postgres in this pass. The orchestrator tests use an in-memory repository.
- A live OpenRouter or Gemini call was not made.
- Replay of an auto-staged transform is M002.2.

## M002.2 — Approval, replay, and hot-patch

- Date: 2026-12-19
- Branch: `feat/m002-2-replay-and-hotpatch`
- Starting SHA: `539328a375d13683fa2fb5d64e57eff015b2d087` on `main`

### Scope

Transactional approval decisions, canary DLQ replay through the Rust sandbox, promotion of the active transform, ordered DLQ drain, ingress hot-patch, and rollback. The Postgres round-trip for healing runs, transform versions, and approvals is included in the live test.

### Decisions

- Approval, promotion, and rollback each run in one database transaction and append an audit row in that same transaction.
- A second decision, a non-staged transform, or an empty DLQ returns 409. A failed canary does not promote the version and returns 422.
- Replay decrypts `original_payload_enc` only inside the worker. The plaintext is not logged and is not returned by read APIs.
- Ingress applies `routes.active_transform_version` through `POST /v1/evaluate` before forwarding. A sandbox failure quarantines the event.

### Verification

`golang:1.27` `go vet ./... && go test -race ./... && go build` exited 0:

```text
ok  	suturehook/gateway/internal/api	2.553s
ok  	suturehook/gateway/internal/config	1.994s
ok  	suturehook/gateway/internal/e2e	1.206s
ok  	suturehook/gateway/internal/healer	2.550s
ok  	suturehook/gateway/internal/health	1.128s
ok  	suturehook/gateway/internal/http	1.051s
ok  	suturehook/gateway/internal/http/middleware	1.102s
ok  	suturehook/gateway/internal/ingress	1.449s
ok  	suturehook/gateway/internal/replay	1.324s
ok  	suturehook/gateway/internal/security	3.053s
```

Live test against Postgres 16, the Rust policy engine on port 18090, and the demo consumer:

```text
=== RUN   TestLiveHealApproveReplayHotPatchRollback
--- PASS: TestLiveHealApproveReplayHotPatchRollback (1.86s)
PASS
ok  	suturehook/gateway/internal/e2e	4.455s
```

That run created a high-risk route, delivered a valid order, quarantined `buyer_email` plus `"129.50"`, healed it to `pending_approval`, approved it, rejected a second decision with 409, replayed the canary to `promoted`, hot-patched a second drifted order to `delivered`, and rolled the route back.

No Rust changes, so `cargo test` was not re-run.

### Follow-ups

- The control API is still unauthenticated.
- A live LLM provider call is still untested.

## M003.1 — Control-plane auth, live events, and producer simulator

- Date: 2026-12-19
- Branch: `feat/m003-1-auth-ws-simulator`
- Starting SHA: `55f65e2fcaea249bfc82fcec674d76eada5cab03` on `feat/m002-2-replay-and-hotpatch` (`main` was at the same commit)

### Scope

HS256 JWT auth and RBAC on `/api/*`, a WebSocket event hub at `GET /ws/events`, a producer simulator that posts signed webhooks through ingress, and a multi-version rollback selection test.

### Decisions

- JWTs are HS256 only. Verification uses `hmac.Equal` and rejects `alg=none`, a bad signature, expiry, and an unknown role.
- `viewer` is read-only except `POST /api/ws/ticket`. `operator` and `admin` may mutate routes, heal, decide, replay, roll back, and run the simulator.
- Approval and rollback actors come from the JWT `sub`.
- WebSocket tickets are random, single-use, and expire after 30 seconds. Origin must match `ALLOWED_ORIGINS`.
- The simulator signs with the route secret and calls `POST /ingress/{slug}` on the local gateway port.
- Non-dev startup requires `CONTROL_API_USER` and a password or password hash.
- Rollback reactivates the newest older `rolled_back` version.

### Verification

`docker run --rm -v "C:\Users\pc\OneDrive\Desktop\Zyrelyx Global\services\gateway:/src" -w /src golang:1.27 sh -c "go vet ./... && go test -race ./... && go build ./..."` exited 0. Exact output:

```text
go: downloading github.com/jackc/pgx/v5 v5.13.0
go: downloading github.com/coder/websocket v1.8.13
go: downloading github.com/jackc/pgpassfile v1.0.0
go: downloading golang.org/x/text v0.41.0
go: downloading github.com/jackc/pgservicefile v0.0.0-20240606120523-5a60cdf6a761
go: downloading github.com/jackc/puddle/v2 v2.2.3
go: downloading golang.org/x/sync v0.22.0
?   	suturehook/gateway/cmd/suturehook	[no test files]
ok  	suturehook/gateway/internal/api	1.138s
ok  	suturehook/gateway/internal/auth	1.132s
ok  	suturehook/gateway/internal/config	1.117s
ok  	suturehook/gateway/internal/e2e	1.149s
ok  	suturehook/gateway/internal/healer	1.204s
ok  	suturehook/gateway/internal/health	1.105s
ok  	suturehook/gateway/internal/http	1.090s
ok  	suturehook/gateway/internal/http/middleware	1.087s
?   	suturehook/gateway/internal/httpx	[no test files]
ok  	suturehook/gateway/internal/ingress	1.394s
ok  	suturehook/gateway/internal/replay	1.207s
ok  	suturehook/gateway/internal/security	3.213s
ok  	suturehook/gateway/internal/simulator	1.296s
ok  	suturehook/gateway/internal/store	1.159s
ok  	suturehook/gateway/internal/ws	1.167s
```

Host `go test` of the covering cases:

```text
=== RUN   TestJWTValidExpiredTamperedAndNone
--- PASS: TestJWTValidExpiredTamperedAndNone (0.00s)
=== RUN   TestRBACViewerGetAllowedPostForbiddenAndAnonymousRejected
--- PASS: TestRBACViewerGetAllowedPostForbiddenAndAnonymousRejected (0.00s)
=== RUN   TestOriginRejectedBeforeUpgrade
--- PASS: TestOriginRejectedBeforeUpgrade (0.00s)
=== RUN   TestTicketSingleUseAndExpiry
--- PASS: TestTicketSingleUseAndExpiry (0.00s)
=== RUN   TestSimulatorValidAndDriftHitIngress
--- PASS: TestSimulatorValidAndDriftHitIngress (0.03s)
=== RUN   TestPreviousRolledBackVersionRestoresV1
--- PASS: TestPreviousRolledBackVersionRestoresV1 (0.00s)
```

The simulator test posts a valid order and gets ingress 200, then posts `drift_rename_and_type` and `drift_missing_required` and gets 202. The rollback test restores version 1 after version 2 was current.

### Follow-ups

- The console still has no login form and does not open `/ws/events`.
- A live Postgres replay of two promoted transform versions was not run. The selection function used by rollback is unit-tested.
- Live e2e tests were not re-run in this milestone. They now log in with `CONTROL_API_USER` and `CONTROL_API_PASSWORD` when `SUTUREHOOK_E2E=1`.
- WebSocket tickets live in process memory and disappear on restart.

## M003.2 — Control console, live topology, and operator workflow

- Date: 2026-12-19
- Branch: `feat/m003-2-console-ui`
- Starting SHA: `545b374a57c468c399273057294f7c3c9ca439b3` on `feat/m003-1-auth-ws-simulator` (`main` was at the same commit)

### Scope

Login-gated Next.js console wired to the control API and `/ws/events`. Three.js topology, producer simulator, routes, DLQ heal, healing trace, approval and replay, rollback, and the audit log.

### Decisions

- The browser keeps the session in the `HttpOnly` cookie and sends `credentials: "include"`. The login JSON token is discarded.
- `POST /api/auth/logout` clears that cookie. Logout is reachable without a valid session so an expired cookie can still be removed.
- The websocket uses a fresh ticket on every connect and reconnects with backoff capped at 15 seconds.
- Three.js loads only in the browser. WebGL failure falls back to a text path. Animation pauses when the document is hidden.
- `three` and `@types/three` are the only new packages.
- Console refreshes are coalesced so a burst of live events does not trip the gateway rate limit.

### Verification

`cd apps/web && npm run lint && npx tsc --noEmit && npm run build` exited 0. `npm run lint` and `npx tsc --noEmit` printed no diagnostics. Build output:

```text
> suturehook-web@0.1.0 build
> next build

▲ Next.js 16.5.3 (Turbopack)
✓ Running next.config.ts took 449ms

  Creating an optimized production build ...
✓ Compiled successfully in 6.0s
  Running TypeScript ...
  Finished TypeScript in 19.3s ...
  Collecting page data using 5 workers ...
  Generating static pages using 5 workers (0/4) ...
  Generating static pages using 5 workers (1/4) 
  Generating static pages using 5 workers (2/4) 
  Generating static pages using 5 workers (3/4) 
✓ Generating static pages using 5 workers (4/4) in 1047ms
  Finalizing page optimization ...

Route (app)
┌ ○ /
├ ○ /_not-found
└ ○ /icon.svg

○  (Static)  prerendered as static content
```

The served console CSP included `connect-src 'self' http://localhost:18082 ws://localhost:18082`.

Browser run against Postgres 16 on port 54329, the policy engine on 18090, the demo consumer on 18081, the gateway on 18082, and the console on 13000:

- A wrong password showed `Username or password was rejected.`
- Operator login opened the console. Gateway health was healthy and the stream was live.
- The topology canvas mounted with a WebGL context.
- Creating route `orders-console` listed it and wrote `route.created`.
- Valid Order returned ingress status 200 and `delivered`. The event payload showed `***@example.com`. The topology label became `ingress.delivered`.
- Drift: Rename + Type returned ingress status 202 and quarantined the event. The topology label became `ingress.quarantined`.
- Heal Event produced a `pending_approval` run. The trace showed `contract_diff`, `synthesizing`, `verifying`, and `pending_approval`, with blast radius 48 and the proposed rename, coerce, and default rules.
- Approve cleared the pending inbox and showed staged transform v1.
- Canary Replay & Drain set `transform v1`, marked the drifted event `delivered`, and the topology label became `replay.completed`.
- Rollback cleared the active transform and the topology label became `transform.rolled_back`.
- At 390px width, `scrollWidth` and `clientWidth` were both 390.
- Log out returned the login form, and a reload stayed on that form.

### Follow-ups

- The live browser pass used alternate ports because 3000 and 8080 were already taken.
- Viewer-role button disabling was implemented and not exercised with a viewer login. The local control account was `operator`.
- GitHub Actions was not run. This branch is not pushed.

## M004.1 — Deployment readiness and release audit

- Date: 2026-12-19
- Branch: `feat/m004-1-release-readiness`
- Starting SHA: `d31a8c6b223f02c087812dc58f5506b039a89560` on `feat/m003-2-console-ui` (`main` was at the same commit)

### Scope

Render Blueprint, production session-cookie flags, Compose health ordering, image builds, live health checks, secret scan, and the release report.

### Decisions

- Non-dev `suturehook_session` cookies use `SameSite=None; Secure` so a Vercel console can call a Render gateway. Dev stays `SameSite=Lax` without `Secure`.
- Gateway, policy engine, and demo consumer listen on `PORT` when their own port variable is unset, which is what Render provides.
- Compose gateway waits for Postgres and the policy engine, and its healthcheck calls `/readyz`.
- `render.yaml` uses `sync: false` for secrets.

### Verification

`docker compose config` exited 0. `docker compose build` exited 0 and built the gateway, policy engine, and demo consumer images.

`docker run --rm zyrelyxglobal-policy-engine --self-check`:

```text
self-check ok
```

Default `docker compose up -d --wait` failed because host port 8080 was already taken:

```text
listen tcp 0.0.0.0:8080: bind: Only one usage of each socket address (protocol/network address/port) is normally permitted.
```

With the gateway published on host port 18082, `docker compose up -d --wait` exited 0. Health checks:

```text
gateway /healthz HTTP 200 {"status":"ok"}
gateway /readyz HTTP 200 {"status":"ready","db":"ok"}
policy-engine /healthz HTTP 200 {"status":"ok"}
demo-consumer /healthz HTTP 200 {"status":"ok"}
```

Live viewer check:

```text
GET /api/routes 200
POST /api/routes 403
anonymous GET /api/routes 401
```

`golang:1.27` `go vet ./... && go test -race ./... && go build ./...` exited 0:

```text
?   	suturehook/gateway/cmd/suturehook	[no test files]
ok  	suturehook/gateway/internal/api	1.091s
ok  	suturehook/gateway/internal/auth	1.047s
ok  	suturehook/gateway/internal/config	1.071s
ok  	suturehook/gateway/internal/e2e	1.056s
ok  	suturehook/gateway/internal/healer	1.100s
ok  	suturehook/gateway/internal/health	1.071s
ok  	suturehook/gateway/internal/http	1.039s
ok  	suturehook/gateway/internal/http/middleware	1.039s
?   	suturehook/gateway/internal/httpx	[no test files]
ok  	suturehook/gateway/internal/ingress	1.149s
ok  	suturehook/gateway/internal/replay	1.096s
ok  	suturehook/gateway/internal/security	3.052s
ok  	suturehook/gateway/internal/simulator	1.097s
ok  	suturehook/gateway/internal/store	1.062s
ok  	suturehook/gateway/internal/ws	1.045s
```

Secret scan of `git ls-files` found redaction fixtures only. No `.env` file is tracked or present in git history. `docker compose down -v` removed the test containers and volume.

GitHub Actions on `main` at `d31a8c6` succeeded in run `50511737405`.

### Follow-ups

- Hosted Vercel, Render, and Supabase deployment was not executed.
- `README.md` still describes the M001.1 shell.
- Verdict: Release Candidate.

## M004.2 — README overhaul, viewer-role check, and release polish

- Date: 2026-12-19
- Branch: `feat/m004-2-readme-polish`
- Starting SHA: `35de81576305909a768c0d4f3ac5b0e05c4e6dc6` on `feat/m004-1-release-readiness` (`main` was at the same commit)

### Scope

Replace the M001.1 README with the current system description, confirm env documentation, and check that a viewer session cannot press mutating console buttons.

### Decisions

- Documentation only. No application code changed.
- `.env.example` already listed every `render.yaml` key and `NEXT_PUBLIC_GATEWAY_URL`, so it was left unchanged.
- No live deployment URL was added.

### Verification

Env audit:

```text
render.yaml keys:
APP_ENV
DATABASE_URL
JWT_SECRET
PAYLOAD_ENC_KEY
ALLOWED_ORIGINS
POLICY_ENGINE_URL
CONTROL_API_USER
CONTROL_API_PASSWORD
CONTROL_API_PASS_HASH
CONTROL_API_ROLE
LLM_PROVIDER
OPENROUTER_API_KEY
GEMINI_API_KEY
LLM_MODEL
missing from .env.example:
none
apps/web env refs:
NEXT_PUBLIC_GATEWAY_URL
NEXT_PUBLIC_GATEWAY_URL documented
```

Browser check with `CONTROL_API_ROLE=viewer` on `http://localhost:13000`, after an operator seed created route `orders-viewer`, a quarantined drift event, and a pending approval. The header read `viewer · viewer`. Button state:

```text
Valid Order disabled
Drift: Rename + Type disabled
Drift: Missing Required disabled
Create route disabled
Rollback disabled
Heal Event disabled
Approve disabled
Reject disabled
Log out enabled
pending_approval enabled
```

`Canary Replay & Drain` was not rendered because the seeded transform was still `pending_approval`, not `staged`. The approval panel disables that button when `canMutate` is false.

No TypeScript files changed, so `apps/web` lint was not re-run.

### Follow-ups

- Hosted Vercel, Render, and Supabase deployment is still not executed.
- A staged-transform replay button was not visible during the viewer browser check.

## M004.4 — Local Compose verification, viewer replay gate, and rate-limit check

- Date: 2026-12-19
- Branch: `docs/m004-4-local-verification`
- Starting SHA: `683182ea527ea57cda0c251047f9f70393a8b25f` on `main`

### Scope

Compose stack health, operator staging through the console, viewer `Canary Replay & Drain` disabled state, and a rate-limit check during console load.

### Decisions

- Host port `8080` was occupied, so the gateway was published on `18082`. The unrelated process on `8080` was left running.
- The console ran on `13000` because `3000` was occupied. The verification override set `ALLOWED_ORIGINS=http://localhost:13000`.
- No application code was changed.

### Verification

`docker compose -f docker-compose.yml -f <temp override> up -d --wait --build` exited 0. All four services became healthy. Gateway host port: `18082`.

```text
gateway /healthz
{"status":"ok"}
HTTP 200
gateway /readyz
{"status":"ready","db":"ok"}
HTTP 200
unauth /api/routes
{"error":"unauthenticated"}
HTTP 401
```

Operator console on `http://localhost:13000`:

- Login succeeded. Header read `operator · operator`. Stream was live.
- Created route `orders-compose` with downstream `http://demo-consumer:8081/webhooks/orders`.
- `Drift: Rename + Type` returned ingress status `202` and `quarantined`.
- `Heal Event` produced `pending_approval` with blast radius 48.
- `Approve` rendered `Canary Replay & Drain` enabled for the operator.

The gateway was then recreated with `CONTROL_API_USER=viewer` and `CONTROL_API_ROLE=viewer`. Viewer login showed `viewer · viewer`. `Canary Replay & Drain` was rendered and `disabled`. A manual refresh kept the viewer session and the disabled replay button.

Rate-limit check:

- Viewer login and initial load recorded no `429` responses.
- Manual refresh showed no `429` or `rate_limited` text.
- During the earlier operator workflow, the browser fetch log recorded one `429` on `GET /healthz`. The header still read `Gateway healthy` afterward.

`docker compose down -v` removed the containers, network, and volume.

### Follow-ups

- The single `429` on `/healthz` during the operator workflow was observed and not patched in this verification pass.
- Hosted deployment is still unverified.

## M004.5 — Health probes exempt from the rate limiter

- Date: 2026-12-19
- Branch: `fix/m004-5-health-ratelimit`
- Starting SHA: `5cff283b838ee396a4f96a9ce71e08890bc16863` on `docs/m004-4-local-verification`

### Scope

Stop `/healthz` and `/readyz` from returning `429` when the per-IP bucket is exhausted. This closes the `/healthz` `429` observed in M004.4.

### Decisions

- `GET` and `HEAD` for `/healthz` and `/readyz` skip the token bucket and do not consume tokens.
- `/ingress/*`, `/api/*`, and `/ws/*` stay rate limited.

### Verification

`golang:1.27` `go vet ./... && go test -race ./... && go build ./...` exited 0:

```text
?   	suturehook/gateway/cmd/suturehook	[no test files]
ok  	suturehook/gateway/internal/api	1.216s
ok  	suturehook/gateway/internal/auth	1.215s
ok  	suturehook/gateway/internal/config	1.160s
ok  	suturehook/gateway/internal/e2e	1.273s
ok  	suturehook/gateway/internal/healer	1.277s
ok  	suturehook/gateway/internal/health	1.215s
ok  	suturehook/gateway/internal/http	1.042s
ok  	suturehook/gateway/internal/http/middleware	1.054s
?   	suturehook/gateway/internal/httpx	[no test files]
ok  	suturehook/gateway/internal/ingress	1.341s
ok  	suturehook/gateway/internal/replay	1.212s
ok  	suturehook/gateway/internal/security	3.164s
ok  	suturehook/gateway/internal/simulator	1.160s
ok  	suturehook/gateway/internal/store	1.170s
ok  	suturehook/gateway/internal/ws	1.137s
```

```text
=== RUN   TestRateLimitAllowsWithinBurstThenBlocks
--- PASS: TestRateLimitAllowsWithinBurstThenBlocks (0.00s)
=== RUN   TestHealthProbesBypassExhaustedRateLimit
--- PASS: TestHealthProbesBypassExhaustedRateLimit (0.00s)
PASS
ok  	suturehook/gateway/internal/http/middleware	4.390s
```

### Follow-ups

- The exemption was unit-tested. It was not rechecked against a live Compose console session.
- Hosted deployment is still unverified.

## M005.1 — Stale-event reaper, audit chain verifier, DLQ clusters, diff UI, and chaos test

- Date: 2026-12-20
- Branch: `feat/m005-1-production-hardening`
- Starting SHA: `e0ef93c` on `main`

### Scope

Production hardening console surfaces and reliability: stale-event reaper that moves old `received` events into the DLQ; audit chain hash verification endpoint; DLQ error-cluster strip with a `Heal Cluster` button; side-by-side redacted vs. transformed payload diff in the approval inbox; and a concurrent webhook chaos e2e test.

### Decisions

- Reaper worker runs on a configurable interval (default 30s) with a configurable stale threshold (default 120s), audits each reap as `event.reaped_dlq`, and is started in `cmd/suturehook/main.go`.
- Audit chain verification recomputes each row's hash in id order and reports the first broken entry; exposed as `GET /api/audit-logs/verify` and readable by `viewer` role.
- DLQ clusters group `dlq` events by `error_reason` via `ListDLQClusters`, ordered by count then latest timestamp; the cluster-strip `Heal Cluster` button heals the cluster's latest event and is disabled for viewers.
- Approval inbox diff shows `redacted_payload` beside `transformed_payload` from the verification report.
- Chaos test uses 24 concurrent workers across valid, drift, bad-signature, and oversized-body scenarios and asserts a 6/6 delivered/DLQ split.
- Live browser check and live Postgres chaos test are deferred: Docker daemon is down and no Postgres or gateway ports are running; targeted component checks stand in.

### Verification

| Check | Result |
| --- | --- |
| `go test ./...` | Pass, including `middleware/origin` and `replay rolled_back` tests |
| `npx tsc --noEmit` | Pass |
| `npx eslint .` | Pass |
| `npx next build` | Pass (Next.js 16.5.3 Turbopack) |
| `cargo check --locked` | Finished |
| Targeted component check (3 M005.1 UI surfaces) | Pass: `ApprovalInbox.tsx` diff, `AuditLogPanel.tsx` badge, `EventsPanel.tsx` cluster strip + Heal Cluster button, wired in `ConsoleApp.tsx` |
| Live browser check | Not run — Docker daemon down, no Postgres, no ports running |
| Live Postgres concurrent chaos test | Not run — no Postgres on localhost:5432 |

### Follow-ups

- Live browser check against a running stack (audit badge, DLQ clusters strip + Heal Cluster, side-by-side diff).
- Live Postgres concurrent chaos test (`TestConcurrentWebhookChaosSettlesCleanly`).
- Hosted Vercel, Render, and Supabase deployment is still unverified.

## M006.1 — Final app polish: live telemetry strip, guided demo stepper, copy helpers, cold-start UX

- Date: 2026-12-20
- Branch: `feat/m006-1-final-app-polish`
- Starting SHA: `2dffdf9` on `main`

### Scope

Final pre-deploy polish for a judge-ready demo experience: a live telemetry strip under the header, a collapsible guided demo stepper inside the simulator bar, copy-to-clipboard buttons for route slug / ingress URL / event_id / head_hash, and graceful cold-start retry messaging for transient gateway failures.

### Decisions

- All telemetry values are computed strictly from real loaded API state (`routes`, `events`, `pending` approvals, `verification`, WebSocket `stream` state). No fake metrics, no hardcoded counts.
- Demo stepper computes step completion from real state: route created → valid order delivered → drift quarantined → heal/approve → canary replay active transform.
- Copy buttons use the Clipboard API with `navigator.clipboard.writeText` and show brief "Copied" feedback. Wired into `RoutesPanel` (route slug + downstream URL), `EventsPanel` (event_id), and `AuditLogPanel` (entry_hash).
- Cold-start detection: network errors (status 0) and 5xx responses show "Gateway may be waking up—retrying..." with a retry button and auto-retry after 5 seconds.
- Zero new npm or Go/Rust dependencies. All design tokens (`#050507`, `#0d0f14`, `#1c212b`, emerald/amber/crimson/cyan) preserved. `390px` mobile responsiveness intact.

### Verification

| Check | Result |
| --- | --- |
| `npm run lint` | Pass (no warnings, no errors) |
| `npx tsc --noEmit` | Pass |
| `npm run build` | Pass (Next.js 16.5.3 Turbopack) |
| `go vet ./...` | Pass |
| `go test ./...` | Pass (all packages, including `middleware/origin` and `replay rolled_back`) |
| `go build ./...` | Pass |
| `cargo test` | Pass (9/9 tests) |
| Security / RBAC | Zero `dangerouslySetInnerHTML`; `viewer`-role mutations remain disabled via `canMutate()`; no new dependencies |

### Follow-ups

- Live browser check against a running stack (telemetry strip, demo stepper, copy buttons, cold-start retry).
- Live HTTPS smoke test against a deployed gateway.
- Hosted Vercel, Render, and Supabase deployment is still unverified.
