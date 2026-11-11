# 재무회계 및 전표 시스템 설계 명세서 (`MODULE_FINANCE_AND_ACCOUNTING.ko.md`)

> - **최초 작성일**: 2026-11-01
> - **모듈 경로**: `services/billing/` (Finance & Accounting Extension)
> - **상태**: 구현 완료 (Implemented & Hermetic Verified)
> - **참조 규칙**: Rule 1 (원자적 안전성), Rule 2 (RDBMS SSOT), Invariant 7 (이벤트 스트리밍), Invariant 8 (백본 트랜잭션 슬라이스)

---

## 1. 개요 및 설계 철학

Grove 재무회계 모듈은 기업 내 모든 경제적 거래를 복식부기(Double-Entry Bookkeeping) 원칙에 따라 기록하고, 회계 원장(General Ledger)의 무결성과 대차평형 불변식을 시스템 수준에서 보장하는 금융 SSOT(Single Source of Truth) 코어입니다.

1. **WORM(Write Once, Read Many) 불변 분개 원장**:
   - `journal_entries` 및 `journal_lines` 테이블은 `UPDATE` 및 `DELETE` 쿼리가 완전히 금지된 불변(Append-Only) 테이블입니다.
   - 오류 전표의 수정은 기존 전표의 직접 변경이 아닌, 동일 금액의 반대 분개를 기록하는 역분개(Reversal Journal Entry) 방식으로만 수행됩니다.
2. **엄격한 대차평형 검증 (Balance Invariant)**:
   - 전표 생성 시 차변 합계(Debit Sum)와 대변 합계(Credit Sum)가 일치하지 않으면 트랜잭션이 즉시 거부되며 롤백됩니다.
   $$\sum \text{debit\_amount} = \sum \text{credit\_amount}$$
3. **계정과목표(COA: Chart of Accounts) 표준 체계**:
   - 5대 계정 분류(자산: ASSET, 부채: LIABILITY, 자본: EQUITY, 수익: REVENUE, 비용: EXPENSE)를 엄격히 준수합니다.
4. **통합 현금 흐름 파이프라인**:
   - 매출 채권 회수(AR: Payment Receipts), 매입 채무 지급(AP: Vendor Payments), 임직원 경비 청구(Expense Claims) 및 승인 워크플로우를 자동 분개와 연동합니다.

---

## 2. 계정과목표 (Chart of Accounts) 표준 코드 체계

Grove는 대한민국 기업회계기준(K-GAAP/IFRS)과 글로벌 ERP 표준을 수용할 수 있는 자연키 기반 계정 코드를 운용합니다.

| 계정 코드 (`code`) | 계정 과목명 (`name`) | 계정 구분 (`type`) | 통상 잔액 위치 | 성격 및 용도 |
|---|---|---|---|---|
| `1001` | 보통예금 | `ASSET` | 차변 (Debit) | 입출금 당좌 및 보통예금 통장 잔고 |
| `1100` | 외상매출금 | `ASSET` | 차변 (Debit) | B2B 고객 매출 후 미회수된 매출채권 (AR) |
| `2100` | 외상매입금 | `LIABILITY` | 대변 (Credit) | 협력업체 원자재/상품 매입 미지급금 (AP) |
| `4001` | 상품매출 | `REVENUE` | 대변 (Credit) | 주문 이행 및 상품 출고 완료 시 인식되는 총매출 |
| `5001` | 매출원가 | `EXPENSE` | 차변 (Debit) | 출고된 재고 상품의 취득 원가 |
| `6001` | 여비교통비 | `EXPENSE` | 차변 (Debit) | 출장비, 시내외 교통비, 유류비 등 |
| `6002` | 복리후생비 | `EXPENSE` | 차변 (Debit) | 식대, 야근 간식비, 사내 복지 지원금 등 |

---

## 3. 핵심 회계 분개 흐름 (Accounting Workflows)

### 3.1. 주문 체결 시 원자적 자동 매출 분개 (Order Core Atomic Fulfillment)
주문 생성(`CreateOrderAtomic`) 시 비동기 큐 지연 없이 단일 RDBMS ACID 트랜잭션(Unit of Work) 내에서 주문, 재고, 여신 한도 차감과 함께 복식부기 매출 전표가 즉시 원자적으로 전기됩니다.

