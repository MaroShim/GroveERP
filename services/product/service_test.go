package product

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/bytedance/sonic"
	"github.com/redis/rueidis"
	"grove/internal/cache"
	"grove/internal/db"
	productv1 "grove/kitex_gen/product/v1"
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

func (m *mockCache) GetOrCompute(ctx context.Context, key string, dest any, ttl time.Duration, computeFn func(ctx context.Context) (any, error)) error {
	found, err := m.Get(ctx, key, dest)
	if err == nil && found {
		return nil
	}
	res, err := computeFn(ctx)
	if err != nil {
		return err
	}
	_ = m.Set(ctx, key, res, ttl)
	bytes, _ := sonic.Marshal(res)
	return sonic.Unmarshal(bytes, dest)
}

func (m *mockCache) Stats() cache.Metrics {
	return cache.Metrics{}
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

func TestProductService_VersionTaggedListCaching(t *testing.T) {
	ctx := context.Background()
	repo := newMockItemRepo()
	c := cache.NewMemoryCache()
	svc := NewService(repo, WithCache(c))

	// 1. Create two products
	_, err := svc.CreateProduct(ctx, &productv1.CreateProductRequest{Sku: "SKU-1", Name: "Item 1", Price: 100})
	if err != nil {
		t.Fatalf("failed create 1: %v", err)
	}
	_, err = svc.CreateProduct(ctx, &productv1.CreateProductRequest{Sku: "SKU-2", Name: "Item 2", Price: 200})
	if err != nil {
		t.Fatalf("failed create 2: %v", err)
	}

	// 2. List products -> should populate list cache
	list1, err := svc.ListProducts(ctx, &productv1.ListProductsRequest{Limit: 20, Offset: 0})
	if err != nil || len(list1.Products) != 2 {
		t.Fatalf("expected 2 products, got %v (err=%v)", len(list1.Products), err)
	}

	// 3. Second call should hit L1 cache (verify by clearing repo items)
	savedItems := make(map[string]*db.Item)
	for k, v := range repo.items {
		savedItems[k] = v
	}
	repo.items = make(map[string]*db.Item) // empty repo

	list2, err := svc.ListProducts(ctx, &productv1.ListProductsRequest{Limit: 20, Offset: 0})
	if err != nil || len(list2.Products) != 2 {
		t.Fatalf("expected 2 products from L1 cache when repo is empty, got %d", len(list2.Products))
	}

	// 4. Restore repo and add 3rd product -> should bump product:version and invalidate list cache
	repo.items = savedItems
	_, err = svc.CreateProduct(ctx, &productv1.CreateProductRequest{Sku: "SKU-3", Name: "Item 3", Price: 300})
	if err != nil {
		t.Fatalf("failed create 3: %v", err)
	}

	// 5. ListProducts now should return all 3 products (freshly fetched due to version bump)
	list3, err := svc.ListProducts(ctx, &productv1.ListProductsRequest{Limit: 20, Offset: 0})
	if err != nil || len(list3.Products) != 3 {
		t.Fatalf("expected 3 products after version invalidation, got %d (err=%v)", len(list3.Products), err)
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
