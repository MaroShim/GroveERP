package db

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"go.uber.org/zap"
	"grove/internal/logger"
)

// ShadowMode controls how ShadowRegistry dispatches shadow queries to the secondary engine.
type ShadowMode int

const (
	// ShadowModeSync runs shadow execution immediately after primary execution (deterministic verification).
	ShadowModeSync ShadowMode = iota
	// ShadowModeAsync dispatches shadow execution to a bounded worker queue without adding latency to primary.
	ShadowModeAsync
)

const (
	defaultShadowQueueSize = 1024
	defaultShadowTimeout   = 2 * time.Second
)

// ShadowMismatch describes an execution or data discrepancy between Primary and Shadow engines.
type ShadowMismatch struct {
	Operation  string
	Key        string
	PrimaryErr error
	ShadowErr  error
	Detail     string
}

// ShadowMismatchHandler receives detected mismatches between Primary and Shadow engines.
type ShadowMismatchHandler func(ctx context.Context, m ShadowMismatch)

// ShadowOption configures ShadowRegistry behavior.
type ShadowOption func(*shadowOptions)

type shadowOptions struct {
	mode      ShadowMode
	queueSize int
	timeout   time.Duration
	onMatch   ShadowMismatchHandler
}

// WithShadowMode sets synchronous or asynchronous shadow execution mode.
func WithShadowMode(mode ShadowMode) ShadowOption {
	return func(o *shadowOptions) {
		o.mode = mode
	}
}

// WithShadowQueueSize sets the bounded queue capacity for ShadowModeAsync.
func WithShadowQueueSize(n int) ShadowOption {
	return func(o *shadowOptions) {
		if n > 0 {
			o.queueSize = n
		}
	}
}

// WithShadowTimeout sets the per-operation timeout for shadow execution.
func WithShadowTimeout(d time.Duration) ShadowOption {
	return func(o *shadowOptions) {
		if d > 0 {
			o.timeout = d
		}
	}
}

// WithShadowMismatchHandler overrides the default Zap error logger on mismatch.
func WithShadowMismatchHandler(fn ShadowMismatchHandler) ShadowOption {
	return func(o *shadowOptions) {
		if fn != nil {
			o.onMatch = fn
		}
	}
}

type registryOpener func(ctx context.Context, cfg RepositoryConfig) (RepositoryRegistry, error)

// NewRepositoryWithShadow opens the Primary RepositoryRegistry and optionally pairs it with
// a Shadow RepositoryRegistry (e.g., LionSQL). If shadowCfg is nil/empty or fails to connect,
// it logs a warning and falls back cleanly to Primary only.
func NewRepositoryWithShadow(
	ctx context.Context,
	primaryCfg RepositoryConfig,
	shadowCfg *RepositoryConfig,
	opts ...ShadowOption,
) (RepositoryRegistry, error) {
	return newRepositoryWithShadowUsing(ctx, NewRepositoryWithConfig, primaryCfg, shadowCfg, opts...)
}

func newRepositoryWithShadowUsing(
	ctx context.Context,
	opener registryOpener,
	primaryCfg RepositoryConfig,
	shadowCfg *RepositoryConfig,
	opts ...ShadowOption,
) (RepositoryRegistry, error) {
	primary, err := opener(ctx, primaryCfg)
	if err != nil {
		return nil, err
	}
	if shadowCfg == nil || strings.TrimSpace(shadowCfg.MasterDSN) == "" {
		logger.WithContext(ctx).Warn("shadow db disabled: empty configuration; running primary only",
			zap.String("primary_driver", primaryCfg.Driver),
		)
		return primary, nil
	}

	shadow, err := opener(ctx, *shadowCfg)
	if err != nil {
		logger.WithContext(ctx).Warn("shadow db unavailable; falling back to primary only",
			zap.String("primary_driver", primaryCfg.Driver),
			zap.String("shadow_driver", shadowCfg.Driver),
			zap.Error(err),
		)
		return primary, nil
	}

	logger.WithContext(ctx).Info("shadow db enabled",
		zap.String("primary_driver", primaryCfg.Driver),
		zap.String("shadow_driver", shadowCfg.Driver),
	)
	return NewShadowRegistry(primary, shadow, opts...), nil
}

