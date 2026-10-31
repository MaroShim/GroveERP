package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/common/ut"

	billingv1 "grove/kitex_gen/billing/v1"
)

type mockBillingBridge struct {
	accounts []*billingv1.Account
	receipts []*billingv1.PaymentReceipt
	payments []*billingv1.VendorPayment
	claims   []*billingv1.ExpenseClaim
}

func (m *mockBillingBridge) CreateInvoice(ctx context.Context, req *billingv1.CreateInvoiceRequest) (*billingv1.CreateInvoiceResponse, error) {
	return nil, nil
}

func (m *mockBillingBridge) GetInvoice(ctx context.Context, req *billingv1.GetInvoiceRequest) (*billingv1.GetInvoiceResponse, error) {
	return nil, nil
}

func (m *mockBillingBridge) ListInvoices(ctx context.Context, req *billingv1.ListInvoicesRequest) (*billingv1.ListInvoicesResponse, error) {
	return nil, nil
}

func (m *mockBillingBridge) CreateReversal(ctx context.Context, req *billingv1.CreateReversalRequest) (*billingv1.CreateReversalResponse, error) {
	return nil, nil
}

func (m *mockBillingBridge) ListAccounts(ctx context.Context, req *billingv1.ListAccountsRequest) (*billingv1.ListAccountsResponse, error) {
	return &billingv1.ListAccountsResponse{
		Accounts: m.accounts,
		Total:    int64(len(m.accounts)),
	}, nil
}

func (m *mockBillingBridge) CreateAccount(ctx context.Context, req *billingv1.CreateAccountRequest) (*billingv1.CreateAccountResponse, error) {
	acc := &billingv1.Account{
		Code:   req.Code,
		Name:   req.Name,
		Type:   req.Type,
		Status: "ACTIVE",
	}
	m.accounts = append(m.accounts, acc)
	return &billingv1.CreateAccountResponse{Account: acc}, nil
}

func (m *mockBillingBridge) RecordPaymentReceipt(ctx context.Context, req *billingv1.RecordPaymentReceiptRequest) (*billingv1.RecordPaymentReceiptResponse, error) {
	rcpt := &billingv1.PaymentReceipt{
		Id:             "rcpt_test_01",
		CustomerId:     req.CustomerId,
		InvoiceId:      req.InvoiceId,
		Amount:         req.Amount,
		PaymentMethod:  req.PaymentMethod,
		Reference:      req.Reference,
		Status:         "POSTED",
		JournalEntryId: "je_test_01",
	}
	m.receipts = append(m.receipts, rcpt)
	return &billingv1.RecordPaymentReceiptResponse{
		Success:        true,
		Receipt:        rcpt,
		JournalEntryId: rcpt.JournalEntryId,
	}, nil
}

func (m *mockBillingBridge) RecordVendorPayment(ctx context.Context, req *billingv1.RecordVendorPaymentRequest) (*billingv1.RecordVendorPaymentResponse, error) {
	pmt := &billingv1.VendorPayment{
		Id:             "pmt_test_01",
		VendorId:       req.VendorId,
		Amount:         req.Amount,
		PaymentMethod:  req.PaymentMethod,
		Reference:      req.Reference,
		Status:         "POSTED",
		JournalEntryId: "je_test_02",
	}
	m.payments = append(m.payments, pmt)
	return &billingv1.RecordVendorPaymentResponse{
		Success:        true,
		Payment:        pmt,
		JournalEntryId: pmt.JournalEntryId,
	}, nil
}

func (m *mockBillingBridge) SubmitExpenseClaim(ctx context.Context, req *billingv1.SubmitExpenseClaimRequest) (*billingv1.SubmitExpenseClaimResponse, error) {
	claim := &billingv1.ExpenseClaim{
		Id:          "exp_test_01",
		EmployeeId:  req.EmployeeId,
		AccountCode: req.AccountCode,
		Amount:      req.Amount,
		Description: req.Description,
		Status:      "PENDING",
	}
	m.claims = append(m.claims, claim)
	return &billingv1.SubmitExpenseClaimResponse{Claim: claim}, nil
}

