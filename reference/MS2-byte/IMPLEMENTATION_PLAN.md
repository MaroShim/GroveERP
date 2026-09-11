# MS2-byte: Bytedance CloudWeGo (Hertz & Kitex) 도입 계획

`MS2-byte` 프로젝트의 HTTP 게이트웨이를 **Hertz**로, 내부 마이크로서비스 RPC 통신 계층을 **Kitex**로 전환하여 Bytedance의 Netpoll 기반 Zero-Copy 초고성능 아키텍처를 구축합니다.

---

## 🏗️ 아키텍처 변동 사항

```mermaid
flowchart TB
    Client([Client / Frontend]) --> Traefik[Traefik Reverse Proxy]
    Traefik --> Gateway[Gateway + Auth Service\nCloudWeGo Hertz + Sonic JSON + Netpoll]

    subgraph "Hybrid Architecture (Bridge Pattern)"
        Gateway -->|In-Process Memory Call or Kitex Netpoll RPC| Profile[Profile Service\nKitex RPC Server]
        Gateway -->|In-Process Memory Call or Kitex Netpoll RPC| Billing[Billing Service\nKitex RPC Server]
    end

    subgraph "Data & Cache Layer"
        Gateway & Profile & Billing --> Rueidis[Rueidis Client\nCSC L1 Memory + L2 Valkey]
        Gateway & Profile & Billing --> PgBouncer[PgBouncer Connection Pool]
        PgBouncer --> PostgreSQL[(PostgreSQL Database)]
    end
```

---

## 📋 단계별 전환 로드맵

### 1단계: CloudWeGo 의존성 및 코드 생성 도구 세팅
- `MS2-byte`의 `go.mod`에 Hertz (`github.com/cloudwego/hertz`) 및 Kitex (`github.com/cloudwego/kitex`) 의존성 추가
- Kitex 및 Hertz 코드 생성 플러그인 확인/구성

### 2단계: Kitex Protobuf/Thrift RPC 정의 및 인터페이스 생성
- `proto/profile/v1/profile.proto` 및 `proto/billing/v1/billing.proto`를 Kitex Protobuf 형식에 맞게 생성
- `gen/` 패키지에 Kitex Server / Client 스텁 코드 생성

### 3단계: Bridge Pattern Kitex 연동 (`pkg/bridge`)
- `ProfileBridge`:
  - Monolith: 인메모리 직접 호출
  - Microservice: **Kitex Profile Client**를 통한 초고속 Netpoll RPC 호출
- `BillingBridge`:
  - Monolith: 인메모리 직접 호출
  - Microservice: **Kitex Billing Client**를 통한 초고속 Netpoll RPC 호출

### 4단계: Gateway를 Hertz로 재구현 (`internal/gateway`)
- Fiber 대신 **Hertz Server (`github.com/cloudwego/hertz/pkg/app/server`)** 사용
- Hertz 기반 미들웨어 (Recovery, CORS, Limiter, Logger)
- Hertz 기반 `AuthHandler` & `AuthMiddleware` (Rueidis CSC L1/L2 연동)
- REST 엔드포인트를 Hertz 핸들러로 전환

### 5단계: 마이크로서비스를 Kitex Server로 재구현
- `cmd/profile/main.go`: Kitex Profile RPC Server 구동
- `cmd/billing/main.go`: Kitex Billing RPC Server 구동
- `cmd/ms2/main.go`: Hertz Gateway + 인메모리 로컬 브릿지 기반 통합 모놀리스 구동

### 6단계: 빌드 및 E2E 통합 검증
- `make build-all` (Hertz & Kitex 바이너리 빌드)
- 단위 및 통합 테스트 실행 (`go test ./...`)
