package hermetic

import (
	"context"
	"errors"
	"sync"
	"time"

	"grove/internal/db"
	"grove/internal/event"
	"grove/internal/id"
)

// MemoryRegistry implements db.RepositoryRegistry entirely in Go memory.
type MemoryRegistry struct {
	items        *memoryItemRepo
	inventories  *memoryInventoryRepo
	invTx        *memoryInventoryTxRepo
	warehouses   *memoryWarehouseRepo
	orders       *memoryOrderRepo
	billing      *memoryBillingRepo
	finance      *memoryFinanceRepo
	customers    *memoryCustomerRepo
	hrm          *memoryHRMRepo
	procurement  *memoryProcurementRepo
	payroll      *memoryPayrollRepo
	outbox       *memoryOutboxRepo
	dlq          *event.MemoryDLQManager
	krLabor      *memoryKRLaborRepo
}

// NewMemoryRegistry creates a fully isolated, thread-safe in-memory repository registry.
func NewMemoryRegistry() *MemoryRegistry {
	invTx := &memoryInventoryTxRepo{txs: make([]*db.InventoryTransaction, 0)}
	inv := &memoryInventoryRepo{
		data:   make(map[string]*db.Inventory),
		txRepo: invTx,
	}
	outboxRepo := &memoryOutboxRepo{events: make([]*db.OutboxEvent, 0)}
	whRepo := &memoryWarehouseRepo{
		data:   make(map[string]*db.Warehouse),
		byCode: make(map[string]*db.Warehouse),
	}
	defWH := &db.Warehouse{
		ID:        "wh_default",
		Code:      "WH-MAIN",
		Name:      "Main Fulfillment Center",
		Location:  "Seoul HQ",
		Status:    "ACTIVE",
		CreatedAt: time.Now(),
		CreatedBy: "system",
		UpdatedAt: time.Now(),
		UpdatedBy: "system",
	}
	whRepo.data[defWH.ID] = defWH
	whRepo.byCode[defWH.Code] = defWH

	finRepo := &memoryFinanceRepo{
		accounts: make(map[string]*db.Account),
		receipts: make(map[string]*db.PaymentReceipt),
		payments: make(map[string]*db.VendorPayment),
		claims:   make(map[string]*db.ExpenseClaim),
	}
	// Seed standard Chart of Accounts
	now := time.Now()
	defaultAccounts := []*db.Account{
		{Code: "1001", Name: "보통예금", Type: "ASSET", Status: "ACTIVE", CreatedAt: now, UpdatedAt: now, CreatedBy: "system", UpdatedBy: "system"},
		{Code: "1100", Name: "외상매출금", Type: "ASSET", Status: "ACTIVE", CreatedAt: now, UpdatedAt: now, CreatedBy: "system", UpdatedBy: "system"},
		{Code: "1150", Name: "관계사채권", Type: "ASSET", Status: "ACTIVE", CreatedAt: now, UpdatedAt: now, CreatedBy: "system", UpdatedBy: "system"},
		{Code: "1160", Name: "미청구공사", Type: "ASSET", Status: "ACTIVE", CreatedAt: now, UpdatedAt: now, CreatedBy: "system", UpdatedBy: "system"},
		{Code: "1200", Name: "재고자산", Type: "ASSET", Status: "ACTIVE", CreatedAt: now, UpdatedAt: now, CreatedBy: "system", UpdatedBy: "system"},
		{Code: "1210", Name: "재공품(WIP)", Type: "ASSET", Status: "ACTIVE", CreatedAt: now, UpdatedAt: now, CreatedBy: "system", UpdatedBy: "system"},
		{Code: "1350", Name: "선급세금", Type: "ASSET", Status: "ACTIVE", CreatedAt: now, UpdatedAt: now, CreatedBy: "system", UpdatedBy: "system"},
		{Code: "1500", Name: "고정자산", Type: "ASSET", Status: "ACTIVE", CreatedAt: now, UpdatedAt: now, CreatedBy: "system", UpdatedBy: "system"},
		{Code: "1510", Name: "감가상각누계액", Type: "ASSET", Status: "ACTIVE", CreatedAt: now, UpdatedAt: now, CreatedBy: "system", UpdatedBy: "system"},
		{Code: "2100", Name: "외상매입금", Type: "LIABILITY", Status: "ACTIVE", CreatedAt: now, UpdatedAt: now, CreatedBy: "system", UpdatedBy: "system"},
		{Code: "2150", Name: "관계사채무", Type: "LIABILITY", Status: "ACTIVE", CreatedAt: now, UpdatedAt: now, CreatedBy: "system", UpdatedBy: "system"},
		{Code: "4150", Name: "내부매출", Type: "REVENUE", Status: "ACTIVE", CreatedAt: now, UpdatedAt: now, CreatedBy: "system", UpdatedBy: "system"},
		{Code: "5150", Name: "내부매입", Type: "EXPENSE", Status: "ACTIVE", CreatedAt: now, UpdatedAt: now, CreatedBy: "system", UpdatedBy: "system"},
		{Code: "6030", Name: "외환차손", Type: "EXPENSE", Status: "ACTIVE", CreatedAt: now, UpdatedAt: now, CreatedBy: "system", UpdatedBy: "system"},
		{Code: "6035", Name: "외화환산손실", Type: "EXPENSE", Status: "ACTIVE", CreatedAt: now, UpdatedAt: now, CreatedBy: "system", UpdatedBy: "system"},
		{Code: "6040", Name: "지급수수료", Type: "EXPENSE", Status: "ACTIVE", CreatedAt: now, UpdatedAt: now, CreatedBy: "system", UpdatedBy: "system"},
		{Code: "7010", Name: "외환차익", Type: "REVENUE", Status: "ACTIVE", CreatedAt: now, UpdatedAt: now, CreatedBy: "system", UpdatedBy: "system"},
		{Code: "7015", Name: "외화환산이익", Type: "REVENUE", Status: "ACTIVE", CreatedAt: now, UpdatedAt: now, CreatedBy: "system", UpdatedBy: "system"},
		{Code: "2550", Name: "부가세예수금", Type: "LIABILITY", Status: "ACTIVE", CreatedAt: now, UpdatedAt: now, CreatedBy: "system", UpdatedBy: "system"},
		{Code: "2560", Name: "부가세대급금", Type: "ASSET", Status: "ACTIVE", CreatedAt: now, UpdatedAt: now, CreatedBy: "system", UpdatedBy: "system"},
		{Code: "3100", Name: "자본금", Type: "EQUITY", Status: "ACTIVE", CreatedAt: now, UpdatedAt: now, CreatedBy: "system", UpdatedBy: "system"},
		{Code: "4001", Name: "상품매출", Type: "REVENUE", Status: "ACTIVE", CreatedAt: now, UpdatedAt: now, CreatedBy: "system", UpdatedBy: "system"},
		{Code: "5001", Name: "매출원가", Type: "EXPENSE", Status: "ACTIVE", CreatedAt: now, UpdatedAt: now, CreatedBy: "system", UpdatedBy: "system"},
		{Code: "5002", Name: "재고감모손실", Type: "EXPENSE", Status: "ACTIVE", CreatedAt: now, UpdatedAt: now, CreatedBy: "system", UpdatedBy: "system"},
		{Code: "6001", Name: "여비교통비", Type: "EXPENSE", Status: "ACTIVE", CreatedAt: now, UpdatedAt: now, CreatedBy: "system", UpdatedBy: "system"},
		{Code: "6002", Name: "복리후생비", Type: "EXPENSE", Status: "ACTIVE", CreatedAt: now, UpdatedAt: now, CreatedBy: "system", UpdatedBy: "system"},
		{Code: "6003", Name: "급여", Type: "EXPENSE", Status: "ACTIVE", CreatedAt: now, UpdatedAt: now, CreatedBy: "system", UpdatedBy: "system"},
		{Code: "6010", Name: "감가상각비", Type: "EXPENSE", Status: "ACTIVE", CreatedAt: now, UpdatedAt: now, CreatedBy: "system", UpdatedBy: "system"},
		{Code: "6020", Name: "유형자산처분손실", Type: "EXPENSE", Status: "ACTIVE", CreatedAt: now, UpdatedAt: now, CreatedBy: "system", UpdatedBy: "system"},
		{Code: "7001", Name: "유형자산처분이익", Type: "REVENUE", Status: "ACTIVE", CreatedAt: now, UpdatedAt: now, CreatedBy: "system", UpdatedBy: "system"},
		{Code: "2200", Name: "예수금", Type: "LIABILITY", Status: "ACTIVE", CreatedAt: now, UpdatedAt: now, CreatedBy: "system", UpdatedBy: "system"},
		{Code: "2300", Name: "선수수익", Type: "LIABILITY", Status: "ACTIVE", CreatedAt: now, UpdatedAt: now, CreatedBy: "system", UpdatedBy: "system"},
		{Code: "5010", Name: "매입가격차이(PPV)", Type: "EXPENSE", Status: "ACTIVE", CreatedAt: now, UpdatedAt: now, CreatedBy: "system", UpdatedBy: "system"},
		{Code: "5015", Name: "원가수량차이", Type: "EXPENSE", Status: "ACTIVE", CreatedAt: now, UpdatedAt: now, CreatedBy: "system", UpdatedBy: "system"},
		{Code: "5020", Name: "품질폐기손실", Type: "EXPENSE", Status: "ACTIVE", CreatedAt: now, UpdatedAt: now, CreatedBy: "system", UpdatedBy: "system"},
	}
	for _, acc := range defaultAccounts {
		finRepo.accounts[acc.Code] = acc
	}

	return &MemoryRegistry{
		items:       &memoryItemRepo{data: make(map[string]*db.Item)},
		inventories: inv,
		invTx:       invTx,
		warehouses:  whRepo,
		orders: &memoryOrderRepo{
			orders:     make(map[string]*db.Order),
			items:      make(map[string][]*db.OrderItem),
			byIK:       make(map[string]*db.Order),
			outboxRepo: outboxRepo,
		},
		billing: &memoryBillingRepo{
			invoices: make(map[string]*db.Invoice),
			byIK:     make(map[string]*db.Invoice),
			journals: make(map[string]*db.JournalEntry),
			lines:    make(map[string][]*db.JournalLine),
			finRepo:  finRepo,
		},
		finance: finRepo,
		customers: &memoryCustomerRepo{
			data:    make(map[string]*db.Customer),
			byTaxID: make(map[string]*db.Customer),
		},
		hrm:         newMemoryHRMRepo(),
		procurement: newMemoryProcurementRepo(),
		payroll:     newMemoryPayrollRepo(),
		outbox:      outboxRepo,
		dlq:         event.NewMemoryDLQManager(),
		krLabor:     newMemoryKRLaborRepo(),
	}
}

