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

### 2.5. Current Inventories (`inventories`)
Tracks real-time physical and reserved stock levels across designated warehouses.

| Column | Data Type | Constraints | Description |
|---|---|---|---|
| `item_id` | `VARCHAR(64)` | `PRIMARY KEY` | Product / Item identifier |
| `warehouse_id` | `VARCHAR(64)` | `NOT NULL DEFAULT 'wh_default'` | Assigned warehouse facility |
| `quantity` | `INT` | `NOT NULL, CHECK (quantity >= 0)` | Total physical on-hand stock |
| `reserved_quantity` | `INT` | `NOT NULL, CHECK (reserved_quantity >= 0 AND reserved_quantity <= quantity)` | Locked stock for active orders |
| `safety_stock_threshold` | `INT` | `NOT NULL DEFAULT 10` | Low-stock warning threshold |
| `created_at` | `TIMESTAMPTZ` | `NOT NULL DEFAULT CURRENT_TIMESTAMP` | Initial registration timestamp |
| `created_by` | `VARCHAR(64)` | `NOT NULL DEFAULT 'system'` | Creator identifier |
| `updated_at` | `TIMESTAMPTZ` | `NOT NULL DEFAULT CURRENT_TIMESTAMP` | Last balance modification |
| `updated_by` | `VARCHAR(64)` | `NOT NULL DEFAULT 'system'` | Updator identifier |

*Indexes*:
- `idx_inventories_warehouse` (`warehouse_id`)

---

### 2.6. Inventory Transactions (`inventory_transactions`)
Immutable audit ledger of all inventory movements (reservations, releases, deductions, restocks).

| Column | Data Type | Constraints | Description |
|---|---|---|---|
| `id` | `VARCHAR(32)` | `PRIMARY KEY` | Transaction ULID (`itx_...`) |
| `item_id` | `VARCHAR(64)` | `NOT NULL` | Item or SKU reference |
| `warehouse_id` | `VARCHAR(64)` | `NOT NULL DEFAULT 'wh_default'` | Storage warehouse reference |
| `type` | `VARCHAR(32)` | `NOT NULL` | Movement type (`RESERVE`, `RELEASE`, `DEDUCT`, `RESTOCK`) |
| `quantity` | `INT` | `NOT NULL` | Signed quantity delta |
| `reference_id` | `VARCHAR(64)` | `NULL` | Related order or shipment reference |
| `operator` | `VARCHAR(128)` | `NOT NULL` | Worker or user triggering transaction |
| `created_at` | `TIMESTAMPTZ` | `NOT NULL DEFAULT NOW()` | Movement timestamp |

*Indexes*:
- `idx_inv_tx_warehouse` (`warehouse_id`)

---

### 2.7. Double-Entry Accounting Ledger (`journal_entries` & `journal_lines`)
Maintains GAAP-compliant balanced double-entry accounting records automatically generated upon order fulfillment.

#### Journal Entries (`journal_entries`)
| Column | Data Type | Constraints | Description |
|---|---|---|---|
| `id` | `VARCHAR(32)` | `PRIMARY KEY` | Entry ULID (`je_...`) |
| `reference_type`| `VARCHAR(64)` | `NOT NULL` | Origin (`order`, `invoice`, `receipt`, `payment`, `expense`, `manual`) |
| `reference_id` | `VARCHAR(64)` | `NOT NULL` | Foreign source identifier (`ord_...`, `exp_...`) |
| `description` | `VARCHAR(255)` | `NOT NULL` | Accounting memo |
| `status` | `VARCHAR(32)` | `NOT NULL DEFAULT 'POSTED'` | Ledger status (`POSTED`, `VOID`) |
| `created_at` | `TIMESTAMPTZ` | `NOT NULL DEFAULT NOW()` | Booking timestamp |

#### Journal Lines (`journal_lines`)
| Column | Data Type | Constraints | Description |
|---|---|---|---|
| `id` | `VARCHAR(32)` | `PRIMARY KEY` | Line ULID (`jl_...`) |
| `entry_id` | `VARCHAR(32)` | `NOT NULL, REFERENCES journal_entries(id)` | Parent entry foreign key |
| `account_code` | `VARCHAR(32)` | `NOT NULL` | Chart of Accounts code (e.g. `1001`, `1100`, `2100`, `4001`) |
| `debit_amount` | `BIGINT` | `NOT NULL DEFAULT 0` | Debit balance |
| `credit_amount`| `BIGINT` | `NOT NULL DEFAULT 0` | Credit balance |
| `currency` | `VARCHAR(3)` | `NOT NULL DEFAULT 'KRW'` | Line currency |

