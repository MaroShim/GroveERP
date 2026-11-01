package kr

import "grove/internal/l10n"

// COAProvider implements l10n.ChartOfAccountsProvider for standard Korean accounting (K-GAAP).
type COAProvider struct{}

// NewCOAProvider creates a new instance of Korean chart of accounts provider.
func NewCOAProvider() *COAProvider {
	return &COAProvider{}
}

// DefaultAccounts yields the standard canonical Korean chart of accounts template.
func (p *COAProvider) DefaultAccounts() []l10n.AccountDefinition {
	return []l10n.AccountDefinition{
		// 1000s: Assets (자산)
		{Code: "1001", Name: "현금", Type: l10n.AccountTypeAsset, Description: "Cash on hand"},
		{Code: "1002", Name: "보통예금", Type: l10n.AccountTypeAsset, Description: "Ordinary checking & savings deposits"},
		{Code: "1003", Name: "당좌예금", Type: l10n.AccountTypeAsset, Description: "Current account deposits"},
		{Code: "1080", Name: "외상매출금", Type: l10n.AccountTypeAsset, Description: "Trade accounts receivable (AR)"},
		{Code: "1200", Name: "미수금", Type: l10n.AccountTypeAsset, Description: "Non-trade other receivables"},
		{Code: "1460", Name: "상품", Type: l10n.AccountTypeAsset, Description: "Merchandise inventory for resale"},
		{Code: "2560", Name: "부가세대급금", Type: l10n.AccountTypeAsset, Description: "Prepaid input VAT recoverable from National Tax Service"},

		// 2000s: Liabilities (부채)
		{Code: "2100", Name: "외상매입금", Type: l10n.AccountTypeLiability, Description: "Trade accounts payable (AP)"},
		{Code: "2180", Name: "미지급금", Type: l10n.AccountTypeLiability, Description: "Non-trade other payables"},
		{Code: "2200", Name: "예수금", Type: l10n.AccountTypeLiability, Description: "Statutory withholdings payable (Payroll tax & 4-insurances)"},
		{Code: "2550", Name: "부가세예수금", Type: l10n.AccountTypeLiability, Description: "Output VAT collected payable to National Tax Service"},

		// 3000s: Equity (자본)
		{Code: "3100", Name: "자본금", Type: l10n.AccountTypeEquity, Description: "Paid-in capital stock"},
		{Code: "3700", Name: "이월이익잉여금", Type: l10n.AccountTypeEquity, Description: "Retained earnings carried forward"},

		// 4000s: Revenue (수익)
		{Code: "4010", Name: "상품매출", Type: l10n.AccountTypeRevenue, Description: "Commercial product sales revenue"},
		{Code: "4040", Name: "용역매출", Type: l10n.AccountTypeRevenue, Description: "Service fee revenue"},

		// 5000s: Cost of Goods Sold (매출원가)
		{Code: "5010", Name: "상품매출원가", Type: l10n.AccountTypeExpense, Description: "Cost of goods sold (COGS)"},

		// 8000s: Selling & Administrative Expenses (판매비와관리비)
		{Code: "8110", Name: "급여", Type: l10n.AccountTypeExpense, Description: "Employee salaries and wages"},
		{Code: "8120", Name: "퇴직급여", Type: l10n.AccountTypeExpense, Description: "Severance & retirement benefits"},
		{Code: "8130", Name: "복리후생비", Type: l10n.AccountTypeExpense, Description: "Employee benefits and welfare"},
		{Code: "8140", Name: "여비교통비", Type: l10n.AccountTypeExpense, Description: "Business travel and local transportation expenses"},
		{Code: "8300", Name: "소모품비", Type: l10n.AccountTypeExpense, Description: "Office supplies and consumables"},
		{Code: "8310", Name: "지급수수료", Type: l10n.AccountTypeExpense, Description: "Professional commissions and banking service fees"},
	}
}
