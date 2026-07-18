//go:build integration

package order_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/ricoputrapradana/go-rest-gin/internal/order"
	"github.com/ricoputrapradana/go-rest-gin/internal/platform/database/dbtest"
)

func TestPGRepo_CreateAndGet_RoundTripsWithItems(t *testing.T) {
	repo := order.NewPGRepository(dbtest.NewPool(t))
	ctx := context.Background()

	want := order.Order{
		ID:            uuid.NewString(),
		CustomerEmail: "alice@example.com",
		Items: []order.Item{
			{BookID: uuid.NewString(), Title: "Book One", Quantity: 2, UnitPriceCents: 1000},
			{BookID: uuid.NewString(), Title: "Book Two", Quantity: 1, UnitPriceCents: 2500},
		},
		TotalCents: 4500,
		Status:     order.StatusConfirmed,
		CreatedAt:  time.Now().UTC().Truncate(time.Microsecond),
	}

	if err := repo.Create(ctx, want); err != nil {
		t.Fatalf("Create: %v", err)
	}
	got, err := repo.Get(ctx, want.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}

	if got.ID != want.ID || got.TotalCents != want.TotalCents || got.Status != want.Status {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
	if len(got.Items) != 2 {
		t.Fatalf("len(Items) = %d, want 2", len(got.Items))
	}
}

func TestPGRepo_Get_Missing_ReturnsNotFound(t *testing.T) {
	repo := order.NewPGRepository(dbtest.NewPool(t))

	_, err := repo.Get(context.Background(), uuid.NewString())

	if !errors.Is(err, order.ErrNotFound) {
		t.Fatalf("err = %v, want order.ErrNotFound", err)
	}
}
