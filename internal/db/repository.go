package db

import (
	"context"
	"errors"
	"time"
)

var (
	ErrNotFound          = errors.New("record not found")
	ErrDuplicateKey      = errors.New("duplicate key violation")
	ErrInsufficientStock = errors.New("insufficient inventory stock")
	ErrUnbalancedJournal = errors.New("unbalanced journal entry: total debits must equal total credits")
	ErrInvalidJournal    = errors.New("invalid journal entry: entry must be non-nil with positive amount and at least two valid lines")
	ErrCreditLimitExceeded    = errors.New("credit limit exceeded: outstanding balance plus order amount exceeds credit limit")
	ErrCustomerNotFound       = errors.New("customer not found")
	ErrCustomerAlreadyExists  = errors.New("customer with given tax_id already exists")
	ErrInvalidFulfillmentQty  = errors.New("invalid fulfillment quantity: must be positive")
	ErrOverFulfillment        = errors.New("fulfillment quantity exceeds remaining order quantity")
	ErrOverPayment            = errors.New("payment amount exceeds remaining invoice balance")
	ErrInvalidReturnQty       = errors.New("invalid return quantity: must be positive")
	ErrOverReturn             = errors.New("return quantity exceeds fulfilled or received quantity")
	ErrMatchToleranceExceeded = errors.New("3-way matching tolerance exceeded: billed quantity or amount exceeds goods receipt")
	ErrBudgetExceeded         = errors.New("budget exceeded: requested amount exceeds remaining department budget")
	ErrCapacityExceeded       = errors.New("work center daily capacity exceeded")
)

// ValidateJournalEntry enforces the fundamental double-entry balancing laws (WORM invariants):
// 1. Header is non-nil and TotalAmount > 0
// 2. Minimum of 2 lines (at least one debit and one credit)
// 3. Each line has a valid account code, non-negative amounts, and is strictly debit-only or credit-only
// 4. Sum(Debits) == Sum(Credits) == TotalAmount
func ValidateJournalEntry(entry *JournalEntry, lines []*JournalLine) error {
	if entry == nil || entry.TotalAmount <= 0 {
		return ErrInvalidJournal
	}
	if len(lines) < 2 {
		return ErrInvalidJournal
	}

	var totalDebit, totalCredit int64
	for _, l := range lines {
		if l == nil || l.AccountCode == "" {
			return ErrInvalidJournal
		}
		if l.DebitAmount < 0 || l.CreditAmount < 0 {
			return ErrInvalidJournal
		}
		if (l.DebitAmount > 0 && l.CreditAmount > 0) || (l.DebitAmount == 0 && l.CreditAmount == 0) {
			return ErrInvalidJournal
		}
		totalDebit += l.DebitAmount
		totalCredit += l.CreditAmount
	}

	if totalDebit != totalCredit || totalDebit != entry.TotalAmount {
		return ErrUnbalancedJournal
	}
	return nil
}

// ItemRepository defines operations for the items domain.
type ItemRepository interface {
	Get(ctx context.Context, id string) (*Item, error)
	GetBySKU(ctx context.Context, sku string) (*Item, error)
	List(ctx context.Context, limit, offset int32) ([]*Item, error)
	Create(ctx context.Context, item *Item) error
	Update(ctx context.Context, id string, name string, price int64, updatedBy string) (*Item, error)
}

// InventoryRepository defines operations for the inventory domain.
type InventoryRepository interface {
	Get(ctx context.Context, itemID string) (*Inventory, error)
	List(ctx context.Context, limit int32) ([]*Inventory, error)
	Create(ctx context.Context, inv *Inventory) error
	Reserve(ctx context.Context, itemID string, qty int32, updatedBy string) error
	Deduct(ctx context.Context, itemID string, qty int32, updatedBy string) error
	Release(ctx context.Context, itemID string, qty int32, updatedBy string) error
	Restore(ctx context.Context, itemID string, qty int32, updatedBy string) error
	Restock(ctx context.Context, itemID, warehouseID string, qty int32, updatedBy string) (*Inventory, error)
}