*Balance Invariant*:
$$\sum \text{debit\_amount} = \sum \text{credit\_amount}$$
Verified upon insertion for every posted journal entry.

---

### 2.8. B2B Customers (`customers`)
Master register for B2B corporate customers, credit limits, and credit exposure tracking.

| Column | Data Type | Constraints | Description |
|---|---|---|---|
| `id` | `VARCHAR(32)` | `PRIMARY KEY` | Customer ULID (`cust_...`) |
| `name` | `VARCHAR(255)` | `NOT NULL` | Corporate legal entity name |
| `tax_id` | `VARCHAR(64)` | `UNIQUE NOT NULL` | Business registration tax number |
| `tier` | `VARCHAR(32)` | `NOT NULL DEFAULT 'STANDARD'` | Credit tier (`STANDARD`, `VIP`, `ENTERPRISE`) |
| `status` | `VARCHAR(32)` | `NOT NULL DEFAULT 'ACTIVE'` | Status (`ACTIVE`, `SUSPENDED`, `INACTIVE`) |
| `credit_limit` | `BIGINT` | `NOT NULL DEFAULT 0` | Approved credit line in KRW |
| `outstanding_balance` | `BIGINT` | `NOT NULL DEFAULT 0` | Current unpaid accounts receivable balance |
| `payment_terms` | `VARCHAR(32)` | `NOT NULL DEFAULT 'NET30'` | Invoicing terms (`NET15`, `NET30`, `NET60`, `IMMEDIATE`) |
| `contact_email` | `VARCHAR(255)` | `NOT NULL DEFAULT ''` | Primary billing contact email |
| `contact_phone` | `VARCHAR(64)` | `NOT NULL DEFAULT ''` | Primary corporate contact phone |
| `created_at` | `TIMESTAMPTZ` | `NOT NULL DEFAULT CURRENT_TIMESTAMP` | Onboarding timestamp |
| `created_by` | `VARCHAR(64)` | `NOT NULL DEFAULT 'system'` | Creator user/service |
| `updated_at` | `TIMESTAMPTZ` | `NOT NULL DEFAULT CURRENT_TIMESTAMP` | Last profile update timestamp |
| `updated_by` | `VARCHAR(64)` | `NOT NULL DEFAULT 'system'` | Modifier user/service |

*Indexes*:
- `idx_customers_status` (`status`)
- `idx_customers_tier` (`tier`)

---

### 2.9. Warehouses & Storage Facilities (`warehouses`)
Defines physical and virtual storage nodes for logistics and multi-warehouse fulfillment.

| Column | Data Type | Constraints | Description |
|---|---|---|---|
| `id` | `VARCHAR(64)` | `PRIMARY KEY` | Warehouse ULID (`wh_...`) |
| `code` | `VARCHAR(64)` | `UNIQUE NOT NULL` | Unique facility code (`WH-MAIN`, `WH-BUSAN`) |
| `name` | `VARCHAR(255)` | `NOT NULL` | Facility display name |
| `location` | `VARCHAR(255)` | `NOT NULL DEFAULT ''` | Physical address or geo location |
| `status` | `VARCHAR(32)` | `NOT NULL DEFAULT 'ACTIVE'` | Operational status (`ACTIVE`, `INACTIVE`, `MAINTENANCE`) |
| `created_at` | `TIMESTAMPTZ` | `NOT NULL DEFAULT CURRENT_TIMESTAMP` | Registration timestamp |
| `created_by` | `VARCHAR(64)` | `NOT NULL DEFAULT 'system'` | Creator user/service |
| `updated_at` | `TIMESTAMPTZ` | `NOT NULL DEFAULT CURRENT_TIMESTAMP` | Last status change timestamp |
| `updated_by` | `VARCHAR(64)` | `NOT NULL DEFAULT 'system'` | Modifier user/service |

