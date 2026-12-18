# SutureHook

Autonomous self-healing webhook and API contract firewall. This repository is the M001.1 foundation: service boundaries, a fail-closed security baseline, the Postgres schema, and a console shell.

AI healing is not implemented. The policy engine scores and validates rule structure. It does not transform payloads.

## Architecture

```
Browser (apps/web)
  |  GET {NEXT_PUBLIC_GATEWAY_URL}/healthz
  v
Go gateway (services/gateway)
  |  config, CORS, headers, rate limit, health
  |  does not call the policy engine yet
  v
PostgreSQL (db/migrations)
  routes, transform_versions, webhook_events,
  healing_runs, approvals, append-only audit_logs

Rust policy-engine (services/policy-engine)
  pure scoring and rule checks, health listener

Go demo-consumer (services/demo-consumer)
  strict order contract and in-memory idempotency
```

The gateway is the only public control-plane entry in this milestone. The policy engine stays free of database and model calls. A later agent may propose `transform_versions` rows; it does not sit on the request path that accepts or rejects a webhook.

## Services

| Path | Role |
| --- | --- |
| `services/gateway` | Go HTTP gateway. `/healthz`, `/readyz`, strict CORS, per-IP rate limit. |
| `services/policy-engine` | Rust library for blast-radius scoring (`0..=100`) and rule-path checks. `--self-check` or a health listener. |
| `services/demo-consumer` | Downstream `POST /webhooks/orders`. `200` when the contract holds, `422` with field errors otherwise. |
| `apps/web` | Next.js console. Live gateway health only. No metrics and no topology canvas yet. |
| `db/migrations` | Postgres 16 / Supabase schema, RLS, hash-chained audit log. |

## Local setup

Requirements: Go 1.27, Rust 1.99, Node.js 24, and Docker if you want Postgres and the composed stack.

```bash
cp .env.example .env
```

Next.js does not read the root `.env`. Put the public gateway URL in `apps/web/.env.local`:

```bash
NEXT_PUBLIC_GATEWAY_URL=http://localhost:8080
```

Run the processes separately:

```bash
cd services/gateway && go run ./cmd/suturehook
cd services/policy-engine && cargo run -- --self-check
cd services/policy-engine && POLICY_ENGINE_PORT=8090 cargo run
cd services/demo-consumer && go run ./cmd/demo-consumer
cd apps/web && npm install && npm run dev
```

On Windows PowerShell, set `APP_ENV=dev` before starting the gateway. Any other value, including an unset value, refuses to boot until `DATABASE_URL`, `JWT_SECRET`, `PAYLOAD_ENC_KEY`, and `ALLOWED_ORIGINS` are real.

`services/policy-engine/.cargo/config.toml` applies only to the Windows gnu target and points the linker at Rustup's self-contained CRT. Linux CI does not use that target.

Docker Compose builds Postgres 16, the gateway, the policy engine, and the demo consumer. The database password `local-dev-only` is for this compose file only. Migrations in `db/migrations` run on the first database initialization.

```bash
docker compose up --build
```

## Security baseline

- Non-dev gateway startup fails if required secrets are missing, short, or still placeholders.
- CORS reflects only parsed allowlist origins. `*` is rejected in configuration and ignored by middleware. Credentials are not sent with a wildcard.
- Gateway responses set `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`, `Referrer-Policy: no-referrer`, and `Cache-Control: no-store`.
- Panics become `{"error":"internal_error"}`. Secret values are omitted from `Config.String`.
- The rate limiter keys on `RemoteAddr` and does not trust `X-Forwarded-For`.
- The web app sets CSP, `nosniff`, `X-Frame-Options: DENY`, `Referrer-Policy: strict-origin-when-cross-origin`, and `Permissions-Policy`.
- Every application table has RLS enabled and forced, with no policies for `anon` or `authenticated`. `service_role` is created with `BYPASSRLS` when this migration has to create it.
- `audit_logs` rejects `UPDATE`, `DELETE`, and `TRUNCATE`. Inserts fill `prev_hash` and `entry_hash`.

`/readyz` on the gateway means configuration was accepted. It does not probe Postgres.

## Verification

```bash
cd services/gateway && go vet ./... && go test -race ./... && go build ./...
cd services/demo-consumer && go vet ./... && go test -race ./... && go build ./...
cd services/policy-engine && cargo test && cargo build
cd apps/web && npm run lint && npx tsc --noEmit && npm run build
```

GitHub Actions runs the same checks in `.github/workflows/ci.yml`. That workflow is configured here and has not been executed on GitHub until the branch is pushed.
