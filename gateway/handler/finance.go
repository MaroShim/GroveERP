package handler

import (
	"context"
	"strconv"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/protocol/consts"

	"grove/internal/apperror"
	"grove/internal/bridge"
	billingv1 "grove/kitex_gen/billing/v1"
)

type FinanceHandler struct {
	bridge bridge.BillingBridge
}

func NewFinanceHandler(b bridge.BillingBridge) *FinanceHandler {
	return &FinanceHandler{bridge: b}
}

func (h *FinanceHandler) ListAccounts(ctx context.Context, c *app.RequestContext) {
	limitStr := c.DefaultQuery("limit", "50")
	offsetStr := c.DefaultQuery("offset", "0")
	accType := c.Query("type")

	limit := int32(50)
	if l, err := strconv.Atoi(limitStr); err == nil && l > 0 {
		limit = int32(l)
	}
	offset := int32(0)
	if o, err := strconv.Atoi(offsetStr); err == nil && o >= 0 {
		offset = int32(o)
	}

	res, err := h.bridge.ListAccounts(ctx, &billingv1.ListAccountsRequest{
		Limit:  limit,
		Offset: offset,
		Type:   accType,
	})
	if err != nil {
		c.Error(apperror.Wrap(apperror.ErrInternalServer, "failed to list accounts", consts.StatusInternalServerError, err))
		return
	}

	c.JSON(consts.StatusOK, res)
}

func (h *FinanceHandler) CreateAccount(ctx context.Context, c *app.RequestContext) {
	var req struct {
		Code     string `json:"code"`
		Name     string `json:"name"`
		Type     string `json:"type"`
		Operator string `json:"operator"`
	}
	if err := c.BindJSON(&req); err != nil {
		c.Error(apperror.Wrap(apperror.ErrInvalidInput, "invalid request body", consts.StatusBadRequest, err))
		return
	}
	if req.Code == "" || req.Name == "" || req.Type == "" {
		c.Error(apperror.New(apperror.ErrInvalidInput, "code, name, and type are required", consts.StatusBadRequest))
		return
	}

	op := req.Operator
	if op == "" {
		op = "api"
	}

	res, err := h.bridge.CreateAccount(ctx, &billingv1.CreateAccountRequest{
		Code:     req.Code,
		Name:     req.Name,
		Type:     req.Type,
		Operator: op,
	})
	if err != nil {
		c.Error(apperror.Wrap(apperror.ErrInternalServer, "failed to create account", consts.StatusInternalServerError, err))
		return
	}

	c.JSON(consts.StatusCreated, res)
}

func (h *FinanceHandler) RecordPaymentReceipt(ctx context.Context, c *app.RequestContext) {
	var req struct {
		CustomerID    string `json:"customer_id"`
		InvoiceID     string `json:"invoice_id"`
		Amount        int64  `json:"amount"`
		PaymentMethod string `json:"payment_method"`
		Reference     string `json:"reference"`
		Operator      string `json:"operator"`
	}
	if err := c.BindJSON(&req); err != nil {
		c.Error(apperror.Wrap(apperror.ErrInvalidInput, "invalid request body", consts.StatusBadRequest, err))
		return
	}
	if req.CustomerID == "" || req.Amount <= 0 {
		c.Error(apperror.New(apperror.ErrInvalidInput, "customer_id and positive amount are required", consts.StatusBadRequest))
		return
	}

	op := req.Operator
	if op == "" {
		op = "api"
	}

	res, err := h.bridge.RecordPaymentReceipt(ctx, &billingv1.RecordPaymentReceiptRequest{
		CustomerId:    req.CustomerID,
		InvoiceId:     req.InvoiceID,
		Amount:        req.Amount,
		PaymentMethod: req.PaymentMethod,
		Reference:     req.Reference,
		Operator:      op,
	})
	if err != nil {
		c.Error(apperror.Wrap(apperror.ErrInternalServer, "failed to record payment receipt", consts.StatusInternalServerError, err))
		return
	}

	c.JSON(consts.StatusCreated, res)
}

