package us

import "grove/internal/l10n"

// Provider bundles all US Federal and State fiscal implementations.
type Provider struct {
	tax     *USTaxEngine
	ein     *EINValidator
	coa     *COAProvider
	payroll *PayrollRules
}

// NewProvider creates a new instance of US localization provider.
func NewProvider() *Provider {
	return &Provider{
		tax:     NewTaxEngine(),
		ein:     NewEINValidator(),
		coa:     NewCOAProvider(),
		payroll: NewPayrollRules(),
	}
}

// Ensure Provider implements l10n.CountryProvider.
var _ l10n.CountryProvider = (*Provider)(nil)

// Country returns the ISO 3166-1 alpha-2 code for the United States ("US").
func (p *Provider) Country() string {
	return "US"
}

// Tax returns the US sales & use tax engine.
func (p *Provider) Tax() l10n.TaxEngine {
	return p.tax
}

// BNO returns the US Employer Identification Number (EIN) validator.
func (p *Provider) BNO() l10n.BusinessNumberValidator {
	return p.ein
}

// COA returns the US-GAAP standard chart of accounts provider.
func (p *Provider) COA() l10n.ChartOfAccountsProvider {
	return p.coa
}

// Payroll returns the US FICA and Federal/State payroll calculation rules.
func (p *Provider) Payroll() l10n.PayrollRules {
	return p.payroll
}

func init() {
	l10n.Register(NewProvider())
}
