package db

import "time"

// FXRate stores an exchange rate scaled by 1,000,000 (rateMicros).
// Example: 1 USD = 1,350 KRW -> RateMicros = 1,350,000,000.
type FXRate struct {
	ID            string    `json:"id"`
	FromCurrency  string    `json:"from_currency"`
	ToCurrency    string    `json:"to_currency"`
	RateMicros    int64     `json:"rate_micros"`
	EffectiveDate string    `json:"effective_date"`
	CreatedAt     time.Time `json:"created_at"`
	CreatedBy     string    `json:"created_by"`
	UpdatedAt     time.Time `json:"updated_at"`
	UpdatedBy     string    `json:"updated_by"`
}

// FXOpenItem tracks an open foreign-currency AR invoice for realized/unrealized FX calculation.
type FXOpenItem struct {
	ID                string    `json:"id"`
	CompanyID         string    `json:"company_id"`
	InvoiceID         string    `json:"invoice_id"`
	Currency          string    `json:"currency"`
	ForeignAmount     int64     `json:"foreign_amount"`
	BookingRateMicros int64     `json:"booking_rate_micros"`
	BookedBaseAmount  int64     `json:"booked_base_amount"`
	Status            string    `json:"status"` // "OPEN", "SETTLED"
	CreatedAt         time.Time `json:"created_at"`
	CreatedBy         string    `json:"created_by"`
	UpdatedAt         time.Time `json:"updated_at"`
	UpdatedBy         string    `json:"updated_by"`
}

// IntercompanyTransaction records a bilateral trade between two group companies.
type IntercompanyTransaction struct {
	ID              string    `json:"id"`
	SellerCompanyID string    `json:"seller_company_id"`
	BuyerCompanyID  string    `json:"buyer_company_id"`
	Amount          int64     `json:"amount"`
	SellerJournalID string    `json:"seller_journal_id"`
	BuyerJournalID  string    `json:"buyer_journal_id"`
	Status          string    `json:"status"` // "POSTED", "ELIMINATED"
	CreatedAt       time.Time `json:"created_at"`
	CreatedBy       string    `json:"created_by"`
	UpdatedAt       time.Time `json:"updated_at"`
	UpdatedBy       string    `json:"updated_by"`
}

// ConsolidatedGroupReport verifies 100% intercompany elimination on group consolidation.
type ConsolidatedGroupReport struct {
	RawIntercompanyAR         int64 `json:"raw_intercompany_ar"`
	RawIntercompanyAP         int64 `json:"raw_intercompany_ap"`
	RawIntercompanyRevenue    int64 `json:"raw_intercompany_revenue"`
	RawIntercompanyCost       int64 `json:"raw_intercompany_cost"`
	EliminatedAmount          int64 `json:"eliminated_amount"`
	NetIntercompanyAR         int64 `json:"net_intercompany_ar"`
	NetIntercompanyAP         int64 `json:"net_intercompany_ap"`
	NetIntercompanyRevenue    int64 `json:"net_intercompany_revenue"`
	NetIntercompanyCost       int64 `json:"net_intercompany_cost"`
}

// Budget tracks allocated and spent amounts per department, account, and fiscal period.
type Budget struct {
	ID              string    `json:"id"`
	DepartmentID    string    `json:"department_id"`
	AccountCode     string    `json:"account_code"`
	FiscalPeriod    string    `json:"fiscal_period"`
	AllocatedAmount int64     `json:"allocated_amount"`
	SpentAmount     int64     `json:"spent_amount"`
	CreatedAt       time.Time `json:"created_at"`
	CreatedBy       string    `json:"created_by"`
	UpdatedAt       time.Time `json:"updated_at"`
	UpdatedBy       string    `json:"updated_by"`
}
