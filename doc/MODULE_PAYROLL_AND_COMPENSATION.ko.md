# 급여 및 보상 관리 명세서 (`MODULE_PAYROLL_AND_COMPENSATION.ko.md`)

> - **최초 작성일**: 2026-11-01
> - **모듈 경로**: `services/payroll/`
> - **상태**: 구현 완료 (Implemented & Hermetic Verified)
> - **참조 규칙**: Invariant 8 (트랜잭션 버티컬 슬라이스 우선), Invariant 10 (프로덕션 스켈레톤 감사 필드), Rule 2 (DIP 레포지토리 인터페이스)

---

## 1. 개요 및 설계 철학

GroveERP 급여 모듈(`services/payroll`)은 임직원 급여 계약 마스터(Salary Structure), 월별 급여 대장 생성 및 공제액 자동 산정(Payroll Run), 그리고 회계 모듈(`services/billing`)과의 무수정 연동을 통한 급여 정산 복식부기 전표 자동 분개(H2R: Hire-to-Retire Settlement)를 관장합니다.

### 핵심 설계 원칙
1. **불변 대차평형 보장 (Double-Entry Balanced Settlement)**:
   - 총급여(지급총액) = 법정 공제총액(예수금) + 실지급액(차인지급액)의 공식이 모든 원장에서 1원 단위까지 100% 일치합니다.
2. **독립 모듈성 및 결합 격리**:
   - `services/payroll`은 `services/hrm`이나 `services/billing`에 물리적 외래키를 강제하지 않으며, 단일 Go 인터페이스 및 브릿지 계층을 통해 0ms 인메모리 또는 Kitex Netpoll RPC로 통신합니다.
3. **법정 4대 보험 및 소득세 자동 산출**:
   - 국민연금, 건강보험, 고용보험 및 간이세액 소득세를 표준 법정 공제 요율에 따라 결정론적(Deterministic)으로 산출합니다.

---

## 2. 도메인 엔티티 관계도 (ERD)

```mermaid
erDiagram
    EMPLOYEES ||--o| SALARY_STRUCTURES : "employee_id (Loose Link)"
    PAYROLL_RUNS ||--|{ PAYSLIPS : "payroll_run_id"
    EMPLOYEES ||--o{ PAYSLIPS : "employee_id"
    PAYROLL_RUNS ||--o| JOURNAL_ENTRIES : "journal_entry_id (Loose Link)"

    SALARY_STRUCTURES {
        string id PK
        string employee_id UK
        int64 base_salary
        int64 meal_allowance
        int64 transport_allowance
        string status
    }

    PAYROLL_RUNS {
        string id PK
        string run_number UK
        string period_month
        int64 total_gross
        int64 total_deduction
        int64 total_net
        string status
        string journal_entry_id
    }

    PAYSLIPS {
        string id PK
        string payroll_run_id FK
        string employee_id
        int64 base_salary
        int64 meal_allowance
        int64 transport_allowance
        int64 gross_pay
        int64 national_pension
        int64 health_insurance
        int64 employment_insurance
        int64 income_tax
        int64 total_deduction
        int64 net_pay
        string status
    }
```

---

## 3. 데이터베이스 스키마 및 DDL

PostgreSQL 및 MariaDB 듀얼 마이그레이션 (`internal/db/migrations/postgres/00011_payroll_master.sql` 및 `mariadb/00011_payroll_master.sql`).

```sql
CREATE TABLE IF NOT EXISTS salary_structures (
    id VARCHAR(64) PRIMARY KEY,
    employee_id VARCHAR(64) UNIQUE NOT NULL,
    base_salary BIGINT NOT NULL DEFAULT 0,
    meal_allowance BIGINT NOT NULL DEFAULT 0,
    transport_allowance BIGINT NOT NULL DEFAULT 0,
    status VARCHAR(32) NOT NULL DEFAULT 'ACTIVE',
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_by VARCHAR(64) NOT NULL DEFAULT 'system',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_by VARCHAR(64) NOT NULL DEFAULT 'system'
);

CREATE TABLE IF NOT EXISTS payroll_runs (
    id VARCHAR(64) PRIMARY KEY,
    run_number VARCHAR(32) UNIQUE NOT NULL,
    period_month VARCHAR(16) NOT NULL,
    total_gross BIGINT NOT NULL DEFAULT 0,
    total_deduction BIGINT NOT NULL DEFAULT 0,
    total_net BIGINT NOT NULL DEFAULT 0,
    status VARCHAR(32) NOT NULL DEFAULT 'DRAFT', -- DRAFT, APPROVED, PAID
    journal_entry_id VARCHAR(64) NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_by VARCHAR(64) NOT NULL DEFAULT 'system',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_by VARCHAR(64) NOT NULL DEFAULT 'system'
);

CREATE TABLE IF NOT EXISTS payslips (
    id VARCHAR(64) PRIMARY KEY,
    payroll_run_id VARCHAR(64) NOT NULL,
    employee_id VARCHAR(64) NOT NULL,
    base_salary BIGINT NOT NULL DEFAULT 0,
    meal_allowance BIGINT NOT NULL DEFAULT 0,
    transport_allowance BIGINT NOT NULL DEFAULT 0,
    gross_pay BIGINT NOT NULL DEFAULT 0,
    national_pension BIGINT NOT NULL DEFAULT 0,
    health_insurance BIGINT NOT NULL DEFAULT 0,
    employment_insurance BIGINT NOT NULL DEFAULT 0,
    income_tax BIGINT NOT NULL DEFAULT 0,
    total_deduction BIGINT NOT NULL DEFAULT 0,
    net_pay BIGINT NOT NULL DEFAULT 0,
    status VARCHAR(32) NOT NULL DEFAULT 'DRAFT',
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_by VARCHAR(64) NOT NULL DEFAULT 'system'
);
```

