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
