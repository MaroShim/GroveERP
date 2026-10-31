# Grove Architecture & Product Roadmap (`ROADMAP.md`)

> **Project Motto**: Grow services together  
> **Core Architecture**: Cloud-Native Hybrid Microservice Platform in Go  
> **Guiding Principle**: Radical KISS, Deletion-First & High-Throughput Engineering (Inherited from SQLion & MS2)

---

## 1. Executive Summary & Vision

Grove는 단일 코드베이스와 단일 바이너리(`bin/grove`)를 바탕으로 모놀리스의 개발 생산성과 마이크로서비스의 확장성을 동시에 달성하는 하이브리드 클라우드 네이티브 ERP 플랫폼입니다.

과거 레거시 시스템(`MS2`)의 다중 바이너리 분리 오버헤드와 복잡도를 반경험 삼아, Grove는 **멀티콜 바이너리 패턴(Multi-Call Binary Pattern)**과 **하이브리드 브릿지 패턴(Hybrid Bridge Pattern)**을 통해 "개발은 단일 프로세스 모놀리스(0ms 인메모리)로, 배포는 설정 하나로 분산 RPC"로 전환하는 유연성을 제공합니다.

---

## 2. Strategic Architecture Evolution: Subtractions & Additions

SQLion 프로젝트의 성공 방정식(KISS, 불필요한 레이어 제거, 인메모리 테스트 자립성)을 바탕으로 정의된 아키텍처 진화 전략입니다.

### 2.1 Subtractions (복잡도 제거 및 자립성 강화)
*"아키텍처의 완성은 더 이상 더할 것이 없을 때가 아니라, 더 이상 뺄 것이 없을 때 이루어진다."*

1. **`shmipc-go` 무복사 공유메모리 가속 유지 및 Hertz Gateway IPC 고도화**
   - Linux 환경에서 `/dev/shm` 기반 Zero-Copy 무복사 IPC(`shmipc-go`)를 옵션 플래그(`--enable-shmipc`, `--transport=shmipc`)로 유지하여 초고성능 트랜잭션 대역폭 확보.
   - Hertz Gateway 내부의 Kitex RPC 클라이언트 풀과 백엔드 서비스 간의 `shmipc` 통신 경로를 최적화하고, 필요 시 Hertz 서버 자체의 UDS/커스텀 리스너(`server.WithListener`) 옵션 확장.
   - macOS 및 로컬 개발 환경에서는 POSIX UDS 및 Loopback TCP로 100% 안전하게 자동 폴백(Graceful Fallback)되도록 보장.
2. **Gateway 내장 Auth 엔진 확립 (`PocketBase` 외부 의존 제거)**
   - 별도 SQLite 프로세스로 분리되어 있던 계정/인증 데이터를 메인 RDBMS(PostgreSQL/MariaDB)의 `users` 테이블로 단일화.
   - Argon2id 해싱 및 자체 JWT 발급/검증을 Gateway 내부에 내장하여 외부 프로세스 단일 실패점(SPOF) 및 컨테이너 오버헤드 1개 완전 삭제.
3. **로컬 및 소규모 배포 Ingress 단순화 (`Traefik` 전진 배치 축소)**
   - CloudWeGo Hertz 자체의 Netpoll 기반 고성능 HTTP I/O 역량을 활용하여 단일 노드/로컬에서는 80/443 직접 바인딩.
   - Traefik은 Nomad 대규모 멀티노드 클러스터 배포 시에만 사용하는 선택적 인프라 애드온으로 격하.

### 2.2 Additions (엔터프라이즈 트랜잭션 및 원장 불변성 강화)
*"분산 ERP에서 정상 흐름(Happy Path)은 20%에 불과하며, 실패 시 롤백과 원장 불변성이 80%를 지배한다."*

1. **분산 보상 트랜잭션 오케스트레이터 (Saga Compensation Orchestrator)**
   - 거래 취소 및 실패에 대비한 체계적인 보상 흐름 구현 (`POST /api/orders/:id/cancel`).
   - 재고 원상 복구(`ReleaseStock`) 및 매출 상쇄 역분개 전표(`4100 상품매출 Dr` / `1100 매출채권 Cr`) 원자적 발행.
