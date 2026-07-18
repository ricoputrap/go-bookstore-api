package catalog_test

import (
	"context"
	"errors"
	"testing"

	"github.com/ricoputrapradana/go-rest-gin/internal/catalog"
)

// fakeRepo is an in-memory implementation of catalog.Repository.
// Using a hand-written fake (not a mock library) keeps tests focused on
// behavior: we assert on what comes out of the service, not on which
// methods were called.
type fakeRepo struct {
	books map[string]catalog.Book
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{books: map[string]catalog.Book{}}
}

func (f *fakeRepo) Create(_ context.Context, b catalog.Book) error {
	f.books[b.ID] = b
	return nil
}

func (f *fakeRepo) Get(_ context.Context, id string) (catalog.Book, error) {
	b, ok := f.books[id]
	if !ok {
		return catalog.Book{}, catalog.ErrNotFound
	}
	return b, nil
}

func (f *fakeRepo) List(_ context.Context) ([]catalog.Book, error) {
	out := make([]catalog.Book, 0, len(f.books))
	for _, b := range f.books {
		out = append(out, b)
	}
	return out, nil
}

// AdjustStock mirrors the atomicity contract of the Postgres implementation:
// the stock never goes below zero, and failure leaves it unchanged.
func (f *fakeRepo) AdjustStock(_ context.Context, id string, delta int) error {
	b, ok := f.books[id]
	if !ok {
		return catalog.ErrNotFound
	}
	if b.Stock+delta < 0 {
		return catalog.ErrInsufficientStock
	}
	b.Stock += delta
	f.books[id] = b
	return nil
}

func newService() (*catalog.Service, *fakeRepo) {
	repo := newFakeRepo()
	return catalog.NewService(repo), repo
}

func TestGetBook_Exists_ReturnsBook(t *testing.T) {
	svc, _ := newService()
	created, _ := svc.CreateBook(context.Background(), catalog.CreateBookInput{
		Title: "Domain-Driven Design", Author: "Eric Evans", PriceCents: 4500, Stock: 3,
	})

	got, err := svc.GetBook(context.Background(), created.ID)
	if err != nil {
		t.Fatalf("GetBook returned error: %v", err)
	}
	if got.ID != created.ID || got.Title != created.Title {
		t.Errorf("got %+v, want %+v", got, created)
	}
}

func TestGetBook_Missing_ReturnsNotFound(t *testing.T) {
	svc, _ := newService()

	_, err := svc.GetBook(context.Background(), "no-such-id")

	if !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("err = %v, want catalog.ErrNotFound", err)
	}
}

func TestListBooks_ReturnsAllBooks(t *testing.T) {
	svc, _ := newService()
	ctx := context.Background()
	for _, title := range []string{"Book A", "Book B", "Book C"} {
		_, _ = svc.CreateBook(ctx, catalog.CreateBookInput{
			Title: title, Author: "Author", PriceCents: 1000, Stock: 1,
		})
	}

	books, err := svc.ListBooks(ctx)
	if err != nil {
		t.Fatalf("ListBooks returned error: %v", err)
	}
	if len(books) != 3 {
		t.Fatalf("len(books) = %d, want 3", len(books))
	}
}

// ReserveStock is the contract the order module depends on: atomically
// decrement stock, failing when not enough is available.
func TestReserveStock_EnoughStock_Decrements(t *testing.T) {
	svc, repo := newService()
	created, _ := svc.CreateBook(context.Background(), catalog.CreateBookInput{
		Title: "T", Author: "A", PriceCents: 100, Stock: 5,
	})

	err := svc.ReserveStock(context.Background(), created.ID, 3)
	if err != nil {
		t.Fatalf("ReserveStock returned error: %v", err)
	}
	if got := repo.books[created.ID].Stock; got != 2 {
		t.Errorf("stock = %d, want 2", got)
	}
}

func TestReserveStock_NotEnoughStock_Fails(t *testing.T) {
	svc, repo := newService()
	created, _ := svc.CreateBook(context.Background(), catalog.CreateBookInput{
		Title: "T", Author: "A", PriceCents: 100, Stock: 2,
	})

	err := svc.ReserveStock(context.Background(), created.ID, 3)

	if !errors.Is(err, catalog.ErrInsufficientStock) {
		t.Fatalf("err = %v, want catalog.ErrInsufficientStock", err)
	}
	if got := repo.books[created.ID].Stock; got != 2 {
		t.Errorf("stock = %d, want unchanged 2", got)
	}
}

func TestReleaseStock_RestoresStock(t *testing.T) {
	svc, repo := newService()
	created, _ := svc.CreateBook(context.Background(), catalog.CreateBookInput{
		Title: "T", Author: "A", PriceCents: 100, Stock: 5,
	})
	_ = svc.ReserveStock(context.Background(), created.ID, 3)

	err := svc.ReleaseStock(context.Background(), created.ID, 3)
	if err != nil {
		t.Fatalf("ReleaseStock returned error: %v", err)
	}
	if got := repo.books[created.ID].Stock; got != 5 {
		t.Errorf("stock = %d, want 5", got)
	}
}

func TestCreateBook_InvalidInput_ReturnsValidationError(t *testing.T) {
	valid := catalog.CreateBookInput{
		Title:      "Clean Architecture",
		Author:     "Robert C. Martin",
		PriceCents: 2500,
		Stock:      5,
	}

	cases := []struct {
		name   string
		mutate func(*catalog.CreateBookInput)
	}{
		{"empty title", func(in *catalog.CreateBookInput) { in.Title = "" }},
		{"empty author", func(in *catalog.CreateBookInput) { in.Author = "" }},
		{"negative price", func(in *catalog.CreateBookInput) { in.PriceCents = -1 }},
		{"negative stock", func(in *catalog.CreateBookInput) { in.Stock = -1 }},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc, repo := newService()
			in := valid
			tc.mutate(&in)

			_, err := svc.CreateBook(context.Background(), in)

			if !errors.Is(err, catalog.ErrValidation) {
				t.Fatalf("err = %v, want catalog.ErrValidation", err)
			}
			if len(repo.books) != 0 {
				t.Error("invalid book must not be persisted")
			}
		})
	}
}

func TestCreateBook_ValidInput_ReturnsPersistedBook(t *testing.T) {
	svc, _ := newService()

	book, err := svc.CreateBook(context.Background(), catalog.CreateBookInput{
		Title:      "The Go Programming Language",
		Author:     "Donovan & Kernighan",
		PriceCents: 3999,
		Stock:      10,
	})
	if err != nil {
		t.Fatalf("CreateBook returned error: %v", err)
	}

	if book.ID == "" {
		t.Error("expected generated ID, got empty string")
	}
	if book.Title != "The Go Programming Language" {
		t.Errorf("Title = %q, want %q", book.Title, "The Go Programming Language")
	}
	if book.PriceCents != 3999 {
		t.Errorf("PriceCents = %d, want 3999", book.PriceCents)
	}
	if book.Stock != 10 {
		t.Errorf("Stock = %d, want 10", book.Stock)
	}
}
