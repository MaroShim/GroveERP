package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/common/ut"

	customerv1 "grove/kitex_gen/customer/v1"
)

type mockCustomerBridge struct {
	customers []*customerv1.Customer
}

func (m *mockCustomerBridge) GetCustomer(ctx context.Context, req *customerv1.GetCustomerRequest) (*customerv1.GetCustomerResponse, error) {
	for _, c := range m.customers {
		if c.Id == req.Id {
			return &customerv1.GetCustomerResponse{Item: c}, nil
		}
	}
	return nil, errors.New("customer not found")
}

func (m *mockCustomerBridge) CreateCustomer(ctx context.Context, req *customerv1.CreateCustomerRequest) (*customerv1.CreateCustomerResponse, error) {
	cust := &customerv1.Customer{
		Id:           "cust_test_1",
		Name:         req.Name,
		TaxId:        req.TaxId,
		Tier:         req.Tier,
		CreditLimit:  req.CreditLimit,
		PaymentTerms: req.PaymentTerms,
		ContactEmail: req.ContactEmail,
		ContactPhone: req.ContactPhone,
		Status:       "ACTIVE",
	}
	m.customers = append(m.customers, cust)
	return &customerv1.CreateCustomerResponse{Item: cust}, nil
}

func (m *mockCustomerBridge) UpdateCustomer(ctx context.Context, req *customerv1.UpdateCustomerRequest) (*customerv1.UpdateCustomerResponse, error) {
	for _, c := range m.customers {
		if c.Id == req.Id {
			if req.Name != "" {
				c.Name = req.Name
			}
			if req.CreditLimit > 0 {
				c.CreditLimit = req.CreditLimit
			}
			return &customerv1.UpdateCustomerResponse{Item: c}, nil
		}
	}
	return nil, errors.New("customer not found")
}

func (m *mockCustomerBridge) ListCustomers(ctx context.Context, req *customerv1.ListCustomersRequest) (*customerv1.ListCustomersResponse, error) {
	return &customerv1.ListCustomersResponse{
		Items: m.customers,
		Total: int64(len(m.customers)),
	}, nil
}

func (m *mockCustomerBridge) CheckCreditLimit(ctx context.Context, req *customerv1.CheckCreditLimitRequest) (*customerv1.CheckCreditLimitResponse, error) {
	for _, c := range m.customers {
		if c.Id == req.CustomerId {
			avail := c.CreditLimit - c.OutstandingBalance
			if req.OrderAmount > avail {
				return &customerv1.CheckCreditLimitResponse{
					Allowed:        false,
					CreditLimit:    c.CreditLimit,
					CurrentBalance: c.OutstandingBalance,
					Reason:         "credit limit exceeded",
				}, nil
			}
			return &customerv1.CheckCreditLimitResponse{
				Allowed:        true,
				CreditLimit:    c.CreditLimit,
				CurrentBalance: c.OutstandingBalance,
			}, nil
		}
	}
	return &customerv1.CheckCreditLimitResponse{
		Allowed: false,
		Reason:  "customer not found",
	}, nil
}

func (m *mockCustomerBridge) AdjustBalance(ctx context.Context, req *customerv1.AdjustBalanceRequest) (*customerv1.AdjustBalanceResponse, error) {
	for _, c := range m.customers {
		if c.Id == req.CustomerId {
			prev := c.OutstandingBalance
			c.OutstandingBalance += req.DeltaAmount
			return &customerv1.AdjustBalanceResponse{
				Item:            c,
				PreviousBalance: prev,
				NewBalance:      c.OutstandingBalance,
			}, nil
		}
	}
	return nil, errors.New("customer not found")
}

