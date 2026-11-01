package kr

import (
	"fmt"
	"math"

	"grove/internal/l10n"
)

const (
	// Korean Standard VAT Rate is 10%.
	StandardVATRate = 0.10

	// Statutory K-GAAP Ledger Account Codes for VAT.
	AccountOutputVAT = "2550" // 부가세예수금 (Liability: Sales VAT collected from customers)
	AccountInputVAT  = "2560" // 부가세대급금 (Asset: Purchase VAT paid to vendors)
)

// TaxEngine implements l10n.TaxEngine according to the Korean Value-Added Tax Act.
type TaxEngine struct{}

// NewTaxEngine returns a new instance of the Korean tax engine.
func NewTaxEngine() *TaxEngine {
	return &TaxEngine{}
}

// TaxRate returns the statutory tax rate for a given tax type in Korea.
func (e *TaxEngine) TaxRate(taxType l10n.TaxType) float64 {
	switch taxType {
	case l10n.TaxTypeStandard, l10n.TaxTypeNonDeductible:
		return StandardVATRate
	case l10n.TaxTypeZero, l10n.TaxTypeExempt:
		return 0.0
	default:
		return 0.0
	}
}

// CalculateSalesTax calculates output VAT for outbound commercial invoices.
func (e *TaxEngine) CalculateSalesTax(taxType l10n.TaxType, amount int64) (l10n.TaxResult, error) {
	if amount < 0 {
		return l10n.TaxResult{}, l10n.ErrNegativeBaseAmount
	}

	switch taxType {
	case l10n.TaxTypeStandard:
		// 10% VAT rounded to nearest KRW integer (원 단위 반올림)
		tax := int64(math.Round(float64(amount) * StandardVATRate))
		return l10n.TaxResult{
			TaxType:        taxType,
			BaseAmount:     amount,
			TaxAmount:      tax,
			TotalAmount:    amount + tax,
			TaxAccountCode: AccountOutputVAT,
			TaxAccountName: "부가세예수금",
		}, nil

	case l10n.TaxTypeZero:
		// Zero-rate export (영세율): Tax is 0, but recorded under VAT reporting
		return l10n.TaxResult{
			TaxType:        taxType,
			BaseAmount:     amount,
			TaxAmount:      0,
			TotalAmount:    amount,
			TaxAccountCode: AccountOutputVAT,
			TaxAccountName: "부가세예수금(영세)",
		}, nil

	case l10n.TaxTypeExempt:
		// Tax-exempt (면세): No VAT account generated
		return l10n.TaxResult{
			TaxType:        taxType,
			BaseAmount:     amount,
			TaxAmount:      0,
			TotalAmount:    amount,
			TaxAccountCode: "",
			TaxAccountName: "면세",
		}, nil

	case l10n.TaxTypeNonDeductible:
		return l10n.TaxResult{}, fmt.Errorf("%w: non-deductible tax applies strictly to purchases, not sales", l10n.ErrInvalidTaxType)

	default:
		return l10n.TaxResult{}, fmt.Errorf("%w: %s", l10n.ErrInvalidTaxType, taxType)
	}
}

// CalculatePurchaseTax calculates input VAT for vendor purchase orders and expense disbursements.
func (e *TaxEngine) CalculatePurchaseTax(taxType l10n.TaxType, amount int64) (l10n.TaxResult, error) {
	if amount < 0 {
		return l10n.TaxResult{}, l10n.ErrNegativeBaseAmount
	}

	switch taxType {
	case l10n.TaxTypeStandard:
		// 10% Deductible Input VAT (부가세대급금)
		tax := int64(math.Round(float64(amount) * StandardVATRate))
		return l10n.TaxResult{
			TaxType:        taxType,
			BaseAmount:     amount,
			TaxAmount:      tax,
			TotalAmount:    amount + tax,
			TaxAccountCode: AccountInputVAT,
			TaxAccountName: "부가세대급금",
		}, nil

	case l10n.TaxTypeZero:
		return l10n.TaxResult{
			TaxType:        taxType,
			BaseAmount:     amount,
			TaxAmount:      0,
			TotalAmount:    amount,
			TaxAccountCode: AccountInputVAT,
			TaxAccountName: "부가세대급금(영세)",
		}, nil

	case l10n.TaxTypeExempt:
		return l10n.TaxResult{
			TaxType:        taxType,
			BaseAmount:     amount,
			TaxAmount:      0,
			TotalAmount:    amount,
			TaxAccountCode: "",
			TaxAccountName: "면세",
		}, nil

	case l10n.TaxTypeNonDeductible:
		// Non-deductible input VAT (매입세액불공제): In K-GAAP, tax is charged but non-refundable from tax authority
		tax := int64(math.Round(float64(amount) * StandardVATRate))
		return l10n.TaxResult{
			TaxType:        taxType,
			BaseAmount:     amount,
			TaxAmount:      tax,
			TotalAmount:    amount + tax,
			TaxAccountCode: "", // Bundled into asset or expense line
			TaxAccountName: "매입세액불공제",
		}, nil

	default:
		return l10n.TaxResult{}, fmt.Errorf("%w: %s", l10n.ErrInvalidTaxType, taxType)
	}
}
