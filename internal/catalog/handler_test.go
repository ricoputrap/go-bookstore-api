package catalog_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/ricoputrapradana/go-rest-gin/internal/catalog"
)

// newTestRouter wires a real gin router and real service to the in-memory
// fake repo, so these tests exercise the full HTTP → handler → service path
// without a database.
// allowAll stands in for the auth middleware: handler tests verify HTTP
// behavior, not authentication (the auth module tests that).
func allowAll(c *gin.Context) { c.Next() }

func newTestRouter(t *testing.T) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	svc := catalog.NewService(newFakeRepo())
	catalog.RegisterRoutes(r.Group("/api/v1"), svc, allowAll)
	return r
}

// Writes must pass through the provided auth middleware; reads must not.
func TestRoutes_OnlyWritesAreGuarded(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	svc := catalog.NewService(newFakeRepo())
	deny := func(c *gin.Context) { c.AbortWithStatus(http.StatusUnauthorized) }
	catalog.RegisterRoutes(r.Group("/api/v1"), svc, deny)

	if w := do(t, r, http.MethodPost, "/api/v1/books", `{}`); w.Code != http.StatusUnauthorized {
		t.Errorf("POST /books with denying guard = %d, want 401", w.Code)
	}
	if w := do(t, r, http.MethodGet, "/api/v1/books", ""); w.Code != http.StatusOK {
		t.Errorf("GET /books with denying guard = %d, want 200 (reads are public)", w.Code)
	}
}

func do(t *testing.T, r *gin.Engine, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	var req *http.Request
	if body == "" {
		req = httptest.NewRequest(method, path, nil)
	} else {
		req = httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestPOSTBooks_Valid_Returns201WithBook(t *testing.T) {
	r := newTestRouter(t)

	w := do(t, r, http.MethodPost, "/api/v1/books",
		`{"title":"The Go Programming Language","author":"Donovan & Kernighan","price_cents":3999,"stock":10}`)

	if w.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201; body: %s", w.Code, w.Body.String())
	}
	var got struct {
		ID         string `json:"id"`
		Title      string `json:"title"`
		PriceCents int64  `json:"price_cents"`
		Stock      int    `json:"stock"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("invalid JSON response: %v", err)
	}
	if got.ID == "" || got.Title != "The Go Programming Language" || got.PriceCents != 3999 {
		t.Errorf("unexpected body: %+v", got)
	}
}

func TestPOSTBooks_Invalid_Returns400WithError(t *testing.T) {
	r := newTestRouter(t)

	w := do(t, r, http.MethodPost, "/api/v1/books",
		`{"title":"","author":"A","price_cents":100,"stock":1}`)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body: %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "error") {
		t.Errorf("body should contain error field: %s", w.Body.String())
	}
}

func TestPOSTBooks_MalformedJSON_Returns400(t *testing.T) {
	r := newTestRouter(t)
	w := do(t, r, http.MethodPost, "/api/v1/books", `{not json`)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", w.Code)
	}
}

func TestGETBook_Missing_Returns404(t *testing.T) {
	r := newTestRouter(t)
	w := do(t, r, http.MethodGet, "/api/v1/books/no-such-id", "")
	if w.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", w.Code)
	}
}

func TestGETBooks_ReturnsCreatedBooks(t *testing.T) {
	r := newTestRouter(t)
	do(t, r, http.MethodPost, "/api/v1/books", `{"title":"A","author":"X","price_cents":100,"stock":1}`)
	do(t, r, http.MethodPost, "/api/v1/books", `{"title":"B","author":"Y","price_cents":200,"stock":2}`)

	w := do(t, r, http.MethodGet, "/api/v1/books", "")

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	var got []map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("invalid JSON response: %v", err)
	}
	if len(got) != 2 {
		t.Errorf("len = %d, want 2", len(got))
	}
}
