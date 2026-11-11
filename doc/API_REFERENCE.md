# Grove REST API & Integration Reference

The Grove API Gateway exposes high-performance REST endpoints powered by CloudWeGo Hertz. Interactive API testing is available directly in the browser via Swagger UI.

---

## 1. Documentation & Interactive Testing

- **Swagger UI (Interactive Playground)**: [http://localhost:8080/swagger](http://localhost:8080/swagger)
- **OpenAPI 3.0.3 Specification**: [http://localhost:8080/swagger/doc.json](http://localhost:8080/swagger/doc.json)
- **Web Management Dashboard**: [http://localhost:8080/dashboard](http://localhost:8080/dashboard)

---

## 2. Authentication & Security

### 2.1. JWT Bearer Authentication
All endpoints under `/api/products` (POST) and `/api/orders` (POST) mandate authentication. Include the JWT in the standard HTTP header:

```http
Authorization: Bearer <JWT_TOKEN>
```

Alternatively, the Web Dashboard automatically supplies the `grove_token` cookie.

### 2.2. Role-Based Access Control (RBAC) & Fine-Grained Permissions

Grove supports both coarse-grained roles and fine-grained declarative permissions. Endpoints and handlers enforce security via `middleware.RequireRole(...)` or `middleware.RequirePermission(...)`.

#### Standard Roles & Hierarchy

| Role | Hierarchy Level | Capabilities |
|---|---|---|
| `admin` | Highest (3) | Wildcard `*` granting all permissions without restriction |
| `operator`| Middle (2) | Standard operational execution (orders, items, receipts, disbursements, employees, warehouses) |
| `viewer` | Read-Only (1) | Read-only browsing (`*.read`) and credit limit verification |

#### Fine-Grained Declarative Permissions

| Domain | Permission String | Description | Permitted Roles |
|---|---|---|---|
| **Product** | `product.read` | View product catalog and SKUs | `viewer`, `operator`, `admin` |
| | `product.write` | Register and update products | `operator`, `admin` |
| **Inventory** | `inventory.read` | View stock balances and warehouses | `viewer`, `operator`, `admin` |
| | `inventory.write` | Create warehouses and manage configurations | `operator`, `admin` |
| | `inventory.restock` | Replenish inventory via inbound receipt | `operator`, `admin` |
| **Order** | `order.read` | View order history and order lines | `viewer`, `operator`, `admin` |
| | `order.create` | Place and commit new orders | `operator`, `admin` |
| | `order.cancel` | Trigger atomic cancellation and accounting reversal | `operator`, `admin` |
| **Customer** | `customer.read` | View customer directory and profiles | `viewer`, `operator`, `admin` |
| | `customer.write` | Register and update customer credit limits | `operator`, `admin` |
| | `customer.credit.check`| Perform real-time credit checks | `viewer`, `operator`, `admin` |
| **Finance** | `finance.read` | View Chart of Accounts and general ledger | `viewer`, `operator`, `admin` |
| | `finance.write` | Register accounts in Chart of Accounts | `operator`, `admin` |
| | `finance.receipt` | Post AR payment receipts | `operator`, `admin` |
| | `finance.payment` | Post AP vendor payments | `operator`, `admin` |
| | `finance.expense.submit` | Submit staff expense claim | `operator`, `admin` |
| | `finance.expense.approve`| Approve expense claim & post journal | `operator`, `admin` |
| | `finance.journal.reverse`| Reverse posted accounting journal entry | `admin` only |
| **HRM** | `hrm.read` | View departments, staff, and attendance | `viewer`, `operator`, `admin` |
| | `hrm.department.create` | Create new organizational departments | `operator`, `admin` |
| | `hrm.employee.create` | Onboard and register new employees | `operator`, `admin` |
| | `hrm.employee.update` | Modify employee status (e.g. Leave, Resign)| `admin` only |
| | `hrm.attendance.record` | Record daily clock-in/out attendance | `operator`, `admin` |

### 2.3. Obtaining an Auth Token

```http
POST /api/auth/token
Content-Type: application/json

{
  "email": "admin@grove.io",
  "password": "grove1234!"
}
```

**Response (HTTP 200 OK)**:
```json
{
  "token": "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9...",
  "role": "admin",
  "email": "admin@grove.io"
}
```

---

## 3. Product Catalog Endpoints

### 3.1. List Products
Retrieve a paginated list of cataloged products.

```http
GET /api/products?limit=20&offset=0
```

**Response (HTTP 200 OK)**:
```json
{
  "products": [
    {
      "id": "prod_01J8ABC1234567890DEFGHJKMN",
      "sku": "LAPTOP-PRO-16",
      "name": "Apple MacBook Pro 16",
      "description": "M3 Max / 36GB / 1TB SSD",
      "price": 3890000,
      "currency": "KRW",
      "is_active": true,
      "created_at": "2026-09-15T09:00:00Z"
    }
  ]
}
```

### 3.2. Get Product by ID or SKU
```http
GET /api/products/prod_01J8ABC1234567890DEFGHJKMN
GET /api/products/by-sku/LAPTOP-PRO-16
```

### 3.3. Create Product
*Requires `operator` or `admin` role.*

```http
POST /api/products
Authorization: Bearer <TOKEN>
Content-Type: application/json

{
  "sku": "KEYCHRON-Q1",
  "name": "Keychron Q1 Pro Custom Mechanical Keyboard",
  "description": "Wireless 75% QMK/VIA Custom Keyboard",
  "price": 249000,
  "currency": "KRW"
}
```

---

## 4. Order Management Endpoints

### 4.1. Dispatch Order (Backbone Flow)
*Requires `operator` or `admin` role.* Accepts optional `Idempotency-Key` header.

```http
POST /api/orders
Authorization: Bearer <TOKEN>
Idempotency-Key: idemp_9876543210
Content-Type: application/json

{
  "customer_id": "cust_corp_42",
  "items": [
    {
      "item_id": "prod_01J8ABC1234567890DEFGHJKMN",
      "quantity": 2
    }
  ]
}
```

**Response (HTTP 201 Created)**:
```json
{
  "id": "ord_01J8DEF5678901234567890ABC",
  "customer_id": "cust_corp_42",
  "total_amount": 7780000,
  "currency": "KRW",
  "status": "ORDER_STATUS_CREATED",
  "items": [
    {
      "item_id": "prod_01J8ABC1234567890DEFGHJKMN",
      "quantity": 2,
      "unit_price": 3890000
    }
  ],
  "created_at": "2026-09-15T09:30:00Z"
}
```

### 4.2. Get Order by ID
```http
GET /api/orders/ord_01J8DEF5678901234567890ABC
```

### 4.3. Cancel Order (Atomic Reversal)
*Requires `operator` or `admin` role (`order.cancel` permission).*
Executes atomic order cancellation, reserved stock release, and double-entry accounting reversal in a single ACID transaction, marking the order as `CANCELLED`.

```http
POST /api/orders/ord_01J8DEF5678901234567890ABC/cancel
Authorization: Bearer <TOKEN>
```

**Response (HTTP 200 OK)**:
```json
{
  "id": "ord_01J8DEF5678901234567890ABC",
  "status": "CANCELLED",
  "message": "order cancelled and compensations completed"
}
```

---

## 5. Health & Liveness Endpoints

### 5.1. Liveness Probe
```http
GET /livez
```
**Response (HTTP 200 OK)**:
```json
{ "status": "UP" }
```

### 5.2. Readiness Probe
```http
GET /readyz
```
**Response (HTTP 200 OK)**:
```json
{
  "status": "READY",
  "mode": "monolith",
  "components": {
    "database": "UP",
    "cache": "UP",
    "nats": "UP"
  }
}
```

---

## 6. Dead Letter Queue (DLQ) Endpoints

Detailed architectural guide and operational runbook available at [`doc/DEAD_LETTER_QUEUE.md`](file:///Users/maro/Projects/grove/doc/DEAD_LETTER_QUEUE.md).

### 6.1. List Dead Letter Queue Records
*Requires authenticated role (`viewer`, `operator`, or `admin`).*

```http
GET /api/events/dlq
Authorization: Bearer <TOKEN>
```

**Response (HTTP 200 OK)**:
```json
[
  {
    "id": "dlq_01M5CJN5M6M42F2EE1MRS7AJJS",
    "original_subject": "grove.events.order.created",
    "error_message": "dial tcp 127.0.0.1:5432: connect: connection refused",
    "error_type": "transient",
    "deliver_attempts": 5,
    "auto_replay_count": 1,
    "max_auto_replays": 3,
    "next_retry_at": "2026-10-24T10:45:00Z",
    "status": "PENDING_RETRY",
    "failed_at": "2026-10-24T10:44:00Z",
    "updated_at": "2026-10-24T10:44:05Z",
    "trace_id": "req_01M5CJN58034KJN8034"
  }
]
```

### 6.2. Get Dead Letter Record by ID
*Requires authenticated role (`viewer`, `operator`, or `admin`).*

```http
GET /api/events/dlq/dlq_01M5CJN5M6M42F2EE1MRS7AJJS
Authorization: Bearer <TOKEN>
```

### 6.3. Replay Dead Letter Record
*Requires `operator` or `admin` role.* Re-publishes the trapped message payload to its original NATS JetStream subject and marks record status as `REPLAYED`.

```http
POST /api/events/dlq/dlq_01M5CJN5M6M42F2EE1MRS7AJJS/replay
Authorization: Bearer <TOKEN>
```

**Response (HTTP 200 OK)**:
```json
{
  "id": "dlq_01M5CJN5M6M42F2EE1MRS7AJJS",
  "original_subject": "grove.events.order.created",
  "status": "REPLAYED",
  "auto_replay_count": 1,
  "max_auto_replays": 3,
  "updated_at": "2026-10-24T10:46:12Z"
}
```

### 6.4. Purge All Dead Letter Records
*Requires `admin` role.* Irrevocably purges all records from the `grove_dlq_records` KeyValue bucket.

```http
DELETE /api/events/dlq
Authorization: Bearer <TOKEN>
```

**Response (HTTP 200 OK)**:
```json
{
  "message": "dead letter queue purged successfully"
}
```

---

## 7. B2B Customer & Credit Management (`/api/customers`)

### 7.1. List Customers
Retrieve a list of B2B corporate customers with current credit and balance summaries.

```http
GET /api/customers?limit=50&offset=0
```

**Response (HTTP 200 OK)**:
```json
{
  "customers": [
    {
      "id": "cust_01J8K3XYZ901234567890ABC",
      "name": "Acme Global Corp",
      "tax_id": "123-45-67890",
      "tier": "ENTERPRISE",
      "status": "ACTIVE",
      "credit_limit": 50000000,
      "outstanding_balance": 12000000,
      "payment_terms": "NET30",
      "contact_email": "finance@acme.com",
      "contact_phone": "+82-2-1234-5678"
    }
  ]
}
```

### 7.2. Get Customer by ID
```http
GET /api/customers/cust_01J8K3XYZ901234567890ABC
```

### 7.3. Create Customer
*Requires `operator` or `admin` role (`customer.write` permission).*

```http
POST /api/customers
Authorization: Bearer <TOKEN>
Content-Type: application/json

{
  "name": "Nexus Logistics Inc",
  "tax_id": "987-65-43210",
  "tier": "STANDARD",
  "credit_limit": 20000000,
  "payment_terms": "NET30",
  "contact_email": "billing@nexus.com",
  "contact_phone": "+82-2-9876-5432"
}
```

### 7.4. Update Customer Profile & Credit Limit
*Requires `operator` or `admin` role (`customer.write` permission).*

```http
PUT /api/customers/cust_01J8K3XYZ901234567890ABC
Authorization: Bearer <TOKEN>
Content-Type: application/json

{
  "credit_limit": 75000000,
  "payment_terms": "NET60",
  "contact_email": "new-billing@acme.com"
}
```

### 7.5. Check Credit Limit & Exposure
Evaluates whether a prospective purchase amount exceeds the customer's available credit ceiling.

```http
POST /api/customers/cust_01J8K3XYZ901234567890ABC/check-credit
Content-Type: application/json

{
  "requested_amount": 5000000
}
```

**Response (HTTP 200 OK)**:
```json
{
  "customer_id": "cust_01J8K3XYZ901234567890ABC",
  "approved": true,
  "credit_limit": 50000000,
  "outstanding_balance": 12000000,
  "available_credit": 38000000,
  "requested_amount": 5000000
}
```

---

## 8. Logistics & Multi-Warehouse Management (`/api/inventory`, `/api/warehouses`)

### 8.1. Get Inventory by Item ID
Inspects on-hand stock, active reservations, warehouse location, and safety threshold.

```http
GET /api/inventory/prod_01J8ABC1234567890DEFGHJKMN
```

**Response (HTTP 200 OK)**:
```json
{
  "item_id": "prod_01J8ABC1234567890DEFGHJKMN",
  "warehouse_id": "wh_default",
  "quantity": 150,
  "reserved_quantity": 20,
  "available_quantity": 130,
  "safety_stock_threshold": 10,
  "is_low_stock": false
}
```

### 8.2. Restock Item (Inbound Stock Replenishment)
*Requires `operator` or `admin` role (`inventory.restock` permission).*

```http
POST /api/inventory/prod_01J8ABC1234567890DEFGHJKMN/restock
Authorization: Bearer <TOKEN>
Content-Type: application/json

{
  "quantity": 50,
  "warehouse_id": "wh_default",
  "reference": "PO-2026-0042",
  "operator": "ops_manager"
}
```

### 8.3. List Warehouses
```http
GET /api/warehouses
```

**Response (HTTP 200 OK)**:
```json
{
  "warehouses": [
    {
      "id": "wh_default",
      "code": "WH-MAIN",
      "name": "Main Fulfillment Center",
      "location": "Seoul HQ",
      "status": "ACTIVE"
    }
  ]
}
```

### 8.4. Create Warehouse
*Requires `operator` or `admin` role (`inventory.write` permission).*

```http
POST /api/warehouses
Authorization: Bearer <TOKEN>
Content-Type: application/json

{
  "code": "WH-BUSAN",
  "name": "Busan Coastal Logistics Hub",
  "location": "Busan Port Terminal 4",
  "status": "ACTIVE"
}
```

---

## 9. Finance & Accounting Endpoints (`/api/finance`)

### 9.1. List Chart of Accounts
```http
GET /api/finance/accounts
```

**Response (HTTP 200 OK)**:
```json
{
  "accounts": [
    { "code": "1001", "name": "보통예금", "type": "ASSET", "balance": 145000000 },
    { "code": "1100", "name": "외상매출금", "type": "ASSET", "balance": 38000000 },
    { "code": "2100", "name": "외상매입금", "type": "LIABILITY", "balance": 22000000 },
    { "code": "4001", "name": "상품매출", "type": "REVENUE", "balance": 185000000 },
    { "code": "5001", "name": "매출원가", "type": "EXPENSE", "balance": 92000000 },
    { "code": "6001", "name": "여비교통비", "type": "EXPENSE", "balance": 4500000 },
    { "code": "6002", "name": "복리후생비", "type": "EXPENSE", "balance": 8200000 }
  ]
}
```

### 9.2. Create Account in Chart of Accounts
*Requires `operator` or `admin` role (`finance.write` permission).*

```http
POST /api/finance/accounts
Authorization: Bearer <TOKEN>
Content-Type: application/json

{
  "code": "6003",
  "name": "지급수수료",
  "type": "EXPENSE"
}
```

### 9.3. Record Accounts Receivable Payment Receipt
*Requires `operator` or `admin` role (`finance.receipt` permission).*
Records an incoming B2B settlement, creates a balanced double-entry journal entry (`Dr. 1001 / Cr. 1100`), and reduces the customer's outstanding debt balance.

```http
POST /api/finance/receipts
Authorization: Bearer <TOKEN>
Content-Type: application/json

{
  "customer_id": "cust_01J8K3XYZ901234567890ABC",
  "invoice_id": "inv_2026_0901",
  "amount": 5000000,
  "payment_method": "BANK_TRANSFER",
  "reference": "Wire transfer TX-98112"
}
```

### 9.4. Record Accounts Payable Vendor Payment
*Requires `operator` or `admin` role (`finance.payment` permission).*
Records an outgoing supplier disbursement and generates a balanced double-entry journal entry (`Dr. 2100 / Cr. 1001`).

```http
POST /api/finance/payments
Authorization: Bearer <TOKEN>
Content-Type: application/json

{
  "vendor_id": "vnd_parts_corp",
  "amount": 3200000,
  "payment_method": "BANK_TRANSFER",
  "reference": "Vendor wire ref #5541"
}
```

### 9.5. Submit Corporate Expense Claim
*Requires authenticated role (`finance.expense.submit` permission).*

```http
POST /api/finance/expenses
Authorization: Bearer <TOKEN>
Content-Type: application/json

{
  "employee_id": "emp_01J8DEF5678901234567890ABC",
  "account_code": "6001",
  "amount": 85000,
  "description": "KTX Round-trip ticket for client meeting"
}
```

### 9.6. Approve Expense Claim & Post Journal
*Requires `operator` or `admin` role (`finance.expense.approve` permission).*
Approves the pending expense claim and automatically books a balanced double-entry journal entry (`Dr. 6001 / Cr. 1001`).

```http
POST /api/finance/expenses/exp_01J8K3XYZ901234567890EXP/approve
Authorization: Bearer <TOKEN>
```

### 9.7. List Expense Claims
```http
GET /api/finance/expenses?status=PENDING
```

---

## 10. Human Resource Management (HRM) Endpoints (`/api/hrm`)

### 10.1. List Departments
```http
GET /api/hrm/departments
```

**Response (HTTP 200 OK)**:
```json
{
  "departments": [
    { "id": "dept_tech", "code": "TECH", "name": "기술연구소", "parent_id": "", "manager_id": "emp_admin" },
    { "id": "dept_sales", "code": "SALES", "name": "영업본부", "parent_id": "", "manager_id": "" },
    { "id": "dept_fin", "code": "FIN", "name": "재무회계팀", "parent_id": "", "manager_id": "" },
    { "id": "dept_hr", "code": "HR", "name": "인사총무팀", "parent_id": "", "manager_id": "" }
  ]
}
```

### 10.2. Create Department
*Requires `operator` or `admin` role (`hrm.department.create` permission).*

```http
POST /api/hrm/departments
Authorization: Bearer <TOKEN>
Content-Type: application/json

{
  "code": "DEVOPS",
  "name": "클라우드인프라팀",
  "parent_id": "dept_tech"
}
```

### 10.3. List Employees
```http
GET /api/hrm/employees?department_id=dept_tech
```

### 10.4. Get Employee by ID
```http
GET /api/hrm/employees/emp_admin
```

### 10.5. Create Employee
*Requires `operator` or `admin` role (`hrm.employee.create` permission).*

```http
POST /api/hrm/employees
Authorization: Bearer <TOKEN>
Content-Type: application/json

{
  "employee_number": "EMP-2026-002",
  "name": "Jane Kim",
  "email": "jane@grove.io",
  "phone": "+82-10-1234-5678",
  "department_id": "dept_tech",
  "position": "SENIOR_ENGINEER",
  "hire_date": "2026-03-01"
}
```

### 10.6. Update Employee Status
*Requires `admin` role (`hrm.employee.update` permission).*

```http
PUT /api/hrm/employees/emp_admin/status
Authorization: Bearer <TOKEN>
Content-Type: application/json

{
  "status": "ON_LEAVE"
}
```

### 10.7. Record Daily Attendance (Clock In/Out)
```http
POST /api/hrm/attendance
Content-Type: application/json

{
  "employee_id": "emp_admin",
  "work_date": "2026-11-01",
  "check_in": "08:55",
  "check_out": "18:05",
  "status": "PRESENT",
  "notes": "Office regular shift"
}
```

### 10.8. List Attendances
```http
GET /api/hrm/attendance?employee_id=emp_admin
```

---

## 11. Notifications & Localization (`/api/notifications`, `/dashboard/lang`)

### 11.1. System Notifications Feed
Fetches the latest real-time operational notifications from the in-memory ring buffer.

```http
GET /api/notifications?limit=20
```

**Response (HTTP 200 OK)**:
```json
{
  "notifications": [
    {
      "id": "notif_01J8XYZ...",
      "level": "INFO",
      "title": "Order Fulfilled",
      "message": "Order ord_01... processed and journal entry booked",
      "timestamp": "2026-11-01T02:00:00Z"
    }
  ]
}
```

### 11.2. Set Dashboard Language
Sets user locale preference cookie (`grove_lang`) to `ko` or `en`.

```http
POST /dashboard/lang
Content-Type: application/x-www-form-urlencoded

lang=ko
```