*Indexes*:
- `idx_warehouses_status` (`status`)

---

### 2.10. Chart of Accounts (`chart_of_accounts`)
Standardized accounting general ledger codes conforming to standard corporate accounting principles.

| Column | Data Type | Constraints | Description |
|---|---|---|---|
| `code` | `VARCHAR(32)` | `PRIMARY KEY` | Natural account code (`1001`, `1100`, `2100`, `4001`, `5001`, `6001`, `6002`) |
| `name` | `VARCHAR(255)` | `NOT NULL` | Account name (e.g. 보통예금, 외상매출금, 상품매출) |
| `type` | `VARCHAR(32)` | `NOT NULL` | Account category (`ASSET`, `LIABILITY`, `EQUITY`, `REVENUE`, `EXPENSE`) |
| `balance` | `BIGINT` | `NOT NULL DEFAULT 0` | Running general ledger account balance |
| `status` | `VARCHAR(32)` | `NOT NULL DEFAULT 'ACTIVE'` | Status (`ACTIVE`, `ARCHIVED`) |
| `created_at` | `TIMESTAMPTZ` | `NOT NULL DEFAULT CURRENT_TIMESTAMP` | Creation timestamp |
| `created_by` | `VARCHAR(64)` | `NOT NULL DEFAULT 'system'` | Creator user/service |
| `updated_at` | `TIMESTAMPTZ` | `NOT NULL DEFAULT CURRENT_TIMESTAMP` | Modification timestamp |
| `updated_by` | `VARCHAR(64)` | `NOT NULL DEFAULT 'system'` | Modifier user/service |

*Indexes*:
- `idx_coa_type` (`type`)
- `idx_coa_status` (`status`)

---

### 2.11. Accounts Receivable - Payment Receipts (`payment_receipts`)
Records incoming client settlement payments reducing B2B customer outstanding balances.

| Column | Data Type | Constraints | Description |
|---|---|---|---|
| `id` | `VARCHAR(64)` | `PRIMARY KEY` | Receipt ULID (`rcpt_...`) |
| `customer_id` | `VARCHAR(64)` | `NOT NULL` | Settling customer reference |
| `invoice_id` | `VARCHAR(64)` | `NOT NULL DEFAULT ''` | Optional reconciled invoice reference |
| `amount` | `BIGINT` | `NOT NULL, CHECK (amount > 0)` | Received settlement amount in KRW |
| `payment_method` | `VARCHAR(32)` | `NOT NULL DEFAULT 'BANK_TRANSFER'` | Method (`BANK_TRANSFER`, `CREDIT_CARD`, `BILL`) |
| `reference` | `VARCHAR(255)` | `NOT NULL DEFAULT ''` | Bank transfer note or deposit slip reference |
| `status` | `VARCHAR(32)` | `NOT NULL DEFAULT 'POSTED'` | Receipt state (`POSTED`, `VOID`) |
| `journal_entry_id` | `VARCHAR(64)` | `NOT NULL DEFAULT ''` | Linked balanced double-entry journal ID |
| `created_at` | `TIMESTAMPTZ` | `NOT NULL DEFAULT CURRENT_TIMESTAMP` | Booking timestamp |
| `created_by` | `VARCHAR(64)` | `NOT NULL DEFAULT 'system'` | Operator user/service |
| `updated_at` | `TIMESTAMPTZ` | `NOT NULL DEFAULT CURRENT_TIMESTAMP` | Modification timestamp |
| `updated_by` | `VARCHAR(64)` | `NOT NULL DEFAULT 'system'` | Modifier user/service |

*Indexes*:
- `idx_payment_receipts_customer` (`customer_id`)
- `idx_payment_receipts_created` (`created_at`)

---

### 2.12. Accounts Payable - Vendor Payments (`vendor_payments`)
Records outgoing disbursements to supply chain vendors.

