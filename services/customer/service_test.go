package customer

import (
	"context"
	"sync"
	"testing"
	"time"

	"grove/internal/db"
	customerv1 "grove/kitex_gen/customer/v1"
)

type mockCustomerRepo struct {
	mu        sync.Mutex
	customers map[string]*db.Customer
}

func newMockCustomerRepo() *mockCustomerRepo {
	return &mockCustomerRepo{
		customers: make(map[string]*db.Customer),
	}
}

func (m *mockCustomerRepo) Get(ctx context.Context, id string) (*db.Customer, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.customers[id]
	if !ok {
		return nil, db.ErrCustomerNotFound
	}
	cp := *c
	return &cp, nil
}

func (m *mockCustomerRepo) GetByTaxID(ctx context.Context, taxID string) (*db.Customer, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, c := range m.customers {
		if c.TaxID == taxID {
			cp := *c
			return &cp, nil
		}
	}
	return nil, db.ErrCustomerNotFound
}

func (m *mockCustomerRepo) List(ctx context.Context, limit, offset int32) ([]*db.Customer, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	res := make([]*db.Customer, 0, len(m.customers))
	for _, c := range m.customers {
		cp := *c
		res = append(res, &cp)
	}
	return res, nil
}

func (m *mockCustomerRepo) Create(ctx context.Context, c *db.Customer) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, existing := range m.customers {
		if existing.TaxID == c.TaxID {
			return db.ErrCustomerAlreadyExists
		}
	}
	cp := *c
	m.customers[c.ID] = &cp
	return nil
}

func (m *mockCustomerRepo) Update(ctx context.Context, c *db.Customer) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.customers[c.ID]; !ok {
		return db.ErrCustomerNotFound
	}
	cp := *c
	m.customers[c.ID] = &cp
	return nil
}

func (m *mockCustomerRepo) AdjustBalance(ctx context.Context, customerID string, deltaAmount int64, updatedBy string) (*db.Customer, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.customers[customerID]
	if !ok {
		return nil, db.ErrCustomerNotFound
	}
	c.OutstandingBalance += deltaAmount
	c.UpdatedBy = updatedBy
	cp := *c
	return &cp, nil
}

func TestCustomerService_Lifecycle(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	repo := newMockCustomerRepo()
	svc := NewService(repo)

	// 1. Create with B2B Credit Limit & TaxID
	createResp, err := svc.CreateCustomer(ctx, &customerv1.CreateCustomerRequest{
		Name:         "Acme Corp",
		TaxId:        "123-45-67890",
		Tier:         "VIP",
		CreditLimit:  10000000, // 1,000만원
		PaymentTerms: "NET30",
		ContactEmail: "finance@acme.com",
		CreatedBy:    "admin",
	})
	if err != nil {
		t.Fatalf("CreateCustomer failed: %v", err)
	}
	if createResp.Item.Id == "" || createResp.Item.Name != "Acme Corp" {
		t.Fatalf("unexpected created item: %+v", createResp.Item)
	}
	if createResp.Item.CreditLimit != 10000000 || createResp.Item.OutstandingBalance != 0 {
		t.Fatalf("unexpected credit settings: %+v", createResp.Item)
	}

	custID := createResp.Item.Id

	// 2. Get
	getResp, err := svc.GetCustomer(ctx, &customerv1.GetCustomerRequest{
		Id: custID,
	})
	if err != nil {
		t.Fatalf("GetCustomer failed: %v", err)
	}
	if getResp.Item.Name != "Acme Corp" {
		t.Errorf("expected name 'Acme Corp', got %q", getResp.Item.Name)
	}

	// 3. Duplicate Tax ID Rejection
	_, err = svc.CreateCustomer(ctx, &customerv1.CreateCustomerRequest{
		Name:      "Duplicate Corp",
		TaxId:     "123-45-67890",
		CreatedBy: "admin",
	})
	if err == nil {
		t.Fatal("expected error on duplicate tax id, got nil")
	}

	// 4. Check Credit Limit (Initial: 0 outstanding, order 6,000,000 -> allowed)
	creditResp, err := svc.CheckCreditLimit(ctx, &customerv1.CheckCreditLimitRequest{
		CustomerId:  custID,
		OrderAmount: 6000000,
	})
	if err != nil {
		t.Fatalf("CheckCreditLimit failed: %v", err)
	}
	if !creditResp.Allowed {
		t.Errorf("expected credit check allowed, got rejected: %s", creditResp.Reason)
	}

	// 5. Adjust Balance (Invoice issued +6,000,000)
	adjResp, err := svc.AdjustBalance(ctx, &customerv1.AdjustBalanceRequest{
		CustomerId:  custID,
		DeltaAmount: 6000000,
		ReferenceId: "inv_123",
		UpdatedBy:   "billing_svc",
	})
	if err != nil {
		t.Fatalf("AdjustBalance failed: %v", err)
	}
	if adjResp.NewBalance != 6000000 || adjResp.PreviousBalance != 0 {
		t.Fatalf("unexpected balance after adjustment: %+v", adjResp)
	}

	// 6. Check Credit Limit again (Current outstanding 6,000,000, new order 5,000,000 -> 11,000,000 > 10,000,000 limit -> Rejected)
	creditResp2, err := svc.CheckCreditLimit(ctx, &customerv1.CheckCreditLimitRequest{
		CustomerId:  custID,
		OrderAmount: 5000000,
	})
	if err != nil {
		t.Fatalf("CheckCreditLimit failed: %v", err)
	}
	if creditResp2.Allowed {
		t.Error("expected credit limit exceeded refusal, but was allowed")
	}

	// 7. Payment received: Adjust Balance (-4,000,000 -> new outstanding 2,000,000)
	adjResp2, err := svc.AdjustBalance(ctx, &customerv1.AdjustBalanceRequest{
		CustomerId:  custID,
		DeltaAmount: -4000000,
		ReferenceId: "pay_456",
		UpdatedBy:   "billing_svc",
	})
	if err != nil {
		t.Fatalf("AdjustBalance failed: %v", err)
	}
	if adjResp2.NewBalance != 2000000 {
		t.Fatalf("expected new balance 2,000,000, got %d", adjResp2.NewBalance)
	}

	// 8. Re-check: new order 5,000,000 + 2,000,000 = 7,000,000 <= 10,000,000 -> Allowed
	creditResp3, err := svc.CheckCreditLimit(ctx, &customerv1.CheckCreditLimitRequest{
		CustomerId:  custID,
		OrderAmount: 5000000,
	})
	if err != nil {
		t.Fatalf("CheckCreditLimit failed: %v", err)
	}
	if !creditResp3.Allowed {
		t.Errorf("expected credit check allowed after payment, got rejected: %s", creditResp3.Reason)
	}
}