// InventoryReturningRepository is an optional fast-path interface implemented by engines
// (such as PostgreSQL/LionSQL) that return the mutated inventory row directly via
// UPDATE ... RETURNING, eliminating a redundant SELECT round-trip and distributed lock wait.
type InventoryReturningRepository interface {
	ReserveReturning(ctx context.Context, itemID string, qty int32, updatedBy string) (*Inventory, error)
	ReserveWithTxReturning(ctx context.Context, itemID, warehouseID string, qty int32, txID, updatedBy string) (*Inventory, error)
	DeductReturning(ctx context.Context, itemID string, qty int32, updatedBy string) (*Inventory, error)
}

// WarehouseRepository defines operations for the warehouse master domain.
type WarehouseRepository interface {
	Get(ctx context.Context, id string) (*Warehouse, error)
	GetByCode(ctx context.Context, code string) (*Warehouse, error)
	List(ctx context.Context, limit, offset int32) ([]*Warehouse, error)
	Create(ctx context.Context, warehouse *Warehouse) error
}

// InventoryTransactionRepository defines operations for the immutable inventory transaction log.
type InventoryTransactionRepository interface {
	Create(ctx context.Context, tx *InventoryTransaction) error
	ListByItem(ctx context.Context, itemID string, limit int32) ([]*InventoryTransaction, error)
	// ExistsByReference reports whether a transaction of txType already exists for
	// the item and reference (for example an order ID); used for idempotent processing.
	ExistsByReference(ctx context.Context, itemID, txType, referenceID string) (bool, error)
}

// BillingRepository defines operations for invoices and double-entry accounting ledgers.
// Architectural Guarantee (WORM - Write Once, Read Many):
// Invoices and journal entries are strictly append-only. Modifying or deleting ledger records
// (e.g. UpdateJournalEntry, DeleteJournalEntry) is strictly disallowed by design.
// Any corrective action must be executed by creating an opposing Reversal Journal Entry.
type BillingRepository interface {
	CreateInvoice(ctx context.Context, invoice *Invoice) error
	GetInvoice(ctx context.Context, id string) (*Invoice, error)
	GetInvoiceByOrderID(ctx context.Context, orderID string) (*Invoice, error)
	GetInvoiceByIdempotencyKey(ctx context.Context, key string) (*Invoice, error)
	ListInvoices(ctx context.Context, limit int32) ([]*Invoice, error)
	CreateJournal(ctx context.Context, entry *JournalEntry, lines []*JournalLine) error
	GetJournal(ctx context.Context, id string) (*JournalEntry, error)
}

// OrderRepository defines operations for the order domain.
type OrderRepository interface {
	Create(ctx context.Context, order *Order, items []*OrderItem) error
	CreateWithOutbox(ctx context.Context, order *Order, items []*OrderItem, outbox *OutboxEvent) error
	Get(ctx context.Context, id string) (*Order, error)
	GetByIdempotencyKey(ctx context.Context, key string) (*Order, error)
	ListRecent(ctx context.Context, limit, offset int32) ([]*Order, error)
	ListByCustomer(ctx context.Context, customerID string, limit, offset int32) ([]*Order, error)
	ListItems(ctx context.Context, orderID string) ([]*OrderItem, error)
	UpdateStatus(ctx context.Context, id string, status string, updatedBy string) error
}

// OrderFulfillmentRepository provides partial fulfillment and RMA persistence extensions.
type OrderFulfillmentRepository interface {
	FulfillOrderItem(ctx context.Context, orderID, itemID string, fulfillQty int32, updatedBy string) (*OrderItem, string, error)
	CreateReturnAuthorization(ctx context.Context, rma *ReturnAuthorization) error
	ListReturnAuthorizations(ctx context.Context, orderID string) ([]*ReturnAuthorization, error)
}

// InvoiceExtensionRepository provides partial payment tracking on invoices.
type InvoiceExtensionRepository interface {
	ApplyInvoicePayment(ctx context.Context, invoiceID string, amount int64, updatedBy string) (*Invoice, error)
}

