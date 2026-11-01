# 구매 및 조달 모듈 구현 계획서 (`GROVE_PROCUREMENT_MODULE_PLAN.ko.md`)

> - **최초 작성일**: 2026-11-01
> - **모듈 명칭**: `procurement` (구매 및 조달, 3-Way Matching)
> - **상태**: 구현 중 (In Progress)
> - **참조 규칙**: Invariant 4 (IDL Protobuf SSOT), Invariant 6 (단일 go.mod 모노레포), Invariant 12 (밀폐형 테스트), Rule 16 (3단계 파이프라인), Rule 42 (플랜 영속화)

---

## 1. 개요 및 구현 목표

Grove 플랫폼의 7번째 자급자족 ERP 모듈로서 **구매 및 조달 (`procurement`)** 모듈을 클린룸 방식으로 구축합니다.
이를 통해 기존의 `inventory`(물류재고) 및 `finance`(재무회계)와 결합하여 **발주서(PO) ➔ 입고 검수(GR) ➔ 외상매입금(AP) 전표 기표의 3-Way Matching** 순환 고리를 완성합니다.

---

## 2. 세부 구현 컴포넌트

1. **Protobuf IDL 계약 (`idl/proto/procurement/v1/procurement.proto`)**:
   - `Vendor` (공급업체/거래처 마스터: code, name, contact_email, phone, payment_terms, status)
   - `PurchaseOrder` (발주서: po_number, vendor_id, total_amount, status [DRAFT, APPROVED, RECEIVED, CANCELLED])
   - `PurchaseOrderItem` (발주 품목: po_id, item_id, quantity, unit_price, subtotal)
   - `GoodsReceipt` (입고 전표: po_id, warehouse_id, received_quantity, journal_entry_id)
   - RPC: `CreateVendor`, `ListVendors`, `GetVendor`, `CreatePurchaseOrder`, `ListPurchaseOrders`, `GetPurchaseOrder`, `ApprovePurchaseOrder`, `ReceiveGoods`
2. **듀얼 RDBMS goose 마이그레이션**:
   - `internal/db/migrations/postgres/00010_procurement_master.sql`
   - `internal/db/migrations/mariadb/00010_procurement_master.sql`
   - Cross-Domain FK 배제 및 4대 감사 필드(`created_at`, `created_by`, `updated_at`, `updated_by`) 준수
3. **도메인 서비스 (`services/procurement/service.go`)**:
   - 공급사 등록 및 발주서 작성/승인
   - 입고 처리 시 `InventoryBridge.RestockItem` 호출 및 `BillingBridge.RecordVendorPayment` 또는 매입 전표 연계
4. **하이브리드 브릿지 및 모듈 라이프사이클 (`internal/module/`)**:
   - `internal/bridge/procurement_bridge.go`
   - `internal/module/module.go`에 `procurementModule` 등록
   - 권한: `procurement.read`, `procurement.order.create`, `procurement.order.approve`, `procurement.goods.receive`
5. **REST API 및 htmx 대시보드 연동**:
   - REST 엔드포인트: `/api/procurement/vendors`, `/api/procurement/orders`, `/api/procurement/orders/:id/approve`, `/api/procurement/orders/:id/receive`
   - 대시보드 뷰: `gateway/web/templates/view_procurement.html` (LNB `[07] Procurement & PO`)
   - 다국어 사전(`locales/ko.json`, `locales/en.json`)에 번역 키 추가
6. **밀폐형 테스트 하네스 검증 (`internal/hermetic/`)**:
   - `Step 14: Procurement Vendor Onboarding & PO Inbound 3-Way Matching` 추가
   - 무인프라 초고속 검증 (< 1ms 유지)
7. **3단계 파이프라인 통과 및 커밋**:
   - Build ➔ Hermetic Test & Race Test ➔ Conventional Commit

---

## 3. 실행 단계

- [ ] 단계 1: CLI 스캐폴딩 실행 (`./bin/grove new service procurement`)
- [ ] 단계 2: Protobuf IDL 정의 및 Kitex/gRPC 스텁 생성 (`grove idl gen`)
- [ ] 단계 3: 듀얼 RDBMS goose 마이그레이션(00010) 작성 및 검증
- [ ] 단계 4: 레포지토리 인터페이스 및 서비스 비즈니스 로직 작성
- [ ] 단계 5: 하이브리드 브릿지 및 `module.Module` 라이프사이클 등록
- [ ] 단계 6: Gateway REST API 및 htmx 대시보드 UI 연동
- [ ] 단계 7: Hermetic 하네스 Step 14 추가 및 전체 14단계 1ms 검증
- [ ] 단계 8: 3단계 파이프라인 검증 및 Git 커밋
