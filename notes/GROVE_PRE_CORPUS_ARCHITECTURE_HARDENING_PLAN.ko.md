# GroveERP 20단계 코퍼스 확충 전 아키텍처 바닥 정비 계획 (`GROVE_PRE_CORPUS_ARCHITECTURE_HARDENING_PLAN.ko.md`)

> - **최초 작성일**: 2026-12-04
> - **선행 관계**: [`GROVE_ERP_CORPUS_TEST_EXPANSION_PLAN.ko.md`](GROVE_ERP_CORPUS_TEST_EXPANSION_PLAN.ko.md) (20단계 구현 전 필수 바닥 정비)
> - **대상 패키지**: [`internal/db/`](../internal/db), [`internal/hermetic/`](../internal/hermetic)

---

## 1. 목적

20단계 엔터프라이즈 코퍼스(O2C·P2P 예외, COGS 원가, 월마감, 제조 BOM/MRP, 고정자산, 다법인/다중통화, 전자결재/SoD)를 구현하기 전에, 현재 단일 파일/단일 인터페이스 집중과 횡단 관심사 부재로 인한 기술 부채를 사전에 제거합니다.

---

## 2. 5대 정비 항목 및 구현 범위

### 항목 1: `repo_postgres.go` 도메인별 파일 분리 및 `Tx` 확장 경계
- **현황**: [`internal/db/repo_postgres.go`](../internal/db/repo_postgres.go)가 2,600줄 이상으로 비대해져 탐색·리뷰·병렬 수정 효율이 저하됨.
- **조치**:
  - `repo_postgres.go`: `pgRouter`, `postgresRegistry`, `pgTx`, `pgUOW`, 공통 에러/재시도 헬퍼 유지
  - `repo_pg_catalog.go`: `pgItemRepo`, `pgInventoryRepo`, `pgInventoryTxRepo`, `pgWarehouseRepo`
  - `repo_pg_commerce.go`: `pgOrderRepo`, `pgOutboxRepo`, `pgBillingRepo`, `pgCustomerRepo`
  - `repo_pg_enterprise.go`: `pgFinanceRepo`, `pgHRMRepo`, `pgProcurementRepo`, `pgPayrollRepo`
  - 동작 변경 0건 (순수 구조 분리) 후 `go test -race ./...` 통과 검증.

### 항목 2: `Company / Period / Currency` 횡단 스코프 컨텍스트 (`scope.go`)
- **조치**:
  - `internal/db/scope.go` 신설: `ExecutionScope` (`CompanyID`, `Currency`, `FiscalPeriod`, `ActorID`)
  - 기본값(`comp_default`, `KRW`, 현재 `YYYY-MM`, `system`) 보장 `ScopeFromContext(ctx)` 및 `WithScope(ctx, scope)` 제공
  - 기존 API 하위 호환 100% 유지하면서 향후 다법인(15)·다중통화(14)·월마감(08) 훅이 컨텍스트만으로 전파되도록 기반 마련.

### 항목 3: 중앙 회계 기표 엔진 (`PostingEngine`) 단일화 (`posting_engine.go`)
- **조치**:
  - `internal/db/posting_engine.go` 신설:
    - `PeriodLockChecker` 인터페이스 (`IsPeriodClosed(ctx, companyID, fiscalPeriod)`)
    - `PostingEngine`: 기간 마감 잠금 검증(`ErrPeriodClosed`) -> `ValidateJournalEntry`(WORM 대차평형) -> 직무분리(SoD) 선택 검증 -> `AuditSink` 기록 -> `BillingRepository.CreateJournal` 위임
  - 단위 테스트로 마감 기간 차단, 대차 불균형 차단, 정상 기표 + 감사 기록 검증.

### 항목 4: 공통 승인 상태 머신 및 불변 감사 로그 계약 (`governance.go`)
- **조치**:
  - `internal/db/governance.go` 신설:
    - 공통 문서 상태(`DocDraft`, `DocPendingApproval`, `DocApproved`, `DocRejected`, `DocPosted`, `DocReversed`) 및 허용 전이 규칙(`TransitionDocumentStatus`)
    - 직무분리 검증(`ValidateSegregationOfDuties(initiator, approver)` -> `ErrSoDViolation`)
    - 불변 감사 레코드(`AuditRecord`: `CompanyID`, `ActorID`, `EntityType`, `EntityID`, `Action`, `BeforeJSON`, `AfterJSON`, `OccurredAt`) 및 `AuditSink` 인터페이스 정의.

### 항목 5: `Hermetic` vs `PostgreSQL (goose + sqlc)` 패리티 규율
- **조치**:
  - 20단계 각 Phase 구현 시 `goose migration (postgres) -> sqlc -> repo_pg_* -> hermetic` 4종 세트 동시 반영 규율 명문화
  - 마이그레이션 디렉토리의 모든 `+goose Up`/`+goose Down` 짝 균형 및 PostgreSQL/MariaDB 스키마 정합성 회귀 테스트 유지.

---

## 3. 완료 기준 (Definition of Done)

- [ ] `repo_postgres.go` 도메인별 4파일 분리 완료 및 `go test -race ./...` 100% PASS
- [ ] `scope.go`, `posting_engine.go`, `governance.go` 및 각 단위 테스트 구현 완료
- [ ] `go build -buildvcs=false -o bin/grove ./cmd/grove && ./bin/grove test --hermetic && go test -race ./...` 100% PASS
- [ ] Conventional Commits로 커밋 완료