// ProcurementExtensionRepository provides partial GRN receiving and vendor return persistence.
type ProcurementExtensionRepository interface {
	ReceivePOItem(ctx context.Context, poID, itemID string, qty int32, updatedBy string) (*PurchaseOrderItem, string, error)
	CreateVendorReturn(ctx context.Context, vr *VendorReturn) error
	ListVendorReturns(ctx context.Context, poID string) ([]*VendorReturn, error)
}

// FiscalPeriodRepository manages accounting period open/close lifecycle and PeriodLockChecker.
type FiscalPeriodRepository interface {
	PeriodLockChecker
	OpenPeriod(ctx context.Context, companyID, fiscalPeriod, actor string) (*FiscalPeriod, error)
	ClosePeriod(ctx context.Context, companyID, fiscalPeriod, actor string) (*FiscalPeriod, error)
	GetPeriod(ctx context.Context, companyID, fiscalPeriod string) (*FiscalPeriod, error)
}

// StockTransferRepository manages two-phase inter-warehouse stock transfers.
type StockTransferRepository interface {
	CreateStockTransfer(ctx context.Context, tr *StockTransfer) error
	CompleteStockTransfer(ctx context.Context, transferID, actor string) (*StockTransfer, error)
	GetStockTransfer(ctx context.Context, transferID string) (*StockTransfer, error)
}

// CostingRepository manages inventory cost layers and Moving Average / FIFO COGS consumption.
type CostingRepository interface {
	AddCostLayer(ctx context.Context, layer *InventoryCostLayer) error
	ConsumeCostLayers(ctx context.Context, itemID string, qty int32, method CostingMethod, actor string) (int64, error)
	ListCostLayers(ctx context.Context, itemID string) ([]*InventoryCostLayer, error)
}

// ReportingRepository aggregates journal lines against COA for Trial Balance & Financial Statements.
type ReportingRepository interface {
	GetTrialBalance(ctx context.Context) ([]*TrialBalanceRow, error)
}

// ManufacturingRepository manages multi-level BOMs and Work Orders (Scenarios 11 & 12).
type ManufacturingRepository interface {
	CreateBOM(ctx context.Context, bom *BOMHeader, lines []*BOMLine) error
	GetActiveBOMByProduct(ctx context.Context, productItemID string) (*BOMHeader, error)
	CreateWorkOrder(ctx context.Context, wo *WorkOrder) error
	GetWorkOrder(ctx context.Context, id string) (*WorkOrder, error)
	AddWorkOrderWIP(ctx context.Context, woID string, costDelta int64, actor string) (*WorkOrder, error)
	CompleteWorkOrder(ctx context.Context, woID string, completedQty int32, actor string) (*WorkOrder, error)
}

// FixedAssetRepository manages fixed asset capitalization, depreciation, and disposal (Scenario 13).
type FixedAssetRepository interface {
	CreateFixedAsset(ctx context.Context, asset *FixedAsset) error
	GetFixedAsset(ctx context.Context, id string) (*FixedAsset, error)
	ApplyDepreciation(ctx context.Context, id string, deprAmount int64, actor string) (*FixedAsset, error)
	DisposeFixedAsset(ctx context.Context, id string, actor string) (*FixedAsset, error)
}

// LotTraceabilityRepository manages FEFO lot allocation and recall trace queries (Scenario 18).
type LotTraceabilityRepository interface {
	CreateLot(ctx context.Context, lot *InventoryLot) error
	AllocateLotsFEFO(ctx context.Context, itemID, orderID, customerID string, qty int32, actor string) ([]*LotAllocation, error)
	TraceLotRecall(ctx context.Context, itemID, lotNumber string) ([]*LotAllocation, error)
	ListLotsByItem(ctx context.Context, itemID string) ([]*InventoryLot, error)
}

// FXRepository manages multi-currency rates and open foreign-currency items (Scenario 14).
type FXRepository interface {
	UpsertFXRate(ctx context.Context, rate *FXRate) error
	GetFXRate(ctx context.Context, fromCurrency, toCurrency, effectiveDate string) (*FXRate, error)
	CreateFXOpenItem(ctx context.Context, item *FXOpenItem) error
	SettleFXOpenItem(ctx context.Context, id, actor string) (*FXOpenItem, error)
	ListOpenFXItems(ctx context.Context, companyID string) ([]*FXOpenItem, error)
}

