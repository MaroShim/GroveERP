package us

import (
	"testing"

	"grove/internal/l10n"
)

func TestPayrollRules_CalculateDeductions(t *testing.T) {
	rules := NewPayrollRules()

	t.Run("Standard US Employee Monthly Payroll", func(t *testing.T) {
		input := l10n.PayrollDeductionInput{
			BaseSalary:         6000, // $6,000 / month
			MealAllowance:      300,  // $300 (cap $250)
			TransportAllowance: 400,  // $400 (cap $315)
			DependentsCount:    1,
		}

		res, err := rules.CalculateDeductions(input)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		// Total gross: 6000 + 300 + 400 = 6700
		if res.TotalGross != 6700 {
			t.Errorf("got total gross %d, want 6700", res.TotalGross)
		}

		// Non-taxable: meal 250 + transit 315 = 565
		if res.NonTaxableAmount != 565 {
			t.Errorf("got non-taxable %d, want 565", res.NonTaxableAmount)
		}

		// Taxable gross: 6700 - 565 = 6135
		if res.TaxableGross != 6135 {
			t.Errorf("got taxable gross %d, want 6135", res.TaxableGross)
		}

		// Social Security: 6135 * 0.062 = 380.37 -> 380
		if res.NationalPension != 380 {
			t.Errorf("got Social Security %d, want 380", res.NationalPension)
		}

		// Medicare: 6135 * 0.0145 = 88.9575 -> 89
		if res.HealthInsurance != 89 {
			t.Errorf("got Medicare %d, want 89", res.HealthInsurance)
		}

		// LongTermCare and EmploymentInsurance should be 0 in US Federal
		if res.LongTermCare != 0 {
			t.Errorf("expected LongTermCare 0, got %d", res.LongTermCare)
		}
		if res.EmploymentInsurance != 0 {
			t.Errorf("expected EmploymentInsurance 0, got %d", res.EmploymentInsurance)
		}

		// Integrity Invariant: TotalGross == TotalDeduction + NetPay
		expectedTotalDeduction := res.NationalPension + res.HealthInsurance + res.IncomeTax + res.LocalIncomeTax
		if res.TotalDeduction != expectedTotalDeduction {
			t.Errorf("total deduction mismatch: got %d, calculated sum %d", res.TotalDeduction, expectedTotalDeduction)
		}
		if res.TotalGross != res.TotalDeduction+res.NetPay {
			t.Errorf("balance invariant violated: Gross(%d) != Deduction(%d) + NetPay(%d)",
				res.TotalGross, res.TotalDeduction, res.NetPay)
		}
	})

	t.Run("Multiple Dependents Tax Credit Reduction", func(t *testing.T) {
		input1 := l10n.PayrollDeductionInput{
			BaseSalary:      5000,
			DependentsCount: 1,
		}
		input3 := l10n.PayrollDeductionInput{
			BaseSalary:      5000,
			DependentsCount: 3, // 2 extra dependents
		}

		res1, _ := rules.CalculateDeductions(input1)
		res3, _ := rules.CalculateDeductions(input3)

		if res3.IncomeTax >= res1.IncomeTax {
			t.Errorf("expected lower income tax with 3 dependents: single %d vs family %d",
				res1.IncomeTax, res3.IncomeTax)
		}
	})

	t.Run("Negative Salary Error", func(t *testing.T) {
		_, err := rules.CalculateDeductions(l10n.PayrollDeductionInput{
			BaseSalary: -1000,
		})
		if err == nil {
			t.Error("expected error for negative salary, got nil")
		}
	})
}
