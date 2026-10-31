# Grove x iota-sdk 장점 통합 설계안

> 상태: 제안 (Proposed). 근거: iota-sdk는 웹 검색 요약 기반이므로 구현 전 소스 직접 검토 필요.

## 1. 목표

- Grove 유지: 하이브리드 브릿지, Kitex/NATS/Outbox, 고성능 스택, 운영 뼈대, hermetic 테스트.
- iota-sdk 흡수: DDD 모듈 경계, 모듈 단위 활성화, 타입 안전 템플릿, 모듈별 다국어.
- 비목표: iota-sdk 코드 직접 포크(라이선스/ORM/단일 앱 구조 차이). 패턴만 차용한다.

## 2. 핵심 아이디어: 모듈 = 배포 단위 중립적 경계

iota-sdk의 `modules/{module}`를 Grove의 서비스 경계와 일치시킨다.
모듈은 항상 같은 구조를 가지며, 배포 시 모놀리스에 합치거나 독립 서비스로 분리한다.

```text
modules/{module}/
├── domain/            # 애그리게이트, 도메인 이벤트, Repository 인터페이스 (순수 Go)
├── app/               # 유스케이스 서비스 (context 제1인자, 브릿지 인터페이스 노출)
├── infra/
│   ├── repo/          # sqlc 구현 (postgres, mariadb)
│   ├── migrations/    # goose (//go:embed, 모듈별 소유)
│   └── events/        # Outbox 발행/구독
├── rpc/               # protobuf 계약 + Kitex 어댑터 (모듈 간 호출 전용 경계)
├── web/
│   ├── handlers/      # Hertz 핸들러
│   ├── views/         # templ 컴포넌트 (+ htmx)
│   └── locales/       # en.json, ko.json
└── module.go          # Module 인터페이스 구현 (등록 진입점)
```

## 3. 모듈 계약 (Open-Closed)

```go
type Module interface {
    Name() string
    Migrations() fs.FS                 // 모듈 소유 DDL
    Register(r *bridge.Registry)       // 브릿지에 서비스 등록
    Routes(h *server.Hertz)            // REST/웹 라우트
    Subscribe(s event.Subscriber)      // NATS 구독
    Locales() fs.FS
}
```

- `grove run --modules=product,inventory,order,billing` 로 모놀리스에서 활성 모듈 선택.
- `grove run --mode=microservice --service=order` 는 단일 모듈만 로드.
- 모듈 간 호출은 반드시 `bridge` 인터페이스 경유. 다른 모듈의 domain/infra 직접 import 금지.
- 경계 위반은 `go vet` 계열 import 검사(CI)로 강제한다.

## 4. 영역별 결정

| 영역 | 결정 | 이유 |
|---|---|---|
| 영속화 | sqlc 유지, ORM 도입 안 함 | Rule 2, 성능 |
| 마이그레이션 | 모듈별 디렉터리, 모듈 이름 prefix로 goose 버전 관리 | 모듈 독립 배포 |
| UI | `templ` 도입을 파일럿(1개 모듈) 후 결정. 결과가 좋으면 Rule 11 개정 | Rule 11(html/template)과 충돌, 빌드리스 훼손 최소화 필요 |
| 다국어 | 모듈별 locales + 공통 번역 헬퍼 | 저비용, 충돌 없음 |
| 권한(RBAC) | 모듈이 권한 키를 선언, Gateway가 JWT 클레임과 대조 | 모듈 활성화와 일치 |
| 이벤트 | 모듈 간 비동기 통신은 Outbox + JetStream만 허용 | 분리 시 코드 변경 최소화 |
| API | REST/OpenAPI 유지. GraphQL은 도입하지 않음(YAGNI) | 범위 통제 |

## 5. 리스크

- 구조 이동량이 큼: 기존 `services/*`를 `modules/*`로 재배치해야 한다. 점진 이행 필수.
- `templ` 도입 시 코드 생성 단계가 생겨 Rule 11(빌드리스)과 충돌한다. 파일럿에서 판단한다.
- 모듈 경계를 과하게 쪼개면 Grove의 KISS 원칙과 충돌한다. 모듈은 현 6개 서비스 범위로 시작.
- iota-sdk 세부 구현은 미검증이므로 차용 범위는 소스 검토 후 확정한다.

## 6. 단계별 계획

1. 조사: iota-sdk 클론, 모듈 구조/권한/로케일/템플릿 방식 정리 (코드 변경 없음).
2. `Module` 인터페이스와 `bridge.Registry` 확장, `internal/hermetic`에 모듈 로딩 시나리오 추가.
3. 파일럿: `customer` 모듈을 새 구조로 이전 (가장 의존이 적음). hermetic 테스트 통과 확인.
4. 모듈별 goose 마이그레이션, 모듈별 locales 적용.
5. `product`, `inventory`, `order`, `billing` 순차 이전. 각 단계마다 build, race test, commit.
6. `templ` 파일럿 결과 평가 후 GEMINI.md Rule 11 개정 여부 결정.
7. import 경계 검사 CI 추가, `grove new module <name>` 스캐폴드 갱신.

## 7. 성공 기준

- `go test -v -race ./...` 전체 통과, hermetic E2E 지연 현행 수준 유지.
- 동일 코드로 `--modules=...` 모놀리스와 단일 모듈 마이크로서비스 모두 기동.
- 새 모듈 추가 시 코어(`bridge`, `gateway`) 수정 0건.
