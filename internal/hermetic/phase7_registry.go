package hermetic

import (
	"context"
	"time"

	"grove/internal/db"
)

// --- TreasuryTaxRepository on memoryFinanceRepo ---

func (r *memoryFinanceRepo) CreateBankLine(ctx context.Context, line *db.BankStatementLine) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.bankLines == nil {
		r.bankLines = make(map[string]*db.BankStatementLine)
	}
	if line.MatchStatus == "" {
		line.MatchStatus = "UNMATCHED"
	}
	now := time.Now()
	line.CreatedAt = now
	line.UpdatedAt = now
	cp := *line
	r.bankLines[line.ID] = &cp
	return nil
}

func (r *memoryFinanceRepo) UpdateBankLineMatch(ctx context.Context, id, matchStatus, matchedDocID, journalID, actor string) (*db.BankStatementLine, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	line, ok := r.bankLines[id]
	if !ok {
		return nil, db.ErrNotFound
	}
	line.MatchStatus = matchStatus
	line.MatchedDocID = matchedDocID
	line.JournalEntryID = journalID
	line.UpdatedAt = time.Now()
	line.UpdatedBy = actor
	cp := *line
	return &cp, nil
}

func (r *memoryFinanceRepo) ListBankLines(ctx context.Context, bankAccount string) ([]*db.BankStatementLine, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var res []*db.BankStatementLine
	for _, l := range r.bankLines {
		if l.BankAccount == bankAccount {
			cp := *l
			res = append(res, &cp)
		}
	}
	return res, nil
}

func (r *memoryFinanceRepo) CreateETaxInvoice(ctx context.Context, etax *db.ETaxInvoice) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.etaxInvoices == nil {
		r.etaxInvoices = make(map[string]*db.ETaxInvoice)
	}
	if etax.ASPStatus == "" {
		etax.ASPStatus = "PENDING"
	}
	now := time.Now()
	etax.CreatedAt = now
	etax.UpdatedAt = now
	cp := *etax
	r.etaxInvoices[etax.ID] = &cp
	return nil
}

func (r *memoryFinanceRepo) UpdateETaxStatus(ctx context.Context, id, status, ntsIssueID, lastError string, retryDelta int32, actor string) (*db.ETaxInvoice, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	e, ok := r.etaxInvoices[id]
	if !ok {
		return nil, db.ErrNotFound
	}
	e.ASPStatus = status
	e.NTSIssueID = ntsIssueID
	e.LastError = lastError
	e.RetryCount += retryDelta
	e.UpdatedAt = time.Now()
	e.UpdatedBy = actor
	cp := *e
	return &cp, nil
}

func (r *memoryFinanceRepo) ListETaxInvoices(ctx context.Context) ([]*db.ETaxInvoice, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var res []*db.ETaxInvoice
	for _, e := range r.etaxInvoices {
		cp := *e
		res = append(res, &cp)
	}
	return res, nil
}