// ShadowRegistry wraps a Primary RepositoryRegistry and mirrors core operations to a Shadow
// RepositoryRegistry (e.g., LionSQL), logging mismatches without altering Primary results.
type ShadowRegistry struct {
	primary RepositoryRegistry
	shadow  RepositoryRegistry
	opts    shadowOptions

	taskCh    chan func()
	stopOnce  sync.Once
	closeOnce sync.Once
	wg        sync.WaitGroup
	dropped   atomic.Int64
}

// NewShadowRegistry constructs a ShadowRegistry over primary and shadow.
// If shadow is nil, primary is returned directly.
func NewShadowRegistry(primary, shadow RepositoryRegistry, opts ...ShadowOption) RepositoryRegistry {
	if shadow == nil {
		return primary
	}
	cfg := shadowOptions{
		mode:      ShadowModeSync,
		queueSize: defaultShadowQueueSize,
		timeout:   defaultShadowTimeout,
		onMatch:   defaultShadowMismatchLogger,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	s := &ShadowRegistry{
		primary: primary,
		shadow:  shadow,
		opts:    cfg,
	}
	if cfg.mode == ShadowModeAsync {
		s.taskCh = make(chan func(), cfg.queueSize)
		s.wg.Add(1)
		go s.runAsyncWorker()
	}
	return s
}

func defaultShadowMismatchLogger(ctx context.Context, m ShadowMismatch) {
	logger.WithContext(ctx).Error("shadow db mismatch detected",
		zap.String("operation", m.Operation),
		zap.String("key", m.Key),
		zap.NamedError("primary_err", m.PrimaryErr),
		zap.NamedError("shadow_err", m.ShadowErr),
		zap.String("detail", m.Detail),
	)
}

func (s *ShadowRegistry) runAsyncWorker() {
	defer s.wg.Done()
	for fn := range s.taskCh {
		fn()
	}
}

// DroppedAsyncCount returns the number of async shadow tasks dropped due to queue backpressure.
func (s *ShadowRegistry) DroppedAsyncCount() int64 {
	return s.dropped.Load()
}

func (s *ShadowRegistry) dispatch(ctx context.Context, fn func(sCtx context.Context)) {
	if s.opts.mode == ShadowModeSync {
		sCtx, cancel := context.WithTimeout(ctx, s.opts.timeout)
		defer cancel()
		fn(sCtx)
		return
	}

	// Non-blocking enqueue to protect Primary hot-path latency ([RULE:NonBlockingSink]).
	baseCtx := context.WithoutCancel(ctx)
	select {
	case s.taskCh <- func() {
		sCtx, cancel := context.WithTimeout(baseCtx, s.opts.timeout)
		defer cancel()
		fn(sCtx)
	}:
	default:
		s.dropped.Add(1)
	}
}

func (s *ShadowRegistry) report(ctx context.Context, m ShadowMismatch) {
	s.opts.onMatch(ctx, m)
}

func (s *ShadowRegistry) reportIfErrMismatch(ctx context.Context, op, key string, pErr, sErr error) bool {
	if errorsMatch(pErr, sErr) {
		return false
	}
	s.report(ctx, ShadowMismatch{
		Operation:  op,
		Key:        key,
		PrimaryErr: pErr,
		ShadowErr:  sErr,
		Detail:     "error mismatch",
	})
	return true
}

func errorsMatch(a, b error) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	for _, sentinel := range []error{
		ErrNotFound,
		ErrDuplicateKey,
		ErrInsufficientStock,
		ErrUnbalancedJournal,
		ErrInvalidJournal,
		ErrCreditLimitExceeded,
		ErrCustomerNotFound,
		ErrCustomerAlreadyExists,
	} {
		if errors.Is(a, sentinel) || errors.Is(b, sentinel) {
			return errors.Is(a, sentinel) && errors.Is(b, sentinel)
		}
	}
	return a.Error() == b.Error()
}

func (s *ShadowRegistry) Items() ItemRepository {
	return &shadowItemRepo{s: s, p: s.primary.Items(), sh: s.shadow.Items()}
}

func (s *ShadowRegistry) Inventories() InventoryRepository {
	return &shadowInventoryRepo{s: s, p: s.primary.Inventories(), sh: s.shadow.Inventories()}
}

func (s *ShadowRegistry) InventoryTransactions() InventoryTransactionRepository {
	return s.primary.InventoryTransactions()
}

