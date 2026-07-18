// Package catalog owns everything about books: their data, business rules,
// storage, and HTTP endpoints. Other modules interact with it only through
// its exported service methods — never through its database tables.
package catalog

import (
	"errors"
	"time"
)

// Sentinel errors form the module's error contract. Callers (HTTP handlers,
// other modules) match on these with errors.Is instead of parsing messages.
var (
	// ErrValidation marks any business-rule violation on input.
	ErrValidation = errors.New("validation failed")
	// ErrNotFound is returned when a book does not exist.
	ErrNotFound = errors.New("book not found")
	// ErrInsufficientStock is returned when a reservation asks for more
	// units than are available. The order module depends on this error.
	ErrInsufficientStock = errors.New("insufficient stock")
)

// Book is the core entity of the catalog module.
// Prices are stored in cents (int64) to avoid floating-point rounding issues.
type Book struct {
	ID         string
	Title      string
	Author     string
	PriceCents int64
	Stock      int
	CreatedAt  time.Time
	UpdatedAt  time.Time
}
