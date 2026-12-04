-- LionSQL T-SQL Stored Procedures for High-Throughput Data Plane (TDS 1433)
-- Idempotent bootstrap via CREATE OR ALTER PROCEDURE

CREATE OR ALTER PROCEDURE sp_ReserveInventory (
    @item_id VARCHAR(64),
    @qty INT,
    @warehouse_id VARCHAR(64),
    @tx_id VARCHAR(64),
    @updated_by VARCHAR(64)
)
AS
BEGIN
    SET NOCOUNT ON;

    UPDATE inventories
    SET reserved_quantity = reserved_quantity + @qty,
        updated_by = @updated_by,
        updated_at = CURRENT_TIMESTAMP
    OUTPUT inserted.item_id, inserted.warehouse_id, inserted.quantity,
           inserted.reserved_quantity, inserted.safety_stock_threshold,
           inserted.created_at, inserted.created_by, inserted.updated_at, inserted.updated_by
    WHERE item_id = @item_id
      AND (quantity - reserved_quantity) >= @qty;

    IF @@ROWCOUNT > 0
    BEGIN
        INSERT INTO inventory_transactions (
            id, item_id, warehouse_id, transaction_type, quantity, balance_after, reference_id, created_by, updated_by
        )
        VALUES (
            @tx_id, @item_id, @warehouse_id, 'RESERVE', @qty, 0, @updated_by, @updated_by, @updated_by
        );
    END;
END;
GO

CREATE OR ALTER PROCEDURE sp_DeductInventory (
    @item_id VARCHAR(64),
    @qty INT,
    @updated_by VARCHAR(64)
)
AS
BEGIN
    SET NOCOUNT ON;

    UPDATE inventories
    SET quantity = quantity - @qty,
        reserved_quantity = reserved_quantity - @qty,
        updated_by = @updated_by,
        updated_at = CURRENT_TIMESTAMP
    OUTPUT inserted.item_id, inserted.warehouse_id, inserted.quantity,
           inserted.reserved_quantity, inserted.safety_stock_threshold,
           inserted.created_at, inserted.created_by, inserted.updated_at, inserted.updated_by
    WHERE item_id = @item_id
      AND quantity >= @qty
      AND reserved_quantity >= @qty;

    IF @@ROWCOUNT = 0
    BEGIN
        THROW 50001, 'insufficient inventory stock', 1;
    END;
END;
GO

CREATE OR ALTER PROCEDURE sp_AdjustCustomerBalance (
    @customer_id VARCHAR(64),
    @delta BIGINT,
    @updated_by VARCHAR(64)
)
AS
BEGIN
    SET NOCOUNT ON;

    UPDATE customers
    SET outstanding_balance = outstanding_balance + @delta,
        updated_by = @updated_by,
        updated_at = CURRENT_TIMESTAMP
    OUTPUT inserted.id, inserted.credit_limit, inserted.outstanding_balance
    WHERE id = @customer_id
      AND (@delta <= 0 OR (outstanding_balance + @delta) <= credit_limit);

    IF @@ROWCOUNT = 0
    BEGIN
        THROW 50002, 'credit limit exceeded', 1;
    END;
END;
GO

CREATE OR ALTER PROCEDURE sp_CreateOrderWithOutbox (
    @order_id VARCHAR(64),
    @customer_id VARCHAR(64),
    @total_amount BIGINT,
    @status VARCHAR(32),
    @idempotency_key VARCHAR(128),
    @created_by VARCHAR(64),
    @evt_id VARCHAR(64),
    @aggregate_type VARCHAR(64),
    @event_type VARCHAR(64),
    @payload NVARCHAR(MAX),
    @order_item_id VARCHAR(64) = NULL,
    @item_id VARCHAR(64) = NULL,
    @qty INT = 0,
    @unit_price BIGINT = 0
)
AS
BEGIN
    SET NOCOUNT ON;

    INSERT INTO orders (
        id, customer_id, total_amount, status, idempotency_key, created_by, updated_by
    )
    VALUES (
        @order_id, @customer_id, @total_amount, @status, @idempotency_key, @created_by, @created_by
    );

    IF @order_item_id IS NOT NULL AND @order_item_id <> ''
    BEGIN
        INSERT INTO order_items (
            id, order_id, item_id, quantity, unit_price, created_by, updated_by
        )
        VALUES (
            @order_item_id, @order_id, @item_id, @qty, @unit_price, @created_by, @created_by
        );
    END;

    INSERT INTO outbox_events (
        id, aggregate_type, aggregate_id, event_type, payload, status, retry_count, created_by, updated_by
    )
    VALUES (
        @evt_id, @aggregate_type, @order_id, @event_type, @payload, 'PENDING', 0, @created_by, @created_by
    );
