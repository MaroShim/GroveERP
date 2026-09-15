package router

import (
	"context"
	"net/http"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"

	"grove/gateway/handler"
	"grove/gateway/middleware"
	"grove/internal/bridge"
)

const DefaultDevJWTSecret = "grove-secret-jwt-key-for-auth-32b"

// RegisterRoutes sets up all middlewares and routes on the Hertz engine.
func RegisterRoutes(h *server.Hertz, b bridge.BridgeRegistry) {
	RegisterRoutesWithAuth(h, b, DefaultDevJWTSecret)
}

// RegisterRoutesWithAuth sets up routes with explicit JWT authentication config.
func RegisterRoutesWithAuth(h *server.Hertz, b bridge.BridgeRegistry, jwtSecret string) {
	// Global Middlewares
	h.Use(middleware.RequestID())
	h.Use(middleware.Tracer())
	h.Use(middleware.ErrorHandler())
	h.Use(middleware.AuthMiddleware(jwtSecret, "/livez", "/readyz", "/api/auth/token", "/dashboard", "/"))

	// Health Endpoints (Skeleton 3)
	h.GET("/livez", handler.Livez)
	h.GET("/readyz", handler.Readyz)

	// Web Dashboard (Rule 11: Pure HTML + htmx)
	if dashHandler, err := handler.NewDashboardHandler(b); err == nil {
		h.GET("/", func(_ context.Context, c *app.RequestContext) {
			c.Redirect(http.StatusFound, []byte("/dashboard"))
		})
		h.GET("/dashboard", dashHandler.Index)
		h.GET("/dashboard/status", dashHandler.GetStatus)
		h.GET("/dashboard/products", dashHandler.GetProducts)
		h.POST("/dashboard/products", dashHandler.CreateProduct)
		h.GET("/dashboard/orders", dashHandler.GetOrders)
		h.POST("/dashboard/orders", dashHandler.CreateOrder)
	}

	// Handlers
	prodHandler := handler.NewProductHandler(b.Product())
	orderHandler := handler.NewOrderHandler(b)
	authHandler := handler.NewAuthHandler(jwtSecret)

	// API Group
	api := h.Group("/api")
	{
		// Auth
		api.POST("/auth/token", authHandler.IssueToken)

		// Products
		api.GET("/products", prodHandler.ListProducts)
		api.GET("/products/:id", prodHandler.GetProduct)
		api.POST("/products", prodHandler.CreateProduct)

		// Orders (Backbone First)
		api.POST("/orders", orderHandler.CreateOrder)
		api.GET("/orders/:id", orderHandler.GetOrder)
	}
}