2. **회계 원장의 절대적 불변성(WORM: Write Once, Read Many) 및 대차평균 엄격 강제**
   - 분개장(`journal_entries`, `journal_lines`)에 대한 임의 수정(`UPDATE`) 및 삭제(`DELETE`) 원천 차단.
   - `DebitSum == CreditSum` 대차평균 1원 단위 어설션 검증을 통과해야만 전표 등록이 가능한 업무 불변식 강제.
   - 장부 수정은 오직 '역분개 전표(Reversal Entry)' 신규 발행을 통해서만 가능하도록 통제.
3. **완전 무결 인메모리 테스트 하네스 (`grove test --hermetic`)**
   - Docker 데몬 및 외부 인프라 없이도 단 1초 만에 주문 ➔ 재고 ➔ 결제 ➔ 분개장 전체 트랜잭션을 검증하는 초고속 테스트 스위트 제공.

---

## 3. Product & Engineering Milestones Overview

```text
+--------------------------------------------------------------------------+
| Milestone 1: The Backbone Core (COMPLETED)                               |
| - Single go.mod Monorepo & Multi-Call CLI Binary (bin/grove)             |
| - Hybrid Bridge Routing (In-Memory 0ms vs Kitex RPC)                     |
| - Rule 13 High-Throughput Principles (ULID, Single Atomic Outbox, Sonic) |
| - Dual Storage SSOT (PostgreSQL & MariaDB via sqlc & goose //go:embed)   |
| - Protobuf IDL SSOT (Simultaneous Kitex RPC & gRPC stub generation)      |
| - Rueidis CSC L1/L2 Cache & Valkey Non-blocking Distributed Lock         |
| - NATS JetStream Event-Driven Stock Reduction & Double-Entry Ledger      |
| - Server-Driven Dashboard Panels ([INV.04] Inventory, [ACC.05] Ledger)   |
| - Idempotent Seeder (grove dev seed) & Doctor CLI (grove doctor)         |
+--------------------------------------------------------------------------+
                                    |
                                    v
+--------------------------------------------------------------------------+
| Milestone 2: Enterprise Resilience & Module Architecture (COMPLETED)     |
| - Saga Compensation (POST /api/orders/:id/cancel, Stock Restoration)     |
| - WORM Immutable Double-Entry Ledger & DB Trigger Balancing Invariants   |
| - Microsecond In-Memory Hermetic Test Harness (grove test --hermetic)    |
| - MariaDB 11 Dual-Storage 100% Feature Parity & OpenTelemetry Tracing    |
| - 3-Tiered NATS DLQ Pipeline, AutoReplayer Daemon & Dashboard/CLI UI     |
| - RDBMS Read Replica CQRS Routing & Rueidis L1 CSC Locality (~100ns)     |
| - Self-Contained Module Architecture (internal/module & boundary tests)  |
+--------------------------------------------------------------------------+
                                    |
                                    v
+--------------------------------------------------------------------------+
| Milestone 3: Clean-Room ERP Domain Module Expansion (CURRENT FOCUS)      |
| - Phase 1: CRM & B2B (Customer Master, Tier, Credit Limit Control)       |
| - Phase 2: Warehouse (Multi-Warehouse, Location, Safety Stock Restock)   |
| - Phase 3: Finance (Chart of Accounts, AR/AP Payment, Expense Claim)     |
| - Phase 4: HRM (Organization, Department, Employee, Attendance Base)     |
| - Phase 5: Core Common (Declarative RBAC, locales i18n, Async Workers)   |
+--------------------------------------------------------------------------+
                                    |
                                    v
+--------------------------------------------------------------------------+
| Milestone 4: Production Scale, Multi-Tenancy & Analytics (FUTURE)        |
| - Traffic Surge: Valkey Lua Atomic DECRBY, PG LISTEN/NOTIFY, Partitioning|
| - Multi-Tenant Schema Isolation & Row-Level Security (RLS)               |
| - Cloud Orchestration: HashiCorp Nomad & Kubernetes (Helm / Kustomize)   |
| - Dynamic Traffic Routing with Traefik & Consul Service Mesh             |
| - Production OpenTelemetry / Jaeger / Prometheus Observability           |
| - ClickHouse Analytical Store for Real-Time Financial BI Cubes           |
| - eBPF-Powered Kernel-Level Microservice Network Monitoring              |
+--------------------------------------------------------------------------+
```

---

