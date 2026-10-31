# 인사 및 조직 관리 명세서 (`MODULE_HRM_AND_ORGANIZATION.ko.md`)

> - **최초 작성일**: 2026-11-01
> - **모듈 경로**: `services/hrm/`
> - **상태**: 구현 완료 (Implemented & Hermetic Verified)
> - **참조 규칙**: Invariant 1 (PocketBase 격리 IdP 경계), Rule 2 (RDBMS SSOT), Invariant 10 (프로덕션 스켈레톤 감사 필드)

---

## 1. 개요 및 설계 철학

Grove HRM 모듈은 기업 내 조직 구조(부서 계층 트리), 임직원 인사 마스터(Employee Master), 그리고 일일 근태 및 출결 관리(Attendance Tracking)를 관장합니다.

특히 Grove의 핵심 불변식인 **Invariant 1 (PocketBase Isolated IdP Boundary)**을 엄격하게 구현하는 모범 사례입니다:
1. **인증 계정(IdP)과 인사 비즈니스 엔티티의 완전한 분리**:
   - PocketBase SQLite 내부에는 오직 로그인 계정 메타데이터(이메일, 패스워드 해시, 기본 역할)만 저장됩니다.
   - 사번(`employee_number`), 소속 부서(`department_id`), 직급(`position`), 입사일(`hire_date`), 급여 및 근태 이력 등 모든 ERP 인사 마스터 데이터는 RDBMS(PostgreSQL/MariaDB)의 `employees` 테이블에만 존재합니다.
   - 두 도메인은 오직 `user_id` 외래 식별자 문자열로만 느슨하게 연계(Loose-Coupled)됩니다.
2. **트리 구조의 유연한 부서 체계**:
   - `parent_id`를 통해 다단계 본부-실-팀 계층 구조를 직관적으로 모델링합니다.
3. **근태 및 출결 감사 트랙 (Attendance SSOT)**:
   - 출퇴근 타임스탬프와 근무 형태(`PRESENT`, `REMOTE`, `LATE`, `LEAVE`)를 일자별 복합 유니크 제약(`employee_id`, `work_date`)으로 보장합니다.

---

## 2. 조직 및 임직원 도메인 모델

```mermaid
erDiagram
    DEPARTMENTS ||--o{ DEPARTMENTS : "parent_id"
    DEPARTMENTS ||--o{ EMPLOYEES : "department_id"
    EMPLOYEES ||--o{ ATTENDANCES : "employee_id"
    POCKETBASE_USERS ||--o| EMPLOYEES : "user_id (Loose Link)"

    DEPARTMENTS {
        string id PK
        string code UK
        string name
        string parent_id
        string manager_id
    }

    EMPLOYEES {
        string id PK
        string user_id "PocketBase Reference"
        string employee_number UK
        string name
        string email
        string department_id FK
        string position
        string status
        date hire_date
    }

    ATTENDANCES {
        string id PK
        string employee_id FK
        date work_date
        string check_in
        string check_out
        string status
    }
```

---

## 3. 데이터베이스 스키마 및 DDL

PostgreSQL 및 MariaDB 공통 마이그레이션 (`internal/db/migrations/postgres/00009_hrm_master.sql`).

