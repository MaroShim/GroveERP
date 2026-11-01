package kr_test

import (
	"testing"

	"grove/internal/l10n"
	"grove/internal/l10n/kr"
)

func TestTaxEngine_CalculateSalesTax(t *testing.T) {
	engine := kr.NewTaxEngine()

	// 1. Standard 10% Output VAT (부가세예수금)
	res, err := engine.CalculateSalesTax(l10n.TaxTypeStandard, 1000000)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.BaseAmount != 1000000 || res.TaxAmount != 100000 || res.TotalAmount != 1100000 {
		t.Errorf("expected 1M + 100K = 1.1M, got %+v", res)
	}
	if res.TaxAccountCode != kr.AccountOutputVAT {
		t.Errorf("expected tax account %s, got %s", kr.AccountOutputVAT, res.TaxAccountCode)
	}

	// 2. Zero-rate Export (영세율)
	zeroRes, err := engine.CalculateSalesTax(l10n.TaxTypeZero, 5000000)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if zeroRes.TaxAmount != 0 || zeroRes.TotalAmount != 5000000 {
		t.Errorf("expected 0 tax for zero-rate export, got %+v", zeroRes)
	}
	if zeroRes.TaxAccountCode != kr.AccountOutputVAT {
		t.Errorf("expected tax account %s for zero rate, got %s", kr.AccountOutputVAT, zeroRes.TaxAccountCode)
	}

	// 3. Tax-exempt (면세)
	exemptRes, err := engine.CalculateSalesTax(l10n.TaxTypeExempt, 200000)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if exemptRes.TaxAmount != 0 || exemptRes.TaxAccountCode != "" {
		t.Errorf("expected 0 tax and empty account for exempt, got %+v", exemptRes)
	}

	// 4. Non-deductible error on sales
	_, err = engine.CalculateSalesTax(l10n.TaxTypeNonDeductible, 100000)
	if err == nil {
		t.Errorf("expected error when calculating non-deductible on sales")
	}

	// 5. Negative amount error
	_, err = engine.CalculateSalesTax(l10n.TaxTypeStandard, -100)
	if err == nil {
		t.Errorf("expected error for negative base amount")
	}
}

func TestTaxEngine_CalculatePurchaseTax(t *testing.T) {
	engine := kr.NewTaxEngine()

	// 1. Standard 10% Deductible Input VAT (부가세대급금)
	res, err := engine.CalculatePurchaseTax(l10n.TaxTypeStandard, 2500000)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.BaseAmount != 2500000 || res.TaxAmount != 250000 || res.TotalAmount != 2750000 {
		t.Errorf("expected 2.5M + 250K = 2.75M, got %+v", res)
	}
	if res.TaxAccountCode != kr.AccountInputVAT {
		t.Errorf("expected tax account %s, got %s", kr.AccountInputVAT, res.TaxAccountCode)
	}

	// 2. Non-deductible input VAT (매입세액불공제)
	nonDedRes, err := engine.CalculatePurchaseTax(l10n.TaxTypeNonDeductible, 1000000)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if nonDedRes.TaxAmount != 100000 || nonDedRes.TaxAccountCode != "" {
		t.Errorf("expected 100K tax with no separate input VAT account, got %+v", nonDedRes)
	}

	// 3. Tax rate queries
	if r := engine.TaxRate(l10n.TaxTypeStandard); r != 0.10 {
		t.Errorf("expected 0.10 rate, got %f", r)
	}
	if r := engine.TaxRate(l10n.TaxTypeZero); r != 0.0 {
		t.Errorf("expected 0.0 rate for zero rate, got %f", r)
	}
}