func (s *ShadowRegistry) Warehouses() WarehouseRepository {
	return s.primary.Warehouses()
}

func (s *ShadowRegistry) Orders() OrderRepository {
	return &shadowOrderRepo{s: s, p: s.primary.Orders(), sh: s.shadow.Orders()}
}

func (s *ShadowRegistry) Billing() BillingRepository {
	return &shadowBillingRepo{s: s, p: s.primary.Billing(), sh: s.shadow.Billing()}
}

func (s *ShadowRegistry) Finance() FinanceRepository         { return s.primary.Finance() }
func (s *ShadowRegistry) Customers() CustomerRepository      { return s.primary.Customers() }
func (s *ShadowRegistry) HRM() HRMRepository                 { return s.primary.HRM() }
func (s *ShadowRegistry) Procurement() ProcurementRepository { return s.primary.Procurement() }
func (s *ShadowRegistry) Payroll() PayrollRepository         { return s.primary.Payroll() }
func (s *ShadowRegistry) Outbox() OutboxRepository           { return s.primary.Outbox() }

// UnitOfWork exposes Primary's UnitOfWork when supported.
func (s *ShadowRegistry) UnitOfWork() UnitOfWork {
	if p, ok := s.primary.(UnitOfWorkProvider); ok {
		return p.UnitOfWork()
	}
	return nil
}

// CreateOrderAtomic executes Primary's AtomicOrderExecutor and mirrors to Shadow if supported.
func (s *ShadowRegistry) CreateOrderAtomic(ctx context.Context, req AtomicOrderRequest) (*Inventory, error) {
	pExec, ok := s.primary.(AtomicOrderExecutor)
	if !ok {
		return nil, errors.New("primary registry does not implement AtomicOrderExecutor")
	}
	pInv, pErr := pExec.CreateOrderAtomic(ctx, req)

	if sExec, ok := s.shadow.(AtomicOrderExecutor); ok {
		s.dispatch(ctx, func(sCtx context.Context) {
			sInv, sErr := sExec.CreateOrderAtomic(sCtx, req)
			if s.reportIfErrMismatch(sCtx, "CreateOrderAtomic", req.OrderID, pErr, sErr) || pErr != nil {
				return
			}
			compareInventoryFields(sCtx, s, "CreateOrderAtomic", req.ItemID, pInv, sInv)
		})
	}
	return pInv, pErr
}

// Close shuts down async workers and closes both Primary and Shadow registries idempotently.
func (s *ShadowRegistry) Close() error {
	var pErr, sErr error
	s.closeOnce.Do(func() {
		if s.taskCh != nil {
			s.stopOnce.Do(func() { close(s.taskCh) })
			s.wg.Wait()
		}
		if s.primary != nil {
			pErr = s.primary.Close()
		}
		if s.shadow != nil {
			sErr = s.shadow.Close()
		}
	})
	return errors.Join(pErr, sErr)
}

// --- Core Shadow Repositories ---

type shadowItemRepo struct {
	s  *ShadowRegistry
	p  ItemRepository
	sh ItemRepository
}

func (r *shadowItemRepo) Get(ctx context.Context, id string) (*Item, error) {
	pItem, pErr := r.p.Get(ctx, id)
	r.s.dispatch(ctx, func(sCtx context.Context) {
		sItem, sErr := r.sh.Get(sCtx, id)
		if r.s.reportIfErrMismatch(sCtx, "Items.Get", id, pErr, sErr) || pErr != nil {
			return
		}
		if pItem != nil && sItem != nil {
			if pItem.ID != sItem.ID || pItem.SKU != sItem.SKU || pItem.Name != sItem.Name || pItem.Price != sItem.Price {
				r.s.report(sCtx, ShadowMismatch{
					Operation: "Items.Get",
					Key:       id,
					Detail:    fmt.Sprintf("item mismatch: primary=(%s,%d) shadow=(%s,%d)", pItem.SKU, pItem.Price, sItem.SKU, sItem.Price),
				})
			}
		}
	})
	return pItem, pErr
}