func (r *MemoryRegistry) Items() db.ItemRepository                                 { return r.items }
func (r *MemoryRegistry) Inventories() db.InventoryRepository                     { return r.inventories }
func (r *MemoryRegistry) InventoryTransactions() db.InventoryTransactionRepository { return r.invTx }
func (r *MemoryRegistry) Warehouses() db.WarehouseRepository                       { return r.warehouses }
func (r *MemoryRegistry) Orders() db.OrderRepository                               { return r.orders }
func (r *MemoryRegistry) Billing() db.BillingRepository                             { return r.billing }
func (r *MemoryRegistry) Finance() db.FinanceRepository                             { return r.finance }
func (r *MemoryRegistry) Customers() db.CustomerRepository                         { return r.customers }
func (r *MemoryRegistry) HRM() db.HRMRepository                                     { return r.hrm }
func (r *MemoryRegistry) Procurement() db.ProcurementRepository                     { return r.procurement }
func (r *MemoryRegistry) Payroll() db.PayrollRepository                             { return r.payroll }
func (r *MemoryRegistry) Outbox() db.OutboxRepository                               { return r.outbox }
func (r *MemoryRegistry) DLQ() *event.MemoryDLQManager                             { return r.dlq }
func (r *MemoryRegistry) KRLabor() db.KRLaborRepository                             { return r.krLabor }
func (r *MemoryRegistry) Close() error                                              { return nil }

// --- In-Memory Items ---

type memoryItemRepo struct {
	mu   sync.RWMutex
	data map[string]*db.Item
}

func (r *memoryItemRepo) Get(ctx context.Context, id string) (*db.Item, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	it, ok := r.data[id]
	if !ok {
		return nil, db.ErrNotFound
	}
	return it, nil
}

func (r *memoryItemRepo) GetBySKU(ctx context.Context, sku string) (*db.Item, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, it := range r.data {
		if it.SKU == sku {
			return it, nil
		}
	}
	return nil, db.ErrNotFound
}

func (r *memoryItemRepo) List(ctx context.Context, limit, offset int32) ([]*db.Item, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	res := make([]*db.Item, 0, len(r.data))
	for _, it := range r.data {
		res = append(res, it)
	}
	return res, nil
}

func (r *memoryItemRepo) Create(ctx context.Context, item *db.Item) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if item.ID == "" {
		item.ID = id.NewWithPrefix("prod_")
	}
	r.data[item.ID] = item
	return nil
}

func (r *memoryItemRepo) Update(ctx context.Context, id string, name string, price int64, updatedBy string) (*db.Item, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	it, ok := r.data[id]
	if !ok {
		return nil, db.ErrNotFound
	}
	it.Name = name
	it.Price = price
	it.UpdatedBy = updatedBy
	it.UpdatedAt = time.Now()
	return it, nil
}

// --- In-Memory Inventory ---

type memoryInventoryRepo struct {
	mu            sync.RWMutex
	data          map[string]*db.Inventory
	transfers     map[string]*db.StockTransfer
	costLayers    []*db.InventoryCostLayer
	lots          []*db.InventoryLot
	lotAllocs     []*db.LotAllocation
	txRepo        *memoryInventoryTxRepo
}

func (r *memoryInventoryRepo) Get(ctx context.Context, itemID string) (*db.Inventory, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	inv, ok := r.data[itemID]
	if !ok {
		return nil, db.ErrNotFound
	}
	return inv, nil
}

func (r *memoryInventoryRepo) List(ctx context.Context, limit int32) ([]*db.Inventory, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	res := make([]*db.Inventory, 0, len(r.data))
	for _, inv := range r.data {
		res = append(res, inv)
	}
	return res, nil
}

func (r *memoryInventoryRepo) Create(ctx context.Context, inv *db.Inventory) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if inv.WarehouseID == "" {
		inv.WarehouseID = "wh_default"
	}
	if inv.SafetyStockThreshold == 0 {
		inv.SafetyStockThreshold = 10
	}
	inv.AvailableQuantity = inv.Quantity - inv.ReservedQuantity
	r.data[inv.ItemID] = inv
	return nil
}

func (r *memoryInventoryRepo) Reserve(ctx context.Context, itemID string, qty int32, updatedBy string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	inv, ok := r.data[itemID]
	if !ok {
		return db.ErrNotFound
	}
	if inv.Quantity-inv.ReservedQuantity < qty {
		return db.ErrInsufficientStock
	}
	inv.ReservedQuantity += qty
	inv.AvailableQuantity = inv.Quantity - inv.ReservedQuantity
	inv.UpdatedBy = updatedBy
	inv.UpdatedAt = time.Now()

	whID := inv.WarehouseID
	if whID == "" {
		whID = "wh_default"
	}
	_ = r.txRepo.Create(ctx, &db.InventoryTransaction{
		ID:              id.NewWithPrefix("tx_"),
		ItemID:          itemID,
		WarehouseID:     whID,
		TransactionType: "RESERVE",
		Quantity:        qty,
		BalanceAfter:    inv.AvailableQuantity,
		CreatedBy:       updatedBy,
	})
	return nil
}

func (r *memoryInventoryRepo) Deduct(ctx context.Context, itemID string, qty int32, updatedBy string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	inv, ok := r.data[itemID]
	if !ok {
		return db.ErrNotFound
	}
	if inv.ReservedQuantity < qty {
		return db.ErrInsufficientStock
	}
	inv.Quantity -= qty
	inv.ReservedQuantity -= qty
	inv.AvailableQuantity = inv.Quantity - inv.ReservedQuantity
	inv.UpdatedBy = updatedBy
	inv.UpdatedAt = time.Now()
	return nil
}

func (r *memoryInventoryRepo) Release(ctx context.Context, itemID string, qty int32, updatedBy string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	inv, ok := r.data[itemID]
	if !ok {
		return db.ErrNotFound
	}
	if inv.ReservedQuantity < qty {
		inv.ReservedQuantity = 0
	} else {
		inv.ReservedQuantity -= qty
	}
	inv.AvailableQuantity = inv.Quantity - inv.ReservedQuantity
	inv.UpdatedBy = updatedBy
	inv.UpdatedAt = time.Now()
	return nil
}

