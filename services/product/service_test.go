package product

import (
	"context"
	"fmt"
	"testing"
	"time"

	"grove/internal/db"
	productv1 "grove/kitex_gen/product/v1"
)

func TestProductService(t *testing.T) {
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

	// 1. Create Product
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

	// 2. Get Product by ID
	getRes, err := svc.GetProduct(ctx, &productv1.GetProductRequest{Id: createRes.Product.Id})
	if err != nil {
		t.Fatalf("failed to get product by id: %v", err)
	}
	if getRes.Product.Sku != createRes.Product.Sku {
		t.Errorf("expected sku %s, got %s", createRes.Product.Sku, getRes.Product.Sku)
	}

	// 3. Get Product by SKU
	getBySKURes, err := svc.GetProduct(ctx, &productv1.GetProductRequest{Sku: createRes.Product.Sku})
	if err != nil {
		t.Fatalf("failed to get product by sku: %v", err)
	}
	if getBySKURes.Product.Id != createRes.Product.Id {
		t.Errorf("expected id %s, got %s", createRes.Product.Id, getBySKURes.Product.Id)
	}

	// 4. List Products
	listRes, err := svc.ListProducts(ctx, &productv1.ListProductsRequest{Limit: 10, Offset: 0})
	if err != nil {
		t.Fatalf("failed to list products: %v", err)
	}
	if len(listRes.Products) == 0 {
		t.Error("expected at least 1 product in list")
	}
}
