package db

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// --- TreasuryTaxRepository on mariadbFinanceRepo ---

func (r *mariadbFinanceRepo) CreateBankLine(ctx context.Context, line *BankStatementLine) error {
	if line.MatchStatus == "" {
		line.MatchStatus = "UNMATCHED"
	}
	now := time.Now()
	_, err := r.router.masterDB.ExecContext(ctx,
		`INSERT INTO bank_statement_lines (id, bank_account, tx_date, direction, amount, fee_amount, reference, match_status, matched_doc_id, journal_entry_id, created_at, created_by, updated_at, updated_by)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		line.ID, line.BankAccount, line.TxDate, line.Direction, line.Amount, line.FeeAmount, line.Reference,
		line.MatchStatus, line.MatchedDocID, line.JournalEntryID, now, line.CreatedBy, now, line.UpdatedBy,
	)
	if err != nil {
		return err
	}
	line.CreatedAt = now
	line.UpdatedAt = now
	return nil
}

func (r *mariadbFinanceRepo) UpdateBankLineMatch(ctx context.Context, id, matchStatus, matchedDocID, journalID, actor string) (*BankStatementLine, error) {
	if actor == "" {
		actor = DefaultActorID
	}
	res, err := r.router.masterDB.ExecContext(ctx,
		`UPDATE bank_statement_lines SET match_status = ?, matched_doc_id = ?, journal_entry_id = ?, updated_at = CURRENT_TIMESTAMP, updated_by = ? WHERE id = ?`,
		matchStatus, matchedDocID, journalID, actor, id,
	)
	if err != nil {
		return nil, err
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return nil, ErrNotFound
	}
	line := &BankStatementLine{}
	err = r.router.readDB().QueryRowContext(ctx,
		`SELECT id, bank_account, tx_date, direction, amount, fee_amount, reference, match_status, matched_doc_id, journal_entry_id, created_at, created_by, updated_at, updated_by
		 FROM bank_statement_lines WHERE id = ?`, id,
	).Scan(&line.ID, &line.BankAccount, &line.TxDate, &line.Direction, &line.Amount, &line.FeeAmount, &line.Reference,
		&line.MatchStatus, &line.MatchedDocID, &line.JournalEntryID, &line.CreatedAt, &line.CreatedBy, &line.UpdatedAt, &line.UpdatedBy)
	if err != nil {
		return nil, err
	}
	return line, nil
}

func (r *mariadbFinanceRepo) ListBankLines(ctx context.Context, bankAccount string) ([]*BankStatementLine, error) {
	rows, err := r.router.readDB().QueryContext(ctx,
		`SELECT id, bank_account, tx_date, direction, amount, fee_amount, reference, match_status, matched_doc_id, journal_entry_id, created_at, created_by, updated_at, updated_by
		 FROM bank_statement_lines WHERE bank_account = ? ORDER BY created_at ASC`, bankAccount)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var res []*BankStatementLine
	for rows.Next() {
		l := &BankStatementLine{}
		if err := rows.Scan(&l.ID, &l.BankAccount, &l.TxDate, &l.Direction, &l.Amount, &l.FeeAmount, &l.Reference,
			&l.MatchStatus, &l.MatchedDocID, &l.JournalEntryID, &l.CreatedAt, &l.CreatedBy, &l.UpdatedAt, &l.UpdatedBy); err != nil {
			return nil, err
		}
		res = append(res, l)
	}
	return res, rows.Err()
}

func (r *mariadbFinanceRepo) CreateETaxInvoice(ctx context.Context, etax *ETaxInvoice) error {
	if etax.ASPStatus == "" {
		etax.ASPStatus = "PENDING"
	}
	now := time.Now()
	_, err := r.router.masterDB.ExecContext(ctx,
		`INSERT INTO e_tax_invoices (id, invoice_id, nts_issue_id, supplier_bno, buyer_bno, supply_amount, tax_amount, reason_code, asp_status, retry_count, last_error, created_at, created_by, updated_at, updated_by)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		etax.ID, etax.InvoiceID, etax.NTSIssueID, etax.SupplierBNO, etax.BuyerBNO, etax.SupplyAmount, etax.TaxAmount,
		etax.ReasonCode, etax.ASPStatus, etax.RetryCount, etax.LastError, now, etax.CreatedBy, now, etax.UpdatedBy,
	)
	if err != nil {
		return err
	}
	etax.CreatedAt = now
	etax.UpdatedAt = now
	return nil
}

func (r *mariadbFinanceRepo) UpdateETaxStatus(ctx context.Context, id, status, ntsIssueID, lastError string, retryDelta int32, actor string) (*ETaxInvoice, error) {
	if actor == "" {
		actor = DefaultActorID
	}
	res, err := r.router.masterDB.ExecContext(ctx,
		`UPDATE e_tax_invoices SET asp_status = ?, nts_issue_id = ?, last_error = ?, retry_count = retry_count + ?, updated_at = CURRENT_TIMESTAMP, updated_by = ? WHERE id = ?`,
		status, ntsIssueID, lastError, retryDelta, actor, id,
	)
	if err != nil {
		return nil, err
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return nil, ErrNotFound
	}
	etax := &ETaxInvoice{}
	err = r.router.readDB().QueryRowContext(ctx,
		`SELECT id, invoice_id, nts_issue_id, supplier_bno, buyer_bno, supply_amount, tax_amount, reason_code, asp_status, retry_count, last_error, created_at, created_by, updated_at, updated_by
		 FROM e_tax_invoices WHERE id = ?`, id,
	).Scan(&etax.ID, &etax.InvoiceID, &etax.NTSIssueID, &etax.SupplierBNO, &etax.BuyerBNO, &etax.SupplyAmount, &etax.TaxAmount,
		&etax.ReasonCode, &etax.ASPStatus, &etax.RetryCount, &etax.LastError, &etax.CreatedAt, &etax.CreatedBy, &etax.UpdatedAt, &etax.UpdatedBy)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return etax, nil
}

func (r *mariadbFinanceRepo) ListETaxInvoices(ctx context.Context) ([]*ETaxInvoice, error) {
	rows, err := r.router.readDB().QueryContext(ctx,
		`SELECT id, invoice_id, nts_issue_id, supplier_bno, buyer_bno, supply_amount, tax_amount, reason_code, asp_status, retry_count, last_error, created_at, created_by, updated_at, updated_by
		 FROM e_tax_invoices ORDER BY created_at ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var res []*ETaxInvoice
	for rows.Next() {
		e := &ETaxInvoice{}
		if err := rows.Scan(&e.ID, &e.InvoiceID, &e.NTSIssueID, &e.SupplierBNO, &e.BuyerBNO, &e.SupplyAmount, &e.TaxAmount,
			&e.ReasonCode, &e.ASPStatus, &e.RetryCount, &e.LastError, &e.CreatedAt, &e.CreatedBy, &e.UpdatedAt, &e.UpdatedBy); err != nil {
			return nil, err
		}
		res = append(res, e)
	}
	return res, rows.Err()
}
