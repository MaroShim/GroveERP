package db

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// --- TreasuryTaxRepository on pgFinanceRepo ---

func (r *pgFinanceRepo) CreateBankLine(ctx context.Context, line *BankStatementLine) error {
	if line.MatchStatus == "" {
		line.MatchStatus = "UNMATCHED"
	}
	var cAt, uAt pgtype.Timestamptz
	err := r.router.masterPool.QueryRow(ctx,
		`INSERT INTO bank_statement_lines (id, bank_account, tx_date, direction, amount, fee_amount, reference, match_status, matched_doc_id, journal_entry_id, created_by, updated_by)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12) RETURNING created_at, updated_at`,
		line.ID, line.BankAccount, line.TxDate, line.Direction, line.Amount, line.FeeAmount, line.Reference,
		line.MatchStatus, line.MatchedDocID, line.JournalEntryID, line.CreatedBy, line.UpdatedBy,
	).Scan(&cAt, &uAt)
	if err != nil {
		return err
	}
	line.CreatedAt = cAt.Time
	line.UpdatedAt = uAt.Time
	return nil
}

func (r *pgFinanceRepo) UpdateBankLineMatch(ctx context.Context, id, matchStatus, matchedDocID, journalID, actor string) (*BankStatementLine, error) {
	if actor == "" {
		actor = DefaultActorID
	}
	line := &BankStatementLine{}
	var cAt, uAt pgtype.Timestamptz
	err := r.router.masterPool.QueryRow(ctx,
		`WITH upd AS (
			UPDATE bank_statement_lines
			SET match_status = $2, matched_doc_id = $3, journal_entry_id = $4, updated_at = CURRENT_TIMESTAMP, updated_by = $5
			WHERE id = $1
			RETURNING id, bank_account, tx_date, direction, amount, fee_amount, reference, match_status, matched_doc_id, journal_entry_id, created_at, created_by, updated_at, updated_by
		)
		SELECT id, bank_account, tx_date, direction, amount, fee_amount, reference, match_status, matched_doc_id, journal_entry_id, created_at, created_by, updated_at, updated_by FROM upd`,
		id, matchStatus, matchedDocID, journalID, actor,
	).Scan(&line.ID, &line.BankAccount, &line.TxDate, &line.Direction, &line.Amount, &line.FeeAmount, &line.Reference,
		&line.MatchStatus, &line.MatchedDocID, &line.JournalEntryID, &cAt, &line.CreatedBy, &uAt, &line.UpdatedBy)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	line.CreatedAt = cAt.Time
	line.UpdatedAt = uAt.Time
	return line, nil
}

func (r *pgFinanceRepo) ListBankLines(ctx context.Context, bankAccount string) ([]*BankStatementLine, error) {
	rows, err := r.router.readPool().Query(ctx,
		`SELECT id, bank_account, tx_date, direction, amount, fee_amount, reference, match_status, matched_doc_id, journal_entry_id, created_at, created_by, updated_at, updated_by
		 FROM bank_statement_lines WHERE bank_account = $1 ORDER BY created_at ASC`, bankAccount)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var res []*BankStatementLine
	for rows.Next() {
		l := &BankStatementLine{}
		var cAt, uAt pgtype.Timestamptz
		if err := rows.Scan(&l.ID, &l.BankAccount, &l.TxDate, &l.Direction, &l.Amount, &l.FeeAmount, &l.Reference,
			&l.MatchStatus, &l.MatchedDocID, &l.JournalEntryID, &cAt, &l.CreatedBy, &uAt, &l.UpdatedBy); err != nil {
			return nil, err
		}
		l.CreatedAt = cAt.Time
		l.UpdatedAt = uAt.Time
		res = append(res, l)
	}
	return res, rows.Err()
}

