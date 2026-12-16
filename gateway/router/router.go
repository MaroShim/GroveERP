package router

import (
	"context"
	"net/http"
	"strings"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"

	"grove/gateway/handler"
	"grove/gateway/middleware"
	"grove/gateway/web"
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
	h.Use(middleware.Gzip())
	h.Use(middleware.ErrorHandler())
	h.Use(middleware.AuthMiddleware(cfg.JWTSecret, "/livez", "/readyz", "/api/auth/", "/dashboard", "/swagger", "/static/", "/"))

	// Static Assets (Rule 1: Embedded pure static binaries)
	h.GET("/static/:file", func(_ context.Context, c *app.RequestContext) {
		fileName := c.Param("file")
		data, err := web.GetStaticAsset(fileName)
		if err != nil {
			c.SetStatusCode(http.StatusNotFound)
			c.String(http.StatusNotFound, "404 Not Found")
			return
		}
		switch {
		case strings.HasSuffix(fileName, ".jpg"), strings.HasSuffix(fileName, ".jpeg"):
			c.Header("Content-Type", "image/jpeg")
		case strings.HasSuffix(fileName, ".png"):
			c.Header("Content-Type", "image/png")
		case strings.HasSuffix(fileName, ".webp"):
			c.Header("Content-Type", "image/webp")
		case strings.HasSuffix(fileName, ".svg"):
			c.Header("Content-Type", "image/svg+xml")
		case strings.HasSuffix(fileName, ".css"):
			c.Header("Content-Type", "text/css")
		default:
			c.Header("Content-Type", "application/octet-stream")
		}
		c.Header("Cache-Control", "public, max-age=86400")
		c.SetStatusCode(http.StatusOK)
		c.Response.SetBody(data)
	})

	// Health Endpoints (Skeleton 3)
	h.GET("/livez", handler.Livez)
	h.GET("/readyz", handler.Readyz)

	// Swagger / OpenAPI 3.0 Documentation
	swaggerHandler := handler.NewSwaggerHandler()
	h.GET("/swagger", swaggerHandler.ServeSwaggerUI)
	h.GET("/swagger/index.html", swaggerHandler.ServeSwaggerUI)
	h.GET("/swagger/doc.json", swaggerHandler.ServeOpenAPISpec)

	// Web Dashboard (Rule 11: Pure HTML + htmx)
	var dashHandler *handler.DashboardHandler
	if dh, err := handler.NewDashboardHandler(b,
		handler.WithDashboardDLQManager(cfg.DLQManager),
		handler.WithDashboardCache(cfg.Cache),
	); err == nil {
		dashHandler = dh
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
		h.POST("/dashboard/inventory/:id/restock", dashHandler.RestockItem)
		h.GET("/dashboard/ledger", dashHandler.GetLedger)
		h.GET("/dashboard/customers", dashHandler.GetCustomers)
		h.POST("/dashboard/customers", dashHandler.CreateCustomer)

		// Dashboard Search, Grid, and Document Export/Import
		h.GET("/dashboard/search-kpi", dashHandler.SearchAndKPI)
		h.POST("/dashboard/grid/recalculate", dashHandler.GridRecalculate)
		h.GET("/dashboard/orders/export.csv", dashHandler.ExportOrdersCSV)
		h.GET("/dashboard/orders/:id/pdf", dashHandler.DownloadOrderPDF)
		h.GET("/dashboard/payroll/payslips/:id/pdf", dashHandler.DownloadPayslipPDF)
		h.GET("/dashboard/finance/statements/pdf", dashHandler.DownloadFinancialStatementsPDF)
		h.POST("/dashboard/products/import", dashHandler.ImportProductsCSV)

		// Dashboard Views (htmx LNB partial swap)
		h.GET("/dashboard/views/overview", dashHandler.GetViewOverview)
		h.GET("/dashboard/views/crm", dashHandler.GetViewCRM)
		h.GET("/dashboard/views/logistics", dashHandler.GetViewLogistics)
		h.GET("/dashboard/views/finance", dashHandler.GetViewFinance)
		h.GET("/dashboard/views/hrm", dashHandler.GetViewHRM)
		h.GET("/dashboard/views/events", dashHandler.GetViewEvents)
		h.GET("/dashboard/views/procurement", dashHandler.GetViewProcurement)
		h.GET("/dashboard/views/payroll", dashHandler.GetViewPayroll)

		// Dashboard Procurement Actions
		h.POST("/dashboard/procurement/vendors", dashHandler.CreateVendor)
		h.POST("/dashboard/procurement/orders", dashHandler.CreatePurchaseOrder)
		h.POST("/dashboard/procurement/orders/:id/approve", dashHandler.ApprovePurchaseOrder)
		h.POST("/dashboard/procurement/orders/:id/receive", dashHandler.ReceiveGoods)

		// Dashboard Payroll Actions
		h.POST("/dashboard/payroll/structures", dashHandler.CreateSalaryStructure)
		h.POST("/dashboard/payroll/runs", dashHandler.CreatePayrollRun)
		h.POST("/dashboard/payroll/runs/:id/approve", dashHandler.ApprovePayrollRun)

		// Dashboard Finance Actions
		h.POST("/dashboard/finance/accounts", dashHandler.CreateAccount)
		h.POST("/dashboard/finance/receipts", dashHandler.RecordPaymentReceipt)
		h.POST("/dashboard/finance/payments", dashHandler.RecordVendorPayment)
		h.POST("/dashboard/finance/expenses", dashHandler.SubmitExpenseClaim)
		h.POST("/dashboard/finance/expenses/:id/approve", dashHandler.ApproveExpenseClaim)

		// Dashboard HRM Actions
		h.POST("/dashboard/hrm/departments", dashHandler.CreateDepartment)
		h.POST("/dashboard/hrm/employees", dashHandler.CreateEmployee)
		h.POST("/dashboard/hrm/attendance", dashHandler.RecordAttendance)
		h.POST("/dashboard/hrm/leave/calc", dashHandler.CalculateAnnualLeaveUI)
		h.POST("/dashboard/hrm/overtime/calc", dashHandler.CalculateOvertimeUI)
		h.POST("/dashboard/payroll/severance/calc", dashHandler.CalculateSeveranceUI)

		// Dashboard Language & Notifications
		h.GET("/dashboard/lang", dashHandler.SetLang)
		h.POST("/dashboard/lang", dashHandler.SetLang)
		h.GET("/dashboard/notifications", dashHandler.GetNotificationsPartial)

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

	// Handlers & Core API Group
	api := h.Group("/api")
	{
		// Auth (Public via /api/auth/ prefix exemption)
		api.POST("/auth/token", authHandler.IssueToken)
		api.POST("/auth/login", authHandler.Login)
		api.POST("/auth/logout", authHandler.Logout)

		// Events & Dead Letter Queue (DLQ) Management
		api.GET("/events/dlq", dlqHandler.ListDLQ)
		api.GET("/events/dlq/:id", dlqHandler.GetDLQ)
		api.POST("/events/dlq/:id/replay", middleware.RequireRole(auth.RoleOperator), dlqHandler.ReplayDLQ)
		api.DELETE("/events/dlq", middleware.RequireRole(auth.RoleAdmin), dlqHandler.PurgeDLQ)

		// System Notifications
		if dashHandler != nil {
			api.GET("/notifications", dashHandler.GetNotifications)
		}
	}
}