```sql
-- 1. 부서 마스터
CREATE TABLE IF NOT EXISTS departments (
    id VARCHAR(64) PRIMARY KEY,
    code VARCHAR(32) UNIQUE NOT NULL,
    name VARCHAR(255) NOT NULL,
    parent_id VARCHAR(64) NOT NULL DEFAULT '',
    manager_id VARCHAR(64) NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_by VARCHAR(64) NOT NULL DEFAULT 'system',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_by VARCHAR(64) NOT NULL DEFAULT 'system'
);

-- 2. 임직원 마스터 (PocketBase 계정 ID와 느슨한 연결)
CREATE TABLE IF NOT EXISTS employees (
    id VARCHAR(64) PRIMARY KEY,
    user_id VARCHAR(64) NOT NULL DEFAULT '',
    employee_number VARCHAR(32) UNIQUE NOT NULL,
    name VARCHAR(128) NOT NULL,
    email VARCHAR(128) NOT NULL DEFAULT '',
    phone VARCHAR(64) NOT NULL DEFAULT '',
    department_id VARCHAR(64) NOT NULL DEFAULT '',
    position VARCHAR(64) NOT NULL DEFAULT 'STAFF',
    status VARCHAR(32) NOT NULL DEFAULT 'ACTIVE', -- ACTIVE, ON_LEAVE, RESIGNED
    hire_date DATE NOT NULL DEFAULT CURRENT_DATE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_by VARCHAR(64) NOT NULL DEFAULT 'system',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_by VARCHAR(64) NOT NULL DEFAULT 'system'
);

-- 3. 일일 근태 출결 기록
CREATE TABLE IF NOT EXISTS attendances (
    id VARCHAR(64) PRIMARY KEY,
    employee_id VARCHAR(64) NOT NULL,
    work_date DATE NOT NULL,
    check_in VARCHAR(16) NOT NULL DEFAULT '',
    check_out VARCHAR(16) NOT NULL DEFAULT '',
    status VARCHAR(32) NOT NULL DEFAULT 'PRESENT', -- PRESENT, LATE, REMOTE, LEAVE
    notes TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_by VARCHAR(64) NOT NULL DEFAULT 'system',
    CONSTRAINT uq_attendance_emp_date UNIQUE (employee_id, work_date)
);
```

---

## 4. 핵심 트랜잭션 흐름 (Operational Workflows)

### 4.1. 신규 임직원 온보딩 (Employee Onboarding)
1. PocketBase 관리자 또는 인증 서비스를 통해 사용자 계정을 생성하고 `user_id`를 획득합니다.
2. HRM 모듈의 `POST /api/hrm/employees`를 호출하여 사번(`employee_number`), 소속 부서(`department_id`), 직책(`position`)을 지정하고 등록합니다.
3. 시스템 내부 감사 필드(`created_by`, `created_at`)가 기록되며 캐시가 갱신됩니다.

### 4.2. 일일 출퇴근 체크 (Attendance Clock In/Out)
임직원이 웹 대시보드 또는 모바일 게이트웨이에서 출근/퇴근을 기록하면 `POST /api/hrm/attendance`가 호출됩니다:
- 복합 유니크 키(`employee_id`, `work_date`)를 통해 당일 레코드가 존재하지 않으면 신규 생성하고, 이미 존재하면 퇴근 시각(`check_out`)과 비고를 원자적으로 갱신(Upsert)합니다.
- 상태값에 따라 지각(`LATE`), 재택근무(`REMOTE`), 정상출근(`PRESENT`)으로 분류됩니다.

### 4.3. 부서 이동 및 재직 상태 변경 (Status Lifecycle)
인사 발령 시 `PUT /api/hrm/employees/:id/status`를 통해 재직 상태를 변경합니다:
- `ACTIVE` (재직 중)
- `ON_LEAVE` (휴직 / 육아휴직 / 병가)
- `RESIGNED` (퇴사)
- 퇴사 처리된 임직원의 계정은 게이트웨이 인증 미들웨어에서 권한 인가 시 즉시 차단됩니다.

---

## 5. API 엔드포인트 요약

| Method | Endpoint | 설명 | 필수 권한 |
|---|---|---|---|
| `GET` | `/api/hrm/departments` | 전사 조직도 및 부서 목록 조회 | `hrm.read` |
| `POST` | `/api/hrm/departments` | 신규 부서 개설 | `hrm.department.create` |
| `GET` | `/api/hrm/employees` | 임직원 목록 조회 (`?department_id=...`) | `hrm.read` |
| `GET` | `/api/hrm/employees/:id` | 특정 임직원 프로필 및 발령 정보 조회 | `hrm.read` |
| `POST` | `/api/hrm/employees` | 신규 임직원 입사 등록 | `hrm.employee.create` |
| `PUT` | `/api/hrm/employees/:id/status` | 재직 상태 변경 (휴직/퇴사 등) | `hrm.employee.update` (Admin Only) |
| `POST` | `/api/hrm/attendance` | 일일 출근/퇴근 및 근태 기록 | `hrm.attendance.record` |
| `GET` | `/api/hrm/attendance` | 특정 임직원 근태 이력 조회 | `hrm.read` |