- **차변 (Debit)**: 외상매출금 (`1100`) `total_amount` (자산 증가 / 고객 여신 차감 연동)
- **대변 (Credit)**: 상품매출 (`4001`) `total_amount` (수익 발생)

```mermaid
sequenceDiagram
    autonumber
    actor Client
    participant Gateway as Hertz Gateway
    participant OrderKernel as Order Core Kernel
    participant BillingSvc as Billing Module
    participant DB as RDBMS (Single ACID Tx)
    participant Outbox as Transactional Outbox

    Client->>Gateway: POST /api/orders (Idempotency-Key)
    Gateway->>OrderKernel: CreateOrderAtomic(ctx, req)
    Note over OrderKernel,DB: [단일 DB 트랜잭션 시작 (BEGIN)]
    OrderKernel->>DB: 1. Customer 여신 한도 조건부 차감
    OrderKernel->>DB: 2. Inventory 가용재고 조건부 차감
    OrderKernel->>DB: 3. Order & Order Items INSERT
    OrderKernel->>BillingSvc: 4. RecordDoubleEntryJournal(order_id, amount)
    BillingSvc->>DB: INSERT INTO journal_entries & lines (Dr. 1100 / Cr. 4001)
    DB-->>BillingSvc: Balance Invariant Check PASS (대차평형 100% 일치)
    OrderKernel->>Outbox: 5. INSERT INTO outbox_events (알림/위성 연동용)
    Note over OrderKernel,DB: [단일 DB 트랜잭션 커밋 (COMMIT)]
    OrderKernel-->>Gateway: Order CONFIRMED
    Gateway-->>Client: HTTP 201 Created (원장 동기 반영 완료)
```

### 3.2. 외상매출금 입금 처리 (AR: Payment Receipt)
고객사로부터 외상대금이 입금되면 `POST /api/finance/receipts`를 통해 다음 작업이 원자적으로 수행됩니다:
1. `payment_receipts` 레코드 생성 (입금 일시, 수단, 적요)
2. 고객사 미수 잔액(`outstanding_balance`) 차감:
   $$\text{outstanding\_balance}_{\text{new}} = \text{outstanding\_balance}_{\text{prev}} - \text{receipt\_amount}$$
3. 자동 복식부기 전표 생성:
   - **차변 (Debit)**: 보통예금 (`1001`) `amount` (자산 증가)
   - **대변 (Credit)**: 외상매출금 (`1100`) `amount` (자산 감소)

### 3.3. 외상매입금 지급 처리 (AP: Vendor Payment)
공급처/협력사에 구매 대금을 송금하면 `POST /api/finance/payments`를 통해 전표가 생성됩니다:
1. `vendor_payments` 레코드 생성
2. 자동 복식부기 전표 생성:
   - **차변 (Debit)**: 외상매입금 (`2100`) `amount` (부채 감소)
   - **대변 (Credit)**: 보통예금 (`1001`) `amount` (자산 감소)

### 3.4. 경비 청구 및 승인 워크플로우 (Expense Claims)
1. **청구 (Submission)**:
   - 임직원이 영수증 증빙과 함께 경비를 청구(`POST /api/finance/expenses`)하면 상태가 `PENDING`으로 기록됩니다. (회계 전표는 아직 발행되지 않음)
2. **승인 (Approval)**:
   - 재무팀 또는 부서장이 승인(`POST /api/finance/expenses/:id/approve`)을 실행합니다.
   - 상태가 `APPROVED`로 변경되며 즉시 복식부기 전표가 기표됩니다:
     - **차변 (Debit)**: 해당 비용 계정 (예: `6001` 여비교통비 또는 `6002` 복리후생비) `amount` (비용 발생)
     - **대변 (Credit)**: 보통예금 (`1001`) `amount` (자산 감소)

---

## 4. 데이터베이스 스키마 및 DDL

PostgreSQL 및 MariaDB 공통으로 goose를 통해 번들링되어 있습니다 (`internal/db/migrations/postgres/00008_finance_and_coa.sql`).