func (h *FinanceHandler) RecordVendorPayment(ctx context.Context, c *app.RequestContext) {
	var req struct {
		VendorID      string `json:"vendor_id"`
		Amount        int64  `json:"amount"`
		PaymentMethod string `json:"payment_method"`
		Reference     string `json:"reference"`
		Operator      string `json:"operator"`
	}
	if err := c.BindJSON(&req); err != nil {
		c.Error(apperror.Wrap(apperror.ErrInvalidInput, "invalid request body", consts.StatusBadRequest, err))
		return
	}
	if req.VendorID == "" || req.Amount <= 0 {
		c.Error(apperror.New(apperror.ErrInvalidInput, "vendor_id and positive amount are required", consts.StatusBadRequest))
		return
	}

	op := req.Operator
	if op == "" {
		op = "api"
	}

	res, err := h.bridge.RecordVendorPayment(ctx, &billingv1.RecordVendorPaymentRequest{
		VendorId:      req.VendorID,
		Amount:        req.Amount,
		PaymentMethod: req.PaymentMethod,
		Reference:     req.Reference,
		Operator:      op,
	})
	if err != nil {
		c.Error(apperror.Wrap(apperror.ErrInternalServer, "failed to record vendor payment", consts.StatusInternalServerError, err))
		return
	}

	c.JSON(consts.StatusCreated, res)
}

func (h *FinanceHandler) SubmitExpenseClaim(ctx context.Context, c *app.RequestContext) {
	var req struct {
		EmployeeID  string `json:"employee_id"`
		AccountCode string `json:"account_code"`
		Amount      int64  `json:"amount"`
		Description string `json:"description"`
		Operator    string `json:"operator"`
	}
	if err := c.BindJSON(&req); err != nil {
		c.Error(apperror.Wrap(apperror.ErrInvalidInput, "invalid request body", consts.StatusBadRequest, err))
		return
	}
	if req.EmployeeID == "" || req.AccountCode == "" || req.Amount <= 0 {
		c.Error(apperror.New(apperror.ErrInvalidInput, "employee_id, account_code, and positive amount are required", consts.StatusBadRequest))
		return
	}

	op := req.Operator
	if op == "" {
		op = req.EmployeeID
	}

	res, err := h.bridge.SubmitExpenseClaim(ctx, &billingv1.SubmitExpenseClaimRequest{
		EmployeeId:  req.EmployeeID,
		AccountCode: req.AccountCode,
		Amount:      req.Amount,
		Description: req.Description,
		Operator:    op,
	})
	if err != nil {
		c.Error(apperror.Wrap(apperror.ErrInternalServer, "failed to submit expense claim", consts.StatusInternalServerError, err))
		return
	}

	c.JSON(consts.StatusCreated, res)
}

func (h *FinanceHandler) ApproveExpenseClaim(ctx context.Context, c *app.RequestContext) {
	id := c.Param("id")
	if id == "" {
		c.Error(apperror.New(apperror.ErrInvalidInput, "expense claim id is required", consts.StatusBadRequest))
		return
	}

	var req struct {
		Operator string `json:"operator"`
	}
	_ = c.BindJSON(&req)
	op := req.Operator
	if op == "" {
		op = "manager"
	}

	res, err := h.bridge.ApproveExpenseClaim(ctx, &billingv1.ApproveExpenseClaimRequest{
		Id:       id,
		Operator: op,
	})
	if err != nil {
		c.Error(apperror.Wrap(apperror.ErrInternalServer, "failed to approve expense claim", consts.StatusInternalServerError, err))
		return
	}

	c.JSON(consts.StatusOK, res)
}

func (h *FinanceHandler) ListExpenseClaims(ctx context.Context, c *app.RequestContext) {
	limitStr := c.DefaultQuery("limit", "50")
	offsetStr := c.DefaultQuery("offset", "0")
	status := c.Query("status")

	limit := int32(50)
	if l, err := strconv.Atoi(limitStr); err == nil && l > 0 {
		limit = int32(l)
	}
	offset := int32(0)
	if o, err := strconv.Atoi(offsetStr); err == nil && o >= 0 {
		offset = int32(o)
	}

	res, err := h.bridge.ListExpenseClaims(ctx, &billingv1.ListExpenseClaimsRequest{
		Limit:  limit,
		Offset: offset,
		Status: status,
	})
	if err != nil {
		c.Error(apperror.Wrap(apperror.ErrInternalServer, "failed to list expense claims", consts.StatusInternalServerError, err))
		return
	}

	c.JSON(consts.StatusOK, res)
}
