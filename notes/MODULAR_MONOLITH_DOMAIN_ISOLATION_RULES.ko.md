# GroveERP 모듈러 모놀리스(Modular Monolith) 내부 도메인 격리 및 협업 규칙

> **문서 목적**: "그냥 모놀리스가 아닌 모듈러 모놀리스(Modular Monolith)"를 구현하기 위해, 단일 RDBMS ACID 트랜잭션을 사용하더라도 서버 내부에서 **도메인 모듈 간의 경계(Boundary)를 어떻게 엄격히 지키고 캡슐화(Encapsulation)하는지** 4대 불변 규칙을 확립합니다.

---

## 1. 모듈러 모놀리스의 핵심 정의: "물리적 통합, 논리적 완전 격리"

- **스파게티 모놀리스 (Spaghetti Monolith)**:
  - 하나의 거대한 서비스 안에서 `OrderService`가 `inventories` 테이블에 직접 SQL 날리고, `BillingService`의 내부 상태를 마구잡이로 수정함. ➔ 시스템 붕괴.
- **모듈러 모놀리스 (Modular Monolith)**:
  - 배포는 **단일 프로세스, 단일 DB**로 실행되어 0ms 메모리 호출과 강력한 ACID 트랜잭션을 누림.
  - 하지만 코드 레벨에서는 각 도메인(`services/*`)이 **자신만의 고유한 엔티티, 인터페이스, 패키지 경계**를 지키며, 다른 도메인의 내부 DB 스키마나 비공개 메서드에 절대 직접 접근할 수 없음.

---

## 2. 모듈러 모놀리스 4대 불변 규칙 (Four Invariants)

### [규칙 1: 교차 import 금지 (Zero Cross-Service Direct Imports)]
- `services/order`는 절대로 `services/inventory`나 `services/billing`을 직접 `import`할 수 없습니다.
- 현재 [`internal/module/boundary_test.go`](file:///Users/maro/Projects/grove/internal/module/boundary_test.go)의 아키텍처 정적 분석 테스트가 CI에서 이를 영구적으로 강제하고 있습니다.
- 도메인 간의 협업은 오직 **공통 인터페이스(`internal/bridge` 또는 IDL 계약)**를 통해서만 이루어집니다.

### [규칙 2: 테이블 소유권 독점 (Exclusive Table Ownership)]
- 특정 도메인의 테이블은 **오직 그 도메인의 Repository만 읽고 쓸 수 있습니다**.
  - `orders`, `order_items` ➔ `OrderRepository`만 조작
  - `inventories`, `inventory_transactions` ➔ `InventoryRepository`만 조작
  - `journal_entries`, `journal_lines` ➔ `BillingRepository`만 조작
- `Order` 도메인 코드에서 `UPDATE inventories` 같은 타 도메인 테이블 직접 쿼리는 엄격히 금지됩니다.

### [규칙 3: Unit of Work (Tx) 주입을 통한 트랜잭션 공유]
- 여러 도메인이 하나의 원자적 작업으로 묶여야 할 때, 한 도메인이 다른 도메인을 자기 밑에 종속시키는 것이 아닙니다.
- **상위 유스케이스 조율자(Application Orchestrator / Bridge)**가 단일 트랜잭션 핸들(`tx`)을 열고, 각 도메인의 공개 `Tx-Aware` 메서드에 `tx`를 전달하여 각자의 비즈니스 규칙을 집행하게 합니다.

```go
// [올바른 모듈러 모놀리스 협업 예시]
// Application Service 또는 Bridge가 트랜잭션을 주관하고, 각 모듈은 자기 캡슐화 유지
func (b *Bridge) CancelOrderAndRestore(ctx context.Context, orderID string) error {
    return b.uow.Execute(ctx, func(tx db.Tx) error {
        // 1. Order 도메인은 오직 주문 취소 규칙만 집행
        order, err := b.order.CancelTx(ctx, tx, orderID)
        if err != nil { return err }

        // 2. Inventory 도메인은 오직 재고 복원 규칙만 집행
        if err := b.inventory.RestoreTx(ctx, tx, order.Items); err != nil {
            return err
        }

        // 3. Billing 도메인은 오직 복식부기 역분개 규칙만 집행
        if err := b.billing.CreateReversalTx(ctx, tx, order.JournalID); err != nil {
            return err
        }

        return nil // 전체 성공 시 Commit, 에러 시 100% Rollback
    })
}
```

### [규칙 4: 공개 API와 내부 구현의 엄격한 분리]
- 각 도메인은 외부에 노출하는 공개 인터페이스(Kitex / Bridge 인터페이스)와 내부 전용 비즈니스 로직을 명확히 분리합니다.
- 타 도메인은 해당 도메인의 내부 자료구조나 세부 SQL을 몰라도 인터페이스 계약만으로 완벽히 상호작용합니다.

---

## 3. 리팩토링 시 도메인 모듈화 보장 체크리스트

이번 리팩토링 과정에서 다음 사항을 엄격히 감시하고 검증합니다:

1. **`internal/module/boundary_test.go` 100% 상시 통과**:
   - `services/*` 간의 불법적인 직접 참조가 1줄이라도 생기면 빌드 및 테스트 단계에서 즉시 실패하도록 차단.
2. **도메인별 Repository 독립성 유지**:
   - `internal/db/postgres/*.sql.go` 및 `mariadb/*.sql.go`에서 도메인 쿼리가 서로 뒤섞이지 않도록 분리 유지.
3. **LionSQL Stored Procedure의 도메인 매핑**:
   - LionSQL SP(`sp_cancel_order`, `sp_receive_goods`)를 호출할 때도, SQL 내부에서 각 도메인의 불변식(재고 음수 방지, 대차평형 체크)을 단계별로 명확히 분리하여 실행.
