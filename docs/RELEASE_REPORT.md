# SutureHook engineering release report

EOS v1.0. Date: 2026-12-19.

## 1. Repository integrity

- Repository: `https://github.com/mahitss/Zyrelyx-Global.git`
- Release branch: `feat/m004-1-release-readiness`
- Starting SHA: `d31a8c6b223f02c087812dc58f5506b039a89560` on `feat/m003-2-console-ui` (`main` was at the same commit)
- Working tree at the start of this audit: clean
- GitHub Actions on `main` at `d31a8c6`: success. Run `50511737405`, 1m5s, 2026-12-19T16:33:59Z. The same workflow also succeeded on `feat/m003-2-console-ui`, `feat/m003-1-auth-ws-simulator`, and the earlier milestone branches.
- This M004.1 branch has not been pushed, so Actions has not run on the release commit yet.

## 2. Product completeness

SutureHook accepts signed webhooks, checks the route contract, quarantines failures, proposes a transform, verifies it in the Rust sandbox, and either auto-stages a low-risk fix or waits for approval. An approved transform can be canary-replayed, hot-patched onto later ingress, and rolled back. The console signs in, shows the live topology, and runs that loop against the real API.

Verified in earlier milestones and recorded in `docs/ledger.md`:

- HMAC ingress, AES-GCM payload storage, redaction, and DLQ quarantine
- Healing state machine with deterministic LLM fallback
- Approval, canary replay, hot-patch, and rollback, including a live Postgres end-to-end run
- JWT RBAC, WebSocket tickets, and the producer simulator
- Console login and the operator workflow in a browser

Not part of the product: multi-user account management, durable WebSocket tickets, and a hosted Vercel/Render/Supabase deployment.

## 3. Architecture review

- `services/gateway` is the public HTTP and WebSocket entry. It owns ingress, the control API, healing orchestration, and replay.
- `services/policy-engine` applies declarative rules and scores blast radius. It has no database and no model client.
- `services/demo-consumer` enforces one order contract.
- `apps/web` is the operator console. It stores no gateway JWT.
- Postgres holds routes, events, healing runs, approvals, transform versions, and the append-only audit chain.

`docker-compose.yml` builds the three services plus Postgres 16. The gateway waits for Postgres and the policy engine to become healthy. The gateway healthcheck calls `/readyz`.

Render is described by `render.yaml`. Vercel should use root directory `apps/web` and `NEXT_PUBLIC_GATEWAY_URL`.

## 4. Security assessment

Verified:

- Non-dev gateway startup fails closed without real secrets. `ALLOWED_ORIGINS=*` is rejected.
- Ingress requires HMAC-SHA256 and compares with `hmac.Equal`.
- Control-plane JWTs are HS256 only. `alg=none`, a bad signature, expiry, and an unknown role are rejected.
- Viewer tokens can `GET /api/routes` and cannot `POST /api/routes`. A live Compose check returned 200, 403, and 401 for anonymous access.
- Dev login sets `suturehook_session` as `HttpOnly; SameSite=Lax` without `Secure`.
- Unit tests show non-dev login and logout set `SameSite=None; Secure; HttpOnly`.
- WebSocket origin must match `ALLOWED_ORIGINS`. Tickets are single-use and expire after 30 seconds.
- Read APIs and WebSocket events do not return `original_payload_enc`.
- `.gitignore` excludes `.env` and `.env.*` except `.env.example`. No `.env` file appears in git history.
- `render.yaml` marks every secret `sync: false`.

Secret scan of tracked files found only redaction fixtures and the redactor's prefix list: `sk_live`, `sk_test`, `ghp_`, and `xoxb-` in `services/gateway/internal/security/redact.go` and `redact_test.go`. Those are not live credentials. The only tracked `DATABASE_URL=` is the local example in `.env.example`.

Unverified:

- A live HTTPS login from a Vercel origin to a Render gateway.
- Supabase RLS with a real `anon` key. Local schema checks were done in M001.1.
- Viewer button disabling in the browser. The API rejection was checked.

## 5. Testing evidence

Earlier milestone outputs are in `docs/ledger.md`. The latest recorded results before this audit:

- M003.1 `golang:1.27` `go vet ./... && go test -race ./... && go build ./...` exited 0, including auth, WebSocket, simulator, and rollback packages.
- M003.2 `npm run lint && npx tsc --noEmit && npm run build` exited 0.
- M002.2 live test `TestLiveHealApproveReplayHotPatchRollback` passed in 1.86s.

