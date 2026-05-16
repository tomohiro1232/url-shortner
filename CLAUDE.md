# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Overview

A URL shortening service in Go (1.25) backed by PostgreSQL. This is **Phase 1** of the
plan in `PLAN.md` — shorten, redirect (302), optional expiration. No caching, queues, or
auth. The design narrative lives in `design_docs.md` (note: `README.md` and source
comments refer to it as `spec.md`).

## Commands

```bash
# Build / vet
go build ./...
go vet ./...

# Unit tests — no external dependencies
go test ./...

# Integration tests — spin up Postgres via testcontainers, needs Docker running
go test -tags integration ./...

# A single test
go test -run TestEncodeBase62 ./internal/shortcode/
```

Integration tests are gated by the `//go:build integration` tag (e.g.
`internal/storage/*_test.go`); each test gets its own throwaway Postgres container with
all migrations applied (`internal/storage/testhelper_test.go`).

### Running locally

Requires Postgres plus two **mandatory** env vars — `DATABASE_URL` and `CODE_SALT`
(`config.Load` returns an error if either is unset). See `README.md` for the full env
var table and the Docker/Colima setup. Migrations are plain SQL applied in filename
order:

```bash
psql "$DATABASE_URL" -f migrations/001_create_urls.sql
psql "$DATABASE_URL" -f migrations/002_create_code_ranges.sql
go run ./cmd/server
```

## Architecture

Request wiring is assembled in `cmd/server/main.go`: it loads config, opens the pgx
pool, constructs the concrete stores/generator, injects them into `http.Handlers`, and
runs an `http.Server` with graceful shutdown on SIGINT/SIGTERM.

The `http` layer depends on **interfaces** (`URLStore`, `CodeGenerator` in
`handlers.go`), not concrete types — `main.go` supplies the `storage`/`shortcode`
implementations. `Handlers.Now` is an injectable clock for deterministic tests.

### Caching (cache-aside)

`cache.URLCache` is an optional decorator that satisfies the same shape as the
handlers' `URLStore` interface, so `main.go` injects it transparently in place of
`storage.URLStore` when `REDIS_URL` is set (otherwise redirects read Postgres
directly). Key points:

- **Read-through, write-around.** `Get` reads `url:{shortCode}` from Redis and
  populates it on a miss; `Insert` only writes the backend (most new URLs are never
  clicked, so write-through would fill Redis with cold entries).
- **Negative caching.** A missing code is cached as a `__MISS__` sentinel with a short
  TTL so repeated lookups of a nonexistent code don't all hit Postgres. `Insert`
  proactively deletes the key so a freshly created alias isn't shadowed by a stale
  sentinel.
- **Graceful degradation.** Any Redis error is logged and the request falls through to
  the backend — Redis is never on the critical path for correctness.
- **Stampede mitigation.** Concurrent misses for the same code are collapsed via
  `singleflight`; TTLs carry jitter so co-created hot keys don't expire together.

### Short code generation pipeline

This is the core non-obvious mechanism. A new short code is produced by three stages
(`shortcode.Generator.Next`):

1. **Range-based counter** — `Generator` draws monotonically increasing IDs from a
   pre-claimed `[Start, End]` range held in memory. When the range is exhausted it
   calls `RangeAllocator.Claim`. This avoids a DB round-trip per request.
2. **Feistel permutation** (`Permute`) — a 4-round, salt-keyed, *bijective* 42-bit
   permutation. It scrambles the sequential counter so codes are not enumerable by
   third parties, while staying collision-free. `CODE_SALT` must stay **stable across
   restarts** or previously issued codes can no longer be reproduced/decoded.
3. **Base62 encoding** (`EncodeBase62`) — turns the permuted integer into the final
   short string.

The whole space is capped at **42 bits**: `Permute` operates on 42-bit halves and
`Next` rejects any ID above `2^42-1`. Keep these in sync if the space is ever resized.

### Range allocation (multi-instance safety)

`storage.RangeStore.Claim` allocates the next `code_ranges` row inside a transaction
guarded by a fixed-key `pg_advisory_xact_lock`. The advisory lock serializes claims
cluster-wide, so multiple server instances never hand out overlapping IDs. Each
instance records its `INSTANCE_ID` in `code_ranges.assigned_to`.

### Custom alias vs. generated code

`CreateURL` branches on `customAlias`: if present it is validated and used directly
(skipping the generator); otherwise the generator produces a code. Either way,
`URLStore.Insert` uses `INSERT ... ON CONFLICT (short_code) DO NOTHING` and treats
zero rows affected as `ErrAliasTaken` → HTTP 409.

### Conventions

- Storage returns sentinel errors (`storage.ErrNotFound`, `storage.ErrAliasTaken`);
  handlers branch on them with `errors.Is` to choose the HTTP status.
- All other errors are wrapped with a package prefix via `fmt.Errorf("...: %w", err)`.
- API errors use a uniform JSON envelope `{"error","message"}` via `writeError`.
- Expiration is enforced at read time in `Redirect` (expired links return 404), not by
  a background sweep.
