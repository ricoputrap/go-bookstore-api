package order_test

import (
	"context"
	"errors"
	"testing"

	"github.com/ricoputrapradana/go-rest-gin/internal/order"
)

// fakeCatalog implements order.CatalogGateway in memory. It tracks stock so
// tests can assert on reservation and compensation behavior.
type fakeCatalog struct {
	books map[string]order.Book
	stock map[string]int
}

func newFakeCatalog() *fakeCatalog {
	return &fakeCatalog{books: map[string]order.Book{}, stock: map[string]int{}}
}

func (f *fakeCatalog) addBook(id, title string, priceCents int64, stock int) {
	f.books[id] = order.Book{ID: id, Title: title, PriceCents: priceCents}
	f.stock[id] = stock
}

func (f *fakeCatalog) GetBook(_ context.Context, id string) (order.Book, error) {
	b, ok := f.books[id]
	if !ok {
		return order.Book{}, order.ErrBookNotFound
	}
	return b, nil
}

func (f *fakeCatalog) ReserveStock(_ context.Context, id string, qty int) error {
	if f.stock[id] < qty {
		return order.ErrInsufficientStock
	}
	f.stock[id] -= qty
	return nil
}

func (f *fakeCatalog) ReleaseStock(_ context.Context, id string, qty int) error {
	f.stock[id] += qty
	return nil
}

type fakeRepo struct {
	orders   map[string]order.Order
	failNext bool
}

func newFakeRepo() *fakeRepo { return &fakeRepo{orders: map[string]order.Order{}} }

func (f *fakeRepo) Create(_ context.Context, o order.Order) error {
	if f.failNext {
		return errors.New("simulated storage failure")
	}
	f.orders[o.ID] = o
	return nil
}

func (f *fakeRepo) Get(_ context.Context, id string) (order.Order, error) {
	o, ok := f.orders[id]
	if !ok {
		return order.Order{}, order.ErrNotFound
	}
	return o, nil
}

func newService() (*order.Service, *fakeCatalog, *fakeRepo) {
	cat := newFakeCatalog()
	repo := newFakeRepo()
	return order.NewService(repo, cat), cat, repo
}

func TestPlaceOrder_UnknownBook_ReturnsBookNotFound(t *testing.T) {
	svc, _, repo := newService()

	_, err := svc.PlaceOrder(context.Background(), order.PlaceOrderInput{
		CustomerEmail: "alice@example.com",
		Items:         []order.ItemInput{{BookID: "ghost", Quantity: 1}},
	})

	if !errors.Is(err, order.ErrBookNotFound) {
		t.Fatalf("err = %v, want order.ErrBookNotFound", err)
	}
	if len(repo.orders) != 0 {
		t.Error("no order must be persisted")
	}
}

// If reserving a later item fails, reservations already made for earlier
// items must be rolled back (compensation).
func TestPlaceOrder_InsufficientStock_ReleasesEarlierReservations(t *testing.T) {
	svc, cat, repo := newService()
	cat.addBook("book-1", "Plenty", 1000, 10)
	cat.addBook("book-2", "Scarce", 2000, 1)

	_, err := svc.PlaceOrder(context.Background(), order.PlaceOrderInput{
		CustomerEmail: "alice@example.com",
		Items: []order.ItemInput{
			{BookID: "book-1", Quantity: 2},
			{BookID: "book-2", Quantity: 5}, // only 1 available
		},
	})

	if !errors.Is(err, order.ErrInsufficientStock) {
		t.Fatalf("err = %v, want order.ErrInsufficientStock", err)
	}
	if cat.stock["book-1"] != 10 {
		t.Errorf("book-1 stock = %d, want 10 (reservation rolled back)", cat.stock["book-1"])
	}
	if len(repo.orders) != 0 {
		t.Error("no order must be persisted")
	}
}

