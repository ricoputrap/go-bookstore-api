package order

import (
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
)

type handler struct {
	svc *Service
}

// RegisterRoutes mounts the order endpoints on the given route group.
// requireAuth guards order placement; reads stay public.
func RegisterRoutes(rg *gin.RouterGroup, svc *Service, requireAuth gin.HandlerFunc) {
	h := handler{svc: svc}
	rg.POST("/orders", requireAuth, h.placeOrder)
	rg.GET("/orders/:id", h.getOrder)
}

type placeOrderRequest struct {
	CustomerEmail string             `json:"customer_email"`
	Items         []orderItemRequest `json:"items"`
}

type orderItemRequest struct {
	BookID   string `json:"book_id"`
	Quantity int    `json:"quantity"`
}

type orderResponse struct {
	ID            string              `json:"id"`
	CustomerEmail string              `json:"customer_email"`
	Items         []orderItemResponse `json:"items"`
	TotalCents    int64               `json:"total_cents"`
	Status        string              `json:"status"`
	CreatedAt     time.Time           `json:"created_at"`
}

type orderItemResponse struct {
	BookID         string `json:"book_id"`
	Title          string `json:"title"`
	Quantity       int    `json:"quantity"`
	UnitPriceCents int64  `json:"unit_price_cents"`
}

func toOrderResponse(o Order) orderResponse {
	items := make([]orderItemResponse, 0, len(o.Items))
	for _, it := range o.Items {
		items = append(items, orderItemResponse{
			BookID:         it.BookID,
			Title:          it.Title,
			Quantity:       it.Quantity,
			UnitPriceCents: it.UnitPriceCents,
		})
	}
	return orderResponse{
		ID:            o.ID,
		CustomerEmail: o.CustomerEmail,
		Items:         items,
		TotalCents:    o.TotalCents,
		Status:        string(o.Status),
		CreatedAt:     o.CreatedAt,
	}
}

func (h handler) placeOrder(c *gin.Context) {
	var req placeOrderRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid JSON body"})
		return
	}

	in := PlaceOrderInput{CustomerEmail: req.CustomerEmail}
	for _, it := range req.Items {
		in.Items = append(in.Items, ItemInput{BookID: it.BookID, Quantity: it.Quantity})
	}

	o, err := h.svc.PlaceOrder(c.Request.Context(), in)
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusCreated, toOrderResponse(o))
}

func (h handler) getOrder(c *gin.Context) {
	o, err := h.svc.GetOrder(c.Request.Context(), c.Param("id"))
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, toOrderResponse(o))
}

func respondError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, ErrValidation):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
	case errors.Is(err, ErrNotFound), errors.Is(err, ErrBookNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
	case errors.Is(err, ErrInsufficientStock):
		// 409 Conflict: the request was well-formed but conflicts with
		// current state (stock level). Retryable by the client.
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
	default:
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
	}
}
