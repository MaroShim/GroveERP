package billing

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	billingv1 "grove/kitex_gen/billing/v1"
)

// Service implements BillingService for Kitex and gRPC.
type Service struct {
	billingv1.UnimplementedBillingServiceServer
	mu       sync.RWMutex
	invoices map[string]*billingv1.Invoice
	byIK     map[string]string // IdempotencyKey -> invoice_id
}

// NewService creates a new Billing domain service instance.
func NewService() *Service {
	return &Service{
		invoices: make(map[string]*billingv1.Invoice),
		byIK:     make(map[string]string),
	}
}

func (s *Service) CreateInvoice(ctx context.Context, req *billingv1.CreateInvoiceRequest) (*billingv1.CreateInvoiceResponse, error) {
	if req == nil || req.OrderId == "" || req.Amount <= 0 {
		return nil, errors.New("order_id and positive amount are required")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	// Idempotency check
	if req.IdempotencyKey != "" {
		if invID, ok := s.byIK[req.IdempotencyKey]; ok {
			if existing, found := s.invoices[invID]; found {
				return &billingv1.CreateInvoiceResponse{
					Invoice: existing,
				}, nil
			}
		}
	}

	now := time.Now()
	invoice := &billingv1.Invoice{
		Id:         fmt.Sprintf("inv_%d", now.UnixNano()),
		OrderId:    req.OrderId,
		CustomerId: req.CustomerId,
		Amount:     req.Amount,
		Status:     "ISSUED",
		CreatedAt:  now.Format(time.RFC3339),
	}

	s.invoices[invoice.Id] = invoice
	if req.IdempotencyKey != "" {
		s.byIK[req.IdempotencyKey] = invoice.Id
	}

	return &billingv1.CreateInvoiceResponse{
		Invoice: invoice,
	}, nil
}

func (s *Service) GetInvoice(ctx context.Context, req *billingv1.GetInvoiceRequest) (*billingv1.GetInvoiceResponse, error) {
	if req == nil || req.Id == "" {
		return nil, errors.New("invoice id is required")
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	invoice, ok := s.invoices[req.Id]
	if !ok {
		return nil, errors.New("invoice not found")
	}

	return &billingv1.GetInvoiceResponse{
		Invoice: invoice,
	}, nil
}
