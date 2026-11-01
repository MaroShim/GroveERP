package us

import "grove/internal/l10n"

// COAProvider implements l10n.ChartOfAccountsProvider for standard US-GAAP accounting.
type COAProvider struct{}

// NewCOAProvider creates a new instance of US-GAAP chart of accounts provider.
func NewCOAProvider() *COAProvider {
	return &COAProvider{}
}

// DefaultAccounts yields the standard canonical US-GAAP chart of accounts template.
func (p *COAProvider) DefaultAccounts() []l10n.AccountDefinition {
	return []l10n.AccountDefinition{
		// 1000s: Assets
		{Code: "1000", Name: "Cash and Cash Equivalents", Type: l10n.AccountTypeAsset, Description: "Operating cash and demand deposits"},
		{Code: "1100", Name: "Accounts Receivable (AR)", Type: l10n.AccountTypeAsset, Description: "Trade receivables from customer sales"},
		{Code: "1200", Name: "Merchandise Inventory", Type: l10n.AccountTypeAsset, Description: "Inventory goods held for sale"},
		{Code: "1300", Name: "Prepaid Expenses", Type: l10n.AccountTypeAsset, Description: "Prepaid insurance, rent, and software subscriptions"},
		{Code: "1350", Name: "Prepaid Sales & Use Tax", Type: l10n.AccountTypeAsset, Description: "Recoverable purchase/use tax asset"},
		{Code: "1500", Name: "Property, Plant & Equipment (PPE)", Type: l10n.AccountTypeAsset, Description: "Machinery, hardware, and office facilities"},

		// 2000s: Liabilities
		{Code: "2000", Name: "Accounts Payable (AP)", Type: l10n.AccountTypeLiability, Description: "Trade payables owed to vendors"},
		{Code: "2100", Name: "Accrued Expenses", Type: l10n.AccountTypeLiability, Description: "Accrued interest, utilities, and operating debts"},
		{Code: "2200", Name: "Sales Tax Payable", Type: l10n.AccountTypeLiability, Description: "Collected state and local sales tax payable to state revenue departments"},
		{Code: "2300", Name: "Payroll Liabilities (FICA & Withholding)", Type: l10n.AccountTypeLiability, Description: "Social Security, Medicare, and Federal/State withholding taxes payable"},

		// 3000s: Equity
		{Code: "3000", Name: "Common Stock", Type: l10n.AccountTypeEquity, Description: "Par value of issued common stock"},
		{Code: "3100", Name: "Additional Paid-In Capital (APIC)", Type: l10n.AccountTypeEquity, Description: "Capital contributed in excess of par value"},
		{Code: "3200", Name: "Retained Earnings", Type: l10n.AccountTypeEquity, Description: "Cumulative net income retained in business"},

		// 4000s: Revenue
		{Code: "4000", Name: "Product Sales Revenue", Type: l10n.AccountTypeRevenue, Description: "Gross commercial sales revenue"},
		{Code: "4100", Name: "Service & Consulting Revenue", Type: l10n.AccountTypeRevenue, Description: "Professional service, SLA, and subscription revenue"},

		// 5000s: Cost of Goods Sold
		{Code: "5000", Name: "Cost of Goods Sold (COGS)", Type: l10n.AccountTypeExpense, Description: "Direct cost of products sold"},

		// 6000s: Operating Expenses (OPEX / SG&A)
		{Code: "6000", Name: "Salaries and Wages", Type: l10n.AccountTypeExpense, Description: "Employee gross salaries, commissions, and wages"},
		{Code: "6100", Name: "Payroll Taxes (Employer FICA)", Type: l10n.AccountTypeExpense, Description: "Employer matching portion of FICA and unemployment taxes"},
		{Code: "6200", Name: "Employee Benefits & 401(k)", Type: l10n.AccountTypeExpense, Description: "Health insurance premiums, wellness, and 401(k) matches"},
		{Code: "6300", Name: "Rent & Facilities Expense", Type: l10n.AccountTypeExpense, Description: "Office lease and facility rental expense"},
		{Code: "6400", Name: "Depreciation & Amortization", Type: l10n.AccountTypeExpense, Description: "Periodic depreciation of equipment and software"},
		{Code: "6500", Name: "Office Supplies & IT Subscriptions", Type: l10n.AccountTypeExpense, Description: "Consumable office supplies and cloud SaaS licenses"},
		{Code: "6600", Name: "Professional & Legal Fees", Type: l10n.AccountTypeExpense, Description: "Legal, auditing, and advisory service expenses"},
	}
}
