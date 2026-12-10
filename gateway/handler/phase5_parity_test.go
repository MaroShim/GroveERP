package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/common/ut"

	"grove/gateway/middleware"
	"grove/internal/hermetic"
	"grove/services/auth"
)

// Scenario 20 (UI / API Parity): htmx Partial Rendering, RBAC & Idempotency-Key E2E
func TestPhase5_Scenario20_HTMXRBACAndIdempotencyParity(t *testing.T) {
	ctx := context.Background()
	harness, err := hermetic.NewHarness()
	if err != nil {
		t.Fatalf("NewHarness failed: %v", err)
	}
	if err := harness.SeedDemoData(ctx); err != nil {
		t.Fatalf("SeedDemoData failed: %v", err)
	}

	dashH, err := NewDashboardHandler(harness.Bridge)
	if err != nil {
		t.Fatalf("NewDashboardHandler failed: %v", err)
	}
	orderH := NewOrderHandler(harness.Bridge)

	secret := "phase5-test-secret-key-32-chars-ok"
	opToken, _ := auth.GenerateToken("usr_op", "op@grove.io", auth.RoleOperator, secret, time.Hour)
	viewerToken, _ := auth.GenerateToken("usr_view", "view@grove.io", auth.RoleViewer, secret, time.Hour)

	h := server.Default(server.WithHostPorts(":0"))
	h.Use(middleware.ErrorHandler())
	h.Use(middleware.AuthMiddleware(secret))

	// htmx partial routes
	h.GET("/dashboard/orders", dashH.GetOrders)
	h.GET("/dashboard/inventory", dashH.GetInventory)
	h.GET("/dashboard/ledger", dashH.GetLedger)

	// RBAC protected order write endpoint
	h.POST("/api/orders", middleware.RequireRole(auth.RoleOperator), orderH.CreateOrder)

	// 1. Unauthenticated request -> 401
	wUnauth := ut.PerformRequest(h.Engine, http.MethodGet, "/dashboard/orders", nil)
	if wUnauth.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", wUnauth.Code)
	}

	// 2. htmx partial rendering for Viewer (GET /dashboard/orders, /inventory, /ledger) -> 200 HTML
	for _, path := range []string{"/dashboard/orders", "/dashboard/inventory", "/dashboard/ledger"} {
		w := ut.PerformRequest(h.Engine, http.MethodGet, path, nil,
			ut.Header{Key: "Authorization", Value: "Bearer " + viewerToken},
			ut.Header{Key: "HX-Request", Value: "true"},
		)
		if w.Code != http.StatusOK {
			t.Fatalf("expected 200 for htmx partial %s, got %d (%s)", path, w.Code, w.Body.String())
		}
		if !strings.Contains(w.Body.String(), "<") {
			t.Fatalf("expected HTML partial output for %s, got %q", path, w.Body.String())
		}
	}

	// 3. RBAC enforcement: Viewer attempting POST /api/orders -> 403 Forbidden
	bodyBytes := []byte(`{"customer_id":"cust_hermetic_corp","items":[{"item_id":"item_hermetic_aeron","quantity":1}]}`)
	wForbidden := ut.PerformRequest(h.Engine, http.MethodPost, "/api/orders",
		&ut.Body{Body: bytes.NewReader(bodyBytes), Len: len(bodyBytes)},
		ut.Header{Key: "Authorization", Value: "Bearer " + viewerToken},
		ut.Header{Key: "Content-Type", Value: "application/json"},
		ut.Header{Key: "Idempotency-Key", Value: "ik_s20_viewer"},
	)
	if wForbidden.Code != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden for viewer POST /api/orders, got %d", wForbidden.Code)
	}

	// 4. Operator POST /api/orders with Idempotency-Key -> 201 Created, and duplicate returns same order_id!
	w1 := ut.PerformRequest(h.Engine, http.MethodPost, "/api/orders",
		&ut.Body{Body: bytes.NewReader(bodyBytes), Len: len(bodyBytes)},
		ut.Header{Key: "Authorization", Value: "Bearer " + opToken},
		ut.Header{Key: "Content-Type", Value: "application/json"},
		ut.Header{Key: "Idempotency-Key", Value: "ik_s20_same"},
	)
	if w1.Code != http.StatusCreated && w1.Code != http.StatusOK {
		t.Fatalf("expected 201/200 for operator POST /api/orders, got %d (%s)", w1.Code, w1.Body.String())
	}
	var resp1 map[string]any
	_ = json.Unmarshal(w1.Body.Bytes(), &resp1)

	w2 := ut.PerformRequest(h.Engine, http.MethodPost, "/api/orders",
		&ut.Body{Body: bytes.NewReader(bodyBytes), Len: len(bodyBytes)},
		ut.Header{Key: "Authorization", Value: "Bearer " + opToken},
		ut.Header{Key: "Content-Type", Value: "application/json"},
		ut.Header{Key: "Idempotency-Key", Value: "ik_s20_same"},
	)
	if w2.Code != http.StatusCreated && w2.Code != http.StatusOK {
		t.Fatalf("expected idempotent 201/200 on duplicate POST /api/orders, got %d (%s)", w2.Code, w2.Body.String())
	}
	var resp2 map[string]any
	_ = json.Unmarshal(w2.Body.Bytes(), &resp2)

	if resp1["id"] == "" || resp1["id"] != resp2["id"] {
		t.Fatalf("expected idempotent duplicate POST /api/orders to return same order id, got resp1=%v resp2=%v", resp1["id"], resp2["id"])
	}
	orders, err := harness.Registry.Orders().ListRecent(ctx, 10, 0)
	if err != nil || len(orders) != 1 {
		t.Fatalf("expected exactly 1 persisted order for duplicate Idempotency-Key, got err=%v len=%d", err, len(orders))
	}
}
