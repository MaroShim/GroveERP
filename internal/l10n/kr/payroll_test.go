package kr_test

import (
	"testing"

	"grove/internal/l10n"
	"grove/internal/l10n/kr"
)

func TestPayrollRules_CalculateDeductions(t *testing.T) {
	rules := kr.NewPayrollRules()

	// Scenario 1: Base Salary 4M KRW, Meal 200K, Transport 100K, 1 Dependent
	input := l10n.PayrollDeductionInput{
		BaseSalary:         4000000,
		MealAllowance:      200000,
		TransportAllowance: 100000,
		DependentsCount:    1,
	}

	res, err := rules.CalculateDeductions(input)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// 1. Verify Non-taxable allowance (200K meal + 100K transport = 300K)
	if res.TotalGross != 4300000 {
		t.Errorf("expected total gross 4.3M, got %d", res.TotalGross)
	}
	if res.NonTaxableAmount != 300000 {
		t.Errorf("expected non-taxable amount 300K, got %d", res.NonTaxableAmount)
	}
	if res.TaxableGross != 4000000 {
		t.Errorf("expected taxable gross 4.0M, got %d", res.TaxableGross)
	}

	// 2. Verify 4-Insurances
	// National pension: 4M * 4.5% = 180,000 KRW
	if res.NationalPension != 180000 {
		t.Errorf("expected national pension 180,000, got %d", res.NationalPension)
	}
	// Health insurance: 4M * 3.545% = 141,800 KRW
	if res.HealthInsurance != 141800 {
		t.Errorf("expected health insurance 141,800, got %d", res.HealthInsurance)
	}
	// Long-term care: 141,800 * 12.95% = 18,363 -> truncated to 10s: 18,360 KRW
	if res.LongTermCare != 18360 {
		t.Errorf("expected long term care 18,360, got %d", res.LongTermCare)
	}
	// Employment insurance: 4M * 0.9% = 36,000 KRW
	if res.EmploymentInsurance != 36000 {
		t.Errorf("expected employment insurance 36,000, got %d", res.EmploymentInsurance)
	}

	// 3. Mathematical balance invariant: TotalGross == TotalDeduction + NetPay
	if res.TotalGross != res.TotalDeduction+res.NetPay {
		t.Errorf("mathematical balance violation: Gross %d != Deduction %d + Net %d",
			res.TotalGross, res.TotalDeduction, res.NetPay)
	}

	// Scenario 2: Over-limit allowances capped at 200,000 KRW each
	overInput := l10n.PayrollDeductionInput{
		BaseSalary:         3000000,
		MealAllowance:      500000, // exceeds 200K limit
		TransportAllowance: 300000, // exceeds 200K limit
		DependentsCount:    2,      // 2 dependents (5% tax discount)
	}

	overRes, err := rules.CalculateDeductions(overInput)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Max non-taxable: 200K + 200K = 400K
	if overRes.NonTaxableAmount != 400000 {
		t.Errorf("expected non-taxable cap 400K, got %d", overRes.NonTaxableAmount)
	}
	if overRes.TaxableGross != 3400000 {
		t.Errorf("expected taxable gross 3.8M - 0.4M = 3.4M, got %d", overRes.TaxableGross)
	}
	if overRes.TotalGross != overRes.TotalDeduction+overRes.NetPay {
		t.Errorf("mathematical balance violation in over-limit scenario")
	}

	// Scenario 3: Negative input validation
	negInput := l10n.PayrollDeductionInput{
		BaseSalary: -1000,
	}
	if _, err := rules.CalculateDeductions(negInput); err == nil {
		t.Errorf("expected error for negative base salary")
	}
}
