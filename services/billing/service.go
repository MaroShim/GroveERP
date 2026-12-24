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
	repo          db.BillingRepository
	financeRepo   db.FinanceRepository
	customerRepo  db.CustomerRepository
	postingEngine *db.PostingEngine
	mu           sync.RWMutex
	invoices     map[string]*billingv1.Invoice
	byIK         map[string]string            // IdempotencyKey -> invoice_id (fallback)
	journals     map[string]*db.JournalEntry  // JournalID -> JournalEntry (fallback)
	accounts     map[string]*billingv1.Account
	receipts     map[string]*billingv1.PaymentReceipt
	payments     map[string]*billingv1.VendorPayment
	claims       map[string]*billingv1.ExpenseClaim
}

// ServiceOption configures Billing domain service.
type ServiceOption func(*Service)

// WithRepository binds a persistent RDBMS Billing repository.
func WithRepository(repo db.BillingRepository) ServiceOption {
	return func(s *Service) {
		s.repo = repo
	}
}

// WithFinanceRepo binds a persistent RDBMS Finance repository.
func WithFinanceRepo(repo db.FinanceRepository) ServiceOption {
	return func(s *Service) {
		s.financeRepo = repo
	}
}

// WithCustomerRepo binds a persistent RDBMS Customer repository.
func WithCustomerRepo(repo db.CustomerRepository) ServiceOption {
	return func(s *Service) {
		s.customerRepo = repo
	}
}

// WithPostingEngine binds a centralized PostingEngine for Period Lock, SoD, and Audit enforcement.
func WithPostingEngine(pe *db.PostingEngine) ServiceOption {
	return func(s *Service) {
		s.postingEngine = pe
	}
}

