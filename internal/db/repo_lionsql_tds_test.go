package db

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	mssql "github.com/microsoft/go-mssqldb"
)

func TestIsTDSCompatible(t *testing.T) {
	cases := []struct {
		driver string
		want   bool
	}{
		{"lionsql-tds", true},
		{"LionSQL-TDS", true},
		{"tds", true},
		{"lionsql", false},
		{"postgres", false},
		{"mariadb", false},
	}

	for _, tc := range cases {
		if got := IsTDSCompatible(tc.driver); got != tc.want {
			t.Errorf("IsTDSCompatible(%q) = %v, want %v", tc.driver, got, tc.want)
		}
	}

	sqlDriver, err := ResolveDriverSQLDriver(DriverLionSQLTDS)
	if err != nil {
		t.Fatalf("ResolveDriverSQLDriver(%q) unexpected error: %v", DriverLionSQLTDS, err)
	}
	if sqlDriver != "sqlserver" {
		t.Fatalf("ResolveDriverSQLDriver(%q) = %q, want %q", DriverLionSQLTDS, sqlDriver, "sqlserver")
	}
}

func TestMapTDSError(t *testing.T) {
	if err := mapTDSError(nil); err != nil {
		t.Fatalf("mapTDSError(nil) = %v, want nil", err)
	}
	if err := mapTDSError(sql.ErrNoRows); !errors.Is(err, ErrNotFound) {
		t.Fatalf("mapTDSError(ErrNoRows) = %v, want ErrNotFound", err)
	}

	cases := []struct {
		num  int32
		want error
	}{
		{2627, ErrDuplicateKey},
		{2601, ErrDuplicateKey},
		{50001, ErrInsufficientStock},
		{50002, ErrCreditLimitExceeded},
		{50003, ErrUnbalancedJournal},
	}

	for _, tc := range cases {
		in := mssql.Error{Number: tc.num, Message: "test error"}
		if got := mapTDSError(in); !errors.Is(got, tc.want) {
			t.Errorf("mapTDSError(Number=%d) = %v, want %v", tc.num, got, tc.want)
		}
	}
}

func TestSplitTSQLBatchesAndEmbeddedSPs(t *testing.T) {
	raw, err := fs.ReadFile(lionsqlSPFS, "migrations/lionsql_sp/001_core_procedures.sql")
	if err != nil {
		t.Fatalf("failed to read embedded 001_core_procedures.sql: %v", err)
	}

	batches := splitTSQLBatches(string(raw))
	if len(batches) != 5 {
		t.Fatalf("expected 5 T-SQL procedure batches, got %d", len(batches))
	}

	expectedProcs := []string{
		"sp_ReserveInventory",
		"sp_DeductInventory",
		"sp_AdjustCustomerBalance",
		"sp_CreateOrderWithOutbox",
		"sp_CreateOrderAtomic",
	}
	for i, name := range expectedProcs {
		if !strings.Contains(batches[i], name) {
			t.Errorf("batch %d does not contain expected procedure %q", i, name)
		}
	}

	// Verify CRLF handling
	crlfScript := "SELECT 1;\r\nGO\r\nSELECT 2;\r\ngo\r\n"
	crlfBatches := splitTSQLBatches(crlfScript)
	if len(crlfBatches) != 2 {
		t.Fatalf("expected 2 batches from CRLF script, got %d", len(crlfBatches))
	}
}

func TestTDSRegistryInterfaceCompliance(t *testing.T) {
	var reg any = &tdsRegistry{}
	if _, ok := reg.(RepositoryRegistry); !ok {
		t.Fatal("tdsRegistry must implement RepositoryRegistry")
	}
	if _, ok := reg.(UnitOfWorkProvider); !ok {
		t.Fatal("tdsRegistry must implement UnitOfWorkProvider")
	}
	var invRepo any = &tdsInventoryRepo{}
	if _, ok := invRepo.(InventoryReturningRepository); !ok {
		t.Fatal("tdsInventoryRepo must implement InventoryReturningRepository")
	}
}

