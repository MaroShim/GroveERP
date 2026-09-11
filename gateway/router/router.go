package router

import (
	"github.com/cloudwego/hertz/pkg/app/server"

	"grove/gateway/handler"
	"grove/gateway/middleware"
	"grove/internal/bridge"
)

// RegisterRoutes sets up all middlewares and routes on the Hertz engine.
func RegisterRoutes(h *server.Hertz, b bridge.BridgeRegistry) {
	// Global Middlewares
	h.Use(middleware.RequestID())
	h.Use(middleware.ErrorHandler())

	// Health Endpoints (Skeleton 3)
	h.GET("/livez", handler.Livez)
	h.GET("/readyz", handler.Readyz)

	// Handlers
	prodHandler := handler.NewProductHandler(b.Product())
	orderHandler := handler.NewOrderHandler(b)

	// API Group
	api := h.Group("/api")
	{
		// Products
		api.GET("/products", prodHandler.ListProducts)
		api.GET("/products/:id", prodHandler.GetProduct)
		api.POST("/products", prodHandler.CreateProduct)

		// Orders (Backbone First)
		api.POST("/orders", orderHandler.CreateOrder)
		api.GET("/orders/:id", orderHandler.GetOrder)
	}
}
