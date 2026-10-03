# Grove Engineering Context & Architectural Invariants (`notes/ENGINEERING_CONTEXT.md`)

이 문서는 Grove 플랫폼의 설계 원칙, 확립된 핵심 불변식(Invariants), 수많은 시행착오를 거쳐 기각(Spec-Out)된 대안들의 맥락, 그리고 사용자가 요구하는 엄격한 엔지니어링 협업 규약을 설명합니다.

---

## 1. 핵심 아키텍처 불변식 (Core Architectural Invariants)

새로운 환경의 AI나 개발자가 **가장 자주 범하는 실수는 다른 대형 마이크로서비스 관행(바이너리 쪼개기, 다중 go.mod, 무거운 SPA 프론트엔드 등)을 섣불리 Grove에 도입하려 하는 것**입니다. 아래 6가지 불변식은 심도 깊은 검토와 실전 실패 끝에 확립된 핵심 기둥입니다.

### ① 멀티콜 단일 바이너리 불변식 (Single Multi-call Binary Primacy)
* **결정 사항**: 서비스 이름이나 실행 모드와 상관없이 최종 컴파일 산출물은 단 하나의 바이너리(`bin/grove`)만 생성.
  - 실행 인자(`args`)에 따라 통합 모놀리스, 개별 Kitex RPC 데몬, DB 마이그레이터, 데모 시더, 닥터로 즉시 분기.
* **배제(Spec-Out)된 것**: `cmd/order/main.go`, `cmd/inventory/main.go` 등 서비스별 개별 바이너리 분리 빌드.
* **이유 & 맥락**:
  - 과거 `MS2` 프로젝트에서 서비스마다 바이너리를 분리했다가 CI/CD 빌드 파이프라인 N배 폭증, 도커 이미지 파편화, 서비스 간 프로토콜 버전 불일치(Version Drift), 로컬 디버깅 피로감으로 심각한 고통을 겪었습니다.
  - Linux BusyBox, HashiCorp(Vault/Consul), Kubernetes Hyperkube처럼 단일 바이너리로 패키징하면 단 1회의 빌드로 모든 컴포넌트가 완성되며 단일 Alpine 도커 이미지 하나로 프로덕션 전체를 배포할 수 있습니다.

### ② 하이브리드 브릿지 패턴 (Develop as a Monolith, Deploy as Microservices)
* **결정 사항**: `internal/bridge`를 통해 비즈니스 로직 수정 없이 설정 플래그 하나(`APP_MODE=monolith` vs `microservice`)로 인메모리 함수 호출(0ms)과 분산 Kitex Netpoll RPC를 투명하게 전환.
* **배제(Spec-Out)된 것**: 모놀리스 전용 코드와 마이크로서비스 전용 코드의 이원화 관리.
* **이유 & 맥락**: 로컬 개발 시에는 네트워크 오버헤드와 직렬화 없이 0ms로 쾌적하게 개발·디버깅하고, 트래픽 폭증 시 인프라 설정만으로 마이크로서비스 클러스터로 확장하기 위함입니다.

### ③ 단일 `go.mod` 모노레포 불변식
* **결정 사항**: 루트에 단 하나의 `go.mod`를 유지.
* **배제(Spec-Out)된 것**: `services/order/go.mod`, `services/inventory/go.mod` 등 서브 모듈 분리.
* **이유 & 맥락**: 다중 모듈 분리는 Go 언어에서 상대 경로 `replace` 지옥과 의존성 버전 충돌을 야기합니다. 단일 모듈 모노레포는 컴파일 속도를 극대화하고 인터페이스 기반 의존성 역전(DIP)을 가장 단순하게 유지합니다.

### ④ Bytedance CloudWeGo 스택 일원화
* **결정 사항**:
  - API Gateway: **Hertz** (멀티코어 Netpoll I/O 멀티플렉싱 + Sonic SIMD JSON)
  - 내부 RPC: **Kitex** (Protobuf Netpoll RPC, Linux shmipc-go 무복사 공유 메모리 / Darwin UDS)
* **배제(Spec-Out)된 것**: Go Fiber prefork, gRPC-Go Connect, 표준 `net/http`, 표준 `encoding/json`.
* **이유 & 맥락**: Go 런타임의 기본 고루틴당 1스레드 I/O 모델 대비, CloudWeGo의 Netpoll 논블로킹 epoll/kqueue 이벤트 루프가 극단적인 고동시성에서 압도적인 p99 지연시간 단축과 메모리 절약을 제공합니다.

### ⑤ RDBMS Dual SSOT (sqlc + goose `//go:embed`)
* **결정 사항**:
  - 모든 비즈니스 데이터와 원장(Ledger)은 PostgreSQL 또는 MariaDB에만 영속화.
  - ORM(GORM 등)을 일체 배제하고 `sqlc` 멀티 엔진 코드 생성 적용 (`pgx/v5` 및 `mysql`).
  - DDL 마이그레이션 파일은 goose와 `//go:embed`를 통해 단일 바이너리에 내장하여 외부 마이그레이션 도구 의존성 제거.
  - **PocketBase 격리 원칙**: PocketBase의 SQLite에는 오직 계정/인증 메타데이터만 격리 저장하며, 비즈니스 데이터(주문, 재고, 원장)는 절대 저장하지 않음.

