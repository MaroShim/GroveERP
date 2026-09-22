# Grove Database Schema & Data Dictionary

This document details the core relational database entities, primary key conventions, audit trail standards, and indexing strategies implemented in PostgreSQL and MariaDB.

---

## 1. Schema Design Conventions

Following **Rule 2 (RDBMS SSOT)**, **Rule 10 (Production Skeletons)**, and **Rule 13 (Monotonic ULID)**:
1. **Primary Key Standard**: Every entity uses a 26-character lexicographically sortable monotonic ULID prefixed with its domain moniker (e.g. `ord_`, `inv_`, `evt_`, `je_`, `jl_`).
2. **Audit Trail Standard**: Every mutating business table mandates 4 canonical audit fields:
   - `created_at` (TIMESTAMP WITH TIME ZONE)
   - `created_by` (VARCHAR(128))
   - `updated_at` (TIMESTAMP WITH TIME ZONE)
   - `updated_by` (VARCHAR(128))
3. **Monetary Precision**: All monetary values are represented as integer amounts in the minimum currency unit (e.g. KRW integer, USD cents `BIGINT`) to prevent IEEE-754 floating-point rounding errors.

---

## 2. Table Definitions

### 2.1. Products (`products`)
Stores the master product catalog.

| Column | Data Type | Constraints | Description |
|---|---|---|---|
| `id` | `VARCHAR(32)` | `PRIMARY KEY` | Product ULID (`prod_...`) |
| `sku` | `VARCHAR(64)` | `NOT NULL, UNIQUE` | Stock Keeping Unit code |
| `name` | `VARCHAR(255)` | `NOT NULL` | Product display name |
| `description` | `TEXT` | `NULL` | Extended product description |
| `price` | `BIGINT` | `NOT NULL, CHECK (price >= 0)` | Unit sales price |
| `currency` | `VARCHAR(3)` | `NOT NULL DEFAULT 'KRW'` | ISO 4217 3-letter currency |
| `is_active` | `BOOLEAN` | `NOT NULL DEFAULT true` | Active catalog status flag |
| `created_at` | `TIMESTAMPTZ` | `NOT NULL DEFAULT NOW()` | Creation timestamp |
| `created_by` | `VARCHAR(128)` | `NOT NULL` | Creator operator identifier |
| `updated_at` | `TIMESTAMPTZ` | `NOT NULL DEFAULT NOW()` | Last update timestamp |
| `updated_by` | `VARCHAR(128)` | `NOT NULL` | Updator operator identifier |

*Indexes*:
- `idx_products_sku` (UNIQUE on `sku`)
- `idx_products_active` (`is_active, created_at DESC`)

---

### 2.2. Orders (`orders`)
Records customer order headers created via the checkout backbone flow.

| Column | Data Type | Constraints | Description |
|---|---|---|---|
| `id` | `VARCHAR(32)` | `PRIMARY KEY` | Order ULID (`ord_...`) |
| `customer_id` | `VARCHAR(64)` | `NOT NULL` | Customer / Account reference |
| `status` | `VARCHAR(32)` | `NOT NULL` | Order status (`CREATED`, `FULFILLED`, `CANCELLED`) |
| `total_amount` | `BIGINT` | `NOT NULL, CHECK (total_amount >= 0)` | Sum of order item totals |
| `currency` | `VARCHAR(3)` | `NOT NULL DEFAULT 'KRW'` | Order currency |
| `idempotency_key` | `VARCHAR(128)` | `NULL, UNIQUE` | Deduplication key |
| `created_at` | `TIMESTAMPTZ` | `NOT NULL DEFAULT NOW()` | Creation timestamp |
| `created_by` | `VARCHAR(128)` | `NOT NULL` | Order placer identifier |
| `updated_at` | `TIMESTAMPTZ` | `NOT NULL DEFAULT NOW()` | Last status change timestamp |
| `updated_by` | `VARCHAR(128)` | `NOT NULL` | Status modifier identifier |

*Indexes*:
- `idx_orders_customer` (`customer_id, created_at DESC`)
- `idx_orders_status` (`status, created_at DESC`)
- `idx_orders_idempotency` (UNIQUE on `idempotency_key` WHERE `idempotency_key IS NOT NULL`)

---

### 2.3. Order Items (`order_items`)
Line items associated with an order.

| Column | Data Type | Constraints | Description |
|---|---|---|---|
| `id` | `VARCHAR(32)` | `PRIMARY KEY` | Order item ULID (`oit_...`) |
| `order_id` | `VARCHAR(32)` | `NOT NULL, REFERENCES orders(id)` | Parent order foreign key |
| `item_id` | `VARCHAR(32)` | `NOT NULL` | Product ID reference |
| `quantity` | `INT` | `NOT NULL, CHECK (quantity > 0)` | Ordered quantity |
| `unit_price` | `BIGINT` | `NOT NULL, CHECK (unit_price >= 0)` | Locked purchase price |
| `subtotal` | `BIGINT` | `NOT NULL, CHECK (subtotal >= 0)` | Calculated `quantity * unit_price` |

