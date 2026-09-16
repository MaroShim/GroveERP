package product

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"grove/internal/db"
	productv1 "grove/kitex_gen/product/v1"
	"github.com/redis/rueidis"
)

type mockItemRepo struct {
	items map[string]*db.Item
	skus  map[string]*db.Item
}

func newMockItemRepo() *mockItemRepo {
	return &mockItemRepo{
		items: make(map[string]*db.Item),
		skus:  make(map[string]*db.Item),
	}
}

func (m *mockItemRepo) Get(ctx context.Context, id string) (*db.Item, error) {
	if it, ok := m.items[id]; ok {
		return it, nil
	}
	return nil, db.ErrNotFound
}

func (m *mockItemRepo) GetBySKU(ctx context.Context, sku string) (*db.Item, error) {
	if it, ok := m.skus[sku]; ok {
		return it, nil
	}
	return nil, db.ErrNotFound
}

func (m *mockItemRepo) List(ctx context.Context, limit, offset int32) ([]*db.Item, error) {
	var res []*db.Item
	for _, it := range m.items {
		res = append(res, it)
	}
	return res, nil
}

func (m *mockItemRepo) Create(ctx context.Context, item *db.Item) error {
	m.items[item.ID] = item
	m.skus[item.SKU] = item
	return nil
}

func (m *mockItemRepo) Update(ctx context.Context, id string, name string, price int64, updatedBy string) (*db.Item, error) {
	it, ok := m.items[id]
	if !ok {
		return nil, db.ErrNotFound
	}
	it.Name = name
	it.Price = price
	it.UpdatedBy = updatedBy
	return it, nil
}

type mockCache struct {
	mu   sync.Mutex
	data map[string]any
}

func newMockCache() *mockCache {
	return &mockCache{data: make(map[string]any)}
}

func (m *mockCache) Get(ctx context.Context, key string, dest any) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	val, ok := m.data[key]
	if !ok {
		return false, nil
	}
	if p, ok := val.(*productv1.Product); ok {
		if target, ok := dest.(*productv1.Product); ok {
			*target = *p
			return true, nil
		}
	}
	return false, nil
}

func (m *mockCache) Set(ctx context.Context, key string, val any, ttl time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.data[key] = val
	return nil
}

func (m *mockCache) Delete(ctx context.Context, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.data, key)
	return nil
}

func (m *mockCache) RawClient() rueidis.Client { return nil }
func (m *mockCache) Close()                    {}

func TestProductService_WithMockCache(t *testing.T) {
	ctx := context.Background()
	repo := newMockItemRepo()
	cache := newMockCache()

	svc := NewService(repo, WithCache(cache))

	// 1. Create Product
	createRes, err := svc.CreateProduct(ctx, &productv1.CreateProductRequest{
		Sku:   "LAPTOP-AIR",
		Name:  "Pro Air 14",
		Price: 1800000,
	})
	if err != nil {
		t.Fatalf("failed to create product: %v", err)
	}

	// Verify Cache populated on create
	var cachedProduct productv1.Product
	found, _ := cache.Get(ctx, fmt.Sprintf("product:id:%s", createRes.Product.Id), &cachedProduct)
	if !found || cachedProduct.Sku != "LAPTOP-AIR" {
		t.Errorf("expected product to be cached on creation: found=%v, prod=%+v", found, cachedProduct)
	}

	// 2. Fetch via Cache (Delete from repo to prove it's served from L1 cache)
	delete(repo.items, createRes.Product.Id)
	delete(repo.skus, createRes.Product.Sku)

	getRes, err := svc.GetProduct(ctx, &productv1.GetProductRequest{Id: createRes.Product.Id})
	if err != nil || getRes.Product == nil {
		t.Fatalf("expected product to be returned from L1 cache: %v", err)
	}
	if getRes.Product.Sku != "LAPTOP-AIR" {
		t.Errorf("mismatched cached product: %+v", getRes.Product)
	}
}

func TestProductService_LiveDB(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	repo, err := db.NewRepository(ctx, db.DriverPostgres, "postgres://postgres:postgrespassword@localhost:5432/grove_db?sslmode=disable")
	if err != nil {
		t.Skipf("skipping live db test: %v", err)
		return
	}
	defer repo.Close()

	svc := NewService(repo.Items())
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())

	createRes, err := svc.CreateProduct(ctx, &productv1.CreateProductRequest{
		Sku:       "SKU-SVC-" + suffix,
		Name:      "Service Test Product " + suffix,
		Price:     25000,
		CreatedBy: "tester",
	})
	if err != nil {
		t.Fatalf("failed to create product: %v", err)
	}
	if createRes.Product.Price != 25000 {
		t.Errorf("expected price 25000, got %d", createRes.Product.Price)
	}
}