END;
GO

CREATE OR ALTER PROCEDURE sp_CreateOrderAtomic (
    @item_id VARCHAR(64),
    @qty INT,
    @warehouse_id VARCHAR(64),
    @inv_tx_id VARCHAR(64),
    @order_id VARCHAR(64),
    @order_item_id VARCHAR(64),
    @customer_id VARCHAR(64),
    @unit_price BIGINT,
    @total_amount BIGINT,
    @idempotency_key VARCHAR(128),
    @evt_id VARCHAR(64),
    @payload NVARCHAR(MAX),
    @invoice_id VARCHAR(64),
    @journal_id VARCHAR(64),
    @debit_line_id VARCHAR(64),
    @credit_line_id VARCHAR(64),
    @operator VARCHAR(64)
)
AS
BEGIN
    SET NOCOUNT ON;
    SET XACT_ABORT ON;

    BEGIN TRANSACTION;
        -- 1. Order header, order line, and outbox event (append-only inserts first)
        INSERT INTO orders (
            id, customer_id, total_amount, status, idempotency_key, created_by, updated_by
        )
        VALUES (
            @order_id, @customer_id, @total_amount, 'CONFIRMED', @idempotency_key, @operator, @operator
        );

        INSERT INTO order_items (
            id, order_id, item_id, quantity, unit_price, created_by, updated_by
        )
        VALUES (
            @order_item_id, @order_id, @item_id, @qty, @unit_price, @operator, @operator
        );

        INSERT INTO outbox_events (
            id, aggregate_type, aggregate_id, event_type, payload, status, retry_count, created_by, updated_by
        )
        VALUES (
            @evt_id, 'order', @order_id, 'order.created', @payload, 'PENDING', 0, @operator, @operator
        );

        -- 2. Invoice & balanced double-entry journal (Dr. 1100 AR / Cr. 4001 Sales)
        INSERT INTO invoices (
            id, order_id, idempotency_key, amount, status, created_by, updated_by
        )
        VALUES (
            @invoice_id, @order_id, @invoice_id, @total_amount, 'ISSUED', @operator, @operator
        );

        INSERT INTO journal_entries (
            id, invoice_id, description, total_amount, created_by, updated_by
        )
        VALUES (
            @journal_id, @invoice_id, @order_id, @total_amount, @operator, @operator
        );

        INSERT INTO journal_lines (
            id, journal_entry_id, account_code, account_name, debit_amount, credit_amount, created_by, updated_by
        )
        VALUES
            (@debit_line_id, @journal_id, '1100', 'Accounts Receivable', @total_amount, 0, @operator, @operator),
            (@credit_line_id, @journal_id, '4001', 'Product Sales', 0, @total_amount, @operator, @operator);

        -- 3. Immutable inventory transaction log
        INSERT INTO inventory_transactions (
            id, item_id, warehouse_id, transaction_type, quantity, balance_after, reference_id, created_by, updated_by
        )
        VALUES (
            @inv_tx_id, @item_id, @warehouse_id, 'RESERVE', @qty, 0, @order_id, @operator, @operator
        );

        -- 4. High-contention conditional inventory reservation last to minimize hot-row hold window
        UPDATE inventories
        SET reserved_quantity = reserved_quantity + @qty,
            updated_by = @operator,
            updated_at = CURRENT_TIMESTAMP
        OUTPUT inserted.item_id, inserted.warehouse_id, inserted.quantity,
               inserted.reserved_quantity, inserted.safety_stock_threshold
        WHERE item_id = @item_id
          AND (quantity - reserved_quantity) >= @qty;

    IF @@ROWCOUNT = 0
    BEGIN
        ROLLBACK TRANSACTION;
        THROW 50001, 'insufficient inventory stock', 1;
    END;

    COMMIT TRANSACTION;
END;
GO
