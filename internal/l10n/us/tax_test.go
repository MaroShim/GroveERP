package us

import (
	"testing"

	"grove/internal/l10n"
)

func TestUSTaxEngine_CalculateSalesTax(t *testing.T) {
	engine := NewTaxEngine()

	t.Run("Standard Sales Tax (6.25%)", func(t *testing.T) {
		res, err := engine.CalculateSalesTax(l10n.TaxTypeStandard, 10000)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.BaseAmount != 10000 {
			t.Errorf("got base %d, want 10000", res.BaseAmount)
		}
		// 10000 * 0.0625 = 625
		if res.TaxAmount != 625 {
			t.Errorf("got tax %d, want 625", res.TaxAmount)
		}
		if res.TotalAmount != 10625 {
			t.Errorf("got total %d, want 10625", res.TotalAmount)
		}
		if res.TaxAccountCode != AccountSalesTaxPayable {
			t.Errorf("got account %s, want %s", res.TaxAccountCode, AccountSalesTaxPayable)
		}
	})

	t.Run("Zero Rate Out-of-State / Reseller", func(t *testing.T) {
		res, err := engine.CalculateSalesTax(l10n.TaxTypeZero, 50000)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.TaxAmount != 0 {
			t.Errorf("got tax %d, want 0", res.TaxAmount)
		}
		if res.TotalAmount != 50000 {
			t.Errorf("got total %d, want 50000", res.TotalAmount)
		}
	})

	t.Run("Exempt Healthcare/Food", func(t *testing.T) {
		res, err := engine.CalculateSalesTax(l10n.TaxTypeExempt, 25000)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.TaxAmount != 0 {
			t.Errorf("got tax %d, want 0", res.TaxAmount)
		}
		if res.TotalAmount != 25000 {
			t.Errorf("got total %d, want 25000", res.TotalAmount)
		}
	})

	t.Run("Negative Base Amount", func(t *testing.T) {
		_, err := engine.CalculateSalesTax(l10n.TaxTypeStandard, -100)
		if err != l10n.ErrNegativeBaseAmount {
			t.Errorf("expected ErrNegativeBaseAmount, got %v", err)
		}
	})

	t.Run("Invalid Tax Type", func(t *testing.T) {
		_, err := engine.CalculateSalesTax(l10n.TaxType("UNKNOWN"), 10000)
		if err != l10n.ErrInvalidTaxType {
			t.Errorf("expected ErrInvalidTaxType, got %v", err)
		}
	})
}

func TestUSTaxEngine_CalculatePurchaseTax(t *testing.T) {
	engine := NewTaxEngine()

	t.Run("Purchase Tax Asset Routing", func(t *testing.T) {
		res, err := engine.CalculatePurchaseTax(l10n.TaxTypeStandard, 20000)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		// 20000 * 0.0625 = 1250
		if res.TaxAmount != 1250 {
			t.Errorf("got tax %d, want 1250", res.TaxAmount)
		}
		if res.TaxAccountCode != AccountPrepaidTax {
			t.Errorf("got account %s, want %s", res.TaxAccountCode, AccountPrepaidTax)
		}
	})

	t.Run("Use Tax Non-Deductible", func(t *testing.T) {
		res, err := engine.CalculatePurchaseTax(l10n.TaxTypeNonDeductible, 10000)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.TaxAmount != 625 {
			t.Errorf("got tax %d, want 625", res.TaxAmount)
		}
		if res.TaxAccountCode != AccountPrepaidTax {
			t.Errorf("got account %s, want %s", res.TaxAccountCode, AccountPrepaidTax)
		}
	})
}

func TestUSTaxEngine_TaxRate(t *testing.T) {
	engine := NewTaxEngine()
	if r := engine.TaxRate(l10n.TaxTypeStandard); r != 0.0625 {
		t.Errorf("expected standard rate 0.0625, got %f", r)
	}
	if r := engine.TaxRate(l10n.TaxTypeZero); r != 0.0 {
		t.Errorf("expected zero rate 0.0, got %f", r)
	}
	if r := engine.TaxRate(l10n.TaxTypeExempt); r != 0.0 {
		t.Errorf("expected exempt rate 0.0, got %f", r)
	}
}
