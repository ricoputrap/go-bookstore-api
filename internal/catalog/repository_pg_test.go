//go:build integration

package catalog_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/ricoputrapradana/go-rest-gin/internal/catalog"
	"github.com/ricoputrapradana/go-rest-gin/internal/platform/database/dbtest"
)

// These tests verify the Postgres repository against a real database:
// SQL correctness, error mapping, and the atomic stock guarantee that the
// in-memory fake can only imitate.

func newBook(title string, stock int) catalog.Book {
	now := time.Now().UTC().Truncate(time.Microsecond) // Postgres stores microseconds
	return catalog.Book{
		ID:         uuid.NewString(),
		Title:      title,
		Author:     "Author",
		PriceCents: 1500,
		Stock:      stock,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
}

func TestPGRepo_CreateAndGet_RoundTrips(t *testing.T) {
	repo := catalog.NewPGRepository(dbtest.NewPool(t))
	ctx := context.Background()
	want := newBook("Round Trip", 7)

	if err := repo.Create(ctx, want); err != nil {
		t.Fatalf("Create: %v", err)
	}
	got, err := repo.Get(ctx, want.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	// Compare timestamps as instants (.Equal), not with ==: Postgres
	// returns timestamptz in the session time zone, which is the same
	// moment but a different time.Location.
	if !got.CreatedAt.Equal(want.CreatedAt) || !got.UpdatedAt.Equal(want.UpdatedAt) {
		t.Errorf("timestamps: got %v/%v, want %v/%v",
			got.CreatedAt, got.UpdatedAt, want.CreatedAt, want.UpdatedAt)
	}
	got.CreatedAt, got.UpdatedAt = want.CreatedAt, want.UpdatedAt
	if got != want {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
}

func TestPGRepo_Get_Missing_ReturnsNotFound(t *testing.T) {
	repo := catalog.NewPGRepository(dbtest.NewPool(t))

	_, err := repo.Get(context.Background(), uuid.NewString())

	if !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("err = %v, want catalog.ErrNotFound", err)
	}
}

func TestPGRepo_List_ReturnsAllBooks(t *testing.T) {
	repo := catalog.NewPGRepository(dbtest.NewPool(t))
	ctx := context.Background()
	for i := 0; i < 3; i++ {
		if err := repo.Create(ctx, newBook("Book", 1)); err != nil {
			t.Fatalf("Create: %v", err)
		}
	}

	books, err := repo.List(ctx)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(books) != 3 {
		t.Errorf("len = %d, want 3", len(books))
	}
}

func TestPGRepo_AdjustStock_Decrements(t *testing.T) {
	repo := catalog.NewPGRepository(dbtest.NewPool(t))
	ctx := context.Background()
	b := newBook("Stocked", 5)
	_ = repo.Create(ctx, b)

	if err := repo.AdjustStock(ctx, b.ID, -3); err != nil {
		t.Fatalf("AdjustStock: %v", err)
	}
	got, _ := repo.Get(ctx, b.ID)
	if got.Stock != 2 {
		t.Errorf("stock = %d, want 2", got.Stock)
	}
}

func TestPGRepo_AdjustStock_Insufficient_FailsAndKeepsStock(t *testing.T) {
	repo := catalog.NewPGRepository(dbtest.NewPool(t))
	ctx := context.Background()
	b := newBook("Scarce", 2)
	_ = repo.Create(ctx, b)

	err := repo.AdjustStock(ctx, b.ID, -3)

	if !errors.Is(err, catalog.ErrInsufficientStock) {
		t.Fatalf("err = %v, want catalog.ErrInsufficientStock", err)
	}
	got, _ := repo.Get(ctx, b.ID)
	if got.Stock != 2 {
		t.Errorf("stock = %d, want unchanged 2", got.Stock)
	}
}

func TestPGRepo_AdjustStock_MissingBook_ReturnsNotFound(t *testing.T) {
	repo := catalog.NewPGRepository(dbtest.NewPool(t))

	err := repo.AdjustStock(context.Background(), uuid.NewString(), -1)

	if !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("err = %v, want catalog.ErrNotFound", err)
	}
}

// The core reason stock lives behind an atomic SQL update: concurrent
// orders must never oversell. 10 goroutines each try to take 1 unit from
// a stock of 5 — exactly 5 must succeed.
func TestPGRepo_AdjustStock_Concurrent_NeverOversells(t *testing.T) {
	repo := catalog.NewPGRepository(dbtest.NewPool(t))
	ctx := context.Background()
	b := newBook("Contended", 5)
	_ = repo.Create(ctx, b)

	results := make(chan error, 10)
	for i := 0; i < 10; i++ {
		go func() { results <- repo.AdjustStock(ctx, b.ID, -1) }()
	}

	succeeded := 0
	for i := 0; i < 10; i++ {
		if err := <-results; err == nil {
			succeeded++
		}
	}

	if succeeded != 5 {
		t.Errorf("succeeded = %d, want exactly 5", succeeded)
	}
	got, _ := repo.Get(ctx, b.ID)
	if got.Stock != 0 {
		t.Errorf("final stock = %d, want 0", got.Stock)
	}
}
