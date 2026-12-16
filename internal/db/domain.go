package db

import (
	"time"
)

// Item represents a product catalog entity.
type Item struct {
	ID        string    `json:"id"`
	SKU       string    `json:"sku"`
	Name      string    `json:"name"`
	Price     int64     `json:"price"`
	CreatedAt time.Time `json:"created_at"`
	CreatedBy string    `json:"created_by"`
	UpdatedAt time.Time `json:"updated_at"`
	UpdatedBy string    `json:"updated_by"`
}

// Inventory represents stock quantity and reservations for an item.
type Inventory struct {
	ItemID               string    `json:"item_id"`
	WarehouseID          string    `json:"warehouse_id"`
	Quantity             int32     `json:"quantity"`
	ReservedQuantity     int32     `json:"reserved_quantity"`
	AvailableQuantity    int32     `json:"available_quantity"`
	SafetyStockThreshold int32     `json:"safety_stock_threshold"`
	CreatedAt            time.Time `json:"created_at"`
	CreatedBy            string    `json:"created_by"`
	UpdatedAt            time.Time `json:"updated_at"`
	UpdatedBy            string    `json:"updated_by"`
}

// Warehouse represents a physical storage facility or fulfillment location.
type Warehouse struct {
	ID        string    `json:"id"`
	Code      string    `json:"code"`
	Name      string    `json:"name"`
	Location  string    `json:"location"`
	Status    string    `json:"status"` // "ACTIVE", "INACTIVE"
	CreatedAt time.Time `json:"created_at"`
	CreatedBy string    `json:"created_by"`
	UpdatedAt time.Time `json:"updated_at"`
	UpdatedBy string    `json:"updated_by"`
}

// Customer represents a B2B partner or customer entity.
type Customer struct {
	ID                 string    `json:"id"`
	Name               string    `json:"name"`
	TaxID              string    `json:"tax_id"`
	Tier               string    `json:"tier"` // "STANDARD", "VIP", "ENTERPRISE"
	Status             string    `json:"status"` // "ACTIVE", "SUSPENDED"
	CreditLimit        int64     `json:"credit_limit"`
	OutstandingBalance int64     `json:"outstanding_balance"`
	PaymentTerms       string    `json:"payment_terms"` // "NET30", "NET60", "COD"
	ContactEmail       string    `json:"contact_email"`
	ContactPhone       string    `json:"contact_phone"`
	CreatedAt          time.Time `json:"created_at"`
	CreatedBy          string    `json:"created_by"`
	UpdatedAt          time.Time `json:"updated_at"`
	UpdatedBy          string    `json:"updated_by"`
}

