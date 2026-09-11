package handler

import (
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/protocol/consts"

	"grove/internal/apperror"
	"grove/internal/bridge"
	productv1 "grove/kitex_gen/product/v1"
)

type ProductHandler struct {
	bridge bridge.ProductBridge
}

func NewProductHandler(b bridge.ProductBridge) *ProductHandler {
	return &ProductHandler{bridge: b}
}

func (h *ProductHandler) ListProducts(ctx context.Context, c *app.RequestContext) {
	limit := c.DefaultQuery("limit", "20")
	offset := c.DefaultQuery("offset", "0")

	res, err := h.bridge.ListProducts(ctx, &productv1.ListProductsRequest{})
	if err != nil {
		c.Error(apperror.Wrap(apperror.ErrInternalServer, "failed to list products", consts.StatusInternalServerError, err))
		return
	}
	_ = limit
	_ = offset

	c.JSON(consts.StatusOK, res)
}

func (h *ProductHandler) GetProduct(ctx context.Context, c *app.RequestContext) {
	id := c.Param("id")
	if id == "" {
		c.Error(apperror.New(apperror.ErrInvalidInput, "product id is required", consts.StatusBadRequest))
		return
	}

	res, err := h.bridge.GetProduct(ctx, &productv1.GetProductRequest{Id: id})
	if err != nil {
		c.Error(apperror.Wrap(apperror.ErrNotFound, "product not found", consts.StatusNotFound, err))
		return
	}

	c.JSON(consts.StatusOK, res)
}

type CreateProductPayload struct {
	SKU       string `json:"sku"`
	Name      string `json:"name"`
	Price     int64  `json:"price"`
	CreatedBy string `json:"created_by"`
}

func (h *ProductHandler) CreateProduct(ctx context.Context, c *app.RequestContext) {
	var payload CreateProductPayload
	if err := c.BindAndValidate(&payload); err != nil {
		c.Error(apperror.Wrap(apperror.ErrInvalidInput, "malformed request payload", consts.StatusBadRequest, err))
		return
	}

	res, err := h.bridge.CreateProduct(ctx, &productv1.CreateProductRequest{
		Sku:       payload.SKU,
		Name:      payload.Name,
		Price:     payload.Price,
		CreatedBy: payload.CreatedBy,
	})
	if err != nil {
		c.Error(apperror.Wrap(apperror.ErrConflict, "failed to create product", consts.StatusConflict, err))
		return
	}

	c.JSON(consts.StatusCreated, res)
}
