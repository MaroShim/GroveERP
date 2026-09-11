# MS2 고성능 하이브리드 마이크로서비스 프레임워크 구현 계획

Go Fiber(Prefork, Sonic JSON), Rueidis(CSC L1/L2), PostgreSQL(pgx, sqlc, pgBouncer), Valkey, Redis Streams, Connect-RPC를 기반으로 하는 **하이브리드 모놀리스/마이크로서비스(Hybrid Monolith / MSA)** 아키텍처 구축 계획입니다.

---

## 🏗️ 아키텍처 개요

```mermaid
flowchart TB
    Client([Client / Frontend]) --> Traefik[Traefik Reverse Proxy]
    Traefik --> Gateway[Gateway + Auth Service\nGo Fiber + Sonic JSON + Prefork]

    subgraph "Hybrid Architecture (Bridge Pattern)"
        Gateway -->|In-Process Memory Call or Connect-RPC| Profile[Profile Service]
        Gateway -->|In-Process Memory Call or Connect-RPC| Billing[Billing Service]
    end

    subgraph "Async & Event Bus"
        Billing -->|Publish Event| RedisStream[(Valkey / Redis Streams)]
        RedisStream -->|Subscribe| Worker[Email & Async Worker]
    end

    subgraph "Data & Cache Layer"
        Gateway & Profile & Billing --> Rueidis[Rueidis Client\nCSC L1 Memory + L2 Valkey]
        Gateway & Profile & Billing --> PgBouncer[PgBouncer Connection Pool]
        PgBouncer --> PostgreSQL[(PostgreSQL Database)]
    end
```

---

## 📋 단계별 구현 로드맵 (Phases)

### **[1단계] 프로젝트 기반 구조 & Go 모듈 세팅 (Scaffolding)**
1. `go.mod` 초기화 및 주요 의존성 구성 (Fiber v2, Rueidis, Pgx v5, Connect-RPC, Sonic, Zerolog, Failsafe-go 등)
2. 디렉토리 레이아웃 구성:
   - `cmd/`: 엔트리포인트 (`ms2` 통합 모놀리스, `gateway`, `profile`, `billing`, `worker` 독립 실행 바이너리)
   - `internal/`: 각 서비스 도메인 로직 (`gateway`, `profile`, `billing`, `worker`)
   - `pkg/`: 공통 코어 모듈 (`cache`, `db`, `eventbus`, `resilience`, `logger`, `config`, `bootstrap`)
   - `proto/`: 서비스 인터페이스 정의 (Protobuf / Connect-RPC)
   - `deployments/`: Docker Compose 및 인프라 설정
3. `pkg/logger` (Zerolog 기반 고성능 로깅) 및 `pkg/config` (환경설정 로더) 구현

---

### **[2단계] 인프라 환경 구성 (Docker Compose)**
1. `deployments/docker-compose.yml` 작성:
   - **PostgreSQL 16**: 메인 RDBMS
   - **PgBouncer**: 트랜잭션 모드 커넥션 풀링
   - **Valkey / Redis**: CSC(Client-Side Caching) 및 Streams 지원
   - **Traefik**: 외부 트래픽 게이트웨이 라우팅
   - **Consul**: 서비스 레지스트리 및 디스커버리 (MSA 모드용)
2. DB 초기 스키마 및 마이그레이션 DDL 작성 (`deployments/migrations/`)
3. `sqlc` 설정 및 쿼리 템플릿 구성 (`sqlc.yaml`)

---

### **[3단계] 코어 공통 라이브러리 (Shared Core Libraries)**
1. **`pkg/cache` (Rueidis + CSC)**:
   - L1(로컬 인메모리 캐시) + L2(Valkey/Redis) 클라이언트 셋업
   - 자동 캐시 무효화(Invalidation) 지원
2. **`pkg/db` (PostgreSQL + pgxpool)**:
   - 고성능 커넥션 풀 초기화 및 헬스체크
3. **`pkg/eventbus` (Redis Streams)**:
   - 이벤트 발행(Publisher) 및 컨슈머 그룹(Consumer Group) 기반 구독기(Subscriber)
4. **`pkg/resilience` (Failsafe-go)**:
   - 서킷 브레이커(Circuit Breaker), 지연 재시도(Retry), 타임아웃, 속도 제한(Rate Limiter)
5. **`pkg/bootstrap` (라이프사이클)**:
   - Graceful Shutdown 및 OS 시그널 처리 공통 코드

---

### **[4단계] Proto 정의 & Bridge Pattern (Hybrid Monolith / MSA 전환기)**
1. `proto/` 내 Protobuf 스키마 정의 (`profile.proto`, `billing.proto`, `events.proto`)
2. Connect-RPC 코드 생성 (`buf.gen.yaml` 또는 `protoc`)
3. **Bridge Pattern 구현**:
   - `ProfileBridge`: In-Memory 직접 호출 vs Connect-RPC 네트워크 호출 자동 분기
   - `BillingBridge`: In-Memory 직접 호출 vs Connect-RPC 네트워크 호출 자동 분기
   - 환경변수(`RUN_MODE=monolith` vs `RUN_MODE=microservice`)에 따라 투명하게 연결

---

### **[5단계] Gateway & 비즈니스 마이크로서비스 구현**
1. **Gateway (`internal/gateway`)**:
   - Go Fiber 웹 서버 (Sonic JSON, Prefork 지원, Compress/Limiter 미들웨어)
   - Auth 일체형 구현 (Edge 레벨 L1/L2 캐시 기반 세션/토큰 초고속 검증)
   - 라우팅 및 Bridge를 통한 하위 서비스 호출
2. **Profile Service (`internal/profile`)**:
   - 프로필 CRUD 및 sqlc 기반 DB 접근
3. **Billing Service (`internal/billing`)**:
   - 결제/잔액 처리, 분산락 및 멱등성(중복 결제 방지) 처리
   - 결제 완료 시 EventBus로 이벤트 발행
4. **Worker Service (`internal/worker`)**:
   - Redis Streams 이벤트 구독 및 비동기 작업(이메일 발송 시뮬레이션 등) 처리

---

### **[6단계] 통합 실행 바이너리(`ms2`) 및 검증**
1. `cmd/ms2/main.go` (통합 모놀리스 바이너리)
2. 개별 서비스 바이너리 (`cmd/gateway`, `cmd/profile`, `cmd/billing`, `cmd/worker`)
3. E2E 통합 테스트 및 벤치마크 스크립트 작성
4. 전체 동작 검증

---

## 🔍 Verification Plan

### 자동화 및 단위 테스트
- 각 패키지별 Unit Test (`go test ./...`)
- EventBus 발행/구독 통합 테스트
- Bridge Pattern 모드별 (Monolith vs MSA) 라우팅 테스트

### E2E 검증
- Docker 인프라 기동 후 `ms2` 실행
- Gateway REST API 호출 (회원가입/로그인 -> 프로필 조회 -> 결제 요청 -> 비동기 이벤트 수신)
- CSC L1 캐시 무효화 및 히트율 검증
