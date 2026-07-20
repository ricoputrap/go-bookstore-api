package catalog

import (
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
)

// handler translates HTTP to service calls and service errors to HTTP
// status codes. It contains no business logic.
type handler struct {
	svc *Service
}

// RegisterRoutes mounts the catalog endpoints on the given route group.
// This is the only HTTP surface of the module. requireAuth guards the
// write endpoints; reads stay public. The middleware is injected rather
// than imported so this module stays independent of the auth module.
func RegisterRoutes(rg *gin.RouterGroup, svc *Service, requireAuth gin.HandlerFunc) {
	h := handler{svc: svc}
	rg.POST("/books", requireAuth, h.createBook)
	rg.GET("/books", h.listBooks)
	rg.GET("/books/:id", h.getBook)
}

// bookResponse is the JSON representation of a Book. Keeping it separate
// from the domain struct lets the API evolve independently of the domain.
type bookResponse struct {
	ID         string    `json:"id"`
	Title      string    `json:"title"`
	Author     string    `json:"author"`
	PriceCents int64     `json:"price_cents"`
	Stock      int       `json:"stock"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

func toBookResponse(b Book) bookResponse {
	return bookResponse{
		ID:         b.ID,
		Title:      b.Title,
		Author:     b.Author,
		PriceCents: b.PriceCents,
		Stock:      b.Stock,
		CreatedAt:  b.CreatedAt,
		UpdatedAt:  b.UpdatedAt,
	}
}

type createBookRequest struct {
	Title      string `json:"title"`
	Author     string `json:"author"`
	PriceCents int64  `json:"price_cents"`
	Stock      int    `json:"stock"`
}

func (h handler) createBook(c *gin.Context) {
	var req createBookRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid JSON body"})
		return
	}

	book, err := h.svc.CreateBook(c.Request.Context(), CreateBookInput{
		Title:      req.Title,
		Author:     req.Author,
		PriceCents: req.PriceCents,
		Stock:      req.Stock,
	})
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusCreated, toBookResponse(book))
}

func (h handler) getBook(c *gin.Context) {
	book, err := h.svc.GetBook(c.Request.Context(), c.Param("id"))
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, toBookResponse(book))
}

func (h handler) listBooks(c *gin.Context) {
	books, err := h.svc.ListBooks(c.Request.Context())
	if err != nil {
		respondError(c, err)
		return
	}
	out := make([]bookResponse, 0, len(books))
	for _, b := range books {
		out = append(out, toBookResponse(b))
	}
	c.JSON(http.StatusOK, out)
}

// respondError maps the module's sentinel errors to HTTP status codes.
// Unknown errors become 500 without leaking internals to the client.
func respondError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, ErrValidation):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
	case errors.Is(err, ErrNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
	default:
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
	}
}
