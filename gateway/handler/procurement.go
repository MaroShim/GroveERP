package handler

import (
	"context"
	"strconv"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/protocol/consts"

	"grove/gateway/middleware"
	"grove/internal/apperror"
	"grove/internal/bridge"
	procurementv1 "grove/kitex_gen/procurement/v1"
)

type ProcurementHandler struct {
	bridge bridge.ProcurementBridge
}

func NewProcurementHandler(b bridge.ProcurementBridge) *ProcurementHandler {
	return &ProcurementHandler{bridge: b}
}

// ListVendors returns paginated vendors.
func (h *ProcurementHandler) ListVendors(ctx context.Context, c *app.RequestContext) {
	limit := int32(50)
	offset := int32(0)
	if l, err := strconv.Atoi(c.DefaultQuery("limit", "50")); err == nil && l > 0 {
		limit = int32(l)
	}
	if o, err := strconv.Atoi(c.DefaultQuery("offset", "0")); err == nil && o >= 0 {
		offset = int32(o)
	}

	res, err := h.bridge.ListVendors(ctx, &procurementv1.ListVendorsRequest{
		Limit:  limit,
		Offset: offset,
	})
	if err != nil {
		c.Error(apperror.Wrap(apperror.ErrInternalServer, "failed to list vendors", consts.StatusInternalServerError, err))
		return
	}
	c.JSON(consts.StatusOK, res)
}

// CreateVendor creates a new vendor record.
func (h *ProcurementHandler) CreateVendor(ctx context.Context, c *app.RequestContext) {
	var req procurementv1.CreateVendorRequest
	if err := c.BindJSON(&req); err != nil {
		c.Error(apperror.Wrap(apperror.ErrInvalidInput, "invalid vendor request payload", consts.StatusBadRequest, err))
		return
	}

	if user := middleware.GetCurrentUser(ctx); user != nil {
		req.Operator = user.Email
	}

	res, err := h.bridge.CreateVendor(ctx, &req)
	if err != nil {
		c.Error(apperror.Wrap(apperror.ErrInternalServer, "failed to create vendor", consts.StatusInternalServerError, err))
		return
	}
	c.JSON(consts.StatusCreated, res)
}

// GetVendor returns a vendor by id.
func (h *ProcurementHandler) GetVendor(ctx context.Context, c *app.RequestContext) {
	id := c.Param("id")
	if id == "" {
		c.Error(apperror.New(apperror.ErrInvalidInput, "vendor id is required", consts.StatusBadRequest))
		return
	}

	res, err := h.bridge.GetVendor(ctx, &procurementv1.GetVendorRequest{Id: id})
	if err != nil {
		c.Error(apperror.Wrap(apperror.ErrNotFound, "vendor not found", consts.StatusNotFound, err))
		return
	}
	c.JSON(consts.StatusOK, res)
}

// ListPurchaseOrders returns paginated purchase orders with optional filtering.
func (h *ProcurementHandler) ListPurchaseOrders(ctx context.Context, c *app.RequestContext) {
	limit := int32(50)
	offset := int32(0)
	if l, err := strconv.Atoi(c.DefaultQuery("limit", "50")); err == nil && l > 0 {
		limit = int32(l)
	}
	if o, err := strconv.Atoi(c.DefaultQuery("offset", "0")); err == nil && o >= 0 {
		offset = int32(o)
	}

	res, err := h.bridge.ListPurchaseOrders(ctx, &procurementv1.ListPurchaseOrdersRequest{
		VendorId: c.Query("vendor_id"),
		Status:   c.Query("status"),
		Limit:    limit,
		Offset:   offset,
	})
	if err != nil {
		c.Error(apperror.Wrap(apperror.ErrInternalServer, "failed to list purchase orders", consts.StatusInternalServerError, err))
		return
	}
	c.JSON(consts.StatusOK, res)
}

// GetPurchaseOrder returns a purchase order with items by id.
func (h *ProcurementHandler) GetPurchaseOrder(ctx context.Context, c *app.RequestContext) {
	id := c.Param("id")
	if id == "" {
		c.Error(apperror.New(apperror.ErrInvalidInput, "purchase order id is required", consts.StatusBadRequest))
		return
	}

	res, err := h.bridge.GetPurchaseOrder(ctx, &procurementv1.GetPurchaseOrderRequest{Id: id})
	if err != nil {
		c.Error(apperror.Wrap(apperror.ErrNotFound, "purchase order not found", consts.StatusNotFound, err))
		return
	}
	c.JSON(consts.StatusOK, res)
}

// CreatePurchaseOrder drafts a new PO.
func (h *ProcurementHandler) CreatePurchaseOrder(ctx context.Context, c *app.RequestContext) {
	var req procurementv1.CreatePurchaseOrderRequest
	if err := c.BindJSON(&req); err != nil {
		c.Error(apperror.Wrap(apperror.ErrInvalidInput, "invalid purchase order request payload", consts.StatusBadRequest, err))
		return
	}

	if user := middleware.GetCurrentUser(ctx); user != nil {
		req.Operator = user.Email
	}

	res, err := h.bridge.CreatePurchaseOrder(ctx, &req)
	if err != nil {
		c.Error(apperror.Wrap(apperror.ErrInternalServer, "failed to create purchase order", consts.StatusInternalServerError, err))
		return
	}
	c.JSON(consts.StatusCreated, res)
}

// ApprovePurchaseOrder transitions a PO from DRAFT to APPROVED.
func (h *ProcurementHandler) ApprovePurchaseOrder(ctx context.Context, c *app.RequestContext) {
	id := c.Param("id")
	if id == "" {
		c.Error(apperror.New(apperror.ErrInvalidInput, "purchase order id is required", consts.StatusBadRequest))
		return
	}

	operator := ""
	if user := middleware.GetCurrentUser(ctx); user != nil {
		operator = user.Email
	}

	res, err := h.bridge.ApprovePurchaseOrder(ctx, &procurementv1.ApprovePurchaseOrderRequest{
		Id:       id,
		Operator: operator,
	})
	if err != nil {
		c.Error(apperror.Wrap(apperror.ErrInternalServer, "failed to approve purchase order", consts.StatusInternalServerError, err))
		return
	}
	c.JSON(consts.StatusOK, res)
}

// ReceiveGoods handles inbound goods receipt (3-Way Matching: PO -> Restock -> AP Journal).
func (h *ProcurementHandler) ReceiveGoods(ctx context.Context, c *app.RequestContext) {
	var req procurementv1.ReceiveGoodsRequest
	if err := c.BindJSON(&req); err != nil {
		c.Error(apperror.Wrap(apperror.ErrInvalidInput, "invalid receive goods request payload", consts.StatusBadRequest, err))
		return
	}

	id := c.Param("id")
	if id != "" {
		req.PoId = id
	}

	if user := middleware.GetCurrentUser(ctx); user != nil {
		req.Operator = user.Email
	}

	res, err := h.bridge.ReceiveGoods(ctx, &req)
	if err != nil {
		c.Error(apperror.Wrap(apperror.ErrInternalServer, "failed to receive goods", consts.StatusInternalServerError, err))
		return
	}
	c.JSON(consts.StatusOK, res)
}