// If persisting the order fails after stock was reserved, every
// reservation must be released.
func TestPlaceOrder_StorageFails_ReleasesAllReservations(t *testing.T) {
	svc, cat, repo := newService()
	cat.addBook("book-1", "T", 1000, 10)
	repo.failNext = true

	_, err := svc.PlaceOrder(context.Background(), order.PlaceOrderInput{
		CustomerEmail: "alice@example.com",
		Items:         []order.ItemInput{{BookID: "book-1", Quantity: 3}},
	})

	if err == nil {
		t.Fatal("expected error from failing storage")
	}
	if cat.stock["book-1"] != 10 {
		t.Errorf("stock = %d, want 10 (reservation rolled back)", cat.stock["book-1"])
	}
}

func TestPlaceOrder_InvalidInput_ReturnsValidationError(t *testing.T) {
	cases := []struct {
		name string
		in   order.PlaceOrderInput
	}{
		{"missing email", order.PlaceOrderInput{
			Items: []order.ItemInput{{BookID: "b", Quantity: 1}},
		}},
		{"no items", order.PlaceOrderInput{CustomerEmail: "a@b.c"}},
		{"zero quantity", order.PlaceOrderInput{
			CustomerEmail: "a@b.c",
			Items:         []order.ItemInput{{BookID: "b", Quantity: 0}},
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc, _, _ := newService()
			_, err := svc.PlaceOrder(context.Background(), tc.in)
			if !errors.Is(err, order.ErrValidation) {
				t.Fatalf("err = %v, want order.ErrValidation", err)
			}
		})
	}
}

func TestGetOrder_Exists_ReturnsOrder(t *testing.T) {
	svc, cat, _ := newService()
	cat.addBook("book-1", "T", 1000, 10)
	placed, _ := svc.PlaceOrder(context.Background(), order.PlaceOrderInput{
		CustomerEmail: "alice@example.com",
		Items:         []order.ItemInput{{BookID: "book-1", Quantity: 1}},
	})

	got, err := svc.GetOrder(context.Background(), placed.ID)
	if err != nil {
		t.Fatalf("GetOrder returned error: %v", err)
	}
	if got.ID != placed.ID || got.TotalCents != 1000 {
		t.Errorf("got %+v, want %+v", got, placed)
	}
}

func TestGetOrder_Missing_ReturnsNotFound(t *testing.T) {
	svc, _, _ := newService()
	_, err := svc.GetOrder(context.Background(), "no-such-id")
	if !errors.Is(err, order.ErrNotFound) {
		t.Fatalf("err = %v, want order.ErrNotFound", err)
	}
}

func TestPlaceOrder_ValidItems_CreatesConfirmedOrder(t *testing.T) {
	svc, cat, repo := newService()
	cat.addBook("book-1", "The Go Programming Language", 3999, 10)
	cat.addBook("book-2", "Domain-Driven Design", 4500, 5)

	o, err := svc.PlaceOrder(context.Background(), order.PlaceOrderInput{
		CustomerEmail: "alice@example.com",
		Items: []order.ItemInput{
			{BookID: "book-1", Quantity: 2},
			{BookID: "book-2", Quantity: 1},
		},
	})
	if err != nil {
		t.Fatalf("PlaceOrder returned error: %v", err)
	}

	if o.ID == "" {
		t.Error("expected generated order ID")
	}
	if o.Status != order.StatusConfirmed {
		t.Errorf("Status = %q, want %q", o.Status, order.StatusConfirmed)
	}
	// Total: 2×3999 + 1×4500 = 12498. Prices are snapshotted from the
	// catalog at order time, not supplied by the client.
	if o.TotalCents != 12498 {
		t.Errorf("TotalCents = %d, want 12498", o.TotalCents)
	}
	if len(o.Items) != 2 {
		t.Fatalf("len(Items) = %d, want 2", len(o.Items))
	}
	if o.Items[0].UnitPriceCents != 3999 || o.Items[0].Title != "The Go Programming Language" {
		t.Errorf("item snapshot wrong: %+v", o.Items[0])
	}
	// Stock was reserved.
	if cat.stock["book-1"] != 8 || cat.stock["book-2"] != 4 {
		t.Errorf("stock = %v, want book-1:8 book-2:4", cat.stock)
	}
	// Order was persisted.
	if _, ok := repo.orders[o.ID]; !ok {
		t.Error("order was not persisted")
	}
}
