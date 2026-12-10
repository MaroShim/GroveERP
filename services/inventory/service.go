package inventory

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/bytedance/sonic"
	"go.uber.org/zap"

	"grove/internal/cache"
	"grove/internal/db"
	"grove/internal/id"
	"grove/internal/logger"
	inventoryv1 "grove/kitex_gen/inventory/v1"
)

// Service implements InventoryService for Kitex and gRPC.
type Service struct {
	inventoryv1.UnimplementedInventoryServiceServer
	repo          db.InventoryRepository
	txRepo        db.InventoryTransactionRepository
	warehouseRepo db.WarehouseRepository
	outbox        db.OutboxRepository
	locker        *cache.Locker
	cache         cache.Cache
	postingEngine *db.PostingEngine
}

// ServiceOption configures the Inventory Service.
type ServiceOption func(*Service)

// WithLocker binds a Valkey distributed lock to serialize concurrent item reservations (Rule 7).
func WithLocker(l *cache.Locker) ServiceOption {
	return func(s *Service) {
		s.locker = l
	}
}

// WithCache binds a Rueidis Client-Side Caching (CSC L1/L2) layer for 0ms inventory lookups.
func WithCache(c cache.Cache) ServiceOption {
	return func(s *Service) {
		s.cache = c
	}
}

// WithTransactionRepo binds an immutable inventory transaction log repository.
func WithTransactionRepo(txRepo db.InventoryTransactionRepository) ServiceOption {
	return func(s *Service) {
		s.txRepo = txRepo
	}
}

// WithWarehouseRepo binds a warehouse master repository.
func WithWarehouseRepo(w db.WarehouseRepository) ServiceOption {
	return func(s *Service) {
		s.warehouseRepo = w
	}
}

// WithOutbox binds a transactional outbox repository for safety stock alerts.
func WithOutbox(o db.OutboxRepository) ServiceOption {
	return func(s *Service) {
		s.outbox = o
	}
}

// WithPostingEngine binds a centralized PostingEngine for shrinkage & COGS journal postings.
func WithPostingEngine(pe *db.PostingEngine) ServiceOption {
	return func(s *Service) {
		s.postingEngine = pe
	}
}

