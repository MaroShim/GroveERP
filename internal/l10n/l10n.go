package l10n

import (
	"errors"
	"strings"
	"sync"
)

// Common fiscal errors.
var (
	ErrUnsupportedCountry   = errors.New("unsupported country localization")
	ErrInvalidTaxType       = errors.New("invalid or unsupported tax type")
	ErrInvalidBusinessNo    = errors.New("invalid business registration number format or checksum")
	ErrNegativeBaseAmount   = errors.New("base amount cannot be negative")
)

// TaxType represents statutory tax classifications.
type TaxType string

const (
	TaxTypeStandard      TaxType = "STANDARD"       // Regular taxable (e.g. VAT 10%)
	TaxTypeZero          TaxType = "ZERO_RATE"      // Zero rate for exports/foreign currency
	TaxTypeExempt        TaxType = "EXEMPT"         // Tax exempt goods/services
	TaxTypeNonDeductible TaxType = "NON_DEDUCTIBLE" // Purchase VAT not deductible
)

// TaxResult encapsulates calculated tax and ledger account routing.
type TaxResult struct {
	TaxType        TaxType `json:"tax_type"`
	BaseAmount     int64   `json:"base_amount"`
	TaxAmount      int64   `json:"tax_amount"`
	TotalAmount    int64   `json:"total_amount"`
	TaxAccountCode string  `json:"tax_account_code"` // e.g. 2550 (Output VAT), 2560 (Input VAT)
	TaxAccountName string  `json:"tax_account_name"`
}

// TaxEngine calculates sales and purchase taxes according to national tax law.
type TaxEngine interface {
	CalculateSalesTax(taxType TaxType, amount int64) (TaxResult, error)
	CalculatePurchaseTax(taxType TaxType, amount int64) (TaxResult, error)
	TaxRate(taxType TaxType) float64
}

// BusinessNumberValidator validates legal enterprise registration identifiers.
type BusinessNumberValidator interface {
	Validate(number string) bool
	Normalize(number string) string
}

// AccountType mirrors standard accounting categories.
type AccountType string

const (
	AccountTypeAsset     AccountType = "ASSET"
	AccountTypeLiability AccountType = "LIABILITY"
	AccountTypeEquity    AccountType = "EQUITY"
	AccountTypeRevenue   AccountType = "REVENUE"
	AccountTypeExpense   AccountType = "EXPENSE"
)

// AccountDefinition represents a standard statutory ledger account.
type AccountDefinition struct {
	Code        string      `json:"code"`
	Name        string      `json:"name"`
	Type        AccountType `json:"type"`
	Description string      `json:"description"`
}

// ChartOfAccountsProvider yields statutory standard chart of accounts.
type ChartOfAccountsProvider interface {
	DefaultAccounts() []AccountDefinition
}

// PayrollDeductionInput encapsulates inputs required for statutory deduction calculations.
type PayrollDeductionInput struct {
	BaseSalary         int64 `json:"base_salary"`
	MealAllowance      int64 `json:"meal_allowance"`
	TransportAllowance int64 `json:"transport_allowance"`
	DependentsCount    int   `json:"dependents_count"` // Number of tax dependents (default: 1)
}

// PayrollDeductionResult contains breakdown of statutory withholdings and final net pay.
type PayrollDeductionResult struct {
	TotalGross         int64 `json:"total_gross"`
	NonTaxableAmount   int64 `json:"non_taxable_amount"`
	TaxableGross       int64 `json:"taxable_gross"`
	NationalPension    int64 `json:"national_pension"`
	HealthInsurance    int64 `json:"health_insurance"`
	LongTermCare       int64 `json:"long_term_care"` // e.g. Korea LTC insurance
	EmploymentInsurance int64 `json:"employment_insurance"`
	IncomeTax          int64 `json:"income_tax"`
	LocalIncomeTax     int64 `json:"local_income_tax"` // e.g. Korea Local Income Tax (10% of Income Tax)
	TotalDeduction     int64 `json:"total_deduction"`
	NetPay             int64 `json:"net_pay"`
}

// PayrollRules calculates payroll deductions and statutory benefits.
type PayrollRules interface {
	CalculateDeductions(input PayrollDeductionInput) (PayrollDeductionResult, error)
}

// CountryProvider bundles all localized compliance engines for a single jurisdiction.
type CountryProvider interface {
	Country() string
	Tax() TaxEngine
	BNO() BusinessNumberValidator
	COA() ChartOfAccountsProvider
	Payroll() PayrollRules
}

// Registry stores registered country localization providers.
type Registry struct {
	mu        sync.RWMutex
	providers map[string]CountryProvider
}

var globalRegistry = &Registry{
	providers: make(map[string]CountryProvider),
}

// Register registers a country localization provider (e.g. "KR", "US").
func Register(provider CountryProvider) {
	globalRegistry.mu.Lock()
	defer globalRegistry.mu.Unlock()
	key := strings.ToUpper(strings.TrimSpace(provider.Country()))
	globalRegistry.providers[key] = provider
}

// Get retrieves a country localization provider by 2-letter ISO code.
func Get(countryCode string) (CountryProvider, bool) {
	globalRegistry.mu.RLock()
	defer globalRegistry.mu.RUnlock()
	key := strings.ToUpper(strings.TrimSpace(countryCode))
	p, ok := globalRegistry.providers[key]
	return p, ok
}
