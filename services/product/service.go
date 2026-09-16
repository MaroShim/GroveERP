package product

import (
	"context"
	"errors"
	"fmt"
	"time"

	"grove/internal/cache"
	"grove/internal/db"
	productv1 "grove/kitex_gen/product/v1"
)

// Service implements ProductService for both Kitex RPC and gRPC.
type Service struct {
	productv1.UnimplementedProductServiceServer
	repo  db.ItemRepository
	cache cache.Cache
}

// ServiceOption configures the Product domain service.
type ServiceOption func(*Service)

// WithCache binds a Rueidis Client-Side Caching (CSC L1/L2) layer.
func WithCache(c cache.Cache) ServiceOption {
	return func(s *Service) {
		s.cache = c
	}
}

// NewService creates a new Product domain service instance.
func NewService(repo db.ItemRepository, opts ...ServiceOption) *Service {
	s := &Service{repo: repo}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

func (s *Service) GetProduct(ctx context.Context, req *productv1.GetProductRequest) (*productv1.GetProductResponse, error) {
	if req == nil {
		return nil, errors.New("request cannot be nil")
	}

	cacheKey := ""
	if req.Id != "" {
		cacheKey = fmt.Sprintf("product:id:%s", req.Id)
	} else if req.Sku != "" {
		cacheKey = fmt.Sprintf("product:sku:%s", req.Sku)
	} else {
		return nil, errors.New("either product id or sku must be provided")
	}

	// 1. L1 RAM Cache Lookup (0ms / 1μs via Rueidis CSC)
	if s.cache != nil && cacheKey != "" {
		var cachedProduct productv1.Product
		found, err := s.cache.Get(ctx, cacheKey, &cachedProduct)
		if err == nil && found {
			return &productv1.GetProductResponse{
				Product: &cachedProduct,
			}, nil
		}
	}

	// 2. Database Fallback Lookup
	var item *db.Item
	var err error

	if req.Id != "" {
		item, err = s.repo.Get(ctx, req.Id)
	} else {
		item, err = s.repo.GetBySKU(ctx, req.Sku)
	}

	if err != nil {
		return nil, err
	}

	respProduct := toProtoProduct(item)

	// 3. Populate L1/L2 Cache with TTL
	if s.cache != nil && cacheKey != "" {
		_ = s.cache.Set(ctx, cacheKey, respProduct, 10*time.Minute)
		if req.Id != "" && item.SKU != "" {
			_ = s.cache.Set(ctx, fmt.Sprintf("product:sku:%s", item.SKU), respProduct, 10*time.Minute)
		}
	}

	return &productv1.GetProductResponse{
		Product: respProduct,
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

	respProduct := toProtoProduct(item)

	// Invalidate and pre-populate L1/L2 cache
	if s.cache != nil {
		_ = s.cache.Set(ctx, fmt.Sprintf("product:id:%s", item.ID), respProduct, 10*time.Minute)
		_ = s.cache.Set(ctx, fmt.Sprintf("product:sku:%s", item.SKU), respProduct, 10*time.Minute)
	}

	return &productv1.CreateProductResponse{
		Product: respProduct,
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
