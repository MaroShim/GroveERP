package product

import (
	"context"
	"errors"
	"fmt"
	"time"

	"grove/internal/db"
	productv1 "grove/kitex_gen/product/v1"
)

// Service implements ProductService for both Kitex RPC and gRPC.
type Service struct {
	productv1.UnimplementedProductServiceServer
	repo db.ItemRepository
}

// NewService creates a new Product domain service instance.
func NewService(repo db.ItemRepository) *Service {
	return &Service{repo: repo}
}

func (s *Service) GetProduct(ctx context.Context, req *productv1.GetProductRequest) (*productv1.GetProductResponse, error) {
	if req == nil {
		return nil, errors.New("request cannot be nil")
	}

	var item *db.Item
	var err error

	if req.Id != "" {
		item, err = s.repo.Get(ctx, req.Id)
	} else if req.Sku != "" {
		item, err = s.repo.GetBySKU(ctx, req.Sku)
	} else {
		return nil, errors.New("either product id or sku must be provided")
	}

	if err != nil {
		return nil, err
	}

	return &productv1.GetProductResponse{
		Product: toProtoProduct(item),
	}, nil
}

func (s *Service) ListProducts(ctx context.Context, req *productv1.ListProductsRequest) (*productv1.ListProductsResponse, error) {
	limit := int32(20)
	offset := int32(0)
	if req != nil {
		if req.Limit > 0 {
			limit = req.Limit
		}
		if req.Offset >= 0 {
			offset = req.Offset
		}
	}

	items, err := s.repo.List(ctx, limit, offset)
	if err != nil {
		return nil, err
	}

	prods := make([]*productv1.Product, len(items))
	for i, it := range items {
		prods[i] = toProtoProduct(it)
	}

	return &productv1.ListProductsResponse{
		Products: prods,
		Total:    int64(len(prods)),
	}, nil
}

func (s *Service) CreateProduct(ctx context.Context, req *productv1.CreateProductRequest) (*productv1.CreateProductResponse, error) {
	if req == nil {
		return nil, errors.New("request cannot be nil")
	}
	if req.Sku == "" || req.Name == "" {
		return nil, errors.New("sku and name are required")
	}

	creator := req.CreatedBy
	if creator == "" {
		creator = "system"
	}

	id := fmt.Sprintf("prod_%d", time.Now().UnixNano())
	item := &db.Item{
		ID:        id,
		SKU:       req.Sku,
		Name:      req.Name,
		Price:     req.Price,
		CreatedBy: creator,
		UpdatedBy: creator,
	}

	if err := s.repo.Create(ctx, item); err != nil {
		return nil, err
	}

	return &productv1.CreateProductResponse{
		Product: toProtoProduct(item),
	}, nil
}

func toProtoProduct(i *db.Item) *productv1.Product {
	if i == nil {
		return nil
	}
	return &productv1.Product{
		Id:        i.ID,
		Sku:       i.SKU,
		Name:      i.Name,
		Price:     i.Price,
		CreatedAt: i.CreatedAt.Format(time.RFC3339),
		UpdatedAt: i.UpdatedAt.Format(time.RFC3339),
	}
}
