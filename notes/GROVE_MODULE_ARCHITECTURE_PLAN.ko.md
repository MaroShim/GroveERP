# Grove Module Architecture: 자급자족 모듈과 무수정 분산 배포 설계안

> **핵심 명제**: "모듈성(Modularity)은 아키텍처의 본질이고, 마이크로서비스(Microservice)는 런타임 배포 옵션일 뿐이다."  
> **프로젝트 모토**: Develop as a Modular Monolith, Deploy as Microservices

---

## 1. 아키텍처 철학: 왜 '모듈 기반의 한 기계 / 다른 기계 전환'인가?

### 1.1 기존 마이크로서비스(MSA)가 실패하거나 고통스러웠던 이유
지난 10년간 업계가 겪은 전형적인 MSA의 함정은 **"논리적 경계(모듈성)"와 "물리적 경계(네트워크·프로세스 분리)"를 같은 것으로 착각**한 데서 비롯되었다.

- **조기 물리 분할의 비용 (Microservice Premium)**: 도메인 경계가 아직 굳어지지 않은 초기 단계부터 저장소(`go.mod`)를 쪼개고, 서비스마다 컨테이너를 띄우며, 모든 호출을 네트워크(gRPC/REST)로 강제한다.
- **부작용**:
  1. **성능 저하**: 인메모리 함수 호출이면 수 나노초(0ms)에 끝날 작업이 직렬화·역직렬화와 네트워크 홉을 거치며 수~수십 밀리초로 느려진다.
  2. **개발 및 검증 루프 붕괴**: 로컬 노트북이나 CI에서 전체 트랜잭션 흐름을 디버깅하거나 E2E 테스트를 수행하기 위해 무거운 인프라(Docker 컨테이너 수십 개)를 띄워야 한다.
  3. **경계 수정 비용 폭증**: 도메인 경계를 잘못 나눴다는 사실을 깨달았을 때는 이미 물리적으로 찢어져 있어, 경계를 재조정하는 비용이 가장 비싸진다.

### 1.2 현대 분산 시스템의 해답: "Logical Monolith, Flexible Runtime"
마틴 파울러(Martin Fowler)의 *MonolithFirst*와 Google의 *Service Weaver*("Write your application as a modular binary, deploy it as microservices")가 제시하는 방향은 명확하다.

> **"코드의 모듈성(설계 시간, Compile-time)과 배포 토폴로지(실행 시간, Runtime)를 완전히 분리하라."**

이 방식이 마이크로서비스가 지향해야 할 궁극적인 형태인 이유는 다음과 같다.

1. **개발·테스트 생산성 극대화 (Hermeticity)**
   - 개발 환경과 CI에서는 외부 인프라 없이 단일 바이너리(인메모리 0ms 호출)로 전체 E2E 비즈니스 시나리오(상품 조회 ➔ 재고 선점 ➔ 주문/아웃박스 커밋 ➔ 이벤트 소비 ➔ 실원장 차감 및 복식부기 분개 ➔ Saga 보상 ➔ DLQ 재처리)를 **1밀리초 미만(~600µs)**에 검증한다 (`grove test --hermetic`).
2. **단계적·선택적 스케일아웃 (Pay-as-you-grow)**
   - 초기 운영이나 중소 규모 고객사에는 **한 기계(모놀리스 1개)**로 배포하여 인프라 비용과 운영 복잡도를 0에 가깝게 유지한다.
   - 특정 도메인(`order`, `inventory`)에만 트래픽이 집중되면, **소스 코드를 단 한 줄도 수정하지 않고 실행 플래그(`--mode=microservice --service=order`)만 변경하여 해당 모듈만 다른 기계로 분리**해 수평 확장한다.
3. **안전하고 저렴한 리팩터링**
   - 단일 `go.mod` 모노레포 안에서 엄격한 인터페이스로만 격리되어 있으므로, 도메인 경계를 합치거나 나누는 작업이 컴파일러의 정적 타입 검사 안에서 안전하게 이루어진다.

---

## 2. Grove에서 '모듈(Module)'의 정확한 정의

기존의 단순 서비스 패키지가 "RPC 서버 로직만 담긴 조각"이었다면, Grove가 정의하는 **모듈(Module)**은 **"비즈니스 도메인 하나가 동작하는 데 필요한 모든 생명주기를 스스로 소유한 자급자족(Self-Contained) 단위"**이다.