func (r *memoryInventoryRepo) Restore(ctx context.Context, itemID string, qty int32, updatedBy string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	inv, ok := r.data[itemID]
	if !ok {
		return db.ErrNotFound
	}
	inv.Quantity += qty
	inv.AvailableQuantity = inv.Quantity - inv.ReservedQuantity
	inv.UpdatedBy = updatedBy
	inv.UpdatedAt = time.Now()
	return nil
}

func (r *memoryInventoryRepo) Restock(ctx context.Context, itemID, warehouseID string, qty int32, updatedBy string) (*db.Inventory, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if warehouseID == "" {
		warehouseID = "wh_default"
	}
	inv, ok := r.data[itemID]
	if !ok {
		inv = &db.Inventory{
			ItemID:               itemID,
			WarehouseID:          warehouseID,
			Quantity:             qty,
			ReservedQuantity:     0,
			AvailableQuantity:    qty,
			SafetyStockThreshold: 10,
			CreatedAt:            time.Now(),
			CreatedBy:            updatedBy,
			UpdatedAt:            time.Now(),
			UpdatedBy:            updatedBy,
		}
		r.data[itemID] = inv
		return inv, nil
	}
	inv.Quantity += qty
	inv.AvailableQuantity = inv.Quantity - inv.ReservedQuantity
	if warehouseID != "" {
		inv.WarehouseID = warehouseID
	}
	inv.UpdatedBy = updatedBy
	inv.UpdatedAt = time.Now()
	return inv, nil
}

// --- In-Memory Inventory Transactions ---

type memoryInventoryTxRepo struct {
	mu  sync.RWMutex
	txs []*db.InventoryTransaction
}

func (r *memoryInventoryTxRepo) Create(ctx context.Context, tx *db.InventoryTransaction) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if tx.ID == "" {
		tx.ID = id.NewWithPrefix("tx_")
	}
	tx.CreatedAt = time.Now()
	r.txs = append(r.txs, tx)
	return nil
}

func (r *memoryInventoryTxRepo) ListByItem(ctx context.Context, itemID string, limit int32) ([]*db.InventoryTransaction, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var res []*db.InventoryTransaction
	for _, tx := range r.txs {
		if tx.ItemID == itemID {
			res = append(res, tx)
		}
	}
	return res, nil
}

func (r *memoryInventoryTxRepo) ExistsByReference(ctx context.Context, itemID, txType, referenceID string) (bool, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, tx := range r.txs {
		if tx.ItemID == itemID && tx.TransactionType == txType && tx.ReferenceID == referenceID {
			return true, nil
		}
	}
	return false, nil
}

// --- In-Memory Orders ---

type memoryOrderRepo struct {
	mu         sync.RWMutex
	orders     map[string]*db.Order
	items      map[string][]*db.OrderItem
	byIK       map[string]*db.Order
	rmas       map[string][]*db.ReturnAuthorization
	outboxRepo *memoryOutboxRepo
}

func (r *memoryOrderRepo) Create(ctx context.Context, order *db.Order, items []*db.OrderItem) error {
	return r.CreateWithOutbox(ctx, order, items, nil)
}

func (r *memoryOrderRepo) CreateWithOutbox(ctx context.Context, order *db.Order, items []*db.OrderItem, outbox *db.OutboxEvent) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if order.IdempotencyKey != "" {
		if _, ok := r.byIK[order.IdempotencyKey]; ok {
			return db.ErrDuplicateKey
		}
		r.byIK[order.IdempotencyKey] = order
	}

	order.CreatedAt = time.Now()
	order.UpdatedAt = time.Now()
	r.orders[order.ID] = order
	r.items[order.ID] = items

	if outbox != nil && r.outboxRepo != nil {
		_ = r.outboxRepo.Create(ctx, outbox)
	}
	return nil
}

func (r *memoryOrderRepo) Get(ctx context.Context, id string) (*db.Order, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	ord, ok := r.orders[id]
	if !ok {
		return nil, db.ErrNotFound
	}
	return ord, nil
}

func (r *memoryOrderRepo) GetByIdempotencyKey(ctx context.Context, key string) (*db.Order, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	ord, ok := r.byIK[key]
	if !ok {
		return nil, db.ErrNotFound
	}
	return ord, nil
}

func (r *memoryOrderRepo) ListRecent(ctx context.Context, limit, offset int32) ([]*db.Order, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	res := make([]*db.Order, 0, len(r.orders))
	for _, ord := range r.orders {
		res = append(res, ord)
	}
	return res, nil
}

func (r *memoryOrderRepo) ListByCustomer(ctx context.Context, customerID string, limit, offset int32) ([]*db.Order, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var res []*db.Order
	for _, ord := range r.orders {
		if ord.CustomerID == customerID {
			res = append(res, ord)
		}
	}
	return res, nil
}

func (r *memoryOrderRepo) ListItems(ctx context.Context, orderID string) ([]*db.OrderItem, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.items[orderID], nil
}

func (r *memoryOrderRepo) UpdateStatus(ctx context.Context, id string, status string, updatedBy string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	ord, ok := r.orders[id]
	if !ok {
		return db.ErrNotFound
	}
	ord.Status = status
	ord.UpdatedBy = updatedBy
	ord.UpdatedAt = time.Now()
	return nil
}

func (r *memoryOrderRepo) ListByCursor(ctx context.Context, cursorID string, limit int32) ([]*db.Order, error) {
	if limit <= 0 {
		limit = 50
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	var ids []string
	for id := range r.orders {
		if cursorID == "" || id < cursorID {
			ids = append(ids, id)
		}
	}
	// Descending ULID order
	for i := 0; i < len(ids); i++ {
		for j := i + 1; j < len(ids); j++ {
			if ids[j] > ids[i] {
				ids[i], ids[j] = ids[j], ids[i]
			}
		}
	}
	if int32(len(ids)) > limit {
		ids = ids[:limit]
	}
	res := make([]*db.Order, len(ids))
	for i, id := range ids {
		cp := *r.orders[id]
		res[i] = &cp
	}
	return res, nil
}

func (r *memoryOrderRepo) FulfillOrderItem(ctx context.Context, orderID, itemID string, fulfillQty int32, updatedBy string) (*db.OrderItem, string, error) {
	if fulfillQty <= 0 {
		return nil, "", db.ErrInvalidFulfillmentQty
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	ord, ok := r.orders[orderID]
	if !ok {
		return nil, "", db.ErrNotFound
	}
	items := r.items[orderID]
	var target *db.OrderItem
	for _, it := range items {
		if it.ItemID == itemID {
			target = it
			break
		}
	}
	if target == nil {
		return nil, "", db.ErrNotFound
	}
	if target.FulfilledQuantity+fulfillQty > target.Quantity {
		return nil, "", db.ErrOverFulfillment
	}
	target.FulfilledQuantity += fulfillQty
	target.UpdatedBy = updatedBy
	target.UpdatedAt = time.Now()

	allDone := true
	for _, it := range items {
		if it.FulfilledQuantity < it.Quantity {
			allDone = false
			break
		}
	}
	newStatus := "PARTIALLY_FULFILLED"
	if allDone {
		newStatus = "FULFILLED"
	}
	ord.Status = newStatus
	ord.UpdatedBy = updatedBy
	ord.UpdatedAt = time.Now()
	cp := *target
	return &cp, newStatus, nil
}

func (r *memoryOrderRepo) CreateReturnAuthorization(ctx context.Context, rma *db.ReturnAuthorization) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.rmas == nil {
		r.rmas = make(map[string][]*db.ReturnAuthorization)
	}
	now := time.Now()
	cp := *rma
	cp.CreatedAt = now
	cp.UpdatedAt = now
	r.rmas[rma.OrderID] = append(r.rmas[rma.OrderID], &cp)
	rma.CreatedAt = now
	rma.UpdatedAt = now
	return nil
}

func (r *memoryOrderRepo) ListReturnAuthorizations(ctx context.Context, orderID string) ([]*db.ReturnAuthorization, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	list := r.rmas[orderID]
	res := make([]*db.ReturnAuthorization, len(list))
	for i, item := range list {
		cp := *item
		res[i] = &cp
	}
	return res, nil
}

// --- In-Memory Billing ---

type memoryBillingRepo struct {
	mu       sync.RWMutex
	invoices map[string]*db.Invoice
	byIK     map[string]*db.Invoice
	journals map[string]*db.JournalEntry
	lines    map[string][]*db.JournalLine
	finRepo  *memoryFinanceRepo
}

func (r *memoryBillingRepo) CreateInvoice(ctx context.Context, invoice *db.Invoice) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if invoice.IdempotencyKey != "" {
		if _, ok := r.byIK[invoice.IdempotencyKey]; ok {
			return db.ErrDuplicateKey
		}
		r.byIK[invoice.IdempotencyKey] = invoice
	}
	invoice.CreatedAt = time.Now()
	invoice.UpdatedAt = time.Now()
	r.invoices[invoice.ID] = invoice
	return nil
}

