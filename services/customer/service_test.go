package customer

import (
	"context"
	"testing"
	"time"

	customerv1 "grove/kitex_gen/customer/v1"
)

func TestCustomerService_Lifecycle(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	svc := NewService()

	// 1. Create
	createResp, err := svc.CreateCustomer(ctx, &customerv1.CreateCustomerRequest{
		Name: "Test Customer Item",
	})
	if err != nil {
		t.Fatalf("CreateCustomer failed: %v", err)
	}
	if createResp.Item.Id == "" || createResp.Item.Name != "Test Customer Item" {
		t.Fatalf("unexpected created item: %+v", createResp.Item)
	}

	// 2. Get
	getResp, err := svc.GetCustomer(ctx, &customerv1.GetCustomerRequest{
		Id: createResp.Item.Id,
	})
	if err != nil {
		t.Fatalf("GetCustomer failed: %v", err)
	}
	if getResp.Item.Name != "Test Customer Item" {
		t.Errorf("expected name 'Test Customer Item', got %q", getResp.Item.Name)
	}

	// 3. List
	listResp, err := svc.ListCustomers(ctx, &customerv1.ListCustomersRequest{})
	if err != nil {
		t.Fatalf("ListCustomers failed: %v", err)
	}
	if listResp.Total < 1 {
		t.Errorf("expected at least 1 item in list, got %d", listResp.Total)
	}
}
