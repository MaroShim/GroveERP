# Grove Refactoring History & Next Trajectory (`notes/REFACTORING_AND_ROADMAP.md`)

이 문서는 최근 완료된 핵심 구현 및 엔지니어링 리팩토링 내역과, 도메인 확장 이전에 반드시 선행되어야 할 **기반 인프라 점검 체크리스트**, 그리고 **Milestone 2 차기 도메인 기능 후보들**을 정리합니다.

---

## 1. 최근 완료된 핵심 구현 내역 (Completed Milestones)

### ① Track 1 4단계 파이프라인 완수
* **Step 1: 대시보드 실시간 관측성 확장 (`f185039`)**:
  - `[INV.04] Live Inventory Stock Levels`: 품목별 총 재고, 선점 수량, 가용 수량 및 품절 상태 배지 실시간 가시화 (5초 htmx 폴링).
  - `[ACC.05] Double-Entry Accounting Ledger`: 주문 발생 시 자동 생성된 분개 전표의 차변(`1100 매출채권 Dr`)과 대변(`4100 상품매출 Cr`)이 100% 일치하는 회계 장부 실시간 시각화.
  - `InventoryBridge.ListInventory` 및 `BillingBridge.ListInvoices` 추가 및 mock 완비.
* **Step 2: 원클릭 데모 데이터 멱등 주입기 (`f9de731`)**:
  - `internal/db/seeder.go`: 하드웨어 카탈로그 5종(MacBook Pro, Dell 4K, Keychron 등), 초기 기준 재고(30~150개), 제네시스 주문/분개 전표 1초 원클릭 주입.
  - `grove dev seed` 및 `grove db seed` CLI 연동, 중복 실행 시 100% 멱등(Idempotent) 스킵.
* **Step 3: Rule 28 환경 자가진단 엔진 (`f317428`)**:
  - `grove doctor`: Go 1.22+ 런타임, Docker 데몬, Protobuf(`protoc`), Kitex, Buf 툴체인 및 9대 핵심 인프라 포트(`:8080`, `:5432`, `:3306`, `:6379`, `:4222`, `:8500`, `:8090`, `:16686`, `:4317`) 실시간 프로브.
  - 터미널 ANSI 컬러 리포트(`[OK]`, `[WARN]`, `[FAIL]`) 및 즉시 조치 가이드라인(`-> Fix: Run 'grove dev up'`) 제공.
* **Step 4: 공식 패키징 & 멀티콜 단일 바이너리 아키텍처 문서화 (`153483a`, `0885fe4`)**:
  - 공식 Apache 2.0 `LICENSE` 및 고품질 `README.md` 작성.
  - `doc/MULTI_CALL_BINARY_PATTERN.md`: 과거 `MS2`의 다중 바이너리 분리 실패 경험과 단일 멀티콜 바이너리 수렴 과정을 상세히 기록.

### ② Rule 13 고성능 엔지니어링 7대 원칙 안착
- 단조 증가 ULID(`internal/id`: `ord_`, `inv_`, `evt_`, `je_`, `jl_`)로 RDBMS B-Tree 파편화 원천 제거.
- `CreateWithOutbox` 단일 원자적 `BEGIN...COMMIT` 트랜잭션으로 2PC 없는 분산 정합성 확보.
- REST 응답 및 NATS 페이로드에 Bytedance Sonic SIMD JSON 일원화.
- Uber Zap 제로할당 구조화 로거 + `logger.WithContext(ctx)` trace_id 결합.
- 대시보드 5초 폴링 대응 3초 TTL 인메모리 슬라이딩 윈도우 캐시.
- Valkey Non-blocking 타이머 분산 락 및 Rueidis L1 Client-Side Caching (0ms 룩업).

---

## 2. 도메인 확장 전 필수 점검 과제 (Pre-Domain Inspection Checklist)

본격적인 복잡한 비즈니스 규칙(Saga 롤백, 여신 한도, 자동 발주 등)을 올리기 전에 **기반 인프라와 뼈대(Plumbing & Foundations)에 유격이 없는지 실측 점검**해야 합니다:

### [x] 과제 1: 실제 로컬 인프라(`grove dev up`) 기반 라이브 E2E 스모크 테스트 및 고성능 정산 검증 (완료)
* **목적**: Mock 기반 단위 테스트를 넘어 실제 컨테이너 7대 위에서 단 하나의 E2E 체인이 정상 동작하는지 최종 실측.
* **완료 내역 (`03d2063`, `8c086cf`, `96ab28b`, `8f5d893`)**:
  1. `grove dev up` 7대 컨테이너 기동 및 `grove doctor` 100% 정상 판정.
  2. `grove bench` 단일 거래 및 동시 부하(20 워커, 10초, 206 TPS) E2E 완결 실측.
  3. `DeductStock` 멱등성 보장(`ExistsByReference`) 및 NATS 지수 백오프(`MaxDeliver=5`)로 재전송 경합 원천 차단.
  4. Outbox 비동기 파이프라이닝 및 16 워커 풀 구축으로 정산 지연 305ms 달성 (100% 인보이스 일치).

### [ ] 과제 2: 듀얼 스토리지(MariaDB) 패리티 점검
* **목적**: Rule 2에 따라 `DB_DRIVER=mariadb`로 전환 시에도 마이그레이션, 시딩, 원자적 쓰기가 동일하게 동작하는지 확인.

### [ ] 과제 3: OpenTelemetry & Jaeger 분산 추적 시각화 확인
* **목적**: `http://localhost:16686` (Jaeger UI)에서 Gateway ➔ Kitex RPC ➔ DB로 이어지는 단일 요청의 Span Waterfall 그래프가 끊김 없이 전파되는지 확인.

### [ ] 과제 4: 회계 원장(Ledger) 불변성 및 방어 제약조건 점검
* **목적**: `journal_entries` 및 `journal_lines` 테이블에 대한 임의 수정/삭제 방지 및 `DebitSum == CreditSum` 대차평균 제약 확인.

---

## 3. Milestone 2 차기 도메인 기능 후보 (Domain Backlog)

기반 점검 완료 후 착수할 4대 엔터프라이즈 도메인 기능 후보입니다:

### 1순위: 주문 취소 및 Saga 보상 트랜잭션 (Cancellation & Reversal)
* **목표**: 실패하거나 취소된 거래의 완벽한 롤백 및 회계 정합성 확보.
* **스펙**:
  - `POST /api/orders/:id/cancel` 엔드포인트.
  - 재고 보상(Compensation): 선점/차감된 재고 복구 (`ReleaseStock`).
  - 회계 역분개(Reversal Journal): 기존 전표를 상쇄하는 역분개선 발행 (`4100 상품매출 Dr` / `1100 매출채권 Cr`).
  - NATS JetStream `order.cancelled` 이벤트 발행.

### 2순위: 안전재고 알림 및 자동 보충 발주 (Low-Stock Alert & Restock)
* **목표**: 재고 고갈 방지 및 자동 발주 트리거.
* **스펙**:
  - 품목별 `safety_stock_threshold` (예: 10개) 설정.
  - 주문 차감 후 잔여 수량이 임계치 이하로 떨어지면 NATS `inventory.low_stock` 이벤트 발행.
  - 대시보드 `[INV.04]`에 `[WARNING: REORDER NEEDED]` 배지 점등 및 원클릭 입고 버튼 제공.

### 3순위: 비동기 백그라운드 알림 워커 (Worker / Email Dispatcher)
* **목표**: 과거 `MS2` 프로젝트의 결손 과제였던 `email-worker`의 공식 구현.
* **스펙**:

  - `order.created`, `billing.invoice_created` 이벤트를 구독하여 이메일/웹훅 비동기 발송.
  - 지수 백오프 및 DLQ(Dead Letter Queue) 재시도 보장.

### 4순위: Customer(거래처) 마스터 및 여신 한도(Credit Limit) 통제
* **목표**: B2B ERP의 핵심 업무 규칙인 외상 매출 한도 통제.
* **스펙**:
  - 거래처 마스터 관리 API 및 DB 테이블.
  - 주문 생성 시 거래처 미수금 잔액 대조 후 여신 한도 초과 시 주문 승인 거절(`400 Credit Limit Exceeded`).
