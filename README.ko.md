# GroveERP

[![CI Pipeline](https://github.com/MaroShim/GroveERP/actions/workflows/ci.yml/badge.svg)](https://github.com/MaroShim/GroveERP/actions)
[![Go Version](https://img.shields.io/badge/Go-1.26%2B-00ADD8.svg?logo=go&logoColor=white)](go.mod)
[![License: GPL-3.0](https://img.shields.io/badge/License-GPL--3.0-green.svg)](LICENSE)
[![Architecture](https://img.shields.io/badge/Architecture-Hybrid%20Bridge%20(0ms%20%7C%20Kitex)-blueviolet)](doc/HYBRID_BRIDGE_ARCHITECTURE.ko.md)
[![Throughput](https://img.shields.io/badge/Throughput-3%2C018%20TPS%20(P50%2018ms)-success)](doc/BENCHMARK.md)
[![Hermetic E2E](https://img.shields.io/badge/E2E%20Latency-%3C%201ms%20Hermetic-brightgreen)](doc/HERMETIC_TESTING_GUIDE.ko.md)
[![Website](https://img.shields.io/badge/Website-groveerp.com-1b5e20)](https://groveerp.com)

> **English**: [README.md](README.md)  
> **웹사이트**: [groveerp.com](https://groveerp.com) | **GitHub**: [github.com/MaroShim/GroveERP](https://github.com/MaroShim/GroveERP)  
> **모토**: Grow services together (서비스를 함께 성장시키다)  
> **핵심 철학**: 개발은 모놀리스로, 배포는 마이크로서비스로 (Hybrid Bridge Pattern)

GroveERP는 Go 언어로 작성된 고성능 클라우드 네이티브 하이브리드 마이크로서비스 ERP 플랫폼입니다. Bytedance CloudWeGo 스택(Hertz, Kitex, Netpoll, Sonic)과 HashiCorp 인프라(Nomad, Consul)를 결합하여 단일 모놀리스의 개발 생산성을 유지하면서도 1ms 미만의 초고속 트랜잭션 처리량을 달성합니다.

---

## 아키텍처 철학

```
-----------------------------------------------------------------------------------
                                  Grove Gateway
                Traefik Ingress  -->  Hertz (Netpoll I/O + Sonic JSON)
                htmx 서버 주도형 웹 UI & OpenAPI 3.0 대화형 Swagger
-----------------------------------------------------------------------------------
                                         |
                       Hybrid Bridge Registry [INVARIANT:SingleGoModMonorepo]
             [APP_MODE=monolith]                 [APP_MODE=microservice]
                      |                                     |
         인메모리 함수 호출 (0ms)                    Kitex Netpoll RPC (TCP/UDS)
                      |                                     |
-----------------------------------------------------------------------------------
                                도메인 서비스 및 모듈
    Product Catalog  |  Inventory & Lock  |  Order & Outbox  |  Billing | Customer
-----------------------------------------------------------------------------------
           |                        |                    |         |         |
     Rueidis CSC L1           Valkey DistLock      Transactional Double  Credit Limit
     (~100ns RAM Hit)      (lock:inventory:item)       Outbox    Ledger    Control
           |                        |                    |         |         |
           +------------------------+--------------------+---------+---------+
                                         |
-----------------------------------------------------------------------------------
                         영속성 및 이벤트 스트리밍 인프라
        듀얼 SSOT: PostgreSQL 16 / LionSQL (pgx/v5)  |  MariaDB 11 (sqlc 듀얼 엔진)
        Read Replica CQRS 라우팅 및 서킷 브레이커 기반 Master 자동 폴백
        이벤트 브로커: NATS JetStream & 3단계 DLQ Auto-Replayer
        인증 공급자(IdP): PocketBase 격리형 IdP (로컬 JWT 서명 검증)
        관측성(Observability): OpenTelemetry OTLP Tracer & Jaeger APM (:16686)
-----------------------------------------------------------------------------------
```

### 1. 개발은 모놀리스로, 배포는 마이크로서비스로
`--mode=monolith` 또는 `--mode=microservice` 플래그 전환만으로 인메모리 직접 메서드 디스패치(마이크로초 미만)와 분산 Kitex Netpoll RPC 사이를 전환할 수 있습니다(모놀리스는 ACID `UnitOfWork`, 분산 모드는 명시적 Saga 보상으로 동일한 업무 불변식을 보장).

### 2. 단일 왕복 원자적 CTE 및 Transactional Outbox `[INVARIANT:HighThroughputBaseline]` (3,018 TPS 기준선)
주문, 주문 품목, Outbox 이벤트(`CreateWithOutbox`)와 복식부기 분개장 헤더 및 차변/대변 라인(`CreateJournal`)을 **단 1회 왕복의 원자적 PostgreSQL CTE(`WITH ... INSERT ... SELECT`)** 로 영속화합니다. 여기에 Rueidis L1 RAM Write-Through 캐싱(~100ns), `UNIQUE` 제약 기반 낙관적 멱등성 검사, 조건부 `UPDATE ... RETURNING *` 재고 예약을 결합하여 분산 2단계 커밋(2PC) 없이도 **초당 3,018.0건의 주문 처리량(P50 18.08ms, Min 1.65ms)** 과 100% 복식부기 대차평형을 유지합니다.

### 3. `sqlc` & `goose` 기반 멀티 엔진 스토리지 SSOT (PostgreSQL, LionSQL & MariaDB)
무거운 ORM 오버헤드를 배제하고 **PostgreSQL 16 / [LionSQL](https://lionsql.com)** ([GitHub](https://github.com/MaroShim/LionSQL), `pgx/v5` PGWire 및 TDS)과 **MariaDB 11** (`mysql`) 모두에 대해 타입 안전한 SQL 코드를 생성합니다. LionSQL은 완전한 PostgreSQL 호환 모드로 동작하며 동일한 스키마, 마이그레이션, 리포지토리 파이프라인을 공유합니다. 또한 `//go:embed`로 내장된 Goose DDL 마이그레이션을 통해 단일 바이너리 실행만으로 스키마 업그레이드를 자동 수행합니다.

### 4. 빌드리스(Buildless) 서버 주도형 UI `[INVARIANT:BuildlessFrontend]`
순수 HTML5, Go `html/template`, `htmx` 조합으로 5초 주기 실시간 폴링과 즉각적인 부분 DOM 교체를 구현했습니다. Node.js, Webpack, 무거운 JavaScript SPA 프레임워크 빌드 파이프라인이 전혀 필요하지 않습니다.

---

## 고성능 기술 스택

| 구성 요소 | 기술 | 역할 |
|---|---|---|
| **API 게이트웨이** | CloudWeGo Hertz | 멀티코어 Netpoll I/O 멀티플렉싱 및 Sonic SIMD JSON |
| **RPC 엔진** | CloudWeGo Kitex | UDS / `shmipc` 폴백을 지원하는 고성능 Protobuf RPC |
| **영속성 계층** | PostgreSQL 16 / [LionSQL](https://lionsql.com) & MariaDB 11 | 멀티 방언 `sqlc` 코드 생성 기반 관계형 SSOT (PGWire, TDS & MySQL) |
| **마이그레이션** | goose (`//go:embed`) | 바이너리 내장형 무의존 DDL 스키마 마이그레이션 |
| **L1/L2 캐싱** | Rueidis (Client-Side Caching) | 핫 카탈로그 및 재고 조회용 0ms 인프로세스 RAM 캐시 |
| **분산 락** | Valkey 7 (Redis 프로토콜) | 품목 단위 논블로킹 동시성 제어 |
| **이벤트 브로커** | NATS JetStream | 고처리량 분산 이벤트 스트리밍 |
| **인증 공급자(IdP)** | PocketBase (격리형 IdP) | RBAC(`admin`, `operator`, `viewer`) 기반 Zero-Hop JWT 인증 |
| **APM 관측성** | OpenTelemetry & Jaeger | 분산 컨텍스트 전파 (`trace_id`, `span_id`) |
| **오케스트레이션** | HashiCorp Nomad & Consul | 무중단 블루/그린 배포 및 서비스 디스커버리 |

---

## 3분 빠른 시작 (Quickstart)

### 사전 요구 사항
- Go 1.26 이상 (`go.mod`: `go 1.26.6`)
- Docker & Docker Compose
- Protobuf 컴파일러(`protoc`), `kitex`, `buf` (IDL 코드 생성 시 선택 사항)

### 1. 로컬 인프라 시작
8개 컨테이너로 구성된 로컬 개발 스택(Postgres, MariaDB, Valkey, NATS, Consul, Traefik, PocketBase, Jaeger)을 실행합니다.
```bash
make dev-up
```

### 2. 데이터베이스 마이그레이션 실행
바이너리에 내장된 Goose 마이그레이션을 로컬 PostgreSQL 데이터베이스에 적용합니다.
```bash
make migrate-pg
# 또는 LionSQL 사용 시:
# ./bin/grove db migrate --driver=lionsql
# 또는 MariaDB 사용 시:
# make migrate-mariadb
```

### 3. 데모 데이터 시딩
기초 엔터프라이즈 하드웨어 품목 카탈로그, 초기 재고 수량, 복식부기 원장 데이터를 주입합니다.
```bash
./bin/grove dev seed
```

### 4. 시스템 상태 점검
자가 진단 도구를 실행해 로컬 포트 및 인프라 연결 상태를 확인합니다.
```bash
./bin/grove doctor
```

### 5. 플랫폼 실행
통합 모놀리스 런타임을 시작합니다.
```bash
./bin/grove run --mode=monolith
```
접속 주소:
- **웹 대시보드**: http://localhost:8080/dashboard
- **Swagger 대화형 API**: http://localhost:8080/swagger
- **Jaeger 트레이싱 UI**: http://localhost:16686
- **PocketBase 관리자 UI**: http://localhost:8090/_/

---

## 로컬 인프라 포트 매트릭스

| 포트 | 서비스 | 프로토콜 | 설명 |
|---|---|---|---|
| `:8080` | Grove Gateway | HTTP | REST API, OpenAPI Swagger UI 및 htmx 대시보드 |
| `:5432` | PostgreSQL 16 | TCP | 기본 ERP 관계형 SSOT 데이터베이스 |
| `:5433` / `:1433` | LionSQL | PGWire / TDS | 선택형 PostgreSQL 호환 및 T-SQL 고동시성 OLTP 엔진 |
| `:3306` | MariaDB 11 | TCP | 보조 듀얼 엔진 관계형 데이터베이스 |
| `:6379` | Valkey 7 | RESP | L1/L2 클라이언트 사이드 캐시 및 분산 락 |
| `:4222` | NATS JetStream | TCP | 이벤트 스트리밍 브로커 및 Outbox 디스패처 |
| `:8222` | NATS Monitoring | HTTP | NATS JetStream 관리 및 메트릭 UI |
| `:8500` | HashiCorp Consul | HTTP/DNS | 서비스 등록, 헬스 체크 및 디스커버리 |
| `:8090` | PocketBase | HTTP | 격리형 IdP 인증 서버 |
| `:80` | Traefik Reverse Proxy | HTTP | 동적 라우팅 인그레스 |
| `:8082` | Traefik Dashboard | HTTP | Traefik 트래픽 관리 대시보드 |
| `:16686`| Jaeger UI | HTTP | 분산 트레이스 추적 콘솔 |
| `:4317` | OTLP gRPC | gRPC | OpenTelemetry 콜렉터 트레이스 수신기 |
| `:8881` | Product RPC | Kitex | 마이크로서비스 모드: Product 서비스 엔드포인트 |
| `:8882` | Inventory RPC | Kitex | 마이크로서비스 모드: Inventory 서비스 엔드포인트 |
| `:8883` | Order RPC | Kitex | 마이크로서비스 모드: Order 서비스 엔드포인트 |
| `:8884` | Billing RPC | Kitex | 마이크로서비스 모드: Billing 서비스 엔드포인트 |

---

## CLI 명령어 레퍼런스

```bash
# 1. 시스템 자가 진단
grove doctor

# 2. 로컬 인프라 관리
grove dev up                    # 8-컨테이너 로컬 스택 기동
grove dev status                # 컨테이너 상태 및 포트 바인딩 점검
grove dev seed                  # 멱등 데모 카탈로그 및 재고 주입
grove dev down                  # 인프라 정상 종료

# 3. 데이터베이스 스키마 작업
grove db migrate --driver=postgres   # PostgreSQL 마이그레이션 적용
grove db migrate --driver=lionsql    # LionSQL(PGWire) 마이그레이션 적용
grove db migrate --driver=mariadb    # MariaDB 마이그레이션 적용
grove db seed --driver=postgres      # 대상 PostgreSQL 데이터베이스 시딩
grove db seed --driver=lionsql       # 대상 LionSQL 데이터베이스 시딩

# 4. 런타임 실행 모드
grove run --mode=monolith                           # 0ms 인메모리 통합 바이너리 (:8080)
grove run --mode=microservice --service=gateway     # Hertz API 게이트웨이
grove run --mode=microservice --service=product     # Kitex Product RPC 서버 (:8881)
grove run --mode=microservice --service=inventory   # Kitex Inventory RPC 서버 (:8882)
grove run --mode=microservice --service=order       # Kitex Order RPC 서버 (:8883)
grove run --mode=microservice --service=billing     # Kitex Billing RPC 서버 (:8884)

# 5. 로컬 데몬 생명주기 관리 (로컬 개발 및 데모용)
grove start                     # 백그라운드 데몬 시작 (/livez 헬스 체크 대기)
grove status                    # 데몬 PID, 가동 시간, HTTP 상태 확인
grove restart                   # 기존 플래그 유지하며 무중단 재시작
grove stop                      # 정상 SIGTERM 종료 (10초 초과 시 SIGKILL)

# 6. IDL 및 코드 생성 [INVARIANT:ProtobufSSOT]
grove idl gen                   # idl/proto/*.proto에서 Kitex 및 gRPC 스텁 생성

# 7. 서비스 스캐폴딩
grove new service <name>        # 신규 도메인 마이크로서비스 보일러플레이트 생성

# 8. 클러스터 배포
grove deploy --env=prod --mode=monolith --dry-run   # Nomad HCL 잡 스펙 검증
grove deploy --env=prod --mode=monolith             # 모놀리스 잡을 Nomad에 배포
grove deploy --env=prod --mode=microservice         # 분산 서비스들을 Nomad에 배포

# 9. Dead Letter Queue (DLQ) 및 이벤트 안전망
grove events dlq list           # 격리된 Dead-Letter 레코드 목록 조회
grove events dlq show <id>      # 페이로드 및 오류 진단 상세 조회
grove events dlq replay <id>    # 원래 토픽으로 메시지 재발행
grove events dlq purge          # 모든 DLQ 레코드 정리
```

---

## 전체 문서 안내 (Documentation Suite)

`doc/` 디렉터리에서 상세한 아키텍처 명세, 표준 가이드, 운영 플레이북을 확인할 수 있습니다.

- [최종 사용자 웹 대시보드 매뉴얼 (한국어)](doc/USER_MANUAL.ko.md): 일상 ERP 운영, PDF/CSV 내보내기, Day-1 초기 세팅을 위한 화면 중심 가이드
- [ADR (아키텍처 결정 기록)](doc/ADR.md): 15개 핵심 구조 결정 기록
- [시스템 아키텍처 명세](doc/ARCHITECTURE.md): 토폴로지, 5단계 주문 백본, 컴포넌트 상세 설계
- [멀티콜 바이너리 패턴](doc/MULTI_CALL_BINARY_PATTERN.md): 단일 바이너리 배포 아키텍처와 레거시 다중 바이너리 비교
- [운영 및 런북 가이드](doc/OPERATIONS.md): 컨테이너 운영, 포트 매핑, Nomad 클러스터 배포
- [Dead Letter Queue (DLQ) 및 지연 자동 재처리 가이드](doc/DEAD_LETTER_QUEUE.md): 3단계 복원력 파이프라인, 오류 분류, CLI/API/htmx 운영 및 복구 런북
- [REST API 레퍼런스](doc/API_REFERENCE.md): 전체 REST API 엔드포인트, 요청/응답 계약, RBAC 권한 매트릭스
- [데이터 사전 (Data Dictionary)](doc/DATA_DICTIONARY.md): 듀얼 관계형 엔진 전체 스키마 명세
- [보안 및 위협 모델](doc/SECURITY.md): PocketBase IdP 격리, 심층 방어, 컨테이너 하드닝
- [고가용성 및 복원력](doc/HIGH_AVAILABILITY.md): 4계층 타임아웃 격리, Graceful Shutdown, 서킷 브레이커
- [제품 로드맵](ROADMAP.md): 코어 백본에서 엔터프라이즈 멀티테넌트 ERP까지의 진화 로드맵
- [고처리량 이벤트 정산 아키텍처](doc/archive/EVENT_SETTLEMENT_TUNING.md): Outbox 비동기 파이프라이닝, 적응형 폴링, NATS 이행 워커 풀
- [분산 멱등성 및 원자적 트랜잭션](doc/IDEMPOTENCY_AND_TRANSACTIONS.md): 4계층 멱등성 방어, `CreateWithOutbox`, 재고 선점 보호
- [이벤트 스트리밍 및 NATS JetStream 운영](doc/EVENT_STREAMING_NATS.md): 서브젝트 토폴로지, 내구성 컨슈머 불변식, 워커 풀, CLI 진단
- [듀얼 데이터베이스 패리티 및 멀티 엔진 SQL](doc/DUAL_DATABASE_PARITY.md): PostgreSQL/MariaDB 런타임 전환, `sqlc` 멀티 엔진, 방언 차이 처리
- [성능 및 레이턴시 벤치마크](doc/BENCHMARK.md): E2E 트랜잭션 레이턴시 실측 및 벤치마크 재현 가이드
- [트러블슈팅 플레이북](doc/TROUBLESHOOTING.md): 주요 운영 장애 유형별 조치 플레이북
- [로컬 라이프사이클 CLI 가이드](doc/LOCAL_LIFECYCLE_CLI.ko.md): 로컬 백그라운드 데몬 관리 (`start`, `stop`, `restart`, `status`)
- [세무 로컬라이제이션 및 한국 세법 명세](doc/FISCAL_LOCALIZATION_AND_KOREA_TAX.ko.md): 국가 우선 세무 프레임워크, 부가가치세 계산, 4대보험 급여 규칙, Modulus-10 사업자번호 검증
- [세무 로컬라이제이션 및 미국 세법 명세](doc/FISCAL_LOCALIZATION_US_TAX.ko.md): 미국 연방 판매세/사용세 엔진, IRS EIN 검증기, US-GAAP 계정과목표, FICA 급여 규칙
- [하이브리드 브릿지 아키텍처](doc/HYBRID_BRIDGE_ARCHITECTURE.ko.md): 0ms 인메모리 메서드 디스패치 vs Kitex Netpoll RPC 심층 분석
- [구매 및 조달 명세](doc/MODULE_PROCUREMENT_AND_PURCHASING.ko.md): 공급사 마스터, 발주서(PO) 발행, 3-Way Matching AP 분개
- [급여 및 보상 명세](doc/MODULE_PAYROLL_AND_COMPENSATION.ko.md): 급여 구조, 월별 급여 배치, 대차평형 H2R 원장 정산
- [기여 가이드 (Contributing)](CONTRIBUTING.md): 3단계 프리커밋 파이프라인, Hermetic 테스트, 개발 워크플로

---

## 라이선스 및 저작권

### 저작권
Copyright (c) 2024-2026 Maro Shim and GroveERP Authors. All rights reserved.

### 오픈소스 라이선스
GroveERP는 **GNU General Public License v3 (GPL-3.0-or-later)** 에 따라 배포되는 자유 오픈소스 소프트웨어입니다. 전체 라이선스 전문은 [LICENSE](LICENSE)를 참조하세요.

### 서드파티 소프트웨어 및 출처 표기
GroveERP는 호환 가능한 퍼미시브 라이선스의 고성능 오픈소스 소프트웨어를 기반으로 구축되었습니다.
- **Bytedance CloudWeGo** (Hertz, Kitex, Netpoll, Sonic): Apache License 2.0
- **htmx** (Big Sky Software): BSD 2-Clause License
- **Uber Zap Logger**: MIT License
- **NATS Go Client & JetStream** (Synadia Communications): Apache License 2.0
- **pgx Toolkit** (Jack Christensen): MIT License
- **Rueidis Client** (Rueian): Apache License 2.0
- **OpenTelemetry Go SDK**: Apache License 2.0

전체 서드파티 저작권 고지 및 상세 출처는 [NOTICE](NOTICE)에서 확인할 수 있습니다.
