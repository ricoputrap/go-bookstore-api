package order

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// Repository is the order module's storage contract.
type Repository interface {
	Create(ctx context.Context, o Order) error
	Get(ctx context.Context, id string) (Order, error)
}

// CatalogGateway is everything the order module needs from the catalog
// module. The concrete implementation (an adapter over catalog.Service)
// lives in catalog_gateway.go; tests substitute an in-memory fake.
type CatalogGateway interface {
	GetBook(ctx context.Context, id string) (Book, error)
	ReserveStock(ctx context.Context, id string, qty int) error
	ReleaseStock(ctx context.Context, id string, qty int) error
}

type Service struct {
	repo    Repository
	catalog CatalogGateway
	now     func() time.Time
}

func NewService(repo Repository, catalog CatalogGateway) *Service {
	return &Service{repo: repo, catalog: catalog, now: time.Now}
}

type PlaceOrderInput struct {
	CustomerEmail string
	Items         []ItemInput
}

type ItemInput struct {
	BookID   string
	Quantity int
}

// PlaceOrder validates the input, snapshots current catalog prices,
// reserves stock, and persists the order.
func (s *Service) PlaceOrder(ctx context.Context, in PlaceOrderInput) (Order, error) {
	if err := in.validate(); err != nil {
		return Order{}, err
	}

	o := Order{
		ID:            uuid.NewString(),
		CustomerEmail: in.CustomerEmail,
		Status:        StatusConfirmed,
		CreatedAt:     s.now().UTC(),
	}
	for _, item := range in.Items {
		book, err := s.catalog.GetBook(ctx, item.BookID)
		if err != nil {
			return Order{}, err
		}
		o.Items = append(o.Items, Item{
			BookID:         book.ID,
			Title:          book.Title,
			Quantity:       item.Quantity,
			UnitPriceCents: book.PriceCents,
		})
		o.TotalCents += int64(item.Quantity) * book.PriceCents
	}

	// Reserve stock, then persist. Each module owns its own data, so this
	// cannot be one database transaction — on failure we compensate by
	// releasing whatever was already reserved (a mini saga).
	reserved, err := s.reserveAll(ctx, o.Items)
	if err != nil {
		s.releaseAll(ctx, reserved)
		return Order{}, err
	}
	if err := s.repo.Create(ctx, o); err != nil {
		s.releaseAll(ctx, o.Items)
		return Order{}, err
	}
	return o, nil
}

func (s *Service) GetOrder(ctx context.Context, id string) (Order, error) {
	return s.repo.Get(ctx, id)
}

// reserveAll reserves stock item by item. On failure it returns the items
// reserved so far, so the caller can release exactly those.
func (s *Service) reserveAll(ctx context.Context, items []Item) ([]Item, error) {
	var reserved []Item
	for _, item := range items {
		if err := s.catalog.ReserveStock(ctx, item.BookID, item.Quantity); err != nil {
			return reserved, err
		}
		reserved = append(reserved, item)
	}
	return reserved, nil
}

func (s *Service) releaseAll(ctx context.Context, items []Item) {
	for _, item := range items {
		// Best effort: the order already failed; a failed release is a
		// consistency issue to surface in logs, not a new error to return.
		_ = s.catalog.ReleaseStock(ctx, item.BookID, item.Quantity)
	}
}

func (in PlaceOrderInput) validate() error {
	if in.CustomerEmail == "" {
		return fmt.Errorf("%w: customer_email is required", ErrValidation)
	}
	if len(in.Items) == 0 {
		return fmt.Errorf("%w: order needs at least one item", ErrValidation)
	}
	for _, item := range in.Items {
		if item.Quantity <= 0 {
			return fmt.Errorf("%w: quantity must be positive", ErrValidation)
		}
	}
	return nil
}
