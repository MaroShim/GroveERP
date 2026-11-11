# 선언적 RBAC 및 세부 권한 통제 가이드 (`DECLARATIVE_RBAC_AND_PERMISSIONS.ko.md`)

> - **최초 작성일**: 2026-11-01
> - **모듈 경로**: `services/auth/rbac.go`, `gateway/middleware/auth.go`
> - **상태**: 구현 완료 (Implemented & Hermetic Verified)
> - **참조 규칙**: Rule 19 (모듈형 인터페이스 추상화), Invariant 10 (프로덕션 스켈레톤 - 통합 AppError)

---

## 1. 개요 및 설계 철학

Grove의 인가(Authorization) 아키텍처는 거시적 계층형 역할(Role Hierarchy)과 미시적 선언적 권한(Declarative Granular Permissions)의 하이브리드 모델을 채택하고 있습니다.

1. **2단계 인가 모델 (Two-Tier Authorization)**:
   - **레벨 1 (역할 기반)**: `admin`, `operator`, `viewer` 3대 기본 역할을 통한 빠른 통제 (`RequireRole`).
   - **레벨 2 (세부 권한 기반)**: `order.cancel`, `finance.expense.approve`, `hrm.employee.update` 등 도메인 액션 단위의 세밀한 권한 통제 (`RequirePermission`).
2. **모듈 자체 선언적 권한 바인딩 (Self-Contained Permissions)**:
   - 각 도메인 모듈은 `Permissions() []string` 인터페이스 메서드를 통해 자신이 소유하고 요구하는 권한 목록을 자체 정의합니다.
   - 새로운 모듈이 추가되어도 핵심 인증 엔진을 수정할 필요가 없는 개방-폐쇄 원칙(OCP)을 실현합니다.
3. **와일드카드 및 접두사 매칭 지원**:
   - `admin` 역할은 전역 와일드카드 `*`를 소유하여 모든 권한을 조건 없이 통과합니다.
   - 도메인 단위 와일드카드(예: `order.*`, `finance.*`)를 통한 유연한 권한 확장이 가능합니다.

---

## 2. 권한 매트릭스 (Role & Permission Mapping)

```mermaid
graph TD
    User([HTTP Request with JWT]) --> AuthMid[AuthMiddleware: Verify Signature]
    AuthMid --> ExtractRole[Extract Role Claim]
    ExtractRole --> CheckPerm{HasPermission?}
    CheckPerm -->|Admin: PermAll '*'| Pass([Access Granted])
    CheckPerm -->|Operator: Match Perm| Pass
    CheckPerm -->|Viewer: Match Perm| Pass
    CheckPerm -->|No Match| Deny([HTTP 403 Forbidden: ErrForbidden])
```

### 2.1. 세부 권한 매핑 테이블

