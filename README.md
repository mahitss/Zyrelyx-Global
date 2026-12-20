# SutureHook

SutureHook is an in-path webhook firewall. It verifies the producer signature, stores a redacted event, and forwards the payload. When the downstream contract breaks, the event is quarantined. A healing run diffs the redacted payload, proposes declarative rules, and asks the Rust sandbox to verify them. A blast-radius gate decides whether the fix can stage or must wait in the approval inbox. An approved transform is canary-replayed, then applied to later ingress. An operator can roll the route back. Every control action is appended to a hash-chained audit log.

## Architecture

Deterministic code owns the request path. The model, when configured, may only propose rules. Those rules still have to pass the Rust sandbox.

```
Producer
  |  POST /ingress/{slug}   HMAC-SHA256
  v
Go gateway
  |  redact PII and secrets
  |  store encrypted original + redacted event
  |  forward, or quarantine to the DLQ
  |
  +--> Go demo consumer
  |
  +--> healing run
         1. contract diff          deterministic
         2. rule synthesis         deterministic, or LLM with deterministic fallback
         3. verification           Rust sandbox, blast-radius score
         4. approval inbox         operator or admin
         5. canary replay          promote only after a 2xx
         6. hot-patch              later ingress uses the active transform
         7. rollback               restore the previous version, or clear it

Browser console ---- JWT cookie ---- Go control API and /ws/events
Postgres / Supabase ---- routes, events, healing runs, approvals, audit chain
```

| Path | Role |
| --- | --- |
| `services/gateway` | Ingress proxy, control API, healer, replay, WebSocket hub |
| `services/policy-engine` | Rust rule evaluator and blast-radius score. No database and no model client |
| `services/demo-consumer` | Downstream order contract. `200` when valid, `422` otherwise |
| `apps/web` | Operator console: login, topology, simulator, approvals, audit log |
| `db/migrations` | Postgres schema, forced RLS, append-only audit hash chain |
| `render.yaml` | Render Blueprint for the three backend services |

## Quickstart

Docker Compose builds Postgres 16, the gateway, the policy engine, and the demo consumer. The Compose password `local-dev-only` is for this file only.

```bash
docker compose up --build
```

If host port `8080` is already taken, publish the gateway on another port and point the console at that URL. One way is a local override that is not committed:

```yaml
services:
  gateway:
    ports: !override
      - "18082:8080"
```

```bash
docker compose -f docker-compose.yml -f compose.override.yml up --build
```

The console does not read the root `.env`. Create `apps/web/.env.local`:

```bash
NEXT_PUBLIC_GATEWAY_URL=http://localhost:8080
```

```bash
cd apps/web
npm install
npm run dev
```

Open `http://localhost:3000` and sign in with the local Compose account `operator` / `local-dev-only`. Create a high-risk route whose downstream is the demo consumer, then use the simulator: Valid Order, Drift: Rename + Type, Heal Event, Approve, Canary Replay & Drain, Rollback.

To run processes without Compose, set `APP_ENV=dev` and the variables in `.env.example`. Any other `APP_ENV`, including an unset value, refuses to boot until the required secrets are real.

## API surface

| Method | Path | Auth |
| --- | --- | --- |
| `GET` | `/healthz` | none |
| `GET` | `/readyz` | none |
| `POST` | `/ingress/{slug}` | route HMAC |
| `POST` | `/api/auth/login` | none |
| `POST` | `/api/auth/logout` | none |
| `GET` | `/api/auth/me` | session |
| `POST` | `/api/ws/ticket` | session |
| `GET` | `/ws/events` | ticket or Bearer token |
| `GET` | `/api/routes` | viewer or higher |
| `POST` | `/api/routes` | operator or admin |
| `POST` | `/api/routes/{id}/rollback` | operator or admin |
| `GET` | `/api/events` | viewer or higher |
| `POST` | `/api/events/{id}/heal` | operator or admin |
| `GET` | `/api/healing-runs` | viewer or higher |
| `GET` | `/api/healing-runs/{id}` | viewer or higher |
| `GET` | `/api/approvals` | viewer or higher |
| `POST` | `/api/approvals/{id}/decision` | operator or admin |
| `POST` | `/api/routes/{id}/transforms/{tid}/replay` | operator or admin |
| `GET` | `/api/audit-logs` | viewer or higher |
| `POST` | `/api/simulator/send` | operator or admin |

## Security and limitations

- Non-dev startup fails closed when required secrets are missing, short, or placeholders. `ALLOWED_ORIGINS=*` is rejected.
- A write to `/api/*` that presents an `Origin` outside `ALLOWED_ORIGINS` is rejected with 403. This is what stops a cross-site form from using the `SameSite=None` session cookie.
- The policy engine serves each connection on its own thread, capped at 64 concurrent connections. One stalled client cannot block other callers.
- Ingress signatures use HMAC-SHA256 and `hmac.Equal`.
- Control-plane tokens are HS256. `alg=none`, a bad signature, expiry, and an unknown role are rejected.
- Read APIs return `redacted_payload`, not `original_payload_enc`.
- The audit log rejects `UPDATE`, `DELETE`, and `TRUNCATE`.
- There is one control-plane account. Its role is `CONTROL_API_ROLE`.
- WebSocket tickets live in process memory and disappear on restart.
- `LLM_PROVIDER=deterministic` is the default. A model is called only when a provider key is set, and a failed call falls back to deterministic rules.
- The rate limiter keys on the direct remote address and does not trust `X-Forwarded-For`.
- The demo consumer keeps idempotency in memory.
- Render free services sleep when idle.

Hosted URLs are not published yet. Do not treat any hostname in this repository as a live deployment.

## Deploy

Nothing in this repository is deployed yet. When you deploy:

1. Supabase: apply `db/migrations/001_initial_schema.sql` and `db/migrations/002_ingress_status_and_secret.sql`.
2. Render: apply `render.yaml`. Fill every `sync: false` value in the dashboard. `POLICY_ENGINE_URL` is the policy engine HTTPS URL. `ALLOWED_ORIGINS` is the Vercel origin, with no `*`.
3. Vercel: root directory `apps/web`, environment variable `NEXT_PUBLIC_GATEWAY_URL` set to the Render gateway HTTPS URL.

Production login cookies use `SameSite=None; Secure` so the Vercel console can call the Render gateway. Local dev keeps `SameSite=Lax`.

## Verification

```bash
cd services/gateway && go vet ./... && go test -race ./... && go build ./...
cd services/demo-consumer && go vet ./... && go test -race ./... && go build ./...
cd services/policy-engine && cargo test && cargo build
cd apps/web && npm run lint && npx tsc --noEmit && npm run build
```

GitHub Actions runs these checks from `.github/workflows/ci.yml`. The release evidence is in `docs/RELEASE_REPORT.md`. The judge demo script is in `docs/SUBMISSION.md`.
