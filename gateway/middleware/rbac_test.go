package middleware

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/common/ut"
	"github.com/cloudwego/hertz/pkg/protocol/consts"

	"grove/services/auth"
)

func TestAuthMiddlewareAndRequireRole(t *testing.T) {
	secret := "test-secret-key-32-chars-long-abc"

	adminToken, _ := auth.GenerateToken("usr_admin", "admin@grove.io", auth.RoleAdmin, secret, time.Hour)
	operatorToken, _ := auth.GenerateToken("usr_op", "op@grove.io", auth.RoleOperator, secret, time.Hour)
	viewerToken, _ := auth.GenerateToken("usr_view", "view@grove.io", auth.RoleViewer, secret, time.Hour)

	h := server.Default(server.WithHostPorts(":0"))
	h.Use(ErrorHandler())
	h.Use(AuthMiddleware(secret, "/public", "/exempt"))

	// Public route
	h.GET("/public", func(ctx context.Context, c *app.RequestContext) {
		user := GetCurrentUser(ctx)
		if user != nil {
			c.String(consts.StatusOK, "hello "+user.Email)
		} else {
			c.String(consts.StatusOK, "hello guest")
		}
	})

	// Authenticated generic route
	h.GET("/protected", func(ctx context.Context, c *app.RequestContext) {
		user := GetCurrentUser(ctx)
		c.String(consts.StatusOK, "authenticated as "+user.UserID)
	})

	// Operator or Admin only route
	h.POST("/operator-only", RequireRole(auth.RoleOperator), func(ctx context.Context, c *app.RequestContext) {
		c.String(consts.StatusOK, "operator action done")
	})

	// Admin only route
	h.POST("/admin-only", RequireRole(auth.RoleAdmin), func(ctx context.Context, c *app.RequestContext) {
		c.String(consts.StatusOK, "admin action done")
	})

	// 1. Public route without credentials -> 200 OK (guest)
	w := ut.PerformRequest(h.Engine, http.MethodGet, "/public", nil)
	if w.Code != http.StatusOK || w.Body.String() != "hello guest" {
		t.Errorf("public guest expected 200 hello guest, got %d %s", w.Code, w.Body.String())
	}

	// 2. Public route with Cookie credentials -> 200 OK (with user)
	w = ut.PerformRequest(h.Engine, http.MethodGet, "/public", nil,
		ut.Header{Key: "Cookie", Value: CookieTokenName + "=" + adminToken})
	if w.Code != http.StatusOK || w.Body.String() != "hello admin@grove.io" {
		t.Errorf("public with cookie expected 200 hello admin@grove.io, got %d %s", w.Code, w.Body.String())
	}

	// 3. Protected route without credentials -> 401 Unauthorized
	w = ut.PerformRequest(h.Engine, http.MethodGet, "/protected", nil)
	if w.Code != http.StatusUnauthorized {
		t.Errorf("protected without credentials expected 401, got %d", w.Code)
	}

	// 4. Protected route with Bearer header -> 200 OK
	w = ut.PerformRequest(h.Engine, http.MethodGet, "/protected", nil,
		ut.Header{Key: "Authorization", Value: "Bearer " + viewerToken})
	if w.Code != http.StatusOK || w.Body.String() != "authenticated as usr_view" {
		t.Errorf("protected with header expected 200 authenticated as usr_view, got %d %s", w.Code, w.Body.String())
	}

	// 5. Operator-only route with Viewer token -> 403 Forbidden
	w = ut.PerformRequest(h.Engine, http.MethodPost, "/operator-only", nil,
		ut.Header{Key: "Authorization", Value: "Bearer " + viewerToken})
	if w.Code != http.StatusForbidden {
		t.Errorf("operator-only with viewer token expected 403, got %d", w.Code)
	}

	// 6. Operator-only route with Operator token -> 200 OK
	w = ut.PerformRequest(h.Engine, http.MethodPost, "/operator-only", nil,
		ut.Header{Key: "Authorization", Value: "Bearer " + operatorToken})
	if w.Code != http.StatusOK {
		t.Errorf("operator-only with operator token expected 200, got %d", w.Code)
	}

	// 7. Admin-only route with Operator token -> 403 Forbidden
	w = ut.PerformRequest(h.Engine, http.MethodPost, "/admin-only", nil,
		ut.Header{Key: "Authorization", Value: "Bearer " + operatorToken})
	if w.Code != http.StatusForbidden {
		t.Errorf("admin-only with operator token expected 403, got %d", w.Code)
	}

	// 8. Admin-only route with Admin token -> 200 OK
	w = ut.PerformRequest(h.Engine, http.MethodPost, "/admin-only", nil,
		ut.Header{Key: "Authorization", Value: "Bearer " + adminToken})
	if w.Code != http.StatusOK {
		t.Errorf("admin-only with admin token expected 200, got %d", w.Code)
	}
}

func TestRequirePermission(t *testing.T) {
	secret := "test-secret-key-32-chars-long-abc"

	adminToken, _ := auth.GenerateToken("usr_admin", "admin@grove.io", auth.RoleAdmin, secret, time.Hour)
	opToken, _ := auth.GenerateToken("usr_op", "op@grove.io", auth.RoleOperator, secret, time.Hour)
	viewerToken, _ := auth.GenerateToken("usr_view", "view@grove.io", auth.RoleViewer, secret, time.Hour)

	h := server.Default(server.WithHostPorts(":0"))
	h.Use(ErrorHandler())
	h.Use(AuthMiddleware(secret))

	h.POST("/order/cancel", RequirePermission(auth.PermOrderCancel), func(ctx context.Context, c *app.RequestContext) {
		c.String(consts.StatusOK, "order cancelled")
	})

	h.POST("/order/create", RequirePermission(auth.PermOrderCreate), func(ctx context.Context, c *app.RequestContext) {
		c.String(consts.StatusOK, "order created")
	})

	// 1. Viewer trying to create order -> 403
	w := ut.PerformRequest(h.Engine, http.MethodPost, "/order/create", nil,
		ut.Header{Key: "Authorization", Value: "Bearer " + viewerToken})
	if w.Code != http.StatusForbidden {
		t.Errorf("expected 403 for viewer creating order, got %d", w.Code)
	}

	// 2. Operator creating order -> 200 OK
	w = ut.PerformRequest(h.Engine, http.MethodPost, "/order/create", nil,
		ut.Header{Key: "Authorization", Value: "Bearer " + opToken})
	if w.Code != http.StatusOK {
		t.Errorf("expected 200 for operator creating order, got %d", w.Code)
	}

	// 3. Operator trying to cancel order -> 403 (high-risk requires admin)
	w = ut.PerformRequest(h.Engine, http.MethodPost, "/order/cancel", nil,
		ut.Header{Key: "Authorization", Value: "Bearer " + opToken})
	if w.Code != http.StatusForbidden {
		t.Errorf("expected 403 for operator cancelling order, got %d", w.Code)
	}

	// 4. Admin cancelling order -> 200 OK
	w = ut.PerformRequest(h.Engine, http.MethodPost, "/order/cancel", nil,
		ut.Header{Key: "Authorization", Value: "Bearer " + adminToken})
	if w.Code != http.StatusOK {
		t.Errorf("expected 200 for admin cancelling order, got %d", w.Code)
	}
}
