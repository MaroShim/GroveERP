# 구매 및 발주 관리 명세서 (`MODULE_PROCUREMENT_AND_PURCHASING.ko.md`)

> - **최초 작성일**: 2026-11-01
> - **모듈 경로**: `services/procurement/`
> - **상태**: 구현 완료 (Implemented & Hermetic Verified)
> - **참조 규칙**: Invariant 8 (트랜잭션 버티컬 슬라이스 우선), Invariant 10 (프로덕션 스켈레톤 감사 필드), Rule 2 (DIP 레포지토리 인터페이스)

---

## 1. 개요 및 설계 철학

GroveERP 구매/조달(Procurement) 모듈은 공급업체(Vendor Master) 관리, 발주서(Purchase Order, PO) 발행, 입고 검수(Goods Receipt)를 통한 다중 창고 재고 자동 보충, 그리고 회계 모듈(`services/billing`)과의 3-Way 매칭을 통한 외상매입금(Accounts Payable, AP) 전표 자동 분개에 이르는 P2P(Procure-to-Pay) 전 과정을 관장합니다.

### 핵심 설계 원칙
1. **P2P(Procure-to-Pay) 종단간 무결성**:
   - 발주(`PO`) ➔ 입고(`Goods Receipt`) ➔ 창고 재고 증가(`Restock`) ➔ 매입채무 분개(`AP Journal`)가 단일 유기적 워크플로우로 연계됩니다.
2. **독립 모듈성 및 무수정 결합**:
   - `services/procurement`는 `services/inventory`나 `services/billing`과 물리적 외래키(Foreign Key)로 결합하지 않으며, 논리적 식별자(`po_id`, `vendor_id`, `warehouse_id`)와 브릿지 인터페이스를 통해 통신합니다.
3. **WORM 복식부기 자동 분개**:
   - 발주 품목 입고 완료 시, 차변에 원재료/상품(`1200`), 대변에 외상매입금(`2100`)을 기록하는 불변 전표가 차변/대변 금액 100% 일치 상태로 자동 발행됩니다.

---

## 2. 도메인 엔티티 관계도 (ERD)

```mermaid
erDiagram
    VENDORS ||--o{ PURCHASE_ORDERS : "vendor_id"
    PURCHASE_ORDERS ||--|{ PURCHASE_ORDER_ITEMS : "po_id"
    PURCHASE_ORDERS ||--o{ GOODS_RECEIPTS : "po_id"
    GOODS_RECEIPTS ||--o| JOURNAL_ENTRIES : "journal_entry_id (Loose Link)"

    VENDORS {
        string id PK
        string code UK
        string name
        string contact_email
        string contact_phone
        string payment_terms
        string status
    }

    PURCHASE_ORDERS {
        string id PK
        string po_number UK
        string vendor_id FK
        int64 total_amount
        string status
    }

    PURCHASE_ORDER_ITEMS {
        string id PK
        string po_id FK
        string item_id
        int quantity
        int64 unit_price
        int64 subtotal
    }

    GOODS_RECEIPTS {
        string id PK
        string po_id FK
        string warehouse_id
        int quantity
        string status
        string journal_entry_id
    }
```

---

## 3. 데이터베이스 스키마 및 DDL

PostgreSQL 및 MariaDB 듀얼 마이그레이션 (`internal/db/migrations/postgres/00010_procurement_master.sql` 및 `mariadb/00010_procurement_master.sql`).

```sql
CREATE TABLE IF NOT EXISTS vendors (
    id VARCHAR(64) PRIMARY KEY,
    code VARCHAR(32) UNIQUE NOT NULL,
    name VARCHAR(255) NOT NULL,
    contact_email VARCHAR(255) NOT NULL DEFAULT '',
    contact_phone VARCHAR(64) NOT NULL DEFAULT '',
    payment_terms VARCHAR(32) NOT NULL DEFAULT 'NET30',
    status VARCHAR(32) NOT NULL DEFAULT 'ACTIVE',
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_by VARCHAR(64) NOT NULL DEFAULT 'system',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_by VARCHAR(64) NOT NULL DEFAULT 'system'
);

CREATE TABLE IF NOT EXISTS purchase_orders (
    id VARCHAR(64) PRIMARY KEY,
    po_number VARCHAR(32) UNIQUE NOT NULL,
    vendor_id VARCHAR(64) NOT NULL,
    total_amount BIGINT NOT NULL DEFAULT 0,
    status VARCHAR(32) NOT NULL DEFAULT 'DRAFT', -- DRAFT, APPROVED, RECEIVED, CANCELLED
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_by VARCHAR(64) NOT NULL DEFAULT 'system',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_by VARCHAR(64) NOT NULL DEFAULT 'system'
);

CREATE TABLE IF NOT EXISTS purchase_order_items (
    id VARCHAR(64) PRIMARY KEY,
    po_id VARCHAR(64) NOT NULL,
    item_id VARCHAR(64) NOT NULL,
    quantity INT NOT NULL DEFAULT 1,
    unit_price BIGINT NOT NULL DEFAULT 0,
    subtotal BIGINT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_by VARCHAR(64) NOT NULL DEFAULT 'system'
);

CREATE TABLE IF NOT EXISTS goods_receipts (
    id VARCHAR(64) PRIMARY KEY,
    po_id VARCHAR(64) NOT NULL,
    warehouse_id VARCHAR(64) NOT NULL DEFAULT 'wh_default',
    quantity INT NOT NULL DEFAULT 0,
    status VARCHAR(32) NOT NULL DEFAULT 'RECEIVED',
    journal_entry_id VARCHAR(64) NOT NULL DEFAULT '',
    received_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    received_by VARCHAR(64) NOT NULL DEFAULT 'system'
);
```

