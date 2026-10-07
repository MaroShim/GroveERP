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

### [ ] 1.2 PocketBase 외부 의존 제거 및 Gateway 내장 Auth 통합
- [ ] 메인 RDBMS(`internal/db/migrations`)에 `users` 및 `user_roles` 테이블 goose DDL 작성
- [ ] `sqlc.yaml`에 `users` 쿼리 추가 및 pgx/mysql 코드 생성 (`grove db generate` or `sqlc generate`)
- [ ] `gateway/middleware`: Argon2id 패스워드 해싱 및 비밀번호 검증 모듈 구현
- [ ] `gateway/middleware`: 자체 JWT (HS256/RS256) 토큰 발급 및 서명 검증 미들웨어 구현
- [ ] `gateway/handler`: `/api/auth/login`, `/api/auth/refresh`, `/api/auth/me` 엔드포인트 구현
- [ ] `deploy/docker/docker-compose.yml`: `pocketbase` 서비스 정의 제거 (컨테이너 1개 감축)
- [ ] `cmd/grove`: `grove dev` 관리 대상에서 `pocketbase` 컨테이너 제외
- [ ] `gateway/middleware/auth_test.go`: 내장 인증 단위/통합 테스트 작성

### [x] 1.3 로컬 Ingress 단순화 (Hertz Gateway 직접 수용)
- [x] 로컬 개발 환경(`APP_ENV=local` / 기본 설정) 시 Hertz Gateway가 직접 `:8080` 포트 수용 및 Direct Ingress 엔드포인트 출력
- [x] Traefik 구동 여부와 관계없이 게이트웨이 및 대시보드가 정상 작동하도록 독립성 보장
- [x] Traefik은 `docker-compose.yml`에서 `profiles: ["ingress"]`로 분리하여 로컬 포트 충돌 방지 및 Nomad 전용 매니페스트로 축소
- [x] `grove dev up` 시 기본 7대 컨테이너만 기동하며, `--ingress` 플래그로 필요 시에만 선택적 가동 가능

---

## 2. Phase 2B: Enterprise Transaction & Ledger Hardening (엔터프라이즈 정합성)

### [ ] 2.1 분산 보상 트랜잭션 오케스트레이터 (Saga Compensation)
- [ ] `gateway/handler`: 주문 취소 엔드포인트 `POST /api/orders/:id/cancel` 추가
- [ ] `services/order`: 주문 상태 전이 검증 (`PENDING` or `CONFIRMED` ➔ `CANCELLED`, 이미 취소/완료된 주문 거절)
- [ ] `services/inventory`: 선점/차감 재고 복원 RPC/브릿지 구현 (`InventoryBridge.ReleaseStock`)
- [ ] `services/billing`: 기존 매출 전표 상쇄용 역분개 전표(`4100 상품매출 Dr` / `1100 매출채권 Cr`) 원자적 생성
- [ ] NATS JetStream: `order.cancelled` 이벤트 토픽 발행 및 각 서비스 비동기 보상 이벤트 리스너 연동
- [ ] 웹 대시보드(`gateway/web`): 주문 목록 테이블에 [주문 취소] 버튼 및 실시간 상태 변경(htmx) 연동
- [ ] 주문 취소 및 보상 트랜잭션 E2E 테스트 작성

### [ ] 2.2 회계 원장 절대적 불변성(WORM) 및 대차평균 엄격 강제
- [ ] DDL 레벨 제약: `journal_entries` 및 `journal_lines` 테이블에 대한 `UPDATE`/`DELETE` 금지 트리거/룰 검토
- [ ] Repository 계층: `BillingRepository` 인터페이스에서 `UpdateJournalEntry`, `DeleteJournalEntry` 제거 및 원천 차단
- [ ] `services/billing`: `CreateJournalEntry` 진입 시 `DebitSum == CreditSum` 대차평균 일치 assertion 검증 엄격화 (불일치 시 `ErrUnbalancedJournalEntry` 반환)
- [ ] 장부 수정 요구 시 오직 신규 '역분개 전표(Reversal Entry)' 발행을 통해서만 가능하도록 강제
- [ ] 대차 불일치 전표 생성 시도시 차단되는 단위 테스트 작성 (`services/billing/...`)

### [ ] 2.3 완전 무결 인메모리 E2E 하네스 (`grove test --hermetic`)
- [ ] `cmd/grove`: `grove test --hermetic` CLI 서브커맨드 추가
- [ ] Docker 컨테이너(DB, Redis, NATS) 없이 순수 Go 메모리(Mock/In-Memory) 위에서 동작하는 E2E 러너 구축
- [ ] 주문 생성 ➔ 재고 선점 ➔ 아웃박스 발행 ➔ NATS 수신 ➔ 실재고 차감 ➔ 분개장 생성의 1회 왕복을 1초 내에 검증
- [ ] CI 파이프라인(`make test-hermetic`)에 편입하여 외부 인프라 없는 고속 회귀 테스트 보장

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