$$\text{Module} = \text{도메인 로직} + \text{DB 리포지토리 바인딩} + \text{RPC 서버/클라이언트} + \text{백그라운드 이벤트 워커(Outbox/NATS)} + \text{HTTP/UI 라우트}$$

- **구현 위치**: [`internal/module/module.go`](file:///Users/maro/Projects/Grove/internal/module/module.go)

```go
type Module interface {
    // 모듈 고유 식별자 (예: "product", "inventory", "order", "billing", "customer")
    Name() string
    // 독립 마이크로서비스 구동 시 기본 TCP 포트
    DefaultPort() string
    // 모놀리스(한 기계) 모드: 인메모리 도메인 서비스를 초기화하고 Bridge에 0ms 바인딩
    InitLocal(deps Dependencies, cfg *bridge.Config) error
    // 백그라운드 워커 구동 (예: Order의 Outbox Dispatcher, Billing의 Fulfillment Consumer)
    StartWorkers(ctx context.Context, deps Dependencies) (WorkerStopper, error)
    // 마이크로서비스(다른 기계) 모드: 모듈 전용 워커와 Kitex RPC 서버를 함께 구동
    RunRPCServer(ctx context.Context, deps Dependencies, srvCfg *ipc.ServerTransportResult) error
    // 모듈 전용 REST API 및 웹 UI 라우트 등록
    RegisterRoutes(h *server.Hertz, b bridge.BridgeRegistry)
}
```

### 2.1 실행 모드별 동작 원리 (한 기계 vs 다른 기계)

| 구분 | 한 기계 (Monolith Mode) | 다른 기계 (Microservice Mode) |
|---|---|---|
| **실행 명령** | `grove run --mode=monolith --modules=product,inventory,order,billing` | `grove run --mode=microservice --service=order` |
| **프로세스 구성** | 단일 프로세스 내 선택된 모듈들이 함께 로드됨 | 기계/컨테이너당 지정된 모듈 1개만 로드됨 |
| **모듈 간 통신** | `bridge.BridgeRegistry`를 통한 **0ms 인메모리 함수 호출** | `bridge.BridgeRegistry`를 통한 **Kitex RPC (TCP / UDS / shmipc-go)** |
| **이벤트 워커** | 활성 모듈들의 `StartWorkers()`가 단일 프로세스 내에서 구동 | 각 모듈의 `RunRPCServer()`가 자신의 `StartWorkers()`를 자동 구동 |

---

## 3. 무수정 분리를 보장하는 6대 모듈 경계 규율 (Architectural Discipline)

"한 기계에서 잘 돌던 모듈이 소스 수정 없이 다른 기계에서도 그대로 동작"하려면, 모든 모듈을 **처음부터 '언제든 네트워크 너머로 분리될 수 있는 타인'**으로 대우해야 한다.

1. **호출 경계 규율 (`Bridge` 전용 통신)**
   - 어떤 모듈도 다른 모듈의 내부 패키지(`services/other/...`)를 직접 `import`하지 않는다. 모든 동기 호출은 오직 `bridge.BridgeRegistry` 인터페이스만 경유한다.
2. **데이터베이스 물리 참조 금지 (No Cross-Domain Foreign Keys)**
   - 같은 RDBMS를 공유하더라도 다른 모듈의 테이블에 물리적 외래키(`REFERENCES items(id)`)나 직접 `JOIN`을 걸지 않는다.
   - 타 모듈 엔터티는 논리적 ID(`VARCHAR(64)`)로만 보관하고, 존재 여부와 가격 조회는 Bridge RPC로 검증한다 (`00005_decouple_cross_domain_fks.sql` 적용 완료).
3. **트랜잭션 경계 격리 (Single-Module Atomic + Eventual Consistency)**
   - 단일 `BEGIN ... COMMIT` 트랜잭션은 오직 한 모듈 내부(예: `orders` + `outbox_events`)에서만 수행한다.
   - 모듈을 가로지르는 상태 변경(재고 차감, 청구서 및 분개장 생성, 주문 취소 보상)은 Transactional Outbox와 NATS JetStream, 그리고 Saga 보상 트랜잭션으로 처리한다.
4. **직렬화 가능한 계약 (Protobuf SSOT)**
   - 모듈 간에 주고받는 모든 요청·응답은 `idl/proto/*.proto`에 정의된 Protobuf 메시지만 사용한다. 프로세스 로컬 메모리 포인터나 클로저를 전달하지 않는다.
5. **워커 자급자족 (Self-Contained Background Workers)**
   - 아웃박스 디스패처나 이벤트 컨슈머는 특정 실행 모드(`runMonolith`)에 종속되지 않고 해당 도메인 모듈(`orderModule`, `billingModule`)이 직접 소유하여, 독립 서비스로 분리될 때도 누락 없이 함께 기동된다.
6. **상태 공유의 외부화 (Valkey L2 + Rueidis CSC L1)**
   - 동시성 재고 락(`lock:inventory:item:*`)과 캐시 무효화는 프로세스 로컬 변수에 의존하지 않고 Valkey 및 Rueidis Client-Side Caching을 통해 클러스터 전역에서 일관성을 유지한다.

---

## 4. 코드베이스 점검 결과 및 반영 현황

| 점검 항목 | 기존 상태 | 조치 결과 |
|---|---|---|
| 도메인 서비스 간 패키지 결합 | `services/*` 상호 import 0건 | **유지** (완벽 격리) |
| 마이크로서비스 모드 워커 누락 | `runMicroservice()`에 Outbox/NATS 워커 구동이 빠져 분산 배포 시 이벤트 단절 | **해결 완료**: [`internal/module/module.go`](file:///Users/maro/Projects/Grove/internal/module/module.go)의 `StartWorkers` 및 `RunRPCServer`에 통합 |
| 교차 도메인 외래키 (Cross-Domain FK) | `inventories`, `order_items`, `inventory_transactions`가 `items(id)`를 물리적 FK로 참조 | **해결 완료**: [`00005_decouple_cross_domain_fks.sql`](file:///Users/maro/Projects/Grove/internal/db/migrations/postgres/00005_decouple_cross_domain_fks.sql) (Postgres & MariaDB)로 물리적 FK 제거 |
| 정적 하드코딩된 실행기 | [`cmd/grove/main.go`](file:///Users/maro/Projects/Grove/cmd/grove/main.go)에 서비스별 `switch-case` 중복 | **해결 완료**: `module.DefaultRegistry()` 및 `--modules` 선택 플래그 기반으로 일원화 |

---

## 5. 도메인 모듈 단계적 포팅 및 라이선스 원칙

1. **90% Clean-Room 재구현 (`Protobuf + Kitex + sqlc + htmx`)**:
   - 외부 레퍼런스(`iota-sdk` 등)에서 도메인 모델과 비즈니스 규칙을 가져올 때는 ORM·프레임워크 코드를 그대로 복사하지 않고, Grove의 고성능 표준 파이프라인(`idl/proto` ➔ `internal/hermetic` 0.5ms 검증 ➔ `sqlc` 듀얼 DB ➔ `module.Module` 등록)에 맞춰 새로 작성한다.
2. **선제적 라이선스 고지 (`THIRD_PARTY_NOTICES.md`)**:
   - 다국어 번역 사전(`locales/*.json`)이나 일부 유틸리티/계산 로직을 직접 차용·수정하는 경우에도 라이선스(Apache-2.0 ➔ GPL-3.0 단방향 호환) 이슈가 전혀 발생하지 않도록 프로젝트 루트 [`THIRD_PARTY_NOTICES.md`](file:///Users/maro/Projects/Grove/THIRD_PARTY_NOTICES.md)에 출처와 라이선스 고지를 상시 유지한다.

---

## 6. 향후 점진적 확장 과제 (Backlog)

지금 당장 서두르지 않고 도메인이 확장됨에 따라 천천히 진행할 다음 단계들이다.

1. **게이트웨이 라우트 위임 확대**: 현재 `gateway/router`에 모여 있는 도메인별 REST/UI 라우트를 각 모듈의 `Module.RegisterRoutes()`로 점진 이관.
2. **모듈별 다국어(`locales`) 및 선언형 RBAC**: 각 모듈이 자신의 권한 키와 다국어 리소스를 선언하도록 확장.
3. **아키텍처 경계 자동 테스트**: `services/*` 패키지들이 서로를 직접 `import`하지 않는지 검증하는 정적 분석 테스트 추가.
