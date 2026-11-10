# GroveERP 도메인 경계 재정의: 트랜잭션 무결성 경계(Transactional Boundary) 가이드

> **문서 목적**: "트랜잭션이 필요한 곳에 트랜잭션을 쓴다"는 대원칙 아래, 물리적인 네트워크 분리(Microservice)가 아닌 **논리적 도메인 책임(Domain Responsibility)과 ACID 트랜잭션 경계**를 명확히 정의합니다.

---

## 1. 핵심 철학: "트랜잭션 경계"와 "도메인 모듈 경계"의 분리

마이크로서비스 만능주의의 가장 큰 오류는 **"도메인 경계 = 물리적 DB 분리 = 네트워크 호출"**로 동일시한 점입니다.
하지만 정통 소프트웨어 공학(DDD, Clean Architecture, Modular Monolith)에서:

1. **도메인 모듈 경계(Code Boundary)**: 
   - 관심사의 분리(Separation of Concerns). 주문 로직은 `services/order`, 회계 로직은 `services/billing`에 격리되어 서로의 내부 구현을 몰라야 함.
2. **트랜잭션 경계(Transactional Boundary)**:
   - **"비즈니스적으로 단 1원의 오차나 상태 불일치도 허용되지 않는 원자적 작업 단위(Unit of Work)"**.
   - 이 경계는 여러 도메인 모듈을 관통할 수 있으며, **동일한 RDBMS 트랜잭션(`*sql.Tx`)을 공유**하여 원자성을 달성합니다.

---

## 2. GroveERP의 3대 트랜잭션 원자적 결합 경계 (Atomic Boundaries)

GroveERP에서 **"반드시 단일 트랜잭션으로 묶여야 하는 원자적 경계"**는 다음 3대 코어 흐름입니다.

```mermaid
flowchart TD
    subgraph Boundary1 ["트랜잭션 경계 1: 판매 & 매출 확정 (Sales Fulfillment)"]
        O1[Order: 주문 확정] -->|원자적 TX| I1[Inventory: 재고 실차감]
        I1 -->|원자적 TX| B1[Billing: 매출채권/매출 복식부기 전표]
    end

    subgraph Boundary2 ["트랜잭션 경계 2: 조달 & 매입 확정 (3-Way Matching)"]
        P2[Procurement: 입고 완료] -->|원자적 TX| I2[Inventory: 창고 재고 증가]
        I2 -->|원자적 TX| B2[Billing: 외상매입금 복식부기 전표]
    end

    subgraph Boundary3 ["트랜잭션 경계 3: 사가 보상 및 취소 (Cancellation & Reversal)"]
        O3[Order: 주문 취소] -->|원자적 TX| I3[Inventory: 재고 복원]
        I3 -->|원자적 TX| B3[Billing: 회계 역분개 전표 발행]
    end
```

### [원칙 1] "돈(재무)과 물건(재고)의 상태가 바뀌는 순간"은 단일 트랜잭션이다.
- 주문이 배송되었는데 매출 전표가 안 써지거나, 물건이 입고되었는데 매입 전표가 안 써지는 것은 ERP에서 용납되지 않습니다.
- 따라서 **`Order(주문) + Inventory(재고) + Billing(회계)`의 수불/기표 행위는 단일 트랜잭션 경계**에 속합니다.

---

## 3. 그렇다면 도메인은 어디서 나뉘는가? (Where Domains Actually Separate)

단일 트랜잭션을 쓴다고 해서 코드를 하나의 거대한 스파게티 함수로 합치는 것이 아닙니다. 
도메인은 **"자신만의 엔티티 상태를 검증하고 비즈니스 규칙을 집행하는 단위"**로 엄격히 나뉩니다.

### 도메인별 고유 책임 영역 (Aggregate Roots)

| 도메인 모듈 | 고유 책임 및 소유 엔티티 | 다른 도메인에 제공하는 원자적 인터페이스 |
| :--- | :--- | :--- |
| **`Order`** | `orders`, `order_items` (주문 생명주기, 결제조건, 할인율) | `CancelOrderTx(tx, orderID)` |
| **`Inventory`** | `inventories`, `inventory_transactions`, `warehouses` (실물 재고 수불, 안전재고) | `DeductStockTx(tx, itemID, qty)`, `RestoreStockTx(tx, itemID, qty)` |
| **`Billing`** | `journal_entries`, `journal_lines`, `invoices`, `chart_of_accounts` (복식부기, WORM 원장) | `PostSalesInvoiceTx(tx, invoice)`, `CreateReversalTx(tx, origJournalID)` |
| **`Procurement`** | `vendors`, `purchase_orders`, `goods_receipts` (공급사 계약, 발주서, 3-Way 매칭) | `ReceiveGoodsTx(tx, poID)` |
| **`Payroll`** | `salary_structures`, `payroll_runs`, `payslips` (근로계약, 4대보험/간이세액 계산) | `ApprovePayrollTx(tx, runID)` |
| **`Customer`** | `customers` (거래처 마스터, 사업자등록번호, 여신 한도) | `CheckAndAdjustCreditTx(tx, custID, delta)` |
| **`HRM`** | `departments`, `employees`, `attendances` (조직도, 사번, 근태) | `ValidateEmployee(empID)` |

