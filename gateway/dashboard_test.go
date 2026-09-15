package gateway

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/common/ut"

	"grove/gateway/router"
	"grove/internal/bridge"
	billingv1 "grove/kitex_gen/billing/v1"
	inventoryv1 "grove/kitex_gen/inventory/v1"
	orderv1 "grove/kitex_gen/order/v1"
	productv1 "grove/kitex_gen/product/v1"
)

// mockBridge implements bridge.BridgeRegistry for isolated unit testing
type mockBridge struct {
	products  []*productv1.Product
	orders    []*orderv1.Order
	inventories map[string]int32
}

func (m *mockBridge) Product() bridge.ProductBridge     { return &mockProductBridge{m} }
func (m *mockBridge) Inventory() bridge.InventoryBridge { return &mockInventoryBridge{m} }
func (m *mockBridge) Order() bridge.OrderBridge         { return &mockOrderBridge{m} }
func (m *mockBridge) Billing() bridge.BillingBridge     { return &mockBillingBridge{} }
func (m *mockBridge) Mode() string                      { return "monolith" }

type mockProductBridge struct{ m *mockBridge }

func (p *mockProductBridge) GetProduct(ctx context.Context, req *productv1.GetProductRequest) (*productv1.GetProductResponse, error) {
	for _, prod := range p.m.products {
		if prod.Id == req.Id || prod.Sku == req.Sku {
			return &productv1.GetProductResponse{Product: prod}, nil
		}
	}
	return nil, nil
}

func (p *mockProductBridge) ListProducts(ctx context.Context, req *productv1.ListProductsRequest) (*productv1.ListProductsResponse, error) {
	return &productv1.ListProductsResponse{
		Products: p.m.products,
		Total:    int64(len(p.m.products)),
	}, nil
}

func (p *mockProductBridge) CreateProduct(ctx context.Context, req *productv1.CreateProductRequest) (*productv1.CreateProductResponse, error) {
	prod := &productv1.Product{
		Id:    "prod_" + req.Sku,
		Sku:   req.Sku,
		Name:  req.Name,
		Price: req.Price,
	}
	p.m.products = append(p.m.products, prod)
	return &productv1.CreateProductResponse{Product: prod}, nil
}

type mockInventoryBridge struct{ m *mockBridge }

func (i *mockInventoryBridge) GetInventory(ctx context.Context, req *inventoryv1.GetInventoryRequest) (*inventoryv1.GetInventoryResponse, error) {
	return &inventoryv1.GetInventoryResponse{}, nil
}

func (i *mockInventoryBridge) ReserveStock(ctx context.Context, req *inventoryv1.ReserveStockRequest) (*inventoryv1.ReserveStockResponse, error) {
	return &inventoryv1.ReserveStockResponse{Success: true}, nil
}

func (i *mockInventoryBridge) DeductStock(ctx context.Context, req *inventoryv1.DeductStockRequest) (*inventoryv1.DeductStockResponse, error) {
	return &inventoryv1.DeductStockResponse{Success: true}, nil
}

func (i *mockInventoryBridge) ReleaseStock(ctx context.Context, req *inventoryv1.ReleaseStockRequest) (*inventoryv1.ReleaseStockResponse, error) {
	return &inventoryv1.ReleaseStockResponse{Success: true}, nil
}

type mockOrderBridge struct{ m *mockBridge }

func (o *mockOrderBridge) CreateOrder(ctx context.Context, req *orderv1.CreateOrderRequest) (*orderv1.CreateOrderResponse, error) {
	var total int64
	var items []*orderv1.OrderItem
	for idx, it := range req.Items {
		total += int64(it.Quantity) * it.UnitPrice
		items = append(items, &orderv1.OrderItem{
			Id:        "item_" + string(rune('0'+idx)),
			ItemId:    it.ItemId,
			Quantity:  it.Quantity,
			UnitPrice: it.UnitPrice,
		})
	}
	ord := &orderv1.Order{
		Id:             "ord_test_99",
		CustomerId:     req.CustomerId,
		TotalAmount:    total,
		Status:         "PENDING",
		IdempotencyKey: req.IdempotencyKey,
		Items:          items,
	}
	o.m.orders = append(o.m.orders, ord)
	return &orderv1.CreateOrderResponse{Order: ord}, nil
}

func (o *mockOrderBridge) GetOrder(ctx context.Context, req *orderv1.GetOrderRequest) (*orderv1.GetOrderResponse, error) {
	for _, ord := range o.m.orders {
		if ord.Id == req.Id {
			return &orderv1.GetOrderResponse{Order: ord}, nil
		}
	}
	return nil, nil
}

func (o *mockOrderBridge) ListOrders(ctx context.Context, req *orderv1.ListOrdersRequest) (*orderv1.ListOrdersResponse, error) {
	return &orderv1.ListOrdersResponse{
		Orders: o.m.orders,
		Total:  int64(len(o.m.orders)),
	}, nil
}

