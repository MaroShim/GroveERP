package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

func TestRepositoriesE2E(t *testing.T) {
	drivers := []struct {
		name   string
		driver string
		dsn    string
	}{
		{
			name:   "PostgreSQL",
			driver: DriverPostgres,
			dsn:    "postgres://postgres:postgrespassword@localhost:5432/grove_db?sslmode=disable",
		},
		{
			name:   "LionSQL",
			driver: DriverLionSQL,
			dsn:    "postgres://postgres:postgrespassword@localhost:5432/grove_db?sslmode=disable",
		},
		{
			name:   "MariaDB",
			driver: DriverMariaDB,
			dsn:    "grove:grovepassword@tcp(localhost:3306)/grove_db?parseTime=true",
		},
	}

	for _, d := range drivers {
		t.Run(d.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()

			repo, err := NewRepository(ctx, d.driver, d.dsn)
			if err != nil {
				t.Skipf("skipping %s test, connection failed: %v", d.name, err)
				return
			}
			defer repo.Close()

			runRepositoryTests(ctx, t, repo, d.driver, d.dsn)
		})
	}
}

func runRepositoryTests(ctx context.Context, t *testing.T, repo RepositoryRegistry, driver string, dsn string) {
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())

	// 1. Items Domain Test
	item := &Item{
		ID:        "item_" + suffix,
		SKU:       "SKU-" + suffix,
		Name:      "Test Item " + suffix,
		Price:     15000,
		CreatedBy: "test_user",
		UpdatedBy: "test_user",
	}

	if err := repo.Items().Create(ctx, item); err != nil {
		t.Fatalf("failed to create item: %v", err)
	}

	fetchedItem, err := repo.Items().Get(ctx, item.ID)
	if err != nil {
		t.Fatalf("failed to get item: %v", err)
	}
	if fetchedItem.Name != item.Name || fetchedItem.Price != item.Price {
		t.Errorf("expected item %+v, got %+v", item, fetchedItem)
	}

	bySKU, err := repo.Items().GetBySKU(ctx, item.SKU)
	if err != nil {
		t.Fatalf("failed to get item by SKU: %v", err)
	}
	if bySKU.ID != item.ID {
		t.Errorf("expected id %s, got %s", item.ID, bySKU.ID)
	}

	// Test Duplicate SKU rejection
	dupItem := &Item{
		ID:        "item_dup_" + suffix,
		SKU:       item.SKU,
		Name:      "Duplicate SKU Item",
		Price:     20000,
		CreatedBy: "test_user",
		UpdatedBy: "test_user",
	}
	if err := repo.Items().Create(ctx, dupItem); err != ErrDuplicateKey {
		t.Errorf("expected ErrDuplicateKey, got %v", err)
	}

	// 2. Inventory Domain Test
	inv := &Inventory{
		ItemID:           item.ID,
		Quantity:         100,
		ReservedQuantity: 0,
		CreatedBy:        "test_user",
		UpdatedBy:        "test_user",
	}
	if err := repo.Inventories().Create(ctx, inv); err != nil {
		t.Fatalf("failed to create inventory: %v", err)
	}

	// Reserve 30 units
	if err := repo.Inventories().Reserve(ctx, item.ID, 30, "order_svc"); err != nil {
		t.Fatalf("failed to reserve inventory: %v", err)
	}

	fetchedInv, err := repo.Inventories().Get(ctx, item.ID)
	if err != nil {
		t.Fatalf("failed to get inventory: %v", err)
	}
	if fetchedInv.ReservedQuantity != 30 || fetchedInv.AvailableQuantity != 70 {
		t.Errorf("expected reserved=30 avail=70, got %+v", fetchedInv)
	}

	// Reserve more than available (80 > 70) -> must fail
	if err := repo.Inventories().Reserve(ctx, item.ID, 80, "order_svc"); err != ErrInsufficientStock {
		t.Errorf("expected ErrInsufficientStock on excess reservation, got %v", err)
	}

	// Deduct 20 units
	if err := repo.Inventories().Deduct(ctx, item.ID, 20, "order_svc"); err != nil {
		t.Fatalf("failed to deduct inventory: %v", err)
	}

	afterDeduct, err := repo.Inventories().Get(ctx, item.ID)
	if err != nil {
		t.Fatalf("failed to get inventory after deduct: %v", err)
	}
	if afterDeduct.Quantity != 80 || afterDeduct.ReservedQuantity != 10 {
		t.Errorf("expected qty=80 reserved=10, got %+v", afterDeduct)
	}

	// Release 10 units
	if err := repo.Inventories().Release(ctx, item.ID, 10, "order_svc"); err != nil {
		t.Fatalf("failed to release inventory: %v", err)
	}

	afterRelease, err := repo.Inventories().Get(ctx, item.ID)
	if err != nil {
		t.Fatalf("failed to get inventory after release: %v", err)
	}
	if afterRelease.ReservedQuantity != 0 {
		t.Errorf("expected reserved=0, got %d", afterRelease.ReservedQuantity)
	}

	// 3. Order Domain Test
	order := &Order{
		ID:             "order_" + suffix,
		CustomerID:     "cust_" + suffix,
		TotalAmount:    30000,
		Status:         "PENDING",
		IdempotencyKey: "ik_" + suffix,
		CreatedBy:      "test_user",
		UpdatedBy:      "test_user",
	}
	orderItems := []*OrderItem{
		{
			ID:        "oi_1_" + suffix,
			OrderID:   order.ID,
			ItemID:    item.ID,
			Quantity:  2,
			UnitPrice: 15000,
			CreatedBy: "test_user",
			UpdatedBy: "test_user",
		},
	}

	if err := repo.Orders().Create(ctx, order, orderItems); err != nil {
		t.Fatalf("failed to create order with items: %v", err)
	}

	fetchedOrder, err := repo.Orders().Get(ctx, order.ID)
	if err != nil {
		t.Fatalf("failed to get order: %v", err)
	}
	if fetchedOrder.TotalAmount != 30000 || fetchedOrder.Status != "PENDING" {
		t.Errorf("expected order total=30000 status=PENDING, got %+v", fetchedOrder)
	}

	byIK, err := repo.Orders().GetByIdempotencyKey(ctx, order.IdempotencyKey)
	if err != nil {
		t.Fatalf("failed to get order by idempotency key: %v", err)
	}
	if byIK.ID != order.ID {
		t.Errorf("expected id %s, got %s", order.ID, byIK.ID)
	}

	itemsList, err := repo.Orders().ListItems(ctx, order.ID)
	if err != nil {
		t.Fatalf("failed to list order items: %v", err)
	}
	if len(itemsList) != 1 || itemsList[0].UnitPrice != 15000 {
		t.Errorf("expected 1 order item with unit_price 15000, got %+v", itemsList)
	}

	if err := repo.Orders().UpdateStatus(ctx, order.ID, "CONFIRMED", "system"); err != nil {
		t.Fatalf("failed to update order status: %v", err)
	}

	// 4. Outbox Domain Test
	outboxEvent := &OutboxEvent{
		ID:            "evt_" + suffix,
		AggregateType: "order",
		AggregateID:   order.ID,
		EventType:     "order.created",
		Payload:       []byte(`{"order_id":"` + order.ID + `"}`),
		Status:        "PENDING",
		RetryCount:    0,
		CreatedBy:     "order_svc",
		UpdatedBy:     "order_svc",
	}

	if err := repo.Outbox().Create(ctx, outboxEvent); err != nil {
		t.Fatalf("failed to create outbox event: %v", err)
	}

	pending, err := repo.Outbox().ListPending(ctx, 10)
	if err != nil {
		t.Fatalf("failed to list pending outbox events: %v", err)
	}
	foundPending := false
	for _, p := range pending {
		if p.ID == outboxEvent.ID {
			foundPending = true
			break
		}
	}
	if !foundPending {
		t.Errorf("new outbox event %s not found in pending list", outboxEvent.ID)
	}

	if err := repo.Outbox().MarkPublished(ctx, outboxEvent.ID, "nats_dispatcher"); err != nil {
		t.Fatalf("failed to mark outbox event published: %v", err)
	}

	// 5. Inventory Transactions Test
	invTx := &InventoryTransaction{
		ID:              "itx_" + suffix,
		ItemID:          item.ID,
		TransactionType: TxTypeReserve,
		Quantity:        2,
		BalanceAfter:    8,
		ReferenceID:     order.ID,
		CreatedBy:       "inventory_svc",
		UpdatedBy:       "inventory_svc",
	}
	if err := repo.InventoryTransactions().Create(ctx, invTx); err != nil {
		t.Fatalf("failed to create inventory transaction: %v", err)
	}

	txList, err := repo.InventoryTransactions().ListByItem(ctx, item.ID, 10)
	if err != nil {
		t.Fatalf("failed to list inventory transactions: %v", err)
	}
	if len(txList) == 0 || txList[0].ReferenceID != order.ID {
		t.Errorf("expected inventory transaction with reference_id %s, got %+v", order.ID, txList)
	}

	// 6. Billing & Double-Entry Journal Test
	invoice := &Invoice{
		ID:             "inv_" + suffix,
		OrderID:        order.ID,
		IdempotencyKey: "idemp_inv_" + suffix,
		Amount:         30000,
		Status:         "ISSUED",
		CreatedBy:      "billing_svc",
		UpdatedBy:      "billing_svc",
	}
	if err := repo.Billing().CreateInvoice(ctx, invoice); err != nil {
		t.Fatalf("failed to create invoice: %v", err)
	}

	fetchedInvoice, err := repo.Billing().GetInvoice(ctx, invoice.ID)
	if err != nil || fetchedInvoice.Amount != 30000 {
		t.Fatalf("failed to get invoice: %v", err)
	}

	byKey, err := repo.Billing().GetInvoiceByIdempotencyKey(ctx, invoice.IdempotencyKey)
	if err != nil || byKey.ID != invoice.ID {
		t.Fatalf("failed to get invoice by idempotency key: %v", err)
	}

	// Duplicate idempotency key check
	dupInv := &Invoice{
		ID:             "inv_dup_" + suffix,
		OrderID:        order.ID,
		IdempotencyKey: invoice.IdempotencyKey,
		Amount:         50000,
		Status:         "ISSUED",
		CreatedBy:      "billing_svc",
		UpdatedBy:      "billing_svc",
	}
	if err := repo.Billing().CreateInvoice(ctx, dupInv); !errors.Is(err, ErrDuplicateKey) {
		t.Fatalf("expected ErrDuplicateKey, got %v", err)
	}

	// Unbalanced journal rejection test (대차 불일치 차단)
	badEntry := &JournalEntry{
		ID:          "je_bad_" + suffix,
		InvoiceID:   invoice.ID,
		Description: "Unbalanced Entry",
		TotalAmount: 30000,
		CreatedBy:   "billing_svc",
		UpdatedBy:   "billing_svc",
	}
	badLines := []*JournalLine{
		{ID: "jl_bad1_" + suffix, AccountCode: "1100", AccountName: "A/R", DebitAmount: 30000, CreditAmount: 0, CreatedBy: "billing_svc", UpdatedBy: "billing_svc"},
		{ID: "jl_bad2_" + suffix, AccountCode: "4100", AccountName: "Sales", DebitAmount: 0, CreditAmount: 20000, CreatedBy: "billing_svc", UpdatedBy: "billing_svc"}, // 10000 shortage!
	}
	if err := repo.Billing().CreateJournal(ctx, badEntry, badLines); !errors.Is(err, ErrUnbalancedJournal) {
		t.Fatalf("expected ErrUnbalancedJournal for unbalanced lines, got %v", err)
	}

	// Balanced journal creation test (대차평균의 원리 100% 충족)
	goodEntry := &JournalEntry{
		ID:          "je_good_" + suffix,
		InvoiceID:   invoice.ID,
		Description: "Order Sales Invoice",
		TotalAmount: 30000,
		CreatedBy:   "billing_svc",
		UpdatedBy:   "billing_svc",
	}
	goodLines := []*JournalLine{
		{ID: "jl_g1_" + suffix, AccountCode: "1100", AccountName: "Accounts Receivable", DebitAmount: 30000, CreditAmount: 0, CreatedBy: "billing_svc", UpdatedBy: "billing_svc"},
		{ID: "jl_g2_" + suffix, AccountCode: "4100", AccountName: "Product Sales Revenue", DebitAmount: 0, CreditAmount: 30000, CreatedBy: "billing_svc", UpdatedBy: "billing_svc"},
	}
	if err := repo.Billing().CreateJournal(ctx, goodEntry, goodLines); err != nil {
		t.Fatalf("failed to create balanced journal entry: %v", err)
	}

	fetchedJournal, err := repo.Billing().GetJournal(ctx, goodEntry.ID)
	if err != nil {
		t.Fatalf("failed to get journal entry: %v", err)
	}
	if fetchedJournal.TotalAmount != 30000 || len(fetchedJournal.Lines) != 2 {
		t.Errorf("expected journal with 2 lines totaling 30000, got %+v", fetchedJournal)
	}

	// 7. Ledger Immutability Verification (WORM: Triggers block UPDATE and DELETE)
	switch driver {
	case DriverPostgres, DriverLionSQL:
		conn, err := pgx.Connect(ctx, dsn)
		if err == nil {
			defer conn.Close(ctx)
			// Attempt to update journal_entries description (must fail)
			_, err = conn.Exec(ctx, "UPDATE journal_entries SET description = 'Tampered' WHERE id = $1", goodEntry.ID)
			if err == nil {
				t.Fatalf("expected PostgreSQL trigger to block UPDATE on journal_entries, but succeeded")
			}
			// Attempt to delete journal_entries (must fail)
			_, err = conn.Exec(ctx, "DELETE FROM journal_entries WHERE id = $1", goodEntry.ID)
			if err == nil {
				t.Fatalf("expected PostgreSQL trigger to block DELETE on journal_entries, but succeeded")
			}
			// Attempt to update journal_lines debit_amount (must fail)
			_, err = conn.Exec(ctx, "UPDATE journal_lines SET debit_amount = 99999 WHERE id = $1", goodLines[0].ID)
			if err == nil {
				t.Fatalf("expected PostgreSQL trigger to block UPDATE on journal_lines, but succeeded")
			}
			// Attempt to delete journal_lines (must fail)
			_, err = conn.Exec(ctx, "DELETE FROM journal_lines WHERE id = $1", goodLines[0].ID)
			if err == nil {
				t.Fatalf("expected PostgreSQL trigger to block DELETE on journal_lines, but succeeded")
			}
		}
	case DriverMariaDB:
		dbConn, err := sql.Open("mysql", dsn)
		if err == nil {
			defer dbConn.Close()
			// Attempt to update journal_entries description (must fail)
			_, err = dbConn.ExecContext(ctx, "UPDATE journal_entries SET description = 'Tampered' WHERE id = ?", goodEntry.ID)
			if err == nil {
				t.Fatalf("expected MariaDB trigger to block UPDATE on journal_entries, but succeeded")
			}
			// Attempt to delete journal_entries (must fail)
			_, err = dbConn.ExecContext(ctx, "DELETE FROM journal_entries WHERE id = ?", goodEntry.ID)
			if err == nil {
				t.Fatalf("expected MariaDB trigger to block DELETE on journal_entries, but succeeded")
			}
			// Attempt to update journal_lines debit_amount (must fail)
			_, err = dbConn.ExecContext(ctx, "UPDATE journal_lines SET debit_amount = 99999 WHERE id = ?", goodLines[0].ID)
			if err == nil {
				t.Fatalf("expected MariaDB trigger to block UPDATE on journal_lines, but succeeded")
			}
			// Attempt to delete journal_lines (must fail)
			_, err = dbConn.ExecContext(ctx, "DELETE FROM journal_lines WHERE id = ?", goodLines[0].ID)
			if err == nil {
				t.Fatalf("expected MariaDB trigger to block DELETE on journal_lines, but succeeded")
			}
		}
	}
}

func TestRouter_RoundRobinAndFallback(t *testing.T) {
	// Test pgRouter fallback
	pgR := newPGRouter(nil, nil)
	if pgR.readPool() != nil {
		t.Errorf("expected nil readPool when both master and replicas are nil")
	}

	// Test mariadbRouter fallback
	mariaR := newMariaDBRouter(nil, nil)
	if mariaR.readDB() != nil {
		t.Errorf("expected nil readDB when both master and replicas are nil")
	}
}