func (r *shadowItemRepo) GetBySKU(ctx context.Context, sku string) (*Item, error) {
	pItem, pErr := r.p.GetBySKU(ctx, sku)
	r.s.dispatch(ctx, func(sCtx context.Context) {
		sItem, sErr := r.sh.GetBySKU(sCtx, sku)
		if r.s.reportIfErrMismatch(sCtx, "Items.GetBySKU", sku, pErr, sErr) || pErr != nil {
			return
		}
		if pItem != nil && sItem != nil && (pItem.ID != sItem.ID || pItem.Price != sItem.Price) {
			r.s.report(sCtx, ShadowMismatch{
				Operation: "Items.GetBySKU",
				Key:       sku,
				Detail:    fmt.Sprintf("item mismatch: primary=%s shadow=%s", pItem.ID, sItem.ID),
			})
		}
	})
	return pItem, pErr
}

func (r *shadowItemRepo) List(ctx context.Context, limit, offset int32) ([]*Item, error) {
	return r.p.List(ctx, limit, offset)
}

func (r *shadowItemRepo) Create(ctx context.Context, item *Item) error {
	clone := *item
	pErr := r.p.Create(ctx, item)
	r.s.dispatch(ctx, func(sCtx context.Context) {
		sErr := r.sh.Create(sCtx, &clone)
		r.s.reportIfErrMismatch(sCtx, "Items.Create", clone.ID, pErr, sErr)
	})
	return pErr
}

func (r *shadowItemRepo) Update(ctx context.Context, id string, name string, price int64, updatedBy string) (*Item, error) {
	pItem, pErr := r.p.Update(ctx, id, name, price, updatedBy)
	r.s.dispatch(ctx, func(sCtx context.Context) {
		sItem, sErr := r.sh.Update(sCtx, id, name, price, updatedBy)
		if r.s.reportIfErrMismatch(sCtx, "Items.Update", id, pErr, sErr) || pErr != nil {
			return
		}
		if pItem != nil && sItem != nil && (pItem.Name != sItem.Name || pItem.Price != sItem.Price) {
			r.s.report(sCtx, ShadowMismatch{
				Operation: "Items.Update",
				Key:       id,
				Detail:    fmt.Sprintf("item update mismatch: primary=(%s,%d) shadow=(%s,%d)", pItem.Name, pItem.Price, sItem.Name, sItem.Price),
			})
		}
	})
	return pItem, pErr
}

type shadowInventoryRepo struct {
	s  *ShadowRegistry
	p  InventoryRepository
	sh InventoryRepository
}

func (r *shadowInventoryRepo) Get(ctx context.Context, itemID string) (*Inventory, error) {
	pInv, pErr := r.p.Get(ctx, itemID)
	r.s.dispatch(ctx, func(sCtx context.Context) {
		sInv, sErr := r.sh.Get(sCtx, itemID)
		if r.s.reportIfErrMismatch(sCtx, "Inventories.Get", itemID, pErr, sErr) || pErr != nil {
			return
		}
		compareInventoryFields(sCtx, r.s, "Inventories.Get", itemID, pInv, sInv)
	})
	return pInv, pErr
}

func (r *shadowInventoryRepo) List(ctx context.Context, limit int32) ([]*Inventory, error) {
	return r.p.List(ctx, limit)
}

func (r *shadowInventoryRepo) Create(ctx context.Context, inv *Inventory) error {
	clone := *inv
	pErr := r.p.Create(ctx, inv)
	r.s.dispatch(ctx, func(sCtx context.Context) {
		sErr := r.sh.Create(sCtx, &clone)
		r.s.reportIfErrMismatch(sCtx, "Inventories.Create", clone.ItemID, pErr, sErr)
	})
	return pErr
}

func (r *shadowInventoryRepo) Reserve(ctx context.Context, itemID string, qty int32, updatedBy string) error {
	pErr := r.p.Reserve(ctx, itemID, qty, updatedBy)
	r.s.dispatch(ctx, func(sCtx context.Context) {
		sErr := r.sh.Reserve(sCtx, itemID, qty, updatedBy)
		r.s.reportIfErrMismatch(sCtx, "Inventories.Reserve", itemID, pErr, sErr)
	})
	return pErr
}