M004.1:

`docker compose config` exited 0 and rendered Postgres, gateway, policy-engine, and demo-consumer with healthchecks and `service_healthy` dependencies.

`docker compose build` exited 0:

```text
 Image zyrelyxglobal-gateway Built
 Image zyrelyxglobal-policy-engine Built
 Image zyrelyxglobal-demo-consumer Built
```

`docker run --rm zyrelyxglobal-policy-engine --self-check`:

```text
self-check ok
```

`docker compose up -d --wait` failed because host port 8080 is already used by another process:

```text
Error response from daemon: ports are not available: exposing port TCP 0.0.0.0:8080 -> 127.0.0.1:0: listen tcp 0.0.0.0:8080: bind: Only one usage of each socket address (protocol/network address/port) is normally permitted.
```

The same images were then started with the gateway published on host port 18082. `docker compose up -d --wait` exited 0. All four services reported healthy.

```text
gateway /healthz
{"status":"ok"}
HTTP 200
gateway /readyz
{"status":"ready","db":"ok"}
HTTP 200
policy-engine /healthz
{"status":"ok"}
HTTP 200
demo-consumer /healthz
{"status":"ok"}
HTTP 200
```

Live RBAC against that gateway:

```text
GET /api/routes 200 {"routes":[]}
POST /api/routes 403 {"error":"forbidden"}
GET /api/routes 401 {"error":"unauthenticated"}
```

Dev login `Set-Cookie` included `HttpOnly; SameSite=Lax` and did not include `Secure`.

`golang:1.27` `go vet ./... && go test -race ./... && go build ./...` exited 0 after the cookie and port changes:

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

`cargo test` in `services/policy-engine`: 9 passed.

`docker compose down -v` removed the containers, network, and `zyrelyxglobal_pgdata`.

## 6. UI/UX assessment

M003.2 verified the console in a browser at desktop size and at 390px width: login rejection, operator login, topology canvas, simulator, heal, approval, replay, rollback, and logout. This audit did not reopen that browser session. The console still has one control-plane account, and viewer controls were not clicked in a browser.

## 7. Infrastructure and deployment

- Compose images build from a clean checkout. Health endpoints answered on the running stack.
- Default host port 8080 could not be published on this machine because another process already owns it. The stack itself became healthy when the gateway was published on 18082.
- `render.yaml` defines the three free Docker web services. Each service falls back to Render's `PORT` when its own port variable is unset.
- Vercel needs `NEXT_PUBLIC_GATEWAY_URL` set to the Render gateway URL, and the gateway `ALLOWED_ORIGINS` must be the Vercel origin.
- Production cookies use `SameSite=None; Secure` so a Vercel page can send the session to a Render gateway. Dev keeps `SameSite=Lax`.
- Supabase must apply `db/migrations/001_initial_schema.sql` and `002_ingress_status_and_secret.sql`. The gateway `DATABASE_URL` must be the Supabase Postgres URL.
- Hosted deploy was not executed.

## 8. Documentation

- `README.md` still describes the M001.1 shell and is behind the current product.
- `docs/architecture.md` describes the implemented gateway, healing loop, auth, WebSocket, simulator, and console.
- `docs/ledger.md` records milestone evidence.
- `docs/SUBMISSION.md` is the judge-facing demo script.
- This file is the release report.

## 9. Known limitations

- There is one control-plane account. Its role is `CONTROL_API_ROLE`.
- WebSocket tickets live in process memory and disappear on restart.
- `LLM_PROVIDER=deterministic` is the default. OpenRouter or Gemini is used only when a key is set, and a failed model call falls back to deterministic rules.
- Rate limiting keys on the direct remote address and does not trust `X-Forwarded-For`.
- Render free services sleep when idle, so the first request after idle can be slow.
- The demo consumer keeps idempotency in memory.
- `README.md` has not been rewritten for the finished console.
- Host `go test -race` still requires CGO. Race results in this repository were produced in the `golang:1.27` container.

## 10. Final verdict

**Release Candidate.**

The local stack builds, the Compose services become healthy, and the healing loop has been demonstrated. The remaining release work is a hosted Vercel, Render, and Supabase deployment, plus a live cross-site cookie check on those HTTPS origins.
