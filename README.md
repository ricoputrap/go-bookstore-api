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
make up

# Create a book
curl -X POST localhost:8080/api/v1/books \
  -H 'Content-Type: application/json' \
  -d '{"title":"The Go Programming Language","author":"Donovan & Kernighan","price_cents":3999,"stock":10}'

# Place an order (use the id from the response above)
curl -X POST localhost:8080/api/v1/orders \
  -H 'Content-Type: application/json' \
  -d '{"customer_email":"alice@example.com","items":[{"book_id":"<BOOK_ID>","quantity":2}]}'
```

## Running tests

| Command | Level | Needs Docker? | What it proves |
|---|---|---|---|
| `make test.unit` | Unit | No | Business rules and HTTP behavior, using in-memory fakes |
| `make test.integration` | Integration | Yes | SQL correctness and the atomic stock guarantee against real Postgres |
| `make test.e2e` | End-to-end | Yes | Full user journeys through the assembled app over real HTTP |
| `make test.all` | All | Yes | Everything |

Integration and e2e tests start a throwaway Postgres (`db-test`, port 5433, data in RAM via tmpfs) automatically.

## Project structure

```
cmd/api/                  main: config, migrations, graceful shutdown
internal/
  app/                    composition root — the only place modules are wired together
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

| Method & path | Purpose | Errors |
|---|---|---|
| `GET /healthz` | Liveness + DB check | 503 if DB down |
| `POST /api/v1/books` | Create a book | 400 validation |
| `GET /api/v1/books` | List books | — |
| `GET /api/v1/books/:id` | Get one book | 404 |
| `POST /api/v1/orders` | Place an order | 400 validation, 404 unknown book, 409 insufficient stock |
| `GET /api/v1/orders/:id` | Get one order | 404 |

All prices are integer cents (`price_cents`) — never floats for money.

## Where to start reading

1. `internal/catalog/service_test.go` — how behavior is specified before implementation (TDD).
2. `internal/catalog/service.go` — the service/repository split and the small consumer-defined `Repository` interface.
3. `internal/order/service.go` — cross-module orchestration: reserve stock → persist → compensate on failure.
4. `internal/order/catalog_gateway.go` — how one module depends on another without coupling to it.
5. `internal/app/app.go` — where everything is wired.
6. `internal/catalog/repository_pg_test.go` — why the stock update is a single atomic SQL statement (see the concurrency test).