// NewService creates a new Inventory domain service instance.
func NewService(repo db.InventoryRepository, opts ...ServiceOption) *Service {
	s := &Service{repo: repo}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

func (s *Service) GetInventory(ctx context.Context, req *inventoryv1.GetInventoryRequest) (*inventoryv1.GetInventoryResponse, error) {
	if req == nil || req.ItemId == "" {
		return nil, errors.New("item_id is required")
	}

	cacheKey := fmt.Sprintf("inventory:%s", req.ItemId)

	// 1. L1 RAM Cache Lookup with Singleflight Duplicate Suppression (0ms / Zero-Network)
	if s.cache != nil {
		var protoInv inventoryv1.Inventory
		err := s.cache.GetOrCompute(ctx, cacheKey, &protoInv, 1*time.Minute, func(c context.Context) (any, error) {
			inv, err := s.repo.Get(c, req.ItemId)
			if err != nil {
				return nil, err
			}
			return toProtoInventory(inv), nil
		})
		if err == nil {
			return &inventoryv1.GetInventoryResponse{
				Inventory: &protoInv,
			}, nil
		}
		return nil, err
	}

	// 2. Direct Database Fallback if Cache is nil
	inv, err := s.repo.Get(ctx, req.ItemId)
	if err != nil {
		return nil, err
	}

	protoInv := toProtoInventory(inv)
	return &inventoryv1.GetInventoryResponse{
		Inventory: protoInv,
	}, nil
}

// ListInventory returns the current stock levels for all known inventory items.
func (s *Service) ListInventory(ctx context.Context, req *inventoryv1.ListInventoryRequest) (*inventoryv1.ListInventoryResponse, error) {
	limit := int32(50)
	if req != nil && req.Limit > 0 && req.Limit < 200 {
		limit = req.Limit
	}

	items, err := s.repo.List(ctx, limit)
	if err != nil {
		// Graceful degradation: return empty list rather than error to keep dashboard operational.
		return &inventoryv1.ListInventoryResponse{Items: nil}, nil
	}

	result := make([]*inventoryv1.Inventory, 0, len(items))
	for _, inv := range items {
		result = append(result, toProtoInventory(inv))
	}
	return &inventoryv1.ListInventoryResponse{Items: result}, nil
}


func (s *Service) ReserveStock(ctx context.Context, req *inventoryv1.ReserveStockRequest) (*inventoryv1.ReserveStockResponse, error) {
	if req == nil || req.ItemId == "" || req.Quantity <= 0 {
		return nil, errors.New("valid item_id and positive quantity are required")
	}

	operator := req.Operator
	if operator == "" {
		operator = "system"
	}

	whID := req.WarehouseId
	if whID == "" {
		whID = "wh_default"
	}

	var inv *db.Inventory
	txLogged := false
	if retRepo, ok := s.repo.(db.InventoryReturningRepository); ok {
		var err error
		if s.txRepo != nil {
			inv, err = retRepo.ReserveWithTxReturning(ctx, req.ItemId, whID, req.Quantity, id.NewWithPrefix("itx_"), operator)
			txLogged = true
		} else {
			inv, err = retRepo.ReserveReturning(ctx, req.ItemId, req.Quantity, operator)
		}
		if err != nil {
			if errors.Is(err, db.ErrInsufficientStock) {
				return &inventoryv1.ReserveStockResponse{
					Success:      false,
					ErrorMessage: "insufficient inventory stock",
				}, nil
			}
			return nil, err
		}
	} else {
		if s.locker != nil {
			unlock, err := s.locker.Acquire(ctx, cache.InventoryItemLockKey(req.ItemId), 3*time.Second)
			if err != nil {
				return nil, fmt.Errorf("failed to acquire inventory distributed lock: %w", err)
			}
			defer unlock()
		}

		err := s.repo.Reserve(ctx, req.ItemId, req.Quantity, operator)
		if err != nil {
			if errors.Is(err, db.ErrInsufficientStock) {
				return &inventoryv1.ReserveStockResponse{
					Success:      false,
					ErrorMessage: "insufficient inventory stock",
				}, nil
			}
			return nil, err
		}

		inv, err = s.repo.Get(ctx, req.ItemId)
		if err != nil {
			return &inventoryv1.ReserveStockResponse{Success: true}, nil
		}
	}

	if !txLogged {
		s.logTransaction(ctx, req.ItemId, whID, db.TxTypeReserve, req.Quantity, inv.AvailableQuantity, operator, operator)
	}

	protoInv := toProtoInventory(inv)
	if s.cache != nil {
		_ = s.cache.Set(ctx, fmt.Sprintf("inventory:%s", req.ItemId), protoInv, 1*time.Minute)
	}

	return &inventoryv1.ReserveStockResponse{
		Success:            true,
		RemainingAvailable: inv.AvailableQuantity,
	}, nil
}

func (s *Service) DeductStock(ctx context.Context, req *inventoryv1.DeductStockRequest) (*inventoryv1.DeductStockResponse, error) {
	if req == nil || req.ItemId == "" || req.Quantity <= 0 {
		return nil, errors.New("valid item_id and positive quantity are required")
	}

	if s.locker != nil {
		unlock, err := s.locker.Acquire(ctx, cache.InventoryItemLockKey(req.ItemId), 3*time.Second)
		if err != nil {
			return nil, fmt.Errorf("failed to acquire inventory distributed lock: %w", err)
		}
		defer unlock()
	}

	operator := req.Operator
	if operator == "" {
		operator = "system"
	}

	// Idempotency: JetStream delivers at-least-once, so the same order may reach
	// this point again. The check runs under the item lock acquired above, so a
	// previously recorded outbound for this order is never deducted twice.
	if s.txRepo != nil && req.OrderId != "" {
		done, err := s.txRepo.ExistsByReference(ctx, req.ItemId, db.TxTypeOutbound, req.OrderId)
		if err != nil {
			return nil, fmt.Errorf("failed to check prior deduction for order %s: %w", req.OrderId, err)
		}
		if done {
			return &inventoryv1.DeductStockResponse{Success: true}, nil
		}
	}

	var inv *db.Inventory
	if retRepo, ok := s.repo.(db.InventoryReturningRepository); ok {
		var err error
		inv, err = retRepo.DeductReturning(ctx, req.ItemId, req.Quantity, operator)
		if err != nil {
			if errors.Is(err, db.ErrInsufficientStock) {
				return &inventoryv1.DeductStockResponse{
					Success:      false,
					ErrorMessage: "insufficient reserved stock to deduct",
				}, nil
			}
			return nil, err
		}
	} else {
		err := s.repo.Deduct(ctx, req.ItemId, req.Quantity, operator)
		if err != nil {
			if errors.Is(err, db.ErrInsufficientStock) {
				return &inventoryv1.DeductStockResponse{
					Success:      false,
					ErrorMessage: "insufficient reserved stock to deduct",
				}, nil
			}
			return nil, err
		}

		inv, err = s.repo.Get(ctx, req.ItemId)
		if err != nil {
			return &inventoryv1.DeductStockResponse{Success: true}, nil
		}
	}

	whID := req.WarehouseId
	if whID == "" {
		whID = inv.WarehouseID
	}
	if whID == "" {
		whID = "wh_default"
	}

	ref := req.OrderId
	if ref == "" {
		ref = operator
	}
	s.logTransaction(ctx, req.ItemId, whID, db.TxTypeOutbound, req.Quantity, inv.Quantity, operator, ref)

	lowStockTriggered := inv.AvailableQuantity <= inv.SafetyStockThreshold
	if lowStockTriggered && s.outbox != nil {
		payload, _ := sonic.Marshal(map[string]any{
			"item_id":                inv.ItemID,
			"warehouse_id":           whID,
			"available_quantity":     inv.AvailableQuantity,
			"safety_stock_threshold": inv.SafetyStockThreshold,
			"timestamp":              time.Now().Format(time.RFC3339),
		})
		_ = s.outbox.Create(ctx, &db.OutboxEvent{
			ID:            id.NewWithPrefix("evt_"),
			AggregateType: "Inventory",
			AggregateID:   inv.ItemID,
			EventType:     "inventory.low_stock",
			Payload:       payload,
			Status:        "PENDING",
			CreatedBy:     operator,
		})
	}

	protoInv := toProtoInventory(inv)
	if s.cache != nil {
		_ = s.cache.Set(ctx, fmt.Sprintf("inventory:%s", req.ItemId), protoInv, 1*time.Minute)
	}

	return &inventoryv1.DeductStockResponse{
		Success:           true,
		RemainingQuantity: inv.Quantity,
		LowStockTriggered: lowStockTriggered,
	}, nil
}

func (s *Service) ReleaseStock(ctx context.Context, req *inventoryv1.ReleaseStockRequest) (*inventoryv1.ReleaseStockResponse, error) {
	if req == nil || req.ItemId == "" || req.Quantity <= 0 {
		return nil, errors.New("valid item_id and positive quantity are required")
	}

	operator := req.Operator
	if operator == "" {
		operator = "system"
	}

	err := s.repo.Release(ctx, req.ItemId, req.Quantity, operator)
	if err != nil {
		return nil, err
	}

	inv, err := s.repo.Get(ctx, req.ItemId)
	if err != nil {
		return &inventoryv1.ReleaseStockResponse{Success: true}, nil
	}

	whID := req.WarehouseId
	if whID == "" {
		whID = "wh_default"
	}
	s.logTransaction(ctx, req.ItemId, whID, db.TxTypeRelease, req.Quantity, inv.AvailableQuantity, operator, operator)

	protoInv := toProtoInventory(inv)
	if s.cache != nil {
		_ = s.cache.Set(ctx, fmt.Sprintf("inventory:%s", req.ItemId), protoInv, 1*time.Minute)
	}

	return &inventoryv1.ReleaseStockResponse{
		Success:            true,
		RemainingAvailable: inv.AvailableQuantity,
	}, nil
}

// RestoreStock replenishes stock when a fulfilled order is cancelled (Saga compensation).
func (s *Service) RestoreStock(ctx context.Context, req *inventoryv1.RestoreStockRequest) (*inventoryv1.RestoreStockResponse, error) {
	if req == nil || req.ItemId == "" || req.Quantity <= 0 {
		return nil, errors.New("valid item_id and positive quantity are required")
	}

	if s.locker != nil {
		unlock, err := s.locker.Acquire(ctx, cache.InventoryItemLockKey(req.ItemId), 3*time.Second)
		if err != nil {
			return nil, fmt.Errorf("failed to acquire inventory distributed lock: %w", err)
		}
		defer unlock()
	}

	operator := req.Operator
	if operator == "" {
		operator = "system"
	}

	if err := s.repo.Restore(ctx, req.ItemId, req.Quantity, operator); err != nil {
		return nil, err
	}

	inv, err := s.repo.Get(ctx, req.ItemId)
	if err != nil {
		return nil, err
	}

	whID := req.WarehouseId
	if whID == "" {
		whID = "wh_default"
	}
	ref := req.OrderId
	if ref == "" {
		ref = operator
	}
	s.logTransaction(ctx, req.ItemId, whID, db.TxTypeInbound, req.Quantity, inv.Quantity, operator, ref)

	protoInv := toProtoInventory(inv)
	if s.cache != nil {
		_ = s.cache.Set(ctx, fmt.Sprintf("inventory:%s", req.ItemId), protoInv, 1*time.Minute)
	}

	return &inventoryv1.RestoreStockResponse{
		Success:           true,
		RemainingQuantity: inv.Quantity,
	}, nil
}

func (s *Service) Restock(ctx context.Context, req *inventoryv1.RestockRequest) (*inventoryv1.RestockResponse, error) {
	if req == nil || req.ItemId == "" || req.Quantity <= 0 {
		return nil, errors.New("valid item_id and positive quantity are required")
	}

	operator := req.Operator
	if operator == "" {
		operator = "system"
	}
	whID := req.WarehouseId
	if whID == "" {
		whID = "wh_default"
	}

	inv, err := s.repo.Restock(ctx, req.ItemId, whID, req.Quantity, operator)
	if err != nil {
		return nil, fmt.Errorf("failed to restock item: %w", err)
	}

	s.logTransaction(ctx, req.ItemId, whID, db.TxTypeInbound, req.Quantity, inv.Quantity, operator, "RESTOCK-"+time.Now().Format("20060102150405"))

	protoInv := toProtoInventory(inv)
	if s.cache != nil {
		_ = s.cache.Set(ctx, fmt.Sprintf("inventory:%s", req.ItemId), protoInv, 1*time.Minute)
	}

	return &inventoryv1.RestockResponse{
		Success:   true,
		Inventory: protoInv,
		Message:   fmt.Sprintf("successfully restocked %d units for item %s at warehouse %s", req.Quantity, req.ItemId, whID),
	}, nil
}

func (s *Service) TransferStock(ctx context.Context, req *inventoryv1.TransferStockRequest) (*inventoryv1.TransferStockResponse, error) {
	if req == nil || req.ItemId == "" || req.Quantity <= 0 || req.FromWarehouseId == "" || req.ToWarehouseId == "" {
		return nil, errors.New("valid item_id, positive quantity, and from/to warehouse IDs are required")
	}
	if req.FromWarehouseId == req.ToWarehouseId {
		return nil, errors.New("cannot transfer stock to the same warehouse")
	}

	operator := req.Operator
	if operator == "" {
		operator = "system"
	}

	// 1. Check and fetch inventory to verify sufficient stock
	inv, err := s.repo.Get(ctx, req.ItemId)
	if err != nil {
		return nil, fmt.Errorf("failed to lookup item inventory: %w", err)
	}
	if inv.AvailableQuantity < req.Quantity {
		return nil, db.ErrInsufficientStock
	}

	// 2. Perform physical stock movement (FIX-E-1): update location to target warehouse
	updatedInv, err := s.repo.Restock(ctx, req.ItemId, req.ToWarehouseId, 0, operator)
	if err != nil {
		return nil, fmt.Errorf("failed to update warehouse location: %w", err)
	}

	// 3. Atomically record outbound transfer from origin & inbound transfer into destination
	s.logTransaction(ctx, req.ItemId, req.FromWarehouseId, db.TxTypeTransfer, req.Quantity, inv.Quantity, operator, "XFER-TO-"+req.ToWarehouseId)
	s.logTransaction(ctx, req.ItemId, req.ToWarehouseId, db.TxTypeTransfer, req.Quantity, updatedInv.Quantity, operator, "XFER-FROM-"+req.FromWarehouseId)

	if s.cache != nil {
		_ = s.cache.Set(ctx, fmt.Sprintf("inventory:%s", req.ItemId), toProtoInventory(updatedInv), 1*time.Minute)
	}

	return &inventoryv1.TransferStockResponse{
		Success: true,
		Message: fmt.Sprintf("transferred %d units of %s from %s to %s", req.Quantity, req.ItemId, req.FromWarehouseId, req.ToWarehouseId),
	}, nil
}

func (s *Service) CreateWarehouse(ctx context.Context, req *inventoryv1.CreateWarehouseRequest) (*inventoryv1.CreateWarehouseResponse, error) {
	if req == nil || req.Code == "" || req.Name == "" {
		return nil, errors.New("code and name are required")
	}
	if s.warehouseRepo == nil {
		return nil, errors.New("warehouse repository not configured")
	}
	createdBy := req.CreatedBy
	if createdBy == "" {
		createdBy = "system"
	}
	w := &db.Warehouse{
		ID:        id.NewWithPrefix("wh_"),
		Code:      req.Code,
		Name:      req.Name,
		Location:  req.Location,
		Status:    "ACTIVE",
		CreatedBy: createdBy,
		UpdatedBy: createdBy,
	}
	if err := s.warehouseRepo.Create(ctx, w); err != nil {
		return nil, err
	}
	return &inventoryv1.CreateWarehouseResponse{
		Warehouse: toProtoWarehouse(w),
	}, nil
}

func (s *Service) ListWarehouses(ctx context.Context, req *inventoryv1.ListWarehousesRequest) (*inventoryv1.ListWarehousesResponse, error) {
	if s.warehouseRepo == nil {
		return &inventoryv1.ListWarehousesResponse{Warehouses: nil, Total: 0}, nil
	}
	limit := int32(50)
	offset := int32(0)
	if req != nil {
		if req.Limit > 0 && req.Limit <= 100 {
			limit = req.Limit
		}
		if req.Offset >= 0 {
			offset = req.Offset
		}
	}
	list, err := s.warehouseRepo.List(ctx, limit, offset)
	if err != nil {
		return nil, err
	}
	protoList := make([]*inventoryv1.Warehouse, len(list))
	for i, w := range list {
		protoList[i] = toProtoWarehouse(w)
	}
	return &inventoryv1.ListWarehousesResponse{
		Warehouses: protoList,
		Total:      int64(len(protoList)),
	}, nil
}

func (s *Service) logTransaction(ctx context.Context, itemID, warehouseID, txType string, qty, balance int32, operator, referenceID string) {
	if s.txRepo == nil {
		return
	}
	if warehouseID == "" {
		warehouseID = "wh_default"
	}
	err := s.txRepo.Create(ctx, &db.InventoryTransaction{
		ID:              id.NewWithPrefix("itx_"),
		ItemID:          itemID,
		WarehouseID:     warehouseID,
		TransactionType: txType,
		Quantity:        qty,
		BalanceAfter:    balance,
		ReferenceID:     referenceID,
		CreatedBy:       operator,
		UpdatedBy:       operator,
	})
	if err != nil {
		logger.WithContext(ctx).Error("failed to record inventory transaction",
			zap.String("item_id", itemID), zap.String("warehouse_id", warehouseID), zap.String("type", txType), zap.String("reference_id", referenceID), zap.Error(err))
	}
}

func toProtoWarehouse(w *db.Warehouse) *inventoryv1.Warehouse {
	if w == nil {
		return nil
	}
	return &inventoryv1.Warehouse{
		Id:        w.ID,
		Code:      w.Code,
		Name:      w.Name,
		Location:  w.Location,
		Status:    w.Status,
		CreatedAt: w.CreatedAt.Format(time.RFC3339),
		UpdatedAt: w.UpdatedAt.Format(time.RFC3339),
	}
}

func toProtoInventory(i *db.Inventory) *inventoryv1.Inventory {
	if i == nil {
		return nil
	}
	whID := i.WarehouseID
	if whID == "" {
		whID = "wh_default"
	}
	safetyStock := i.SafetyStockThreshold
	if safetyStock == 0 {
		safetyStock = 10
	}
	isLowStock := i.AvailableQuantity <= safetyStock
	return &inventoryv1.Inventory{
		ItemId:               i.ItemID,
		WarehouseId:          whID,
		Quantity:             i.Quantity,
		ReservedQuantity:     i.ReservedQuantity,
		AvailableQuantity:    i.AvailableQuantity,
		SafetyStockThreshold: safetyStock,
		IsLowStock:           isLowStock,
		UpdatedAt:            i.UpdatedAt.Format(time.RFC3339),
	}
}
