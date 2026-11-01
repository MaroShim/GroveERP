package l10n_test

import (
	"testing"

	"grove/internal/l10n"
	_ "grove/internal/l10n/kr" // Register KR provider via init()
)

func TestL10nRegistry(t *testing.T) {
	// 1. Check registered KR provider
	p, ok := l10n.Get("KR")
	if !ok {
		t.Fatalf("expected KR provider to be registered, got false")
	}
	if p.Country() != "KR" {
		t.Errorf("expected country 'KR', got %s", p.Country())
	}
	if p.Tax() == nil {
		t.Errorf("expected non-nil Tax engine")
	}
	if p.BNO() == nil {
		t.Errorf("expected non-nil BNO validator")
	}
	if p.COA() == nil {
		t.Errorf("expected non-nil COA provider")
	}
	if p.Payroll() == nil {
		t.Errorf("expected non-nil Payroll rules")
	}

	// 2. Case-insensitive lookup
	if _, ok := l10n.Get("kr"); !ok {
		t.Errorf("expected case-insensitive 'kr' lookup to succeed")
	}

	// 3. Unregistered country lookup
	if _, ok := l10n.Get("ZZ"); ok {
		t.Errorf("expected unregistered country 'ZZ' to return false")
	}
}
