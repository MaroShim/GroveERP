# 물류 및 다중 창고 재고 관리 명세서 (`MODULE_LOGISTICS_AND_WAREHOUSE.ko.md`)

> - **최초 작성일**: 2026-11-01
> - **모듈 경로**: `services/inventory/`
> - **상태**: 구현 완료 (Implemented & Hermetic Verified)
> - **참조 규칙**: Rule 1 (원자적 안전성), Rule 2 (RDBMS SSOT), Invariant 7 (분산 락 & L1 캐시), Invariant 13 (초고속 엔지니어링)

---

## 1. 개요 및 설계 철학

Grove 물류 모듈은 단일 창고의 단순 수량 차감을 넘어, 전사적 다중 거점 물류 센터(Multi-Warehouse Fulfillment)와 안전 재고(Safety Stock) 기반의 실시간 재고 제어 파이프라인을 제공합니다.

1. **다중 창고 허브 모델 (Multi-Warehouse Topology)**:
   - 본사 중앙 물류센터(`WH-MAIN`)를 비롯하여 지역별 배송 거점(예: `WH-BUSAN`, `WH-INCHEON`)을 유연하게 등록하고 창고별로 재고를 분할 격리 관리합니다.
2. **동시성 초과 출고 원천 차단 (Valkey Distributed Lock & DB Atomic Check)**:
   - Valkey 분산 락(`lock:inventory:item:<id>`)과 RDBMS의 `CHECK (reserved_quantity <= quantity)` 제약조건의 2중 방어선을 통해 1ms 이하의 초고속 트래픽 상황에서도 초과 주문(Overselling)을 물리적으로 차단합니다.
3. **불변 재고 수불부 (Immutable Inventory Transactions Ledger)**:
   - 재고 수량의 모든 변동(입고, 예약, 출고, 반품)은 `inventory_transactions` 테이블에 불변 감사 로그(Audit Log)로 기록됩니다.
4. **안전 재고 임계치 및 저재고 경보 (Low Stock Warning)**:
   - 각 품목별로 정의된 `safety_stock_threshold`를 기준으로, 가용 재고가 임계치 미만으로 떨어지면 대시보드 및 시스템에 즉시 저재고 알림을 브로드캐스트합니다.

---

## 2. 재고 수명주기 상태 머신 (Inventory Lifecycle)

```mermaid
stateDiagram-v2
    [*] --> InStock: Inbound Restock (입고)
    InStock --> Reserved: Order Placed (주문 접수 및 재고 예약)
    Reserved --> InStock: Order Cancelled (주문 취소 및 재고 환출)
    Reserved --> Deducted: Order Fulfilled (출고 확정 및 실물 차감)
    Deducted --> [*]

    state InStock {
        [*] --> NormalStock
        NormalStock --> LowStockAlert: Available < SafetyStockThreshold
        LowStockAlert --> NormalStock: Inbound Restock
    }
```

### 2.1. 재고 상태 수식 정의
- **총 실물 보유 재고 (`quantity`)**: 창고 선반에 물리적으로 보관 중인 전체 재고 수량.
- **예약 재고 (`reserved_quantity`)**: 결제 및 출고 대기 중인 주문에 바인딩되어 출하할 수 없는 재고.
- **실제 출하 가능 가용 재고 (`available_quantity`)**:
  $$\text{available\_quantity} = \text{quantity} - \text{reserved\_quantity}$$
- **저재고 경보 조건 (Low Stock Condition)**:
  $$\text{available\_quantity} \le \text{safety\_stock\_threshold}$$

---

## 3. 다중 창고 데이터 모델 및 스키마

PostgreSQL 및 MariaDB 공통 마이그레이션 (`internal/db/migrations/postgres/00007_warehouses_and_safety_stock.sql`).

```sql
-- 창고 마스터 테이블
CREATE TABLE IF NOT EXISTS warehouses (
    id VARCHAR(64) PRIMARY KEY,
    code VARCHAR(64) NOT NULL UNIQUE,
    name VARCHAR(255) NOT NULL,
    location VARCHAR(255) NOT NULL DEFAULT '',
    status VARCHAR(32) NOT NULL DEFAULT 'ACTIVE',
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_by VARCHAR(64) NOT NULL DEFAULT 'system',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_by VARCHAR(64) NOT NULL DEFAULT 'system'
);

-- 재고 마스터 테이블 (창고 외래 식별자 및 안전재고 필드 포함)
CREATE TABLE IF NOT EXISTS inventories (
    item_id VARCHAR(64) PRIMARY KEY,
    warehouse_id VARCHAR(64) NOT NULL DEFAULT 'wh_default',
    quantity INT NOT NULL DEFAULT 0,
    reserved_quantity INT NOT NULL DEFAULT 0,
    safety_stock_threshold INT NOT NULL DEFAULT 10,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_by VARCHAR(64) NOT NULL DEFAULT 'system',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_by VARCHAR(64) NOT NULL DEFAULT 'system',
    CONSTRAINT chk_inventories_qty CHECK (quantity >= 0),
    CONSTRAINT chk_inventories_reserved CHECK (reserved_quantity >= 0 AND reserved_quantity <= quantity)
);

-- 재고 수불 이력 테이블 (Audit Ledger)
CREATE TABLE IF NOT EXISTS inventory_transactions (
    id VARCHAR(32) PRIMARY KEY,
    item_id VARCHAR(64) NOT NULL,
    warehouse_id VARCHAR(64) NOT NULL DEFAULT 'wh_default',
    type VARCHAR(32) NOT NULL, -- RESERVE, RELEASE, DEDUCT, RESTOCK
    quantity INT NOT NULL,
    reference_id VARCHAR(64),
    operator VARCHAR(128) NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
```

