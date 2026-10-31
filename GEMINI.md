# Grove Ground Rules & Engineering Guidelines

> Project Motto: Grow services together
> Core Architecture: Cloud-Native Hybrid Microservice Platform in Go

---

## 1. Project Overview & Philosophy

Grove는 Bytedance CloudWeGo 스택(Hertz, Kitex)과 HashiCorp 인프라(Nomad, Consul)를 결합한 고성능 클라우드 네이티브 마이크로서비스 ERP 플랫폼입니다.

- Philosophy: Develop as a Monolith, Deploy as Microservices (하이브리드 브릿지 패턴)
- Code Toggle: 비즈니스 로직 수정 없이 설정 하나(APP_MODE=monolith vs microservice)로 인메모리 함수 호출(0ms)과 분산 RPC 네트워크 호출을 투명하게 전환합니다.

---

## 2. Core Ground Rules

### Rule 1. PocketBase 격리 IdP 원칙 (선택지 A)
- 목적: 초기 부트스트랩 단계에서 브라우저 기반 관리자 화면(/_/)과 인증 UI를 즉시 활용하여 빠른 시각적 피드백을 확보합니다.
- 엄격한 경계 준수:
  1. PocketBase의 내장 SQLite에는 오직 계정(이메일, 비밀번호, 역할) 및 토큰 발급 관련 메타데이터만 보관합니다.
  2. ERP 비즈니스 데이터(주문, 재고, 품목, 회계 분개 등)는 절대로 PocketBase SQLite에 저장하지 않습니다.
  3. Hertz Gateway는 PocketBase 소스나 DB를 직접 참조하지 않고, 발급된 JWT 서명 검증만 수행하여 완전한 결합도 분리를 유지합니다.

### Rule 2. RDBMS 단일 진실 공급원 (SSOT) 및 듀얼 스토리지 지원
- 모든 ERP 비즈니스 도메인 데이터와 거래 불변 원장(Ledger)은 PostgreSQL 또는 MariaDB에만 영속화합니다.
- Repository 인터페이스 기반 의존성 역전(DIP):
  - 도메인 서비스는 RDBMS 구현체를 직접 참조하지 않고 OrderRepository, InventoryRepository 등의 순수 Go 인터페이스만 의존합니다.
- sqlc 멀티 엔진:
  - sqlc.yaml에서 PostgreSQL(pgx/v5)과 MariaDB(mysql) 코드를 각각 생성합니다.
  - 런타임 환경변수(DB_DRIVER=postgres | mariadb)로 재컴파일 없이 스토리지를 교체할 수 있어야 합니다.