func (r *shadowInventoryRepo) ReserveWithTxReturning(ctx context.Context, itemID, warehouseID string, qty int32, txID, updatedBy string) (*Inventory, error) {
	pRet, ok := r.p.(InventoryReturningRepository)
	if !ok {
		return nil, errors.New("primary inventory repo does not implement InventoryReturningRepository")
	}
	pInv, pErr := pRet.ReserveWithTxReturning(ctx, itemID, warehouseID, qty, txID, updatedBy)
	if sRet, ok := r.sh.(InventoryReturningRepository); ok {
		r.s.dispatch(ctx, func(sCtx context.Context) {
			sInv, sErr := sRet.ReserveWithTxReturning(sCtx, itemID, warehouseID, qty, txID, updatedBy)
			if r.s.reportIfErrMismatch(sCtx, "Inventories.ReserveWithTxReturning", itemID, pErr, sErr) || pErr != nil {
				return
			}
			compareInventoryFields(sCtx, r.s, "Inventories.ReserveWithTxReturning", itemID, pInv, sInv)
		})
	}
	return pInv, pErr
}

func (r *shadowInventoryRepo) ReserveReturning(ctx context.Context, itemID string, qty int32, updatedBy string) (*Inventory, error) {
	pRet, ok := r.p.(InventoryReturningRepository)
	if !ok {
		return nil, errors.New("primary inventory repo does not implement InventoryReturningRepository")
	}
	pInv, pErr := pRet.ReserveReturning(ctx, itemID, qty, updatedBy)
	if sRet, ok := r.sh.(InventoryReturningRepository); ok {
		r.s.dispatch(ctx, func(sCtx context.Context) {
			sInv, sErr := sRet.ReserveReturning(sCtx, itemID, qty, updatedBy)
			if r.s.reportIfErrMismatch(sCtx, "Inventories.ReserveReturning", itemID, pErr, sErr) || pErr != nil {
				return
			}
			compareInventoryFields(sCtx, r.s, "Inventories.ReserveReturning", itemID, pInv, sInv)
		})
	}
	return pInv, pErr
}

func (r *shadowInventoryRepo) DeductReturning(ctx context.Context, itemID string, qty int32, updatedBy string) (*Inventory, error) {
	pRet, ok := r.p.(InventoryReturningRepository)
	if !ok {
		return nil, errors.New("primary inventory repo does not implement InventoryReturningRepository")
	}
	pInv, pErr := pRet.DeductReturning(ctx, itemID, qty, updatedBy)
	if sRet, ok := r.sh.(InventoryReturningRepository); ok {
		r.s.dispatch(ctx, func(sCtx context.Context) {
			sInv, sErr := sRet.DeductReturning(sCtx, itemID, qty, updatedBy)
			if r.s.reportIfErrMismatch(sCtx, "Inventories.DeductReturning", itemID, pErr, sErr) || pErr != nil {
				return
			}
			compareInventoryFields(sCtx, r.s, "Inventories.DeductReturning", itemID, pInv, sInv)
		})
	}
	return pInv, pErr
}

func (r *shadowInventoryRepo) Deduct(ctx context.Context, itemID string, qty int32, updatedBy string) error {
	pErr := r.p.Deduct(ctx, itemID, qty, updatedBy)
	r.s.dispatch(ctx, func(sCtx context.Context) {
		sErr := r.sh.Deduct(sCtx, itemID, qty, updatedBy)
		r.s.reportIfErrMismatch(sCtx, "Inventories.Deduct", itemID, pErr, sErr)
	})
	return pErr
}

func (r *shadowInventoryRepo) Release(ctx context.Context, itemID string, qty int32, updatedBy string) error {
	pErr := r.p.Release(ctx, itemID, qty, updatedBy)
	r.s.dispatch(ctx, func(sCtx context.Context) {
		sErr := r.sh.Release(sCtx, itemID, qty, updatedBy)
		r.s.reportIfErrMismatch(sCtx, "Inventories.Release", itemID, pErr, sErr)
	})
	return pErr
}

func (r *shadowInventoryRepo) Restore(ctx context.Context, itemID string, qty int32, updatedBy string) error {
	pErr := r.p.Restore(ctx, itemID, qty, updatedBy)
	r.s.dispatch(ctx, func(sCtx context.Context) {
		sErr := r.sh.Restore(sCtx, itemID, qty, updatedBy)
		r.s.reportIfErrMismatch(sCtx, "Inventories.Restore", itemID, pErr, sErr)
	})
	return pErr
}

