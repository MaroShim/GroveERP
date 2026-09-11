package inventory

import (
	"context"
	"errors"
	"time"

	"grove/internal/db"
	inventoryv1 "grove/kitex_gen/inventory/v1"
)

// Service implements InventoryService for Kitex and gRPC.
type Service struct {
	inventoryv1.UnimplementedInventoryServiceServer
	repo db.InventoryRepository
}

// NewService creates a new Inventory domain service instance.
func NewService(repo db.InventoryRepository) *Service {
	return &Service{repo: repo}
}

func (s *Service) GetInventory(ctx context.Context, req *inventoryv1.GetInventoryRequest) (*inventoryv1.GetInventoryResponse, error) {
	if req == nil || req.ItemId == "" {
		return nil, errors.New("item_id is required")
	}

	inv, err := s.repo.Get(ctx, req.ItemId)
	if err != nil {
		return nil, err
	}

	return &inventoryv1.GetInventoryResponse{
		Inventory: toProtoInventory(inv),
	}, nil
}

func (s *Service) ReserveStock(ctx context.Context, req *inventoryv1.ReserveStockRequest) (*inventoryv1.ReserveStockResponse, error) {
	if req == nil || req.ItemId == "" || req.Quantity <= 0 {
		return nil, errors.New("valid item_id and positive quantity are required")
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

	return &inventoryv1.ReserveStockResponse{
		Success:            true,
		RemainingAvailable: inv.AvailableQuantity,
	}, nil
}

func (s *Service) DeductStock(ctx context.Context, req *inventoryv1.DeductStockRequest) (*inventoryv1.DeductStockResponse, error) {
	if req == nil || req.ItemId == "" || req.Quantity <= 0 {
		return nil, errors.New("valid item_id and positive quantity are required")
	}

	operator := req.Operator
	if operator == "" {
		operator = "system"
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

	return &inventoryv1.ReleaseStockResponse{
		Success:            true,
		RemainingAvailable: inv.AvailableQuantity,
	}, nil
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
