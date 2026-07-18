# SRS — Bookstore API System Design

## 1. Architecture: Modular Monolith

One deployable binary, internally split into **modules** that behave like future microservices: each owns its domain, its tables, and its public API (Go service methods). Modules never touch each other's internals.

```mermaid
flowchart TB
    client([HTTP client])
    subgraph binary [Single Go binary]
        gin[Gin router\ninternal/app]
        subgraph cat [catalog module]
            ch[handler] --> cs[service] --> cr[pg repository]
        end
        subgraph ord [order module]
            oh[handler] --> os[service] --> orr[pg repository]
            os --> gw[catalog gateway]
        end
        gw -- "Go call (public API)" --> cs
    end
    subgraph pg [PostgreSQL]
        books[(books)]
        orders[(orders, order_items)]
    end
    client --> gin --> ch & oh
    cr --> books
    orr --> orders
```

### Module rules (the whole architecture in four lines)

1. A module exposes **only** its service methods and sentinel errors; everything else is internal.
2. A module owns its tables. No other module queries them — no cross-module SQL joins, no cross-module foreign keys.
3. Inter-module dependencies go through a **consumer-defined interface** (`order.CatalogGateway`) implemented by a small adapter (`order/catalog_gateway.go`). The consuming module defines what it needs; the adapter translates types and errors.
4. Wiring happens in exactly one place: the composition root (`internal/app`).

These rules are what make a module extractable into a separate service later: the gateway becomes an HTTP/gRPC client, and nothing else changes.

## 2. Layers within a module

```
handler.go        HTTP ↔ service translation. DTOs with json tags, status-code
                  mapping. Zero business logic.
service.go        Business rules. Depends on interfaces, not drivers.
domain.go         Entities + sentinel errors (the module's contract).
repository_pg.go  SQL. Maps pgx errors to sentinel errors. Nothing above
                  this file knows the database exists.
```

Dependencies point inward: handler → service → repository interface. The service defines the `Repository` interface it needs (dependency inversion), which is why it can be unit-tested with an in-memory fake.

## 3. Data model

```
books                          orders                    order_items
─────                          ──────                    ───────────
id          UUID PK            id             UUID PK    order_id  UUID FK→orders
title       TEXT               customer_email TEXT       book_id   UUID  (NO FK!)
author      TEXT               total_cents    BIGINT     title     TEXT  (snapshot)
price_cents BIGINT ≥0          status         TEXT       quantity  INT >0
stock       INT    ≥0          created_at     TZ         unit_price_cents BIGINT (snapshot)
created_at/updated_at TZ
```

`order_items.book_id` deliberately has **no foreign key** to `books` (rule 2). Order items snapshot title and price at purchase time: orders are immutable history.

## 4. Key flows

### Placing an order (cross-module saga)

```
1. validate input                      → 400 on failure
2. catalog.GetBook per item (snapshot) → 404 if unknown book
3. catalog.ReserveStock per item       → 409 + release earlier reservations on failure
4. orderRepo.Create (single DB tx)     → 500 + release ALL reservations on failure
```

Because each module owns its data, steps 3 and 4 cannot share one database transaction. Instead the service compensates: on any failure it releases what it reserved (`releaseAll`). This is a miniature **saga pattern** — the same technique used between real microservices. *Within* the order module, order + items are inserted in one real transaction (`repository_pg.go`), because there a transaction is available.

### Concurrency-safe stock

Stock changes are one atomic SQL statement:

```sql
UPDATE books SET stock = stock + $2 WHERE id = $1 AND stock + $2 >= 0
```

Postgres row locking serializes competing updates; the `WHERE` guard makes overselling impossible without explicit application-level locking. Proven by `TestPGRepo_AdjustStock_Concurrent_NeverOversells`.

## 5. Error contract

Each module exports sentinel errors; handlers map them with `errors.Is`:

| Sentinel | HTTP |
|---|---|
| `ErrValidation` | 400 |
| `ErrNotFound`, `ErrBookNotFound` | 404 |
| `ErrInsufficientStock` | 409 |
| anything else | 500 (details never leaked to the client) |

The gateway translates `catalog.ErrNotFound` → `order.ErrBookNotFound`, so the order module (and its callers) never import catalog errors.

## 6. Testing strategy

The pyramid, and why each level exists:

| Level | Files | Doubles | What only this level can prove |
|---|---|---|---|
| Unit (services) | `*/service_test.go` | in-memory fake repo/gateway | Business rules: validation, totals, snapshots, compensation |
| Unit (handlers) | `*/handler_test.go` | real service + fake repo, `httptest` | Status codes, JSON shapes, error mapping |
| Integration | `*/repository_pg_test.go` (tag `integration`) | none — real Postgres | SQL correctness, error translation, atomic stock under concurrency |
| E2E | `tests/e2e/` (tag `e2e`) | none — real router + real Postgres | Complete user journeys through production wiring (`app.NewRouter`) |

Conventions used throughout:

- **Hand-written fakes, not mock libraries.** Fakes implement the same behavioral contract as the real thing; tests assert on outcomes, never on "method X was called".
- **Tests only use public interfaces.** Internals can be refactored freely without touching tests.
- **Build tags** keep `go test ./internal/...` fast and dependency-free; DB-backed tests opt in via `-tags integration|e2e` (see Makefile).
- Test DB is throwaway: tmpfs container on port 5433, migrated + truncated per test.

## 7. Operational design

- **Config**: environment variables only (`DATABASE_URL`, `HTTP_ADDR`, `GIN_MODE`) — twelve-factor, identical across laptop/Compose/prod.
- **Migrations**: embedded in the binary (`go:embed`), applied at startup. Simple for dev/CI; larger systems move this to a deploy step.
- **Shutdown**: SIGINT/SIGTERM → stop accepting, drain in-flight requests ≤10s.
- **Docker**: multi-stage build (Go builder → Alpine runtime, non-root user, static binary). Compose runs `api` + `db` with a healthcheck gate.

## 8. Suggested exercises

1. Add `PUT /books/:id` and `DELETE /books/:id` — TDD them: service test first, then handler test.
2. Add pagination to `GET /books` (`?limit=&offset=`).
3. Add an `ORDER BY created_at` + `GET /orders?email=` listing endpoint.
4. Add a `customer` module with registration, and make `order` depend on it through a new gateway.
5. Extract the catalog module into its own service: replace `catalogAdapter` with an HTTP client — notice how little else changes.
