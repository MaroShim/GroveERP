package us

import (
	"math"

	"grove/internal/l10n"
)

// Statutory US-GAAP ledger account codes for sales and use tax.
const (
	AccountSalesTaxPayable = "2200" // Sales Tax Payable (Liability)
	AccountPrepaidTax      = "1350" // Prepaid Sales & Use Tax (Asset)
)

// Standard federal/state benchmark sales tax rate (6.25%).
const StandardSalesTaxRate = 0.0625

// USTaxEngine implements l10n.TaxEngine for US Federal and State sales & use tax regimes.
type USTaxEngine struct {
	standardRate float64
}

// NewTaxEngine constructs a USTaxEngine with benchmark standard rate (6.25%).
func NewTaxEngine() *USTaxEngine {
	return &USTaxEngine{
		standardRate: StandardSalesTaxRate,
	}
}

// Ensure USTaxEngine implements l10n.TaxEngine.
var _ l10n.TaxEngine = (*USTaxEngine)(nil)

// TaxRate returns the fractional rate for the specified tax classification.
func (e *USTaxEngine) TaxRate(taxType l10n.TaxType) float64 {
	switch taxType {
	case l10n.TaxTypeStandard, l10n.TaxTypeNonDeductible:
		return e.standardRate
	case l10n.TaxTypeZero, l10n.TaxTypeExempt:
		return 0.0
	default:
		return 0.0
	}
}

// CalculateSalesTax computes state/local sales tax for outbound customer invoices.
func (e *USTaxEngine) CalculateSalesTax(taxType l10n.TaxType, amount int64) (l10n.TaxResult, error) {
	if amount < 0 {
		return l10n.TaxResult{}, l10n.ErrNegativeBaseAmount
	}

	var taxAmount int64
	switch taxType {
	case l10n.TaxTypeStandard:
		taxAmount = int64(math.Round(float64(amount) * e.standardRate))
	case l10n.TaxTypeZero, l10n.TaxTypeExempt:
		taxAmount = 0
	case l10n.TaxTypeNonDeductible:
		return l10n.TaxResult{}, l10n.ErrInvalidTaxType
	default:
		return l10n.TaxResult{}, l10n.ErrInvalidTaxType
	}

	return l10n.TaxResult{
		TaxType:        taxType,
		BaseAmount:     amount,
		TaxAmount:      taxAmount,
		TotalAmount:    amount + taxAmount,
		TaxAccountCode: AccountSalesTaxPayable,
		TaxAccountName: "Sales Tax Payable",
	}, nil
}

// CalculatePurchaseTax computes sales and use tax on inbound vendor purchases.
func (e *USTaxEngine) CalculatePurchaseTax(taxType l10n.TaxType, amount int64) (l10n.TaxResult, error) {
	if amount < 0 {
		return l10n.TaxResult{}, l10n.ErrNegativeBaseAmount
	}

	var taxAmount int64
	switch taxType {
	case l10n.TaxTypeStandard, l10n.TaxTypeNonDeductible:
		taxAmount = int64(math.Round(float64(amount) * e.standardRate))
	case l10n.TaxTypeZero, l10n.TaxTypeExempt:
		taxAmount = 0
	default:
		return l10n.TaxResult{}, l10n.ErrInvalidTaxType
	}

	return l10n.TaxResult{
		TaxType:        taxType,
		BaseAmount:     amount,
		TaxAmount:      taxAmount,
		TotalAmount:    amount + taxAmount,
		TaxAccountCode: AccountPrepaidTax,
		TaxAccountName: "Prepaid Sales & Use Tax",
	}, nil
}