func (r *memoryBillingRepo) GetInvoice(ctx context.Context, id string) (*db.Invoice, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	inv, ok := r.invoices[id]
	if !ok {
		return nil, db.ErrNotFound
	}
	return inv, nil
}

func (r *memoryBillingRepo) GetInvoiceByOrderID(ctx context.Context, orderID string) (*db.Invoice, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, inv := range r.invoices {
		if inv.OrderID == orderID {
			return inv, nil
		}
	}
	return nil, db.ErrNotFound
}

func (r *memoryBillingRepo) GetInvoiceByIdempotencyKey(ctx context.Context, key string) (*db.Invoice, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	inv, ok := r.byIK[key]
	if !ok {
		return nil, db.ErrNotFound
	}
	return inv, nil
}

func (r *memoryBillingRepo) ListInvoices(ctx context.Context, limit int32) ([]*db.Invoice, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	res := make([]*db.Invoice, 0, len(r.invoices))
	for _, inv := range r.invoices {
		res = append(res, inv)
	}
	return res, nil
}

func (r *memoryBillingRepo) CreateJournal(ctx context.Context, entry *db.JournalEntry, lines []*db.JournalLine) error {
	if err := db.ValidateJournalEntry(entry, lines); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	entry.CreatedAt = time.Now()
	entry.UpdatedAt = time.Now()
	copiedLines := make([]*db.JournalLine, len(lines))
	entryLines := make([]db.JournalLine, len(lines))
	for i, l := range lines {
		lCopy := *l
		lCopy.CreatedAt = time.Now()
		lCopy.UpdatedAt = time.Now()
		copiedLines[i] = &lCopy
		entryLines[i] = lCopy
	}
	entry.Lines = entryLines
	r.journals[entry.ID] = entry
	r.lines[entry.ID] = copiedLines
	return nil
}

func (r *memoryBillingRepo) GetJournal(ctx context.Context, id string) (*db.JournalEntry, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	j, ok := r.journals[id]
	if !ok {
		return nil, db.ErrNotFound
	}
	jCopy := *j
	if lines, ok := r.lines[id]; ok {
		jCopy.Lines = make([]db.JournalLine, len(lines))
		for i, l := range lines {
			jCopy.Lines[i] = *l
		}
	}
	return &jCopy, nil
}

func (r *memoryBillingRepo) ApplyInvoicePayment(ctx context.Context, invoiceID string, amount int64, updatedBy string) (*db.Invoice, error) {
	if amount <= 0 {
		return nil, errors.New("payment amount must be positive")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	inv, ok := r.invoices[invoiceID]
	if !ok {
		return nil, db.ErrNotFound
	}
	if inv.PaidAmount+amount > inv.Amount {
		return nil, db.ErrOverPayment
	}
	inv.PaidAmount += amount
	if inv.PaidAmount >= inv.Amount {
		inv.Status = "PAID"
	} else {
		inv.Status = "PARTIALLY_PAID"
	}
	inv.UpdatedBy = updatedBy
	inv.UpdatedAt = time.Now()
	cp := *inv
	return &cp, nil
}

// --- In-Memory Outbox ---

type memoryOutboxRepo struct {
	mu     sync.RWMutex
	events []*db.OutboxEvent
}

func (r *memoryOutboxRepo) Create(ctx context.Context, event *db.OutboxEvent) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	event.CreatedAt = time.Now()
	r.events = append(r.events, event)
	return nil
}

func (r *memoryOutboxRepo) ListPending(ctx context.Context, limit int32) ([]*db.OutboxEvent, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var res []*db.OutboxEvent
	for _, ev := range r.events {
		if ev.Status == "PENDING" {
			res = append(res, ev)
			if int32(len(res)) >= limit {
				break
			}
		}
	}
	return res, nil
}

func (r *memoryOutboxRepo) MarkPublished(ctx context.Context, id string, updatedBy string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, ev := range r.events {
		if ev.ID == id {
			ev.Status = "PUBLISHED"
			ev.UpdatedBy = updatedBy
			ev.UpdatedAt = time.Now()
			return nil
		}
	}
	return db.ErrNotFound
}

func (r *memoryOutboxRepo) MarkPublishedBatch(ctx context.Context, ids []string, updatedBy string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	idSet := make(map[string]bool)
	for _, id := range ids {
		idSet[id] = true
	}
	for _, ev := range r.events {
		if idSet[ev.ID] {
			ev.Status = "PUBLISHED"
			ev.UpdatedBy = updatedBy
			ev.UpdatedAt = time.Now()
		}
	}
	return nil
}

func (r *memoryOutboxRepo) IncrementRetry(ctx context.Context, id string, updatedBy string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, ev := range r.events {
		if ev.ID == id {
			ev.RetryCount++
			if ev.RetryCount >= 5 {
				ev.Status = "FAILED"
			}
			ev.UpdatedBy = updatedBy
			ev.UpdatedAt = time.Now()
			return nil
		}
	}
	return db.ErrNotFound
}

// --- In-Memory Customers ---

type memoryCustomerRepo struct {
	mu      sync.RWMutex
	data    map[string]*db.Customer
	byTaxID map[string]*db.Customer
}

func (r *memoryCustomerRepo) Get(ctx context.Context, id string) (*db.Customer, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	cust, ok := r.data[id]
	if !ok {
		return nil, db.ErrNotFound
	}
	cp := *cust
	return &cp, nil
}

func (r *memoryCustomerRepo) GetByTaxID(ctx context.Context, taxID string) (*db.Customer, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	cust, ok := r.byTaxID[taxID]
	if !ok {
		return nil, db.ErrNotFound
	}
	cp := *cust
	return &cp, nil
}

func (r *memoryCustomerRepo) List(ctx context.Context, limit, offset int32) ([]*db.Customer, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var list []*db.Customer
	for _, c := range r.data {
		cp := *c
		list = append(list, &cp)
	}
	for i := 0; i < len(list); i++ {
		for j := i + 1; j < len(list); j++ {
			if list[i].ID > list[j].ID {
				list[i], list[j] = list[j], list[i]
			}
		}
	}
	start := int(offset)
	if start > len(list) {
		return []*db.Customer{}, nil
	}
	end := start + int(limit)
	if end > len(list) {
		end = len(list)
	}
	return list[start:end], nil
}

func (r *memoryCustomerRepo) Create(ctx context.Context, customer *db.Customer) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if customer.ID == "" {
		customer.ID = id.NewWithPrefix("cust_")
	}
	if _, exists := r.data[customer.ID]; exists {
		return db.ErrDuplicateKey
	}
	if customer.TaxID != "" {
		if _, exists := r.byTaxID[customer.TaxID]; exists {
			return db.ErrDuplicateKey
		}
	}
	now := time.Now()
	customer.CreatedAt = now
	customer.UpdatedAt = now
	if customer.Status == "" {
		customer.Status = "ACTIVE"
	}
	if customer.Tier == "" {
		customer.Tier = "STANDARD"
	}
	cp := *customer
	r.data[customer.ID] = &cp
	if customer.TaxID != "" {
		r.byTaxID[customer.TaxID] = &cp
	}
	return nil
}

