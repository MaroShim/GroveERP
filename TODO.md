# Grove Task Backlog & Execution Checklist (`TODO.md`)

> **상위 전략 문서**: [`ROADMAP.md`](file:///Users/maro/Projects/grove/ROADMAP.md)  
> **엔지니어링 원칙**: Radical KISS, Deletion-First, 100% Hermetic Test Pass (`go test -race ./...`)  
> **규칙 안내**: 작업 완료 시 해당 항목의 체크박스(`[ ]` ➔ `[x]`)를 갱신합니다.

---

## 1. Phase 2A: Architectural Subtractions (KISS & 복잡도 제거)

### [ ] 1.1 `shmipc-go` 무복사 공유메모리 가속 유지 및 Hertz Gateway IPC 옵션 고도화
- [ ] Linux 환경에서 `shmipc-go` 제로카피 공유 메모리 IPC 지속 지원 및 안정화 (`--enable-shmipc`, `--transport=shmipc`)
- [ ] Hertz Gateway ➔ 백엔드 Kitex RPC 클라이언트 간 `shmipc` 세션 매니저 연결 풀링 검증 및 튜닝
- [ ] Hertz HTTP 서버 자체에 UDS/커스텀 리스너(`server.WithListener`) 바인딩 옵션 지원 검토 (Ingress ➔ Hertz 간 로컬 IPC 가속)
- [ ] macOS/개발 환경: 무중단 자동 UDS 폴백(`transport_fallback.go`) 지속 보장 및 경고 로그 간소화
- [ ] `internal/ipc` 리눅스/다윈 크로스 컴파일 및 레이스 컨디션 검증 (`go test -race ./internal/ipc/...`)

### [-] 1.2 PocketBase 외부 의존 제거 및 Gateway 내장 Auth 통합 (Postponed)
> **보류 사유 (아키텍처 결정)**: GEMINI.md Rule 1(PocketBase 격리 IdP 원칙)에 따라 인증 레이어(계정/토큰)와 ERP 도메인 레이어(주문/원장)의 DB를 물리적으로 격리하여 관심사를 분리하고 보안 및 결합도를 낮추기 위해 현행 구조를 유지합니다.
- [ ] (Postponed) 메인 RDBMS(`internal/db/migrations`)에 `users` 및 `user_roles` 테이블 goose DDL 작성
- [ ] (Postponed) `sqlc.yaml`에 `users` 쿼리 추가 및 pgx/mysql 코드 생성 (`grove db generate` or `sqlc generate`)
- [ ] (Postponed) `gateway/middleware`: Argon2id 패스워드 해싱 및 비밀번호 검증 모듈 구현
- [ ] (Postponed) `gateway/middleware`: 자체 JWT (HS256/RS256) 토큰 발급 및 서명 검증 미들웨어 구현
- [ ] (Postponed) `gateway/handler`: `/api/auth/login`, `/api/auth/refresh`, `/api/auth/me` 엔드포인트 구현
- [ ] (Postponed) `deploy/docker/docker-compose.yml`: `pocketbase` 서비스 정의 제거 (컨테이너 1개 감축)
- [ ] (Postponed) `cmd/grove`: `grove dev` 관리 대상에서 `pocketbase` 컨테이너 제외
- [ ] (Postponed) `gateway/middleware/auth_test.go`: 내장 인증 단위/통합 테스트 작성

### [x] 1.3 로컬 Ingress 단순화 (Hertz Gateway 직접 수용)
- [x] 로컬 개발 환경(`APP_ENV=local` / 기본 설정) 시 Hertz Gateway가 직접 `:8080` 포트 수용 및 Direct Ingress 엔드포인트 출력
- [x] Traefik 구동 여부와 관계없이 게이트웨이 및 대시보드가 정상 작동하도록 독립성 보장
- [x] Traefik은 `docker-compose.yml`에서 `profiles: ["ingress"]`로 분리하여 로컬 포트 충돌 방지 및 Nomad 전용 매니페스트로 축소
- [x] `grove dev up` 시 기본 7대 컨테이너만 기동하며, `--ingress` 플래그로 필요 시에만 선택적 가동 가능

---

## 2. Phase 2B: Enterprise Transaction & Ledger Hardening (엔터프라이즈 정합성)

### [x] 2.1 분산 보상 트랜잭션 오케스트레이터 (Saga Compensation) (완료)
- [x] `gateway/handler`: 주문 취소 엔드포인트 `POST /api/orders/:id/cancel` 및 대시보드 `POST /dashboard/orders/:id/cancel` 추가
- [x] `services/order`: 주문 상태 전이 검증 (`PENDING` or `CONFIRMED` ➔ `CANCELLED`, 이미 취소된 주문 거절)
- [x] `services/inventory`: 선점/차감 재고 복원 RPC/브릿지 구현 (`InventoryBridge.RestoreStock`, `RestoreInventory` DDL/쿼리)
- [x] `services/billing`: 기존 매출 전표 상쇄용 역분개 전표(`CreateReversal`, `CreateReversalJournalEntry`) 원자적 생성
- [x] NATS JetStream / Outbox: `order.cancelled` 이벤트 토픽 발행 및 아웃박스 디스패처 연동
- [x] 웹 대시보드(`gateway/web`): 주문 목록 테이블에 [Cancel] 버튼 및 실시간 상태 변경(htmx) 연동
- [x] 주문 취소 및 Saga 보상 트랜잭션 단위/통합 테스트 및 Hermetic Step 7 연동 검증 완료

### [x] 2.2 회계 원장 절대적 불변성(WORM) 및 대차평균 엄격 강제 (완료)
- [x] DDL 레벨 제약: `00004_immutable_ledger.sql` 작성으로 `journal_entries` 및 `journal_lines` 테이블에 대한 `UPDATE`/`DELETE` 금지 DB 트리거(PostgreSQL / MariaDB) 영구 적용
- [x] Repository 계층: `BillingRepository` 인터페이스에서 전표 수정/삭제 메서드 원천 배제 및 `ValidateJournalEntry` SSOT 검증 모듈 추가
- [x] `services/billing`: `CreateJournalEntry` 진입 시 `DebitSum == CreditSum == TotalAmount` 대차평균 일치 assertion 검증 엄격화 (불일치 시 `ErrUnbalancedJournalEntry`, 비정상 라인 시 `ErrInvalidJournalEntry` 반환)
- [x] 장부 수정 요구 시 오직 신규 '역분개 전표(Reversal Entry)' 발행을 통해서만 가능하도록 `CreateReversalJournalEntry` 표준 API 구현
- [x] 대차 불일치 차단, 음수/단일라인 차단, WORM DB 트리거 차단, 역분개 대차평형 단위/통합 테스트 작성 완료 (`services/billing`, `internal/db`)

### [x] 2.3 완전 무결 인메모리 E2E 하네스 (`grove test --hermetic`) (완료)
- [x] `cmd/grove`: `grove test --hermetic` CLI 서브커맨드 추가
- [x] Docker 컨테이너(DB, Redis, NATS) 없이 순수 Go 메모리(`internal/hermetic`) 위에서 동작하는 E2E 러너 구축
- [x] 주문 생성 ➔ 재고 선점 ➔ 아웃박스 발행 ➔ NATS 수신 ➔ 실재고 차감 ➔ 분개장 생성의 1회 왕복을 마이크로초(163µs, 목표 < 1초) 단위로 초고속 완결 검증
- [x] Makefile에 `make test-hermetic` 추가하여 외부 인프라 없는 고속 회귀 테스트 보장 완료

---

## 3. Phase 2C: Live Verification & Quality Assurance (실기 검증)

### [x] 3.1 로컬 인프라 실기동 라이브 스모크 테스트
- [x] `grove dev up`으로 7대 컨테이너(Consul, Valkey, Postgres, MariaDB, NATS, PocketBase, Jaeger) 기동 확인
- [x] `grove doctor` 실행하여 모든 포트 상태 및 툴체인 정상 검증 완료
- [x] `grove db migrate --driver=postgres` 실행하여 최신 DDL 적용 확인
- [x] `grove dev seed` 실행하여 5종 상품, 재고, 제네시스 전표 멱등 주입 확인
- [x] `grove run --mode=monolith` 기동 및 `/livez`, `/readyz`, `/dashboard` HTTP 200 정상 응답
- [x] UI/API에서 신규 주문(`ord_01M403K7GXMWKXT1FWM1AM8BN4`) 실행 ➔ Outbox 발행 ➔ NATS JetStream ➔ 재고 차감(30 ➔ 28) 및 복식부기 원장(차변/대변 ₩4,380,000) 실시간 반영 확인
- [x] `OrderRepository.ListRecent` 구현 및 대시보드 주문 목록 실시간 렌더링 연동

### [x] 3.2 듀얼 스토리지 MariaDB 패리티 검증 (완료)
- [x] `DB_DRIVER=mariadb` 환경변수 설정 및 CLI 지원 완료
- [x] `grove db migrate --driver=mariadb` 마이그레이션 정상 실행 확인 (버전 4 완료)
- [x] `grove dev seed` 데모 데이터 주입 정상 실행 확인 (카탈로그, 재고, 전표 멱등 주입)
- [x] `CreateWithOutbox` 단일 트랜잭션 정상 커밋, NATS 전파, 재고 차감 및 복원(Saga 보상) 실기 검증 완료

### [x] 3.3 OpenTelemetry & Jaeger 분산 추적 시각화 점검 (완료)
- [x] `grove run --mode=monolith --enable-tracer` 실행
- [x] API 호출 및 대시보드 주문 실행 후 `http://localhost:16686` (Jaeger UI API) 접속 및 `grove-monolith` 서비스 확인
- [x] Gateway ➔ Kitex RPC ➔ DB 계층 간 Trace ID 및 Span Waterfall 연결 및 정상 전파 검증 완료

---

## 4. Phase 3: Advanced Domain Expansion (차기 도메인 기능)

### [ ] 4.1 안전재고 알림 및 자동 보충 발주 (Low-Stock Alert & Restock)
- [ ] `inventory` 테이블에 `safety_stock_threshold` 컬럼 추가
- [ ] 재고 차감 시 가용 재고가 임계치 미만일 경우 NATS `inventory.low_stock` 이벤트 발행
- [ ] 웹 대시보드 `[INV.04]` 패널에 `[WARNING: REORDER NEEDED]` 배지 점등
- [ ] 관리자 화면에서 원클릭 입고/발주 처리 버튼(`POST /api/inventory/:id/restock`) 구현

### [ ] 4.2 비동기 백그라운드 알림 워커 (Email/Webhook Dispatcher)
- [ ] NATS JetStream의 `order.created`, `order.cancelled` 컨슈머 워커 프로세스 구현
- [ ] 알림 발송 실패 시 최대 3회 지수 백오프(Exponential Backoff) 재시도 로직
- [x] 최종 실패 메시지를 보관하는 DLQ(Dead Letter Queue) 구축 및 모니터링 로그 출력 (완료)

### [ ] 4.3 B2B 거래처(Customer) 관리 및 여신 한도(Credit Limit) 통제
- [ ] `customers` 테이블 DDL 및 Repository 인터페이스 정의
- [ ] 거래처별 여신 한도(`credit_limit`) 및 현재 미수금 잔액(`outstanding_balance`) 관리
- [ ] 주문 승인 단계에서 `outstanding_balance + order_amount > credit_limit` 검사
- [ ] 여신 한도 초과 시 `400 Credit Limit Exceeded` 거절 및 사유 반환

---

## 5. Phase 4: Production Scale & Traffic Surge Hardening (트래픽 폭증 및 대규모 확장)

### [x] 5.1 RDBMS 조회 분산 및 Read Replica 라우팅 & Rueidis CSC 데이터 로컬리티
- [x] `RepositoryConfig`에 `ReadReplicaDSNs` 목록 및 라운드로빈 커넥션 풀 지원 추가 (`internal/db/factory.go`)
- [x] Repository 조회(`Get`, `List`) 쿼리를 Read Replica로 분기하고 쓰기(`Create`, `Update`, `Outbox`)는 Master로 분리 라우팅 (`internal/db/repo_postgres.go`, `internal/db/repo_mariadb.go`)
- [x] Rueidis Client-Side Caching (CSC) L1 인메모리 로컬리티 & RESP3 Invalidation 브로드캐스트 엔진 구현 (`internal/cache/cache.go`, `services/product`, `services/inventory`)
- [x] Singleflight 캐시 스탬피드(Cache Stampede) 방지 엔진 결합 (`GetOrCompute`)
- [x] 미션 컨트롤 웹 대시보드 L1 CSC 로컬리티 히트율 및 Zero-Network 메트릭 카드 연동 (`gateway/web/templates/partials.html`, `gateway/handler/dashboard.go`)

### [ ] 5.2 초고속 핫딜 재고 선점 엔진 (Valkey Lua Atomic `DECRBY`)
- [ ] 한정판/특가 상품 등 단일 품목 경합 시 분산 락(Spin-lock/대기) 병목 해소를 위한 Redis Lua 스크립트 작성
- [ ] Redis Lua 스크립트로 인메모리 재고 원자적 검사 및 차감(`stock >= qty ? DECRBY : ERR`) 구현 (~10,000 TPS)
- [ ] 선점 성공 분에 한해 비동기 Outbox 큐로 이관하여 RDBMS `inventory` 실원장에 일괄 반영

### [ ] 5.3 초저지연 Outbox 푸시 파이프라인 (PostgreSQL `LISTEN / NOTIFY`)
- [ ] `outbox_events` 테이블 삽입 시 `pg_notify('outbox_channel', id)` 트리거 추가
- [ ] Outbox 디스패처에 PostgreSQL `LISTEN` 커넥션 리스너를 결합하여 이벤트 발생 즉시 NATS 스트리밍
- [ ] 기존 100~200ms 폴링 대기시간을 제거하고 E2E 거래 종결 지연을 250ms에서 50ms 미만으로 단축

### [ ] 5.4 대규모 주문 분산 파티셔닝 / 샤딩 검토
- [ ] `orders` 및 `outbox_events` 테이블의 월별/연도별 Range 파티셔닝 DDL 작성
- [ ] 테넌트/지역 기반 샤딩 키 설계 및 샤딩 프록시 호환성 검토

---

## 6. Phase 5: Performance Tuning & Event Pipeline (성능 및 파이프라인 고도화)

> 권장 진행 순서: Track A (파이프라인 안정화) ➔ Track B (스토리지/추적 점검) ➔ Track C (Saga 도메인 확장)

### [x] 6.0 부하 측정에서 발견된 선행 결함 및 1차 최적화 (완료)
- [x] 대시보드 주문이 `ReserveStock` 결과를 무시하여 재고 없이도 수락되던 결함 수정 (`24c6185`)
- [x] 컨슈머 무제한 즉시 재전달로 인한 `max_ack_pending` 독점(poison pill) 수정: `MaxDeliver(5)` + 지수 백오프 + `Term` (`24c6185`)
- [x] 정산 누락 원인 규명 및 수정: 근본 원인은 `AckWait`(5초) 만료로 인한 중복 전달 + 비멱등 `DeductStock` (주문 4,365건 중 송장 3,989건 유실 버그 해소)
- [x] 컨슈머 멱등성 확보: `DeductStock`이 `inventory_transactions`의 `OUTBOUND` + `reference_id = 주문 ID` 존재 여부를 품목 락 하에서 선확인 (`96ab28b`)
- [x] `AckWait`/`max_ack_pending` 정비: 5초/1,000 ➔ 30초/256, 기존 durable 컨슈머 설정도 시작 시 갱신 (`96ab28b`)
- [x] 라이브 재검증(수정 후, 20워커/10초): 주문 4,027건 ➔ 송장 4,027건(100%), 컨슈머 재시도/폐기 0건 확인
- [x] **[Track A.1] Outbox 디스패처 처리량 개선 및 적응형 폴링 (`8f5d893`)**:
  - 건별 `PublishMsg` 대신 `PublishMsgAsync` + `future.Ok()` 파이프라이닝 적용
  - 기본 배치 크기 상향 (50 ➔ 200) 및 옵션 설정 가능화 (`WithBatchSize`)
  - 배치가 가득 찬 경우 즉시 재폴링하는 적응형 폴링(Adaptive Polling) 구현
  - 기본 폴링 주기 단축 (500ms ➔ 100ms, `WithInterval`)
- [x] **[Track A.2] NATS Fulfillment Consumer 동시성 워커 풀 (`8f5d893`)**:
  - 크기 256의 버퍼 채널과 16개 동시성 워커 풀(`WithWorkerCount`) 적용으로 단일 스레드 직렬화 병목 해소
  - `grove bench` 검증: 정산 잔여 지연(Backlog Drain) ~30초 ➔ 305ms로 대폭 단축 완료

---

### [ ] Track A: 성능 및 이벤트 파이프라인 후속 보강 (Immediate Next)
- [x] **A.1 Outbox 다중 인스턴스 안전성 (`FOR UPDATE SKIP LOCKED`)**:
  - `ListPending` 쿼리에 `FOR UPDATE SKIP LOCKED` 적용 (PostgreSQL / MariaDB 방언별 sqlc 코드 갱신)
  - 디스패처 다중 인스턴스 동시 구동 시 중복 발행 없음을 검증하는 동시성 테스트(`TestOutboxDispatcher_ConcurrentMultiInstance`) 작성 및 100% 통과
- [x] **A.2 `outbox_events` 부분 인덱스(Partial Index) 추가**:
  - 아웃박스 누적 시 풀스캔 방지를 위한 goose 마이그레이션 (`00003_outbox_partial_index.sql`) 적용
  - PostgreSQL 조건부 부분 인덱스(`idx_outbox_events_pending ... WHERE status = 'PENDING'`) 및 MariaDB 복합 인덱스(`status, created_at`) 양방향 적용 완료
- [ ] **A.3 벤치마크 사전 재고 자동 주입 및 편의성 개선**:
  - `grove bench --concurrency` 실행 시 대상 품목의 재고를 자동 검사하고 필요 시 사전 충전하는 플래그/옵션 추가
  - Outbox `PENDING` 건수 직접 진단 확인 로직 보강
- [x] **A.4 DLQ(Dead Letter Queue) 스트림 연동 및 3단계 복원력 파이프라인 (완료)**:
  - 최대 재시도 초과 독약 메시지를 별도 DLQ 스트림(`GROVE_EVENTS_DLQ`)과 KeyValue 버킷(`grove_dlq_records`)에 안전 격리
  - 지능형 오류 분류기(`IsPermanentError`) 및 백그라운드 지연 자동 재시도 데몬(`AutoReplayer`) 구축
  - CLI(`grove events dlq`), REST API(`/api/events/dlq`), Swagger UI, 웹 대시보드(`[DLQ.06]`) 실시간 제어 인터페이스 구축
  - 밀폐 인메모리 Step 8 테스트 검증 및 전용 운영 가이드(`doc/DEAD_LETTER_QUEUE.md`) 완비

---

### [ ] Track B: 기반 인프라 및 패리티 점검 (Foundations & Parity)
- [x] **B.1 듀얼 스토리지 MariaDB 패리티 검증 (완료)**:
  - `DB_DRIVER=mariadb` 환경변수로 goose 마이그레이션, 시딩, `CreateWithOutbox`, 주문/취소 트랜잭션 100% 동일 동작 확인
- [x] **B.2 OpenTelemetry & Jaeger 분산 추적 시각화 점검 (완료)**:
  - `grove run --enable-tracer` 실행 후 `:16686` (Jaeger UI API)에서 Gateway ➔ Kitex RPC ➔ DB 간 Trace Span Waterfall 정상 전파 검증
- [x] **B.3 회계 원장(Ledger) 불변성 제약조건 점검 (완료)**:
  - `journal_entries` 및 `journal_lines` 테이블에 대한 DDL 레벨 수정/삭제 차단 트리거 검토
  - 원장 쓰기 시 `synchronous_commit=off` 적용 금지 및 데이터 영속성 보장 문서화
- [ ] **B.4 DB 풀 크기 튜닝 및 런타임 점검**:
  - 풀 크기(20 / 50 / 100) 부하 비교 후 최적 기본값 결정 (`internal/db/factory.go`)
  - 컨테이너 cgroup 환경에 맞춘 `GOMAXPROCS` (`automaxprocs`) 및 `GOGC` 영향 검토

---

### [ ] Track C: Milestone 2 차기 도메인 기능 개발 (Domain Features)
- [x] **C.1 [1순위] 주문 취소 및 Saga 분산 보상 트랜잭션 (Cancellation & Reversal) (완료)**:
  - `POST /api/orders/:id/cancel` 엔드포인트 구현
  - `InventoryBridge.RestoreStock` 재고 선점/차감 복원
  - `BillingBridge.CreateReversal` 회계 역분개 전표(`4100 상품매출 Dr` / `1100 매출채권 Cr`) 원자적 기표
  - NATS JetStream `order.cancelled` 이벤트 토픽 발행 및 대시보드 htmx 연동
- [ ] **C.2 [2순위] 안전재고 알림 및 자동 보충 발주 (Low-Stock Alert & Restock)**:
  - 품목별 `safety_stock_threshold` 설정 및 잔여 수량 미달 시 NATS `inventory.low_stock` 이벤트 발행
  - 대시보드 `[INV.04]`에 `[WARNING: REORDER NEEDED]` 배지 점등 및 `POST /api/inventory/:id/restock` 원클릭 입고 버튼 구현
- [ ] **C.3 [3순위] B2B 거래처(Customer) 마스터 및 여신 한도(Credit Limit) 통제**:
  - `customers` 테이블 DDL 및 Repository 인터페이스 정의
  - 주문 접수 시 미수금 잔액(`outstanding_balance`) 대조 후 여신 한도 초과 시 `400 Credit Limit Exceeded` 거절 로직 구현
- [ ] **C.4 [4순위] 비동기 백그라운드 알림 워커 (Email/Webhook Dispatcher)**:
  - `order.created`, `order.cancelled` 이벤트를 구독하여 이메일/웹훅 비동기 발송 및 지수 백오프 재시도 처리

---

## 7. Completed Tasks History (완료된 작업 목록)

- [x] **멀티콜 바이너리 아키텍처 구축**: `bin/grove` 단일 바이너리로 모놀리스, RPC 서비스, DB 도구 통합
- [x] **Rule 13 고성능 엔지니어링 7대 원칙 적용**:
  - [x] 단조 증가 ULID(`internal/id`: `ord_`, `inv_`, `evt_`, `je_`, `jl_`) SSOT
  - [x] `CreateWithOutbox` 단일 원자적 `BEGIN...COMMIT` 트랜잭션
  - [x] Bytedance Sonic SIMD JSON 직렬화 일원화
  - [x] Uber Zap 구조화 로깅 및 `trace_id` 결합
  - [x] 대시보드 5초 폴링 대응 3초 슬라이딩 윈도우 인메모리 캐시
  - [x] Valkey Non-blocking 타이머 분산 락 및 Rueidis L1 CSC 0ms 룩업
- [x] **대시보드 실시간 관측성 확장**:
  - [x] `[INV.04] Live Inventory Stock Levels` 실시간 수불부 패널
  - [x] `[ACC.05] Double-Entry Accounting Ledger` 복식부기 원장 패널
- [x] **원클릭 데모 데이터 멱등 주입기**: `grove dev seed` 및 `grove db seed`
- [x] **환경 자가진단 엔진**: `grove doctor` (9대 핵심 포트 및 툴체인 실시간 진단)
- [x] **아키텍처 문서 및 엔지니어링 인계 노트 완비**:
  - [x] `README.md` 및 `LICENSE` (GPL-3.0)
  - [x] `doc/MULTI_CALL_BINARY_PATTERN.md`
  - [x] `notes/` 4대 핸드북 (`ENGINEERING_CONTEXT.md`, `PITFALLS_AND_TRICKS.md`, `REFACTORING_AND_ROADMAP.md`, `README.md`)
  - [x] 레거시 `MS2` 명칭 표준화

---

## 9. Grove Module Architecture (In Progress)

> 설계 문서: [`notes/GROVE_MODULE_ARCHITECTURE_PLAN.ko.md`](notes/GROVE_MODULE_ARCHITECTURE_PLAN.ko.md)

### [ ] 9.1 모듈 아키텍처 도입 및 무수정 분산 배포 경계 확립
- [x] `internal/module`: 자급자족 `Module` 인터페이스(`InitLocal`, `StartWorkers`, `RunRPCServer`, `RegisterRoutes`) 및 `Registry` 구현 (`product`, `inventory`, `order`, `billing`, `customer`)
- [x] `cmd/grove/main.go`: `--modules` 선택적 모듈 로딩 플래그 추가 및 `runMicroservice`에서 NATS Outbox/Fulfillment 워커 자동 구동 복원
- [x] `internal/db/migrations`: 교차 도메인 물리적 외래키(Cross-Domain FK) 분리 마이그레이션 추가 (`00005_decouple_cross_domain_fks.sql` for Postgres & MariaDB)
- [x] `THIRD_PARTY_NOTICES.md`: 외부 도메인 레퍼런스(`iota-sdk`, Apache-2.0) 참고 및 일부 리소스 차용 대비 선제적 라이선스/출처 고지 완비
- [ ] 게이트웨이 라우트(`gateway/router`)의 도메인별 핸들러를 각 `Module.RegisterRoutes`로 위임 확대
- [ ] 모듈별 다국어(`locales`) 및 선언형 RBAC 권한 키 확장 검토
- [ ] import 경계 검사 테스트 및 `grove new module` 스캐폴드 고도화

---

## 10. Clean-Room ERP Domain Modules Expansion (Planned)

> 설계 문서: [`notes/GROVE_CLEANROOM_MODULES_PLAN.ko.md`](notes/GROVE_CLEANROOM_MODULES_PLAN.ko.md)  
> 원칙 (경우 A): 외부 레퍼런스(`iota-sdk`)의 소스 코드는 복사하지 않고 도메인 개념·필드 구성·검증 규칙만 참고하여 Grove 네이티브 스택(`Protobuf + Kitex + sqlc + htmx`)으로 100% 클린룸 재작성 (`THIRD_PARTY_NOTICES.md`에 *"Inspired by domain patterns from iota-sdk"* 예우 명시 완료).

### [ ] 10.1 Phase 1: `crm` & `b2b` 모듈 (거래처·파트너·여신 한도 관리)
- [ ] `idl/proto/customer/v1/customer.proto` 확장: 사업자번호(`tax_id`), 등급(`tier`), 여신 한도(`credit_limit`), 미수금 잔액(`outstanding_balance`), 결제 조건, 영업 리드/딜(Lead/Deal) 메시지 정의 및 `grove idl gen`
- [ ] `internal/db` & `internal/hermetic`: `CustomerRepository` 인터페이스, 인메모리 구현체, goose 듀얼 마이그레이션(Postgres/MariaDB, Cross-FK 없음) 및 `sqlc` 쿼리 작성
- [ ] `services/customer` & `internal/bridge`: `CustomerBridge` 연결, 여신 한도 검사(`CheckCreditLimit`) 및 미수금 증감 로직 구현
- [ ] `gateway/handler/order.go`: 주문 생성 시 `outstanding_balance + order_amount <= credit_limit` 검증 및 초과 시 `400 Credit Limit Exceeded` 반환
- [ ] 웹 대시보드 CRM/거래처 관리 패널(`htmx`) 및 Hermetic E2E 여신 통제 시나리오 추가

### [ ] 10.2 Phase 2: `warehouse` 모듈 (다중 창고·로케이션·수불 및 안전재고 고도화)
- [ ] 창고(`warehouses`), 로케이션(`locations`), 품목별 안전재고 임계치(`safety_stock_threshold`) DDL 및 Protobuf 계약 확장
- [ ] 입고(`Goods Receipt`), 출고(`Goods Issue`), 창고 간 이동(`Stock Transfer`), 실사 조정(`Adjustment`) 수불 원장 구현
- [ ] 가용 재고가 `safety_stock_threshold` 미만일 때 Outbox ➔ NATS `inventory.low_stock` 이벤트 발행
- [ ] 대시보드 `[INV.04]` 패널 `[WARNING: REORDER NEEDED]` 배지 및 원클릭 입고(`POST /api/inventory/:id/restock`) 연동

### [ ] 10.3 Phase 3: `finance` 모듈 (계정과목표·수금/지급·비용 정산)
- [ ] 표준 계정과목표(`chart_of_accounts`: 자산/부채/자본/수익/비용) DDL 및 기본 시드 데이터 구성
- [ ] 매출채권 수금(`Payment Receipt` / AR) 및 매입채무 지급(`Vendor Payment` / AP) 처리 서비스 구현
- [ ] 비용 전표(`Expense Claim`) 신청·승인 워크플로 및 승인 시 WORM 복식부기 분개장(`journal_entries`) 자동 기표 연동
- [ ] Hermetic E2E 테스트에 수금·지급·비용 정산 대차평형 검증 시나리오 추가

### [ ] 10.4 Phase 4: `hrm` 모듈 (조직·부서·사원 마스터 및 근태 기초)
- [ ] `idl/proto/hrm/v1/hrm.proto`: 부서(`Department`), 직책(`Position`), 사원(`Employee`), 근태/휴가(`Attendance`) 계약 정의
- [ ] 듀얼 RDBMS(`departments`, `employees`) 마이그레이션 및 `sqlc` Repository 구현 (PocketBase `user_id`와 논리 ID 매핑)
- [ ] `services/hrm` 서비스, Rueidis L1 CSC 사원 프로필 캐싱, `internal/module` 등록 및 대시보드 조직/사원 뷰 추가

### [ ] 10.5 Phase 5: `core` 공통 모듈 기능 (선언형 RBAC & 모듈별 다국어 `locales`)
- [ ] `module.Module` 인터페이스에 `Permissions() []string` 및 `Locales() fs.FS` (`//go:embed`) 확장
- [ ] 모듈별 다국어 JSON 사전(`locales/ko.json`, `locales/en.json`) 로더 및 템플릿 번역 헬퍼 구현
- [ ] 모듈 선언형 세분화 권한 키(예: `order.create`, `finance.journal.reverse`)와 Gateway JWT 미들웨어 연동