| Column | Data Type | Constraints | Description |
|---|---|---|---|
| `id` | `VARCHAR(64)` | `PRIMARY KEY` | Payment ULID (`vpmt_...`) |
| `vendor_id` | `VARCHAR(64)` | `NOT NULL` | Supplier or vendor reference |
| `amount` | `BIGINT` | `NOT NULL, CHECK (amount > 0)` | Disbursed amount in KRW |
| `payment_method` | `VARCHAR(32)` | `NOT NULL DEFAULT 'BANK_TRANSFER'` | Method (`BANK_TRANSFER`, `CORPORATE_CARD`, `NOTE`) |
| `reference` | `VARCHAR(255)` | `NOT NULL DEFAULT ''` | Remittance wire reference |
| `status` | `VARCHAR(32)` | `NOT NULL DEFAULT 'POSTED'` | Payment state (`POSTED`, `CANCELLED`) |
| `journal_entry_id` | `VARCHAR(64)` | `NOT NULL DEFAULT ''` | Linked balanced double-entry journal ID |
| `created_at` | `TIMESTAMPTZ` | `NOT NULL DEFAULT CURRENT_TIMESTAMP` | Disbursement timestamp |
| `created_by` | `VARCHAR(64)` | `NOT NULL DEFAULT 'system'` | Operator user/service |
| `updated_at` | `TIMESTAMPTZ` | `NOT NULL DEFAULT CURRENT_TIMESTAMP` | Modification timestamp |
| `updated_by` | `VARCHAR(64)` | `NOT NULL DEFAULT 'system'` | Modifier user/service |

*Indexes*:
- `idx_vendor_payments_vendor` (`vendor_id`)
- `idx_vendor_payments_created` (`created_at`)

---

### 2.13. Corporate Expense Claims (`expense_claims`)
Staff expense submissions and approval workflow records.

| Column | Data Type | Constraints | Description |
|---|---|---|---|
| `id` | `VARCHAR(64)` | `PRIMARY KEY` | Expense claim ULID (`exp_...`) |
| `employee_id` | `VARCHAR(64)` | `NOT NULL` | Claiming employee identifier |
| `account_code` | `VARCHAR(32)` | `NOT NULL` | Target expense account code (`6001`, `6002`) |
| `amount` | `BIGINT` | `NOT NULL, CHECK (amount > 0)` | Expense amount in KRW |
| `description` | `VARCHAR(255)` | `NOT NULL DEFAULT ''` | Business justification memo |
| `status` | `VARCHAR(32)` | `NOT NULL DEFAULT 'PENDING'` | Approval state (`PENDING`, `APPROVED`, `REJECTED`) |
| `journal_entry_id` | `VARCHAR(64)` | `NOT NULL DEFAULT ''` | Linked journal ID (populated upon approval) |
| `created_at` | `TIMESTAMPTZ` | `NOT NULL DEFAULT CURRENT_TIMESTAMP` | Submission timestamp |
| `created_by` | `VARCHAR(64)` | `NOT NULL DEFAULT 'system'` | Claimant user identifier |
| `updated_at` | `TIMESTAMPTZ` | `NOT NULL DEFAULT CURRENT_TIMESTAMP` | Approval or status change timestamp |
| `updated_by` | `VARCHAR(64)` | `NOT NULL DEFAULT 'system'` | Approver user identifier |

*Indexes*:
- `idx_expense_claims_emp` (`employee_id`)
- `idx_expense_claims_status` (`status`)

---

### 2.14. Organizational Hierarchy - Departments (`departments`)
Hierarchical organizational unit structure.

| Column | Data Type | Constraints | Description |
|---|---|---|---|
| `id` | `VARCHAR(64)` | `PRIMARY KEY` | Department ULID (`dept_...`) |
| `code` | `VARCHAR(32)` | `UNIQUE NOT NULL` | Department code (`TECH`, `SALES`, `FIN`, `HR`) |
| `name` | `VARCHAR(255)` | `NOT NULL` | Organizational unit name |
| `parent_id` | `VARCHAR(64)` | `NOT NULL DEFAULT ''` | Optional parent department ID (tree structure) |
| `manager_id` | `VARCHAR(64)` | `NOT NULL DEFAULT ''` | Head of department employee ID |
| `created_at` | `TIMESTAMPTZ` | `NOT NULL DEFAULT CURRENT_TIMESTAMP` | Creation timestamp |
| `created_by` | `VARCHAR(64)` | `NOT NULL DEFAULT 'system'` | Creator user/service |
| `updated_at` | `TIMESTAMPTZ` | `NOT NULL DEFAULT CURRENT_TIMESTAMP` | Modification timestamp |
| `updated_by` | `VARCHAR(64)` | `NOT NULL DEFAULT 'system'` | Modifier user/service |