// Order represents a sales order.
type Order struct {
	ID             string    `json:"id"`
	CustomerID     string    `json:"customer_id"`
	TotalAmount    int64     `json:"total_amount"`
	Status         string    `json:"status"`
	IdempotencyKey string    `json:"idempotency_key,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
	CreatedBy      string    `json:"created_by"`
	UpdatedAt      time.Time `json:"updated_at"`
	UpdatedBy      string    `json:"updated_by"`
}

// OrderItem represents a line item in an order.
type OrderItem struct {
	ID                string    `json:"id"`
	OrderID           string    `json:"order_id"`
	ItemID            string    `json:"item_id"`
	Quantity          int32     `json:"quantity"`
	FulfilledQuantity int32     `json:"fulfilled_quantity"`
	UnitPrice         int64     `json:"unit_price"`
	CreatedAt         time.Time `json:"created_at"`
	CreatedBy         string    `json:"created_by"`
	UpdatedAt         time.Time `json:"updated_at"`
	UpdatedBy         string    `json:"updated_by"`
}

// OutboxEvent represents a transactional outbox record for NATS JetStream delivery.
type OutboxEvent struct {
	ID            string    `json:"id"`
	AggregateType string    `json:"aggregate_type"`
	AggregateID   string    `json:"aggregate_id"`
	EventType     string    `json:"event_type"`
	Payload       []byte    `json:"payload"`
	Status        string    `json:"status"`
	RetryCount    int32     `json:"retry_count"`
	CreatedAt     time.Time `json:"created_at"`
	CreatedBy     string    `json:"created_by"`
	UpdatedAt     time.Time `json:"updated_at"`
	UpdatedBy     string    `json:"updated_by"`
}

// Transaction types for inventory stock ledger.
const (
	TxTypeInbound    = "INBOUND"
	TxTypeReserve    = "RESERVE"
	TxTypeOutbound   = "OUTBOUND"
	TxTypeRelease    = "RELEASE"
	TxTypeTransfer   = "TRANSFER"
	TxTypeAdjustment = "ADJUSTMENT"
)

// InventoryTransaction represents an immutable stock movement log.
type InventoryTransaction struct {
	ID              string    `json:"id"`
	ItemID          string    `json:"item_id"`
	WarehouseID     string    `json:"warehouse_id"`
	TransactionType string    `json:"transaction_type"`
	Quantity        int32     `json:"quantity"`
	BalanceAfter    int32     `json:"balance_after"`
	ReferenceID     string    `json:"reference_id"`
	CreatedAt       time.Time `json:"created_at"`
	CreatedBy       string    `json:"created_by"`
	UpdatedAt       time.Time `json:"updated_at"`
	UpdatedBy       string    `json:"updated_by"`
}

// Invoice represents a billing invoice or credit note record.
type Invoice struct {
	ID              string    `json:"id"`
	OrderID         string    `json:"order_id"`
	IdempotencyKey  string    `json:"idempotency_key"`
	Amount          int64     `json:"amount"`
	PaidAmount      int64     `json:"paid_amount"`
	InvoiceType     string    `json:"invoice_type"` // "STANDARD", "CREDIT_NOTE"
	ParentInvoiceID string    `json:"parent_invoice_id,omitempty"`
	Status          string    `json:"status"`
	CreatedAt       time.Time `json:"created_at"`
	CreatedBy       string    `json:"created_by"`
	UpdatedAt       time.Time `json:"updated_at"`
	UpdatedBy       string    `json:"updated_by"`
}

// ReturnAuthorization represents an O2C RMA return and credit note link.
type ReturnAuthorization struct {
	ID             string    `json:"id"`
	OrderID        string    `json:"order_id"`
	InvoiceID      string    `json:"invoice_id"`
	CreditNoteID   string    `json:"credit_note_id"`
	ItemID         string    `json:"item_id"`
	Quantity       int32     `json:"quantity"`
	RefundAmount   int64     `json:"refund_amount"`
	Reason         string    `json:"reason"`
	Status         string    `json:"status"`
	JournalEntryID string    `json:"journal_entry_id"`
	CreatedAt      time.Time `json:"created_at"`
	CreatedBy      string    `json:"created_by"`
	UpdatedAt      time.Time `json:"updated_at"`
	UpdatedBy      string    `json:"updated_by"`
}

// VendorReturn represents a P2P vendor return and AP offset reversal.
type VendorReturn struct {
	ID             string    `json:"id"`
	POID           string    `json:"po_id"`
	GRID           string    `json:"gr_id"`
	VendorID       string    `json:"vendor_id"`
	ItemID         string    `json:"item_id"`
	WarehouseID    string    `json:"warehouse_id"`
	Quantity       int32     `json:"quantity"`
	ReturnAmount   int64     `json:"return_amount"`
	Reason         string    `json:"reason"`
	Status         string    `json:"status"`
	JournalEntryID string    `json:"journal_entry_id"`
	CreatedAt      time.Time `json:"created_at"`
	CreatedBy      string    `json:"created_by"`
	UpdatedAt      time.Time `json:"updated_at"`
	UpdatedBy      string    `json:"updated_by"`
}

// JournalEntry represents a double-entry accounting transaction header.
type JournalEntry struct {
	ID          string        `json:"id"`
	InvoiceID   string        `json:"invoice_id"`
	Description string        `json:"description"`
	TotalAmount int64         `json:"total_amount"`
	CreatedAt   time.Time     `json:"created_at"`
	CreatedBy   string        `json:"created_by"`
	UpdatedAt   time.Time     `json:"updated_at"`
	UpdatedBy   string        `json:"updated_by"`
	Lines       []JournalLine `json:"lines,omitempty"`
}

// JournalLine represents an individual debit or credit line in a journal entry.
type JournalLine struct {
	ID             string    `json:"id"`
	JournalEntryID string    `json:"journal_entry_id"`
	AccountCode    string    `json:"account_code"`
	AccountName    string    `json:"account_name"`
	DebitAmount    int64     `json:"debit_amount"`
	CreditAmount   int64     `json:"credit_amount"`
	CreatedAt      time.Time `json:"created_at"`
	CreatedBy      string    `json:"created_by"`
	UpdatedAt      time.Time `json:"updated_at"`
	UpdatedBy      string    `json:"updated_by"`
}

// Account represents a Chart of Accounts entry.
type Account struct {
	Code      string    `json:"code"`
	Name      string    `json:"name"`
	Type      string    `json:"type"` // "ASSET", "LIABILITY", "EQUITY", "REVENUE", "EXPENSE"
	Balance   int64     `json:"balance"`
	Status    string    `json:"status"` // "ACTIVE", "INACTIVE"
	CreatedAt time.Time `json:"created_at"`
	CreatedBy string    `json:"created_by"`
	UpdatedAt time.Time `json:"updated_at"`
	UpdatedBy string    `json:"updated_by"`
}

// PaymentReceipt represents an AR cash collection from a customer.
type PaymentReceipt struct {
	ID             string    `json:"id"`
	CustomerID     string    `json:"customer_id"`
	InvoiceID      string    `json:"invoice_id"`
	Amount         int64     `json:"amount"`
	PaymentMethod  string    `json:"payment_method"`
	Reference      string    `json:"reference"`
	Status         string    `json:"status"`
	JournalEntryID string    `json:"journal_entry_id"`
	CreatedAt      time.Time `json:"created_at"`
	CreatedBy      string    `json:"created_by"`
	UpdatedAt      time.Time `json:"updated_at"`
	UpdatedBy      string    `json:"updated_by"`
}

// VendorPayment represents an AP cash disbursement to a vendor.
type VendorPayment struct {
	ID             string    `json:"id"`
	VendorID       string    `json:"vendor_id"`
	Amount         int64     `json:"amount"`
	PaymentMethod  string    `json:"payment_method"`
	Reference      string    `json:"reference"`
	Status         string    `json:"status"`
	JournalEntryID string    `json:"journal_entry_id"`
	CreatedAt      time.Time `json:"created_at"`
	CreatedBy      string    `json:"created_by"`
	UpdatedAt      time.Time `json:"updated_at"`
	UpdatedBy      string    `json:"updated_by"`
}

// ExpenseClaim represents an employee expense claim and approval.
type ExpenseClaim struct {
	ID             string    `json:"id"`
	EmployeeID     string    `json:"employee_id"`
	AccountCode    string    `json:"account_code"`
	Amount         int64     `json:"amount"`
	Description    string    `json:"description"`
	Status         string    `json:"status"` // "PENDING", "APPROVED", "REJECTED"
	JournalEntryID string    `json:"journal_entry_id"`
	CreatedAt      time.Time `json:"created_at"`
	CreatedBy      string    `json:"created_by"`
	UpdatedAt      time.Time `json:"updated_at"`
	UpdatedBy      string    `json:"updated_by"`
}

// FiscalPeriod represents an accounting period lock boundary (YYYY-MM).
type FiscalPeriod struct {
	ID           string     `json:"id"`
	CompanyID    string     `json:"company_id"`
	FiscalPeriod string     `json:"fiscal_period"`
	Status       string     `json:"status"` // "OPEN", "CLOSED"
	ClosedAt     *time.Time `json:"closed_at,omitempty"`
	ClosedBy     string     `json:"closed_by,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
	CreatedBy    string     `json:"created_by"`
	UpdatedAt    time.Time  `json:"updated_at"`
	UpdatedBy    string     `json:"updated_by"`
}

