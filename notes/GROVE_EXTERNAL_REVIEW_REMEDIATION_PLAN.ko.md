# GroveERP 외부 리뷰 기반 무결성·동등성·운영 신뢰성 보강 계획 (`GROVE_EXTERNAL_REVIEW_REMEDIATION_PLAN.ko.md`)

> - **최초 작성일**: 2026-12-24
> - **문서 유형**: 외부 아키텍처·코드 리뷰 조치 계획 (Remediation & Hardening Plan)
> - **리뷰 기준**: 2026-12-24 `main` 브랜치 리뷰 지적사항 및 후속 조치 반영 상태
> - **관련 문서**: [`TODO.md`](../TODO.md), [`notes/GROVE_STRATEGIC_IMPROVEMENT_PLAN.ko.md`](GROVE_STRATEGIC_IMPROVEMENT_PLAN.ko.md)

---

## 1. 리뷰 지적사항 대비 현재 반영 현황 (Baseline Triage)

| 리뷰 지적 항목 | 대상 위치 | 현재 상태 | 비고 |
| :--- | :--- | :---: | :--- |
| **4-① `Orchestrator` 오류 무시 및 롤백 누락** | `internal/bridge/orchestrator.go` | **해결 완료 (`3cce4bd`)** | 수불 이력, 송장/분개 조회, 역분개/매입/급여 분개 검증·기표, 고객 잔액 조정 실패 시 전체 UOW 롤백 적용 |
| **4-② 주문 취소 시 송장 100건 제한 조회** | `internal/db/`, `orchestrator.go` | **해결 완료 (`3cce4bd`)** | `BillingRepository.GetInvoiceByOrderID` 직접 조회 도입 (PG/MariaDB/LionSQL/Shadow/Hermetic) 및 120건 회귀 테스트 추가 |
| **4-③ `Inventory.ListInventory` 에러 은닉 + 전수 차단** | `services/inventory/service.go`, `.golangci.yml` | **해결 완료 (`05d41ed`, `5dafb39`)** | `ListInventory`/`ReleaseStock` `nilerr` 제거, `.golangci.yml` + CI `nilerr,errcheck` + AST 가드(`test/arch_static_test.go`) 적용 |
| **4-④ Read Replica 런타임 장애 대응 부재** | `internal/db/replica_health.go`, `repo_mariadb.go`, `repo_postgres.go` | **해결 완료** | `replicaHealthRing` 서킷 브레이커, `ExecWithMasterFallback`, `WithReadFromMaster` 및 단위 테스트 추가 |
| **4-⑤ Monolith vs Microservice 트랜잭션 의미 차이** | `internal/bridge/mode_parity_test.go`, `services/billing/service.go` | **해결 완료** | `TestModeParity_MonolithVsMicroserviceSaga` 추가 및 `CreateReversal`의 `GetInvoiceByOrderID` 폴백 수정 |
| **5 문서-구현 정합성 (`go.mod` 버전 등)** | `README.md`, `README.ko.md`, `doc/BENCHMARK.md` | **해결 완료** | `go 1.26.6` 표기 일치, 과장 표현 정밀화, 벤치마크 재현 조건 명시 |
| **6 장애 주입(Fault Injection) 및 3-DB 불변식 검증** | `internal/bridge/`, `internal/db/`, `internal/hermetic/` | **해결 완료** | 부분 실패 보상, Replica 장애 폴백, PG/MariaDB/LionSQL 라이브 검증 통합 |

---

## 2. 단계별 실행 계획 (Action Plan)

### Phase 1. Read Replica 런타임 장애 대응 및 읽기 일관성 보강 (최우선)
> 대상: `internal/db/repo_postgres.go`, `internal/db/repo_mariadb.go`, `internal/db/repository_test.go`

1. **Replica 헬스 상태 관리 및 서킷 브레이커**
   - `pgRouter` / `mariadbRouter`에 Replica별 `unhealthyUntil` 타임스탬프(원자적 `atomic.Int64` 또는 경량 상태 슬롯) 추가.
   - 런타임 읽기 쿼리 실패 시 해당 Replica를 일정 시간(예: 10초) 로테이션에서 일시 제외하고 즉시 Master로 폴백(`retryReadWithMasterFallback`).
   - 유예 시간 경과 후 헬스 체크 또는 점진적 재편입 허용.
