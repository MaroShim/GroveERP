# 급여 및 정산 모듈 구현 계획서 (`GROVE_PAYROLL_MODULE_PLAN.ko.md`)

> - **최초 작성일**: 2026-11-01
> - **모듈 명칭**: `payroll` (급여·수당·4대보험 공제 및 회계 분개 연동)
> - **상태**: 구현 중 (In Progress)
> - **참조 규칙**: Invariant 4 (IDL Protobuf SSOT), Invariant 6 (단일 go.mod 모노레포), Invariant 12 (밀폐형 테스트), Rule 16 (3단계 파이프라인), Rule 42 (플랜 영속화)

---

## 1. 개요 및 구현 목표

Grove 플랫폼의 8번째 핵심 도메인이자 ERP의 4대 핵심 순환 주기 중 마지막 고리인 **급여 및 정산 (`payroll`, Hire-to-Retire)** 모듈을 클린룸 방식으로 구축합니다.
이를 통해 기존의 `hrm`(사원 마스터 및 일일 근태 출결) 및 `finance/billing`(복식부기 회계 원장)과 결합하여:
**사원별 급여체계 정의 ➔ 근태 기반 월별 급여 정산 ➔ 4대보험/소득세 공제액 산출 ➔ 복식부기(Dr. 급여비용 / Cr. 예수금, 보통예금) 자동 분개 기표**의 종단간 라이프사이클을 완성합니다.

---

## 2. 세부 구현 컴포넌트

1. **Protobuf IDL 계약 (`idl/proto/payroll/v1/payroll.proto`)**:
   - `SalaryStructure`: 사원별 급여 체계 (employee_id, base_salary, meal_allowance, transport_allowance, status)
   - `PayrollRun`: 월별 급여 정산 배치 (run_number, period_month, total_gross, total_deduction, total_net, status [DRAFT, APPROVED, PAID], journal_entry_id)
   - `Payslip`: 사원별 급여 명세서 (payroll_run_id, employee_id, gross_pay, income_tax, national_pension, health_insurance, employment_insurance, total_deduction, net_pay, status)
   - RPC 메서드:
     - `CreateSalaryStructure`, `GetSalaryStructure`, `ListSalaryStructures`
     - `CreatePayrollRun`, `GetPayrollRun`, `ListPayrollRuns`, `ApprovePayrollRun`
     - `ListPayslips`, `GetPayslip`
2. **듀얼 RDBMS goose 마이그레이션 (`00011_payroll_master.sql`)**:
   - PostgreSQL/LionSQL: `internal/db/migrations/postgres/00011_payroll_master.sql`
   - MariaDB/MySQL: `internal/db/migrations/mariadb/00011_payroll_master.sql`
   - Cross-Domain FK 배제, 4대 감사 필드 준수, `sqlc.yaml` 등록 및 쿼리 파이프라인 생성
3. **도메인 서비스 (`services/payroll/service.go`)**:
   - 사원별 급여 마스터 등록/조회
   - 급여 산출 엔진: 기본급 + 비과세 식대/자가운전 보조금 - 국민연금(4.5%) - 건강보험(3.545%) - 고용보험(0.9%) - 소득세(간이세액 근사치)
   - 급여 승인(`ApprovePayrollRun`) 시 `BillingBridge` 연동하여 복식부기 분개 자동 기표 (차변: 급여비용 100% / 대변: 예수금 공제총액 + 보통예금 실지급액)
4. **하이브리드 브릿지 및 모듈 라이프사이클 (`internal/module/`)**:
   - `internal/bridge/bridge.go`에 `PayrollBridge` 인터페이스, local/remote 구조체 추가
   - `internal/module/module.go`에 `payrollModule` 등록 (포트 8888, 8번째 모듈)
   - 권한 선언: `payroll.read`, `payroll.structure.create`, `payroll.run.create`, `payroll.run.approve`
5. **REST API 및 htmx 대시보드 UI 연동**:
   - Gateway 핸들러: `gateway/handler/payroll.go`
   - 대시보드 뷰: `gateway/web/templates/view_payroll.html` (LNB `[08] Payroll & Salary`)
   - `layout.html`, `index.html`, `partials.html` 테이블 연동
   - 다국어 사전(`ko.json`, `en.json`)에 LNB 및 모듈명 추가
6. **밀폐형 테스트 하네스 검증 (`internal/hermetic/`)**:
   - `Step 15: Payroll Salary Structure & Monthly Payroll Run with Automatic Accounting Journaling` 추가
   - 사원 급여체계 등록 ➔ 월 급여 정산 ➔ 공제액 산출 ➔ 급여 승인 및 분개 대차평형 검증 (< 1ms 유지)
7. **3단계 파이프라인 통과 및 커밋**:
   - Build ➔ Hermetic Test & Race Test ➔ Conventional Commit

---

## 3. 실행 단계

- [ ] 단계 1: CLI 스캐폴딩 실행 (`./bin/grove new service payroll`)
- [ ] 단계 2: Protobuf IDL 정의 및 Kitex/gRPC 스텁 생성 (`grove idl gen`)
- [ ] 단계 3: 듀얼 RDBMS goose 마이그레이션(00011) 작성 및 `sqlc` 생성
- [ ] 단계 4: 레포지토리 인터페이스 및 서비스 비즈니스 로직 작성
- [ ] 단계 5: 하이브리드 브릿지 및 `module.Module` 라이프사이클 등록
- [ ] 단계 6: Gateway REST API 및 htmx 대시보드 UI 연동
- [ ] 단계 7: Hermetic 하네스 Step 15 추가 및 전체 15단계 1ms 검증
- [ ] 단계 8: 3단계 파이프라인 검증 및 Git 커밋
