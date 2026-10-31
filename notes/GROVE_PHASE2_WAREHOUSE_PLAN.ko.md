# Grove ERP 도메인 확장 — Phase 2: `warehouse` 모듈 상세 설계서
> - **최초 작성일**: 2026-11-01
> - **상위 계획**: [`notes/GROVE_MODULES_PLAN.ko.md`](notes/GROVE_MODULES_PLAN.ko.md), [`TODO.md`](TODO.md) (항목 2.2)
> - **목표**: 단일 수량 중심 재고(`services/inventory`)를 창고(`Warehouse`) 마스터, 품목별 안전재고 임계치(`safety_stock_threshold`), 수불 원장(입고·출고·이동), 원클릭 보충 입고(`Restock`), 대시보드 `[WARNING: REORDER NEEDED]` 실시간 경보 체계로 확장

---

## 1. 아키텍처 및 도메인 모델

### 1.1 도메인 엔티티
1. **Warehouse (창고 마스터)**
   - `ID`: ULID (`wh_...`)
   - `Code`: 비즈니스 고유 코드 (예: `WH-SEOUL-01`, `WH-BUSAN-01`)
   - `Name`: 창고명 (예: "서울 중앙 물류센터")
   - `Location`: 소재지/주소
   - `Status`: `ACTIVE` / `INACTIVE`
   - 감사 추적: `created_at`, `created_by`, `updated_at`, `updated_by`

2. **Inventory (재고 엔티티 확장)**
   - `ItemID`: 품목 ID (기존 유지)
   - `WarehouseID`: 창고 ID (`wh_default` 기본값)
   - `Quantity`: 총 실물 수량
   - `ReservedQuantity`: 주문 예약 수량
   - `AvailableQuantity`: 가용 수량 (`Quantity - ReservedQuantity`)
   - `SafetyStockThreshold`: 안전재고 임계치 (기본값: 10). 가용 수량이 이 값 이하로 내려가면 즉시 경보
   - `IsLowStock`: 가용 수량 <= 안전재고 여부

3. **InventoryTransaction (수불 원장 세분화)**
   - `Type`: `INBOUND`(입고/보충), `OUTBOUND`(출고/납품), `RESERVE`(예약), `RELEASE`(예약해제), `TRANSFER`(창고간 이동), `ADJUSTMENT`(실사조정)
   - `WarehouseID`: 발생 창고
   - `ReferenceID`: 주문번호(`ord_...`) 또는 송장번호 또는 입고전표번호

---

## 2. 모듈간 결합 및 이벤트 스트리밍

1. **원클릭 보충 입고 (`Restock`)**:
   - `POST /api/inventory/:id/restock` 및 `POST /dashboard/inventory/:id/restock`
   - 지정 수량만큼 재고를 즉시 충전하고 `INBOUND` 수불 기록을 남김
2. **저재고 실시간 경보 (`inventory.low_stock`)**:
   - 주문 확정 및 출고 차감(`DeductStock`) 시 `AvailableQuantity <= SafetyStockThreshold`가 감지되면 Outbox를 통해 NATS 이벤트 `grove.events.inventory.low_stock` 자동 발행
3. **대시보드 [INV.04] 시각화**:
   - 가용 수량이 안전재고 이하인 품목에 `[WARNING: REORDER NEEDED]` 적색 배지 점등
   - 테이블 행 내 `[+50 보충]` 원클릭 htmx 버튼 배치

---

## 3. 단계별 실행 계획

1. **Step 1: IDL 계약 확장 (`idl/proto/inventory/v1/inventory.proto`)**
   - `Warehouse` 메시지 및 RPC (`ListWarehouses`, `CreateWarehouse`)
   - `Inventory` 메시지에 `safety_stock_threshold`, `warehouse_id`, `is_low_stock` 추가
   - `RestockRequest/Response`, `TransferStockRequest/Response` RPC 정의
   - `./bin/grove idl gen` 실행으로 Kitex/gRPC 스텁 생성

2. **Step 2: Dual RDBMS 스키마 & sqlc 파이프라인**
   - `00007_warehouses_and_safety_stock.sql` (PostgreSQL/LionSQL & MariaDB/MySQL)
   - `warehouses.sql` 쿼리 작성 및 `sqlc generate`
   - `internal/db/domain.go` & `internal/db/repository.go` 인터페이스 확장
   - `internal/db/repo_postgres.go`, `internal/db/repo_mariadb.go`, `internal/hermetic/registry.go` 구현

3. **Step 3: 도메인 서비스 확장 (`services/inventory`)**
   - `Restock`, `TransferStock`, `ListWarehouses`, `CreateWarehouse` 구현
   - `DeductStock` 시 안전재고 도달 검사 및 `low_stock` Outbox 이벤트 발행 로직 연동
   - 단위 테스트 강화 (`services/inventory/service_test.go`)

4. **Step 4: Hybrid Bridge & 모듈 생명주기**
   - `internal/bridge/bridge.go`: `InventoryBridge` 메서드 추가
   - `internal/module/module.go`: `inventoryModule` 라우트 등록 (`/api/inventory/:id/restock`, `/api/warehouses`)

5. **Step 5: Web Dashboard 연동**
   - `gateway/web/templates/index.html` & `partials.html`의 `[INV.04]` 패널 개선
   - 안전재고 임계치 및 `[WARNING: REORDER NEEDED]` 배지, 원클릭 Restock 폼 연동

6. **Step 6: Hermetic E2E 테스트 통합 (`internal/hermetic/harness.go`)**
   - 안전재고 임계치 설정 ➔ 주문 출고로 인한 저재고 경보 감지 ➔ 원클릭 Restock 보충 입고 ➔ 정상 수량 복귀 E2E 검증 (< 1ms)

7. **Step 7: 3단계 파이프라인 검증 및 동기화**
   - Build ➔ Hermetic & Race Test ➔ Commit & Push
   - `TODO.md` (항목 2.2), `CHANGELOG.md` 갱신
