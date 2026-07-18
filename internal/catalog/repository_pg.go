package catalog

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// PGRepository is the Postgres implementation of Repository. It maps rows
// to domain types and driver errors to the module's sentinel errors, so
// nothing above this layer knows pgx exists.
type PGRepository struct {
	pool *pgxpool.Pool
}

func NewPGRepository(pool *pgxpool.Pool) *PGRepository {
	return &PGRepository{pool: pool}
}

func (r *PGRepository) Create(ctx context.Context, b Book) error {
	_, err := r.pool.Exec(ctx, `
		INSERT INTO books (id, title, author, price_cents, stock, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		b.ID, b.Title, b.Author, b.PriceCents, b.Stock, b.CreatedAt, b.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("insert book: %w", err)
	}
	return nil
}

func (r *PGRepository) Get(ctx context.Context, id string) (Book, error) {
	var b Book
	err := r.pool.QueryRow(ctx, `
		SELECT id, title, author, price_cents, stock, created_at, updated_at
		FROM books WHERE id = $1`, id,
	).Scan(&b.ID, &b.Title, &b.Author, &b.PriceCents, &b.Stock, &b.CreatedAt, &b.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Book{}, ErrNotFound
	}
	if err != nil {
		return Book{}, fmt.Errorf("select book: %w", err)
	}
	return b, nil
}

func (r *PGRepository) List(ctx context.Context) ([]Book, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT id, title, author, price_cents, stock, created_at, updated_at
		FROM books ORDER BY created_at DESC`)
	if err != nil {
		return nil, fmt.Errorf("select books: %w", err)
	}
	defer rows.Close()

	books := []Book{}
	for rows.Next() {
		var b Book
		if err := rows.Scan(&b.ID, &b.Title, &b.Author, &b.PriceCents, &b.Stock, &b.CreatedAt, &b.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan book: %w", err)
		}
		books = append(books, b)
	}
	return books, rows.Err()
}

// AdjustStock changes stock atomically in a single UPDATE. The WHERE clause
// guards against going negative: under concurrency, Postgres row locking
// ensures two competing updates serialize, so stock can never be oversold.
func (r *PGRepository) AdjustStock(ctx context.Context, id string, delta int) error {
	tag, err := r.pool.Exec(ctx, `
		UPDATE books
		SET stock = stock + $2, updated_at = now()
		WHERE id = $1 AND stock + $2 >= 0`,
		id, delta,
	)
	if err != nil {
		return fmt.Errorf("update stock: %w", err)
	}
	if tag.RowsAffected() == 1 {
		return nil
	}

	// The UPDATE matched no row: either the book is missing or the guard
	// rejected the change. Distinguish for a precise error.
	var exists bool
	if err := r.pool.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM books WHERE id = $1)`, id,
	).Scan(&exists); err != nil {
		return fmt.Errorf("check book exists: %w", err)
	}
	if !exists {
		return ErrNotFound
	}
	return ErrInsufficientStock
}