// IntercompanyRepository manages bilateral intercompany trades for group consolidation (Scenario 15).
type IntercompanyRepository interface {
	CreateIntercompanyTx(ctx context.Context, ic *IntercompanyTransaction) error
	ListIntercompanyTxs(ctx context.Context) ([]*IntercompanyTransaction, error)
}

// BudgetRepository manages department/account budget allocation and enforcement (Scenario 16).
type BudgetRepository interface {
	UpsertBudget(ctx context.Context, b *Budget) error
	ConsumeBudget(ctx context.Context, departmentID, accountCode, fiscalPeriod string, amount int64, actor string) (*Budget, error)
	GetBudget(ctx context.Context, departmentID, accountCode, fiscalPeriod string) (*Budget, error)
}

// ApprovalRepository manages multi-step approval workflows (Scenario 17).
type ApprovalRepository interface {
	CreateApprovalRequest(ctx context.Context, req *ApprovalRequest, steps []*ApprovalStep) error
	GetApprovalRequest(ctx context.Context, id string) (*ApprovalRequest, error)
	UpdateApprovalStepAndRequest(ctx context.Context, requestID string, stepOrder int32, approverID, decision, comment, nextStatus string, nextStep int32) (*ApprovalRequest, error)
	SetApprovalDelegation(ctx context.Context, requestID, delegatedTo, actor string) (*ApprovalRequest, error)
}

// AuditLogRepository persists and queries immutable audit trail records (Scenario 19).
type AuditLogRepository interface {
	AuditSink
	ListAuditLogs(ctx context.Context, entityType, entityID string) ([]AuditRecord, error)
}

// EnterpriseOpsRepository manages Phase 6 CRP Work Centers, WBS/POC, QMS, and Subscriptions (Scenarios 22-25).
type EnterpriseOpsRepository interface {
	UpsertWorkCenter(ctx context.Context, wc *WorkCenter) error
	ScheduleWorkCenter(ctx context.Context, code, scheduleDate string, mins int32, actor string) (*WorkCenter, error)
	CreateWBSProject(ctx context.Context, p *WBSProject) error
	RecordWBSCostAndRevenue(ctx context.Context, id string, costDelta, revDelta int64, actor string) (*WBSProject, error)
	CreateQualityInspection(ctx context.Context, qi *QualityInspection) error
	CompleteQualityInspection(ctx context.Context, id, status, disposition, journalID, actor string) (*QualityInspection, error)
	CreateSubscription(ctx context.Context, sub *SubscriptionContract) error
	RecognizeSubscriptionMonth(ctx context.Context, id, actor string) (*SubscriptionContract, int64, error)
}

// TreasuryTaxRepository manages Phase 7 Bank Reconciliation and E-Tax Invoices (Scenarios 26-27).
type TreasuryTaxRepository interface {
	CreateBankLine(ctx context.Context, line *BankStatementLine) error
	UpdateBankLineMatch(ctx context.Context, id, matchStatus, matchedDocID, journalID, actor string) (*BankStatementLine, error)
	ListBankLines(ctx context.Context, bankAccount string) ([]*BankStatementLine, error)
	CreateETaxInvoice(ctx context.Context, etax *ETaxInvoice) error
	UpdateETaxStatus(ctx context.Context, id, status, ntsIssueID, lastError string, retryDelta int32, actor string) (*ETaxInvoice, error)
	ListETaxInvoices(ctx context.Context) ([]*ETaxInvoice, error)
}

// PrivacyRepository manages encrypted PII storage and retention anonymization (Scenario 28).
type PrivacyRepository interface {
	StorePIIRecord(ctx context.Context, rec *PIIRecord) error
	GetPIIRecord(ctx context.Context, entityType, entityID, fieldName string) (*PIIRecord, error)
	AnonymizeExpiredPII(ctx context.Context, asOf time.Time, actor string) (int64, error)
}

// OrderCursorRepository provides O(1) ULID keyset pagination for large order tables.
type OrderCursorRepository interface {
	ListByCursor(ctx context.Context, cursorID string, limit int32) ([]*Order, error)
}