*Indexes*:
- `idx_departments_code` (`code`)
- `idx_departments_parent` (`parent_id`)

---

### 2.15. Human Resources - Employees (`employees`)
Employee master records decoupled from the PocketBase IdP boundary via `user_id`.

| Column | Data Type | Constraints | Description |
|---|---|---|---|
| `id` | `VARCHAR(64)` | `PRIMARY KEY` | Employee ULID (`emp_...`) |
| `user_id` | `VARCHAR(64)` | `NOT NULL DEFAULT ''` | PocketBase account reference (Invariant 1) |
| `employee_number` | `VARCHAR(32)` | `UNIQUE NOT NULL` | Corporate employee serial (`EMP-2026-001`) |
| `name` | `VARCHAR(128)` | `NOT NULL` | Full employee legal name |
| `email` | `VARCHAR(128)` | `NOT NULL DEFAULT ''` | Corporate business email |
| `phone` | `VARCHAR(64)` | `NOT NULL DEFAULT ''` | Contact mobile or telephone |
| `department_id` | `VARCHAR(64)` | `NOT NULL DEFAULT ''` | Affiliated department ID (`dept_...`) |
| `position` | `VARCHAR(64)` | `NOT NULL DEFAULT 'STAFF'` | Corporate title (`STAFF`, `LEAD`, `DIRECTOR`) |
| `status` | `VARCHAR(32)` | `NOT NULL DEFAULT 'ACTIVE'` | Employment state (`ACTIVE`, `ON_LEAVE`, `RESIGNED`) |
| `hire_date` | `DATE` | `NOT NULL DEFAULT CURRENT_DATE` | Official join date |
| `created_at` | `TIMESTAMPTZ` | `NOT NULL DEFAULT CURRENT_TIMESTAMP` | Registration timestamp |
| `created_by` | `VARCHAR(64)` | `NOT NULL DEFAULT 'system'` | Creator user/service |
| `updated_at` | `TIMESTAMPTZ` | `NOT NULL DEFAULT CURRENT_TIMESTAMP` | Last profile change |
| `updated_by` | `VARCHAR(64)` | `NOT NULL DEFAULT 'system'` | Modifier user/service |

*Indexes*:
- `idx_employees_number` (`employee_number`)
- `idx_employees_department` (`department_id`)
- `idx_employees_user` (`user_id`)
- `idx_employees_status` (`status`)

---

### 2.16. Daily Attendance Tracking (`attendances`)
Work presence, clock-in/out records, and remote status logs.

| Column | Data Type | Constraints | Description |
|---|---|---|---|
| `id` | `VARCHAR(64)` | `PRIMARY KEY` | Attendance record ULID (`att_...`) |
| `employee_id` | `VARCHAR(64)` | `NOT NULL` | Employee reference (`emp_...`) |
| `work_date` | `DATE` | `NOT NULL` | Calendar work date (`YYYY-MM-DD`) |
| `check_in` | `VARCHAR(16)` | `NOT NULL DEFAULT ''` | First check-in timestamp (`HH:MM`) |
| `check_out` | `VARCHAR(16)` | `NOT NULL DEFAULT ''` | Final check-out timestamp (`HH:MM`) |
| `status` | `VARCHAR(32)` | `NOT NULL DEFAULT 'PRESENT'` | Attendance status (`PRESENT`, `LATE`, `REMOTE`, `LEAVE`) |
| `notes` | `TEXT` | `NOT NULL DEFAULT ''` | Optional daily work notes or commute justification |
| `created_at` | `TIMESTAMPTZ` | `NOT NULL DEFAULT CURRENT_TIMESTAMP` | Entry creation timestamp |
| `created_by` | `VARCHAR(64)` | `NOT NULL DEFAULT 'system'` | Clocking agent or user |

*Unique Constraint*:
- `uq_attendance_emp_date` (`employee_id, work_date`)

*Indexes*:
- `idx_attendances_emp` (`employee_id`)
- `idx_attendances_date` (`work_date`)