---

## 4. Protobuf IDL SSOT 인터페이스 (`idl/proto/payroll/v1/payroll.proto`)

```protobuf
syntax = "proto3";

package payroll.v1;

option go_package = "grove/kitex_gen/payroll/v1;payroll";

service PayrollService {
    rpc CreateSalaryStructure(CreateSalaryStructureRequest) returns (CreateSalaryStructureResponse);
    rpc GetSalaryStructure(GetSalaryStructureRequest) returns (GetSalaryStructureResponse);

    rpc CreatePayrollRun(CreatePayrollRunRequest) returns (CreatePayrollRunResponse);
    rpc GetPayrollRun(GetPayrollRunRequest) returns (GetPayrollRunResponse);
    rpc ListPayrollRuns(ListPayrollRunsRequest) returns (ListPayrollRunsResponse);
    rpc ApprovePayrollRun(ApprovePayrollRunRequest) returns (ApprovePayrollRunResponse);
}
```

---

## 5. 법정 공제 및 복식부기 분개 메커니즘

### 1. 급여 및 공제 계산식 (`CalculatePayslip`)
- **지급 총액 (Gross Pay)**:
  `기본급 (Base Salary) + 식대 (Meal Allowance) + 교통비 (Transport Allowance)`
- **공제 항목 (Standard Deductions)**:
  - 국민연금 (National Pension): 기본급의 4.5%
  - 건강보험 (Health Insurance): 기본급의 3.5%
  - 고용보험 (Employment Insurance): 기본급의 0.9%
  - 근로소득세 (Income Tax): 과세 표준에 따른 원천징수 (간이세율 약 3.0%)
- **실지급액 (Net Pay)**:
  `지급 총액 (Gross Pay) - 공제 총액 (Total Deduction)`

### 2. 급여 확정 시 자동 복식부기 분개 (`ApprovePayrollRun`)
급여 대장이 승인(`APPROVED`)되면, `services/billing`과 연동하여 대차평형 원칙에 따라 3개 계정에 분개합니다:

| 계정 코드 | 계정과목명 | 차변 (Debit) | 대변 (Credit) | 비고 |
|---|---|---|---|---|
| **6003** | 급여 (판관비) | `TotalGross` | 0 | 비용 발생 (지급총액) |
| **2200** | 예수금 (유동부채) | 0 | `TotalDeduction` | 공제 총액 원천징수 부채 |
| **1001** | 보통예금 (당좌자산) | 0 | `TotalNet` | 실지급액 보통예금 출금 |

> **대차평형 검증**:
> `Debit (6003: TotalGross) == Credit (2200: TotalDeduction + 1001: TotalNet)`
> 항상 100% 균형을 이룸으로써 WORM 원장 감사 규칙(`db.ValidateJournalEntry`)을 충족합니다.

---

## 6. REST API 엔드포인트

| HTTP Method | Path | 설명 | 권한 요구사항 |
|---|---|---|---|
| `POST` | `/api/payroll/salary-structures` | 임직원 급여 계약 마스터 등록/갱신 | `payroll:write` |
| `GET` | `/api/payroll/salary-structures/:employee_id` | 임직원 급여 계약 조회 | `payroll:read` |
| `GET` | `/api/payroll/runs` | 월별 급여 대장 목록 조회 | `payroll:read` |
| `POST` | `/api/payroll/runs` | 특정 월 급여 대장 계산 및 생성 | `payroll:write` |
| `GET` | `/api/payroll/runs/:id` | 급여 대장 상세 및 명세서(Payslip) 목록 조회 | `payroll:read` |
| `POST` | `/api/payroll/runs/:id/approve` | 급여 대장 승인 및 회계 전표 자동 분개 | `payroll:write` |

---

## 7. 검증 및 테스트 (Hermetic Test Harness)

인메모리 밀리초 이하 초고속 테스트 스위트(`internal/hermetic/harness.go`) 시나리오 15번에 완전 통합:
```
15. Payroll compensation master, monthly run & double-entry journal (H2R Settlement)
```
- 계약 등록(기본급 4,000,000원 + 식대 200,000원 + 교통비 100,000원 = 총 4,300,000원) ➔ 당월 급여 대장 생성(공제 476,000원, 실지급 3,824,000원) ➔ 승인 및 복식부기 분개 검증(차변 4,300,000원 == 대변 4,300,000원)까지 **수십 마이크로초** 내에 검증 통과.
