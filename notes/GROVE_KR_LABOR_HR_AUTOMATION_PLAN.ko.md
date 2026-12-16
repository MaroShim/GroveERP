# 한국 근로기준법 기반 연차·시간외수당·퇴직금 자동화 계획 (`GROVE_KR_LABOR_HR_AUTOMATION_PLAN.ko.md`)

> - **최초 작성일**: 2026-12-16
> - **문서 유형**: 도메인 기능 확장 및 설계/실행 계획
> - **대상 모듈**: `internal/l10n/kr`, `internal/db`, `services/hrm`, `services/payroll`, `services/billing`, `gateway`
> - **적용 규칙**: `[INVARIANT:HighThroughputBaseline]`, `[INVARIANT:LionSQLCompatibility]`, `[INVARIANT:GooseEmbeddedMigrations]`, `[INVARIANT:TestingPyramid]`

---

## 1. 목적 및 범위

현재 GroveERP의 `services/hrm` 및 `services/payroll`은 조직·사원 마스터, 일일 출퇴근, 고정 급여 구조 기반의 월별 급여 배치 및 4대보험·소득세 공제, 복식부기 기표까지 지원한다. 본 계획은 대한민국 근로기준법·근로자퇴직급여보장법·소득세법 기준의 실무 3대 핵심 자동화를 GroveERP 아키텍처 원칙(단일 바이너리, WORM 원장, PG/LionSQL/MariaDB 100% 패리티, `< 1ms` Hermetic 검증)에 맞춰 구현하는 것을 목표로 한다.

### 3대 핵심 구현 축
1. **연차 유급휴가 자동 발생·신청·승인·미사용 수당 정산 (근로기준법 제60조)**
2. **근태 기반 연장·야간·휴일근로 시간 집계, 주 52시간 상한 검증 및 통상임금 가산수당 급여 연동 (근로기준법 제50·53·56조)**
3. **퇴직금·퇴직급여충당부채(DB/DC) 자동 산정, 퇴직소득세 원천징수 및 원장 기표 (근로자퇴직급여보장법, 소득세법)**

---

## 2. 법적 계산 기준 및 도메인 규칙 (SSOT: `internal/l10n/kr`)

### 2.1. 연차 유급휴가 (근로기준법 제60조)
- **1년 미만 재직자**: 입사 후 매 1개월 개근 시 **1일** 유급휴가 발생 (최대 11일, `accrued_days`).
- **1년 이상 재직자**: 전년도 80% 이상 출근 시 **15일** 기본 부여 + 3년 차부터 매 2년마다 **1일** 가산 (최대 **25일** 상한: `min(25, 15 + (years - 1) / 2)`).
- **1년 미만 80% 미만 출근자**: 1개월 개근 시 1일 부여.
- **휴가 차감 및 연차수당 정산**:
  - `FULL_DAY`(1.0일), `HALF_AM`/`HALF_PM`(0.5일), `QUARTER`(0.25일) 단위 차감(`remaining_days >= requested_days`).
  - 승인 상태 전이 시 원자적 CAS(`WHERE status = 'PENDING'`)로 중복 차감 방지.
  - 미사용 연차수당 정산: `1일 통상임금 × 미사용 연차일수`를 산출해 급여 배치 또는 별도 정산 전표로 반영.

### 2.2. 통상임금 및 연장·야간·휴일근로 가산수당 (근로기준법 제56조)
- **통상시급 산정**: `(기본급 + 고정수당) / 209시간` (주 40시간 + 주휴 8시간 기준 월 소정근로시간 209h, 원 단위 반올림 또는 설정 가능).
- **가산율**:
  - 연장근로 (1일 8시간 또는 1주 40시간 초과): **1.5배** (`150%`)
  - 야간근로 (22:00 ~ 06:00): **+0.5배** (`50%` 가산, 연장·야간 중복 시 **2.0배**)
  - 휴일근로: 8시간 이내 **1.5배**, 8시간 초과분 **2.0배** (휴일+야간 중복 시 추가 `+0.5배`)
- **주 52시간 상한 모니터링**: 주간(`소정근로 + 연장 + 휴일`) 합계가 52시간(3,120분)을 초과하면 `OVER_52H_WARNING` 플래그 기록 및 알림 발행.
- **급여 연동**: 급여 배치(`CreatePayrollRun`) 시 해당 월의 승인/집계된 초과근무 수당을 `OvertimePay`로 합산하여 과세 총지급액(`GrossPay`) 및 4대보험/소득세에 자동 반영.

### 2.3. 퇴직금 및 퇴직소득세 (근로자퇴직급여보장법·소득세법)
- **지급 요건**: 계속근로기간 **1년 이상** (365일 이상, 주 15시간 이상 근로자). 1년 미만 퇴사 시 0원 및 사유 명시.
- **평균임금 및 퇴직금 산식**:
  - `1일 평균임금 = 퇴직일 이전 3개월간 총 임금(기본급+고정수당+초과수당+상여금 3/12+연차수당 3/12) / 퇴직 전 3개월 총 일수`
  - **통상임금 하한 보정**: `1일 평균임금 < 1일 통상임금`인 경우 근로기준법 제2조에 따라 **1일 통상임금**을 적용.
  - `퇴직금 = 1일 평균임금 × 30일 × (계속근로일수 / 365)`