// StockTransfer represents a two-stage inter-warehouse transfer (IN_TRANSIT -> RECEIVED).
type StockTransfer struct {
	ID              string     `json:"id"`
	ItemID          string     `json:"item_id"`
	FromWarehouseID string     `json:"from_warehouse_id"`
	ToWarehouseID   string     `json:"to_warehouse_id"`
	Quantity        int32      `json:"quantity"`
	Status          string     `json:"status"` // "IN_TRANSIT", "RECEIVED"
	ReceivedAt      *time.Time `json:"received_at,omitempty"`
	ReceivedBy      string     `json:"received_by,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
	CreatedBy       string     `json:"created_by"`
	UpdatedAt       time.Time  `json:"updated_at"`
	UpdatedBy       string     `json:"updated_by"`
}

// CostingMethod selects inventory valuation methodology for COGS.
type CostingMethod string

const (
	CostingMovingAvg CostingMethod = "MOVING_AVG"
	CostingFIFO      CostingMethod = "FIFO"
)

// InventoryCostLayer tracks receipt lot unit cost and remaining quantity for Moving Average & FIFO.
type InventoryCostLayer struct {
	ID           string    `json:"id"`
	ItemID       string    `json:"item_id"`
	WarehouseID  string    `json:"warehouse_id"`
	UnitCost     int64     `json:"unit_cost"`
	RemainingQty int32     `json:"remaining_qty"`
	ReceivedAt   time.Time `json:"received_at"`
	CreatedAt    time.Time `json:"created_at"`
	CreatedBy    string    `json:"created_by"`
	UpdatedAt    time.Time `json:"updated_at"`
	UpdatedBy    string    `json:"updated_by"`
}

// TrialBalanceRow aggregates posted debit and credit totals per COA account.
type TrialBalanceRow struct {
	AccountCode string `json:"account_code"`
	AccountName string `json:"account_name"`
	AccountType string `json:"account_type"`
	TotalDebit  int64  `json:"total_debit"`
	TotalCredit int64  `json:"total_credit"`
}

// FinancialStatements aggregates Trial Balance, Income Statement, and Balance Sheet.
type FinancialStatements struct {
	TrialBalance       []*TrialBalanceRow `json:"trial_balance"`
	TotalDebit         int64              `json:"total_debit"`
	TotalCredit        int64              `json:"total_credit"`
	TotalRevenue       int64              `json:"total_revenue"`
	TotalCOGS          int64              `json:"total_cogs"`
	TotalOtherExpenses int64              `json:"total_other_expenses"`
	NetIncome          int64              `json:"net_income"`
	TotalAssets        int64              `json:"total_assets"`
	TotalLiabilities   int64              `json:"total_liabilities"`
	TotalEquity        int64              `json:"total_equity"`
}

// LeaveBalance tracks statutory annual paid leave accrued, used, and remaining per employee/year.
type LeaveBalance struct {
	ID            string    `json:"id"`
	EmployeeID    string    `json:"employee_id"`
	FiscalYear    int32     `json:"fiscal_year"`
	AccruedDays   float64   `json:"accrued_days"`
	UsedDays      float64   `json:"used_days"`
	RemainingDays float64   `json:"remaining_days"`
	CreatedAt     time.Time `json:"created_at"`
	CreatedBy     string    `json:"created_by"`
	UpdatedAt     time.Time `json:"updated_at"`
	UpdatedBy     string    `json:"updated_by"`
}

// LeaveRequest tracks employee annual/half-day leave requests and approval status.
type LeaveRequest struct {
	ID         string    `json:"id"`
	EmployeeID string    `json:"employee_id"`
	FiscalYear int32     `json:"fiscal_year"`
	LeaveType  string    `json:"leave_type"`
	StartDate  string    `json:"start_date"`
	EndDate    string    `json:"end_date"`
	Days       float64   `json:"days"`
	Reason     string    `json:"reason"`
	Status     string    `json:"status"`
	ApprovedBy string    `json:"approved_by"`
	CreatedAt  time.Time `json:"created_at"`
	CreatedBy  string    `json:"created_by"`
	UpdatedAt  time.Time `json:"updated_at"`
	UpdatedBy  string    `json:"updated_by"`
}

// OvertimeLog tracks employee overtime, night, and holiday minutes and computed statutory pay.
type OvertimeLog struct {
	ID                   string    `json:"id"`
	EmployeeID           string    `json:"employee_id"`
	WorkDate             string    `json:"work_date"`
	PeriodMonth          string    `json:"period_month"`
	OvertimeMinutes      int32     `json:"overtime_minutes"`
	NightMinutes         int32     `json:"night_minutes"`
	HolidayMinutes       int32     `json:"holiday_minutes"`
	HolidayOver8hMinutes int32     `json:"holiday_over_8h_minutes"`
	WeeklyTotalMinutes   int32     `json:"weekly_total_minutes"`
	Weekly52hExceeded    bool      `json:"weekly_52h_exceeded"`
	ComputedPay          int64     `json:"computed_pay"`
	Status               string    `json:"status"`
	ApprovedBy           string    `json:"approved_by"`
	CreatedAt            time.Time `json:"created_at"`
	CreatedBy            string    `json:"created_by"`
	UpdatedAt            time.Time `json:"updated_at"`
	UpdatedBy            string    `json:"updated_by"`
}

// SeveranceSettlement records statutory severance entitlement, retirement tax, and ledger entry ID.
type SeveranceSettlement struct {
	ID               string    `json:"id"`
	EmployeeID       string    `json:"employee_id"`
	HireDate         string    `json:"hire_date"`
	RetireDate       string    `json:"retire_date"`
	ServiceDays      int32     `json:"service_days"`
	DailyAverageWage int64     `json:"daily_average_wage"`
	AppliedDailyWage int64     `json:"applied_daily_wage"`
	GrossSeverance   int64     `json:"gross_severance"`
	IncomeTax        int64     `json:"income_tax"`
	LocalIncomeTax   int64     `json:"local_income_tax"`
	NetSeverance     int64     `json:"net_severance"`
	JournalEntryID   string    `json:"journal_entry_id"`
	Status           string    `json:"status"`
	CreatedAt        time.Time `json:"created_at"`
	CreatedBy        string    `json:"created_by"`
	UpdatedAt        time.Time `json:"updated_at"`
	UpdatedBy        string    `json:"updated_by"`
}


