package catalog

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// Repository is what the service needs from storage. The Postgres
// implementation lives in repository_pg.go; tests use an in-memory fake.
// Keeping this interface small and defined by the consumer (the service)
// is what makes the service unit-testable without a database.
type Repository interface {
	Create(ctx context.Context, b Book) error
	Get(ctx context.Context, id string) (Book, error)
	List(ctx context.Context) ([]Book, error)
	// AdjustStock atomically changes stock by delta (negative to reserve,
	// positive to release). It must fail with ErrInsufficientStock — and
	// leave stock unchanged — if the result would be negative.
	AdjustStock(ctx context.Context, id string, delta int) error
}

// Service contains the catalog business logic. It is the module's public
// API: HTTP handlers and other modules call it, never the repository.
type Service struct {
	repo Repository
	now  func() time.Time
}

func NewService(repo Repository) *Service {
	return &Service{repo: repo, now: time.Now}
}

// CreateBookInput carries validated-at-the-edge user input into the domain.
type CreateBookInput struct {
	Title      string
	Author     string
	PriceCents int64
	Stock      int
}

func (in CreateBookInput) validate() error {
	switch {
	case in.Title == "":
		return fmt.Errorf("%w: title is required", ErrValidation)
	case in.Author == "":
		return fmt.Errorf("%w: author is required", ErrValidation)
	case in.PriceCents < 0:
		return fmt.Errorf("%w: price must not be negative", ErrValidation)
	case in.Stock < 0:
		return fmt.Errorf("%w: stock must not be negative", ErrValidation)
	}
	return nil
}

func (s *Service) CreateBook(ctx context.Context, in CreateBookInput) (Book, error) {
	if err := in.validate(); err != nil {
		return Book{}, err
	}
	now := s.now().UTC()
	book := Book{
		ID:         uuid.NewString(),
		Title:      in.Title,
		Author:     in.Author,
		PriceCents: in.PriceCents,
		Stock:      in.Stock,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	if err := s.repo.Create(ctx, book); err != nil {
		return Book{}, err
	}
	return book, nil
}

func (s *Service) GetBook(ctx context.Context, id string) (Book, error) {
	return s.repo.Get(ctx, id)
}

func (s *Service) ListBooks(ctx context.Context) ([]Book, error) {
	return s.repo.List(ctx)
}

// ReserveStock removes qty units from a book's stock. It is called by the
// order module when an order is placed. Atomicity lives in the repository
// so concurrent orders cannot oversell.
func (s *Service) ReserveStock(ctx context.Context, id string, qty int) error {
	if qty <= 0 {
		return fmt.Errorf("%w: quantity must be positive", ErrValidation)
	}
	return s.repo.AdjustStock(ctx, id, -qty)
}

// ReleaseStock returns qty units to a book's stock. The order module calls
// it to compensate when order creation fails after a successful reservation.
func (s *Service) ReleaseStock(ctx context.Context, id string, qty int) error {
	if qty <= 0 {
		return fmt.Errorf("%w: quantity must be positive", ErrValidation)
	}
	return s.repo.AdjustStock(ctx, id, qty)
}