func (m *mockBillingBridge) ApproveExpenseClaim(ctx context.Context, req *billingv1.ApproveExpenseClaimRequest) (*billingv1.ApproveExpenseClaimResponse, error) {
	for _, c := range m.claims {
		if c.Id == req.Id {
			c.Status = "APPROVED"
			c.JournalEntryId = "je_test_03"
			return &billingv1.ApproveExpenseClaimResponse{
				Success:        true,
				Claim:          c,
				JournalEntryId: c.JournalEntryId,
			}, nil
		}
	}
	return nil, nil
}

func (m *mockBillingBridge) ListExpenseClaims(ctx context.Context, req *billingv1.ListExpenseClaimsRequest) (*billingv1.ListExpenseClaimsResponse, error) {
	return &billingv1.ListExpenseClaimsResponse{
		Claims: m.claims,
		Total:  int64(len(m.claims)),
	}, nil
}

func TestFinanceHandler_Endpoints(t *testing.T) {
	h := server.Default()
	bridgeMock := &mockBillingBridge{
		accounts: []*billingv1.Account{
			{Code: "1001", Name: "보통예금", Type: "ASSET"},
		},
	}
	fHandler := NewFinanceHandler(bridgeMock)

	api := h.Group("/api/finance")
	{
		api.GET("/accounts", fHandler.ListAccounts)
		api.POST("/accounts", fHandler.CreateAccount)
		api.POST("/receipts", fHandler.RecordPaymentReceipt)
		api.POST("/payments", fHandler.RecordVendorPayment)
		api.POST("/expenses", fHandler.SubmitExpenseClaim)
		api.POST("/expenses/:id/approve", fHandler.ApproveExpenseClaim)
		api.GET("/expenses", fHandler.ListExpenseClaims)
	}

	// 1. List Accounts
	w := ut.PerformRequest(h.Engine, http.MethodGet, "/api/finance/accounts", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 for ListAccounts, got %d", w.Code)
	}

	// 2. Create Account
	createAccBody, _ := json.Marshal(map[string]interface{}{
		"code": "6001",
		"name": "여비교통비",
		"type": "EXPENSE",
	})
	w = ut.PerformRequest(h.Engine, http.MethodPost, "/api/finance/accounts", &ut.Body{Body: bytes.NewBuffer(createAccBody), Len: len(createAccBody)})
	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201 for CreateAccount, got %d", w.Code)
	}

	// 3. Record Payment Receipt
	rcptBody, _ := json.Marshal(map[string]interface{}{
		"customer_id":    "cust_01",
		"amount":         150000,
		"payment_method": "BANK_TRANSFER",
	})
	w = ut.PerformRequest(h.Engine, http.MethodPost, "/api/finance/receipts", &ut.Body{Body: bytes.NewBuffer(rcptBody), Len: len(rcptBody)})
	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201 for RecordPaymentReceipt, got %d", w.Code)
	}

	// 4. Record Vendor Payment
	pmtBody, _ := json.Marshal(map[string]interface{}{
		"vendor_id": "vnd_01",
		"amount":    70000,
	})
	w = ut.PerformRequest(h.Engine, http.MethodPost, "/api/finance/payments", &ut.Body{Body: bytes.NewBuffer(pmtBody), Len: len(pmtBody)})
	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201 for RecordVendorPayment, got %d", w.Code)
	}

	// 5. Submit Expense Claim
	expBody, _ := json.Marshal(map[string]interface{}{
		"employee_id":  "emp_01",
		"account_code": "6001",
		"amount":       30000,
		"description":  "Lunch meeting",
	})
	w = ut.PerformRequest(h.Engine, http.MethodPost, "/api/finance/expenses", &ut.Body{Body: bytes.NewBuffer(expBody), Len: len(expBody)})
	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201 for SubmitExpenseClaim, got %d", w.Code)
	}

	// 6. Approve Expense Claim
	w = ut.PerformRequest(h.Engine, http.MethodPost, "/api/finance/expenses/exp_test_01/approve", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 for ApproveExpenseClaim, got %d", w.Code)
	}

	// 7. List Expense Claims
	w = ut.PerformRequest(h.Engine, http.MethodGet, "/api/finance/expenses", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 for ListExpenseClaims, got %d", w.Code)
	}
}
