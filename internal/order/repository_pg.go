package order

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// PGRepository is the Postgres implementation of Repository.
type PGRepository struct {
	pool *pgxpool.Pool
}

func NewPGRepository(pool *pgxpool.Pool) *PGRepository {
	return &PGRepository{pool: pool}
}

// Create inserts the order and its items in one database transaction:
// an order with half its items would be corrupt data. (Note the contrast
// with PlaceOrder's cross-module saga — within a module a real transaction
// is available, across modules it is not.)
func (r *PGRepository) Create(ctx context.Context, o Order) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback(ctx) // no-op if committed

	_, err = tx.Exec(ctx, `
		INSERT INTO orders (id, customer_email, total_cents, status, created_at)
		VALUES ($1, $2, $3, $4, $5)`,
		o.ID, o.CustomerEmail, o.TotalCents, o.Status, o.CreatedAt,
	)
	if err != nil {
		return fmt.Errorf("insert order: %w", err)
	}

	for _, it := range o.Items {
		_, err = tx.Exec(ctx, `
			INSERT INTO order_items (order_id, book_id, title, quantity, unit_price_cents)
			VALUES ($1, $2, $3, $4, $5)`,
			o.ID, it.BookID, it.Title, it.Quantity, it.UnitPriceCents,
		)
		if err != nil {
			return fmt.Errorf("insert order item: %w", err)
		}
	}

	return tx.Commit(ctx)
}

func (r *PGRepository) Get(ctx context.Context, id string) (Order, error) {
	var o Order
	err := r.pool.QueryRow(ctx, `
		SELECT id, customer_email, total_cents, status, created_at
		FROM orders WHERE id = $1`, id,
	).Scan(&o.ID, &o.CustomerEmail, &o.TotalCents, &o.Status, &o.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Order{}, ErrNotFound
	}
	if err != nil {
		return Order{}, fmt.Errorf("select order: %w", err)
	}

	rows, err := r.pool.Query(ctx, `
		SELECT book_id, title, quantity, unit_price_cents
		FROM order_items WHERE order_id = $1`, id)
	if err != nil {
		return Order{}, fmt.Errorf("select order items: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var it Item
		if err := rows.Scan(&it.BookID, &it.Title, &it.Quantity, &it.UnitPriceCents); err != nil {
			return Order{}, fmt.Errorf("scan order item: %w", err)
		}
		o.Items = append(o.Items, it)
	}
	return o, rows.Err()
}
