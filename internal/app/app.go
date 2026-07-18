// Package app is the composition root: the one place that knows about
// every module and wires them together. Modules never import each other's
// constructors — they meet here.
package app

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/ricoputrapradana/go-rest-gin/internal/catalog"
	"github.com/ricoputrapradana/go-rest-gin/internal/order"
)

// NewRouter assembles the full HTTP application on top of a database pool.
// Both cmd/api (production) and the e2e tests use this, so e2e tests
// exercise exactly the wiring that ships.
func NewRouter(pool *pgxpool.Pool) *gin.Engine {
	// Wire each module: Postgres repository → service.
	catalogSvc := catalog.NewService(catalog.NewPGRepository(pool))

	// The order module gets its catalog dependency through the gateway
	// adapter — the only inter-module edge in the system.
	orderSvc := order.NewService(
		order.NewPGRepository(pool),
		order.NewCatalogGateway(catalogSvc),
	)

	r := gin.New()
	r.Use(gin.Logger(), gin.Recovery())

	r.GET("/healthz", func(c *gin.Context) {
		if err := pool.Ping(c.Request.Context()); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"status": "down", "error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})

	api := r.Group("/api/v1")
	catalog.RegisterRoutes(api, catalogSvc)
	order.RegisterRoutes(api, orderSvc)
	return r
}
