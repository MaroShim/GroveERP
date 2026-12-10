# GroveERP Ground Rules & Engineering Guidelines (`GEMINI.ko.md`)

> **Website**: [groveerp.com](https://groveerp.com) | **GitHub**: [github.com/MaroShim/GroveERP](https://github.com/MaroShim/GroveERP)  
> **Project Motto**: Grow services together  
> **Core Architecture**: Cloud-Native Hybrid Microservice Platform in Go  
> **Guiding Principle**: Radical KISS, Deletion-First & High-Throughput Engineering (Inherited from SQLion & MS2)

---

## 1. Project Overview & Philosophy

GroveERP는 Bytedance CloudWeGo 스택(Hertz, Kitex, Netpoll, Sonic)과 HashiCorp 인프라(Nomad, Consul)를 결합한 고성능 클라우드 네이티브 마이크로서비스 ERP 플랫폼입니다.

- **Develop as a Monolith, Deploy as Microservices (하이브리드 브릿지 패턴)**:
  - 비즈니스 로직 수정 없이 설정 플래그 하나(`--mode=monolith` vs `--mode=microservice`)로 인메모리 함수 호출(0ms)과 분산 Netpoll RPC 네트워크 호출을 투명하게 전환합니다.
- **Self-Contained Module Architecture (자급자족 모듈)**:
  - 각 도메인 모듈은 자체 생명주기(`Module`), 라우트 등록(`RegisterRoutes`), 백그라운드 워커(`StartWorkers`), 독립 RPC 서버(`RunRPCServer`)를 내장하여, 한 기계의 모놀리스 프로세스에서 돌다가도 설정만 바꾸면 다른 기계의 독립 마이크로서비스로 무수정 격리 배포됩니다.
- **Dual RDBMS SSOT & Zero ORM (PostgreSQL/LionSQL & MariaDB/MySQL)**:
  - PostgreSQL 16 / LionSQL(pgx/v5)과 MariaDB 11 / MySQL(mysql) 듀얼 엔진을 sqlc로 100% 타입 안전하게 지원하며, goose `//go:embed`를 통해 단일 Go 바이너리에 DDL 마이그레이션을 내장합니다. LionSQL은 MariaDB와 MySQL의 관계처럼 PostgreSQL 방언/파이프라인 코드를 100% 공유하여 구동됩니다.

---

## 2. Core Architectural Invariants (핵심 아키텍처 불변식)

> **규칙 참조 정책 (불변 슬러그 및 명칭 우선 원칙 / Rule Reference Policy)**:
> 본 문서의 순번(1~13)은 추가·삭제·재정렬에 따라 유동적으로 변하는 단순 목차용 색인에 불과합니다.
> 모든 소스 코드 주석, ADR, 커밋 메시지, 코드 리뷰 및 기술 문서에서는:
> **절대로 휘발적인 숫자 번호만으로 규칙을 인용하지 마십시오** (예: `Rule 1`, `Rule 4`, `Rule 13` 단독 인용 금지).
> **항상 불변 슬러그 또는 공식 명칭으로 인용하십시오** (예: `[INVARIANT:HighThroughputBaseline]`, `[INVARIANT:PocketBaseIsolatedIdP]`, `[INVARIANT:ProtobufSSOT]`).

---

### Invariant 1. [INVARIANT:PocketBaseIsolatedIdP] PocketBase 격리 IdP 원칙
1. **내장 SQLite 경계**: PocketBase의 내장 SQLite에는 오직 계정(이메일, 비밀번호, 역할) 및 토큰 발급 메타데이터만 보관합니다.
2. **ERP 비즈니스 데이터 저장 금지**: 주문, 재고, 품목, 회계 분개 등 모든 ERP 거래 데이터는 절대로 PocketBase SQLite에 저장하지 않습니다.
3. **Zero-Hop 결합도 분리**: Hertz Gateway는 PocketBase 소스나 DB를 직접 참조하지 않고, 발급된 JWT 서명 검증만 수행하여 완전한 결합도 분리를 유지합니다.

### Invariant 2. [INVARIANT:RdbmsSsotCqrs] RDBMS 단일 진실 공급원 (SSOT) 및 CQRS Read Replica 라우팅
1. **불변 원장 영속화**: 모든 ERP 비즈니스 도메인 데이터와 거래 불변 원장(Ledger)은 PostgreSQL 또는 MariaDB에만 영속화합니다.
2. **DIP Repository 인터페이스**: 도메인 서비스는 RDBMS 구현체를 직접 참조하지 않고 순수 Go 인터페이스(`ItemRepository`, `OrderRepository` 등)에만 의존합니다.
3. **CQRS Read Replica 라우팅**: 읽기 쿼리(`Get`, `List`)는 Read Replica 풀(`READ_REPLICA_DSNS`)로 라운드로빈 분기하고, 쓰기(`Create`, `Update`, Outbox 커밋)는 Master DB로 강제 격리하며 장애 시 Master로 자동 폴백합니다.

### Invariant 3. [INVARIANT:GooseEmbeddedMigrations] goose DB 마이그레이션 및 //go:embed 원칙
1. 마이그레이션 도구는 `goose`로 일원화하며, `//go:embed`로 단일 바이너리에 내장하여 앱 실행 시 자동 마이그레이션을 지원합니다.
2. 방언 분리 디렉터리:
   - `internal/db/migrations/postgres/*.sql` (PostgreSQL 방언)
   - `internal/db/migrations/mariadb/*.sql` (MariaDB 방언)
3. 단일 파일 내 `+goose Up` 및 `+goose Down`을 필수 동시 관리합니다.

### Invariant 4. [INVARIANT:ProtobufSSOT] IDL Protobuf 단일 진실 공급원 (SSOT) 원칙
1. 모든 서비스 인터페이스와 데이터 모델은 Protobuf로 통일합니다 (`idl/proto/*.proto`).
2. Thrift 이중 작성을 금지하며, `grove idl gen` 명령 하나로 다음을 일괄 동시 생성합니다:
   - 내부 초고속 RPC 스텁: Kitex Netpoll RPC (`kitex -type protobuf`)
   - 외부 표준 gRPC 스텁: `grpc-go`

### Invariant 5. [INVARIANT:NetworkDecoupling] 네트워크 계층 분리 및 IPC Fallback 원칙
1. **외부 통신**: Traefik Ingress(선택적), Hertz Gateway (Netpoll I/O + Sonic SIMD JSON), grpc-go.
2. **내부 통신**: Kitex Netpoll RPC.
3. **Local IPC 적응성**:
   - 로컬 개발 환경(macOS): POSIX Unix Domain Socket(UDS) 또는 Loopback TCP로 100% 안전하게 자동 폴백(Graceful Fallback).
   - 프로덕션(Linux Nomad/cgroup): 플래그(`--enable-shmipc`) 활성화로 `shmipc-go` 제로카피 무복사 공유메모리 가속 적용.

### Invariant 6. [INVARIANT:SingleGoModMonorepo] 단일 go.mod 모노레포 원칙
1. 서비스별로 `go.mod`를 분리하지 않고 루트의 단 하나의 `go.mod`를 유지하여 `replace` 지옥을 원천 방지하고 0ms 브릿지 전환을 보장합니다.

### Invariant 7. [INVARIANT:MultiTierCaching] 다단계 캐싱(L1 CSC ~100ns) 및 이벤트 스트리밍 원칙
1. **L1 Client-Side Caching (CSC)**: Rueidis CSC를 통해 로컬 메모리(L1)에서 핫 데이터를 ~100ns에 반환하며, Valkey RESP3 Invalidation으로 클러스터 무효화를 동기화합니다.
2. **Singleflight 캐시 스탬피드 억제**: `Cache.GetOrCompute`를 일원화하여 캐시 미스 시 동시 다발적 DB 재연산 쿼리를 단 1건으로 억제합니다.
3. **분산 락**: 동시성 재고 차감 시 Valkey 분산 락(`lock:inventory:item:*`)을 획득하여 경합을 방지합니다.
4. **Transactional Outbox & NATS JetStream**: 데이터 정합성이 필요한 이벤트는 DB 단일 트랜잭션 내 `CreateWithOutbox`로 원자적 커밋 후 NATS JetStream으로 전파합니다.
5. **3단계 DLQ 격리 및 AutoReplayer**: 지속적 실패 메시지는 3단계 지수 백오프 후 `GROVE_EVENTS_DLQ`로 자동 격리하고, 일시적 장애는 백그라운드 `AutoReplayer` 데몬이 안전하게 재처리합니다.

### Invariant 8. [INVARIANT:BackboneFirst] 수직 슬라이스 검증 우선 원칙 (Backbone First)
1. 아래의 단 하나의 핵심 E2E 트랜잭션 흐름을 우선 완성하여 전체 스택을 철저히 검증합니다:
   - `POST /api/orders` ➔ 상품 조회(0ms/Kitex) ➔ 재고 선점(Valkey Lock) ➔ 주문 & Outbox 원자 커밋(sqlc) ➔ 비동기 스트리밍(NATS JetStream) ➔ 재고 실원장 차감 및 WORM 복식부기 전표 생성.

### Invariant 9. [INVARIANT:ObservabilityByContext] 단계별 관측 가능성 (Code Hook First, Infra Later)
1. 모든 핸들러, 서비스, Repository 함수는 `context.Context`를 제1인자로 강제 전달합니다.
2. Hertz Gateway에서 고유한 ULID(`X-Request-ID`)를 생성하여 Kitex RPC 메타데이터로 전파합니다.
3. Uber Zap 구조화 로거(`internal/logger`)는 모든 로그에 `trace_id`와 `service_name`을 결합합니다.
4. 프로덕션 활성화 시 OpenTelemetry SDK Tracer 미들웨어(`--enable-tracer`)를 연결하여 Jaeger(`:16686`)로 분산 추적을 수집합니다.

### Invariant 10. [INVARIANT:ProductionSkeletons] 라이브 유지보수 대비 6대 아키텍처 뼈대 (Production Skeletons)
- 상세 규격 레퍼런스: [`doc/PRODUCTION_SKELETONS.md`](doc/PRODUCTION_SKELETONS.md)
1. **표준 도메인 에러 규격 (Unified AppError)**: 중앙 미들웨어 일관 매핑.
2. **멱등성 키(Idempotency-Key) 수용**: 주요 쓰기 API 이중 결제 방지.
3. **무중단 롤링 배포 규격**: SIGTERM 수신 시 10초 대기 Graceful Shutdown 및 `/livez`, `/readyz`.
4. **감사 추적(Audit Trail) 강제**: DDL에 `created_at`, `created_by`, `updated_at`, `updated_by` 4대 컬럼 강제.
5. **계층형 타임아웃 격리**: Gateway(5s) > RPC(2s) > DB(1.5s) > Cache(0.2s)로 연쇄 장애 차단.
6. **12-Factor 계층형 설정**: CLI 플래그 > 환경변수(`GROVE_*`) > `config.yaml` > 기본값.

### Invariant 11. [INVARIANT:BuildlessFrontend] 프론트엔드 표준 원칙 (Buildless Pure HTML & htmx)
1. Node.js, Webpack, SPA 번들러 일체 배제.
2. Go 표준 템플릿(`html/template`)과 `htmx`(`hx-get`, `hx-post`, `hx-swap`) 기반 서버 주도형(Server-Driven) UI 구축.
3. 모든 웹 자산은 Go 바이너리(`//go:embed`)로 내장 배포.

### Invariant 12. [INVARIANT:TestingPyramid] 2단계 테스트 피라미드 및 검증 파이프라인
1. **1단계: 초고속 밀폐 E2E 검증 (Hermetic In-Memory Test)**:
   - 실행: `grove test --hermetic` 또는 `make test-hermetic`
   - 외부 Docker 인프라 없이 순수 Go 인메모리 환경에서 1ms 미만(~300µs)에 8단계 E2E 트랜잭션, Saga 취소 보상, DLQ 재처리를 즉각 검증.
   - 도메인 확장 의무: 신규 ERP 도메인 모델 추가 시 `internal/hermetic/`에 시나리오 필수 반영.
2. **2단계: 커밋 전 3단계 무결성 검증 (Build ➔ Race Test ➔ Commit)**:
   - Build: `go build -buildvcs=false -o bin/grove ./cmd/grove`
   - Test: `go test -v -race ./...` (전체 패키지 100% PASS 및 데이터 레이스 0건)
   - Commit: Conventional Commits 준수 및 장식용 이모지 일체 배제.

### Invariant 13. [INVARIANT:HighThroughputBaseline] 마이크로서비스 고성능 엔지니어링 9대 베이스라인 (3,000+ TPS Baseline)
1. **단일 왕복 원자적 CTE 통합 (`1-Roundtrip Atomic CTE`)**: 다중 테이블 쓰기(`CreateWithOutbox`: `orders` + `order_items` + `outbox_events`, `CreateJournal`: `journal_entries` + `journal_lines`, `ReserveWithTxReturning`: `inventories` + `inventory_transactions`)는 `BEGIN ... COMMIT` 다중 왕복 대신 단일 `WITH ... INSERT/UPDATE ... SELECT` CTE 쿼리 1회 왕복으로 통합하여 네트워크 RTT와 WAL fsync를 극소화합니다.
2. **L1 CSC (~100ns) 우선 조회 및 Write-Through 캐싱**: 마스터 데이터 및 고객 여신 한도는 Rueidis L1 RAM 캐시에서 0ms로 조회하며, 상태 변경(`AdjustBalance`, `ReserveStock`) 시 캐시를 `Delete`하여 캐시 미스 폭풍을 유발하는 대신 `UPDATE ... RETURNING *` 결과를 즉시 `Cache.Set` (Write-Through) 합니다.
3. **낙관적 멱등성(`Optimistic Idempotency`) 및 조건부 `UPDATE ... RETURNING`**: `INSERT` 전 사전 `SELECT GetByIdempotencyKey` 조회를 금지하고 DB `UNIQUE` 제약조건 충돌(`errors.Is(err, db.ErrDuplicateKey)`) 시에만 기존 레코드를 조회합니다. 재고/잔액 차감은 단일 조건부 `UPDATE ... WHERE available >= $qty RETURNING *`으로 수행하여 중복 `SELECT`와 불필요한 분산 락 왕복을 제거합니다.
4. **Bytedance Sonic SIMD JSON 표준화**: JSON 직렬화/역직렬화 표준화.
5. **단조 증가 ULID 식별자 SSOT**: B-Tree 인덱스 파편화 방지를 위한 ULID(`internal/id`) 표준화.
6. **Uber Zap 구조화 로깅 단일화**: Zero-allocation 로거 사용.
7. **슬라이딩 윈도우 인메모리 캐싱**: htmx 폴링 부하의 RDBMS 직결 방지 (TTL 3s).
8. **256 DB 커넥션 풀 및 리소스 누수 방지**: 기본 DB 커넥션 풀을 `256`(컨테이너 `max_connections=512`)으로 표준화하고, Outbox 일괄 쿼리(`ANY($1)`) 및 Context 취소 연동 락 대기를 강제합니다.
9. **네이티브 HTTP 동적 Gzip 압축**: Hertz 내장 `common/compress` 기반 1KB(`MinLength: 1024`) 임계치 필터링 및 사전 압축 미디어 배제 (HTML/JSON 79.6% 대역폭 절감).

#### 컨텐츠 확장 시 성능 보존 규율 (`v0.2.0` / `v0.3.0`)
- 모든 신규 회계 기표는 [`PostingEngine`](internal/db/posting_engine.go) + [`ExecutionScope`](internal/db/scope.go) + [`Governance`](internal/db/governance.go)(기간 잠금, SoD, WORM 대차 검증, 감사 로그)를 경유합니다.
- 월마감·감가상각·연결 상계·MRP 등 저빈도 배치 연산은 실시간 주문·재고 핫패스에서 분리합니다.
- 기간 잠금·환율·세율·RBAC 조회는 `Rueidis L1 CSC (~100ns)`로 처리하고, 무거운 감사 JSON diff 적재 및 집계는 Outbox 비동기로 분리합니다.
- 다건 품목·Lot·BOM은 `N+1` 루프 대신 `VALUES (...)`/`ANY($1)` 1-roundtrip 집합 쿼리를 사용하며, Phase 완료 시 `TestLiveRealisticERP3WayCompare` / `TestLive3WayCompare`로 성능 회귀를 점검합니다.
- 모든 `v0.2.0`/`v0.3.0` 시나리오마다 예외·경계값·금지 전이를 포함한 독립 단위 테스트(Unit Test)와 PostgreSQL/MariaDB 마이그레이션 패리티·`-race` 회귀 테스트(Regression Test)를 필수 동반합니다(정상 경로만 테스트 금지).
- **`[INVARIANT:LionSQLCompatibility]` LionSQL 호환성 필수**: 모든 신규 기능, DDL 마이그레이션, SQL 쿼리 및 Writable CTE는 반드시 LionSQL(PGWire/TDS)과 100% 호환되어야 하며, `ShadowRegistry` / `TestLiveShadowParityPG16VsLionSQL` 패리티 검증(`total mismatches = 0`)을 통과해야 합니다 (다중 배열 `UNNEST` 대신 다중 행 `VALUES` 사용, `UPDATE ... RETURNING` 내 `COALESCE` 배제 등).
- **얇은 트랜잭션 실행기 경계 (Writable CTE / T-SQL SP)**: 기간 잠금, SoD, 세금·원가·환율 계산, 대차 검증(`PostingEngine` / `Governance`) 등 도메인 판단과 비즈니스 규칙의 SSOT는 Go 서비스 레이어에 단일 유지합니다. DB 측 1-roundtrip 실행기(PG/PGWire의 단일 Writable CTE, 고경합 LionSQL TDS 핫패스용 선택적 T-SQL SP)는 이미 계산된 페이로드의 원자적 조건 검증·다중 테이블 기록·Outbox 적재만 수행하는 **얇은 트랜잭션 실행기**로 제한해 로직 이중화를 방지합니다(저경합·조회 위주 경로는 PGWire 유지).

---

## 3. Explicit Spec-Out Decisions (엔진 단순성 & Radical KISS)

시스템 복잡도를 낮추고 극도의 처리량을 유지하기 위해 다음 항목들은 의도적으로 **영구 배제(Spec-Out)**합니다 (상세 논거는 [`notes/ENGINEERING_CONTEXT.md`](notes/ENGINEERING_CONTEXT.md) 참조):

1. **중복 다중 바이너리 분리 배포 (MS2 Anti-Pattern)**: 서비스별 개별 바이너리 배포를 금지하고 단일 멀티콜 바이너리(`bin/grove`)로 통합.
2. **ORM (GORM, Ent 등) 도입 배제**: 묵시적 쿼리, N+1 문제, 불필요한 메모리 할당을 방지하기 위해 `sqlc`와 순수 SQL로 단일화.
3. **Thrift IDL 이중 작성 배제**: IDL SSOT는 Protobuf 하나로 통일.
4. **무거운 프론트엔드 SPA 프레임워크 (React, Vue, Vite, NPM 체인)**: 단일 Go 바이너리 배포 및 빌드리스 철학을 위해 `html/template` + `htmx`로 단일화.
5. **마이크로서비스 간 직접적인 물리적 DB 외래키(Cross-Domain Foreign Key)**: 서비스 자립성과 분산 배포 경계를 무너뜨리는 교차 DB FK를 원천 배제하고 애플리케이션/이벤트 정합성으로 통제.
6. **분산 2PC(Two-Phase Commit) 트랜잭션 코디네이터**: 분산 잠금 병목과 성능 저하를 유발하는 2PC를 배제하고 Transactional Outbox + Saga 보상 트랜잭션으로 단일화.
7. **PocketBase에의 ERP 비즈니스 데이터 저장**: 계정/JWT 발급 외의 ERP 업무 데이터를 PocketBase SQLite에 보관하는 행위를 엄격히 금지.

---

## 4. Engineering Guidelines & Development Pipeline

### 3단계 무결성 검증 파이프라인 (Build ➔ Test ➔ Commit)
모든 기능 추가, 리팩토링 및 코드 수정은 반드시 아래 3단계를 순서대로 통과해야 합니다:
1. **Build**:
   ```bash
   go build -buildvcs=false -o bin/grove ./cmd/grove
   ```
2. **Hermetic & Race Test**:
   ```bash
   ./bin/grove test --hermetic && \
   go test -v -race ./...
   ```
   100% PASS 및 데이터 레이스 0건 필수.
3. **Commit**:
   - Conventional Commits 규격 (`feat(...)`, `fix(...)`, `refactor(...)`, `docs(...)`).
   - 코드, 주석, 로그, 커밋 메시지 전반에 **장식용 이모지 사용 엄격 금지**.

> **예외 (순수 문서 커밋)**: Go 소스코드 수정이 없는 순수 마크다운(`*.md`, `*.ko.md`) 수정은 불필요한 빌드/테스트를 건너뛰고 즉시 커밋할 수 있습니다.

### 연속적 백로그 동기화 규율 (`TODO.md` Auto-Sync)
대화 중에 합의된 태스크, 아키텍처 결정(ADR), 버그 조치 방안은 절대로 휘발성 대화 메모리에만 남겨두지 말고 프로젝트 루트의 [`TODO.md`](TODO.md)에 즉각 명시적 ID와 함께 등록하고, 검증 통과 즉시 완료(`[x]`) 처리합니다.

### 문서 명명 및 언어 접미사 불변식 (`*.ko.md`)
- **한국어 마크다운 문서**: 한국어로 작성된 모든 문서는 반드시 **`*.ko.md`** 확장자를 부여합니다 (예: `notes/*_PLAN.ko.md`, `README.ko.md`).
- **영문 마크다운 문서**: 순수 영문 문서는 기본 `*.md`를 사용합니다.

### Antigravity & Claude 2중 감사 표준 절차 (Dual-Agent Cross-Audit Protocol)
복식부기 회계 원장의 절대적 무결성과 엔터프라이즈 트랜잭션 정합성을 수호하기 위해, 주요 릴리즈 및 마일스톤 단계에서 2개 독립 AI 에이전트 간 비대칭 크로스 감사를 표준 운영 절차로 적용합니다:
1. **역할 분담 (Asymmetric Role Division)**:
   - **Antigravity (Gemini)**: 고속 코드 구현, Go 툴체인 및 밀폐 테스트(`grove test --hermetic`) 실행, 벤치마크 수행, 빌드/테스트 파이프라인 무결점 완주.
   - **Claude**: 심층 아키텍처 감사, WORM 복식부기 대차평형 및 회계 정합성 검증, 동시성 교착상태(Deadlock) 및 Saga 보상 트랜잭션 엣지 케이스 공격(Red Teaming).
2. **이전 전수조사 기준 증분 감사 (Targeted Incremental Diff)**:
   - 매번 전체 코드베이스를 불필요하게 전수조사하지 않으며, **이전 전수조사 완료 시점(기준 커밋/태그) 이후에 변경·추가된 파일들을 대상(`git diff <last_audit_commit>..HEAD --name-only`)**으로 집중 감사를 수행하여 토큰과 시간을 최적화합니다.
3. **ERP 특화 5대 핵심 감사 체크리스트**:
   - **복식부기 WORM 대차평균**: 분개선 차변/대변 합계 일치(`Debit == Credit`), 소수점 절사 오류 및 불변식 위반 여부.
   - **고성능 베이스라인 준수 (`[INVARIANT:HighThroughputBaseline]`)**: 1-Roundtrip CTE 원자적 파이프라인 유지, Write-Through 캐싱(`Cache.Set`) 유지, 선행 SELECT 없는 낙관적 멱등성 준수.
   - **Saga 보상 & 멱등성 안전망**: 주문 취소/보상 트랜잭션 시 재고 복원(`RestoreStock`)과 역분개(`CreateReversal`)의 멱등성 및 선점 탈취(Theft) 방지.
   - **모노레포 경계 분리 (`[INVARIANT:SingleGoModMonorepo]`)**: 서비스 패키지 간 직접 import 금지 및 Cross-Domain 물리적 DB 외래키(FK) 재유입 차단.
   - **비동기 이벤트 스트리밍 안전성**: Outbox ➔ NATS ➔ DLQ 파이프라인의 Poison Pill 방지, 지수 백오프 및 고루틴 누수 방지.

### 무조건적 `/plan` 디스크 우선 영속화 규율 (Disk-First Persistence)
1. **즉시 디스크 저장**: `/plan` 명령을 받거나 아키텍처 설계를 수행할 때, 작성된 계획 문서는 휘발성 대화창이나 UI 아티팩트에만 머물지 않고 즉시 `notes/*_PLAN.ko.md`(한국어) 또는 `notes/*_PLAN.md`(영어) 파일로 디스크에 물리적으로 생성합니다.
2. **최초 작성일 헤더 명시**: 문서 제목(H1) 바로 아래에 최초 작성일 메타데이터를 필수로 기재합니다 (예: `> - **최초 작성일**: YYYY-MM-DD`).
3. **임의 삭제 금지**: AI 에이전트는 플랜 문서를 독단적으로 삭제하거나 압축하지 않으며, 아카이빙 및 정리는 사용자의 재량에 따릅니다.

---

## 5. Directory Structure Convention

```text
grove/
├── cmd/
│   └── grove/        # 단일 통합 CLI 진입점 (main.go: run, deploy, dev, db, idl, new, doctor, bench, test)
├── gateway/          # Traefik 동적 라우팅 및 Hertz API Gateway
│   ├── handler/      # REST API 및 웹 대시보드 핸들러
│   ├── middleware/   # RequestID, JWT Auth, OTel Tracer, ErrorHandler
│   ├── router/       # 라우터 및 미들웨어 체인 등록
│   └── web/          # Pure HTML + htmx 웹 대시보드 (//go:embed)
│       └── templates/# layout.html (VS Code 테마), index.html, partials.html
├── services/         # 도메인별 마이크로서비스 (DIP 인터페이스 기반)
│   ├── auth/         # 인증 서비스 (PocketBase IdP 바인딩)
│   ├── product/      # 상품 카탈로그
│   ├── inventory/    # 재고 수불부 & Valkey 분산 락
│   ├── order/        # 주문 & Transactional Outbox
│   ├── billing/      # 회계 / 청구 (복식부기 원장)
│   └── customer/     # 거래처 관리 (스캐폴딩 예제)
├── idl/              # Protobuf SSOT 인터페이스 정의
│   ├── buf.yaml      # Buf 설정
│   └── proto/        # .proto 도메인 계약 파일들
├── internal/         # 공통 핵심 패키지 (단일 go.mod 모노레포)
│   ├── bridge/       # 하이브리드 브릿지 (0ms 인메모리 vs Kitex RPC 라우터)
│   ├── cache/        # Rueidis CSC L1/L2 캐시 및 Valkey 분산 락
│   ├── config/       # 계층형 설정 로더 (12-Factor)
│   ├── db/           # DB 추상화, sqlc 멀티 엔진 & goose 마이그레이션 (//go:embed)
│   │   ├── repository.go # 도메인 DB 인터페이스 (DIP)
│   │   ├── postgres/     # PostgreSQL sqlc & pgx
│   │   ├── mariadb/      # MariaDB sqlc & mysql driver
│   │   └── migrations/   # goose DDL 마이그레이션 (//go:embed)
│   ├── deploy/       # Nomad HCL 배포 엔진 & Docker Compose 로컬 제어기
│   ├── doctor/       # 9대 포트 및 툴체인 자가진단 엔진
│   ├── event/        # NATS JetStream 발행/소비, Outbox 디스패처, DLQ & AutoReplayer
│   ├── hermetic/     # 초고속 인메모리 밀폐 E2E 테스트 하네스 및 인메모리 Repository
│   ├── id/           # 단조 증가 ULID 식별자 생성기 (B-Tree 최적화)
│   ├── ipc/          # Linux shmipc-go 무복사 공유 메모리 & macOS UDS Fallback
│   ├── logger/       # Uber Zap 고성능 구조화 로거
│   ├── module/       # 자급자족 모듈 생명주기 및 경계 제어 레지스트리
│   ├── registry/     # HashiCorp Consul 서비스 디스커버리
│   ├── scaffold/     # 신규 서비스 보일러플레이트 코드 생성기
│   └── tracer/       # OpenTelemetry 분산 추적 코어 래퍼
├── deploy/           # 인프라 배포 매니페스트
│   ├── docker/       # docker-compose.yml (로컬 7대 인프라)
│   └── nomad/        # Nomad Job Specs (grove-monolith, grove-microservices)
├── doc/              # 공식 기술 사양서 및 실전 운영 매뉴얼 (SSOT)
│   ├── PRODUCTION_SKELETONS.md # 6대 라이브 운영 뼈대 규격서
│   ├── ARCHITECTURE.md
│   ├── DEAD_LETTER_QUEUE.md
│   ├── DUAL_DATABASE_PARITY.md
│   └── ...
├── notes/            # 엔지니어링 맥락, 핸드오버 지식 베이스 및 로드맵
│   ├── ENGINEERING_CONTEXT.md
│   ├── PITFALLS_AND_TRICKS.md
│   ├── GROVE_V1_TARGET_STATE.ko.md
│   ├── GROVE_MODULE_ARCHITECTURE_PLAN.ko.md
│   ├── GROVE_MODULES_PLAN.ko.md
│   └── ...
├── reference/        # 레거시 소스(MS2) 및 초기 설계 초안 아카이브
├── go.mod            # 루트 단일 Go 모듈
├── GEMINI.md         # 프로젝트 엔지니어링 그라운드 룰 (영문 압축 버전)
├── GEMINI.ko.md      # 프로젝트 엔지니어링 그라운드 룰 (국문 상세 원본)
└── Makefile          # 빌드/테스트 자동화
```

---

## 6. Developer & AI Handover Context Index (`notes/`)

다른 머신이나 새 세션에서 작업을 시작하는 AI 에이전트 및 엔지니어는 소스코드를 수정하기 전에 아래 문서들을 반드시 정독하십시오:
- [`notes/ENGINEERING_CONTEXT.md`](notes/ENGINEERING_CONTEXT.md): 핵심 아키텍처 불변식, 실패 교훈(Negative Knowledge), 기각된 대안.
- [`notes/PITFALLS_AND_TRICKS.md`](notes/PITFALLS_AND_TRICKS.md): 코드베이스 내 암초 지도(Landmines), 샌드박스 다이얼 격리, IDL 수동 수정 금지.
- [`notes/GROVE_V1_TARGET_STATE.ko.md`](notes/GROVE_V1_TARGET_STATE.ko.md): v1.0 완성 시점 기대 결과 및 플랫폼 위상.
- [`notes/GROVE_MODULE_ARCHITECTURE_PLAN.ko.md`](notes/GROVE_MODULE_ARCHITECTURE_PLAN.ko.md): 자급자족 모듈 생명주기 및 경계 분리 설계.
- [`notes/GROVE_MODULES_PLAN.ko.md`](notes/GROVE_MODULES_PLAN.ko.md): 5단계 ERP 도메인 모듈 클린룸 재구현 계획.
- [`notes/GROVE_ERP_CORPUS_TEST_EXPANSION_PLAN.ko.md`](notes/GROVE_ERP_CORPUS_TEST_EXPANSION_PLAN.ko.md): 20단계 엔터프라이즈 코퍼스 확충 계획(`v0.2.0`/`v0.3.0`) 및 성능 보존 가이드라인.
- [`doc/DB_BENCHMARK_GUIDE.ko.md`](doc/DB_BENCHMARK_GUIDE.ko.md): Native PostgreSQL 16 vs LionSQL PGWire/TDS DB 계층 벤치마크 및 회귀 검증 가이드.
- [`TODO.md`](TODO.md): 활성 엔지니어링 작업 대시보드.
- [`ROADMAP.md`](ROADMAP.md): 상위 릴리스 및 마일스톤 게이트.
