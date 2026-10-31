package hrm_test

import (
	"context"
	"testing"
	"time"

	"grove/internal/cache"
	"grove/internal/hermetic"
	hrmv1 "grove/kitex_gen/hrm/v1"
	"grove/services/hrm"
)

func TestHRMService_Lifecycle(t *testing.T) {
	ctx := context.Background()
	reg := hermetic.NewMemoryRegistry()
	c := cache.NewMemoryCache()
	defer c.Close()

	svc := hrm.NewService(reg.HRM(), hrm.WithCache(c))

	// 1. List seeded departments
	listDeptsRes, err := svc.ListDepartments(ctx, &hrmv1.ListDepartmentsRequest{})
	if err != nil {
		t.Fatalf("failed to list departments: %v", err)
	}
	if listDeptsRes.Total < 4 {
		t.Errorf("expected at least 4 seeded departments, got %d", listDeptsRes.Total)
	}

	// 2. Create new department
	createDeptRes, err := svc.CreateDepartment(ctx, &hrmv1.CreateDepartmentRequest{
		Code:      "DESIGN",
		Name:      "디자인팀",
		CreatedBy: "admin",
	})
	if err != nil {
		t.Fatalf("failed to create department: %v", err)
	}
	if createDeptRes.Item.Code != "DESIGN" {
		t.Errorf("expected code DESIGN, got %s", createDeptRes.Item.Code)
	}

	// 3. Get department (L1 cache populates)
	getDeptRes, err := svc.GetDepartment(ctx, &hrmv1.GetDepartmentRequest{Id: createDeptRes.Item.Id})
	if err != nil {
		t.Fatalf("failed to get department: %v", err)
	}
	if getDeptRes.Item.Name != "디자인팀" {
		t.Errorf("expected name 디자인팀, got %s", getDeptRes.Item.Name)
	}

	// 4. Create new employee
	createEmpRes, err := svc.CreateEmployee(ctx, &hrmv1.CreateEmployeeRequest{
		UserId:         "usr_charlie",
		EmployeeNumber: "EMP-2026-042",
		Name:           "김철수",
		Email:          "charlie@grove.io",
		DepartmentId:   createDeptRes.Item.Id,
		Position:       "SENIOR_DESIGNER",
		HireDate:       "2026-03-01",
		CreatedBy:      "admin",
	})
	if err != nil {
		t.Fatalf("failed to create employee: %v", err)
	}
	if createEmpRes.Item.Name != "김철수" {
		t.Errorf("expected employee 김철수, got %s", createEmpRes.Item.Name)
	}

	// 5. Get employee by user ID (IdP linkage)
	getByUserRes, err := svc.GetEmployeeByUserID(ctx, &hrmv1.GetEmployeeByUserIDRequest{
		UserId: "usr_charlie",
	})
	if err != nil {
		t.Fatalf("failed to get employee by user id: %v", err)
	}
	if getByUserRes.Item.Id != createEmpRes.Item.Id {
		t.Errorf("expected id %s, got %s", createEmpRes.Item.Id, getByUserRes.Item.Id)
	}

	// 6. Update employee status
	updateRes, err := svc.UpdateEmployeeStatus(ctx, &hrmv1.UpdateEmployeeStatusRequest{
		Id:        createEmpRes.Item.Id,
		Status:    "ON_LEAVE",
		UpdatedBy: "hr_admin",
	})
	if err != nil {
		t.Fatalf("failed to update status: %v", err)
	}
	if updateRes.Item.Status != "ON_LEAVE" {
		t.Errorf("expected status ON_LEAVE, got %s", updateRes.Item.Status)
	}

	// 7. Record attendance
	today := time.Now().Format("2006-01-02")
	attRes, err := svc.RecordAttendance(ctx, &hrmv1.RecordAttendanceRequest{
		EmployeeId: createEmpRes.Item.Id,
		WorkDate:   today,
		CheckIn:    "08:58",
		CheckOut:   "18:02",
		Status:     "PRESENT",
		Notes:      "Normal work day",
		CreatedBy:  "charlie",
	})
	if err != nil {
		t.Fatalf("failed to record attendance: %v", err)
	}
	if attRes.Item.CheckIn != "08:58" {
		t.Errorf("expected check_in 08:58, got %s", attRes.Item.CheckIn)
	}

	// 8. List attendance
	listAttRes, err := svc.ListAttendances(ctx, &hrmv1.ListAttendancesRequest{
		EmployeeId: createEmpRes.Item.Id,
	})
	if err != nil {
		t.Fatalf("failed to list attendances: %v", err)
	}
	if listAttRes.Total != 1 {
		t.Errorf("expected 1 attendance record, got %d", listAttRes.Total)
	}
}
