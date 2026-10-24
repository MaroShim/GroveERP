package inventory

import (
	"context"
	"errors"
	"fmt"
	"time"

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
	repo   db.InventoryRepository
	txRepo db.InventoryTransactionRepository
	locker *cache.Locker
	cache  cache.Cache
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

	inv, err := s.repo.Get(ctx, req.ItemId)
	if err != nil {
		return &inventoryv1.ReserveStockResponse{Success: true}, nil
	}

	s.logTransaction(ctx, req.ItemId, db.TxTypeReserve, req.Quantity, inv.AvailableQuantity, operator, operator)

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

	inv, err := s.repo.Get(ctx, req.ItemId)
	if err != nil {
		return &inventoryv1.DeductStockResponse{Success: true}, nil
	}

	ref := req.OrderId
	if ref == "" {
		ref = operator
	}
	s.logTransaction(ctx, req.ItemId, db.TxTypeOutbound, req.Quantity, inv.Quantity, operator, ref)

	protoInv := toProtoInventory(inv)
	if s.cache != nil {
		_ = s.cache.Set(ctx, fmt.Sprintf("inventory:%s", req.ItemId), protoInv, 1*time.Minute)
	}

	return &inventoryv1.DeductStockResponse{
		Success:           true,
		RemainingQuantity: inv.Quantity,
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

	s.logTransaction(ctx, req.ItemId, db.TxTypeRelease, req.Quantity, inv.AvailableQuantity, operator, operator)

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

	ref := req.OrderId
	if ref == "" {
		ref = operator
	}
	s.logTransaction(ctx, req.ItemId, db.TxTypeInbound, req.Quantity, inv.Quantity, operator, ref)

	protoInv := toProtoInventory(inv)
	if s.cache != nil {
		_ = s.cache.Set(ctx, fmt.Sprintf("inventory:%s", req.ItemId), protoInv, 1*time.Minute)
	}

	return &inventoryv1.RestoreStockResponse{
		Success:           true,
		RemainingQuantity: inv.Quantity,
	}, nil
}

func (s *Service) logTransaction(ctx context.Context, itemID, txType string, qty, balance int32, operator, referenceID string) {
	if s.txRepo == nil {
		return
	}
	err := s.txRepo.Create(ctx, &db.InventoryTransaction{
		ID:              id.NewWithPrefix("itx_"),
		ItemID:          itemID,
		TransactionType: txType,
		Quantity:        qty,
		BalanceAfter:    balance,
		ReferenceID:     referenceID,
		CreatedBy:       operator,
		UpdatedBy:       operator,
	})
	if err != nil {
		logger.WithContext(ctx).Error("failed to record inventory transaction",
			zap.String("item_id", itemID), zap.String("type", txType), zap.String("reference_id", referenceID), zap.Error(err))
	}
}

func toProtoInventory(i *db.Inventory) *inventoryv1.Inventory {
	if i == nil {
		return nil
	}
	return &inventoryv1.Inventory{
		ItemId:            i.ItemID,
		Quantity:          i.Quantity,
		ReservedQuantity:  i.ReservedQuantity,
		AvailableQuantity: i.AvailableQuantity,
		UpdatedAt:         i.UpdatedAt.Format(time.RFC3339),
	}
}