func (r *memoryCustomerRepo) Update(ctx context.Context, customer *db.Customer) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	existing, ok := r.data[customer.ID]
	if !ok {
		return db.ErrNotFound
	}
	if customer.TaxID != "" && customer.TaxID != existing.TaxID {
		if _, exists := r.byTaxID[customer.TaxID]; exists {
			return db.ErrDuplicateKey
		}
		delete(r.byTaxID, existing.TaxID)
		r.byTaxID[customer.TaxID] = existing
	}
	customer.UpdatedAt = time.Now()
	customer.CreatedAt = existing.CreatedAt
	cp := *customer
	r.data[customer.ID] = &cp
	if customer.TaxID != "" {
		r.byTaxID[customer.TaxID] = &cp
	}
	return nil
}

func (r *memoryCustomerRepo) AdjustBalance(ctx context.Context, id string, deltaAmount int64, updatedBy string) (*db.Customer, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	cust, ok := r.data[id]
	if !ok {
		return nil, db.ErrNotFound
	}
	cust.OutstandingBalance += deltaAmount
	cust.UpdatedAt = time.Now()
	cust.UpdatedBy = updatedBy
	cp := *cust
	return &cp, nil
}

// --- In-Memory Warehouses ---

type memoryWarehouseRepo struct {
	mu     sync.RWMutex
	data   map[string]*db.Warehouse
	byCode map[string]*db.Warehouse
}

func (r *memoryWarehouseRepo) Get(ctx context.Context, id string) (*db.Warehouse, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	w, ok := r.data[id]
	if !ok {
		return nil, db.ErrNotFound
	}
	cp := *w
	return &cp, nil
}

func (r *memoryWarehouseRepo) GetByCode(ctx context.Context, code string) (*db.Warehouse, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	w, ok := r.byCode[code]
	if !ok {
		return nil, db.ErrNotFound
	}
	cp := *w
	return &cp, nil
}

func (r *memoryWarehouseRepo) List(ctx context.Context, limit, offset int32) ([]*db.Warehouse, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	res := make([]*db.Warehouse, 0, len(r.data))
	for _, w := range r.data {
		cp := *w
		res = append(res, &cp)
	}
	return res, nil
}

func (r *memoryWarehouseRepo) Create(ctx context.Context, warehouse *db.Warehouse) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.byCode[warehouse.Code]; ok {
		return db.ErrDuplicateKey
	}
	now := time.Now()
	warehouse.CreatedAt = now
	warehouse.UpdatedAt = now
	if warehouse.Status == "" {
		warehouse.Status = "ACTIVE"
	}
	cp := *warehouse
	r.data[warehouse.ID] = &cp
	r.byCode[warehouse.Code] = &cp
	return nil
}

// --- In-Memory Finance ---

type memoryFinanceRepo struct {
	mu           sync.RWMutex
	accounts     map[string]*db.Account
	receipts     map[string]*db.PaymentReceipt
	payments     map[string]*db.VendorPayment
	claims       map[string]*db.ExpenseClaim
	periods      map[string]*db.FiscalPeriod
	assets       map[string]*db.FixedAsset
	fxRates      map[string]*db.FXRate
	fxOpenItems  map[string]*db.FXOpenItem
	intercompany []*db.IntercompanyTransaction
	budgets      map[string]*db.Budget
	approvals    map[string]*db.ApprovalRequest
	auditLogs    []db.AuditRecord
	workCenters  map[string]*db.WorkCenter
	wbsProjects  map[string]*db.WBSProject
	inspections  map[string]*db.QualityInspection
	subs         map[string]*db.SubscriptionContract
	bankLines    map[string]*db.BankStatementLine
	etaxInvoices map[string]*db.ETaxInvoice
	piiRecords   map[string]*db.PIIRecord
}

func (r *memoryFinanceRepo) GetAccount(ctx context.Context, code string) (*db.Account, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	acc, ok := r.accounts[code]
	if !ok {
		return nil, db.ErrNotFound
	}
	cp := *acc
	return &cp, nil
}

func (r *memoryFinanceRepo) ListAccounts(ctx context.Context, accountType string, limit, offset int32) ([]*db.Account, int64, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var filtered []*db.Account
	for _, acc := range r.accounts {
		if accountType == "" || acc.Type == accountType {
			cp := *acc
			filtered = append(filtered, &cp)
		}
	}
	total := int64(len(filtered))
	start := int(offset)
	if start > len(filtered) {
		start = len(filtered)
	}
	end := start + int(limit)
	if limit <= 0 || end > len(filtered) {
		end = len(filtered)
	}
	return filtered[start:end], total, nil
}

func (r *memoryFinanceRepo) CreateAccount(ctx context.Context, account *db.Account) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.accounts[account.Code]; ok {
		return db.ErrDuplicateKey
	}
	now := time.Now()
	account.CreatedAt = now
	account.UpdatedAt = now
	if account.Status == "" {
		account.Status = "ACTIVE"
	}
	cp := *account
	r.accounts[account.Code] = &cp
	return nil
}

func (r *memoryFinanceRepo) AdjustAccountBalance(ctx context.Context, code string, delta int64, updatedBy string) (*db.Account, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	acc, ok := r.accounts[code]
	if !ok {
		return nil, db.ErrNotFound
	}
	acc.Balance += delta
	acc.UpdatedAt = time.Now()
	acc.UpdatedBy = updatedBy
	cp := *acc
	return &cp, nil
}

func (r *memoryFinanceRepo) CreatePaymentReceipt(ctx context.Context, receipt *db.PaymentReceipt) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.receipts[receipt.ID]; ok {
		return db.ErrDuplicateKey
	}
	now := time.Now()
	receipt.CreatedAt = now
	receipt.UpdatedAt = now
	if receipt.Status == "" {
		receipt.Status = "POSTED"
	}
	cp := *receipt
	r.receipts[receipt.ID] = &cp
	return nil
}

func (r *memoryFinanceRepo) GetPaymentReceipt(ctx context.Context, id string) (*db.PaymentReceipt, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	rcpt, ok := r.receipts[id]
	if !ok {
		return nil, db.ErrNotFound
	}
	cp := *rcpt
	return &cp, nil
}

func (r *memoryFinanceRepo) ListPaymentReceipts(ctx context.Context, limit, offset int32) ([]*db.PaymentReceipt, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	res := make([]*db.PaymentReceipt, 0, len(r.receipts))
	for _, rcpt := range r.receipts {
		cp := *rcpt
		res = append(res, &cp)
	}
	start := int(offset)
	if start > len(res) {
		start = len(res)
	}
	end := start + int(limit)
	if limit <= 0 || end > len(res) {
		end = len(res)
	}
	return res[start:end], nil
}

func (r *memoryFinanceRepo) CreateVendorPayment(ctx context.Context, payment *db.VendorPayment) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.payments[payment.ID]; ok {
		return db.ErrDuplicateKey
	}
	now := time.Now()
	payment.CreatedAt = now
	payment.UpdatedAt = now
	if payment.Status == "" {
		payment.Status = "POSTED"
	}
	cp := *payment
	r.payments[payment.ID] = &cp
	return nil
}

func (r *memoryFinanceRepo) GetVendorPayment(ctx context.Context, id string) (*db.VendorPayment, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	pmt, ok := r.payments[id]
	if !ok {
		return nil, db.ErrNotFound
	}
	cp := *pmt
	return &cp, nil
}

func (r *memoryFinanceRepo) ListVendorPayments(ctx context.Context, limit, offset int32) ([]*db.VendorPayment, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	res := make([]*db.VendorPayment, 0, len(r.payments))
	for _, pmt := range r.payments {
		cp := *pmt
		res = append(res, &cp)
	}
	start := int(offset)
	if start > len(res) {
		start = len(res)
	}
	end := start + int(limit)
	if limit <= 0 || end > len(res) {
		end = len(res)
	}
	return res[start:end], nil
}

func (r *memoryFinanceRepo) CreateExpenseClaim(ctx context.Context, claim *db.ExpenseClaim) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.claims[claim.ID]; ok {
		return db.ErrDuplicateKey
	}
	now := time.Now()
	claim.CreatedAt = now
	claim.UpdatedAt = now
	if claim.Status == "" {
		claim.Status = "PENDING"
	}
	cp := *claim
	r.claims[claim.ID] = &cp
	return nil
}

func (r *memoryFinanceRepo) GetExpenseClaim(ctx context.Context, id string) (*db.ExpenseClaim, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	claim, ok := r.claims[id]
	if !ok {
		return nil, db.ErrNotFound
	}
	cp := *claim
	return &cp, nil
}

