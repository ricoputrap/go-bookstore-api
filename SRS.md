# SRS — Bookstore API System Design

## 1. Architecture: Modular Monolith

One deployable binary, internally split into **modules** that behave like future microservices: each owns its domain, its tables, and its public API (Go service methods). Modules never touch each other's internals.

```mermaid
flowchart TB
    client([HTTP client])
    subgraph binary [Single Go binary]
        gin[Gin router\ninternal/app]
        subgraph au [auth module]
            ah[handler] --> as[service] --> ar[pg repositories]
            mw[RequireAuth middleware] --> as
        end
        subgraph cat [catalog module]
            ch[handler] --> cs[service] --> cr[pg repository]
        end
        subgraph ord [order module]
            oh[handler] --> os[service] --> orr[pg repository]
            os --> gw[catalog gateway]
        end
        gw -- "Go call (public API)" --> cs
        mw -. "guards writes (injected as\ngin.HandlerFunc by internal/app)" .-> ch & oh
    end
    subgraph pg [PostgreSQL]
        users[(users, refresh_tokens)]
        books[(books)]
        orders[(orders, order_items)]
    end
    client --> gin --> ah & ch & oh
    ar --> users
    cr --> books
    orr --> orders
```

### Module rules (the whole architecture in four lines)

1. A module exposes **only** its service methods and sentinel errors; everything else is internal.
2. A module owns its tables. No other module queries them — no cross-module SQL joins, no cross-module foreign keys.
3. Inter-module dependencies go through a **consumer-defined interface** (`order.CatalogGateway`) implemented by a small adapter (`order/catalog_gateway.go`). The consuming module defines what it needs; the adapter translates types and errors.
4. Wiring happens in exactly one place: the composition root (`internal/app`).

These rules are what make a module extractable into a separate service later: the gateway becomes an HTTP/gRPC client, and nothing else changes.

The auth module follows the same rules with one extra pattern: **middleware injection**. Catalog and order need their write routes guarded, but must not import auth. So their `RegisterRoutes` take a plain `gin.HandlerFunc` parameter, and the composition root passes in `auth.RequireAuth(authSvc)`. Modules stay decoupled, and handler tests can substitute a one-line allowing/denying stub.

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

The auth module adds two files to this layout: `tokens.go` (the token model — issuing, verifying, rotating) and `middleware.go` (the `RequireAuth` guard and `UserID(c)` helper it exports for other routes).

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

```
users                          refresh_tokens
─────                          ──────────────
id            UUID PK          token_hash TEXT PK   (SHA-256 of the raw token)
username      TEXT UNIQUE      user_id    UUID FK→users (ON DELETE CASCADE)
password_hash TEXT             expires_at TZ
created_at    TZ               revoked_at TZ NULL   (set on rotation/logout)
                               created_at TZ
```

The FK from `refresh_tokens` to `users` is fine — both tables belong to the auth module, so rule 2 is not violated. Only hashes hit the database: a leaked table yields neither passwords (bcrypt) nor usable session tokens (SHA-256 of 256-bit random values). The `UNIQUE` on `username` is DB-enforced; the repository maps pg error `23505` to `ErrUsernameTaken`.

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

### Sessions (auth module)

Two-token model: the **access token** is a short-lived JWT (HS256, `sub` = user id, default TTL 15m) verified statelessly by signature — `RequireAuth` adds **no database call** to protected requests. The **refresh token** is an opaque 32-byte crypto-random string (default TTL 168h), stored only as a SHA-256 hash, revocable.

```
login    verify bcrypt hash → issue JWT + refresh token   → 401 identical error for
         (store refresh hash)                               unknown user / wrong password,
                                                            with a dummy bcrypt compare so
                                                            both paths take equal time
refresh  look up hash, reject expired/revoked → revoke    → 401 ErrInvalidToken (client
         the used token, issue a fresh pair (ROTATION)      never learns which check failed)
logout   revoke the refresh token; idempotent             → always 204
```

Rotation makes every refresh token single-use: a stolen one dies the moment either party uses it. **Tradeoff kept deliberately visible:** logout kills the refresh token but *not* an already-issued access token — it stays valid until expiry (minutes). That is the standard stateless-JWT tradeoff; the short access TTL bounds the exposure window, and per-request revocation would reintroduce the DB lookup JWTs exist to avoid.

