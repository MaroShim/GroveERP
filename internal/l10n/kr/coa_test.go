package kr_test

import (
	"testing"

	"grove/internal/l10n"
	"grove/internal/l10n/kr"
)

func TestCOAProvider_DefaultAccounts(t *testing.T) {
	provider := kr.NewCOAProvider()
	accounts := provider.DefaultAccounts()

	if len(accounts) == 0 {
		t.Fatalf("expected non-empty chart of accounts")
	}

	seen := make(map[string]bool)
	requiredCodes := map[string]l10n.AccountType{
		"1001": l10n.AccountTypeAsset,     // 현금
		"1002": l10n.AccountTypeAsset,     // 보통예금
		"1080": l10n.AccountTypeAsset,     // 외상매출금
		"2100": l10n.AccountTypeLiability, // 외상매입금
		"2550": l10n.AccountTypeLiability, // 부가세예수금
		"2560": l10n.AccountTypeAsset,     // 부가세대급금
		"4010": l10n.AccountTypeRevenue,   // 상품매출
		"5010": l10n.AccountTypeExpense,   // 상품매출원가
		"8110": l10n.AccountTypeExpense,   // 급여
	}

	for _, acc := range accounts {
		if seen[acc.Code] {
			t.Errorf("duplicate account code: %s", acc.Code)
		}
		seen[acc.Code] = true

		if expectedType, ok := requiredCodes[acc.Code]; ok {
			if acc.Type != expectedType {
				t.Errorf("account %s expected type %s, got %s", acc.Code, expectedType, acc.Type)
			}
		}
	}

	for code := range requiredCodes {
		if !seen[code] {
			t.Errorf("missing mandatory K-GAAP account code: %s", code)
		}
	}
}
