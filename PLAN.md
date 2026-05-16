# URL Shortener — Implementation Plan

This document captures the phased implementation plan derived from [spec.md](spec.md).
**Active scope: Phase 1 only.** Later phases are documented for future reference.

---

## Phase overview

| Phase | Scope | Status |
|-------|-------|--------|
| 1 | Core MVP: shorten + redirect, persistent, single Go binary, PostgreSQL | **Active** |
| 2 | Auth, rate limiting, dedup, TTL, message queue | Deferred |
| 3 | Redis cache, stampede mitigation, metrics | Deferred |
| 4 | Multi-region, CDN, DynamoDB migration | Deferred |

---

## Phase 1: Core MVP

### Goal

A working URL shortener exposing two HTTP endpoints, backed by PostgreSQL, runnable as
a single Go binary. Supports system-generated codes, custom aliases, and optional expiration.
No cache, no queue, no auth — those belong to later phases.

### Non-goals (explicitly out of scope for Phase 1)

- API key authentication
- Rate limiting
- Redis / caching layer
- Message queue / async writes
- Click analytics
- CDN integration
- Multi-instance code range coordination (single instance only)
- Deduplication via `long_url` index (deferred — adds complexity without affecting correctness)

### Functional scope

From [spec.md §5–12](spec.md):

- `POST /api/v1/urls` — shorten a URL, optionally with `customAlias` or `expiresAt`
- `GET /:shortCode` — 302 redirect to the long URL, 404 if missing/expired

### Tech choices

| Concern | Choice | Rationale |
|---------|--------|-----------|
| Language | Go 1.22+ | Per project directory (`GolandProjects`) |
| HTTP router | `net/http` + `github.com/go-chi/chi/v5` | Stdlib-aligned, no heavy framework, path params |
| DB driver | `github.com/jackc/pgx/v5` | Idiomatic Postgres, no ORM |
| DB | PostgreSQL 16 | Phase 1 — DynamoDB swap deferred to Phase 4 |
| Migrations | `github.com/jackc/tern` or hand-written SQL files | Single dependency, simple |
| Config | Env vars via `os.Getenv` (no library) | Phase 1 has ~5 vars |
| Tests | stdlib `testing` + `github.com/testcontainers/testcontainers-go` | Real Postgres in integration tests |
| Logging | `log/slog` (stdlib) | Structured logs, no external dep |

### Repository layout

```
url-shortner/
├── PLAN.md                       # this document
├── spec.md                       # design spec
├── go.mod
├── go.sum
├── README.md                     # how to run/test (created last)
├── cmd/
│   └── server/
│       └── main.go               # wires config, db, router, http server
├── internal/
│   ├── config/
│   │   └── config.go             # env var loading
│   ├── shortcode/
│   │   ├── base62.go             # Base62 encode/decode
│   │   ├── base62_test.go
│   │   ├── generator.go          # range-based counter
│   │   └── generator_test.go
│   ├── storage/
│   │   ├── postgres.go           # pgx pool setup
│   │   ├── urls.go               # URL CRUD (Insert, Get)
│   │   ├── ranges.go             # code range allocation
│   │   └── urls_test.go          # integration tests (testcontainers)
│   ├── url/
│   │   ├── validator.go          # scheme allowlist, length cap
│   │   └── validator_test.go
│   └── http/
│       ├── handlers.go           # POST /api/v1/urls, GET /{code}
│       ├── handlers_test.go
│       ├── errors.go             # JSON error envelope
│       └── router.go             # chi routes
└── migrations/
    ├── 001_create_urls.sql
    └── 002_create_code_ranges.sql
```

### Database schema

`migrations/001_create_urls.sql`:

```sql
CREATE TABLE urls (
    short_code  VARCHAR(32) PRIMARY KEY,
    long_url    TEXT        NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expires_at  TIMESTAMPTZ NULL
);
```

Notes:
- `short_code` is `VARCHAR(32)` to accommodate both 7-char generated codes and longer custom aliases.
- `user_id` from spec §41 is omitted in Phase 1 (no auth).
- No index on `long_url` — deduplication is a Phase 2 concern.
- No `updated_at` — Phase 1 has no update path.

`migrations/002_create_code_ranges.sql`:

```sql
CREATE TABLE code_ranges (
    id          SERIAL PRIMARY KEY,
    range_start BIGINT      NOT NULL,
    range_end   BIGINT      NOT NULL,
    assigned_to TEXT        NOT NULL,
    assigned_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
```

On startup, the server claims a new range by inserting a row with `range_start = max(range_end) + 1`
and `range_end = range_start + RANGE_SIZE - 1` (default `RANGE_SIZE = 1_000_000`). This single-instance
design avoids ZooKeeper (spec §219); a transaction with `SELECT ... FOR UPDATE` on `code_ranges`
provides the necessary mutual exclusion if the binary is ever run multi-instance.

### Short code generation

Range-based counter per [spec.md §219](spec.md):

1. On startup, claim a `[range_start, range_end]` from `code_ranges`.
2. Maintain an in-memory `nextID atomic.Int64`, initialized to `range_start`.
3. On each shorten request: `id := nextID.Add(1) - 1`. If `id > range_end`, claim a new range
   under a `sync.Mutex` and retry.
4. Encode `id` to Base62 → short code.

Predictability mitigation (spec §236): apply a fixed bit-permutation (XOR with a configured salt
plus a Feistel round) to the counter before encoding. Reversible, so we can decode for debugging,
but the visible sequence is non-monotonic. Salt lives in env var `CODE_SALT`.

Base62 alphabet: `0-9A-Za-z` (per spec §213).

### Endpoints

