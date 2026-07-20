# PRD — Bookstore API

## 1. Summary

A backend API for a small online bookstore. Staff manage the book catalog; customers browse books and place orders. The product is intentionally small: it exists to demonstrate a well-structured Go service, so every feature earns its place by teaching something (validation, cross-module workflows, concurrency-safe stock).

## 2. Users

| Persona | Needs |
|---|---|
| **Store staff** | Add books to the catalog with price and stock |
| **Customer** | Browse books, buy one or more books in a single order, see their order |
| **Operations** | Health endpoint for monitoring, one-command local setup |

Anyone can browse without an account, but **writing (adding books, placing orders) requires a registered account** and a valid session. The product does not yet distinguish staff from customers — roles are a suggested exercise.

## 3. Use cases

### UC-1: Stock the catalog
Staff add a book with title, author, price, and initial stock. Invalid data (empty title/author, negative price or stock) is rejected with a clear error.

### UC-2: Browse the catalog
Customers list all books or fetch a single book by id, seeing current price and stock.

### UC-3: Place an order
A customer submits their email and a list of items (book id + quantity). The system:
1. Rejects the order if any book doesn't exist (404) or any quantity is not positive (400).
2. Charges the **current catalog price** — clients never send prices.
3. Reserves stock; if any item lacks stock the whole order fails (409) and nothing is reserved.
4. Stores the order with a **snapshot** of each item's title and unit price, so later catalog edits never rewrite order history.

### UC-4: Review an order
A customer fetches an order by id and sees its items, snapshot prices, total, and status.

### UC-5: Create an account
A user registers with a username (≥3 characters) and password (≥8 characters). Duplicate usernames are rejected (409); the password is never stored or echoed in plain form.

### UC-6: Log in and stay logged in
A user logs in and receives a short-lived access token plus a long-lived refresh token. When the access token expires, the client trades the refresh token for a fresh pair — the used refresh token is invalidated, so each one works exactly once. A failed login never reveals whether the username or the password was wrong.

### UC-7: Log out
A user logs out by submitting their refresh token, which is revoked so the session cannot be renewed. Logout always succeeds, even for an already-dead token.

## 4. Functional requirements

- FR-1: CRUD subset for books: create, get, list.
- FR-2: Order placement with multi-item support and computed totals.
- FR-3: Stock may never go negative, **even under concurrent orders**.
- FR-4: All-or-nothing orders: partial fulfillment never occurs.
- FR-5: Money is handled in integer cents.
- FR-6: Errors are JSON with an `error` field and a correct HTTP status.
- FR-7: All write endpoints (create book, place order) require authentication; all reads and the health check stay public.
- FR-8: Passwords are stored only as bcrypt hashes — never in plain text, never returned by the API.
- FR-9: Failed logins return the identical error for unknown username and wrong password (no account enumeration).
- FR-10: Sessions are revocable: logout kills the refresh token, and each refresh token is single-use (rotated on refresh).

## 5. Non-functional requirements

- NFR-1: Single deployable binary; state lives only in Postgres.
- NFR-2: Full stack starts with one command (`make up`).
- NFR-3: Automated tests cover business rules (unit), persistence (integration), and user journeys (e2e).
- NFR-4: Graceful shutdown — in-flight requests get up to 10s to finish.

## 6. Out of scope (deliberately)

Authorization/roles (any authenticated user can do anything — staff vs customer is a suggested exercise), payments, book updates/deletes, order cancellation, pagination, email notifications. Each would add code volume without adding new architectural lessons; several are good exercises for the reader (see SRS §8).
