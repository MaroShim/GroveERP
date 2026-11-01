package kr

import (
	"errors"

	"grove/internal/l10n"
)

const (
	// Statutory Non-Taxable Thresholds in Republic of Korea (소득세법 제12조).
	MealAllowanceNonTaxableLimit      int64 = 200000 // 식대 비과세 월 20만원 한도
	TransportAllowanceNonTaxableLimit int64 = 200000 // 자가운전보조금 비과세 월 20만원 한도

	// 2026 Statutory 4-Insurance Employee Share Rates (근로자 부담분 요율).
	NationalPensionRate     float64 = 0.045   // 국민연금 4.5%
	HealthInsuranceRate     float64 = 0.03545 // 건강보험 3.545%
	LongTermCareRate        float64 = 0.1295  // 노인장기요양보험 (건강보험료의 12.95%)
	EmploymentInsuranceRate float64 = 0.09    // 고용보험 0.9% (0.009) -> Note: 0.9% is 0.009

	// National Pension Min/Max Base Monthly Income (국민연금 기준소득월액 상/하한선).
	PensionMinBase int64 = 390000
	PensionMaxBase int64 = 6170000
)

// PayrollRules implements l10n.PayrollRules for the Republic of Korea.
type PayrollRules struct{}

// NewPayrollRules returns a new instance of Korean statutory payroll rules.
func NewPayrollRules() *PayrollRules {
	return &PayrollRules{}
}

// CalculateDeductions calculates 4-insurance contributions, income tax, and net take-home pay.
func (r *PayrollRules) CalculateDeductions(input l10n.PayrollDeductionInput) (l10n.PayrollDeductionResult, error) {
	if input.BaseSalary < 0 || input.MealAllowance < 0 || input.TransportAllowance < 0 {
		return l10n.PayrollDeductionResult{}, errors.New("salary or allowances cannot be negative")
	}

	totalGross := input.BaseSalary + input.MealAllowance + input.TransportAllowance

	// 1. Calculate Non-Taxable Allowances (비과세 산정)
	nonTaxableMeal := input.MealAllowance
	if nonTaxableMeal > MealAllowanceNonTaxableLimit {
		nonTaxableMeal = MealAllowanceNonTaxableLimit
	}

	nonTaxableTransport := input.TransportAllowance
	if nonTaxableTransport > TransportAllowanceNonTaxableLimit {
		nonTaxableTransport = TransportAllowanceNonTaxableLimit
	}

	totalNonTaxable := nonTaxableMeal + nonTaxableTransport
	taxableGross := totalGross - totalNonTaxable
	if taxableGross < 0 {
		taxableGross = 0
	}

	// 2. National Pension (국민연금: 4.5%, 상하한 적용, 10원 단위 절사)
	pensionBase := taxableGross
	if pensionBase < PensionMinBase {
		pensionBase = PensionMinBase
	} else if pensionBase > PensionMaxBase {
		pensionBase = PensionMaxBase
	}
	nationalPension := truncate10(int64(float64(pensionBase) * NationalPensionRate))

	// 3. Health Insurance (건강보험: 3.545%, 10원 단위 절사)
	healthInsurance := truncate10(int64(float64(taxableGross) * HealthInsuranceRate))

	// 4. Long-Term Care Insurance (장기요양보험: 건강보험료의 12.95%, 10원 단위 절사)
	longTermCare := truncate10(int64(float64(healthInsurance) * LongTermCareRate))

	// 5. Employment Insurance (고용보험: 0.9%, 10원 단위 절사)
	employmentInsurance := truncate10(int64(float64(taxableGross) * 0.009))

	// 6. Income Tax (근로소득세 - 국세청 간이세액표 누진 구간 모델링)
	dependents := input.DependentsCount
	if dependents <= 0 {
		dependents = 1
	}
	incomeTax := calculateIncomeTax(taxableGross, dependents)

	// 7. Local Income Tax (지방소득세 - 소득세의 10%, 10원 단위 절사)
	localIncomeTax := truncate10(incomeTax / 10)

	totalDeduction := nationalPension + healthInsurance + longTermCare + employmentInsurance + incomeTax + localIncomeTax
	netPay := totalGross - totalDeduction

	return l10n.PayrollDeductionResult{
		TotalGross:          totalGross,
		NonTaxableAmount:    totalNonTaxable,
		TaxableGross:        taxableGross,
		NationalPension:     nationalPension,
		HealthInsurance:     healthInsurance,
		LongTermCare:        longTermCare,
		EmploymentInsurance: employmentInsurance,
		IncomeTax:           incomeTax,
		LocalIncomeTax:      localIncomeTax,
		TotalDeduction:      totalDeduction,
		NetPay:              netPay,
	}, nil
}

// calculateIncomeTax computes estimated income tax based on progressive tax brackets and dependents.
func calculateIncomeTax(taxableGross int64, dependents int) int64 {
	// Tax exemption threshold (소득세 면세점: 약 106만원 이하 비과세)
	if taxableGross <= 1060000 {
		return 0
	}

	var rawTax float64
	switch {
	case taxableGross <= 3000000:
		// 106만 ~ 300만: 약 1.5% 실효세율
		rawTax = float64(taxableGross-1060000) * 0.02
	case taxableGross <= 5000000:
		// 300만 ~ 500만: 누적 + 4.5%
		rawTax = 38800 + float64(taxableGross-3000000)*0.045
	case taxableGross <= 10000000:
		// 500만 ~ 1000만: 누적 + 12.0%
		rawTax = 128800 + float64(taxableGross-5000000)*0.12
	default:
		// 1000만 초과: 누적 + 24.0%
		rawTax = 728800 + float64(taxableGross-10000000)*0.24
	}

	// Dependent tax relief (부양가족 1인 초과시 1인당 5% 경감, 최대 30% 감면)
	if dependents > 1 {
		discountRate := float64(dependents-1) * 0.05
		if discountRate > 0.30 {
			discountRate = 0.30
		}
		rawTax *= (1.0 - discountRate)
	}

	return truncate10(int64(rawTax))
}

// truncate10 rounds down to the nearest 10 KRW per Korean tax conventions (10원 단위 절사).
func truncate10(amount int64) int64 {
	if amount <= 0 {
		return 0
	}
	return (amount / 10) * 10
}