### [ ] 3.2 듀얼 스토리지 MariaDB 패리티 검증
- [ ] `DB_DRIVER=mariadb` 환경변수 설정
- [ ] `grove db migrate --driver=mariadb` 마이그레이션 정상 실행 확인
- [ ] `grove dev seed` 데모 데이터 주입 정상 실행 확인
- [ ] `CreateWithOutbox` 단일 트랜잭션 정상 커밋 및 NATS 전파 검증

### [ ] 3.3 OpenTelemetry & Jaeger 분산 추적 시각화 점검
- [ ] `grove run --mode=monolith --enable-tracer` 실행
- [ ] API 호출 및 대시보드 주문 실행 후 `http://localhost:16686` (Jaeger UI) 접속
- [ ] Gateway ➔ Kitex RPC ➔ DB 계층 간 Trace ID 및 Span Waterfall 연결 상태 점검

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
- [ ] 최종 실패 메시지를 보관하는 DLQ(Dead Letter Queue) 구축 및 모니터링 로그 출력

### [ ] 4.3 B2B 거래처(Customer) 관리 및 여신 한도(Credit Limit) 통제
- [ ] `customers` 테이블 DDL 및 Repository 인터페이스 정의
- [ ] 거래처별 여신 한도(`credit_limit`) 및 현재 미수금 잔액(`outstanding_balance`) 관리
- [ ] 주문 승인 단계에서 `outstanding_balance + order_amount > credit_limit` 검사
- [ ] 여신 한도 초과 시 `400 Credit Limit Exceeded` 거절 및 사유 반환

---

## 5. Phase 4: Production Scale & Traffic Surge Hardening (트래픽 폭증 및 대규모 확장)

### [ ] 5.1 RDBMS 조회 분산 및 Read Replica 라우팅
- [ ] `DatabaseConfig`에 `ReadReplicaURLs` 목록 및 라운드로빈 커넥션 풀 지원 추가
- [ ] Repository 조회(`Find`, `List`) 쿼리를 Read Replica로 분기하고 쓰기(`Create`, `Update`)는 Master로 분리 라우팅
- [ ] Rueidis Client-Side Caching (CSC) L1 캐시 무효화 이벤트 브로드캐스트 검증 (100,000+ QPS 확보)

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

## 6. Phase 5: Performance Tuning (성능 튜닝)

> 권장 진행 순서: 6.1 (측정 체계) ➔ 6.2 / 6.3 (Outbox) ➔ 6.4 ➔ 나머지. 모든 튜닝은 `grove bench` 전후 비교로 검증합니다.

### [ ] 6.0 부하 측정에서 발견된 선행 결함 (6.2 착수 전 해결)
- [x] 대시보드 주문이 `ReserveStock` 결과를 무시하여 재고 없이도 수락되던 결함 수정 (`24c6185`)
- [x] 컨슈머 무제한 즉시 재전달로 인한 `max_ack_pending` 독점(poison pill) 수정: `MaxDeliver(5)` + 지수 백오프 + `Term` (`24c6185`)
- [x] 정산 누락 원인 규명 및 수정: 근본 원인은 `AckWait`(5초) 만료로 인한 중복 전달 + 비멱등 `DeductStock`. 중복 전달된 주문 A가 재고를 다시 차감하며 다른 주문 B의 예약분을 소진시켜 B가 영구 실패함 (수정 전 20워커/10초 부하: 주문 4,365건 중 송장 3,989건, 376건 유실)
- [x] 컨슈머 멱등성 확보: `DeductStock`이 `inventory_transactions`의 `OUTBOUND` + `reference_id = 주문 ID` 존재 여부를 품목 락 하에서 선확인. 출고 이력의 `reference_id`를 운영자명이 아닌 주문 ID로 기록. 거래 ID를 `UnixNano`에서 ULID로 교체(동시 생성 시 PK 충돌 방지). 이력 기록 실패를 더 이상 삼키지 않고 로그로 노출
- [x] `AckWait`/`max_ack_pending` 정비: 5초/1,000 ➔ 30초/256, 기존 durable 컨슈머 설정도 시작 시 갱신
- [x] 라이브 재검증(수정 후, 20워커/10초): 주문 4,027건 ➔ 송장 4,027건(100%), 컨슈머 재시도/폐기 0건, 재고 995,973(= 1,000,000 - 4,027), 예약 잔량 0
- [ ] 멱등성 검사와 차감 사이의 비원자 구간: 현재는 품목 분산 락에 의존. 다중 인스턴스에서 락이 없는 경우를 대비해 차감과 이력 기록을 단일 DB 트랜잭션으로 묶기
- [ ] 컨슈머 처리 속도 한계 확인: 부하 종료 후 송장이 약 130건/초로 소진됨 (수정 후 측정: 마지막 주문 14:28:51, 마지막 송장 14:29:22, 약 30초 소요). 푸시 콜백이 메시지를 직렬 처리하므로 병렬 처리(Pull 컨슈머 워커 풀) 검토 및 분산 락 직렬화 여부 프로파일링
- [ ] 폐기(`Term`)된 메시지를 DLQ 스트림에 보존하여 유실 방지 (4.2 DLQ와 연계)
- [ ] `grove bench` 드레인 측정: `--drain-timeout` 기본값이 실제 소진 시간(약 30초)보다 짧으면 "미정산"으로 오판됨. 이전에 원장 화면 50건 한도 때문이라고 기록했으나 검증되지 않은 가설이었으므로 재확인 필요 (`ListInvoices` 한도 50)
- [ ] 부하 모드 재고 사전 준비 옵션: 재고 소진 시 모든 주문이 거절되므로 벤치 전 대상 품목 재고를 확보 (현재는 DB에서 수동 `UPDATE inventories`)

