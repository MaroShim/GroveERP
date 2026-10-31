# Phase 5: `core` 플랫폼 공통 모듈 기능 설계서 (선언형 RBAC, 임베디드 다국어 i18n, 백그라운드 알림 워커)
> - **최초 작성일**: 2026-11-01
> - **상위 계획**: [`TODO.md`](../TODO.md) (항목 2.5), [`notes/GROVE_MODULES_PLAN.ko.md`](GROVE_MODULES_PLAN.ko.md)
> - **원칙**: Radical KISS, Single Binary Self-Contained, Buildless Pure HTML, 100% Hermetic Test Pass

---

## 1. 개요 및 목표

Phase 5는 Grove ERP 플랫폼의 도메인 모듈 확장 계획(Phase 1~4: CRM, 창고/물류, 재무/회계, 인사/조직)을 결속하는 **`core` 공통 플랫폼 인프라 완성 단계**입니다.
모든 모듈이 공통으로 사용하는 플랫폼 기능을 `module.Module` 인터페이스와 연계하여 단일 바이너리(`bin/grove`) 및 빌드리스 철학을 유지하면서 다음을 구축합니다:

1. **선언형 세분화 RBAC (Declarative Granular RBAC)**:
   - `module.Module` 인터페이스에 `Permissions() []string` 메서드 확장.
   - 각 모듈이 지원하는 세분화된 권한 키(예: `order.create`, `order.cancel`, `finance.journal.reverse`, `hrm.employee.create` 등)를 자체 선언.
   - 게이트웨이 인증 미들웨어(`gateway/middleware/auth.go`)에 `RequirePermission(perm)` 미들웨어 및 역할(Role: `admin`, `operator`, `viewer`)별 기본 권한 매핑 테이블 제공.
2. **임베디드 다국어 번역 시스템 (Embedded i18n Locales)**:
   - `module.Module` 인터페이스에 `Locales() fs.FS` (`//go:embed`) 메서드 확장.
   - 플랫폼 코어 및 각 모듈별 다국어 사전(`locales/ko.json`, `locales/en.json`)을 중앙 번역 엔진(`internal/i18n`)에서 병합 로드.
   - 쿠키(`grove_lang`) 또는 `Accept-Language` 헤더 기반 언어 자동 감지 및 템플릿 번역 함수 `t(key, lang)` 연동.
   - 상단 GNB에 원클릭 한/영 언어 전환 버튼 추가.
3. **비동기 백그라운드 알림 워커 (Background Notification Worker)**:
   - `internal/notify` 패키지 구축: NATS JetStream / Outbox 이벤트(`order.created`, `order.cancelled`, `inventory.low_stock`, `finance.expense.submitted`)를 구독하여 알림 로그 생성 및 웹훅/이메일 디스패치 시뮬레이션.
   - 대시보드 관제 뷰에 실시간 알림 피드 연동.
4. **Hermetic 13단계 E2E 검증 & 3단계 파이프라인**:
   - 무인프라 인메모리 테스트에서 선언형 세분화 권한 통제, 다국어 사전 조회, 이벤트 알림 디스패치 파이프라인 무결성을 검증하고 < 1ms 유지.

---

## 2. 세부 설계

### 2.1 `module.Module` 인터페이스 확장 (`internal/module/module.go`)

```go
type Module interface {
    Name() string
    InitLocal(deps Dependencies, cfg *bridge.Config) error
    StartWorkers(ctx context.Context, deps Dependencies) (func(), error)
    RunRPCServer(ctx context.Context, addr string, deps Dependencies) error
    RegisterRoutes(h *server.Hertz, b bridge.BridgeRegistry)
    Permissions() []string
    Locales() fs.FS
}
```

각 모듈(`product`, `inventory`, `order`, `billing`, `customer`, `hrm`)은 자신의 도메인에 맞는 세분화된 권한과 내장 `locales/` 임베드 파일시스템을 반환합니다.

