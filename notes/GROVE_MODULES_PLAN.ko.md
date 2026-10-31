# Grove Modules Plan: ERP 도메인 모듈 확장 및 재작성 계획

> **상위 아키텍처 문서**: [`notes/GROVE_MODULE_ARCHITECTURE_PLAN.ko.md`](file:///Users/maro/Projects/Grove/notes/GROVE_MODULE_ARCHITECTURE_PLAN.ko.md)  
> **추진 방식**: 경우 A — 도메인 개념·필드 구성·검증 규칙만 참고하여 Grove 네이티브 스택(`Protobuf + Kitex + sqlc + htmx`)으로 100% 클린룸 재작성  
> **예우 고지**: [`THIRD_PARTY_NOTICES.md`](file:///Users/maro/Projects/Grove/THIRD_PARTY_NOTICES.md) ("Inspired by domain patterns from iota-sdk")

---

## 1. 기본 원칙 (Clean-Room Re-implementation Policy)

1. **소스 코드 복사 배제, 도메인 지식만 흡수 (경우 A)**
   - 외부 레퍼런스(`iota-sdk`)의 Go 소스 파일, ORM 매퍼, `templ` 뷰 코드를 복사하지 않는다.
   - 오직 **"어떤 엔터티와 필드가 필요한가"**, **"어떤 상태 전이와 비즈니스 검증 규칙이 있는가"**라는 도메인 개념만 참고하여 Grove 고유의 아키텍처로 처음부터 새로 작성한다.
   - 저작권법상 아이디어·도메인 규칙·테이블 컬럼 구성은 보호 대상이 아니므로 법적 라이선스 종속이 발생하지 않으며, 오픈소스 생태계 예우 차원에서 [`THIRD_PARTY_NOTICES.md`](file:///Users/maro/Projects/Grove/THIRD_PARTY_NOTICES.md)에 영감 출처만 한 줄 명시한다.
2. **Grove 6대 모듈 경계 규율 엄수**
   - 모듈 간 호출은 오직 `bridge.BridgeRegistry` 인터페이스로만 수행한다 (타 모듈 패키지 직접 `import` 금지).
   - DB 테이블 간 교차 도메인 물리적 외래키(Cross-Domain FK)를 두지 않고 단조 증가 ULID 논리 ID로만 연결한다.
   - 모든 모듈은 `internal/module.Module` 인터페이스를 구현하여 **한 기계(0ms 모놀리스)**와 **다른 기계(Kitex RPC 마이크로서비스)** 양쪽에서 소스 수정 없이 동작해야 한다.

---

## 2. 모듈 1개당 표준 재작성 6단계 파이프라인

각 모듈을 재작성할 때는 항상 아래 6단계를 순서대로 밟아 무결성을 보장한다.

```text
[Step 1] IDL 계약 정의       idl/proto/{module}/v1/{module}.proto 작성 및 `grove idl gen`
   ↓
[Step 2] Hermetic 인메모리   internal/db 인터페이스 + internal/hermetic 인메모리 구현체 작성 (~0.5ms 테스트 먼저 통과)
   ↓
[Step 3] 도메인 서비스 구현  services/{module}/service.go (ULID, Sonic, Rueidis L1 CSC, Outbox 결합)
   ↓
[Step 4] 듀얼 RDBMS 영속화   goose 마이그레이션(Postgres/MariaDB, Cross-FK 없음) + sqlc 쿼리 생성
   ↓
[Step 5] Module & Bridge     internal/bridge 및 internal/module/{module} 등록 (StartWorkers, RunRPCServer)
   ↓
[Step 6] UI & API 연동       gateway/handler + htmx 파셜 템플릿 + OpenAPI 3.0 Swagger 명세 등록
```

---

## 3. 단계별 재작성 대상 모듈 로드맵 (5 Phases)

의존성이 낮고 현재 Grove의 핵심 수직 슬라이스(`product` ➔ `inventory` ➔ `order` ➔ `billing`)와 시너지가 큰 순서대로 단계적으로 재작성한다.

### Phase 1: `crm` & `b2b` 모듈 (거래처·파트너·여신 한도 관리) — **[1순위]**
현재 스캐폴딩만 되어 있는 [`services/customer`](file:///Users/maro/Projects/Grove/services/customer/service.go)를 실전 엔터프라이즈 CRM/B2B 모듈로 고도화한다.
- **참고할 도메인 개념**:
  - 고객/거래처 프로필(`Customer`/`Partner`): 사업자번호(Tax ID), 등급(Tier), 연락처, 담당자, 상태(`ACTIVE`, `SUSPENDED`)
  - B2B 여신 관리(`Credit Control`): 여신 한도(`credit_limit`), 현재 미수금 잔액(`outstanding_balance`), 결제 조건(Net 30/60)
  - 영업 파이프라인 기초: 리드(Lead) ➔ 딜(Deal/Opportunity) 상태 전이 및 고객 상호작용 이력
- **Grove 고유 결합**:
  - 주문 생성(`OrderHandler.CreateOrder`) 시 `CustomerBridge`를 통해 `outstanding_balance + order_amount <= credit_limit` 여부를 0ms(또는 RPC)로 검증하고 초과 시 `400 Credit Limit Exceeded` 반환.
  - 청구서 발행/취소 이벤트와 연동하여 거래처 미수금 잔액 자동 증감.

### Phase 2: `warehouse` 모듈 (다중 창고·로케이션·수불 고도화) — **[2순위]**
현재 단일 품목 수량만 관리하는 [`services/inventory`](file:///Users/maro/Projects/Grove/services/inventory/service.go)를 창고·로케이션 및 안전재고 체계로 확장한다.
- **참고할 도메인 개념**:
  - 창고(`Warehouse`) 및 로케이션/빈(`Location`/`Bin`) 계층 구조
  - 입고(`Goods Receipt`), 출고(`Goods Issue`), 창고 간 재고 이동(`Stock Transfer`), 실사 조정(`Inventory Adjustment`)
  - 품목별 안전재고 임계치(`safety_stock_threshold`) 및 재발주점(Reorder Point)
- **Grove 고유 결합**:
  - 가용 재고가 `safety_stock_threshold` 미만으로 떨어질 때 Outbox를 통해 `inventory.low_stock` NATS 이벤트 발행.
  - 웹 대시보드 `[INV.04]` 패널에 `[WARNING: REORDER NEEDED]` 실시간 배지 및 원클릭 보충 입고(`POST /api/inventory/:id/restock`) 연동.

### Phase 3: `finance` 모듈 (계정과목·지급/수금·비용 정산) — **[3순위]**
현재 불변(WORM) 복식부기 원장과 송장을 담당하는 [`services/billing`](file:///Users/maro/Projects/Grove/services/billing/service.go) 위에 재무 운영 기능을 얹는다.
- **참고할 도메인 개념**:
  - 표준 계정과목표(`Chart of Accounts`, 자산/부채/자본/수익/비용 분류 코드)
  - 매출채권 수금(`Payment Receipt` / AR) 및 매입채무 지급(`Vendor Payment` / AP)
  - 비용 전표(`Expense Claim`) 신청·승인 및 현금흐름(Cash Flow) 집계
- **Grove 고유 결합**:
  - 모든 수금·지급·비용 승인 시 기존 `ValidateJournalEntry` 대차평형 검증기와 WORM 트리거를 그대로 통과하여 복식부기 분개(`journal_entries`, `journal_lines`)로 자동 기표.

### Phase 4: `hrm` 모듈 (조직·부서·사원 마스터) — **[4순위]**
ERP 내 모든 감사 추적(`created_by`, `updated_by`)과 승인권자 매핑의 기준이 되는 인사·조직 기초 모듈을 신규 작성한다.
- **참고할 도메인 개념**:
  - 부서(`Department`) 계층 구조 및 직급/직책(`Position`)
  - 사원(`Employee`) 마스터, 입사/퇴사 상태, 소속 부서 배정
  - 근태/휴가(`Leave/Attendance`) 및 급여 정산용 기초 원장 연동
- **Grove 고유 결합**:
  - PocketBase 격리 IdP(Rule 1) 원칙을 준수하여, 로그인 인증 계정(`user_id`)과 비즈니스 사원 엔터티(`emp_id`)를 논리 ID로 매핑하고 Rueidis L1 CSC로 사원 프로필을 0ms 캐싱.

### Phase 5: `core` 공통 모듈 기능 (선언형 RBAC 권한 & 모듈별 다국어 `locales`) — **[5순위]**
모든 도메인 모듈이 공통으로 사용하는 플랫폼 기능을 모듈 인터페이스에 통합한다.
- **참고할 도메인 개념**:
  - 모듈별 세분화된 권한 키 선언(예: `order.create`, `order.cancel`, `finance.journal.reverse`) 및 역할(Role) 매핑
  - 모듈별 다국어 사전(`locales/ko.json`, `locales/en.json`)을 통한 UI 라벨 및 에러 메시지 다국어화
  - 시스템 감사 로그(Audit Log) 조회 뷰
- **Grove 고유 결합**:
  - `module.Module` 인터페이스에 `Permissions() []string` 및 `Locales() fs.FS`(`//go:embed`)를 추가하여 단일 바이너리 빌드리스 철학(Rule 11)을 유지한 채 모듈별 권한·다국어를 자동 수집.

---

## 4. 완료 기준 (Definition of Done)

각 모듈 Phase가 완료되었다고 판정하려면 다음 4가지를 모두 만족해야 한다:
1. `grove test --hermetic`에 해당 모듈의 E2E 불변식 시나리오가 추가되고 전체 실행 시간이 2ms 이내일 것.
2. PostgreSQL과 MariaDB 양쪽에서 마이그레이션 및 `sqlc` 쿼리가 100% 동일하게 동작할 것.
3. `--mode=monolith`와 `--mode=microservice --service=<module>` 양쪽에서 코드 수정 없이 구동될 것.
4. `go build` 및 `go test -v -race ./...`가 데이터 레이스 0건으로 통과할 것.

