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
	"time"

	"github.com/gin-gonic/gin"
	"github.com/ricoputrapradana/go-rest-gin/internal/app"
	"github.com/ricoputrapradana/go-rest-gin/internal/auth"
	"github.com/ricoputrapradana/go-rest-gin/internal/platform/database/dbtest"
)

func newServer(t *testing.T) *httptest.Server {
	t.Helper()
	gin.SetMode(gin.TestMode)
	srv := httptest.NewServer(app.NewRouter(dbtest.NewPool(t), auth.Config{
		JWTSecret:       []byte("e2e-test-secret-at-least-32-bytes!!"),
		AccessTokenTTL:  15 * time.Minute,
		RefreshTokenTTL: 7 * 24 * time.Hour,
	}))
	t.Cleanup(srv.Close)
	return srv
}

// request sends a JSON request; token is the Bearer access token, "" for
// unauthenticated calls.
func request(t *testing.T, srv *httptest.Server, method, path, body, token string) (int, map[string]any) {
	t.Helper()
	req, err := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatalf("build request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()

	var decoded map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&decoded)
	return resp.StatusCode, decoded
}

// signUp registers a fresh user and returns a valid access + refresh pair.
func signUp(t *testing.T, srv *httptest.Server, username string) (access, refresh string) {
	t.Helper()
	creds := fmt.Sprintf(`{"username":%q,"password":"s3cret-password"}`, username)
	if status, body := request(t, srv, http.MethodPost, "/api/v1/auth/register", creds, ""); status != http.StatusCreated {
		t.Fatalf("register = %d %v, want 201", status, body)
	}
	status, body := request(t, srv, http.MethodPost, "/api/v1/auth/login", creds, "")
	if status != http.StatusOK {
		t.Fatalf("login = %d %v, want 200", status, body)
	}
	return body["access_token"].(string), body["refresh_token"].(string)
}

func TestHealthEndpoint(t *testing.T) {
	srv := newServer(t)
	status, body := request(t, srv, http.MethodGet, "/healthz", "", "")
	if status != http.StatusOK || body["status"] != "ok" {
		t.Fatalf("health = %d %v, want 200 ok", status, body)
	}
}

// The main happy path: staff stocks a book, a customer buys it, stock
// goes down, and the order is retrievable with snapshotted prices.
func TestBuyingABook_FullJourney(t *testing.T) {
	srv := newServer(t)
	access, _ := signUp(t, srv, "staff")

	// Staff creates a book with 3 units in stock (authenticated write).
	status, book := request(t, srv, http.MethodPost, "/api/v1/books",
		`{"title":"The Go Programming Language","author":"Donovan & Kernighan","price_cents":3999,"stock":3}`, access)
	if status != http.StatusCreated {
		t.Fatalf("create book = %d %v, want 201", status, book)
	}
	bookID := book["id"].(string)

	// Anyone can browse without a token.
	if status, _ := request(t, srv, http.MethodGet, "/api/v1/books", "", ""); status != http.StatusOK {
		t.Fatalf("list books = %d, want 200", status)
	}

	// A logged-in customer orders 2 copies.
	customer, _ := signUp(t, srv, "alice")
	status, placed := request(t, srv, http.MethodPost, "/api/v1/orders", fmt.Sprintf(
		`{"customer_email":"alice@example.com","items":[{"book_id":%q,"quantity":2}]}`, bookID), customer)
	if status != http.StatusCreated {
		t.Fatalf("place order = %d %v, want 201", status, placed)
	}
	if got := placed["total_cents"].(float64); got != 7998 {
		t.Errorf("total_cents = %v, want 7998", got)
	}

	// Stock is now 1.
	_, got := request(t, srv, http.MethodGet, "/api/v1/books/"+bookID, "", "")
	if stock := got["stock"].(float64); stock != 1 {
		t.Errorf("stock after order = %v, want 1", stock)
	}

	// The order is retrievable and carries the price snapshot.
	orderID := placed["id"].(string)
	status, fetched := request(t, srv, http.MethodGet, "/api/v1/orders/"+orderID, "", "")
	if status != http.StatusOK {
		t.Fatalf("get order = %d, want 200", status)
	}
	items := fetched["items"].([]any)
	first := items[0].(map[string]any)
	if first["unit_price_cents"].(float64) != 3999 {
		t.Errorf("snapshot price = %v, want 3999", first["unit_price_cents"])
	}
}

