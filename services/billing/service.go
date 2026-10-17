package billing

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"grove/internal/db"
	"grove/internal/id"
	billingv1 "grove/kitex_gen/billing/v1"
)

var (
	ErrUnbalancedJournalEntry = db.ErrUnbalancedJournal
	ErrInvalidJournalEntry    = db.ErrInvalidJournal
)

// Service implements BillingService for Kitex and gRPC.
type Service struct {
	billingv1.UnimplementedBillingServiceServer
	repo     db.BillingRepository
	mu       sync.RWMutex
	invoices map[string]*billingv1.Invoice
	byIK     map[string]string            // IdempotencyKey -> invoice_id (fallback)
	journals map[string]*db.JournalEntry  // JournalID -> JournalEntry (fallback)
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
		journals: make(map[string]*db.JournalEntry),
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

		invID := id.NewWithPrefix("inv_")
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
			ID:          fmt.Sprintf("je_%s", invID),
			InvoiceID:   invID,
			Description: fmt.Sprintf("Sales invoice for Order %s", req.OrderId),
			TotalAmount: req.Amount,
			CreatedBy:   "billing_svc",
			UpdatedBy:   "billing_svc",
		}

		journalLines := []*db.JournalLine{
			{
				ID:             id.NewWithPrefix("jl_"),
				JournalEntryID: journalEntry.ID,
				AccountCode:    "1100",
				AccountName:    "Accounts Receivable (매출채권)",
				DebitAmount:    req.Amount,
				CreditAmount:   0,
				CreatedBy:      "billing_svc",
				UpdatedBy:      "billing_svc",
			},
			{
				ID:             id.NewWithPrefix("jl_"),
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
		Id:         id.NewWithPrefix("inv_"),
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

	jeID := fmt.Sprintf("je_%s", invoice.Id)
	jEntry := &db.JournalEntry{
		ID:          jeID,
		InvoiceID:   invoice.Id,
		Description: fmt.Sprintf("Sales invoice for Order %s", req.OrderId),
		TotalAmount: req.Amount,
		CreatedBy:   "billing_svc",
		UpdatedBy:   "billing_svc",
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	jLines := []db.JournalLine{
		{
			ID:             id.NewWithPrefix("jl_"),
			JournalEntryID: jeID,
			AccountCode:    "1100",
			AccountName:    "Accounts Receivable (매출채권)",
			DebitAmount:    req.Amount,
			CreditAmount:   0,
			CreatedBy:      "billing_svc",
			UpdatedBy:      "billing_svc",
			CreatedAt:      now,
			UpdatedAt:      now,
		},
		{
			ID:             id.NewWithPrefix("jl_"),
			JournalEntryID: jeID,
			AccountCode:    "4100",
			AccountName:    "Product Sales Revenue (상품매출)",
			DebitAmount:    0,
			CreditAmount:   req.Amount,
			CreatedBy:      "billing_svc",
			UpdatedBy:      "billing_svc",
			CreatedAt:      now,
			UpdatedAt:      now,
		},
	}
	jEntry.Lines = jLines
	s.journals[jeID] = jEntry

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
			if errors.Is(err, db.ErrNotFound) {
				if byIK, ikErr := s.repo.GetInvoiceByIdempotencyKey(ctx, req.Id); ikErr == nil && byIK != nil {
					return &billingv1.GetInvoiceResponse{
						Invoice: toProtoInvoiceFromDB(byIK, ""),
					}, nil
				}
			}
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
		if invID, found := s.byIK[req.Id]; found {
			invoice = s.invoices[invID]
		} else {
			return nil, errors.New("invoice not found")
		}
	}

	return &billingv1.GetInvoiceResponse{
		Invoice: invoice,
	}, nil
}

// ListInvoices returns recently created invoices for the dashboard ledger panel.
func (s *Service) ListInvoices(ctx context.Context, req *billingv1.ListInvoicesRequest) (*billingv1.ListInvoicesResponse, error) {
	limit := int32(20)
	if req != nil && req.Limit > 0 && req.Limit <= 100 {
		limit = req.Limit
	}

	if s.repo != nil {
		invoices, err := s.repo.ListInvoices(ctx, limit)
		if err != nil {
			// Graceful degradation: return empty list to keep dashboard operational.
			return &billingv1.ListInvoicesResponse{}, nil
		}
		result := make([]*billingv1.Invoice, 0, len(invoices))
		for _, inv := range invoices {
			result = append(result, toProtoInvoiceFromDB(inv, ""))
		}
		return &billingv1.ListInvoicesResponse{Invoices: result}, nil
	}

	// In-Memory Fallback: snapshot the map
	s.mu.RLock()
	defer s.mu.RUnlock()

	result := make([]*billingv1.Invoice, 0, len(s.invoices))
	for _, inv := range s.invoices {
		result = append(result, inv)
		if int32(len(result)) >= limit {
			break
		}
	}
	return &billingv1.ListInvoicesResponse{Invoices: result}, nil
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

// CreateJournalEntry records a double-entry accounting transaction, strictly enforcing balancing laws (WORM).
func (s *Service) CreateJournalEntry(ctx context.Context, entry *db.JournalEntry, lines []*db.JournalLine) error {
	if err := db.ValidateJournalEntry(entry, lines); err != nil {
		return err
	}
	if s.repo != nil {
		return s.repo.CreateJournal(ctx, entry, lines)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	entry.CreatedAt = time.Now()
	entry.UpdatedAt = time.Now()
	copiedLines := make([]db.JournalLine, len(lines))
	for i, l := range lines {
		lCopy := *l
		lCopy.CreatedAt = time.Now()
		lCopy.UpdatedAt = time.Now()
		copiedLines[i] = lCopy
	}
	entry.Lines = copiedLines
	s.journals[entry.ID] = entry
	return nil
}

// GetJournalEntry fetches a journal entry and its debit/credit lines.
func (s *Service) GetJournalEntry(ctx context.Context, id string) (*db.JournalEntry, error) {
	if s.repo != nil {
		return s.repo.GetJournal(ctx, id)
	}

	s.mu.RLock()
	defer s.mu.RUnlock()
	j, ok := s.journals[id]
	if !ok {
		return nil, db.ErrNotFound
	}
	jCopy := *j
	return &jCopy, nil
}

// CreateReversalJournalEntry creates a balanced reversal journal entry (WORM correction mechanism)
// that swaps debit and credit amounts of the original entry lines.
func (s *Service) CreateReversalJournalEntry(ctx context.Context, originalEntryID, description, createdBy string) (*db.JournalEntry, []*db.JournalLine, error) {
	orig, err := s.GetJournalEntry(ctx, originalEntryID)
	if err != nil {
		return nil, nil, fmt.Errorf("fetch original journal entry: %w", err)
	}
	if len(orig.Lines) == 0 {
		return nil, nil, errors.New("original journal entry has no lines to reverse")
	}

	revEntry := &db.JournalEntry{
		ID:          id.NewWithPrefix("je_"),
		InvoiceID:   orig.InvoiceID,
		Description: description,
		TotalAmount: orig.TotalAmount,
		CreatedBy:   createdBy,
		UpdatedBy:   createdBy,
	}

	revLines := make([]*db.JournalLine, len(orig.Lines))
	for i, line := range orig.Lines {
		revLines[i] = &db.JournalLine{
			ID:             id.NewWithPrefix("jl_"),
			JournalEntryID: revEntry.ID,
			AccountCode:    line.AccountCode,
			AccountName:    line.AccountName,
			// Swap debits and credits
			DebitAmount:    line.CreditAmount,
			CreditAmount:   line.DebitAmount,
			CreatedBy:      createdBy,
			UpdatedBy:      createdBy,
		}
	}

	if err := s.CreateJournalEntry(ctx, revEntry, revLines); err != nil {
		return nil, nil, fmt.Errorf("record reversal journal entry: %w", err)
	}

	return revEntry, revLines, nil
}

// CreateReversal reverses the journal entry for an invoice (WORM compensation).
func (s *Service) CreateReversal(ctx context.Context, req *billingv1.CreateReversalRequest) (*billingv1.CreateReversalResponse, error) {
	if req == nil || (req.InvoiceId == "" && req.OrderId == "") {
		return nil, errors.New("invoice_id or order_id is required")
	}

	invoiceID := req.InvoiceId
	if invoiceID == "" && req.OrderId != "" {
		invKey := fmt.Sprintf("inv_auto_%s", req.OrderId)
		if s.repo != nil {
			inv, err := s.repo.GetInvoiceByIdempotencyKey(ctx, invKey)
			if err == nil && inv != nil {
				invoiceID = inv.ID
			}
		} else {
			s.mu.RLock()
			if id, ok := s.byIK[invKey]; ok {
				invoiceID = id
			}
			s.mu.RUnlock()
		}
	}

	if invoiceID == "" {
		return &billingv1.CreateReversalResponse{
			Success:      false,
			ErrorMessage: "invoice not found for reversal",
		}, nil
	}

	operator := req.Operator
	if operator == "" {
		operator = "system"
	}

	reason := req.Reason
	if reason == "" {
		reason = "order cancellation"
	}

	origJournalID := fmt.Sprintf("je_%s", invoiceID)
	orig, err := s.GetJournalEntry(ctx, origJournalID)
	if err != nil || orig == nil {
		if s.repo != nil {
			orig, _ = s.repo.GetJournal(ctx, origJournalID)
		}
	}

	if orig == nil {
		return &billingv1.CreateReversalResponse{
			Success:      false,
			ErrorMessage: "journal entry not found for invoice",
		}, nil
	}

	revDesc := fmt.Sprintf("Reversal: %s (Orig: %s)", reason, orig.ID)
	revEntry, _, err := s.CreateReversalJournalEntry(ctx, orig.ID, revDesc, operator)
	if err != nil {
		return nil, fmt.Errorf("failed to create reversal journal entry: %w", err)
	}

	return &billingv1.CreateReversalResponse{
		Success:           true,
		ReversalJournalId: revEntry.ID,
	}, nil
}