---

## 4. 핵심 트랜잭션 흐름 (Operational Workflows)

### 4.1. 입고 처리 (Restock Item)
외부 공급사로부터 상품이 입고되면 `POST /api/inventory/:id/restock` 엔드포인트를 호출합니다.

1. 대상 품목의 `inventories.quantity`를 가산:
   $$\text{quantity}_{\text{new}} = \text{quantity}_{\text{prev}} + \text{restock\_qty}$$
2. `inventory_transactions`에 `type='RESTOCK'` 수불 전표 생성.
3. L1 캐시 무효화(CSC Invalidation)를 통해 전역 분산 클러스터에 최신 재고 즉시 전파.
4. 가용 수량이 안전 재고를 상회하면 저재고 경보 상태가 자동으로 해제됨.

### 4.2. 주문 접수 및 재고 예약 (Stock Reservation)
주문 생성 시 즉시 실물을 깎지 않고 `reserved_quantity`를 증가시킵니다:
- 트랜잭션 내 조건 검사:
  $$\text{quantity} - \text{reserved\_quantity} \ge \text{order\_qty}$$
- 만족 시 `reserved_quantity`를 증가시키고 수불부에 `type='RESERVE'` 기록.
- 불만족 시 `AppError(ErrInsufficientStock)`을 반환하여 주문 생성 실패 처리.

### 4.3. 주문 취소 및 재고 환출 (Atomic Stock Release)
주문 취소 시 단일 ACID 트랜잭션 내에서 `ReleaseStock`이 호출되어 예약된 수량을 안전하게 가용 재고로 즉시 환원합니다:
- `reserved_quantity`를 원상 복구:
  $$\text{reserved\_quantity}_{\text{new}} = \text{reserved\_quantity}_{\text{prev}} - \text{order\_qty}$$
- 수불부에 `type='RELEASE'` 기록.

### 4.4. 출하 확정 및 실물 출고 (Physical Outbound Delivery)
물류 현장에서 피킹 및 패키징 완료 후 실제 화물 차량으로 인계 출고가 완료되면:
- 실물 재고와 예약 재고를 동시에 차감:
  $$\text{quantity}_{\text{new}} = \text{quantity}_{\text{prev}} - \text{order\_qty}$$
  $$\text{reserved\_quantity}_{\text{new}} = \text{reserved\_quantity}_{\text{prev}} - \text{order\_qty}$$
- 수불부에 `type='DEDUCT'` 기록.

---

## 5. API 엔드포인트 요약

| Method | Endpoint | 설명 | 필수 권한 |
|---|---|---|---|
| `GET` | `/api/inventory/:id` | 가용재고, 예약재고, 안전재고 조회 | `inventory.read` |
| `POST` | `/api/inventory/:id/restock` | 특정 창고로 신규 재고 입고 | `inventory.restock` |
| `GET` | `/api/warehouses` | 등록된 물류 센터 목록 조회 | `inventory.read` |
| `POST` | `/api/warehouses` | 신규 물류 센터 및 창고 등록 | `inventory.write` |

---

## 6. L1 클라이언트 사이드 캐싱 (CSC) 및 동기화 전략

Rueidis의 RESP3 Client-Side Caching을 통해 재고 조회는 애플리케이션 프로세스 내부 RAM(~100ns)에서 즉시 응답합니다:
- **캐시 키**: `cache:inventory:<item_id>`
- **무효화**: 입고, 예약, 차감 발생 시 즉시 `Cache.Delete(ctx, key)`를 호출하고 NATS/Redis 트랙커를 통해 다른 인스턴스의 L1 캐시를 즉각 날립니다.
- **스탬피드 방지**: `Cache.GetOrCompute`를 결합하여 캐시 미스 순간에도 RDBMS로 향하는 중복 쿼리를 단 1회로 Coalesce(단일화)합니다.
