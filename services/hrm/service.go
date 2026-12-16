package hrm

import (
	"context"
	"errors"
	"fmt"
	"time"

	"grove/internal/cache"
	"grove/internal/db"
	"grove/internal/id"
	hrmv1 "grove/kitex_gen/hrm/v1"
)

const (
	deptCachePrefix     = "hrm:dept:"
	empCachePrefix      = "hrm:emp:"
	empUserCachePrefix  = "hrm:emp:user:"
	hrmCacheTTL         = 10 * time.Minute
)

// Option configures Service with optional dependencies.
type Option func(*Service)

// WithCache injects L1 Client-Side Caching into HRMService.
func WithCache(c cache.Cache) Option {
	return func(s *Service) {
		s.cache = c
	}
}

// WithKRLaborRepo injects KRLaborRepository (optional; falls back to repo type assertion).
func WithKRLaborRepo(r db.KRLaborRepository) Option {
	return func(s *Service) {
		s.krLabor = r
	}
}

// Service implements HRMService for Kitex RPC and monolith dispatch.
type Service struct {
	hrmv1.UnimplementedHRMServiceServer
	repo    db.HRMRepository
	krLabor db.KRLaborRepository
	cache   cache.Cache
}

// NewService creates a new HRM domain service backed by db.HRMRepository.
func NewService(repo db.HRMRepository, opts ...Option) *Service {
	s := &Service{
		repo: repo,
	}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// CreateDepartment registers a new organizational unit.
func (s *Service) CreateDepartment(ctx context.Context, req *hrmv1.CreateDepartmentRequest) (*hrmv1.CreateDepartmentResponse, error) {
	if req == nil {
		return nil, errors.New("request cannot be nil")
	}
	if req.Code == "" {
		return nil, errors.New("department code is required")
	}
	if req.Name == "" {
		return nil, errors.New("department name is required")
	}

	dept := &db.Department{
		ID:        id.NewWithPrefix("dept_"),
		Code:      req.Code,
		Name:      req.Name,
		ParentID:  req.ParentId,
		ManagerID: req.ManagerId,
		CreatedBy: req.CreatedBy,
		UpdatedBy: req.CreatedBy,
	}
	if dept.CreatedBy == "" {
		dept.CreatedBy = "system"
		dept.UpdatedBy = "system"
	}

	if err := s.repo.CreateDepartment(ctx, dept); err != nil {
		return nil, fmt.Errorf("failed to create department: %w", err)
	}

	return &hrmv1.CreateDepartmentResponse{
		Item: toProtoDepartment(dept),
	}, nil
}

// GetDepartment retrieves a department by ID with L1 cache support.
func (s *Service) GetDepartment(ctx context.Context, req *hrmv1.GetDepartmentRequest) (*hrmv1.GetDepartmentResponse, error) {
	if req == nil || req.Id == "" {
		return nil, errors.New("department id is required")
	}

	if s.cache != nil {
		cacheKey := deptCachePrefix + req.Id
		var protoDept hrmv1.Department
		err := s.cache.GetOrCompute(ctx, cacheKey, &protoDept, hrmCacheTTL, func(c context.Context) (any, error) {
			dept, err := s.repo.GetDepartment(c, req.Id)
			if err != nil {
				return nil, err
			}
			return toProtoDepartment(dept), nil
		})
		if err == nil {
			return &hrmv1.GetDepartmentResponse{Item: &protoDept}, nil
		}
	}

	dept, err := s.repo.GetDepartment(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	return &hrmv1.GetDepartmentResponse{Item: toProtoDepartment(dept)}, nil
}

// ListDepartments lists all departments with pagination.
func (s *Service) ListDepartments(ctx context.Context, req *hrmv1.ListDepartmentsRequest) (*hrmv1.ListDepartmentsResponse, error) {
	limit := int32(50)
	offset := int32(0)
	if req != nil {
		if req.Limit > 0 {
			limit = req.Limit
		}
		if req.Offset >= 0 {
			offset = req.Offset
		}
	}

	items, total, err := s.repo.ListDepartments(ctx, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("failed to list departments: %w", err)
	}

	protoItems := make([]*hrmv1.Department, len(items))
	for i, d := range items {
		protoItems[i] = toProtoDepartment(d)
	}

	return &hrmv1.ListDepartmentsResponse{
		Items: protoItems,
		Total: total,
	}, nil
}

// CreateEmployee registers a new employee master record.
func (s *Service) CreateEmployee(ctx context.Context, req *hrmv1.CreateEmployeeRequest) (*hrmv1.CreateEmployeeResponse, error) {
	if req == nil {
		return nil, errors.New("request cannot be nil")
	}
	if req.EmployeeNumber == "" {
		return nil, errors.New("employee_number is required")
	}
	if req.Name == "" {
		return nil, errors.New("name is required")
	}

	var hireDate time.Time
	if req.HireDate != "" {
		t, err := time.Parse("2006-01-02", req.HireDate)
		if err == nil {
			hireDate = t
		}
	}
	if hireDate.IsZero() {
		hireDate = time.Now()
	}

	position := req.Position
	if position == "" {
		position = "STAFF"
	}

	emp := &db.Employee{
		ID:             id.NewWithPrefix("emp_"),
		UserID:         req.UserId,
		EmployeeNumber: req.EmployeeNumber,
		Name:           req.Name,
		Email:          req.Email,
		Phone:          req.Phone,
		DepartmentID:   req.DepartmentId,
		Position:       position,
		Status:         "ACTIVE",
		HireDate:       hireDate,
		CreatedBy:      req.CreatedBy,
		UpdatedBy:      req.CreatedBy,
	}
	if emp.CreatedBy == "" {
		emp.CreatedBy = "system"
		emp.UpdatedBy = "system"
	}

	if err := s.repo.CreateEmployee(ctx, emp); err != nil {
		return nil, fmt.Errorf("failed to create employee: %w", err)
	}

	return &hrmv1.CreateEmployeeResponse{
		Item: toProtoEmployee(emp),
	}, nil
}

// GetEmployee retrieves an employee by ID with L1 CSC caching.
func (s *Service) GetEmployee(ctx context.Context, req *hrmv1.GetEmployeeRequest) (*hrmv1.GetEmployeeResponse, error) {
	if req == nil || req.Id == "" {
		return nil, errors.New("employee id is required")
	}

	if s.cache != nil {
		cacheKey := empCachePrefix + req.Id
		var protoEmp hrmv1.Employee
		err := s.cache.GetOrCompute(ctx, cacheKey, &protoEmp, hrmCacheTTL, func(c context.Context) (any, error) {
			emp, err := s.repo.GetEmployee(c, req.Id)
			if err != nil {
				return nil, err
			}
			return toProtoEmployee(emp), nil
		})
		if err == nil {
			return &hrmv1.GetEmployeeResponse{Item: &protoEmp}, nil
		}
	}

	emp, err := s.repo.GetEmployee(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	return &hrmv1.GetEmployeeResponse{Item: toProtoEmployee(emp)}, nil
}

// GetEmployeeByUserID retrieves an employee linked to a PocketBase user ID.
func (s *Service) GetEmployeeByUserID(ctx context.Context, req *hrmv1.GetEmployeeByUserIDRequest) (*hrmv1.GetEmployeeByUserIDResponse, error) {
	if req == nil || req.UserId == "" {
		return nil, errors.New("user_id is required")
	}

	if s.cache != nil {
		cacheKey := empUserCachePrefix + req.UserId
		var protoEmp hrmv1.Employee
		err := s.cache.GetOrCompute(ctx, cacheKey, &protoEmp, hrmCacheTTL, func(c context.Context) (any, error) {
			emp, err := s.repo.GetEmployeeByUserID(c, req.UserId)
			if err != nil {
				return nil, err
			}
			return toProtoEmployee(emp), nil
		})
		if err == nil {
			return &hrmv1.GetEmployeeByUserIDResponse{Item: &protoEmp}, nil
		}
	}

	emp, err := s.repo.GetEmployeeByUserID(ctx, req.UserId)
	if err != nil {
		return nil, err
	}
	return &hrmv1.GetEmployeeByUserIDResponse{Item: toProtoEmployee(emp)}, nil
}

// ListEmployees retrieves employee records with optional department and status filters.
func (s *Service) ListEmployees(ctx context.Context, req *hrmv1.ListEmployeesRequest) (*hrmv1.ListEmployeesResponse, error) {
	deptID := ""
	status := ""
	limit := int32(50)
	offset := int32(0)
	if req != nil {
		deptID = req.DepartmentId
		status = req.Status
		if req.Limit > 0 {
			limit = req.Limit
		}
		if req.Offset >= 0 {
			offset = req.Offset
		}
	}

	items, total, err := s.repo.ListEmployees(ctx, deptID, status, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("failed to list employees: %w", err)
	}

	protoItems := make([]*hrmv1.Employee, len(items))
	for i, e := range items {
		protoItems[i] = toProtoEmployee(e)
	}

	return &hrmv1.ListEmployeesResponse{
		Items: protoItems,
		Total: total,
	}, nil
}

// UpdateEmployeeStatus updates an employee's status and invalidates relevant caches.
func (s *Service) UpdateEmployeeStatus(ctx context.Context, req *hrmv1.UpdateEmployeeStatusRequest) (*hrmv1.UpdateEmployeeStatusResponse, error) {
	if req == nil || req.Id == "" {
		return nil, errors.New("employee id is required")
	}
	if req.Status == "" {
		return nil, errors.New("status is required")
	}

	updatedBy := req.UpdatedBy
	if updatedBy == "" {
		updatedBy = "system"
	}

	updated, err := s.repo.UpdateEmployeeStatus(ctx, req.Id, req.Status, updatedBy)
	if err != nil {
		return nil, fmt.Errorf("failed to update employee status: %w", err)
	}

	if s.cache != nil {
		_ = s.cache.Delete(ctx, empCachePrefix+req.Id)
		if updated.UserID != "" {
			_ = s.cache.Delete(ctx, empUserCachePrefix+updated.UserID)
		}
	}

	return &hrmv1.UpdateEmployeeStatusResponse{
		Item: toProtoEmployee(updated),
	}, nil
}

// RecordAttendance creates or updates a daily attendance check-in/out log.
func (s *Service) RecordAttendance(ctx context.Context, req *hrmv1.RecordAttendanceRequest) (*hrmv1.RecordAttendanceResponse, error) {
	if req == nil {
		return nil, errors.New("request cannot be nil")
	}
	if req.EmployeeId == "" {
		return nil, errors.New("employee_id is required")
	}

	var workDate time.Time
	if req.WorkDate != "" {
		t, err := time.Parse("2006-01-02", req.WorkDate)
		if err == nil {
			workDate = t
		}
	}
	if workDate.IsZero() {
		workDate = time.Now()
	}

	status := req.Status
	if status == "" {
		status = "PRESENT"
	}

	createdBy := req.CreatedBy
	if createdBy == "" {
		createdBy = "system"
	}

	att := &db.Attendance{
		ID:         id.NewWithPrefix("att_"),
		EmployeeID: req.EmployeeId,
		WorkDate:   workDate,
		CheckIn:    req.CheckIn,
		CheckOut:   req.CheckOut,
		Status:     status,
		Notes:      req.Notes,
		CreatedBy:  createdBy,
	}

	saved, err := s.repo.RecordAttendance(ctx, att)
	if err != nil {
		return nil, fmt.Errorf("failed to record attendance: %w", err)
	}

	return &hrmv1.RecordAttendanceResponse{
		Item: toProtoAttendance(saved),
	}, nil
}

// ListAttendances lists attendance records with optional employee and date filters.
func (s *Service) ListAttendances(ctx context.Context, req *hrmv1.ListAttendancesRequest) (*hrmv1.ListAttendancesResponse, error) {
	empID := ""
	var workDate *time.Time
	limit := int32(50)
	offset := int32(0)

	if req != nil {
		empID = req.EmployeeId
		if req.WorkDate != "" {
			if t, err := time.Parse("2006-01-02", req.WorkDate); err == nil {
				workDate = &t
			}
		}
		if req.Limit > 0 {
			limit = req.Limit
		}
		if req.Offset >= 0 {
			offset = req.Offset
		}
	}

	items, total, err := s.repo.ListAttendances(ctx, empID, workDate, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("failed to list attendances: %w", err)
	}

	protoItems := make([]*hrmv1.Attendance, len(items))
	for i, a := range items {
		protoItems[i] = toProtoAttendance(a)
	}

	return &hrmv1.ListAttendancesResponse{
		Items: protoItems,
		Total: total,
	}, nil
}

// --- Proto Mappings ---

func toProtoDepartment(d *db.Department) *hrmv1.Department {
	if d == nil {
		return nil
	}
	return &hrmv1.Department{
		Id:        d.ID,
		Code:      d.Code,
		Name:      d.Name,
		ParentId:  d.ParentID,
		ManagerId: d.ManagerID,
		CreatedAt: d.CreatedAt.Format(time.RFC3339),
		CreatedBy: d.CreatedBy,
		UpdatedAt: d.UpdatedAt.Format(time.RFC3339),
		UpdatedBy: d.UpdatedBy,
	}
}

func toProtoEmployee(e *db.Employee) *hrmv1.Employee {
	if e == nil {
		return nil
	}
	hireDateStr := ""
	if !e.HireDate.IsZero() {
		hireDateStr = e.HireDate.Format("2006-01-02")
	}
	return &hrmv1.Employee{
		Id:             e.ID,
		UserId:         e.UserID,
		EmployeeNumber: e.EmployeeNumber,
		Name:           e.Name,
		Email:          e.Email,
		Phone:          e.Phone,
		DepartmentId:   e.DepartmentID,
		Position:       e.Position,
		Status:         e.Status,
		HireDate:       hireDateStr,
		CreatedAt:      e.CreatedAt.Format(time.RFC3339),
		CreatedBy:      e.CreatedBy,
		UpdatedAt:      e.UpdatedAt.Format(time.RFC3339),
		UpdatedBy:      e.UpdatedBy,
	}
}

func toProtoAttendance(a *db.Attendance) *hrmv1.Attendance {
	if a == nil {
		return nil
	}
	workDateStr := ""
	if !a.WorkDate.IsZero() {
		workDateStr = a.WorkDate.Format("2006-01-02")
	}
	return &hrmv1.Attendance{
		Id:         a.ID,
		EmployeeId: a.EmployeeID,
		WorkDate:   workDateStr,
		CheckIn:    a.CheckIn,
		CheckOut:   a.CheckOut,
		Status:     a.Status,
		Notes:      a.Notes,
		CreatedAt:  a.CreatedAt.Format(time.RFC3339),
		CreatedBy:  a.CreatedBy,
	}
}
