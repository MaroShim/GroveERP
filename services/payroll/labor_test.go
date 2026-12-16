package payroll_test

import (
	"context"
	"testing"
	"time"

	"grove/internal/hermetic"
	"grove/internal/l10n/kr"
	payrollv1 "grove/kitex_gen/payroll/v1"
	"grove/services/hrm"
	"grove/services/payroll"
)

func TestPayroll_OvertimeIntegrationAndSeveranceJournal(t *testing.T) {
	ctx := context.Background()
	reg := hermetic.NewMemoryRegistry()

	hrmSvc := hrm.NewService(reg.HRM(), hrm.WithKRLaborRepo(reg.KRLabor()))
	paySvc := payroll.NewService(
		reg.Payroll(),
		payroll.WithBillingRepo(reg.Billing()),
		payroll.WithKRLaborRepo(reg.KRLabor()),
	)

	// 1. Salary structure + approved overtime for 2026-04
	_, err := paySvc.CreateSalaryStructure(ctx, &payrollv1.CreateSalaryStructureRequest{
		EmployeeId:         "emp_ot_01",
		BaseSalary:         4180000,
		MealAllowance:      200000,
		TransportAllowance: 100000,
	})
	if err != nil {
		t.Fatalf("CreateSalaryStructure failed: %v", err)
	}

	ot, err := hrmSvc.RecordOvertime(ctx, hrm.RecordOvertimeInput{
		EmployeeID:          "emp_ot_01",
		WorkDate:            "2026-04-05",
		PeriodMonth:         "2026-04",
		MonthlyOrdinaryWage: 4180000,
		OvertimeMinutes:     120, // +60,000
	})
	if err != nil {
		t.Fatalf("RecordOvertime failed: %v", err)
	}
	if _, err := hrmSvc.ApproveOvertime(ctx, ot.ID, "mgr"); err != nil {
		t.Fatalf("ApproveOvertime failed: %v", err)
	}

	runRes, err := paySvc.CreatePayrollRun(ctx, &payrollv1.CreatePayrollRunRequest{
		PeriodMonth: "2026-04",
		EmployeeIds: []string{"emp_ot_01"},
	})
	if err != nil {
		t.Fatalf("CreatePayrollRun failed: %v", err)
	}
	if len(runRes.Payslips) != 1 || runRes.Payslips[0].BaseSalary != 4240000 {
		t.Fatalf("expected BaseSalary 4240000 (4180000+60000), got %+v", runRes.Payslips)
	}

	// 2. Severance settlement + WORM balanced journal
	sev, err := paySvc.SettleSeverance(ctx, payroll.SettleSeveranceInput{
		EmployeeID:           "emp_ot_01",
		HireDate:             time.Date(2022, 1, 1, 0, 0, 0, 0, time.UTC),
		RetireDate:           time.Date(2026, 4, 15, 0, 0, 0, 0, time.UTC),
		ThreeMonthTotalWages: 12600000,
		ThreeMonthTotalDays:  90,
		DailyOrdinaryWage:    140000,
		Operator:             "hr_admin",
	})
	if err != nil {
		t.Fatalf("SettleSeverance failed: %v", err)
	}
	if sev.JournalEntryID == "" || sev.GrossSeverance <= 0 || sev.NetSeverance <= 0 {
		t.Fatalf("invalid severance settlement: %+v", sev)
	}

	je, err := reg.Billing().GetJournal(ctx, sev.JournalEntryID)
	if err != nil {
		t.Fatalf("expected severance journal %s: %v", sev.JournalEntryID, err)
	}
	if je.TotalAmount != sev.GrossSeverance {
		t.Fatalf("expected journal total %d, got %d", sev.GrossSeverance, je.TotalAmount)
	}
	if sev.NetSeverance+sev.IncomeTax+sev.LocalIncomeTax != sev.GrossSeverance {
		t.Fatalf("severance accounting identity mismatch: net+tax != gross (%+v)", sev)
	}

	// Duplicate settlement must be rejected idempotently
	if _, err := paySvc.SettleSeverance(ctx, payroll.SettleSeveranceInput{
		EmployeeID:           "emp_ot_01",
		HireDate:             time.Date(2022, 1, 1, 0, 0, 0, 0, time.UTC),
		RetireDate:           time.Date(2026, 4, 15, 0, 0, 0, 0, time.UTC),
		ThreeMonthTotalWages: 12600000,
	}); err == nil {
		t.Fatal("expected duplicate severance settlement to fail")
	}

	_ = kr.DefaultMonthlyBaseHours
}
