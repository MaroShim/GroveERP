package us

import (
	"testing"

	"grove/internal/l10n"
)

func TestCOAProvider_DefaultAccounts(t *testing.T) {
	provider := NewCOAProvider()
	accounts := provider.DefaultAccounts()

	if len(accounts) == 0 {
		t.Fatal("expected non-empty US-GAAP chart of accounts")
	}

	seen := make(map[string]bool)
	typeCount := make(map[l10n.AccountType]int)

	for _, acc := range accounts {
		if acc.Code == "" {
			t.Errorf("account has empty code: %v", acc)
		}
		if acc.Name == "" {
			t.Errorf("account has empty name: %v", acc)
		}
		if seen[acc.Code] {
			t.Errorf("duplicate account code: %s", acc.Code)
		}
		seen[acc.Code] = true
		typeCount[acc.Type]++
	}

	// Verify all 5 fundamental accounting elements exist
	requiredTypes := []l10n.AccountType{
		l10n.AccountTypeAsset,
		l10n.AccountTypeLiability,
		l10n.AccountTypeEquity,
		l10n.AccountTypeRevenue,
		l10n.AccountTypeExpense,
	}

	for _, reqType := range requiredTypes {
		if typeCount[reqType] == 0 {
			t.Errorf("missing account type %s in US-GAAP accounts", reqType)
		}
	}

	// Ensure essential GAAP accounts exist
	essentialCodes := []string{"1000", "1100", "1200", "2000", "2200", "3000", "4000", "5000", "6000"}
	for _, code := range essentialCodes {
		if !seen[code] {
			t.Errorf("essential US-GAAP account code %s not found", code)
		}
	}
}
