package handler

import (
	"context"
	"net/http"
	"strconv"

	"github.com/cloudwego/hertz/pkg/app"

	"grove/internal/bridge"
	inventoryv1 "grove/kitex_gen/inventory/v1"
)

// InventoryHandler provides REST handlers for inventory and warehouse endpoints.
type InventoryHandler struct {
	bridge bridge.InventoryBridge
}

// NewInventoryHandler creates a new InventoryHandler instance.
func NewInventoryHandler(b bridge.InventoryBridge) *InventoryHandler {
	return &InventoryHandler{bridge: b}
}

// GetInventory retrieves stock levels for a specific item.
func (h *InventoryHandler) GetInventory(ctx context.Context, c *app.RequestContext) {
	itemID := c.Param("id")
	if itemID == "" {
		c.JSON(http.StatusBadRequest, map[string]string{"error": "item id is required"})
		return
	}
	whID := c.Query("warehouse_id")

	res, err := h.bridge.GetInventory(ctx, &inventoryv1.GetInventoryRequest{
		ItemId:      itemID,
		WarehouseId: whID,
	})
	if err != nil {
		c.JSON(http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, res.Inventory)
}

// RestockItem replenishes inventory stock for a given item and warehouse.
func (h *InventoryHandler) RestockItem(ctx context.Context, c *app.RequestContext) {
	itemID := c.Param("id")
	if itemID == "" {
		c.JSON(http.StatusBadRequest, map[string]string{"error": "item id is required"})
		return
	}

	var req struct {
		Quantity    int32  `json:"quantity"`
		WarehouseID string `json:"warehouse_id"`
		Operator    string `json:"operator"`
	}
	if err := c.BindJSON(&req); err != nil {
		// Fallback to query/form parameters if body is not JSON
		if qStr := c.PostForm("quantity"); qStr != "" {
			if q, parseErr := strconv.Atoi(qStr); parseErr == nil {
				req.Quantity = int32(q)
			}
		}
		req.WarehouseID = c.PostForm("warehouse_id")
		req.Operator = c.PostForm("operator")
	}

	if req.Quantity <= 0 {
		req.Quantity = 50
	}
	if req.WarehouseID == "" {
		req.WarehouseID = "wh_default"
	}
	if req.Operator == "" {
		req.Operator = "api"
	}

	res, err := h.bridge.Restock(ctx, &inventoryv1.RestockRequest{
		ItemId:      itemID,
		Quantity:    req.Quantity,
		WarehouseId: req.WarehouseID,
		Operator:    req.Operator,
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, res)
}

// ListWarehouses returns a list of registered warehouses.
func (h *InventoryHandler) ListWarehouses(ctx context.Context, c *app.RequestContext) {
	limit := int32(50)
	offset := int32(0)
	if l := c.Query("limit"); l != "" {
		if val, err := strconv.Atoi(l); err == nil && val > 0 {
			limit = int32(val)
		}
	}
	if o := c.Query("offset"); o != "" {
		if val, err := strconv.Atoi(o); err == nil && val >= 0 {
			offset = int32(val)
		}
	}

	res, err := h.bridge.ListWarehouses(ctx, &inventoryv1.ListWarehousesRequest{
		Limit:  limit,
		Offset: offset,
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, res)
}

// CreateWarehouse registers a new warehouse location.
func (h *InventoryHandler) CreateWarehouse(ctx context.Context, c *app.RequestContext) {
	var req struct {
		Code      string `json:"code"`
		Name      string `json:"name"`
		Location  string `json:"location"`
		CreatedBy string `json:"created_by"`
	}
	if err := c.BindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid warehouse request payload"})
		return
	}
	if req.Code == "" || req.Name == "" {
		c.JSON(http.StatusBadRequest, map[string]string{"error": "code and name are required"})
		return
	}

	res, err := h.bridge.CreateWarehouse(ctx, &inventoryv1.CreateWarehouseRequest{
		Code:      req.Code,
		Name:      req.Name,
		Location:  req.Location,
		CreatedBy: req.CreatedBy,
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, res.Warehouse)
}
