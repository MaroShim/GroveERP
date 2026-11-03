# Grove Pitfalls & Engineering Tricks (`notes/PITFALLS_AND_TRICKS.md`)

이 문서는 Grove 코드베이스에서 작업할 때 다른 기계의 개발자나 AI가 섣불리 건드렸다가 컴파일 에러, 런타임 패닉, 데이터 레이스, 테스트 실패를 겪기 쉬운 **미묘한 지뢰밭(Landmines)과 특수한 아키텍처 트릭**을 기록합니다.

---

## 1. 테스트 환경에서의 샌드박스 네트워크 격리 (Localhost Loopback Isolation)

* **상황**: AI 샌드박스 보안 환경(`BypassSandbox: false`)에서는 로컬 루프백(`127.0.0.1` 또는 `localhost`) TCP 다이얼이 OS 레벨에서 `operation not permitted` 에러로 즉각 차단됩니다.
* **지뢰밭**:
  - `httptest.NewServer` 또는 실제 PostgreSQL/MariaDB/PocketBase로의 연결을 시도하는 테스트에서 연결 에러 발생 시 `t.Fatalf`를 호출하면 로컬 머신에서는 통과하던 테스트가 샌드박스 CI 파이프라인에서 완전히 깨집니다.
* **해결 트릭 (Graceful Skip)**:
  - 라이브 인프라나 루프백 소켓 연결 실패 시 반드시 `t.Skipf`로 우아하게 스킵하도록 작성하십시오:
    ```go
    repo, err := NewRepository(ctx, driver, dsn)
    if err != nil {
        t.Skipf("skipping live db test, connection failed: %v", err)
        return
    }
    ```
  - 단위 테스트는 항상 In-Memory Mock 구조체(`mockInventoryRepo`, `mockBridge` 등)를 기반으로 작성하여 네트워크 I/O 없이도 100% 통과하도록 격리하십시오.

---

## 2. Protobuf IDL 단일 진실 공급원(SSOT)과 Kitex 스텁 관리 [INVARIANT:ProtobufSSOT]

* **상황**: 서비스 간 통신 인터페이스나 모델을 확장할 때 발생하기 쉬운 실수입니다.
* **지뢰밭**:
  - `kitex_gen/inventory/v1/inventory.pb.go`나 `kitex_gen/..._grpc.pb.go` 생성 파일을 직접 열어서 수동으로 구조체나 메서드를 덧붙이는 행위는 절대 금지됩니다.
  - 수동으로 편집하면 이후 `grove idl gen` 명령어가 실행되는 순간 수동 변경점이 전부 덮어써져 사라지며, Kitex RPC 클라이언트와 gRPC 서버 스텁 간의 메서드 시그니처 불일치로 컴파일이 깨집니다.
* **해결 트릭**:
  1. 반드시 원본 계약 파일인 `idl/proto/<domain>/v1/<domain>.proto`를 수정합니다.
  2. `./bin/grove idl gen`을 실행하여 Kitex 및 gRPC 스텁을 일괄 재컴파일합니다.
  3. 인터페이스가 확장되면 `gateway/dashboard_test.go`와 `internal/event/consumer_test.go` 내의 mock 구조체(`mockInventoryBridge`, `mockBillingBridge` 등)에도 해당 메서드를 즉시 추가해야 전체 패키지 빌드가 통과합니다.

---

## 3. 단일 원자적 트랜잭션 `CreateWithOutbox` 준수 [INVARIANT:HighThroughputBaseline]

* **상황**: 주문 결제나 상태 변경 시 비즈니스 데이터와 NATS 전파용 Transactional Outbox 이벤트를 DB에 기록할 때.
* **지뢰밭**:
  - 주문 INSERT를 커밋한 후, 별도의 DB 커넥션이나 고루틴에서 Outbox 이벤트를 INSERT하려 하면 프로세스 크래시 시 "주문은 DB에 들어갔는데 이벤트는 영영 발행되지 않는" 분산 데이터 불일치가 발생합니다.
* **해결 트릭**:
  - 반드시 동일한 DB 트랜잭션(`tx`) 내에서 비즈니스 레코드와 outbox 레코드를 한 번에 원자적으로 커밋하는 `CreateWithOutbox` 메서드를 사용하십시오:
    ```sql
    -- 단일 BEGIN ... COMMIT 트랜잭션 내에서 동시 커밋
    INSERT INTO orders (...) VALUES (...);
    INSERT INTO outbox_events (...) VALUES (...);
    ```

---

## 4. Rueidis Client-Side Caching (L1/L2) 무효화 타이밍

* **상황**: Rueidis는 Redis 6+의 Client-Side Caching(CSC) 프로토콜을 활용하여 서버의 로컬 RAM(L1)에 핫스팟 데이터를 캐싱(0ms 룩업)합니다.
* **지뢰밭**:
  - 상품 가격 수정이나 재고 선점/차감이 발생했을 때 L1 캐시를 즉시 능동 무효화(`Invalidate` 또는 `Delete`)하지 않으면, 5초 동안 오래된 재고/가격 데이터가 반환되어 초과 판매(Over-selling)가 발생할 수 있습니다.
