# Distributed Idempotency & Atomic Transaction Specification (`doc/IDEMPOTENCY_AND_TRANSACTIONS.md`)

> **문서 버전**: v1.0 (2026-10-08)  
> **상태**: Standard Architecture Specification  
> **관련 모듈**: `internal/db`, `internal/event`, `services/order`, `services/inventory`, `services/billing`  
> **관련 규칙**: Rule 1 (IdP 격리), Rule 2 (RDBMS SSOT), Rule 7 (분산 락 & 트랜잭셔널 아웃박스), Rule 10 (프로덕션 뼈대 - 멱등성 수용), Rule 13.1 (단일 원자적 트랜잭션)

---

## 1. 개요 및 설계 철학 (Overview & Philosophy)

Grove는 코어 비즈니스 트랜잭션(주문, 재고 차감, 고객 여신 한도, 복식부기 회계 원장)을 **모듈러 모놀리스 단일 RDBMS ACID 커밋(Unit of Work)**으로 완전히 일원화하여, 과거 분산 사가나 비동기 이행 환경에서 발생하던 유령 재고, 초과 여신 인출, 전표 대차 불일치를 원천 차단합니다.

네트워크 재시도, 중복 요청, 외부 웹훅/알림 연동 환경에서 시스템이 겪을 수 있는 **중복 결제, 중복 차감, 메시지 재전송 충돌**을 방지하기 위해 다음 **4중 멱등성 및 원자성 방어선(4-Layer Defense-in-Depth)**을 강제합니다:

```text
[클라이언트 요청] 
       │
       ▼
[Layer 1: HTTP API Gateway] ───────► Idempotency-Key 헤더 검증 & Valkey 분산 선점 락
       │
       ▼
[Layer 2: Core Kernel Monolith] ───► 단일 ACID 트랜잭션 (CreateOrderAtomic: 주문+재고+여신+원장+아웃박스 원자적 커밋)
       │
       ▼
[Layer 3: Async Event Broker] ────► NATS JetStream At-Least-Once 스트리밍 & MsgId 중복 제거
       │
       ▼
[Layer 4: Satellite Systems] ─────► 외부 알림/웹훅 발송 멱등키 및 위성 서비스 중복 수신 방어
```

---

## 2. 4중 멱등성 및 원자성 방어선 (The 4 Layers of Defense)

### 2.1 Layer 1: HTTP 계층 멱등키 및 분산 락 (`gateway/middleware`, `gateway/handler`)

주문 생성(`POST /api/orders`) 및 결제 등 주요 변경 API는 클라이언트가 제공하는 고유한 `Idempotency-Key` 헤더를 수용합니다.

1. **키 규격**: 클라이언트는 재시도 시 동일한 ULID 또는 UUID를 `Idempotency-Key`로 전송.
2. **선점 락(Deduplication Lock)**:
   - Valkey(Redis)에 `idemp:<key>` 키를 `SETNX` (TTL 60초)로 획득.
   - 이미 동일한 키가 존재하면, 선행 요청이 처리 중이거나 완료되었음을 의미하므로 `409 Conflict` 또는 캐시된 이전 성공 응답을 즉시 반환.
3. **결과 캐싱**: 처리가 정상 완료되면 해당 키에 응답 바디와 상태 코드를 기록하여 재시도 요청에 대해 무비용(0ms) 동일 응답을 보장.

### 2.2 Layer 2: 단일 원자적 ACID 트랜잭션 (`CreateOrderAtomic`, Rule 13.1)

핵심 비즈니스 엔터티(고객 여신, 재고, 주문, 회계 분개, 아웃박스 이벤트)는 절대로 분리된 네트워크 홉이나 비동기 큐로 쪼개어 처리하지 않습니다.

* **과거 분산 사가의 한계**: 주문을 먼저 커밋한 뒤 비동기 컨슈머에서 재고나 여신을 차감하면, 비동기 큐 지연 시간 동안 재고 초과 선점이나 한도 초과 인출이 발생할 수밖에 없습니다.
* **단일 ACID 커널 규격**: 단일 RDBMS 커넥션(`*sql.Tx` / `pgx.Tx`) 내에서 하나의 원자적 트랜잭션 블록으로 모든 코어 엔터티를 일괄 체결:

