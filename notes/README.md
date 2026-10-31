# Grove Engineering Notes & Context Handover (`notes/`)

이 디렉토리는 다른 개발 환경(다른 머신, 새 세션)으로 이동했을 때, 새로운 AI 에이전트나 동료 엔지니어가 **소스코드와 공식 문서(`doc/`)만으로는 파악하기 힘든 개발 이면의 맥락, 수많은 시행착오 끝에 기각된 대안(Negative Knowledge), 실전 주의사항(Pitfalls), 사용자의 고유한 엔지니어링 철학**을 즉시 동기화받을 수 있도록 정리한 영속적 지식 베이스(Shared Brain & Handover Notes)입니다.

---

## 문서 색인 (Index)

1. **[`ENGINEERING_CONTEXT.md`](ENGINEERING_CONTEXT.md)**
   - **핵심 아키텍처 불변식(Core Invariants)**: 왜 이 방식을 택했고 무엇을 의도적으로 배제(Spec-Out)했는가 (멀티콜 단일 바이너리, 하이브리드 브릿지, 단일 go.mod, CloudWeGo 스택, Dual SSOT, 단조 증가 ULID)
   - **기각된 대안들의 뼈아픈 교훈(Negative Knowledge)**: `MS2`의 다중 바이너리 분리 실패, MsgPack 캐시 실험과 Sonic JSON 복귀, Go Fiber prefork 및 gRPC Connect의 한계

   - **사용자의 엔지니어링 철학 및 협업 규약**: 3단계 검증 파이프라인(Build ➔ Test `-race` ➔ Commit), 장식용 이모지 배제(Rule 19), KISS & YAGNI

2. **[`PITFALLS_AND_TRICKS.md`](PITFALLS_AND_TRICKS.md)**
   - **코드베이스 내 암초 지도(Landmines & Fragile Spots)**: 섣불리 건드리면 깨지기 쉬운 미묘한 포인트들
   - **샌드박스 네트워크 격리 이슈**: 테스트 환경에서의 로컬 루프백 소켓/TCP 다이얼 주의사항 및 `t.Skipf` 처리
   - **Protobuf IDL SSOT 규칙**: `kitex_gen` 수동 수정 금지 및 `grove idl gen` 일원화
   - **단일 원자적 트랜잭션과 아웃박스 정합성**: `CreateWithOutbox` 단일 커넥션 원칙
   - **회계 복식부기 대차평균 불변식**: 차변(Debit)과 대변(Credit) 합계 일치 검증

3. **[`REFACTORING_AND_ROADMAP.md`](REFACTORING_AND_ROADMAP.md)**
   - **최근 완료된 핵심 구현 내역**: Track 1 4단계(대시보드 재고/분개장 패널, dev seed CLI, grove doctor, 공식 README/LICENSE, 멀티콜 바이너리 아키텍처 문서)
   - **도메인 확장 전 필수 점검 과제들**: 실제 로컬 인프라(`grove dev up`) 기반 E2E 스모크 테스트, MariaDB 패리티, Jaeger APM 추적 확인
   - **차기 도메인 기능 후보 (Milestone 2)**: Saga 주문 취소 및 회계 역분개, 안전재고 알림/자동 입고, 비동기 알림 워커(email-worker 부활), 거래처 여신 한도 통제

4. **[`PLAN_RUEIDIS_CSC_LOCALITY.md`](PLAN_RUEIDIS_CSC_LOCALITY.md)**
   - **데이터 지역성(Data Locality) 극대화 설계**: Read Replica 수평 증설에 앞서 네트워크 I/O(1ms)를 원천 제거하는 L1 In-Process Heap 메모리 캐싱(100ns, 100만 QPS) 아키텍처
   - **Valkey RESP3 Invalidation 프로토콜**: 분산 인스턴스 간 Stale Data를 sub-millisecond 내 원자적 무효화하는 메커니즘
   - **Singleflight & Bounded Memory**: 무효화 폭풍(Cache Stampede) 방지 및 메모리 보호 로드맵

5. **[`GROVE_V1_TARGET_STATE.ko.md`](GROVE_V1_TARGET_STATE.ko.md)**
   - **Grove v1.0 완성 시점의 기대 결과 및 플랫폼 위상**: 개발 생산성, 0.5ms Hermetic 검증 자립성, 분산 확장성 지표
   - **엔터프라이즈 ERP 도메인 완성도(9개 핵심 모듈)** 및 무수정 클라우드 네이티브 운영 기준(Nomad/Consul/Traefik)

6. **[`GROVE_MODULE_ARCHITECTURE_PLAN.ko.md`](GROVE_MODULE_ARCHITECTURE_PLAN.ko.md)**
   - **자급자족 모듈(Self-Contained Module) & 한 기계/다른 기계 무수정 전환 설계**: `Module` 생명주기 인터페이스, 라우트 위임, 의존성 역전
   - **모듈 간 물리적 DB FK 분리(Cross-Domain FK Decoupling)** 및 아키텍처 경계 테스트 자동화(`boundary_test.go`)

7. **[`GROVE_MODULES_PLAN.ko.md`](GROVE_MODULES_PLAN.ko.md)**
   - **ERP 도메인 모듈 클린룸 단계적 재구현 로드맵**: `crm`, `warehouse`, `finance`, `hrm`, `core` 5단계 확장 계획
   - 외부 레퍼런스(`iota-sdk` 등)로부터 개념·필드·규칙만 추출하여 Grove 표준 파이프라인으로 100% 새로 작성하는 원칙

---

## 다른 기계에서 작업을 시작하는 AI 에이전트 필독 가이드

> [!IMPORTANT]
> 새로운 개발 머신에서 작업을 시작하는 AI 어시스턴트는 소스코드를 수정하기 전에 반드시 본 `notes/` 폴더 내의 문서들을 먼저 정독하십시오.
> - 사용자의 의사결정 방식과 금기사항이 정리되어 있습니다.
> - 과거에 이미 실험 후 기각했던 대안(다중 바이너리 분리, MsgPack 캐시 교체 등)을 재제안하는 실수를 원천 방지할 수 있습니다.
> - 모든 코드 수정 후에는 반드시 **3단계 파이프라인 (`Build` ➔ `Test -race` ➔ `Commit`)**을 순서대로 통과해야 합니다.
