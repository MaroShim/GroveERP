package db

import "time"

// BankStatementLine represents a bank feed transaction for Treasury reconciliation (Scenario 26).
type BankStatementLine struct {
	ID             string    `json:"id"`
	BankAccount    string    `json:"bank_account"`
	TxDate         string    `json:"tx_date"`
	Direction      string    `json:"direction"` // "IN", "OUT"
	Amount         int64     `json:"amount"`
	FeeAmount      int64     `json:"fee_amount"`
	Reference      string    `json:"reference"`
	MatchStatus    string    `json:"match_status"` // "UNMATCHED", "MATCHED", "PARTIAL"
	MatchedDocID   string    `json:"matched_doc_id,omitempty"`
	JournalEntryID string    `json:"journal_entry_id,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
	CreatedBy      string    `json:"created_by"`
	UpdatedAt      time.Time `json:"updated_at"`
	UpdatedBy      string    `json:"updated_by"`
}

// BankReconciliationSummary summarizes bank-to-book zero-discrepancy reconciliation (Scenario 26).
type BankReconciliationSummary struct {
	MatchedCount        int   `json:"matched_count"`
	PartialCount        int   `json:"partial_count"`
	UnmatchedCount      int   `json:"unmatched_count"`
	TotalFeesPosted     int64 `json:"total_fees_posted"`
	BankAdjustedBalance int64 `json:"bank_adjusted_balance"`
	BookAdjustedBalance int64 `json:"book_adjusted_balance"`
	Discrepancy         int64 `json:"discrepancy"`
}

// ETaxInvoice represents an electronic tax invoice queued or transmitted to NTS via ASP (Scenario 27).
type ETaxInvoice struct {
	ID           string    `json:"id"`
	InvoiceID    string    `json:"invoice_id"`
	NTSIssueID   string    `json:"nts_issue_id,omitempty"`
	SupplierBNO  string    `json:"supplier_bno"`
	BuyerBNO     string    `json:"buyer_bno"`
	SupplyAmount int64     `json:"supply_amount"`
	TaxAmount    int64     `json:"tax_amount"`
	ReasonCode   string    `json:"reason_code,omitempty"`
	ASPStatus    string    `json:"asp_status"` // "PENDING", "SENT", "FAILED", "CONFIRMED"
	RetryCount   int32     `json:"retry_count"`
	LastError    string    `json:"last_error,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
	CreatedBy    string    `json:"created_by"`
	UpdatedAt    time.Time `json:"updated_at"`
	UpdatedBy    string    `json:"updated_by"`
}

// VATSummaryReport represents a statutory KR VAT electronic filing summary (Scenario 27).
type VATSummaryReport struct {
	Period           string `json:"period"`
	TaxableSales     int64  `json:"taxable_sales"`
	OutputVAT        int64  `json:"output_vat"`
	ConfirmedCount   int    `json:"confirmed_count"`
	ModifiedCount    int    `json:"modified_count"`
}