## 5. Error contract

Each module exports sentinel errors; handlers map them with `errors.Is`:

| Sentinel | HTTP |
|---|---|
| `ErrValidation` | 400 |
| `ErrInvalidCredentials`, `ErrInvalidToken` | 401 |
| `ErrNotFound`, `ErrBookNotFound` | 404 |
| `ErrInsufficientStock`, `ErrUsernameTaken` | 409 |
| anything else | 500 (details never leaked to the client) |

The gateway translates `catalog.ErrNotFound` → `order.ErrBookNotFound`, so the order module (and its callers) never import catalog errors. Two auth-specific details: `RequireAuth` 401s carry a `WWW-Authenticate: Bearer` header (RFC 6750), and login collapses "unknown user" and "wrong password" into the single `ErrInvalidCredentials` so the API cannot enumerate accounts.

## 6. Testing strategy

The pyramid, and why each level exists:

| Level | Files | Doubles | What only this level can prove |
|---|---|---|---|
| Unit (services) | `*/service_test.go` | in-memory fake repo/gateway | Business rules: validation, totals, snapshots, compensation |
| Unit (auth service) | `auth/service_test.go` | fakes + controllable clock (`auth.WithClock`) | Security rules: bcrypt, identical login errors, token expiry and rotation — time moves deterministically |
| Unit (handlers) | `*/handler_test.go` | real service + fake repo, `httptest` | Status codes, JSON shapes, error mapping; auth: register/login/refresh/logout codes, middleware 401/200 |
| Unit (guarded handlers) | `catalog,order/handler_test.go` | denying stub `gin.HandlerFunc` | Writes are guarded, reads are not — without importing auth |
| Integration | `*/repository_pg_test.go` (tag `integration`) | none — real Postgres | SQL correctness, error translation, atomic stock under concurrency; auth: unique-violation mapping, token lifecycle |
| E2E | `tests/e2e/` (tag `e2e`) | none — real router + real Postgres | Complete user journeys through production wiring (`app.NewRouter`): authenticated write, 401 without token, login → refresh rotation → reuse rejected → logout → refresh dead |

Conventions used throughout:

- **Hand-written fakes, not mock libraries.** Fakes implement the same behavioral contract as the real thing; tests assert on outcomes, never on "method X was called".
- **Tests only use public interfaces.** Internals can be refactored freely without touching tests.
- **Build tags** keep `go test ./internal/...` fast and dependency-free; DB-backed tests opt in via `-tags integration|e2e` (see Makefile).
- Test DB is throwaway: tmpfs container on port 5433, migrated + truncated per test.

## 7. Operational design

- **Config**: environment variables only (`DATABASE_URL`, `HTTP_ADDR`, `GIN_MODE`, `JWT_SECRET` — required, ≥32 chars so HS256 can't be brute-forced offline — plus `ACCESS_TOKEN_TTL` default `15m` and `REFRESH_TOKEN_TTL` default `168h`) — twelve-factor, identical across laptop/Compose/prod. Compose sets a dev-only `JWT_SECRET`.
- **Migrations**: embedded in the binary (`go:embed`), applied at startup. Simple for dev/CI; larger systems move this to a deploy step.
- **Shutdown**: SIGINT/SIGTERM → stop accepting, drain in-flight requests ≤10s.
- **Docker**: multi-stage build (Go builder → Alpine runtime, non-root user, static binary). Compose runs `api` + `db` with a healthcheck gate.

## 8. Suggested exercises

1. Add `PUT /books/:id` and `DELETE /books/:id` — TDD them: service test first, then handler test.
2. Add pagination to `GET /books` (`?limit=&offset=`).
3. Add an `ORDER BY created_at` + `GET /orders?email=` listing endpoint.
4. Add roles (staff vs customer) to the auth module and restrict book creation to staff — authorization on top of the existing authentication.
5. Add refresh-token reuse detection: when a revoked token is presented, revoke the whole session family, not just the one token.
6. Extract the catalog module into its own service: replace `catalogAdapter` with an HTTP client — notice how little else changes.