2. **Read-Your-Own-Writes (쓰기 직후 읽기 일관성) 옵션**
   - 회계 원장(`Billing`) 및 재고 예약(`Inventory`)처럼 쓰기 직후 최신 상태가 필수인 경로는 컨텍스트 플래그 또는 Master 직접 조회(`masterPool` / `masterDB`)를 명시적으로 사용하도록 구분.
3. **단위·장애 주입 테스트**
   - 모의 실패 Replica 주입 시 1차 실패 후 Master로 자동 폴백해 정상 응답하고, 복구 후 다시 Replica를 사용하는 결정적 테스트 추가.

---

### Phase 2. Monolith vs Microservice 실행 모드 동등성 & Saga 검증
> 대상: `internal/bridge/`, `services/order/`, `services/inventory/`, `services/billing/`

1. **실행 모드 간 최종 업무 불변식(Invariants) 계약 정리**
   - **Monolith 모드**: 단일 RDBMS ACID `UnitOfWork` 트랜잭션.
   - **Microservice 모드 (`uow == nil`)**: 명시적 Saga 상태 전이(`PENDING` -> `CONFIRMED` / `COMPENSATING` -> `CANCELLED`) 및 멱등 보상 호출.
   - 어느 모드에서 실행하든 **주문 취소 후 가용 재고·고객 여신·원장 대차평형(차변==대변)** 최종 결과가 100% 동일함을 계약으로 정의.
2. **부분 실패(Fault Injection) 보상 테스트**
   - Microservice(또는 Bridge 경유) 주문 생성 중 1) 재고 예약 성공 후 주문 저장 실패 -> `ReleaseStock` 보상 검증, 2) 주문 취소 시 재고 복구 성공 후 역분개 일시 실패 -> DLQ 격리 및 AutoReplayer 재실행 후 최종 원장 균형 복구 검증.
3. **동등성 비교 테스트 스위트 (`TestModeParity_MonolithVsMicroservice`)**
   - 동일한 주문 생성/취소/재고 부족/여신 초과 시나리오를 Monolith(UOW)와 Microservice(Bridge RPC/로컬 브릿지) 양쪽으로 실행해 최종 상태(주문 상태, 재고 수량, 미수금 잔액, 분개 합계)가 완전히 일치하는지 자동 비교.

---

### Phase 3. DB 교차 검증, 문서-구현 정합성 및 벤치마크 재현성 확보
> 대상: `README.md`, `README.ko.md`, `doc/BENCHMARK.md`, `internal/db/`

1. **문서-구현 표현 정합성 정리**
   - `go.mod`의 실제 선언(`go 1.26.6`)에 맞춰 `README.md`, `README.ko.md` 및 상단 배지의 Go 최소/권장 버전 표기를 일치시킴.
   - 아키텍처 문서(`README*`, `doc/*`)의 과장 가능한 표현(`0ms`, `Zero-Hop`, `Automatic Master Failover`, `100% DB parity`, `Zero Code Change`)을 실제 구현 범위(로컬 인메모리 디스패치, Gateway 로컬 서명 검증, Phase 1~8 지원 범위, 트랜잭션 모델 차이)에 맞게 정밀하게 다듬음.
2. **벤치마크 재현성 패키지 (`doc/BENCHMARK.md`)**
   - 동일 하드웨어, 데이터 규모, 트랜잭션 격리 수준, Go 툴체인 버전(`go version`) 및 실행 커맨드를 결과 테이블과 함께 고정 기록하고 재실행 가능하도록 정리.
3. **3-DB(PostgreSQL / MariaDB / LionSQL) 핵심 업무 불변식 검증**
   - 주문 생성 -> 재고 차감 -> 복식부기 기표 -> 주문 취소 역분개 시나리오에서 3개 엔진 모두 동일한 최종 잔액/재고/대차평형을 만족하는지 회귀 테스트로 고정.

---

## 3. 완료 기준 (Exit Criteria)
- **Phase 1 완료 기준**: Replica 장애 주입 테스트에서 읽기 오류 0건(Master 자동 폴백) 및 `-race` 100% PASS.
- **Phase 2 완료 기준**: `TestModeParity_MonolithVsMicroservice` 및 부분 장애 보상 테스트 100% PASS.
- **Phase 3 완료 기준**: `README.md`/`README.ko.md` Go 버전·아키텍처 표현과 실제 구현 100% 일치, `go test -race ./...` 및 `./test/...` 100% PASS.