### ⑥ 단조 증가 ULID 식별자 표준화 (Monotonic ULID SSOT)
* **결정 사항**: 모든 도메인 식별자(`ord_`, `inv_`, `evt_`, `je_`, `jl_`, `req_`)는 `internal/id` ULID를 표준으로 생성.
* **배제(Spec-Out)된 것**: 무작위 UUID v4 및 DB 자동증가(Auto-Increment) 정수 ID.
* **이유 & 맥락**: UUID v4는 무작위성으로 인해 RDBMS B-Tree 인덱스 페이지 분할(Page Split)과 디스크 파편화를 유발합니다. ULID는 128비트 바이너리 정렬성과 시간순 단조 증가를 보장하여 인덱스 쓰기 성능을 극대화합니다.

---

## 2. 기각된 대안들의 뼈아픈 교훈 (Negative Knowledge)

과거 `MS2` 프로젝트 및 최근 작업에서 검토 후 명시적으로 기각된 대안들입니다. **새로운 AI 에이전트는 아래 항목을 재제안하지 마십시오.**


1. **MsgPack 캐시 직렬화 엔진 교체 시도 ➔ 기각 (Sonic JSON 유지)**:
   - 과거 `README.txt` (2026.01.19): *"에효 msgpack은 제외하자. sonic을 믿고."*
   - 최근에도 캐시 레이어를 msgpack/v5로 전환 검토했으나, Bytedance Sonic SIMD JSON이 JIT 및 AVX-512/NEON 가속을 통해 JSON임에도 극단적인 속도를 내며, 사람이 읽을 수 있는 디버깅 편의성까지 제공하므로 Sonic JSON을 확고하게 유지하기로 최종 결정했습니다.
2. **Go Fiber + prefork ➔ 기각 (Hertz Netpoll로 교체)**:
   - prefork는 프로세스를 강제 포크하므로 L1 메모리 캐시 공유가 불가능하고 커넥션 풀 관리가 난해해져 CloudWeGo Hertz로 완전히 교체되었습니다.
3. **gRPC Connect ➔ 기각 (Kitex Netpoll RPC로 교체)**:
   - 일반 HTTP/2 기반 Connect보다 Kitex의 순수 바이너리 Netpoll 전송 계층이 마이크로서비스 내부 통신에서 훨씬 높은 처리량을 보였습니다.
4. **무거운 프론트엔드 SPA (React, Vue, Vite, Node.js) ➔ 기각 (Rule 11: Pure HTML + htmx)**:
   - Node.js 번들러 오버헤드와 복잡한 상태 관리 라이브러리를 배제하고, Go 표준 `html/template` + `htmx` 5초 라이브 폴링 기반의 Server-Driven UI로 단순성과 단일 Go 바이너리 배포 철학을 완성했습니다.

---

## 3. 사용자의 엔지니어링 철학 및 협업 규약

Grove 개발 시 아래의 원칙은 **절대적인 우선순위**를 가집니다:

1. **검증 및 커밋 3단계 파이프라인 (Rule 12: Build ➔ Test `-race` ➔ Commit)**:
   - 모든 Go 소스코드(`*.go`) 및 IDL(`*.proto`) 수정 시에는 반드시 아래의 3단계를 순서대로 통과한 후 커밋합니다:
     ```bash
     # 1단계: 빌드 (컴파일 및 타입 무결성 검증)
     go build -buildvcs=false -o bin/grove ./cmd/grove

     # 2단계: 테스트 (전체 패키지 100% PASS 및 데이터 레이스 0건 검증)
     go test -race ./...

     # 3단계: 커밋 (Conventional Commits 준수, BypassSandbox: true)
     git commit -m "feat(...): ..."
     ```
   - **예외 규정 (순수 문서 수정)**: 설정이나 런타임에 영향을 주지 않는 순수 마크다운(`.md`) 및 텍스트 문서 수정 시에는 불필요한 빌드/테스트를 생략하고 바로 커밋합니다.

2. **문서 및 코드 스타일 무결성 (Rule 19: 장식용 이모지 절대 금지)**:
   - 커밋 메시지, 코드 주석, 터미널 로그, 문서 어디에도 decorative emoji(🚀, 📦, 💡 등)를 사용하지 않습니다. 철저한 엔지니어링 톤을 유지합니다.
3. **Radical KISS & YAGNI, Deletion-First (Rule 15, 21)**:
   - 불필요한 계층, 애드혹 플래그, 복잡한 추상화를 지양하고 단순함을 최우선으로 합니다.
   - 새 코드를 작성하기 전에 불필요한 코드를 삭제(Deletion-first)하는 것을 선호합니다.
4. **Cumulative Changelog Discipline (Rule 95)**:
   - 변경 사항은 반드시 프로젝트 루트의 `CHANGELOG.md`의 `[Unreleased]` 섹션에 누적 기록합니다.