// JournalCursorRepository provides O(1) ULID keyset pagination for large journal ledger tables.
type JournalCursorRepository interface {
	ListJournalEntriesByCursor(ctx context.Context, cursorID string, limit int32) ([]*JournalEntry, error)
}

// InventoryTxCursorRepository provides O(1) ULID keyset pagination for inventory transaction logs.
type InventoryTxCursorRepository interface {
	ListByItemCursor(ctx context.Context, itemID, cursorID string, limit int32) ([]*InventoryTransaction, error)
}

func normalizeCursorLimit(limit int32) int32 {
	if limit <= 0 {
		return 50
	}
	if limit > 500 {
		return 500
	}
	return limit
}

// OutboxRepository defines operations for the transactional outbox pattern.
type OutboxRepository interface {
	Create(ctx context.Context, event *OutboxEvent) error
	ListPending(ctx context.Context, limit int32) ([]*OutboxEvent, error)
	MarkPublished(ctx context.Context, id string, updatedBy string) error
	MarkPublishedBatch(ctx context.Context, ids []string, updatedBy string) error
	IncrementRetry(ctx context.Context, id string, updatedBy string) error
}

// CustomerRepository defines operations for the customer & B2B credit domain.
type CustomerRepository interface {
	Get(ctx context.Context, id string) (*Customer, error)
	GetByTaxID(ctx context.Context, taxID string) (*Customer, error)
	List(ctx context.Context, limit, offset int32) ([]*Customer, error)
	Create(ctx context.Context, customer *Customer) error
	Update(ctx context.Context, customer *Customer) error
	// AdjustBalance atomicaly increases or decreases the customer's outstanding balance.
	AdjustBalance(ctx context.Context, id string, deltaAmount int64, updatedBy string) (*Customer, error)
}

// FinanceRepository defines operations for chart of accounts, AR cash receipts, AP payments, and expense claims.
type FinanceRepository interface {
	GetAccount(ctx context.Context, code string) (*Account, error)
	ListAccounts(ctx context.Context, accountType string, limit, offset int32) ([]*Account, int64, error)
	CreateAccount(ctx context.Context, account *Account) error
	AdjustAccountBalance(ctx context.Context, code string, delta int64, updatedBy string) (*Account, error)

	CreatePaymentReceipt(ctx context.Context, receipt *PaymentReceipt) error
	GetPaymentReceipt(ctx context.Context, id string) (*PaymentReceipt, error)
	ListPaymentReceipts(ctx context.Context, limit, offset int32) ([]*PaymentReceipt, error)

	CreateVendorPayment(ctx context.Context, payment *VendorPayment) error
	GetVendorPayment(ctx context.Context, id string) (*VendorPayment, error)
	ListVendorPayments(ctx context.Context, limit, offset int32) ([]*VendorPayment, error)

	CreateExpenseClaim(ctx context.Context, claim *ExpenseClaim) error
	GetExpenseClaim(ctx context.Context, id string) (*ExpenseClaim, error)
	UpdateExpenseClaimStatus(ctx context.Context, id, status, journalEntryID, updatedBy string) (*ExpenseClaim, error)
	ListExpenseClaims(ctx context.Context, status string, limit, offset int32) ([]*ExpenseClaim, int64, error)
}

// HRM Domain Models
type Department struct {
	ID        string
	Code      string
	Name      string
	ParentID  string
	ManagerID string
	CreatedAt time.Time
	CreatedBy string
	UpdatedAt time.Time
	UpdatedBy string
}

type Employee struct {
	ID             string
	UserID         string
	EmployeeNumber string
	Name           string
	Email          string
	Phone          string
	DepartmentID   string
	Position       string
	Status         string
	HireDate       time.Time
	CreatedAt      time.Time
	CreatedBy      string
	UpdatedAt      time.Time
	UpdatedBy      string
}

type Attendance struct {
	ID         string
	EmployeeID string
	WorkDate   time.Time
	CheckIn    string
	CheckOut   string
	Status     string
	Notes      string
	CreatedAt  time.Time
	CreatedBy  string
}

