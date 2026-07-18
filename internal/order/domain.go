// Package order owns order placement and retrieval. It depends on the
// catalog module, but only through the CatalogGateway interface defined
// here — the consumer defines the contract it needs (dependency inversion
// between modules).
package order

import (
	"errors"
	"time"
)

var (
	// ErrValidation marks any business-rule violation on input.
	ErrValidation = errors.New("validation failed")
	// ErrNotFound is returned when an order does not exist.
	ErrNotFound = errors.New("order not found")
	// ErrBookNotFound is returned when an ordered book does not exist in
	// the catalog. It is this module's own error: handlers and clients of
	// the order module never need to import the catalog package.
	ErrBookNotFound = errors.New("book not found in catalog")
	// ErrInsufficientStock is returned when the catalog cannot reserve
	// the requested quantity.
	ErrInsufficientStock = errors.New("insufficient stock")
)

type Status string

const (
	StatusConfirmed Status = "confirmed"
)

// Order is an immutable record of a purchase. Item titles and prices are
// snapshotted at placement time: later catalog changes must not rewrite
// order history.
type Order struct {
	ID            string
	CustomerEmail string
	Items         []Item
	TotalCents    int64
	Status        Status
	CreatedAt     time.Time
}

type Item struct {
	BookID         string
	Title          string
	Quantity       int
	UnitPriceCents int64
}

// Book is the order module's own view of a catalog book — only the fields
// this module needs. It deliberately does not reuse catalog.Book.
type Book struct {
	ID         string
	Title      string
	PriceCents int64
}
