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

	// 1. L1 RAM Cache Lookup with Singleflight Duplicate Suppression (0ms / Zero-Network)
	if s.cache != nil && cacheKey != "" {
		var respProduct productv1.Product
		err := s.cache.GetOrCompute(ctx, cacheKey, &respProduct, 10*time.Minute, func(c context.Context) (any, error) {
			var item *db.Item
			var dbErr error
			if req.Id != "" {
				item, dbErr = s.repo.Get(c, req.Id)
			} else {
				item, dbErr = s.repo.GetBySKU(c, req.Sku)
			}
			if dbErr != nil {
				return nil, dbErr
			}
			proto := toProtoProduct(item)
			// Cross-populate alternative key
			if req.Id != "" && item.SKU != "" {
				_ = s.cache.Set(c, fmt.Sprintf("product:sku:%s", item.SKU), proto, 10*time.Minute)
			} else if req.Sku != "" && item.ID != "" {
				_ = s.cache.Set(c, fmt.Sprintf("product:id:%s", item.ID), proto, 10*time.Minute)
			}
			return proto, nil
		})
		if err == nil {
			return &productv1.GetProductResponse{
				Product: &respProduct,
			}, nil
		}
		return nil, err
	}

	// 2. Direct Database Fallback if Cache is nil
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

	// Version-tagged List Caching via L1 CSC (Zero-Network)
	if s.cache != nil {
		var version int64
		found, _ := s.cache.Get(ctx, "product:version", &version)
		if !found || version == 0 {
			version = 1
		}
		versionedKey := fmt.Sprintf("product:list:lim%d:off%d:v%d", limit, offset, version)

		var respList productv1.ListProductsResponse
		err := s.cache.GetOrCompute(ctx, versionedKey, &respList, 5*time.Minute, func(c context.Context) (any, error) {
			items, err := s.repo.List(c, limit, offset)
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
		})
		if err == nil {
			return &respList, nil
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

	// Invalidate and pre-populate L1/L2 cache + bump version to invalidate list caches across cluster
	if s.cache != nil {
		_ = s.cache.Set(ctx, fmt.Sprintf("product:id:%s", item.ID), respProduct, 10*time.Minute)
		_ = s.cache.Set(ctx, fmt.Sprintf("product:sku:%s", item.SKU), respProduct, 10*time.Minute)

		var currentVer int64
		found, _ := s.cache.Get(ctx, "product:version", &currentVer)
		if !found || currentVer == 0 {
			currentVer = 1
		}
		_ = s.cache.Set(ctx, "product:version", currentVer+1, 24*time.Hour)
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