// NewService creates a new Billing domain service instance.
func NewService(opts ...ServiceOption) *Service {
	s := &Service{
		invoices: make(map[string]*billingv1.Invoice),
		byIK:     make(map[string]string),
		journals: make(map[string]*db.JournalEntry),
		accounts: make(map[string]*billingv1.Account),
		receipts: make(map[string]*billingv1.PaymentReceipt),
		payments: make(map[string]*billingv1.VendorPayment),
		claims:   make(map[string]*billingv1.ExpenseClaim),
	}
	now := time.Now().Format(time.RFC3339)
	defaultAccounts := []*billingv1.Account{
		{Code: "1001", Name: "보통예금", Type: "ASSET", Status: "ACTIVE", CreatedAt: now, UpdatedAt: now},
		{Code: "1100", Name: "외상매출금", Type: "ASSET", Status: "ACTIVE", CreatedAt: now, UpdatedAt: now},
		{Code: "2100", Name: "외상매입금", Type: "LIABILITY", Status: "ACTIVE", CreatedAt: now, UpdatedAt: now},
		{Code: "4001", Name: "상품매출", Type: "REVENUE", Status: "ACTIVE", CreatedAt: now, UpdatedAt: now},
		{Code: "5001", Name: "매출원가", Type: "EXPENSE", Status: "ACTIVE", CreatedAt: now, UpdatedAt: now},
		{Code: "6001", Name: "여비교통비", Type: "EXPENSE", Status: "ACTIVE", CreatedAt: now, UpdatedAt: now},
		{Code: "6002", Name: "복리후생비", Type: "EXPENSE", Status: "ACTIVE", CreatedAt: now, UpdatedAt: now},
	}
	for _, acc := range defaultAccounts {
		s.accounts[acc.Code] = acc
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
			if err != nil || inv == nil {
				inv, err = s.repo.GetInvoiceByOrderID(ctx, req.OrderId)
			}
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

// --- Finance: Chart of Accounts, AR/AP, Expense Claims ---

func (s *Service) ListAccounts(ctx context.Context, req *billingv1.ListAccountsRequest) (*billingv1.ListAccountsResponse, error) {
	limit := int32(50)
	offset := int32(0)
	var accType string
	if req != nil {
		if req.Limit > 0 {
			limit = req.Limit
		}
		offset = req.Offset
		accType = req.Type
	}

	if s.financeRepo != nil {
		accs, total, err := s.financeRepo.ListAccounts(ctx, accType, limit, offset)
		if err != nil {
			return nil, fmt.Errorf("failed to list accounts: %w", err)
		}
		protos := make([]*billingv1.Account, len(accs))
		for i, a := range accs {
			protos[i] = toProtoAccountFromDB(a)
		}
		return &billingv1.ListAccountsResponse{
			Accounts: protos,
			Total:    total,
		}, nil
	}

	s.mu.RLock()
	defer s.mu.RUnlock()
	var filtered []*billingv1.Account
	for _, a := range s.accounts {
		if accType == "" || a.Type == accType {
			filtered = append(filtered, a)
		}
	}
	return &billingv1.ListAccountsResponse{
		Accounts: filtered,
		Total:    int64(len(filtered)),
	}, nil
}

func (s *Service) CreateAccount(ctx context.Context, req *billingv1.CreateAccountRequest) (*billingv1.CreateAccountResponse, error) {
	if req == nil || req.Code == "" || req.Name == "" || req.Type == "" {
		return nil, errors.New("code, name, and type are required")
	}
	op := req.Operator
	if op == "" {
		op = "billing_svc"
	}
	dbAcc := &db.Account{
		Code:      req.Code,
		Name:      req.Name,
		Type:      req.Type,
		Status:    "ACTIVE",
		CreatedBy: op,
		UpdatedBy: op,
	}
	if s.financeRepo != nil {
		if err := s.financeRepo.CreateAccount(ctx, dbAcc); err != nil {
			return nil, fmt.Errorf("failed to create account: %w", err)
		}
	} else {
		s.mu.Lock()
		s.accounts[req.Code] = toProtoAccountFromDB(dbAcc)
		s.mu.Unlock()
	}
	return &billingv1.CreateAccountResponse{
		Account: toProtoAccountFromDB(dbAcc),
	}, nil
}

func (s *Service) RecordPaymentReceipt(ctx context.Context, req *billingv1.RecordPaymentReceiptRequest) (*billingv1.RecordPaymentReceiptResponse, error) {
	if req == nil || req.CustomerId == "" || req.Amount <= 0 {
		return nil, errors.New("customer_id and positive amount are required")
	}
	op := req.Operator
	if op == "" {
		op = "billing_svc"
	}
	method := req.PaymentMethod
	if method == "" {
		method = "BANK_TRANSFER"
	}

	rcptID := id.NewWithPrefix("rcpt_")
	jeID := id.NewWithPrefix("je_")

	// 0. Apply partial/full payment against Invoice if InvoiceId is specified
	if req.InvoiceId != "" {
		if ext, ok := s.repo.(db.InvoiceExtensionRepository); ok {
			if _, err := ext.ApplyInvoicePayment(ctx, req.InvoiceId, req.Amount, op); err != nil {
				return nil, fmt.Errorf("apply invoice payment: %w", err)
			}
		}
	}

	// 1. Double-Entry Journal Entry
	// Debit: 1001 보통예금 (자산 증가)
	// Credit: 1100 외상매출금 (자산 감소 / 매출채권 회수)
	journalEntry := &db.JournalEntry{
		ID:          jeID,
		InvoiceID:   req.InvoiceId,
		Description: fmt.Sprintf("Payment receipt from customer %s", req.CustomerId),
		TotalAmount: req.Amount,
		CreatedBy:   op,
		UpdatedBy:   op,
	}
	journalLines := []*db.JournalLine{
		{
			ID:             id.NewWithPrefix("jl_"),
			JournalEntryID: jeID,
			AccountCode:    "1001",
			AccountName:    "보통예금 (Cash/Bank)",
			DebitAmount:    req.Amount,
			CreditAmount:   0,
			CreatedBy:      op,
			UpdatedBy:      op,
		},
		{
			ID:             id.NewWithPrefix("jl_"),
			JournalEntryID: jeID,
			AccountCode:    "1100",
			AccountName:    "외상매출금 (Accounts Receivable)",
			DebitAmount:    0,
			CreditAmount:   req.Amount,
			CreatedBy:      op,
			UpdatedBy:      op,
		},
	}
	if err := db.ValidateJournalEntry(journalEntry, journalLines); err != nil {
		return nil, fmt.Errorf("journal balancing invariant failed: %w", err)
	}

	if err := s.postJournal(ctx, journalEntry, journalLines, op); err != nil {
		return nil, fmt.Errorf("failed to record receipt journal: %w", err)
	}

	// 2. Adjust COA balances if financeRepo present
	if s.financeRepo != nil {
		_, _ = s.financeRepo.AdjustAccountBalance(ctx, "1001", req.Amount, op)
		_, _ = s.financeRepo.AdjustAccountBalance(ctx, "1100", -req.Amount, op)
	}

	// 3. Customer balance deduction
	if s.customerRepo != nil {
		_, _ = s.customerRepo.AdjustBalance(ctx, req.CustomerId, -req.Amount, op)
	}

	// 4. Record Receipt
	dbRcpt := &db.PaymentReceipt{
		ID:             rcptID,
		CustomerID:     req.CustomerId,
		InvoiceID:      req.InvoiceId,
		Amount:         req.Amount,
		PaymentMethod:  method,
		Reference:      req.Reference,
		Status:         "POSTED",
		JournalEntryID: jeID,
		CreatedBy:      op,
		UpdatedBy:      op,
	}
	if s.financeRepo != nil {
		if err := s.financeRepo.CreatePaymentReceipt(ctx, dbRcpt); err != nil {
			return nil, fmt.Errorf("failed to record payment receipt: %w", err)
		}
	} else {
		s.mu.Lock()
		s.receipts[rcptID] = toProtoReceiptFromDB(dbRcpt)
		s.mu.Unlock()
	}

	return &billingv1.RecordPaymentReceiptResponse{
		Success:        true,
		Receipt:        toProtoReceiptFromDB(dbRcpt),
		JournalEntryId: jeID,
	}, nil
}

// postJournal routes journal persistence through PostingEngine when configured, falling back to repo/in-memory.
func (s *Service) postJournal(ctx context.Context, entry *db.JournalEntry, lines []*db.JournalLine, actor string) error {
	if s.postingEngine != nil {
		return s.postingEngine.Post(ctx, db.PostingRequest{
			ActorID: actor,
			Entry:   entry,
			Lines:   lines,
		})
	}
	if err := db.ValidateJournalEntry(entry, lines); err != nil {
		return err
	}
	if s.repo != nil {
		return s.repo.CreateJournal(ctx, entry, lines)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	entry.CreatedAt = now
	entry.UpdatedAt = now
	copiedLines := make([]db.JournalLine, len(lines))
	for i, l := range lines {
		lCopy := *l
		lCopy.CreatedAt = now
		lCopy.UpdatedAt = now
		copiedLines[i] = lCopy
	}
	entry.Lines = copiedLines
	s.journals[entry.ID] = entry
	return nil
}

// IssueCreditNote issues a negative Credit Note invoice, posts a WORM reversal journal (Dr. Sales / Cr. AR),
// and reduces the customer's outstanding balance (Scenario 03: RMA & Credit Note).
func (s *Service) IssueCreditNote(ctx context.Context, orderID, parentInvoiceID, customerID string, refundAmount int64, reason, operator string) (*db.Invoice, *db.JournalEntry, error) {
	if orderID == "" || refundAmount <= 0 {
		return nil, nil, errors.New("order_id and positive refund_amount are required")
	}
	if operator == "" {
		operator = "billing_svc"
	}

	cnID := id.NewWithPrefix("cn_")
	cn := &db.Invoice{
		ID:              cnID,
		OrderID:         orderID,
		IdempotencyKey:  fmt.Sprintf("cn_%s_%s", orderID, cnID),
		Amount:          -refundAmount,
		PaidAmount:      0,
		InvoiceType:     "CREDIT_NOTE",
		ParentInvoiceID: parentInvoiceID,
		Status:          "ISSUED",
		CreatedBy:       operator,
		UpdatedBy:       operator,
	}
	if s.repo != nil {
		if err := s.repo.CreateInvoice(ctx, cn); err != nil {
			return nil, nil, fmt.Errorf("create credit note: %w", err)
		}
	} else {
		s.mu.Lock()
		now := time.Now()
		cn.CreatedAt = now
		cn.UpdatedAt = now
		s.invoices[cn.ID] = &billingv1.Invoice{
			Id:        cn.ID,
			OrderId:   cn.OrderID,
			Amount:    cn.Amount,
			Status:    cn.Status,
			CreatedAt: now.Format(time.RFC3339),
		}
		s.mu.Unlock()
	}

	jeID := id.NewWithPrefix("je_")
	desc := fmt.Sprintf("Credit Note %s for order %s", cnID, orderID)
	if reason != "" {
		desc += ": " + reason
	}
	entry := &db.JournalEntry{
		ID:          jeID,
		InvoiceID:   cnID,
		Description: desc,
		TotalAmount: refundAmount,
		CreatedBy:   operator,
		UpdatedBy:   operator,
	}
	lines := []*db.JournalLine{
		{
			ID:             id.NewWithPrefix("jl_"),
			JournalEntryID: jeID,
			AccountCode:    "4001",
			AccountName:    "상품매출 (Sales Revenue Reversal)",
			DebitAmount:    refundAmount,
			CreditAmount:   0,
			CreatedBy:      operator,
			UpdatedBy:      operator,
		},
		{
			ID:             id.NewWithPrefix("jl_"),
			JournalEntryID: jeID,
			AccountCode:    "1100",
			AccountName:    "외상매출금 (Accounts Receivable)",
			DebitAmount:    0,
			CreditAmount:   refundAmount,
			CreatedBy:      operator,
			UpdatedBy:      operator,
		},
	}
	if err := s.postJournal(ctx, entry, lines, operator); err != nil {
		return nil, nil, fmt.Errorf("post credit note journal: %w", err)
	}

	if s.financeRepo != nil {
		_, _ = s.financeRepo.AdjustAccountBalance(ctx, "4001", -refundAmount, operator)
		_, _ = s.financeRepo.AdjustAccountBalance(ctx, "1100", -refundAmount, operator)
	}
	if s.customerRepo != nil && customerID != "" {
		_, _ = s.customerRepo.AdjustBalance(ctx, customerID, -refundAmount, operator)
	}
	return cn, entry, nil
}

func (s *Service) RecordVendorPayment(ctx context.Context, req *billingv1.RecordVendorPaymentRequest) (*billingv1.RecordVendorPaymentResponse, error) {
	if req == nil || req.VendorId == "" || req.Amount <= 0 {
		return nil, errors.New("vendor_id and positive amount are required")
	}
	op := req.Operator
	if op == "" {
		op = "billing_svc"
	}
	method := req.PaymentMethod
	if method == "" {
		method = "BANK_TRANSFER"
	}

	pmtID := id.NewWithPrefix("pmt_")
	jeID := id.NewWithPrefix("je_")

	// 1. Double-Entry Journal Entry
	// Debit: 2100 외상매입금 (부채 감소)
	// Credit: 1001 보통예금 (자산 감소)
	journalEntry := &db.JournalEntry{
		ID:          jeID,
		InvoiceID:   "",
		Description: fmt.Sprintf("Vendor payment to %s", req.VendorId),
		TotalAmount: req.Amount,
		CreatedBy:   op,
		UpdatedBy:   op,
	}
	journalLines := []*db.JournalLine{
		{
			ID:             id.NewWithPrefix("jl_"),
			JournalEntryID: jeID,
			AccountCode:    "2100",
			AccountName:    "외상매입금 (Accounts Payable)",
			DebitAmount:    req.Amount,
			CreditAmount:   0,
			CreatedBy:      op,
			UpdatedBy:      op,
		},
		{
			ID:             id.NewWithPrefix("jl_"),
			JournalEntryID: jeID,
			AccountCode:    "1001",
			AccountName:    "보통예금 (Cash/Bank)",
			DebitAmount:    0,
			CreditAmount:   req.Amount,
			CreatedBy:      op,
			UpdatedBy:      op,
		},
	}
	if err := db.ValidateJournalEntry(journalEntry, journalLines); err != nil {
		return nil, fmt.Errorf("journal balancing invariant failed: %w", err)
	}

	if s.repo != nil {
		if err := s.repo.CreateJournal(ctx, journalEntry, journalLines); err != nil {
			return nil, fmt.Errorf("failed to record vendor payment journal: %w", err)
		}
	} else {
		s.mu.Lock()
		s.journals[journalEntry.ID] = journalEntry
		s.mu.Unlock()
	}

	// 2. Adjust COA balances if financeRepo present
	if s.financeRepo != nil {
		_, _ = s.financeRepo.AdjustAccountBalance(ctx, "2100", -req.Amount, op)
		_, _ = s.financeRepo.AdjustAccountBalance(ctx, "1001", -req.Amount, op)
	}

	// 3. Record Vendor Payment
	dbPmt := &db.VendorPayment{
		ID:             pmtID,
		VendorID:       req.VendorId,
		Amount:         req.Amount,
		PaymentMethod:  method,
		Reference:      req.Reference,
		Status:         "POSTED",
		JournalEntryID: jeID,
		CreatedBy:      op,
		UpdatedBy:      op,
	}
	if s.financeRepo != nil {
		if err := s.financeRepo.CreateVendorPayment(ctx, dbPmt); err != nil {
			return nil, fmt.Errorf("failed to record vendor payment: %w", err)
		}
	} else {
		s.mu.Lock()
		s.payments[pmtID] = toProtoVendorPaymentFromDB(dbPmt)
		s.mu.Unlock()
	}

	return &billingv1.RecordVendorPaymentResponse{
		Success:        true,
		Payment:        toProtoVendorPaymentFromDB(dbPmt),
		JournalEntryId: jeID,
	}, nil
}

func (s *Service) SubmitExpenseClaim(ctx context.Context, req *billingv1.SubmitExpenseClaimRequest) (*billingv1.SubmitExpenseClaimResponse, error) {
	if req == nil || req.EmployeeId == "" || req.AccountCode == "" || req.Amount <= 0 {
		return nil, errors.New("employee_id, account_code, and positive amount are required")
	}
	op := req.Operator
	if op == "" {
		op = req.EmployeeId
	}
	claimID := id.NewWithPrefix("exp_")
	dbClaim := &db.ExpenseClaim{
		ID:          claimID,
		EmployeeID:  req.EmployeeId,
		AccountCode: req.AccountCode,
		Amount:      req.Amount,
		Description: req.Description,
		Status:      "PENDING",
		CreatedBy:   op,
		UpdatedBy:   op,
	}

	if s.financeRepo != nil {
		if err := s.financeRepo.CreateExpenseClaim(ctx, dbClaim); err != nil {
			return nil, fmt.Errorf("failed to submit expense claim: %w", err)
		}
	} else {
		s.mu.Lock()
		s.claims[claimID] = toProtoExpenseClaimFromDB(dbClaim)
		s.mu.Unlock()
	}

	return &billingv1.SubmitExpenseClaimResponse{
		Claim: toProtoExpenseClaimFromDB(dbClaim),
	}, nil
}

func (s *Service) ApproveExpenseClaim(ctx context.Context, req *billingv1.ApproveExpenseClaimRequest) (*billingv1.ApproveExpenseClaimResponse, error) {
	if req == nil || req.Id == "" {
		return nil, errors.New("expense claim id is required")
	}
	op := req.Operator
	if op == "" {
		op = "billing_svc"
	}

	var claim *db.ExpenseClaim
	if s.financeRepo != nil {
		c, err := s.financeRepo.GetExpenseClaim(ctx, req.Id)
		if err != nil {
			return nil, fmt.Errorf("failed to retrieve expense claim: %w", err)
		}
		claim = c
	} else {
		s.mu.RLock()
		protoC, ok := s.claims[req.Id]
		s.mu.RUnlock()
		if !ok {
			return nil, db.ErrNotFound
		}
		claim = &db.ExpenseClaim{
			ID:          protoC.Id,
			EmployeeID:  protoC.EmployeeId,
			AccountCode: protoC.AccountCode,
			Amount:      protoC.Amount,
			Description: protoC.Description,
			Status:      protoC.Status,
		}
	}

	if claim.Status != "PENDING" {
		return nil, fmt.Errorf("claim status is %s; only PENDING claims can be approved", claim.Status)
	}

	jeID := id.NewWithPrefix("je_")

	// Double-entry accounting:
	// Debit: claim.AccountCode (e.g. 6001 여비교통비)
	// Credit: 1001 보통예금 (자산 감소 / 지출)
	journalEntry := &db.JournalEntry{
		ID:          jeID,
		InvoiceID:   "",
		Description: fmt.Sprintf("Expense claim %s: %s", claim.ID, claim.Description),
		TotalAmount: claim.Amount,
		CreatedBy:   op,
		UpdatedBy:   op,
	}
	journalLines := []*db.JournalLine{
		{
			ID:             id.NewWithPrefix("jl_"),
			JournalEntryID: jeID,
			AccountCode:    claim.AccountCode,
			AccountName:    "Expense Account",
			DebitAmount:    claim.Amount,
			CreditAmount:   0,
			CreatedBy:      op,
			UpdatedBy:      op,
		},
		{
			ID:             id.NewWithPrefix("jl_"),
			JournalEntryID: jeID,
			AccountCode:    "1001",
			AccountName:    "보통예금 (Cash/Bank)",
			DebitAmount:    0,
			CreditAmount:   claim.Amount,
			CreatedBy:      op,
			UpdatedBy:      op,
		},
	}
	if err := db.ValidateJournalEntry(journalEntry, journalLines); err != nil {
		return nil, fmt.Errorf("expense balancing invariant failed: %w", err)
	}

	if s.repo != nil {
		if err := s.repo.CreateJournal(ctx, journalEntry, journalLines); err != nil {
			return nil, fmt.Errorf("failed to record expense journal: %w", err)
		}
	} else {
		s.mu.Lock()
		s.journals[journalEntry.ID] = journalEntry
		s.mu.Unlock()
	}

	if s.financeRepo != nil {
		_, _ = s.financeRepo.AdjustAccountBalance(ctx, claim.AccountCode, claim.Amount, op)
		_, _ = s.financeRepo.AdjustAccountBalance(ctx, "1001", -claim.Amount, op)
		updatedClaim, err := s.financeRepo.UpdateExpenseClaimStatus(ctx, claim.ID, "APPROVED", jeID, op)
		if err != nil {
			return nil, fmt.Errorf("failed to update expense claim status: %w", err)
		}
		claim = updatedClaim
	} else {
		s.mu.Lock()
		claim.Status = "APPROVED"
		claim.JournalEntryID = jeID
		s.claims[claim.ID] = toProtoExpenseClaimFromDB(claim)
		s.mu.Unlock()
	}

	return &billingv1.ApproveExpenseClaimResponse{
		Success:        true,
		Claim:          toProtoExpenseClaimFromDB(claim),
		JournalEntryId: jeID,
	}, nil
}

func (s *Service) ListExpenseClaims(ctx context.Context, req *billingv1.ListExpenseClaimsRequest) (*billingv1.ListExpenseClaimsResponse, error) {
	limit := int32(50)
	offset := int32(0)
	var status string
	if req != nil {
		if req.Limit > 0 {
			limit = req.Limit
		}
		offset = req.Offset
		status = req.Status
	}

	if s.financeRepo != nil {
		claims, total, err := s.financeRepo.ListExpenseClaims(ctx, status, limit, offset)
		if err != nil {
			return nil, fmt.Errorf("failed to list expense claims: %w", err)
		}
		protos := make([]*billingv1.ExpenseClaim, len(claims))
		for i, c := range claims {
			protos[i] = toProtoExpenseClaimFromDB(c)
		}
		return &billingv1.ListExpenseClaimsResponse{
			Claims: protos,
			Total:  total,
		}, nil
	}

	s.mu.RLock()
	defer s.mu.RUnlock()
	var filtered []*billingv1.ExpenseClaim
	for _, c := range s.claims {
		if status == "" || c.Status == status {
			filtered = append(filtered, c)
		}
	}
	return &billingv1.ListExpenseClaimsResponse{
		Claims: filtered,
		Total:  int64(len(filtered)),
	}, nil
}

func toProtoAccountFromDB(a *db.Account) *billingv1.Account {
	if a == nil {
		return nil
	}
	return &billingv1.Account{
		Code:      a.Code,
		Name:      a.Name,
		Type:      a.Type,
		Balance:   a.Balance,
		Status:    a.Status,
		CreatedAt: a.CreatedAt.Format(time.RFC3339),
		UpdatedAt: a.UpdatedAt.Format(time.RFC3339),
	}
}

func toProtoReceiptFromDB(r *db.PaymentReceipt) *billingv1.PaymentReceipt {
	if r == nil {
		return nil
	}
	return &billingv1.PaymentReceipt{
		Id:             r.ID,
		CustomerId:     r.CustomerID,
		InvoiceId:      r.InvoiceID,
		Amount:         r.Amount,
		PaymentMethod:  r.PaymentMethod,
		Reference:      r.Reference,
		Status:         r.Status,
		JournalEntryId: r.JournalEntryID,
		CreatedAt:      r.CreatedAt.Format(time.RFC3339),
		CreatedBy:      r.CreatedBy,
	}
}

func toProtoVendorPaymentFromDB(p *db.VendorPayment) *billingv1.VendorPayment {
	if p == nil {
		return nil
	}
	return &billingv1.VendorPayment{
		Id:             p.ID,
		VendorId:       p.VendorID,
		Amount:         p.Amount,
		PaymentMethod:  p.PaymentMethod,
		Reference:      p.Reference,
		Status:         p.Status,
		JournalEntryId: p.JournalEntryID,
		CreatedAt:      p.CreatedAt.Format(time.RFC3339),
		CreatedBy:      p.CreatedBy,
	}
}

func toProtoExpenseClaimFromDB(c *db.ExpenseClaim) *billingv1.ExpenseClaim {
	if c == nil {
		return nil
	}
	return &billingv1.ExpenseClaim{
		Id:             c.ID,
		EmployeeId:     c.EmployeeID,
		AccountCode:    c.AccountCode,
		Amount:         c.Amount,
		Description:    c.Description,
		Status:         c.Status,
		JournalEntryId: c.JournalEntryID,
		CreatedAt:      c.CreatedAt.Format(time.RFC3339),
		CreatedBy:      c.CreatedBy,
		UpdatedAt:      c.UpdatedAt.Format(time.RFC3339),
		UpdatedBy:      c.UpdatedBy,
	}
}