// HRMRepository defines operations for departments, employees, and attendance.
type HRMRepository interface {
	GetDepartment(ctx context.Context, id string) (*Department, error)
	GetDepartmentByCode(ctx context.Context, code string) (*Department, error)
	ListDepartments(ctx context.Context, limit, offset int32) ([]*Department, int64, error)
	CreateDepartment(ctx context.Context, dept *Department) error

	GetEmployee(ctx context.Context, id string) (*Employee, error)
	GetEmployeeByNumber(ctx context.Context, number string) (*Employee, error)
	GetEmployeeByUserID(ctx context.Context, userID string) (*Employee, error)
	ListEmployees(ctx context.Context, departmentID, status string, limit, offset int32) ([]*Employee, int64, error)
	CreateEmployee(ctx context.Context, emp *Employee) error
	UpdateEmployeeStatus(ctx context.Context, id, status, updatedBy string) (*Employee, error)

	RecordAttendance(ctx context.Context, att *Attendance) (*Attendance, error)
	ListAttendances(ctx context.Context, employeeID string, workDate *time.Time, limit, offset int32) ([]*Attendance, int64, error)
}

// Procurement Domain Models
type Vendor struct {
	ID           string
	Code         string
	Name         string
	ContactEmail string
	ContactPhone string
	PaymentTerms string
	Status       string
	CreatedAt    time.Time
	CreatedBy    string
	UpdatedAt    time.Time
	UpdatedBy    string
}

type PurchaseOrderItem struct {
	ID               string
	POID             string
	ItemID           string
	Quantity         int32
	ReceivedQuantity int32
	UnitPrice        int64
	Subtotal         int64
	CreatedAt        time.Time
	CreatedBy        string
}

type PurchaseOrder struct {
	ID          string
	PONumber    string
	VendorID    string
	TotalAmount int64
	Status      string
	Items       []*PurchaseOrderItem
	CreatedAt   time.Time
	CreatedBy   string
	UpdatedAt   time.Time
	UpdatedBy   string
}

type GoodsReceipt struct {
	ID             string
	POID           string
	WarehouseID    string
	Quantity       int32
	Status         string
	JournalEntryID string
	ReceivedAt     time.Time
	ReceivedBy     string
}

// Payroll Domain Models
type SalaryStructure struct {
	ID                 string
	EmployeeID         string
	BaseSalary         int64
	MealAllowance      int64
	TransportAllowance int64
	Status             string
	CreatedAt          time.Time
	CreatedBy          string
	UpdatedAt          time.Time
	UpdatedBy          string
}

type PayrollRun struct {
	ID             string
	RunNumber      string
	PeriodMonth    string
	TotalGross     int64
	TotalDeduction int64
	TotalNet       int64
	Status         string
	JournalEntryID string
	CreatedAt      time.Time
	CreatedBy      string
	UpdatedAt      time.Time
	UpdatedBy      string
}

type Payslip struct {
	ID                  string
	PayrollRunID        string
	EmployeeID          string
	BaseSalary          int64
	MealAllowance       int64
	TransportAllowance  int64
	GrossPay            int64
	NationalPension     int64
	HealthInsurance     int64
	EmploymentInsurance int64
	IncomeTax           int64
	TotalDeduction      int64
	NetPay              int64
	Status              string
	CreatedAt           time.Time
	CreatedBy           string
}

// PayrollRepository defines operations for compensation structures, batch payroll runs, and payslips.
type PayrollRepository interface {
	CreateSalaryStructure(ctx context.Context, s *SalaryStructure) error
	GetSalaryStructureByEmployee(ctx context.Context, employeeID string) (*SalaryStructure, error)
	ListSalaryStructures(ctx context.Context, limit, offset int32) ([]*SalaryStructure, int64, error)
	ListActiveSalaryStructures(ctx context.Context) ([]*SalaryStructure, error)

	CreatePayrollRun(ctx context.Context, r *PayrollRun) error
	GetPayrollRun(ctx context.Context, id string) (*PayrollRun, error)
	ListPayrollRuns(ctx context.Context, limit, offset int32) ([]*PayrollRun, int64, error)
	UpdatePayrollRunStatus(ctx context.Context, id, status, journalEntryID, updatedBy string) error

	CreatePayslip(ctx context.Context, p *Payslip) error
	ListPayslipsByRun(ctx context.Context, runID string) ([]*Payslip, error)
	ListPayslipsByEmployee(ctx context.Context, employeeID string, limit, offset int32) ([]*Payslip, int64, error)
}

