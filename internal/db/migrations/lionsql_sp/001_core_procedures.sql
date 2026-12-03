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

    IF @@ROWCOUNT = 0
    BEGIN
        THROW 50001, 'insufficient inventory stock', 1;
    END;

    INSERT INTO inventory_transactions (
        id, item_id, warehouse_id, transaction_type, quantity, balance_after, reference_id, created_by, updated_by
    )
    VALUES (
        @tx_id, @item_id, @warehouse_id, 'RESERVE', @qty, 0, @updated_by, @updated_by, @updated_by
    );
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
    @payload NVARCHAR(MAX)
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

    INSERT INTO outbox_events (
        id, aggregate_type, aggregate_id, event_type, payload, status, retry_count, created_by, updated_by
    )
    VALUES (
        @evt_id, @aggregate_type, @order_id, @event_type, @payload, 'PENDING', 0, @created_by, @created_by
    );
END;
GO