func (r *memoryFinanceRepo) UpdateExpenseClaimStatus(ctx context.Context, id, status, journalEntryID, updatedBy string) (*db.ExpenseClaim, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	claim, ok := r.claims[id]
	if !ok {
		return nil, db.ErrNotFound
	}
	claim.Status = status
	claim.JournalEntryID = journalEntryID
	claim.UpdatedAt = time.Now()
	claim.UpdatedBy = updatedBy
	cp := *claim
	return &cp, nil
}

func (r *memoryFinanceRepo) ListExpenseClaims(ctx context.Context, status string, limit, offset int32) ([]*db.ExpenseClaim, int64, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var filtered []*db.ExpenseClaim
	for _, claim := range r.claims {
		if status == "" || claim.Status == status {
			cp := *claim
			filtered = append(filtered, &cp)
		}
	}
	total := int64(len(filtered))
	start := int(offset)
	if start > len(filtered) {
		start = len(filtered)
	}
	end := start + int(limit)
	if limit <= 0 || end > len(filtered) {
		end = len(filtered)
	}
	return filtered[start:end], total, nil
}

// --- In-Memory HRM ---

type memoryHRMRepo struct {
	mu          sync.RWMutex
	departments map[string]*db.Department
	byDeptCode  map[string]*db.Department
	employees   map[string]*db.Employee
	byEmpNum    map[string]*db.Employee
	byUserID    map[string]*db.Employee
	attendances map[string]*db.Attendance
}

func newMemoryHRMRepo() *memoryHRMRepo {
	r := &memoryHRMRepo{
		departments: make(map[string]*db.Department),
		byDeptCode:  make(map[string]*db.Department),
		employees:   make(map[string]*db.Employee),
		byEmpNum:    make(map[string]*db.Employee),
		byUserID:    make(map[string]*db.Employee),
		attendances: make(map[string]*db.Attendance),
	}

	now := time.Now()
	// Seed standard departments
	seedDepts := []*db.Department{
		{ID: "dept_tech", Code: "TECH", Name: "기술연구소", CreatedAt: now, CreatedBy: "system", UpdatedAt: now, UpdatedBy: "system"},
		{ID: "dept_sales", Code: "SALES", Name: "영업본부", CreatedAt: now, CreatedBy: "system", UpdatedAt: now, UpdatedBy: "system"},
		{ID: "dept_fin", Code: "FIN", Name: "재무회계팀", CreatedAt: now, CreatedBy: "system", UpdatedAt: now, UpdatedBy: "system"},
		{ID: "dept_hr", Code: "HR", Name: "인사총무팀", CreatedAt: now, CreatedBy: "system", UpdatedAt: now, UpdatedBy: "system"},
	}
	for _, d := range seedDepts {
		r.departments[d.ID] = d
		r.byDeptCode[d.Code] = d
	}

	// Seed admin employee
	adminEmp := &db.Employee{
		ID:             "emp_admin",
		UserID:         "usr_admin",
		EmployeeNumber: "EMP-2026-001",
		Name:           "시스템관리자",
		Email:          "admin@grove.io",
		DepartmentID:   "dept_tech",
		Position:       "LEAD",
		Status:         "ACTIVE",
		HireDate:       now,
		CreatedAt:      now,
		CreatedBy:      "system",
		UpdatedAt:      now,
		UpdatedBy:      "system",
	}
	r.employees[adminEmp.ID] = adminEmp
	r.byEmpNum[adminEmp.EmployeeNumber] = adminEmp
	r.byUserID[adminEmp.UserID] = adminEmp

	return r
}

func (r *memoryHRMRepo) GetDepartment(ctx context.Context, id string) (*db.Department, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	d, ok := r.departments[id]
	if !ok {
		return nil, db.ErrNotFound
	}
	cp := *d
	return &cp, nil
}

func (r *memoryHRMRepo) GetDepartmentByCode(ctx context.Context, code string) (*db.Department, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	d, ok := r.byDeptCode[code]
	if !ok {
		return nil, db.ErrNotFound
	}
	cp := *d
	return &cp, nil
}

func (r *memoryHRMRepo) ListDepartments(ctx context.Context, limit, offset int32) ([]*db.Department, int64, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	total := int64(len(r.departments))
	var res []*db.Department
	for _, d := range r.departments {
		cp := *d
		res = append(res, &cp)
	}
	start := int(offset)
	if start > len(res) {
		start = len(res)
	}
	end := start + int(limit)
	if limit <= 0 || end > len(res) {
		end = len(res)
	}
	return res[start:end], total, nil
}

func (r *memoryHRMRepo) CreateDepartment(ctx context.Context, dept *db.Department) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.byDeptCode[dept.Code]; exists {
		return db.ErrDuplicateKey
	}
	if dept.ID == "" {
		dept.ID = id.NewWithPrefix("dept_")
	}
	now := time.Now()
	dept.CreatedAt = now
	dept.UpdatedAt = now
	cp := *dept
	r.departments[dept.ID] = &cp
	r.byDeptCode[dept.Code] = &cp
	return nil
}

func (r *memoryHRMRepo) GetEmployee(ctx context.Context, id string) (*db.Employee, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	e, ok := r.employees[id]
	if !ok {
		return nil, db.ErrNotFound
	}
	cp := *e
	return &cp, nil
}

func (r *memoryHRMRepo) GetEmployeeByNumber(ctx context.Context, number string) (*db.Employee, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	e, ok := r.byEmpNum[number]
	if !ok {
		return nil, db.ErrNotFound
	}
	cp := *e
	return &cp, nil
}

func (r *memoryHRMRepo) GetEmployeeByUserID(ctx context.Context, userID string) (*db.Employee, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	e, ok := r.byUserID[userID]
	if !ok {
		return nil, db.ErrNotFound
	}
	cp := *e
	return &cp, nil
}

func (r *memoryHRMRepo) ListEmployees(ctx context.Context, departmentID, status string, limit, offset int32) ([]*db.Employee, int64, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var filtered []*db.Employee
	for _, e := range r.employees {
		if (departmentID == "" || e.DepartmentID == departmentID) &&
			(status == "" || e.Status == status) {
			cp := *e
			filtered = append(filtered, &cp)
		}
	}
	total := int64(len(filtered))
	start := int(offset)
	if start > len(filtered) {
		start = len(filtered)
	}
	end := start + int(limit)
	if limit <= 0 || end > len(filtered) {
		end = len(filtered)
	}
	return filtered[start:end], total, nil
}

func (r *memoryHRMRepo) CreateEmployee(ctx context.Context, emp *db.Employee) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.byEmpNum[emp.EmployeeNumber]; exists {
		return db.ErrDuplicateKey
	}
	if emp.ID == "" {
		emp.ID = id.NewWithPrefix("emp_")
	}
	now := time.Now()
	emp.CreatedAt = now
	emp.UpdatedAt = now
	cp := *emp
	r.employees[emp.ID] = &cp
	r.byEmpNum[emp.EmployeeNumber] = &cp
	if emp.UserID != "" {
		r.byUserID[emp.UserID] = &cp
	}
	return nil
}

func (r *memoryHRMRepo) UpdateEmployeeStatus(ctx context.Context, id, status, updatedBy string) (*db.Employee, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	e, ok := r.employees[id]
	if !ok {
		return nil, db.ErrNotFound
	}
	e.Status = status
	e.UpdatedAt = time.Now()
	e.UpdatedBy = updatedBy
	cp := *e
	return &cp, nil
}

func (r *memoryHRMRepo) RecordAttendance(ctx context.Context, att *db.Attendance) (*db.Attendance, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	key := att.EmployeeID + "_" + att.WorkDate.Format("2006-01-02")
	existing, ok := r.attendances[key]
	if ok {
		if att.CheckIn != "" {
			existing.CheckIn = att.CheckIn
		}
		if att.CheckOut != "" {
			existing.CheckOut = att.CheckOut
		}
		existing.Status = att.Status
		existing.Notes = att.Notes
		cp := *existing
		return &cp, nil
	}
	if att.ID == "" {
		att.ID = id.NewWithPrefix("att_")
	}
	att.CreatedAt = time.Now()
	cp := *att
	r.attendances[key] = &cp
	return &cp, nil
}

