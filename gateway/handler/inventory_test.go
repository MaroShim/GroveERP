package handler

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/common/ut"

	inventoryv1 "grove/kitex_gen/inventory/v1"
)

type mockInventoryBridgeDirect struct {
	inventories map[string]*inventoryv1.Inventory
	warehouses  []*inventoryv1.Warehouse
}

func (m *mockInventoryBridgeDirect) GetInventory(ctx context.Context, req *inventoryv1.GetInventoryRequest) (*inventoryv1.GetInventoryResponse, error) {
	inv, ok := m.inventories[req.ItemId]
	if !ok {
		return &inventoryv1.GetInventoryResponse{
			Inventory: &inventoryv1.Inventory{
				ItemId:            req.ItemId,
				Quantity:          0,
				AvailableQuantity: 0,
			},
		}, nil
	}
	return &inventoryv1.GetInventoryResponse{Inventory: inv}, nil
}

func (m *mockInventoryBridgeDirect) ListInventory(ctx context.Context, req *inventoryv1.ListInventoryRequest) (*inventoryv1.ListInventoryResponse, error) {
	items := make([]*inventoryv1.Inventory, 0, len(m.inventories))
	for _, inv := range m.inventories {
		items = append(items, inv)
	}
	return &inventoryv1.ListInventoryResponse{Items: items}, nil
}

func (m *mockInventoryBridgeDirect) ReserveStock(ctx context.Context, req *inventoryv1.ReserveStockRequest) (*inventoryv1.ReserveStockResponse, error) {
	return &inventoryv1.ReserveStockResponse{Success: true}, nil
}

func (m *mockInventoryBridgeDirect) DeductStock(ctx context.Context, req *inventoryv1.DeductStockRequest) (*inventoryv1.DeductStockResponse, error) {
	return &inventoryv1.DeductStockResponse{Success: true}, nil
}

func (m *mockInventoryBridgeDirect) ReleaseStock(ctx context.Context, req *inventoryv1.ReleaseStockRequest) (*inventoryv1.ReleaseStockResponse, error) {
	return &inventoryv1.ReleaseStockResponse{Success: true}, nil
}

func (m *mockInventoryBridgeDirect) RestoreStock(ctx context.Context, req *inventoryv1.RestoreStockRequest) (*inventoryv1.RestoreStockResponse, error) {
	return &inventoryv1.RestoreStockResponse{Success: true}, nil
}

func (m *mockInventoryBridgeDirect) Restock(ctx context.Context, req *inventoryv1.RestockRequest) (*inventoryv1.RestockResponse, error) {
	inv, ok := m.inventories[req.ItemId]
	if !ok {
		inv = &inventoryv1.Inventory{
			ItemId:               req.ItemId,
			WarehouseId:          req.WarehouseId,
			Quantity:             req.Quantity,
			AvailableQuantity:    req.Quantity,
			SafetyStockThreshold: 10,
		}
		m.inventories[req.ItemId] = inv
	} else {
		inv.Quantity += req.Quantity
		inv.AvailableQuantity += req.Quantity
	}
	return &inventoryv1.RestockResponse{
		Success:   true,
		Inventory: inv,
		Message:   "restocked",
	}, nil
}

func (m *mockInventoryBridgeDirect) TransferStock(ctx context.Context, req *inventoryv1.TransferStockRequest) (*inventoryv1.TransferStockResponse, error) {
	return &inventoryv1.TransferStockResponse{Success: true}, nil
}

func (m *mockInventoryBridgeDirect) CreateWarehouse(ctx context.Context, req *inventoryv1.CreateWarehouseRequest) (*inventoryv1.CreateWarehouseResponse, error) {
	w := &inventoryv1.Warehouse{
		Id:       "wh_" + req.Code,
		Code:     req.Code,
		Name:     req.Name,
		Location: req.Location,
		Status:   "ACTIVE",
	}
	m.warehouses = append(m.warehouses, w)
	return &inventoryv1.CreateWarehouseResponse{Warehouse: w}, nil
}

func (m *mockInventoryBridgeDirect) ListWarehouses(ctx context.Context, req *inventoryv1.ListWarehousesRequest) (*inventoryv1.ListWarehousesResponse, error) {
	return &inventoryv1.ListWarehousesResponse{
		Warehouses: m.warehouses,
		Total:      int64(len(m.warehouses)),
	}, nil
}

func TestInventoryHandler_API(t *testing.T) {
	b := &mockInventoryBridgeDirect{
		inventories: map[string]*inventoryv1.Inventory{
			"item_chair": {
				ItemId:            "item_chair",
				Quantity:          20,
				AvailableQuantity: 20,
			},
		},
		warehouses: []*inventoryv1.Warehouse{
			{Id: "wh_default", Code: "WH-MAIN", Name: "Main Warehouse"},
		},
	}

	h := server.Default()
	invHandler := NewInventoryHandler(b)

	api := h.Group("/api")
	{
		api.GET("/inventory/:id", invHandler.GetInventory)
		api.POST("/inventory/:id/restock", invHandler.RestockItem)
		api.GET("/warehouses", invHandler.ListWarehouses)
		api.POST("/warehouses", invHandler.CreateWarehouse)
	}

	// 1. GET /api/inventory/:id
	w1 := ut.PerformRequest(h.Engine, "GET", "/api/inventory/item_chair", nil)
	if w1.Result().StatusCode() != http.StatusOK {
		t.Fatalf("expected 200, got %d", w1.Result().StatusCode())
	}

	// 2. POST /api/inventory/:id/restock
	restockJSON := `{"quantity": 50, "warehouse_id": "wh_default"}`
	w2 := ut.PerformRequest(h.Engine, "POST", "/api/inventory/item_chair/restock",
		&ut.Body{Body: strings.NewReader(restockJSON), Len: len(restockJSON)},
		ut.Header{Key: "Content-Type", Value: "application/json"},
	)
	if w2.Result().StatusCode() != http.StatusOK {
		t.Fatalf("expected 200 from restock, got %d", w2.Result().StatusCode())
	}

	// 3. GET /api/warehouses
	w3 := ut.PerformRequest(h.Engine, "GET", "/api/warehouses", nil)
	if w3.Result().StatusCode() != http.StatusOK {
		t.Fatalf("expected 200 from list warehouses, got %d", w3.Result().StatusCode())
	}

	// 4. POST /api/warehouses
	whJSON := `{"code": "WH-INCHEON", "name": "Incheon Logistics Hub", "location": "Incheon Port"}`
	w4 := ut.PerformRequest(h.Engine, "POST", "/api/warehouses",
		&ut.Body{Body: strings.NewReader(whJSON), Len: len(whJSON)},
		ut.Header{Key: "Content-Type", Value: "application/json"},
	)
	if w4.Result().StatusCode() != http.StatusCreated {
		t.Fatalf("expected 201 from create warehouse, got %d", w4.Result().StatusCode())
	}
}
