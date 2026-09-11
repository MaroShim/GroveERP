# MS2 하이브리드 마이크로서비스 프레임워크 구현 완료

[README.txt](file:///Users/maro/Projects/MS2-mac/README.txt)에 명시된 아키텍처 요구사항을 완벽하게 반영하여, **단일 바이너리(Hybrid Monolith) 및 독립 마이크로서비스(MSA) 모드를 유연하게 지원하는 고성능 마이크로서비스 프레임워크** 구축을 완료했습니다.

---

## 🚀 구축된 아키텍처 & 핵심 특징

### 1. Hybrid Monolith & Bridge Pattern
- **모놀리스 모드 (`ms2`)**: Gateway 내부에서 Profile, Billing 서비스를 직접 라이브러리 형태로 인메모리 메모리 호출 (In-Process Call, 레이턴시 0ms).
- **마이크로서비스 모드 (`gateway`, `profile`, `billing`, `worker`)**: Connect-RPC (HTTP/2 gRPC)를 통해 독립 컨테이너/프로세스 간 네트워크 통신.
- `pkg/bridge`: 환경설정(`APP_MODE=monolith` 또는 `microservice`)에 따라 투명하게 전환.

### 2. 고성능 Web & Edge Caching
- **Go Fiber + Sonic JSON**: 초고속 JSON 직렬화/역직렬화 및 Prefork 지원.
- **Rueidis Client-Side Caching (CSC L1/L2)**: 최전선 Gateway의 `AuthMiddleware`에서 세션/토큰을 L1 메모리 캐시에서 직접 조회하여 DB 부하 0화.
- **Gzip/Brotli 압축 & Rate Limiting 미들웨어** 기본 탑재.

### 3. 데이터베이스 & 비동기 이벤트 버스
- **PostgreSQL 16 + pgxpool + sqlc**: 타입 세이프한 쿼리 생성 및 고성능 커넥션 풀링.
- **PgBouncer**: 트랜잭션 풀링 모드로 수천 개의 클라이언트 커넥션 지원.
- **Redis Streams (Valkey)**: `billing.deposit`, `billing.payment`, `user.registered` 등 분산 비동기 이벤트 스트리밍 및 Worker 컨슈머 그룹 처리.

### 4. 고가용성 & 안정성
- **Failsafe-go**: Circuit Breaker 및 지수 백오프 Retry Policy.
- **Graceful Shutdown**: OS 시그널 수신 시 안전한 커넥션 종료 및 리소스 정리.

---

## 📁 프로젝트 구조 요약

```
MS2-mac/
├── cmd/
│   ├── ms2/        # 통합 Hybrid Monolith 바이너리
│   ├── gateway/    # 독립 MSA Gateway
│   ├── profile/    # 독립 Profile Connect-RPC 서비스
│   ├── billing/    # 독립 Billing Connect-RPC 서비스
│   └── worker/     # 독립 Async Worker (이메일/알림 등)
├── internal/
│   ├── gateway/    # Gateway 웹서버 & Auth 일체형 로직
│   ├── profile/    # Profile 비즈니스 로직 & sqlc DB
│   ├── billing/    # Billing 비즈니스 로직 (멱등성/트랜잭션) & sqlc DB
│   └── worker/     # 비동기 이벤트 핸들러
├── pkg/
│   ├── bootstrap/  # Graceful Shutdown
│   ├── bridge/     # Bridge Pattern (In-Process vs Connect-RPC)
│   ├── cache/      # Rueidis CSC L1/L2 캐시
│   ├── config/     # 환경설정 로더
│   ├── db/         # pgxpool PostgreSQL
│   ├── eventbus/   # Redis Streams EventBus
│   ├── logger/     # Zerolog 고성능 로깅
│   └── resilience/ # Failsafe-go Circuit Breaker & Retry
├── proto/          # Protobuf / Connect-RPC 정의
├── deployments/
│   ├── docker/     # docker-compose.yml (Postgres, PgBouncer, Valkey, Consul, Traefik)
│   └── migrations/ # 000001_init_schema.sql
├── Makefile        # 빌드 / 테스트 / 인프라 구동 자동화
└── sqlc.yaml       # sqlc 설정
```

---

## 🛠️ 실행 및 테스트 방법

### 1. 인프라 실행 (Docker Compose)
```bash
make run-infra
# PostgreSQL (5432), PgBouncer (6432), Valkey (6379), Consul (8500), Traefik (80)
```

### 2. 전체 테스트 실행
```bash
make test
```

### 3. 통합 바이너리 빌드 및 실행 (Monolith)
```bash
make build
./bin/ms2
```

### 4. 개별 마이크로서비스 빌드 (Microservices)
```bash
make build-all
# 생성: bin/ms2, bin/gateway, bin/profile, bin/billing, bin/worker
```