func TestCustomerHandler_CRUD_and_Credit(t *testing.T) {
	bridge := &mockCustomerBridge{
		customers: []*customerv1.Customer{
			{
				Id:                 "cust_existing",
				Name:               "Existing Corp",
				TaxId:              "111-22-33333",
				Tier:               "VIP",
				Status:             "ACTIVE",
				CreditLimit:        5000000,
				OutstandingBalance: 1000000,
				PaymentTerms:       "NET30",
			},
		},
	}
	h := NewCustomerHandler(bridge)

	srv := server.Default(server.WithHostPorts(":0"))
	srv.GET("/api/customers", h.ListCustomers)
	srv.GET("/api/customers/:id", h.GetCustomer)
	srv.POST("/api/customers", h.CreateCustomer)
	srv.PUT("/api/customers/:id", h.UpdateCustomer)
	srv.POST("/api/customers/:id/check-credit", h.CheckCreditLimit)

	// 1. List Customers
	wList := ut.PerformRequest(srv.Engine, "GET", "/api/customers", nil)
	if wList.Result().StatusCode() != http.StatusOK {
		t.Fatalf("expected 200, got %d", wList.Result().StatusCode())
	}

	// 2. Get Customer
	wGet := ut.PerformRequest(srv.Engine, "GET", "/api/customers/cust_existing", nil)
	if wGet.Result().StatusCode() != http.StatusOK {
		t.Fatalf("expected 200, got %d", wGet.Result().StatusCode())
	}

	// 3. Create Customer
	createBody, _ := json.Marshal(CreateCustomerPayload{
		Name:         "New Partner Ltd",
		TaxID:        "999-88-77777",
		Tier:         "ENTERPRISE",
		CreditLimit:  20000000,
		PaymentTerms: "NET60",
		CreatedBy:    "tester",
	})
	wCreate := ut.PerformRequest(srv.Engine, "POST", "/api/customers",
		&ut.Body{Body: bytes.NewBuffer(createBody), Len: len(createBody)},
		ut.Header{Key: "Content-Type", Value: "application/json"},
	)
	if wCreate.Result().StatusCode() != http.StatusCreated {
		t.Fatalf("expected 201 Created, got %d (body=%s)", wCreate.Result().StatusCode(), wCreate.Result().Body())
	}

	// 4. Update Customer
	updateBody, _ := json.Marshal(UpdateCustomerPayload{
		Name:        "Existing Corp Renamed",
		CreditLimit: 8000000,
		UpdatedBy:   "tester",
	})
	wUpdate := ut.PerformRequest(srv.Engine, "PUT", "/api/customers/cust_existing",
		&ut.Body{Body: bytes.NewBuffer(updateBody), Len: len(updateBody)},
		ut.Header{Key: "Content-Type", Value: "application/json"},
	)
	if wUpdate.Result().StatusCode() != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", wUpdate.Result().StatusCode())
	}

	// 5. Check Credit: Under limit -> Allowed
	checkUnder, _ := json.Marshal(CheckCreditPayload{OrderAmount: 2000000})
	wCheckUnder := ut.PerformRequest(srv.Engine, "POST", "/api/customers/cust_existing/check-credit",
		&ut.Body{Body: bytes.NewBuffer(checkUnder), Len: len(checkUnder)},
		ut.Header{Key: "Content-Type", Value: "application/json"},
	)
	if wCheckUnder.Result().StatusCode() != http.StatusOK {
		t.Fatalf("expected 200, got %d", wCheckUnder.Result().StatusCode())
	}

	// 6. Check Credit: Over limit -> Not allowed
	checkOver, _ := json.Marshal(CheckCreditPayload{OrderAmount: 10000000})
	wCheckOver := ut.PerformRequest(srv.Engine, "POST", "/api/customers/cust_existing/check-credit",
		&ut.Body{Body: bytes.NewBuffer(checkOver), Len: len(checkOver)},
		ut.Header{Key: "Content-Type", Value: "application/json"},
	)
	if wCheckOver.Result().StatusCode() != http.StatusOK {
		t.Fatalf("expected 200, got %d", wCheckOver.Result().StatusCode())
	}
	var res customerv1.CheckCreditLimitResponse
	_ = json.Unmarshal(wCheckOver.Result().Body(), &res)
	if res.Allowed {
		t.Fatalf("expected credit limit check to refuse 10,000,000 against 8,000,000 limit")
	}
}
