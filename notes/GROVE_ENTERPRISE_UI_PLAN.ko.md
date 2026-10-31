# Grove ERP 엔터프라이즈 UI 프레임워크 & 네비게이션 개편 설계서
> - **최초 작성일**: 2026-11-01
> - **상위 계획**: [`TODO.md`](../TODO.md) (항목 2.3.1), [`notes/GROVE_MODULES_PLAN.ko.md`](GROVE_MODULES_PLAN.ko.md)
> - **원칙**: 빌드리스 순수 HTML5/CSS + htmx, CSS 변수(시맨틱 디자인 토큰) 기반 테마 확장성, 0ms 무번들러

---

## 1. 개편 배경 및 목표

1. **단일 수직 타일 나열의 한계**:
   - Phase 1(`crm`), Phase 2(`warehouse`), Phase 3(`finance`) 도메인이 지속 확장됨에 따라 단일 페이지에 10개 이상의 타일 패널이 세로로 늘어서 있어 스크롤 피로도와 시각적 혼잡도가 증가함.
2. **엔터프라이즈 Shell 구조 확립**:
   - 상단 **GNB (Global Navigation Bar)**: 글로벌 헤더, 시스템 상태 배지, 다크/라이트 테마 토글, 계정/로그인 모달
   - 좌측 **LNB (Local Navigation Bar / Sidebar)**: 도메인별 5대 핵심 탭
     - 📊 `Overview` (종합 관제 대시보드)
     - 👥 `CRM & B2B` (거래처 마스터 & 여신 한도 관리)
     - 📦 `Logistics & Warehouse` (다중 창고, 재고 수불, 안전재고 경보)
     - 💰 `Finance & Ledger` (계정과목표, AR 수금, AP 지급, 비용 전표 & WORM 분개장)
     - ⚡ `Event Streams & DLQ` (NATS JetStream 및 Dead Letter Queue)
   - 중앙 **`#workspace`**: htmx 부분 DOM 스왑(`hx-get`, `hx-target="#workspace"`, `hx-push-url="true"`)으로 전체 페이지 새로고침 없는 초고속 업무 화면 전환.

---

## 2. CSS 변수(시맨틱 디자인 토큰) 기반 테마 아키텍처

컴포넌트 내부에 색상 코드를 하드코딩하지 않고, CSS 시맨틱 변수를 참조하도록 통일:

```css
:root, [data-theme="dark"] {
  --bg-primary: #090d16;
  --bg-surface: #111827;
  --bg-surface-elevated: #1f2937;
  --bg-hover: #374151;
  --border-color: #1f2937;
  --border-subtle: #374151;
  --text-main: #f9fafb;
  --text-muted: #9ca3af;
  --text-faint: #6b7280;
  --primary: #3b82f6;
  --primary-hover: #2563eb;
  --success: #10b981;
  --warning: #f59e0b;
  --danger: #ef4444;
  --accent: #8b5cf6;
}

[data-theme="light"] {
  --bg-primary: #f3f4f6;
  --bg-surface: #ffffff;
  --bg-surface-elevated: #f9fafb;
  --bg-hover: #e5e7eb;
  --border-color: #e5e7eb;
  --border-subtle: #d1d5db;
  --text-main: #111827;
  --text-muted: #4b5563;
  --text-faint: #9ca3af;
  --primary: #2563eb;
  --primary-hover: #1d4ed8;
  --success: #059669;
  --warning: #d97706;
  --danger: #dc2626;
  --accent: #7c3aed;
}
```

- 테마 토글은 `html[data-theme]` 속성을 전환하는 초경량 인라인 스크립트로 동작하며, `localStorage`에 자동 영속화됩니다.

---

## 3. 라우팅 및 템플릿 아키텍처

- **Full Page Shell (`/dashboard` or `/`)**:
  - `layout.html` (GNB + LNB + 초기 `#workspace` 로드)
- **Partial Endpoints (htmx Target: `#workspace`)**:
  - `GET /dashboard/view/overview`: 종합 KPI, 주문 현황, 라이브 차트/지표
  - `GET /dashboard/view/crm`: 거래처 목록, 여신 한도 등록/조회
  - `GET /dashboard/view/inventory`: 다중 창고 마스터, 안전재고 경보 배지, 보충 발주
  - `GET /dashboard/view/finance`: 계정과목표(COA), AR 수금, AP 지급, 비용 전표 승인
  - `GET /dashboard/view/events`: NATS 이벤트 스트림 & DLQ 테이블 및 원클릭 재시도

---

## 4. 검증 파이프라인

1. **단위 및 통합 테스트**: `go test -v -race ./...` (전체 패키지 100% PASS)
2. **Hermetic 검증**: `./bin/grove test --hermetic` (< 1ms)
3. **Live 데몬 브라우저 검증**: `http://localhost:8088/dashboard` 5대 탭 전환 및 다크/라이트 테마 토글 실시간 검증