type mockBillingBridge struct{}

func (b *mockBillingBridge) CreateInvoice(ctx context.Context, req *billingv1.CreateInvoiceRequest) (*billingv1.CreateInvoiceResponse, error) {
	return &billingv1.CreateInvoiceResponse{}, nil
}

func (b *mockBillingBridge) GetInvoice(ctx context.Context, req *billingv1.GetInvoiceRequest) (*billingv1.GetInvoiceResponse, error) {
	return &billingv1.GetInvoiceResponse{}, nil
}

func TestWebDashboardE2E(t *testing.T) {
	mb := &mockBridge{
		products: []*productv1.Product{
			{Id: "p1", Sku: "SKU-INIT", Name: "Initial Server", Price: 1200000},
		},
		inventories: make(map[string]int32),
	}

	h := server.Default(server.WithHostPorts(":0"))
	router.RegisterRoutes(h, mb)

	// 1. Root redirect to /dashboard
	wRoot := ut.PerformRequest(h.Engine, "GET", "/", nil)
	if wRoot.Result().StatusCode() != http.StatusFound {
		t.Errorf("expected 302 redirect from root, got %d", wRoot.Result().StatusCode())
	}

	// 2. GET /dashboard (Full HTML view)
	wDash := ut.PerformRequest(h.Engine, "GET", "/dashboard", nil)
	if wDash.Result().StatusCode() != http.StatusOK {
		t.Fatalf("expected 200 from /dashboard, got %d, body: %s", wDash.Result().StatusCode(), string(wDash.Result().Body()))
	}
	body := string(wDash.Result().Body())
	if !strings.Contains(body, "[GROVE CLOUD-NATIVE HYBRID ERP]") {
		t.Errorf("expected header banner in dashboard body")
	}
	if !strings.Contains(body, "htmx.org") {
		t.Errorf("expected htmx script injection in dashboard")
	}
	if !strings.Contains(body, "Initial Server") {
		t.Errorf("expected initial product in dashboard")
	}

	// 3. GET /dashboard/status (HTMX 5s polling fragment)
	wStatus := ut.PerformRequest(h.Engine, "GET", "/dashboard/status", nil)
	if wStatus.Result().StatusCode() != http.StatusOK {
		t.Fatalf("expected 200 from /dashboard/status, got %d", wStatus.Result().StatusCode())
	}
	statusBody := string(wStatus.Result().Body())
	if !strings.Contains(statusBody, "Runtime Mode") || !strings.Contains(statusBody, "DB Engine") {
		t.Errorf("expected status metrics in partial, got: %s", statusBody)
	}

	// 4. POST /dashboard/products (HTMX form submission)
	prodForm := url.Values{}
	prodForm.Set("sku", "KEYBOARD-RGB")
	prodForm.Set("name", "Mechanical Keyboard")
	prodForm.Set("price", "89000")
	prodForm.Set("description", "Cherry MX Blue switches")

	wProd := ut.PerformRequest(h.Engine, "POST", "/dashboard/products",
		&ut.Body{Body: strings.NewReader(prodForm.Encode()), Len: len(prodForm.Encode())},
		ut.Header{Key: "Content-Type", Value: "application/x-www-form-urlencoded"},
	)
	if wProd.Result().StatusCode() != http.StatusOK {
		t.Fatalf("expected 200 from POST /dashboard/products, got %d", wProd.Result().StatusCode())
	}
	prodBody := string(wProd.Result().Body())
	if !strings.Contains(prodBody, "KEYBOARD-RGB") || !strings.Contains(prodBody, "Mechanical Keyboard") {
		t.Errorf("expected new product in returned partial, got: %s", prodBody)
	}

	// 5. POST /dashboard/orders (HTMX order dispatch)
	ordForm := url.Values{}
	ordForm.Set("customer_id", "cust_corp_42")
	ordForm.Set("sku", "KEYBOARD-RGB")
	ordForm.Set("quantity", "2")
	ordForm.Set("price", "89000")

	wOrd := ut.PerformRequest(h.Engine, "POST", "/dashboard/orders",
		&ut.Body{Body: strings.NewReader(ordForm.Encode()), Len: len(ordForm.Encode())},
		ut.Header{Key: "Content-Type", Value: "application/x-www-form-urlencoded"},
	)
	if wOrd.Result().StatusCode() != http.StatusOK {
		t.Fatalf("expected 200 from POST /dashboard/orders, got %d", wOrd.Result().StatusCode())
	}
	ordBody := string(wOrd.Result().Body())
	if !strings.Contains(ordBody, "cust_corp_42") || !strings.Contains(ordBody, "178000") {
		t.Errorf("expected new order in returned partial, got: %s", ordBody)
	}
}
