// Package dbtest provides helpers for tests that need a real Postgres
// database (integration and e2e tests).
package dbtest

import (
	"context"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/ricoputrapradana/go-rest-gin/internal/platform/database"
)

// NewPool connects to the test database pointed at by TEST_DATABASE_URL,
// applies migrations, and truncates all module tables so each test starts
// from a clean slate. Run `make test-db-up` (or docker compose) first.
func NewPool(t *testing.T) *pgxpool.Pool {
	t.Helper()

	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set — run integration tests via `make test.integration`")
	}

	if err := database.Migrate(url); err != nil {
		t.Fatalf("migrate test database: %v", err)
	}

	ctx := context.Background()
	pool, err := database.Connect(ctx, url)
	if err != nil {
		t.Fatalf("connect test database: %v", err)
	}
	t.Cleanup(pool.Close)

	if _, err := pool.Exec(ctx, "TRUNCATE books, orders, order_items, users, refresh_tokens"); err != nil {
		t.Fatalf("truncate tables: %v", err)
	}
	return pool
}
