# SutureHook submission guide

Zyrelyx Global AI Hackathon. Deadline: 31 Dec 2026, 8:45 PM IST.

## What it is

SutureHook is a webhook firewall that sits in front of a downstream API. It verifies the producer signature, stores a redacted event, and forwards the payload. When the downstream contract breaks, the event goes to a dead-letter queue. The healer diffs the redacted payload, proposes declarative rules, and asks the Rust sandbox to verify them. Low-risk fixes can stage automatically. Higher-risk fixes wait for an operator. After approval, a canary replay promotes the transform, later webhooks are hot-patched, and an operator can roll the route back.

## Architecture

```
Producer
  -> Go gateway  POST /ingress/{slug}
       -> Postgres event, redacted payload, encrypted original
       -> demo consumer or DLQ
       -> healer -> Rust POST /v1/evaluate
       -> approval, canary replay, hot-patch, rollback
Browser console
  -> POST /api/auth/login
  -> GET /ws/events
```

- Gateway: `services/gateway`
- Policy sandbox: `services/policy-engine`
- Demo consumer: `services/demo-consumer`
- Console: `apps/web`
- Schema: `db/migrations`

## Local demo

Host port 8080 must be free. If it is not, publish the gateway on another host port and point the console at that URL.

```bash
docker compose up --build
```

In another shell:

```bash
cd apps/web
# apps/web/.env.local
# NEXT_PUBLIC_GATEWAY_URL=http://localhost:8080
npm install
npm run dev
```

Open `http://localhost:3000`. Sign in with `operator` / `local-dev-only`. Those values are the local Compose defaults, not production secrets.

Create a route:

- slug: `orders`
- signing secret: at least 16 characters
- downstream: `http://demo-consumer:8081/webhooks/orders` from inside Compose, or `http://localhost:8081/webhooks/orders` when the gateway runs on the host
- risk tier: `high`
- schema: `order_id`, `customer_email`, `amount_cents`, `currency`

Then use the simulator: Valid Order, Drift: Rename + Type, Heal Event, Approve, Canary Replay & Drain, Rollback.

## 90-second walkthrough

1. 0:00 — Show the topology: upstream, gateway, policy sandbox, consumer, DLQ.
2. 0:10 — Sign in and create the high-risk `orders` route.
3. 0:20 — Send Valid Order. The event is `delivered` and the topology pulses green.
4. 0:30 — Send Drift: Rename + Type. Ingress returns 202, the event is `dlq`, and the payload shows a redacted email.
5. 0:45 — Heal Event. Open the run and show `contract_diff`, `synthesizing`, `verifying`, blast radius, and the proposed rules.
6. 1:00 — Approve, then Canary Replay & Drain. The route shows an active transform and the quarantined event becomes `delivered`.
7. 1:15 — Send the drift again to show the hot-patch, then Rollback.
8. 1:25 — Open the audit log and point at the hash chain.

## Hosted deploy

Vercel:

- Root directory: `apps/web`
- Environment: `NEXT_PUBLIC_GATEWAY_URL=https://<gateway-host>`

Render Blueprint: `render.yaml`. Set the `sync: false` values in the dashboard. `ALLOWED_ORIGINS` must be the Vercel origin, with no `*`. `POLICY_ENGINE_URL` must be the policy engine's `https` URL. `DATABASE_URL` must be the Supabase Postgres URL. Apply both SQL migrations before the first gateway boot.

Production login cookies use `SameSite=None; Secure` so the Vercel console can call the Render gateway. Local dev keeps `SameSite=Lax`.

## Known limitations

- One control-plane user, role chosen by `CONTROL_API_ROLE`.
- WebSocket tickets are in memory.
- Healing uses deterministic rules unless an LLM key is configured.
- Free Render services sleep when idle.
- A hosted deploy was not part of the local verification run.
