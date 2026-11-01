package payroll_test

import (
	"context"
	"testing"

	"grove/internal/hermetic"
	payrollv1 "grove/kitex_gen/payroll/v1"
	"grove/services/payroll"
)

func TestPayrollService_FullLifecycle(t *testing.T) {
	ctx := context.Background()
	memReg := hermetic.NewMemoryRegistry()
	svc := payroll.NewService(memReg.Payroll(), payroll.WithBillingRepo(memReg.Billing()))

	// 1. Create Salary Structure for Employee EMP-001
	// Base: 4,000,000, Meal: 200,000, Transport: 100,000
	structRes, err := svc.CreateSalaryStructure(ctx, &payrollv1.CreateSalaryStructureRequest{
		EmployeeId:         "EMP-001",
		BaseSalary:         4000000,
		MealAllowance:      200000,
		TransportAllowance: 100000,
		Operator:           "hr_admin",
	})
	if err != nil {
		t.Fatalf("failed to create salary structure: %v", err)
	}
	if structRes.Structure.EmployeeId != "EMP-001" {
		t.Fatalf("expected employee_id EMP-001, got %s", structRes.Structure.EmployeeId)
	}

	// 2. Query Salary Structure
	getRes, err := svc.GetSalaryStructure(ctx, &payrollv1.GetSalaryStructureRequest{
		EmployeeId: "EMP-001",
	})
	if err != nil {
		t.Fatalf("failed to get salary structure: %v", err)
	}
	if getRes.Structure.BaseSalary != 4000000 {
		t.Fatalf("expected base salary 4000000, got %d", getRes.Structure.BaseSalary)
	}

	// 3. Create Payroll Run for period 2026-11
	runRes, err := svc.CreatePayrollRun(ctx, &payrollv1.CreatePayrollRunRequest{
		PeriodMonth: "2026-11",
		Operator:    "hr_admin",
	})
	if err != nil {
		t.Fatalf("failed to create payroll run: %v", err)
	}

	run := runRes.Run
	if run.TotalGross != 4300000 {
		t.Fatalf("expected total gross 4300000, got %d", run.TotalGross)
	}

	// Non-taxable: meal 200,000 + transport 100,000 = 300,000
	// Taxable base: 4,300,000 - 300,000 = 4,000,000
	// National Pension (4.5%): 4,000,000 * 45 / 1000 = 180,000
	// Health Insurance (3.545%): 4,000,000 * 3545 / 100000 = 141,800
	// Employment Insurance (0.9%): 4,000,000 * 9 / 1000 = 36,000
	// Income Tax (3.0%): 4,000,000 * 3 / 100 = 120,000
	// Total Deductions = 180000 + 141800 + 36000 + 120000 = 477,800
	// Net Pay = 4,300,000 - 477,800 = 3,822,200
	if run.TotalDeduction != 477800 {
		t.Fatalf("expected total deduction 477800, got %d", run.TotalDeduction)
	}
	if run.TotalNet != 3822200 {
		t.Fatalf("expected total net 3822200, got %d", run.TotalNet)
	}
	if run.TotalGross != (run.TotalDeduction + run.TotalNet) {
		t.Fatalf("gross (%d) != deduction (%d) + net (%d)", run.TotalGross, run.TotalDeduction, run.TotalNet)
	}

	// 4. Approve Payroll Run (Generates balanced double-entry accounting journal)
	appRes, err := svc.ApprovePayrollRun(ctx, &payrollv1.ApprovePayrollRunRequest{
		Id:       run.Id,
		Operator: "cfo_user",
	})
	if err != nil {
		t.Fatalf("failed to approve payroll run: %v", err)
	}
	if appRes.JournalEntryId == "" {
		t.Fatalf("expected journal_entry_id to be generated, got empty")
	}

	// 5. Verify Journal Entry in Memory Ledger
	jEntry, err := memReg.Billing().GetJournal(ctx, appRes.JournalEntryId)
	if err != nil {
		t.Fatalf("failed to fetch journal entry: %v", err)
	}
	if jEntry == nil {
		t.Fatalf("expected non-nil journal entry")
	}
	if len(jEntry.Lines) != 3 {
		t.Fatalf("expected 3 journal lines (급여, 예수금, 보통예금), got %d", len(jEntry.Lines))
	}

	var sumDebit, sumCredit int64
	for _, l := range jEntry.Lines {
		sumDebit += l.DebitAmount
		sumCredit += l.CreditAmount
	}
	if sumDebit != sumCredit {
		t.Fatalf("journal entry unbalanced: debit %d != credit %d", sumDebit, sumCredit)
	}
	if sumDebit != 4300000 {
		t.Fatalf("expected balanced amount 4300000, got %d", sumDebit)
	}

	// 6. List Payslips
	slipsRes, err := svc.ListPayslips(ctx, &payrollv1.ListPayslipsRequest{
		PayrollRunId: run.Id,
	})
	if err != nil {
		t.Fatalf("failed to list payslips: %v", err)
	}
	if len(slipsRes.Payslips) != 1 {
		t.Fatalf("expected 1 payslip, got %d", len(slipsRes.Payslips))
	}
}