* **해결 트릭**:
  - 쓰기/수정 작업이 성공한 직후에는 반드시 연관된 캐시 키(`cache:inventory:item:<id>`, `cache:product:<id>`)를 즉시 삭제하거나 변경 이벤트를 발행하여 L1 로컬 캐시를 플러시해야 합니다.

---

## 5. 회계 복식부기 대차평균 무결성 규칙 (Debit == Credit)

* **상황**: `services/billing`에서 전표(`journal_entries`)와 분개선(`journal_lines`)을 기록할 때.
* **지뢰밭**:
  - 대변(Credit) 합계와 차변(Debit) 합계가 단 1원이라도 어긋나면 회계 원장으로서의 가치를 상실합니다.
* **해결 트릭**:
  - 전표 생성 함수(`CreateJournal`) 진입 시 가장 먼저 모든 분개선의 차변 총합과 대변 총합을 대조하고, 불일치할 경우 즉시 쓰기를 거부하고 에러를 반환하는 불변식 검증을 엄격히 유지하십시오:
    ```go
    var debitTotal, creditTotal int64
    for _, line := range lines {
        debitTotal += line.DebitAmount
        creditTotal += line.CreditAmount
    }
    if debitTotal != creditTotal {
        return fmt.Errorf("unbalanced journal entry: debit %d != credit %d", debitTotal, creditTotal)
    }
    ```

---

## 6. Git 커밋 및 도구 실행 시 `BypassSandbox: true` 필수

* **상황**: AI 에이전트의 샌드박스 격리 모드.
* **지뢰밭**:
  - `git commit`이나 `docker`, `git push`와 같은 명령어는 기본 샌드박스 모드(`BypassSandbox: false`)에서 권한 에러(Operation not permitted)가 발생합니다.
* **해결 트릭**:
  - Git 작업 및 Docker 관련 CLI 실행 시에는 반드시 `BypassSandbox: true` 플래그를 설정하여 사용자 승인을 거쳐 실행해야 합니다.
  - 반면, 일반 빌드(`go build`)와 로컬 단위 테스트(`go test`)는 표준 샌드박스 모드(`BypassSandbox: false`)에서 문제없이 완벽히 동작해야 합니다.

---

## 7. NATS JetStream Poison Pill과 무제한 재전송(Unbounded Redelivery) 지뢰밭

* **상황**: 주문 정산 비동기 컨슈머(`OrderFulfillmentConsumer`)가 일시적/영구적 에러(잘못된 페이로드, DB 타임아웃 등)를 만났을 때.
* **지뢰밭**:
  - NATS Push Consumer 설정에 `MaxDeliver` 한도를 두지 않거나 기본값(`-1`, 무제한)으로 방치하면, 1건의 영구 실패 메시지가 `max_ack_pending` 윈도우를 차지한 채 무한히 재전송을 유발합니다.
  - 이로 인해 이후에 들어온 수천 건의 정상 이벤트가 처리되지 못하고 큐 뒤편에 갇혀버리는 독약 메시지(Poison Pill) 병목이 발생합니다.
* **해결 트릭**:
  - `MaxDeliver(5)`로 최대 재시도 횟수를 명시하고, 재시도 시 즉시 재배달하지 않고 지수 백오프(`NakWithDelay`)를 적용합니다.
  - 최대 시도 횟수를 초과한 메시지는 NATS에 즉시 종료(`msg.Term()`) 신호를 보내어 큐에서 축출해야 합니다.
  - 이미 NATS 서버에 생성되어 있던 기존 Durable Consumer와의 설정 불일치(Config Mismatch)를 방지하기 위해, 컨슈머 시작 시 `ensureConsumerPolicy()`로 정책을 자동 화해(Reconcile)하십시오.

---

## 8. 이벤트 재전송 시 재고 선점 탈취(Reservation Theft) 지뢰밭

* **상황**: 네트워크 순시 지연 등으로 동일한 `order.created` 이벤트가 NATS에서 중복 배달(Redelivery)되었을 때.
* **지뢰밭**:
  - `DeductStock`이 멱등(Idempotent)하지 않고 무조건 `reserved_quantity`를 차감하면, 이미 앞선 배달에서 자신의 선점 수량을 소진한 상태에서 **동일 주문이 다른 정상 주문의 선점 수량까지 갉아먹는(Theft)** 치명적인 정합성 왜곡이 발생합니다.
  - 결국 뒤따라온 정상 주문은 자신의 선점 수량이 도난당해 `insufficient reserved stock to deduct` 에러를 뿜으며 정산이 영구 실패합니다.
* **해결 트릭**:
  - `DeductStock` 실행 시 반드시 분산 품목 락(`lock:inventory:item:*`)을 먼저 획득합니다.
  - 락 보호 하에서 `inventory_transactions` 테이블에 동일 `order_id`에 대한 `OUTBOUND` 출고 이력이 이미 존재하는지(`ExistsByReference`)를 즉시 확인합니다.
  - 이미 출고된 이력이 있다면 추가 차감 없이 성공(`Success: true`)을 즉시 반환하여 멱등성을 완벽히 보장하십시오.
