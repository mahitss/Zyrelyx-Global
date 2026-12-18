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
