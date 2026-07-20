package order_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/ricoputrapradana/go-rest-gin/internal/order"
)

func allowAll(c *gin.Context) { c.Next() }

func newTestRouter(t *testing.T) (*gin.Engine, *fakeCatalog) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	cat := newFakeCatalog()
	svc := order.NewService(newFakeRepo(), cat)
	order.RegisterRoutes(r.Group("/api/v1"), svc, allowAll)
	return r, cat
}

func TestRoutes_OnlyWritesAreGuarded(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	svc := order.NewService(newFakeRepo(), newFakeCatalog())
	deny := func(c *gin.Context) { c.AbortWithStatus(http.StatusUnauthorized) }
	order.RegisterRoutes(r.Group("/api/v1"), svc, deny)

	if w := do(t, r, http.MethodPost, "/api/v1/orders", `{}`); w.Code != http.StatusUnauthorized {
		t.Errorf("POST /orders with denying guard = %d, want 401", w.Code)
	}
	if w := do(t, r, http.MethodGet, "/api/v1/orders/some-id", ""); w.Code == http.StatusUnauthorized {
		t.Errorf("GET /orders/:id must not be guarded, got 401")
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

func TestPOSTOrders_Valid_Returns201WithTotals(t *testing.T) {
	r, cat := newTestRouter(t)
	cat.addBook("book-1", "T", 3999, 10)

	w := do(t, r, http.MethodPost, "/api/v1/orders",
		`{"customer_email":"alice@example.com","items":[{"book_id":"book-1","quantity":2}]}`)

	if w.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201; body: %s", w.Code, w.Body.String())
	}
	var got struct {
		ID         string `json:"id"`
		TotalCents int64  `json:"total_cents"`
		Status     string `json:"status"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("invalid JSON response: %v", err)
	}
	if got.TotalCents != 7998 || got.Status != "confirmed" || got.ID == "" {
		t.Errorf("unexpected body: %+v", got)
	}
}

func TestPOSTOrders_UnknownBook_Returns404(t *testing.T) {
	r, _ := newTestRouter(t)
	w := do(t, r, http.MethodPost, "/api/v1/orders",
		`{"customer_email":"a@b.c","items":[{"book_id":"ghost","quantity":1}]}`)
	if w.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404; body: %s", w.Code, w.Body.String())
	}
}

func TestPOSTOrders_InsufficientStock_Returns409(t *testing.T) {
	r, cat := newTestRouter(t)
	cat.addBook("book-1", "T", 1000, 1)

	w := do(t, r, http.MethodPost, "/api/v1/orders",
		`{"customer_email":"a@b.c","items":[{"book_id":"book-1","quantity":5}]}`)

	if w.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409; body: %s", w.Code, w.Body.String())
	}
}

func TestPOSTOrders_NoItems_Returns400(t *testing.T) {
	r, _ := newTestRouter(t)
	w := do(t, r, http.MethodPost, "/api/v1/orders", `{"customer_email":"a@b.c","items":[]}`)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", w.Code)
	}
}

func TestGETOrder_Missing_Returns404(t *testing.T) {
	r, _ := newTestRouter(t)
	w := do(t, r, http.MethodGet, "/api/v1/orders/no-such-id", "")
	if w.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", w.Code)
	}
}