### 2.2 선언형 세분화 RBAC (`gateway/middleware/rbac.go`, `services/auth`)

1. 권한 키 표준: `<domain>.<action>` (예: `order.create`, `order.cancel`, `hrm.employee.create`, `finance.account.create`)
2. 역할(Role) 기본 매핑:
   - `admin`: 모든 권한 와일드카드 매핑 (`*`)
   - `operator`: 모든 읽기(`.read`, `.list`, `.get`) 및 일반 업무 쓰기(`.create`, `.restock`, `.receipt`, `.payment`) 권한 부여, 취소 및 승인 등 고위험 작업 일부 통제
   - `viewer`: 오직 읽기(`.read`, `.list`, `.get`) 권한만 허용
3. `RequirePermission(perm string)` 미들웨어는 세분화된 권한 미보유 시 `403 Forbidden` JSON 또는 htmx 에러 모달 알림을 반환.

### 2.3 임베디드 다국어 번역 엔진 (`internal/i18n`)

1. 구조:
   - `internal/i18n/bundle.go`: `Bundle` 구조체가 각 모듈의 `Locales()` FS를 순회하며 `ko.json`, `en.json`을 읽어 메모리 맵에 머지.
   - `bundle.Get(lang, key, fallback)`: 언어 코드와 키로 번역 문자열 조회.
2. 템플릿 연동:
   - `gateway/web/template.go`: `FuncMap`에 `t(key string, lang string)` 및 `tReq(key string)` 함수 바인딩.
3. UI 언어 전환:
   - GNB 상단에 `[KO] / [EN]` 토글 버튼 추가.
   - 클릭 시 `POST /dashboard/lang?lang=en` 또는 `ko`로 쿠키 설정 후 페이지 갱신.

### 2.4 백그라운드 이벤트 알림 워커 (`internal/notify`)

1. 수신 이벤트:
   - `grove.events.order.created`: 신규 주문 접수 알림
   - `grove.events.order.cancelled`: 주문 취소 알림
   - `grove.events.inventory.low_stock`: 안전재고 미달 긴급 알림
   - `grove.events.finance.expense.approved`: 비용 전표 승인 알림
2. 디스패처:
   - `internal/notify/dispatcher.go`: 인메모리 링버퍼(Ring Buffer, 최근 100건)에 시스템 알림 적재.
   - 외부 웹훅 및 이메일 전송 인터페이스 추상화.

---

## 3. 구현 단계 (Step-by-Step Execution)

1. **Step 1: 다국어 i18n 엔진 및 사전 파일 (`internal/i18n`, `locales/`)**
   - `internal/i18n/bundle.go` 작성.
   - 공통 및 모듈별 `ko.json`, `en.json` 번역 사전 작성.
2. **Step 2: `module.Module` 인터페이스 확장 및 6개 모듈 구현**
   - `Permissions() []string`, `Locales() fs.FS` 메서드를 6개 모듈에 구현.
   - `internal/module/module.go` 및 `module_test.go` 갱신.
3. **Step 3: 세분화된 RBAC 권한 엔진 (`gateway/middleware/rbac.go`)**
   - 역할별 권한 매핑 테이블 구성 및 `RequirePermission` 미들웨어 작성.
   - REST API 및 대시보드 핸들러에 적용.
4. **Step 4: 알림 워커 (`internal/notify`)**
   - 이벤트 알림 버퍼 및 디스패처 작성.
5. **Step 5: 엔터프라이즈 UI GNB 다국어 토글 및 알림 패널 연동**
   - GNB 상단에 언어 토글 (`[KO] / [EN]`) 및 알림 피드 표시.
6. **Step 6: Hermetic Step 13 E2E 테스트 및 3단계 파이프라인 통과**
   - `internal/hermetic/harness.go`에 Step 13 추가.
   - `go build` -> `go test -race ./...` (100% PASS) -> Commit & Push.
