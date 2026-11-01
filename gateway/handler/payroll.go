package handler

import (
	"context"
	"strconv"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/protocol/consts"

	"grove/gateway/middleware"
	"grove/internal/apperror"
	"grove/internal/bridge"
	payrollv1 "grove/kitex_gen/payroll/v1"
)

type PayrollHandler struct {
	bridge bridge.PayrollBridge
}

func NewPayrollHandler(b bridge.PayrollBridge) *PayrollHandler {
	return &PayrollHandler{bridge: b}
}

// ListSalaryStructures returns paginated salary structures.
func (h *PayrollHandler) ListSalaryStructures(ctx context.Context, c *app.RequestContext) {
	limit := int32(50)
	offset := int32(0)
	if l, err := strconv.Atoi(c.DefaultQuery("limit", "50")); err == nil && l > 0 {
		limit = int32(l)
	}
	if o, err := strconv.Atoi(c.DefaultQuery("offset", "0")); err == nil && o >= 0 {
		offset = int32(o)
	}

	res, err := h.bridge.ListSalaryStructures(ctx, &payrollv1.ListSalaryStructuresRequest{
		Limit:  limit,
		Offset: offset,
	})
	if err != nil {
		c.Error(apperror.Wrap(apperror.ErrInternalServer, "failed to list salary structures", consts.StatusInternalServerError, err))
		return
	}
	c.JSON(consts.StatusOK, res)
}

// GetSalaryStructure returns the salary structure for an employee.
func (h *PayrollHandler) GetSalaryStructure(ctx context.Context, c *app.RequestContext) {
	empID := c.Param("employee_id")
	if empID == "" {
		c.Error(apperror.New(apperror.ErrInvalidInput, "employee_id is required", consts.StatusBadRequest))
		return
	}

	res, err := h.bridge.GetSalaryStructure(ctx, &payrollv1.GetSalaryStructureRequest{
		EmployeeId: empID,
	})
	if err != nil {
		c.Error(apperror.Wrap(apperror.ErrInternalServer, "failed to get salary structure", consts.StatusInternalServerError, err))
		return
	}
	c.JSON(consts.StatusOK, res)
}

// CreateSalaryStructure creates or updates an employee's salary structure master.
func (h *PayrollHandler) CreateSalaryStructure(ctx context.Context, c *app.RequestContext) {
	var req payrollv1.CreateSalaryStructureRequest
	if err := c.BindJSON(&req); err != nil {
		c.Error(apperror.Wrap(apperror.ErrInvalidInput, "invalid salary structure request payload", consts.StatusBadRequest, err))
		return
	}

	if user := middleware.GetCurrentUser(ctx); user != nil {
		req.Operator = user.Email
	}

	res, err := h.bridge.CreateSalaryStructure(ctx, &req)
	if err != nil {
		c.Error(apperror.Wrap(apperror.ErrInternalServer, "failed to create salary structure", consts.StatusInternalServerError, err))
		return
	}
	c.JSON(consts.StatusCreated, res)
}

// ListPayrollRuns returns paginated payroll runs.
func (h *PayrollHandler) ListPayrollRuns(ctx context.Context, c *app.RequestContext) {
	limit := int32(50)
	offset := int32(0)
	if l, err := strconv.Atoi(c.DefaultQuery("limit", "50")); err == nil && l > 0 {
		limit = int32(l)
	}
	if o, err := strconv.Atoi(c.DefaultQuery("offset", "0")); err == nil && o >= 0 {
		offset = int32(o)
	}

	res, err := h.bridge.ListPayrollRuns(ctx, &payrollv1.ListPayrollRunsRequest{
		Limit:  limit,
		Offset: offset,
	})
	if err != nil {
		c.Error(apperror.Wrap(apperror.ErrInternalServer, "failed to list payroll runs", consts.StatusInternalServerError, err))
		return
	}
	c.JSON(consts.StatusOK, res)
}

// GetPayrollRun returns a payroll run by ID.
func (h *PayrollHandler) GetPayrollRun(ctx context.Context, c *app.RequestContext) {
	id := c.Param("id")
	if id == "" {
		c.Error(apperror.New(apperror.ErrInvalidInput, "payroll run id is required", consts.StatusBadRequest))
		return
	}

	res, err := h.bridge.GetPayrollRun(ctx, &payrollv1.GetPayrollRunRequest{Id: id})
	if err != nil {
		c.Error(apperror.Wrap(apperror.ErrInternalServer, "failed to get payroll run", consts.StatusInternalServerError, err))
		return
	}
	c.JSON(consts.StatusOK, res)
}

// CreatePayrollRun triggers monthly payroll batch run.
func (h *PayrollHandler) CreatePayrollRun(ctx context.Context, c *app.RequestContext) {
	var req payrollv1.CreatePayrollRunRequest
	if err := c.BindJSON(&req); err != nil {
		c.Error(apperror.Wrap(apperror.ErrInvalidInput, "invalid payroll run request payload", consts.StatusBadRequest, err))
		return
	}

	if user := middleware.GetCurrentUser(ctx); user != nil {
		req.Operator = user.Email
	}

	res, err := h.bridge.CreatePayrollRun(ctx, &req)
	if err != nil {
		c.Error(apperror.Wrap(apperror.ErrInternalServer, "failed to create payroll run", consts.StatusInternalServerError, err))
		return
	}
	c.JSON(consts.StatusCreated, res)
}

// ApprovePayrollRun approves a payroll run and posts double-entry accounting journals.
func (h *PayrollHandler) ApprovePayrollRun(ctx context.Context, c *app.RequestContext) {
	id := c.Param("id")
	if id == "" {
		c.Error(apperror.New(apperror.ErrInvalidInput, "payroll run id is required", consts.StatusBadRequest))
		return
	}

	operator := "system"
	if user := middleware.GetCurrentUser(ctx); user != nil {
		operator = user.Email
	}

	res, err := h.bridge.ApprovePayrollRun(ctx, &payrollv1.ApprovePayrollRunRequest{
		Id:       id,
		Operator: operator,
	})
	if err != nil {
		c.Error(apperror.Wrap(apperror.ErrInternalServer, "failed to approve payroll run", consts.StatusInternalServerError, err))
		return
	}
	c.JSON(consts.StatusOK, res)
}

// ListPayslips returns payslips filtered by run ID or employee ID.
func (h *PayrollHandler) ListPayslips(ctx context.Context, c *app.RequestContext) {
	runID := c.Query("payroll_run_id")
	empID := c.Query("employee_id")
	limit := int32(50)
	offset := int32(0)
	if l, err := strconv.Atoi(c.DefaultQuery("limit", "50")); err == nil && l > 0 {
		limit = int32(l)
	}
	if o, err := strconv.Atoi(c.DefaultQuery("offset", "0")); err == nil && o >= 0 {
		offset = int32(o)
	}

	res, err := h.bridge.ListPayslips(ctx, &payrollv1.ListPayslipsRequest{
		PayrollRunId: runID,
		EmployeeId:   empID,
		Limit:        limit,
		Offset:       offset,
	})
	if err != nil {
		c.Error(apperror.Wrap(apperror.ErrInternalServer, "failed to list payslips", consts.StatusInternalServerError, err))
		return
	}
	c.JSON(consts.StatusOK, res)
}
