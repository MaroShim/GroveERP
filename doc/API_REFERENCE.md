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

### 2.2. Role-Based Access Control (RBAC)

| Role | Hierarchy Level | Capabilities |
|---|---|---|
| `admin` | Highest (3) | Full read and write access, system topology, user management |
| `operator`| Middle (2) | Product catalog creation, order dispatch, inventory reservations |
| `viewer` | Read-Only (1) | Browsing products, order history, dashboard status metrics |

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