---

## 4. 트랜잭션 안에서 도메인 경계를 유지하는 표준 패턴: Unit of Work (Tx) 주입

도메인 간의 직접 결합(Spaghetti)을 막으면서 단일 트랜잭션을 달성하는 정석 패턴은 **`Unit of Work / Tx-Aware Interface`**입니다.

### [안티패턴]: 거대 프로시저 / 한 서비스가 다른 서비스 테이블을 직접 UPDATE
```go
// 절대 금지: order 서비스가 billing이나 inventory 테이블에 직접 SQL 날리기
func (s *OrderService) CancelOrder(...) {
    tx.Exec("UPDATE orders ...")
    tx.Exec("UPDATE inventories ...") // 도메인 침범!
    tx.Exec("INSERT INTO journal_entries ...") // 도메인 침범!
}
```

### [올바른 도메인 협업]: 각 도메인의 책임을 호출하되, 동일한 `tx`를 전달
```go
// 각 도메인은 독립된 모듈로 존재하며, 상위 유스케이스(Orchestrator)가 단일 트랜잭션을 주관
func (app *OrderApplication) CancelOrder(ctx context.Context, orderID string) error {
    return app.uow.Execute(ctx, func(tx db.Tx) error {
        // 1. Order 도메인의 규칙 실행
        order, err := app.orderService.CancelTx(ctx, tx, orderID)
        if err != nil { return err }

        // 2. Inventory 도메인의 규칙 실행 (재고 수불 검증)
        if err := app.inventoryService.RestoreTx(ctx, tx, order.Items); err != nil {
            return err
        }

        // 3. Billing 도메인의 규칙 실행 (복식부기 대차평형 검증)
        if err := app.billingService.CreateReversalTx(ctx, tx, order.JournalID); err != nil {
            return err
        }

        return nil // 전체 성공 시 Commit, 에러 시 Rollback
    })
}
```
- **도메인 경계 유지**: `Order`, `Inventory`, `Billing`은 서로의 DB 스키마나 내부 테이블 구조를 전혀 모릅니다. 오직 자신의 비즈니스 규칙(수량 검증, 대차평형 검증 등)만 수행합니다.
- **트랜잭션 일관성**: 실패 시 셋 중 하나만 커밋되는 일 없이 전체가 깔끔하게 롤백됩니다.

---

## 5. 트랜잭션 바깥에 두어야 하는 '진짜 비동기 경계'는 어디인가?

그렇다면 모든 것을 한 트랜잭션에 넣어야 하는가? 아닙니다.
**"실패해도 즉시 RDBMS 롤백을 할 필요가 없거나, 원자적으로 묶일 수 없는 작업"**은 트랜잭션 밖으로 뺍니다.

1. **외부 3rd Party I/O**:
   - 국세청 전자세금계산서 전송 (NTS API)
   - PG사 결제 승인 API 호출
   - 이메일/슬랙 알림 발송
   > 이 작업들은 DB 트랜잭션 내부에서 실행하면 네트워크 지연으로 DB 락이 길어져 시스템이 마비됩니다. DB 커밋 직후 비동기 이벤트(NATS)로 처리합니다.
2. **UI 실시간 반영 (htmx Server-Sent Events)**:
   - 주문 생성 완료 후 대시보드 화면 갱신 푸시
3. **데이터 분석 및 검색 엔진 동기화**:
   - Elasticsearch 색인, BI 데이터 마트 집계

---

## 6. 요약: 도메인 경계 판별 3단계 질문

어떤 비즈니스 로직을 설계할 때, 다음 3가지 질문으로 경계를 결정합니다:

1. **"A 작업이 성공했는데 B 작업이 실패하면 장부가 꼬이는가?"**
   - **YES** ➔ **단일 트랜잭션 경계(`tx`) 내부**에 둔다. (예: 주문취소-재고복원-역분개)
   - **NO** ➔ 트랜잭션 밖의 **비동기 이벤트(NATS)**로 분리한다. (예: 주문완료-슬랙알림)
2. **"이 로직이 다루는 핵심 데이터의 불변식(Invariant)을 누가 검증해야 하는가?"**
   - 주문 유효성 ➔ `Order` 도메인
   - 재고 안전재고 및 실보유량 ➔ `Inventory` 도메인
   - 복식부기 대차평형 및 계정과목 ➔ `Billing` 도메인
3. **"도메인 간 결합은 어떻게 하는가?"**
   - 네트워크(RPC/Queue) 대신 **동일 프로세스 내의 `Tx` 주입 인터페이스**로 결합한다. (성능 0ms, 정합성 100%)
