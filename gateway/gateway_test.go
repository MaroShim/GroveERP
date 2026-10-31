package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/common/ut"

	"grove/gateway/handler"
	"grove/gateway/router"
	"grove/internal/bridge"
	"grove/internal/db"
	"grove/internal/module"
	"grove/services/billing"
	"grove/services/inventory"
	"grove/services/order"
	"grove/services/product"
)

func TestGatewayE2EBackbone(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	repo, err := db.NewRepository(ctx, db.DriverPostgres, "postgres://postgres:postgrespassword@localhost:5432/grove_db?sslmode=disable")
	if err != nil {
		t.Skipf("skipping live db test: %v", err)
		return
	}
	defer repo.Close()

	// 1. Instantiate local domain services
	productSvc := product.NewService(repo.Items())
	inventorySvc := inventory.NewService(repo.Inventories())
	orderSvc := order.NewService(repo.Orders(), repo.Outbox())
	billingSvc := billing.NewService()

	// 2. Configure Hybrid Bridge in Monolith mode (0ms in-memory calls)
	b, err := bridge.NewBridge(bridge.Config{
		Mode:           bridge.ModeMonolith,
		LocalProduct:   productSvc,
		LocalInventory: inventorySvc,
		LocalOrder:     orderSvc,
		LocalBilling:   billingSvc,
	})
	if err != nil {
		t.Fatalf("failed to create bridge: %v", err)
	}

	// 3. Instantiate Hertz Engine
	h := server.Default(server.WithHostPorts(":0"))
	router.RegisterRoutes(h, b)
	for _, m := range module.DefaultRegistry().List() {
		m.RegisterRoutes(h, b)
	}

	// Test 1: Liveness probe (/livez) - Exempt from auth
	wLive := ut.PerformRequest(h.Engine, "GET", "/livez", nil)
	if wLive.Result().StatusCode() != http.StatusOK {
		t.Errorf("expected 200 for /livez, got %d", wLive.Result().StatusCode())
	}

	// Test 2: Unauthenticated request to /api/products -> Must return 401 Unauthorized
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	createProdBody, _ := json.Marshal(handler.CreateProductPayload{
		SKU:       "SKU-GW-" + suffix,
		Name:      "Gateway E2E Product",
		Price:     18000,
		CreatedBy: "tester",
	})
	wNoAuth := ut.PerformRequest(h.Engine, "POST", "/api/products", &ut.Body{Body: bytes.NewBuffer(createProdBody), Len: len(createProdBody)},
		ut.Header{Key: "Content-Type", Value: "application/json"})
	if wNoAuth.Result().StatusCode() != http.StatusUnauthorized {
		t.Errorf("expected 401 for unauthenticated request, got %d", wNoAuth.Result().StatusCode())
	}

	// Test 3: Authenticate and issue JWT token via /api/auth/token
	authBody, _ := json.Marshal(handler.IssueTokenPayload{
		UserID: "usr_alice",
		Email:  "alice@grove.io",
		Role:   "admin",
	})
	wToken := ut.PerformRequest(h.Engine, "POST", "/api/auth/token", &ut.Body{Body: bytes.NewBuffer(authBody), Len: len(authBody)},
		ut.Header{Key: "Content-Type", Value: "application/json"})
	if wToken.Result().StatusCode() != http.StatusOK {
		t.Fatalf("failed to issue token: %d", wToken.Result().StatusCode())
	}
	var tokenResp struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(wToken.Result().Body(), &tokenResp)
	if tokenResp.Token == "" {
		t.Fatal("empty JWT token returned")
	}
	authHeader := "Bearer " + tokenResp.Token

	// Test 4: Create a Product with authenticated JWT token -> 201 Created
	wProd := ut.PerformRequest(h.Engine, "POST", "/api/products", &ut.Body{Body: bytes.NewBuffer(createProdBody), Len: len(createProdBody)},
		ut.Header{Key: "Content-Type", Value: "application/json"},
		ut.Header{Key: "Authorization", Value: authHeader},
	)
	if wProd.Result().StatusCode() != http.StatusCreated {
		t.Fatalf("failed to create product: status=%d body=%s", wProd.Result().StatusCode(), wProd.Result().Body())
	}

	var prodResp struct {
		Product struct {
			ID    string `json:"id"`
			SKU   string `json:"sku"`
			Price int64  `json:"price"`
		} `json:"product"`
	}
	if err := json.Unmarshal(wProd.Result().Body(), &prodResp); err != nil {
		t.Fatalf("failed to decode product response: %v", err)
	}
	productID := prodResp.Product.ID

	// Test 5: Attempt order before stocking -> 409 Conflict
	orderBody, _ := json.Marshal(handler.CreateOrderPayload{
		CustomerID: "cust_e2e_" + suffix,
		Items: []handler.OrderItemInput{
			{ItemID: productID, Quantity: 2},
		},
	})
	wOrderFail := ut.PerformRequest(h.Engine, "POST", "/api/orders", &ut.Body{Body: bytes.NewBuffer(orderBody), Len: len(orderBody)},
		ut.Header{Key: "Content-Type", Value: "application/json"},
		ut.Header{Key: "Authorization", Value: authHeader},
	)
	if wOrderFail.Result().StatusCode() != http.StatusConflict {
		t.Errorf("expected 409 Conflict for zero inventory, got %d (body=%s)", wOrderFail.Result().StatusCode(), wOrderFail.Result().Body())
	}

	// Test 6: Stock inventory (10 units)
	if err := repo.Inventories().Create(ctx, &db.Inventory{
		ItemID:           productID,
		Quantity:         10,
		ReservedQuantity: 0,
		CreatedBy:        "stocker",
		UpdatedBy:        "stocker",
	}); err != nil {
		t.Fatalf("failed to stock inventory: %v", err)
	}

	// Test 7: Create Order with sufficient stock & Idempotency Key -> 201 Created
	idempotencyKey := "ik_gw_" + suffix
	wOrderSuccess := ut.PerformRequest(h.Engine, "POST", "/api/orders", &ut.Body{Body: bytes.NewBuffer(orderBody), Len: len(orderBody)},
		ut.Header{Key: "Content-Type", Value: "application/json"},
		ut.Header{Key: "Idempotency-Key", Value: idempotencyKey},
		ut.Header{Key: "Authorization", Value: authHeader},
	)
	if wOrderSuccess.Result().StatusCode() != http.StatusCreated {
		t.Fatalf("failed to create order: status=%d body=%s", wOrderSuccess.Result().StatusCode(), wOrderSuccess.Result().Body())
	}

	var createdOrder struct {
		ID          string `json:"id"`
		TotalAmount int64  `json:"total_amount"`
		Status      string `json:"status"`
	}
	if err := json.Unmarshal(wOrderSuccess.Result().Body(), &createdOrder); err != nil {
		t.Fatalf("failed to decode created order: %v", err)
	}
	if createdOrder.TotalAmount != 36000 {
		t.Errorf("expected total amount 36000, got %d", createdOrder.TotalAmount)
	}

	// Test 8: Idempotent Retry with same Idempotency-Key -> Returns same order
	wOrderRetry := ut.PerformRequest(h.Engine, "POST", "/api/orders", &ut.Body{Body: bytes.NewBuffer(orderBody), Len: len(orderBody)},
		ut.Header{Key: "Content-Type", Value: "application/json"},
		ut.Header{Key: "Idempotency-Key", Value: idempotencyKey},
		ut.Header{Key: "Authorization", Value: authHeader},
	)
	if wOrderRetry.Result().StatusCode() != http.StatusCreated {
		t.Errorf("expected 201 on idempotent retry, got %d", wOrderRetry.Result().StatusCode())
	}

	// Test 9: GET /api/orders/:id -> 200 OK
	wGetOrder := ut.PerformRequest(h.Engine, "GET", "/api/orders/"+createdOrder.ID, nil,
		ut.Header{Key: "Authorization", Value: authHeader},
	)
	if wGetOrder.Result().StatusCode() != http.StatusOK {
		t.Errorf("expected 200 for GET order, got %d", wGetOrder.Result().StatusCode())
	}
}