## 4. Comprehensive Milestone Breakdown

### Milestone 1: The Backbone Core (완료)
- **달성 목표**: 단일 트랜잭션 수직 슬라이스(주문 ➔ 재고 선점 ➔ 아웃박스 ➔ NATS ➔ 분개장 생성) 완성 및 실시간 대시보드 시각화.
- **주요 결과물**:
  - `cmd/grove`: 멀티콜 단일 바이너리(`bin/grove`) 아키텍처 안착 (`doc/MULTI_CALL_BINARY_PATTERN.md`).
  - `internal/bridge`: 인메모리 0ms와 분산 RPC를 투명 전환하는 하이브리드 라우팅 브릿지.
  - `internal/id`: 단조 증가 ULID(`ord_`, `inv_`, `evt_`, `je_`, `jl_`)로 RDBMS B-Tree 파편화 원천 제거.
  - `internal/db`: `sqlc` 멀티 엔진(PostgreSQL, MariaDB) 및 goose `//go:embed` 스키마 마이그레이션.
  - `internal/cache`: Rueidis CSC L1 메모리 캐시(0ms 룩업) 및 Valkey 분산 락.
  - `internal/event`: 단일 원자적 `CreateWithOutbox` 트랜잭션 및 NATS JetStream 배치 디스패처.
  - `gateway/web`: Pure HTML5 + htmx 기반 실시간 재고 수불부(`[INV.04]`) 및 복식부기 원장(`[ACC.05]`) 패널.
  - `internal/db/seeder.go`: 1초 만에 멱등하게 초기 데이터를 주입하는 `grove dev seed`.
  - `internal/doctor/doctor.go`: 9대 포트 및 툴체인을 점검하는 `grove doctor`.
  - `gateway/handler/swagger.go`: OpenAPI 3.0 스펙 및 Swagger UI 내장 서빙.
  - `deploy/docker/docker-compose.yml`: 로컬 개발용 8대 인프라 컨테이너 스택 정의.

### Milestone 2: Simplicity & Enterprise Resilience (현재 진행 단계)
- **목표**: 불필요한 외부 의존성을 걷어내어 시스템을 가볍게 만들고, 주문 취소 및 회계 역분개 등 실패 복구 체계를 완비.
- **Phase 2A (Subtractions & Transport Optimization)**:
  - `internal/ipc`: Linux `shmipc-go` 무복사 공유메모리 가속 유지 및 macOS UDS 자동 폴백 안정화.
  - `gateway/middleware`: 메인 DB 기반 Argon2id + JWT 내장 인증 구축 (PocketBase 컨테이너 퇴역).
  - `gateway`: 로컬 개발 시 Hertz 직접 바인딩으로 Traefik 상시 전진 배치 축소.
- **Phase 2B (Additions - 엔터프라이즈 정합성)**:
  - `services/order`: `POST /api/orders/:id/cancel` 보상 트랜잭션 오케스트레이션.
  - `services/inventory`: `InventoryBridge.ReleaseStock`을 통한 재고 원상 복구.
  - `services/billing`: 매출 상쇄 역분개 전표(`4100 Dr` / `1100 Cr`) 원자적 발행 및 WORM 불변 회계 원장 강제.
  - `services/billing`: `DebitSum == CreditSum` 대차평균 엄격 검증 어설션.
- **Phase 2C (Verification & Testing)**:
  - `cmd/grove`: 외부 컨테이너 없이 1초 검증 가능한 `grove test --hermetic` 인메모리 하네스.
  - 실제 7대 로컬 컨테이너 환경(`grove dev up`) 기반 라이브 스모크 테스트.
  - MariaDB(`DB_DRIVER=mariadb`) 100% 기능 패리티 검증.
  - Jaeger APM 분산 추적 Waterfall 렌더링 점검.

