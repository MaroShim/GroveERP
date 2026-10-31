# Grove v1.0 Target State: 완성 시점의 기대 결과 및 플랫폼 위상

> **연관 문서**:
> - [`notes/GROVE_MODULE_ARCHITECTURE_PLAN.ko.md`](file:///Users/maro/Projects/Grove/notes/GROVE_MODULE_ARCHITECTURE_PLAN.ko.md) (자급자족 모듈 & 한 기계/다른 기계 무수정 전환 설계)
> - [`notes/GROVE_MODULES_PLAN.ko.md`](file:///Users/maro/Projects/Grove/notes/GROVE_MODULES_PLAN.ko.md) (5대 ERP 도메인 모듈 클린룸 재작성 계획)
> - [`TODO.md`](file:///Users/maro/Projects/Grove/TODO.md) (실행 우선순위 백로그)

---

## 1. 개요: v1.0 완성 시점의 한 줄 정의

[`TODO.md`](file:///Users/maro/Projects/Grove/TODO.md)의 Priority 1 ~ 3 로드맵을 모두 구현했을 때 Grove v1.0은 단순한 데모나 PoC를 넘어, **"상용 중견·대기업에도 즉시 투입 가능한 풀스택 모듈형 ERP 코어 엔진이자, 초고성능 분산 트랜잭션 플랫폼"**이 된다.

---

## 2. 비즈니스 기능 측면: "돈·물건·사람의 흐름이 하나로 이어진 완전체 코어 ERP"

단편적인 주문-재고 예제가 아니라, 실제 기업이 영업을 하고 물건을 입출고·배송하며 대금을 수금·지급하고 회계 장부를 마감하는 **End-to-End 밸류체인 전체**가 빈틈없이 맞물려 돌아간다.

1. **영업·거래처 (`CRM` & `B2B` 모듈)**
   - 영업 리드(Lead) 발굴부터 딜(Deal) 성사, 거래처 등급(Tier) 및 결제 조건 관리가 이루어진다.
   - **실시간 여신 한도(`credit_limit`) 통제**: 거래처별 미수금 잔액(`outstanding_balance`)이 실시간으로 추적되며, 주문 접수 시 한도를 초과하면 0ms(또는 RPC) 검증을 통해 자동으로 거절(`400 Credit Limit Exceeded`)된다.
2. **물류·창고 (`Product` & `Warehouse` 모듈)**
   - 단일 품목 수량이 아니라 **다중 창고(Warehouse) 및 로케이션/빈(Location/Bin) 단위 재고**와 입고(`Goods Receipt`), 출고(`Goods Issue`), 창고 간 이동(`Stock Transfer`), 실사 조정(`Adjustment`) 수불 원장이 관리된다.
   - **안전재고 경보 및 자동 보충**: 가용 재고가 품목별 안전재고 임계치(`safety_stock_threshold`) 미만으로 내려가면 즉시 Outbox ➔ NATS `inventory.low_stock` 이벤트가 발행되고, 대시보드 경고 배지 및 원클릭 보충 입고가 동작한다.
3. **주문·청구·재무회계 (`Order`, `Billing`, `Finance` 모듈)**
   - 주문 ➔ 청구서(Invoice) ➔ 매출채권 수금(AR) ➔ 매입채무 지급(AP) ➔ 사원 비용 정산(Expense Claim)에 이르는 모든 금전 거래가 **표준 계정과목표(Chart of Accounts)** 기준으로 기표된다.
   - **절대적 불변(WORM) 복식부기 원장**: 모든 전표는 차변·대변 대차평형(`ValidateJournalEntry`)을 통과해야만 기록되며, DB 트리거 레벨에서 수정·삭제가 영구 차단된다. 주문 취소나 환불 시에는 분산 Saga 보상을 통해 재고 원복(`RestoreStock`)과 회계 반대분개(`CreateReversal`)가 오차 없이 실행된다.
4. **인사·공통 플랫폼 (`HRM` & `Core` 모듈)**
   - 부서(Department)·직책(Position)·사원(Employee) 마스터와 근태 기초가 관리되며, 모든 비즈니스 레코드의 감사 추적(`created_by`, `updated_by`) 및 승인권자 기준이 된다.
   - 모듈별 선언형 세분화 권한(RBAC, 예: `order.create`, `finance.journal.reverse`), 한국어/영어 등 다국어(`locales`), 비동기 이메일/웹훅 알림 워커가 기본 탑재된다.

---

## 3. 기술·성능 측면: "기존 ERP가 흉내 낼 수 없는 반응 속도와 정합성"

Python(Odoo), Java(Spring), 혹은 무거운 ORM 기반의 일반 웹 애플리케이션으로 구축된 ERP와는 체감 반응 속도와 처리 용량 자체가 다른 영역에 도달한다.

| 지표 영역 | Grove v1.0 도달 수준 | 핵심 기반 기술 |
|---|---|---|
| **핫키 조회 지연시간** | **~100ns (0ms 인메모리)** | Rueidis L1 Client-Side Caching(CSC) + RESP3 무효화 + `singleflight` |
| **단일 트랜잭션 정합성** | **유실 0건 / 중복 차감 0건** | 단일 DB 트랜잭션 `CreateWithOutbox` + `FOR UPDATE SKIP LOCKED` + 멱등 차감 + 3단계 DLQ 자가 치유 |
| **처리량 (Throughput)** | **단일 노드 수천 TPS / 수평 확장** | Hertz/Kitex Netpoll + Sonic SIMD JSON + `sqlc` Zero-ORM + Read Replica 라운드로빈 |
| **전체 E2E 무결성 검증** | **1 ~ 2ms 이내 (Zero-Docker)** | `grove test --hermetic` 인메모리 하네스 (전 모듈 비즈니스 불변식 즉시 검증) |
| **스토리지 이식성** | **PostgreSQL 16 & MariaDB 11 듀얼** | 재컴파일 없이 `DB_DRIVER` 환경변수 하나로 완벽 전환 |

---

## 4. 배포 및 운영 측면: "단일 바이너리 하나로 소상공인부터 대기업 클러스터까지 대응"

결과물인 **`bin/grove` 단일 정적 바이너리 하나**로 고객사 규모와 트래픽 상황에 맞춰 3가지 운영 형태를 코드 수정 없이 즉시 전환한다.

1. **소규모 기업 / 온프레미스 단독 서버 (`Monolith Mode`)**
   - `./bin/grove run --mode=monolith` 명령 한 줄로 단일 VM이나 사내 미니 서버 1대에서 전사 ERP가 0ms 인메모리 호출로 가볍게 구동된다. Node.js나 프론트엔드 빌드 서버도 필요 없다.
2. **고객사 맞춤형 플러그인 구성 (`Selective Modules`)**
   - 인사나 복잡한 재무가 필요 없는 물류 전문 고객사에는 `--modules=product,warehouse,order` 플래그만으로 필요한 모듈만 활성화하여 배포한다.
3. **대규모 엔터프라이즈 / 트래픽 폭주 대응 (`Microservice Mode`)**
   - 주문이나 창고 수불에만 부하가 집중될 때, **소스 코드를 단 한 줄도 고치지 않고** `--mode=microservice --service=order`, `--service=warehouse`로 해당 모듈만 다른 기계들로 분리해 독립적으로 스케일아웃한다.

---

## 5. v1.0 이후에 남는 영역 (Where v1.0 Stands)

이 로드맵이 완수되면 **"엔터프라이즈 코어 ERP 플랫폼 v1.0"**으로서는 아키텍처와 핵심 도메인 모두 완성 상태에 도달한다.

이후 SAP, Oracle, Odoo 같은 수십 년 된 상용 패키지와 비교했을 때 남는 과제는 코어 아키텍처가 아니라 **'업종별·국가별 버티컬 확장(Verticals)'**뿐이다:
- 제조업 특화 BOM / 생산공정 관리(MRP / MES)
- 국가별 세법, 전자세금계산서(국세청 EDI), 은행 펌뱅킹 API 연동
- 4대보험·원천징수 등 복잡한 급여 세율 계산기
- PDF 전표 출력기 및 대량 엑셀(CSV/XLSX) 임포트·익스포트 도구

그러나 이미 **`grove new service <name>` 스캐폴더와 자급자족 `Module` 아키텍처**가 확립되어 있으므로, 이러한 버티컬 기능들은 코어 엔진을 전혀 건드리지 않고 독립 모듈로 안전하게 추가해 나갈 수 있다.

