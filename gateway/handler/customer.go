package handler

import (
	"context"
	"strconv"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/protocol/consts"

	"grove/internal/apperror"
	"grove/internal/bridge"
	customerv1 "grove/kitex_gen/customer/v1"
)

type CustomerHandler struct {
	bridge bridge.CustomerBridge
}

func NewCustomerHandler(b bridge.CustomerBridge) *CustomerHandler {
	return &CustomerHandler{bridge: b}
}

func (h *CustomerHandler) ListCustomers(ctx context.Context, c *app.RequestContext) {
	limitStr := c.DefaultQuery("limit", "50")
	offsetStr := c.DefaultQuery("offset", "0")

	limit := int32(50)
	if l, err := strconv.Atoi(limitStr); err == nil && l > 0 {
		limit = int32(l)
	}
	offset := int32(0)
	if o, err := strconv.Atoi(offsetStr); err == nil && o >= 0 {
		offset = int32(o)
	}

	res, err := h.bridge.ListCustomers(ctx, &customerv1.ListCustomersRequest{
		Limit:  limit,
		Offset: offset,
	})
	if err != nil {
		c.Error(apperror.Wrap(apperror.ErrInternalServer, "failed to list customers", consts.StatusInternalServerError, err))
		return
	}

	c.JSON(consts.StatusOK, res)
}

func (h *CustomerHandler) GetCustomer(ctx context.Context, c *app.RequestContext) {
	id := c.Param("id")
	if id == "" {
		c.Error(apperror.New(apperror.ErrInvalidInput, "customer id is required", consts.StatusBadRequest))
		return
	}

	res, err := h.bridge.GetCustomer(ctx, &customerv1.GetCustomerRequest{Id: id})
	if err != nil {
		c.Error(apperror.Wrap(apperror.ErrNotFound, "customer not found", consts.StatusNotFound, err))
		return
	}

	c.JSON(consts.StatusOK, res)
}

type CreateCustomerPayload struct {
	Name         string `json:"name"`
	TaxID        string `json:"tax_id"`
	Tier         string `json:"tier"`
	CreditLimit  int64  `json:"credit_limit"`
	PaymentTerms string `json:"payment_terms"`
	ContactEmail string `json:"contact_email"`
	ContactPhone string `json:"contact_phone"`
	CreatedBy    string `json:"created_by"`
}

func (h *CustomerHandler) CreateCustomer(ctx context.Context, c *app.RequestContext) {
	var payload CreateCustomerPayload
	if err := c.BindAndValidate(&payload); err != nil {
		c.Error(apperror.Wrap(apperror.ErrInvalidInput, "malformed customer payload", consts.StatusBadRequest, err))
		return
	}

	if payload.Name == "" || payload.TaxID == "" {
		c.Error(apperror.New(apperror.ErrInvalidInput, "name and tax_id are required", consts.StatusBadRequest))
		return
	}

	res, err := h.bridge.CreateCustomer(ctx, &customerv1.CreateCustomerRequest{
		Name:         payload.Name,
		TaxId:        payload.TaxID,
		Tier:         payload.Tier,
		CreditLimit:  payload.CreditLimit,
		PaymentTerms: payload.PaymentTerms,
		ContactEmail: payload.ContactEmail,
		ContactPhone: payload.ContactPhone,
		CreatedBy:    payload.CreatedBy,
	})
	if err != nil {
		c.Error(apperror.Wrap(apperror.ErrConflict, "failed to create customer", consts.StatusConflict, err))
		return
	}

	c.JSON(consts.StatusCreated, res)
}

type UpdateCustomerPayload struct {
	Name         string `json:"name"`
	TaxID        string `json:"tax_id"`
	Tier         string `json:"tier"`
	Status       string `json:"status"`
	CreditLimit  int64  `json:"credit_limit"`
	PaymentTerms string `json:"payment_terms"`
	ContactEmail string `json:"contact_email"`
	ContactPhone string `json:"contact_phone"`
	UpdatedBy    string `json:"updated_by"`
}

func (h *CustomerHandler) UpdateCustomer(ctx context.Context, c *app.RequestContext) {
	id := c.Param("id")
	if id == "" {
		c.Error(apperror.New(apperror.ErrInvalidInput, "customer id is required", consts.StatusBadRequest))
		return
	}

	var payload UpdateCustomerPayload
	if err := c.BindAndValidate(&payload); err != nil {
		c.Error(apperror.Wrap(apperror.ErrInvalidInput, "malformed customer update payload", consts.StatusBadRequest, err))
		return
	}

	res, err := h.bridge.UpdateCustomer(ctx, &customerv1.UpdateCustomerRequest{
		Id:           id,
		Name:         payload.Name,
		TaxId:        payload.TaxID,
		Tier:         payload.Tier,
		Status:       payload.Status,
		CreditLimit:  payload.CreditLimit,
		PaymentTerms: payload.PaymentTerms,
		ContactEmail: payload.ContactEmail,
		ContactPhone: payload.ContactPhone,
		UpdatedBy:    payload.UpdatedBy,
	})
	if err != nil {
		c.Error(apperror.Wrap(apperror.ErrNotFound, "failed to update customer", consts.StatusNotFound, err))
		return
	}

	c.JSON(consts.StatusOK, res)
}

type CheckCreditPayload struct {
	OrderAmount int64 `json:"order_amount"`
}

func (h *CustomerHandler) CheckCreditLimit(ctx context.Context, c *app.RequestContext) {
	id := c.Param("id")
	if id == "" {
		c.Error(apperror.New(apperror.ErrInvalidInput, "customer id is required", consts.StatusBadRequest))
		return
	}

	var payload CheckCreditPayload
	if err := c.BindAndValidate(&payload); err != nil {
		c.Error(apperror.Wrap(apperror.ErrInvalidInput, "malformed check credit payload", consts.StatusBadRequest, err))
		return
	}

	res, err := h.bridge.CheckCreditLimit(ctx, &customerv1.CheckCreditLimitRequest{
		CustomerId:  id,
		OrderAmount: payload.OrderAmount,
	})
	if err != nil {
		c.Error(apperror.Wrap(apperror.ErrInternalServer, "failed to check customer credit limit", consts.StatusInternalServerError, err))
		return
	}

	c.JSON(consts.StatusOK, res)
}
