package kr

import "grove/internal/l10n"

// Provider bundles all Korea-specific fiscal and regulatory implementations.
type Provider struct {
	tax     *TaxEngine
	bno     *BNOValidator
	coa     *COAProvider
	payroll *PayrollRules
}

// NewProvider creates a new instance of Korean localization provider.
func NewProvider() *Provider {
	return &Provider{
		tax:     NewTaxEngine(),
		bno:     NewBNOValidator(),
		coa:     NewCOAProvider(),
		payroll: NewPayrollRules(),
	}
}

// Country returns the ISO 3166-1 alpha-2 code for South Korea ("KR").
func (p *Provider) Country() string {
	return "KR"
}

// Tax returns the Korean VAT tax engine.
func (p *Provider) Tax() l10n.TaxEngine {
	return p.tax
}

// BNO returns the Korean business registration number validator.
func (p *Provider) BNO() l10n.BusinessNumberValidator {
	return p.bno
}

// COA returns the Korean standard chart of accounts provider.
func (p *Provider) COA() l10n.ChartOfAccountsProvider {
	return p.coa
}

// Payroll returns the Korean statutory payroll calculation rules.
func (p *Provider) Payroll() l10n.PayrollRules {
	return p.payroll
}

func init() {
	l10n.Register(NewProvider())
}
