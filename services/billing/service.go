package billing

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"grove/internal/db"
	billingv1 "grove/kitex_gen/billing/v1"
)

// Service implements BillingService for Kitex and gRPC.
type Service struct {
	billingv1.UnimplementedBillingServiceServer
	repo     db.BillingRepository
	mu       sync.RWMutex
	invoices map[string]*billingv1.Invoice
	byIK     map[string]string // IdempotencyKey -> invoice_id (fallback)
}

// ServiceOption configures Billing domain service.
type ServiceOption func(*Service)

// WithRepository binds a persistent RDBMS Billing repository.
func WithRepository(repo db.BillingRepository) ServiceOption {
	return func(s *Service) {
		s.repo = repo
	}
}

// NewService creates a new Billing domain service instance.
func NewService(opts ...ServiceOption) *Service {
	s := &Service{
		invoices: make(map[string]*billingv1.Invoice),
		byIK:     make(map[string]string),
	}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

func (s *Service) CreateInvoice(ctx context.Context, req *billingv1.CreateInvoiceRequest) (*billingv1.CreateInvoiceResponse, error) {
	if req == nil || req.OrderId == "" || req.Amount <= 0 {
		return nil, errors.New("order_id and positive amount are required")
	}

	// Persistent Repository Path
	if s.repo != nil {
		// 1. Idempotency Check
		if req.IdempotencyKey != "" {
			existing, err := s.repo.GetInvoiceByIdempotencyKey(ctx, req.IdempotencyKey)
			if err == nil && existing != nil {
				return &billingv1.CreateInvoiceResponse{
					Invoice: toProtoInvoiceFromDB(existing, req.CustomerId),
				}, nil
			}
		}

		now := time.Now()
		invID := fmt.Sprintf("inv_%d", now.UnixNano())
		idempKey := req.IdempotencyKey
		if idempKey == "" {
			idempKey = invID
		}

		// 2. Persist Invoice
		dbInv := &db.Invoice{
			ID:             invID,
			OrderID:        req.OrderId,
			IdempotencyKey: idempKey,
			Amount:         req.Amount,
			Status:         "ISSUED",
			CreatedBy:      "billing_svc",
			UpdatedBy:      "billing_svc",
		}

		if err := s.repo.CreateInvoice(ctx, dbInv); err != nil {
			if errors.Is(err, db.ErrDuplicateKey) {
				existing, getErr := s.repo.GetInvoiceByIdempotencyKey(ctx, idempKey)
				if getErr == nil && existing != nil {
					return &billingv1.CreateInvoiceResponse{
						Invoice: toProtoInvoiceFromDB(existing, req.CustomerId),
					}, nil
				}
			}
			return nil, fmt.Errorf("failed to persist invoice: %w", err)
		}

		// 3. Double-Entry Accounting Ledger (대차평균의 원리 100% 충족)
		// Debit: 1100 Accounts Receivable (자산 증가)
		// Credit: 4100 Product Sales Revenue (수익 발생)
		journalEntry := &db.JournalEntry{
			ID:          fmt.Sprintf("je_%d", now.UnixNano()),
			InvoiceID:   invID,
			Description: fmt.Sprintf("Sales invoice for Order %s", req.OrderId),
			TotalAmount: req.Amount,
			CreatedBy:   "billing_svc",
			UpdatedBy:   "billing_svc",
		}

		journalLines := []*db.JournalLine{
			{
				ID:             fmt.Sprintf("jl_%d_dr", now.UnixNano()),
				JournalEntryID: journalEntry.ID,
				AccountCode:    "1100",
				AccountName:    "Accounts Receivable (매출채권)",
				DebitAmount:    req.Amount,
				CreditAmount:   0,
				CreatedBy:      "billing_svc",
				UpdatedBy:      "billing_svc",
			},
			{
				ID:             fmt.Sprintf("jl_%d_cr", now.UnixNano()),
				JournalEntryID: journalEntry.ID,
				AccountCode:    "4100",
				AccountName:    "Product Sales Revenue (상품매출)",
				DebitAmount:    0,
				CreditAmount:   req.Amount,
				CreatedBy:      "billing_svc",
				UpdatedBy:      "billing_svc",
			},
		}

		if err := s.repo.CreateJournal(ctx, journalEntry, journalLines); err != nil {
			return nil, fmt.Errorf("failed to record double-entry journal: %w", err)
		}

		return &billingv1.CreateInvoiceResponse{
			Invoice: toProtoInvoiceFromDB(dbInv, req.CustomerId),
		}, nil
	}

	// In-Memory Fallback Path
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

	if s.repo != nil {
		dbInv, err := s.repo.GetInvoice(ctx, req.Id)
		if err != nil {
			return nil, err
		}
		return &billingv1.GetInvoiceResponse{
			Invoice: toProtoInvoiceFromDB(dbInv, ""),
		}, nil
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

func toProtoInvoiceFromDB(i *db.Invoice, customerID string) *billingv1.Invoice {
	if i == nil {
		return nil
	}
	return &billingv1.Invoice{
		Id:         i.ID,
		OrderId:    i.OrderID,
		CustomerId: customerID,
		Amount:     i.Amount,
		Status:     i.Status,
		CreatedAt:  i.CreatedAt.Format(time.RFC3339),
	}
}
