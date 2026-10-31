# 내장 다국어 지원 (i18n) 아키텍처 및 번역 가이드 (`INTERNATIONALIZATION_I18N.ko.md`)

> - **최초 작성일**: 2026-11-01
> - **모듈 경로**: `internal/i18n/`, `internal/module/locales/`
> - **상태**: 구현 완료 (Implemented & Hermetic Verified)
> - **참조 규칙**: Rule 11 (빌드리스 프론트엔드), Rule 36 (순수 정적 바이너리), Rule 37 (결정론적 설정 계층)

---

## 1. 개요 및 설계 철학

Grove는 글로벌 공급망과 다국적 사업장을 지원하기 위해 외부 번들러나 런타임 파일 시스템 종속성 없이 Go의 `//go:embed` 지시어를 활용한 100% 바이너리 내장 다국어(i18n: Internationalization) 엔진을 탑재하고 있습니다.

1. **외부 종속성 제로 바이너리 임베딩 (`//go:embed`)**:
   - `internal/i18n/locales/*.json` 및 각 모듈별 `locales/*.json` 사전 파일들이 컴파일 타임에 바이너리 내부 메모리로 완전 동결되어 단일 바이너리(`bin/grove`)만으로 완전한 다국어가 동작합니다.
2. **0-ms 인메모리 사전 룩업**:
   - 해시맵 기반의 빠른 조회로 템플릿 렌더링 핫패스에서 GC 오버헤드 없이 수십 나노초 단위로 번역 문자열을 치환합니다.
3. **쿠키 기반 언어 설정 및 지연 없는 세션 유지**:
   - 사용자가 대시보드 상단에서 한국어/영어를 토글하면 즉시 `grove_lang` 쿠키가 설정되며, htmx 파셜 렌더링 요청 시에도 자동으로 언어가 반영됩니다.
4. **결정론적 폴백 체인 (Fallback Hierarchy)**:
   - 요청 언어 (`grove_lang` 쿠키 또는 `Accept-Language` 헤더) -> 누락된 키는 기본 언어 (`ko` 한국어) -> 사전 전체 누락 시 원래의 키(Key) 문자열 그대로 출력.

---

## 2. i18n 아키텍처 및 디렉터리 구조

```text
internal/
├── i18n/
│   ├── i18n.go            # 번역 매니저, 쿠키 파서, 템플릿 FuncMap ("t")
│   ├── i18n_test.go       # 번역 및 폴백 단위 테스트
│   └── locales/
│       ├── ko.json        # 글로벌 코어 한국어 메시지
│       └── en.json        # 글로벌 코어 영어 메시지
└── module/
    └── locales/
        ├── ko.json        # 모듈 도메인 한국어 사전
        └── en.json        # 모듈 도메인 영어 사전
```

### 2.1. 번역 키 네임스페이스 규칙
모든 번역 키는 계층 구조의 온점(`.`) 표기법을 사용합니다:
- `nav.*`: 글로벌 네비게이션 (예: `nav.overview`, `nav.crm`, `nav.logistics`, `nav.finance`, `nav.hrm`)
- `status.*`: 공통 상태 레이블 (예: `status.active`, `status.pending`, `status.posted`)
- `action.*`: 사용자 조작 버튼 (예: `action.save`, `action.cancel`, `action.approve`, `action.restock`)
- `<domain>.*`: 특정 도메인 전용 라벨 (예: `crm.credit_limit`, `finance.coa`, `hrm.employee_number`)

---

## 3. 번역 사전 포맷 예시 (`locales/*.json`)

### 한국어 (`locales/ko.json`)
```json
{
  "nav.overview": "시스템 개요",
  "nav.crm": "고객 및 여신 (CRM)",
  "nav.logistics": "물류 및 재고",
  "nav.finance": "재무 및 회계",
  "nav.hrm": "인사 및 조직 (HRM)",
  "nav.events": "이벤트 및 DLQ",
  "action.create": "신규 등록",
  "action.restock": "재고 입고",
  "action.approve": "승인 처리",
  "status.active": "정상",
  "status.low_stock": "저재고 경보"
}
```

### 영어 (`locales/en.json`)
```json
{
  "nav.overview": "System Overview",
  "nav.crm": "CRM & Credit",
  "nav.logistics": "Logistics & Stock",
  "nav.finance": "Finance & Accounting",
  "nav.hrm": "HRM & Organization",
  "nav.events": "Events & DLQ",
  "action.create": "Create",
  "action.restock": "Restock",
  "action.approve": "Approve",
  "status.active": "Active",
  "status.low_stock": "Low Stock"
}
```

---

## 4. 프론트엔드 및 템플릿 사용법 (htmx + Go html/template)

Grove의 웹 템플릿 엔진(`gateway/web/templates/`)에는 `t` 커스텀 함수가 등록되어 있습니다.

### 4.1. 템플릿 내부에서 번역 호출
```html
<h2 class="text-xl font-bold">{{ t $.Lang "nav.logistics" }}</h2>

<button type="submit" class="btn btn-primary">
    {{ t $.Lang "action.restock" }}
</button>

<span class="badge {{ if .IsLowStock }}badge-warning{{ else }}badge-success{{ end }}">
    {{ if .IsLowStock }}
        {{ t $.Lang "status.low_stock" }}
    {{ else }}
        {{ t $.Lang "status.active" }}
    {{ end }}
</span>
```

### 4.2. 언어 전환 UI 구현
언어 전환 버튼은 htmx를 통해 비동기로 처리되며 전체 페이지 새로고침 없이 최적화됩니다:
```html
<div class="lang-switch">
    <button hx-post="/dashboard/lang?lang=ko" hx-target="body" class="btn-lang {{ if eq .Lang "ko" }}active{{ end }}">한국어</button>
    <button hx-post="/dashboard/lang?lang=en" hx-target="body" class="btn-lang {{ if eq .Lang "en" }}active{{ end }}">English</button>
</div>
```

---

## 5. 백엔드 Go 핸들러에서의 언어 감지

핸들러에서는 요청 컨텍스트(`*app.RequestContext`)로부터 언어를 즉시 판별합니다.

```go
func (h *DashboardHandler) GetViewLogistics(ctx context.Context, c *app.RequestContext) {
    lang := i18n.ResolveLang(c) // 1. grove_lang 쿠키 -> 2. Accept-Language -> 3. 기본값 "ko"
    
    data := map[string]interface{}{
        "Lang": lang,
        "Title": i18n.Translate(lang, "nav.logistics"),
        // ...
    }
    c.HTML(http.StatusOK, "view_logistics.html", data)
}
```

---

## 6. 신규 언어 추가 방법

새로운 언어(예: 일본어 `ja`)를 추가하는 절차:
1. `internal/i18n/locales/ja.json` 및 `internal/module/locales/ja.json` 파일을 생성합니다.
2. `internal/i18n/i18n.go`의 지원 언어 목록에 `"ja"`를 등록합니다.
3. 빌드 및 테스트를 수행하면 `//go:embed`에 의해 컴파일 타임에 즉시 바이너리에 번들링됩니다.
