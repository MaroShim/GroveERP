package hrm_test

import (
	"context"
	"testing"
	"time"

	"grove/internal/hermetic"
	"grove/services/hrm"
)

func TestHRM_AnnualLeaveAndOvertimeLifecycle(t *testing.T) {
	ctx := context.Background()
	reg := hermetic.NewMemoryRegistry()
	svc := hrm.NewService(reg.HRM(), hrm.WithKRLaborRepo(reg.KRLabor()))

	// 1. Accrue 15 days for 1-year employee
	bal, err := svc.AccrueAnnualLeave(ctx, hrm.AccrueAnnualLeaveInput{
		EmployeeID:     "emp_01",
		FiscalYear:     2026,
		HireDate:       time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC),
		TargetDate:     time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		AttendanceRate: 0.95,
		Operator:       "hr_admin",
	})
	if err != nil || bal.RemainingDays != 15 {
		t.Fatalf("expected 15 remaining days, got %+v (err=%v)", bal, err)
	}

	// 2. Request 1.5 days & approve atomically
	req, err := svc.RequestLeave(ctx, hrm.RequestLeaveInput{
		EmployeeID: "emp_01",
		FiscalYear: 2026,
		LeaveType:  "HALF_AM",
		StartDate:  "2026-03-10",
		EndDate:    "2026-03-11",
		Days:       1.5,
		Reason:     "Family event",
	})
	if err != nil {
		t.Fatalf("RequestLeave failed: %v", err)
	}
	approved, updatedBal, err := svc.ApproveLeave(ctx, req.ID, "manager_01")
	if err != nil {
		t.Fatalf("ApproveLeave failed: %v", err)
	}
	if approved.Status != "APPROVED" || updatedBal.RemainingDays != 13.5 {
		t.Fatalf("unexpected leave approval state: req=%+v bal=%+v", approved, updatedBal)
	}
	// Duplicate approval must fail
	if _, _, err := svc.ApproveLeave(ctx, req.ID, "manager_01"); err == nil {
		t.Fatal("expected duplicate ApproveLeave to fail")
	}

	// 3. Record overtime (>52h warning) and approve
	ot, err := svc.RecordOvertime(ctx, hrm.RecordOvertimeInput{
		EmployeeID:          "emp_01",
		WorkDate:            "2026-03-12",
		PeriodMonth:         "2026-03",
		MonthlyOrdinaryWage: 4180000, // 20,000/hr
		OvertimeMinutes:     120,     // 60,000
		NightMinutes:        60,      // 10,000
		WeeklyTotalMinutes:  55 * 60,
	})
	if err != nil {
		t.Fatalf("RecordOvertime failed: %v", err)
	}
	if !ot.Weekly52hExceeded || ot.ComputedPay != 70000 {
		t.Fatalf("expected 52h warning and 70000 pay, got %+v", ot)
	}
	otApp, err := svc.ApproveOvertime(ctx, ot.ID, "manager_01")
	if err != nil || otApp.Status != "APPROVED" {
		t.Fatalf("ApproveOvertime failed: %v", err)
	}
}
