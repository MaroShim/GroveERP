package router

import (
	"context"
	"net/http"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"

	"grove/gateway/handler"
	"grove/gateway/middleware"
	"grove/internal/bridge"
	"grove/internal/cache"
	"grove/internal/event"
	"grove/services/auth"
)

const DefaultDevJWTSecret = "grove-secret-jwt-key-for-auth-32b"

// RouterConfig contains runtime options for the Hertz API gateway router.
type RouterConfig struct {
	JWTSecret  string
	DLQManager event.DLQManager
	Cache      cache.Cache
}

// RegisterRoutes sets up all middlewares and routes on the Hertz engine.
func RegisterRoutes(h *server.Hertz, b bridge.BridgeRegistry) {
	RegisterRoutesWithConfig(h, b, RouterConfig{
		JWTSecret:  DefaultDevJWTSecret,
		DLQManager: event.NewMemoryDLQManager(),
	})
}

// RegisterRoutesWithAuth sets up routes with explicit JWT authentication config.
func RegisterRoutesWithAuth(h *server.Hertz, b bridge.BridgeRegistry, jwtSecret string) {
	RegisterRoutesWithConfig(h, b, RouterConfig{
		JWTSecret:  jwtSecret,
		DLQManager: event.NewMemoryDLQManager(),
	})
}

// RegisterRoutesWithConfig sets up all middlewares, API, and dashboard routes with full configuration.
func RegisterRoutesWithConfig(h *server.Hertz, b bridge.BridgeRegistry, cfg RouterConfig) {
	if cfg.JWTSecret == "" {
		cfg.JWTSecret = DefaultDevJWTSecret
	}
	if cfg.DLQManager == nil {
		cfg.DLQManager = event.NewMemoryDLQManager()
	}

	authHandler := handler.NewAuthHandler(cfg.JWTSecret)
	dlqHandler := handler.NewEventDLQHandler(cfg.DLQManager)

	// Global Middlewares
	h.Use(middleware.RequestID())
	h.Use(middleware.Tracer())
	h.Use(middleware.ErrorHandler())
	h.Use(middleware.AuthMiddleware(cfg.JWTSecret, "/livez", "/readyz", "/api/auth/", "/dashboard", "/swagger", "/"))

	// Health Endpoints (Skeleton 3)
	h.GET("/livez", handler.Livez)
	h.GET("/readyz", handler.Readyz)

	// Swagger / OpenAPI 3.0 Documentation
	swaggerHandler := handler.NewSwaggerHandler()
	h.GET("/swagger", swaggerHandler.ServeSwaggerUI)
	h.GET("/swagger/index.html", swaggerHandler.ServeSwaggerUI)
	h.GET("/swagger/doc.json", swaggerHandler.ServeOpenAPISpec)

	// Web Dashboard (Rule 11: Pure HTML + htmx)
	if dashHandler, err := handler.NewDashboardHandler(b,
		handler.WithDashboardDLQManager(cfg.DLQManager),
		handler.WithDashboardCache(cfg.Cache),
	); err == nil {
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

		// Dashboard DLQ Management
		h.GET("/dashboard/events/dlq", dashHandler.GetDLQTable)
		h.GET("/dashboard/events/dlq/badge", dashHandler.GetDLQBadge)
		h.POST("/dashboard/events/dlq/:id/replay", dashHandler.ReplayDLQ)
		h.POST("/dashboard/events/dlq/purge", dashHandler.PurgeDLQ)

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

		// Events & Dead Letter Queue (DLQ) Management
		api.GET("/events/dlq", dlqHandler.ListDLQ)
		api.GET("/events/dlq/:id", dlqHandler.GetDLQ)
		api.POST("/events/dlq/:id/replay", middleware.RequireRole(auth.RoleOperator), dlqHandler.ReplayDLQ)
		api.DELETE("/events/dlq", middleware.RequireRole(auth.RoleAdmin), dlqHandler.PurgeDLQ)
	}
}