### Milestone 3: Advanced Domain Expansion & Enterprise Modules (차기 도메인 확장)
- **목표**: 실제 엔터프라이즈 B2B 비즈니스 운영에 필요한 심화 도메인 규칙 및 배치 모듈 구현.
- **핵심 과제**:
  - **B2B 거래처(Customer) & 공급사(Vendor) 관리**: 거래처 마스터 및 외상 매출 한도(Credit Limit) 초과 시 주문 거절 로직.
  - **안전재고 임계치 & 자동 보충 발주**: 품목별 `safety_stock_threshold` 도달 시 NATS `inventory.low_stock` 이벤트 발행 및 원클릭 입고.
  - **비동기 백그라운드 알림 워커**: 과거 `MS2`의 결손 과제였던 `email-worker` 공식 구현 (주문 확인서/송장 발송, 지수 백오프, DLQ).
  - **다중 통화(Multi-Currency) & 세무 계산 엔진**: VAT, 판매세, 실시간 환율 변환 및 복수 통화 전표 지원.
  - **대용량 배치 데이터 수입/수출(Batch Ingestion)**: 카탈로그 및 원장 데이터 Bulk CSV/Excel 고속 처리 엔진.
  - **듀얼 스토리지 자동화 테스트 스위트**: MariaDB 엔진에 대한 CI 상시 회귀 테스트 파이프라인.

### Milestone 4: Production Scale, Multi-Tenancy & Analytics (장기 운영 및 분석)
- **목표**: 무중단 대규모 트래픽 분산 처리, 멀티 테넌시 보안 격리 및 분석 인프라 연동.
- **핵심 과제**:
  - **트래픽 폭증 시 3단계 고속 확장 전략 (Traffic Surge Scale-Up Strategy)**:
    1. **조회 분산 (Read Replica Pool)**: PostgreSQL Master-Replica 풀 연동으로 게이트웨이 및 대시보드 대량 조회 부하를 읽기 전용 복제본으로 분기 (100,000+ QPS 확보).
    2. **초고속 핫딜 재고 선점 엔진 (Valkey Lua Atomic Counter)**: 대규모 동시 주문 시 단일 품목 분산 락(Spin-lock/대기) 경합을 배제하고, Redis Lua 스크립트 기반 원자적 `DECRBY`로 사전 차감 후 비동기 RDBMS 영속화 (~10,000 TPS 도달).
    3. **초저지연 Outbox 푸시 (PostgreSQL LISTEN / NOTIFY)**: 100~200ms 주기 폴링 방식을 DB 레벨 이벤트 푸시 또는 Debezium CDC로 고도화하여 E2E 완결 지연 시간을 250ms에서 50ms 미만으로 극소화.
  - **멀티 테넌트 스키마 격리**: 테넌트별 테넌트 ID 파티셔닝 또는 RDBMS Row-Level Security(RLS) 적용.
  - **클라우드 오케스트레이션**: HashiCorp Nomad HCL 스펙 최적화 및 Kubernetes (Helm / Kustomize) 매니페스트 제공.
  - **인프라 서비스 메시**: Traefik + Consul Service Mesh 기반 고가용성 동적 라우팅 및 mTLS.
  - **프로덕션 옵저버빌리티**: OpenTelemetry / Jaeger / Prometheus / Grafana 대시보드 템플릿 제공.
  - **데이터 레이크 CDC 스트리밍**: Kafka / Redpanda 보조 이벤트 싱크를 통한 변경 데이터 캡처(CDC).
  - **ClickHouse 실시간 재무 분석 스토어**: 대규모 트랜잭션 집계 및 실시간 재무 BI 큐브 쿼리 가속.
  - **eBPF 기반 커널 레벨 네트워크 모니터링**: 마이크로서비스 간 IPC 지연 및 네트워크 패킷 커널 프로파일링.

---

## 5. Document Relations & Governance

- **전략적 로드맵 (Why & What & Milestones)**: [`ROADMAP.md`](file:///Users/maro/Projects/grove/ROADMAP.md) (본 문서 - 단일 진실 공급원 SSOT)
- **실행형 태스크 체크리스트 (Action Items)**: [`TODO.md`](file:///Users/maro/Projects/grove/TODO.md)
- **엔지니어링 맥락 및 문제해결 핸드북**: [`notes/ENGINEERING_CONTEXT.md`](file:///Users/maro/Projects/grove/notes/ENGINEERING_CONTEXT.md), [`notes/PITFALLS_AND_TRICKS.md`](file:///Users/maro/Projects/grove/notes/PITFALLS_AND_TRICKS.md)
- **아키텍처 결정 기록**: [`doc/ADR.md`](file:///Users/maro/Projects/grove/doc/ADR.md)
- **변경 이력 관리**: [`CHANGELOG.md`](file:///Users/maro/Projects/grove/CHANGELOG.md)