```sql
BEGIN;
  -- 1. 고객 여신 한도 확인 및 미수금 잔액 차감
  UPDATE customers SET current_balance = current_balance - 2190000 
  WHERE id = 'cust_01M4...' AND current_balance >= 2190000;

  -- 2. 재고 조건부 차감 (음수 재고 방지 원자적 UPDATE)
  UPDATE inventories SET available_quantity = available_quantity - 2,
                         reserved_quantity = reserved_quantity + 2
  WHERE item_id = 'item_01M4...' AND available_quantity >= 2;

  -- 3. 주문 및 주문 품목 엔터티 영속화
  INSERT INTO orders (id, customer_id, total_amount, status, created_at, created_by, updated_at, updated_by)
  VALUES ('ord_01M4...', 'cust_01M4...', 2190000, 'CONFIRMED', NOW(), 'system', NOW(), 'system');

  -- 4. 불변 복식부기 회계 전표 및 분개 라인 즉시 동시 생성 (대차평형 검증)
  INSERT INTO journal_entries (id, reference_type, reference_id, total_amount, ...) VALUES (...);
  INSERT INTO journal_lines (id, entry_id, account_code, entry_type, amount, ...) VALUES (...);

  -- 5. 비동기 알림 및 외부 연동용 Transactional Outbox 동시 커밋
  INSERT INTO outbox_events (id, aggregate_type, aggregate_id, event_type, payload, status, ...)
  VALUES ('evt_01M4...', 'order', 'ord_01M4...', 'order.created', '{"order_id":"ord_01M4..."}', 'PENDING', ...);
COMMIT;
```
어느 한 단계라도 잔액 부족이나 재고 부족 등으로 실패할 경우, DB 수준의 즉각적인 `ROLLBACK`이 실행되어 고아 데이터나 데이터 오염이 전혀 남지 않습니다.

### 2.3 Layer 3: NATS 메시지 중복 제거 (Broker Deduplication)

코어 트랜잭션이 성공적으로 커밋된 후, Outbox 디스패처가 위성 서비스(알림, 실시간 UI 푸시)로 이벤트를 브로드캐스트할 때 NATS의 중복 제거 윈도우를 활용합니다:

* **헤더 바인딩**: `msg.Header.Set(nats.MsgIdHdr, ev.ID)` (단조 증가 ULID).
* **NATS 스트림 중복 제거**:
  - `GROVE_EVENTS` 스트림은 `DuplicateWindow`(기본 2분)를 활성화.
  - 동일한 `MsgIdHdr`(예: `evt_01M4...`)가 네트워크 재시도로 다시 인입되어도 NATS 브로커가 이를 물리적으로 감지하여 중복 스트리밍을 원천 차단.

### 2.4 Layer 4: 위성 시스템 멱등성 및 외부 알림 중복 방지 (Rule 10)

네트워크 재시도로 인해 NATS 이벤트가 위성 워커(알림 발송, 이메일, 외부 ERP 연동)에 재전달되더라도 사용자에게 중복 발송되지 않도록 방어합니다.

* **외부 발송 멱등키 바인딩**:
  - 이메일/Slack 발송 및 외부 배송사 API 호출 시 `IdempotencyKey: fmt.Sprintf("notify_%s_%s", ev.EventType, ev.AggregateID)`를 전달.
  - 이미 발송 완료된 이벤트는 상태 테이블(`notification_logs`)의 고유 인덱스를 통해 중복 처리를 무비용 차단.

---

## 3. 트랜잭션 불변식 검증 (Transactional Invariants)

| 대상 도메인 | 불변식 (Invariant) | 방어 및 검증 메커니즘 |
| :--- | :--- | :--- |
| **주문 체결 (Order Core)** | 재고 미확보/여신 초과 주문 원천 불가 | `CreateOrderAtomic` 트랜잭션 내에서 조건부 UPDATE로 동시 검증 |
| **재고 수불 (Inventory)** | 가용 재고 음수(`Quantity < 0`) 방지 | SQL `WHERE available_quantity >= requested` 조건부 원자적 차감 |
| **고객 여신 (Customer)** | 여신 한도 초과 방지 | SQL `WHERE current_balance >= order_amount` 조건부 원자적 차감 |
| **회계 원장 (Billing)** | 대차평균 일치 (`DebitSum == CreditSum`) | `CreateJournalEntry` 진입 시 1원 단위 대차 불일치 즉시 트랜잭션 롤백 |
| **아웃박스 (Outbox)** | 비즈니스 변경과 알림 이벤트의 완전 일치 | 동일 ACID 트랜잭션 내 `outbox_events` 동시 커밋 |

---

## 4. 장애 및 재시도 정책 (Failure & Retry Invariants)

1. **일시적 오류(Transient Error)**:
   - DB 커넥션 순시 단절, 일시적 네트워크 타임아웃 등은 NATS `NakWithDelay(지수 백오프)`를 통해 재시도.
   - 최대 5회(`MaxDeliver=5`)까지 시도하며, 대기 시간은 200ms부터 시작하여 최대 5초까지 2배씩 증가.
2. **영구적 오류(Poison Pill)**:
   - 잘못된 JSON 페이로드, 필수 필드 누락 등은 재시도해도 성공할 수 없음.
   - 5회 초과 시 NATS `msg.Term()`을 호출하여 해당 메시지를 영구 축출하고 에러 로그를 남김.
3. **분산 락 타임아웃**:
   - Valkey 락 대기 루프는 `time.Sleep`을 쓰지 않고 `select { case <-ctx.Done(): ... }`의 Non-blocking 타이머 패턴을 준수하여 컨텍스트 만료 시 즉시 리소스를 해제.