func (r *memoryHRMRepo) ListAttendances(ctx context.Context, employeeID string, workDate *time.Time, limit, offset int32) ([]*db.Attendance, int64, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var filtered []*db.Attendance
	for _, a := range r.attendances {
		matchEmp := (employeeID == "" || a.EmployeeID == employeeID)
		matchDate := true
		if workDate != nil && !workDate.IsZero() {
			matchDate = a.WorkDate.Format("2006-01-02") == workDate.Format("2006-01-02")
		}
		if matchEmp && matchDate {
			cp := *a
			filtered = append(filtered, &cp)
		}
	}
	total := int64(len(filtered))
	start := int(offset)
	if start > len(filtered) {
		start = len(filtered)
	}
	end := start + int(limit)
	if limit <= 0 || end > len(filtered) {
		end = len(filtered)
	}
	return filtered[start:end], total, nil
}

// --- In-Memory Procurement ---

type memoryProcurementRepo struct {
	mu            sync.RWMutex
	vendors       map[string]*db.Vendor
	byCode        map[string]*db.Vendor
	orders        map[string]*db.PurchaseOrder
	byPONum       map[string]*db.PurchaseOrder
	poItems       map[string][]*db.PurchaseOrderItem
	receipts      map[string]*db.GoodsReceipt
	vendorReturns map[string][]*db.VendorReturn
	boms          map[string]*db.BOMHeader
	workOrders    map[string]*db.WorkOrder
}

func newMemoryProcurementRepo() *memoryProcurementRepo {
	r := &memoryProcurementRepo{
		vendors:  make(map[string]*db.Vendor),
		byCode:   make(map[string]*db.Vendor),
		orders:   make(map[string]*db.PurchaseOrder),
		byPONum:  make(map[string]*db.PurchaseOrder),
		poItems:  make(map[string][]*db.PurchaseOrderItem),
		receipts: make(map[string]*db.GoodsReceipt),
	}
	// Seed demo vendor
	defVendor := &db.Vendor{
		ID:           "vnd_acme_parts",
		Code:         "VND-ACME",
		Name:         "Acme Global Components",
		ContactEmail: "supply@acmeparts.com",
		ContactPhone: "+82-2-555-1234",
		PaymentTerms: "NET30",
		Status:       "ACTIVE",
		CreatedAt:    time.Now(),
		CreatedBy:    "system",
		UpdatedAt:    time.Now(),
		UpdatedBy:    "system",
	}
	r.vendors[defVendor.ID] = defVendor
	r.byCode[defVendor.Code] = defVendor
	return r
}

func (r *memoryProcurementRepo) GetVendor(ctx context.Context, id string) (*db.Vendor, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	v, ok := r.vendors[id]
	if !ok {
		return nil, db.ErrNotFound
	}
	cp := *v
	return &cp, nil
}

func (r *memoryProcurementRepo) GetVendorByCode(ctx context.Context, code string) (*db.Vendor, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	v, ok := r.byCode[code]
	if !ok {
		return nil, db.ErrNotFound
	}
	cp := *v
	return &cp, nil
}

func (r *memoryProcurementRepo) ListVendors(ctx context.Context, limit, offset int32) ([]*db.Vendor, int64, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var list []*db.Vendor
	for _, v := range r.vendors {
		cp := *v
		list = append(list, &cp)
	}
	total := int64(len(list))
	start := int(offset)
	if start > len(list) {
		start = len(list)
	}
	end := start + int(limit)
	if limit <= 0 || end > len(list) {
		end = len(list)
	}
	return list[start:end], total, nil
}

func (r *memoryProcurementRepo) CreateVendor(ctx context.Context, v *db.Vendor) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.byCode[v.Code]; exists {
		return db.ErrDuplicateKey
	}
	if v.ID == "" {
		v.ID = id.NewWithPrefix("vnd_")
	}
	now := time.Now()
	v.CreatedAt = now
	v.UpdatedAt = now
	cp := *v
	r.vendors[v.ID] = &cp
	r.byCode[v.Code] = &cp
	return nil
}

func (r *memoryProcurementRepo) GetPurchaseOrder(ctx context.Context, id string) (*db.PurchaseOrder, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	po, ok := r.orders[id]
	if !ok {
		return nil, db.ErrNotFound
	}
	cp := *po
	if items, ok := r.poItems[id]; ok {
		cp.Items = make([]*db.PurchaseOrderItem, len(items))
		for i, it := range items {
			itemCp := *it
			cp.Items[i] = &itemCp
		}
	}
	return &cp, nil
}

func (r *memoryProcurementRepo) GetPurchaseOrderByNumber(ctx context.Context, poNumber string) (*db.PurchaseOrder, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	po, ok := r.byPONum[poNumber]
	if !ok {
		return nil, db.ErrNotFound
	}
	return r.GetPurchaseOrder(ctx, po.ID)
}

func (r *memoryProcurementRepo) ListPurchaseOrders(ctx context.Context, vendorID, status string, limit, offset int32) ([]*db.PurchaseOrder, int64, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var list []*db.PurchaseOrder
	for _, po := range r.orders {
		if vendorID != "" && po.VendorID != vendorID {
			continue
		}
		if status != "" && po.Status != status {
			continue
		}
		cp := *po
		list = append(list, &cp)
	}
	total := int64(len(list))
	start := int(offset)
	if start > len(list) {
		start = len(list)
	}
	end := start + int(limit)
	if limit <= 0 || end > len(list) {
		end = len(list)
	}
	return list[start:end], total, nil
}

func (r *memoryProcurementRepo) CreatePurchaseOrder(ctx context.Context, po *db.PurchaseOrder, items []*db.PurchaseOrderItem) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if po.ID == "" {
		po.ID = id.NewWithPrefix("po_")
	}
	if po.PONumber == "" {
		po.PONumber = "PO-" + time.Now().Format("20060102") + "-" + po.ID[len(po.ID)-4:]
	}
	now := time.Now()
	po.CreatedAt = now
	po.UpdatedAt = now
	cp := *po

	var copiedItems []*db.PurchaseOrderItem
	for _, it := range items {
		if it.ID == "" {
			it.ID = id.NewWithPrefix("poi_")
		}
		it.POID = po.ID
		it.CreatedAt = now
		itCp := *it
		copiedItems = append(copiedItems, &itCp)
	}
	cp.Items = copiedItems

	r.orders[po.ID] = &cp
	r.byPONum[po.PONumber] = &cp
	r.poItems[po.ID] = copiedItems
	return nil
}

func (r *memoryProcurementRepo) UpdatePurchaseOrderStatus(ctx context.Context, id, status, updatedBy string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	po, ok := r.orders[id]
	if !ok {
		return db.ErrNotFound
	}
	po.Status = status
	po.UpdatedAt = time.Now()
	po.UpdatedBy = updatedBy
	return nil
}

func (r *memoryProcurementRepo) CreateGoodsReceipt(ctx context.Context, gr *db.GoodsReceipt) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if gr.ID == "" {
		gr.ID = id.NewWithPrefix("gr_")
	}
	gr.ReceivedAt = time.Now()
	cp := *gr
	r.receipts[gr.ID] = &cp
	return nil
}

func (r *memoryProcurementRepo) GetGoodsReceipt(ctx context.Context, id string) (*db.GoodsReceipt, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	gr, ok := r.receipts[id]
	if !ok {
		return nil, db.ErrNotFound
	}
	cp := *gr
	return &cp, nil
}

func (r *memoryProcurementRepo) ListGoodsReceipts(ctx context.Context, poID string, limit, offset int32) ([]*db.GoodsReceipt, int64, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var list []*db.GoodsReceipt
	for _, gr := range r.receipts {
		if poID != "" && gr.POID != poID {
			continue
		}
		cp := *gr
		list = append(list, &cp)
	}
	total := int64(len(list))
	start := int(offset)
	if start > len(list) {
		start = len(list)
	}
	end := start + int(limit)
	if limit <= 0 || end > len(list) {
		end = len(list)
	}
	return list[start:end], total, nil
}

