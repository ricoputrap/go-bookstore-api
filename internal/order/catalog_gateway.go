package order

import (
	"context"
	"errors"

	"github.com/ricoputrapradana/go-rest-gin/internal/catalog"
)

// catalogAdapter is the only place where the order module touches the
// catalog module — and only its service, never its tables. It translates
// catalog types and errors into this module's own vocabulary, so the rest
// of the order module stays decoupled from catalog internals.
type catalogAdapter struct {
	catalog *catalog.Service
}

// NewCatalogGateway adapts the catalog module's service to the
// CatalogGateway interface this module defines.
func NewCatalogGateway(svc *catalog.Service) CatalogGateway {
	return catalogAdapter{catalog: svc}
}

func (a catalogAdapter) GetBook(ctx context.Context, id string) (Book, error) {
	b, err := a.catalog.GetBook(ctx, id)
	if err != nil {
		return Book{}, translateErr(err)
	}
	return Book{ID: b.ID, Title: b.Title, PriceCents: b.PriceCents}, nil
}

func (a catalogAdapter) ReserveStock(ctx context.Context, id string, qty int) error {
	return translateErr(a.catalog.ReserveStock(ctx, id, qty))
}

func (a catalogAdapter) ReleaseStock(ctx context.Context, id string, qty int) error {
	return translateErr(a.catalog.ReleaseStock(ctx, id, qty))
}

func translateErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, catalog.ErrNotFound):
		return ErrBookNotFound
	case errors.Is(err, catalog.ErrInsufficientStock):
		return ErrInsufficientStock
	default:
		return err
	}
}