- **퇴직소득세 계산 (근속연수공제 -> 환산급여 -> 환산급여공제 -> 기본세율)**:
  - 근속연수공제(2023년 개정 이후 기준: 5년 이하 `100만×년`, 10년 이하 `500만+200만×(년-5)`, 20년 이하 `1500만+250만×(년-10)`, 20년 초과 `4000만+300만×(년-20)`).
  - 환산급여 `((퇴직소득 - 근속연수공제) × 12) / 근속연수`에 환산급여공제 및 소득세 기본세율 적용 후 `(산출세액 × 근속연수) / 12`, 지방소득세 10%(10원 단위 절사).
- **회계 원장 자동 기표 (`PostingEngine` 경유)**:
  - 퇴직 정산 확정 시 `퇴직급여(비용) / 퇴직급여충당부채(또는 미지급금·보통예금)` + `예수금(퇴직소득세/지방소득세)` 대차평형 WORM 분개 자동 발행.

---

## 3. 단계별 구현 아키텍처 (5단계)

### Step 1. `internal/l10n/kr` 순수 계산 엔진 및 단위 테스트
- [ ] `internal/l10n/kr/labor.go`:
  - `CalculateAnnualLeave(hireDate, targetDate, attendanceRate)` (1년 미만 월차 + 1년 이상 15~25일 + 미사용 수당)
  - `CalculateOvertimePay(monthlyOrdinaryWage, baseHours, overtimeMins, nightMins, holidayMins, holidayOver8hMins)` (통상시급, 가산수당, 주 52시간 초과 판정)
  - `CalculateSeverance(input SeveranceInput)` (3개월 평균임금 vs 통상임금 하한 보정, 퇴직금, 근속연수공제·환산급여 기반 퇴직소득세/지방소득세)
- [ ] `internal/l10n/kr/labor_test.go`: 경계값(364일 vs 365일 퇴직, 1일 미만/음수 입력 거절, 25일 상한, 연장+야간 중복, 평균임금<통상임금 역전 보정) 전체 단위 테스트 작성.

### Step 2. 듀얼 RDBMS DDL 마이그레이션 (`00021_kr_labor_hr_automation.sql`) 및 Repository
- [ ] `internal/db/migrations/postgres/00021_kr_labor_hr_automation.sql` & `mariadb/00021_kr_labor_hr_automation.sql`:
  - `leave_balances` (사원별·연도별 발생/사용/잔여 연차, `version` 또는 조건부 차감용)
  - `leave_requests` (휴가 신청, 유형 `FULL_DAY`/`HALF_AM`/`HALF_PM`, 일수, 승인 상태 `PENDING`/`APPROVED`/`REJECTED`)
  - `overtime_logs` (근무일, 연장/야간/휴일 분 단위 시간, 주 52시간 경고 여부, 승인 상태)
  - `severance_settlements` (퇴직자, 입/퇴사일, 근속일수, 1일 평균임금/통상임금, 퇴직금, 퇴직소득세/지방소득세, 실지급액, 연결 분개 ID `journal_entry_id`)
  - 모든 테이블에 감사 컬럼(`created_at`, `created_by`, `updated_at`, `updated_by`) 필수 포함, Cross-Domain FK 배제, PG16/LionSQL/MariaDB 100% 호환.
- [ ] `internal/db/domain.go`, `internal/db/repository.go`, `internal/db/repo_pg_labor.go`, `internal/db/repo_mariadb_labor.go`, `internal/hermetic/` 인메모리 저장소 구현.

### Step 3. 서비스·오케스트레이션 연동 (`services/hrm`, `services/payroll`, `internal/bridge`)
- [ ] `services/hrm`:
  - `AccrueAnnualLeave` (입사일·근태 기준 연차 부여)
  - `RequestLeave` / `ApproveLeave` (조건부 원자적 차감 `remaining_days >= days`)
  - `RecordOvertime` / `ApproveOvertime` (주 52시간 체크 및 알림 연동)
- [ ] `services/payroll`:
  - `CreatePayrollRun` 확장: 해당 월 승인된 초과근무 수당 + 정산 대상 미사용 연차수당 자동 합산 및 명세서 반영
  - `SettleSeverance`: 퇴직금·퇴직소득세 산정 후 `PostingEngine` 경유 WORM 복식부기 전표 기표 및 `severance_settlements` 저장 (중복 정산 멱등성 방어)

### Step 4. 웹 대시보드 UI 및 PDF/안내 연동 (`gateway/`)
- [ ] `gateway/web/templates/view_hrm.html`: 연차 잔여 현황/신청/승인 패널 및 초과근무 기록/주 52시간 경고 배지 패널 추가.
- [ ] `gateway/web/templates/view_payroll.html`: 초과근무수당·연차수당이 포함된 급여명세서 표시 및 퇴직금 정산 시뮬레이션/확정 패널 추가.
- [ ] `gateway/handler/` 및 `gateway/router/router.go`: 대시보드 `htmx` 핸들러 및 REST 라우트 연결.

### Step 5. 전수 검증 및 문서 동기화 (3-Stage Pipeline)
- [ ] `internal/hermetic`에 시나리오 추가 (연차 발생->사용->잔여 검증, 연장/야간 수당 급여 합산, 퇴직금 산정->WORM 분개 기표까지 1ms 이내 통과).
- [ ] PostgreSQL / MariaDB 마이그레이션 패리티, `LionSQL` 클린 마이그레이션, `go build`, `./bin/grove test --hermetic`, `go test -race ./...` 100% 통과.
- [ ] `doc/USER_MANUAL.ko.md` 및 `TODO.md` 완료 상태 동기화 후 커밋/푸시.