func (r *shadowInventoryRepo) Restock(ctx context.Context, itemID, warehouseID string, qty int32, updatedBy string) (*Inventory, error) {
	pInv, pErr := r.p.Restock(ctx, itemID, warehouseID, qty, updatedBy)
	r.s.dispatch(ctx, func(sCtx context.Context) {
		sInv, sErr := r.sh.Restock(sCtx, itemID, warehouseID, qty, updatedBy)
		if r.s.reportIfErrMismatch(sCtx, "Inventories.Restock", itemID, pErr, sErr) || pErr != nil {
			return
		}
		compareInventoryFields(sCtx, r.s, "Inventories.Restock", itemID, pInv, sInv)
	})
	return pInv, pErr
}

func compareInventoryFields(ctx context.Context, s *ShadowRegistry, op, key string, p, sh *Inventory) {
	if p == nil || sh == nil {
		if p != sh {
			s.report(ctx, ShadowMismatch{Operation: op, Key: key, Detail: "nil inventory mismatch"})
		}
		return
	}
	if p.Quantity != sh.Quantity || p.ReservedQuantity != sh.ReservedQuantity || p.WarehouseID != sh.WarehouseID {
		s.report(ctx, ShadowMismatch{
			Operation: op,
			Key:       key,
			Detail: fmt.Sprintf("inventory mismatch: primary=(qty=%d,res=%d,wh=%s) shadow=(qty=%d,res=%d,wh=%s)",
				p.Quantity, p.ReservedQuantity, p.WarehouseID,
				sh.Quantity, sh.ReservedQuantity, sh.WarehouseID),
		})
	}
}

type shadowOrderRepo struct {
	s  *ShadowRegistry
	p  OrderRepository
	sh OrderRepository
}

func (r *shadowOrderRepo) Create(ctx context.Context, order *Order, items []*OrderItem) error {
	return r.CreateWithOutbox(ctx, order, items, nil)
}

func (r *shadowOrderRepo) CreateWithOutbox(ctx context.Context, order *Order, items []*OrderItem, outbox *OutboxEvent) error {
	oClone := *order
	iClones := make([]*OrderItem, len(items))
	for i, it := range items {
		cp := *it
		iClones[i] = &cp
	}
	var eClone *OutboxEvent
	if outbox != nil {
		cp := *outbox
		eClone = &cp
	}

	pErr := r.p.CreateWithOutbox(ctx, order, items, outbox)
	r.s.dispatch(ctx, func(sCtx context.Context) {
		sErr := r.sh.CreateWithOutbox(sCtx, &oClone, iClones, eClone)
		r.s.reportIfErrMismatch(sCtx, "Orders.CreateWithOutbox", oClone.ID, pErr, sErr)
	})
	return pErr
}

func (r *shadowOrderRepo) Get(ctx context.Context, id string) (*Order, error) {
	pOrd, pErr := r.p.Get(ctx, id)
	r.s.dispatch(ctx, func(sCtx context.Context) {
		sOrd, sErr := r.sh.Get(sCtx, id)
		if r.s.reportIfErrMismatch(sCtx, "Orders.Get", id, pErr, sErr) || pErr != nil {
			return
		}
		if pOrd != nil && sOrd != nil {
			if pOrd.TotalAmount != sOrd.TotalAmount || pOrd.Status != sOrd.Status || pOrd.CustomerID != sOrd.CustomerID {
				r.s.report(sCtx, ShadowMismatch{
					Operation: "Orders.Get",
					Key:       id,
					Detail: fmt.Sprintf("order mismatch: primary=(amt=%d,st=%s) shadow=(amt=%d,st=%s)",
						pOrd.TotalAmount, pOrd.Status, sOrd.TotalAmount, sOrd.Status),
				})
			}
		}
	})
	return pOrd, pErr
}

func (r *shadowOrderRepo) GetByIdempotencyKey(ctx context.Context, key string) (*Order, error) {
	return r.p.GetByIdempotencyKey(ctx, key)
}

func (r *shadowOrderRepo) ListRecent(ctx context.Context, limit, offset int32) ([]*Order, error) {
	return r.p.ListRecent(ctx, limit, offset)
}

func (r *shadowOrderRepo) ListByCustomer(ctx context.Context, customerID string, limit, offset int32) ([]*Order, error) {
	return r.p.ListByCustomer(ctx, customerID, limit, offset)
}

