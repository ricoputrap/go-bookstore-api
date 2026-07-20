# Bookstore API

A small but production-shaped REST API for a bookstore, built to study:

- **Go + Gin** for HTTP
- **PostgreSQL** (pgx) for storage
- **Docker / Docker Compose** for running everything
- **Modular Monolith** architecture
- **TDD** with a clear test pyramid (unit → integration → e2e)

Read [PRD.md](PRD.md) for *what* the product does and [SRS.md](SRS.md) for *how* the system is designed.

## Quick start

```bash
# Run the full stack (API on :8080, Postgres on :5432)
# Compose sets a dev-only JWT_SECRET for you; outside Compose, export your own (≥32 chars).
make up

# Writes require an account: register, then log in to get a token pair
curl -X POST localhost:8080/api/v1/auth/register \
  -H 'Content-Type: application/json' \
  -d '{"username":"alice","password":"correct horse"}'

curl -X POST localhost:8080/api/v1/auth/login \
  -H 'Content-Type: application/json' \
  -d '{"username":"alice","password":"correct horse"}'
# → {"access_token":"...","refresh_token":"...","access_expires_at":"...","token_type":"Bearer"}

# Create a book (use the access_token from the login response)
curl -X POST localhost:8080/api/v1/books \
  -H 'Content-Type: application/json' \
  -H 'Authorization: Bearer <ACCESS_TOKEN>' \
  -d '{"title":"The Go Programming Language","author":"Donovan & Kernighan","price_cents":3999,"stock":10}'

# Place an order (use the id from the response above)
curl -X POST localhost:8080/api/v1/orders \
  -H 'Content-Type: application/json' \
  -H 'Authorization: Bearer <ACCESS_TOKEN>' \
  -d '{"customer_email":"alice@example.com","items":[{"book_id":"<BOOK_ID>","quantity":2}]}'
```

## Running tests

| Command | Level | Needs Docker? | What it proves |
|---|---|---|---|
| `make test.unit` | Unit | No | Business rules and HTTP behavior, using in-memory fakes |
| `make test.integration` | Integration | Yes | SQL correctness and the atomic stock guarantee against real Postgres |
| `make test.e2e` | End-to-end | Yes | Full user journeys through the assembled app over real HTTP |
| `make test.all` | All | Yes | Everything |

Integration and e2e tests start a throwaway Postgres (`db-test`, port 5433, data in RAM via tmpfs) automatically. If 5433 is taken on your machine, override it: `TEST_DB_PORT=5434 make test.all`.

## Project structure

```
cmd/api/                  main: config, migrations, graceful shutdown
internal/
  app/                    composition root — the only place modules are wired together
  auth/                   MODULE: users + JWT/refresh-token auth (domain, service,
                          tokens.go — token model, middleware.go — RequireAuth guard)
  catalog/                MODULE: books (domain, service, handler, pg repository)
  order/                  MODULE: orders (domain, service, handler, pg repository,
                          catalog_gateway.go — the single inter-module edge)
  platform/
    config/               env-based configuration
    database/             pgx pool + embedded migrations
    database/dbtest/      test helper for DB-backed tests
tests/e2e/                full-stack HTTP tests (build tag: e2e)
```

## API overview

| Method & path | Auth | Purpose | Errors |
|---|---|---|---|
| `GET /healthz` | — | Liveness + DB check | 503 if DB down |
| `POST /api/v1/auth/register` | — | Create an account (username ≥3 chars, password ≥8) | 400 validation, 409 username taken |
| `POST /api/v1/auth/login` | — | Get `{access_token, refresh_token, access_expires_at, token_type}` | 401 bad credentials |
| `POST /api/v1/auth/refresh` | — | Trade a refresh token for a new pair (old one is revoked) | 401 invalid/expired/revoked token |
| `POST /api/v1/auth/logout` | — | Revoke a refresh token (idempotent) | always 204 |
| `POST /api/v1/books` | Bearer | Create a book | 400 validation, 401 no/bad token |
| `GET /api/v1/books` | — | List books | — |
| `GET /api/v1/books/:id` | — | Get one book | 404 |
| `POST /api/v1/orders` | Bearer | Place an order | 400 validation, 401 no/bad token, 404 unknown book, 409 insufficient stock |
| `GET /api/v1/orders/:id` | — | Get one order | 404 |

Routes marked **Bearer** need `Authorization: Bearer <access_token>`; all reads stay public.
All prices are integer cents (`price_cents`) — never floats for money.

## Where to start reading

1. `internal/catalog/service_test.go` — how behavior is specified before implementation (TDD).
2. `internal/catalog/service.go` — the service/repository split and the small consumer-defined `Repository` interface.
3. `internal/order/service.go` — cross-module orchestration: reserve stock → persist → compensate on failure.
4. `internal/order/catalog_gateway.go` — how one module depends on another without coupling to it.
5. `internal/app/app.go` — where everything is wired.
6. `internal/catalog/repository_pg_test.go` — why the stock update is a single atomic SQL statement (see the concurrency test).
7. `internal/auth/service_test.go` — security rules specified TDD-style: bcrypt, no user enumeration, token expiry via a controllable clock (`auth.WithClock`).
8. `internal/auth/tokens.go` — the token model: stateless JWT access tokens, hashed + rotated refresh tokens.
9. `internal/auth/middleware.go` — `RequireAuth`: how protection is injected into other modules without coupling them to auth.