func TestRetryOnTDSConflict(t *testing.T) {
	if !isTDSRetryableConflict(mssql.Error{Number: 1205, Message: "concurrent update conflict"}) {
		t.Fatal("expected mssql error 1205 to be retryable")
	}
	if isTDSRetryableConflict(mssql.Error{Number: 50001, Message: "insufficient stock"}) {
		t.Fatal("expected mssql error 50001 not to be retryable")
	}

	attempts := 0
	err := retryOnTDSConflict(t.Context(), 4, func() error {
		attempts++
		if attempts < 3 {
			return mssql.Error{Number: 1205, Message: "conflict"}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("expected retryOnTDSConflict to succeed on 3rd attempt, got %v", err)
	}
	if attempts != 3 {
		t.Fatalf("expected 3 attempts, got %d", attempts)
	}

	nonRetryable := 0
	err = retryOnTDSConflict(t.Context(), 4, func() error {
		nonRetryable++
		return ErrInsufficientStock
	})
	if !errors.Is(err, ErrInsufficientStock) || nonRetryable != 1 {
		t.Fatalf("expected immediate stop on non-retryable error, got err=%v attempts=%d", err, nonRetryable)
	}
}

func TestRetryOnPGConflict(t *testing.T) {
	if !isPGRetryableConflict(&pgconn.PgError{Code: "40001"}) {
		t.Fatal("expected SQLSTATE 40001 to be retryable")
	}
	if !isPGRetryableConflict(&pgconn.PgError{Code: "40P01"}) {
		t.Fatal("expected SQLSTATE 40P01 to be retryable")
	}
	if isPGRetryableConflict(&pgconn.PgError{Code: "23505"}) {
		t.Fatal("expected SQLSTATE 23505 not to be retryable")
	}

	router := &pgRouter{}
	attempts := 0
	if err := router.retryOnConflict(context.Background(), func() error {
		attempts++
		if attempts < 3 {
			return &pgconn.PgError{Code: "40001"}
		}
		return nil
	}); err != nil {
		t.Fatalf("expected pgRouter.retryOnConflict to succeed on 3rd attempt, got %v", err)
	}
	if attempts != 3 {
		t.Fatalf("expected 3 attempts, got %d", attempts)
	}

	nonRetryable := 0
	err := router.retryOnConflict(context.Background(), func() error {
		nonRetryable++
		return ErrInsufficientStock
	})
	if !errors.Is(err, ErrInsufficientStock) || nonRetryable != 1 {
		t.Fatalf("expected immediate stop on non-retryable error, got err=%v attempts=%d", err, nonRetryable)
	}
}

func TestAtomicOrderExecutorInterfaceCompliance(t *testing.T) {
	var _ AtomicOrderExecutor = (*postgresRegistry)(nil)
	var _ AtomicOrderExecutor = (*tdsRegistry)(nil)
}

func TestPrepareAtomicOrderRequest(t *testing.T) {
	invalid := []AtomicOrderRequest{
		{Quantity: 0, UnitPrice: 100, TotalAmount: 100},
		{Quantity: 1, UnitPrice: 0, TotalAmount: 100},
		{Quantity: 1, UnitPrice: 100, TotalAmount: 0},
	}
	for i, tc := range invalid {
		if _, _, err := prepareAtomicOrderRequest(tc); !errors.Is(err, ErrInvalidJournal) {
			t.Fatalf("case %d: expected ErrInvalidJournal, got %v", i, err)
		}
	}

	whID, payload, err := prepareAtomicOrderRequest(AtomicOrderRequest{
		OrderID:     "ord_123",
		Quantity:    2,
		UnitPrice:   500,
		TotalAmount: 1000,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if whID != "wh_default" {
		t.Fatalf("expected default warehouse wh_default, got %q", whID)
	}
	if payload != `{"order_id":"ord_123"}` {
		t.Fatalf("expected default json payload, got %q", payload)
	}
}

func TestBuildMultiItemOutboxCTE(t *testing.T) {
	order := &Order{ID: "ord_1", CustomerID: "cust_1", TotalAmount: 14500, Status: "CONFIRMED", CreatedBy: "u1", UpdatedBy: "u1"}
	items := []*OrderItem{
		{ID: "oi_1", ItemID: "item_a", Quantity: 2, UnitPrice: 1000, CreatedBy: "u1", UpdatedBy: "u1"},
		{ID: "oi_2", ItemID: "item_b", Quantity: 5, UnitPrice: 2500, CreatedBy: "u2", UpdatedBy: "u3"},
	}
	outbox := &OutboxEvent{ID: "evt_1", AggregateType: "order", AggregateID: "ord_1", EventType: "order.created", Payload: []byte("{}"), Status: "PENDING", CreatedBy: "u1", UpdatedBy: "u1"}

	sqlText, args := buildMultiItemOutboxCTE(order, pgtype.Text{String: "idem_1", Valid: true}, items, outbox)
	if len(args) != 7+len(items)*6+9 {
		t.Fatalf("expected %d args, got %d", 7+len(items)*6+9, len(args))
	}
	for _, token := range []string{"($8, $1, $9, $10, $11, $12, $13),($14, $1, $15, $16, $17, $18, $19)", "VALUES ($20, $21, $22, $23, $24, $25, $26, $27, $28)"} {
		if !strings.Contains(sqlText, token) {
			t.Fatalf("expected multi-item CTE SQL to contain %q, got:\n%s", token, sqlText)
		}
	}
}

func TestLionSQLSPCreateOrderAtomicInvariants(t *testing.T) {
	raw, err := fs.ReadFile(lionsqlSPFS, "migrations/lionsql_sp/001_core_procedures.sql")
	if err != nil {
		t.Fatalf("failed to read core procedures: %v", err)
	}
	sqlText := string(raw)
	idx := strings.Index(sqlText, "CREATE OR ALTER PROCEDURE sp_CreateOrderAtomic")
	if idx < 0 {
		t.Fatal("sp_CreateOrderAtomic not found")
	}
	spBody := sqlText[idx:]
	for _, token := range []string{"BEGIN TRANSACTION;", "COMMIT TRANSACTION;", "ROLLBACK TRANSACTION;", "THROW 50001"} {
		if !strings.Contains(spBody, token) {
			t.Fatalf("sp_CreateOrderAtomic missing required transaction/rollback token %q", token)
		}
	}
	insPos := strings.Index(spBody, "INSERT INTO journal_lines")
	updPos := strings.Index(spBody, "UPDATE inventories")
	if insPos < 0 || updPos < 0 || updPos > insPos {
		t.Fatalf("expected UPDATE inventories before INSERT INTO journal_lines to minimize snapshot-isolation conflict window (upd=%d, ins=%d)", updPos, insPos)
	}
}
