package l10n_test

import (
	"testing"

	"grove/internal/l10n"
	_ "grove/internal/l10n/kr" // Register KR provider via init()
	_ "grove/internal/l10n/us" // Register US provider via init()
)

func TestL10nRegistry(t *testing.T) {
	// 1. Check registered KR provider
	pKR, ok := l10n.Get("KR")
	if !ok {
		t.Fatalf("expected KR provider to be registered, got false")
	}
	if pKR.Country() != "KR" {
		t.Errorf("expected country 'KR', got %s", pKR.Country())
	}
	if pKR.Tax() == nil || pKR.BNO() == nil || pKR.COA() == nil || pKR.Payroll() == nil {
		t.Errorf("expected non-nil components for KR provider")
	}

	// 2. Check registered US provider
	pUS, ok := l10n.Get("US")
	if !ok {
		t.Fatalf("expected US provider to be registered, got false")
	}
	if pUS.Country() != "US" {
		t.Errorf("expected country 'US', got %s", pUS.Country())
	}
	if pUS.Tax() == nil || pUS.BNO() == nil || pUS.COA() == nil || pUS.Payroll() == nil {
		t.Errorf("expected non-nil components for US provider")
	}

	// 3. Case-insensitive lookup
	if _, ok := l10n.Get("kr"); !ok {
		t.Errorf("expected case-insensitive 'kr' lookup to succeed")
	}
	if _, ok := l10n.Get("us"); !ok {
		t.Errorf("expected case-insensitive 'us' lookup to succeed")
	}

	// 4. Unregistered country lookup
	if _, ok := l10n.Get("ZZ"); ok {
		t.Errorf("expected unregistered country 'ZZ' to return false")
	}
}
