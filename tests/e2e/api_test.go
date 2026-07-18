//go:build e2e

// Package e2e tests the fully assembled application — real router, real
// modules, real Postgres — through its public HTTP API only, exactly the
// way a client would use it. One test = one user journey.
package e2e

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/ricoputrapradana/go-rest-gin/internal/app"
	"github.com/ricoputrapradana/go-rest-gin/internal/platform/database/dbtest"
)

func newServer(t *testing.T) *httptest.Server {
	t.Helper()
	gin.SetMode(gin.TestMode)
	srv := httptest.NewServer(app.NewRouter(dbtest.NewPool(t)))
	t.Cleanup(srv.Close)
	return srv
}

func request(t *testing.T, srv *httptest.Server, method, path, body string) (int, map[string]any) {
	t.Helper()
	var reader *strings.Reader
	if body == "" {
		reader = strings.NewReader("")
	} else {
		reader = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, srv.URL+path, reader)
	if err != nil {
		t.Fatalf("build request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()

	var decoded map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&decoded)
	return resp.StatusCode, decoded
}

func TestHealthEndpoint(t *testing.T) {
	srv := newServer(t)
	status, body := request(t, srv, http.MethodGet, "/healthz", "")
	if status != http.StatusOK || body["status"] != "ok" {
		t.Fatalf("health = %d %v, want 200 ok", status, body)
	}
}

// The main happy path: an admin stocks a book, a customer buys it, stock
// goes down, and the order is retrievable with snapshotted prices.
func TestBuyingABook_FullJourney(t *testing.T) {
	srv := newServer(t)

	// Admin creates a book with 3 units in stock.
	status, book := request(t, srv, http.MethodPost, "/api/v1/books",
		`{"title":"The Go Programming Language","author":"Donovan & Kernighan","price_cents":3999,"stock":3}`)
	if status != http.StatusCreated {
		t.Fatalf("create book = %d %v, want 201", status, book)
	}
	bookID := book["id"].(string)

	// Customer orders 2 copies.
	status, placed := request(t, srv, http.MethodPost, "/api/v1/orders", fmt.Sprintf(
		`{"customer_email":"alice@example.com","items":[{"book_id":%q,"quantity":2}]}`, bookID))
	if status != http.StatusCreated {
		t.Fatalf("place order = %d %v, want 201", status, placed)
	}
	if got := placed["total_cents"].(float64); got != 7998 {
		t.Errorf("total_cents = %v, want 7998", got)
	}

	// Stock is now 1.
	status, got := request(t, srv, http.MethodGet, "/api/v1/books/"+bookID, "")
	if status != http.StatusOK {
		t.Fatalf("get book = %d, want 200", status)
	}
	if stock := got["stock"].(float64); stock != 1 {
		t.Errorf("stock after order = %v, want 1", stock)
	}

	// The order is retrievable and carries the price snapshot.
	orderID := placed["id"].(string)
	status, fetched := request(t, srv, http.MethodGet, "/api/v1/orders/"+orderID, "")
	if status != http.StatusOK {
		t.Fatalf("get order = %d, want 200", status)
	}
	items := fetched["items"].([]any)
	first := items[0].(map[string]any)
	if first["unit_price_cents"].(float64) != 3999 {
		t.Errorf("snapshot price = %v, want 3999", first["unit_price_cents"])
	}
}

// Overselling is rejected with 409 and does not change stock.
func TestOrderingMoreThanStock_IsRejected(t *testing.T) {
	srv := newServer(t)

	_, book := request(t, srv, http.MethodPost, "/api/v1/books",
		`{"title":"Rare Book","author":"A","price_cents":10000,"stock":1}`)
	bookID := book["id"].(string)

	status, body := request(t, srv, http.MethodPost, "/api/v1/orders", fmt.Sprintf(
		`{"customer_email":"bob@example.com","items":[{"book_id":%q,"quantity":2}]}`, bookID))
	if status != http.StatusConflict {
		t.Fatalf("oversell = %d %v, want 409", status, body)
	}

	_, got := request(t, srv, http.MethodGet, "/api/v1/books/"+bookID, "")
	if stock := got["stock"].(float64); stock != 1 {
		t.Errorf("stock = %v, want unchanged 1", stock)
	}
}

func TestOrderingUnknownBook_Returns404(t *testing.T) {
	srv := newServer(t)
	status, _ := request(t, srv, http.MethodPost, "/api/v1/orders",
		`{"customer_email":"bob@example.com","items":[{"book_id":"3b241101-e2bb-4255-8caf-4136c566a962","quantity":1}]}`)
	if status != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", status)
	}
}