*Indexes*:
- `idx_order_items_order_id` (`order_id`)

---

### 2.4. Transactional Outbox Events (`outbox_events`)
Guarantees at-least-once asynchronous event publishing to NATS JetStream within single atomic database transactions.

| Column | Data Type | Constraints | Description |
|---|---|---|---|
| `id` | `VARCHAR(32)` | `PRIMARY KEY` | Event ULID (`evt_...`) |
| `aggregate_type` | `VARCHAR(64)` | `NOT NULL` | Domain entity type (`order`, `inventory`) |
| `aggregate_id` | `VARCHAR(64)` | `NOT NULL` | Identifier of aggregate root (`ord_...`) |
| `event_type` | `VARCHAR(64)` | `NOT NULL` | Event moniker (`order.created`) |
| `payload` | `JSONB / TEXT` | `NOT NULL` | Serialized JSON event body |
| `status` | `VARCHAR(32)` | `NOT NULL DEFAULT 'PENDING'` | State (`PENDING`, `PUBLISHED`, `FAILED`) |
| `retry_count` | `INT` | `NOT NULL DEFAULT 0` | Dispatch attempt counter |
| `created_at` | `TIMESTAMPTZ` | `NOT NULL DEFAULT NOW()` | Commit timestamp |
| `published_at` | `TIMESTAMPTZ` | `NULL` | Dispatch acknowledgement timestamp |

*Indexes*:
- `idx_outbox_pending` (`status, created_at ASC` WHERE `status = 'PENDING'`)

---

### 2.5. Inventory Transactions (`inventory_transactions`)
Immutable audit ledger of all inventory movements (reservations, releases, deductions, restocks).

| Column | Data Type | Constraints | Description |
|---|---|---|---|
| `id` | `VARCHAR(32)` | `PRIMARY KEY` | Transaction ULID (`itx_...`) |
| `item_id` | `VARCHAR(64)` | `NOT NULL` | Item or SKU reference |
| `type` | `VARCHAR(32)` | `NOT NULL` | Movement type (`RESERVE`, `RELEASE`, `DEDUCT`, `RESTOCK`) |
| `quantity` | `INT` | `NOT NULL` | Signed quantity delta |
| `reference_id` | `VARCHAR(64)` | `NULL` | Related order or shipment reference |
| `operator` | `VARCHAR(128)` | `NOT NULL` | Worker or user triggering transaction |
| `created_at` | `TIMESTAMPTZ` | `NOT NULL DEFAULT NOW()` | Movement timestamp |

---

### 2.6. Double-Entry Accounting Ledger (`journal_entries` & `journal_lines`)
Maintains GAAP-compliant balanced double-entry accounting records automatically generated upon order fulfillment.

#### Journal Entries (`journal_entries`)
| Column | Data Type | Constraints | Description |
|---|---|---|---|
| `id` | `VARCHAR(32)` | `PRIMARY KEY` | Entry ULID (`je_...`) |
| `reference_type`| `VARCHAR(64)` | `NOT NULL` | Origin (`order`, `invoice`, `manual`) |
| `reference_id` | `VARCHAR(64)` | `NOT NULL` | Foreign source identifier (`ord_...`) |
| `description` | `VARCHAR(255)` | `NOT NULL` | Accounting memo |
| `status` | `VARCHAR(32)` | `NOT NULL DEFAULT 'POSTED'` | Ledger status (`POSTED`, `VOID`) |
| `created_at` | `TIMESTAMPTZ` | `NOT NULL DEFAULT NOW()` | Booking timestamp |

#### Journal Lines (`journal_lines`)
| Column | Data Type | Constraints | Description |
|---|---|---|---|
| `id` | `VARCHAR(32)` | `PRIMARY KEY` | Line ULID (`jl_...`) |
| `entry_id` | `VARCHAR(32)` | `NOT NULL, REFERENCES journal_entries(id)` | Parent entry foreign key |
| `account_code` | `VARCHAR(32)` | `NOT NULL` | Chart of Accounts code (e.g. `1100` Cash, `4100` Sales) |
| `debit_amount` | `BIGINT` | `NOT NULL DEFAULT 0` | Debit balance |
| `credit_amount`| `BIGINT` | `NOT NULL DEFAULT 0` | Credit balance |
| `currency` | `VARCHAR(3)` | `NOT NULL DEFAULT 'KRW'` | Line currency |

*Balance Invariant*:
$$\sum \text{debit\_amount} = \sum \text{credit\_amount}$$
Verified upon insertion for every posted journal entry.