func (r *pgFinanceRepo) CreateETaxInvoice(ctx context.Context, etax *ETaxInvoice) error {
	if etax.ASPStatus == "" {
		etax.ASPStatus = "PENDING"
	}
	var cAt, uAt pgtype.Timestamptz
	err := r.router.masterPool.QueryRow(ctx,
		`INSERT INTO e_tax_invoices (id, invoice_id, nts_issue_id, supplier_bno, buyer_bno, supply_amount, tax_amount, reason_code, asp_status, retry_count, last_error, created_by, updated_by)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13) RETURNING created_at, updated_at`,
		etax.ID, etax.InvoiceID, etax.NTSIssueID, etax.SupplierBNO, etax.BuyerBNO, etax.SupplyAmount, etax.TaxAmount,
		etax.ReasonCode, etax.ASPStatus, etax.RetryCount, etax.LastError, etax.CreatedBy, etax.UpdatedBy,
	).Scan(&cAt, &uAt)
	if err != nil {
		return err
	}
	etax.CreatedAt = cAt.Time
	etax.UpdatedAt = uAt.Time
	return nil
}

func (r *pgFinanceRepo) UpdateETaxStatus(ctx context.Context, id, status, ntsIssueID, lastError string, retryDelta int32, actor string) (*ETaxInvoice, error) {
	if actor == "" {
		actor = DefaultActorID
	}
	etax := &ETaxInvoice{}
	var cAt, uAt pgtype.Timestamptz
	err := r.router.masterPool.QueryRow(ctx,
		`WITH upd AS (
			UPDATE e_tax_invoices
			SET asp_status = $2, nts_issue_id = $3, last_error = $4, retry_count = retry_count + $5, updated_at = CURRENT_TIMESTAMP, updated_by = $6
			WHERE id = $1
			RETURNING id, invoice_id, nts_issue_id, supplier_bno, buyer_bno, supply_amount, tax_amount, reason_code, asp_status, retry_count, last_error, created_at, created_by, updated_at, updated_by
		)
		SELECT id, invoice_id, nts_issue_id, supplier_bno, buyer_bno, supply_amount, tax_amount, reason_code, asp_status, retry_count, last_error, created_at, created_by, updated_at, updated_by FROM upd`,
		id, status, ntsIssueID, lastError, retryDelta, actor,
	).Scan(&etax.ID, &etax.InvoiceID, &etax.NTSIssueID, &etax.SupplierBNO, &etax.BuyerBNO, &etax.SupplyAmount, &etax.TaxAmount,
		&etax.ReasonCode, &etax.ASPStatus, &etax.RetryCount, &etax.LastError, &cAt, &etax.CreatedBy, &uAt, &etax.UpdatedBy)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	etax.CreatedAt = cAt.Time
	etax.UpdatedAt = uAt.Time
	return etax, nil
}

func (r *pgFinanceRepo) ListETaxInvoices(ctx context.Context) ([]*ETaxInvoice, error) {
	rows, err := r.router.readPool().Query(ctx,
		`SELECT id, invoice_id, nts_issue_id, supplier_bno, buyer_bno, supply_amount, tax_amount, reason_code, asp_status, retry_count, last_error, created_at, created_by, updated_at, updated_by
		 FROM e_tax_invoices ORDER BY created_at ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var res []*ETaxInvoice
	for rows.Next() {
		e := &ETaxInvoice{}
		var cAt, uAt pgtype.Timestamptz
		if err := rows.Scan(&e.ID, &e.InvoiceID, &e.NTSIssueID, &e.SupplierBNO, &e.BuyerBNO, &e.SupplyAmount, &e.TaxAmount,
			&e.ReasonCode, &e.ASPStatus, &e.RetryCount, &e.LastError, &cAt, &e.CreatedBy, &uAt, &e.UpdatedBy); err != nil {
			return nil, err
		}
		e.CreatedAt = cAt.Time
		e.UpdatedAt = uAt.Time
		res = append(res, e)
	}
	return res, rows.Err()
}