// Writes without a token are rejected before reaching any business logic.
func TestWritesWithoutToken_Return401(t *testing.T) {
	srv := newServer(t)

	status, _ := request(t, srv, http.MethodPost, "/api/v1/books",
		`{"title":"X","author":"Y","price_cents":1,"stock":1}`, "")
	if status != http.StatusUnauthorized {
		t.Fatalf("create book without token = %d, want 401", status)
	}

	status, _ = request(t, srv, http.MethodPost, "/api/v1/orders",
		`{"customer_email":"a@b.c","items":[{"book_id":"3b241101-e2bb-4255-8caf-4136c566a962","quantity":1}]}`, "")
	if status != http.StatusUnauthorized {
		t.Fatalf("place order without token = %d, want 401", status)
	}
}

// The full session lifecycle: login → refresh rotates → logout kills the
// session, while the old access token naturally expires later.
func TestAuthSessionLifecycle(t *testing.T) {
	srv := newServer(t)
	_, refresh := signUp(t, srv, "bob")

	// Refresh: get a new pair; the used refresh token dies (rotation).
	status, pair := request(t, srv, http.MethodPost, "/api/v1/auth/refresh",
		fmt.Sprintf(`{"refresh_token":%q}`, refresh), "")
	if status != http.StatusOK {
		t.Fatalf("refresh = %d %v, want 200", status, pair)
	}
	if status, _ := request(t, srv, http.MethodPost, "/api/v1/auth/refresh",
		fmt.Sprintf(`{"refresh_token":%q}`, refresh), ""); status != http.StatusUnauthorized {
		t.Fatalf("reused refresh token = %d, want 401", status)
	}

	// Logout with the current refresh token.
	newRefresh := pair["refresh_token"].(string)
	status, _ = request(t, srv, http.MethodPost, "/api/v1/auth/logout",
		fmt.Sprintf(`{"refresh_token":%q}`, newRefresh), "")
	if status != http.StatusNoContent {
		t.Fatalf("logout = %d, want 204", status)
	}

	// The session is gone: no more refreshing.
	if status, _ := request(t, srv, http.MethodPost, "/api/v1/auth/refresh",
		fmt.Sprintf(`{"refresh_token":%q}`, newRefresh), ""); status != http.StatusUnauthorized {
		t.Fatalf("refresh after logout = %d, want 401", status)
	}
}

// Overselling is rejected with 409 and does not change stock.
func TestOrderingMoreThanStock_IsRejected(t *testing.T) {
	srv := newServer(t)
	access, _ := signUp(t, srv, "staff")

	_, book := request(t, srv, http.MethodPost, "/api/v1/books",
		`{"title":"Rare Book","author":"A","price_cents":10000,"stock":1}`, access)
	bookID := book["id"].(string)

	status, body := request(t, srv, http.MethodPost, "/api/v1/orders", fmt.Sprintf(
		`{"customer_email":"bob@example.com","items":[{"book_id":%q,"quantity":2}]}`, bookID), access)
	if status != http.StatusConflict {
		t.Fatalf("oversell = %d %v, want 409", status, body)
	}

	_, got := request(t, srv, http.MethodGet, "/api/v1/books/"+bookID, "", "")
	if stock := got["stock"].(float64); stock != 1 {
		t.Errorf("stock = %v, want unchanged 1", stock)
	}
}

func TestOrderingUnknownBook_Returns404(t *testing.T) {
	srv := newServer(t)
	access, _ := signUp(t, srv, "carol")
	status, _ := request(t, srv, http.MethodPost, "/api/v1/orders",
		`{"customer_email":"bob@example.com","items":[{"book_id":"3b241101-e2bb-4255-8caf-4136c566a962","quantity":1}]}`, access)
	if status != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", status)
	}
}
