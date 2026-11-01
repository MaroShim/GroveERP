package us

import (
	"errors"
	"math"

	"grove/internal/l10n"
)

const (
	// Monthly pre-tax statutory exclusion limits (IRS Section 132/125 Qualified Benefits).
	TransitExclusionLimit int64 = 315 // IRS monthly qualified commuter transit benefit cap ($315)
	MealCafeteriaLimit    int64 = 250 // Qualified cafeteria plan benefit ($250)

	// FICA Statutory Tax Rates (Employee Share).
	SocialSecurityRate float64 = 0.062  // 6.2% Old-Age, Survivors, and Disability Insurance (OASDI)
	MedicareRate       float64 = 0.0145 // 1.45% Hospital Insurance (HI)

	// Representative State Income Tax flat benchmark rate (4.5%).
	StateIncomeTaxRate float64 = 0.045
)

// PayrollRules implements l10n.PayrollRules for US Federal and State compliance.
type PayrollRules struct{}

// NewPayrollRules returns a new instance of US statutory payroll rules.
func NewPayrollRules() *PayrollRules {
	return &PayrollRules{}
}

// CalculateDeductions calculates FICA withholdings, Federal Income Tax (FIT), State Income Tax (SIT), and net pay.
func (r *PayrollRules) CalculateDeductions(input l10n.PayrollDeductionInput) (l10n.PayrollDeductionResult, error) {
	if input.BaseSalary < 0 || input.MealAllowance < 0 || input.TransportAllowance < 0 {
		return l10n.PayrollDeductionResult{}, errors.New("salary or allowances cannot be negative")
	}

	totalGross := input.BaseSalary + input.MealAllowance + input.TransportAllowance

	// 1. Calculate Pre-Tax Deductions (Section 125 & Section 132 commuter)
	nonTaxableTransit := input.TransportAllowance
	if nonTaxableTransit > TransitExclusionLimit {
		nonTaxableTransit = TransitExclusionLimit
	}

	nonTaxableMeal := input.MealAllowance
	if nonTaxableMeal > MealCafeteriaLimit {
		nonTaxableMeal = MealCafeteriaLimit
	}

	totalNonTaxable := nonTaxableTransit + nonTaxableMeal
	taxableGross := totalGross - totalNonTaxable
	if taxableGross < 0 {
		taxableGross = 0
	}

	// 2. FICA - Social Security (6.2%)
	socialSecurity := int64(math.Round(float64(taxableGross) * SocialSecurityRate))

	// 3. FICA - Medicare (1.45%)
	medicare := int64(math.Round(float64(taxableGross) * MedicareRate))

	// 4. Federal Income Tax (IRS Pub 15-T Percentage Method Brackets for monthly wage)
	incomeTax := calculateFederalIncomeTax(taxableGross, input.DependentsCount)

	// 5. State Income Tax (4.5% benchmark)
	stateIncomeTax := int64(math.Round(float64(taxableGross) * StateIncomeTaxRate))

	totalDeductions := socialSecurity + medicare + incomeTax + stateIncomeTax
	netPay := totalGross - totalDeductions

	return l10n.PayrollDeductionResult{
		TotalGross:          totalGross,
		NonTaxableAmount:    totalNonTaxable,
		TaxableGross:        taxableGross,
		NationalPension:     socialSecurity, // Mapped to Social Security (OASDI)
		HealthInsurance:     medicare,       // Mapped to Medicare (HI)
		LongTermCare:        0,              // Not applicable at US federal level
		EmploymentInsurance: 0,              // FUTA/SUTA is employer-paid in the US
		IncomeTax:           incomeTax,      // Federal Income Tax (FIT)
		LocalIncomeTax:      stateIncomeTax, // State/Local Income Tax (SIT)
		TotalDeduction:      totalDeductions,
		NetPay:              netPay,
	}, nil
}

// calculateFederalIncomeTax models the IRS standard monthly bracket withholding.
func calculateFederalIncomeTax(taxableMonthly int64, dependents int) int64 {
	if taxableMonthly <= 1000 {
		return 0
	}

	var rawTax float64
	switch {
	case taxableMonthly <= 2000:
		rawTax = float64(taxableMonthly-1000) * 0.10
	case taxableMonthly <= 4000:
		rawTax = 100 + float64(taxableMonthly-2000)*0.12
	case taxableMonthly <= 8500:
		rawTax = 340 + float64(taxableMonthly-4000)*0.22
	default:
		rawTax = 1330 + float64(taxableMonthly-8500)*0.24
	}

	tax := int64(math.Round(rawTax))

	// Child/Dependent Tax Credit allowance (approx $166/month per dependent beyond 1)
	if dependents > 1 {
		credit := int64((dependents - 1) * 166)
		tax -= credit
		if tax < 0 {
			tax = 0
		}
	}

	return tax
}
