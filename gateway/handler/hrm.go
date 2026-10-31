package handler

import (
	"context"
	"strconv"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/protocol/consts"

	"grove/gateway/middleware"
	"grove/internal/apperror"
	"grove/internal/bridge"
	hrmv1 "grove/kitex_gen/hrm/v1"
)

type HRMHandler struct {
	bridge bridge.HRMBridge
}

func NewHRMHandler(b bridge.HRMBridge) *HRMHandler {
	return &HRMHandler{bridge: b}
}

func (h *HRMHandler) ListDepartments(ctx context.Context, c *app.RequestContext) {
	limit := int32(50)
	offset := int32(0)
	if l, err := strconv.Atoi(c.DefaultQuery("limit", "50")); err == nil && l > 0 {
		limit = int32(l)
	}
	if o, err := strconv.Atoi(c.DefaultQuery("offset", "0")); err == nil && o >= 0 {
		offset = int32(o)
	}

	res, err := h.bridge.ListDepartments(ctx, &hrmv1.ListDepartmentsRequest{
		Limit:  limit,
		Offset: offset,
	})
	if err != nil {
		c.Error(apperror.Wrap(apperror.ErrInternalServer, "failed to list departments", consts.StatusInternalServerError, err))
		return
	}
	c.JSON(consts.StatusOK, res)
}

func (h *HRMHandler) CreateDepartment(ctx context.Context, c *app.RequestContext) {
	var req hrmv1.CreateDepartmentRequest
	if err := c.BindJSON(&req); err != nil {
		c.Error(apperror.Wrap(apperror.ErrInvalidInput, "invalid department request payload", consts.StatusBadRequest, err))
		return
	}

	if user := middleware.GetCurrentUser(ctx); user != nil {
		req.CreatedBy = user.Email
	}

	res, err := h.bridge.CreateDepartment(ctx, &req)
	if err != nil {
		c.Error(apperror.Wrap(apperror.ErrInternalServer, "failed to create department", consts.StatusInternalServerError, err))
		return
	}
	c.JSON(consts.StatusCreated, res)
}

func (h *HRMHandler) ListEmployees(ctx context.Context, c *app.RequestContext) {
	limit := int32(50)
	offset := int32(0)
	if l, err := strconv.Atoi(c.DefaultQuery("limit", "50")); err == nil && l > 0 {
		limit = int32(l)
	}
	if o, err := strconv.Atoi(c.DefaultQuery("offset", "0")); err == nil && o >= 0 {
		offset = int32(o)
	}

	res, err := h.bridge.ListEmployees(ctx, &hrmv1.ListEmployeesRequest{
		DepartmentId: c.Query("department_id"),
		Status:       c.Query("status"),
		Limit:        limit,
		Offset:       offset,
	})
	if err != nil {
		c.Error(apperror.Wrap(apperror.ErrInternalServer, "failed to list employees", consts.StatusInternalServerError, err))
		return
	}
	c.JSON(consts.StatusOK, res)
}

func (h *HRMHandler) GetEmployee(ctx context.Context, c *app.RequestContext) {
	id := c.Param("id")
	if id == "" {
		c.Error(apperror.New(apperror.ErrInvalidInput, "employee id is required", consts.StatusBadRequest))
		return
	}

	res, err := h.bridge.GetEmployee(ctx, &hrmv1.GetEmployeeRequest{Id: id})
	if err != nil {
		c.Error(apperror.Wrap(apperror.ErrNotFound, "employee not found", consts.StatusNotFound, err))
		return
	}
	c.JSON(consts.StatusOK, res)
}

func (h *HRMHandler) CreateEmployee(ctx context.Context, c *app.RequestContext) {
	var req hrmv1.CreateEmployeeRequest
	if err := c.BindJSON(&req); err != nil {
		c.Error(apperror.Wrap(apperror.ErrInvalidInput, "invalid employee request payload", consts.StatusBadRequest, err))
		return
	}

	if user := middleware.GetCurrentUser(ctx); user != nil {
		req.CreatedBy = user.Email
	}

	res, err := h.bridge.CreateEmployee(ctx, &req)
	if err != nil {
		c.Error(apperror.Wrap(apperror.ErrInternalServer, "failed to create employee", consts.StatusInternalServerError, err))
		return
	}
	c.JSON(consts.StatusCreated, res)
}

func (h *HRMHandler) UpdateEmployeeStatus(ctx context.Context, c *app.RequestContext) {
	id := c.Param("id")
	var req hrmv1.UpdateEmployeeStatusRequest
	if err := c.BindJSON(&req); err != nil {
		c.Error(apperror.Wrap(apperror.ErrInvalidInput, "invalid employee status payload", consts.StatusBadRequest, err))
		return
	}
	req.Id = id
	if user := middleware.GetCurrentUser(ctx); user != nil {
		req.UpdatedBy = user.Email
	}

	res, err := h.bridge.UpdateEmployeeStatus(ctx, &req)
	if err != nil {
		c.Error(apperror.Wrap(apperror.ErrInternalServer, "failed to update employee status", consts.StatusInternalServerError, err))
		return
	}
	c.JSON(consts.StatusOK, res)
}

func (h *HRMHandler) RecordAttendance(ctx context.Context, c *app.RequestContext) {
	var req hrmv1.RecordAttendanceRequest
	if err := c.BindJSON(&req); err != nil {
		c.Error(apperror.Wrap(apperror.ErrInvalidInput, "invalid attendance payload", consts.StatusBadRequest, err))
		return
	}

	if user := middleware.GetCurrentUser(ctx); user != nil {
		req.CreatedBy = user.Email
	}

	res, err := h.bridge.RecordAttendance(ctx, &req)
	if err != nil {
		c.Error(apperror.Wrap(apperror.ErrInternalServer, "failed to record attendance", consts.StatusInternalServerError, err))
		return
	}
	c.JSON(consts.StatusOK, res)
}

func (h *HRMHandler) ListAttendances(ctx context.Context, c *app.RequestContext) {
	limit := int32(50)
	offset := int32(0)
	if l, err := strconv.Atoi(c.DefaultQuery("limit", "50")); err == nil && l > 0 {
		limit = int32(l)
	}
	if o, err := strconv.Atoi(c.DefaultQuery("offset", "0")); err == nil && o >= 0 {
		offset = int32(o)
	}

	res, err := h.bridge.ListAttendances(ctx, &hrmv1.ListAttendancesRequest{
		EmployeeId: c.Query("employee_id"),
		WorkDate:   c.Query("work_date"),
		Limit:      limit,
		Offset:     offset,
	})
	if err != nil {
		c.Error(apperror.Wrap(apperror.ErrInternalServer, "failed to list attendances", consts.StatusInternalServerError, err))
		return
	}
	c.JSON(consts.StatusOK, res)
}
