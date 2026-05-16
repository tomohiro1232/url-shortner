# url-shortner

A URL shortening service built in Go, backed by PostgreSQL.

This is **Phase 1** of the implementation described in [PLAN.md](PLAN.md), based on
the design in [spec.md](spec.md). It supports shortening URLs (system-generated or
custom alias), redirecting via 302, and optional expiration. No caching, queue, or
auth — those belong to later phases.

## Endpoints

| Method | Path | Description |
|--------|------|-------------|
| `POST` | `/api/v1/urls` | Shorten a URL |
| `GET` | `/{shortCode}` | Redirect (302) to the long URL |
| `GET` | `/healthz` | Liveness check |

### Create

```bash
curl -X POST http://localhost:8080/api/v1/urls \
  -H 'Content-Type: application/json' \
  -d '{"longUrl":"https://example.com/some/long/path"}'
```

With a custom alias and expiration:

```bash
curl -X POST http://localhost:8080/api/v1/urls \
  -H 'Content-Type: application/json' \
  -d '{
    "longUrl":"https://example.com",
    "customAlias":"my-brand",
    "expiresAt":"2026-12-31T00:00:00Z"
  }'
```

### Redirect

```bash
curl -i http://localhost:8080/abc123
# HTTP/1.1 302 Found
# Location: https://example.com/some/long/path
```

## Configuration

All configuration is via environment variables.

| Variable | Default | Required | Purpose |
|----------|---------|----------|---------|
| `DATABASE_URL` | — | yes | Postgres DSN (e.g. `postgres://user:pass@localhost:5432/urls?sslmode=disable`) |
| `CODE_SALT` | — | yes | Salt for the Feistel permutation of the counter. Pick any non-empty string and keep it stable across restarts. |
| `LISTEN_ADDR` | `:8080` | no | HTTP listen address |
| `PUBLIC_BASE_URL` | `http://localhost:8080` | no | Base used to construct `shortUrl` in responses |
| `RANGE_SIZE` | `1000000` | no | Size of each ID range claimed from `code_ranges` |
| `INSTANCE_ID` | hostname | no | Recorded in `code_ranges.assigned_to` |
| `REDIS_URL` | — | no | Redis DSN (e.g. `redis://localhost:6379/0`). When set, enables a cache-aside layer on the redirect path; when unset, redirects read Postgres directly. |

## Local development

### 1. Start Postgres

If you use [Colima](https://github.com/abiosoft/colima) instead of Docker Desktop,
start it first with a minimal footprint (sufficient for a single Postgres container):

```bash
colima start --cpu 1 --memory 1 --disk 10
```

Then run Postgres:

```bash
docker run --rm -d --name urls-pg \
  -e POSTGRES_USER=urls \
  -e POSTGRES_PASSWORD=urls \
  -e POSTGRES_DB=urls \
  -p 5432:5432 \
  postgres:16-alpine
```

### 2. Run migrations

```bash
export DATABASE_URL='postgres://urls:urls@localhost:5432/urls?sslmode=disable'
psql "$DATABASE_URL" -f migrations/001_create_urls.sql
psql "$DATABASE_URL" -f migrations/002_create_code_ranges.sql
```

### 3. (Optional) Start Redis

The redirect path uses a cache-aside layer when `REDIS_URL` is set. Skip this
step to run without caching.

```bash
docker run --rm -d --name urls-redis -p 6379:6379 redis:7-alpine
export REDIS_URL='redis://localhost:6379/0'
```

### 4. Run the server

```bash
export CODE_SALT='dev-salt'
go run ./cmd/server
```

### Querying Postgres

Run `psql` inside the running container (no host install required):

```bash
# Interactive shell
docker exec -it urls-pg psql -U urls -d urls

# One-off query
docker exec urls-pg psql -U urls -d urls -c "SELECT count(*) FROM urls;"

# Pipe a SQL file
docker exec -i urls-pg psql -U urls -d urls < query.sql
```

Or use a host-side `psql` (`brew install libpq && brew link --force libpq`):

```bash
psql "$DATABASE_URL"
```

Useful queries:

```sql
SELECT short_code, long_url, expires_at, created_at
FROM urls ORDER BY created_at DESC LIMIT 20;

SELECT * FROM code_ranges ORDER BY range_start;
```

## Tests

Unit tests (no external dependencies):

```bash
go test ./...
```

Integration tests (spin up Postgres via testcontainers — needs Docker):

```bash
go test -tags integration ./...
```

## Repository layout

```
cmd/server/       HTTP server entrypoint
internal/
  config/         Env var loading
  shortcode/      Base62, Feistel permutation, range-based generator
  storage/        Postgres pool, urls table, code_ranges allocator
  cache/          Redis cache-aside layer over storage
  url/            Long URL and custom alias validation
  http/           Handlers, router, error envelope
migrations/       SQL schema (apply in order)
PLAN.md           Phased implementation plan
spec.md           Original design spec
```

## Ref
codemia:https://codemia.io/system-design/designing-a-simple-url-shortening-service-a-tinyURL-approach