---

## 4. Protobuf IDL SSOT 인터페이스 (`idl/proto/procurement/v1/procurement.proto`)

```protobuf
syntax = "proto3";

package procurement.v1;

option go_package = "grove/kitex_gen/procurement/v1;procurement";

service ProcurementService {
    rpc CreateVendor(CreateVendorRequest) returns (CreateVendorResponse);
    rpc GetVendor(GetVendorRequest) returns (GetVendorResponse);
    rpc ListVendors(ListVendorsRequest) returns (ListVendorsResponse);

    rpc CreatePurchaseOrder(CreatePurchaseOrderRequest) returns (CreatePurchaseOrderResponse);
    rpc GetPurchaseOrder(GetPurchaseOrderRequest) returns (GetPurchaseOrderResponse);
    rpc ListPurchaseOrders(ListPurchaseOrdersRequest) returns (ListPurchaseOrdersResponse);
    rpc ReceiveGoods(ReceiveGoodsRequest) returns (ReceiveGoodsResponse);
}
```

---

## 5. 핵심 비즈니스 로직 및 워크플로우

### 1. 발주 생성 및 총액 자동 산정
- 단가(`unit_price`)와 수량(`quantity`)을 기반으로 품목별 `subtotal`을 계산하고, 전체 품목 합산액을 `purchase_orders.total_amount`에 원자적으로 반영합니다.
- 식별자는 단조 증가 ULID(`vnd_...`, `po_...`, `poi_...`, `gr_...`)를 사용하여 RDBMS B-Tree 단편화를 방지합니다.

### 2. 입고 검수 및 3-Way 매칭 (`ReceiveGoods`)
1. 발주서 상태 확인: `DRAFT` 또는 `APPROVED` 상태에서만 입고 처리 허용.
2. 상태 전이: 발주 상태를 `RECEIVED`로 전이.
3. 입고증(`goods_receipts`) 생성 및 입고 수량/창고 기록.
4. 재고 모듈 연동: 입고 수량만큼 대상 창고(`warehouse_id`)의 해당 품목 재고 자동 보충.
5. 회계 모듈 연동: 매입 총액에 대한 외상매입금 전표 자동 생성:
   - **차변 (Debit)**: 원재료/상품 (`1200`)
   - **대변 (Credit)**: 외상매입금 (`2100`)

---

## 6. REST API 엔드포인트

| HTTP Method | Path | 설명 | 권한 요구사항 |
|---|---|---|---|
| `GET` | `/api/procurement/vendors` | 공급업체 목록 조회 | `procurement:read` |
| `POST` | `/api/procurement/vendors` | 신규 공급업체 등록 | `procurement:write` |
| `GET` | `/api/procurement/orders` | 발주서(PO) 목록 조회 | `procurement:read` |
| `POST` | `/api/procurement/orders` | 신규 발주서 발행 | `procurement:write` |
| `POST` | `/api/procurement/orders/:id/receive` | 발주 입고 검수 및 자동 분개 | `procurement:write` |

---

## 7. 검증 및 테스트 (Hermetic Test Harness)

인메모리 밀리초 이하 초고속 테스트 스위트(`internal/hermetic/harness.go`) 시나리오 14번에 완전 통합:
```
14. Procurement vendor onboarding & PO inbound 3-way matching (PO -> Restock -> AP Journal)
```
- 공급업체 등록(`vnd_...`) ➔ 발주서 생성(수량 50, 단가 10,000, 총액 500,000) ➔ 지정 창고 입고 ➔ 차변/대변 500,000원 대차평형 외상매입금 전표 검증까지 **수십 마이크로초** 내에 무결성 검증 통과.