### [ ] 6.1 부하 측정 체계 보강 (`grove bench --concurrency`)
- [x] `grove bench`에 동시성 `--concurrency N` 및 지속 시간 `--duration T` 옵션 추가
- [x] p50 / p95 / p99 지연 시간 및 실측 TPS 출력 (기존 단건 모드의 TPS는 계산식 추정치로 유지)
- [x] 부하 종료 후 마지막 주문의 정산 완료까지 소요 시간(Backlog Drain) 측정
- [ ] Outbox `PENDING` 건수 직접 조회 (HTTP 경유 불가, DB 접근 또는 관리 엔드포인트 필요)
- [ ] 라이브 환경 기준선 측정 후 `doc/BENCHMARK.md`에 기록 (`grove run` 가동 상태에서 `grove bench --concurrency 50`)

### [ ] 6.2 Outbox 디스패처 처리량 개선
- [ ] 현재 한계 확인: 폴링 500ms / 배치 50건 ➔ 이론상 최대 ~100 events/sec (문서의 5,000+ events/sec와 불일치)
- [ ] 건별 `PublishMsg` 대신 `PublishAsync` + `PublishAsyncComplete` 파이프라이닝
- [ ] 배치 크기 상향 (500~1,000) 및 설정 가능화
- [ ] 배치가 가득 찬 경우 tick 대기 없이 즉시 재폴링 (적응형 폴링)
- [ ] 단위 테스트 및 `grove bench`로 처리량 개선 검증

### [ ] 6.3 Outbox 폴링 지연 단축
- [ ] 폴링 주기 하향(50~100ms) 및 유휴 시 백오프
- [ ] 이후 5.3 `LISTEN / NOTIFY` 푸시 방식과 연계
- [ ] `doc/BENCHMARK.md`의 폴링 주기(100~200ms) 표기를 실제 기본값과 일치하도록 정정

### [ ] 6.4 다중 인스턴스 안전성 (`FOR UPDATE SKIP LOCKED`)
- [ ] `ListPending` 쿼리에 `FOR UPDATE SKIP LOCKED` 적용 (PostgreSQL / MariaDB 방언별)
- [ ] 디스패처 다중 인스턴스 동시 구동 시 중복 발행 없음을 검증하는 테스트

### [ ] 6.5 DB 풀 및 쓰기 경로 튜닝
- [ ] 풀 크기(20 / 50 / 100) 부하 비교 후 기본값 재결정 (`internal/db/factory.go`)
- [ ] `outbox_events` 부분 인덱스 (`WHERE status='PENDING'`) 추가 (goose 마이그레이션)
- [ ] 발행 완료 행 주기적 정리(삭제 또는 파티션) 정책
- [ ] 원장(Ledger) 쓰기에는 `synchronous_commit=off` 적용 금지 (정합성 우선) 및 문서화

### [ ] 6.6 Go 런타임 및 직렬화 점검
- [ ] 컨테이너 cgroup 제한에 맞춘 `GOMAXPROCS` 설정 (`automaxprocs`) 검토
- [ ] `GOGC` / `GOMEMLIMIT` 영향 측정
- [ ] 대상 배포 환경(amd64)에서 Sonic SIMD 가속 실제 활성화 여부 확인 (현재 arm64 개발 환경은 `encoding/json` 폴백 경고)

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
  - [x] `README.md` 및 Apache 2.0 `LICENSE`
  - [x] `doc/MULTI_CALL_BINARY_PATTERN.md`
  - [x] `notes/` 4대 핸드북 (`ENGINEERING_CONTEXT.md`, `PITFALLS_AND_TRICKS.md`, `REFACTORING_AND_ROADMAP.md`, `README.md`)
  - [x] 레거시 `MS2` 명칭 표준화