| 도메인 | 권한 상수 (`auth.Perm...`) | 권한 문자열 | `admin` | `operator` | `viewer` | 설명 |
|---|---|---|:---:|:---:|:---:|---|
| **전역** | `PermAll` | `*` | **O** | X | X | 모든 API 및 리소스에 대한 전권 |
| **Product** | `PermProductRead` | `product.read` | **O** | **O** | **O** | 상품 목록 및 단건 조회 |
| | `PermProductWrite` | `product.write` | **O** | **O** | X | 상품 등록 및 수정 |
| **Inventory**| `PermInventoryRead` | `inventory.read` | **O** | **O** | **O** | 재고 잔량 및 창고 목록 조회 |
| | `PermInventoryWrite` | `inventory.write` | **O** | **O** | X | 신규 창고 등록 |
| | `PermInventoryRestock` | `inventory.restock` | **O** | **O** | X | 재고 입고 처리 |
| **Order** | `PermOrderRead` | `order.read` | **O** | **O** | **O** | 주문 목록 및 상세 조회 |
| | `PermOrderCreate` | `order.create` | **O** | **O** | X | 신규 주문 접수 및 결제 |
| | `PermOrderCancel` | `order.cancel` | **O** | **O** | X | 주문 취소 및 회계/재고 원자적 역분개 |
| **Customer** | `PermCustomerRead` | `customer.read` | **O** | **O** | **O** | B2B 고객사 조회 |
| | `PermCustomerWrite` | `customer.write` | **O** | **O** | X | 고객사 등록 및 여신 한도 변경 |
| | `PermCustomerCreditCheck`| `customer.credit.check`| **O** | **O** | **O** | 실시간 여신 한도 적합성 검증 |
| **Finance** | `PermFinanceRead` | `finance.read` | **O** | **O** | **O** | 계정과목표 및 원장 조회 |
| | `PermFinanceWrite` | `finance.write` | **O** | **O** | X | 신규 계정과목 등록 |
| | `PermFinanceReceipt` | `finance.receipt` | **O** | **O** | X | 외상매출금 입금 처리 |
| | `PermFinancePayment` | `finance.payment` | **O** | **O** | X | 협력업체 지급 처리 |
| | `PermFinanceExpenseSubmit`| `finance.expense.submit`| **O** | **O** | X | 경비 청구서 제출 |
| | `PermFinanceExpenseApprove`| `finance.expense.approve`| **O** | **O** | X | 경비 승인 및 회계 전표 기표 |
| | `PermFinanceJournalReverse`| `finance.journal.reverse`| **O** | X | X | **회계 전표 역분개 (Admin 전용)** |
| **HRM** | `PermHRMRead` | `hrm.read` | **O** | **O** | **O** | 부서/사원/출결 조회 |
| | `PermHRMDepartmentCreate` | `hrm.department.create` | **O** | **O** | X | 신규 부서 개설 |
| | `PermHRMEmployeeCreate` | `hrm.employee.create` | **O** | **O** | X | 신규 사원 입사 등록 |
| | `PermHRMEmployeeUpdate` | `hrm.employee.update` | **O** | X | X | **사원 상태 변경 (퇴사/휴직: Admin 전용)** |
| | `PermHRMAttendanceRecord` | `hrm.attendance.record` | **O** | **O** | X | 출퇴근 근태 등록 |

---

## 3. 코드 적용 방법 (Developer Usage)

### 3.1. 라우터 핸들러에 권한 미들웨어 부착
Hertz 라우터에서 특정 엔드포인트를 보호할 때 `middleware.RequirePermission`을 선언합니다.

```go
api := h.Group("/api/finance")
{
    // 단순 조회: viewer 이상 가능
    api.GET("/accounts", finHandler.ListAccounts)

    // 경비 승인: finance.expense.approve 권한 필요
    api.POST("/expenses/:id/approve", 
        middleware.RequirePermission(auth.PermFinanceExpenseApprove), 
        finHandler.ApproveExpenseClaim,
    )

    // 전표 역분개: admin 전용 (finance.journal.reverse)
    api.POST("/journals/:id/reverse", 
        middleware.RequirePermission(auth.PermFinanceJournalReverse), 
        finHandler.ReverseJournal,
    )
}
```

### 3.2. 서비스 계층에서의 인가 검증
핸들러 외에 비즈니스 로직 내부에서 직접 권한을 체크해야 하는 경우 `auth.HasPermission` 헬퍼를 사용합니다.

```go
func (s *Service) ApproveExpense(ctx context.Context, claimID string, userRole string) error {
    if !auth.HasPermission(userRole, auth.PermFinanceExpenseApprove) {
        return apperror.New(apperror.ErrForbidden, "insufficient permission to approve expense claim")
    }
    // 비즈니스 로직 수행...
}
```

---

## 4. 모듈 개발 시 신규 권한 등록 규약

새로운 ERP 서브도메인 모듈을 제작할 때 다음 3단계를 준수합니다:
1. `services/auth/rbac.go`에 신규 권한 상수를 정의합니다:
   ```go
   const PermManufacturingOrderCreate = "mfg.order.create"
   ```
2. 기본 역할 매핑 `DefaultRolePermissions`에 해당 권한을 배정합니다.
3. 모듈의 `Permissions() []string` 메서드에 해당 상수를 반환하도록 추가합니다:
   ```go
   func (m *manufacturingModule) Permissions() []string {
       return []string{PermManufacturingOrderCreate}
   }
   ```
