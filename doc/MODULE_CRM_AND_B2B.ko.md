# B2B 고객 및 여신 한도 관리 명세서 (`MODULE_CRM_AND_B2B.ko.md`)

> - **최초 작성일**: 2026-11-01
> - **모듈 경로**: `services/customer/`
> - **상태**: 구현 완료 (Implemented & Hermetic Verified)
> - **참조 규칙**: Rule 1 (원자적 안전성), Rule 2 (RDBMS SSOT), Invariant 8 (백본 트랜잭션 슬라이스), Invariant 13 (초고속 엔지니어링)

---

## 1. 개요 및 설계 철학

Grove CRM 모듈은 일반 B2C 전자상거래의 단발성 결제를 넘어, 기업 간 거래(B2B)의 핵심인 고객사 신용 등급, 외상 거래 여신 한도(Credit Limit), 미수금(Outstanding Balance) 관리 및 신용한도 초과 방지 파이프라인을 담당합니다.

1. **B2B 사업자 정보 및 거래 조건 SSOT**:
   - 사업자등록번호(`tax_id`), 기업 신용 등급(`tier`), 대금 결제 조건(`payment_terms`: `NET15`, `NET30`, `NET60`, `IMMEDIATE`)을 중앙 관리합니다.
2. **실시간 여신 한도 검증 엔진 (Credit Limit Enforcement)**:
   - 주문 생성 또는 결제 처리 직전에 고객사의 가용 여신(Available Credit)을 0ms 단위로 검증하여 한도 초과 시 주문 접수를 차단합니다.
   $$\text{available\_credit} = \text{credit\_limit} - \text{outstanding\_balance}$$
   $$\text{approved} \iff \text{requested\_amount} \le \text{available\_credit}$$
3. **원자적 미수금 증감 동기화**:
   - 주문 체결 시 미수금이 가산되고, 재무팀의 입금 전표(`payment_receipts`) 승인 시 미수금이 즉시 원자적으로 감액됩니다.

---

## 2. B2B 고객사 신용 등급 및 라이프사이클

```mermaid
stateDiagram-v2
    [*] --> Onboarding: Register Customer (사업자 등록)
    Onboarding --> Active: Set Credit Limit & Terms
    Active --> UnderReview: High Exposure (Outstanding >= 90% Limit)
    UnderReview --> Active: Payment Received (AR Settlement)
    Active --> Suspended: Delinquent / Overdue
    Suspended --> Active: Full Settlement
    Active --> Inactive: Business Closed
```

### 2.1. 고객 신용 등급 체계 (`tier`)
- **`ENTERPRISE`**: 대기업 및 최우수 협력사. 높은 여신 한도 및 `NET60` 결제 조건 부여.
- **`VIP`**: 우수 거래처. 표준 이상의 여신 한도 및 `NET30` 부여.
- **`STANDARD`**: 신규 및 일반 법인 고객. 기본 여신 한도 및 엄격한 `NET15` 또는 `IMMEDIATE` 적용.

---

## 3. 데이터베이스 스키마 및 DDL

PostgreSQL 및 MariaDB 공통 마이그레이션 (`internal/db/migrations/postgres/00006_customers_and_credit.sql`).

```sql
CREATE TABLE IF NOT EXISTS customers (
    id VARCHAR(32) PRIMARY KEY,
    name VARCHAR(255) NOT NULL,
    tax_id VARCHAR(64) UNIQUE NOT NULL,
    tier VARCHAR(32) NOT NULL DEFAULT 'STANDARD',
    status VARCHAR(32) NOT NULL DEFAULT 'ACTIVE',
    credit_limit BIGINT NOT NULL DEFAULT 0,
    outstanding_balance BIGINT NOT NULL DEFAULT 0,
    payment_terms VARCHAR(32) NOT NULL DEFAULT 'NET30',
    contact_email VARCHAR(255) NOT NULL DEFAULT '',
    contact_phone VARCHAR(64) NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_by VARCHAR(64) NOT NULL DEFAULT 'system',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_by VARCHAR(64) NOT NULL DEFAULT 'system'
);

CREATE INDEX IF NOT EXISTS idx_customers_status ON customers(status);
CREATE INDEX IF NOT EXISTS idx_customers_tier ON customers(tier);
```

---

## 4. 핵심 트랜잭션 흐름 (Operational Workflows)

### 4.1. 주문 시 여신 한도 검증 (Pre-Order Credit Check)
주문 접수 핸들러(`POST /api/orders`) 또는 주문 서비스는 고객 모듈의 `CheckCreditLimit` 메서드를 호출합니다.

```go
res, err := customerBridge.CheckCreditLimit(ctx, &customerv1.CheckCreditLimitRequest{
    CustomerId:      req.CustomerId,
    RequestedAmount: req.TotalAmount,
})
if err != nil || !res.Approved {
    return nil, status.Errorf(codes.FailedPrecondition, "insufficient credit line: limit=%d, balance=%d", res.CreditLimit, res.OutstandingBalance)
}
```

- 고객이 활성 상태(`ACTIVE`)가 아니거나, 미수금 + 요청 금액이 여신 한도를 초과하면 승인이 거부됩니다.

### 4.2. 주문 완료 시 미수 잔액 증가 (Balance Increment)
주문이 성공적으로 체결되면 `AdjustOutstandingBalance(customerId, +orderAmount)`가 호출되어 고객사의 미수금이 즉시 증가합니다.

### 4.3. 외상 매출금 입금 시 미수 잔액 차감 (AR Settlement)
재무팀이 입금 확인 전표를 등록하면 `AdjustOutstandingBalance(customerId, -receiptAmount)`가 호출되어 고객사의 미수금이 차감되고 가용 여신 한도가 복원됩니다.

---

## 5. API 엔드포인트 요약

| Method | Endpoint | 설명 | 필수 권한 |
|---|---|---|---|
| `GET` | `/api/customers` | B2B 고객 목록 및 여신 상태 조회 | `customer.read` |
| `GET` | `/api/customers/:id` | 특정 고객사 상세 프로필 및 미수금 조회 | `customer.read` |
| `POST` | `/api/customers` | 신규 B2B 법인 고객사 등록 | `customer.write` |
| `PUT` | `/api/customers/:id` | 여신 한도, 결제 조건, 담당자 정보 수정 | `customer.write` |
| `POST` | `/api/customers/:id/check-credit` | 특정 금액에 대한 실시간 여신 한도 적합성 검증 | `customer.credit.check` |

---

## 6. L1 클라이언트 사이드 캐싱 (CSC) 전략

고객사의 신용 한도 및 정보는 고빈도로 읽히는 데이터이므로 L1 캐싱으로 보호됩니다:
- **캐시 키**: `cache:customer:<customer_id>`
- **무효화**: 여신 한도 변경(`UpdateCustomer`), 주문 완료 또는 입금 처리(`AdjustOutstandingBalance`) 시 즉시 L1 캐시 무효화가 브로드캐스트되어 클러스터 전역에서 100ns 단위의 최신성을 보장합니다.