func (r *shadowOrderRepo) ListItems(ctx context.Context, orderID string) ([]*OrderItem, error) {
	return r.p.ListItems(ctx, orderID)
}

func (r *shadowOrderRepo) UpdateStatus(ctx context.Context, id string, status string, updatedBy string) error {
	pErr := r.p.UpdateStatus(ctx, id, status, updatedBy)
	r.s.dispatch(ctx, func(sCtx context.Context) {
		sErr := r.sh.UpdateStatus(sCtx, id, status, updatedBy)
		r.s.reportIfErrMismatch(sCtx, "Orders.UpdateStatus", id, pErr, sErr)
	})
	return pErr
}

type shadowBillingRepo struct {
	s  *ShadowRegistry
	p  BillingRepository
	sh BillingRepository
}

func (r *shadowBillingRepo) CreateInvoice(ctx context.Context, invoice *Invoice) error {
	clone := *invoice
	pErr := r.p.CreateInvoice(ctx, invoice)
	r.s.dispatch(ctx, func(sCtx context.Context) {
		sErr := r.sh.CreateInvoice(sCtx, &clone)
		r.s.reportIfErrMismatch(sCtx, "Billing.CreateInvoice", clone.ID, pErr, sErr)
	})
	return pErr
}

func (r *shadowBillingRepo) GetInvoice(ctx context.Context, id string) (*Invoice, error) {
	pInv, pErr := r.p.GetInvoice(ctx, id)
	r.s.dispatch(ctx, func(sCtx context.Context) {
		sInv, sErr := r.sh.GetInvoice(sCtx, id)
		if r.s.reportIfErrMismatch(sCtx, "Billing.GetInvoice", id, pErr, sErr) || pErr != nil {
			return
		}
		if pInv != nil && sInv != nil && (pInv.Amount != sInv.Amount || pInv.Status != sInv.Status) {
			r.s.report(sCtx, ShadowMismatch{
				Operation: "Billing.GetInvoice",
				Key:       id,
				Detail:    fmt.Sprintf("invoice mismatch: primary=(%d,%s) shadow=(%d,%s)", pInv.Amount, pInv.Status, sInv.Amount, sInv.Status),
			})
		}
	})
	return pInv, pErr
}

func (r *shadowBillingRepo) GetInvoiceByOrderID(ctx context.Context, orderID string) (*Invoice, error) {
	return r.p.GetInvoiceByOrderID(ctx, orderID)
}

func (r *shadowBillingRepo) GetInvoiceByIdempotencyKey(ctx context.Context, key string) (*Invoice, error) {
	return r.p.GetInvoiceByIdempotencyKey(ctx, key)
}

func (r *shadowBillingRepo) ListInvoices(ctx context.Context, limit int32) ([]*Invoice, error) {
	return r.p.ListInvoices(ctx, limit)
}

func (r *shadowBillingRepo) CreateJournal(ctx context.Context, entry *JournalEntry, lines []*JournalLine) error {
	eClone := *entry
	lClones := make([]*JournalLine, len(lines))
	for i, l := range lines {
		cp := *l
		lClones[i] = &cp
	}
	pErr := r.p.CreateJournal(ctx, entry, lines)
	r.s.dispatch(ctx, func(sCtx context.Context) {
		sErr := r.sh.CreateJournal(sCtx, &eClone, lClones)
		r.s.reportIfErrMismatch(sCtx, "Billing.CreateJournal", eClone.ID, pErr, sErr)
	})
	return pErr
}

func (r *shadowBillingRepo) GetJournal(ctx context.Context, id string) (*JournalEntry, error) {
	pJE, pErr := r.p.GetJournal(ctx, id)
	r.s.dispatch(ctx, func(sCtx context.Context) {
		sJE, sErr := r.sh.GetJournal(sCtx, id)
		if r.s.reportIfErrMismatch(sCtx, "Billing.GetJournal", id, pErr, sErr) || pErr != nil {
			return
		}
		if pJE != nil && sJE != nil && pJE.TotalAmount != sJE.TotalAmount {
			r.s.report(sCtx, ShadowMismatch{
				Operation: "Billing.GetJournal",
				Key:       id,
				Detail:    fmt.Sprintf("journal mismatch: primary=%d shadow=%d", pJE.TotalAmount, sJE.TotalAmount),
			})
		}
	})
	return pJE, pErr
}