### Rule 3. goose DB 마이그레이션 및 //go:embed 원칙
- 마이그레이션 도구는 goose로 일원화합니다.
- DDL 파일은 //go:embed를 통해 단일 Go 바이너리에 내장하여, 앱 실행 시 DB 자동 마이그레이션을 지원합니다.
- 디렉터리 분리 규칙:
  - internal/db/migrations/postgres/*.sql (PostgreSQL 방언)
  - internal/db/migrations/mariadb/*.sql (MariaDB 방언)
- 단일 파일 내 +goose Up 및 +goose Down을 함께 관리합니다.

### Rule 4. IDL Protobuf 단일 진실 공급원 (SSOT) 원칙
- 모든 서비스 인터페이스와 데이터 모델은 Protobuf로 통일합니다.
- Thrift 이중 작성을 금지하며, idl/proto/*.proto 파일 하나로부터 다음을 동시 생성합니다:
  1. 내부 초고속 RPC 스텁: Kitex Netpoll RPC (kitex -type protobuf)
  2. 외부 표준 gRPC 스텁: grpc-go
- 빌드 자동화: grove idl gen 명령으로 일괄 생성합니다.

### Rule 5. 네트워크 계층 분리 및 shmipc-go Fallback 원칙
- 외부 통신:
  - Ingress: Traefik (Consul 태그 기반 동적 라우팅)
  - REST: Hertz (Netpoll I/O 멀티플렉싱 + Sonic SIMD JSON)
  - External gRPC: grpc-go
- 내부 통신:
  - Kitex Netpoll RPC
- Local IPC 환경 적응:
  - 로컬 개발 환경(macOS): Unix Domain Socket(UDS) 또는 Loopback TCP로 개발 생산성 보장.
  - 프로덕션 배포(Linux Nomad 노드): 플래그 활성화로 shmipc-go 무복사(Zero-Copy) 공유 메모리 가속 적용.

### Rule 6. 단일 go.mod 모노레포 원칙
- services/ 아래 개별 마이크로서비스마다 go.mod를 분리하지 않고, 루트에 단 하나의 go.mod를 유지합니다.
- 모듈 분리로 인한 replace 지옥을 방지하고, 브릿지 패턴(모놀리스 인메모리 호출 vs 마이크로서비스 RPC)을 손쉽게 전환할 수 있도록 구조를 단순화합니다.

### Rule 7. 다단계 캐싱 및 이벤트 스트리밍 원칙
- L1/L2 캐싱: Rueidis Client-Side Caching(CSC)을 적용하여 Gateway의 인증 토큰 검증 및 핫키 조회를 로컬 메모리(L1)에서 즉시 반환합니다.
- 분산 락: 동시성 재고 차감 시 Valkey 기반 분산 락(lock:inventory:item:*)을 획득하여 경합을 방지합니다.
- 이벤트 스트리밍: 데이터 정합성이 필요한 이벤트는 Transactional Outbox 패턴으로 DB에 원자적 커밋 후, NATS JetStream을 통해 비동기 전파합니다.

### Rule 8. 수직 슬라이스 검증 우선 원칙 (Backbone First)
- 수백 개의 ERP 엔터티를 한 번에 구현하려 하지 않습니다.
- 아래의 단 하나의 핵심 E2E 트랜잭션 흐름을 우선 완성하여 전체 스택을 철저히 검증합니다:
  1. POST /api/orders (Traefik -> Hertz)
  2. 상품 정보 조회 (Kitex RPC / shmipc-go)
  3. 재고 선점 (Rueidis -> Valkey 분산 락)
  4. 주문 저장 & Outbox (sqlc -> PostgreSQL / MariaDB)
  5. 비동기 전파 (NATS JetStream -> Inventory 실원장 차감 & Billing 전표 생성)

### Rule 9. 단계별 관측 가능성(Observability) 원칙 (Code Hook First, Infra Later)
- PoC/초기 개발 단계:
  1. 무거운 모니터링 인프라(OTel Collector, Jaeger, Prometheus, Grafana)는 배포하지 않습니다 (YAGNI 원칙 및 리소스 절약).
  2. 코드 레벨의 추적 뼈대는 처음부터 필수 적용합니다:
     - 모든 핸들러, 서비스, Repository 함수는 context.Context를 제1인자로 전달합니다.
     - Hertz Gateway에서 고유한 X-Request-ID(ULID)를 생성하여 Kitex RPC 메타데이터로 전파합니다.
     - 구조화 로거(Zap)는 모든 로그 출력 시 trace_id(request_id)와 service_name을 함께 기록하여 터미널만으로 단일 요청 흐름을 추적할 수 있어야 합니다.
- 프로덕션/MVP 단계:
  - 이미 코드에 주입된 context.Context에 OpenTelemetry SDK Tracer 미들웨어를 플러그인처럼 연결하여 비즈니스 코드 수정 없이 APM 및 메트릭 수집 인프라를 확장합니다.


### Rule 10. 라이브 유지보수 대비 6대 아키텍처 뼈대 (Production Skeletons)
- 상세 규격 레퍼런스: doc/PRODUCTION_SKELETONS.md
- PoC 단계부터 코드 레벨에 반드시 심어두어야 할 6대 규격:
  1. 표준 도메인 에러 규격 (Unified AppError): 모든 서비스가 일관된 에러 코드와 HTTP 상태를 반환하도록 중앙 미들웨어 매핑.
  2. 멱등성(Idempotency) 키 수용: 결제, 주문 등 주요 쓰기 API에 Idempotency-Key 헤더를 수용하고 Valkey 분산 락 검사 뼈대 마련.
  3. 무중단 배포 규격: 모든 프로세스에 SIGTERM 수신 시 최대 10초 대기 후 종료하는 Graceful Shutdown 및 /livez, /readyz 표준화.
  4. 감사 추적(Audit Trail) 필수화: 모든 비즈니스 DDL에 created_at, created_by, updated_at, updated_by 4대 메타데이터 컬럼 강제.
  5. 계층형 타임아웃 격리: Gateway(5s) > RPC(2s) > DB(1.5s) > Cache(0.2s) 타임아웃을 강제하여 연쇄 장애(Cascading Failure) 차단.
  6. 12-Factor 계층형 설정: 환경변수(GROVE_*) > config.yaml > 기본값 우선순위 로더를 구현하여 무수정 프로덕션 배포 보장.

### Rule 11. 프론트엔드 표준 원칙 (Pure HTML & htmx)
- 목적: 무거운 JS 프레임워크(React, Vue 등) 및 복잡한 SPA 빌드 도구 체인의 오버헤드를 원천 배제하고, 서버 주도형(Server-Driven) UI 아키텍처로 단순성과 극한의 생산성을 달성합니다.
- 기술 스택 표준:
  1. **HTML5 / Go Template (`html/template`)**: 기본 UI 및 화면 마크업은 표준 HTML과 Go 템플릿을 사용하여 서버에서 직접 렌더링합니다.
  2. **htmx**: 동적 화면 전환, 부분 DOM 교체, 모달, 비동기 폼 제출 및 실시간 상호작용은 htmx(`hx-get`, `hx-post`, `hx-swap`, `hx-target`)를 표준으로 사용합니다.
  3. **Node.js/NPM 빌드리스(Buildless)**: 별도의 프론트엔드 번들러(Webpack, Vite 등) 없이 CDN 또는 Go 바이너리(`//go:embed`) 내 정적 에셋으로 서빙하여, 단일 Go 바이너리 배포 철학을 온전히 유지합니다.

### Rule 12. 2단계 테스트 피라미드 및 검증 파이프라인 (Hermetic Test ➔ Full Test ➔ Commit)
- 모든 기능 추가, 리팩토링 및 ERP 도메인 로직 변경은 다음 2단계 테스트 피라미드를 거쳐 검증 및 커밋합니다:
  1. **1단계: 개발 루프 초고속 밀폐 E2E 검증 (Hermetic In-Memory Test)**:
     - 실행 명령: `grove test --hermetic` 또는 `make test-hermetic`
     - 무인프라 초고속 검증: Docker, DB, NATS 등 외부 컨테이너 없이 순수 Go 인메모리 환경에서 1ms 미만(~170µs)에 6단계 트랜잭션 수직 슬라이스(카탈로그 ➔ 재고 선점 ➔ 주문/아웃박스 원자적 커밋 ➔ 비동기 스트리밍 ➔ 실원장 차감 및 송장 생성 ➔ 복식부기 대차평형)를 즉각 검증합니다.
     - 도메인 확장 의무: 신규 ERP 도메인 모델, 비즈니스 규칙, 원장 분개가 추가될 때마다 `internal/hermetic/registry.go`와 `internal/hermetic/harness.go`에 해당 시나리오를 즉시 추가하여 회귀 방지 안전망을 유지합니다.
  2. **2단계: 최종 커밋 전 3단계 무결성 검증 파이프라인 (Build ➔ Race Test ➔ Commit)**:
     - 빌드 (Build): `go build -buildvcs=false -o bin/grove ./cmd/grove` (컴파일 및 타입 무결성 검증)
     - 레이스 검증 (Test): `go test -v -race ./...` (전체 패키지 100% PASS 및 데이터 레이스 0건 검증)
     - 커밋 (Commit): Conventional Commits 규격 준수 및 이모지 배제 (순수 문서 수정 외 필수 준수)

### Rule 13. 마이크로서비스 고성능 엔지니어링 7대 원칙 (High-Throughput Engineering)
- 신규 마이크로서비스 개발 및 리팩토링 시 아래의 고성능 엔지니어링 원칙을 필수 준수합니다:
  1. **단일 원자적 트랜잭션 (Single Atomic Transaction)**:
     - 비즈니스 쓰기(주문, 결제, 재고 등)와 Transactional Outbox 이벤트는 별도 커넥션으로 분리하지 않고, 동일 DB 커넥션 내의 단일 `BEGIN ... COMMIT` 트랜잭션(`CreateWithOutbox`)으로 원자적 커밋합니다.
  2. **L1 Client-Side Caching (CSC) 우선 조회 및 능동 무효화**:
     - 상품 카탈로그, 재고, 계정 정보 등 읽기 빈도가 높은 핫스팟 데이터는 Rueidis CSC(0ms RAM 룩업)를 기본 적용하며, 쓰기/선점 발생 시 해당 키를 즉시 무효화(`Invalidate`)하여 데이터 정합성을 유지합니다.
  3. **Bytedance Sonic SIMD JSON 표준화**:
     - REST Gateway 응답 직렬화, NATS JetStream 이벤트 페이로드 인코딩/디코딩은 표준 `encoding/json` 대신 `github.com/bytedance/sonic`을 일원화하여 사용합니다.
  4. **단조 증가 ULID 식별자 표준화 (Monotonic ULID SSOT)**:
     - 무작위 UUID v4로 인한 RDBMS B-Tree 인덱스 파편화를 원천 차단하고 시간순 자동 정렬을 보장하기 위해, 모든 엔터티 ID(주문 `ord_`, 송장 `inv_`, 아웃박스 `evt_`, 전표 `je_`/`jl_`, 요청 `req_`)는 `internal/id` ULID를 표준으로 생성합니다.
  5. **Uber Zap 구조화 로깅 단일화 (Zero-Allocation Structured Logging)**:
     - 표준 `log.Printf` 직접 출력을 금지하고 `internal/logger` (Uber Zap)를 일원화하여 사용하며, `logger.WithContext(ctx)`를 통해 `trace_id`와 `span_id`를 자동으로 로그에 결합합니다.
  6. **폴링/집계 쿼리 슬라이딩 윈도우 캐싱**:
     - htmx 5초 주기 폴링이나 모니터링 집계 요청이 RDBMS의 Full Count/List 쿼리로 직결되지 않도록, 핸들러 계층에 짧은 슬라이딩 윈도우 인메모리 캐시(`sync.RWMutex` + TTL 3s)를 배치합니다.
  7. **DB I/O 및 분산 락 리소스 누수 방지**:
     - Outbox 디스패처 및 배치 작업 시 루프 내 단건 SQL 쿼리를 금지하고, Multi-Row 일괄 쿼리(`UPDATE ... WHERE id = ANY(...)`)를 적용합니다.
     - 분산 락 대기 루프는 `time.Sleep` 대신 Context 취소(`ctx.Done()`)에 즉시 반응하는 Non-blocking 타이머 패턴을 준수합니다.

---

## 3. Directory Structure Convention

```text
grove/
├── cmd/
│   └── grove/        # 단일 통합 CLI 진입점 (main.go: run, deploy, dev, db, idl, new)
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
│   ├── event/        # NATS JetStream 이벤트 발행/소비 및 Outbox 디스패처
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
├── doc/              # 공식 기술 사양서 및 실전 운영 매뉴얼
├── notes/            # 엔지니어링 맥락, 핸드오버 지식 베이스 및 로드맵
├── reference/        # 레거시 소스(MS2) 및 초기 설계 초안 아카이브
├── go.mod            # 루트 단일 Go 모듈
├── GEMINI.md         # 프로젝트 엔지니어링 그라운드 룰
└── Makefile          # 빌드/테스트 자동화
```

---

## 4. CLI Workflow Convention

```bash
# 1. 신규 마이크로서비스 보일러플레이트 생성
grove new service <name>

# 2. Protobuf 코드 일괄 생성 (Kitex RPC + gRPC)
grove idl gen

# 3. goose DB 마이그레이션 실행
grove db migrate --driver=postgres
grove db migrate --driver=mariadb

# 4. 로컬 인프라 구동 및 관리 (Consul, Valkey, PostgreSQL, MariaDB, NATS, Traefik, PocketBase)
grove dev up
grove dev status
grove dev down

# 5. 하이브리드 모드 빌드 및 실행
grove run --mode=monolith                  # 통합 모놀리스 바이너리 실행 (포트 8080)
grove run --mode=microservice --service=gateway   # 분산 게이트웨이 실행
grove run --mode=microservice --service=order     # 분산 주문 RPC 서버 실행
grove run --mode=monolith --enable-tracer         # OpenTelemetry 분산 추적 활성화

# 6. 초고속 밀폐 비즈니스 불변식 E2E 테스트 (외부 Docker 인프라 불필요, ~170µs)
grove test --hermetic                      # CLI 내장 밀폐 테스트 실행
make test-hermetic                         # Makefile 타깃 실행

# 7. Nomad 클러스터 배포
grove deploy --env=prod --mode=monolith --dry-run # 매니페스트 유효성 사전 검증
grove deploy --env=prod --mode=monolith           # Nomad 클러스터 배포 실행
grove deploy --env=prod --mode=microservice       # 분산 마이크로서비스 배포 실행
```
