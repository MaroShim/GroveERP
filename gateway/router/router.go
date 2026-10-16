package router

import (
	"context"
	"net/http"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"

	"grove/gateway/handler"
	"grove/gateway/middleware"
	"grove/internal/bridge"
	"grove/services/auth"
)

const DefaultDevJWTSecret = "grove-secret-jwt-key-for-auth-32b"

// RegisterRoutes sets up all middlewares and routes on the Hertz engine.
func RegisterRoutes(h *server.Hertz, b bridge.BridgeRegistry) {
	RegisterRoutesWithAuth(h, b, DefaultDevJWTSecret)
}

// RegisterRoutesWithAuth sets up routes with explicit JWT authentication config.
func RegisterRoutesWithAuth(h *server.Hertz, b bridge.BridgeRegistry, jwtSecret string) {
	authHandler := handler.NewAuthHandler(jwtSecret)

	// Global Middlewares
	h.Use(middleware.RequestID())
	h.Use(middleware.Tracer())
	h.Use(middleware.ErrorHandler())
	h.Use(middleware.AuthMiddleware(jwtSecret, "/livez", "/readyz", "/api/auth/", "/dashboard", "/swagger", "/"))

	// Health Endpoints (Skeleton 3)
	h.GET("/livez", handler.Livez)
	h.GET("/readyz", handler.Readyz)

	// Swagger / OpenAPI 3.0 Documentation
	swaggerHandler := handler.NewSwaggerHandler()
	h.GET("/swagger", swaggerHandler.ServeSwaggerUI)
	h.GET("/swagger/index.html", swaggerHandler.ServeSwaggerUI)
	h.GET("/swagger/doc.json", swaggerHandler.ServeOpenAPISpec)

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
		h.POST("/dashboard/orders/:id/cancel", dashHandler.CancelOrder)
		h.GET("/dashboard/inventory", dashHandler.GetInventory)
		h.GET("/dashboard/ledger", dashHandler.GetLedger)


		// Dashboard Auth Modal & Actions
		h.GET("/dashboard/auth/modal", authHandler.GetAuthModal)
		h.GET("/dashboard/auth/status", authHandler.GetAuthStatus)
		h.POST("/dashboard/auth/login", authHandler.Login)
		h.POST("/dashboard/auth/logout", authHandler.Logout)
	}

	// Handlers
	prodHandler := handler.NewProductHandler(b.Product())
	orderHandler := handler.NewOrderHandler(b)

	// API Group
	api := h.Group("/api")
	{
		// Auth (Public via /api/auth/ prefix exemption)
		api.POST("/auth/token", authHandler.IssueToken)
		api.POST("/auth/login", authHandler.Login)
		api.POST("/auth/logout", authHandler.Logout)

		// Products (GET is accessible by all authenticated roles; POST requires Operator or Admin)
		api.GET("/products", prodHandler.ListProducts)
		api.GET("/products/:id", prodHandler.GetProduct)
		api.POST("/products", middleware.RequireRole(auth.RoleOperator), prodHandler.CreateProduct)

		// Orders (Backbone First - POST requires Operator or Admin)
		api.POST("/orders", middleware.RequireRole(auth.RoleOperator), orderHandler.CreateOrder)
		api.GET("/orders/:id", orderHandler.GetOrder)
		api.POST("/orders/:id/cancel", middleware.RequireRole(auth.RoleOperator), orderHandler.CancelOrder)
	}
}