// ProcurementRepository defines operations for vendors, purchase orders, and goods receipts.
type ProcurementRepository interface {
	GetVendor(ctx context.Context, id string) (*Vendor, error)
	GetVendorByCode(ctx context.Context, code string) (*Vendor, error)
	ListVendors(ctx context.Context, limit, offset int32) ([]*Vendor, int64, error)
	CreateVendor(ctx context.Context, v *Vendor) error

	GetPurchaseOrder(ctx context.Context, id string) (*PurchaseOrder, error)
	GetPurchaseOrderByNumber(ctx context.Context, poNumber string) (*PurchaseOrder, error)
	ListPurchaseOrders(ctx context.Context, vendorID, status string, limit, offset int32) ([]*PurchaseOrder, int64, error)
	CreatePurchaseOrder(ctx context.Context, po *PurchaseOrder, items []*PurchaseOrderItem) error
	UpdatePurchaseOrderStatus(ctx context.Context, id, status, updatedBy string) error

	CreateGoodsReceipt(ctx context.Context, gr *GoodsReceipt) error
	GetGoodsReceipt(ctx context.Context, id string) (*GoodsReceipt, error)
	ListGoodsReceipts(ctx context.Context, poID string, limit, offset int32) ([]*GoodsReceipt, int64, error)
}

// RepositoryRegistry aggregates all domain repository interfaces (SSOT).
type RepositoryRegistry interface {
	Items() ItemRepository
	Inventories() InventoryRepository
	InventoryTransactions() InventoryTransactionRepository
	Warehouses() WarehouseRepository
	Orders() OrderRepository
	Billing() BillingRepository
	Finance() FinanceRepository
	Customers() CustomerRepository
	HRM() HRMRepository
	Procurement() ProcurementRepository
	Payroll() PayrollRepository
	Outbox() OutboxRepository
	Close() error
}

// KRLaborRepository defines persistence for Korean Labor Standards Act leave, overtime, and severance.
type KRLaborRepository interface {
	UpsertLeaveBalance(ctx context.Context, b *LeaveBalance) error
	GetLeaveBalance(ctx context.Context, employeeID string, fiscalYear int32) (*LeaveBalance, error)
	ListLeaveBalances(ctx context.Context, fiscalYear int32) ([]*LeaveBalance, error)
	DeductLeaveBalanceAtomic(ctx context.Context, employeeID string, fiscalYear int32, days float64, updatedBy string) (*LeaveBalance, error)

	CreateLeaveRequest(ctx context.Context, req *LeaveRequest) error
	GetLeaveRequest(ctx context.Context, id string) (*LeaveRequest, error)
	ListLeaveRequests(ctx context.Context, employeeID string) ([]*LeaveRequest, error)
	ApproveLeaveRequestAtomic(ctx context.Context, id, approvedBy string) (*LeaveRequest, error)

	CreateOvertimeLog(ctx context.Context, log *OvertimeLog) error
	GetOvertimeLog(ctx context.Context, id string) (*OvertimeLog, error)
	ListOvertimeLogs(ctx context.Context, employeeID, periodMonth string) ([]*OvertimeLog, error)
	ApproveOvertimeLogAtomic(ctx context.Context, id, approvedBy string) (*OvertimeLog, error)
	SumApprovedOvertimePay(ctx context.Context, employeeID, periodMonth string) (int64, error)

	CreateSeveranceSettlement(ctx context.Context, s *SeveranceSettlement) error
	GetSeveranceByEmployee(ctx context.Context, employeeID string) (*SeveranceSettlement, error)
	ListSeveranceSettlements(ctx context.Context) ([]*SeveranceSettlement, error)
}

// KRLaborProvider is an optional interface implemented by RepositoryRegistry engines supporting KR labor persistence.
type KRLaborProvider interface {
	KRLabor() KRLaborRepository
}