func (r *memoryProcurementRepo) ReceivePOItem(ctx context.Context, poID, itemID string, qty int32, updatedBy string) (*db.PurchaseOrderItem, string, error) {
	if qty <= 0 {
		return nil, "", db.ErrInvalidFulfillmentQty
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	po, ok := r.orders[poID]
	if !ok {
		return nil, "", db.ErrNotFound
	}
	items := r.poItems[poID]
	var target *db.PurchaseOrderItem
	for _, it := range items {
		if it.ItemID == itemID {
			target = it
			break
		}
	}
	if target == nil {
		return nil, "", db.ErrNotFound
	}
	if target.ReceivedQuantity+qty > target.Quantity {
		return nil, "", db.ErrOverFulfillment
	}
	target.ReceivedQuantity += qty
	allDone := true
	for _, it := range items {
		if it.ReceivedQuantity < it.Quantity {
			allDone = false
			break
		}
	}
	newStatus := "PARTIALLY_RECEIVED"
	if allDone {
		newStatus = "RECEIVED"
	}
	po.Status = newStatus
	po.UpdatedBy = updatedBy
	po.UpdatedAt = time.Now()
	cp := *target
	return &cp, newStatus, nil
}

func (r *memoryProcurementRepo) CreateVendorReturn(ctx context.Context, vr *db.VendorReturn) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.vendorReturns == nil {
		r.vendorReturns = make(map[string][]*db.VendorReturn)
	}
	now := time.Now()
	cp := *vr
	cp.CreatedAt = now
	cp.UpdatedAt = now
	r.vendorReturns[vr.POID] = append(r.vendorReturns[vr.POID], &cp)
	vr.CreatedAt = now
	vr.UpdatedAt = now
	return nil
}

func (r *memoryProcurementRepo) ListVendorReturns(ctx context.Context, poID string) ([]*db.VendorReturn, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	list := r.vendorReturns[poID]
	res := make([]*db.VendorReturn, len(list))
	for i, item := range list {
		cp := *item
		res[i] = &cp
	}
	return res, nil
}

// --- In-Memory Payroll ---

type memoryPayrollRepo struct {
	mu         sync.RWMutex
	structures map[string]*db.SalaryStructure
	runs       map[string]*db.PayrollRun
	runsOrder  []string
	payslips   map[string][]*db.Payslip
	byEmpSlip  map[string][]*db.Payslip
}

func newMemoryPayrollRepo() *memoryPayrollRepo {
	return &memoryPayrollRepo{
		structures: make(map[string]*db.SalaryStructure),
		runs:       make(map[string]*db.PayrollRun),
		runsOrder:  make([]string, 0),
		payslips:   make(map[string][]*db.Payslip),
		byEmpSlip:  make(map[string][]*db.Payslip),
	}
}

func (r *memoryPayrollRepo) CreateSalaryStructure(ctx context.Context, s *db.SalaryStructure) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.structures[s.EmployeeID]; ok {
		return db.ErrDuplicateKey
	}
	if s.ID == "" {
		s.ID = id.NewWithPrefix("sal_")
	}
	now := time.Now()
	s.CreatedAt = now
	s.UpdatedAt = now
	cp := *s
	r.structures[s.EmployeeID] = &cp
	return nil
}

func (r *memoryPayrollRepo) GetSalaryStructureByEmployee(ctx context.Context, employeeID string) (*db.SalaryStructure, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	s, ok := r.structures[employeeID]
	if !ok {
		return nil, db.ErrNotFound
	}
	cp := *s
	return &cp, nil
}

func (r *memoryPayrollRepo) ListSalaryStructures(ctx context.Context, limit, offset int32) ([]*db.SalaryStructure, int64, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var list []*db.SalaryStructure
	for _, s := range r.structures {
		cp := *s
		list = append(list, &cp)
	}
	total := int64(len(list))
	start := int(offset)
	if start > len(list) {
		start = len(list)
	}
	end := start + int(limit)
	if limit <= 0 || end > len(list) {
		end = len(list)
	}
	return list[start:end], total, nil
}

func (r *memoryPayrollRepo) ListActiveSalaryStructures(ctx context.Context) ([]*db.SalaryStructure, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var list []*db.SalaryStructure
	for _, s := range r.structures {
		if s.Status == "ACTIVE" {
			cp := *s
			list = append(list, &cp)
		}
	}
	return list, nil
}

func (r *memoryPayrollRepo) CreatePayrollRun(ctx context.Context, run *db.PayrollRun) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.runs[run.ID]; ok {
		return db.ErrDuplicateKey
	}
	if run.ID == "" {
		run.ID = id.NewWithPrefix("prun_")
	}
	now := time.Now()
	run.CreatedAt = now
	run.UpdatedAt = now
	cp := *run
	r.runs[run.ID] = &cp
	r.runsOrder = append([]string{run.ID}, r.runsOrder...)
	return nil
}

func (r *memoryPayrollRepo) GetPayrollRun(ctx context.Context, id string) (*db.PayrollRun, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	run, ok := r.runs[id]
	if !ok {
		return nil, db.ErrNotFound
	}
	cp := *run
	return &cp, nil
}

func (r *memoryPayrollRepo) ListPayrollRuns(ctx context.Context, limit, offset int32) ([]*db.PayrollRun, int64, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var list []*db.PayrollRun
	for _, id := range r.runsOrder {
		if run, ok := r.runs[id]; ok {
			cp := *run
			list = append(list, &cp)
		}
	}
	total := int64(len(list))
	start := int(offset)
	if start > len(list) {
		start = len(list)
	}
	end := start + int(limit)
	if limit <= 0 || end > len(list) {
		end = len(list)
	}
	return list[start:end], total, nil
}

func (r *memoryPayrollRepo) UpdatePayrollRunStatus(ctx context.Context, id, status, journalEntryID, updatedBy string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	run, ok := r.runs[id]
	if !ok {
		return db.ErrNotFound
	}
	run.Status = status
	run.JournalEntryID = journalEntryID
	run.UpdatedBy = updatedBy
	run.UpdatedAt = time.Now()
	return nil
}

func (r *memoryPayrollRepo) CreatePayslip(ctx context.Context, p *db.Payslip) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if p.ID == "" {
		p.ID = id.NewWithPrefix("pslip_")
	}
	p.CreatedAt = time.Now()
	cp := *p
	r.payslips[p.PayrollRunID] = append(r.payslips[p.PayrollRunID], &cp)
	r.byEmpSlip[p.EmployeeID] = append(r.byEmpSlip[p.EmployeeID], &cp)
	return nil
}

func (r *memoryPayrollRepo) ListPayslipsByRun(ctx context.Context, runID string) ([]*db.Payslip, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	slips := r.payslips[runID]
	res := make([]*db.Payslip, len(slips))
	for i, s := range slips {
		cp := *s
		res[i] = &cp
	}
	return res, nil
}

func (r *memoryPayrollRepo) ListPayslipsByEmployee(ctx context.Context, employeeID string, limit, offset int32) ([]*db.Payslip, int64, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	slips := r.byEmpSlip[employeeID]
	total := int64(len(slips))
	start := int(offset)
	if start > len(slips) {
		start = len(slips)
	}
	end := start + int(limit)
	if limit <= 0 || end > len(slips) {
		end = len(slips)
	}
	res := make([]*db.Payslip, 0, end-start)
	for _, s := range slips[start:end] {
		cp := *s
		res = append(res, &cp)
	}
	return res, total, nil
}



// memoryTx implements db.Tx for MemoryRegistry.
type memoryTx struct {
	reg *MemoryRegistry
}

func (tx *memoryTx) Orders() db.OrderRepository {
	return tx.reg.Orders()
}

func (tx *memoryTx) Inventories() db.InventoryRepository {
	return tx.reg.Inventories()
}

func (tx *memoryTx) InventoryTransactions() db.InventoryTransactionRepository {
	return tx.reg.InventoryTransactions()
}

func (tx *memoryTx) Billing() db.BillingRepository {
	return tx.reg.Billing()
}

func (tx *memoryTx) Finance() db.FinanceRepository {
	return tx.reg.Finance()
}

func (tx *memoryTx) Procurement() db.ProcurementRepository {
	return tx.reg.Procurement()
}

func (tx *memoryTx) Payroll() db.PayrollRepository {
	return tx.reg.Payroll()
}

func (tx *memoryTx) Customers() db.CustomerRepository {
	return tx.reg.Customers()
}

// memoryUOW implements db.UnitOfWork for hermetic in-memory execution.
type memoryUOW struct {
	reg *MemoryRegistry
}

func (u *memoryUOW) Execute(ctx context.Context, fn func(tx db.Tx) error) error {
	tx := &memoryTx{reg: u.reg}
	return fn(tx)
}

// UnitOfWork returns the db.UnitOfWork implementation for MemoryRegistry.
func (r *MemoryRegistry) UnitOfWork() db.UnitOfWork {
	return &memoryUOW{reg: r}
}
