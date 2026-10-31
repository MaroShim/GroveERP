# Phase 4: `hrm` 인사·조직·사원 마스터 및 근태 기초 설계서
> - **최초 작성일**: 2026-11-01
> - **상위 계획**: [`TODO.md`](../TODO.md) (항목 2.4), [`notes/GROVE_MODULES_PLAN.ko.md`](GROVE_MODULES_PLAN.ko.md)
> - **원칙**: Protobuf SSOT, 듀얼 RDBMS SSOT, PocketBase 격리 IdP 원칙, Rueidis L1 CSC (~100ns), Buildless htmx LNB 전용 뷰

---

## 1. 개요 및 목표

Phase 4에서는 기업 전사적 자원 관리(ERP)의 핵심 기둥인 **인사·조직·사원 마스터(`hrm`)** 도메인을 구현합니다.
- 부서(`Department`) 계층 트리 및 사원(`Employee`) 마스터 등록
- PocketBase 격리 IdP(Invariant 1) 원칙에 따른 `user_id`와 비즈니스 사원(`emp_id`) 논리적 분리 및 매핑
- 사원 프로필 및 조직 정보의 Rueidis L1 CSC(~100ns) 인메모리 캐싱
- 일일 근태/출퇴근(`Attendance`) 기록 및 조회
- Phase 3 재무(`finance`) 비용 전표(`Expense Claim`)와의 연동 기반 마련
- 엔터프라이즈 LNB에 `[06] HRM & Org` 전용 워크스페이스 뷰 추가
- Hermetic E2E 테스트 12단계 시나리오 추가 및 < 1ms 무결성 검증

---

## 2. 도메인 모델 및 Protobuf IDL SSOT (`idl/proto/hrm/v1/hrm.proto`)

```protobuf
syntax = "proto3";

package hrm.v1;

option go_package = "grove/kitex_gen/hrm/v1;v1";

message Department {
  string id = 1;          // dept_01...
  string code = 2;        // TECH, SALES, FIN, HR
  string name = 3;        // 개발본부, 영업본부 등
  string parent_id = 4;   // 상위 부서 ID (루트는 빈 값)
  string manager_id = 5;  // 부서장 사원 ID
  string created_at = 6;
  string created_by = 7;
  string updated_at = 8;
  string updated_by = 9;
}

message Employee {
  string id = 1;             // emp_01...
  string user_id = 2;        // PocketBase IdP 계정 ID 매핑 (선택)
  string employee_number = 3;// 사번 (예: EMP-2026-001)
  string name = 4;           // 성명
  string email = 5;          // 업무용 이메일
  string phone = 6;          // 연락처
  string department_id = 7;  // 소속 부서 ID
  string position = 8;       // 직책/직급 (LEAD, SENIOR, JUNIOR 등)
  string status = 9;         // ACTIVE, ON_LEAVE, RESIGNED
  string hire_date = 10;     // 입사일 (YYYY-MM-DD)
  string created_at = 11;
  string created_by = 12;
  string updated_at = 13;
  string updated_by = 14;
}

message Attendance {
  string id = 1;             // att_01...
  string employee_id = 2;    // 대상 사원 ID
  string work_date = 3;      // 근무 일자 (YYYY-MM-DD)
  string check_in = 4;       // 출근 시각 (HH:MM)
  string check_out = 5;      // 퇴근 시각 (HH:MM)
  string status = 6;         // PRESENT, LATE, REMOTE, LEAVE
  string notes = 7;          // 비고
  string created_at = 8;
  string created_by = 9;
}
```

---

## 3. 듀얼 RDBMS 스키마 마이그레이션 (`00009_hrm_master.sql`)

- **PostgreSQL / LionSQL (`internal/db/migrations/postgres/00009_hrm_master.sql`)**:
  - `departments`: `id VARCHAR(32) PRIMARY KEY`, `code VARCHAR(32) UNIQUE NOT NULL`, `name VARCHAR(128)`, `parent_id VARCHAR(32)`, `manager_id VARCHAR(32)`, 감사 컬럼
  - `employees`: `id VARCHAR(32) PRIMARY KEY`, `user_id VARCHAR(64) UNIQUE`, `employee_number VARCHAR(32) UNIQUE NOT NULL`, `name VARCHAR(128)`, `email VARCHAR(128)`, `department_id VARCHAR(32)`, `position VARCHAR(64)`, `status VARCHAR(32)`, `hire_date DATE`, 감사 컬럼
  - `attendances`: `id VARCHAR(32) PRIMARY KEY`, `employee_id VARCHAR(32) NOT NULL`, `work_date DATE NOT NULL`, `check_in VARCHAR(16)`, `check_out VARCHAR(16)`, `status VARCHAR(32)`, `notes TEXT`, 감사 컬럼, `UNIQUE(employee_id, work_date)`
- **MariaDB / MySQL (`internal/db/migrations/mariadb/00009_hrm_master.sql`)**:
  - 동일한 스키마 구조 및 `+goose Up` / `+goose Down` 페어 준수.

---

## 4. 아키텍처 및 모듈 통합 흐름

1. **Repository 계층**:
   - `HRMRepository` 인터페이스 정의 (`CreateDepartment`, `GetDepartment`, `ListDepartments`, `CreateEmployee`, `GetEmployee`, `GetEmployeeByUserID`, `ListEmployees`, `RecordAttendance`, `ListAttendances`)
   - `internal/db/repo_postgres.go` 및 `internal/db/repo_mariadb.go` 구현
   - `internal/hermetic/registry.go`에 인메모리 슬라이스 구현 (스레드 안전)
2. **도메인 서비스 (`services/hrm`)**:
   - ULID 기반 ID 발급 (`dept_...`, `emp_...`, `att_...`)
   - Rueidis L1 CSC 캐시 연동 (`hrm:emp:*`, `hrm:dept:*`)
3. **하이브리드 브릿지 (`internal/bridge/hrm_bridge.go`)**:
   - Monolith 0ms 인메모리 디스패치 및 Kitex Netpoll RPC 투명 전환
4. **엔터프라이즈 LNB 워크스페이스 (`view_hrm.html`)**:
   - `gateway/web/templates/view_hrm.html`
   - 부서 등록 폼 및 조직 목록
   - 사원 등록 폼 및 임직원 마스터 테이블
   - 당일 출퇴근 체크인 폼 및 실시간 근태 테이블
5. **검증**:
   - Hermetic E2E 테스트 Step 12 시나리오 추가 (< 1ms 유지)
   - `go test -v -race ./...` (0 data races, 100% PASS)