```sql
-- 계정과목표 마스터
CREATE TABLE IF NOT EXISTS chart_of_accounts (
    code VARCHAR(32) PRIMARY KEY,
    name VARCHAR(255) NOT NULL,
    type VARCHAR(32) NOT NULL, -- ASSET, LIABILITY, EQUITY, REVENUE, EXPENSE
    balance BIGINT NOT NULL DEFAULT 0,
    status VARCHAR(32) NOT NULL DEFAULT 'ACTIVE',
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_by VARCHAR(64) NOT NULL DEFAULT 'system',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_by VARCHAR(64) NOT NULL DEFAULT 'system'
);

-- 입금 전표 (AR)
CREATE TABLE IF NOT EXISTS payment_receipts (
    id VARCHAR(64) PRIMARY KEY,
    customer_id VARCHAR(64) NOT NULL,
    invoice_id VARCHAR(64) NOT NULL DEFAULT '',
    amount BIGINT NOT NULL,
    payment_method VARCHAR(32) NOT NULL DEFAULT 'BANK_TRANSFER',
    reference VARCHAR(255) NOT NULL DEFAULT '',
    status VARCHAR(32) NOT NULL DEFAULT 'POSTED',
    journal_entry_id VARCHAR(64) NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_by VARCHAR(64) NOT NULL DEFAULT 'system',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_by VARCHAR(64) NOT NULL DEFAULT 'system'
);

-- 출금 전표 (AP)
CREATE TABLE IF NOT EXISTS vendor_payments (
    id VARCHAR(64) PRIMARY KEY,
    vendor_id VARCHAR(64) NOT NULL,
    amount BIGINT NOT NULL,
    payment_method VARCHAR(32) NOT NULL DEFAULT 'BANK_TRANSFER',
    reference VARCHAR(255) NOT NULL DEFAULT '',
    status VARCHAR(32) NOT NULL DEFAULT 'POSTED',
    journal_entry_id VARCHAR(64) NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_by VARCHAR(64) NOT NULL DEFAULT 'system',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_by VARCHAR(64) NOT NULL DEFAULT 'system'
);

-- 임직원 경비 청구
CREATE TABLE IF NOT EXISTS expense_claims (
    id VARCHAR(64) PRIMARY KEY,
    employee_id VARCHAR(64) NOT NULL,
    account_code VARCHAR(32) NOT NULL,
    amount BIGINT NOT NULL,
    description VARCHAR(255) NOT NULL DEFAULT '',
    status VARCHAR(32) NOT NULL DEFAULT 'PENDING',
    journal_entry_id VARCHAR(64) NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_by VARCHAR(64) NOT NULL DEFAULT 'system',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_by VARCHAR(64) NOT NULL DEFAULT 'system'
);
```

---

## 5. API 엔드포인트 요약

| Method | Endpoint | 설명 | 필수 권한 |
|---|---|---|---|
| `GET` | `/api/finance/accounts` | 계정과목표 및 누적 잔액 조회 | `finance.read` |
| `POST` | `/api/finance/accounts` | 새 계정과목 등록 | `finance.write` |
| `POST` | `/api/finance/receipts` | 고객 외상매출금 입금 처리 및 자동 분개 | `finance.receipt` |
| `POST` | `/api/finance/payments` | 협력업체 지급 처리 및 자동 분개 | `finance.payment` |
| `POST` | `/api/finance/expenses` | 임직원 경비 청구서 제출 | `finance.expense.submit` |
| `POST` | `/api/finance/expenses/:id/approve` | 경비 청구서 승인 및 비용 분개 기표 | `finance.expense.approve` |
| `GET` | `/api/finance/expenses` | 경비 청구서 목록 조회 (`?status=PENDING`) | `finance.read` |

---

## 6. 테스트 및 검증 전략 (Hermetic Verification)

Grove의 밀폐형 테스트 하네스(`internal/hermetic/`)에 통합되어 외부 데이터베이스 연결 없이도 다음 시나리오가 마이크로초 단위로 상시 검증됩니다:

1. **대차평형 검증**: 차변과 대변이 불일치하는 분개 시도 시 즉시 에러 반환.
2. **동시성 입금 처리**: 동일 고객에 대해 동시 다발적 입금 발생 시 잔액 감소 정합성 보장.
3. **경비 청구 승인 생명주기**: 청구(`PENDING`) -> 미기표 확인 -> 승인(`APPROVED`) -> 전표(`POSTED`) 생성 및 분개 검증.