#### `POST /api/v1/urls`

Request:
```json
{
  "longUrl": "https://example.com/some/path",
  "customAlias": "my-brand",          // optional
  "expiresAt": "2026-12-31T00:00:00Z" // optional, ISO 8601
}
```

Validation:
- `longUrl` required, must parse via `net/url`, scheme must be `http` or `https`
  (reject `javascript:`, `data:`, `ftp:` per [spec.md §83](spec.md))
- `longUrl` length ≤ 2048 bytes
- `customAlias`: if present, `^[a-zA-Z0-9_-]{3,32}$`
- `expiresAt`: if present, must be in the future

Behavior:
- **No custom alias**: generate code from range counter, `INSERT` into `urls`. Return 201.
- **Custom alias**: `INSERT ... ON CONFLICT (short_code) DO NOTHING RETURNING short_code`.
  If no row returned → 409 Conflict.

Response (201):
```json
{
  "shortCode": "aB3xK9p",
  "shortUrl": "http://localhost:8080/aB3xK9p",
  "longUrl": "https://example.com/some/path",
  "createdAt": "2026-05-11T12:00:00Z",
  "expiresAt": null
}
```

`shortUrl` base is configured via env var `PUBLIC_BASE_URL`.

#### `GET /{shortCode}`

Behavior:
1. Look up `short_code` in `urls`.
2. If not found → 404 with `{"error": "not_found"}`.
3. If `expires_at IS NOT NULL AND expires_at < NOW()` → 404 with
   `{"error": "expired"}` (spec §90 — distinguish expired from missing).
4. Otherwise → 302 with `Location: <long_url>` and `Cache-Control: private, max-age=300`.

Return 302 (not 301) per [spec.md §94–101](spec.md): we keep the option to enforce expiration
and add analytics later.

### Error responses

Uniform JSON envelope:
```json
{ "error": "<code>", "message": "<human-readable>" }
```

| Status | Code | When |
|--------|------|------|
| 400 | `invalid_request` | Malformed JSON, missing `longUrl`, bad scheme, bad alias format |
| 404 | `not_found` | Short code does not exist |
| 404 | `expired` | Short code exists but past `expires_at` |
| 409 | `alias_taken` | Custom alias already exists |
| 500 | `internal_error` | Anything else |

### Configuration (env vars)

| Var | Default | Purpose |
|-----|---------|---------|
| `LISTEN_ADDR` | `:8080` | HTTP listen address |
| `DATABASE_URL` | (required) | Postgres connection string |
| `PUBLIC_BASE_URL` | `http://localhost:8080` | Used to construct `shortUrl` in responses |
| `RANGE_SIZE` | `1000000` | Size of each code range claim |
| `CODE_SALT` | (required) | Salt for Feistel permutation of counter |
| `INSTANCE_ID` | hostname | Recorded in `code_ranges.assigned_to` |

### Testing strategy

- **Unit**: `base62`, `validator`, Feistel permutation — pure functions, table-driven tests.
- **Integration**: `storage/urls_test.go` and `http/handlers_test.go` spin up Postgres via
  testcontainers-go. Tests run migrations on startup, exercise the full handler → DB path.
- **No mocks for the DB.** The DB is the contract; mocking it gives false confidence
  (spec confirms this design choice via the "real systems" principle).
- Target: every handler has at least one happy-path and one error-path integration test.

### Implementation order

1. `go mod init`, add deps (`chi`, `pgx`)
2. `migrations/` + a tiny `cmd/migrate` (or use `tern`)
3. `internal/shortcode/base62.go` + test (smallest, no deps)
4. `internal/shortcode/generator.go` + test (needs DB)
5. `internal/storage/postgres.go` + `ranges.go` + `urls.go` + integration tests
6. `internal/url/validator.go` + test
7. `internal/http/handlers.go` + `router.go` + integration tests
8. `cmd/server/main.go` — wire everything
9. `README.md` — how to run locally (Postgres in Docker, env vars, `curl` examples)

Each step is a self-contained commit. Code compiles and tests pass at every step.

### Definition of done for Phase 1

- [ ] `go test ./...` passes (unit + integration)
- [ ] `go vet ./...` clean
- [ ] Server starts against a fresh Postgres, runs migrations
- [ ] `curl -X POST localhost:8080/api/v1/urls -d '{"longUrl":"https://example.com"}'` returns a short URL
- [ ] `curl -i localhost:8080/<shortCode>` returns 302 with correct `Location`
- [ ] Custom alias conflict returns 409
- [ ] Expired link returns 404 with `"error":"expired"`
- [ ] Invalid scheme (`javascript:`) returns 400
- [ ] README documents setup, env vars, and example requests

---

## Phase 2+: Deferred (summary only)

Captured here so the Phase 1 design does not paint us into a corner.

**Phase 2 — Production-grade write path**
- API key auth middleware + per-key sliding-window rate limit
- `long_url` GSI/index → deduplication on shorten
- Background sweeper for expired rows (or rely on `expires_at` check at read time)
- Introduce message queue (NATS or Redis Streams) between Shortening Service and DB writer

**Phase 3 — Read path optimization**
- Redis cache with cache-aside (spec §241)
- `singleflight` to prevent stampede on cache miss
- Prometheus metrics: cache hit rate, redirect p50/p99, queue depth
- Structured request logging

**Phase 4 — Scale-out**
- Containerization, deploy behind a load balancer
- Storage swap: Postgres → DynamoDB (spec §110), or stay on Postgres with read replicas
- CDN (CloudFront / Cloudflare) in front of redirect path
- Multi-region with DynamoDB Global Tables (spec §358)
